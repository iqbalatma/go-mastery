# Idempotency Key & Exactly-Once Semantik

Di topik Retry kita sampai pada satu kesimpulan yang tidak nyaman: request yang timeout **tidak bisa dibedakan** dari request yang sudah diproses tapi response-nya hilang. Untuk `GET` itu tidak masalah. Untuk `POST /payments`, retry berarti risiko menagih pelanggan dua kali. Topik ini membahas cara membuat operasi yang tidak idempotent menjadi **aman diulang**: idempotency key di API (pola yang dipopulerkan Stripe), dan di dunia message queue, outbox pattern plus deduplikasi di consumer. Ujungnya adalah pertanyaan klasik: apakah *exactly-once* itu mungkin?

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan at-most-once, at-least-once, dan exactly-once dengan contoh.
- **(Dasar)** Memahami cara kerja idempotency key: client membuat key, server menyimpan response pertama dan memutarnya ulang.
- **(Dasar)** Membuat deduplikasi sederhana berdasarkan ID.
- Menangani request bersamaan dengan key yang sama (409) dan key sama dengan isi berbeda (422).
- Memakai unique constraint database untuk menjamin hanya satu request yang menang.
- Menentukan TTL key dan kapan response tidak boleh disimpan.
- Menjelaskan dan mengimplementasikan outbox pattern serta consumer yang idempotent.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: nomor antrean di bank

Kamu menyetor uang di teller bank dan mendapat **slip bernomor**. Tiba-tiba listrik padam sebelum kamu melihat buktinya. Saat listrik menyala, kamu kembali ke teller dan menyerahkan **slip yang sama**. Teller mengecek nomornya: "Slip ini sudah diproses, ini buktinya." Uangmu tidak tersetor dua kali.

Nomor slip itu adalah **idempotency key**:

- Dibuat **sekali** sebelum transaksi pertama.
- Dibawa ulang **persis sama** di setiap percobaan.
- Server mencatat "nomor ini sudah diproses, hasilnya ini", lalu memberikan hasil yang sama saat nomor itu datang lagi.

### Masalahnya dalam kode

```go
saldo := 1000
bayar := func(amount int) { saldo -= amount }
bayar(100) // percobaan 1: diproses, tapi response hilang (timeout)
bayar(100) // retry client
fmt.Println("saldo tanpa idempotency key:", saldo)
```

Output:

```
saldo tanpa idempotency key: 800
```

Client hanya ingin membayar 100 sekali. Dengan idempotency key, server mengingat hasil pertama untuk setiap key:

```go
hasil := map[string]int{}
bayarIdem := func(key string, amount int) int {
    mu.Lock()
    defer mu.Unlock()
    if r, ok := hasil[key]; ok {
        return r // putar ulang hasil pertama
    }
    saldo -= amount
    hasil[key] = saldo
    return saldo
}
fmt.Println(bayarIdem("pay-7f3a", 100), bayarIdem("pay-7f3a", 100))
fmt.Println("saldo:", saldo)
```

Output:

```
900 900
saldo: 900
```

Percobaan kedua mendapat **jawaban yang sama** dengan percobaan pertama, dan saldo hanya berkurang sekali. Itulah seluruh idenya. Sisanya adalah detail yang membuatnya benar di dunia nyata: request bersamaan, server restart, client yang salah pakai key, dan memori yang terbatas.

### Tiga jaminan pengiriman

Saat mengirim sesuatu lewat jaringan (request HTTP, pesan ke Kafka/RabbitMQ), ada tiga jenis jaminan:

| Jaminan | Artinya | Cara mendapatkannya | Risiko |
|---|---|---|---|
| **At-most-once** | dikirim 0 atau 1 kali | kirim sekali, jangan retry | data **hilang** |
| **At-least-once** | dikirim 1 kali atau lebih | retry sampai ada konfirmasi | data **ganda** |
| **Exactly-once** | efeknya tepat 1 kali | at-least-once + **deduplikasi** di penerima | butuh kerja ekstra |

Exactly-once *pengiriman* di jaringan yang bisa putus kapan saja secara teori tidak mungkin dijamin (pengirim tidak pernah tahu pasti apakah pesan terakhirnya sampai). Yang bisa kita capai adalah **exactly-once efek** (*effectively once*): pesan boleh datang berkali-kali, tapi penerima memastikan efeknya hanya terjadi sekali. Inilah yang biasanya dimaksud orang dengan "exactly-once".

```
pengirim (retry)            penerima (dedup)
   │ msg#42 ──────────────► proses, catat "42 selesai"
   │ msg#42 (retry) ──────► "42 sudah", abaikan / balas hasil lama
   │ msg#42 (retry) ──────► "42 sudah", abaikan / balas hasil lama
efek: tepat sekali
```

### Deduplikasi paling sederhana

Untuk consumer pesan, deduplikasi bisa sesederhana "ingat ID yang sudah diproses":

```go
type Deduper struct {
    mu   sync.Mutex
    seen map[string]struct{}
}

func (d *Deduper) Seen(id string) bool // false saat pertama, true setelahnya
```

Versi di memori ini hilang saat proses restart dan tumbuh tanpa batas. Versi production menyimpan ID di database, **dalam transaksi yang sama** dengan efeknya (bagian Pendalaman).

### Header `Idempotency-Key`

Konvensi yang dipakai Stripe, Adyen, PayPal, dan draft standar IETF:

```
POST /v1/payments HTTP/1.1
Idempotency-Key: 4f1c2b9e-8a7d-4e3f-9c21-6b5a0d7e1f88
Content-Type: application/json

{"amount": 100, "currency": "IDR"}
```

- **Client** membuat key (biasanya UUID v4) **sebelum percobaan pertama**, dan memakai key yang sama untuk semua retry dari operasi yang sama.
- **Server** menyimpan key + response pertama. Request berikutnya dengan key yang sama mendapat response itu lagi, ditandai header seperti `Idempotent-Replayed: true`.
- Key yang sama untuk **operasi berbeda** adalah kesalahan client dan ditolak.

Kesalahan paling umum di sisi client: membuat key baru di **setiap percobaan**. Itu sama saja dengan tanpa key.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Idempotent** | Dijalankan berkali-kali efeknya sama dengan sekali. |
| **Idempotency key** | ID unik dari client untuk satu operasi logis, dikirim ulang di setiap retry. |
| **Replay** | Mengembalikan response tersimpan alih-alih memproses ulang. |
| **Fingerprint** | Hash dari isi request untuk memastikan key yang sama dipakai untuk request yang sama. |
| **At-most-once** | Paling banyak sekali: bisa hilang, tidak pernah ganda. |
| **At-least-once** | Minimal sekali: tidak hilang, bisa ganda. |
| **Exactly-once (efek)** | At-least-once + deduplikasi, sehingga efek terjadi tepat sekali. |
| **Deduplikasi** | Mengenali dan mengabaikan pesan/request yang sudah pernah diproses. |
| **Unique constraint** | Aturan database yang menolak dua baris dengan nilai kolom yang sama. |
| **TTL** | Masa berlaku key; setelahnya key boleh dilupakan. |
| **Outbox** | Tabel berisi event yang menunggu dikirim, ditulis dalam transaksi yang sama dengan data bisnis. |
| **Dual write** | Menulis ke dua sistem (DB dan broker) tanpa transaksi bersama; sumber inkonsistensi. |

### Cek pemahaman

**1.** Client membuat `Idempotency-Key` baru dengan `uuid.New()` di dalam loop retry. Apa akibatnya?

<details><summary>Jawaban</summary>

Setiap percobaan punya key berbeda, sehingga server menganggapnya operasi baru. Proteksi duplikat hilang sama sekali. Key harus dibuat **sekali** per operasi logis, di luar loop retry, dan idealnya disimpan (misalnya bersama order) agar tetap sama walaupun client restart.

</details>

**2.** Sistem notifikasi mengirim email dengan jaminan at-least-once. Apa yang dialami user, dan bagaimana mencegahnya?

<details><summary>Jawaban</summary>

User bisa menerima email yang sama dua kali atau lebih. Pencegahannya, consumer mencatat ID pesan yang sudah dikirim dan melewati pesan dengan ID yang sama (deduplikasi), sehingga efeknya menjadi tepat sekali.

</details>

**3.** Kenapa "exactly-once delivery" sulit dijamin, tapi "exactly-once effect" bisa?

<details><summary>Jawaban</summary>

Pengirim tidak pernah tahu pasti apakah pesan terakhirnya sampai, karena konfirmasinya pun bisa hilang. Jadi ia harus memilih: kirim ulang (risiko ganda) atau tidak (risiko hilang). Penerima, sebaliknya, bisa mengenali pesan yang sudah pernah diproses lewat ID-nya. Gabungan "pengirim selalu retry" + "penerima dedup" menghasilkan efek tepat sekali.

</details>

**4.** `PUT /users/42 {"name":"Andi"}` butuh idempotency key?

<details><summary>Jawaban</summary>

Biasanya tidak: `PUT` yang menetapkan nilai sudah idempotent secara alami. Idempotency key dibutuhkan untuk operasi yang efeknya bertambah setiap kali dijalankan, seperti `POST` yang membuat resource, transfer, atau kirim notifikasi.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Siklus hidup sebuah idempotency key

Versi map di bagian Dasar punya celah besar: ia hanya mencatat hasil **setelah** selesai. Dua request dengan key sama yang datang bersamaan akan sama-sama melihat "belum ada", dan dua-duanya memproses. Karena itu key punya **status**:

```
                       Begin(key, fingerprint)
                               │
         ┌─────────────────────┼─────────────────────────────┐
         │ key belum ada /     │ ada, fingerprint beda       │ ada, sama
         │ kedaluwarsa         ▼                             │
         ▼               422 Unprocessable            ┌──────┴──────┐
   catat IN-PROGRESS                                  │             │
   (pemenang tunggal)                           IN-PROGRESS    COMPLETED
         │                                          │             │
   jalankan handler                            409 Conflict   putar ulang
         │                                    "sedang diproses" response tersimpan
   ┌─────┴──────┐                                              + Idempotent-Replayed
   │ 2xx/4xx    │ 5xx / panic
   ▼            ▼
COMPLETED     hapus key (Abort)
simpan resp   → client boleh retry
```

Empat hasil dari `Begin`:

| Hasil | Respons | Alasan |
|---|---|---|
| **New** | proses request | key belum pernah terlihat |
| **InProgress** | `409 Conflict` | request lain dengan key sama sedang diproses; client sebaiknya menunggu lalu retry |
| **Replay** | response tersimpan | sudah selesai; jangan proses ulang |
| **Mismatch** | `422 Unprocessable Entity` | key sama tapi isi request berbeda: bug di client |

Bagian kritisnya adalah langkah "catat IN-PROGRESS": harus **atomik**. Hanya satu request yang boleh menang. Di memori, itu berarti cek-dan-tulis di bawah satu mutex. Di database, itu berarti **unique constraint** (bagian 4).

---

## 2. Fingerprint: key sama, isi beda

Apa yang terjadi jika client (karena bug) memakai key yang sama untuk dua pembayaran berbeda, 100 dan 999? Kalau server hanya melihat key, pembayaran 999 akan mendapat replay "sukses 100", dan client mengira 999 sudah dibayar. Bug yang sangat mahal dan sulit dilacak.

Karena itu server menyimpan **fingerprint** isi request bersama key, lalu menolak dengan 422 jika berbeda:

```go
func fingerprint(method, path string, body []byte) string {
    s := sha256.Sum256([]byte(method + " " + path + "\n" + string(body)))
    return hex.EncodeToString(s[:])
}
```

```go
a := fp("POST", "/payments", []byte(`{"amount":100,"currency":"IDR"}`))
b := fp("POST", "/payments", []byte(`{"currency":"IDR","amount":100}`))
fmt.Println(len(a), a[:16])
fmt.Println(a == b)
```

Output:

```
64 be9658db8ff670f9
false
```

Perhatikan baris kedua: dua JSON yang **maknanya sama** tapi urutan field-nya berbeda menghasilkan fingerprint berbeda. Untuk client yang mengirim ulang **byte yang sama persis** (praktik yang benar: simpan body, kirim ulang), ini tidak masalah. Kalau client membangun ulang JSON di setiap percobaan dari map, urutannya bisa berubah dan retry-nya ditolak 422. Pilihannya:

- Dokumentasikan bahwa retry harus mengirim body identik (yang dilakukan Stripe).
- Atau hitung fingerprint dari **bentuk kanonik**: decode JSON ke struct, lalu encode lagi (`encoding/json` mengurutkan key map secara alfabet), atau ambil hanya field penting.

Sertakan method dan path dalam fingerprint: key yang sama untuk `POST /payments` dan `POST /refunds` adalah dua operasi berbeda.

---

## 3. Menyimpan response pertama

Server menyimpan **status, header penting, dan body** dari response pertama, lalu memutarnya ulang byte demi byte. Kenapa tidak memproses ulang saja dengan "cek dulu apakah order sudah ada"? Karena:

- Response harus **identik**. Jika percobaan pertama mengembalikan `{"id": "ord_1", "status": "pending"}` dan sekarang order sudah `paid`, response kedua akan berbeda, dan client bingung.
- Memproses ulang berarti menjalankan lagi efek samping yang tidak terlihat: kirim email, panggil API pihak ketiga, publish event.

Di Go, response direkam dengan membungkus `http.ResponseWriter`:

```go
type recorder struct {
    http.ResponseWriter
    status int
    header http.Header
    body   bytes.Buffer
}

func (r *recorder) WriteHeader(code int) {
    if r.status == 0 {
        r.status = code
        r.header = r.ResponseWriter.Header().Clone() // snapshot header saat status ditulis
    }
    r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
    if r.status == 0 {
        r.WriteHeader(http.StatusOK) // perilaku net/http: Write tanpa WriteHeader = 200
    }
    r.body.Write(b)
    return r.ResponseWriter.Write(b) // tetap diteruskan ke client
}
```

Catatan:

- **Clone header** saat `WriteHeader`, karena map header bisa diubah handler setelahnya (tidak berpengaruh ke client, tapi akan mengacaukan yang tersimpan).
- **Body yang besar** (laporan CSV 50 MB) sebaiknya tidak lewat middleware ini. Idempotency untuk endpoint seperti itu biasanya menyimpan **ID resource** dan membuat ulang response dari situ.
- **Header yang sensitif atau per-request** (`Set-Cookie`, `Date`, trace ID) sebaiknya tidak diputar ulang apa adanya. Simpan daftar header yang diizinkan.
- Wrapper ini menyembunyikan interface opsional seperti `http.Flusher`. Untuk endpoint streaming, idempotency key memang tidak cocok.

### Response mana yang disimpan?

| Status pertama | Simpan? | Alasan |
|---|---|---|
| 2xx | ya | operasi berhasil; retry harus mendapat hasil yang sama |
| 4xx dari logika bisnis (kartu ditolak, saldo kurang) | ya | request ini memang ditolak; mengulangnya dengan key sama harus ditolak sama |
| 5xx | **tergantung kebijakan** (di latihan: tidak, hapus key) | lihat di bawah |
| handler panic | tidak, hapus key | sama dengan 5xx |

Untuk 5xx ada dua mazhab. Stripe menyimpan hasil **apa pun**, termasuk 500, begitu endpoint mulai dieksekusi: karena server tidak tahu pasti efek samping mana yang sudah terjadi, cara paling aman adalah tidak pernah menjalankan ulang (client yang ingin mencoba lagi harus memakai key baru, setelah memeriksa keadaan). Banyak implementasi lain memilih **tidak** menyimpan 5xx supaya client bisa langsung retry dengan key yang sama, dan itulah yang kita kerjakan di latihan. Pilihan kedua hanya aman jika langkah-langkah di dalam handler juga idempotent.

Kasus 5xx paling licin. Bagaimana jika handler sudah **menagih kartu**, lalu gagal saat menyimpan ke database dan mengembalikan 500? Menghapus key membuat retry menagih lagi. Jawaban yang benar adalah **membuat langkah-langkah di dalam handler juga idempotent**: teruskan idempotency key ke payment gateway (jika didukung), atau simpan progres per langkah ("recovery point", pola yang dijelaskan Brandur Leach dalam tulisan "Implementing Stripe-like Idempotency Keys in Postgres"). Middleware hanyalah lapisan luar.

---

## 4. Request bersamaan: lock lewat unique constraint

Skenario nyata: mobile app mengirim request, koneksi lambat, user mengetuk tombol lagi, atau library HTTP me-retry setelah 2 detik padahal request pertama masih berjalan. Dua request dengan key yang sama tiba di **dua instance berbeda** dalam milidetik yang sama. Mutex di memori tidak menolong; dibutuhkan satu sumber kebenaran: database.

Unique constraint adalah lock terdistribusi yang paling murah:

```sql
CREATE TABLE idempotency_keys (
    key         TEXT PRIMARY KEY,   -- inilah "lock"-nya
    fingerprint TEXT NOT NULL,
    created_at  INTEGER NOT NULL,
    done        INTEGER NOT NULL DEFAULT 0,
    status      INTEGER,
    header      TEXT,
    body        BLOB
);
```

```go
res, err := db.ExecContext(ctx, `
    INSERT INTO idempotency_keys(key, fingerprint, created_at) VALUES (?, ?, ?)
    ON CONFLICT(key) DO NOTHING`, key, fp, now.UnixNano())
n, _ := res.RowsAffected()
if n == 1 {
    // kita pemenangnya: proses request
} else {
    // sudah ada: baca barisnya, putuskan InProgress / Replay / Mismatch
}
```

Dua kali insert dengan key sama, lalu insert biasa tanpa `ON CONFLICT` (SQLite lewat `modernc.org/sqlite`):

```
rows: 1 err: <nil>
rows: 0 err: <nil>
constraint failed: UNIQUE constraint failed: idempotency_keys.key (1555)
```

Database menjamin hanya **satu** insert yang berhasil, berapa pun banyaknya request bersamaan dan di instance mana pun mereka berjalan. Pola yang sama di PostgreSQL: `INSERT ... ON CONFLICT (key) DO NOTHING RETURNING key`.

Kenapa tidak "SELECT dulu, kalau tidak ada baru INSERT"? Karena di antara SELECT dan INSERT, request lain bisa melakukan hal yang sama (*check-then-act race*). Biarkan constraint yang memutuskan.

### Lock yang macet

Bagaimana jika proses yang memegang status IN-PROGRESS crash (OOM, deploy)? Key terkunci selamanya, dan setiap retry mendapat 409. Solusinya, IN-PROGRESS juga punya batas waktu: simpan `locked_at`, dan anggap lock basi jika lebih tua dari, misalnya, 2× timeout request. Request berikutnya boleh mengambil alih. Di latihan, kita menyederhanakan dengan satu TTL untuk seluruh siklus hidup key.

---

## 5. TTL key

Key tidak perlu disimpan selamanya. Stripe menyimpannya **24 jam**. Pertimbangannya:

- Cukup panjang untuk menutup semua retry yang wajar, termasuk client yang offline beberapa jam lalu sinkron ulang.
- Cukup pendek agar tabel tidak tumbuh tanpa batas.

Implementasinya:

1. Saat `Begin`, anggap key yang `now − created_at >= ttl` sebagai **tidak ada** (hapus lalu insert ulang).
2. Job pembersih berkala: `DELETE FROM idempotency_keys WHERE created_at < ?`. Di Redis cukup `SET key val NX EX 86400`.

Setelah TTL lewat, key yang sama akan diproses sebagai operasi **baru**. Dokumentasikan ini di API: "key berlaku 24 jam".

---

## 6. Middleware di Go

Alur middleware lengkapnya:

```
POST + Idempotency-Key?  ── tidak ──► next (apa adanya)
        │ ya
panjang key <= 255? ── tidak ──► 400
        │
baca body, hitung fingerprint, kembalikan body untuk next
        │
store.Begin(key, fp, now)
   ├─ error      → 500
   ├─ Mismatch   → 422
   ├─ InProgress → 409
   ├─ Replay     → header tersimpan + Idempotent-Replayed: true + status + body
   └─ New        → next dengan recorder
                     ├─ panic      → Abort, panic diteruskan
                     ├─ status 5xx → Abort
                     └─ lainnya    → Complete(response)
```

Detail Go yang sering terlewat:

- **Body hanya bisa dibaca sekali.** Setelah `io.ReadAll(r.Body)`, pasang lagi `r.Body = io.NopCloser(bytes.NewReader(body))`. Batasi ukurannya dengan `http.MaxBytesReader` agar request raksasa tidak menghabiskan memori.
- **Abort/Complete tetap jalan walaupun client memutus koneksi.** Context request sudah dibatalkan saat itu. Pakai `context.WithoutCancel(r.Context())` (Go 1.21) agar penulisan ke store tidak ikut gagal. Kalau tidak, key tertinggal di status IN-PROGRESS.
- **Panic:** `defer` yang memanggil `Abort` jika handler tidak selesai normal, lalu biarkan panic naik ke recovery middleware.
- **Scope key per user.** Key dari user A tidak boleh bisa memutar ulang response milik user B. Simpan dengan kunci gabungan `userID + ":" + key`. Tanpa ini, key yang bocor (atau ditebak) menjadi celah kebocoran data.

---

## 7. Outbox pattern: masalah dual write

Setelah order tersimpan, service perlu mengirim event `order.created` ke message broker (Kafka, RabbitMQ, NATS) agar service lain (email, poin loyalitas, gudang) bereaksi. Cara naifnya:

```go
tx.Exec(`INSERT INTO orders ...`)
tx.Commit()
broker.Publish("order.created", payload) // ← bagaimana kalau ini gagal?
```

Ini disebut **dual write**: dua sistem ditulis tanpa transaksi bersama. Setiap urutan punya celah:

| Urutan | Jika crash di tengah |
|---|---|
| commit DB → publish | order ada, **event hilang**: email tidak pernah terkirim |
| publish → commit DB | event terkirim, **order tidak ada**: gudang mengirim barang yang tidak pernah dipesan |

**Outbox pattern** menghapus dual write dengan menulis event ke **tabel di database yang sama**, dalam **transaksi yang sama**:

```
┌──────────────── satu transaksi ────────────────┐
│ INSERT INTO orders(id, amount)                  │
│ INSERT INTO outbox(event_id, topic, payload)    │
└─────────────────────────────────────────────────┘
          │ commit: keduanya ada, atau keduanya tidak ada
          ▼
   relay (goroutine/worker terpisah)
   loop:
     SELECT * FROM outbox WHERE published_at IS NULL ORDER BY id
     publish(event)                    ── gagal? berhenti, coba lagi nanti
     UPDATE outbox SET published_at = now WHERE id = ?
          │
          ▼
       broker ──► consumer
```

Perhatikan celah yang tersisa: relay crash **setelah** publish sukses tapi **sebelum** `UPDATE published_at`. Saat hidup lagi, event itu dipublikasikan **sekali lagi**. Outbox mengubah "mungkin hilang" menjadi "mungkin ganda", yaitu **at-least-once**. Dan at-least-once bisa dibuat exactly-once efek oleh consumer (bagian 8).

Catatan implementasi:

- Relay bisa berupa polling (setiap 500 ms) atau membaca log replikasi database (*change data capture*, misalnya Debezium).
- Dengan banyak instance relay, cegah dua relay mengambil event yang sama: `SELECT ... FOR UPDATE SKIP LOCKED` di PostgreSQL, atau satu relay aktif lewat leader election.
- Urutan event per entitas sering penting (order.created sebelum order.paid). Publikasikan berurutan menurut `id`, dan berhenti saat satu gagal (jangan lompati), seperti di latihan.
- Bersihkan baris outbox yang sudah terkirim secara berkala.

---

## 8. Consumer yang idempotent

Consumer menerima pesan at-least-once, jadi ia harus siap menerima pesan yang sama lebih dari sekali. Polanya: catat ID event yang sudah diproses **dalam transaksi yang sama** dengan efeknya.

```go
func ProcessOnce(ctx context.Context, db *sql.DB, consumer, eventID string,
    apply func(tx *sql.Tx) error) (bool, error) {
    tx, err := db.BeginTx(ctx, nil)
    if err != nil {
        return false, err
    }
    defer tx.Rollback()

    res, err := tx.ExecContext(ctx, `
        INSERT INTO processed_events(consumer, event_id) VALUES (?, ?)
        ON CONFLICT DO NOTHING`, consumer, eventID)
    if err != nil {
        return false, err
    }
    if n, _ := res.RowsAffected(); n == 0 {
        return false, nil // sudah pernah diproses
    }
    if err := apply(tx); err != nil {
        return false, err // rollback: event belum tercatat, boleh dicoba lagi
    }
    return true, tx.Commit()
}
```

Kenapa harus satu transaksi?

| Urutan | Jika crash di tengah |
|---|---|
| tandai processed → efek | event tercatat, efek tidak terjadi: **poin hilang** |
| efek → tandai processed | efek terjadi, tidak tercatat: redelivery **menggandakan poin** |
| keduanya dalam satu tx | semuanya atau tidak sama sekali |

Primary key `(consumer, event_id)` membuat setiap consumer punya catatan sendiri: service email dan service poin memproses event yang sama secara terpisah.

Batasan pola ini: efeknya harus berada di **database yang sama** dengan tabel `processed_events`. Jika efeknya adalah memanggil API eksternal (kirim SMS), transaksi lokal tidak bisa membungkusnya. Pilihannya: teruskan `event_id` sebagai idempotency key ke API tersebut (kalau didukung), atau terima kemungkinan kecil duplikat dan rancang efeknya agar duplikat tidak berbahaya.

### Efek yang idempotent secara alami

Kadang cara termudah adalah membuat operasinya sendiri idempotent, sehingga deduplikasi tidak perlu:

```sql
-- tidak idempotent: setiap redelivery menambah
UPDATE stock SET qty = qty - 1 WHERE sku = 'A';

-- idempotent: menetapkan nilai berdasarkan versi
UPDATE stock SET qty = 41, version = 8 WHERE sku = 'A' AND version = 7;

-- idempotent: insert dengan kunci alami
INSERT INTO shipments(order_id, ...) VALUES ('ord_1', ...) ON CONFLICT (order_id) DO NOTHING;
```

---

## 9. Bug production yang sering terjadi

| Gejala | Penyebab |
|---|---|
| Pelanggan ditagih dua kali walau ada idempotency key | client membuat key baru di setiap retry |
| Dua order tercipta dari dua request bersamaan | cek-lalu-insert tanpa unique constraint (race) |
| Retry setelah 500 selalu mendapat 500 yang sama | response 5xx ikut disimpan |
| Retry selalu 409 setelah deploy | status IN-PROGRESS dari proses yang mati tidak pernah kedaluwarsa |
| Pembayaran 999 "berhasil" padahal yang diproses 100 | tidak ada fingerprint; key dipakai ulang untuk request berbeda |
| User A melihat response milik user B | key tidak di-scope per user |
| Email konfirmasi kadang tidak terkirim | dual write: commit DB lalu publish langsung ke broker |
| Poin loyalitas bertambah dua kali | consumer tidak dedup, atau dedup di luar transaksi efeknya |

---

## 10. Checklist best practice

1. **Client membuat key sekali per operasi logis**, simpan, dan kirim ulang di setiap retry.
2. **Server memakai unique constraint** untuk memilih satu pemenang; jangan cek-lalu-insert.
3. **Status key**: in-progress (409), completed (replay), dengan **fingerprint** (422 jika beda).
4. **Simpan response pertama** (status, header terpilih, body) dan putar ulang dengan penanda replay.
5. **Putuskan kebijakan 5xx dengan sadar**: hapus key agar client bisa retry (hanya aman jika langkah di dalam handler idempotent), atau simpan seperti Stripe.
6. **TTL** (mis. 24 jam) dan batas waktu untuk lock in-progress.
7. **Scope key per user/tenant.**
8. **Outbox** untuk event: tulis event di transaksi yang sama dengan data bisnis.
9. **Consumer idempotent**: catat event ID di transaksi yang sama dengan efeknya, per consumer.
10. **Pilih operasi yang idempotent secara alami** jika bisa (set nilai, upsert dengan kunci alami).

---

## Ringkasan

- Timeout membuat client tidak tahu apakah operasi sudah terjadi; idempotency key membuat retry aman dengan memutar ulang response pertama.
- Siklus key: New → InProgress (409 untuk request bersamaan) → Completed (replay); fingerprint menolak key sama dengan isi beda (422); di latihan, 5xx dan panic menghapus key agar bisa dicoba lagi (Stripe memilih menyimpan semuanya).
- Unique constraint database adalah cara paling sederhana dan benar untuk memilih satu pemenang di banyak instance.
- Key punya TTL; lock in-progress perlu batas waktu agar tidak macet setelah crash.
- Exactly-once delivery praktis tidak mungkin; exactly-once **efek** dicapai dengan at-least-once + deduplikasi.
- Outbox pattern menghapus dual write: event ditulis di transaksi yang sama dan dikirim relay secara at-least-once.
- Consumer mencatat event ID dalam transaksi yang sama dengan efeknya, sehingga redelivery tidak menggandakan efek.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

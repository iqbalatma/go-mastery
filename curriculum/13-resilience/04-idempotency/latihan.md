# Latihan: Idempotency Key & Exactly-Once Semantik

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/13-resilience/04-idempotency/`.

**File pendukung:** `pendukung.go` berisi tipe yang dipakai bersama dan **tidak perlu diubah**: `Response`, `BeginStatus` (`BeginNew`, `BeginInProgress`, `BeginReplay`, `BeginMismatch`), interface `Store` beserta dokumentasi perilakunya, `ErrNotFound`, `Event`, dan `SetupSchema` (membuat tabel `orders`, `outbox`, `processed_events`, `points` untuk Soal 4–5). Baca dulu file itu.

**Aturan main:** boleh memakai stdlib (`crypto/sha256`, `encoding/hex`, `encoding/json`, `database/sql`, `sync`, `bytes`, `io`) dan driver `modernc.org/sqlite` (nama driver `"sqlite"`). Test SQLite memakai file database di direktori sementara, dengan beberapa koneksi sekaligus, jadi race antar request benar-benar terjadi. Waktu selalu diberikan sebagai parameter (`now`), tidak ada `time.Sleep`.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (fingerprint dan deduplikasi). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman. Soal 1 dan 3 diuji dengan **test yang sama** (`ujiStore`), jadi perilaku MemoryStore dan SQLiteStore harus identik.

---

## Pemanasan 1 — Fingerprint ⭐

**Test:** `TestPemanasan01Fingerprint`

SHA-256 dari `method + " " + path + "\n" + body`, dalam hex huruf kecil.

```go
Fingerprint("POST", "/orders", []byte(`{"amount":100}`)) // 64 karakter hex
```

<details><summary>Petunjuk</summary>

`sha256.Sum256` mengembalikan `[32]byte`; ubah dengan `hex.EncodeToString(s[:])`. Atau pakai `sha256.New()` lalu tulis bagian-bagiannya, supaya body besar tidak perlu digabung ke string dulu.

</details>

---

## Pemanasan 2 — Deduper ⭐

**Test:** `TestPemanasan02Deduper`

`Seen(id)` mengembalikan `false` saat pertama kali (dan mencatatnya), `true` setelahnya. **Zero value siap pakai** (`var d Deduper`) dan aman dari banyak goroutine: dari 50 goroutine yang memanggil `Seen("sama")` bersamaan, tepat satu yang mendapat `false`.

<details><summary>Petunjuk</summary>

`sync.Mutex` + `map[string]struct{}`. Karena zero value harus bisa dipakai, buat map-nya secara malas saat pertama dibutuhkan (`if d.seen == nil { d.seen = map[string]struct{}{} }`). Cek dan tulis harus di bawah lock yang sama.

</details>

---

## Soal 1 — MemoryStore ⭐⭐

**Test:** `TestSoal01MemoryStore`

Implementasi `Store` di memori. Perilakunya (lihat `pendukung.go`):

| Kondisi saat `Begin(key, fp, now)` | Hasil |
|---|---|
| key belum ada, atau `now − dibuat >= ttl` | catat "sedang diproses", `BeginNew` |
| ada, fingerprint beda | `BeginMismatch` |
| ada, belum `Complete` | `BeginInProgress` |
| ada, sudah `Complete` | `BeginReplay` + response tersimpan |

- `Complete` untuk key yang tidak ada → `ErrNotFound`.
- `Abort` menghapus key.
- Response yang disimpan dan dikembalikan harus **salinan** (`Header.Clone()`, `bytes.Clone`): test mengubah hasil `Begin` lalu memastikan store tidak ikut berubah.
- 20 `Begin` bersamaan dengan key sama → tepat 1 `BeginNew`, 19 `BeginInProgress`.
- `Purge(now)` menghapus key kedaluwarsa dan mengembalikan jumlahnya.

<details><summary>Petunjuk</summary>

`map[string]*record` dengan `record{fp, created, done, resp}`, semuanya di bawah satu mutex. Urutan pemeriksaan: kedaluwarsa? → fingerprint → done.

</details>

---

## Soal 2 — Middleware ⭐⭐⭐

**Test:** `TestSoal02Middleware`

Middleware idempotency ala Stripe di atas `Store` apa pun. Spesifikasi lengkap ada di doc comment `Middleware`. Yang diuji:

1. `POST /orders` dengan key → `201 {"id":1}`; handler menerima body utuh.
2. Request ulang dengan key dan body sama → `201 {"id":1}` lagi, header asli (`Location`, `Content-Type`) diputar ulang, plus `Idempotent-Replayed: true`. Handler **tidak** dipanggil lagi.
3. Key sama, body beda → `422`.
4. Tanpa key, atau method selain `POST` → diteruskan apa adanya.
5. Key > 255 karakter → `400`.
6. Handler membalas `500` → key dilepas; retry dengan key sama menjalankan handler lagi.
7. Handler panic → key dilepas dan panic **diteruskan**.
8. Request kedua saat yang pertama masih diproses → `409` seketika.
9. Setelah TTL, key lama diproses sebagai request baru.
10. Handler yang hanya memanggil `Write` (tanpa `WriteHeader`) → status 200, dan replay juga 200.

<details><summary>Petunjuk</summary>

- Bungkus `ResponseWriter` dengan recorder yang mencatat status, **clone** header saat `WriteHeader`, dan menyalin body ke `bytes.Buffer` sambil tetap menulis ke client. Di `Write`, jika status belum ada, panggil `WriteHeader(200)` dulu.
- Setelah `io.ReadAll(r.Body)`, pasang lagi `r.Body = io.NopCloser(bytes.NewReader(body))`.
- Untuk panic: set `ok := false`, `defer func() { if !ok { store.Abort(...) } }()`, lalu `ok = true` setelah `next.ServeHTTP` kembali normal. Jangan `recover`, supaya panic tetap naik.
- Saat replay, salin header tersimpan ke `w.Header()` **sebelum** `WriteHeader`.

</details>

---

## Soal 3 — SQLiteStore ⭐⭐⭐

**Test:** `TestSoal03SQLiteStore`

Store yang sama, tapi tahan restart dan aman untuk banyak instance, di atas `database/sql`.

- `NewSQLiteStore` membuat tabel jika belum ada (dipanggil berkali-kali tidak boleh error).
- **Pemenang ditentukan oleh constraint**, bukan oleh "SELECT dulu": `INSERT ... ON CONFLICT(key) DO NOTHING`, lalu `RowsAffected() == 1` berarti `BeginNew`.
- Key kedaluwarsa: hapus dulu barisnya (`DELETE ... WHERE key = ? AND created_at <= ?`), lalu insert.
- Header disimpan sebagai JSON (`http.Header` adalah `map[string][]string`).
- Test menjalankan `ujiStore` yang sama dengan Soal 1, termasuk 20 `Begin` bersamaan lewat beberapa koneksi, lalu memastikan store baru di database yang sama bisa memutar ulang response yang disimpan store lama.

<details><summary>Petunjuk</summary>

Skema yang cukup:

```sql
CREATE TABLE IF NOT EXISTS idempotency_keys (
    key TEXT PRIMARY KEY, fingerprint TEXT NOT NULL, created_at INTEGER NOT NULL,
    done INTEGER NOT NULL DEFAULT 0, status INTEGER, header TEXT, body BLOB)
```

Simpan waktu sebagai `now.UnixNano()`. Kolom `status` dan `header` bisa NULL saat belum selesai, jadi scan ke `sql.NullInt64` dan `sql.NullString`. `Complete` adalah `UPDATE ... WHERE key = ?`; jika `RowsAffected() == 0`, kembalikan `ErrNotFound`.

</details>

---

## Soal 4 — Outbox ⭐⭐

**Test:** `TestSoal04Outbox`

Dua fungsi:

**`CreateOrder`** menulis order dan event outbox dalam **satu transaksi**. Event: `event_id = "order-created:<id>"`, `topic = "order.created"`, `payload = {"order_id":"<id>","amount":<n>}`. Test memaksa insert outbox gagal (event_id sudah ada) dan memastikan order **tidak** tersimpan.

**`RelayOutbox`** mengirim event dengan `published_at IS NULL` urut `id`, menandai `published_at = now.Unix()` setelah publish sukses, dan berhenti di kegagalan pertama.

```
3 order: A, B, C
relay #1, publish B gagal → (1, error)    A terkirim
relay #2                  → (2, nil)      B, C terkirim
relay #3                  → (0, nil)
urutan publish: A, B, C
```

<details><summary>Petunjuk</summary>

`tx, _ := db.BeginTx(ctx, nil)`, `defer tx.Rollback()` (aman dipanggil setelah Commit), dua `tx.ExecContext`, lalu `tx.Commit()`. Di relay, baca semua baris dulu dan **tutup `rows`** sebelum menjalankan `UPDATE`; dengan SQLite, menulis sambil `rows` masih terbuka bisa saling menunggu.

</details>

---

## Soal 5 — ProcessOnce ⭐⭐

**Test:** `TestSoal05ProcessOnce`

Consumer at-least-once yang efeknya tepat sekali. Dalam **satu transaksi**: insert `(consumer, eventID)` ke `processed_events` dengan `ON CONFLICT DO NOTHING`; jika tidak ada baris yang masuk → `(false, nil)` tanpa menjalankan `apply`; selain itu jalankan `apply(tx)` dan commit.

- `apply` gagal → rollback, `(false, err)`, dan event **tidak** tercatat (redelivery berikutnya diproses).
- Consumer berbeda memproses event yang sama secara terpisah.
- 8 pengiriman bersamaan dari event yang sama → diproses tepat sekali.

<details><summary>Petunjuk</summary>

Polanya ada di materi bagian 8. Yang penting: `apply` menerima `tx`, bukan `db`, supaya efeknya ikut dalam transaksi yang sama dengan catatan event.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan batas waktu untuk lock in-progress: simpan `locked_at`, dan izinkan request lain mengambil alih key yang terkunci lebih dari 30 detik (proses pemegangnya dianggap mati).
2. Scope key per user: middleware membaca header `X-User-ID` dan memakai `userID + ":" + key` sebagai key store. Tulis test yang membuktikan user B tidak bisa memutar ulang response milik user A.
3. Jalankan `RelayOutbox` di goroutine dengan ticker dan `context`, lalu buat consumer yang memakai `ProcessOnce`. Matikan relay secara acak di tengah publish dan buktikan poin tidak pernah tercatat ganda.

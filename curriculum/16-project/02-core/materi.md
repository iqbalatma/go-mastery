# Domain, Storage & HTTP API

Di Tahap 1 kamu sudah punya kertas desain Linkpendek: daftar endpoint, bentuk JSON error, tipe `Link`, aturan kode pendek, dan error domain. Di tahap ini desain itu menjadi **layanan yang benar-benar jalan**: data tersimpan di SQLite, aturan bisnis hidup di service, dan semua endpoint dilayani `http.ServeMux`. Di akhir tahap, kamu bisa membuat link lewat `POST /api/links`, membuka `GET /{code}`, dan diarahkan ke URL tujuan. Semuanya dibuktikan dengan test end-to-end yang memakai database sungguhan.

Hampir tidak ada konsep baru di sini. Yang baru adalah **merangkai** konsep dari modul-modul sebelumnya menjadi satu aplikasi utuh. Karena itu topik ini sering menunjuk balik, misalnya "lihat Modul 8 › Transaction Pattern". Kalau sebuah bagian terasa asing, buka modul yang dirujuk dulu.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan pembagian tugas handler, service, dan repository, dan meletakkan kode di lapisan yang tepat.
- **(Dasar)** Menulis repository SQLite yang memetakan error database ke error domain (`ErrNotFound`, `ErrConflict`).
- **(Dasar)** Mendaftarkan route dengan pattern `ServeMux` Go 1.22+ dan membaca `{code}` lewat `r.PathValue`.
- **(Dasar)** Menulis respons JSON dan error JSON yang konsisten di semua endpoint.
- Menulis migrasi skema yang idempotent dan aman dijalankan berulang.
- Memilih status redirect (301/302/307/308) dengan sadar akan cache browser dan analitik.
- Membuat pagination keyset dengan cursor opak yang stabil walaupun data terus bertambah.
- Menghitung klik tanpa *lost update* dan tanpa membuat redirect menunggu database.
- Menguji semuanya end-to-end dengan `httptest` dan SQLite di `t.TempDir()`.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kode jadi dari Tahap 1 tersedia di `pendukung.go`, jadi kamu bisa mulai walaupun Tahap 1 belum selesai.

---

## 🌱 Dasar

### Analogi: pelayan, koki, dan gudang

Bayangkan sebuah restoran kecil.

- **Pelayan** menerima pesanan dari tamu, memastikan pesanannya terbaca, lalu mengantar hasilnya. Pelayan tidak memasak. Di aplikasi kita, ini **handler HTTP**: membaca request, memanggil lapisan di bawahnya, menulis response.
- **Koki** tahu resep dan aturan dapur: "steak tidak boleh disajikan mentah", "kalau bahan habis, ganti dengan yang lain". Koki tidak peduli tamu duduk di meja berapa. Ini **service**: aturan bisnis seperti validasi URL dan pembuatan kode unik.
- **Gudang** menyimpan bahan dan mengambilkannya. Gudang tidak tahu resep. Ini **repository** (di proyek ini namanya `Store`): bicara dengan database, tidak lebih.

Pembagian ini bukan formalitas. Kalau pelayan ikut memasak, setiap kali resep berubah kamu harus melatih ulang semua pelayan. Di kode, kalau handler berisi query SQL dan aturan bisnis, mengganti database atau menambah endpoint gRPC (Modul 15) berarti menyalin logika yang sama ke banyak tempat.

### Perjalanan satu request

```
POST /api/links  {"url":"https://example.com/halo"}
      │
      ▼
┌──────────────┐  baca header X-User-ID, decode JSON
│   Handler    │  (salah format → 400, belum login → 401)
└──────┬───────┘
       │ svc.Create(ctx, ownerID, input)
       ▼
┌──────────────┐  validasi URL & alias, buat kode acak,
│   Service    │  ulangi kalau kodenya bentrok
└──────┬───────┘
       │ store.Create(ctx, link)
       ▼
┌──────────────┐  INSERT INTO links ...
│    Store     │  UNIQUE gagal → ErrConflict
└──────┬───────┘
       ▼
    SQLite
```

Error mengalir ke atas: `Store` menerjemahkan error database menjadi error domain, `Service` meneruskannya (atau membuat `*ValidationError`), dan handler mengubahnya menjadi status HTTP lewat **satu** fungsi, `WriteError`. Fungsi pemetaan ini sudah kamu desain di Tahap 1 dan tersedia di `pendukung.go`.

### Menulis JSON

Setiap endpoint mengembalikan JSON, jadi kita butuh satu helper supaya semua respons konsisten:

```go
func WriteJSON(w http.ResponseWriter, status int, v any) error {
    b, err := json.Marshal(v)
    if err != nil {
        return err // belum ada yang terkirim, pemanggil masih bisa menulis 500
    }
    w.Header().Set("Content-Type", "application/json; charset=utf-8")
    w.WriteHeader(status)
    _, err = w.Write(append(b, '\n'))
    return err
}
```

Urutannya penting: **header harus di-set sebelum `WriteHeader`**, dan setelah `WriteHeader` dipanggil status tidak bisa diubah lagi. Detailnya ada di Modul 6 › Handler, ServeMux & Pattern Routing, bagian ResponseWriter.

Satu jebakan kecil yang sering muncul di API: slice nil menjadi `null`, bukan `[]`.

```go
var a []int
b1, _ := json.Marshal(map[string]any{"items": a})
b2, _ := json.Marshal(map[string]any{"items": []int{}})
fmt.Println(string(b1), string(b2))
```

Output:

```
{"items":null} {"items":[]}
```

Frontend yang menulis `data.items.length` akan crash pada `null`. Karena itu `Store.List` di proyek ini selalu mengembalikan slice non-nil (lihat Modul 1 › Slice, bagian nil vs empty).

### Route dengan pattern Go 1.22+

```go
mux := http.NewServeMux()
mux.HandleFunc("POST /api/links", createLink)
mux.HandleFunc("GET /api/links", listLinks)
mux.HandleFunc("GET /api/links/{code}", getLink)
mux.HandleFunc("DELETE /api/links/{code}", deleteLink)
mux.HandleFunc("GET /{code}", redirect)
```

- Method ditulis di depan pattern. Request dengan method lain otomatis dijawab **405**.
- `{code}` adalah wildcard satu segmen. Nilainya dibaca dengan `r.PathValue("code")`.
- `GET /api/links` dan `GET /{code}` tidak bentrok: yang pertama dua segmen, yang kedua satu segmen.

Apa yang terjadi kalau klien mengirim `PUT /api/links`?

```go
mux := http.NewServeMux()
mux.HandleFunc("POST /api/links", func(w http.ResponseWriter, r *http.Request) {})
mux.HandleFunc("GET /api/links", func(w http.ResponseWriter, r *http.Request) {})
rec := httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/links", nil))
fmt.Printf("%d Allow=%q body=%q\n", rec.Code, rec.Header().Get("Allow"), rec.Body.String())
```

Output:

```
405 Allow="GET, HEAD, POST" body="Method Not Allowed\n"
```

`ServeMux` mengisi header `Allow` dengan benar, termasuk `HEAD` (otomatis dari `GET`). Body-nya teks biasa, bukan JSON. Untuk sebagian besar API ini bisa diterima. Kalau kamu ingin 404/405 juga berbentuk JSON, bungkus mux dengan handler yang menangkapnya (lihat Modul 6 › Middleware Chain).

### Menyimpan ke SQLite

Proyek ini memakai `modernc.org/sqlite`, driver SQLite yang ditulis murni dalam Go, jadi tidak butuh cgo (ini akan penting saat membuat image Docker di Tahap 4). Nama driver-nya `"sqlite"` dan placeholder-nya `?`.

```go
import _ "modernc.org/sqlite" // mendaftarkan driver "sqlite"

db, err := sql.Open("sqlite", "linkpendek.db?_pragma=busy_timeout(5000)")
```

Repository yang baik **menerjemahkan** error database. Pemanggil tidak boleh perlu tahu bahwa di bawahnya ada SQLite:

```go
func (s *Store) GetByCode(ctx context.Context, code string) (Link, error) {
    // ... QueryRowContext + Scan ...
    if errors.Is(err, sql.ErrNoRows) {
        return Link{}, fmt.Errorf("kode %q: %w", code, ErrNotFound)
    }
    return l, err
}
```

Saat `INSERT` melanggar `UNIQUE`, modernc mengembalikan error seperti ini (hasil run nyata):

```
constraint failed: UNIQUE constraint failed: links.code (2067)
*sqlite.Error
```

Store mengubahnya menjadi `ErrConflict`, lalu `WriteError` mengubahnya menjadi `409 conflict`. Handler tidak pernah melihat kata "UNIQUE".

### Redirect

Inti URL shortener hanya satu baris:

```go
http.Redirect(w, r, link.TargetURL, http.StatusFound) // 302
```

`http.Redirect` mengisi header `Location` dan, untuk GET, menulis body HTML kecil:

```
302 Location=https://example.com/halo body="<a href=\"https://example.com/halo\">Found</a>.\n\n"
```

Kenapa 302 dan bukan 301? Singkatnya: browser **menyimpan** 301 di cache-nya, sehingga kunjungan berikutnya tidak lewat server kita lagi, klik tidak terhitung, dan link tidak bisa diubah atau dihapus. Pembahasan lengkapnya di Pendalaman bagian 6.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Handler** | Kode yang menerima `*http.Request` dan menulis ke `http.ResponseWriter`. Lapisan paling luar. |
| **Service** | Lapisan aturan bisnis. Tidak tahu HTTP, tidak tahu SQL. |
| **Repository / Store** | Lapisan akses data. Menerjemahkan query dan error database ke tipe domain. |
| **Migrasi** | Perubahan skema database yang diberi nomor versi dan diterapkan berurutan. |
| **Idempotent** | Aman dijalankan berkali-kali; hasilnya sama dengan dijalankan sekali. |
| **Constraint** | Aturan yang ditegakkan database, misalnya `UNIQUE` atau `NOT NULL`. |
| **Pagination keyset** | Mengambil halaman berikutnya dengan "lanjutkan setelah id X", bukan "lewati N baris". |
| **Cursor** | Penanda posisi halaman yang dikirim ke klien. Opak: klien tidak boleh membaca isinya. |
| **Lost update** | Dua proses membaca nilai lama lalu menulis nilai baru, sehingga satu tulisan hilang. |
| **Batch** | Mengumpulkan banyak operasi kecil lalu menulisnya sekaligus. |
| **End-to-end test** | Test yang melewati semua lapisan sungguhan: HTTP → service → database. |
| **Dependency injection** | Memberikan dependency (DB, jam, generator) dari luar lewat parameter/field, bukan dibuat di dalam. |

### Cek pemahaman

**1.** Di lapisan mana sebaiknya aturan "alias kustom tidak boleh berupa kata tercadang seperti `admin`" ditulis? Kenapa bukan di handler?

<details><summary>Jawaban</summary>

Di **service**. Itu aturan bisnis yang berlaku bagaimanapun link dibuat: lewat HTTP, lewat CLI admin, atau lewat gRPC nanti. Kalau ditulis di handler, setiap pintu masuk baru harus menyalinnya, dan cepat atau lambat ada yang lupa.

</details>

**2.** `Store.GetByCode` mendapat `sql.ErrNoRows`. Apa yang harus dikembalikannya, dan kenapa tidak meneruskan `sql.ErrNoRows` apa adanya?

<details><summary>Jawaban</summary>

Kembalikan error yang membungkus `ErrNotFound` (misalnya `fmt.Errorf("kode %q: %w", code, ErrNotFound)`). Kalau `sql.ErrNoRows` bocor ke atas, service dan handler jadi bergantung pada `database/sql`, dan pemetaan ke 404 harus tahu detail storage. Lihat Modul 3 › Sentinel vs Custom Type, bagian error di batas lapisan.

</details>

**3.** Apa yang dikembalikan `ServeMux` untuk `DELETE /api/links` jika hanya ada route `GET /api/links` dan `POST /api/links`?

<details><summary>Jawaban</summary>

`405 Method Not Allowed` dengan header `Allow: GET, HEAD, POST`. Body-nya teks biasa `Method Not Allowed`, bukan JSON.

</details>

**4.** Handler list mengembalikan `{"items":null}` untuk user yang belum punya link. Di mana sebaiknya diperbaiki?

<details><summary>Jawaban</summary>

Di sumbernya: `Store.List` mengembalikan `[]Link{}`, bukan nil, dan handler membuat `make([]LinkResponse, len(items))` yang juga non-nil. Memperbaiki di frontend hanya menutupi masalah untuk satu klien.

</details>

**5.** Kenapa redirect URL shortener umumnya memakai 302, padahal 301 lebih "SEO friendly"?

<details><summary>Jawaban</summary>

Browser meng-cache 301 tanpa batas waktu yang jelas. Setelah itu kunjungan berikutnya langsung ke tujuan tanpa menyentuh server, jadi klik tidak terhitung, dan link yang dihapus atau diubah tetap mengarah ke tujuan lama di browser itu. 302 tidak di-cache secara default.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Lapisan: secukupnya, bukan sebanyak-banyaknya

Struktur yang kita pakai di tahap ini, dalam satu package:

```
internal/link/
├── store.go     // Store: SQL, Migrate
├── service.go   // Service: aturan bisnis
├── http.go      // NewHandler, WriteJSON, DecodeJSON
└── clicks.go    // ClickCounter
```

Di latihan semuanya ada di satu file `soal.go`, tapi pembagian tanggung jawabnya sama. Di Tahap 1 kita sudah membahas kenapa mulai dari struktur datar lebih sehat daripada folder `domain/usecase/repository/delivery` sejak hari pertama. Tahap ini menguji keputusan itu dengan kode nyata.

Aturan dependensi:

```
handler ──► service ──► store ──► *sql.DB
   │            │          │
   └────────────┴──────────┴──► tipe & error domain (pendukung.go)
```

- Panah hanya ke bawah. `Store` tidak pernah meng-import apa pun dari HTTP.
- Semua lapisan boleh memakai tipe domain (`Link`, `ErrNotFound`). Itulah "bahasa bersama" mereka.

### Apakah service layer selalu perlu?

Lihat handler di Soal 5. `POST /api/links` memanggil `svc.Create`, karena di sana ada aturan bisnis sungguhan: validasi, alias kustom, retry tabrakan kode. Tapi `GET /api/links` memanggil `svc.Store.List` **langsung**. Kenapa tidak membuat `Service.List` yang isinya hanya `return s.Store.List(...)`?

Karena method seperti itu adalah *pass-through*: tidak menambah aturan apa pun, hanya menambah satu file yang harus diubah setiap kali signature berubah. Ini kritik yang sama terhadap clean architecture berlebihan di Tahap 1. Tambahkan method service **ketika** ada aturan yang pantas ditaruh di sana (misalnya "user gratis hanya boleh melihat 100 link"), bukan sebelumnya.

### Interface: di sisi konsumen, ketika dibutuhkan

`Service` memegang `*Store` konkret, bukan interface `LinkRepository`. Sesuai Modul 2 › Desain Interface, interface didefinisikan oleh **konsumen** ketika ada lebih dari satu implementasi atau ketika test butuh pengganti. Di sini test memakai SQLite sungguhan (cepat, ada di `t.TempDir()`), jadi tidak ada alasan untuk interface. Dependency yang memang perlu diganti di test, yaitu jam dan generator kode, di-inject sebagai **fungsi**:

```go
type Service struct {
    Store       *Store
    NewCode     func() (string, error)
    Now         func() time.Time
    MaxAttempts int
}
```

Fungsi adalah "interface satu method" yang paling ringan. Di test kamu cukup menulis `Now: func() time.Time { return fixed }` (lihat Modul 9 › Test Double Tanpa Library Mock).

---

## 2. Migrasi skema

Skema database berubah seiring waktu. Migrasi adalah cara mencatat perubahan itu sebagai urutan langkah bernomor, sehingga database mana pun (laptop, CI, production) bisa dibawa ke versi yang sama.

```
Migrations[0]  → versi 1: CREATE TABLE users
Migrations[1]  → versi 2: CREATE TABLE links
Migrations[2]  → versi 3: CREATE INDEX links_owner_id

schema_migrations
┌─────────┐
│ version │   Migrate membaca MAX(version) = 1
├─────────┤   → jalankan Migrations[1] dan [2] saja
│    1    │
└─────────┘
```

Algoritmanya:

1. `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`.
2. Baca `MAX(version)`, anggap 0 jika kosong (`COALESCE`).
3. Untuk setiap migrasi berikutnya: buka transaksi, jalankan SQL migrasi, `INSERT` versinya, commit.

Kenapa satu transaksi per migrasi? Supaya tidak pernah ada keadaan "tabel sudah dibuat tapi versinya belum tercatat". Kalau itu terjadi, `Migrate` berikutnya menjalankan ulang `CREATE TABLE` dan gagal dengan `table already exists`. SQLite dan Postgres mendukung DDL di dalam transaksi. MySQL **tidak** (DDL melakukan commit implisit), jadi di MySQL migrasi harus ditulis ekstra hati-hati. Pola transaksinya sama dengan Modul 8 › Transaction Pattern.

### Aturan emas migrasi

- **Jangan pernah mengubah migrasi yang sudah dirilis.** Database production sudah menjalankan versi lama, dan `Migrate` tidak akan menjalankannya lagi. Perbaikan selalu berupa migrasi baru.
- **Migrasi harus kompatibel dengan versi aplikasi sebelumnya** saat rolling deploy. Menghapus kolom dilakukan dua langkah: rilis kode yang berhenti memakainya, baru rilis migrasi yang menghapusnya.
- **Beberapa instance yang start bersamaan** bisa menjalankan `Migrate` bersamaan. Di SQLite (satu file, satu server) ini jarang terjadi. Di Postgres, pakai advisory lock (`pg_advisory_lock`) atau jalankan migrasi sebagai langkah deploy terpisah (job/init container) sebelum aplikasi start.

Library seperti `golang-migrate` atau `goose` melakukan hal yang sama plus fitur tambahan (down migration, file `.sql` terpisah, embed). Untuk proyek kecil, 30 baris kode di atas sudah cukup dan tanpa dependency. Kamu bisa menyimpan migrasi sebagai file `.sql` dan memuatnya dengan `//go:embed migrations/*.sql`.

---

## 3. Repository: menerjemahkan dunia database

### Pemetaan error

| Dari database | Ke domain | Ke HTTP (lewat `WriteError`) |
|---|---|---|
| `sql.ErrNoRows` | `ErrNotFound` | 404 `not_found` |
| UNIQUE constraint | `ErrConflict` | 409 `conflict` |
| `RowsAffected() == 0` pada DELETE | `ErrNotFound` | 404 |
| error lain (koneksi putus, disk penuh) | diteruskan | 500 `internal` |

Selalu bungkus dengan `%w`, bukan `%v`, supaya `errors.Is` di atas tetap bekerja (Modul 3 › Wrapping, errors.Is/As & errors.Join).

### Mendeteksi UNIQUE: string vs tipe

Cara paling sederhana adalah mencocokkan pesan:

```go
if strings.Contains(err.Error(), "UNIQUE constraint failed") {
    return Link{}, fmt.Errorf("kode %q: %w", l.Code, ErrConflict)
}
```

Cara yang lebih kuat memakai tipe error driver:

```go
import (
    "modernc.org/sqlite"
    sqlite3 "modernc.org/sqlite/lib"
)

var se *sqlite.Error
if errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE { // 2067
    ...
}
```

Versi tipe tidak rusak kalau pesan error berubah di versi driver berikutnya, tapi membuat repository terikat ke satu driver. Di Postgres padanannya adalah `*pgconn.PgError` dengan `Code == "23505"`. Mana pun yang kamu pilih, letakkan **hanya di Store**.

### Jangan "cek dulu, lalu insert"

```go
// SALAH: race condition (TOCTOU)
if _, err := s.GetByCode(ctx, code); err == nil {
    return ErrConflict
}
s.insert(ctx, link) // request lain bisa menyelip di antara dua baris ini
```

Dua request dengan alias `promo` yang datang hampir bersamaan bisa sama-sama lolos pengecekan. Yang menjamin keunikan hanya **constraint di database**. Jadi langsung `INSERT`, lalu terjemahkan error-nya. Prinsip yang sama berlaku untuk otorisasi di `Delete`:

```sql
DELETE FROM links WHERE code = ? AND owner_id = ?
```

Satu query, tidak ada celah antara "cek pemilik" dan "hapus". Kalau `RowsAffected` 0, kita tidak tahu (dan tidak perlu tahu) apakah link-nya tidak ada atau milik orang lain. Keduanya dijawab 404, sehingga penyerang tidak bisa menebak kode milik orang lain. Topik ini dibahas lebih dalam di Tahap 3 (IDOR).

### Waktu di database

SQLite tidak punya tipe waktu asli. Pilihannya TEXT (ISO 8601) atau INTEGER. Skema kita memakai **unix nanodetik** (`INTEGER`):

- Urutan numerik sama dengan urutan waktu, jadi `ORDER BY created_at` benar.
- Presisi nanodetik tidak hilang, jadi `got.CreatedAt.Equal(want)` di test berhasil.
- Dibaca kembali dengan `time.Unix(0, n).UTC()`. Selalu kembalikan UTC dari storage dan konversi ke zona waktu pengguna di lapisan presentasi.

Rentang `int64` nanodetik berakhir di tahun 2262. Untuk URL shortener, itu cukup.

---

## 4. Service: aturan bisnis dan retry tabrakan kode

`Service.Create` melakukan tiga hal secara berurutan:

1. **Validasi semua field sekaligus.** Pengguna yang salah mengisi URL **dan** alias harus melihat dua pesan error sekaligus, bukan satu per satu. Karena itu error dikumpulkan dalam satu `*ValidationError{Fields: ...}`.
2. **Normalisasi.** URL yang disimpan adalah hasil `ValidateTargetURL` (scheme dan host lowercase, spasi dibuang). Data di database selalu dalam bentuk kanonis.
3. **Pembuatan kode dengan retry.**

### Seberapa sering kode acak bentrok?

Kode 7 karakter base62 punya `62^7 = 3.521.614.606.208` kemungkinan. Jika sudah ada 10 juta link, peluang satu kode baru bentrok kira-kira `10^7 / 3,5×10^12 ≈ 0,0003%`. Kecil, tapi bukan nol, dan di sistem yang melayani jutaan request per hari "jarang" berarti "pasti terjadi". Karena itu:

```go
for range attempts {
    l.Code, err = s.NewCode()
    if err != nil {
        return Link{}, err
    }
    created, err := s.Store.Create(ctx, l)
    if !errors.Is(err, ErrConflict) {
        return created, err // sukses, atau error lain yang tidak perlu di-retry
    }
}
return Link{}, fmt.Errorf("%w setelah %d percobaan", ErrCodeSpaceExhausted, attempts)
```

Perhatikan tiga keputusan desain:

- **Alias kustom tidak di-retry.** Pengguna meminta `promo` secara spesifik. Memberinya `promo2` diam-diam adalah kejutan yang buruk. Kembalikan `ErrConflict` (409) dan biarkan pengguna memilih.
- **Habis percobaan bukan 409.** Gagal 5 kali berturut-turut berarti ruang kode hampir penuh atau generator rusak. Itu masalah server, jadi `ErrCodeSpaceExhausted` dipetakan ke 500 (dan sebaiknya memicu alert). Mengembalikan 409 akan menyuruh klien mengulang request yang tidak akan pernah berhasil.
- **Hanya `ErrConflict` yang di-retry.** Error koneksi database tidak menjadi lebih baik dengan kode baru. Retry untuk error transient adalah urusan lain (Modul 13 › Retry, Backoff & Jitter).

Alternatif tanpa retry adalah membuat kode dari ID auto-increment (`base62(id)`). Tidak pernah bentrok, tapi kodenya bisa ditebak berurutan (`/1a`, `/1b`, ...), sehingga orang bisa menjelajah semua link. Untuk layanan yang link-nya bisa berisi dokumen privat, kode acak lebih aman.

---

## 5. Lapisan HTTP

### Pattern dan presedensi

```go
mux.HandleFunc("POST /api/links", ...)
mux.HandleFunc("GET /api/links", ...)
mux.HandleFunc("GET /api/links/{code}", ...)
mux.HandleFunc("DELETE /api/links/{code}", ...)
mux.HandleFunc("GET /{code}", ...)
```

Bagaimana dengan `GET /api`? Ia cocok dengan `GET /{code}` (satu segmen), lalu `GetByCode("api")` mengembalikan 404. Inilah alasan Tahap 1 melarang alias kustom berupa kata tercadang seperti `api`, `healthz`, `admin`: kalau seseorang berhasil membuat link `/healthz`, health check load balancer akan diarahkan ke situs orang lain. Aturan presedensi lengkapnya ada di Modul 6 › Handler, ServeMux & Pattern Routing, bagian "yang paling spesifik menang".

Pattern `GET` juga otomatis melayani `HEAD`. Untuk redirect ini tidak masalah, tapi perhatikan efek sampingnya: crawler yang mengirim `HEAD` juga akan memicu `onClick`. Jika analitik harus akurat, hitung klik hanya untuk `r.Method == http.MethodGet`.

### Satu tempat untuk error

Setiap handler punya bentuk yang sama:

```go
uid, err := owner(r)
if err != nil {
    WriteError(w, err)
    return
}
```

Godaan untuk menulis `http.Error(w, "not found", 404)` di satu tempat dan `w.WriteHeader(404)` di tempat lain sangat besar. Hasilnya, klien menerima tiga bentuk error berbeda dari satu API. Dengan `WriteError` sebagai satu-satunya jalur:

- Bentuk JSON error selalu `{"error":{"code":...,"message":...}}`.
- Error yang tidak dikenal selalu menjadi 500 dengan pesan generik. Pesan asli (`no such table: links`, path file, query) **tidak bocor** ke klien. Pesan itu seharusnya dicatat di log, yang akan kita tambahkan di Tahap 3 (Modul 11 › log/slog).

### WriteJSON: encode dulu, tulis kemudian

Kalau `WriteJSON` memakai `json.NewEncoder(w).Encode(v)` langsung setelah `WriteHeader(200)`, lalu encoding gagal di tengah (misalnya ada `chan` atau `math.Inf` di dalam struct), klien menerima status 200 dengan body setengah jadi, dan pemanggil tidak bisa lagi mengirim 500. `json.Marshal` ke memori dulu menghindari ini. Biayanya satu alokasi buffer, yang tidak berarti untuk respons API berukuran kecil. Untuk respons sangat besar, streaming encoder lebih tepat (Modul 7 › JSON: Streaming).

### DecodeJSON: ketat di pintu masuk

```go
func DecodeJSON(r *http.Request, dst any) error {
    mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
    if err != nil || mt != "application/json" {
        return invalid("body", "Content-Type harus application/json")
    }
    dec := json.NewDecoder(r.Body)
    dec.DisallowUnknownFields()
    if err := dec.Decode(dst); err != nil {
        return invalid("body", "JSON tidak valid: "+err.Error())
    }
    if err := dec.Decode(&struct{}{}); err != io.EOF {
        return invalid("body", "body harus berisi satu objek JSON")
    }
    return nil
}
```

Pesan error dari decoder (hasil run nyata):

```
json: unknown field "admin"
EOF
json: cannot unmarshal number into Go struct field .url of type string
```

Kenapa seketat ini?

- **Content-Type** dicek karena form HTML biasa bisa mengirim POST lintas situs tanpa preflight CORS. Mewajibkan `application/json` adalah salah satu lapisan pertahanan CSRF (Modul 12 › SQL Injection, XSS, CSRF & SSRF).
- **Field tak dikenal ditolak** supaya typo seperti `{"URL": ...}` atau `{"cod": "promo"}` langsung terlihat, bukan diam-diam diabaikan.
- **Data setelah objek pertama ditolak.** Cek dengan `Decode` kedua yang harus menghasilkan `io.EOF`. `dec.More()` saja tidak cukup: untuk `{"url":"x"}}` ia mengembalikan false karena `}` dianggap penutup.

Satu hal yang sengaja belum ada: batas ukuran body. Tanpa `http.MaxBytesReader`, klien bisa mengirim body 10 GB. Ini ditambahkan di Tahap 3 bersama hardening lainnya.

### Owner sementara: X-User-ID

Di tahap ini, owner dibaca dari header `X-User-ID`. **Ini bukan autentikasi**: siapa pun bisa mengirim header itu. Kita memakainya supaya handler, service, dan store sudah berbentuk final (`ownerID int64` mengalir dari atas ke bawah), sehingga di Tahap 3 yang perlu diganti hanya fungsi `owner(r)` menjadi "ambil user ID dari context yang diisi middleware auth". Jangan pernah men-deploy versi ini ke internet.

---

## 6. Redirect: 301, 302, 307, atau 308?

| Status | Nama | Browser meng-cache? | Method dipertahankan? |
|---|---|---|---|
| 301 | Moved Permanently | Ya, secara default | Tidak (POST boleh berubah jadi GET) |
| 302 | Found | Tidak, kecuali ada `Cache-Control`/`Expires` | Tidak (dalam praktik POST → GET) |
| 307 | Temporary Redirect | Tidak, kecuali ada header cache | **Ya** |
| 308 | Permanent Redirect | Ya, secara default | **Ya** |

Output `http.Redirect` untuk keempatnya (GET, hasil run nyata):

```
301 Location=https://example.com/halo body="<a href=\"https://example.com/halo\">Moved Permanently</a>.\n\n"
302 Location=https://example.com/halo body="<a href=\"https://example.com/halo\">Found</a>.\n\n"
307 Location=https://example.com/halo body="<a href=\"https://example.com/halo\">Temporary Redirect</a>.\n\n"
308 Location=https://example.com/halo body="<a href=\"https://example.com/halo\">Permanent Redirect</a>.\n\n"
```

Cara memilih:

- **Apakah tujuan bisa berubah, atau link bisa dihapus?** Jika ya, jangan 301/308. Cache 301 di browser tidak bisa kamu tarik kembali. Pengguna yang pernah membuka link itu akan terus diarahkan ke tujuan lama, bahkan setelah link dihapus karena phishing.
- **Apakah klik perlu dihitung?** Redirect yang di-cache tidak pernah sampai ke server.
- **Apakah method harus dipertahankan?** Hanya relevan untuk redirect POST/PUT, misalnya API yang pindah alamat. Link pendek selalu dibuka dengan GET, jadi perbedaan 302 dan 307 praktis tidak terasa. 302 dipilih karena paling dikenal oleh semua klien.

Beberapa layanan besar memakai 301 untuk menghemat beban server dan mendapat sinyal SEO. Itu pilihan yang sah selama kamu menerima konsekuensinya. Ada juga jalan tengah: 301 dengan `Cache-Control: max-age=300`, sehingga cache browser kedaluwarsa dalam 5 menit.

### Open redirect?

URL shortener pada dasarnya adalah *open redirect by design*: ia mengarahkan ke URL mana pun. Yang membuatnya aman adalah tujuannya **disimpan dan divalidasi** saat pembuatan (scheme hanya http/https, tanpa userinfo seperti `https://bank.com@evil.com`), bukan diambil dari query string saat redirect. Jangan pernah membuat endpoint seperti `/go?to=...` yang me-redirect ke parameter mentah.

---

## 7. Pagination keyset dengan cursor opak

### Masalah OFFSET

```sql
SELECT ... FROM links WHERE owner_id = ? ORDER BY id DESC LIMIT 20 OFFSET 10000
```

Ada dua masalah:

1. **Lambat di halaman jauh.** Database tetap harus berjalan melewati 10.000 baris untuk membuangnya.
2. **Tidak stabil.** Jika link baru dibuat saat pengguna berada di halaman 1, semua baris bergeser satu. Halaman 2 akan menampilkan lagi item terakhir halaman 1 (duplikat). Kalau ada yang dihapus, satu item terlewat.

### Keyset: "lanjutkan setelah id X"

```sql
SELECT ... FROM links WHERE owner_id = ? AND id < ? ORDER BY id DESC LIMIT ?
```

```
id:  30 29 28 27 26 │ 25 24 23 22 21 │ 20 19 ...
     └─ halaman 1 ─┘   └─ halaman 2 ─┘
                  cursor = "setelah 26"
link baru id 31 masuk → tidak mengubah apa pun untuk "id < 26"
```

Dengan index `(owner_id, id)`, SQLite langsung melompat ke posisinya. `EXPLAIN QUERY PLAN` untuk kedua query (hasil run nyata):

```
SEARCH links USING INDEX links_owner_id (owner_id=? AND id<?)
--
SEARCH links USING INDEX links_owner_id (owner_id=?)
--
```

Query keyset memakai kedua kolom index untuk mencari titik mulai. Query OFFSET hanya memakai `owner_id`, lalu berjalan dan membuang 10.000 baris.

### Trik limit+1

Bagaimana tahu masih ada halaman berikutnya tanpa query `COUNT(*)`? Ambil `limit+1` baris. Kalau yang kembali lebih dari `limit`, potong satu dan buat cursor dari item terakhir yang **dikirim**:

```go
if len(items) > limit {
    items = items[:limit]
    next = EncodeCursor(items[limit-1].ID)
}
```

Tanpa trik ini, user dengan tepat 20 link dan `limit=20` akan menerima `next_cursor` yang menuju halaman kosong. Test Soal 2 memeriksa kasus ini.

### Kenapa cursor harus opak?

```go
base64.RawURLEncoding.EncodeToString([]byte("id:42")) // "aWQ6NDI"
```

Kalau cursor-nya hanya `42`, klien akan mulai membuat cursor sendiri (`?cursor=1000`), dan kamu tidak bisa lagi mengganti urutan (misalnya ke `created_at, id`) tanpa merusak klien. Dengan cursor opak, isinya adalah urusan server. Base64 **bukan** enkripsi; ia hanya memberi sinyal "jangan dibaca". Kalau isi cursor sensitif atau tidak boleh dipalsukan, tandatangani dengan HMAC (Modul 12 › Session vs JWT). `RawURLEncoding` dipilih supaya tidak ada `+`, `/`, atau `=` yang harus di-escape di query string.

Cursor yang rusak adalah **input pengguna yang tidak valid**, jadi hasilnya 400 (`*ValidationError`), bukan 500.

---

## 8. Menghitung klik

Setiap redirect harus menambah `clicks`. Kelihatannya sepele, tapi ada tiga cara salah dan dua cara benar.

### Salah: baca, tambah, tulis

```go
var n int
db.QueryRow(`SELECT clicks FROM links WHERE code='a'`).Scan(&n)
db.Exec(`UPDATE links SET clicks = ? WHERE code='a'`, n+1)
```

Dijalankan oleh 100 goroutine bersamaan, dibandingkan `UPDATE ... SET clicks = clicks + 1` (SQLite file, `SetMaxOpenConns(1)`, tiga kali run nyata):

```
baca-lalu-tulis: 5
clicks = clicks + 1: 100
baca-lalu-tulis: 4
clicks = clicks + 1: 100
baca-lalu-tulis: 4
clicks = clicks + 1: 100
```

Ini *lost update* klasik (Modul 8 › Transaction Pattern & Isolation Level). Banyak goroutine membaca nilai yang sama sebelum ada yang menulis. `clicks = clicks + 1` aman karena baca dan tulis terjadi di dalam satu statement atomik.

### Benar tapi mahal: UPDATE per klik

`UPDATE links SET clicks = clicks + 1 WHERE code = ?` di setiap redirect sudah benar. Masalahnya performa: redirect adalah endpoint terpanas, dan sekarang setiap redirect menunggu satu **tulisan** ke database. Di SQLite, semua tulisan antre di satu writer lock. Link yang viral (ribuan klik per detik ke satu baris) akan menjadi bottleneck.

### Benar dan murah: kumpulkan di memori, tulis per batch

```
redirect ──► Inc("abc")  ── map["abc"]++ (di bawah mutex, ~puluhan ns)
redirect ──► Inc("abc")
redirect ──► Inc("xyz")
                │
          setiap 1 detik
                ▼
     Flush: swap map → BEGIN
                        UPDATE ... clicks = clicks + 2 WHERE code='abc'
                        UPDATE ... clicks = clicks + 1 WHERE code='xyz'
                       COMMIT
```

Ribuan klik ke satu link menjadi **satu** UPDATE per detik. Detail implementasinya:

- **Swap, jangan tahan lock saat query.** Ambil map lama dan ganti dengan map baru di bawah lock, lalu lepaskan lock sebelum menyentuh database. Kalau lock ditahan selama transaksi, setiap redirect ikut menunggu disk (Modul 4 › sync: Mutex).
- **Satu transaksi.** Semua UPDATE berhasil atau gagal bersama. Di SQLite ini juga jauh lebih cepat karena hanya ada satu fsync.
- **Gagal → kembalikan ke antrian.** Jika transaksi gagal, jumlahkan kembali batch ke map (yang mungkin sudah berisi klik baru). Data tidak hilang dan akan dicoba lagi di flush berikutnya.
- **Flush terakhir saat shutdown.** Saat `ctx` dibatalkan, `Run` melakukan satu flush terakhir. Context-nya harus **tidak ikut ter-cancel**, karena `ctx` yang sudah selesai akan membuat `BeginTx` langsung gagal. Pakai `context.WithoutCancel(ctx)` ditambah timeout (Modul 5 › Cancel Propagation & Context Tree).

Trade-off yang harus kamu terima secara sadar: jika proses mati mendadak (OOM, `kill -9`), klik sejak flush terakhir hilang. Untuk statistik klik, kehilangan maksimal 1 detik data biasanya bisa diterima. Untuk saldo uang, tidak bisa.

### Alternatif: atomic per kode

Alih-alih mutex + map, kamu bisa memakai `sync.Map` berisi `*atomic.Int64` per kode, sehingga `Inc` pada kode yang sudah ada tidak memakai lock sama sekali (Modul 4 › sync & atomic). Tapi `Flush` jadi lebih rumit: kamu harus `Swap(0)` setiap counter dan memutuskan kapan entri dihapus dari map. Ukur dulu sebelum memilih yang lebih rumit. Mutex tanpa kontensi berat hanya butuh puluhan nanodetik, jauh lebih kecil daripada biaya satu request HTTP.

Untuk skala yang lebih besar lagi, klik dikirim sebagai event ke antrian (Kafka, NATS, atau tabel `click_events`) dan diagregasi oleh proses terpisah. Itu juga memberi data per waktu, per negara, per referrer. Untuk Linkpendek, batch di memori sudah cukup.

---

## 9. Test end-to-end

```go
func schemaDB(t *testing.T) *sql.DB {
    dsn := filepath.Join(t.TempDir(), "linkpendek.db") + "?_pragma=busy_timeout(5000)"
    db, err := sql.Open("sqlite", dsn)
    if err != nil {
        t.Fatal(err)
    }
    t.Cleanup(func() { db.Close() })
    for _, m := range Migrations {
        if _, err := db.Exec(m); err != nil {
            t.Fatal(err)
        }
    }
    return db
}
```

- **File di `t.TempDir()`, bukan `:memory:`.** Database `:memory:` biasa adalah milik **satu koneksi**. `database/sql` membuka beberapa koneksi, dan koneksi kedua melihat database kosong yang berbeda. File sementara menghindari jebakan ini dan dihapus otomatis setelah test selesai (Modul 8 › Testing dengan Database Asli).
- **`busy_timeout`** membuat SQLite menunggu lock alih-alih langsung mengembalikan `database is locked` saat dua koneksi menulis berdekatan.
- **Jam dan generator deterministik.** `Now` mengembalikan waktu tetap dan `NewCode` mengembalikan `k000001`, `k000002`, dan seterusnya, sehingga test bisa memeriksa `short_url` secara persis.

Test handler memakai `httptest.NewRecorder()` dan memanggil `h.ServeHTTP` langsung. Tidak ada port yang dibuka, tapi semua lapisan dari mux sampai SQLite dijalankan sungguhan (Modul 6 › Testing Handler dengan httptest). Ini memberi kepercayaan jauh lebih besar daripada unit test dengan mock untuk setiap lapisan, dan tetap selesai dalam hitungan milidetik.

### Merakit semuanya

Di `main` (versi lengkapnya di Tahap 4), dependency dirakit secara manual, tanpa framework DI:

```go
db, err := sql.Open("sqlite", cfg.DBPath+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
if err != nil {
    return err
}
defer db.Close()
if err := Migrate(ctx, db); err != nil {
    return err
}

clicks := NewClickCounter(db)
go clicks.Run(ctx, time.Second)

svc := &Service{
    Store:   NewStore(db),
    NewCode: func() (string, error) { return GenerateCode(rand.Reader, cfg.CodeLength) },
    Now:     time.Now,
}
handler := NewHandler(svc, cfg.BaseURL, clicks.Inc)
```

Seluruh grafik dependency terlihat dalam 15 baris. Itulah alasan Go jarang memakai container DI: kodenya cukup pendek untuk dibaca, dan compiler sudah memeriksa semua tipenya.

---

## 10. Jebakan production

- **`rows.Close()` lupa** di `List`. Koneksi tidak kembali ke pool, dan setelah beberapa ratus request semua query menunggu selamanya (Modul 8 › Connection Pool).
- **`rows.Err()` tidak dicek.** Error di tengah iterasi (koneksi putus) membuat halaman terpotong diam-diam.
- **`clicks.Inc` dipanggil sebelum lookup berhasil.** Kode yang tidak ada (scanner bot yang mencoba `/wp-admin`) mengisi map dengan jutaan kunci sampah. Panggil `onClick` hanya setelah redirect sukses.
- **Membocorkan `err.Error()` ke klien** di cabang 500. Pesan seperti `no such column: owner_id` memberi tahu penyerang skema database-mu.
- **`ORDER BY created_at` untuk keyset.** Dua link bisa punya timestamp sama, sehingga cursor `created_at < X` melewatkan salah satunya. Pakai kolom unik (`id`), atau pasangan `(created_at, id)`.
- **SQLite tanpa WAL di production.** Mode journal default membuat pembaca terblokir saat ada penulis. `journal_mode(WAL)` mengizinkan banyak pembaca bersamaan dengan satu penulis.
- **Redirect 301 lalu ingin menghapus link phishing.** Browser korban yang pernah membukanya tetap diarahkan ke situs phishing itu.

---

## 11. Checklist best practice

1. Handler hanya menerjemahkan HTTP ↔ domain. Aturan bisnis di service, SQL di store.
2. Store menerjemahkan **semua** error database ke error domain dengan `%w`.
3. Keunikan dan kepemilikan ditegakkan oleh query/constraint, bukan "cek dulu lalu tulis".
4. Satu jalur error (`WriteError`), satu bentuk JSON error, tanpa membocorkan error internal.
5. `WriteJSON` meng-encode ke memori dulu, baru menulis header dan status.
6. `DecodeJSON` ketat: Content-Type, field tak dikenal, satu objek saja.
7. Migrasi bernomor, satu transaksi per migrasi, tidak pernah diubah setelah rilis.
8. Pagination keyset dengan cursor opak dan trik limit+1. Respons list selalu `[]`, bukan `null`.
9. Redirect 302 kecuali kamu sadar dan menerima konsekuensi cache 301.
10. Klik dihitung secara atomik di database, idealnya per batch, dengan flush terakhir saat shutdown.
11. Jam, generator acak, dan DB di-inject, sehingga test end-to-end deterministik.

---

## Ringkasan

- Handler, service, dan store memisahkan **protokol**, **aturan**, dan **penyimpanan**. Tambahkan lapisan hanya bila ada isinya; method service pass-through tidak perlu.
- Migrasi idempotent: tabel `schema_migrations`, `MAX(version)`, satu transaksi per migrasi.
- Store memetakan `sql.ErrNoRows` → `ErrNotFound` dan UNIQUE → `ErrConflict`. Keunikan dijamin constraint, bukan pengecekan di aplikasi.
- Service memvalidasi semua field sekaligus, menormalisasi URL, dan me-retry hanya tabrakan kode acak. Habis percobaan adalah 500, bukan 409.
- `ServeMux` Go 1.22+ menangani method, wildcard `{code}`, 405, dan HEAD. Kata tercadang mencegah alias menimpa route sistem.
- 302 untuk link pendek karena 301 di-cache browser tanpa bisa ditarik kembali.
- Keyset pagination stabil dan cepat. Cursor opak membebaskan server mengubah implementasinya.
- Klik dihitung dengan `clicks = clicks + n` dalam satu transaksi per batch. Swap map, kembalikan saat gagal, dan flush terakhir dengan `context.WithoutCancel`.
- Test end-to-end dengan `httptest` dan SQLite di `t.TempDir()` cepat, deterministik, dan menguji kode sungguhan.

Lanjut ke tab **Latihan**. Di Tahap 3, header `X-User-ID` akan diganti dengan autentikasi sungguhan, ditambah rate limit dan observability.

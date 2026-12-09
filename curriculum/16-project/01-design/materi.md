# Desain & Struktur Proyek

Selamat datang di Proyek Akhir. Di empat tahap berikutnya kamu membangun satu layanan web utuh bernama **Linkpendek**: URL shortener dengan akun pengguna. Pengguna mendaftar, login, membuat link pendek (`https://lnk.example/aZ3k9Qx` → URL panjang), melihat daftar link miliknya beserta jumlah klik, dan menghapusnya. Siapa pun yang membuka link pendek akan di-redirect ke URL tujuan.

Domainnya sengaja kecil supaya perhatianmu tertuju ke hal yang membedakan proyek "jalan di laptop" dari layanan yang layak production: kontrak API yang jelas, validasi yang benar, storage yang konsisten, auth, rate limit, observability, dan shutdown yang rapi. Hampir semua bahan sudah kamu pelajari di Modul 1–15. Proyek ini merangkainya.

| Tahap | Isi | Rujukan utama |
|---|---|---|
| **1. Desain** (topik ini) | kebutuhan, kontrak API, struktur folder, domain & validasi, config, DI | Modul 2, 3, 12 |
| 2. Core | SQLite + migrasi, service, handler ServeMux, redirect, pagination | Modul 6, 7, 8 |
| 3. Hardening | bcrypt, token, IDOR, rate limit, slog, metrik, recover | Modul 6, 11, 12, 13 |
| 4. Ship | graceful shutdown, health, Docker, CI, go-live | Modul 5, 6, 10 |

Setiap tahap adalah package mandiri yang bisa dites sendiri. Kode jadi dari tahap sebelumnya disediakan di `pendukung.go`, jadi kalau kamu macet di satu tahap, kamu tetap bisa lanjut ke tahap berikutnya.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menuliskan kebutuhan sebuah layanan menjadi daftar endpoint, status code, dan bentuk JSON error yang konsisten.
- **(Dasar)** Menyusun folder proyek Go yang wajar: mulai flat, pakai `cmd/` dan `internal/` ketika memang perlu.
- **(Dasar)** Memvalidasi URL dengan `net/url` tanpa tertipu oleh hal-hal yang diterima parser.
- Membuat kode pendek acak yang aman dan tanpa bias modulo, dan menghitung peluang tabrakannya.
- Mendesain error domain yang dipetakan ke HTTP di satu tempat, tanpa membocorkan detail internal.
- Memuat konfigurasi dari environment dengan validasi fail-fast yang melaporkan semua masalah sekaligus.
- Merakit dependency secara manual di `main`, dan membuat `main` itu sendiri bisa dites.
- Mengenali tanda "clean architecture berlebihan" dan tahu kapan sebuah lapisan memang perlu.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: denah sebelum batu bata

Tukang yang baik tidak langsung memasang batu bata. Ia membuat **denah** dulu: berapa kamar, di mana pintunya, ke mana pipa air mengalir. Denah murah diubah. Tembok yang sudah berdiri mahal dibongkar.

Di proyek web, "denah"-nya adalah tiga hal:

1. **Kontrak API**: endpoint apa saja, menerima apa, mengembalikan apa, dan status code apa saat gagal. Ini janji ke frontend dan klien lain. Sekali dipakai orang, sulit diubah.
2. **Model domain**: data inti (Link, User) beserta aturan yang *selalu* harus benar (URL valid, kode unik, link punya pemilik).
3. **Kerangka proyek**: folder, package, dan cara komponen dirakit.

Topik ini mengerjakan denah itu, plus fondasi yang dipakai semua tahap berikutnya: validasi, generator kode, error, dan konfigurasi.

### Apa yang kita bangun

Kebutuhan Linkpendek, ditulis sebagai cerita pengguna:

- Sebagai **pengunjung**, saya membuka `https://lnk.example/aZ3k9Qx` dan langsung diarahkan ke URL aslinya.
- Sebagai **pengguna baru**, saya mendaftar dengan email dan password.
- Sebagai **pengguna**, saya membuat link pendek dari URL panjang, opsional dengan alias sendiri (`/promo-2026`).
- Sebagai **pengguna**, saya melihat daftar link milik saya beserta jumlah kliknya, halaman demi halaman.
- Sebagai **pengguna**, saya menghapus link milik saya, dan **tidak bisa** melihat atau menghapus link milik orang lain.

Sama pentingnya, tulis juga yang **tidak** dibangun (non-goals): tidak ada dashboard analitik per negara, tidak ada custom domain, tidak ada tim/organisasi. Daftar non-goals mencegah proyek membengkak.

### Kontrak API

| Method & path | Sukses | Error yang mungkin |
|---|---|---|
| `POST /api/register` `{email,password}` | 201 `{id,email}` | 400, 409, 413 |
| `POST /api/login` `{email,password}` | 200 `{token}` + cookie | 400, 401 |
| `POST /api/links` `{url,code?}` | 201 link | 400, 401, 409, 413, 429 |
| `GET /api/links?limit=&cursor=` | 200 `{items,next_cursor}` | 400, 401 |
| `GET /api/links/{code}` | 200 link | 401, 404 |
| `DELETE /api/links/{code}` | 204 | 401, 404 |
| `GET /{code}` | 302 + header `Location` | 404 |
| `GET /healthz`, `GET /readyz` | 200 | 503 |

Ringkasan status code yang dipakai:

| Kode | Arti di Linkpendek |
|---|---|
| 200 / 201 / 204 | sukses / resource dibuat / sukses tanpa body |
| 302 | redirect ke URL tujuan |
| 400 | input tidak valid (JSON rusak, URL salah, alias tidak sah) |
| 401 | belum login atau token tidak valid |
| 404 | tidak ada, **atau** ada tapi bukan milikmu (alasannya di tahap 3) |
| 409 | alias atau email sudah dipakai |
| 413 | body terlalu besar |
| 429 | terlalu banyak request |
| 500 | bug atau gangguan di server |

### Satu bentuk JSON untuk semua error

Klien API paling benci kalau setiap endpoint punya format error sendiri. Tetapkan satu bentuk dan pakai di mana-mana:

```go
type ErrorBody struct {
    Code    string            `json:"code"`             // stabil, untuk dibaca program
    Message string            `json:"message"`          // untuk dibaca manusia
    Fields  map[string]string `json:"fields,omitempty"` // detail per field (validasi)
}
type ErrorResponse struct {
    Error ErrorBody `json:"error"`
}

json.NewEncoder(os.Stdout).Encode(ErrorResponse{ErrorBody{"validation_failed", "input tidak valid",
    map[string]string{"url": "scheme harus http atau https"}}})
json.NewEncoder(os.Stdout).Encode(ErrorResponse{ErrorBody{"not_found", "tidak ditemukan", nil}})
```

Output:

```
{"error":{"code":"validation_failed","message":"input tidak valid","fields":{"url":"scheme harus http atau https"}}}
{"error":{"code":"not_found","message":"tidak ditemukan"}}
```

Frontend cukup memeriksa `error.code` untuk logika, menampilkan `error.message` ke pengguna, dan menempelkan `error.fields` di samping input form yang salah.

### Struktur folder: mulai sederhana

Proyek Go **tidak butuh** sepuluh folder di hari pertama. Struktur yang wajar untuk Linkpendek di awal:

```
linkpendek/
├── go.mod
├── main.go        // baca config, rakit dependency, jalankan server
├── link.go        // tipe Link + validasi
├── store.go       // akses database
├── handler.go     // HTTP handler
└── link_test.go
```

Saat proyek tumbuh (ada auth, ada CLI tambahan, file mulai ratusan baris), barulah dipecah:

```
linkpendek/
├── go.mod
├── cmd/linkpendek/main.go   // hanya wiring
└── internal/
    ├── link/                // domain + aturan + storage link
    ├── auth/                // user, password, token (tahap 3)
    └── httpapi/             // handler, middleware, pemetaan error
```

Dua folder yang punya makna khusus:

- **`cmd/<nama>/`** berisi `package main` untuk setiap program yang bisa di-build. Satu repo bisa punya beberapa (server, tool migrasi).
- **`internal/`** dijaga oleh **compiler**: package di dalamnya hanya boleh di-import oleh kode di dalam folder induknya. Ini cara gratis untuk berkata "ini bukan API publik".

### Validasi URL: parser itu murah hati

Insting pertama: "pakai `url.Parse`, kalau tidak error berarti valid". Lihat apa yang diterima `url.Parse`:

```go
for _, s := range []string{
    "https://go.dev/doc?x=1",
    "example.com",
    "javascript:alert(1)",
    "https://bank.example@evil.example/login",
    "HTTPS://Go.DEV/Doc",
    "http://[::1",
} {
    u, err := url.Parse(s)
    if err != nil {
        fmt.Printf("%-42q err=%v\n", s, err)
        continue
    }
    fmt.Printf("%-42q scheme=%q host=%q user=%q path=%q\n", s, u.Scheme, u.Host, u.User.String(), u.Path)
}
```

Output:

```
"https://go.dev/doc?x=1"                   scheme="https" host="go.dev" user="" path="/doc"
"example.com"                              scheme="" host="" user="" path="example.com"
"javascript:alert(1)"                      scheme="javascript" host="" user="" path=""
"https://bank.example@evil.example/login"  scheme="https" host="evil.example" user="bank.example" path="/login"
"HTTPS://Go.DEV/Doc"                       scheme="https" host="Go.DEV" user="" path="/Doc"
"http://[::1"                              err=parse "http://[::1": missing ']' in host
```

Hanya satu yang error. Padahal:

- `example.com` tanpa scheme dianggap **path relatif**. Redirect ke sana akan mengarah ke `https://lnk.example/example.com`.
- `javascript:alert(1)` adalah URL sah, dan di beberapa konteks bisa mengeksekusi skrip.
- `https://bank.example@evil.example/login` **terlihat** seperti ke `bank.example`, padahal host-nya `evil.example`. Bagian sebelum `@` adalah *userinfo*. Ini trik phishing klasik, dan URL shortener adalah alat favorit untuk menyamarkannya.

Jadi `url.Parse` hanya langkah pertama. Setelah itu periksa scheme, host, dan userinfo secara eksplisit. Perhatikan juga bahwa `url.Parse` sudah menurunkan scheme ke huruf kecil, tapi **tidak** host-nya.

### Konfigurasi dari environment

Aplikasi yang di-deploy ke container biasanya dikonfigurasi lewat environment variable. Go menyediakan dua fungsi:

```go
fmt.Println(os.Getenv("TIDAK_ADA") == "")
v, ok := os.LookupEnv("TIDAK_ADA")
fmt.Printf("%q %v\n", v, ok)
```

Output:

```
true
"" false
```

`Getenv` tidak bisa membedakan "tidak diset" dari "diset kosong". `LookupEnv` bisa. Di Linkpendek kita sengaja memperlakukan nilai kosong sama dengan tidak diset, karena orchestrator (Docker Compose, Kubernetes) sering mengisi variabel dengan string kosong.

Aturan penting: **validasi semua konfigurasi saat start**. Lebih baik aplikasi menolak menyala dengan pesan jelas daripada menyala lalu gagal di request ke-1000 karena `SECRET` kosong.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Kontrak API** | Kesepakatan tentang endpoint, input, output, dan status code. Klien bergantung padanya. |
| **Domain model** | Tipe data inti bisnis (Link, User) beserta aturan yang selalu harus benar. |
| **Invariant** | Aturan yang tidak boleh dilanggar, misalnya "setiap Link punya OwnerID > 0". |
| **Validasi** | Memeriksa input dari luar sebelum dipakai. |
| **Normalisasi** | Mengubah input ke bentuk standar (mis. host huruf kecil) supaya perbandingan konsisten. |
| **Sentinel error** | Variabel error yang dibandingkan dengan `errors.Is`, mis. `ErrNotFound`. |
| **Base62** | Representasi memakai 62 karakter `0-9A-Za-z`. Aman di URL tanpa escape. |
| **Bias modulo** | Ketidakmerataan hasil saat angka acak dipetakan dengan `%` ke rentang yang tidak habis membagi. |
| **Rejection sampling** | Membuang angka acak yang jatuh di "sisa" supaya distribusi tetap merata. |
| **Fail-fast** | Gagal secepat mungkin (saat start), bukan menunda masalah ke tengah jalan. |
| **Dependency injection (DI)** | Memberikan dependency (DB, logger, jam) dari luar lewat parameter, bukan dibuat di dalam. |
| **Wiring** | Kode yang merakit semua komponen, biasanya di `main`. |
| **`internal/`** | Folder yang isinya hanya bisa di-import oleh kode di dalam folder induknya. |
| **12-factor app** | Kumpulan prinsip aplikasi cloud, salah satunya: konfigurasi lewat environment. |

### Cek pemahaman

**1.** Kenapa `url.Parse("example.com")` tidak mengembalikan error, dan apa akibatnya jika URL itu disimpan apa adanya?

<details><summary>Jawaban</summary>

Karena tanpa scheme, parser menganggapnya **path relatif** (`Path = "example.com"`, `Host = ""`). Itu URL yang sah menurut RFC. Jika disimpan dan dipakai sebagai `Location` redirect, browser akan membuka `https://lnk.example/example.com`, bukan situs tujuan. Karena itu kita mewajibkan scheme http/https dan host tidak kosong.

</details>

**2.** Sebuah endpoint mengembalikan `{"msg":"not found"}` dan endpoint lain `{"error":"Not Found","status":404}`. Apa masalahnya bagi klien?

<details><summary>Jawaban</summary>

Klien harus menulis logika parsing error berbeda per endpoint, dan logika itu rapuh saat backend berubah. Satu bentuk error (`{"error":{"code","message","fields"}}`) membuat klien cukup punya satu fungsi penanganan error. `code` yang stabil juga lebih aman dipakai untuk logika daripada `message` yang bisa diubah atau diterjemahkan.

</details>

**3.** Apa yang dijamin oleh folder `internal/`?

<details><summary>Jawaban</summary>

Compiler Go menolak import ke `.../internal/...` dari luar pohon folder induknya. Jadi `github.com/kamu/linkpendek/internal/link` hanya bisa di-import oleh kode di dalam `github.com/kamu/linkpendek/...`. Kamu bebas mengubah API-nya tanpa takut merusak pengguna luar.

</details>

**4.** Aplikasi butuh `SECRET` minimal 32 byte. Lebih baik dicek saat start atau saat pertama kali dipakai untuk membuat token? Kenapa?

<details><summary>Jawaban</summary>

Saat start (fail-fast). Kalau dicek saat dipakai, aplikasi terlihat sehat, lolos health check, menerima traffic, lalu gagal di request login pertama, mungkin berjam-jam setelah deploy. Kalau dicek saat start, deploy langsung gagal dengan pesan yang jelas, dan versi lama tetap melayani.

</details>

**5.** Kenapa alias kustom seperti `healthz` atau `api` harus ditolak?

<details><summary>Jawaban</summary>

Karena link pendek dilayani di `GET /{code}`, sedangkan aplikasi sendiri memakai path `/healthz`, `/api/...`, dan sebagainya. Alias yang sama dengan path aplikasi akan bentrok (salah satunya tidak bisa diakses) atau membingungkan. Daftar kata tercadang mencegahnya sejak awal.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Dari kebutuhan ke kontrak API

Urutan kerja yang sehat: **cerita pengguna → resource → endpoint → status code → bentuk body**. Di Linkpendek resource-nya dua (`links`, `users`) ditambah satu "aksi" (`login`). Beberapa keputusan desain yang patut dicatat beserta alasannya:

**`POST /api/links` mengembalikan 201, bukan 200.** 201 Created memberi tahu klien bahwa resource baru lahir. Body berisi representasi lengkapnya (termasuk `short_url`) supaya klien tidak perlu request kedua.

**Alias bentrok → 409 Conflict, bukan 400.** Input-nya *valid*, hanya saja keadaan server menolaknya. Pembedaan ini berguna bagi klien: 400 berarti "perbaiki input", 409 berarti "coba nilai lain".

**400 vs 422.** Sebagian API memakai 422 Unprocessable Entity untuk error validasi dan 400 untuk JSON rusak. Keduanya sah. Yang penting **konsisten** dan terdokumentasi. Linkpendek memakai 400 untuk keduanya dan membedakannya lewat `error.code` serta `error.fields`.

**Link milik orang lain → 404, bukan 403.** Jika kita menjawab 403, penyerang tahu bahwa kode itu *ada*. Dengan 404, link milik orang lain tidak bisa dibedakan dari link yang tidak ada. Ini dibahas lagi di tahap 3 (IDOR).

**Redirect → 302, bukan 301.** 301 di-cache browser tanpa batas waktu, sehingga klik berikutnya tidak lewat server: penghitung klik berhenti, dan link yang diubah atau dihapus tetap mengarah ke tujuan lama. Pilihan 301/302/307/308 dibedah di tahap 2.

**Path `/api/...` terpisah dari `/{code}`.** Kode pendek hidup di root supaya URL-nya pendek. Akibatnya, setiap path aplikasi di root (`/healthz`, `/readyz`) harus masuk daftar kata tercadang, dan ServeMux harus bisa membedakan pattern yang lebih spesifik (lihat Modul 6 › Handler, ServeMux & Pattern Routing).

**Tanpa versi di URL (`/api/v1`) dulu.** Versi di URL berguna ketika kamu punya klien yang tidak bisa dipaksa upgrade (aplikasi mobile, partner). Untuk layanan yang klien satu-satunya adalah frontend sendiri, menambah `v1` sejak hari pertama adalah gold-plating. Kalau nanti perlu, tambahkan prefix baru dan biarkan yang lama hidup berdampingan.

### Desain bentuk error dengan sadar

```json
{"error":{"code":"validation_failed","message":"input tidak valid","fields":{"url":"scheme harus http atau https"}}}
```

- **`code`** adalah string *stabil* dalam snake_case. Jangan pernah mengubahnya setelah dirilis, karena klien menulis `if (err.code === "conflict")`.
- **`message`** untuk manusia, boleh diubah, boleh diterjemahkan.
- **`fields`** hanya muncul untuk error validasi (`omitempty`). Kuncinya sama dengan nama field JSON input, supaya frontend bisa langsung memetakan ke form.
- **Body dibungkus `{"error": ...}`**, bukan langsung di root. Dengan begitu klien bisa membedakan respons sukses dan error hanya dari bentuknya, dan kamu masih punya ruang untuk menambah field level atas (misalnya `request_id` di tahap 3) tanpa bentrok.

Alternatif standar yang layak dipertimbangkan adalah **RFC 9457 Problem Details** (`application/problem+json`, field `type`, `title`, `status`, `detail`). Untuk API publik yang dikonsumsi banyak pihak, mengikuti standar itu ada nilainya. Untuk proyek ini, format sederhana di atas sudah cukup, dan prinsipnya sama: satu bentuk, kode stabil, tanpa bocoran internal.

---

## 2. Struktur folder Go yang wajar

### Prinsip: package mengikuti domain, bukan lapisan teknis

Banyak developer yang datang dari framework MVC membawa struktur seperti ini:

```
models/      link.go user.go
controllers/ link_controller.go user_controller.go
services/    link_service.go user_service.go
repositories/link_repository.go user_repository.go
```

Di Go, ini bermasalah. Package adalah unit enkapsulasi. Ketika package dibagi per lapisan, semua yang berhubungan dengan "link" tersebar di empat package, dan semua tipe harus diekspor (`models.Link`, `services.LinkService`) supaya bisa dipakai lintas package. Mengubah satu fitur berarti menyentuh empat folder. Package `models` juga cenderung menjadi tempat sampah yang di-import semua orang.

Struktur per domain mengelompokkan berdasarkan **apa yang berubah bersama**:

```
internal/link/     link.go (tipe + validasi), service.go, store.go, *_test.go
internal/auth/     user.go, password.go, token.go
internal/httpapi/  server.go, links.go, auth.go, middleware.go, errors.go
```

Nama package dipakai sebagai bagian dari nama: `link.Service`, `link.Store`, `auth.Token`. Lebih baik daripada `services.LinkService`.

### Mulai flat, pecah ketika sakit

Rekomendasi praktis (sejalan dengan dokumen resmi "Organizing a Go module" di go.dev):

1. **Mulai dengan satu package** di root (`package main` atau satu package library + `main.go`). Untuk proyek di bawah beberapa ribu baris, ini sering sudah cukup.
2. **Pecah ketika ada sinyal nyata**: file terlalu panjang untuk dinavigasi, ada dua program (`cmd/server`, `cmd/migrate`), atau kamu ingin memaksa batas (kode HTTP tidak boleh menyentuh SQL langsung).
3. **Pakai `internal/`** untuk semua yang bukan API publik. Untuk aplikasi (bukan library), itu artinya hampir semuanya.

Bagaimana dengan `pkg/`? Folder ini populer di repo-repo lama, tapi bukan konvensi resmi Go. Untuk aplikasi, `pkg/` tidak memberi apa-apa selain satu level folder tambahan. Simpan kode di `internal/`, dan kalau suatu saat ada yang benar-benar ingin kamu bagikan ke repo lain, pindahkan ke modul sendiri.

### Kritik terhadap clean architecture berlebihan

Clean/hexagonal architecture punya ide yang bagus: domain tidak bergantung pada detail (database, HTTP). Masalahnya muncul saat ide itu diterapkan secara ritual:

```go
// internal/domain/link.go
type LinkRepository interface { Save(...); FindByCode(...); ... }   // 1 implementasi
// internal/usecase/create_link.go
type CreateLinkUseCase interface { Execute(...) }                    // 1 implementasi
type createLinkUseCase struct { repo domain.LinkRepository }
// internal/adapter/http/dto/create_link_request.go                  // DTO
// internal/adapter/http/mapper/link_mapper.go                       // DTO → domain
// internal/adapter/db/model/link_model.go                           // model DB
// internal/adapter/db/mapper/link_mapper.go                         // domain → model DB
```

Tanda-tandanya:

- **Interface dengan tepat satu implementasi**, didefinisikan di sisi *produsen*. Di Go, interface sebaiknya didefinisikan di sisi **konsumen**, kecil, dan baru dibuat saat ada kebutuhan nyata (test double, implementasi kedua). Lihat Modul 2 › Desain Interface: Kecil, di Sisi Konsumen.
- **Tiga struct untuk data yang sama** (DTO, domain, model DB) dengan mapper bolak-balik, padahal field-nya identik. Pisahkan hanya bila bentuknya memang berbeda, misalnya response JSON yang menyembunyikan `PasswordHash`.
- **"Use case" satu method** yang hanya meneruskan panggilan ke repository.
- **Lompat lima file** untuk mengikuti satu request.

Biaya setiap lapisan nyata: lebih banyak kode yang dibaca, diubah, dan dites. Manfaatnya hanya ada jika lapisan itu benar-benar memisahkan hal yang berubah dengan alasan berbeda. Untuk Linkpendek, tiga lapisan sudah cukup dan masing-masing punya alasan:

```
HTTP handler  → decode JSON, panggil service, pemetaan error → status code
Service       → aturan bisnis (validasi, generate kode + retry, ownership)
Store         → SQL
```

Interface `Store` baru dibuat bila service perlu dites tanpa database. Di tahap 2 kamu akan melihat bahwa SQLite di `t.TempDir()` cukup cepat sehingga interface itu sering tidak dibutuhkan sama sekali (lihat juga Modul 8 › Testing dengan Database Asli).

> **Pedoman:** tambah lapisan saat kamu bisa menyebutkan *perubahan konkret* yang akan lebih murah karenanya. "Supaya nanti gampang ganti database" jarang terjadi, dan saat terjadi, interface bukan bagian tersulitnya.

---

## 3. Domain model & validasi

### Tipe domain

```go
type Link struct {
    ID        int64
    Code      string
    TargetURL string
    OwnerID   int64
    Clicks    int64
    CreatedAt time.Time
}

func (l Link) OwnedBy(userID int64) bool { return userID > 0 && l.OwnerID == userID }
```

Beberapa keputusan:

- **Tidak ada tag JSON di `Link`.** Bentuk respons API (`short_url`, `created_at` RFC3339) berbeda dari bentuk domain, jadi tahap 2 punya tipe `LinkResponse` sendiri. Ini contoh pemisahan yang *beralasan*: bentuknya memang berbeda.
- **`OwnedBy` adalah method domain.** Aturan "siapa pemilik" ditulis sekali dan dipakai handler GET, DELETE, dan list. Kalau aturan ini tersebar sebagai `if link.OwnerID != uid` di banyak handler, satu handler yang lupa mengeceknya sudah cukup untuk membuat celah IDOR.
- **`userID > 0`**: zero value `0` berarti "tidak ada user". Tanpa guard ini, link yang tidak sengaja tersimpan dengan `OwnerID = 0` bisa "dimiliki" request yang tidak login.

### Di mana validasi tinggal

Ada dua jenis pemeriksaan dengan tempat berbeda:

| Jenis | Contoh | Tempat |
|---|---|---|
| **Sintaks/transport** | JSON rusak, body terlalu besar, `limit` bukan angka | handler HTTP |
| **Aturan bisnis** | URL harus http/https, alias tidak tercadang, owner harus ada | domain/service |
| **Keadaan** | alias sudah dipakai, email sudah terdaftar | storage (constraint UNIQUE) |

Aturan bisnis ditulis di domain supaya berlaku di **semua** pintu masuk: HTTP hari ini, CLI impor massal atau gRPC besok (lihat Modul 15). Keunikan diserahkan ke database, karena cek "SELECT dulu lalu INSERT" punya race: dua request bisa sama-sama melihat alias kosong lalu sama-sama INSERT. Constraint `UNIQUE` adalah satu-satunya penjaga yang benar (Modul 8 › Transaction Pattern & Isolation Level).

### Kumpulkan semua error validasi

Pengguna yang mengisi form dengan dua kesalahan ingin melihat keduanya sekaligus, bukan satu per satu. Karena itu `NewLink` mengumpulkan error per field:

```go
fields := map[string]string{}
target, err := ValidateTargetURL(in.URL)
if err != nil {
    fields["url"] = err.Error()
}
if in.Code != "" && !ValidCode(in.Code) {
    fields["code"] = "harus 3-32 karakter A-Z, a-z, 0-9, _ atau -"
}
if len(fields) > 0 {
    return Link{}, &ValidationError{Fields: fields}
}
```

### Validasi URL secara lengkap

```go
func ValidateTargetURL(raw string) (string, error) {
    s := strings.TrimSpace(raw)
    if s == "" { return "", fmt.Errorf("%w: wajib diisi", ErrInvalidURL) }
    if len(s) > MaxURLLength { return "", fmt.Errorf("%w: terlalu panjang", ErrInvalidURL) }
    u, err := url.Parse(s)
    if err != nil { return "", fmt.Errorf("%w: format salah", ErrInvalidURL) }
    // ... cek scheme, host, userinfo; normalkan host
    return u.String(), nil
}
```

Hal-hal yang perlu kamu putuskan secara sadar:

1. **Batas panjang.** Tanpa batas, seseorang bisa menyimpan URL 10 MB per link. 2048 adalah angka yang lazim dan cukup untuk URL dengan query string panjang.
2. **Allowlist scheme**, bukan blocklist. Menolak `javascript:` saja tidak cukup, karena masih ada `data:`, `vbscript:`, `file:`. Hanya izinkan `http` dan `https`.
3. **Userinfo.** Tolak `user@host`. Tidak ada alasan sah memakainya di link publik, dan nilainya untuk phishing tinggi.
4. **Normalisasi host.** `Example.COM` dan `example.com` adalah host yang sama. Menormalkan membuat deduplikasi dan blocklist domain (kalau nanti ada) bekerja. Path **tidak** dinormalkan, karena path bersifat case-sensitive di kebanyakan server.
5. **Jangan "mengecek URL-nya hidup"** dengan melakukan request ke sana saat membuat link. Itu membuka celah **SSRF**: penyerang bisa memaksa server-mu mengakses `http://169.254.169.254/` (metadata cloud) atau layanan internal (lihat Modul 12 › SQL Injection, XSS, CSRF & SSRF). Linkpendek hanya menyimpan dan me-redirect. Browser pengguna-lah yang membuka URL itu.

Satu jebakan lagi: **open redirect**. Shortener *memang* open redirect, itu fungsinya. Risikonya dikelola dengan cara lain: rate limit pembuatan link (tahap 3), kemampuan menghapus link, dan (di layanan sungguhan) pemeriksaan URL terhadap daftar situs berbahaya secara asinkron.

---

## 4. Kode pendek: acak, aman, tanpa bias

### Tiga strategi

| Strategi | Cara | Kelebihan | Kekurangan |
|---|---|---|---|
| Counter + base62 | ID auto-increment `125` → `"21"` | pendek, tanpa tabrakan | mudah ditebak & dienumerasi, membocorkan volume bisnis |
| Hash URL | `sha256(url)[:7]` | URL sama → kode sama | tabrakan antar URL berbeda tetap mungkin, tidak bisa dua link berbeda untuk URL sama |
| **Acak** | 7 karakter dari `crypto/rand` | tidak bisa ditebak | butuh penanganan tabrakan |

Linkpendek memilih **acak**. Link pendek sering dibagikan secara terbatas (dokumen internal, undangan), dan kode berurutan memungkinkan orang menyusuri `/1`, `/2`, `/3`, ... untuk menemukan semuanya.

### Berapa besar peluang tabrakan?

Dengan alfabet 62 karakter dan panjang 7: 62⁷ = **3.521.614.606.208** kemungkinan.

- Saat database sudah berisi 10 juta link, peluang satu kode *baru* menabrak yang sudah ada = 10⁷ / 3,52×10¹² ≈ **0,0003%**. Kecil.
- Tapi peluang bahwa *setidaknya satu* pasang dari 10 juta link itu pernah bertabrakan (paradoks ulang tahun, ≈ 1 − e^(−k²/2N)) adalah **≈ 99,9999%**. Praktis pasti.

Kesimpulannya: tabrakan **akan** terjadi. Desainnya harus menangani, bukan berharap. Caranya di tahap 2: constraint `UNIQUE` di database, dan service mencoba ulang dengan kode baru saat INSERT gagal karena konflik.

### Bias modulo

Cara naif memetakan byte acak (0–255) ke 62 karakter: `Alphabet[b % 62]`. Masalahnya, 256 tidak habis dibagi 62:

```go
count := make([]int, 62)
for b := 0; b < 256; b++ {
    count[b%62]++
}
fmt.Println(count[:10], "...", count[60:])
```

Output:

```
[5 5 5 5 5 5 5 5 4 4] ... [4 4]
```

256 = 4×62 + 8, jadi 8 karakter pertama (`0`–`7`) muncul 5 kali dan sisanya 4 kali. Karakter `0`–`7` muncul 25% lebih sering. Untuk kode pendek dampaknya kecil, tapi pola yang sama di pembuatan password atau token bisa mengurangi entropi secara terukur, dan ini salah satu hal yang dicari reviewer keamanan.

**Rejection sampling** memperbaikinya: buang byte yang jatuh di "sisa" (≥ 248 = 4×62), lalu pakai `b % 62` untuk sisanya. Setiap karakter sekarang punya tepat 4 byte asal.

```
byte:  0 ........................ 247 | 248 ... 255
       └ 4 putaran penuh × 62 ────┘   └ buang, ambil byte berikutnya
```

Rata-rata hanya 8/256 ≈ 3% byte yang terbuang.

### crypto/rand, bukan math/rand

`math/rand` dan `math/rand/v2` (dengan seed default sekalipun) **bukan** untuk hal yang tidak boleh ditebak. Generator-nya didesain cepat, bukan tahan tebak. `crypto/rand` mengambil dari sumber acak OS.

Fakta Go modern yang berguna (Go 1.24+): `crypto/rand.Read` didokumentasikan **tidak pernah mengembalikan error**. Jika sumber OS gagal, program crash secara permanen alih-alih memberi byte yang tidak acak. Ada juga `crypto/rand.Text()` yang mengembalikan string acak base32 dengan ≥128 bit entropi, cocok untuk token, tapi terlalu panjang untuk kode pendek.

Di soal, `GenerateCode` menerima `io.Reader` alih-alih langsung memanggil `crypto/rand`. Itu bukan karena kita akan mengganti sumber acak di production, tapi supaya test bisa memberi byte tertentu dan memeriksa pemetaan serta rejection sampling secara deterministik. Di wiring, kita mengoper `rand.Reader`.

---

## 5. Error domain: sedikit, jelas, dipetakan di satu tempat

Di Modul 3 › Sentinel vs Custom Type vs Opaque Error kamu sudah melihat pilihan-pilihannya. Untuk Linkpendek:

```go
var (
    ErrNotFound     = errors.New("not found")
    ErrConflict     = errors.New("conflict")
    ErrUnauthorized = errors.New("unauthorized")
    ErrForbidden    = errors.New("forbidden")
    ErrInvalidURL   = errors.New("url tidak valid")
)

type ValidationError struct{ Fields map[string]string }
```

- **Sentinel** untuk kategori yang hanya perlu dikenali (`errors.Is`).
- **Tipe** (`*ValidationError`) untuk kategori yang membawa data (`errors.As`).
- Lapisan bawah **membungkus** dengan konteks: `fmt.Errorf("simpan link %q: %w", code, ErrConflict)`. Konteksnya untuk log, kategorinya untuk keputusan.

```go
e1 := errors.New("not found")
w := fmt.Errorf("repo: link %q: %w", "abc", e1)
fmt.Println(w, errors.Is(w, e1))
```

Output:

```
repo: link "abc": not found true
```

### Pemetaan ke HTTP: satu fungsi, satu tempat

```go
func ToHTTPError(err error) (int, ErrorResponse) {
    var ve *ValidationError
    switch {
    case errors.As(err, &ve):              return 400, ...
    case errors.Is(err, ErrUnauthorized):  return 401, ...
    case errors.Is(err, ErrNotFound):      return 404, ...
    case errors.Is(err, ErrConflict):      return 409, ...
    default:                               return 500, internal
    }
}
```

Kenapa di satu tempat, dan kenapa di lapisan HTTP?

- **Domain tidak tahu HTTP.** Service yang mengembalikan `ErrNotFound` bisa dipakai dari CLI atau gRPC (di sana ia dipetakan ke `codes.NotFound`, lihat Modul 15 › Status Code, Deadline & Metadata).
- **Konsistensi.** Kalau setiap handler menulis `if errors.Is(err, ErrNotFound) { w.WriteHeader(404) }` sendiri, cepat atau lambat ada yang lupa dan menjawab 500 untuk "tidak ditemukan".

### Jangan bocorkan error internal

```go
default:
    return 500, ErrorResponse{ErrorBody{Code: "internal", Message: "terjadi kesalahan internal"}}
```

Error tak dikenal bisa berisi apa saja: string koneksi database, path file, potongan query SQL. Mengirimkannya ke klien berarti memberi peta sistemmu ke penyerang (OWASP: *security misconfiguration / information exposure*). Detailnya ditulis ke **log** bersama request ID (tahap 3), dan klien cukup diberi request ID itu untuk dilaporkan.

Perhatikan urutan `switch`: `*ValidationError` dicek lebih dulu karena paling spesifik. Kalau satu error membungkus dua kategori sekaligus (jarang, tapi mungkin dengan `errors.Join`), kasus pertama yang cocok menang. Pastikan urutannya disengaja.

---

## 6. Konfigurasi: env, validasi, fail-fast

### Kenapa environment variable

Prinsip 12-factor: konfigurasi yang berbeda antar deploy (alamat, kredensial, URL publik) disimpan di environment, bukan di kode. Keuntungannya:

- Satu image Docker yang sama dipakai di staging dan production (tahap 4).
- Secret tidak ikut ter-commit.
- Semua platform (Docker, Kubernetes, systemd, layanan PaaS) mendukungnya.

Untuk Linkpendek, delapan variabel sudah cukup. Tidak perlu library konfigurasi. Membaca env dan mem-parse angka butuh belasan baris. Library seperti viper berguna untuk aplikasi dengan puluhan opsi dari banyak sumber (file, flag, env, remote), tapi untuk delapan variabel ia menambah dependency dan "magic" tanpa manfaat sebanding.

### Loader yang bisa dites

Daripada `LoadConfig()` yang memanggil `os.Getenv` di dalam, terima env sebagai parameter:

```go
func LoadConfig(env map[string]string) (Config, error)
```

Di `main`, ubah `os.Environ()` menjadi map. Di test, berikan map literal. Tidak perlu `t.Setenv` (yang mengubah state global proses dan karenanya tidak bisa dipakai bersama `t.Parallel()`).

```go
func envMap(kv []string) map[string]string {
    m := make(map[string]string, len(kv))
    for _, s := range kv {
        k, v, _ := strings.Cut(s, "=")
        m[k] = v
    }
    return m
}
```

### Kumpulkan semua masalah

Tidak ada yang lebih menyebalkan saat deploy daripada memperbaiki konfigurasi satu per satu: deploy, gagal karena `BASE_URL`, perbaiki, deploy, gagal karena `SECRET`, dan seterusnya. Kumpulkan semua error lalu gabungkan dengan `errors.Join` (Modul 3 › Wrapping, errors.Is/As & errors.Join):

```go
var errs []error
errs = append(errs, errors.New("LINKPENDEK_BASE_URL: wajib diisi"))
_, err := strconv.Atoi("tujuh")
errs = append(errs, fmt.Errorf("LINKPENDEK_CODE_LENGTH: %w", err))
fmt.Println(errors.Join(errs...))
fmt.Println(errors.Join())
```

Output:

```
LINKPENDEK_BASE_URL: wajib diisi
LINKPENDEK_CODE_LENGTH: strconv.Atoi: parsing "tujuh": invalid syntax
<nil>
```

`errors.Join` tanpa argumen (atau dengan semua argumen `nil`) mengembalikan `nil`, jadi pola `return cfg, errors.Join(errs...)` aman. Setiap error dipisah newline, sehingga log deploy langsung menampilkan daftar lengkap.

### Secret tidak boleh muncul di mana pun

```go
errs = append(errs, fmt.Errorf("LINKPENDEK_SECRET: minimal 32 byte (panjang sekarang %d)", len(secret)))
```

Pesan error menyebut **nama** variabel dan **panjang**-nya, bukan **nilai**-nya. Log deploy dibaca banyak orang dan sering dikirim ke layanan pihak ketiga. Begitu juga saat mencetak konfigurasi untuk debugging: tulis `secret=[REDACTED]`. Di tahap 3 kamu bisa memakai `slog.LogValuer` untuk menjamin ini otomatis (lihat Modul 12 › Secret, TLS & Konfigurasi Aman dan Modul 11 › log/slog).

### Default yang aman

Perhatikan default `AdminAddr = "127.0.0.1:6060"`, bukan `":6060"`. Port admin (pprof, metrik) berisi informasi sensitif. Default-nya harus aman (hanya bisa diakses dari mesin itu sendiri), dan membukanya ke jaringan harus menjadi keputusan eksplisit. Prinsip umumnya: **lupa mengatur sesuatu tidak boleh membuat sistem lebih terbuka.**

---

## 7. Dependency injection manual di main

### Konstruktor menerima dependency

Setiap komponen menerima apa yang ia butuhkan lewat konstruktor:

```go
svc := link.NewService(store, link.ServiceOptions{
    CodeLength: cfg.CodeLength,
    Rand:       rand.Reader,     // io.Reader
    Now:        time.Now,        // func() time.Time
})
```

Tidak ada `time.Now()` atau `rand.Reader` yang dipanggil langsung jauh di dalam. Akibatnya test bisa memberikan jam palsu dan byte acak tertentu. Yang diinjeksikan hanyalah hal yang **memang perlu diganti di test**. Jangan menginjeksi `strings.ToLower`.

### Wiring di satu tempat

```go
func main() {
    os.Exit(Run(os.Args[1:], envMap(os.Environ()), os.Stdout, os.Stderr))
}

func serve(ctx context.Context, cfg Config, logger *slog.Logger) error {
    db, err := sql.Open("sqlite", cfg.DBPath)
    if err != nil {
        return fmt.Errorf("buka db: %w", err)
    }
    defer db.Close()

    if err := link.Migrate(ctx, db); err != nil {
        return fmt.Errorf("migrasi: %w", err)
    }

    store := link.NewStore(db)
    svc := link.NewService(store, link.ServiceOptions{CodeLength: cfg.CodeLength, Rand: rand.Reader, Now: time.Now})
    users := auth.NewStore(db)
    tokens := auth.NewTokens([]byte(cfg.Secret), time.Now)

    handler := httpapi.New(httpapi.Deps{
        Links: svc, Users: users, Tokens: tokens,
        BaseURL: cfg.BaseURL, Logger: logger,
    })
    srv := &http.Server{Addr: cfg.Addr, Handler: handler /* + timeouts, tahap 4 */}
    // ... jalankan & graceful shutdown (tahap 4)
}
```

Membaca fungsi ini memberi gambaran utuh: komponen apa saja yang ada, siapa bergantung pada siapa, dan urutan pembuatannya. Urutan `defer` juga otomatis benar: database dibuat pertama, ditutup terakhir.

### Kenapa tanpa framework DI

Go punya beberapa (google/wire dengan codegen, uber/fx dengan reflection saat runtime). Untuk aplikasi seukuran ini, wiring manual lebih unggul:

- **Error compile, bukan runtime.** Lupa memberi dependency? Kode tidak compile. Dengan container berbasis reflection, kamu baru tahu saat aplikasi start.
- **Bisa dibaca dari atas ke bawah**, tanpa memahami aturan sebuah framework.
- **Tidak ada magic** yang perlu dijelaskan ke anggota tim baru.

Framework DI mulai masuk akal ketika grafik dependency berisi ratusan komponen dan wiring manual menjadi ribuan baris. Itu bukan masalah yang dimiliki kebanyakan layanan.

### Global state: musuh test

Yang dihindari adalah kebalikannya:

```go
var DB *sql.DB              // diisi di init() atau main
func GetLink(code string) { DB.QueryRow(...) }
```

Global membuat urutan inisialisasi tersembunyi, membuat test tidak bisa berjalan paralel (semua berbagi satu `DB`), dan membuat dependency tidak terlihat dari signature fungsi. `init()` yang membuka koneksi atau membaca env lebih buruk lagi, karena ia berjalan bahkan saat test package lain hanya mengimpornya.

### main yang bisa dites

Pola yang dipopulerkan Mat Ryer: `main` hanya satu baris, sedangkan semua logika ada di `Run` dengan dependency eksplisit.

```go
func Run(args []string, env map[string]string, stdout, stderr io.Writer) int
```

- `args` alih-alih `os.Args` → test bisa memanggil subcommand apa pun.
- `env` alih-alih `os.Getenv` → test tidak menyentuh environment proses.
- `stdout`/`stderr` alih-alih `os.Stdout` → test membaca output dari `bytes.Buffer`.
- Mengembalikan **exit code** alih-alih memanggil `os.Exit` → test tidak mematikan proses test. (`os.Exit` juga tidak menjalankan `defer`, alasan lain untuk memanggilnya hanya di `main`.)

Di tahap 4 pola ini diperluas: `Run(ctx, cfg, ...)` yang menerima `context.Context` supaya test bisa memicu graceful shutdown tanpa mengirim sinyal OS.

---

## 8. Jebakan desain yang sering terjadi

1. **Status code tidak konsisten.** Satu endpoint menjawab 200 dengan `{"success":false}`, endpoint lain 400. Klien terpaksa memeriksa dua tempat. Pakai status code HTTP sebagaimana mestinya.
2. **Validasi hanya di frontend.** Penyerang tidak memakai frontend-mu. Semua aturan harus ditegakkan di server.
3. **Cek-lalu-insert untuk keunikan.** Race condition. Serahkan ke constraint database dan petakan pelanggarannya ke 409.
4. **Kode pendek dari `math/rand`.** Bisa ditebak. Pakai `crypto/rand`.
5. **`err.Error()` dikirim ke klien di respons 500.** Bocor. Log di server, kirim pesan generik.
6. **Config dibaca lazy di tengah request.** Gagal jauh setelah deploy. Muat dan validasi semua saat start.
7. **Folder per lapisan teknis dengan interface di mana-mana.** Kode menyebar, navigasi sulit. Kelompokkan per domain dan buat interface di sisi konsumen ketika dibutuhkan.
8. **Path aplikasi bentrok dengan kode pendek.** Alias `healthz` membuat health check mengarah ke situs orang. Cadangkan kata-kata yang dipakai aplikasi.

---

## 9. Checklist desain sebelum menulis kode

- [ ] Cerita pengguna dan **non-goals** tertulis.
- [ ] Tabel endpoint: method, path, body, status sukses, daftar status error.
- [ ] Satu bentuk JSON error dengan `code` stabil.
- [ ] Model domain dengan invariant yang jelas (siapa pemilik, apa yang unik).
- [ ] Aturan validasi tertulis (panjang, karakter, allowlist scheme).
- [ ] Strategi ID/kode beserta rencana menangani tabrakan.
- [ ] Daftar error domain dan pemetaannya ke HTTP, di satu fungsi.
- [ ] Daftar konfigurasi: nama env, default yang aman, validasi, mana yang secret.
- [ ] Struktur folder awal yang sederhana, plus sinyal kapan dipecah.
- [ ] Wiring di `main`/`Run`, tanpa global state dan tanpa `init()` yang punya efek samping.

---

## Ringkasan

- Desain dulu: kebutuhan → resource → endpoint → status code → bentuk body. Non-goals sama pentingnya.
- Satu bentuk JSON error (`{"error":{"code","message","fields"}}`) dengan `code` yang stabil. Error internal tidak pernah dikirim ke klien.
- Struktur Go: mulai flat, pecah saat sakit. Kelompokkan per domain di `internal/`. Program di `cmd/`. Hindari lapisan dan interface ritual.
- `url.Parse` permisif: wajibkan scheme http/https, host, tolak userinfo, batasi panjang, normalkan host. Jangan fetch URL pengguna (SSRF).
- Kode pendek acak dari `crypto/rand` dengan rejection sampling (buang byte ≥ 248). Tabrakan pasti terjadi dalam skala besar, jadi tangani di storage.
- Error domain: sentinel + `*ValidationError`, dibungkus dengan konteks, dipetakan ke HTTP di satu tempat.
- Config dari env, divalidasi saat start, semua masalah dikumpulkan dengan `errors.Join`, secret tidak pernah dicetak, default yang aman.
- DI manual: konstruktor menerima dependency, wiring di `main`, `Run` yang bisa dites mengembalikan exit code.

Lanjut ke tab **Latihan** untuk membangun fondasi ini.

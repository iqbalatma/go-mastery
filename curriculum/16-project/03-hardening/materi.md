# Auth, Rate Limit, Observability

Di tahap 2, Linkpendek sudah bisa membuat link, menyimpannya, dan me-redirect. Tapi ia masih "telanjang": siapa pun bisa mengaku sebagai user mana pun lewat header `X-User-ID`, satu bot bisa membuat sejuta link per menit, dan ketika ada yang error di production kamu tidak punya jejak apa pun. Tahap ini memasang lapisan yang membedakan proyek hobi dari layanan yang boleh dibuka ke internet: **autentikasi, otorisasi, pembatasan laju, dan observability.**

Hampir semua bahan bakunya sudah kamu pelajari di modul sebelumnya. Bedanya, di sini semuanya harus **bekerja bersama** di satu aplikasi, dengan urutan middleware yang benar dan test yang membuktikannya.

Setelah tahap ini kamu harus bisa:

- **(Dasar)** Menyimpan password dengan bcrypt dan memeriksanya kembali dengan benar.
- **(Dasar)** Menjelaskan beda autentikasi (siapa kamu) dan otorisasi (boleh apa kamu), dan kenapa link milik orang lain dijawab 404.
- **(Dasar)** Menyusun rantai middleware dan memahami urutan eksekusinya.
- **(Dasar)** Membuat token bertanda tangan HMAC dan memverifikasinya dengan perbandingan constant-time.
- Memilih antara session di server dan token stateless untuk layanan seperti Linkpendek.
- Membangun rate limiter per IP yang bisa dites tanpa `time.Sleep`.
- Menghasilkan satu log terstruktur per request, lengkap dengan request ID, dan metrik RED per route.
- Menutup celah klasik: body raksasa, enumerasi user lewat pesan/waktu login, panic yang mematikan koneksi.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Banyak bagian merujuk ke modul sebelumnya. Kalau sebuah konsep terasa asing, buka modul yang dirujuk dulu.

---

## 🌱 Dasar

### Analogi: gedung kantor

Bayangkan Linkpendek sebagai gedung kantor.

- **Resepsionis di lobi** memeriksa kartu identitas setiap tamu. Ini **autentikasi**: memastikan kamu memang orang yang kamu akui.
- **Kunci ruangan** memastikan kamu hanya bisa masuk ke ruanganmu sendiri, walaupun sudah lolos lobi. Ini **otorisasi**: memastikan kamu boleh menyentuh *resource tertentu*.
- **Satpam di pintu** membatasi berapa orang yang boleh masuk per menit agar lobi tidak penuh sesak. Ini **rate limit**.
- **Buku tamu dan CCTV** mencatat siapa masuk, jam berapa, ke ruangan mana, dan berapa lama. Ini **observability**: log dan metrik.

Semua petugas ini berdiri di **pintu masuk**, bukan di dalam setiap ruangan. Di Go, "berdiri di pintu masuk" artinya **middleware**: fungsi yang membungkus handler (lihat Modul 6 › Middleware Chain).

### Password tidak pernah disimpan apa adanya

Kalau database bocor, password mentah langsung bisa dipakai penyerang di situs lain (orang memakai ulang password). Karena itu kita menyimpan **hash bcrypt**: hasil fungsi satu arah yang sengaja lambat (lihat Modul 12 › Password Hashing).

```go
h, _ := bcrypt.GenerateFromPassword([]byte("rahasia123"), bcrypt.DefaultCost)
fmt.Println(len(h), string(h[:7]))
fmt.Println(bcrypt.CompareHashAndPassword(h, []byte("rahasia123")))
fmt.Println(bcrypt.CompareHashAndPassword(h, []byte("salah")))
```

Output:

```
60 $2a$10$
<nil>
crypto/bcrypt: hashedPassword is not the hash of the given password
```

- Hash selalu 60 byte dan **membawa sendiri** versi algoritma (`$2a$`), cost (`10`), dan salt acak. Kamu tidak perlu kolom salt terpisah.
- Memeriksa password = `CompareHashAndPassword`, bukan meng-hash ulang lalu membandingkan string (salt-nya akan berbeda).
- bcrypt hanya membaca **72 byte pertama**. Versi `x/crypto` sekarang menolak input lebih panjang: `bcrypt: password length exceeds 72 bytes`. Validasi panjang di handler supaya pesan errornya ramah.

### Setelah login: membuktikan "ini masih saya"

HTTP tidak punya ingatan. Setelah login berhasil, setiap request berikutnya harus membawa bukti. Ada dua gaya (detailnya di Modul 12 › Session vs JWT):

| | Session di server | Token bertanda tangan |
|---|---|---|
| Yang dikirim ke klien | ID acak (`sid=8f3a...`) | Data + tanda tangan (`42.1767225600.<sig>`) |
| Yang disimpan server | Tabel/Redis: sid → user | Tidak ada, cukup kunci rahasia |
| Logout/cabut akses | Hapus baris, langsung berlaku | Sulit, tunggu kedaluwarsa (atau daftar hitam) |
| Cek per request | Satu lookup storage | Satu hitungan HMAC |

Di Linkpendek kita memakai **token HMAC berumur pendek**, dikirim lewat cookie `session` (untuk browser) atau header `Authorization: Bearer` (untuk CLI/API). Alasannya dibahas di Pendalaman bagian 3.

### HMAC: tanda tangan yang hanya bisa dibuat pemilik kunci

HMAC menggabungkan pesan dengan kunci rahasia, lalu meng-hash-nya. Tanpa kunci, orang tidak bisa membuat tanda tangan yang cocok untuk pesan yang diubah.

```go
func tandaTangan(secret []byte, pesan string) string {
    m := hmac.New(sha256.New, secret)
    m.Write([]byte(pesan))
    return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

secret := []byte("kunci-rahasia")
sig := tandaTangan(secret, "user=42")
fmt.Println(sig)
fmt.Println(hmac.Equal([]byte(sig), []byte(tandaTangan(secret, "user=42"))))
fmt.Println(hmac.Equal([]byte(sig), []byte(tandaTangan(secret, "user=1"))))
```

Output:

```
gaZgHJ8xX1qmw9dyNrE6Y2zXZqlQIxBfCdopPK1DoQM
true
false
```

Penyerang yang mengganti `user=42` menjadi `user=1` tidak bisa membuat signature baru tanpa kunci. Perhatikan `hmac.Equal`: ia membandingkan dalam **waktu konstan**, sedangkan `==` berhenti di byte pertama yang berbeda dan bisa membocorkan informasi lewat waktu.

### Middleware: urutan itu penting

```go
func catat(nama string, next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        fmt.Println("masuk", nama)
        next.ServeHTTP(w, r)
        fmt.Println("keluar", nama)
    })
}

h := catat("A", catat("B", handlerAkhir))
```

Output:

```
masuk A
masuk B
handler
keluar B
keluar A
```

Seperti bawang: yang paling luar masuk pertama dan keluar terakhir. Konsekuensinya untuk Linkpendek:

- **Request ID** harus paling luar, supaya semua log di dalam bisa menyertakannya.
- **Logging/metrik** di luar **recover**, supaya request yang panic tetap tercatat sebagai 500.
- **Rate limit** sebelum **auth** di endpoint pembuatan link, supaya bot tidak bisa membuat server menghitung HMAC/bcrypt tanpa batas.

### Otorisasi per resource dan IDOR

Lolos autentikasi belum berarti boleh menyentuh link apa pun. Bug paling umum di API adalah **IDOR** (Insecure Direct Object Reference): handler mengambil `GET /api/links/{code}` dari database lalu langsung mengembalikannya, tanpa mengecek pemilik. User A cukup menebak kode milik user B (lihat Modul 12 › OWASP).

```go
l, err := store.LinkByCode(ctx, code)
if err != nil { ... }
if !l.OwnedBy(userID) {
    return ErrNotFound // bukan ErrForbidden!
}
```

Kenapa 404, bukan 403? Karena 403 memberi tahu penyerang "kode ini ada, tapi bukan milikmu". Dengan 404, kode yang tidak ada dan kode milik orang lain terlihat **identik**.

### Rate limit: token bucket

Bayangkan ember berisi token. Setiap request mengambil satu token. Ember terisi kembali dengan kecepatan tetap, tapi tidak bisa melebihi kapasitasnya (**burst**). Ember kosong → request ditolak dengan **429 Too Many Requests** (detail algoritma di Modul 13 › Rate Limiter).

```go
// rate 1 token/detik, burst 3, ember mulai penuh
for range 5 { fmt.Print(allow(now), " ") }
now = now.Add(2 * time.Second)
fmt.Println(allow(now), allow(now), allow(now))
```

Output:

```
true true true false false
true true false
```

Tiga request pertama lolos (burst), dua berikutnya ditolak. Setelah 2 detik, terisi 2 token lagi. Perhatikan bahwa `allow` menerima waktu sebagai **argumen**. Itu yang membuatnya bisa dites tanpa `time.Sleep`.

### Satu log per request

Log yang berguna di production bukan `fmt.Println("masuk handler")`, tapi **satu baris terstruktur per request** dengan field yang bisa difilter (Modul 11 › slog):

```
level=INFO msg=request request_id=9f2c1a method=POST route="POST /api/links" status=201 duration_ms=12
level=ERROR msg=request request_id=77ab01 method=GET route="GET /boom" status=500 duration_ms=0
```

`request_id` adalah benang merah: kirim balik di header `X-Request-ID`, dan ketika user melapor "tadi error", kamu bisa mencari semua log request itu.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Autentikasi (authN)** | Memastikan identitas: "kamu user 42". |
| **Otorisasi (authZ)** | Memastikan izin: "user 42 boleh menghapus link ini". |
| **bcrypt** | Fungsi hash password yang sengaja lambat, dengan salt dan cost bawaan. |
| **Cost** | Parameter bcrypt; naik 1 = dua kali lebih lambat. |
| **HMAC** | Tanda tangan pesan memakai kunci rahasia bersama. |
| **Constant-time compare** | Perbandingan yang lamanya tidak bergantung pada posisi byte berbeda (`hmac.Equal`, `subtle.ConstantTimeCompare`). |
| **Session** | Data login yang disimpan server, dirujuk lewat ID acak di cookie. |
| **Token stateless** | Data login yang dibawa klien, dilindungi tanda tangan. Server tidak menyimpan apa pun. |
| **IDOR** | Bug otorisasi: resource diakses lewat ID tanpa cek pemilik. |
| **Rate limit** | Batas jumlah request per satuan waktu per klien. |
| **Token bucket** | Algoritma rate limit dengan kapasitas (burst) dan laju isi ulang. |
| **429 / Retry-After** | Status "terlalu banyak request" dan header berapa detik harus menunggu. |
| **Request ID** | ID unik per request untuk menghubungkan log. |
| **RED** | Rate, Errors, Duration: tiga metrik dasar untuk setiap layanan request/response. |
| **Kardinalitas** | Jumlah kombinasi nilai label metrik. Terlalu tinggi = memori metrik meledak. |

### Cek pemahaman

**1.** Kenapa kita tidak boleh membandingkan `hash(passwordInput) == hashDiDB` untuk bcrypt?

<details><summary>Jawaban</summary>

Karena setiap `GenerateFromPassword` memakai salt acak baru, jadi hash password yang sama selalu berbeda. Yang benar adalah `bcrypt.CompareHashAndPassword(hashDiDB, input)`, yang mengambil salt dan cost dari hash tersimpan lalu menghitung ulang dengan parameter itu.

</details>

**2.** User 7 meminta `DELETE /api/links/abc`, dan `abc` milik user 9. Status apa yang dikembalikan, dan kenapa?

<details><summary>Jawaban</summary>

404 not_found, identik dengan respons untuk kode yang tidak ada. Mengembalikan 403 akan membocorkan bahwa kode itu ada, dan penyerang bisa memetakan kode milik orang lain.

</details>

**3.** Middleware logging dipasang di dalam recover: `Recover(Observe(mux))`. Apa akibatnya ketika handler panic?

<details><summary>Jawaban</summary>

Panic melompati sisa kode `Observe` (baris setelah `next.ServeHTTP` tidak pernah jalan), jadi request itu **tidak tercatat** di log maupun metrik. Justru request yang paling penting untuk dilihat hilang. Urutan yang benar: `Observe(Recover(mux))`.

</details>

**4.** Kenapa fungsi rate limiter menerima waktu dari luar (`now func() time.Time`), bukan memanggil `time.Now()` langsung?

<details><summary>Jawaban</summary>

Supaya test bisa memakai jam palsu: memajukan waktu 2 detik secara instan dan deterministik, tanpa `time.Sleep` yang lambat dan flaky. Ini dependency injection biasa, sama seperti `*sql.DB` atau logger (lihat tahap 1 › DI manual).

</details>

**5.** Token berisi `42.1767225600` plus signature. Apa yang terjadi kalau penyerang mengubah angka kedaluwarsa menjadi tahun 2099?

<details><summary>Jawaban</summary>

Signature tidak lagi cocok karena dihitung dari payload asli. `VerifyToken` menolak dengan `ErrInvalidToken` sebelum sempat membaca tanggalnya.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Peta tahap ini: dari `X-User-ID` ke rantai middleware

Di tahap 2, owner diambil dari header `X-User-ID`. Itu placeholder yang sangat berbahaya: header dikirim klien, jadi siapa pun bisa mengaku user mana pun. Tahap ini menggantinya dengan rantai berikut:

```
                       ┌───────────────────────────── semua route ───────────────────────────────┐
request ──► RequestID ──► Observe (log + RED) ──► Recover ──► ServeMux
                                                                │
          ┌─────────────────────────────────────────────────────┼──────────────────────────────┐
          │                                                     │                              │
   POST /api/register              POST /api/links       GET/DELETE /api/links/{code}       GET /{code}
   POST /api/login                       │                       │                         (publik)
   (MaxBytesReader)                RateLimit(IP)            RequireAuth
                                         │                       │
                                   RequireAuth              cek OwnedBy → 404
                                         │
                                   handler create
```

Prinsip penyusunannya:

1. **Middleware global** (berlaku untuk semua route) dibungkus di luar `ServeMux`: request ID, observability, recover.
2. **Middleware per route** dibungkus saat registrasi: `mux.Handle("POST /api/links", RateLimit(lim, RequireAuth(secret, now, createHandler)))`. Tidak semua route butuh auth (redirect `GET /{code}` harus publik), dan tidak semua butuh rate limit yang sama.
3. **Otorisasi per resource** tidak bisa jadi middleware generik, karena ia perlu memuat resource-nya dulu. Ia hidup di handler atau service.

Merakitnya di `main` (atau fungsi `NewServer`) dengan DI manual seperti di tahap 1:

```go
func NewServer(store *MemStore, cfg Config, logger *slog.Logger, now func() time.Time) http.Handler {
    secret := []byte(cfg.Secret)
    lim := NewIPRateLimiter(float64(cfg.RatePerMin)/60, cfg.RatePerMin, now)
    auth := func(h http.Handler) http.Handler { return RequireAuth(secret, now, h) }
    ah := &AuthHandler{Store: store, Secret: secret, Cost: bcrypt.DefaultCost, Now: now, TokenTTL: 24 * time.Hour}
    links := LinkHandler(store, cfg.BaseURL)

    mux := http.NewServeMux()
    mux.HandleFunc("POST /api/register", ah.Register)
    mux.HandleFunc("POST /api/login", ah.Login)
    mux.Handle("POST /api/links", RateLimit(lim, auth(createLink)))
    mux.Handle("GET /api/links/{code}", auth(links))
    mux.Handle("DELETE /api/links/{code}", auth(links))
    mux.Handle("GET /{code}", redirect)

    m := NewMetrics()
    return RequestID(Observe(logger, m, now, Recover(logger, mux)))
}
```

Tidak ada framework, tidak ada container DI. Satu fungsi yang bisa dibaca dari atas ke bawah, dan test end-to-end cukup memanggil `NewServer` dengan `MemStore` dan jam palsu.

---

## 2. Password: bcrypt di handler register/login

Detail algoritmanya ada di Modul 12 › Password Hashing. Di sini fokusnya pada keputusan di level aplikasi.

### Memilih cost

Hasil pengukuran di mesin pengembangan (Apple Silicon, Go 1.26):

```
cost 4  1ms
cost 10 48ms
cost 12 196ms
```

- `bcrypt.DefaultCost` (10) adalah titik awal yang wajar. Targetkan ~50–250 ms per hash di hardware production.
- Cost adalah **field konfigurasi** di `AuthHandler`, bukan konstanta. Test memakai `bcrypt.MinCost` (4) supaya suite tidak lambat, production memakai 10–12.
- Karena cost tersimpan di dalam hash, kamu bisa menaikkannya kapan saja. Saat login berhasil, cek `bcrypt.Cost(hash) < costSekarang` lalu re-hash diam-diam.

### Batas 72 byte, dalam byte

```go
len("é") == 2 // byte, bukan karakter
```

Validasi panjang password harus memakai `len(password)` (byte), karena itulah yang dibaca bcrypt. Password 37 karakter `é` adalah 74 byte dan akan ditolak `x/crypto/bcrypt`. Batas bawah 8 byte adalah kebijakan minimum. NIST menyarankan memeriksa juga terhadap daftar password bocor, tapi itu di luar cakupan proyek ini.

### Enumerasi user lewat login

Ada dua cara login membocorkan email mana yang terdaftar:

1. **Lewat pesan:** "email tidak terdaftar" vs "password salah". Perbaikannya: satu pesan generik untuk keduanya, dan body respons yang **identik byte per byte**.
2. **Lewat waktu:** jika email tidak ada, handler langsung return dalam 0,1 ms. Jika ada, ia menjalankan bcrypt 50 ms. Penyerang cukup mengukur waktu respons.

```go
u, err := h.Store.UserByEmail(ctx, email)
if err != nil {
    // Tetap bayar "biaya bcrypt" walaupun user tidak ada.
    bcrypt.CompareHashAndPassword(dummyHash, []byte(in.Password))
    WriteError(w, ErrUnauthorized)
    return
}
if !CheckPassword(u.PasswordHash, in.Password) {
    WriteError(w, ErrUnauthorized)
    return
}
```

`dummyHash` harus dibuat dengan **cost yang sama** dengan hash asli (misalnya sekali lewat `sync.Once`), kalau tidak waktunya tetap berbeda.

Register punya kebocoran yang mirip: `409 conflict` untuk email yang sudah ada. Untuk Linkpendek kita terima trade-off ini demi UX yang jelas, dan melindunginya dengan rate limit. Layanan yang lebih sensitif biasanya selalu menjawab "cek email kamu" lalu mengirim email verifikasi.

---

## 3. Session vs token HMAC untuk Linkpendek

Modul 12 › Session vs JWT membahas trade-off umumnya. Keputusan untuk proyek ini:

| Pertimbangan | Session di DB | Token HMAC (pilihan kita) |
|---|---|---|
| Storage tambahan | Tabel `sessions` + cleanup | Tidak ada |
| Cek per request | 1 query SQLite | 1 HMAC (~1 µs) |
| Logout instan | Ya | Tidak (hapus cookie di klien, token tetap valid sampai exp) |
| Rotasi kunci | Tidak relevan | Semua token lama tidak valid |
| Kompleksitas | Sedang | Rendah |

Kita memilih token karena Linkpendek adalah layanan kecil dengan data risiko rendah, dan TTL pendek (misalnya 24 jam) membatasi dampak token curian. Kalau kebutuhan berubah (misalnya "logout dari semua perangkat"), migrasi ke session cukup mengganti isi `RequireAuth` dan `Login`. Handler lain tidak tahu bedanya, karena mereka hanya memanggil `UserIDFrom(ctx)`. Inilah gunanya batas yang rapi.

### Format token

```
payload = "42.1767225600"                       (userID.expUnix)
p       = base64url(payload) = "NDIuMTc2NzIyNTYwMA"
sig     = base64url(HMAC-SHA256(secret, p))
token   = p + "." + sig
```

Dengan secret `kunci-rahasia`, hasilnya (dijalankan di Go 1.26):

```
NDIuMTc2NzIyNTYwMA.omErkICh0VH4FfQg9k4jviyYQOIDrqtC33Srx_aDXIc
```

Ini pada dasarnya JWT versi minimal tanpa header `alg`. Tidak adanya header justru menghilangkan satu kelas bug JWT yang terkenal (`alg: none`, kebingungan RS256/HS256), karena algoritmanya tidak bisa dipilih penyerang.

### Urutan verifikasi

```go
p, s, ok := strings.Cut(token, ".")
// 1. bentuk: tepat dua bagian
// 2. signature: decode s, bandingkan dengan HMAC(p) memakai hmac.Equal
// 3. baru setelah itu: decode p, parse userID dan exp
// 4. now >= exp → ErrTokenExpired
```

Kenapa signature dicek **sebelum** payload di-parse? Karena payload belum tepercaya sampai signature-nya terbukti. Mem-parse data yang belum diverifikasi membuka permukaan serangan (parser yang crash, error yang berbeda membocorkan informasi). Aturannya sederhana: **verify, then parse.**

### Cookie yang aman

```go
http.SetCookie(w, &http.Cookie{
    Name:     "session",
    Value:    token,
    Path:     "/",
    HttpOnly: true,                 // JavaScript tidak bisa membaca (mitigasi XSS)
    Secure:   true,                 // hanya dikirim lewat HTTPS
    SameSite: http.SameSiteLaxMode, // tidak ikut di POST lintas situs (mitigasi CSRF)
    Expires:  exp,
})
```

`SameSite=Lax` sudah memblokir sebagian besar CSRF untuk endpoint `POST`. Klien non-browser (CLI, integrasi) memakai header `Authorization: Bearer <token>` dan tidak terpengaruh CSRF sama sekali, karena browser tidak menambahkan header itu secara otomatis.

### RequireAuth dan context

```go
func RequireAuth(secret []byte, now func() time.Time, next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        tok := tokenDari(r) // Bearer dulu, lalu cookie
        id, err := VerifyToken(secret, tok, now())
        if err != nil {
            WriteError(w, ErrUnauthorized)
            return
        }
        next.ServeHTTP(w, r.WithContext(WithUserID(r.Context(), id)))
    })
}
```

User ID masuk ke context karena ia data **request-scoped** yang melintasi batas middleware → handler. Ini salah satu penggunaan `context.Value` yang sah (Modul 5 › context.Value). Key-nya bertipe unexported (`ctxKeyUserID struct{}`) dan aksesnya lewat fungsi bertipe (`UserIDFrom`), bukan `ctx.Value("user")` di mana-mana.

Yang **tidak** boleh masuk context: `*sql.DB`, logger global, config. Itu dependency, dan tempatnya di field struct handler.

---

## 4. Otorisasi per resource: menutup IDOR

```go
owned := func(r *http.Request) (Link, error) {
    uid, ok := UserIDFrom(r.Context())
    if !ok {
        return Link{}, ErrUnauthorized
    }
    l, err := store.LinkByCode(r.Context(), r.PathValue("code"))
    if err != nil {
        return Link{}, err // ErrNotFound
    }
    if !l.OwnedBy(uid) {
        return Link{}, ErrNotFound // sama persis dengan "tidak ada"
    }
    return l, nil
}
```

Beberapa catatan desain:

- **Satu fungsi, dipakai GET dan DELETE.** Bug IDOR paling sering muncul ketika GET dicek tapi DELETE (atau PATCH yang ditambah belakangan) lupa. Memusatkan cek di satu fungsi mengurangi peluang lupa.
- **Lebih baik lagi: filter di query.** Di versi SQLite (tahap 2), `DELETE FROM links WHERE code = ? AND owner_id = ?` lalu cek `RowsAffected() == 0 → ErrNotFound`. Ini sekaligus menghilangkan race antara "cek pemilik" dan "hapus".
- **Cek `!ok` tetap ditulis** walaupun handler "pasti" dipasang di belakang `RequireAuth`. Pertahanan berlapis: satu baris yang mencegah bug konfigurasi route berubah jadi kebocoran data.
- **Kode pendek bukan rahasia.** Kode 7 karakter base62 (tahap 1) punya ~3,5 triliun kemungkinan, tapi ia ada di setiap link yang dibagikan. Keamanan tidak boleh bergantung pada sulitnya menebak ID.

---

## 5. Rate limit per IP

Algoritma token bucket dan variannya sudah dibedah di Modul 13 › Rate Limiter. Keputusan di tahap ini adalah **di mana** dan **dengan kunci apa**.

### Di mana

Endpoint pembuatan link (`POST /api/links`) adalah target spam paling menarik: setiap link adalah peluang phishing gratis di domain kita. Endpoint `login` dan `register` juga layak dibatasi (brute force password, enumerasi). Redirect `GET /{code}` biasanya **tidak** dibatasi per IP, karena satu link viral memang menerima banyak klik dari NAT yang sama.

### Implementasi sendiri vs `x/time/rate`

```go
type bucket struct {
    tokens float64
    last   time.Time
}

func (l *IPRateLimiter) Allow(ip string) (bool, time.Duration) {
    l.mu.Lock()
    defer l.mu.Unlock()
    now := l.now()
    b, ok := l.buckets[ip]
    if !ok {
        b = &bucket{tokens: l.burst, last: now}
        l.buckets[ip] = b
    }
    b.tokens = min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.rate)
    b.last = now
    if b.tokens >= 1 {
        b.tokens--
        return true, 0
    }
    return false, time.Duration((1 - b.tokens) / l.rate * float64(time.Second))
}
```

Di production, `golang.org/x/time/rate` adalah pilihan yang sudah teruji: `rate.NewLimiter(r, burst)` per IP, lalu `lim.AllowN(now, 1)` (method `...N` menerima waktu eksplisit, jadi tetap bisa dites dengan jam palsu) atau `lim.ReserveN(now, 1).DelayFrom(now)` untuk menghitung `Retry-After`. Versi sendiri di soal ini sengaja ditulis untuk memastikan kamu paham isi ember, dan karena ia hanya ~20 baris.

### Kunci: IP yang mana?

```go
func ClientIP(r *http.Request) string {
    host, _, err := net.SplitHostPort(r.RemoteAddr)
    if err != nil {
        return r.RemoteAddr
    }
    return host
}
```

**Jangan pernah** mengambil IP dari `X-Forwarded-For` secara buta. Header itu dikirim klien. Bot cukup mengirim `X-Forwarded-For: <acak>` di setiap request dan rate limiter-mu akan membuat bucket baru setiap kali, alias tidak membatasi apa pun.

Kapan `X-Forwarded-For` boleh dipakai? Hanya jika aplikasi berjalan di belakang reverse proxy **tepercaya** (load balancer cloud, nginx milikmu) yang menimpa atau menambahkan header itu. Bahkan saat itu, ambil entri **paling kanan** yang ditambahkan proxy-mu, bukan entri pertama:

```
X-Forwarded-For: 6.6.6.6, 203.0.113.5
                 ▲         ▲
                 │         └── ditambahkan load balancer-mu: ini IP asli klien
                 └──────────── dikirim klien: bisa apa saja
```

Implementasinya biasanya berupa konfigurasi `TRUSTED_PROXY_HOPS=1` yang menentukan berapa entri dari kanan yang dipercaya. Sampai kamu benar-benar deploy di belakang proxy (tahap 4), `RemoteAddr` adalah satu-satunya sumber yang jujur.

Catatan lain: untuk IPv6, satu pelanggan sering memegang satu blok `/64` utuh. Rate limit per alamat IPv6 penuh bisa diakali dengan berganti alamat. Limiter yang serius menormalkan IPv6 ke prefix `/64`.

### Memori: cleanup

Setiap IP baru menambah satu entri map. Tanpa pembersihan, serangan dari jutaan IP berbeda (atau sekadar berbulan-bulan trafik normal) menghabiskan memori. `Cleanup(idle)` menghapus bucket yang lama tidak dipakai. Bucket yang idle lebih lama dari `burst/rate` detik pasti sudah penuh lagi, jadi menghapusnya tidak mengubah perilaku limiter sama sekali. Panggil dari goroutine dengan ticker yang berhenti ketika context aplikasi dibatalkan:

```go
go func() {
    t := time.NewTicker(time.Minute)
    defer t.Stop()
    for {
        select {
        case <-ctx.Done():
            return
        case <-t.C:
            lim.Cleanup(10 * time.Minute)
        }
    }
}()
```

### Respons 429

```go
secs := int64(math.Ceil(wait.Seconds()))
w.Header().Set("Retry-After", strconv.FormatInt(max(secs, 1), 10))
WriteErrorCode(w, http.StatusTooManyRequests, "rate_limited", "terlalu banyak permintaan")
```

`Retry-After` dibulatkan **ke atas**: membulatkan 0,5 detik ke bawah menjadi 0 membuat klien yang patuh langsung mencoba lagi dan ditolak lagi. Header di-set **sebelum** `WriteErrorCode` memanggil `WriteHeader`, karena header yang di-set sesudahnya diabaikan.

### Keterbatasan limiter in-memory

Limiter ini hidup di memori satu proses. Dengan 3 replika di belakang load balancer, batas efektifnya menjadi ~3x lipat. Untuk banyak layanan itu cukup. Kalau batasnya harus global, simpan state di Redis (`INCR` + `EXPIRE`, atau skrip Lua token bucket). Mulai dari yang sederhana, dan ganti hanya bila angka menunjukkan perlu.

---

## 6. Observability: request ID, log, metrik RED

### Request ID

```go
id := r.Header.Get("X-Request-ID")
if !validRequestID(id) {
    b := make([]byte, 16)
    rand.Read(b)
    id = hex.EncodeToString(b)
}
w.Header().Set("X-Request-ID", id)
next.ServeHTTP(w, r.WithContext(WithRequestID(r.Context(), id)))
```

Menerima ID dari klien berguna ketika ada gateway di depan yang sudah membuat ID, sehingga jejak bisa diikuti lintas layanan. Tapi nilainya **wajib divalidasi**: header yang mengandung newline atau 10 KB teks akan masuk ke setiap log line (log injection, log bloat). Di sistem yang sudah memakai OpenTelemetry (Modul 11 › Tracing), trace ID mengambil peran ini.

### Satu log per request

```go
start := now()
sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
next.ServeHTTP(sw, r)
dur := now().Sub(start)
logger.LogAttrs(r.Context(), level, "request",
    slog.String("request_id", RequestIDFrom(r.Context())),
    slog.String("method", r.Method),
    slog.String("route", route),
    slog.Int("status", sw.status),
    slog.Int("bytes", sw.bytes),
    slog.Int64("duration_ms", dur.Milliseconds()))
```

- `statusWriter` membungkus `ResponseWriter` untuk menangkap status dan jumlah byte (Modul 6 › Middleware, bagian ResponseWriter wrapping). Status default **200**: handler yang langsung `Write` tanpa `WriteHeader` menghasilkan 200.
- Tambahkan `Unwrap() http.ResponseWriter` supaya `http.ResponseController` masih bisa mencapai `Flush`/`SetWriteDeadline` milik writer asli.
- Level log mengikuti status: 5xx = `ERROR` (masalah kita), 4xx = `INFO` (masalah klien). Mengirim 4xx ke level ERROR membuat alert berbunyi setiap kali bot menebak URL.
- `LogAttrs` dengan `slog.String`/`slog.Int` menghindari alokasi `any` (Modul 11 › slog).

### Route, bukan path

Label metrik dan field `route` harus berupa **pattern** (`GET /api/links/{code}`), bukan path (`/api/links/aZ3k9Qx`). Dengan path, setiap kode link menjadi seri metrik baru, dan memori metrik tumbuh tanpa batas (kardinalitas meledak, Modul 11 › Metrics). Sejak Go 1.23, `ServeMux` mengisi `r.Pattern` dengan pattern yang cocok.

Ada jebakan halus di sini. `ServeMux` menulis `r.Pattern` ke objek `*http.Request` **yang ia terima**. Middleware di luar mux hanya bisa melihatnya kalau ia meneruskan pointer request yang sama. Dijalankan di Go 1.26:

```go
direct := func(w http.ResponseWriter, r *http.Request) {
    mux.ServeHTTP(w, r)
    fmt.Printf("langsung: %q\n", r.Pattern)
}
copied := func(w http.ResponseWriter, r *http.Request) {
    mux.ServeHTTP(w, r.WithContext(r.Context()))
    fmt.Printf("lewat WithContext: %q\n", r.Pattern)
}
```

Output:

```
langsung: "GET /api/links/{code}"
lewat WithContext: ""
```

`r.WithContext` membuat **salinan** request, dan mux mengisi `Pattern` di salinan itu. Karena itu `Observe` dipasang **tepat di luar** mux (hanya dipisah oleh `Recover`, yang meneruskan `r` apa adanya), sedangkan `RequestID` (yang memakai `WithContext`) dipasang di luar `Observe`. Kalau `Pattern` kosong (route tidak cocok → 404), pakai label tetap `"unmatched"`.

### Metrik RED

```go
type RouteStats struct {
    Requests      int64         // Rate
    Errors        int64         // Errors (status >= 500)
    TotalDuration time.Duration // Duration
}
```

Ini versi paling sederhana yang masih berguna: rata-rata latensi = `TotalDuration / Requests`, error rate = `Errors / Requests`. Versi production memakai histogram (Modul 11 › Metrics) supaya bisa melihat p99, karena rata-rata menyembunyikan ekor yang lambat. Snapshot mengembalikan **salinan** map (`maps.Clone`), supaya pembaca (endpoint `/metrics` di port admin, tahap 4) tidak berbagi map dengan writer.

Kenapa 4xx tidak dihitung sebagai error? Karena RED mengukur kesehatan **layanan**. Lonjakan 404 karena bot bukan berarti layananmu rusak. Kalau perlu, simpan breakdown per kelas status sebagai metrik terpisah.

---

## 7. Recover: panic tidak boleh menjadi koneksi putus

`net/http` sebenarnya sudah me-recover panic per koneksi: ia mencetak stack trace ke log server dan **menutup koneksi** tanpa response. Klien melihat "connection reset", tidak ada JSON error, tidak ada request ID, dan log-nya tidak terstruktur. Middleware `Recover` mengubahnya menjadi 500 yang rapi (Modul 3 › panic, recover & Batas Aplikasi):

```go
defer func() {
    v := recover()
    if v == nil {
        return
    }
    if v == http.ErrAbortHandler {
        panic(v) // sinyal resmi untuk membatalkan response; biarkan net/http menanganinya
    }
    logger.ErrorContext(r.Context(), "panic",
        slog.String("panic", fmt.Sprint(v)),
        slog.String("request_id", RequestIDFrom(r.Context())),
        slog.String("stack", string(debug.Stack())))
    WriteError(w, errors.New("panic")) // → 500 internal, pesan generik
}()
next.ServeHTTP(w, r)
```

Batasannya:

- `recover` hanya menangkap panic di **goroutine yang sama**. Kalau handler menjalankan `go func() { ... panic ... }()`, seluruh proses mati. Goroutine latar belakang (misalnya flusher klik dari tahap 2) butuh recover-nya sendiri.
- Kalau handler sudah menulis sebagian body sebelum panic, status 200 sudah terkirim dan tidak bisa diubah. `WriteError` di sini hanya akan menghasilkan log "superfluous WriteHeader". Itu sebabnya handler sebaiknya menyiapkan seluruh response sebelum menulis.
- Detail panic masuk **log**, tidak pernah ke body response.

---

## 8. Validasi input & batas ukuran body

Setiap byte dari klien adalah input tak tepercaya. Untuk endpoint JSON:

```go
dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
dec.DisallowUnknownFields()
if err := dec.Decode(&in); err != nil {
    var tooBig *http.MaxBytesError
    if errors.As(err, &tooBig) {
        WriteErrorCode(w, 413, "payload_too_large", "body terlalu besar")
        return
    }
    WriteError(w, &ValidationError{Fields: map[string]string{"body": "JSON tidak valid"}})
    return
}
```

- **`http.MaxBytesReader`**, bukan `io.LimitReader`. `LimitReader` memotong diam-diam (body 2 MB dibaca 1 MB pertama, mungkin masih JSON valid). `MaxBytesReader` mengembalikan `*http.MaxBytesError` (pesannya `http: request body too large`) dan memberi tahu server untuk menutup koneksi. Lihat Modul 6 › http.Server.
- **`DisallowUnknownFields`** menolak `{"email":..,"password":..,"admin":true}`. Field liar tidak berbahaya kalau struct-mu tidak punya field `Admin`, tapi menolaknya membuat kesalahan ketik di klien ketahuan lebih awal, dan mencegah mass assignment ketika struct input suatu hari berbagi tipe dengan model domain.
- **Kumpulkan semua error field** dalam satu `ValidationError` (desain tahap 1), supaya klien bisa menampilkan semua kesalahan form sekaligus.
- **Normalisasi sebelum validasi**: email di-trim dan di-lowercase dulu, baru dicek dan disimpan. Kalau tidak, `Ani@x.id` dan `ani@x.id` menjadi dua akun.
- **`mail.ParseAddress` menerima terlalu banyak**: `"Budi <budi@contoh.id>"` lolos. Cek bahwa `addr.Address == input` untuk memastikan input hanya berisi alamat.

---

## 9. Menguji semuanya tanpa sleep dan tanpa jaringan

| Komponen | Cara menguji |
|---|---|
| bcrypt | `bcrypt.MinCost` di test, cost asli di production (field konfigurasi) |
| Token | Jam sebagai argumen `now time.Time`; token palsu dibuat dengan implementasi acuan di test |
| Middleware auth | `httptest.NewRecorder` + handler `next` yang mencatat apakah ia dipanggil |
| Rate limit | `FakeClock.Advance` (pendukung.go), bukan `time.Sleep`. Lihat Modul 9 › Test Double |
| Log | `slog.NewJSONHandler(&buf, nil)` lalu `json.Unmarshal` setiap baris |
| Metrik | `Snapshot()` dibandingkan dengan nilai yang diharapkan |
| Recover | Handler yang sengaja `panic` di dalam `ServeMux` sungguhan |

Prinsip yang sama dengan tahap sebelumnya: **semua sumber nondeterminisme (waktu, acak, I/O) masuk lewat parameter.** Test yang butuh `time.Sleep(2 * time.Second)` untuk menguji rate limit adalah tanda desain yang belum di-inject. Untuk kode yang memakai `time.Now`/`time.Sleep` langsung dan tidak bisa diubah, `testing/synctest` (Modul 9 › testing/synctest) adalah jalan keluarnya.

---

## 10. Checklist hardening

1. **Password**: bcrypt, cost dari konfigurasi, validasi 8..72 **byte**, tidak pernah di-log atau dikirim balik.
2. **Login**: pesan dan body identik untuk email salah dan password salah; dummy bcrypt untuk menyamakan waktu.
3. **Token**: HMAC-SHA256, `hmac.Equal`, verify-then-parse, TTL pendek, secret ≥ 32 byte dari env (tahap 1 › Config).
4. **Cookie**: `HttpOnly`, `Secure`, `SameSite=Lax`, `Path=/`, `Expires`.
5. **Otorisasi**: cek pemilik di setiap operasi resource; bukan milik = 404; idealnya filter `owner_id` di query.
6. **Rate limit**: di endpoint create/login/register; kunci dari `RemoteAddr` kecuali di belakang proxy tepercaya; `Retry-After` dibulatkan ke atas; cleanup berkala.
7. **Body**: `MaxBytesReader` → 413; `DisallowUnknownFields`; normalisasi lalu validasi.
8. **Request ID**: divalidasi, dikembalikan di response, ada di setiap log.
9. **Log**: satu baris per request; route pattern, bukan path; 5xx = ERROR.
10. **Metrik**: RED per route, label berkardinalitas rendah.
11. **Recover**: di dalam Observe, re-panic `http.ErrAbortHandler`, detail ke log bukan ke klien.
12. **Urutan**: `RequestID → Observe → Recover → mux → (RateLimit → RequireAuth → handler)`.

---

## Ringkasan

- Tahap ini mengganti `X-User-ID` palsu dengan autentikasi sungguhan dan membungkus aplikasi dengan rantai middleware yang urutannya disengaja.
- Password disimpan sebagai hash bcrypt dengan cost yang bisa dikonfigurasi. Login tidak boleh membocorkan keberadaan email, baik lewat pesan maupun waktu.
- Token HMAC stateless dipilih karena sederhana dan cukup untuk risiko Linkpendek. Verifikasi signature dulu, baru parse payload, dan selalu dengan `hmac.Equal`.
- User ID masuk ke context lewat key unexported dan helper bertipe. Dependency tidak masuk context.
- Otorisasi per resource menjawab 404 untuk "tidak ada" dan "bukan milikmu", supaya kode milik orang lain tidak bisa dipetakan.
- Rate limit token bucket per IP memakai jam yang di-inject, kunci dari `RemoteAddr`, `Retry-After` yang dibulatkan ke atas, dan cleanup berkala.
- Observability = request ID + satu log terstruktur per request + metrik RED per route pattern. `r.Pattern` hanya terlihat oleh middleware yang meneruskan pointer request yang sama ke mux.
- Recover mengubah panic menjadi 500 JSON yang rapi dan tercatat. Ia harus berada di dalam middleware logging.
- `MaxBytesReader` + `DisallowUnknownFields` + validasi terkumpul menutup input yang terlalu besar dan tidak terduga.

Lanjut ke tab **Latihan** untuk merakit semua lapisan ini. Di tahap 4 kita akan membungkusnya dengan graceful shutdown, health check, dan Docker.

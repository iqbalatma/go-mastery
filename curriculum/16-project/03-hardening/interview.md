# Interview: Auth, Rate Limit, Observability

Di interview backend, bagian ini jarang ditanyakan sebagai trivia terpisah. Biasanya muncul sebagai pertanyaan desain ("bagaimana kamu mengamankan API ini?") atau sebagai review kode ("apa yang salah dengan handler login ini?"). Interviewer mencari dua hal: kamu tahu **ancaman konkretnya** (bukan sekadar "pakai JWT"), dan kamu bisa menjelaskan **trade-off** dari pilihanmu. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda autentikasi dan otorisasi? Beri contoh bug untuk masing-masing.

<details><summary>Lihat jawaban</summary>

- **Autentikasi** menjawab "kamu siapa". Bug contoh: token tidak diverifikasi signature-nya, atau server mempercayai header `X-User-ID` dari klien (persis placeholder tahap 2 Linkpendek).
- **Otorisasi** menjawab "kamu boleh apa terhadap resource ini". Bug contoh: IDOR, yaitu `DELETE /api/links/{code}` yang menghapus link tanpa mengecek pemiliknya. User sudah terautentikasi dengan benar, tapi bisa menghapus milik orang lain.

Poin plus: otorisasi per resource tidak bisa sepenuhnya jadi middleware generik, karena ia butuh resource-nya dimuat dulu. Tempatnya di handler/service, idealnya di query (`WHERE code = ? AND owner_id = ?`).

</details>

### Kenapa bcrypt, bukan SHA-256 dengan salt?

<details><summary>Lihat jawaban</summary>

SHA-256 dirancang **cepat**: GPU bisa menghitung miliaran hash per detik, sehingga brute force password lemah dari database bocor menjadi murah. bcrypt sengaja **lambat** dan punya **cost** yang bisa dinaikkan seiring hardware makin cepat. Salt dan cost tersimpan di dalam hash itu sendiri, jadi tidak perlu kolom tambahan. Alternatif modern: argon2id (juga memory-hard), tersedia di `golang.org/x/crypto/argon2`.

Jebakan bcrypt yang perlu disebut: hanya 72 byte pertama yang dipakai. `x/crypto/bcrypt` sekarang menolak input lebih panjang, jadi validasi panjang (dalam byte) di handler.

</details>

### Bagaimana endpoint login bisa membocorkan email mana yang terdaftar, dan bagaimana mencegahnya?

<details><summary>Lihat jawaban</summary>

Dua saluran:

1. **Pesan/status berbeda**: "email tidak ditemukan" vs "password salah". Perbaiki dengan satu respons generik yang identik byte per byte.
2. **Waktu respons**: email tidak ada → return instan; email ada → bcrypt ~50 ms. Perbaiki dengan tetap menjalankan `bcrypt.CompareHashAndPassword` terhadap hash dummy dengan cost yang sama.

Tambahkan rate limit di endpoint login untuk membatasi percobaan. Register dengan `409 conflict` juga membocorkan; untuk layanan sensitif, alur "cek email kamu" lebih aman.

</details>

### Session di server atau token stateless? Kapan memilih masing-masing?

<details><summary>Lihat jawaban</summary>

- **Session** (ID acak di cookie, data di DB/Redis): logout dan pencabutan instan, mudah melihat "sesi aktif", tapi butuh storage dan satu lookup per request.
- **Token bertanda tangan** (HMAC/JWT): tanpa storage, verifikasi murah dan bisa di banyak replika tanpa state bersama, tapi tidak bisa dicabut sebelum kedaluwarsa tanpa menambah daftar hitam (yang membuatnya stateful lagi).

Pilih session jika pencabutan instan penting (perbankan, admin panel). Pilih token berumur pendek jika layanan sederhana atau stateless lintas layanan. Di Linkpendek kita memilih token HMAC 24 jam karena risikonya rendah, dan karena handler hanya bergantung pada `UserIDFrom(ctx)`, migrasi ke session nanti tidak menyentuh handler.

</details>

### Kenapa memverifikasi signature harus dengan `hmac.Equal`, bukan `==` atau `bytes.Equal`?

<details><summary>Lihat jawaban</summary>

`==` dan `bytes.Equal` berhenti di byte pertama yang berbeda. Waktu eksekusinya membocorkan berapa byte awal yang sudah benar, dan dengan cukup banyak percobaan penyerang bisa menebak signature byte demi byte (timing attack). `hmac.Equal` (dan `crypto/subtle.ConstantTimeCompare`) selalu membandingkan seluruh panjang.

Satu lagi: verifikasi signature **sebelum** mem-parse payload. Data yang belum terverifikasi tidak boleh menyentuh parser atau memengaruhi pesan error.

</details>

### Link milik user lain diminta. 403 atau 404?

<details><summary>Lihat jawaban</summary>

404. Dengan 403, penyerang bisa membedakan "kode ini ada tapi bukan milikmu" dari "kode ini tidak ada", lalu memetakan resource milik orang lain. Body 404 untuk kedua kasus harus identik. 403 tetap tepat untuk kasus di mana keberadaan resource bukan rahasia, misalnya user biasa mengakses endpoint admin yang memang publik diketahui.

</details>

### Rate limiter per IP: dari mana IP-nya diambil?

<details><summary>Lihat jawaban</summary>

Dari `r.RemoteAddr` (lewat `net.SplitHostPort`), kecuali aplikasi berjalan di belakang reverse proxy **tepercaya**. `X-Forwarded-For` dikirim klien dan bisa dipalsukan: bot cukup mengirim nilai acak per request untuk mendapat bucket baru setiap kali. Di belakang proxy, ambil entri dari **kanan** sebanyak jumlah hop tepercaya, bukan entri pertama.

Poin plus: untuk IPv6, normalkan ke prefix `/64`, karena satu pelanggan biasanya memegang seluruh blok itu.

</details>

### Rate limiter in-memory dan aplikasi berjalan di 3 replika. Apa dampaknya?

<details><summary>Lihat jawaban</summary>

Setiap replika punya bucket sendiri, jadi batas efektif menjadi sekitar 3x (tergantung distribusi load balancer). Untuk mencegah spam kasar, ini sering sudah cukup. Kalau batasnya harus tepat secara global (misalnya kuota berbayar), simpan state di Redis dengan operasi atomik (skrip Lua token bucket atau `INCR` + `EXPIRE` untuk fixed window). Selain itu, map per-IP harus dibersihkan berkala supaya memori tidak tumbuh tanpa batas.

</details>

### Apa itu metrik RED, dan kenapa label route harus pattern, bukan path?

<details><summary>Lihat jawaban</summary>

RED = **Rate** (request per detik), **Errors** (request gagal, biasanya 5xx), **Duration** (distribusi latensi). Tiga metrik ini cukup untuk menjawab "apakah layanan sehat dari sisi pengguna".

Label route harus pattern (`GET /api/links/{code}`) karena setiap nilai label unik membuat seri metrik baru. Dengan path, setiap kode link adalah seri baru, sehingga memori Prometheus/aplikasi meledak (kardinalitas tinggi). Di Go 1.23+, `r.Pattern` diisi oleh `ServeMux`.

</details>

### Kenapa butuh middleware recover kalau `net/http` sudah me-recover panic?

<details><summary>Lihat jawaban</summary>

Recovery bawaan `net/http` mencetak stack trace ke log server (tidak terstruktur, tanpa request ID) dan **menutup koneksi** tanpa response, sehingga klien melihat connection reset. Middleware recover mengubahnya menjadi 500 JSON yang konsisten, log terstruktur dengan request ID, dan metrik error yang tercatat (jika dipasang di dalam middleware observability).

Batasannya: hanya menangkap panic di goroutine yang sama, dan `http.ErrAbortHandler` harus di-panic-kan ulang karena itu sinyal pembatalan yang disengaja.

</details>

### Kenapa `http.MaxBytesReader`, bukan `io.LimitReader`?

<details><summary>Lihat jawaban</summary>

`io.LimitReader` mengembalikan EOF biasa saat batas tercapai: body terpotong diam-diam dan handler tidak tahu ada pelanggaran. `http.MaxBytesReader` mengembalikan `*http.MaxBytesError` yang bisa dideteksi dengan `errors.As` untuk membalas 413, dan memberi tahu server untuk menutup koneksi sehingga sisa body tidak perlu dibaca. Detailnya di Modul 6 › http.Server.

</details>

### Apa yang boleh dan tidak boleh disimpan di `context.Context` dalam rantai middleware ini?

<details><summary>Lihat jawaban</summary>

Boleh: data **request-scoped** yang melintasi batas API, seperti user ID terautentikasi, request ID, trace span. Simpan dengan key bertipe unexported dan akses lewat helper bertipe (`UserIDFrom(ctx) (int64, bool)`).

Tidak boleh: dependency seperti `*sql.DB`, logger aplikasi, config, atau parameter opsional fungsi. Itu membuat dependency tersembunyi dan tidak bisa dicek compiler. Tempatnya di field struct yang dirakit di `main` (Modul 5 › context.Value).

</details>

---

## Tebak Output

### Soal 1

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /api/links/{code}", func(w http.ResponseWriter, r *http.Request) {})

h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    mux.ServeHTTP(w, r.WithContext(r.Context()))
    fmt.Printf("%q\n", r.Pattern)
})
h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/links/abc", nil))
```

<details><summary>Lihat jawaban</summary>

`""`

`r.WithContext` membuat salinan request. `ServeMux` mengisi `Pattern` di salinan itu, bukan di `r` milik middleware. Kalau `mux.ServeHTTP(w, r)` dipanggil langsung, outputnya `"GET /api/links/{code}"`. Ini sebabnya middleware metrik harus dipasang langsung di luar mux, dan middleware yang memakai `WithContext` (request ID, auth) dipasang di luarnya.

</details>

### Soal 2

```go
func catat(nama string, next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        fmt.Println("masuk", nama)
        next.ServeHTTP(w, r)
        fmt.Println("keluar", nama)
    })
}

h := catat("A", catat("B", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    fmt.Println("handler")
})))
h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
```

<details><summary>Lihat jawaban</summary>

```
masuk A
masuk B
handler
keluar B
keluar A
```

Middleware terluar masuk pertama dan keluar terakhir. Kalau handler panic dan `B` adalah recover sedangkan `A` adalah logging, `A` tetap mencatat request-nya. Kalau dibalik, "keluar A" tidak pernah tercetak untuk request yang panic.

</details>

### Soal 3

```go
var in struct{ Email, Password string }
dec := json.NewDecoder(strings.NewReader(`{"email":"a@b.id","password":"x","admin":true}`))
dec.DisallowUnknownFields()
fmt.Println(dec.Decode(&in))
fmt.Println(in.Email)
```

<details><summary>Lihat jawaban</summary>

```
json: unknown field "admin"
a@b.id
```

Decode gagal, tapi field yang sudah dibaca **sebelum** field asing tetap terisi. Jangan pernah memakai struct hasil decode yang gagal. Perhatikan juga bahwa `"email"` cocok dengan field `Email` karena `encoding/json` mencocokkan nama secara case-insensitive.

</details>

### Soal 4

```go
a, err := mail.ParseAddress("Budi <budi@contoh.id>")
fmt.Println(a.Address, a.Name, err)
```

<details><summary>Lihat jawaban</summary>

```
budi@contoh.id Budi <nil>
```

`mail.ParseAddress` mem-parse format RFC 5322 lengkap, termasuk nama tampilan. Kalau kamu hanya mengecek `err == nil`, input `"Budi <budi@contoh.id>"` dianggap email valid dan tersimpan apa adanya. Bandingkan `a.Address == input` untuk memastikan input hanya berisi alamat.

</details>

### Soal 5

```go
// rate 1 token/detik, burst 3, bucket mulai penuh, now tidak berubah
for range 5 {
    fmt.Print(allow(now), " ")
}
fmt.Println()
now = now.Add(2 * time.Second)
fmt.Println(allow(now), allow(now), allow(now))
```

<details><summary>Lihat jawaban</summary>

```
true true true false false
true true false
```

Burst 3 menghabiskan bucket. Dua detik kemudian bucket terisi 2 token (bukan kembali penuh 3), jadi dua request lolos dan yang ketiga ditolak.

</details>

---

## Live Coding

### Tulis middleware yang menangkap status code response untuk logging. Apa jebakannya?

<details><summary>Lihat jawaban</summary>

```go
type statusWriter struct {
    http.ResponseWriter
    status, bytes int
    wrote         bool
}

func (w *statusWriter) WriteHeader(code int) {
    if !w.wrote {
        w.status, w.wrote = code, true
    }
    w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
    w.wrote = true // Write tanpa WriteHeader = 200 implisit
    n, err := w.ResponseWriter.Write(p)
    w.bytes += n
    return n, err
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func Logging(logger *slog.Logger, next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        start := time.Now()
        sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
        next.ServeHTTP(sw, r)
        logger.LogAttrs(r.Context(), slog.LevelInfo, "request",
            slog.String("route", r.Pattern),
            slog.Int("status", sw.status),
            slog.Duration("dur", time.Since(start)))
    })
}
```

Jebakan yang perlu disebut:

- Status default harus 200, karena handler yang hanya `Write` tidak pernah memanggil `WriteHeader`.
- Hanya `WriteHeader` pertama yang berlaku; panggilan berikutnya diabaikan `net/http` (dengan log "superfluous").
- Embedding menyembunyikan interface opsional (`http.Flusher`, `http.Hijacker`). `Unwrap` membuat `http.ResponseController` tetap bisa mencapainya. Untuk SSE/WebSocket ini penting.
- Gunakan route pattern, bukan path, untuk label.

</details>

### Implementasikan token bucket per key yang bisa dites tanpa sleep.

<details><summary>Lihat jawaban</summary>

```go
type Limiter struct {
    mu      sync.Mutex
    rate    float64 // token per detik
    burst   float64
    now     func() time.Time
    buckets map[string]*bucket
}

type bucket struct {
    tokens float64
    last   time.Time
}

func (l *Limiter) Allow(key string) (bool, time.Duration) {
    l.mu.Lock()
    defer l.mu.Unlock()
    now := l.now()
    b, ok := l.buckets[key]
    if !ok {
        b = &bucket{tokens: l.burst, last: now}
        l.buckets[key] = b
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

Hal yang ingin didengar interviewer: waktu di-inject (test memakai jam palsu), satu mutex melindungi map dan isi bucket, bucket baru mulai penuh, isi ulang dibatasi burst, retry-after dihitung (bukan konstanta), dan ada strategi pembersihan bucket idle. Sebutkan juga bahwa di production kamu akan memakai `golang.org/x/time/rate` kecuali ada alasan kuat.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Pemikiran berbasis ancaman.** Untuk setiap kontrol, sebut serangan yang dicegahnya: bcrypt → database bocor; dummy compare → enumerasi lewat waktu; 404 → pemetaan resource; `RemoteAddr` → spoofing `X-Forwarded-For`; `MaxBytesReader` → kehabisan memori.
- **Urutan middleware yang beralasan.** Mampu menggambar rantai `RequestID → Observe → Recover → mux → RateLimit → RequireAuth → handler` dan menjelaskan kenapa setiap posisi dipilih.
- **Trade-off, bukan dogma.** "JWT selalu lebih baik" atau "session selalu lebih aman" adalah red flag. Jawaban yang baik dimulai dengan "tergantung kebutuhan pencabutan dan topologi deployment".
- **Testability.** Menyebut injeksi jam dan cost bcrypt yang dikonfigurasi menunjukkan kamu pernah menulis test untuk kode semacam ini.

**Red flag yang harus dihindari:**

- Menyimpan password dengan SHA-256/MD5, atau "mengenkripsi" password (enkripsi bisa dibalik).
- Membandingkan token/signature dengan `==`.
- Rate limit berdasarkan `X-Forwarded-For` tanpa menyebut proxy tepercaya.
- Mengembalikan detail error internal (pesan SQL, stack trace) ke klien.
- Memasukkan `*sql.DB` atau logger ke `context.Value`.
- Label metrik berisi user ID, email, atau path mentah.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari peta: "Ada empat lapisan: identitas, izin, laju, dan visibilitas."
2. Untuk tiap lapisan, sebut satu ancaman dan satu kontrol konkret, lengkap dengan nama fungsi Go-nya.
3. Tutup dengan batasan: "Limiter ini in-memory, jadi dengan banyak replika batasnya longgar. Kalau itu jadi masalah, saya pindahkan ke Redis."

**Pertanyaan balik yang bagus:** "Bagaimana tim kalian menangani pencabutan sesi, misalnya ketika user mengganti password?" Pertanyaan ini menunjukkan kamu paham batas utama token stateless.

# Interview: Middleware Chain & ResponseWriter Wrapping

Middleware adalah topik favorit interview backend Go karena menguji banyak hal sekaligus: closure, interface, context, urutan eksekusi, dan detail `net/http` yang hanya diketahui orang yang pernah men-debug production. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa itu middleware di Go, dan kenapa bentuknya `func(http.Handler) http.Handler`?

<details><summary>Lihat jawaban</summary>

Middleware adalah fungsi yang menerima handler dan mengembalikan handler baru yang membungkusnya, sehingga bisa menjalankan logika sebelum/sesudah handler asli atau menghentikan request. Bentuk `func(http.Handler) http.Handler` dipilih karena hanya bergantung pada `net/http`, input dan output-nya bertipe sama sehingga bisa ditumpuk tanpa batas, dan kompatibel dengan router apa pun. Middleware yang butuh konfigurasi memakai factory: `func CORS(cfg) func(http.Handler) http.Handler`.

</details>

### Jelaskan urutan eksekusi `Chain(h, A, B, C)`.

<details><summary>Lihat jawaban</summary>

`Chain(h, A, B, C)` = `A(B(C(h)))`. Saat request masuk: A, B, C, lalu h. Saat keluar (kode setelah `next.ServeHTTP`): C, B, A. Seperti bawang: lapisan terluar adalah yang pertama di daftar. Jika B tidak memanggil `next`, C dan h tidak pernah berjalan, tapi bagian "keluar" A tetap berjalan.

</details>

### Bagaimana kamu menyusun urutan Recover, RequestID, Logging, CORS, dan Auth? Kenapa?

<details><summary>Lihat jawaban</summary>

Umumnya: Recover (terluar, menangkap panic dari semua lapisan) → RequestID (supaya log dan error punya ID) → Logging/Metrics (mencatat semua request termasuk yang ditolak, 404, 405) → CORS (preflight dijawab sebelum Auth, karena preflight tidak membawa `Authorization`) → mux → Auth per route → handler.

Poin senior: sebutkan gejala konkret salah urutan, misalnya "API jalan di Postman tapi gagal di browser" untuk Auth di luar CORS, atau "404 tidak tercatat" untuk logging yang dipasang per route.

</details>

### Bagaimana middleware mengoper data ke handler? Apa yang boleh dan tidak boleh disimpan di context?

<details><summary>Lihat jawaban</summary>

Lewat `r.WithContext(context.WithValue(r.Context(), key, val))`, lalu request **baru** itu yang diteruskan ke `next`. Key memakai tipe privat (`type ctxKey int`) untuk mencegah tabrakan, dan package menyediakan accessor ber-tipe (`UserFrom(ctx)`).

Boleh: data berskala request yang melintasi batas API (request ID, user terautentikasi, trace span). Tidak boleh: dependency (DB, logger, config), parameter opsional fungsi, atau data mutable yang dibagi goroutine.

</details>

### Kenapa membungkus ResponseWriter bisa merusak streaming atau WebSocket?

<details><summary>Lihat jawaban</summary>

Writer asli dari server mengimplementasikan interface opsional: `http.Flusher`, `http.Hijacker`, `io.ReaderFrom`. Struct yang meng-embed `http.ResponseWriter` hanya mempromosikan tiga method milik interface itu. Akibatnya `w.(http.Flusher)` gagal di balik wrapper: SSE berhenti streaming, WebSocket gagal upgrade, dan `io.Copy` kehilangan jalur `sendfile`.

Solusi modern (Go 1.20+): setiap wrapper punya `Unwrap() http.ResponseWriter`, dan kode pemakai memanggil `http.NewResponseController(w).Flush()` / `.Hijack()` / `.SetWriteDeadline()`, yang menelusuri rantai `Unwrap` sampai menemukan implementasinya. Jika tidak ketemu, error-nya membungkus `http.ErrNotSupported`.

</details>

### Apa yang harus diperhatikan saat menulis wrapper untuk mencatat status code?

<details><summary>Lihat jawaban</summary>

1. Catat status **pertama**, karena itu yang diterima klien. `WriteHeader` berikutnya diabaikan server.
2. `Write` tanpa `WriteHeader` berarti 200.
3. Tetap teruskan `WriteHeader`/`Write` ke writer asli dan hitung byte dari nilai `n` yang dikembalikan writer asli.
4. Tambahkan `Unwrap()`.
5. (Teliti) abaikan status 1xx informational sebagai status final.

</details>

### Apa yang dilakukan net/http jika handler panic, dan kenapa tetap butuh middleware recover?

<details><summary>Lihat jawaban</summary>

Server me-recover panic per koneksi, mencetak `http: panic serving <addr>: <nilai>` beserta stack trace ke `ErrorLog`, lalu menutup koneksi. Proses tidak mati, tapi klien hanya melihat EOF/koneksi reset tanpa status. Middleware recover memberi response 500 yang rapi, log terstruktur dengan request ID, dan metrik error.

Detail penting: teruskan `http.ErrAbortHandler` (panic sengaja untuk membatalkan response), dan ingat bahwa panic di goroutine yang dijalankan handler **tidak** tertangkap middleware apa pun. Goroutine itu harus punya `recover` sendiri, atau seluruh proses crash.

</details>

### Jelaskan CORS dan preflight. Apa kesalahan konfigurasi yang paling berbahaya?

<details><summary>Lihat jawaban</summary>

CORS adalah mekanisme browser: sebelum request lintas origin yang tidak sederhana (method selain GET/POST/HEAD, header custom, JSON content type), browser mengirim preflight `OPTIONS` dengan `Origin` dan `Access-Control-Request-Method`. Server menjawab dengan header `Access-Control-Allow-*`. Jika cocok, browser mengirim request sebenarnya.

Kesalahan berbahaya: memantulkan `Origin` apa pun tanpa whitelist sambil mengizinkan credentials, yang membuat situs mana pun bisa membaca data user yang sedang login. Kesalahan lain: lupa `Vary: Origin` (cache menyajikan header origin yang salah) dan memakai `*` bersama `Allow-Credentials: true` (ditolak browser).

</details>

---

## Tebak Output

### Soal 1

```go
mw := func(name string, stop bool) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            fmt.Print(name, ">")
            if stop {
                http.Error(w, "stop", 403)
                return
            }
            next.ServeHTTP(w, r)
            fmt.Print("<", name)
        })
    }
}
app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Print("[app]") })
h := mw("A", false)(mw("B", true)(mw("C", false)(app)))
rr := httptest.NewRecorder()
h.ServeHTTP(rr, httptest.NewRequest("GET", "/", nil))
fmt.Println(" status", rr.Code)
```

<details><summary>Lihat jawaban</summary>

```
A>B><A status 403
```

B menghentikan chain, jadi C dan app tidak pernah berjalan, dan B tidak mencetak `<B` karena sudah `return`. Kontrol tetap kembali ke A, yang mencetak `<A`.

</details>

### Soal 2

```go
type rec1 struct {
    http.ResponseWriter
    status int
}

func (s *rec1) WriteHeader(c int) { s.status = c; s.ResponseWriter.WriteHeader(c) }

bad := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    http.Error(w, "bad", 400)
    w.WriteHeader(201)
})
rr := httptest.NewRecorder()
s := &rec1{ResponseWriter: rr, status: 200}
bad.ServeHTTP(s, httptest.NewRequest("GET", "/", nil))
fmt.Println("log:", s.status, "klien:", rr.Code)
```

<details><summary>Lihat jawaban</summary>

```
log: 201 klien: 400
```

Wrapper mencatat `WriteHeader` terakhir, padahal klien menerima yang pertama. Log berbohong: dashboard menunjukkan 201 sukses untuk request yang sebenarnya gagal. Perbaikannya: catat hanya jika status belum pernah diset.

</details>

### Soal 3

```go
timing := func(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        next.ServeHTTP(w, r)
        w.Header().Set("X-Elapsed", "1ms")
    })
}
rr := httptest.NewRecorder()
timing(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    fmt.Fprint(w, "ok")
})).ServeHTTP(rr, httptest.NewRequest("GET", "/", nil))
fmt.Printf("X-Elapsed=%q\n", rr.Result().Header.Get("X-Elapsed"))
```

<details><summary>Lihat jawaban</summary>

```
X-Elapsed=""
```

Handler sudah menulis body, jadi header sudah terkirim. Header yang di-set setelah `next` selesai tidak pernah sampai ke klien. Untuk header yang nilainya baru diketahui "di akhir", cegat `WriteHeader`/`Write` di wrapper dan set header tepat sebelum meneruskannya, atau gunakan HTTP trailer.

</details>

### Soal 4

```go
setUser := func(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        ctx := context.WithValue(r.Context(), ctxKey(0), "budi")
        r.WithContext(ctx)
        next.ServeHTTP(w, r)
    })
}
setUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    fmt.Println("user:", r.Context().Value(ctxKey(0)))
})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
```

<details><summary>Lihat jawaban</summary>

```
user: <nil>
```

`r.WithContext` **mengembalikan** request baru; ia tidak mengubah `r`. Hasilnya dibuang, dan `next` menerima request lama. Perbaikan: `next.ServeHTTP(w, r.WithContext(ctx))`. Kode ini lolos compile dan `go vet` di Go 1.26, jadi hanya test yang bisa menangkapnya.

</details>

---

## Live Coding

### Tulis middleware logging yang mencatat method, path, status, byte, dan durasi, tanpa merusak Flush.

<details><summary>Lihat jawaban</summary>

```go
type statusRecorder struct {
    http.ResponseWriter
    status, bytes int
}

func (s *statusRecorder) WriteHeader(code int) {
    if s.status == 0 {
        s.status = code
    }
    s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
    if s.status == 0 {
        s.status = http.StatusOK
    }
    n, err := s.ResponseWriter.Write(b)
    s.bytes += n
    return n, err
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func Logging(logger *slog.Logger) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            start := time.Now()
            sr := &statusRecorder{ResponseWriter: w}
            next.ServeHTTP(sr, r)
            status := sr.status
            if status == 0 {
                status = http.StatusOK
            }
            logger.Info("request",
                "method", r.Method,
                "path", r.URL.Path,
                "route", r.Pattern, // terisi setelah mux memilih route
                "status", status,
                "bytes", sr.bytes,
                "duration", time.Since(start),
            )
        })
    }
}
```

Yang dicari interviewer: status pertama, 200 implisit, `Unwrap()` (dan menyebut `http.ResponseController`), `r.Pattern` dibaca setelah `next`, dan **tidak** me-log header `Authorization` atau body.

</details>

### Tulis middleware rate limit sederhana per IP yang mengembalikan 429.

<details><summary>Lihat jawaban</summary>

```go
func RateLimit(rps float64, burst int) func(http.Handler) http.Handler {
    var mu sync.Mutex
    limiters := map[string]*rate.Limiter{} // golang.org/x/time/rate

    get := func(ip string) *rate.Limiter {
        mu.Lock()
        defer mu.Unlock()
        l, ok := limiters[ip]
        if !ok {
            l = rate.NewLimiter(rate.Limit(rps), burst)
            limiters[ip] = l
        }
        return l
    }

    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            ip, _, err := net.SplitHostPort(r.RemoteAddr)
            if err != nil {
                ip = r.RemoteAddr
            }
            if !get(ip).Allow() {
                w.Header().Set("Retry-After", "1")
                http.Error(w, "too many requests", http.StatusTooManyRequests)
                return
            }
            next.ServeHTTP(w, r)
        })
    }
}
```

Poin diskusi yang diharapkan:

- State (`limiters`) ada di lapisan factory dan dilindungi mutex, karena dibagi semua request.
- Map ini tumbuh tanpa batas: di production perlu eviction (TTL/LRU), atau limiter terdistribusi (Redis) jika ada banyak instance.
- `r.RemoteAddr` di belakang load balancer adalah IP load balancer. `X-Forwarded-For` hanya boleh dipercaya dari proxy yang dikenal.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Paham closure dan lapisan waktu eksekusi**: apa yang berjalan sekali saat merakit, apa yang berjalan per request, dan state mana yang dibagi antar request.
- **Pengalaman debugging nyata**: menyebut interface opsional yang hilang, log status yang salah, atau CORS preflight yang ditolak Auth menunjukkan kamu pernah mengalaminya.
- **Pengetahuan API modern**: `http.ResponseController`, `Unwrap`, `r.Pattern`.

**Red flag yang harus dihindari:**

- Menyimpan data per request (user saat ini) di variabel closure middleware.
- Key context berupa string.
- Mengatakan "CORS melindungi API dari akses tidak sah". CORS melindungi user di browser, bukan server.
- Middleware recover yang menelan semua panic tanpa log atau stack trace.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari tipe: "Middleware itu `func(http.Handler) http.Handler`, jadi bisa ditumpuk."
2. Gambar bawangnya: lapisan, masuk dan keluar, titik di mana request bisa dihentikan.
3. Jelaskan satu jebakan dengan gejala dan perbaikannya (misalnya wrapper tanpa `Unwrap` yang mematikan SSE).
4. Tutup dengan urutan chain yang kamu pakai dan alasannya.

**Pertanyaan balik yang bagus:** "Middleware apa saja yang standar di service kalian, dan apakah ada library internal untuk itu?" Ini menunjukkan kamu memikirkan konsistensi antar service, bukan hanya satu endpoint.

# Middleware Chain & ResponseWriter Wrapping

Hampir setiap service HTTP punya pekerjaan yang harus dilakukan untuk **semua** request: mencatat log, memberi request ID, menangkap panic, memeriksa token, mengatur CORS. Menulis semua itu di setiap handler membuat kode berulang dan mudah terlupa. Middleware memecahkannya dengan membungkus handler. Di Go, middleware hanyalah fungsi `func(http.Handler) http.Handler`, tanpa framework. Topik ini membahas cara menyusunnya, kenapa urutannya penting, dan bagian yang paling sering salah: membungkus `ResponseWriter` tanpa merusak kemampuan tersembunyinya.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menulis middleware berbentuk `func(http.Handler) http.Handler` dan memasangnya ke handler atau mux.
- **(Dasar)** Memprediksi urutan eksekusi sebuah chain middleware.
- **(Dasar)** Mengoper data dari middleware ke handler lewat `context`.
- Membungkus `ResponseWriter` untuk mencatat status dan jumlah byte.
- Menjelaskan kenapa wrapper bisa "menghilangkan" `http.Flusher`/`http.Hijacker`, dan memperbaikinya dengan `Unwrap()` + `http.ResponseController`.
- Menulis middleware recover, request ID, logging, auth, dan CORS yang benar untuk production.
- Memilih kapan middleware dipasang global dan kapan per route.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: pos pemeriksaan berlapis

Bayangkan gedung dengan beberapa pos pemeriksaan sebelum ruang kerja: satpam di gerbang mencatat jam masuk, petugas lobi memberi kartu tamu, petugas lantai memeriksa izin. Tamu melewati pos **berurutan saat masuk**, dan melewatinya lagi **dalam urutan terbalik saat keluar** (satpam mencatat jam keluar terakhir).

- Ruang kerja = handler kamu.
- Setiap pos = satu **middleware**.
- Pos boleh **menolak** tamu (auth gagal) sehingga tamu tidak pernah sampai ke ruang kerja.
- Pos boleh **menempelkan sesuatu** ke tamu (kartu tamu = request ID di context) yang bisa dibaca oleh pos berikutnya dan oleh ruang kerja.

### Middleware pertama

Middleware menerima handler berikutnya (`next`) dan mengembalikan handler baru yang melakukan sesuatu sebelum dan/atau sesudah memanggil `next`:

```go
func logging(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        start := time.Now()
        fmt.Println("→ masuk:", r.Method, r.URL.Path)
        next.ServeHTTP(w, r) // panggil handler asli
        fmt.Println("← selesai dalam", time.Since(start).Round(time.Second))
    })
}

func halo(w http.ResponseWriter, r *http.Request) {
    fmt.Println("   handler halo berjalan")
    fmt.Fprint(w, "halo")
}

func main() {
    h := logging(http.HandlerFunc(halo))
    rec := httptest.NewRecorder()
    h.ServeHTTP(rec, httptest.NewRequest("GET", "/halo", nil))
    fmt.Println("body:", rec.Body.String())
}
```

Output:

```
→ masuk: GET /halo
   handler halo berjalan
← selesai dalam 0s
body: halo
```

Tiga hal penting:

1. Middleware **tidak mengubah** handler asli. Ia membuat handler baru yang membungkusnya.
2. Kode sebelum `next.ServeHTTP` berjalan saat request masuk, kode sesudahnya berjalan setelah handler selesai.
3. Jika middleware tidak memanggil `next.ServeHTTP`, handler asli tidak pernah dijalankan. Inilah cara middleware auth menolak request.

### Memasang middleware: per handler atau ke seluruh mux

Karena `*http.ServeMux` juga sebuah handler, kamu bisa membungkus seluruh mux (berlaku untuk semua route) atau hanya satu handler (berlaku untuk route itu saja):

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /public", publicHandler)
mux.Handle("GET /admin", requireAdmin(http.HandlerFunc(adminHandler))) // hanya /admin

server := logging(mux) // semua request, termasuk 404
http.ListenAndServe(":8080", server)
```

### Urutan chain

Jika middleware ditumpuk, yang paling luar berjalan pertama saat masuk dan terakhir saat keluar. Banyak project memakai helper `Chain` supaya urutannya terbaca dari kiri ke kanan:

```go
type Middleware func(http.Handler) http.Handler

func Chain(h http.Handler, mws ...Middleware) http.Handler {
    for i := len(mws) - 1; i >= 0; i-- {
        h = mws[i](h)
    }
    return h
}

h := Chain(app, A, B, C) // sama dengan A(B(C(app)))
```

Dengan setiap middleware mencetak "masuk X" dan "keluar X", outputnya:

```
masuk A
masuk B
masuk C
handler
keluar C
keluar B
keluar A
```

Perhatikan loop-nya berjalan **mundur**: `C` dibungkus pertama supaya `A` menjadi lapisan terluar.

### Mengoper data lewat context

Middleware sering perlu memberi informasi ke handler, misalnya user yang sudah login. Caranya: simpan di `context` request, lalu teruskan request baru ke `next`:

```go
type ctxKey int

const userKey ctxKey = 0

func auth(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        user := cariUserDariToken(r.Header.Get("Authorization"))
        if user == "" {
            http.Error(w, "unauthorized", http.StatusUnauthorized)
            return // next tidak dipanggil
        }
        ctx := context.WithValue(r.Context(), userKey, user)
        next.ServeHTTP(w, r.WithContext(ctx))
    })
}

func profil(w http.ResponseWriter, r *http.Request) {
    user, _ := r.Context().Value(userKey).(string)
    fmt.Fprintf(w, "halo %s", user)
}
```

- Key context memakai **tipe privat** (`ctxKey`), bukan string, supaya tidak bertabrakan dengan package lain.
- `r.WithContext(ctx)` membuat salinan request dengan context baru. Request lama tidak berubah.

### Mencatat status code: membungkus ResponseWriter

Middleware logging ingin tahu status yang dikirim handler, tapi `ResponseWriter` tidak punya method untuk membacanya. Solusinya: berikan ke handler sebuah **ResponseWriter palsu** yang mencatat status lalu meneruskannya ke yang asli.

```go
type statusRecorder struct {
    http.ResponseWriter // embedding: semua method asli ikut "diwarisi"
    status int
}

func (s *statusRecorder) WriteHeader(code int) {
    s.status = code
    s.ResponseWriter.WriteHeader(code)
}

func accessLog(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
        next.ServeHTTP(rec, r)
        fmt.Printf("%s %s → %d\n", r.Method, r.URL.Path, rec.status)
    })
}
```

Dengan mux berisi `GET /halo`, dua request `/halo` dan `/hilang` menghasilkan:

```
   handler halo berjalan
GET /halo → 200
GET /hilang → 404
```

`status` diawali `200` karena handler yang langsung `Write` tanpa `WriteHeader` mengirim 200. Versi lengkap (mencatat byte, mengabaikan `WriteHeader` kedua, `Unwrap`) dibahas di Pendalaman dan menjadi Soal 3.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Middleware** | Fungsi `func(http.Handler) http.Handler` yang membungkus handler dengan perilaku tambahan. |
| **next** | Handler berikutnya dalam rantai, yang dibungkus middleware. |
| **Chain** | Susunan beberapa middleware. Yang pertama di daftar = lapisan terluar. |
| **Context value** | Data yang ditempel ke `r.Context()` dengan `context.WithValue`. |
| **Wrapper / decorator** | Tipe yang membungkus nilai lain dan meneruskan pemanggilan method kepadanya. |
| **Embedding** | Menaruh tipe di dalam struct tanpa nama field, sehingga method-nya ikut terpromosikan. |
| **Optional interface** | Interface tambahan yang mungkin dimiliki `ResponseWriter`, misalnya `http.Flusher`, `http.Hijacker`. |
| **Flush** | Mengirim data yang masih di buffer ke klien sekarang juga (penting untuk streaming). |
| **Hijack** | Mengambil alih koneksi TCP mentah dari server (dipakai WebSocket). |
| **ResponseController** | `http.NewResponseController(w)` (Go 1.20): akses ke Flush, Hijack, deadline, menembus wrapper lewat `Unwrap`. |
| **CORS** | Mekanisme browser untuk mengizinkan halaman dari origin lain memanggil API kamu. |
| **Preflight** | Request `OPTIONS` otomatis dari browser sebelum request CORS yang "tidak sederhana". |
| **Panic recovery** | Menangkap panic dengan `recover()` supaya satu request bermasalah dijawab 500, bukan koneksi putus. |

### Cek pemahaman

**1.** `Chain(app, Logging, Auth)`. Request tanpa token ditolak Auth. Apakah request itu tercatat di log?

<details><summary>Jawaban</summary>

**Ya.** Logging adalah lapisan terluar, jadi ia memanggil `next` (Auth), Auth menulis 401 dan return, lalu kontrol kembali ke Logging yang mencatat status 401. Jika urutannya `Chain(app, Auth, Logging)`, request yang ditolak tidak pernah sampai ke Logging dan tidak tercatat.

</details>

**2.** Kenapa middleware auth harus `return` setelah menulis 401?

<details><summary>Jawaban</summary>

Supaya `next.ServeHTTP` tidak dipanggil. Tanpa `return`, handler tetap berjalan (data rahasia bisa ikut tertulis ke body) dan ada superfluous `WriteHeader`.

</details>

**3.** Kenapa key context sebaiknya bukan string biasa seperti `"user"`?

<details><summary>Jawaban</summary>

Package lain bisa memakai string yang sama dan menimpa atau membaca nilainya. Tipe privat (`type ctxKey int`) hanya bisa dibuat di package kamu, jadi tidak mungkin bertabrakan.

</details>

**4.** `statusRecorder` di atas tidak meng-override `Write`. Apakah `fmt.Fprint(rec, "x")` tetap sampai ke klien?

<details><summary>Jawaban</summary>

Ya. Method `Write` milik `ResponseWriter` asli terpromosikan lewat embedding, jadi `rec.Write` memanggil `w.Write`. Hanya method yang kamu tulis ulang (`WriteHeader`) yang dicegat.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa `func(http.Handler) http.Handler`?

Bentuk ini menjadi konvensi de facto di ekosistem Go karena:

- **Tanpa dependency.** Hanya memakai tipe dari `net/http`.
- **Komposabel.** Output middleware adalah `http.Handler`, jadi bisa menjadi input middleware lain, dimasukkan ke mux, atau dijadikan handler server.
- **Kompatibel dengan router mana pun.** chi, gorilla, `ServeMux`: semuanya menerima `http.Handler`.

Middleware yang butuh konfigurasi ditulis sebagai **fungsi pembuat middleware** (factory):

```go
func Timeout(d time.Duration) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.TimeoutHandler(next, d, "timeout")
    }
}

func CORS(allowed []string) func(http.Handler) http.Handler { ... }
func Recover(logger *slog.Logger) func(http.Handler) http.Handler { ... }
```

Tiga lapis fungsi ini memang terlihat aneh di awal. Bacalah dari luar: "berikan config → dapat middleware → berikan handler → dapat handler baru".

**Kapan konfigurasi dievaluasi?** Kode di lapisan factory dan lapisan `func(next)` berjalan **sekali** saat merakit server. Kode di dalam `HandlerFunc` berjalan **setiap request**. Hitung hal mahal (regex compile, set origin, header `Allow`) di luar, bukan per request.

```go
func CORS(allowed []string) func(http.Handler) http.Handler {
    set := make(map[string]bool, len(allowed)) // sekali
    for _, o := range allowed {
        set[o] = true
    }
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            if set[r.Header.Get("Origin")] { ... } // per request, O(1)
            next.ServeHTTP(w, r)
        })
    }
}
```

Catatan: map `set` dibaca bersamaan oleh banyak request, tapi **tidak pernah ditulis** setelah server berjalan, jadi aman tanpa lock.

---

## 2. Model bawang: urutan masuk dan keluar

```
 request ─► ┌─ Recover ─────────────────────────────────────────┐
            │  defer recover()                                  │
            │  ┌─ RequestID ────────────────────────────────┐   │
            │  │  set header + context                      │   │
            │  │  ┌─ Logging ───────────────────────────┐   │   │
            │  │  │  wrap w, start timer                │   │   │
            │  │  │  ┌─ CORS ──────────────────────┐    │   │   │
            │  │  │  │  preflight? jawab & stop    │    │   │   │
            │  │  │  │  ┌─ ServeMux ───────────┐   │    │   │   │
            │  │  │  │  │  Auth (per route)    │   │    │   │   │
            │  │  │  │  │   └─ handler         │   │    │   │   │
            │  │  │  │  └──────────────────────┘   │    │   │   │
            │  │  │  └─────────────────────────────┘    │   │   │
            │  │  │  log(status, bytes, durasi)         │   │   │
            │  │  └─────────────────────────────────────┘   │   │
            │  └────────────────────────────────────────────┘   │
 response ◄─└───────────────────────────────────────────────────┘
```

Urutan yang umum dan alasannya:

| Posisi | Middleware | Alasan |
|---|---|---|
| Terluar | **Recover** | Menangkap panic dari semua lapisan di dalamnya, termasuk middleware lain. |
| | **RequestID** | ID harus ada sebelum logging, supaya setiap log punya ID. |
| | **Logging** | Mencatat semua request, termasuk yang ditolak CORS/Auth atau 404. |
| | **CORS** | Preflight `OPTIONS` tidak membawa header `Authorization`. Jika Auth di luar CORS, semua preflight dijawab 401 dan browser memblokir API kamu. |
| Per route | **Auth** | Tidak semua route butuh login (`/health`, `/login`). |
| Terdalam | Handler | |

Jebakan urutan yang sering terjadi:

1. **Auth sebelum CORS.** Gejalanya: API berjalan dari `curl` dan Postman, tapi gagal di browser dengan error CORS. Postman tidak mengirim preflight.
2. **Recover di dalam Logging.** Log tetap tercatat, tapi jika Logging sendiri panic (misalnya logger nil), tidak ada yang menangkap.
3. **Logging di dalam mux** (dipasang per handler). Request 404 dan 405 dari mux tidak tercatat, padahal pola 404 berulang sering tanda scanning/serangan.

---

## 3. Context: apa yang boleh dan tidak boleh disimpan

```go
ctx := context.WithValue(r.Context(), keyUser, user)
next.ServeHTTP(w, r.WithContext(ctx))
```

`r.WithContext` membuat **salinan dangkal** request: struct `Request` baru, tapi `Header`, `Body`, dan `URL` tetap berbagi dengan request lama. Middleware lain yang memegang `r` lama tidak melihat context baru. Konsekuensinya: middleware **harus** meneruskan request baru ke `next`, bukan yang lama.

Yang cocok disimpan di context: data **berskala request** yang melintasi batas API: request ID, user/claims yang sudah diautentikasi, trace span, deadline.

Yang **tidak** cocok:

- Dependency (DB, logger global, config). Oper lewat struct atau parameter, supaya terlihat di signature dan mudah diuji.
- Parameter opsional fungsi. Itu menyembunyikan kontrak.
- Data yang bisa berubah (pointer ke struct yang kemudian dimutasi oleh beberapa goroutine).

Sediakan accessor yang ber-tipe supaya pemanggil tidak perlu type assertion:

```go
type ctxKey int

const keyRequestID ctxKey = iota

func RequestIDFrom(ctx context.Context) string {
    id, _ := ctx.Value(keyRequestID).(string) // "" jika tidak ada
    return id
}
```

`ctx.Value` mencari secara linear menelusuri rantai context (setiap `WithValue` menambah satu node). Untuk segelintir nilai per request ini murah, tapi jangan jadikan context sebagai map serbaguna.

---

## 4. Recover: apa yang dilakukan server tanpa middleware

Tanpa middleware recover, `net/http` sudah me-recover panic di setiap koneksi. Hasilnya di Go 1.26, untuk handler yang `panic("boom")`:

Log server:

```
http: panic serving 127.0.0.1:57302: boom
goroutine 3 [running]:
net/http.(*conn).serve.func1()
	/usr/local/go/src/net/http/server.go:1907 +0xac
...
```

Klien:

```
Get "http://127.0.0.1:57306": EOF
```

Proses tidak mati, tapi klien hanya melihat koneksi terputus, tanpa status, tanpa request ID, dan log-nya tidak terstruktur. Middleware recover memperbaikinya:

```go
func Recover(logger *slog.Logger) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            defer func() {
                p := recover()
                if p == nil {
                    return
                }
                if p == http.ErrAbortHandler {
                    panic(p) // sinyal sengaja: batalkan response, jangan ditelan
                }
                logger.Error("panic", "err", p, "request_id", RequestIDFrom(r.Context()),
                    "stack", string(debug.Stack()))
                http.Error(w, "internal server error", http.StatusInternalServerError)
            }()
            next.ServeHTTP(w, r)
        })
    }
}
```

Detail yang membedakan versi production:

- **`http.ErrAbortHandler`** adalah panic yang disengaja untuk membatalkan response (dipakai `httputil.ReverseProxy` saat upstream putus di tengah). Server tidak mencetak stack trace untuknya. Middleware harus meneruskannya.
- **Jika header sudah terkirim** sebelum panic, `http.Error` tidak bisa mengubah status lagi (superfluous WriteHeader). Klien menerima status 200 dengan body terpotong. Dengan wrapper yang mencatat apakah header sudah ditulis, kamu bisa memilih untuk `panic(http.ErrAbortHandler)` agar koneksi diputus, sehingga klien tahu response-nya rusak.
- **Panic di goroutine lain tidak tertangkap.** `recover` hanya bekerja di goroutine yang sama. Jika handler menjalankan `go func() { ... }()` dan goroutine itu panic, **seluruh proses mati**. Goroutine yang dijalankan dari handler harus punya `defer recover()` sendiri.
- **Stack trace** dari `debug.Stack()` harus diambil di dalam `defer`, sebelum fungsi kembali, supaya masih berisi lokasi panic.

---

## 5. Membungkus ResponseWriter dengan benar

Wrapper minimal di bagian Dasar punya beberapa kekurangan. Versi yang lebih benar:

```go
type StatusRecorder struct {
    http.ResponseWriter
    status int // 0 = belum ditulis
    bytes  int
}

func (s *StatusRecorder) WriteHeader(code int) {
    if s.status == 0 {        // catat yang PERTAMA saja; itu yang dilihat klien
        s.status = code
    }
    s.ResponseWriter.WriteHeader(code)
}

func (s *StatusRecorder) Write(b []byte) (int, error) {
    if s.status == 0 {
        s.status = http.StatusOK // Write tanpa WriteHeader → 200 implisit
    }
    n, err := s.ResponseWriter.Write(b)
    s.bytes += n
    return n, err
}

func (s *StatusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }
```

Kenapa setiap baris penting:

| Bug di wrapper | Akibat di log |
|---|---|
| Mencatat `WriteHeader` terakhir, bukan pertama | Log menulis 500 padahal klien menerima 200 (handler memanggil `WriteHeader` dua kali). |
| Tidak menangani `Write` tanpa `WriteHeader` | Status tercatat 0. |
| Inisialisasi `status: 200` tapi tetap "catat terakhir" | Kombinasi dua bug di atas. |
| Tidak meneruskan ke `s.ResponseWriter.WriteHeader` | Status tidak pernah sampai ke klien. |
| Tidak menghitung `n` dari Write asli | Byte tercatat walaupun gagal ditulis (klien putus). |

Ada satu kasus lagi: `WriteHeader` dengan kode 1xx (misalnya `103 Early Hints`) **bukan** status final dan boleh dipanggil sebelum status sebenarnya. Wrapper yang teliti mengabaikan kode 100–199 saat mencatat status. Untuk kebanyakan API ini jarang terjadi, tapi library seperti `httpsnoop` menanganinya.

---

## 6. Masalah interface opsional

`http.ResponseWriter` hanya punya tiga method. Tapi writer asli dari server (`*http.response`) diam-diam juga mengimplementasikan:

| Interface | Method | Dipakai untuk |
|---|---|---|
| `http.Flusher` | `Flush()` | Streaming, Server-Sent Events (topik 5) |
| `http.Hijacker` | `Hijack()` | WebSocket, protokol custom di atas TCP (HTTP/1.x) |
| `io.ReaderFrom` | `ReadFrom(io.Reader)` | `io.Copy(w, file)` bisa memakai `sendfile` (zero-copy) |
| `io.StringWriter` | `WriteString` | Menghindari konversi string → []byte |

Kode lama mengecek kemampuan ini dengan type assertion:

```go
if f, ok := w.(http.Flusher); ok {
    f.Flush()
}
```

Begitu kamu membungkus `w` dengan struct yang hanya meng-embed `http.ResponseWriter`, **type assertion itu gagal**. Embedding interface hanya mempromosikan method yang ada di **tipe interface** (`Header`, `Write`, `WriteHeader`), bukan method lain milik nilai konkret di dalamnya. Hasil nyata di Go 1.26:

```
wrapper Flusher? false
asli Hijacker? true wrapper Hijacker? false
```

Akibatnya di production: SSE yang tadinya streaming tiba-tiba menumpuk di buffer dan baru terkirim saat handler selesai; WebSocket gagal upgrade dengan error "not a hijacker"; download file sedikit lebih lambat karena kehilangan jalur `sendfile`. Semua hanya karena menambahkan middleware logging.

### Solusi lama: kombinasi interface

Library dulu membuat wrapper untuk setiap kombinasi (Flusher saja, Flusher+Hijacker, ...). Dengan 4 interface ada 16 kombinasi, dan `httpsnoop` meng-generate kode untuk semuanya. Rumit, tapi itulah satu-satunya cara sebelum Go 1.20.

### Solusi modern: `Unwrap()` + `http.ResponseController`

Go 1.20 menambahkan `http.ResponseController`. Ia mencoba method yang diminta pada writer; jika tidak ada, ia memanggil `Unwrap()` dan mencoba lagi pada writer di dalamnya, terus sampai ketemu atau habis.

```go
// di handler / middleware streaming:
rc := http.NewResponseController(w)
if err := rc.Flush(); err != nil {
    // err membungkus http.ErrNotSupported jika tidak ada lapisan yang bisa Flush
}
```

Hasil nyata dengan `httptest.ResponseRecorder` (yang mengimplementasikan `Flusher`) di bawah wrapper:

```
RC tanpa Unwrap: feature not supported true
RC dengan Unwrap: <nil> rec.Flushed = true
```

Baris pertama: wrapper tanpa `Unwrap`, `errors.Is(err, http.ErrNotSupported)` bernilai true. Baris kedua: wrapper yang sama ditambah satu method `Unwrap()`, dan Flush menembus sampai ke writer asli.

`ResponseController` menyediakan:

| Method | Fungsi |
|---|---|
| `Flush()` | Kirim buffer sekarang |
| `Hijack()` | Ambil alih koneksi (HTTP/1.x) |
| `SetReadDeadline(t)` | Deadline baca body untuk request ini saja (override `Server.ReadTimeout`) |
| `SetWriteDeadline(t)` | Deadline tulis untuk request ini saja, misalnya download besar atau SSE |
| `EnableFullDuplex()` | Izinkan membaca body sambil menulis response di HTTP/1 |

Aturannya sekarang sederhana:

1. **Setiap wrapper `ResponseWriter` wajib punya `Unwrap() http.ResponseWriter`.**
2. **Kode yang butuh Flush/Hijack/deadline memakai `http.NewResponseController(w)`**, bukan type assertion.

Catatan: kode pihak ketiga yang masih memakai `w.(http.Flusher)` tetap gagal di balik wrapper ber-`Unwrap`. Jika wrapper kamu dipakai bersama kode seperti itu, kamu masih perlu menambahkan method `Flush()` yang meneruskan lewat `http.NewResponseController(s.ResponseWriter).Flush()`.

---

## 7. Middleware yang umum, versi production

### Request ID

```go
func RequestID(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        id := r.Header.Get("X-Request-ID")
        if !validID(id) { // 1–64 karakter [A-Za-z0-9-]
            var b [8]byte
            rand.Read(b[:]) // crypto/rand
            id = hex.EncodeToString(b[:])
        }
        w.Header().Set("X-Request-ID", id)
        next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), keyRequestID, id)))
    })
}
```

- Menerima ID dari klien/load balancer berguna untuk tracing lintas service, tapi **validasi** dulu. Header mentah yang masuk ke log bisa berisi newline (log injection) atau ukuran raksasa.
- Set header response **sebelum** `next`, karena setelah handler menulis, header sudah terkunci.
- Di sistem yang memakai OpenTelemetry, trace ID dari `traceparent` biasanya menggantikan peran ini.

### Auth

```go
scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
    unauthorized(w) // 401 + WWW-Authenticate: Bearer
    return
}
```

- Skema auth case-insensitive menurut RFC 9110, jadi `bearer` dan `BEARER` harus diterima.
- Status 401 berarti "tidak terautentikasi" dan wajib disertai `WWW-Authenticate`. Status 403 berarti "terautentikasi, tapi tidak berhak".
- Bandingkan secret (API key statis) dengan `subtle.ConstantTimeCompare` untuk mencegah timing attack. Untuk JWT, verifikasi signature dengan library yang tepat.
- Jangan log header `Authorization`.

### CORS

CORS dijalankan **browser**, bukan server. Server hanya memberi tahu origin mana yang diizinkan lewat header response. Alurnya:

```
Browser (https://app.example.com)                   API
   │  OPTIONS /items                                 │
   │  Origin: https://app.example.com                │
   │  Access-Control-Request-Method: PUT             │
   │  Access-Control-Request-Headers: content-type   │
   │────────────────────────────────────────────────►│  preflight
   │  204                                            │
   │  Access-Control-Allow-Origin: https://app...    │
   │  Access-Control-Allow-Methods: GET, PUT, ...    │
   │  Access-Control-Allow-Headers: content-type     │
   │  Access-Control-Max-Age: 600                    │
   │◄────────────────────────────────────────────────│
   │  PUT /items  (request sebenarnya)               │
   │────────────────────────────────────────────────►│
   │  200 + Access-Control-Allow-Origin              │
   │◄────────────────────────────────────────────────│
```

Detail yang sering salah:

- **`Vary: Origin`** wajib jika nilai `Access-Control-Allow-Origin` bergantung pada `Origin` request. Tanpa itu, CDN/cache bisa menyajikan response untuk origin A ke origin B.
- **`*` tidak boleh** dipakai bersama `Access-Control-Allow-Credentials: true` (cookie). Browser menolaknya. Pantulkan origin yang sudah divalidasi.
- **Jangan memantulkan origin apa pun tanpa validasi.** Itu sama dengan mematikan same-origin policy.
- **Preflight dijawab oleh middleware**, tidak diteruskan ke handler, dan harus terjadi sebelum Auth.
- CORS **bukan** mekanisme keamanan server. `curl` mengabaikannya sepenuhnya. Ia hanya melindungi user di browser dari situs lain.

---

## 8. Global vs per route

```go
mux := http.NewServeMux()

// per route
mux.Handle("GET /admin/stats", Auth(tokens)(http.HandlerFunc(stats)))
mux.HandleFunc("GET /public", public)

// "group" sederhana: helper yang membungkus beberapa route sekaligus
admin := func(h http.HandlerFunc) http.Handler { return Chain(h, Auth(tokens), AuditLog) }
mux.Handle("GET /admin/users", admin(listUsers))
mux.Handle("DELETE /admin/users/{id}", admin(deleteUser))

// global
handler := Chain(mux, Recover(logger), RequestID, Logging(logger), CORS(origins))
```

| Pasang global (bungkus mux) | Pasang per route |
|---|---|
| Recover, RequestID, Logging, Metrics | Auth, authorization per role |
| CORS | Rate limit khusus endpoint mahal |
| Security headers | Body limit berbeda untuk upload |
| Berlaku juga untuk 404/405 dari mux | Tidak berjalan untuk route yang tidak cocok |

### `r.Pattern` di middleware global

Middleware global berjalan **sebelum** mux memilih route, jadi `r.Pattern` masih kosong saat request masuk. Mux mengisi `r.Pattern` pada request yang sama, sehingga nilainya bisa dibaca **setelah** `next` selesai:

```
sebelum next: ""
sesudah next: "GET /users/{id}"
```

Inilah cara middleware metrics mendapat label route yang berkardinalitas rendah. Catatan: jika ada middleware di antara yang memanggil `r.WithContext` sebelum mux, mux mengisi `Pattern` di salinan request, bukan di request yang dipegang middleware luar. Middleware metrics sebaiknya ditempatkan tepat di luar mux, atau memakai wadah yang ditaruh di context (pointer ke struct yang diisi oleh lapisan dalam).

### Sub-mux dan StripPrefix

Untuk kelompok route besar, kamu bisa membuat mux terpisah:

```go
api := http.NewServeMux()
api.HandleFunc("GET /users", listUsers)
root.Handle("/api/", http.StripPrefix("/api", Auth(tokens)(api)))
```

Perhatikan `StripPrefix("/api", ...)`: path `/api/users` menjadi `/users` sebelum sampai ke `api`. Lupa men-strip prefix adalah penyebab umum 404 misterius pada sub-mux.

---

## 9. Jebakan production

1. **Wrapper tanpa `Unwrap()`** mematikan streaming, SSE, dan WebSocket secara diam-diam.
2. **Wrapper mencatat `WriteHeader` terakhir**, sehingga log tidak sama dengan yang diterima klien.
3. **Auth di luar CORS**: semua preflight 401, browser memblokir.
4. **Middleware memakai request lama** setelah membuat `r.WithContext(ctx)`, sehingga nilai context hilang.
5. **Key context berupa string**: tabrakan antar package, dan linter seperti staticcheck (SA1029) memberi peringatan.
6. **Menyimpan state per request di closure middleware** (variabel di lapisan factory). Itu dibagi oleh semua request: data race dan kebocoran data antar user.
7. **Recover yang menelan `http.ErrAbortHandler`** atau tidak meneruskan panic dari goroutine lain (tidak bisa).
8. **Logging body request/response** tanpa batas: memori bengkak dan data sensitif bocor ke log.
9. **Header yang di-set middleware setelah `next`**, misalnya header `X-Response-Time`. Saat `next` selesai, header sudah terkirim. Untuk itu kamu harus mencegat `WriteHeader` di wrapper.

---

## 10. Checklist best practice

1. Middleware berbentuk `func(http.Handler) http.Handler`; konfigurasi lewat factory.
2. Hitung hal mahal sekali saat merakit, bukan per request.
3. Urutan umum: Recover → RequestID → Logging/Metrics → CORS → mux → Auth per route → handler.
4. Teruskan `r.WithContext(ctx)` ke `next`; key context bertipe privat; sediakan accessor.
5. Setiap wrapper `ResponseWriter` punya `Unwrap()`, mencatat status pertama, dan menganggap `Write` tanpa `WriteHeader` sebagai 200.
6. Pakai `http.NewResponseController(w)` untuk Flush, Hijack, dan deadline per request.
7. Recover meneruskan `http.ErrAbortHandler` dan mencatat stack trace beserta request ID.
8. Validasi header dari klien (request ID, origin) sebelum dipakai atau di-log.
9. CORS: `Vary: Origin`, whitelist origin, preflight dijawab sebelum Auth.
10. Uji setiap middleware dengan `httptest`, termasuk urutan chain dan kasus "next tidak dipanggil".

---

## Ringkasan

- Middleware adalah `func(http.Handler) http.Handler`. Ia membungkus handler, bisa bekerja sebelum dan sesudah `next`, dan bisa menghentikan request dengan tidak memanggil `next`.
- `Chain(h, A, B, C)` = `A(B(C(h)))`: yang pertama di daftar adalah lapisan terluar, masuk pertama dan keluar terakhir. Urutan menentukan apa yang tercatat, apa yang tertangkap, dan apakah CORS bekerja.
- Data berskala request dioper lewat context dengan key bertipe privat dan accessor ber-tipe.
- Wrapper `ResponseWriter` mencatat status/byte dengan meng-embed writer asli dan mencegat `WriteHeader`/`Write`.
- Embedding interface menghilangkan interface opsional (`Flusher`, `Hijacker`, `ReaderFrom`). Solusinya `Unwrap()` di setiap wrapper dan `http.ResponseController` di pemakai.
- Recover, RequestID, Logging, dan CORS biasanya global; Auth biasanya per route.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

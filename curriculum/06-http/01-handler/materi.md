# Handler, ServeMux & Pattern Routing Go 1.22+

Kamu sudah pernah menulis `http.HandleFunc("/users", ...)` dan menjalankan server. Topik ini membuka apa yang terjadi di antaranya: bagaimana sebuah request dari jaringan sampai ke fungsi kamu, bagaimana `ServeMux` memilih handler, dan kenapa urutan `Header().Set`, `WriteHeader`, dan `Write` itu penting. Sejak Go 1.22, `ServeMux` bawaan sudah mengerti method (`GET /items/{id}`) dan wildcard, jadi untuk banyak service kamu tidak lagi butuh router pihak ketiga. Syaratnya, kamu harus paham aturan mainnya.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan interface `http.Handler` dan kenapa sebuah fungsi biasa bisa menjadi handler lewat `http.HandlerFunc`.
- **(Dasar)** Mendaftarkan route dengan method dan wildcard (`GET /items/{id}`) lalu membaca nilainya dengan `r.PathValue`.
- **(Dasar)** Menulis response dengan urutan yang benar: header, status, body.
- Menjelaskan aturan presedensi pattern dan membaca pesan panic konflik pattern.
- Memprediksi kapan `ServeMux` membalas 404, 405, atau redirect.
- Menemukan data race di handler yang memakai state bersama.
- Membangun mini-router sendiri, supaya tahu apa yang dikerjakan router di balik layar.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: resepsionis dan petugas

Bayangkan kantor pelayanan. Tamu datang membawa formulir (request). Di depan ada **resepsionis** yang membaca formulir: "Mau ke loket mana? Urusan apa?". Resepsionis tidak mengerjakan urusannya, ia hanya **mengarahkan** tamu ke **petugas** yang tepat. Petugas itulah yang mengerjakan dan memberi jawaban (response).

- Petugas = **Handler**. Siapa pun yang bisa "melayani satu request" adalah handler.
- Resepsionis = **ServeMux** (router). Ia sendiri juga handler, tugasnya meneruskan request ke handler lain berdasarkan method dan path.
- Gedung kantornya = **http.Server**. Ia menerima koneksi dari jaringan dan menyerahkan setiap request ke resepsionis. (Dibahas di topik 3.)

Yang perlu diingat: kantor ini punya **banyak tamu sekaligus**. Setiap tamu dilayani di jalurnya sendiri (goroutine), dan beberapa tamu bisa sedang dilayani petugas yang sama pada saat yang sama.

### Interface Handler

Seluruh `net/http` dibangun di atas satu interface kecil:

```go
type Handler interface {
    ServeHTTP(ResponseWriter, *Request)
}
```

- `*http.Request` berisi semua tentang permintaan: method, URL, header, body.
- `http.ResponseWriter` adalah "pena" untuk menulis jawaban: header, status code, dan body.

Tipe apa pun yang punya method `ServeHTTP` dengan signature itu adalah handler. Contohnya sebuah struct:

```go
type halo struct{}

func (halo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
    fmt.Fprint(w, "halo dari struct")
}
```

### HandlerFunc: fungsi biasa jadi handler

Menulis struct untuk setiap endpoint itu repot. Karena itu ada `http.HandlerFunc`, tipe fungsi yang **sudah** punya method `ServeHTTP`:

```go
func produk(w http.ResponseWriter, r *http.Request) {
    id := r.PathValue("id")
    fmt.Fprintf(w, "produk %s", id)
}

var h http.Handler = http.HandlerFunc(produk) // konversi tipe, bukan pemanggilan
```

`mux.HandleFunc(pattern, fn)` hanyalah jalan pintas untuk `mux.Handle(pattern, http.HandlerFunc(fn))`.

### ServeMux dengan method dan wildcard

Program lengkap berikut bisa dijalankan apa adanya. Supaya tidak perlu membuka terminal kedua untuk `curl`, request dikirim langsung ke mux dengan `httptest` (dibahas lengkap di topik 6):

```go
package main

import (
    "fmt"
    "io"
    "net/http"
    "net/http/httptest"
    "strings"
)

type halo struct{}

func (halo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
    fmt.Fprint(w, "halo dari struct")
}

func produk(w http.ResponseWriter, r *http.Request) {
    id := r.PathValue("id")
    fmt.Fprintf(w, "produk %s", id)
}

func coba(h http.Handler, method, path string) {
    req := httptest.NewRequest(method, path, nil)
    rec := httptest.NewRecorder()
    h.ServeHTTP(rec, req)
    body, _ := io.ReadAll(rec.Result().Body)
    fmt.Printf("%s %s → %d %s\n", method, path, rec.Code, strings.TrimSpace(string(body)))
}

func main() {
    mux := http.NewServeMux()
    mux.Handle("/halo", halo{})
    mux.HandleFunc("GET /produk/{id}", produk)
    mux.HandleFunc("POST /produk", func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(http.StatusCreated)
        fmt.Fprint(w, `{"status":"dibuat"}`)
    })

    coba(mux, "GET", "/halo")
    coba(mux, "GET", "/produk/42")
    coba(mux, "POST", "/produk")
    coba(mux, "DELETE", "/produk/42")
    coba(mux, "GET", "/tidak-ada")
}
```

Output:

```
GET /halo → 200 halo dari struct
GET /produk/42 → 200 produk 42
POST /produk → 201 {"status":"dibuat"}
DELETE /produk/42 → 405 Method Not Allowed
GET /tidak-ada → 404 404 page not found
```

Perhatikan:

- `"GET /produk/{id}"` artinya: hanya method GET, path dua segmen, segmen kedua bebas dan diberi nama `id`.
- `DELETE /produk/42` mendapat **405** otomatis karena path-nya ada, tapi method-nya tidak didaftarkan.
- Path yang tidak cocok dengan pattern mana pun mendapat **404** otomatis.
- `/halo` tanpa method menerima semua method.

Di program sungguhan, bagian `coba(...)` diganti dengan `http.ListenAndServe(":8080", mux)`. (Di topik 3 kamu akan belajar kenapa versi produksi sebaiknya memakai `http.Server` dengan timeout.)

### Urutan menulis response: header → status → body

`ResponseWriter` mengirim response ke jaringan secara berurutan. Begitu status dikirim, header ikut terkirim dan tidak bisa diubah lagi.

```go
func benar(w http.ResponseWriter, r *http.Request) {
    w.Header().Set("Content-Type", "application/json") // 1. header
    w.WriteHeader(http.StatusCreated)                  // 2. status
    fmt.Fprint(w, `{"ok":true}`)                       // 3. body
}

func salah(w http.ResponseWriter, r *http.Request) {
    fmt.Fprint(w, `{"ok":true}`)                       // body duluan → status 200 terkirim
    w.Header().Set("Content-Type", "application/json") // terlambat
    w.WriteHeader(http.StatusCreated)                  // terlambat
}
```

Jika keduanya dipanggil lalu status dan Content-Type response dicetak:

```
201 application/json
200 text/plain; charset=utf-8
```

Pada `salah`, panggilan `Write` pertama otomatis mengirim status **200**. Karena Content-Type belum di-set, Go menebaknya dari isi body (*content sniffing*). Dua baris terakhir tidak berpengaruh sama sekali. Di server sungguhan, Go juga mencetak peringatan `http: superfluous response.WriteHeader call` ke log.

### Setiap request berjalan di goroutine sendiri

Server Go melayani setiap koneksi di goroutine terpisah. Artinya handler yang sama bisa berjalan **bersamaan** untuk banyak request. Variabel yang dipakai bersama (counter, map cache, slice) harus dilindungi, misalnya dengan `sync.Mutex`:

```go
type Counter struct {
    mu sync.Mutex
    n  int
}

func (c *Counter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
    c.mu.Lock()
    c.n++
    n := c.n
    c.mu.Unlock()
    fmt.Fprintf(w, "kunjungan ke-%d", n)
}
```

Kalau lock-nya dihapus, `go run -race` akan melaporkan `WARNING: DATA RACE`, dan hitungannya bisa kurang dari jumlah request sebenarnya. Contohnya ada di Pendalaman bagian 3.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Handler** | Apa pun yang punya method `ServeHTTP(ResponseWriter, *Request)`. |
| **HandlerFunc** | Tipe fungsi yang mengubah fungsi biasa menjadi `Handler`. |
| **ServeMux** | Router bawaan `net/http`. Memilih handler berdasarkan method, host, dan path. |
| **Pattern** | String pendaftaran route, misalnya `"GET /items/{id}"`. |
| **Wildcard** | Bagian pattern dalam kurung kurawal (`{id}`) yang cocok dengan segmen apa pun. |
| **Segmen** | Bagian path di antara dua `/`. `/users/42/posts` punya 3 segmen. |
| **PathValue** | Method `r.PathValue("id")` untuk membaca nilai wildcard. |
| **Status code** | Angka di response: 200 OK, 201 Created, 404 Not Found, 405 Method Not Allowed, 500 Internal Server Error. |
| **Header** | Metadata response/request, misalnya `Content-Type`, `Location`, `Allow`. |
| **405 Method Not Allowed** | Path dikenali, tapi method-nya tidak. Wajib disertai header `Allow`. |
| **Content sniffing** | Go menebak `Content-Type` dari 512 byte pertama body jika kamu tidak men-set-nya. |
| **Goroutine** | "Thread ringan" Go. Server membuat satu per koneksi. |
| **Data race** | Dua goroutine mengakses data yang sama bersamaan, minimal satu menulis, tanpa sinkronisasi. |
| **httptest** | Package untuk menguji handler tanpa jaringan: `NewRecorder`, `NewRequest`, `NewServer`. |

### Cek pemahaman

**1.** Kenapa `http.HandlerFunc(produk)` bukan pemanggilan fungsi?

<details><summary>Jawaban</summary>

Itu **konversi tipe**. `produk` punya signature yang sama dengan tipe `HandlerFunc`, jadi bisa dikonversi. Hasilnya adalah nilai bertipe `HandlerFunc` yang punya method `ServeHTTP`, dan method itu yang nanti memanggil `produk(w, r)`.

</details>

**2.** Route `"GET /produk/{id}"` terdaftar. Apa yang diterima `PUT /produk/1` dan `GET /produk`?

<details><summary>Jawaban</summary>

`PUT /produk/1` → **405** dengan header `Allow: GET, HEAD`, karena path cocok tapi method tidak. `GET /produk` → **404**, karena `{id}` butuh tepat satu segmen setelah `/produk/`.

</details>

**3.** Apa status response jika handler hanya memanggil `w.Write([]byte("hai"))`?

<details><summary>Jawaban</summary>

**200**. `Write` pertama memanggil `WriteHeader(200)` secara implisit jika belum dipanggil.

</details>

**4.** Handler menyimpan `var total int` di level package dan menaikkannya di setiap request. Apa masalahnya?

<details><summary>Jawaban</summary>

Setiap request berjalan di goroutine sendiri, jadi `total++` dari beberapa request bisa terjadi bersamaan: data race. Hitungan bisa hilang dan `-race` akan melaporkannya. Lindungi dengan `sync.Mutex` atau pakai `atomic.Int64`.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Handler: satu interface, semua komposisi

Desain `net/http` sengaja minimal. Server hanya tahu satu hal: "panggil `ServeHTTP` milik handler root". Semua hal lain (routing, middleware, file server, timeout, redirect) adalah handler yang membungkus atau memilih handler lain.

```go
// Semua ini adalah http.Handler:
http.NotFoundHandler()
http.RedirectHandler("/baru", http.StatusMovedPermanently)
http.FileServer(http.Dir("./public"))
http.StripPrefix("/static/", fileServer)
http.TimeoutHandler(h, 2*time.Second, "timeout")
http.NewServeMux()
```

`HandlerFunc` adalah contoh pola **adapter** yang sering muncul di Go:

```go
// dari net/http/server.go
type HandlerFunc func(ResponseWriter, *Request)

func (f HandlerFunc) ServeHTTP(w ResponseWriter, r *Request) {
    f(w, r)
}
```

Tipe fungsi diberi method, sehingga memenuhi interface. Pola yang sama akan kamu temui lagi di middleware (topik 2) dan di `RoundTripper` buatan sendiri untuk test `http.Client` (topik 4).

**Kapan pakai struct, kapan fungsi?**

| Pakai fungsi (`HandlerFunc`) | Pakai struct dengan `ServeHTTP` |
|---|---|
| Endpoint sederhana | Handler punya state/dependency (DB, logger, cache) |
| Closure yang menangkap dependency | Ingin method lain di tipe yang sama (`Hits()`) |
| Prototipe cepat | Perlu diuji dengan dependency palsu |

Di aplikasi nyata pola yang umum adalah struct berisi dependency dengan method-method yang dipakai sebagai `HandlerFunc`:

```go
type UserHandler struct {
    db  *sql.DB
    log *slog.Logger
}

func (h *UserHandler) Get(w http.ResponseWriter, r *http.Request) { ... }
func (h *UserHandler) Create(w http.ResponseWriter, r *http.Request) { ... }

mux.HandleFunc("GET /users/{id}", h.Get)   // method value, bertipe func(w, r)
mux.HandleFunc("POST /users", h.Create)
```

---

## 2. Perjalanan sebuah request

```
 klien ──TCP──► Server.Serve(listener)
                   │  loop: ln.Accept()
                   │
                   ├── koneksi A ──► go c.serve()  ──► baca request 1 ──► handler.ServeHTTP
                   │                                  baca request 2 ──► handler.ServeHTTP   (keep-alive,
                   │                                  ...                                    berurutan)
                   ├── koneksi B ──► go c.serve()  ──► baca request ──► handler.ServeHTTP
                   └── koneksi C ──► go c.serve()  ──► ...
                                                           │
                                                           ▼
                                               ServeMux.ServeHTTP
                                                  │ cari pattern terbaik
                                                  │ set r.Pattern & path values
                                                  ▼
                                               handler kamu
```

Poin penting:

1. **Satu goroutine per koneksi**, bukan per request. Di HTTP/1.1 request-request dalam satu koneksi keep-alive diproses berurutan. Di HTTP/2, setiap stream (request) mendapat goroutine sendiri. Untuk kamu sebagai penulis handler, kesimpulannya sama: **handler yang sama dipanggil bersamaan dari banyak goroutine.**
2. Handler mengembalikan nilai = request selesai. Setelah `ServeHTTP` return, `ResponseWriter` dan `r.Body` **tidak boleh dipakai lagi**, termasuk dari goroutine yang kamu jalankan di dalam handler.
3. Jika handler panic, server me-recover panic itu, mencetak stack trace ke log, lalu **menutup koneksi**. Klien melihat koneksi terputus, bukan 500. (Middleware recover di topik 2 memperbaiki ini.)

---

## 3. State bersama dan data race

Program berikut menaikkan counter tanpa lock lalu mengirim 200 request paralel lewat server lokal:

```go
visits := 0
h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    visits++
    fmt.Fprintf(w, "kunjungan ke-%d", visits)
})
srv := httptest.NewServer(h)
defer srv.Close()
var wg sync.WaitGroup
for range 200 {
    wg.Add(1)
    go func() {
        defer wg.Done()
        res, err := http.Get(srv.URL)
        if err == nil {
            res.Body.Close()
        }
    }()
}
wg.Wait()
fmt.Println("visits:", visits)
```

Satu kali dijalankan dengan `go run -race` di Go 1.26:

```
WARNING: DATA RACE
Read at 0x00c0000122c8 by goroutine 276:
  main.main.func1()
      .../main.go:13 +0x34
  net/http.HandlerFunc.ServeHTTP()
  ...
visits: 187
Found 3 data race(s)
```

187, bukan 200. Angkanya berbeda setiap kali dijalankan; yang pasti, hasilnya tidak bisa dipercaya. Tanpa `-race` program ini tidak crash, ia hanya diam-diam salah. Itulah kenapa test handler sebaiknya selalu dijalankan dengan `-race`.

Hal-hal yang sering menjadi state bersama tanpa disadari:

- Field struct handler (`h.cache map[string]X`).
- Variabel yang ditangkap closure saat mendaftarkan route.
- Variabel level package (`var sessions = map[string]Session{}`).
- `*bytes.Buffer` atau `*json.Encoder` yang dibuat sekali lalu dipakai ulang.

Yang **aman** tanpa lock:

- Variabel lokal di dalam `ServeHTTP` (setiap pemanggilan punya stack sendiri).
- Data yang hanya dibaca setelah server mulai (config, template yang sudah di-parse).
- Tipe yang memang dirancang aman untuk concurrency: `*sql.DB`, `*slog.Logger`, `*http.Client`, `sync.Map`, `atomic.*`.

---

## 4. Anatomi pattern ServeMux (Go 1.22+)

Bentuk umum:

```
[METHOD ][HOST]/[PATH]

"GET /items/{id}"          method + path
"api.example.com/"         host + path (semua method)
"POST api.example.com/v1"  method + host + path
"/static/"                 path saja (semua method)
```

### Method

- Ditulis di depan, dipisah spasi (boleh lebih dari satu spasi).
- **Case-sensitive.** `"get /a"` diterima tanpa error, tapi tidak akan pernah cocok dengan request `GET`. Di Go 1.26, request `GET /a` malah mendapat **405 Method Not Allowed**, karena path-nya cocok dengan pattern bermethod `get`. Jebakan ini tidak terdeteksi compiler maupun saat registrasi.
- `GET` juga melayani `HEAD`. Server membuang body untuk `HEAD`, tapi header seperti `Content-Length` tetap dihitung.
- Tanpa method, pattern cocok dengan semua method.

### Wildcard

| Bentuk | Cocok dengan | Contoh |
|---|---|---|
| `{name}` | tepat satu segmen, tidak kosong | `/users/{id}` cocok `/users/42`, tidak cocok `/users/` |
| `{name...}` | sisa path, boleh kosong; harus di akhir | `/files/{path...}` cocok `/files/a/b.txt` (path=`a/b.txt`) dan `/files/` (path=``) |
| `{$}` | hanya akhir path persis di situ | `/{$}` cocok hanya `/`; `/posts/{$}` cocok hanya `/posts/` |
| `/` di akhir | prefix: semua path di bawahnya | `/static/` cocok `/static/css/a.css` |

Aturan tambahan:

- Wildcard harus satu segmen utuh. `"/a/x{id}"` → panic `bad wildcard segment (must start with '{')`.
- `{x...}` hanya di akhir. `"GET /files/{path...}/x"` → panic `{...} wildcard not at end`.
- Nama wildcard dalam satu pattern harus unik: `"/a/{x}/{x}"` → panic `duplicate wildcard name "x"`.
- Nilai wildcard sudah **di-unescape**: request `/items/a%2Fb` ke `GET /items/{id}` memberi `id = "a/b"`. Hati-hati jika nilainya dipakai untuk path file.
- `r.PathValue("tidakada")` mengembalikan string kosong, bukan error. Typo nama wildcard tidak akan ketahuan sampai ada test.

### Pattern "/" adalah catch-all

`"/"` (tanpa `{$}`) cocok dengan **semua** path yang tidak punya pattern lebih spesifik. Ini sering tidak disadari:

```go
m := http.NewServeMux()
m.HandleFunc("/", catchAll)
m.HandleFunc("GET /{$}", home)
m.HandleFunc("GET /static/", static)
```

| Request | Pattern terpilih |
|---|---|
| `GET /` | `GET /{$}` |
| `POST /` | `/` |
| `GET /xyz` | `/` |
| `GET /static/css/a.css` | `GET /static/` |
| `POST /static/x` | `/` |

Baris terakhir penting: karena ada catch-all tanpa method, `POST /static/x` **tidak** mendapat 405. Catch-all menelan semua kasus yang seharusnya 404 atau 405. Kalau kamu ingin halaman utama, tulis `"GET /{$}"`, bukan `"/"`.

### Host

Pattern dengan host hanya cocok jika header `Host` request sama (port diabaikan). Jika pattern berhost dan pattern tanpa host seharusnya konflik, pattern berhost **diutamakan** (pengecualian demi kompatibilitas). Contoh: dengan `api.example.com/` dan `GET /items/{id}` terdaftar, request `GET http://api.example.com/items/1` jatuh ke `api.example.com/`. Berguna untuk melayani beberapa domain dari satu proses, misalnya `api.example.com/` dan `admin.example.com/`.

---

## 5. Presedensi: yang paling spesifik menang

Sebelum Go 1.22, aturannya sederhana: prefix terpanjang menang. Dengan wildcard dan method, aturannya menjadi: **pattern yang lebih spesifik menang**. Pattern A lebih spesifik dari B jika A cocok dengan **subset ketat** dari request yang cocok dengan B.

```
"GET /users/me"        lebih spesifik dari   "GET /users/{id}"
"GET /users/{id}"      lebih spesifik dari   "/users/{id}"      (method membatasi)
"/files/{name}"        lebih spesifik dari   "/files/{path...}"
"api.local/x"          menang atas           "/x"               (host diutamakan)
```

Contoh dari Go 1.26, dengan `"/users/{id}"` dan `"GET /users/{id}"` terdaftar bersamaan:

```
GET /users/1 → get
PUT /users/1 → any
```

Urutan pendaftaran **tidak berpengaruh**. Kamu boleh mendaftarkan `GET /users/me` sebelum atau sesudah `GET /users/{id}`, hasilnya sama. Ini perbedaan besar dari router yang "first match wins".

### Konflik: dua pattern yang sama-sama tidak lebih spesifik

Jika dua pattern sama-sama bisa cocok dengan suatu request, tapi tidak ada yang lebih spesifik, `ServeMux` **panic saat registrasi**:

```go
m.HandleFunc("GET /posts/{id}", ...)
m.HandleFunc("GET /{resource}/latest", ...)
```

Pesan panic asli dari Go 1.26 (path file disingkat):

```
pattern "GET /{resource}/latest" (registered at main.go:50) conflicts with pattern "GET /posts/{id}" (registered at main.go:49):
GET /{resource}/latest and GET /posts/{id} both match some paths, like "/posts/latest".
But neither is more specific than the other.
GET /{resource}/latest matches "/resource/latest", but GET /posts/{id} doesn't.
GET /posts/{id} matches "/posts/id", but GET /{resource}/latest doesn't.
```

Pesannya sangat membantu: ia memberi contoh path yang ambigu (`/posts/latest`). Panic saat startup itu **fitur**: konflik routing ketahuan saat aplikasi dinyalakan (atau saat test), bukan saat request aneh datang di production. Mendaftarkan pattern yang sama dua kali juga panic: `/x matches the same requests as /x`.

Cara memperbaiki konflik: buat salah satunya lebih spesifik (misalnya `GET /posts/latest` terpisah) atau ubah desain URL.

### Pattern yang cocok tersimpan di r.Pattern

Sejak Go 1.23, `ServeMux` mengisi `r.Pattern` dengan pattern yang terpilih:

```
GET /users/7/posts/9 → pattern="GET /users/{id}/posts/{pid}"
```

Ini sangat berguna untuk **label metrics dan nama span tracing**. Memakai `r.URL.Path` sebagai label akan meledakkan kardinalitas (`/users/1`, `/users/2`, ... jutaan label), sedangkan `r.Pattern` memberi satu label per route. `mux.Handler(r)` juga mengembalikan handler dan pattern tanpa menjalankannya.

---

## 6. 404, 405, dan HEAD otomatis

Saat tidak ada pattern yang cocok sepenuhnya, `ServeMux` mengecek apakah ada pattern yang **path-nya** cocok dengan method lain. Jika ya, ia membalas 405 dengan header `Allow`:

```
DELETE /items/42 -> 405 Allow="GET, HEAD"
GET    /items    -> 405 Allow="POST"
```

(Dengan `GET /items/{id}` dan `POST /items` terdaftar.) `HEAD` ikut di `Allow` karena `GET` otomatis melayani `HEAD`. Header `Allow` diwajibkan oleh RFC 9110 untuk response 405.

Body 404 dan 405 bawaan berupa teks biasa (`404 page not found`, `Method Not Allowed`). Jika API kamu harus selalu membalas JSON, ada dua pilihan: daftarkan catch-all sendiri (tapi ingat, itu mematikan 405 otomatis), atau bungkus mux dengan middleware yang mengganti body response 404/405 (topik 2).

---

## 7. Redirect otomatis: trailing slash dan path cleaning

### Trailing slash

Jika kamu mendaftarkan `"/images/"` (subtree) dan request datang ke `/images`, `ServeMux` mengarahkannya ke `/images/`:

```
GET /images -> 307 Location="/images/"
```

Di Go 1.26 kodenya **307 Temporary Redirect**, yang mempertahankan method dan body (versi Go lama memakai 301). Pola yang sama berlaku untuk `{x...}` di akhir: `/files/{path...}` membuat `/files` di-redirect ke `/files/`. Jika kamu tidak mau redirect, daftarkan juga pattern tanpa slash (`"/images"`).

### Path cleaning

Path yang mengandung `..`, `.`, atau `//` dibersihkan lalu di-redirect:

```
GET /a/../items/7 -> 307 Location="/items/7"
```

Ini mencegah path traversal sederhana lewat router, tapi **bukan** jaminan keamanan untuk akses file: nilai wildcard yang sudah di-unescape (`%2F`, `%2E%2E`) tetap bisa berisi `..`. Jika wildcard dipakai untuk membuka file, validasi dengan `filepath.IsLocal` atau pakai `os.Root`/`http.FileServerFS`.

### Klien API dan redirect

Klien `fetch` atau `http.Client` mengikuti redirect secara otomatis, tapi beberapa klien (dan load balancer) tidak. API JSON sebaiknya punya URL kanonik yang konsisten (biasanya tanpa trailing slash) dan tidak bergantung pada redirect.

---

## 8. ResponseWriter dari dalam

`ResponseWriter` adalah interface:

```go
type ResponseWriter interface {
    Header() Header
    Write([]byte) (int, error)
    WriteHeader(statusCode int)
}
```

Implementasi di server (`*http.response`) punya state machine sederhana:

```
             Header().Set(...)            (map biasa, bisa diubah sesuka hati)
                     │
                     ▼
   WriteHeader(code) ATAU Write pertama (→ WriteHeader(200) implisit)
                     │   header di-snapshot, status dikunci
                     ▼
              Write(body)...              (masuk buffer ~4KB, lalu ke koneksi)
                     │
                     ▼
         handler return → flush, Content-Length (jika muat buffer)
                          atau chunked encoding
```

Konsekuensi:

1. **Header setelah `WriteHeader` diabaikan.** Bukan error, bukan panic. Diam-diam hilang.
2. **`WriteHeader` kedua diabaikan** dan dicatat ke log server:

```
http: superfluous response.WriteHeader call from main.main.func1 (main.go:22)
```

Pesan ini menunjuk ke baris yang memanggil `WriteHeader` kedua. Jika kamu melihatnya di log production, hampir pasti ada handler yang lupa `return` setelah menulis error:

```go
if err != nil {
    http.Error(w, "bad request", 400)
    // lupa return!
}
w.WriteHeader(201) // superfluous
```

3. **Content-Type sniffing.** Jika header `Content-Type` tidak di-set saat `Write` pertama, Go menebak dari isi body dengan `http.DetectContentType`. Body `<html>...` menjadi `text/html; charset=utf-8`. Untuk API ini berbahaya (bisa membuka celah XSS jika input user dipantulkan). Set `Content-Type` secara eksplisit, dan pertimbangkan header `X-Content-Type-Options: nosniff`.
4. **Trailer dan `http.Error`.** `http.Error` menghapus `Content-Length`, men-set `Content-Type: text/plain; charset=utf-8` dan `X-Content-Type-Options: nosniff`, lalu menulis status dan pesan + newline. Header lain yang sudah kamu set tetap terkirim.

### httptest.ResponseRecorder meniru perilaku ini

```go
rec := httptest.NewRecorder()
h.ServeHTTP(rec, req) // handler: WriteHeader(201), lalu Header().Set("X-Late", "1")
rec.Result().Header.Get("X-Late") // ""  (snapshot saat WriteHeader)
rec.Header().Get("X-Late")        // "1" (map yang masih bisa diubah)
```

Dalam test, selalu periksa header lewat `rec.Result().Header`, karena itulah yang benar-benar diterima klien.

### Pola WriteJSON yang benar

```go
func WriteJSON(w http.ResponseWriter, status int, v any) error {
    b, err := json.Marshal(v)          // encode ke memori DULU
    w.Header().Set("Content-Type", "application/json")
    if err != nil {
        w.WriteHeader(http.StatusInternalServerError)
        w.Write([]byte(`{"error":"internal server error"}`))
        return err
    }
    w.WriteHeader(status)
    _, err = w.Write(b)
    return err
}
```

Kenapa tidak langsung `json.NewEncoder(w).Encode(v)` setelah `WriteHeader(200)`? Karena jika encode gagal di tengah jalan, status 200 dan sebagian body sudah terkirim. Klien menerima "200 OK" dengan JSON rusak. Encode ke memori dulu membuat kamu masih bisa memilih status. (Untuk response sangat besar, streaming encoder tetap pilihan yang wajar, dengan trade-off ini.)

---

## 9. Cara ServeMux mencari pattern

Implementasi Go 1.22+ menyimpan pattern dalam **routing tree** per segmen. Disederhanakan:

```
root
 ├── host ""                    (pattern tanpa host)
 │    └── "users"
 │         ├── "me"          → {GET: meHandler}
 │         └── {id}          → {GET: getUser, DELETE: delUser}
 │              └── "posts"
 │                   └── {pid} → {GET: getPost}
 └── host "api.local"
      └── ...
```

Pencarian berjalan segmen per segmen. Di setiap node, anak literal dicoba dulu, lalu wildcard satu segmen, lalu wildcard `...`. Karena konflik sudah ditolak saat registrasi, urutan "literal dulu" ini selalu memberi pattern paling spesifik. Biayanya sebanding dengan jumlah segmen path, bukan jumlah route.

Kamu akan membangun versi sederhana di Soal 4 dan 5: `MatchPattern` untuk mencocokkan satu pattern, lalu `Router` yang memilih pattern paling spesifik dengan aturan:

1. Bandingkan segmen dari kiri. Di segmen pertama yang jenisnya berbeda: literal > `{x}` > `{x...}`.
2. Jika seri, route dengan method spesifik menang atas route tanpa method.

Versi latihan memakai scan linear atas semua route (O(jumlah route) per request). Untuk puluhan route itu sama sekali tidak masalah. Router populer memakai radix tree supaya tetap cepat untuk ribuan route.

### Kapan masih butuh router pihak ketiga?

`ServeMux` Go 1.22+ cukup untuk sebagian besar API. Yang **tidak** ia punya:

- Wildcard dengan regex atau tipe (`{id:[0-9]+}`). Validasi di handler: `strconv.Atoi(r.PathValue("id"))` lalu 400 jika gagal.
- Wildcard di tengah segmen (`/files/{name}.json`).
- Group route dengan middleware per group bawaan. Bisa dibangun dengan sub-mux + `http.StripPrefix` atau fungsi helper (topik 2).

Jika butuh fitur tersebut, router seperti chi tetap kompatibel dengan `http.Handler`, jadi semua yang kamu pelajari di sini tetap berlaku.

---

## 10. Membaca input dari Request

Ringkasan tempat data berada di `*http.Request`:

| Data | Cara membaca | Catatan |
|---|---|---|
| Wildcard path | `r.PathValue("id")` | string kosong jika tidak ada |
| Query string | `r.URL.Query().Get("q")` | `Query()` mem-parse ulang setiap dipanggil; simpan ke variabel jika dipakai berkali-kali |
| Header | `r.Header.Get("Authorization")` | case-insensitive (dikanonikkan) |
| Body JSON | `json.NewDecoder(r.Body).Decode(&v)` | batasi ukurannya (topik 3: `http.MaxBytesReader`) |
| Form | `r.ParseForm()` lalu `r.PostForm` | |
| Context | `r.Context()` | dibatalkan saat klien putus atau server shutdown |
| Alamat klien | `r.RemoteAddr` | di belakang proxy, ini alamat proxy |

Validasi semua input. `PathValue` mengembalikan string, jadi konversi angka gagal harus menjadi **400 Bad Request**, bukan 500 dan bukan 404.

---

## 11. Jebakan production

1. **Lupa `return` setelah menulis error.** Hasilnya superfluous WriteHeader dan body ganda (`{"error":...}{"data":...}`).
2. **Catch-all `"/"` menelan 404 dan 405.** Gunakan `"GET /{$}"` untuk halaman root.
3. **Method huruf kecil** (`"post /items"`) diterima tanpa error tapi tidak pernah cocok; klien mendapat 405 yang membingungkan.
4. **State bersama tanpa lock** di struct handler atau closure. Selalu jalankan test dengan `-race`.
5. **Memakai `ResponseWriter` setelah handler return**, misalnya dari goroutine yang dijalankan handler untuk "kirim response nanti". Perilakunya tidak terdefinisi dan bisa panic.
6. **Header di-set setelah `Write`**, misalnya `Content-Type` atau `Set-Cookie` yang di-set oleh fungsi helper yang dipanggil terlambat.
7. **`r.URL.Path` sebagai label metrics.** Pakai `r.Pattern`.
8. **Nilai wildcard dipakai langsung sebagai path file.** Nilainya sudah di-unescape dan bisa berisi `/` atau `..`.
9. **Mengandalkan `http.DefaultServeMux`.** Package apa pun yang kamu import bisa mendaftarkan handler ke sana (contoh klasik: `import _ "net/http/pprof"` memasang `/debug/pprof/` di mux global, ikut terekspos ke internet). Buat mux sendiri dengan `http.NewServeMux()`.

---

## 12. Checklist best practice

1. Buat mux sendiri dengan `http.NewServeMux()`, jangan pakai `DefaultServeMux`.
2. Selalu tulis method di pattern (`"GET /items/{id}"`), supaya 405 otomatis bekerja.
3. Hindari catch-all `"/"`. Pakai `"GET /{$}"` untuk root.
4. Urutan response: `Header().Set` → `WriteHeader` → `Write`, dan `return` setelah menulis error.
5. Encode JSON ke memori sebelum memilih status code.
6. Set `Content-Type` secara eksplisit.
7. Validasi nilai `PathValue` dan balas 400 jika formatnya salah.
8. Lindungi state bersama dengan mutex/atomic, dan jalankan test dengan `-race`.
9. Pakai `r.Pattern` untuk label metrics dan tracing.
10. Biarkan panic konflik pattern terjadi saat startup, dan pastikan ada test yang membuat mux kamu (supaya konflik ketahuan di CI).

---

## Ringkasan

- Seluruh `net/http` berputar di sekitar `Handler` (`ServeHTTP(w, r)`). `HandlerFunc` mengubah fungsi menjadi handler, dan `ServeMux` adalah handler yang memilih handler lain.
- Pattern Go 1.22+: `[METHOD ][HOST]/PATH` dengan `{name}`, `{name...}`, dan `{$}`. Nilai wildcard dibaca dengan `r.PathValue`.
- Pattern paling spesifik menang, apa pun urutan pendaftarannya. Pattern yang ambigu membuat `ServeMux` panic saat registrasi, dengan pesan yang menunjukkan contoh path yang bentrok.
- `ServeMux` otomatis membalas 404, 405 + `Allow`, melayani `HEAD` lewat `GET`, dan me-redirect trailing slash serta path kotor (307 di Go 1.26).
- `ResponseWriter` mengunci header dan status saat `WriteHeader` atau `Write` pertama. Header yang terlambat diabaikan, `WriteHeader` kedua dicatat sebagai superfluous.
- Server menjalankan handler di banyak goroutine bersamaan. State bersama harus disinkronkan.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

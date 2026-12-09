# http.Server: Timeout, Graceful Shutdown & Limit

`http.ListenAndServe(":8080", mux)` cukup untuk belajar, tapi berbahaya di production. Server itu tidak punya timeout sama sekali: satu klien yang mengirim header sangat lambat bisa menahan koneksi selamanya, dan seribu klien seperti itu bisa menghabiskan resource server. Saat deploy, `Ctrl+C` atau `SIGTERM` dari Kubernetes langsung membunuh proses, memutus request yang sedang diproses. Topik ini membahas `http.Server` sebagai objek yang kamu konfigurasi: timeout, batas ukuran, siklus hidup koneksi, dan cara mematikannya dengan rapi.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan kenapa `http.ListenAndServe` tanpa konfigurasi berbahaya di production.
- **(Dasar)** Membuat `http.Server` dengan timeout yang masuk akal.
- **(Dasar)** Mematikan server dengan rapi saat menerima Ctrl+C atau SIGTERM.
- Menjelaskan arti setiap timeout (`ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`, `IdleTimeout`) dan serangan yang dicegahnya.
- Membatasi ukuran header dan body request.
- Memahami siklus hidup koneksi keep-alive, `ConnState`, `BaseContext`, dan `ConnContext`.
- Menulis graceful shutdown yang tidak tertahan oleh handler long-poll, dan tahu kapan harus memutus paksa.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: restoran tanpa aturan

Bayangkan restoran yang menerima siapa saja dan tidak pernah mengusir tamu:

- Seorang tamu duduk dan membaca menu **satu huruf per menit**. Meja itu terpakai berjam-jam.
- Seorang tamu memesan, lalu makanannya tidak pernah diambil. Pelayan menunggu di samping meja selamanya.
- Seorang tamu menyerahkan daftar pesanan **sepanjang 10 kilometer**.
- Saat tutup, pemilik langsung mematikan lampu, padahal ada tamu yang sedang makan.

Restoran yang baik punya aturan: batas waktu memesan, batas waktu menyajikan, batas panjang pesanan, dan saat tutup, pintu dikunci untuk tamu baru tapi tamu yang sedang makan dipersilakan menyelesaikan makanannya. `http.Server` adalah restorannya, dan aturan-aturan itu adalah field yang akan kamu isi.

### Kenapa `http.ListenAndServe` berbahaya

```go
http.ListenAndServe(":8080", mux)
```

Fungsi ini membuat `&http.Server{Addr: ":8080", Handler: mux}` dengan **semua timeout bernilai nol**, yang artinya **tanpa batas waktu**. Uji coba di Go 1.26: klien yang membuka koneksi dan mengirim header tidak lengkap (`GET / HTTP/1.1\r\nHost: x\r\n` tanpa baris kosong penutup) dibiarkan menunggu:

```
tanpa timeout: setelah 2s, dibaca "", err=read tcp 127.0.0.1:57867->127.0.0.1:57866: i/o timeout
ReadHeaderTimeout 300ms: setelah 300ms, dibaca "", err=<nil>
```

Baris pertama: server tanpa timeout masih menahan koneksi setelah 2 detik. Yang berhenti justru klien uji, karena deadline baca 2 detik milik klien sendiri. Baris kedua: dengan `ReadHeaderTimeout`, server menutup koneksi tepat setelah 300 ms (klien membaca EOF, makanya `err=<nil>`). Serangan dengan banyak koneksi lambat seperti ini disebut **Slowloris**.

### Server dengan timeout

```go
srv := &http.Server{
    Addr:              ":8080",
    Handler:           mux,
    ReadHeaderTimeout: 5 * time.Second,   // batas mengirim header
    ReadTimeout:       10 * time.Second,  // batas membaca seluruh request (header + body)
    WriteTimeout:      30 * time.Second,  // batas menulis response
    IdleTimeout:       120 * time.Second, // batas menunggu request berikutnya di koneksi keep-alive
    MaxHeaderBytes:    1 << 20,           // 1 MiB
}
log.Fatal(srv.ListenAndServe())
```

Nilai di atas adalah titik awal yang wajar untuk API JSON. Endpoint upload besar atau streaming butuh penyesuaian (dibahas di Pendalaman).

### Graceful shutdown

"Graceful" artinya: berhenti menerima request baru, tunggu request yang sedang berjalan selesai, baru keluar. Polanya:

```go
func main() {
    mux := http.NewServeMux()
    mux.HandleFunc("GET /lambat", func(w http.ResponseWriter, r *http.Request) {
        time.Sleep(2 * time.Second)
        fmt.Fprintln(w, "selesai")
    })
    srv := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}

    // ctx dibatalkan saat menerima Ctrl+C (SIGINT) atau SIGTERM (dari Docker/Kubernetes).
    ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
    defer stop()

    go func() {
        log.Println("server berjalan")
        if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
            log.Fatal(err)
        }
    }()

    <-ctx.Done() // tunggu sinyal
    log.Println("sinyal diterima, shutdown dimulai")

    shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
    defer cancel()
    if err := srv.Shutdown(shutdownCtx); err != nil {
        log.Println("shutdown paksa:", err)
        srv.Close()
    }
    log.Println("server berhenti dengan rapi")
}
```

Jika sebuah request ke `/lambat` sedang berjalan saat Ctrl+C ditekan, outputnya seperti ini (uji coba di Go 1.26 dengan port acak, timestamp log dihapus; baris `klien menerima` dicetak oleh klien uji yang memanggil `/lambat`):

```
server berjalan
sinyal diterima, shutdown dimulai
klien menerima: 200 "selesai\n"
server berhenti dengan rapi
```

Klien tetap menerima jawabannya, dan baru setelah itu server berhenti. Tanpa `Shutdown`, klien akan mendapat koneksi terputus.

Tiga hal yang sering membingungkan:

1. `ListenAndServe` **langsung** mengembalikan `http.ErrServerClosed` begitu `Shutdown` dipanggil. Itu bukan error, jadi jangan `log.Fatal` karenanya. Dan karena ia langsung kembali, **jangan** biarkan `main` selesai di situ: tunggu `Shutdown` selesai.
2. `Shutdown` butuh context dengan batas waktu. Tanpa itu, satu request yang macet membuat shutdown menunggu selamanya.
3. Kubernetes mengirim SIGTERM, lalu SIGKILL setelah `terminationGracePeriodSeconds` (default 30 detik). Batas shutdown kamu harus lebih pendek dari itu.

### Membatasi ukuran body

Klien bisa mengirim body sebesar apa pun. `json.NewDecoder(r.Body).Decode(&v)` akan terus membaca. Batasi dengan `http.MaxBytesReader`:

```go
func create(w http.ResponseWriter, r *http.Request) {
    r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // maksimal 1 MiB
    var in Input
    if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
        var tooBig *http.MaxBytesError
        if errors.As(err, &tooBig) {
            http.Error(w, "body terlalu besar", http.StatusRequestEntityTooLarge) // 413
            return
        }
        http.Error(w, "JSON tidak valid", http.StatusBadRequest)
        return
    }
    // ...
}
```

Hasil dengan batas 10 byte:

```
ok "halo"
  status 200
ok "0123456789"
  status 200
err=http: request body too large limit=10 dibaca=10
  status 413
```

Body tepat 10 byte masih lolos, 11 byte ditolak dengan `*http.MaxBytesError`.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Timeout** | Batas waktu sebuah operasi. Nol di `http.Server` berarti tanpa batas. |
| **Slowloris** | Serangan dengan membuka banyak koneksi dan mengirim request sangat lambat supaya server kehabisan koneksi/memori. |
| **Keep-alive** | Satu koneksi TCP dipakai untuk beberapa request berurutan. Default di HTTP/1.1. |
| **Idle connection** | Koneksi keep-alive yang sedang tidak memproses request. |
| **Graceful shutdown** | Berhenti menerima request baru dan menunggu request berjalan selesai. |
| **SIGTERM / SIGINT** | Sinyal OS untuk meminta proses berhenti. SIGINT = Ctrl+C, SIGTERM = dari Docker/Kubernetes/systemd. |
| **SIGKILL** | Sinyal pembunuh paksa. Tidak bisa ditangkap. |
| **`http.ErrServerClosed`** | Error "normal" yang dikembalikan `Serve`/`ListenAndServe` setelah `Shutdown`/`Close`. |
| **413 Payload Too Large** | Status untuk body yang melebihi batas. |
| **431 Request Header Fields Too Large** | Status untuk header yang melebihi batas. |
| **503 Service Unavailable** | Status dari `http.TimeoutHandler` saat handler kelamaan. |
| **Listener** | Objek yang menerima koneksi TCP baru (`net.Listener`). |

### Cek pemahaman

**1.** Apa nilai `ReadTimeout` server yang dibuat oleh `http.ListenAndServe(":8080", mux)`, dan apa artinya?

<details><summary>Jawaban</summary>

Nol, artinya tanpa batas waktu. Begitu pula semua timeout lainnya. Klien lambat bisa menahan koneksi selamanya.

</details>

**2.** Kenapa `log.Fatal(srv.ListenAndServe())` di goroutine bermasalah saat dipadukan dengan graceful shutdown?

<details><summary>Jawaban</summary>

Saat `Shutdown` dipanggil, `ListenAndServe` langsung mengembalikan `http.ErrServerClosed`, dan `log.Fatal` memanggil `os.Exit(1)`. Proses mati seketika, request yang sedang berjalan terputus, dan exit code-nya menandakan error. Cek dulu: `if !errors.Is(err, http.ErrServerClosed) { log.Fatal(err) }`.

</details>

**3.** `srv.Shutdown(context.Background())`. Apa risikonya?

<details><summary>Jawaban</summary>

Tidak ada batas waktu. Jika ada handler yang macet atau long-poll yang tidak pernah selesai, `Shutdown` menunggu selamanya, sampai orchestrator mengirim SIGKILL. Selalu beri batas: `context.WithTimeout(context.Background(), 10*time.Second)`.

</details>

**4.** Dengan `MaxBytesReader` batas 1 MiB, klien mengirim body 5 MiB. Apa yang terjadi?

<details><summary>Jawaban</summary>

Pembacaan berhenti setelah 1 MiB dan mengembalikan `*http.MaxBytesError`. Handler membalas 413. Server juga menandai koneksi untuk ditutup setelah response, sehingga sisa body tidak perlu dibaca.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Timeout di sepanjang hidup sebuah koneksi

```
 koneksi diterima
     │
     │◄──────────── ReadHeaderTimeout ─────────►│
     │  request line + header dibaca              │
     │◄────────────────────── ReadTimeout ─────────────────────►│
     │                                            │ body dibaca   │
     │                                            │ (oleh handler)│
     │                                            │◄─────────── WriteTimeout ────────────►│
     │                                            │   handler berjalan, response ditulis   │
     │                                                                                     │
     │                                                       IdleTimeout ◄───────────────►│
     │                                                (menunggu request berikutnya)        │
     ▼                                                                                     ▼
                                                                          request ke-2 ... atau tutup
```

| Field | Mulai dihitung | Berakhir | Jika 0 |
|---|---|---|---|
| `ReadHeaderTimeout` | awal membaca request | header selesai dibaca | pakai `ReadTimeout` |
| `ReadTimeout` | awal membaca request | header **dan** body selesai | tanpa batas |
| `WriteTimeout` | header request selesai dibaca | response selesai ditulis | tanpa batas |
| `IdleTimeout` | response selesai | request berikutnya mulai | pakai `ReadTimeout` |

Detail yang sering disalahpahami:

- **`WriteTimeout` mencakup waktu handler bekerja**, bukan hanya waktu menulis ke jaringan. Ia adalah deadline tulis di socket, yang dipasang begitu header request selesai dibaca. Jika handler butuh 40 detik dan `WriteTimeout` 30 detik, write ke socket gagal.
- **Handler tidak tahu WriteTimeout sudah lewat.** Ia terus bekerja sampai selesai. `Write` gagal tanpa ribut, dan klien hanya melihat koneksi putus. Uji coba Go 1.26 dengan handler yang tidur 500 ms dan `WriteTimeout` 200 ms:

```
WriteTimeout: Get "http://127.0.0.1:57872/": EOF
```

Bukan 503, bukan response apa pun. Untuk membatasi waktu handler dengan response yang jelas, pakai `http.TimeoutHandler` atau context deadline (bagian 3).

- **`ReadTimeout` sulit dipakai untuk upload**, karena berlaku sama untuk semua endpoint. Dokumentasi Go sendiri menyarankan `ReadHeaderTimeout` sebagai pengganti utama, lalu mengatur deadline body per handler dengan `http.NewResponseController(w).SetReadDeadline(...)`.
- **`IdleTimeout` nol tidak berarti tanpa batas** jika `ReadTimeout` diisi: ia memakai nilai `ReadTimeout`. Tetap isi secara eksplisit supaya jelas.

### Memilih nilai

| Jenis service | ReadHeader | Read | Write | Idle |
|---|---|---|---|---|
| API JSON biasa | 5s | 10–15s | 15–30s | 60–120s |
| Upload file besar | 5s | 0 + deadline per handler | 60s+ | 120s |
| SSE / streaming | 5s | 10s | 0 + deadline per handler | 120s |
| Di belakang load balancer | sesuaikan: `IdleTimeout` server **lebih besar** dari idle timeout load balancer | | | |

Poin terakhir sering diabaikan. Jika server menutup koneksi idle lebih cepat daripada load balancer, load balancer bisa mengirim request ke koneksi yang baru saja ditutup server, menghasilkan error 502 sporadis yang sulit dilacak.

### Deadline per request dengan ResponseController

```go
func upload(w http.ResponseWriter, r *http.Request) {
    rc := http.NewResponseController(w)
    rc.SetReadDeadline(time.Now().Add(5 * time.Minute))  // khusus endpoint ini
    rc.SetWriteDeadline(time.Now().Add(5 * time.Minute))
    // ... baca body besar
}
```

Ini cara yang benar untuk "satu endpoint butuh waktu lama" tanpa melonggarkan seluruh server.

---

## 2. Membatasi ukuran

### Header: MaxHeaderBytes

`MaxHeaderBytes` (default `http.DefaultMaxHeaderBytes` = 1 MiB) membatasi request line + header. Batasnya **tidak presisi**: server memberi kelonggaran beberapa KB untuk buffer baca. Uji coba di Go 1.26:

```
MaxHeaderBytes=1024 header 5000 byte → 200 "ok"
MaxHeaderBytes=1024 header 8000 byte → 200 "ok"
MaxHeaderBytes=1024 header 20000 byte → 431 "431 Request Header Fields Too Large"
MaxHeaderBytes=0 header 1048576 byte → 200 "ok"
MaxHeaderBytes=0 header 2097152 byte → 431 "431 Request Header Fields Too Large"
```

Default 1 MiB sudah cukup ketat untuk kebanyakan service. Menurunkannya (misalnya 64 KB) mengurangi memori per koneksi, tapi hati-hati dengan cookie besar atau JWT yang panjang.

### Body: MaxBytesReader, bukan LimitReader

```go
r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
```

Kenapa tidak `io.LimitReader(r.Body, 1<<20)`?

| | `io.LimitReader` | `http.MaxBytesReader` |
|---|---|---|
| Body melebihi batas | **EOF biasa**: data terpotong diam-diam, JSON rusak atau, lebih buruk, valid tapi tidak lengkap | Error `*http.MaxBytesError` yang bisa dideteksi |
| Status yang bisa kamu kirim | Tidak tahu ada pelanggaran | 413 |
| Koneksi | Server mungkin mencoba membaca sisa body untuk keep-alive | Ditandai untuk ditutup setelah response, sisa body tidak dibaca |

Body yang belum dibaca handler tetap dibuang server sebelum request berikutnya di koneksi yang sama, tapi hanya sampai batas tertentu (sekitar 256 KB). Lebih dari itu, koneksi ditutup. Jadi tanpa batas di handler, ancaman terbesar justru handler kamu sendiri yang membaca seluruh body ke memori (`io.ReadAll`, `json.Decode`).

Untuk API, pasang batas di middleware global dengan nilai konservatif, lalu longgarkan per route untuk upload:

```go
func LimitBody(n int64) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            r.Body = http.MaxBytesReader(w, r.Body, n)
            next.ServeHTTP(w, r)
        })
    }
}
```

`ParseMultipartForm(maxMemory)` juga perlu diperhatikan: `maxMemory` hanya membatasi bagian yang disimpan di memori, sisanya ditulis ke file sementara di disk. Tanpa `MaxBytesReader`, upload multipart bisa memenuhi disk.

---

## 3. TimeoutHandler: batas waktu dengan response yang jelas

```go
h := http.TimeoutHandler(slowHandler, 2*time.Second, `{"error":"timeout"}`)
```

Cara kerjanya:

```
TimeoutHandler.ServeHTTP
  ├─ ctx, cancel := context.WithTimeout(r.Context(), dt)
  ├─ buat timeoutWriter (buffer di memori, bukan w asli)
  ├─ go handler.ServeHTTP(tw, r.WithContext(ctx))
  └─ select:
       ├─ handler selesai → salin header, status, dan isi buffer ke w asli
       └─ ctx habis      → tulis 503 + pesan ke w asli,
                           tandai tw.timedOut (Write berikutnya → http.ErrHandlerTimeout)
```

Hasil uji coba Go 1.26, handler yang menunggu `r.Context().Done()` dengan batas 100 ms:

```
handler lambat: ctx context deadline exceeded
TimeoutHandler → 503 "{\"error\":\"timeout\"}" CT=""; Write di handler: http: Handler timeout
```

Konsekuensi desain ini:

1. **Handler tetap berjalan** di goroutine-nya setelah timeout. `TimeoutHandler` hanya membatalkan context. Jika handler tidak memeriksa `ctx` (misalnya `time.Sleep` atau query DB tanpa `QueryContext`), ia terus memakan resource.
2. **Seluruh response di-buffer di memori**, jadi `TimeoutHandler` tidak cocok untuk streaming atau download besar. `Flush` tidak didukung.
3. **Content-Type pesan timeout tidak di-set** (lihat `CT=""` di atas). Di server sungguhan Go akan menebaknya (biasanya `text/plain`). Jika API kamu harus selalu JSON, tulis middleware timeout sendiri berbasis context, atau set header di lapisan luar dengan hati-hati.
4. Status 503 memberi tahu load balancer/klien bahwa ini masalah sementara.

Alternatif yang lebih ringan dan sering dipakai: middleware yang hanya memasang deadline di context (`context.WithTimeout`) dan mengandalkan semua I/O di handler menghormati context (`QueryContext`, `http.NewRequestWithContext`). Handler sendiri yang memutuskan response saat `ctx.Err() != nil`.

---

## 4. Shutdown, Close, dan apa yang terjadi di dalamnya

```
srv.Shutdown(ctx)
  1. tandai server sedang shutdown (Serve/ListenAndServe langsung kembali: ErrServerClosed)
  2. tutup semua listener                      → tidak ada koneksi baru
  3. jalankan fungsi RegisterOnShutdown (masing-masing di goroutine sendiri)
  4. loop polling (1ms, 2ms, 4ms, ... maks 500ms):
       tutup koneksi yang idle
       jika semua koneksi sudah tertutup → return nil
       jika ctx selesai                  → return ctx.Err()
```

Fakta penting:

- **Koneksi yang sedang aktif tidak diputus.** Shutdown menunggu sampai response selesai dan koneksi menjadi idle, lalu menutupnya. Response yang dikirim selama shutdown membawa `Connection: close`.
- **Shutdown tidak membatalkan context request.** Ini sering mengejutkan. Uji coba: handler yang menunggu `r.Context().Done()` atau 1 detik, Shutdown dengan batas 300 ms:

```
Shutdown: context deadline exceeded true setelah 300ms
Serve: http: Server closed
handler: selesai normal, ctx.Err() = <nil>
```

Handler sama sekali tidak tahu server sedang shutdown. Untuk handler pendek ini tidak masalah, tapi long-poll, SSE, atau proses panjang akan menahan Shutdown sampai batas waktunya habis.

- **Koneksi hijacked (WebSocket) tidak ditunggu dan tidak ditutup.** Kamu harus memberi tahu mereka sendiri, biasanya lewat `RegisterOnShutdown`.
- **Setelah Shutdown, server tidak bisa dipakai lagi.** `Serve` berikutnya langsung mengembalikan `ErrServerClosed`.
- **`Close()`** menutup listener dan **semua** koneksi seketika, termasuk yang aktif. Dipakai sebagai langkah kedua jika Shutdown melewati batas waktu.

### Memberi tahu handler bahwa server sedang shutdown

Gabungkan `BaseContext` dan `RegisterOnShutdown`:

```go
base, cancel := context.WithCancel(context.Background())
srv := &http.Server{
    Handler:     h,
    BaseContext: func(net.Listener) context.Context { return base },
}
srv.RegisterOnShutdown(cancel)
```

Context setiap request diturunkan dari `base`, jadi begitu Shutdown memanggil `cancel`, semua `r.Context()` ikut selesai. Uji coba dengan handler long-poll yang menunggu 10 detik:

```
handler: berhenti karena context canceled
Shutdown: <nil> dalam 0s
```

Handler melihat pembatalan, mengembalikan response, koneksi menjadi idle, dan Shutdown selesai hampir seketika, alih-alih menunggu 10 detik atau sampai batas waktu.

Trade-off: semua request ikut dibatalkan, termasuk request pendek yang sebenarnya bisa selesai normal (misalnya query DB yang memakai `r.Context()` akan gagal). Alternatif yang lebih halus: buat channel/context "shutting down" terpisah yang hanya dipantau oleh handler panjang (long-poll, SSE), sementara request biasa memakai context aslinya.

### Urutan shutdown aplikasi lengkap

```
SIGTERM
  │
  ├─ 1. (opsional) tandai readiness probe gagal, tunggu beberapa detik
  │      supaya load balancer berhenti mengirim request baru
  ├─ 2. srv.Shutdown(ctx 10–25s)  ── request berjalan diselesaikan
  │      └─ jika timeout: srv.Close()
  ├─ 3. hentikan worker/consumer background, tunggu mereka (WaitGroup/errgroup)
  ├─ 4. flush log/trace/metrics
  └─ 5. tutup DB pool, koneksi Redis, dll. (TERAKHIR, karena handler masih memakainya)
```

Langkah 1 penting di Kubernetes: pod dihapus dari endpoint Service **secara asinkron** terhadap SIGTERM. Tanpa jeda, beberapa request baru masih datang setelah listener ditutup dan mendapat "connection refused".

Langkah 5 sering salah urut: menutup DB di `defer` yang berjalan sebelum Shutdown selesai membuat request terakhir gagal dengan "sql: database is closed".

---

## 5. Siklus hidup koneksi: ConnState, BaseContext, ConnContext

### ConnState

```
          ┌──────── StateNew ────────┐
          │                          ▼
          │                    StateActive ◄──┐
          │                          │        │ request berikutnya
          │                          ▼        │ (keep-alive)
          │                     StateIdle ────┘
          │                          │
          ▼                          ▼
   StateHijacked               StateClosed
```

Callback `srv.ConnState` dipanggil setiap transisi. Uji coba dengan tiga request berurutan dari satu klien, lalu satu request dari klien lain:

```
   ConnState: new
   ConnState: active
   ConnState: idle
request 1 conn id 1
   ConnState: active
   ConnState: idle
request 2 conn id 1
   ConnState: active
   ConnState: idle
request 3 conn id 1
   ConnState: new
   ConnState: active
   ConnState: idle
client lain: conn id 2
   ConnState: closed
   ConnState: closed
```

Ini bukti keep-alive: tiga request memakai **satu** koneksi (`new` hanya sekali). Kegunaan `ConnState`: metrik jumlah koneksi aktif/idle, membatasi jumlah koneksi, atau debugging kebocoran koneksi di sisi klien (klien yang lupa menutup `res.Body` membuat koneksi baru terus-menerus, terlihat sebagai banyak `new`).

### BaseContext dan ConnContext

```
BaseContext(listener)           ← sekali per listener
   └─ ConnContext(ctx, conn)    ← sekali per koneksi TCP
        └─ request ctx          ← sekali per request, dibatalkan saat klien putus
                                   atau handler selesai
```

- `BaseContext`: tempat menaruh nilai yang berlaku untuk seluruh server (logger dasar, context yang dibatalkan saat shutdown).
- `ConnContext`: tempat menaruh nilai per koneksi, misalnya ID koneksi untuk log, atau informasi TLS. Di contoh di atas, ID diberikan di sini, sehingga ketiga request lewat koneksi yang sama mendapat ID `1`.

Context request dibatalkan otomatis saat klien memutus koneksi (di HTTP/1.x, server mendeteksinya lewat pembacaan latar belakang setelah body request selesai dibaca) dan saat `ServeHTTP` kembali. Itulah sebabnya query DB yang memakai `r.Context()` ikut berhenti saat klien menutup tab browser.

### Keep-alive dari sisi server

- `srv.SetKeepAlivesEnabled(false)` mematikan keep-alive (setiap response membawa `Connection: close`). Jarang dibutuhkan, kecuali saat shutdown (Shutdown sudah melakukannya otomatis).
- Klien yang tidak membaca habis dan menutup `res.Body` tidak bisa memakai ulang koneksinya. Dari sisi server ini terlihat sebagai banyak koneksi baru dan banyak koneksi `idle` yang menumpuk sampai `IdleTimeout`.

---

## 6. Listener sendiri dan port 0

`ListenAndServe` = `net.Listen("tcp", addr)` + `Serve(ln)`. Memisahkan keduanya berguna:

```go
ln, err := net.Listen("tcp", "127.0.0.1:0") // port 0 = pilih port kosong
if err != nil { ... }
fmt.Println("listen di", ln.Addr())         // tahu port sebenarnya
go srv.Serve(ln)
```

- **Test**: port 0 mencegah bentrok port saat test berjalan paralel. `httptest.NewServer` melakukan hal yang sama.
- **Gagal cepat**: error "address already in use" muncul di `net.Listen`, sebelum kamu menjalankan goroutine `Serve`, sehingga bisa ditangani di `main` dengan jelas.
- **Kontrol**: listener bisa dibungkus (misalnya `netutil.LimitListener` untuk membatasi jumlah koneksi bersamaan) atau diterima dari systemd socket activation.

---

## 7. Fungsi Run yang bisa diuji

Pola yang menggabungkan semuanya, dan menjadi Soal 3:

```go
func Run(ctx context.Context, srv *http.Server, ln net.Listener, grace time.Duration) error {
    errc := make(chan error, 1)
    go func() { errc <- srv.Serve(ln) }()

    select {
    case err := <-errc: // Serve gagal sebelum diminta berhenti
        if errors.Is(err, http.ErrServerClosed) {
            return nil
        }
        return err
    case <-ctx.Done(): // diminta berhenti (sinyal, atau test)
    }

    sctx, cancel := context.WithTimeout(context.Background(), grace)
    defer cancel()
    if err := srv.Shutdown(sctx); err != nil {
        srv.Close() // grace habis: putus paksa
        <-errc
        return fmt.Errorf("shutdown: %w", err)
    }
    <-errc
    return nil
}

// main:
ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
defer stop()
if err := Run(ctx, srv, ln, 20*time.Second); err != nil {
    log.Fatal(err)
}
```

Kenapa `context.Background()` untuk `sctx`, bukan `ctx`? Karena `ctx` **sudah dibatalkan** (itulah alasan kita sampai di sini). Shutdown dengan context yang sudah selesai langsung kembali dengan error tanpa menunggu apa pun. Ini salah satu bug graceful shutdown paling umum.

Kenapa `errc` ber-buffer 1? Jika `Run` kembali lewat jalur error tanpa membaca `errc`, goroutine `Serve` tetap bisa mengirim dan selesai, tidak bocor.

`signal.NotifyContext` dan `stop()`: selama `stop()` belum dipanggil, sinyal berikutnya ikut "ditelan" oleh `NotifyContext`. Setelah `stop()`, sinyal kembali ke perilaku default. Jika kamu ingin Ctrl+C kedua saat shutdown langsung membunuh proses (biasanya diinginkan developer yang tidak sabar), panggil `stop()` tepat setelah `<-ctx.Done()`, bukan hanya lewat `defer`.

---

## 8. Jebakan production

1. **`http.ListenAndServe` atau `http.Server{}` tanpa timeout.** Rentan Slowloris dan kebocoran koneksi. Linter keamanan (gosec G114 dan G112) menandai pola ini.
2. **`log.Fatal(srv.ListenAndServe())`** bersama graceful shutdown: proses mati saat `ErrServerClosed`.
3. **Shutdown memakai context yang sudah dibatalkan** (context sinyal). Shutdown langsung gagal tanpa menunggu.
4. **Shutdown tanpa batas waktu**, melebihi grace period orchestrator sehingga tetap berakhir dengan SIGKILL.
5. **Menutup DB sebelum Shutdown selesai.**
6. **`WriteTimeout` lebih kecil dari waktu handler terlama.** Klien mendapat EOF misterius tanpa status, dan log server tidak menunjukkan error apa pun.
7. **`IdleTimeout` server lebih kecil dari idle timeout load balancer**: 502 sporadis.
8. **Body tanpa batas** (`io.ReadAll(r.Body)`, `json.Decode`) dan `ParseMultipartForm` tanpa `MaxBytesReader`.
9. **`TimeoutHandler` untuk endpoint streaming**: response di-buffer, Flush tidak berfungsi.
10. **Handler long-poll yang tidak memantau context**: Shutdown selalu menunggu sampai batas waktu.
11. **Goroutine background dari handler** yang terus berjalan setelah Shutdown kembali, lalu memakai resource yang sudah ditutup.

---

## 9. Checklist best practice

1. Selalu pakai `&http.Server{...}` dengan `ReadHeaderTimeout`, `ReadTimeout`/deadline per handler, `WriteTimeout`, `IdleTimeout`.
2. Pisahkan `net.Listen` dan `Serve` supaya error bind tertangani dan server mudah diuji dengan port 0.
3. Graceful shutdown dengan `signal.NotifyContext` + `Shutdown(ctx dengan timeout)` + `Close()` sebagai fallback.
4. Perlakukan `http.ErrServerClosed` sebagai sukses.
5. Batas shutdown < grace period orchestrator; jeda readiness sebelum Shutdown di Kubernetes.
6. Tutup dependency (DB, cache) **setelah** Shutdown selesai.
7. Batasi body dengan `http.MaxBytesReader` dan balas 413 untuk `*http.MaxBytesError`.
8. Gunakan `http.TimeoutHandler` atau deadline context untuk membatasi waktu handler; pastikan I/O di handler menghormati `r.Context()`.
9. Beri tahu handler panjang (long-poll, SSE, WebSocket) tentang shutdown lewat `RegisterOnShutdown`/`BaseContext`.
10. Pantau koneksi dengan `ConnState` jika perlu metrik atau debugging keep-alive.

---

## Ringkasan

- `http.ListenAndServe` membuat server tanpa timeout. Di production, konfigurasi `http.Server` sendiri.
- `ReadHeaderTimeout` menahan Slowloris; `ReadTimeout` mencakup body; `WriteTimeout` mencakup waktu handler + menulis; `IdleTimeout` mengatur koneksi keep-alive yang menganggur. Nol berarti tanpa batas (atau mewarisi `ReadTimeout`).
- `MaxHeaderBytes` membatasi header (431), `http.MaxBytesReader` membatasi body dengan error yang bisa dideteksi (413).
- `http.TimeoutHandler` memberi 503 dan membatalkan context handler, tapi mem-buffer response dan tidak menghentikan handler yang mengabaikan context.
- `Shutdown` menutup listener, menunggu koneksi aktif menjadi idle, lalu menutupnya. Ia tidak membatalkan context request dan tidak menunggu koneksi hijacked. `Close` memutus semuanya seketika.
- `BaseContext` + `RegisterOnShutdown` memberi tahu handler bahwa shutdown dimulai. `ConnContext` dan `ConnState` memberi visibilitas per koneksi.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

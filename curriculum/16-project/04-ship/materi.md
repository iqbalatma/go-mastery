# Graceful Shutdown, Docker & Deploy

Ini tahap terakhir Linkpendek. Di tahap 1 kamu mendesain domain dan config, di tahap 2 membangun storage dan HTTP API, di tahap 3 menambahkan auth, rate limit, dan observability. Sekarang pertanyaannya bukan lagi "apakah fiturnya jalan?", tapi **"apa yang terjadi saat aplikasi ini dinyalakan, di-deploy ulang, dan dimatikan, ribuan kali, tanpa ada yang menonton?"**

Bug di tahap ini jarang terlihat di laptop. Ia muncul sebagai lonjakan error 502 setiap kali deploy, klik yang hilang karena counter tidak sempat di-flush, database SQLite yang corrupt karena proses dibunuh di tengah tulis, atau `/debug/pprof` yang ternyata terbuka ke internet.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan apa yang terjadi saat orchestrator (Docker, Kubernetes) menghentikan aplikasi: SIGTERM, grace period, SIGKILL.
- **(Dasar)** Menulis `main` yang menangkap sinyal dengan `signal.NotifyContext` dan mematikan server dengan `Shutdown`.
- **(Dasar)** Membedakan `/healthz` (liveness) dan `/readyz` (readiness).
- **(Dasar)** Menanamkan versi ke binary dengan `-ldflags` dan membacanya kembali dengan `debug.ReadBuildInfo`.
- Merakit `main` yang lengkap untuk Linkpendek: config, logger, database, server publik, server admin, dan urutan penutupan yang benar.
- Menulis fungsi `Run` yang bisa diuji: shutdown dengan request in-flight, shutdown yang melewati timeout.
- Membuat Dockerfile multi-stage dengan image akhir distroless tanpa cgo.
- Menyiapkan CI (vet, `-race`, govulncheck) dan checklist go-live.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Banyak bagian di sini merujuk ulang modul sebelumnya. Kalau ada yang terasa asing, buka modul yang disebut, lalu kembali.

---

## 🌱 Dasar

### Analogi: menutup restoran

Bayangkan restoran yang tutup jam 22.00. Pemilik yang ceroboh mematikan lampu dan mengunci pintu tepat jam 22.00, padahal masih ada tamu yang sedang makan dan pesanan ojol yang sedang dimasak. Pemilik yang baik melakukannya berurutan:

1. **Pasang papan "TUTUP"** di pintu, supaya aplikasi ojol berhenti mengirim pesanan baru. (Ini **readiness** yang berubah jadi "tidak siap".)
2. **Kunci pintu masuk**, tapi tamu yang sudah di dalam tetap dilayani sampai selesai. (Ini `Shutdown`: berhenti menerima koneksi baru, menunggu request yang sedang berjalan.)
3. **Batasi waktu tunggu.** Kalau ada tamu yang tidak pulang-pulang sampai 22.30, minta keluar. (Ini **shutdown timeout**, lalu `Close`.)
4. **Baru matikan kompor dan kunci gudang.** (Tutup database, flush data yang masih di memori.)

Urutan ini persis yang akan kamu tulis di Go.

### Bagaimana aplikasi "diminta" berhenti

Saat kamu deploy versi baru, orchestrator (Docker, Kubernetes, systemd) tidak langsung membunuh proses lama. Ia mengirim **sinyal**:

```
docker stop / kubectl rollout / systemctl stop
        │
        ▼
   SIGTERM  ──►  aplikasi punya waktu (grace period, default 10s di Docker, 30s di Kubernetes)
        │         untuk beres-beres dan keluar sendiri
        ▼
   SIGKILL  ──►  kalau belum keluar juga: dibunuh paksa, tanpa defer, tanpa flush
```

Ctrl+C di terminal mengirim **SIGINT**, sinyal yang mirip. Aplikasi Go yang tidak menangani sinyal ini langsung mati saat menerimanya: request yang sedang jalan terputus, dan `defer` di `main` **tidak dijalankan**.

### Menangkap sinyal dengan signal.NotifyContext

Cara idiomatik sejak Go 1.16 adalah mengubah sinyal menjadi **context yang dibatalkan** (lihat Modul 5 › Cancel Propagation & Context Tree):

```go
func main() {
    ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
    defer stop()
    syscall.Kill(os.Getpid(), syscall.SIGTERM) // pura-pura orchestrator mengirim SIGTERM
    <-ctx.Done()
    fmt.Println("err:", ctx.Err())
    fmt.Println("cause:", context.Cause(ctx))
}
```

Output (Go 1.26):

```
err: context canceled
cause: terminated signal received
```

Setelah ini, semua yang menerima `ctx` (server, worker, query database) bisa tahu bahwa aplikasi sedang diminta berhenti. `context.Cause` memberi tahu sinyal mana yang diterima, berguna untuk log.

### Server yang berhenti dengan sopan: Shutdown

`http.Server` punya dua cara berhenti:

| Method | Yang dilakukan |
|---|---|
| `Shutdown(ctx)` | Tutup listener (tidak menerima koneksi baru), tunggu request yang sedang berjalan selesai, lalu kembali. Kalau `ctx` habis duluan, kembali dengan error ctx. |
| `Close()` | Tutup listener **dan semua koneksi aktif** sekarang juga. Request yang sedang berjalan terputus. |

Contoh dengan handler yang butuh 1 detik, lalu `Shutdown` dipanggil di tengahnya:

```go
mux.HandleFunc("/lambat", func(w http.ResponseWriter, r *http.Request) {
    time.Sleep(1 * time.Second)
    fmt.Fprint(w, "selesai")
})
// ... server jalan, klien mengirim GET /lambat, 200ms kemudian:
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
err := srv.Shutdown(ctx)
```

Output (waktu dibulatkan ke 100ms, bisa sedikit berbeda di mesinmu):

```
200ms Shutdown dimulai
200ms Serve kembali: http: Server closed
1s klien dapat: 200 OK
1.3s Shutdown selesai: <nil>
```

Perhatikan tiga hal:

- `Serve` **langsung** kembali dengan `http.ErrServerClosed` begitu `Shutdown` dipanggil. Jangan jadikan itu tanda program boleh keluar.
- Klien tetap mendapat `200 OK`. Request in-flight tidak dikorbankan.
- `Shutdown` baru kembali setelah request selesai. (Kenapa 1.3s, bukan 1s? Bagian Pendalaman §4.)

Kalau timeout-nya diganti 300ms, request belum selesai saat waktu habis:

```
200ms Shutdown dimulai
200ms Serve kembali: http: Server closed
500ms Shutdown selesai: context deadline exceeded
```

Di titik itu kamu harus memutuskan: panggil `srv.Close()` untuk memutus paksa, lalu lanjut menutup resource lain.

### Dua pertanyaan berbeda: hidup? siap?

Orchestrator bertanya dua hal ke aplikasimu lewat HTTP:

| Endpoint | Pertanyaan | Kalau gagal, orchestrator... |
|---|---|---|
| `GET /healthz` (**liveness**) | "Prosesmu masih hidup dan tidak macet?" | **Me-restart** container. |
| `GET /readyz` (**readiness**) | "Boleh aku kirimi trafik sekarang?" | **Berhenti mengirim trafik** ke instance ini, tanpa restart. |

Aturan praktis untuk Linkpendek:

- `/healthz` hampir selalu `200`. Jangan periksa database di sini. Kalau database mati sebentar, me-restart semua instance aplikasi tidak memperbaiki database, malah memperparah.
- `/readyz` `503` saat aplikasi baru start (belum siap), saat database tidak bisa di-ping, dan **saat shutdown sudah dimulai** (papan "TUTUP").

### Versi: binary harus tahu dirinya siapa

Saat ada insiden, pertanyaan pertama selalu "versi berapa yang sedang jalan?". Go menyediakan dua sumber:

**1. `-ldflags -X`** mengisi variabel string saat link:

```go
package main

var version = "" // diisi saat build

func main() { fmt.Println("version:", version) }
```

```
$ go build -ldflags "-X main.version=v1.4.0" -o app . && ./app
version: v1.4.0
```

**2. `debug.ReadBuildInfo()`** membaca metadata yang otomatis ditanam toolchain, termasuk commit git:

```go
bi, ok := debug.ReadBuildInfo()
fmt.Println(bi.Main.Version, bi.GoVersion)
for _, s := range bi.Settings { /* vcs.revision, vcs.modified, ... */ }
```

Output asli dari build di repo git (Go 1.26):

```
Main.Path: example.com/linkpendek Main.Version: v0.0.0-20261209120954-f570872188ca
GoVersion: go1.26.0
vcs.revision=f570872188ca66a1403a150aca471645b5568c5e
vcs.time=2026-12-09T12:09:54Z
vcs.modified=false
```

Dengan `go run .`, `Main.Version` bernilai `(devel)` dan tidak ada setting `vcs.*`. Soal Pemanasan 1 menggabungkan kedua sumber ini.

### Docker dalam satu paragraf

Go menghasilkan **satu file binary**. Dengan `CGO_ENABLED=0`, binary itu statis: tidak butuh libc atau library apa pun di sistem. Linkpendek memakai `modernc.org/sqlite`, SQLite yang sudah ditranslasi ke Go murni, jadi tetap bisa `CGO_ENABLED=0`. Karena itu image Docker-nya cukup dua tahap: tahap **build** memakai image `golang` yang besar, tahap **runtime** hanya berisi binary di atas image minimal (`distroless/static` atau `scratch`). Hasilnya image belasan MB, bukan ratusan, dan tanpa shell yang bisa dipakai penyerang. Lihat `Dockerfile.contoh` di folder ini.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Signal** | Pesan dari OS ke proses. `SIGTERM` = "tolong berhenti", `SIGINT` = Ctrl+C, `SIGKILL` = dibunuh paksa (tidak bisa ditangkap). |
| **Grace period** | Waktu antara SIGTERM dan SIGKILL. Kubernetes: `terminationGracePeriodSeconds`, default 30s. |
| **Graceful shutdown** | Berhenti tanpa memutus pekerjaan yang sedang berjalan dan tanpa kehilangan data. |
| **In-flight request** | Request yang sudah diterima dan sedang diproses handler. |
| **Liveness probe** | Pemeriksaan "masih hidup?". Gagal → restart. |
| **Readiness probe** | Pemeriksaan "siap menerima trafik?". Gagal → dikeluarkan dari load balancer. |
| **Drain** | Masa setelah readiness jadi 503, ketika load balancer berhenti mengirim trafik baru. |
| **ldflags** | Flag untuk linker Go. `-X pkg.var=nilai` mengisi variabel string. |
| **Multi-stage build** | Dockerfile dengan beberapa `FROM`. Hanya hasil tahap terakhir yang jadi image. |
| **Distroless** | Image base dari Google tanpa shell dan package manager, hanya file minimum untuk menjalankan binary. |
| **cgo** | Mekanisme Go memanggil kode C. `CGO_ENABLED=0` mematikannya, sehingga binary statis. |
| **govulncheck** | Tool resmi Go yang memeriksa apakah kodemu **benar-benar memanggil** fungsi yang punya kerentanan yang diketahui. |
| **PID 1** | Proses pertama di container. Ialah yang menerima SIGTERM dari `docker stop`. |

### Cek pemahaman

**1.** Kenapa `defer db.Close()` di `main` tidak cukup untuk menjamin database ditutup saat deploy?

<details><summary>Jawaban</summary>

Tanpa penanganan sinyal, SIGTERM membunuh proses Go secara langsung dan `defer` tidak pernah jalan. `defer` juga dilewati oleh `os.Exit` dan `log.Fatal`. Supaya `defer` jalan, `main` harus menangkap sinyal (mis. `signal.NotifyContext`), lalu **kembali secara normal**.

</details>

**2.** `srv.Shutdown` dipanggil. Kapan `srv.Serve` kembali, dan dengan error apa?

<details><summary>Jawaban</summary>

Segera, dengan `http.ErrServerClosed`, walaupun masih ada request in-flight. Yang menunggu request selesai adalah `Shutdown`, bukan `Serve`. Program harus menunggu `Shutdown` kembali sebelum keluar.

</details>

**3.** Database Linkpendek sedang mati 20 detik. Endpoint mana yang sebaiknya 503, `/healthz` atau `/readyz`? Kenapa?

<details><summary>Jawaban</summary>

`/readyz`. Instance dikeluarkan sementara dari load balancer, tanpa di-restart. Kalau `/healthz` ikut gagal, orchestrator me-restart semua instance bersamaan, padahal restart tidak memperbaiki database, dan saat database kembali semua instance sedang start ulang.

</details>

**4.** Kenapa Linkpendek bisa dibangun dengan `CGO_ENABLED=0` padahal memakai SQLite?

<details><summary>Jawaban</summary>

`modernc.org/sqlite` adalah SQLite yang ditranslasi otomatis dari C ke Go murni, jadi tidak memanggil kode C. Driver populer lain, `mattn/go-sqlite3`, memakai cgo dan butuh `CGO_ENABLED=1` plus compiler C.

</details>

**5.** Shutdown timeout 10 detik, tapi ada request yang butuh 60 detik. Apa yang terjadi kalau setelah `Shutdown` gagal kamu tidak memanggil `Close`?

<details><summary>Jawaban</summary>

`Shutdown` kembali dengan `context deadline exceeded`, tapi koneksi yang aktif **tetap terbuka** dan handler tetap jalan. Kalau program lanjut menutup database, handler itu akan memakai database yang sudah ditutup. Panggil `srv.Close()` untuk memutus koneksinya, dan pastikan handler menghormati `r.Context()`.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Siklus hidup sebuah instance

Sebelum menulis kode, gambar dulu timeline-nya. Semua keputusan di tahap ini turun dari diagram ini:

```
 waktu ─────────────────────────────────────────────────────────────────────────►

 start          listen      ready                SIGTERM       drain      Shutdown     close     exit
   │  load cfg    │  /readyz  │   melayani trafik   │  /readyz   │ (LB lepas │  tunggu    │ flush,   │
   │  open DB     │  = 503    │   /readyz = 200     │  = 503     │  instance)│  in-flight │ DB, log  │
   │  migrate     │ (starting)│                     │ (shutting  │           │            │          │
   │  wiring      │           │                     │   _down)   │           │            │          │
   ▼              ▼           ▼                     ▼            ▼           ▼            ▼          ▼
 ──┼──────────────┼───────────┼─────────────────────┼────────────┼───────────┼────────────┼──────────┼──
                                                    │◄──────── grace period (mis. 30s) ─────────────►│
                                                    │            │◄─ ShutdownTimeout ─►│              │
                                                                                         SIGKILL jika
                                                                                         belum exit
```

Dua aturan yang muncul dari sini:

- **Gagal sebelum listen = gagal cepat.** Config salah, database tidak bisa dibuka, migrasi gagal: keluar dengan exit code ≠ 0 dan pesan jelas. Orchestrator akan menunjukkan `CrashLoopBackOff`, dan itu jauh lebih baik daripada instance yang "jalan" tapi setengah rusak.
- **Total waktu shutdown harus muat di grace period.** `DrainDelay + ShutdownTimeout + waktu menutup resource < terminationGracePeriodSeconds`. Kalau tidak, SIGKILL datang di tengah flush. Itu alasan Soal 6 memperingatkan `ShutdownTimeout > 25s`.

---

## 2. main yang tipis, Run yang bisa diuji

Di tahap 1 kamu sudah merakit dependency secara manual di `main` (tanpa framework DI). Di Modul 6 › http.Server: Timeout, Graceful Shutdown & Limit (§7 "Fungsi Run yang bisa diuji") kamu sudah melihat polanya: `main` hanya mengurus hal yang tidak bisa diuji (sinyal, `os.Exit`), sedangkan logikanya ada di fungsi yang menerima semua dependency sebagai parameter.

Berikut `cmd/linkpendek/main.go` lengkap untuk Linkpendek. Nama package `link`, `store`, dan `httpapi` mengikuti struktur dari tahap 1 dan 2. Fungsi `Run`, `NewHealth`, `Closers`, `AdminHandler`, `BuildVersion`, dan `CheckProduction` adalah yang kamu tulis di latihan tahap ini.

```go
package main

import (
    "context"
    "database/sql"
    "errors"
    "fmt"
    "io"
    "log/slog"
    "net/http"
    "os"
    "os/signal"
    "runtime/debug"
    "syscall"
    "time"

    "golang.org/x/sync/errgroup"
    _ "modernc.org/sqlite"

    "example.com/linkpendek/internal/config"
    "example.com/linkpendek/internal/httpapi"
    "example.com/linkpendek/internal/platform" // Run, Health, Closers, AdminHandler, ...
    "example.com/linkpendek/internal/store"
)

var version = "" // diisi: go build -ldflags "-X main.version=v1.4.0"

func main() {
    ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
    defer stop()

    if err := run(ctx, os.Getenv, os.Stderr); err != nil {
        fmt.Fprintln(os.Stderr, "linkpendek:", err)
        os.Exit(1) // satu-satunya os.Exit, SETELAH semua defer di run selesai
    }
}

func run(ctx context.Context, getenv func(string) string, logOut io.Writer) error {
    bi, ok := debug.ReadBuildInfo()
    info := platform.BuildVersion(version, bi, ok)
    log := slog.New(slog.NewJSONHandler(logOut, nil)).With("version", info.Version)

    cfg, err := config.Load(getenv) // tahap 1
    if err != nil {
        return fmt.Errorf("config: %w", err)
    }
    for _, w := range platform.CheckProduction(cfg) {
        log.Warn("config production", "detail", w)
    }
    log.Info("start", "build", info.String())

    var closers platform.Closers // ditutup oleh Run, LIFO

    db, err := sql.Open("sqlite", cfg.DBPath)
    if err != nil {
        return err
    }
    closers.Add("db", db.Close)
    if err := store.Migrate(ctx, db); err != nil { // tahap 2
        closers.Close()
        return fmt.Errorf("migrate: %w", err)
    }

    st := store.New(db)
    clicks := store.NewClickCounter(db) // tahap 2: batch update klik
    closers.Add("click-flush", func() error {
        // flush terakhir SEBELUM db ditutup (LIFO: didaftarkan setelah db)
        fctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
        defer cancel()
        return clicks.Flush(fctx)
    })

    health := platform.NewHealth(db)
    app := httpapi.New(httpapi.Deps{ // tahap 2 + 3
        Store: st, Clicks: clicks, Logger: log, Secret: cfg.Secret, BaseURL: cfg.BaseURL,
    })

    g, gctx := errgroup.WithContext(ctx)
    g.Go(func() error {
        return platform.Run(gctx, cfg, platform.Deps{
            Handler: app, Health: health, Closers: &closers, Logger: log,
            DrainDelay: 5 * time.Second,
        }, nil)
    })
    g.Go(func() error {
        return runAdmin(gctx, cfg.AdminAddr, platform.AdminHandler(app.MetricsHandler()))
    })
    g.Go(func() error {
        return clicks.Run(gctx, 2*time.Second) // flush periodik, berhenti saat gctx batal
    })
    return g.Wait()
}

func runAdmin(ctx context.Context, addr string, h http.Handler) error {
    srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
    go func() {
        <-ctx.Done()
        srv.Close() // port admin tidak perlu graceful
    }()
    if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
        return err
    }
    return nil
}
```

Beberapa keputusan desain di kode itu:

- **`run` mengembalikan error, bukan memanggil `os.Exit`.** Dengan begitu semua `defer` jalan, dan `run` bisa diuji dengan `getenv` palsu (pola yang sama dengan `LoadConfig(env map)` di tahap 1).
- **`errgroup.WithContext`** (Modul 4 › errgroup & Structured Concurrency): kalau server admin gagal listen (port bentrok), `gctx` batal dan server publik ikut shutdown. Tidak ada goroutine yatim.
- **Satu pemilik untuk setiap resource.** `Closers` dipegang oleh `Run`, yang menutupnya **setelah** server berhenti. Kalau `db.Close()` dipanggil di `defer` milik `run` sementara `Run` masih menunggu request in-flight, handler akan memakai database yang sudah tertutup.
- **Urutan pendaftaran = urutan pembukaan.** `db` dibuka dulu, `click-flush` didaftarkan setelahnya, jadi saat ditutup (LIFO) flush jalan lebih dulu, baru database ditutup.

> **Kritik yang wajar:** file ini sekitar 100 baris dan semuanya "wiring". Itu normal. Framework DI menyembunyikan baris-baris ini, tapi kamu kehilangan kemampuan membaca urutan startup dan shutdown dari atas ke bawah. Kalau `main` mulai melewati 200 baris, pecah per subsistem (`newStore`, `newHTTP`), jangan tambah container DI.

---

## 3. http.Server: timeout di production

Kamu sudah membahas ini detail di Modul 6 › http.Server: Timeout, Graceful Shutdown & Limit. Ringkasnya, untuk Linkpendek:

| Field | Nilai | Alasan |
|---|---|---|
| `ReadHeaderTimeout` | 5s | Proteksi Slowloris: klien yang mengirim header sangat lambat. |
| `ReadTimeout` | 10s | Body request Linkpendek kecil (JSON < 1 MiB, lihat tahap 3 › MaxBytesReader). |
| `WriteTimeout` | 30s | Batas atas durasi satu handler. Redirect Linkpendek butuh milidetik; 30s hanya jaring pengaman. |
| `IdleTimeout` | 120s | Koneksi keep-alive yang menganggur ditutup. |
| `MaxHeaderBytes` | 1 MiB | Batas ukuran header. |

Tanpa field-field ini (`http.ListenAndServe(addr, h)` biasa), semua timeout bernilai nol = **tak terbatas**. Satu skrip yang membuka ribuan koneksi dan mengirim header satu byte per menit cukup untuk menghabiskan file descriptor.

`WriteTimeout` tidak membatalkan handler. Ia hanya membuat penulisan ke koneksi gagal setelah tenggatnya. Kalau handler perlu berhenti, ia harus memeriksa `r.Context()`. Untuk batas per handler dengan response yang jelas, gunakan `http.TimeoutHandler` (Modul 6 § 3).

---

## 4. Shutdown dari dalam

Apa yang sebenarnya dilakukan `srv.Shutdown(ctx)`? Disederhanakan dari `net/http/server.go`:

```go
func (srv *Server) Shutdown(ctx context.Context) error {
    srv.inShutdown.Store(true)
    lnerr := srv.closeListenersLocked()        // 1. berhenti menerima koneksi baru
    for _, f := range srv.onShutdown {          // 2. jalankan RegisterOnShutdown
        go f()
    }
    pollIntervalBase := time.Millisecond
    timer := time.NewTimer(nextPollInterval())
    for {
        if srv.closeIdleConns() {               // 3. tutup koneksi idle; true jika semua sudah idle/tutup
            return lnerr
        }
        select {
        case <-ctx.Done():
            return ctx.Err()                    // 4. waktu habis
        case <-timer.C:
            timer.Reset(nextPollInterval())     // interval 1ms, 2ms, 4ms, ... maks 500ms (+ jitter)
        }
    }
}
```

Dari sini terjelaskan beberapa perilaku yang tadi kamu lihat:

- **Kenapa `Shutdown selesai` di 1.3s, padahal request selesai di 1s?** `Shutdown` tidak diberi tahu saat request selesai. Ia **polling** dengan interval yang berlipat dua sampai 500ms. Request selesai di antara dua polling, dan baru terdeteksi di polling berikutnya.
- **Koneksi di-hijack tidak ditunggu.** WebSocket (Modul 14) memakai `Hijack`, sehingga `Shutdown` tidak tahu koneksi itu ada. Gunakan `srv.RegisterOnShutdown(hub.CloseAll)` untuk memberi tahu hub WebSocket, dan tunggu sendiri.
- **Server tidak bisa dipakai ulang.** Setelah `Shutdown`, `Serve` berikutnya langsung mengembalikan `ErrServerClosed`.

### Jebakan 1: memberi Shutdown context yang sudah batal

Godaan yang sering muncul: "aku sudah punya `ctx` dari `signal.NotifyContext`, pakai saja".

```go
<-ctx.Done()
err := srv.Shutdown(ctx) // ctx SUDAH batal
```

Hasilnya, diuji di Go 1.26:

```
tanpa request: <nil>
dengan request in-flight: context canceled
```

Tanpa request aktif, kebetulan berhasil (karena polling pertama langsung menemukan semua koneksi idle). Begitu ada satu request in-flight, `Shutdown` langsung menyerah. Bug ini lolos di laptop dan muncul di production. **Shutdown selalu butuh context baru dengan timeout sendiri**:

```go
sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
defer cancel()
err := srv.Shutdown(sctx)
```

(`context.WithoutCancel(ctx)` sebagai parent juga benar, kalau kamu ingin mempertahankan value di context.)

### Jebakan 2: ListenAndServe di goroutine utama

```go
go func() {
    <-ctx.Done()
    srv.Shutdown(context.Background())
}()
if err := srv.ListenAndServe(); err != nil {
    fmt.Println("main keluar:", err)
    return
}
```

Dengan satu request 500ms yang sedang berjalan saat `Shutdown` dipanggil, outputnya:

```
main keluar: http: Server closed
```

Klien tidak pernah mendapat response. `ListenAndServe` kembali **seketika** saat `Shutdown` dimulai, `main` selesai, dan proses keluar sementara `Shutdown` masih menunggu di goroutine lain. Kode ini terlihat "graceful" padahal tidak. Yang benar: goroutine utama yang memanggil `Shutdown` dan menunggunya kembali, sedangkan `Serve` yang dijalankan di goroutine.

### Jebakan 3: log.Fatal dan os.Exit melewati defer

```go
func main() {
    defer fmt.Println("db ditutup")
    fmt.Println("gagal start")
    os.Exit(1)
}
```

Output:

```
gagal start
```

`"db ditutup"` tidak pernah dicetak. `log.Fatal` memanggil `os.Exit(1)`, jadi sama saja. Ini alasan pola `main` → `run() error`: hanya ada satu `os.Exit`, di baris paling akhir `main`, setelah `run` selesai dengan semua `defer`-nya.

### Shutdown timeout terlewati

Saat `Shutdown` mengembalikan `context.DeadlineExceeded`, koneksi aktif masih terbuka. Urutan yang benar:

```go
if err := srv.Shutdown(sctx); err != nil {
    srv.Close()                       // putus paksa koneksi yang tersisa
    <-serveErr                        // pastikan goroutine Serve sudah selesai
    return fmt.Errorf("shutdown: %w", err)
}
```

Membungkus dengan `%w` (Modul 3 › Wrapping) membuat pemanggil tetap bisa `errors.Is(err, context.DeadlineExceeded)` untuk membedakan "shutdown lambat" dari error lain, misalnya untuk log level atau metrik. Soal 3 menguji persis ini.

`Close` tidak menghentikan goroutine handler. Ia hanya menutup koneksinya, sehingga `r.Context()` handler dibatalkan dan penulisan berikutnya gagal. Handler yang mengabaikan context (mis. `time.Sleep(time.Minute)`) tetap berjalan sampai selesai. Itu salah satu alasan semua query di tahap 2 memakai `QueryContext`/`ExecContext` dengan `r.Context()`.

---

## 5. Liveness, readiness, dan drain

### Kenapa liveness tidak boleh memeriksa database

```
 DB mati 20 detik
    │
    ├─ /healthz memeriksa DB → gagal 3x → Kubernetes RESTART semua pod
    │     → pod start ulang → migrasi, warm-up, koneksi baru serentak ke DB yang baru pulih
    │     → DB kewalahan lagi → /healthz gagal lagi → restart lagi ...   (cascading failure)
    │
    └─ /readyz memeriksa DB → gagal → pod dikeluarkan dari Service, TIDAK di-restart
          → DB pulih → /readyz 200 → pod kembali menerima trafik dalam hitungan detik
```

Liveness hanya menjawab "apakah proses ini macet sampai harus dibunuh?". Untuk server HTTP Go, kalau handler `/healthz` bisa menjawab, prosesnya tidak macet. Jadi `Live` di Soal 1 selalu `200`.

### Readiness: tiga alasan untuk 503

```go
func (h *Health) Ready(w http.ResponseWriter, r *http.Request) {
    switch {
    case h.shuttingDown.Load():
        writeStatus(w, 503, "shutting_down")   // papan TUTUP, jangan ping DB lagi
        return
    case !h.ready.Load():
        writeStatus(w, 503, "starting")
        return
    }
    if h.db != nil {
        ctx, cancel := context.WithTimeout(r.Context(), time.Second)
        defer cancel()
        if err := h.db.PingContext(ctx); err != nil {
            writeStatus(w, 503, "db_unavailable") // JANGAN tulis err.Error() ke response
            return
        }
    }
    writeStatus(w, 200, "ok")
}
```

Detail yang sering terlewat:

- **Timeout pada ping.** Probe Kubernetes punya `timeoutSeconds` (default 1s). Ping tanpa batas waktu ke database yang hang akan membuat probe menumpuk.
- **Jangan bocorkan error.** Pesan seperti `dial tcp 10.0.0.5:5432: password authentication failed` memberi tahu penyerang topologi jaringan dan jenis database. Endpoint ini biasanya bisa diakses tanpa auth. Log error-nya di sisi server (Modul 12 › OWASP).
- **`atomic.Bool`, bukan bool biasa.** `Ready` dipanggil dari goroutine handler, `StartShutdown` dari goroutine `Run`. Tanpa sinkronisasi, `go test -race` akan berteriak (Modul 4 › sync & atomic).
- **StartShutdown satu arah.** Setelah dimulai, shutdown tidak boleh "dibatalkan" oleh `SetReady(true)` yang terlambat dari goroutine lain.

### Drain delay: kenapa menunggu sebelum Shutdown

Di Kubernetes, saat pod dihentikan, dua hal terjadi **bersamaan**, bukan berurutan: kubelet mengirim SIGTERM ke container, dan control plane menghapus pod dari daftar endpoint Service. Penghapusan endpoint butuh waktu untuk merambat ke semua node dan load balancer (biasanya 1 sampai beberapa detik).

```
 t=0   SIGTERM diterima         │ endpoint masih terdaftar di beberapa load balancer
       StartShutdown()          │ → trafik baru MASIH datang
 t=0+  langsung Shutdown()?     │ → listener ditutup → trafik baru: "connection refused" → 502
 ─────────────────────────────────────────────────────────────────────────────
 t=0   StartShutdown()          │ /readyz 503
 t=0..5s tetap melayani         │ load balancer selesai melepas pod
 t=5s  Shutdown()               │ tidak ada trafik baru, hanya menunggu in-flight
```

Itulah `Deps.DrainDelay`. Selama jeda ini server **tetap menerima dan melayani** request baru, tapi melaporkan dirinya tidak ready. Test Soal 2 memeriksa keduanya. Alternatifnya adalah hook `preStop: sleep 5` di manifest Kubernetes. Hasilnya sama, tapi aplikasi tidak perlu tahu.

Di lingkungan tanpa load balancer (satu container `docker run`), `DrainDelay` = 0.

---

## 6. Menutup resource: urutan dan error

### LIFO

Resource dibuka dengan urutan dependensi: database dulu, lalu store yang memakai database, lalu click counter yang memakai store. Menutupnya harus **terbalik**, persis seperti `defer`:

```
buka:   db ──► store ──► click counter ──► server
tutup:  server ──► click counter (flush) ──► db
```

Kalau database ditutup sebelum click counter di-flush, klik yang terkumpul di memori sejak flush terakhir (tahap 2 › penghitung klik batch) hilang. Bug ini tidak membuat error 500, hanya angka statistik yang pelan-pelan tidak cocok. Bug jenis ini paling lama ditemukan.

`Closers` di Soal 4 adalah `defer` yang bisa dioper ke fungsi lain: `run` membuka resource dan mendaftarkannya, `Run` yang menutupnya setelah server benar-benar berhenti.

### Jangan berhenti di error pertama

Kalau flush gagal, database tetap harus ditutup. `errors.Join` (Modul 3 › Wrapping, errors.Is/As & errors.Join) mengumpulkan semua error tanpa kehilangan satu pun:

```go
err := errors.Join(
    fmt.Errorf("tracer: %w", errors.New("flush timeout")),
    fmt.Errorf("db: %w", errors.New("database is locked")),
)
fmt.Println(err)
fmt.Println(errors.Join(nil, nil) == nil)
```

Output:

```
tracer: flush timeout
db: database is locked
true
```

`errors.Join` tanpa error non-nil mengembalikan `nil`, jadi kamu tidak perlu `if len(errs) == 0`. Setiap error dibungkus dengan `%w`, sehingga `errors.Is(err, sql.ErrConnDone)` tetap bekerja.

### Idempoten

`Close` kedua kali harus no-op. Dalam praktik, jalur error di `run` (migrasi gagal) dan jalur normal (`Run` selesai) bisa sama-sama memanggil `closers.Close()`. Menutup `*sql.DB` dua kali memang aman, tapi menutup channel dua kali panic, dan flush dua kali bisa menghitung klik dobel.

---

## 7. Port admin: pprof dan metrics

Di Modul 10 › pprof (§7 "`net/http/pprof` di production: aman atau bencana") kamu sudah membaca bahwa pprof sangat berguna di production, asal **tidak terbuka ke publik**. `/debug/pprof/profile?seconds=30` membuat CPU bekerja ekstra selama 30 detik, `/debug/pprof/heap` bisa membocorkan isi memori (termasuk potongan token), dan `/debug/pprof/cmdline` menampilkan argumen proses.

### Jebakan import kosong

```go
import _ "net/http/pprof"
```

Import ini menjalankan `init()` yang mendaftarkan handler pprof ke **`http.DefaultServeMux`**. Kalau server publikmu memakai `http.ListenAndServe(":8080", nil)` (handler nil = DefaultServeMux), atau ada library yang mendaftarkan sesuatu ke DefaultServeMux lalu kamu memakainya, pprof ikut terbuka di port publik.

Solusinya ada dua lapis:

1. **Port publik selalu memakai mux sendiri** (`http.NewServeMux()`), tidak pernah DefaultServeMux. Test Soal 2 memeriksa `/debug/pprof/` di port publik bukan 200.
2. **Daftarkan pprof secara eksplisit di mux admin**:

```go
func AdminHandler(metrics http.Handler) http.Handler {
    mux := http.NewServeMux()
    mux.HandleFunc("/debug/pprof/", pprof.Index) // Index juga melayani /debug/pprof/heap, /goroutine, ...
    mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
    mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
    mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
    mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
    if metrics != nil {
        mux.Handle("GET /metrics", metrics) // RED metrics dari tahap 3
    }
    return mux
}
```

Lalu dengarkan hanya di loopback (`127.0.0.1:6060`). Operator mengaksesnya dengan `kubectl port-forward pod/linkpendek-xyz 6060` atau SSH tunnel. Prometheus yang berjalan sebagai sidecar di pod yang sama juga bisa mengakses loopback. Kalau Prometheus berjalan di luar pod, `/metrics` perlu di port terpisah yang dibatasi NetworkPolicy, tapi pprof tetap di loopback.

`/metrics` di port admin juga punya alasan sendiri: endpoint metrics yang dipanggil Prometheus tiap 15 detik tidak boleh ikut terhitung di metrik RED endpoint publik dan tidak boleh kena rate limit per IP dari tahap 3.

---

## 8. Version info lebih dalam

### -ldflags -X

```
go build -ldflags "-X main.version=v1.4.0" ./cmd/linkpendek
```

Aturan `-X`:

- Hanya untuk variabel **string** (bukan konstanta, bukan `int`). Variabel boleh kosong atau diinisialisasi dengan literal string.
- Nama harus **import path lengkap**: `main.version` untuk package main, tapi `example.com/linkpendek/internal/buildinfo.Version` untuk package lain.
- Kalau namanya salah ketik, linker **diam saja**. `go build -ldflags "-X main.versi=v1.4.0"` (kurang huruf `n`) sukses tanpa peringatan, dan programnya mencetak `version: ` kosong. Karena itu `BuildVersion` punya fallback.

### debug.ReadBuildInfo dan VCS stamping

Sejak Go 1.18, `go build` di dalam repo git menanam `vcs.revision`, `vcs.time`, dan `vcs.modified`. Sejak Go 1.24, `Main.Version` juga diisi dari VCS: tag (`v1.4.0`) bila commit itu di-tag, atau pseudo-version, ditambah `+dirty` bila ada perubahan belum di-commit. Semua output di bawah dijalankan sungguhan dengan Go 1.26:

```
# build bersih dengan ldflags
version var: v1.4.0
Main.Version: v0.0.0-20261209120954-f570872188ca
vcs.modified=false

# build setelah mengubah file tanpa commit (tanpa ldflags)
version var:
Main.Version: v0.0.0-20261209120954-f570872188ca+dirty
vcs.modified=true

# go run .
Main.Version: (devel)       (tanpa setting vcs.*)
```

Info yang sama bisa dibaca dari luar, tanpa menjalankan binary. Ini berguna untuk mengaudit binary yang sudah ter-deploy:

```
$ go version -m app
app: go1.26.0
	path	example.com/linkpendek
	mod	example.com/linkpendek	v0.0.0-20261209120954-f570872188ca
	build	-buildmode=exe
	build	-compiler=gc
	build	-ldflags="-s -w -X main.version=v1.4.0"
	build	CGO_ENABLED=0
	build	GOARCH=arm64
	build	GOOS=darwin
	build	GOARM64=v8.0
	build	vcs=git
	build	vcs.revision=f570872188ca66a1403a150aca471645b5568c5e
	build	vcs.time=2026-12-09T12:09:54Z
	build	vcs.modified=false
```

**Jebakan di Docker:** `.dockerignore` biasanya mengecualikan `.git` (supaya context build kecil dan cache tidak rusak setiap commit). Akibatnya build di dalam Docker **tidak punya info VCS**. Karena itu `Dockerfile.contoh` mengoper versi lewat `--build-arg VERSION=...` ke `-X`. Kedua sumber saling melengkapi: ldflags untuk build resmi, `ReadBuildInfo` untuk build lokal dan sebagai fallback.

### Di mana menampilkan versi

- **Log startup:** `log.Info("start", "build", info.String())`. Saat membaca log insiden, kamu tahu persis commit-nya.
- **Atribut logger:** `slog.New(h).With("version", info.Version)`, supaya setiap baris log membawa versi. Berguna saat rolling deploy, ketika dua versi hidup bersamaan.
- **Metrik `build_info`:** gauge bernilai 1 dengan label `version` dan `commit` (Modul 11 › Metrics). Dashboard bisa menandai kapan deploy terjadi.

---

## 9. Docker: dari 1 GB ke belasan MB

Buka `Dockerfile.contoh` di folder ini sambil membaca bagian ini.

### Multi-stage

```
┌──────────────────────── tahap build ────────────────────────┐
│ FROM golang:1.26          (~800 MB: compiler, git, gcc)     │
│ COPY go.mod go.sum → go mod download   (layer ter-cache)    │
│ COPY . → CGO_ENABLED=0 go build -trimpath -ldflags ...      │
│                 │                                           │
└─────────────────┼───────────────────────────────────────────┘
                  │ COPY --from=build /out/linkpendek
┌─────────────────▼──────── tahap runtime ────────────────────┐
│ FROM gcr.io/distroless/static-debian12:nonroot  (~2 MB)     │
│ /linkpendek  + CA certs + tzdata + /etc/passwd (nonroot)    │
└─────────────────────────────────────────────────────────────┘
        image akhir ≈ 2 MB + ukuran binary
```

Urutan `COPY go.mod go.sum` lalu `go mod download` **sebelum** `COPY . .` penting: layer dependency hanya dibangun ulang saat `go.mod` berubah, bukan setiap kali satu file `.go` berubah. `--mount=type=cache` membuat cache modul dan build tetap tersimpan antar build.

### Kenapa CGO_ENABLED=0

Dengan cgo aktif (default saat build di Linux yang punya gcc), binary di-link dinamis ke `libc.so.6`. Binary itu tidak bisa jalan di `scratch` atau `distroless/static` yang tidak punya libc, dan kamu akan melihat error membingungkan seperti `exec /linkpendek: no such file or directory` padahal file-nya ada (yang tidak ada adalah dynamic loader-nya).

Linkpendek aman memakai `CGO_ENABLED=0` karena:

- `modernc.org/sqlite` adalah Go murni. (Kalau kamu memakai `mattn/go-sqlite3`, kamu butuh cgo dan image `distroless/base` yang berisi glibc.)
- DNS resolver Go murni dipakai otomatis saat cgo mati.
- `os/user` dan semacamnya punya fallback Go murni.

### distroless/static vs scratch

| | `scratch` | `distroless/static:nonroot` |
|---|---|---|
| Ukuran | 0 byte | ~2 MB |
| CA certificates (untuk HTTPS keluar) | Harus disalin sendiri | Ada |
| tzdata (`time.LoadLocation("Asia/Jakarta")`) | Harus disalin sendiri, atau `import _ "time/tzdata"` | Ada |
| User nonroot | Harus `USER 65532` numerik | `USER nonroot` |
| Shell untuk debug | Tidak ada | Tidak ada (varian `:debug` punya busybox) |

Untuk kebanyakan layanan, `distroless/static:nonroot` adalah pilihan default. 2 MB tambahan jauh lebih murah daripada debugging `x509: certificate signed by unknown authority` jam 3 pagi.

### PID 1 dan sinyal

```dockerfile
ENTRYPOINT ["/linkpendek"]     # exec form: /linkpendek adalah PID 1, menerima SIGTERM langsung
ENTRYPOINT /linkpendek         # shell form: /bin/sh -c "/linkpendek", sh = PID 1, TIDAK meneruskan SIGTERM
```

Dengan shell form, `docker stop` mengirim SIGTERM ke `sh`, `sh` mengabaikannya, dan setelah 10 detik semuanya di-SIGKILL. Graceful shutdown yang kamu tulis tidak pernah jalan. (Di distroless, shell form bahkan tidak bisa jalan karena tidak ada `/bin/sh`.)

### HEALTHCHECK tanpa curl

Distroless tidak punya `curl` atau `wget`, jadi `HEALTHCHECK CMD curl ...` tidak bisa dipakai. Pilihannya:

- Di Kubernetes, pakai `livenessProbe`/`readinessProbe` `httpGet`. Kubelet yang melakukan request, bukan container.
- Di Docker Compose/Swarm, tambahkan subcommand kecil ke binary yang sama: `linkpendek healthcheck` melakukan `http.Get("http://127.0.0.1:8080/healthz")` dan keluar dengan 0/1.

### SQLite di container: batasan yang jujur

SQLite adalah file. Di container, file itu harus berada di **volume persisten** (`/data`), kalau tidak database hilang setiap kali container dibuat ulang. Karena itu `CheckProduction` memperingatkan `LINKPENDEK_DB_PATH` relatif. Konsekuensi lain: **hanya satu instance** yang boleh menulis ke file itu. Linkpendek dengan SQLite di-deploy sebagai satu replica (Kubernetes: `replicas: 1`, strategi `Recreate`). Itu bukan cacat desain. Satu instance Go dengan SQLite sanggup melayani ribuan redirect per detik. Saat butuh lebih dari satu instance, ganti storage ke PostgreSQL. Karena repository dari tahap 2 berada di balik interface kecil, yang berubah hanya paket `store` (Modul 8 › Testing dengan Database Asli).

---

## 10. Konfigurasi production

Di tahap 1, `LoadConfig` sudah memvalidasi config secara **sintaksis**: URL bisa di-parse, secret cukup panjang, angka dalam rentang. `CheckProduction` (Soal 6) adalah lapisan kedua: config yang valid tapi **tidak cocok untuk production**.

| Kondisi | Kenapa berbahaya |
|---|---|
| `BASE_URL` `http://` | Short URL yang dibagikan mengarah ke HTTP; cookie session (tahap 3) tanpa `Secure` bisa disadap. |
| `SECRET` pendek atau `changeme` | Token HMAC (tahap 3) bisa dipalsukan. Secret placeholder sering ikut ter-commit dari `.env.example`. |
| `ADMIN_ADDR` bukan loopback | pprof dan metrics terbuka ke jaringan. |
| Port admin = port publik | Server kedua gagal listen, atau lebih buruk, admin handler ikut tersaji di port publik lewat konfigurasi proxy. |
| `SHUTDOWN_TIMEOUT` > 25s | Melebihi grace period default Kubernetes 30s: SIGKILL di tengah flush. |
| `DB_PATH` relatif | File database berada di working directory container yang tidak persisten. |

### Peringatan atau fatal?

`main` di §2 hanya mencatat peringatan. Pilihan yang lebih ketat: fatal kalau `LINKPENDEK_ENV=production` dan ada peringatan. Keduanya sah. Yang penting **keputusannya eksplisit dan ter-log saat startup**, bukan ditemukan saat audit keamanan.

### Secret

Rujuk Modul 12 › Secret, TLS & Konfigurasi Aman: secret datang dari secret manager (Kubernetes Secret, Vault, AWS Secrets Manager) sebagai env var atau file. Jangan tulis secret di Dockerfile (`ENV LINKPENDEK_SECRET=...` tertanam permanen di layer image dan terlihat lewat `docker history`) dan jangan log config apa adanya. Di tahap 1 kamu sudah membuat config yang secret-nya disensor saat dicetak.

### Runtime Go di container

- **GOMAXPROCS:** sejak Go 1.25, runtime membaca batas CPU cgroup di Linux dan menyesuaikan `GOMAXPROCS` otomatis. Di versi sebelumnya, container dengan limit 2 CPU di node 64 core menjalankan 64 P dan mengalami throttling berat.
- **GOMEMLIMIT:** set sekitar 80–90% dari memory limit container, supaya GC bekerja lebih keras sebelum OOM-killer turun tangan (Modul 10 › Garbage Collector, GOGC & GOMEMLIMIT).

---

## 11. CI: menangkap masalah sebelum deploy

Buka `ci.yml.contoh`. Isinya sengaja sedikit:

```yaml
- run: test -z "$(gofmt -l .)"
- run: go vet ./...
- run: go test -race -count=1 -timeout 5m ./...
- run: go run golang.org/x/vuln/cmd/govulncheck@latest ./...
- run: CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${GITHUB_REF_NAME}" ./cmd/linkpendek
```

Catatan untuk setiap langkah:

- **`-race` di CI, selalu.** Data race di `Health`, `Closers`, rate limiter (tahap 3), dan click counter (tahap 2) hanya muncul di bawah beban konkuren. Race detector menemukannya di test. Di Linux, `-race` butuh cgo (compiler C), jadi job test berjalan dengan cgo aktif, sedangkan binary production tetap `CGO_ENABLED=0`. Itu bukan kontradiksi: race detector adalah alat test, bukan bagian dari binary yang dikirim.
- **`-count=1`** mematikan cache hasil test, supaya test integrasi dengan SQLite di `t.TempDir()` (tahap 2) benar-benar jalan.
- **`-timeout`** mencegah test yang hang (mis. `Run` yang tidak pernah kembali) menghabiskan menit CI. Test di latihan ini memakai `time.After` di setiap penantian untuk alasan yang sama.
- **govulncheck** berbeda dari scanner dependency biasa: ia menganalisis call graph dan hanya melapor bila kodemu **benar-benar memanggil** fungsi yang rentan. Laporannya jauh lebih sedikit noise. Jalankan juga terjadwal (mis. mingguan), karena kerentanan baru muncul walaupun kodemu tidak berubah.
- **`go version -m`** setelah build mencetak metadata build di log CI. Saat audit, kamu bisa mencocokkan binary dengan log CI-nya.

### Kenapa test Run memakai waktu nyata, bukan synctest

Di Modul 9 › Menguji Kode Concurrent & Waktu (testing/synctest) kamu memakai bubble synctest untuk menguji kode berbasis waktu tanpa benar-benar menunggu. Test `Run` di latihan ini **tidak** memakai synctest, karena `Run` membuka listener TCP sungguhan, dan I/O jaringan nyata berada di luar kendali bubble (goroutine yang menunggu socket tidak dianggap "durably blocked"). Gantinya, test memakai durasi kecil (200ms timeout, 700ms drain) dan batas tunggu yang longgar, sehingga tetap deterministik dan selesai dalam beberapa detik. `Health` dan `Closers` tidak menyentuh jaringan, jadi bisa diuji tanpa server sama sekali.

---

## 12. Checklist go-live Linkpendek

**Build & rilis**

1. `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=<tag>"`.
2. Image multi-stage, `distroless/static:nonroot`, `ENTRYPOINT` exec form, tanpa secret di layer.
3. `go version -m` tercatat di log CI. Versi muncul di log startup.

**CI**

4. `gofmt`, `go vet`, `go test -race -count=1 -timeout`, `govulncheck` wajib hijau sebelum merge.
5. govulncheck juga dijalankan terjadwal.

**Startup**

6. Config divalidasi (tahap 1) dan dicek untuk production (Soal 6). Gagal → exit ≠ 0 dengan pesan jelas.
7. Migrasi database (tahap 2) sebelum listen.
8. `/readyz` baru 200 setelah listen dan semua dependency siap.

**Runtime**

9. Semua timeout `http.Server` diisi. Body dibatasi `MaxBytesReader` (tahap 3).
10. Port publik memakai mux sendiri. pprof dan metrics hanya di port admin loopback.
11. Log JSON terstruktur dengan request ID dan versi (tahap 3, Modul 11).
12. `GOMEMLIMIT` di-set sesuai memory limit container.

**Shutdown**

13. SIGTERM → readiness 503 → drain → `Shutdown` dengan context baru → `Close` bila timeout.
14. Resource ditutup LIFO setelah server berhenti: flush click counter, lalu database.
15. `DrainDelay + ShutdownTimeout + close` < grace period.

**Data**

16. Database SQLite di volume persisten, satu replica, dan backup terjadwal (mis. `VACUUM INTO` ke file lain, lalu salin ke object storage).

---

## Ringkasan

- Orchestrator menghentikan aplikasi dengan SIGTERM, menunggu grace period, lalu SIGKILL. `signal.NotifyContext` mengubah sinyal menjadi context yang batal, dan `context.Cause` memberi tahu sinyalnya.
- `Shutdown` menutup listener, lalu polling sampai semua koneksi idle. `Serve` kembali seketika dengan `ErrServerClosed`, jadi yang harus ditunggu adalah `Shutdown`. Beri `Shutdown` context **baru** dengan timeout. Kalau timeout, `Close`, lalu kembalikan error yang membungkus `DeadlineExceeded`.
- `/healthz` (liveness) hampir selalu 200. `/readyz` (readiness) 503 saat starting, DB tidak bisa di-ping, atau shutdown dimulai. Drain delay memberi waktu load balancer melepas instance sebelum listener ditutup.
- Resource ditutup LIFO setelah server berhenti, semua dipanggil walau ada yang gagal, error digabung dengan `errors.Join`.
- `main` tipis, `run() error` berisi wiring, hanya satu `os.Exit`. Port publik memakai mux sendiri; pprof dan metrics di port admin loopback.
- Versi dari `-ldflags -X` dengan fallback `debug.ReadBuildInfo` (vcs.revision, vcs.modified). `.dockerignore` yang membuang `.git` menghilangkan info VCS.
- Docker multi-stage, `CGO_ENABLED=0` (aman karena modernc SQLite Go murni), `distroless/static:nonroot`, `ENTRYPOINT` exec form. SQLite = volume persisten + satu replica.
- CI: vet, `-race` (butuh cgo di Linux), `-count=1`, `-timeout`, govulncheck.

Lanjut ke tab **Latihan** untuk merakit semuanya.

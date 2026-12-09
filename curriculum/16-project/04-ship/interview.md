# Interview: Graceful Shutdown, Docker & Deploy

Pertanyaan di topik ini membedakan orang yang pernah menulis server dari orang yang pernah **mengoperasikan** server. Interviewer jarang menanyakan sintaks `signal.NotifyContext`. Yang mereka cari: apakah kamu tahu apa yang terjadi pada request, data, dan load balancer di detik-detik saat sebuah instance mati. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Jelaskan apa yang terjadi dari `kubectl rollout restart` sampai pod lama benar-benar mati.

<details><summary>Lihat jawaban</summary>

1. Pod baru dibuat. Ia baru menerima trafik setelah readiness probe-nya 200.
2. Pod lama ditandai terminating. **Bersamaan**: kubelet mengirim SIGTERM ke container (setelah `preStop` hook bila ada), dan control plane menghapus pod dari endpoint Service. Penghapusan endpoint merambat ke kube-proxy/load balancer dalam beberapa detik.
3. Aplikasi menangkap SIGTERM: readiness jadi 503, tunggu drain, `Shutdown` (tunggu in-flight), tutup resource, keluar dengan kode 0.
4. Kalau belum keluar setelah `terminationGracePeriodSeconds` (default 30s), kubelet mengirim SIGKILL.

Poin plus: menyebut bahwa langkah 2 berjalan paralel, sehingga tanpa drain delay atau `preStop: sleep`, sebagian request masih datang setelah listener ditutup dan berakhir 502.

</details>

### Apa beda `srv.Shutdown(ctx)` dan `srv.Close()`?

<details><summary>Lihat jawaban</summary>

`Shutdown` menutup listener, menutup koneksi idle, lalu polling sampai semua koneksi aktif menjadi idle, atau sampai `ctx` habis (kembali dengan `ctx.Err()`). Request in-flight dibiarkan selesai.

`Close` menutup listener **dan semua koneksi** seketika. Request in-flight terputus.

Pola production: `Shutdown` dengan timeout, lalu `Close` sebagai fallback bila timeout terlewati. Keduanya tidak menangani koneksi hijacked (WebSocket). Untuk itu ada `RegisterOnShutdown`.

</details>

### Kenapa `Shutdown` tidak boleh diberi context dari `signal.NotifyContext`?

<details><summary>Lihat jawaban</summary>

Context itu **sudah batal** saat sinyal datang. `Shutdown` dengan context batal langsung mengembalikan `context canceled` bila masih ada request aktif, tanpa menunggu sama sekali. Ironisnya, kalau tidak ada request aktif ia "berhasil", sehingga bug ini lolos di test manual. Shutdown butuh context baru: `context.WithTimeout(context.Background(), timeout)` atau `context.WithTimeout(context.WithoutCancel(ctx), timeout)`.

</details>

### Liveness vs readiness: apa yang kamu periksa di masing-masing?

<details><summary>Lihat jawaban</summary>

- **Liveness** (`/healthz`): hanya "apakah proses ini macet?". Untuk server HTTP Go, kalau handler bisa menjawab, proses hidup. Jangan periksa dependency eksternal: DB mati → semua pod di-restart → cascading failure.
- **Readiness** (`/readyz`): "boleh dikirimi trafik?". 503 saat startup belum selesai, saat dependency penting (DB) tidak terjangkau, dan saat shutdown dimulai. Gagal = dikeluarkan dari load balancer, tidak di-restart.

Kadang ditambah **startup probe** untuk aplikasi yang start-nya lama (migrasi besar), supaya liveness tidak membunuhnya sebelum selesai start.

</details>

### Bagaimana kamu menentukan nilai shutdown timeout?

<details><summary>Lihat jawaban</summary>

Mulai dari anggaran grace period: `drain + shutdown timeout + waktu menutup resource < terminationGracePeriodSeconds`. Dengan default 30s: drain 5s, shutdown 20s, sisa 5s untuk flush dan close. Shutdown timeout juga harus lebih besar dari durasi request normal terpanjang (p99.9), kalau tidak request sah ikut terpotong di setiap deploy. Untuk endpoint yang memang lama (upload besar, streaming), naikkan grace period di manifest, jangan hanya timeout di aplikasi.

</details>

### Kenapa urutan menutup resource penting? Beri contoh nyata.

<details><summary>Lihat jawaban</summary>

Resource yang dibuka belakangan biasanya bergantung pada yang dibuka lebih dulu, jadi tutup LIFO. Contoh Linkpendek: click counter menyimpan klik di memori dan flush periodik ke database. Urutan yang benar: server berhenti (tidak ada klik baru) → flush click counter → tutup DB. Kalau DB ditutup duluan, flush terakhir gagal dan klik hilang diam-diam. Tidak ada error 500, hanya statistik yang meleset. Selain urutan, semua closer harus tetap dipanggil walau ada yang gagal, dengan error digabung (`errors.Join`).

</details>

### Kenapa pola `main` → `run() error` lebih baik daripada logika langsung di `main`?

<details><summary>Lihat jawaban</summary>

- `os.Exit`/`log.Fatal` melewati `defer`. Dengan `run() error`, hanya ada satu `os.Exit` di akhir `main`, setelah semua `defer` di `run` jalan.
- `run` bisa diuji: dependency seperti `getenv`, `stdout`, dan `ctx` dioper sebagai parameter. Test bisa menjalankan aplikasi utuh dan membatalkan `ctx` untuk menguji shutdown.
- Alur startup dan shutdown terbaca dari atas ke bawah di satu fungsi, tanpa framework DI.

</details>

### Kenapa image Go bisa memakai `scratch` atau `distroless/static`, dan kapan tidak bisa?

<details><summary>Lihat jawaban</summary>

Dengan `CGO_ENABLED=0`, binary Go statis: tidak butuh libc atau dynamic loader. Resolver DNS dan `os/user` punya implementasi Go murni.

Tidak bisa bila ada dependency cgo, misalnya `mattn/go-sqlite3`, beberapa driver Oracle, atau library image processing berbasis C. Binary-nya ter-link dinamis ke glibc, dan di `scratch` gagal dengan `no such file or directory` yang membingungkan. Pakai `distroless/base` atau ganti ke driver Go murni (`modernc.org/sqlite`).

Antara keduanya, `distroless/static` lebih praktis karena sudah berisi CA certificates, tzdata, dan user nonroot.

</details>

### Bagaimana cara menanamkan versi ke binary Go, dan apa jebakannya?

<details><summary>Lihat jawaban</summary>

`go build -ldflags "-X main.version=v1.4.0"` mengisi variabel string saat link. Jebakan: hanya untuk variabel string (bukan const), nama harus import path lengkap untuk package non-main, dan salah ketik **diam-diam diabaikan**.

Pelengkapnya `debug.ReadBuildInfo()`: `vcs.revision`, `vcs.modified`, versi Go, dan sejak Go 1.24 `Main.Version` dari tag/pseudo-version. Jebakannya di Docker: `.dockerignore` yang membuang `.git` menghilangkan info VCS, jadi versi harus dioper lewat build arg.

</details>

### Kenapa `import _ "net/http/pprof"` bisa jadi celah keamanan?

<details><summary>Lihat jawaban</summary>

`init()`-nya mendaftarkan handler pprof ke `http.DefaultServeMux`. Server yang memakai handler `nil` (= DefaultServeMux) otomatis mengekspos `/debug/pprof/` ke publik: CPU profile 30 detik bisa dipakai untuk DoS, heap dump bisa membocorkan data, cmdline membocorkan argumen. Solusi: port publik selalu memakai mux sendiri, pprof didaftarkan eksplisit di mux admin yang hanya mendengar di loopback.

</details>

### Untuk apa `go test -race` di CI kalau binary production dibangun dengan `CGO_ENABLED=0`?

<details><summary>Lihat jawaban</summary>

Race detector adalah alat **verifikasi**, bukan bagian binary yang dikirim. Di Linux ia butuh cgo, jadi job test berjalan dengan cgo (runner sudah punya gcc), sedangkan job build memakai `CGO_ENABLED=0`. Race di kode shutdown (flag readiness, closers, counter) hampir tidak pernah muncul di test manual, tapi muncul di `-race` karena test menjalankan handler dan shutdown di goroutine berbeda.

</details>

### Apa bedanya govulncheck dengan scanner dependency biasa?

<details><summary>Lihat jawaban</summary>

Scanner biasa mencocokkan versi modul di `go.sum` dengan database CVE, sehingga sering melapor kerentanan di fungsi yang tidak pernah kamu panggil. govulncheck menganalisis call graph dan melapor hanya bila ada jalur pemanggilan dari kodemu ke simbol yang rentan, sehingga noise jauh lebih sedikit. Ia juga memeriksa standard library sesuai versi Go yang dipakai, jadi upgrade Go patch sering menjadi perbaikannya. Jalankan di CI per PR dan terjadwal.

</details>

---

## Tebak Output

### Soal 1

```go
srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    time.Sleep(time.Second)
})}
go srv.Serve(ln)

ctx, cancel := context.WithCancel(context.Background())
cancel()

fmt.Println("tanpa request:", srv.Shutdown(ctx))
// srv2: server kedua yang sama, tapi sebuah GET sedang berjalan (in-flight)
fmt.Println("dengan request in-flight:", srv2.Shutdown(ctx))
```

<details><summary>Lihat jawaban</summary>

```
tanpa request: <nil>
dengan request in-flight: context canceled
```

`Shutdown` memeriksa koneksi idle **sebelum** memeriksa `ctx`. Tanpa koneksi aktif, ia langsung sukses. Dengan request in-flight, ia masuk `select` dan mendapati `ctx` sudah batal. Itu sebabnya bug "memakai ctx sinyal untuk Shutdown" lolos di laptop.

</details>

### Soal 2

Sebuah request yang butuh 500ms sedang berjalan ketika `Shutdown` dipanggil dari goroutine lain:

```go
go func() {
    // ... 200ms kemudian, saat GET sedang diproses:
    srv.Shutdown(context.Background())
}()
if err := srv.ListenAndServe(); err != nil {
    fmt.Println("main keluar:", err)
    return
}
```

Apakah klien mendapat response?

<details><summary>Lihat jawaban</summary>

```
main keluar: http: Server closed
```

Tidak. `ListenAndServe` kembali seketika dengan `ErrServerClosed` saat `Shutdown` **dimulai**. `main` selesai dan proses keluar, sementara `Shutdown` masih menunggu request di goroutine lain. Request terputus. Yang harus ditunggu adalah `Shutdown`, bukan `Serve`.

</details>

### Soal 3

```go
func main() {
    defer fmt.Println("db ditutup")
    fmt.Println("gagal start")
    os.Exit(1)
}
```

<details><summary>Lihat jawaban</summary>

```
gagal start
```

`os.Exit` menghentikan proses tanpa menjalankan `defer`. `log.Fatal` juga begitu. Ini alasan pola `main` → `run() error`.

</details>

### Soal 4

```go
var version = ""

func main() { fmt.Println("version:", version) }
```

```
go build -ldflags "-X main.versi=v1.4.0" -o app . && ./app
```

<details><summary>Lihat jawaban</summary>

```
version: 
```

Kosong, dan build **sukses tanpa peringatan**. Nama variabelnya `version`, tapi flag menyebut `versi`. Linker mengabaikan simbol yang tidak ada. Karena itu versi sebaiknya punya fallback (`debug.ReadBuildInfo`) dan diverifikasi di CI (mis. `./app -version`).

</details>

### Soal 5

```go
err := errors.Join(
    fmt.Errorf("tracer: %w", errors.New("flush timeout")),
    fmt.Errorf("db: %w", errors.New("database is locked")),
)
fmt.Println(err)
fmt.Println(errors.Join(nil, nil) == nil)
```

<details><summary>Lihat jawaban</summary>

```
tracer: flush timeout
db: database is locked
true
```

`errors.Join` memisahkan error dengan newline dan membuang argumen `nil`. Bila semua `nil`, hasilnya `nil`, jadi closer yang semuanya sukses tidak perlu kasus khusus.

</details>

### Soal 6

```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer stop()
syscall.Kill(os.Getpid(), syscall.SIGTERM)
<-ctx.Done()
fmt.Println("err:", ctx.Err())
fmt.Println("cause:", context.Cause(ctx))
```

<details><summary>Lihat jawaban</summary>

Di Go 1.26:

```
err: context canceled
cause: terminated signal received
```

`ctx.Err()` tetap `context.Canceled` (kompatibel dengan kode lama), sedangkan `context.Cause` menyebut sinyalnya. Berguna untuk log "shutdown karena SIGTERM" vs "karena Ctrl+C".

</details>

---

## Live Coding

### Tulis fungsi `Run(ctx, addr, handler, timeout)` yang graceful dan bisa diuji.

<details><summary>Lihat jawaban</summary>

```go
func Run(ctx context.Context, addr string, h http.Handler, timeout time.Duration,
    onListen func(string)) error {
    ln, err := net.Listen("tcp", addr)
    if err != nil {
        return err
    }
    srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
    serveErr := make(chan error, 1)
    go func() { serveErr <- srv.Serve(ln) }()
    if onListen != nil {
        onListen(ln.Addr().String())
    }

    select {
    case err := <-serveErr:
        return err // Serve gagal sebelum diminta berhenti
    case <-ctx.Done():
    }

    sctx, cancel := context.WithTimeout(context.Background(), timeout)
    defer cancel()
    if err := srv.Shutdown(sctx); err != nil {
        srv.Close()
        <-serveErr
        return fmt.Errorf("shutdown: %w", err)
    }
    <-serveErr
    return nil
}
```

Yang perlu kamu sebutkan sambil menulis:

- `net.Listen` terpisah supaya test bisa memakai port `0` dan mendapat alamat asli lewat `onListen`.
- Channel `serveErr` ber-buffer 1, supaya goroutine `Serve` tidak bocor bila tidak ada yang membaca.
- Context baru untuk `Shutdown`, dan `Close` bila timeout.
- Test: jalankan `Run` di goroutine, kirim request lambat, `cancel()`, pastikan request mendapat 200 dan `Run` kembali `nil`. Semua penantian memakai `time.After`.

</details>

### Tulis handler readiness yang aman dipakai dari banyak goroutine dan berubah saat shutdown.

<details><summary>Lihat jawaban</summary>

```go
type Health struct {
    db           interface{ PingContext(context.Context) error }
    ready        atomic.Bool
    shuttingDown atomic.Bool
}

func (h *Health) Ready(w http.ResponseWriter, r *http.Request) {
    status, code := "ok", http.StatusOK
    switch {
    case h.shuttingDown.Load():
        status, code = "shutting_down", http.StatusServiceUnavailable
    case !h.ready.Load():
        status, code = "starting", http.StatusServiceUnavailable
    default:
        ctx, cancel := context.WithTimeout(r.Context(), time.Second)
        defer cancel()
        if err := h.db.PingContext(ctx); err != nil {
            slog.WarnContext(r.Context(), "readyz: db ping gagal", "err", err) // log, jangan kirim ke klien
            status, code = "db_unavailable", http.StatusServiceUnavailable
        }
    }
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(code)
    json.NewEncoder(w).Encode(map[string]string{"status": status})
}
```

Poin yang dinilai: `atomic.Bool` (bukan bool biasa), timeout pada ping, shutdown dicek paling awal dan tidak ping DB lagi, error tidak bocor ke response.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Pengalaman operasional.** Jawaban terbaik untuk "bagaimana graceful shutdown?" bukan kode, melainkan timeline: SIGTERM, readiness 503, drain, Shutdown dengan timeout, Close, flush, tutup DB, exit. Gambar timeline-nya kalau ada papan tulis.
- **Tahu bahwa data bisa hilang tanpa error.** Menyebut contoh seperti counter in-memory yang tidak di-flush menunjukkan kamu pernah melihat bug production, bukan sekadar membaca dokumentasi.
- **Trade-off, bukan dogma.** "SQLite cukup untuk satu instance; saat butuh horizontal scaling saya ganti storage, dan karena repository di balik interface kecil, perubahannya terlokalisasi" terdengar jauh lebih senior daripada "selalu pakai Postgres".

**Red flag yang harus dihindari:**

- `log.Fatal(srv.ListenAndServe())` sebagai satu-satunya baris server, tanpa timeout dan tanpa shutdown.
- Liveness probe yang memeriksa database.
- Memberi `Shutdown` context yang sudah batal, atau `context.Background()` tanpa timeout (shutdown bisa menggantung sampai SIGKILL).
- `ENTRYPOINT` shell form, lalu bingung kenapa aplikasi selalu di-SIGKILL setelah 10 detik.
- Menaruh secret di `ENV` Dockerfile.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari kontrak dengan orchestrator: "SIGTERM, grace period 30 detik, lalu SIGKILL."
2. Turunkan urutan langkahnya dari kontrak itu, termasuk anggaran waktunya.
3. Sebut satu jebakan konkret di tiap langkah (ctx batal di Shutdown, Serve kembali duluan, hijacked conn, flush sebelum DB close).
4. Tutup dengan cara memverifikasi: test `Run` dengan request in-flight, `-race` di CI, dan mengamati error rate saat deploy di dashboard.

**Pertanyaan balik yang bagus:** "Bagaimana deploy di tim kalian divalidasi? Apakah ada alert untuk lonjakan 5xx selama rollout?" Pertanyaan ini menunjukkan kamu menganggap deploy sebagai bagian dari sistem, bukan urusan tim lain.

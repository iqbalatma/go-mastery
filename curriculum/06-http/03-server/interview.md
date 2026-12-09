# Interview: http.Server: Timeout, Graceful Shutdown & Limit

Pertanyaan tentang konfigurasi server memisahkan developer yang pernah menjalankan service di production dari yang hanya pernah menjalankannya di laptop. Interviewer biasanya mulai dari "apa yang salah dengan `http.ListenAndServe`?" lalu menggali timeout, shutdown di Kubernetes, dan batas ukuran request. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa yang salah dengan `http.ListenAndServe(":8080", mux)` di production?

<details><summary>Lihat jawaban</summary>

Ia membuat `http.Server` dengan semua timeout nol, yang berarti tanpa batas. Klien lambat (Slowloris) bisa menahan koneksi dan goroutine selamanya, koneksi keep-alive idle tidak pernah ditutup, dan handler bisa menulis selamanya. Fungsi ini juga tidak memberi akses ke objek server, jadi kamu tidak bisa memanggil `Shutdown` untuk graceful shutdown. Selain itu, jika handler nil, ia memakai `DefaultServeMux`.

Solusinya: `&http.Server{ReadHeaderTimeout, ReadTimeout, WriteTimeout, IdleTimeout, ...}`, lalu `Serve`/`ListenAndServe` dan `Shutdown`.

</details>

### Jelaskan perbedaan ReadHeaderTimeout, ReadTimeout, WriteTimeout, dan IdleTimeout.

<details><summary>Lihat jawaban</summary>

- `ReadHeaderTimeout`: dari awal membaca request sampai header selesai. Penangkal utama Slowloris.
- `ReadTimeout`: dari awal sampai header **dan** body selesai dibaca. Berlaku sama untuk semua endpoint, sehingga menyulitkan upload besar.
- `WriteTimeout`: deadline tulis yang dipasang setelah header request terbaca, jadi mencakup waktu handler bekerja plus menulis response.
- `IdleTimeout`: berapa lama koneksi keep-alive boleh menganggur menunggu request berikutnya.

Nilai nol berarti tanpa batas, kecuali `ReadHeaderTimeout` dan `IdleTimeout` yang mewarisi `ReadTimeout`. Poin senior: sebutkan `http.ResponseController.SetReadDeadline/SetWriteDeadline` untuk mengatur deadline per endpoint, dan bahwa `IdleTimeout` server harus lebih besar dari idle timeout load balancer.

</details>

### Apa yang terjadi saat WriteTimeout terlewati?

<details><summary>Lihat jawaban</summary>

Deadline socket terlewati, sehingga write berikutnya gagal dan koneksi ditutup. Klien hanya melihat EOF/connection reset, **tanpa** status code. Handler tidak diberi tahu (context-nya tidak dibatalkan), jadi ia terus bekerja sampai selesai, membuang resource. Karena itu `WriteTimeout` adalah jaring pengaman terakhir, bukan mekanisme timeout bisnis. Untuk response timeout yang jelas, pakai `http.TimeoutHandler` (503) atau deadline di context.

</details>

### Jelaskan langkah-langkah yang dilakukan `srv.Shutdown(ctx)`.

<details><summary>Lihat jawaban</summary>

1. Menandai server sedang shutdown; `Serve`/`ListenAndServe` langsung mengembalikan `http.ErrServerClosed`.
2. Menutup semua listener, sehingga tidak ada koneksi baru.
3. Menjalankan fungsi `RegisterOnShutdown`.
4. Polling (interval naik dari 1 ms sampai maksimal 500 ms): menutup koneksi idle, dan selesai jika semua koneksi sudah tertutup. Jika `ctx` selesai lebih dulu, mengembalikan `ctx.Err()`.

Yang **tidak** dilakukan: membatalkan context request, dan menunggu/menutup koneksi hijacked (WebSocket). Setelah `Shutdown`, server tidak bisa dipakai lagi. Jika Shutdown timeout, panggil `Close()` untuk memutus paksa.

</details>

### Bagaimana graceful shutdown yang benar di Kubernetes?

<details><summary>Lihat jawaban</summary>

1. Tangkap SIGTERM dengan `signal.NotifyContext`.
2. (Opsional tapi disarankan) gagalkan readiness probe dan tunggu beberapa detik, karena penghapusan pod dari endpoint Service berjalan asinkron terhadap SIGTERM.
3. `srv.Shutdown` dengan timeout di bawah `terminationGracePeriodSeconds` (default 30s), lalu `Close` jika lewat.
4. Hentikan worker background dan tunggu mereka.
5. Flush telemetry, lalu tutup DB/cache **terakhir**.

Kesalahan yang sering disebut interviewer: `log.Fatal` pada `ErrServerClosed`, Shutdown memakai context sinyal yang sudah dibatalkan, dan menutup DB sebelum request terakhir selesai.

</details>

### Kenapa `http.MaxBytesReader` lebih baik daripada `io.LimitReader` untuk body request?

<details><summary>Lihat jawaban</summary>

`io.LimitReader` mengembalikan EOF biasa saat batas tercapai: body terpotong diam-diam, dan handler tidak tahu ada pelanggaran. Bisa saja potongannya kebetulan JSON valid yang tidak lengkap. `http.MaxBytesReader` mengembalikan `*http.MaxBytesError` yang bisa dideteksi dengan `errors.As`, sehingga kamu bisa membalas 413, dan ia memberi tahu server untuk menutup koneksi setelah response, sehingga sisa body tidak perlu dibaca.

</details>

### Bagaimana cara memberi tahu handler long-poll atau SSE bahwa server sedang shutdown?

<details><summary>Lihat jawaban</summary>

Shutdown tidak membatalkan context request. Ada dua pola:

1. **Semua request**: `BaseContext` mengembalikan context yang bisa dibatalkan, dan `RegisterOnShutdown(cancel)`. Semua `r.Context()` turunan dari context itu, jadi semuanya selesai saat Shutdown dimulai. Kekurangannya, request pendek yang sebenarnya bisa selesai ikut gagal.
2. **Hanya handler panjang**: channel atau context "shutting down" terpisah yang ditutup lewat `RegisterOnShutdown`, dan hanya dipantau oleh handler long-poll/SSE/WebSocket di `select` mereka.

Untuk WebSocket (koneksi hijacked), notifikasi seperti ini wajib, karena Shutdown sama sekali tidak menunggu mereka.

</details>

### Apa itu BaseContext dan ConnContext? Berikan contoh kegunaannya.

<details><summary>Lihat jawaban</summary>

`BaseContext(ln)` dipanggil sekali per listener dan menjadi induk semua context request. Berguna untuk pembatalan saat shutdown atau nilai global server. `ConnContext(ctx, conn)` dipanggil sekali per koneksi TCP, sehingga cocok untuk nilai per koneksi: ID koneksi untuk log, informasi TLS/sertifikat klien, atau alamat asli dari PROXY protocol. Context request diturunkan dari context koneksi, jadi request-request dalam satu koneksi keep-alive berbagi nilai yang sama.

</details>

---

## Tebak Output

### Soal 1

```go
// handler sedang memproses request yang butuh 500ms
ctx, cancel := context.WithCancel(context.Background())
cancel()
t0 := time.Now()
err := srv.Shutdown(ctx)
fmt.Println(err, time.Since(t0) < 50*time.Millisecond)
```

<details><summary>Lihat jawaban</summary>

```
context canceled true
```

Context yang sudah dibatalkan membuat Shutdown langsung kembali setelah menutup listener, tanpa menunggu request aktif. Ini persis yang terjadi jika kamu memakai context dari `signal.NotifyContext` (yang sudah selesai saat sinyal datang) untuk Shutdown. Request yang sedang berjalan tetap diproses (Shutdown tidak memutusnya), tapi `main` lanjut dan proses keluar, memutus mereka.

</details>

### Soal 2

```go
// lanjutan Soal 1: srv sudah di-Shutdown
fmt.Println(srv.ListenAndServe())
```

<details><summary>Lihat jawaban</summary>

```
http: Server closed
```

Server yang sudah di-Shutdown tidak bisa dipakai lagi. Semua pemanggilan `Serve`/`ListenAndServe` berikutnya langsung mengembalikan `http.ErrServerClosed`. Untuk "restart" di test, buat `http.Server` baru.

</details>

### Soal 3

```go
body := "0123456789X"
b1, err1 := io.ReadAll(io.LimitReader(strings.NewReader(body), 10))
rec := httptest.NewRecorder()
b2, err2 := io.ReadAll(http.MaxBytesReader(rec, io.NopCloser(strings.NewReader(body)), 10))
fmt.Printf("%q %v | %q %v\n", b1, err1, b2, err2)
```

<details><summary>Lihat jawaban</summary>

```
"0123456789" <nil> | "0123456789" http: request body too large
```

Datanya sama-sama terpotong di 10 byte, tapi hanya `MaxBytesReader` yang memberi tahu bahwa ada pelanggaran. Dengan `LimitReader`, handler mengira body-nya memang 10 byte.

</details>

### Soal 4

```go
done := make(chan struct{})
h := http.TimeoutHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    time.Sleep(300 * time.Millisecond)
    fmt.Println("handler selesai, ctx.Err() =", r.Context().Err())
    close(done)
}), 100*time.Millisecond, "timeout")
rec := httptest.NewRecorder()
t0 := time.Now()
h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
fmt.Println("response", rec.Code, rec.Body.String(), "setelah", time.Since(t0).Round(100*time.Millisecond))
<-done
```

<details><summary>Lihat jawaban</summary>

```
response 503 timeout setelah 100ms
handler selesai, ctx.Err() = context deadline exceeded
```

Klien mendapat 503 tepat waktu, tapi handler **tetap berjalan** sampai 300 ms karena `time.Sleep` tidak memeriksa context. `TimeoutHandler` hanya membatalkan context; menghentikan pekerjaan adalah tanggung jawab handler (pakai `select` dengan `ctx.Done()`, `QueryContext`, dan sejenisnya).

</details>

---

## Live Coding

### Tulis `main` sebuah service HTTP yang siap production: timeout, graceful shutdown, dan penutupan DB yang benar.

<details><summary>Lihat jawaban</summary>

```go
func main() {
    if err := run(); err != nil {
        log.Fatal(err)
    }
}

func run() error {
    db, err := sql.Open("sqlite", "file:app.db")
    if err != nil {
        return err
    }
    defer db.Close() // berjalan TERAKHIR, setelah Shutdown selesai

    srv := &http.Server{
        Handler:           newRouter(db),
        ReadHeaderTimeout: 5 * time.Second,
        ReadTimeout:       15 * time.Second,
        WriteTimeout:      30 * time.Second,
        IdleTimeout:       120 * time.Second,
    }
    ln, err := net.Listen("tcp", ":8080") // gagal bind → error jelas, sebelum goroutine
    if err != nil {
        return err
    }

    ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
    defer stop()

    errc := make(chan error, 1)
    go func() { errc <- srv.Serve(ln) }()

    select {
    case err := <-errc:
        return err // Serve gagal sebelum sinyal
    case <-ctx.Done():
    }
    stop() // Ctrl+C kedua langsung membunuh proses

    sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
    defer cancel()
    if err := srv.Shutdown(sctx); err != nil {
        srv.Close()
        return fmt.Errorf("shutdown: %w", err)
    }
    return nil
}
```

Yang dicari interviewer:

- `run() error` terpisah dari `main`, supaya `defer` (termasuk `db.Close`) tetap berjalan. `log.Fatal` di tengah fungsi melewati semua `defer`.
- Context Shutdown dari `context.Background()`, bukan dari `ctx` sinyal.
- `ErrServerClosed` tidak pernah dianggap error (di sini `Serve` hanya dibaca di jalur sebelum sinyal).
- Urutan penutupan: server dulu, dependency terakhir.

</details>

### Tulis test yang membuktikan server kamu tahan Slowloris.

<details><summary>Lihat jawaban</summary>

```go
func TestSlowloris(t *testing.T) {
    ln, err := net.Listen("tcp", "127.0.0.1:0")
    if err != nil {
        t.Fatal(err)
    }
    srv := &http.Server{Handler: http.NotFoundHandler(), ReadHeaderTimeout: 200 * time.Millisecond}
    go srv.Serve(ln)
    defer srv.Close()

    c, err := net.Dial("tcp", ln.Addr().String())
    if err != nil {
        t.Fatal(err)
    }
    defer c.Close()
    fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: x\r\n") // header tidak pernah selesai

    c.SetReadDeadline(time.Now().Add(2 * time.Second)) // jaring pengaman test
    start := time.Now()
    _, err = io.ReadAll(c) // kembali saat server menutup koneksi
    if err != nil {
        t.Fatalf("server tidak menutup koneksi: %v", err)
    }
    if d := time.Since(start); d > time.Second {
        t.Fatalf("koneksi baru ditutup setelah %v", d)
    }
}
```

Poin yang dinilai: test memakai port 0, punya deadline sendiri supaya tidak menggantung jika server salah konfigurasi, dan menguji perilaku (koneksi ditutup), bukan sekadar nilai field.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Pengalaman operasional.** Menyebut SIGTERM, grace period Kubernetes, readiness probe, dan 502 akibat idle timeout yang tidak selaras menunjukkan kamu pernah men-deploy, bukan hanya menulis kode.
- **Ketepatan semantik.** Tahu bahwa `WriteTimeout` mencakup waktu handler, bahwa Shutdown tidak membatalkan context, dan bahwa `TimeoutHandler` tidak menghentikan handler.
- **Kemampuan menguji.** Bisa menunjukkan cara menguji timeout dan shutdown dengan listener lokal, bukan "dicoba manual di staging".

**Red flag yang harus dihindari:**

- "Pakai `http.ListenAndServe` saja, nanti di depannya ada Nginx." Load balancer membantu, tapi server tetap harus punya batas sendiri.
- `log.Fatal(srv.ListenAndServe())` di samping kode Shutdown.
- Menjawab "set semua timeout 0 supaya upload besar tidak gagal" tanpa menyebut deadline per endpoint.
- Tidak tahu apa yang terjadi dengan request yang sedang berjalan saat deploy.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari ancaman: "Tanpa timeout, satu klien lambat bisa menahan koneksi selamanya."
2. Petakan timeout ke fase koneksi (header, body, handler+tulis, idle).
3. Jelaskan siklus shutdown: sinyal → berhenti menerima → selesaikan yang berjalan → putus paksa jika perlu → tutup dependency.
4. Tutup dengan cara mengujinya.

**Pertanyaan balik yang bagus:** "Berapa `terminationGracePeriodSeconds` dan idle timeout load balancer di infrastruktur kalian, dan apakah timeout server sudah diselaraskan dengan itu?" Pertanyaan ini menunjukkan kamu memikirkan service sebagai bagian dari sistem, bukan program yang berdiri sendiri.

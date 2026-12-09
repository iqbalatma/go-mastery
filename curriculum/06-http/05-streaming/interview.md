# Interview: Streaming & Server-Sent Events

Fitur real-time (notifikasi, progress, dashboard live, jawaban LLM yang mengalir) ada di hampir semua produk modern, jadi pertanyaan streaming makin sering muncul di interview backend. Interviewer ingin melihat apakah kamu paham apa yang terjadi di antara `w.Write` dan layar user: buffer, proxy, timeout, koneksi yang putus diam-diam. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Kenapa data yang ditulis handler tidak langsung sampai ke client?

<details><summary>Lihat jawaban</summary>

`ResponseWriter` mem-buffer output: ada buffer 2048 byte di `*http.response` (supaya server bisa menghitung `Content-Length` untuk body pendek) dan buffer 4 KB di koneksi. Data dikirim saat buffer penuh, saat handler return, atau saat `Flush` dipanggil. Di luar proses Go, proxy seperti nginx dan middleware kompresi juga bisa mem-buffer, sehingga Flush di Go saja kadang tidak cukup (`X-Accel-Buffering: no`, kecualikan stream dari gzip).

</details>

### Apa itu chunked transfer encoding dan kapan Go memakainya?

<details><summary>Lihat jawaban</summary>

Cara HTTP/1.1 mengirim body yang panjangnya belum diketahui: serangkaian chunk `ukuran-hex\r\ndata\r\n`, diakhiri chunk berukuran 0. Server Go memakainya jika handler belum selesai saat buffer awal (2048 byte) penuh, atau jika handler memanggil Flush, dan `Content-Length` tidak diset manual. Jika handler selesai dengan body ≤ 2048 byte tanpa Flush, Go mengirim `Content-Length`.

HTTP/2 tidak memakai chunked; ia punya DATA frame. Poin penting: batas chunk bukan batas pesan, karena proxy boleh menggabung atau memecahnya. Protokol di atasnya (SSE, NDJSON) harus punya delimiter sendiri.

</details>

### Kenapa memakai http.NewResponseController(w).Flush() dan bukan w.(http.Flusher)?

<details><summary>Lihat jawaban</summary>

Middleware sering membungkus `ResponseWriter` (logging, metrics). Jika wrapper tidak mengimplementasikan `Flush`, type assertion gagal: panic kalau tanpa `, ok`, atau diam-diam tidak flush kalau dengan `, ok`. `ResponseController` (Go 1.20+) memanggil `Unwrap()` berulang untuk menemukan writer yang mendukung method tersebut, dan mengembalikan error `http.ErrNotSupported` bila tetap tidak ada. Ia juga menyediakan `SetWriteDeadline`, `SetReadDeadline`, `EnableFullDuplex`, dan `Hijack` dengan mekanisme yang sama.

</details>

### Jelaskan format Server-Sent Events.

<details><summary>Lihat jawaban</summary>

Teks UTF-8 dengan `Content-Type: text/event-stream`. Setiap baris `field: value`; field yang dikenal `data`, `event`, `id`, `retry`. Baris kosong mengakhiri satu event. Beberapa baris `data` digabung dengan newline. Baris diawali `:` adalah komentar, biasanya untuk heartbeat. Satu spasi setelah titik dua dibuang.

Browser memakai `EventSource`, yang otomatis reconnect setelah jeda `retry` dan mengirim header `Last-Event-ID` sehingga server bisa melanjutkan dari event terakhir yang diterima.

</details>

### SSE atau WebSocket?

<details><summary>Lihat jawaban</summary>

SSE untuk aliran satu arah server → client: notifikasi, progress, feed, token LLM. Keuntungannya: HTTP biasa (auth, middleware, logging, load balancer, HTTP/2 multiplexing tetap bekerja), reconnect dan resume bawaan browser, mudah di-debug dengan curl.

WebSocket untuk komunikasi dua arah yang intens dan latensi rendah (chat dengan indikator mengetik, game, editor kolaboratif) atau data biner. Biayanya: protokol terpisah setelah upgrade, reconnect dan resume harus dibuat sendiri, dan infrastruktur harus mendukung upgrade.

Jawaban senior: "Mulai dari SSE + POST biasa untuk arah sebaliknya; pindah ke WebSocket hanya jika ada kebutuhan dua arah yang nyata."

</details>

### Bagaimana handler streaming tahu client sudah pergi?

<details><summary>Lihat jawaban</summary>

Dua sinyal: `r.Context().Done()` (server HTTP/1.1 melakukan background read pada koneksi dan membatalkan context saat mendapat EOF; HTTP/2 dari RST_STREAM), dan error dari `Write`/`Flush`. Handler harus memantau keduanya.

Batasannya: client yang hilang tanpa menutup socket (jaringan putus) tidak memberi EOF. Itu baru terdeteksi saat Write gagal, yang bisa lama karena buffer TCP. Heartbeat berkala + write deadline per pesan mempercepat deteksi.

</details>

### Kenapa stream SSE kamu selalu putus setelah 30 detik?

<details><summary>Lihat jawaban</summary>

Kandidat penyebab, urut dari yang paling sering:

1. `http.Server.WriteTimeout = 30s`: deadline absolut untuk menulis seluruh response. Solusi: perpanjang per pesan dengan `rc.SetWriteDeadline(time.Now().Add(d))` di handler streaming.
2. Idle timeout load balancer/proxy (misalnya 60 detik tanpa byte). Solusi: heartbeat `: ping` lebih sering dari batas itu.
3. `http.Client.Timeout` di client Go yang membaca stream: ia juga membatasi pembacaan body.

Jangan menyelesaikannya dengan mematikan `WriteTimeout` untuk seluruh server; itu membuka celah untuk client lambat yang sengaja menahan koneksi.

</details>

### Bagaimana merancang broker pub/sub untuk ribuan client SSE?

<details><summary>Lihat jawaban</summary>

Setiap subscriber punya channel ber-buffer. `Publish` mengirim dengan `select { case ch <- ev: default: }` sehingga subscriber lambat tidak menghambat yang lain; event untuknya dibuang, atau koneksinya diputus supaya ia reconnect dan mengejar lewat `Last-Event-ID`. Subscribe/unsubscribe dilindungi mutex (atau dikelola satu goroutine pemilik map). Handler memanggil `defer unsubscribe()`.

Untuk lebih dari satu instance server, broker lokal disambungkan ke sumber bersama (Redis Pub/Sub, NATS, Postgres LISTEN/NOTIFY), dan riwayat untuk resume disimpan di storage bersama (Redis Streams, tabel event).

</details>

### Bagaimana menerima upload 5 GB tanpa kehabisan memori?

<details><summary>Lihat jawaban</summary>

Perlakukan `r.Body` sebagai stream: `http.MaxBytesReader` untuk batas ukuran, lalu `io.Copy` langsung ke tujuan (file, object storage, hash). `io.Copy` memakai buffer kecil berulang, jadi memori konstan. Untuk multipart, pakai `r.MultipartReader()` dan proses part satu per satu. Perpanjang read deadline untuk endpoint ini saja (`rc.SetReadDeadline`) karena `ReadTimeout` server membatasi seluruh body. Bedakan error dengan `errors.As(err, &*http.MaxBytesError)` untuk menjawab 413.

</details>

### Apa yang terjadi jika terjadi error di tengah streaming response?

<details><summary>Lihat jawaban</summary>

Status code dan header sudah terkirim bersama byte pertama, sehingga tidak bisa diganti menjadi 500. Pilihan: kirim pesan error dalam format stream (`event: error` di SSE, baris `{"error":...}` di NDJSON) lalu berhenti, atau putus koneksi tanpa terminator sehingga client melihat `unexpected EOF`. Di Go, `panic(http.ErrAbortHandler)` memutus koneksi tanpa mencatat stack trace. Desain protokol harus memungkinkan client membedakan "selesai" dari "terputus".

</details>

### Apakah http.Server.Shutdown menghentikan handler SSE?

<details><summary>Lihat jawaban</summary>

Tidak. `Shutdown` menutup listener dan menunggu koneksi aktif menjadi idle, tapi tidak membatalkan context request yang sedang berjalan. Handler SSE yang berjalan selamanya membuat `Shutdown` menunggu sampai context-nya sendiri habis. Solusinya: beri sinyal ke handler streaming lewat `srv.RegisterOnShutdown(cancel)` atau `BaseContext` yang bisa dibatalkan, kirim event "bye" bila perlu, lalu return. Setelah itu `Shutdown` selesai dengan cepat.

</details>

### Kenapa data SSE yang berasal dari input user berbahaya ditulis mentah?

<details><summary>Lihat jawaban</summary>

Newline di dalam data membuat baris berikutnya ditafsirkan sebagai field baru. Input `"hai\nevent: logout\ndata: x"` menyuntikkan event `logout`. Ini analog dengan header injection. Solusi: pecah data per baris menjadi beberapa `data:`, buang `\r`/`\n` dari `id` dan `event`, atau kirim data sebagai JSON (newline di dalam string di-escape).

</details>

---

## Tebak Output

### Soal 1

```go
// handler: tiga kali { Fprintf(w, "langkah %d selesai\n", i); time.Sleep(300ms) }, TANPA Flush
// client: cetak waktu kedatangan setiap baris
```

<details><summary>Lihat jawaban</summary>

```
[900ms] langkah 1 selesai
[900ms] langkah 2 selesai
[900ms] langkah 3 selesai
```

Semua baris tertahan di buffer sampai handler return. Dengan `rc.Flush()` setelah setiap Fprintf, waktunya menjadi `0s`, `300ms`, `600ms`.

</details>

### Soal 2

```go
// handler: io.WriteString(w, strings.Repeat("x", n)) lalu return
for _, n := range []int{2048, 2049} {
    resp, _ := http.Get(url + "?n=" + strconv.Itoa(n))
    io.Copy(io.Discard, resp.Body)
    resp.Body.Close()
    fmt.Println(n, resp.ContentLength, resp.TransferEncoding)
}
```

<details><summary>Lihat jawaban</summary>

```
2048 2048 []
2049 -1 [chunked]
```

Body yang muat di buffer awal 2048 byte saat handler selesai mendapat `Content-Length`. Satu byte lebih membuat buffer penuh sebelum handler selesai, sehingga server memakai chunked.

</details>

### Soal 3

```go
// handler
io.WriteString(w, "halo")
http.NewResponseController(w).Flush()
io.WriteString(w, " dunia")
```

Apa yang terlihat di kabel setelah header (HTTP/1.1)?

<details><summary>Lihat jawaban</summary>

```
4\r\n
halo\r\n
6\r\n
 dunia\r\n
0\r\n
\r\n
```

Ukuran chunk dalam heksadesimal, lalu chunk berukuran 0 sebagai penutup. `resp.Body` di client hanya berisi `halo dunia`.

</details>

### Soal 4

```go
srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    rc := http.NewResponseController(w)
    for i := 1; i <= 5; i++ {
        if _, err := fmt.Fprintf(w, "data: %d\n\n", i); err != nil {
            return
        }
        if err := rc.Flush(); err != nil {
            return
        }
        time.Sleep(60 * time.Millisecond)
    }
}))
srv.Config.WriteTimeout = 150 * time.Millisecond
srv.Start()
// client membaca semua baris tidak kosong dengan bufio.Scanner
```

<details><summary>Lihat jawaban</summary>

```
got=[data: 1 data: 2 data: 3] err=unexpected EOF
```

`WriteTimeout` adalah deadline absolut sejak request dibaca. Sekitar 150 ms kemudian, penulisan gagal dan koneksi ditutup tanpa chunk terminator, sehingga client mendapat `unexpected EOF`. Dengan `rc.SetWriteDeadline(time.Now().Add(time.Second))` sebelum setiap event, kelima event sampai.

</details>

### Soal 5

```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    io.WriteString(w, "baris 1\n")
    http.NewResponseController(w).Flush()
    panic(http.ErrAbortHandler)
}))
defer srv.Close()
resp, _ := http.Get(srv.URL)
b, err := io.ReadAll(resp.Body)
fmt.Printf("%q %v\n", b, err)
```

<details><summary>Lihat jawaban</summary>

```
"baris 1\n" unexpected EOF
```

Header dan baris pertama sudah terkirim, jadi `http.Get` sukses dengan status 200. `http.ErrAbortHandler` membuat server memutus koneksi tanpa chunk penutup (dan tanpa mencetak stack trace), sehingga client tahu body tidak lengkap.

</details>

### Soal 6

```go
r := httptest.NewRequest("POST", "/", strings.NewReader(strings.Repeat("a", 20)))
body := http.MaxBytesReader(httptest.NewRecorder(), r.Body, 10)
n, err := io.Copy(io.Discard, body)
var mbe *http.MaxBytesError
fmt.Println(n, err, errors.As(err, &mbe), mbe.Limit)
```

<details><summary>Lihat jawaban</summary>

```
10 http: request body too large true 10
```

Tepat 10 byte terbaca sebelum error. `*http.MaxBytesError` (Go 1.19+) membawa batasnya di field `Limit`.

</details>

---

## Live Coding

### Tulis handler SSE yang mengirim progress sebuah job dan berhenti saat client pergi.

`func Progress(jobs JobStore) http.HandlerFunc`, dengan `jobs.Watch(ctx, id) <-chan int` mengirim persentase 0–100 lalu menutup channel.

<details><summary>Lihat jawaban</summary>

```go
func Progress(jobs JobStore) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        id := r.PathValue("id")
        rc := http.NewResponseController(w)
        w.Header().Set("Content-Type", "text/event-stream")
        w.Header().Set("Cache-Control", "no-cache")
        w.WriteHeader(http.StatusOK)
        if err := rc.Flush(); err != nil {
            return
        }

        ctx := r.Context()
        updates := jobs.Watch(ctx, id) // Watch berhenti saat ctx batal
        ping := time.NewTicker(15 * time.Second)
        defer ping.Stop()

        for {
            var msg string
            select {
            case <-ctx.Done():
                return
            case p, ok := <-updates:
                if !ok { // job selesai: kirim event penutup lalu berhenti
                    io.WriteString(w, "event: done\ndata: 100\n\n")
                    rc.Flush()
                    return
                }
                msg = fmt.Sprintf("event: progress\ndata: %d\n\n", p)
            case <-ping.C:
                msg = ": ping\n\n"
            }
            _ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
            if _, err := io.WriteString(w, msg); err != nil {
                return
            }
            if err := rc.Flush(); err != nil {
                return
            }
        }
    }
}
```

Yang dicari interviewer: header SSE + flush di awal, `select` dengan `ctx.Done()`, ticker di-`Stop`, event penutup yang jelas (`done`) agar client bisa membedakan selesai dari terputus, heartbeat, write deadline per pesan, dan error Write/Flush ditangani.

</details>

### Tulis client Go yang membaca NDJSON dan berhenti setelah N item.

<details><summary>Lihat jawaban</summary>

```go
func TakeN[T any](ctx context.Context, c *http.Client, url string, n int) ([]T, error) {
    ctx, cancel := context.WithCancel(ctx)
    defer cancel() // memutus stream begitu kita selesai

    req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
    if err != nil {
        return nil, err
    }
    resp, err := c.Do(req)
    if err != nil {
        return nil, err
    }
    defer resp.Body.Close()
    if resp.StatusCode != http.StatusOK {
        return nil, fmt.Errorf("status %d", resp.StatusCode)
    }

    out := make([]T, 0, n)
    dec := json.NewDecoder(resp.Body)
    for len(out) < n {
        var v T
        if err := dec.Decode(&v); err == io.EOF {
            break
        } else if err != nil {
            return out, err
        }
        out = append(out, v)
    }
    return out, nil
}
```

Poin penting: client **tanpa** `Client.Timeout` pendek (karena membatasi body), batas waktu lewat context, dan `cancel()` di akhir memutus koneksi supaya server tahu kita sudah tidak membaca. Tanpa itu, `resp.Body.Close()` pada stream tanpa ujung tetap menutup koneksi, tapi context membuat niatnya eksplisit.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Pemahaman jalur data end-to-end.** Handler → buffer Go → (gzip middleware) → proxy → browser. Kandidat kuat menyebut di mana saja data bisa tertahan.
- **Siklus hidup koneksi panjang.** Disconnect, heartbeat, timeout, shutdown, reconnect. Streaming itu mudah saat demo, sulit saat deploy dan saat jaringan buruk.
- **Isolasi kegagalan.** Satu client lambat tidak boleh memengaruhi yang lain (broker non-blocking), dan satu upload besar tidak boleh menghabiskan memori.

**Red flag yang harus dihindari:**

- `w.(http.Flusher).Flush()` tanpa memikirkan wrapper.
- Loop streaming yang tidak memeriksa `r.Context()` maupun error Write.
- "Matikan saja WriteTimeout" sebagai solusi stream terputus.
- `io.ReadAll(r.Body)` untuk upload.
- Menganggap satu `Write` = satu pesan di client.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari buffer: "Data tertahan sampai Flush; di HTTP/1.1 itu menjadi chunked encoding."
2. Lanjut ke protokol: "SSE memberi framing, nama event, id untuk resume, dan reconnect gratis."
3. Bahas operasional: heartbeat, write deadline per pesan, deteksi disconnect, broker non-blocking, shutdown.
4. Tutup dengan trade-off format: SSE vs NDJSON vs WebSocket, dan kenapa kamu memilih salah satunya untuk kasus yang ditanyakan.

**Pertanyaan balik yang bagus:** "Di depan service ini ada proxy atau load balancer apa, dan berapa idle timeout-nya?" Pertanyaan ini menunjukkan kamu tahu bahwa streaming sering gagal di infrastruktur, bukan di kode Go.

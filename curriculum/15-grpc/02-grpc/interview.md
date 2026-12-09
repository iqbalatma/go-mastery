# Interview: gRPC: Unary, Streaming & Interceptor

gRPC sering ditanyakan untuk posisi backend di perusahaan yang memakai microservice. Junior biasanya ditanya beda gRPC dan REST serta empat jenis RPC. Senior diharapkan memahami HTTP/2 di bawahnya, perilaku streaming (EOF, cancellation, flow control), interceptor, dan masalah operasional seperti load balancing dan keepalive. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda gRPC dan REST+JSON? Kapan memilih masing-masing?

<details><summary>Lihat jawaban</summary>

gRPC: kontrak `.proto` dengan codegen untuk banyak bahasa, protobuf biner, HTTP/2 (multiplexing, streaming dua arah), deadline dan cancellation bawaan, status code sendiri. REST: berbasis resource dan HTTP semantics (GET/POST, cache, status HTTP), JSON yang bisa dibaca manusia, didukung semua browser dan tool.

Pilih gRPC untuk komunikasi antar service internal, streaming, dan tim poliglot yang butuh kontrak ketat. Pilih REST untuk API publik, konsumen browser, dan integrasi pihak ketiga. Banyak sistem memakai keduanya: gRPC di dalam, REST/JSON di edge (grpc-gateway, Connect, atau Envoy transcoding).

</details>

### Bagaimana sebuah unary RPC terlihat di level HTTP/2?

<details><summary>Lihat jawaban</summary>

Satu HTTP/2 stream: HEADERS `POST /paket.Service/Method` dengan `content-type: application/grpc+proto`, `te: trailers`, `grpc-timeout`, dan metadata. Lalu DATA berisi pesan dengan prefix 5 byte (flag kompresi + panjang big-endian). Response: HEADERS `:status 200`, DATA berisi pesan, lalu HEADERS trailer berisi `grpc-status` dan `grpc-message` dengan END_STREAM.

Poin senior: HTTP status hampir selalu 200; status RPC yang sebenarnya ada di trailer. Itu sebabnya proxy tanpa dukungan trailer merusak gRPC, dan browser butuh gRPC-Web.

</details>

### Kenapa gRPC butuh prefix panjang 5 byte padahal HTTP/2 sudah punya frame?

<details><summary>Lihat jawaban</summary>

Batas DATA frame HTTP/2 tidak sama dengan batas pesan. Pesan besar dipecah ke beberapa frame (default maksimal 16 KB), dan beberapa pesan kecil di stream bisa masuk satu frame. Prefix panjang memungkinkan penerima memotong aliran byte menjadi pesan. Byte pertama menandai apakah pesan dikompresi.

</details>

### Sebutkan empat jenis RPC dan contoh penggunaannya.

<details><summary>Lihat jawaban</summary>

- **Unary**: `GetUser`. Satu request, satu response.
- **Server streaming**: export laporan besar, langganan event. Satu request, banyak response.
- **Client streaming**: upload file per potongan, kirim batch metrik. Banyak request, satu response di akhir.
- **Bidi**: chat, sinkronisasi real-time. Kedua arah independen.

Tambahan: streaming bukan pengganti message queue. Stream terputus saat koneksi putus atau pod restart, jadi klien harus bisa reconnect dan melanjutkan (misalnya dengan cursor/offset).

</details>

### Apa yang sebenarnya di-generate oleh protoc-gen-go-grpc?

<details><summary>Lihat jawaban</summary>

Interface `XxxServer`, struct `UnimplementedXxxServer`, fungsi `RegisterXxxServer`, `Xxx_ServiceDesc` (berisi `MethodDesc` untuk unary dan `StreamDesc` untuk streaming, dengan handler yang men-decode request dan memanggil interceptor), serta client `XxxClient` yang memanggil `cc.Invoke` atau `cc.NewStream` dengan path `/paket.Xxx/Method`. Tidak ada sihir: semua bisa ditulis manual, dan memahami ini membantu saat men-debug interceptor atau membuat proxy generik.

</details>

### Kenapa harus embed `UnimplementedXxxServer`?

<details><summary>Lihat jawaban</summary>

Forward compatibility. Jika `.proto` menambah method baru dan kode di-generate ulang, implementasi server yang meng-embed struct ini tetap compile; method baru otomatis membalas `codes.Unimplemented`. Tanpa embed, setiap penambahan method memecahkan build semua implementasi. Generator versi baru menganjurkan embed by value (bukan pointer) dan memeriksanya saat registrasi, supaya tidak terjadi nil pointer dereference.

</details>

### Kenapa panic di handler gRPC berbahaya?

<details><summary>Lihat jawaban</summary>

grpc-go tidak me-recover panic di handler (berbeda dengan `net/http`). Satu request yang memicu panic menghentikan seluruh proses, sehingga semua RPC lain yang sedang berjalan ikut gagal. Solusinya: recovery interceptor untuk unary dan stream, dipasang paling luar. Panic di goroutine yang dibuat handler tetap tidak tertangkap dan butuh `recover` sendiri.

</details>

### Bagaimana urutan eksekusi `grpc.ChainUnaryInterceptor(a, b, c)`?

<details><summary>Lihat jawaban</summary>

`a` paling luar: a(masuk) → b(masuk) → c(masuk) → handler → c(keluar) → b(keluar) → a(keluar). Recovery biasanya di posisi pertama supaya menangkap panic di interceptor lain juga, lalu tracing/metrics, logging, auth, validasi.

</details>

### Kenapa `ClientConn` harus dibuat sekali, bukan per request?

<details><summary>Lihat jawaban</summary>

`ClientConn` mengelola resolver, koneksi HTTP/2, load balancer, dan reconnect. Ia thread-safe dan dirancang dipakai bersama. Membuatnya per request berarti handshake TCP+TLS setiap kali, tanpa multiplexing, dan berisiko kehabisan file descriptor serta port ephemeral. Buat sekali saat startup, simpan di struct, `Close()` saat shutdown.

</details>

### Kenapa load balancing gRPC di Kubernetes sering tidak merata?

<details><summary>Lihat jawaban</summary>

Kubernetes Service (ClusterIP) menyeimbangkan di level L4, per koneksi TCP. gRPC memakai satu koneksi HTTP/2 berumur panjang untuk semua request, jadi semua request dari satu klien jatuh ke satu pod. Solusi: headless service + resolver DNS + policy `round_robin` di klien, service mesh L7 (Envoy/Linkerd), atau `MaxConnectionAge` di server supaya klien reconnect berkala.

</details>

### Apa fungsi keepalive, dan apa jebakannya?

<details><summary>Lihat jawaban</summary>

Mengirim HTTP/2 PING saat koneksi idle untuk mendeteksi koneksi mati (dibuang NAT/LB) sebelum RPC berikutnya timeout. Jebakan: server punya `EnforcementPolicy.MinTime` default 5 menit. Klien yang ping lebih sering diputus dengan GOAWAY `too_many_pings`. Parameter klien dan server harus disepakati, dan `Time` klien minimal 10 detik.

</details>

---

## Tebak Output

### Soal 1

```go
b, _ := json.Marshal(HelloRequest{Name: "Budi"}) // tag json:"name"
fmt.Printf("% x\n", EncodeFrame(b)[:5])
```

<details><summary>Lihat jawaban</summary>

`00 00 00 00 0f`

`{"name":"Budi"}` panjangnya 15 byte = `0x0f`. Flag kompresi 0, lalu panjang 4 byte big-endian.

</details>

### Soal 2

```go
mk := func(name string) grpc.UnaryServerInterceptor {
    return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
        fmt.Println(name, "masuk")
        r, err := h(ctx, req)
        fmt.Println(name, "keluar")
        return r, err
    }
}
s := grpc.NewServer(grpc.ChainUnaryInterceptor(mk("A"), mk("B")))
// ... handler mencetak "handler", lalu klien memanggil satu RPC unary
```

<details><summary>Lihat jawaban</summary>

```
A masuk
B masuk
handler
B keluar
A keluar
```

Interceptor pertama adalah lapisan terluar, seperti middleware HTTP.

</details>

### Soal 3

```go
grpc.NewServer(grpc.UnaryInterceptor(mk("A")), grpc.UnaryInterceptor(mk("B")))
```

<details><summary>Lihat jawaban</summary>

Panic: `The unary server interceptor was already set and may not be reset.`

`UnaryInterceptor` hanya boleh dipasang sekali. Untuk beberapa interceptor, pakai `ChainUnaryInterceptor`.

</details>

### Soal 4

```go
func (Calculator) Sum(stream grpc.ClientStreamingServer[Number, SumReply]) error {
    for {
        if _, err := stream.Recv(); err != nil {
            return nil // lupa SendAndClose
        }
    }
}
// klien: Send(1), Send(2), lalu
r, err := st.CloseAndRecv()
fmt.Println(r, err)
```

<details><summary>Lihat jawaban</summary>

```
<nil> rpc error: code = Internal desc = cardinality violation: received no response message from non-server-streaming RPC
```

RPC client streaming wajib membalas tepat satu pesan. Handler yang return nil tanpa `SendAndClose` melanggar kontrak itu.

</details>

### Soal 5

```go
cc, _ := grpc.NewClient("bufnet", grpc.WithContextDialer(bufDialer), grpc.WithTransportCredentials(insecure.NewCredentials()))
err := cc.Invoke(ctx, "/demo.Greeter/SayHello", req, out)
fmt.Println(err)
```

<details><summary>Lihat jawaban</summary>

```
rpc error: code = Unavailable desc = name resolver error: produced zero addresses
```

`NewClient` memakai resolver `dns` secara default, dan `"bufnet"` bukan nama host yang bisa di-resolve, jadi dialer kustom tidak pernah dipanggil. Pakai `passthrough:///bufnet`. (`grpc.Dial` yang lama memakai passthrough secara default, itu sebabnya contoh lama di internet "berhasil".)

</details>

---

## Live Coding

### Tulis interceptor unary yang mencatat method, durasi, dan status code setiap RPC.

<details><summary>Lihat jawaban</summary>

```go
func Logging(logger *slog.Logger) grpc.UnaryServerInterceptor {
    return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
        start := time.Now()
        resp, err := h(ctx, req)
        logger.LogAttrs(ctx, slog.LevelInfo, "rpc",
            slog.String("method", info.FullMethod),
            slog.Duration("dur", time.Since(start)),
            slog.String("code", status.Code(err).String()),
        )
        return resp, err
    }
}
```

Yang dicari interviewer:

- `status.Code(err)` (mengembalikan `OK` untuk nil, `Unknown` untuk error non-status).
- Tidak me-log isi request/response secara default (PII, ukuran).
- Bonus: level log berdasarkan code (`Internal`/`Unknown` = error, `NotFound` = info), dan menyebut bahwa versi stream butuh interceptor terpisah.

</details>

### Implementasikan klien bidi streaming yang aman: kirim daftar pesan, kumpulkan balasan, dan pastikan tidak ada goroutine bocor jika terjadi error.

<details><summary>Lihat jawaban</summary>

```go
func Exchange(ctx context.Context, c pb.ChatClient, msgs []*pb.Msg) ([]*pb.Msg, error) {
    ctx, cancel := context.WithCancel(ctx)
    defer cancel() // membebaskan stream & goroutine pengirim di semua jalur keluar

    st, err := c.Chat(ctx)
    if err != nil {
        return nil, err
    }
    go func() {
        for _, m := range msgs {
            if err := st.Send(m); err != nil {
                return // error sebenarnya muncul di Recv
            }
        }
        st.CloseSend()
    }()

    var out []*pb.Msg
    for {
        m, err := st.Recv()
        if err == io.EOF {
            return out, nil
        }
        if err != nil {
            return nil, err
        }
        out = append(out, m)
    }
}
```

Yang dicari interviewer:

- Kirim dan terima bersamaan (alasan flow control/deadlock).
- Hanya satu goroutine yang `Send`; `CloseSend` dari goroutine yang sama.
- `defer cancel()` sehingga jika `Recv` error, `Send` yang macet ikut terlepas.
- `io.EOF` = sukses, error dari `Send` tidak dikembalikan langsung.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Pemahaman lapisan.** Bisa turun dari "panggil method" ke HTTP/2 stream, header, prefix 5 byte, dan trailer ketika ditanya "apa yang terjadi saat...".
- **Kebiasaan production.** Deadline di setiap call, recovery interceptor, `ClientConn` sekali, graceful shutdown dengan batas waktu, keepalive yang disepakati.
- **Streaming yang benar.** io.EOF, cancellation, satu pengirim per stream, flow control.

**Red flag yang harus dihindari:**

- "gRPC lebih cepat dari REST" tanpa konteks. Untuk satu request kecil sesekali, selisihnya tidak berarti; keunggulannya di kontrak, multiplexing, dan streaming.
- Membuat `grpc.Dial`/`NewClient` di dalam handler.
- Tidak tahu bahwa panic di handler mematikan server.
- Menganggap `err != nil` dari `Recv` selalu kegagalan (padahal `io.EOF` sukses).
- Mengatakan Kubernetes Service otomatis menyeimbangkan beban gRPC.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari model: "Satu RPC adalah satu stream HTTP/2 dengan path `/paket.Service/Method`."
2. Jelaskan apa yang di-generate, dan bahwa semuanya bermuara ke `Invoke`/`NewStream` dan `ServiceDesc`.
3. Untuk setiap fitur, sebutkan satu jebakan production yang pernah kamu lihat atau ketahui (panic, load balancing, keepalive).
4. Tutup dengan tool: bufconn untuk test, reflection + grpcurl untuk debugging.

**Pertanyaan balik yang bagus:** "Bagaimana kalian men-deploy gRPC di Kubernetes: lewat service mesh atau load balancing di sisi klien? Dan bagaimana API gRPC diekspos ke frontend?"

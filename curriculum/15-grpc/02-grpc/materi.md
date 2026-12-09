# gRPC: Unary, Streaming & Interceptor

Di topik sebelumnya kamu membedah protobuf, format datanya. Sekarang kita naik satu lapis: **gRPC**, framework RPC yang mengirim pesan protobuf di atas HTTP/2. Bagi developer web, gRPC terasa seperti "memanggil fungsi di server lain": kamu menulis `client.SayHello(ctx, req)` dan mendapat `*HelloReply`, tanpa memikirkan URL, method HTTP, atau parsing JSON. Di balik kenyamanan itu ada HTTP/2 stream, frame 5 byte, header dan trailer, serta kode hasil generate yang menghubungkan semuanya. Topik ini membuka semua lapisan tersebut.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan apa itu RPC dan bedanya gRPC dengan REST+JSON.
- **(Dasar)** Membaca definisi `service` di `.proto` dan mengenali empat jenis RPC.
- **(Dasar)** Membuat server dan client gRPC di Go dengan `grpc.NewServer` dan `grpc.NewClient`.
- Menjelaskan apa yang terjadi di kabel: HTTP/2 stream, path `/paket.Service/Method`, prefix 5 byte, trailer `grpc-status`.
- Membaca dan menulis `ServiceDesc`, `MethodDesc`, dan `StreamDesc` yang biasanya di-generate.
- Mengimplementasikan server streaming, client streaming, dan bidirectional streaming dengan benar (io.EOF, cancellation).
- Menulis interceptor unary dan stream untuk logging, auth, dan recovery.
- Mengatur keepalive dan tahu kapan memakai reflection/grpcurl.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: telepon ke bagian lain

REST itu seperti **mengirim surat**: kamu menulis alamat (URL), memilih jenis surat (GET/POST), menulis isi dalam format yang disepakati (JSON), lalu menunggu balasan. Setiap tim bisa punya gaya surat sendiri.

gRPC itu seperti **sambungan telepon internal kantor** dengan buku panduan resmi. Buku panduan (file `.proto`) menulis: "Bagian Greeter punya layanan SayHello: kamu sebutkan nama, kami balas ucapan." Kamu tidak memikirkan format surat. Kamu cukup "menelepon" `SayHello` dengan argumen yang tipenya sudah pasti. Dan karena ini telepon, bukan surat, **percakapan bisa berlangsung dua arah dan panjang** (streaming).

### Service di file .proto

```proto
syntax = "proto3";
package lab;

service Greeter {
  rpc SayHello(HelloRequest) returns (HelloReply);
}

message HelloRequest { string name = 1; }
message HelloReply   { string message = 1; }
```

Dari file ini, `protoc` dengan plugin `protoc-gen-go` dan `protoc-gen-go-grpc` menghasilkan:

- `HelloRequest`, `HelloReply`: struct Go (topik sebelumnya).
- `GreeterServer`: **interface** yang kamu implementasikan di server.
- `GreeterClient`: client siap pakai dengan method `SayHello(ctx, req)`.
- `Greeter_ServiceDesc`: "peta" yang memberi tahu server gRPC method apa saja yang ada.

```bash
protoc --go_out=. --go_opt=paths=source_relative \
       --go-grpc_out=. --go-grpc_opt=paths=source_relative greeter.proto
```

Di kurikulum ini kita **tidak** menjalankan protoc. Kode yang biasanya di-generate kita tulis manual (sekitar 30 baris), sehingga kamu bisa melihat bahwa tidak ada sihir di dalamnya.

### Empat jenis RPC

```proto
service Calculator {
  rpc Add(AddRequest)            returns (AddReply);        // 1. unary
  rpc Range(RangeRequest)        returns (stream Number);   // 2. server streaming
  rpc Sum(stream Number)         returns (SumReply);        // 3. client streaming
  rpc RunningTotal(stream Number) returns (stream Number);  // 4. bidirectional streaming
}
```

| Jenis | Bentuk | Contoh nyata |
|---|---|---|
| **Unary** | 1 request → 1 response | `GetUser`, `CreateOrder`. 90% RPC kamu. |
| **Server streaming** | 1 request → banyak response | Export data besar, langganan notifikasi, progress job. |
| **Client streaming** | banyak request → 1 response | Upload file per potongan, kirim batch metrik. |
| **Bidi streaming** | banyak ↔ banyak, bebas urutan | Chat, game, sinkronisasi dua arah. |

Kata kunci `stream` di depan tipe menandai sisi mana yang bisa mengirim banyak pesan.

### Server dan client pertama

Kita memakai **bufconn**, listener di memori dari paket `google.golang.org/grpc/test/bufconn`, supaya contoh ini tidak butuh port jaringan. Di production, ganti dengan `net.Listen("tcp", ":50051")`.

```go
// server: daftarkan implementasi ke ServiceDesc, lalu Serve
lis := bufconn.Listen(1 << 20)
s := grpc.NewServer()
s.RegisterService(&greeterDesc, greeter{}) // biasanya: pb.RegisterGreeterServer(s, greeter{})
go s.Serve(lis)
defer s.Stop()

// client: NewClient tidak langsung konek, koneksi dibuat saat RPC pertama
cc, err := grpc.NewClient("passthrough:///bufnet",
    grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
        return lis.DialContext(ctx)
    }),
    grpc.WithTransportCredentials(insecure.NewCredentials()),
    grpc.WithDefaultCallOptions(grpc.CallContentSubtype("demo-json")),
)
if err != nil {
    log.Fatal(err)
}
defer cc.Close()

ctx, cancel := context.WithTimeout(context.Background(), time.Second)
defer cancel()
out := new(HelloReply)
err = cc.Invoke(ctx, "/demo.Greeter/SayHello", &HelloRequest{Name: "Budi"}, out)
fmt.Println(out.Message, err)
```

Output (dengan interceptor logging sederhana di server):

```
[server] /demo.Greeter/SayHello err=<nil>
Halo, Budi <nil>
```

Beberapa hal yang perlu diperhatikan:

- **`grpc.NewClient`**, bukan `grpc.Dial`. `Dial` sudah deprecated ("use NewClient instead"). `NewClient` tidak melakukan I/O apa pun; koneksi dibuka saat RPC pertama.
- **`insecure.NewCredentials()`** berarti tanpa TLS. Hanya untuk test dan jaringan internal yang sudah terenkripsi di lapisan lain (service mesh). Di production pakai `credentials.NewTLS(...)`.
- **Selalu kirim `ctx` dengan timeout.** RPC tanpa deadline bisa menunggu selamanya.
- `cc.Invoke` adalah yang dipanggil oleh client hasil generate. Client generate hanya membungkusnya: `c.cc.Invoke(ctx, "/lab.Greeter/SayHello", in, out, opts...)`.
- `CallContentSubtype("demo-json")` memilih codec JSON yang kita daftarkan, karena struct kita bukan pesan protobuf hasil generate. Di proyek nyata kamu tidak perlu opsi ini: codec default adalah `proto`.

### Memanggil method yang tidak ada

```go
err = cc.Invoke(ctx, "/demo.Greeter/Unknown", &HelloRequest{}, out)
fmt.Println(err)
```

Output:

```
rpc error: code = Unimplemented desc = unknown method Unknown for service demo.Greeter
```

Error gRPC selalu membawa **status code** (di sini `Unimplemented`). Topik berikutnya membahas status code secara mendalam.

### Interceptor: middleware-nya gRPC

Kalau kamu pernah menulis middleware HTTP (`func(next http.Handler) http.Handler`), interceptor adalah konsep yang sama. Bentuk interceptor unary di server:

```go
func logging(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
    resp, err := h(ctx, req) // panggil handler berikutnya
    fmt.Printf("[server] %s err=%v\n", info.FullMethod, err)
    return resp, err
}

s := grpc.NewServer(grpc.UnaryInterceptor(logging))
```

`info.FullMethod` berisi nama lengkap method, misalnya `/demo.Greeter/SayHello`. Kegunaan umum: logging, metrics, tracing, auth, recovery dari panic, validasi.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **RPC** | Remote Procedure Call: memanggil fungsi di proses/mesin lain seolah fungsi lokal. |
| **gRPC** | Framework RPC dari Google, berjalan di atas HTTP/2, default memakai protobuf. |
| **Service** | Kumpulan RPC di `.proto` (`service Greeter { ... }`). |
| **Unary** | RPC 1 request → 1 response. |
| **Streaming** | RPC yang salah satu atau kedua sisinya mengirim banyak pesan. |
| **Stub / client** | Kode client hasil generate yang memanggil RPC. |
| **ServiceDesc** | Struktur yang mendeskripsikan service dan handler method-nya untuk server gRPC. |
| **ClientConn** | "Channel" ke server: mengelola koneksi, resolver, load balancing. Buat sekali, pakai bersama. |
| **Codec** | Komponen yang mengubah pesan menjadi byte dan sebaliknya (default: proto). |
| **Interceptor** | Middleware gRPC, di sisi server atau client, untuk unary atau stream. |
| **Metadata** | Pasangan key-value yang dikirim sebagai header HTTP/2 (mirip header HTTP). |
| **HTTP/2** | Versi HTTP dengan banyak stream paralel di satu koneksi TCP, header terkompresi, dan frame biner. |
| **bufconn** | Listener di memori untuk test gRPC tanpa jaringan. |
| **Deadline** | Batas waktu absolut sebuah RPC, dibawa oleh `context`. |

### Cek pemahaman

**1.** Apa yang di-generate oleh `protoc-gen-go-grpc` dari sebuah `service`?

<details><summary>Jawaban</summary>

Interface server (`GreeterServer`), client (`GreeterClient` + `NewGreeterClient`), `ServiceDesc`, fungsi `RegisterGreeterServer`, dan struct `UnimplementedGreeterServer` untuk di-embed. Tipe pesannya di-generate oleh `protoc-gen-go`.

</details>

**2.** `rpc Upload(stream Chunk) returns (UploadResult);` termasuk jenis RPC apa?

<details><summary>Jawaban</summary>

Client streaming: klien mengirim banyak `Chunk`, server membalas satu `UploadResult` setelah klien selesai.

</details>

**3.** Kenapa memakai `grpc.NewClient` dan bukan `grpc.Dial`?

<details><summary>Jawaban</summary>

`grpc.Dial` sudah deprecated. `NewClient` memakai resolver default `dns` (seperti klien gRPC di bahasa lain), tidak melakukan I/O saat dibuat, dan mengabaikan opsi lama yang menyesatkan seperti `WithBlock`.

</details>

**4.** Interceptor server menerima `info.FullMethod`. Seperti apa isinya untuk `SayHello` di paket `lab`?

<details><summary>Jawaban</summary>

`/lab.Greeter/SayHello`, yaitu `/<paket>.<Service>/<Method>`. String yang sama juga menjadi path HTTP/2 request.

</details>

**5.** Kenapa contoh di atas membuat `ctx` dengan `context.WithTimeout` sebelum memanggil RPC?

<details><summary>Jawaban</summary>

Tanpa deadline, RPC bisa menunggu selamanya jika server lambat atau macet. Deadline juga dikirim ke server, sehingga server tahu kapan harus berhenti bekerja.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. gRPC di atas HTTP/2

Satu RPC = satu **HTTP/2 stream**. Satu koneksi TCP bisa membawa ratusan stream paralel (multiplexing), sehingga client tidak perlu connection pool seperti HTTP/1.1.

Request unary `SayHello` di kabel:

```
HEADERS (request)
  :method       POST
  :scheme       http
  :path         /lab.Greeter/SayHello        ← nama method
  :authority    bufnet
  content-type  application/grpc+proto       ← atau application/grpc+<codec>
  te            trailers
  grpc-timeout  998m                         ← deadline sisa, dari ctx
  authorization Bearer abc                   ← metadata kustom
DATA
  [0][00 00 00 06][0a 04 42 75 64 69]        ← 5 byte prefix + pesan protobuf

HEADERS (response)
  :status       200
  content-type  application/grpc+proto
DATA
  [0][00 00 00 0c][0a 0a 48 61 6c 6f ...]
HEADERS (trailers, END_STREAM)
  grpc-status   0                            ← status code RPC
  grpc-message  (kosong jika OK)
```

Poin penting:

- **Selalu POST**, path = nama method. Itu sebabnya load balancer HTTP/2 bisa me-routing per method.
- **HTTP status selalu 200** jika server gRPC menjawab. Status RPC yang sebenarnya ada di **trailer** `grpc-status`, yang dikirim *setelah* body. Proxy HTTP/1.1 yang tidak mendukung trailer akan merusak gRPC; inilah alasan gRPC-Web ada.
- Deadline dikirim sebagai header `grpc-timeout` (durasi relatif), lalu server mengubahnya kembali menjadi deadline di `ctx`.

### 1.1 Length-prefixed message: prefix 5 byte

Setiap pesan di dalam DATA frame diawali 5 byte:

```
┌──────────────┬───────────────────────────────┬──────────────────┐
│ compressed   │ length (uint32, big-endian)   │ message bytes    │
│ 1 byte (0/1) │ 4 byte                        │ length byte      │
└──────────────┴───────────────────────────────┴──────────────────┘
```

Kenapa perlu prefix padahal HTTP/2 sudah punya frame? Karena **batas frame HTTP/2 tidak sama dengan batas pesan**. Satu pesan 100 KB bisa terpecah ke beberapa DATA frame (default maksimal 16 KB per frame), dan beberapa pesan kecil di streaming bisa digabung dalam satu frame. Prefix panjang adalah satu-satunya cara penerima tahu di mana pesan berakhir. Ini prinsip yang sama dengan length-delimited di protobuf.

Panjang 4 byte memberi batas teoretis 4 GB, tapi grpc-go membatasi pesan masuk **4 MB** secara default (`grpc.MaxRecvMsgSize` di server, `grpc.MaxCallRecvMsgSize` di client). Lebih dari itu, RPC gagal dengan `ResourceExhausted`.

### 1.2 Codec dan content-subtype

`content-type: application/grpc+proto` berarti codec `proto`. Bagian setelah `+` disebut **content-subtype**. Server mencari codec di registry `encoding` berdasarkan nama ini. Kamu bisa mendaftarkan codec sendiri:

```go
type jsonCodec struct{}

func (jsonCodec) Marshal(v any) ([]byte, error)      { return json.Marshal(v) }
func (jsonCodec) Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }
func (jsonCodec) Name() string                       { return "grpclab-json" }

func init() { encoding.RegisterCodec(jsonCodec{}) }
```

Klien memilihnya dengan `grpc.CallContentSubtype("grpclab-json")` (per call, atau lewat `WithDefaultCallOptions`). Ada juga `grpc.ForceCodecV2` untuk memaksa codec tanpa registry, dan `grpc.ForceServerCodec` di server, tapi dokumentasi menyarankan registry + content-subtype.

Jika klien lupa memilih codec dan struct-nya bukan pesan protobuf, codec `proto` menolak:

```
rpc error: code = Internal desc = grpc: error while marshaling: proto: failed to marshal, message is *main.HelloRequest, want proto.Message
```

Di latihan topik ini kita memakai codec JSON supaya bisa menulis tipe pesan manual. Di proyek nyata, tetap pakai protobuf.

---

## 2. Kode hasil generate: ServiceDesc, MethodDesc, StreamDesc

Ini inti dari "tidak ada sihir". Server gRPC hanya mengenal satu struktur:

```go
type ServiceDesc struct {
    ServiceName string        // "lab.Greeter"
    HandlerType any           // (*GreeterServer)(nil), untuk cek tipe saat Register
    Methods     []MethodDesc  // RPC unary
    Streams     []StreamDesc  // RPC streaming (server, client, bidi)
    Metadata    any           // nama file .proto (untuk reflection)
}

type MethodDesc struct {
    MethodName string
    Handler    MethodHandler
}

type MethodHandler func(srv any, ctx context.Context, dec func(any) error,
    interceptor UnaryServerInterceptor) (any, error)

type StreamDesc struct {
    StreamName    string
    Handler       StreamHandler // func(srv any, stream ServerStream) error
    ServerStreams bool
    ClientStreams bool
}
```

### 2.1 Handler unary yang di-generate

```go
func _Greeter_SayHello_Handler(srv any, ctx context.Context, dec func(any) error,
    interceptor grpc.UnaryServerInterceptor) (any, error) {

    in := new(HelloRequest)
    if err := dec(in); err != nil {           // 1. decode body dengan codec
        return nil, err
    }
    if interceptor == nil {                   // 2. tanpa interceptor: panggil langsung
        return srv.(GreeterServer).SayHello(ctx, in)
    }
    info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/lab.Greeter/SayHello"}
    handler := func(ctx context.Context, req any) (any, error) {
        return srv.(GreeterServer).SayHello(ctx, req.(*HelloRequest))
    }
    return interceptor(ctx, in, info, handler) // 3. lewat rantai interceptor
}
```

Perhatikan: **interceptor unary dijalankan setelah request di-decode**. Interceptor menerima `req` yang sudah berupa struct. Untuk stream, tidak ada decode di awal; handler stream sendiri yang memanggil `RecvMsg`.

### 2.2 Alur di server

```
koneksi TCP ─► HTTP/2 stream baru ─► baca :path "/lab.Greeter/SayHello"
                                       │
             map[service]→ServiceDesc ◄┘ cari "lab.Greeter", method "SayHello"
                                       │
                 MethodDesc.Handler(srv, ctx, dec, chainInterceptor)
                                       │
                    interceptor 1 → interceptor 2 → ... → SayHello(ctx, req)
                                       │
                encode response + tulis trailer grpc-status
```

`RegisterService` memeriksa bahwa implementasimu memenuhi `HandlerType`. Jika tidak, grpc-go memanggil `logger.Fatalf`, yang menghentikan proses. Itu sebabnya generated code memakai interface yang di-embed `UnimplementedGreeterServer`: menambah method baru di `.proto` tidak membuat server lama gagal compile, method baru itu otomatis membalas `Unimplemented`.

### 2.3 Sisi client

```go
func (c *greeterClient) SayHello(ctx context.Context, in *HelloRequest, opts ...grpc.CallOption) (*HelloReply, error) {
    out := new(HelloReply)
    err := c.cc.Invoke(ctx, "/lab.Greeter/SayHello", in, out, opts...)
    if err != nil {
        return nil, err
    }
    return out, nil
}
```

Untuk streaming, client generate memanggil `c.cc.NewStream(ctx, &Desc.Streams[i], "/lab.Calculator/Range", opts...)` dan membungkus hasilnya dengan tipe generic seperti `grpc.GenericClientStream[Req, Res]`. Lihat `pendukung.go` di latihan untuk contoh lengkap.

---

## 3. Streaming dengan benar

Sejak grpc-go 1.64, kode generate memakai tipe generic:

| Jenis | Server menerima | Client mendapat |
|---|---|---|
| Server streaming | `grpc.ServerStreamingServer[Res]` (`Send`) | `grpc.ServerStreamingClient[Res]` (`Recv`) |
| Client streaming | `grpc.ClientStreamingServer[Req, Res]` (`Recv`, `SendAndClose`) | `grpc.ClientStreamingClient[Req, Res]` (`Send`, `CloseAndRecv`) |
| Bidi | `grpc.BidiStreamingServer[Req, Res]` (`Recv`, `Send`) | `grpc.BidiStreamingClient[Req, Res]` (`Send`, `Recv`, `CloseSend`) |

### 3.1 Server streaming

```go
func (Calculator) Range(req *RangeRequest, stream grpc.ServerStreamingServer[Number]) error {
    for v := req.From; v <= req.To; v++ {
        if err := stream.Context().Err(); err != nil {
            return err // klien pergi, berhenti bekerja
        }
        if err := stream.Send(&Number{Value: v}); err != nil {
            return err
        }
    }
    return nil // → trailer grpc-status 0, klien menerima io.EOF
}
```

Di klien:

```go
st, err := client.Range(ctx, &RangeRequest{From: 1, To: 5})
if err != nil { return err }
for {
    n, err := st.Recv()
    if err == io.EOF {
        break // stream selesai dengan sukses
    }
    if err != nil {
        return err // status error dari server, atau ctx habis
    }
    use(n)
}
```

`io.EOF` dari `Recv` berarti **sukses**. Error lain adalah status RPC. Jebakan umum: menganggap semua error sebagai akhir stream, lalu menelan error yang sebenarnya.

### 3.2 Client streaming

```go
func (Calculator) Sum(stream grpc.ClientStreamingServer[Number, SumReply]) error {
    var r SumReply
    for {
        n, err := stream.Recv()
        if err == io.EOF {               // klien memanggil CloseSend
            return stream.SendAndClose(&r)
        }
        if err != nil {
            return err
        }
        r.Total += n.Value
        r.Count++
    }
}
```

Jika server mengembalikan `nil` tanpa `SendAndClose`, klien mendapat `Internal: cardinality violation: received no response message from non-server-streaming RPC`. Di klien, `CloseAndRecv()` sekaligus menutup pengiriman dan menunggu balasan.

Jebakan: jika `Send` di klien mengembalikan `io.EOF`, artinya server sudah mengakhiri stream (biasanya dengan error). Error yang sebenarnya hanya bisa dibaca lewat `CloseAndRecv()` (atau `RecvMsg`), bukan dari `Send`.

### 3.3 Bidirectional streaming

Kedua arah independen. Pola umum di klien: **satu goroutine mengirim, goroutine utama menerima**.

```go
st, err := client.RunningTotal(ctx)
if err != nil { return err }

go func() {
    for _, v := range nums {
        if err := st.Send(&Number{Value: v}); err != nil {
            return // error asli akan muncul di Recv
        }
    }
    st.CloseSend() // "saya selesai mengirim", server mendapat io.EOF
}()

for {
    n, err := st.Recv()
    if err == io.EOF {
        break
    }
    if err != nil {
        return err
    }
    results = append(results, n.Value)
}
```

Kenapa tidak "kirim semua dulu, baru terima"? Karena HTTP/2 punya **flow control**. Jika server membalas setiap pesan dan klien tidak membaca, buffer penerima klien penuh, server macet di `Send`, berhenti membaca, buffer server penuh, dan klien macet di `Send`. Deadlock. Dengan data kecil semuanya tampak bekerja, lalu macet di production saat data besar.

Aturan konkurensi stream di grpc-go:

- Aman: **satu goroutine `Send` + satu goroutine `Recv` bersamaan** pada stream yang sama.
- **Tidak aman**: dua goroutine memanggil `Send` (atau dua `Recv`) bersamaan pada stream yang sama.
- `CloseSend` tidak boleh dipanggil bersamaan dengan `Send`.

### 3.4 Kapan stream benar-benar selesai

Di server, stream selesai saat handler **return**. Return value menjadi status. Goroutine yang masih memakai `stream` setelah handler return adalah bug: `Send` akan gagal, dan bisa terjadi data race.

Di klien, sumber daya stream dilepas jika salah satu terjadi: `Recv` mengembalikan error (termasuk `io.EOF`), atau `ctx` dibatalkan. **Jika kamu berhenti membaca di tengah jalan tanpa membatalkan ctx, goroutine dan stream bocor.** Pola aman: `ctx, cancel := context.WithCancel(ctx); defer cancel()` di setiap fungsi yang membuka stream.

---

## 4. Interceptor

### 4.1 Empat jenis

```go
// server
type UnaryServerInterceptor func(ctx context.Context, req any, info *UnaryServerInfo, handler UnaryHandler) (any, error)
type StreamServerInterceptor func(srv any, ss ServerStream, info *StreamServerInfo, handler StreamHandler) error

// client
type UnaryClientInterceptor func(ctx context.Context, method string, req, reply any, cc *ClientConn, invoker UnaryInvoker, opts ...CallOption) error
type StreamClientInterceptor func(ctx context.Context, desc *StreamDesc, cc *ClientConn, method string, streamer Streamer, opts ...CallOption) (ClientStream, error)
```

Pasang dengan `grpc.ChainUnaryInterceptor(a, b, c)` dan `grpc.ChainStreamInterceptor(...)` di server, atau `grpc.WithChainUnaryInterceptor(...)` di client. **Yang pertama adalah lapisan terluar**: `a` melihat request paling awal dan response paling akhir. `grpc.UnaryInterceptor(x)` hanya boleh dipasang sekali; memasangnya dua kali membuat `grpc.NewServer` panic ("The unary server interceptor was already set and may not be reset."), jadi pakai versi `Chain` untuk lebih dari satu.

Urutan yang umum di server:

```
recovery → tracing/metrics → logging → auth → validasi → handler
```

Recovery di paling luar supaya panic di interceptor lain pun tertangkap. Logging sebelum auth supaya request yang ditolak tetap tercatat.

### 4.2 Recovery

Panic di handler gRPC **tidak** di-recover oleh grpc-go. Satu request yang memicu nil pointer dereference akan membunuh seluruh proses server, termasuk semua request lain yang sedang berjalan. Ini berbeda dari `net/http`, yang me-recover panic per request.

```go
func RecoveryUnary() grpc.UnaryServerInterceptor {
    return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (resp any, err error) {
        defer func() {
            if p := recover(); p != nil {
                log.Printf("panic di %s: %v\n%s", info.FullMethod, p, debug.Stack())
                resp, err = nil, status.Errorf(codes.Internal, "internal error")
            }
        }()
        return h(ctx, req)
    }
}
```

Named return `(resp any, err error)` wajib, karena hanya dengan itu `defer` bisa mengubah nilai yang dikembalikan. Di production, jangan kirim isi panic ke klien (bisa membocorkan detail internal); catat di log, kirim pesan generik. (Di latihan, pesan berisi isi panic supaya mudah dites.)

Recovery di interceptor **tidak** menangkap panic di goroutine yang dibuat handler. Goroutine itu butuh `recover` sendiri.

### 4.3 Auth dengan metadata

Token dikirim lewat metadata (header HTTP/2). Di server:

```go
md, _ := metadata.FromIncomingContext(ctx)
vals := md.Get("authorization") // key selalu huruf kecil
if len(vals) == 0 || vals[0] != "Bearer "+token {
    return nil, status.Error(codes.Unauthenticated, "token tidak valid")
}
```

Di client, interceptor menambahkan metadata ke setiap panggilan:

```go
func BearerToken(token string) grpc.UnaryClientInterceptor {
    return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn,
        invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
        ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
        return invoker(ctx, method, req, reply, cc, opts...)
    }
}
```

`AppendToOutgoingContext` **menambah**, tidak mengganti metadata yang sudah ada. `metadata.NewOutgoingContext` mengganti seluruhnya, sehingga bisa menghapus `x-request-id` yang dipasang lapisan lain. Alternatif idiomatik untuk token: `grpc.WithPerRPCCredentials` dengan implementasi `credentials.PerRPCCredentials`, yang juga bisa memaksa hanya dikirim lewat TLS.

Bandingkan token dengan `crypto/subtle.ConstantTimeCompare` supaya tidak bocor lewat timing. Dan kecualikan method health check (`/grpc.health.v1.Health/`), karena load balancer dan Kubernetes memanggilnya tanpa token.

### 4.4 Interceptor stream dan wrapper ServerStream

Interceptor stream tidak melihat pesan secara langsung. Ia hanya mendapat `ServerStream`. Untuk mengamati atau mengubah pesan, **bungkus** stream-nya:

```go
type countingStream struct {
    grpc.ServerStream // embed: semua method lain diteruskan
    recv, sent int
}

func (s *countingStream) RecvMsg(m any) error {
    err := s.ServerStream.RecvMsg(m)
    if err == nil {
        s.recv++
    }
    return err
}
```

Lalu teruskan wrapper ke handler: `handler(srv, &countingStream{ServerStream: ss})`. Pola yang sama dipakai untuk mengganti `Context()` (misalnya menyisipkan user hasil auth ke ctx): override method `Context()` di wrapper.

Kenapa hitungan di wrapper aman tanpa mutex? Karena aturan konkurensi stream: paling banyak satu goroutine `RecvMsg` dan satu goroutine `SendMsg`. `recv` hanya disentuh oleh pemanggil `RecvMsg`, `sent` hanya oleh pemanggil `SendMsg`. Pembacaan setelah handler return terjadi setelah keduanya selesai.

### 4.5 Ekosistem

Jangan menulis semuanya sendiri. `github.com/grpc-ecosystem/go-grpc-middleware/v2` menyediakan interceptor logging, recovery, auth, retry, rate limit, dan validator. `go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc` menyediakan tracing dan metrics (sebagai `stats.Handler`, bukan interceptor, sejak versi baru). Tapi pahami cara kerjanya, karena kamu akan men-debug-nya.

---

## 5. ClientConn: buat sekali, pakai bersama

`*grpc.ClientConn` adalah objek berat: ia mengelola resolver (DNS), satu atau lebih koneksi HTTP/2, load balancer, dan state reconnect. Ia aman dipakai banyak goroutine.

**Bug production klasik:**

```go
func (h *Handler) GetUser(w http.ResponseWriter, r *http.Request) {
    cc, _ := grpc.NewClient(h.userSvcAddr, ...) // per request!
    defer cc.Close()
    ...
}
```

Setiap request membuka koneksi TCP + TLS handshake baru, tidak ada multiplexing, dan di bawah beban server kehabisan file descriptor. Buat `ClientConn` sekali saat startup, simpan di struct, `Close()` saat shutdown.

### 5.1 Target dan resolver

| Target | Arti |
|---|---|
| `"user-svc:50051"` | Resolver default `dns`: resolve nama, bisa dapat banyak IP. |
| `"dns:///user-svc.prod.svc.cluster.local:50051"` | Eksplisit DNS. |
| `"passthrough:///bufnet"` | Tanpa resolve: alamat diteruskan apa adanya ke dialer. |
| `"unix:///tmp/app.sock"` | Unix domain socket. |

`NewClient` memakai `dns` sebagai default (berbeda dari `Dial` lama yang memakai `passthrough`). Jika kamu memberi alamat palsu seperti `"bufnet"` ke `NewClient`, resolver DNS akan gagal:

```
rpc error: code = Unavailable desc = name resolver error: produced zero addresses
```

Itu sebabnya test bufconn memakai `passthrough:///bufnet`.

### 5.2 Load balancing

Default policy adalah `pick_first`: satu koneksi ke alamat pertama yang berhasil. Di Kubernetes dengan Service biasa (ClusterIP), semua request dari satu klien akan menempel ke **satu pod** selamanya, karena koneksi HTTP/2 berumur panjang. Solusinya: headless service + `round_robin` lewat service config (`{"loadBalancingConfig":[{"round_robin":{}}]}`), atau service mesh/proxy L7 (Envoy, Linkerd) yang memahami HTTP/2.

---

## 6. Keepalive

Koneksi HTTP/2 berumur panjang bisa mati diam-diam: NAT gateway atau load balancer membuang koneksi idle (AWS NLB: 350 detik), dan klien baru tahu saat RPC berikutnya timeout. **Keepalive** mengirim HTTP/2 PING secara berkala.

```go
// client
grpc.WithKeepaliveParams(keepalive.ClientParameters{
    Time:                30 * time.Second, // ping jika idle selama ini (minimal 10s)
    Timeout:             10 * time.Second, // tunggu ACK ping, lalu anggap koneksi mati
    PermitWithoutStream: true,             // ping juga saat tidak ada RPC aktif
})

// server: WAJIB mengizinkan frekuensi ping klien
grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
    MinTime:             20 * time.Second, // default 5 menit!
    PermitWithoutStream: true,
})
grpc.KeepaliveParams(keepalive.ServerParameters{
    MaxConnectionAge:      30 * time.Minute, // paksa reconnect berkala → beban tersebar ulang
    MaxConnectionAgeGrace: 10 * time.Second,
})
```

Jebakan: klien yang ping lebih sering dari `MinTime` server akan diputus dengan GOAWAY `too_many_pings`. Konfigurasi keepalive klien dan server harus disepakati. `MaxConnectionAge` di server adalah trik sederhana untuk masalah "semua request menempel ke satu pod" di atas: koneksi diputus berkala, klien reconnect, dan DNS bisa memberi pod lain.

---

## 7. Shutdown, reflection, dan grpcurl

### 7.1 Graceful shutdown

```go
go func() {
    <-ctx.Done() // SIGTERM
    stopped := make(chan struct{})
    go func() { s.GracefulStop(); close(stopped) }()
    select {
    case <-stopped:
    case <-time.After(20 * time.Second):
        s.Stop() // paksa, jika ada stream yang tidak pernah selesai
    }
}()
```

`GracefulStop` berhenti menerima koneksi baru dan menunggu semua RPC selesai. Stream yang berumur panjang (langganan notifikasi) **tidak akan pernah selesai** sendiri, sehingga `GracefulStop` menunggu selamanya. Selalu beri batas waktu, lalu `Stop()`.

### 7.2 Reflection dan grpcurl

Karena payload biner, kamu tidak bisa `curl` server gRPC begitu saja. **Server reflection** adalah service khusus yang memberi tahu klien daftar service dan schema-nya:

```go
import "google.golang.org/grpc/reflection"

reflection.Register(s) // daftarkan setelah semua service
```

Lalu dari terminal:

```bash
grpcurl -plaintext localhost:50051 list
grpcurl -plaintext localhost:50051 describe lab.Greeter
grpcurl -plaintext -d '{"name":"Budi"}' localhost:50051 lab.Greeter/SayHello
```

`grpcurl` memakai reflection untuk mengubah JSON yang kamu ketik menjadi protobuf. Alternatif: `buf curl`, Postman, Evans. Tanpa reflection, berikan file `.proto` dengan `-proto greeter.proto`.

Reflection membuka seluruh schema API. Aktifkan di lingkungan internal/dev; pertimbangkan untuk mematikannya di API yang menghadap publik.

---

## 8. Jebakan production

- **Panic membunuh server.** Pasang recovery interceptor (unary **dan** stream).
- **ClientConn per request.** Buat sekali, bagi pakai.
- **Tanpa deadline.** Setiap RPC keluar harus punya timeout.
- **Stream bocor.** Berhenti membaca tanpa `cancel()` → goroutine dan stream HTTP/2 tertahan.
- **Kirim-semua-lalu-terima di bidi.** Deadlock karena flow control saat data besar.
- **Dua goroutine `Send` di stream yang sama.** Data race; pakai satu goroutine pengirim + channel.
- **Pesan > 4 MB.** `ResourceExhausted`. Pecah jadi stream, atau naikkan batas secara sadar.
- **`pick_first` di Kubernetes.** Beban tidak tersebar; pakai `round_robin` + headless service atau `MaxConnectionAge`.
- **Lupa embed `UnimplementedXxxServer`.** Server berhenti compile saat `.proto` menambah method.
- **Proxy HTTP/1.1 di tengah.** Trailer hilang, klien mendapat error aneh. Pastikan jalur end-to-end HTTP/2.

---

## 9. Checklist best practice

1. `grpc.NewClient` sekali per target, simpan di struct, `Close()` saat shutdown.
2. Setiap RPC: `ctx` dengan deadline.
3. Server: `ChainUnaryInterceptor` + `ChainStreamInterceptor` dengan recovery paling luar.
4. Embed `UnimplementedXxxServer` di implementasi server.
5. Streaming: tangani `io.EOF` sebagai sukses, cek `stream.Context()` di loop panjang, `defer cancel()` di klien.
6. Bidi: satu goroutine kirim, satu goroutine terima.
7. Keepalive klien dan server disepakati; `MaxConnectionAge` untuk menyebar beban.
8. `GracefulStop` dengan batas waktu.
9. Test dengan `bufconn`, bukan port sungguhan.
10. Reflection hanya di lingkungan yang aman.

---

## Ringkasan

- gRPC = RPC bertipe di atas HTTP/2. Satu RPC = satu stream, path `/paket.Service/Method`, selalu POST.
- Setiap pesan diawali prefix 5 byte: flag kompresi + panjang uint32 big-endian. Status RPC ada di trailer `grpc-status`.
- Kode generate hanyalah `ServiceDesc` (Methods untuk unary, Streams untuk streaming) + client yang memanggil `Invoke`/`NewStream`.
- Empat jenis RPC: unary, server streaming, client streaming, bidi. `io.EOF` dari `Recv` = sukses.
- Interceptor = middleware. Chain: yang pertama paling luar. Recovery wajib karena panic membunuh proses.
- `ClientConn` berat dan thread-safe: buat sekali. `NewClient` (bukan `Dial`), resolver default `dns`.
- Keepalive mencegah koneksi mati diam-diam; server harus mengizinkan frekuensi ping klien.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

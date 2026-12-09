# Latihan: gRPC: Unary, Streaming & Interceptor

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/15-grpc/02-grpc/`.

**File pendukung:** `pendukung.go` berisi tipe pesan, codec JSON (`CodecName`), serta `CalculatorServiceDesc` dan `CalculatorClient` yang biasanya di-generate oleh `protoc-gen-go-grpc`. **Jangan ubah file itu**, tapi baca isinya: Soal 2 memintamu menulis kode serupa untuk service lain. Tidak ada `protoc` yang perlu dijalankan.

**Tanpa jaringan:** semua test memakai `bufconn` (listener di memori). Setiap RPC di test punya deadline, dan setiap fungsi yang kamu tulis dijalankan dengan batas waktu, jadi kode yang macet akan gagal dengan pesan "macet?", bukan menggantung.

**Mulai dari sini:** dua soal **Pemanasan** melatih framing 5 byte (materi Pendalaman 1.1, tapi cukup dengan Dasar + deskripsi di soal). Soal 1–2 memakai bagian 🌱 Dasar dan Pendalaman 2, Soal 3–6 memakai Pendalaman 3–4.

---

## Pemanasan 1 — EncodeFrame ⭐

**Test:** `TestPemanasan01EncodeFrame`

Bungkus satu pesan dengan prefix gRPC: 1 byte flag kompresi (`0`) + 4 byte panjang **big-endian**.

```go
EncodeFrame([]byte("hi"))  // [00 00 00 00 02 68 69]
EncodeFrame(nil)           // [00 00 00 00 00]
EncodeFrame(300 byte)      // [00 00 00 01 2c ...]   (300 = 0x012c)
```

<details><summary>Petunjuk</summary>

`binary.BigEndian.PutUint32(b[1:5], uint32(len(msg)))`. Alokasikan sekali dengan `make([]byte, 5, 5+len(msg))`, lalu `append`.

</details>

---

## Pemanasan 2 — DecodeFrames ⭐

**Test:** `TestPemanasan02DecodeFrames`

Kebalikannya: pecah gabungan beberapa frame menjadi daftar pesan.

```go
DecodeFrames([]byte{0,0,0,0,2,'h','i', 0,0,0,0,0, 1,0,0,0,3,'a','b','c'})
// ["hi", "", "abc"]   ← pesan 0 byte tetap dihitung; flag 1 (compressed) diterima
DecodeFrames(nil)                    // nil, nil
DecodeFrames([]byte{0, 0, 0})        // nil, ErrBadFrame (header terpotong)
DecodeFrames([]byte{0,0,0,0,5,'a'})  // nil, ErrBadFrame (panjang > data)
DecodeFrames([]byte{2,0,0,0,1,'a'})  // nil, ErrBadFrame (flag tidak sah)
```

Error harus memenuhi `errors.Is(err, ErrBadFrame)`. Boleh dibungkus dengan `fmt.Errorf("%w: ...", ErrBadFrame)`.

<details><summary>Petunjuk</summary>

Loop selama `len(b) > 0`: cek `len(b) >= 5`, cek flag, baca panjang `n`, cek `n <= len(b)-5` (bandingkan sebagai `uint64` supaya aman di semua arsitektur), ambil `b[5:5+n]`, lalu `b = b[5+n:]`. Untuk pesan kosong, `b[5:5]` menghasilkan slice kosong non-nil.

</details>

---

## Soal 1 — Dial lewat bufconn ⭐

**Test:** `TestSoal01Dial`

Tulis fungsi pembuat koneksi yang akan kamu pakai di semua test gRPC:

- `grpc.NewClient("passthrough:///bufnet", ...)` (bukan `grpc.Dial`).
- `grpc.WithContextDialer` yang memanggil `lis.DialContext(ctx)`.
- `grpc.WithTransportCredentials(insecure.NewCredentials())`.
- `grpc.WithDefaultCallOptions(grpc.CallContentSubtype(CodecName))`, supaya semua panggilan memakai codec JSON.
- `opts` tambahan dari pemanggil dipasang juga.

Test memanggil service echo lewat koneksimu dan memeriksa bahwa server menerima `content-type: application/grpc+grpclab-json`, serta bahwa interceptor yang dioper lewat `opts` benar-benar dipanggil.

<details><summary>Petunjuk</summary>

Kenapa `passthrough:///`? `NewClient` memakai resolver DNS secara default, dan `"bufnet"` bukan nama host. Lihat materi bagian 5.1. Susun opsi dasar dalam slice, lalu `append(base, opts...)`.

</details>

---

## Soal 2 — ServiceDesc manual untuk Greeter ⭐⭐

**Test:** `TestSoal02Greeter`

Tiga bagian:

1. `Greeter.SayHello`: `"Halo, Ani!"`, atau `"Halo, teman!"` untuk nama kosong.
2. `GreeterServiceDesc()`: tulis ServiceDesc yang biasanya di-generate. `ServiceName: "lab.Greeter"`, `HandlerType: (*GreeterServer)(nil)`, satu `MethodDesc{MethodName: "SayHello", Handler: ...}`. Handler harus men-decode `HelloRequest` dengan `dec`, lalu memanggil `SayHello` **lewat interceptor** jika ada (dengan `FullMethod` `"/lab.Greeter/SayHello"`), atau langsung jika `interceptor == nil`.
3. `SayHello(ctx, cc, name)` sisi client: `cc.Invoke(ctx, "/lab.Greeter/SayHello", req, reply)`.

Test memasang interceptor di server dan memastikan interceptor itu melihat setiap panggilan.

> Catatan: `RegisterService` menghentikan proses (`Fatalf`) jika `HandlerType` tidak cocok. Test memvalidasi ServiceDesc-mu dulu sebelum mendaftarkannya, jadi kesalahan di sini muncul sebagai test gagal biasa.

<details><summary>Petunjuk</summary>

Contek `_Calculator_*_Handler` di `pendukung.go` dan materi bagian 2.1. Kerangka handler unary: `in := new(HelloRequest)` → `dec(in)` → `if interceptor == nil { return srv.(GreeterServer).SayHello(ctx, in) }` → buat `info` dan closure `handler` → `return interceptor(ctx, in, info, handler)`.

</details>

---

## Soal 3 — Server streaming: Range ⭐⭐

**Test:** `TestSoal03Range`

- `Calculator.Range`: kirim `Number` untuk setiap nilai `From..To` inklusif. `From > To` → tidak mengirim apa pun, return nil.
- Range harus **berhenti** ketika klien membatalkan. Test meminta `1..2^40`, membaca 3 pesan, lalu cancel; handler harus return error dalam 3 detik.
- `CollectRange` (client): kumpulkan semua nilai sampai `io.EOF`. Error lain (misalnya `InvalidArgument` dari server) dikembalikan.

```go
CollectRange(ctx, client, 1, 4)  // [1 2 3 4], nil
CollectRange(ctx, client, -1, 4) // nil, rpc error: code = InvalidArgument ...  (server palsu milik test)
```

<details><summary>Petunjuk</summary>

Di server, cek `stream.Context().Err()` di setiap iterasi. `Send` juga akan gagal setelah klien pergi, tapi cek ctx membuat niatmu jelas dan berhenti lebih cepat. Di client, `io.EOF` berarti sukses: jangan kembalikan sebagai error.

</details>

---

## Soal 4 — Client streaming & bidi ⭐⭐⭐

**Test:** `TestSoal04ClientAndBidiStreaming`

Server:

- `Calculator.Sum`: `Recv` sampai `io.EOF`, lalu `SendAndClose(&SumReply{Total, Count})`. Untuk 0 pesan: `{0, 0}`.
- `Calculator.RunningTotal`: untuk **setiap** `Number` yang diterima, langsung kirim total kumulatif. Return nil saat `io.EOF`.

Test RunningTotal berjalan **lockstep** (kirim satu, tunggu satu balasan). Server yang menunggu semua input dulu akan timeout.

```
klien kirim:  1    2    3    4    -5
server balas: 1    3    6    10   5
```

Client:

- `SumAll(ctx, c, nums)`: kirim semua, lalu `CloseAndRecv`.
- `RunningTotals(ctx, c, nums)`: goroutine pengirim (lalu `CloseSend`) + loop penerima di goroutine utama. Test mengirim 500 angka.

<details><summary>Petunjuk</summary>

- Jika `Send` di klien gagal, jangan langsung return error-nya: error yang sebenarnya (status dari server) didapat dari `CloseAndRecv()` atau `Recv()`. Lihat materi 3.2.
- `RunningTotals`: buat `ctx, cancel := context.WithCancel(ctx); defer cancel()` supaya jika penerima berhenti karena error, goroutine pengirim dan stream ikut dibereskan.
- Satu goroutine `Send` + satu goroutine `Recv` pada stream yang sama itu aman. Dua goroutine `Send` tidak.

</details>

---

## Soal 5 — Interceptor unary: recovery, auth, token klien ⭐⭐

**Test:** `TestSoal05UnaryInterceptor`

- `RecoveryUnary()`: panic di handler → `(nil, status codes.Internal "panic: <nilai>")`. Tanpa panic, hasil handler diteruskan apa adanya.
- `AuthUnary(token)`: metadata `authorization` harus **tepat** `"Bearer " + token`. Jika tidak → `codes.Unauthenticated`, dan handler **tidak** dipanggil. Method berawalan `/grpc.health.v1.Health/` selalu lolos.
- `BearerToken(token)`: interceptor **client** yang menambahkan `authorization: Bearer <token>`, tanpa menghapus metadata lain yang sudah ada di ctx (test mengirim `x-request-id` juga).

Test integrasi memasang `grpc.ChainUnaryInterceptor(RecoveryUnary(), AuthUnary("s3cret"))` dan memastikan server tetap hidup setelah handler panic.

<details><summary>Petunjuk</summary>

- Recovery butuh **named return** `(resp any, err error)` supaya `defer` + `recover()` bisa mengubah nilai kembalian. Pakai `status.Errorf(codes.Internal, "panic: %v", p)`.
- Auth: `metadata.FromIncomingContext(ctx)` lalu `md.Get("authorization")`. Bonus: bandingkan dengan `subtle.ConstantTimeCompare`.
- Client: `metadata.AppendToOutgoingContext` (menambah), bukan `NewOutgoingContext` (mengganti).

</details>

---

## Soal 6 — Interceptor stream: auth & penghitung pesan ⭐⭐⭐

**Test:** `TestSoal06StreamInterceptor`

- `AuthStream(token)`: aturan sama dengan `AuthUnary`, tapi metadata dibaca dari `ss.Context()`.
- `CountingStream(report)`: bungkus `ServerStream` untuk menghitung `RecvMsg` dan `SendMsg` yang **berhasil**. Setelah handler selesai, panggil `report(info.FullMethod, recv, sent)` tepat sekali, lalu kembalikan error handler.

```
Range 1..4         → report("/lab.Calculator/Range", 1, 4)          (1 = pesan request)
RunningTotal ×3    → report("/lab.Calculator/RunningTotal", 3, 3)   (io.EOF terakhir tidak dihitung)
```

Server test memakai `grpc.ChainStreamInterceptor(AuthStream("tok"), CountingStream(...))`.

<details><summary>Petunjuk</summary>

Buat struct yang meng-embed `grpc.ServerStream` dan override `RecvMsg`/`SendMsg` (lihat materi 4.4). Kenapa request pada server streaming ikut terhitung `recv = 1`? Karena handler hasil generate (`_Calculator_Range_Handler` di `pendukung.go`) memanggil `stream.RecvMsg` pada stream yang sudah kamu bungkus.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan `RecoveryStream()` dan uji dengan handler stream yang panic.
2. Tulis interceptor stream yang menyisipkan user ID hasil auth ke `Context()` (override method `Context` di wrapper), lalu baca di handler.
3. Ubah `RunningTotals` menjadi "kirim semua dulu baru terima", lalu cari jumlah pesan (dengan payload besar) yang membuatnya macet karena flow control.

# Status Code, Deadline & Metadata

Dua topik sebelumnya membahas bagaimana pesan dikirim. Topik ini membahas hal-hal yang membuat sistem gRPC **bisa dioperasikan**: bagaimana error dilaporkan (status code), bagaimana batas waktu mengalir dari klien sampai service paling belakang (deadline), bagaimana data "di luar pesan" seperti request ID dan token ikut terbawa (metadata), dan kapan sebuah panggilan boleh diulang (retry). Di HTTP kamu terbiasa dengan status 404/500, header, dan timeout. gRPC punya padanan untuk semuanya, dengan aturan yang lebih ketat dan beberapa jebakan khas.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Mengembalikan dan membaca error gRPC dengan `status.Error`, `status.Code`, dan `status.FromError`.
- **(Dasar)** Memilih status code yang tepat untuk kasus umum (tidak ditemukan, input salah, belum login).
- **(Dasar)** Memberi deadline pada setiap panggilan dan mengirim/membaca metadata sederhana.
- Memetakan error domain ke status code di batas handler tanpa membocorkan detail internal.
- Menjelaskan bagaimana deadline dan cancellation menjalar lintas service, dan merancang budget waktu.
- Memakai header dan trailer, termasuk saat RPC gagal.
- Menentukan kapan retry aman (idempotensi), mengonfigurasi retry policy, dan menghindari retry storm.
- Menjelaskan health check protocol gRPC.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: kurir dengan formulir status

Bayangkan kurir pengiriman. Setiap paket kembali dengan **formulir status** berisi satu kode dari daftar resmi ("TERKIRIM", "ALAMAT TIDAK DITEMUKAN", "PENERIMA MENOLAK", "GUDANG TUTUP, COBA LAGI BESOK") ditambah catatan singkat. Pengirim tidak perlu membaca catatannya untuk tahu harus berbuat apa: kode "GUDANG TUTUP" berarti kirim ulang nanti, "ALAMAT TIDAK DITEMUKAN" berarti jangan kirim ulang.

Paket juga punya **batas waktu** tertulis di label ("harus sampai sebelum 15:00"). Setiap kurir di rantai pengiriman membaca label yang sama, jadi tidak ada yang membuang waktu mengantar paket yang sudah terlambat.

Dan di luar paket ada **stiker** (nomor resi, tanda "fragile") yang dibaca semua orang di jalan tanpa membuka isinya.

Di gRPC: formulir status = **status code + message**, label batas waktu = **deadline**, stiker = **metadata**.

### Status code: 17 kode resmi

Setiap RPC gRPC berakhir dengan satu status code. `OK` berarti sukses. Yang paling sering kamu pakai:

| Code | Kapan | Padanan HTTP |
|---|---|---|
| `OK` | Sukses | 200 |
| `InvalidArgument` | Input salah format/tidak valid, apa pun state server | 400 |
| `NotFound` | Resource tidak ada | 404 |
| `AlreadyExists` | Membuat sesuatu yang sudah ada | 409 |
| `PermissionDenied` | Sudah login, tapi tidak boleh | 403 |
| `Unauthenticated` | Belum login / token tidak valid | 401 |
| `FailedPrecondition` | Input benar, tapi state sistem tidak memungkinkan (saldo kurang, order sudah dikirim) | 400 |
| `ResourceExhausted` | Kena rate limit / kuota habis | 429 |
| `Unavailable` | Service sementara tidak bisa melayani; boleh dicoba lagi | 503 |
| `DeadlineExceeded` | Waktu habis | 504 |
| `Canceled` | Pemanggil membatalkan | 499 |
| `Internal` | Bug atau invariant rusak di server | 500 |
| `Unimplemented` | Method tidak ada/tidak didukung | 501 |
| `Unknown` | Error yang bukan status gRPC | 500 |

Sisanya (`Aborted`, `OutOfRange`, `DataLoss`) dibahas di Pendalaman.

### Mengembalikan dan membaca status

Server:

```go
func (s *UserServer) GetUser(ctx context.Context, req *pb.GetUserRequest) (*pb.User, error) {
    u, err := s.repo.Find(ctx, req.Id)
    if errors.Is(err, repo.ErrNotFound) {
        return nil, status.Error(codes.NotFound, "user 42 tidak ditemukan")
    }
    ...
}
```

Klien:

```go
err := status.Error(codes.NotFound, "user 42 tidak ditemukan") // anggap ini dari RPC
fmt.Println(err)
fmt.Println(status.Code(err), status.Convert(err).Message())
```

Output:

```
rpc error: code = NotFound desc = user 42 tidak ditemukan
NotFound user 42 tidak ditemukan
```

- `status.Error(code, msg)` / `status.Errorf(code, format, ...)`: membuat error status.
- `status.Code(err)`: ambil code-nya. **Selalu bandingkan code, jangan string error.**
- `status.Convert(err)` / `status.FromError(err)`: ambil objek `*Status` (code, message, details).

Apa yang terjadi jika handler mengembalikan error biasa?

```go
fmt.Println(status.Code(errors.New("boom")), status.Code(nil))
```

Output:

```
Unknown OK
```

Error biasa sampai ke klien sebagai `Unknown`, beserta teks error-nya, yang bisa saja berisi detail internal (nama tabel, query SQL). Jadi di batas handler, **selalu ubah error menjadi status yang disengaja**.

### Deadline: setiap panggilan butuh batas waktu

```go
ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
defer cancel()
resp, err := client.GetUser(ctx, req)
if status.Code(err) == codes.DeadlineExceeded {
    // lambat: tampilkan pesan, atau pakai cache
}
```

gRPC **mengirim deadline ke server**. Server menerimanya di `ctx`:

```go
dl, ok := ctx.Deadline() // ok == true, dl ≈ 2 detik dari saat klien memanggil
```

Output dari contoh yang dijalankan (klien memberi timeout 2 detik):

```
server: punya deadline=true sisa≈2s, grpc-timeout di metadata=[]
```

Header `grpc-timeout` diubah grpc-go menjadi deadline di `ctx`; ia tidak muncul di metadata yang bisa dibaca handler.

Jika deadline sudah lewat sebelum panggilan dimulai, atau ctx sudah dibatalkan, RPC langsung gagal:

```
rpc error: code = DeadlineExceeded desc = context deadline exceeded
rpc error: code = Canceled desc = context canceled
```

### Metadata: "header"-nya gRPC

Metadata adalah pasangan key → daftar value yang dikirim sebagai header HTTP/2. Dipakai untuk request ID, token auth, versi klien, dan sebagainya.

```go
// klien: tambahkan metadata ke ctx keluar
ctx = metadata.AppendToOutgoingContext(ctx, "x-request-id", "req-42")
resp, err := client.GetUser(ctx, req)

// server: baca metadata masuk
md, _ := metadata.FromIncomingContext(ctx)
ids := md.Get("x-request-id") // []string{"req-42"}
```

Dua hal yang sering membingungkan pemula:

- **Incoming** (yang diterima server) dan **outgoing** (yang dikirim klien) disimpan terpisah di ctx. Metadata yang diterima server **tidak otomatis diteruskan** saat server itu memanggil service lain.
- Key selalu disimpan dalam **huruf kecil**. `md.Get("X-Request-ID")` tetap bekerja karena `Get` juga mengecilkan key.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Status** | Hasil akhir RPC: code + message (+ details opsional). |
| **Status code** | Salah satu dari 17 kode resmi (`codes.NotFound`, dst). |
| **Error details** | Data terstruktur tambahan di status (mis. field mana yang salah). |
| **Deadline** | Titik waktu absolut kapan RPC harus selesai. |
| **Timeout** | Durasi relatif ("2 detik dari sekarang") yang menghasilkan deadline. |
| **Propagation** | Deadline/cancellation/metadata yang menjalar ke panggilan berikutnya di rantai service. |
| **Cancellation** | Pembatalan RPC oleh klien; server melihatnya lewat `ctx.Done()`. |
| **Metadata** | Key-value di luar pesan, dikirim sebagai header HTTP/2. |
| **Header** | Metadata yang dikirim server **sebelum** pesan respons. |
| **Trailer** | Metadata yang dikirim server **setelah** respons/di akhir RPC, bersama status. |
| **Idempoten** | Operasi yang aman diulang: hasilnya sama walau dijalankan berkali-kali. |
| **Retry** | Mengulang panggilan yang gagal sementara. |
| **Backoff** | Jeda yang makin panjang antar retry. |
| **Health check** | Protokol standar untuk bertanya "apakah service ini siap melayani?". |

### Cek pemahaman

**1.** User mengirim email dengan format salah ke `CreateUser`. Code apa yang tepat? Bagaimana jika emailnya sudah terdaftar?

<details><summary>Jawaban</summary>

Format salah: `InvalidArgument`. Sudah terdaftar: `AlreadyExists`.

</details>

**2.** Handler mengembalikan `fmt.Errorf("query gagal: %w", err)`. Apa yang dilihat klien?

<details><summary>Jawaban</summary>

Code `Unknown`, dengan message berisi teks error itu, termasuk detail internal yang mungkin sensitif. Handler sebaiknya mengubahnya menjadi status yang disengaja, misalnya `Internal` dengan pesan generik, dan mencatat detailnya di log.

</details>

**3.** Kenapa membandingkan `err.Error() == "rpc error: code = NotFound ..."` itu buruk?

<details><summary>Jawaban</summary>

Format string bisa berubah dan message bisa berbeda-beda. Code adalah kontrak yang stabil. Pakai `status.Code(err) == codes.NotFound`.

</details>

**4.** Klien memanggil service A dengan timeout 1 detik. A memanggil service B. Apakah B tahu soal batas 1 detik itu?

<details><summary>Jawaban</summary>

Ya, **jika** A meneruskan `ctx` yang diterimanya ke panggilan B. grpc-go mengirim sisa waktu sebagai header `grpc-timeout`. Jika A memakai `context.Background()`, B tidak tahu apa-apa dan bisa bekerja sia-sia setelah klien menyerah.

</details>

**5.** Server menerima metadata `x-request-id` dari klien, lalu memanggil service lain. Apakah `x-request-id` ikut terkirim?

<details><summary>Jawaban</summary>

Tidak otomatis. Metadata masuk (incoming) dan keluar (outgoing) terpisah. Server harus menyalinnya secara eksplisit dengan `metadata.AppendToOutgoingContext`, atau memakai interceptor/OpenTelemetry yang melakukannya.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Anatomi status di kabel

Status dikirim di **trailer** HTTP/2, setelah semua pesan:

```
grpc-status: 5                           ← code (NotFound = 5)
grpc-message: user%2042%20tidak%20ada    ← message, percent-encoded
grpc-status-details-bin: CAUSFXVzZX...   ← (opsional) google.rpc.Status protobuf, base64
```

Jika error terjadi sebelum server mengirim apa pun, server bisa mengirim satu HEADERS frame saja yang berisi status (*trailers-only response*).

Konsekuensi praktis:

- Status ditentukan **setelah** handler selesai. Di server streaming, klien bisa sudah menerima 1.000 pesan lalu mendapat error di akhir. Klien harus siap memproses data parsial atau membuangnya.
- Message dikirim apa adanya ke klien. **Jangan taruh data sensitif** di message.
- Code adalah angka 0–16. Code di luar daftar dibaca sebagai `Unknown` oleh beberapa implementasi.

---

## 2. Memilih code yang tepat

Panduan resmi (dari `codes` dan google.rpc.Code) untuk tiga kode yang sering tertukar:

```
Bisakah klien berhasil dengan mengulang PANGGILAN YANG SAMA PERSIS?
├── Ya, segera/sebentar lagi           → Unavailable
├── Ya, tapi harus mengulang di level lebih tinggi
│   (baca ulang data lalu tulis lagi)  → Aborted   (konflik konkurensi, optimistic lock gagal)
└── Tidak, state harus diperbaiki dulu → FailedPrecondition (saldo kurang, direktori tidak kosong)
```

Pasangan lain:

| Pasangan | Bedanya |
|---|---|
| `InvalidArgument` vs `FailedPrecondition` | InvalidArgument: salah apa pun state-nya (email tanpa `@`). FailedPrecondition: input sah, state tidak mendukung. |
| `InvalidArgument` vs `OutOfRange` | OutOfRange: di luar rentang yang **saat ini** valid, mis. membaca offset setelah akhir file; klien yang iterasi tahu kapan berhenti. |
| `Unauthenticated` vs `PermissionDenied` | Unauthenticated: siapa kamu? PermissionDenied: aku tahu siapa kamu, dan kamu tidak boleh. |
| `NotFound` vs `PermissionDenied` | Untuk resource rahasia, kembalikan `NotFound` supaya keberadaannya tidak bocor. |
| `Internal` vs `Unknown` | Internal: invariant rusak/bug yang kamu deteksi. Unknown: error yang tidak dipetakan (biasanya tanda lupa memetakan). |
| `Unavailable` vs `Internal` | Unavailable mengundang retry; Internal tidak. Jangan pakai Unavailable untuk bug, nanti dibanjiri retry. |

### 2.1 Pemetaan ke HTTP

grpc-gateway (REST → gRPC) dan banyak API gateway memetakan:

```
OK 200 · Canceled 499 · Unknown 500 · InvalidArgument 400 · DeadlineExceeded 504
NotFound 404 · AlreadyExists 409 · PermissionDenied 403 · ResourceExhausted 429
FailedPrecondition 400 · Aborted 409 · OutOfRange 400 · Unimplemented 501
Internal 500 · Unavailable 503 · DataLoss 500 · Unauthenticated 401
```

499 bukan status HTTP standar; itu konvensi nginx untuk "client closed request". Ingat juga bahwa respons gRPC di kabel tetap HTTP 200; pemetaan ini hanya relevan saat kamu menerjemahkan ke REST.

### 2.2 Status code yang dibuat oleh library, bukan olehmu

Beberapa code muncul tanpa kamu menulisnya:

- `Unavailable`: koneksi gagal, server sedang shutdown (GOAWAY), DNS tidak menemukan alamat.
- `DeadlineExceeded` / `Canceled`: dari ctx klien.
- `ResourceExhausted`: pesan melebihi batas ukuran.
- `Unimplemented`: method/service tidak terdaftar.
- `Internal`: gagal decode pesan, atau pelanggaran protokol (seperti "cardinality violation" di topik sebelumnya).

Klien yang melakukan retry harus sadar bahwa `Unavailable` bisa terjadi **setelah** server menerima dan memproses request (misalnya koneksi putus saat respons dikirim). Inilah alasan idempotensi penting (bagian 6).

---

## 3. Error domain → status di batas handler

Lapisan repository/service sebaiknya bebas dari gRPC. Mereka mengembalikan error domain (`ErrNotFound`, `ErrConflict`). Konversi dilakukan **sekali**, di batas transport:

```go
func ToStatus(err error) error {
    if err == nil {
        return nil
    }
    if _, ok := status.FromError(err); ok {
        return err // sudah status (mis. dari panggilan gRPC lain yang sengaja diteruskan)
    }
    switch {
    case errors.Is(err, domain.ErrNotFound):
        return status.Error(codes.NotFound, err.Error())
    case errors.Is(err, domain.ErrInvalidInput):
        return status.Error(codes.InvalidArgument, err.Error())
    case errors.Is(err, context.DeadlineExceeded):
        return status.Error(codes.DeadlineExceeded, err.Error())
    case errors.Is(err, context.Canceled):
        return status.Error(codes.Canceled, err.Error())
    }
    log.Printf("internal: %v", err) // detail ke log, bukan ke klien
    return status.Error(codes.Internal, "internal error")
}
```

Bisa dipasang sebagai interceptor sehingga handler cukup `return nil, err`.

### 3.1 status.FromError dan error yang dibungkus

Di grpc-go versi modern, `status.FromError` dan `status.Code` mengenali status yang **dibungkus** dengan `%w`:

```go
w := fmt.Errorf("repo: %w", status.Error(codes.NotFound, "user 42 tidak ditemukan"))
s, ok := status.FromError(w)
fmt.Println(s.Code(), ok, s.Message())
```

Output:

```
NotFound true repo: rpc error: code = NotFound desc = user 42 tidak ditemukan
```

Perhatikan message-nya berisi seluruh teks pembungkus. Error context **tidak** otomatis menjadi status:

```go
fmt.Println(status.Code(context.DeadlineExceeded), status.FromContextError(context.DeadlineExceeded).Code())
```

Output:

```
Unknown DeadlineExceeded
```

Itu sebabnya ada `status.FromContextError`. Jika handler mengembalikan `ctx.Err()` mentah, klien melihat `Unknown`, bukan `DeadlineExceeded`. (Pada kasus klien sudah pergi, klien sendiri tetap melihat code dari ctx-nya, tapi log dan metrics server akan tercatat salah.)

### 3.2 Jangan meneruskan code dari downstream begitu saja

Frontend memanggil Backend, Backend mengembalikan `InvalidArgument`. Jika Frontend meneruskannya, klien Frontend mengira **dia** yang mengirim input salah, padahal input itu dibuat oleh Frontend. Atau Backend mengembalikan `Unauthenticated` karena token **service-to-service** kedaluwarsa, lalu klien diminta login ulang tanpa alasan.

Aturan praktis:

| Code dari downstream | Diteruskan ke klien? |
|---|---|
| `NotFound` | Ya, jika resource yang dicari memang permintaan klien |
| `DeadlineExceeded`, `Canceled` | Ya (atau dari ctx sendiri) |
| `Unavailable` | Ya, supaya klien bisa retry (pertimbangkan apakah kamu sudah retry sendiri) |
| `InvalidArgument`, `Unauthenticated`, `PermissionDenied`, `FailedPrecondition` | Biasanya **tidak**: itu kesalahan antar service, jadikan `Internal` |
| `Internal`, `Unknown` | Jadikan `Internal` dengan pesan sendiri |

Soal 3 di latihan menerapkan aturan ini.

---

## 4. Error details

Message hanya string. Untuk informasi terstruktur, status bisa membawa **details**: daftar pesan protobuf (`google.protobuf.Any`). Google mendefinisikan tipe standar di `google.golang.org/genproto/googleapis/rpc/errdetails`:

| Tipe | Isi |
|---|---|
| `BadRequest` | Daftar field yang salah + alasannya |
| `ErrorInfo` | Reason (konstanta mesin), domain, metadata |
| `RetryInfo` | Berapa lama klien sebaiknya menunggu sebelum retry |
| `QuotaFailure` | Kuota mana yang habis |
| `PreconditionFailure` | Precondition mana yang gagal |
| `LocalizedMessage` | Pesan untuk ditampilkan ke user, per locale |

```go
// server
st := status.New(codes.InvalidArgument, "input tidak valid")
st, _ = st.WithDetails(&errdetails.BadRequest{
    FieldViolations: []*errdetails.BadRequest_FieldViolation{
        {Field: "email", Description: "format email salah"},
    },
})
return nil, st.Err()

// klien
st := status.Convert(err)
fmt.Println(st.Code(), st.Message())
for _, d := range st.Details() {
    if br, ok := d.(*errdetails.BadRequest); ok {
        for _, v := range br.GetFieldViolations() {
            fmt.Printf("  field %s: %s\n", v.GetField(), v.GetDescription())
        }
    }
}
```

Output:

```
InvalidArgument input tidak valid
  field email: format email salah
```

Details dikirim di trailer `grpc-status-details-bin`. Ingat batas ukuran header: jangan menaruh data besar di sana. Detail ini juga yang dipakai grpc-gateway untuk membentuk body JSON error di REST.

---

## 5. Deadline dan cancellation lintas service

### 5.1 Cara deadline menjalar

```
Klien (timeout 1s)
  │  grpc-timeout: 999m
  ▼
Gateway ── ctx.Deadline() = T+1s ──► memanggil OrderSvc dengan ctx yang sama
             │ grpc-timeout: 950m   (sisa waktu, sudah dikurangi waktu yang terpakai)
             ▼
           OrderSvc ── ctx.Deadline() = T+1s ──► memanggil DB / InventorySvc dengan ctx
```

Kunci: **teruskan `ctx` yang diterima handler** ke setiap panggilan keluar (gRPC, `database/sql` dengan `QueryContext`, HTTP dengan `NewRequestWithContext`). Deadline yang dikirim adalah **sisa waktu**, dihitung ulang di setiap hop, sehingga perbedaan jam antar mesin tidak berpengaruh.

Saat deadline lewat atau klien membatalkan, ctx di semua hop ikut selesai (`ctx.Done()` tertutup) dan panggilan yang sedang berjalan mendapat `DeadlineExceeded`/`Canceled`. Pekerjaan sia-sia berhenti.

### 5.2 Bug: memutus rantai

```go
func (s *Server) GetOrder(ctx context.Context, req *pb.GetOrderRequest) (*pb.Order, error) {
    // SALAH: deadline dan cancellation klien hilang
    inv, err := s.inventory.Check(context.Background(), &pb.CheckRequest{...})
```

Akibatnya: klien menyerah setelah 1 detik, tapi InventorySvc terus bekerja (mungkin dengan query berat) sampai selesai. Saat ada lonjakan dan klien retry, beban **berlipat**: request lama yang sudah ditinggalkan masih berjalan, ditambah request baru. Inilah salah satu pola klasik *cascading failure*.

### 5.3 Budget: sisakan waktu

Kadang handler butuh waktu setelah panggilan downstream, misalnya untuk fallback ke cache jika downstream lambat. Jika downstream memakai seluruh deadline, tidak ada waktu tersisa untuk fallback:

```go
func Budget(ctx context.Context, reserve, fallback time.Duration) (context.Context, context.CancelFunc, error) {
    dl, ok := ctx.Deadline()
    if !ok {
        c, cancel := context.WithTimeout(ctx, fallback) // jangan pernah tanpa batas
        return c, cancel, nil
    }
    left := time.Until(dl) - reserve
    if left <= 0 {
        return nil, nil, status.Error(codes.DeadlineExceeded, "budget waktu habis")
    }
    c, cancel := context.WithTimeout(ctx, left)
    return c, cancel, nil
}
```

Dua prinsip yang terlihat di kode ini:

- **Fail fast:** jika sisa waktu sudah tidak cukup, jangan memulai panggilan yang pasti gagal.
- **Selalu ada batas:** request tanpa deadline (misalnya dari cron atau klien yang lupa) diberi timeout default di sisi server. Banyak tim memasang ini sebagai interceptor.

`context.WithTimeout(parent, d)` tidak pernah **memperpanjang** deadline: hasilnya `min(deadline parent, now+d)`. Jadi aman memberi timeout per panggilan downstream yang lebih pendek dari deadline total.

### 5.4 Pekerjaan yang harus selesai walau klien pergi

Kadang kamu memang ingin pekerjaan berlanjut, misalnya menulis audit log setelah respons terkirim. Jangan memakai ctx request (akan dibatalkan), tapi juga jangan kehilangan nilai-nilai di dalamnya (trace ID):

```go
bg := context.WithoutCancel(ctx) // Go 1.21+: membawa value, tanpa deadline/cancel
go func() {
    ctx, cancel := context.WithTimeout(bg, 5*time.Second)
    defer cancel()
    s.audit.Write(ctx, entry)
}()
```

### 5.5 Server harus menghormati ctx

Deadline hanya berguna jika kode server memeriksanya. Library gRPC, `database/sql`, dan `net/http` sudah melakukannya. Loop yang kamu tulis sendiri tidak:

```go
for _, item := range items { // 1 juta item
    if err := ctx.Err(); err != nil {
        return nil, status.FromContextError(err).Err()
    }
    process(item)
}
```

Untuk server streaming, pakai `select` pada `ctx.Done()` dan sumber data (ticker, channel), seperti Soal 6.

### 5.6 Cancellation di streaming

Klien membatalkan ctx → grpc-go mengirim frame RST_STREAM → `ctx` handler server selesai → `Send`/`Recv` berikutnya gagal. Handler yang menunggu sesuatu tanpa melihat `ctx.Done()` (misalnya `<-ch` dari pub/sub) akan menggantung sampai ada pesan berikutnya, menahan goroutine dan memori per klien yang sudah pergi. Dengan ribuan klien mobile yang sering putus, ini memory leak yang nyata.

---

## 6. Retry dan idempotensi

### 6.1 Kapan retry aman

Retry aman jika operasinya **idempoten**: menjalankannya dua kali menghasilkan efek yang sama dengan sekali.

| Operasi | Idempoten? |
|---|---|
| `GetUser`, `ListOrders` | Ya (baca) |
| `SetEmail(user, email)` | Ya (set ke nilai absolut) |
| `DeleteUser(id)` | Ya, secara efek (kedua kali mungkin `NotFound`) |
| `AddBalance(user, 100)` | **Tidak**: dua kali = +200 |
| `CreateOrder(...)` | **Tidak**, kecuali dengan idempotency key |

Kenapa ini penting walau error-nya `Unavailable`? Karena kegagalan bisa terjadi **setelah** server memproses request (respons hilang di jalan). Retry `AddBalance` saat itu = saldo bertambah dua kali.

**Idempotency key** membuat operasi non-idempoten aman di-retry: klien membuat ID unik per operasi bisnis (`request_id` di pesan atau metadata `idempotency-key`), server menyimpan hasil per key dan mengembalikan hasil yang sama jika key yang sama datang lagi.

### 6.2 Code yang layak di-retry

- `Unavailable`: kandidat utama.
- `ResourceExhausted`: hanya jika rate limit bersifat sementara, dan sebaiknya hormati `RetryInfo`.
- `Aborted`: konflik konkurensi; sering lebih tepat di-retry di level transaksi (baca ulang lalu tulis).
- `DeadlineExceeded`: hati-hati. Server mungkin masih memprosesnya. Dan retry dengan deadline yang sama tidak masuk akal.
- **Jangan** retry `InvalidArgument`, `NotFound`, `PermissionDenied`, `FailedPrecondition`, `Internal`: hasilnya akan sama.

### 6.3 Retry bawaan gRPC lewat service config

grpc-go mendukung retry di dalam library, dikonfigurasi per method lewat **service config** (JSON):

```go
const cfg = `{
  "methodConfig": [{
    "name": [{"service": "lab.Demo"}],
    "timeout": "1s",
    "retryPolicy": {
      "maxAttempts": 4,
      "initialBackoff": "0.01s",
      "maxBackoff": "0.1s",
      "backoffMultiplier": 2,
      "retryableStatusCodes": ["UNAVAILABLE"]
    }
  }]
}`

cc, err := grpc.NewClient(target, grpc.WithDefaultServiceConfig(cfg), ...)
```

Dengan server yang gagal `Unavailable` dua kali lalu sukses, hasil yang dijalankan sungguhan:

```
tanpa retry: rpc error: code = Unavailable desc = coba lagi percobaan: 1
dengan retry: <nil> percobaan: 3
```

Detail retry policy gRPC:

- `maxAttempts` termasuk percobaan pertama, dan dibatasi maksimal 5 oleh library secara default (bisa diubah dengan `grpc.WithMaxCallAttempts`).
- Jeda acak: `random(0, min(initialBackoff × multiplier^(n-1), maxBackoff))`. Jitter ini mencegah ribuan klien retry di milidetik yang sama.
- Retry tidak dilakukan jika server sudah mengirim header respons (dianggap sudah "commit").
- **Transparent retry**: terlepas dari policy, grpc-go otomatis mengulang request yang terbukti **belum pernah sampai** ke aplikasi server (misalnya stream ditolak GOAWAY). Ini selalu aman.
- `retryThrottling` (`maxTokens`, `tokenRatio`) menghentikan retry jika rasio kegagalan tinggi. Ini mencegah retry memperparah server yang sedang tumbang.
- Service config bisa juga datang dari DNS (TXT record); `WithDefaultServiceConfig` hanya dipakai jika resolver tidak memberikannya.

### 6.4 Retry storm

```
Klien ─retry×3─► Gateway ─retry×3─► OrderSvc ─retry×3─► DB
```

Saat DB lambat, satu request klien bisa menjadi 3 × 3 × 3 = **27 query** ke DB yang sedang kesulitan. Aturan:

- **Retry di satu lapisan saja**, biasanya paling dekat ke klien atau di service mesh.
- Pakai **backoff eksponensial + jitter**, **batas percobaan**, dan **retry budget/throttling**.
- Hormati deadline: jangan mulai percobaan baru jika sisa waktu tidak cukup.

Soal 5 mengimplementasikan retry manual (tanpa jitter supaya bisa diuji deterministik). Di production, pakai retry bawaan gRPC atau library yang menambahkan jitter.

### 6.5 Hedging

Alternatif retry untuk latensi: kirim request kedua **sebelum** yang pertama gagal (misalnya setelah 50 ms), ambil yang lebih dulu selesai. Hanya untuk operasi idempoten, dan menambah beban. Spesifikasi service config gRPC punya `hedgingPolicy`, tapi grpc-go belum mengimplementasikannya (gRPC Java dan C++ sudah); di Go, hedging biasanya dilakukan manual atau oleh service mesh.

---

## 7. Metadata lebih dalam

### 7.1 Aturan key dan value

- Key: huruf kecil, digit, `-`, `_`, `.`. Key diawali `grpc-` dicadangkan untuk gRPC.
- Key berakhiran **`-bin`** berisi data biner: grpc-go meng-encode base64 otomatis. Selain itu, value harus ASCII yang bisa dicetak.
- Satu key bisa punya beberapa value (`md.Get` mengembalikan `[]string`).
- Ada batas total ukuran header (diatur `grpc.MaxHeaderListSize`). Metadata bukan tempat untuk payload.

### 7.2 Incoming vs outgoing

```go
// di klien
ctx = metadata.AppendToOutgoingContext(ctx, "x-request-id", id)     // menambah
ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs("k", "v"))    // MENGGANTI semua outgoing

// di server
md, ok := metadata.FromIncomingContext(ctx)
```

Server yang ingin meneruskan metadata ke downstream harus menyalinnya ke outgoing:

```go
if v := md.Get("x-request-id"); len(v) > 0 {
    ctx = metadata.AppendToOutgoingContext(ctx, "x-request-id", v[0])
}
```

Jangan menyalin **seluruh** incoming ke outgoing (`metadata.NewOutgoingContext(ctx, md)`): itu ikut meneruskan `authorization` milik klien ke service lain (bocor kredensial), serta header internal seperti `:authority` dan `content-type`. Pilih key secara eksplisit. Untuk trace context, pakai OpenTelemetry (`otelgrpc`) yang menangani header `traceparent` dengan benar.

### 7.3 Header dan trailer dari server

Server bisa mengirim metadata balik ke klien:

```go
// server
grpc.SetHeader(ctx, metadata.Pairs("x-server", "lab"))       // dikirim bersama respons pertama
grpc.SendHeader(ctx, metadata.Pairs("x-server", "lab"))      // kirim header SEKARANG
grpc.SetTrailer(ctx, metadata.Pairs("x-cost-ms", "12"))      // dikirim di akhir, bersama status

// klien (unary)
var header, trailer metadata.MD
resp, err := client.Ping(ctx, req, grpc.Header(&header), grpc.Trailer(&trailer))

// klien (stream)
header, err := stream.Header()  // menunggu header dari server
trailer := stream.Trailer()     // hanya valid setelah Recv mengembalikan error/io.EOF
```

Kapan memakai yang mana:

- **Header**: informasi yang diketahui di awal (versi server, region, rate limit tersisa).
- **Trailer**: informasi yang baru diketahui di akhir (durasi pemrosesan, jumlah baris, checksum, cursor berikutnya). Trailer **tetap terkirim saat RPC gagal**, karena status sendiri ada di trailer. Header bisa tidak ada sama sekali pada respons trailers-only (error di awal).

Untuk stream di server: `stream.SetHeader`, `stream.SendHeader`, `stream.SetTrailer`.

---

## 8. Health check protocol

gRPC punya service standar `grpc.health.v1.Health` dengan dua method: `Check` (unary) dan `Watch` (server streaming). Load balancer, Kubernetes (probe `grpc:` bawaan, beta di 1.24 dan GA di 1.27), dan service mesh memakainya.

```go
import (
    "google.golang.org/grpc/health"
    healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

hs := health.NewServer()
healthpb.RegisterHealthServer(s, hs)
hs.SetServingStatus("lab.Demo", healthpb.HealthCheckResponse_SERVING)
// "" (string kosong) = status server secara keseluruhan
```

Hasil yang dijalankan dengan klien `healthpb.NewHealthClient(cc).Check(...)`:

```
SERVING <nil>                                         ← service "lab.Demo"
rpc error: code = NotFound desc = unknown service     ← service yang tidak terdaftar
NOT_SERVING                                           ← setelah SetServingStatus(NOT_SERVING)
```

Praktik yang baik:

- Saat shutdown, panggil `hs.Shutdown()` (semua menjadi `NOT_SERVING`) **sebelum** `GracefulStop`, supaya load balancer berhenti mengirim traffic baru.
- Bedakan liveness (proses hidup) dan readiness (siap melayani, dependency terhubung). Jangan membuat liveness gagal karena database down; Kubernetes akan me-restart pod yang sebenarnya sehat dan memperparah keadaan.
- Health check dikecualikan dari auth interceptor (lihat topik sebelumnya).

---

## 9. Jebakan production

- **Mengembalikan error mentah** → klien mendapat `Unknown` + detail internal. Petakan di batas handler.
- **`return nil, ctx.Err()`** → tercatat `Unknown` di metrics server. Pakai `status.FromContextError`.
- **`context.Background()` di dalam handler** → deadline dan cancellation terputus, pekerjaan sia-sia menumpuk saat lonjakan.
- **Tanpa deadline sama sekali** → satu downstream yang macet menghabiskan semua goroutine. Pasang timeout default di klien dan interceptor server.
- **Retry non-idempoten** → transaksi ganda. Pakai idempotency key.
- **Retry di setiap lapisan** → amplifikasi eksponensial.
- **`Unavailable` untuk bug** → klien retry tanpa henti.
- **Meneruskan `InvalidArgument`/`Unauthenticated` dari downstream** → klien disalahkan untuk kesalahan antar service.
- **Menyalin semua incoming metadata ke outgoing** → token klien bocor ke service lain.
- **Membaca `stream.Trailer()` sebelum stream selesai** → kosong.

---

## 10. Checklist best practice

1. Setiap RPC keluar: `ctx` turunan dari ctx handler, dengan deadline.
2. Server: timeout default untuk request tanpa deadline; cek `ctx` di loop panjang.
3. Petakan error domain → status **sekali** di batas transport; `Internal` dengan pesan generik untuk yang tak dikenal.
4. Bandingkan dengan `status.Code(err)`, bukan string.
5. Pakai `errdetails` untuk error yang perlu dibaca mesin (validasi per field, RetryInfo).
6. Teruskan metadata secara eksplisit per key; trace lewat OpenTelemetry.
7. Retry hanya untuk operasi idempoten (atau dengan idempotency key), di satu lapisan, dengan backoff + jitter + batas.
8. Daftarkan health service; `NOT_SERVING` sebelum shutdown.
9. Metrics per method **per status code**: lonjakan `Unavailable` dan `DeadlineExceeded` adalah sinyal awal masalah.

---

## Ringkasan

- Setiap RPC berakhir dengan status: code (17 kode), message, details opsional, dikirim di trailer.
- Error biasa menjadi `Unknown`; error context perlu `status.FromContextError`. Petakan error domain di batas handler.
- Pilih code berdasarkan tindakan klien: `Unavailable` (ulang sama persis), `Aborted` (ulang di level atas), `FailedPrecondition` (perbaiki state dulu).
- Deadline dikirim sebagai sisa waktu dan menjalar selama kamu meneruskan `ctx`. Budget waktu menyisakan ruang untuk fallback dan gagal cepat.
- Metadata incoming dan outgoing terpisah; teruskan per key. Header di awal, trailer di akhir (tetap ada saat gagal).
- Retry aman hanya untuk operasi idempoten; pakai backoff + jitter, satu lapisan, dan throttling. Service config gRPC menyediakan retry bawaan.
- Health check standar `grpc.health.v1.Health` dipakai load balancer dan Kubernetes.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

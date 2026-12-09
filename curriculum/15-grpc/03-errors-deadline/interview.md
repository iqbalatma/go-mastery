# Interview: Status Code, Deadline & Metadata

Topik ini adalah pembeda antara orang yang "pernah memakai gRPC" dan orang yang "pernah mengoperasikan gRPC di production". Pertanyaan junior biasanya seputar memilih status code. Pertanyaan senior menyentuh propagasi deadline, cascading failure, retry yang aman, dan apa yang boleh/tidak boleh diteruskan antar service. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa yang terjadi jika handler gRPC mengembalikan error biasa, bukan status?

<details><summary>Lihat jawaban</summary>

Klien menerima code `Unknown` dengan message berisi `err.Error()`. Dua masalah: klien tidak bisa bereaksi dengan benar (retry? tampilkan pesan?), dan teks error internal (nama tabel, query, host) bocor ke luar. Solusinya: petakan error domain ke status di batas transport (fungsi atau interceptor), `Internal` dengan pesan generik untuk yang tidak dikenal, dan catat detail aslinya di log.

</details>

### Bedakan `Unavailable`, `Aborted`, dan `FailedPrecondition`.

<details><summary>Lihat jawaban</summary>

Berdasarkan apa yang harus dilakukan klien:

- `Unavailable`: kondisi sementara; ulangi **panggilan yang sama** (dengan backoff).
- `Aborted`: konflik konkurensi (optimistic lock, transaksi bentrok); ulangi di **level lebih tinggi** (baca ulang, hitung ulang, tulis lagi).
- `FailedPrecondition`: state sistem tidak memungkinkan (saldo kurang, resource belum siap); **jangan** retry sebelum state diperbaiki.

</details>

### `Unauthenticated` vs `PermissionDenied`? Dan kapan sebaiknya `NotFound` dipakai sebagai gantinya?

<details><summary>Lihat jawaban</summary>

`Unauthenticated` (401): identitas tidak diketahui/token tidak valid. `PermissionDenied` (403): identitas diketahui, tapi tidak berhak. Untuk resource yang keberadaannya sendiri rahasia (dokumen milik user lain), kembalikan `NotFound` supaya penyerang tidak bisa menebak ID mana yang ada.

</details>

### Bagaimana deadline dikirim dan menjalar antar service?

<details><summary>Lihat jawaban</summary>

Klien mengirim **sisa waktu** sebagai header `grpc-timeout`. Server grpc-go mengubahnya menjadi deadline di `ctx` handler. Jika handler meneruskan `ctx` itu ke panggilan keluar, library klien menghitung sisa waktu terbaru dan mengirimnya lagi. Karena yang dikirim durasi relatif, perbedaan jam antar mesin tidak berpengaruh. Saat deadline lewat atau klien membatalkan, ctx di semua hop selesai dan pekerjaan berhenti.

Rantai putus jika ada yang memakai `context.Background()`.

</details>

### Kenapa memakai `context.Background()` di dalam handler berbahaya?

<details><summary>Lihat jawaban</summary>

Deadline dan cancellation klien hilang. Saat klien timeout dan retry, request lama masih berjalan di downstream, sehingga beban berlipat tepat ketika sistem sedang lambat. Ini pola cascading failure klasik. Jika memang butuh pekerjaan yang berlanjut setelah respons (audit log), pakai `context.WithoutCancel(ctx)` dengan timeout sendiri, supaya value (trace ID) tetap terbawa.

</details>

### Kapan retry aman? Apa itu idempotency key?

<details><summary>Lihat jawaban</summary>

Retry aman untuk operasi idempoten (baca, set nilai absolut, delete by ID), dan hanya untuk code yang menandakan kondisi sementara (`Unavailable`, kadang `ResourceExhausted`/`Aborted`). `Unavailable` bisa terjadi setelah server memproses request (respons hilang), jadi operasi non-idempoten seperti `AddBalance` bisa tereksekusi dua kali.

Idempotency key: klien membuat ID unik per operasi bisnis dan mengirimnya (field atau metadata). Server menyimpan hasil per key; key yang sama datang lagi → kembalikan hasil tersimpan tanpa mengeksekusi ulang. Ini membuat operasi non-idempoten aman di-retry.

</details>

### Apa itu retry storm dan bagaimana mencegahnya?

<details><summary>Lihat jawaban</summary>

Retry di beberapa lapisan berlipat secara eksponensial: 3 lapisan × 3 percobaan = 27 request ke komponen terbawah yang justru sedang kesulitan. Pencegahan: retry di satu lapisan saja, backoff eksponensial dengan jitter, batas percobaan, retry budget/throttling (gRPC `retryThrottling`), hormati deadline, dan circuit breaker. Server bisa membantu dengan `RetryInfo` atau menolak cepat (`ResourceExhausted`) saat overload.

</details>

### Bagaimana retry bawaan gRPC dikonfigurasi, dan apa itu transparent retry?

<details><summary>Lihat jawaban</summary>

Lewat service config JSON (`grpc.WithDefaultServiceConfig` atau dari DNS): `methodConfig` per service/method dengan `retryPolicy` (`maxAttempts`, `initialBackoff`, `maxBackoff`, `backoffMultiplier`, `retryableStatusCodes`). Jeda diberi jitter acak. Retry berhenti begitu server mengirim header respons (dianggap committed).

Transparent retry: grpc-go otomatis mengulang request yang terbukti belum pernah sampai ke aplikasi server (misalnya ditolak oleh GOAWAY saat server shutdown), terlepas dari policy, karena itu selalu aman.

</details>

### Apa beda header dan trailer dari server? Mana yang tetap ada saat RPC gagal?

<details><summary>Lihat jawaban</summary>

Header dikirim sebelum pesan respons pertama (`grpc.SetHeader`/`SendHeader`), cocok untuk info yang diketahui di awal. Trailer dikirim di akhir bersama `grpc-status` (`grpc.SetTrailer`), cocok untuk info yang baru diketahui setelah pemrosesan (durasi, jumlah item, cursor). Trailer **selalu** ada karena status sendiri dikirim di trailer, termasuk saat gagal. Header bisa tidak ada pada respons trailers-only (error sebelum respons apa pun). Di stream klien, `Trailer()` baru valid setelah `Recv` mengembalikan error/io.EOF.

</details>

### Kenapa tidak boleh menyalin semua metadata masuk ke metadata keluar?

<details><summary>Lihat jawaban</summary>

Ikut meneruskan `authorization` milik klien ke service lain (kebocoran kredensial, dan service downstream mungkin memercayainya), serta header internal (`:authority`, `content-type`, `user-agent`) yang bisa merusak panggilan. Teruskan key yang dibutuhkan secara eksplisit (`x-request-id`), dan gunakan OpenTelemetry untuk trace context.

</details>

### Apa itu health check protocol gRPC dan bagaimana dipakai saat shutdown?

<details><summary>Lihat jawaban</summary>

Service standar `grpc.health.v1.Health` dengan `Check` (unary) dan `Watch` (stream), mengembalikan `SERVING`/`NOT_SERVING` per nama service ("" = seluruh server). Dipakai load balancer, service mesh, dan probe `grpc:` Kubernetes. Saat shutdown: set `NOT_SERVING` (atau `health.Server.Shutdown()`) dulu supaya traffic baru berhenti, tunggu sebentar, baru `GracefulStop` dengan batas waktu. Bedakan liveness dan readiness: jangan membuat liveness gagal karena dependency down.

</details>

---

## Tebak Output

### Soal 1

```go
fmt.Println(status.Code(errors.New("boom")), status.Code(nil))
fmt.Println(status.Code(context.DeadlineExceeded), status.FromContextError(context.DeadlineExceeded).Code())
```

<details><summary>Lihat jawaban</summary>

```
Unknown OK
Unknown DeadlineExceeded
```

`status.Code` tidak mengenali error context. Handler yang `return nil, ctx.Err()` akan tercatat `Unknown` di log/metrics server.

</details>

### Soal 2

```go
err := status.Error(codes.NotFound, "user 42 tidak ditemukan")
w := fmt.Errorf("repo: %w", err)
s, ok := status.FromError(w)
fmt.Println(s.Code(), ok, s.Message())
```

<details><summary>Lihat jawaban</summary>

```
NotFound true repo: rpc error: code = NotFound desc = user 42 tidak ditemukan
```

Status yang dibungkus tetap dikenali, tapi message-nya adalah seluruh teks pembungkus. Jika kamu meneruskan error ini ke klien, klien melihat message yang "bertumpuk".

</details>

### Soal 3

```go
parent, c1 := context.WithTimeout(context.Background(), time.Second)
defer c1()
child, c2 := context.WithTimeout(parent, 5*time.Second)
defer c2()
dl, _ := child.Deadline()
fmt.Println(time.Until(dl) <= time.Second)
```

<details><summary>Lihat jawaban</summary>

`true`

Context turunan tidak bisa memperpanjang deadline induknya. Deadline efektif = `min(induk, now+5s)` = deadline induk. Jadi memberi timeout panjang ke panggilan downstream tidak "menyelamatkan" request yang deadline-nya sudah pendek.

</details>

### Soal 4

```go
ctx := metadata.AppendToOutgoingContext(context.Background(), "a", "1")
ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs("b", "2"))
out, _ := metadata.FromOutgoingContext(ctx)
fmt.Println(out.Get("a"), out.Get("b"))
_, ok := metadata.FromIncomingContext(ctx)
fmt.Println(ok)
```

<details><summary>Lihat jawaban</summary>

```
[] [2]
false
```

`NewOutgoingContext` **mengganti** seluruh metadata keluar, sehingga `a` hilang. Dan metadata keluar tidak pernah muncul sebagai metadata masuk di ctx yang sama: keduanya disimpan terpisah.

</details>

### Soal 5

```go
md := metadata.Pairs("X-Request-ID", "abc")
for k, v := range md {
    fmt.Println(k, v)
}
fmt.Println(md.Get("X-REQUEST-ID"))
```

<details><summary>Lihat jawaban</summary>

```
x-request-id [abc]
[abc]
```

Key metadata selalu disimpan huruf kecil (seperti header HTTP/2), dan `Get` juga mengecilkan key yang dicari. Membaca map langsung dengan `md["X-Request-ID"]` akan gagal.

</details>

---

## Live Coding

### Tulis interceptor server yang memberi deadline default untuk request tanpa deadline, dan menolak request yang sisa waktunya terlalu kecil.

<details><summary>Lihat jawaban</summary>

```go
func DeadlineGuard(def, min time.Duration) grpc.UnaryServerInterceptor {
    return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
        dl, ok := ctx.Deadline()
        if !ok {
            var cancel context.CancelFunc
            ctx, cancel = context.WithTimeout(ctx, def)
            defer cancel()
        } else if time.Until(dl) < min {
            return nil, status.Error(codes.DeadlineExceeded, "sisa waktu tidak cukup")
        }
        return h(ctx, req)
    }
}
```

Yang dicari interviewer:

- `defer cancel()` (tanpa itu timer bocor sampai deadline).
- Tidak memperpanjang deadline yang sudah ada.
- Fail fast untuk sisa waktu yang tidak masuk akal (hemat resource saat overload).
- Bonus: metrics berapa request yang datang tanpa deadline (menunjukkan klien yang perlu diperbaiki).

</details>

### Implementasikan retry dengan exponential backoff + full jitter yang menghormati context dan hanya me-retry operasi idempoten.

<details><summary>Lihat jawaban</summary>

```go
func Retry(ctx context.Context, attempts int, base, maxDelay time.Duration, idempotent bool,
    call func(context.Context) error) error {

    if !idempotent {
        attempts = 1
    }
    var err error
    for i := range max(attempts, 1) {
        if i > 0 {
            d := min(base<<(i-1), maxDelay)
            d = time.Duration(rand.Int64N(int64(d) + 1)) // full jitter
            t := time.NewTimer(d)
            select {
            case <-ctx.Done():
                t.Stop()
                return status.FromContextError(ctx.Err()).Err()
            case <-t.C:
            }
        }
        err = call(ctx)
        switch status.Code(err) {
        case codes.Unavailable, codes.ResourceExhausted, codes.Aborted:
            continue
        }
        return err
    }
    return err
}
```

Yang dicari interviewer:

- Daftar code yang di-retry eksplisit (bukan "semua error").
- Jitter, dan alasan kenapa (thundering herd).
- `select` pada `ctx.Done()`, bukan `time.Sleep`.
- Menyebut bahwa di gRPC lebih baik memakai retry policy bawaan, dan retry hanya di satu lapisan.
- Catatan kecil: `base<<(i-1)` bisa overflow untuk percobaan sangat banyak; `min` dengan `maxDelay` setelah overflow tidak aman, jadi batasi `attempts` atau hitung dengan float.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Berpikir dari sisi pemanggil.** Status code dipilih berdasarkan apa yang harus dilakukan klien, bukan apa yang terjadi di server.
- **Kesadaran sistem terdistribusi.** Deadline yang menjalar, cascading failure, retry storm, idempotensi. Ceritakan skenario: "saat DB lambat, tanpa propagasi deadline, yang terjadi adalah...".
- **Keamanan.** Tidak membocorkan error internal, tidak meneruskan token klien ke downstream, tidak membocorkan keberadaan resource lewat `PermissionDenied`.

**Red flag yang harus dihindari:**

- Memakai `Internal`/`Unknown` untuk semua error, atau `Unavailable` untuk bug.
- "Retry saja kalau gagal" tanpa menyebut idempotensi dan backoff.
- Membandingkan string error.
- Tidak tahu bahwa deadline dikirim ke server, atau mengira timeout klien otomatis menghentikan pekerjaan server walau server tidak memeriksa ctx.
- Membuat `context.Background()` di tengah rantai pemanggilan.

**Cara menjelaskan dengan meyakinkan:**

1. Untuk status code: gambar pohon keputusan "bisakah klien berhasil jika mengulang?".
2. Untuk deadline: gambar rantai 3 service dengan sisa waktu yang berkurang di setiap hop, lalu tunjukkan apa yang terjadi jika satu hop memakai `Background()`.
3. Untuk retry: hitung amplifikasi 3×3×3, lalu sebutkan mitigasinya satu per satu.
4. Tutup dengan observability: metrics per method per status code adalah cara pertama mendeteksi masalah ini.

**Pertanyaan balik yang bagus:** "Bagaimana tim kalian menetapkan timeout dan kebijakan retry antar service: per tim, lewat service mesh, atau ada standar terpusat? Dan bagaimana kalian mendeteksi retry storm?"

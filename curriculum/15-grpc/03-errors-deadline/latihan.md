# Latihan: Status Code, Deadline & Metadata

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/15-grpc/03-errors-deadline/`.

**File pendukung:** `pendukung.go` berisi tipe pesan, codec JSON, serta ServiceDesc dan client untuk service `Backend`, `Frontend`, `Meta`, dan `Ticker`, yang di proyek nyata di-generate oleh `protoc`. Jangan ubah file itu.

**Tanpa jaringan dan tanpa menunggu lama:** test gRPC memakai `bufconn`. Test yang berhubungan dengan waktu (Soal 2, 5, 6) memakai `testing/synctest`: jam palsu yang maju seketika, sehingga test "menunggu 350 ms" selesai dalam mikrodetik dan hasilnya selalu tepat (bukan "kira-kira"). Kodemu cukup memakai `time` dan `context` seperti biasa.

**Mulai dari sini:** dua soal **Pemanasan** melatih status code dari bagian 🌱 Dasar. Soal 1–6 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — HTTPStatus ⭐

**Test:** `TestPemanasan01HTTPStatus`

Petakan status code gRPC ke HTTP status sesuai tabel di doc comment (pemetaan grpc-gateway). Code yang tidak dikenal (misalnya `codes.Code(99)`) → 500.

```go
HTTPStatus(codes.NotFound)          // 404
HTTPStatus(codes.Unauthenticated)   // 401
HTTPStatus(codes.PermissionDenied)  // 403
HTTPStatus(codes.Canceled)          // 499
```

<details><summary>Petunjuk</summary>

`switch` dengan beberapa code per `case` (`case codes.InvalidArgument, codes.FailedPrecondition, codes.OutOfRange:`), dan `return 500` di akhir sebagai default.

</details>

---

## Pemanasan 2 — CodeOf ⭐

**Test:** `TestPemanasan02CodeOf`

Satu fungsi yang memberi code untuk error **apa pun**:

```go
CodeOf(nil)                                        // OK
CodeOf(status.Error(codes.NotFound, "x"))          // NotFound
CodeOf(fmt.Errorf("repo: %w", statusUnavailable))  // Unavailable
CodeOf(fmt.Errorf("q: %w", context.Canceled))      // Canceled
CodeOf(errors.New("boom"))                          // Unknown
```

<details><summary>Petunjuk</summary>

`status.Code(context.Canceled)` memberi `Unknown`, itu sebabnya fungsi ini perlu ada. Coba `status.FromError` dulu (ok = true untuk status, termasuk yang dibungkus), lalu `status.FromContextError` untuk sisanya. Lihat materi 3.1.

</details>

---

## Soal 1 — ToStatus ⭐

**Test:** `TestSoal01ToStatus`

Petakan error domain ke status gRPC di batas handler.

| Input | Output |
|---|---|
| `nil` | `nil` |
| error status (juga yang dibungkus `%w`) | dikembalikan **apa adanya** |
| `fmt.Errorf("user 42: %w", ErrNotFound)` | `NotFound "user 42: tidak ditemukan"` |
| `ErrInvalidInput` | `InvalidArgument` |
| `ErrConflict` | `AlreadyExists` |
| `ErrForbidden` | `PermissionDenied` |
| `context.DeadlineExceeded` / `context.Canceled` | `DeadlineExceeded` / `Canceled` |
| `errors.New("pq: password authentication failed ...")` | `Internal "internal error"` |

Baris terakhir adalah intinya: error yang tidak dikenal **tidak boleh** membocorkan isinya ke klien.

<details><summary>Petunjuk</summary>

Urutan pengecekan penting: `nil` → sudah status (`status.FromError` ok) → `errors.Is` untuk setiap error domain dan context → default `Internal`. Message untuk error domain memakai `err.Error()`, supaya konteks pembungkus ("user 42: ") ikut.

</details>

---

## Soal 2 — Budget ⭐⭐

**Test:** `TestSoal02Budget`

Buat context untuk panggilan downstream yang menyisakan `reserve` dari deadline milik `ctx`.

```
ctx deadline = now + 2s, reserve 500ms  → context baru, deadline now + 1.5s
ctx sisa 200ms,           reserve 200ms → (nil, nil, status DeadlineExceeded)  ← gagal cepat
ctx tanpa deadline,       fallback 3s   → context baru, deadline now + 3s
```

Context yang dikembalikan harus **turunan** `ctx`: jika `ctx` dibatalkan, context baru ikut batal. Test berjalan dengan jam palsu `synctest`, jadi deadline diperiksa sampai nanodetik.

<details><summary>Petunjuk</summary>

`dl, ok := ctx.Deadline()`, lalu `left := time.Until(dl) - reserve`. Kembalikan `context.WithTimeout(ctx, left)` (bukan dari `context.Background()`!). Materi 5.3 berisi kerangkanya.

</details>

---

## Soal 3 — Frontend: propagasi deadline, metadata, dan error ⭐⭐

**Test:** `TestSoal03DeadlinePropagation`

`Frontend.Get` memanggil `Backend.Lookup`. Test menyalakan **dua server gRPC** (frontend dan backend palsu) di bufconn, lalu memeriksa:

1. Key kosong → `InvalidArgument`, backend **tidak** dipanggil.
2. Backend menerima **deadline** dari klien (klien memberi 2 detik → backend melihat deadline ≤ 2 detik).
3. Metadata `x-request-id` dari klien diteruskan ke backend. Tanpa `x-request-id` dari klien, backend tidak menerima apa pun.
4. Error backend:

| Backend | Klien frontend menerima |
|---|---|
| `NotFound "key missing tidak ada"` | sama persis |
| `Unavailable "maintenance"` | sama persis |
| `InvalidArgument "format key salah"` | `Internal "backend gagal"` |

5. Key `slow`: backend menunggu sampai ctx-nya selesai. Dengan timeout klien 200 ms, seluruh rantai harus berhenti (klien mendapat `DeadlineExceeded`, backend melihat ctx selesai). Jika kamu memakai `context.Background()`, backend menunggu 3 detik dan test gagal.

<details><summary>Petunjuk</summary>

- Pakai `ctx` yang diterima handler untuk memanggil `f.Backend.Lookup(ctx, ...)`; deadline ikut otomatis.
- `metadata.FromIncomingContext(ctx)` → `md.Get("x-request-id")` → `metadata.AppendToOutgoingContext(ctx, "x-request-id", v[0])`. Ingat: incoming tidak otomatis menjadi outgoing.
- `switch status.Code(err)` untuk memilih error yang diteruskan. Kenapa `InvalidArgument` tidak diteruskan? Lihat materi 3.2.

</details>

---

## Soal 4 — Header & trailer ⭐⭐

**Test:** `TestSoal04HeaderTrailer`

Server `Meta.Ping`:

- Baca metadata masuk `x-client` (tidak ada → `"anon"`).
- Header `x-server: lab`.
- Trailer `x-echo-client: <x-client>`, **juga saat gagal**.
- `req.Fail` → `FailedPrecondition "diminta gagal"`, selain itu `PingReply{"pong"}`.

Client `PingWithMeta(ctx, cc, client, fail)`: kirim `x-client`, kembalikan nilai header `x-server` dan trailer `x-echo-client`. Test client memakai server palsu yang mengirim `x-server: fake` dan `x-echo-client: fake:[<client>]`, dan memeriksa bahwa trailer tetap terbaca saat RPC gagal.

<details><summary>Petunjuk</summary>

- Server: `grpc.SetHeader(ctx, metadata.Pairs(...))` dan `grpc.SetTrailer(ctx, ...)`. Panggil `SetTrailer` **sebelum** memeriksa `req.Fail`, supaya trailer ikut di jalur error.
- Client: `cc.Invoke(ctx, "/lab.Meta/Ping", req, reply, grpc.Header(&hdr), grpc.Trailer(&trl))`. Isi `hdr` dan `trl` tersedia setelah `Invoke` kembali, berhasil maupun gagal.

</details>

---

## Soal 5 — Retry dengan idempotensi ⭐⭐⭐

**Test:** `TestSoal05Retry`

Implementasikan retry manual:

- `idempotent == false` → **sekali saja**, apa pun hasilnya.
- `idempotent == true` → ulangi hanya untuk `Unavailable`, `ResourceExhausted`, `Aborted` (pakai `CodeOf`, jadi status yang dibungkus juga dikenali).
- Maksimal `MaxAttempts` percobaan (`< 1` dianggap 1).
- Jeda ke-n = `min(InitialBackoff × Multiplier^(n-1), MaxBackoff)`.
- Jika ctx selesai sebelum percobaan atau saat menunggu jeda → kembalikan status dari context (`DeadlineExceeded`/`Canceled`) **tepat saat itu**, tanpa menunggu jeda habis.

Dengan `{MaxAttempts: 4, InitialBackoff: 10ms, MaxBackoff: 50ms, Multiplier: 3}` dan call yang selalu `Unavailable`:

```
percobaan pada: 0ms, 10ms, 40ms, 90ms   (jeda 10, 30, 50←dibatasi dari 90)
hasil: error Unavailable dari percobaan ke-4
```

Dengan ctx timeout 25 ms: percobaan pada 0 ms dan 10 ms, lalu berhenti tepat di 25 ms dengan `DeadlineExceeded`.

<details><summary>Petunjuk</summary>

Tunggu jeda dengan `select { case <-ctx.Done(): ...; case <-timer.C: }`, jangan `time.Sleep` (tidak bisa disela ctx). Pakai `time.NewTimer` dan `Stop()` di jalur ctx supaya timer tidak bocor. `status.FromContextError(ctx.Err()).Err()` memberi status yang tepat. Retry ini sengaja tanpa jitter supaya deterministik; materi 6.3 menjelaskan kenapa production butuh jitter.

</details>

---

## Soal 6 — Cancellation di server streaming ⭐⭐

**Test:** `TestSoal06Cancellation`

`Ticker.Watch` mengirim `Tick{N: 1}, {N: 2}, ...` setiap `IntervalMs` (tick pertama setelah satu interval). Berhenti **segera** saat ctx stream selesai dan kembalikan status dari context.

```
interval 100ms, deadline 350ms → tick 1, 2, 3 pada 100, 200, 300ms; return DeadlineExceeded tepat di 350ms
interval 100ms, cancel di 250ms → tick 1, 2; return Canceled tepat di 250ms
IntervalMs <= 0                 → InvalidArgument
```

Test juga menjalankan Watch lewat gRPC sungguhan (bufconn): klien menerima 2 tick, lalu cancel; handler server harus selesai dengan `Canceled`.

<details><summary>Petunjuk</summary>

`time.NewTicker` + `defer t.Stop()`, lalu loop `select` pada `ctx.Done()` dan `t.C`. Handler yang hanya `time.Sleep` lalu `Send` akan terlambat menyadari pembatalan (dan gagal di test jam palsu yang memeriksa waktu selesai secara tepat).

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan `errdetails.BadRequest` ke `ToStatus` untuk error validasi, dan baca di klien dengan `status.Convert(err).Details()`.
2. Tulis interceptor server yang memberi deadline default 5 detik untuk request tanpa deadline (gunakan `Budget`).
3. Tambahkan jitter ke `Retry` ("full jitter": jeda acak antara 0 dan nilai eksponensial) dan pikirkan cara mengujinya tanpa membuat test flaky (petunjuk: injeksikan sumber angka acak).

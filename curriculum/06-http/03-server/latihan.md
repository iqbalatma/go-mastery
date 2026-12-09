# Latihan: http.Server: Timeout, Graceful Shutdown & Limit

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/06-http/03-server/`.

Test menjalankan server sungguhan di `127.0.0.1` dengan port acak (`net.Listen("tcp", "127.0.0.1:0")`) atau `httptest`, tanpa jaringan luar. Setiap klien test punya timeout, jadi stub yang belum diisi akan gagal dalam beberapa detik, bukan menggantung. Seluruh paket selesai dalam sekitar 10 detik saat semua soal masih stub, dan sekitar 2 detik saat semua benar.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar. Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — NewServer ⭐

**Test:** `TestPemanasan01NewServer`

Kembalikan `*http.Server` dengan konfigurasi production:

| Field | Nilai |
|---|---|
| `Addr` | `addr` |
| `Handler` | `h` |
| `ReadHeaderTimeout` | 5s |
| `ReadTimeout` | 10s |
| `WriteTimeout` | 30s |
| `IdleTimeout` | 120s |
| `MaxHeaderBytes` | 1 MiB (`1 << 20`) |

<details><summary>Petunjuk</summary>

Struct literal biasa. Perhatikan: jika `Handler` nil, server memakai `http.DefaultServeMux`, dan test memeriksa itu.

</details>

---

## Pemanasan 2 — Serve ⭐

**Test:** `TestPemanasan02Serve`

`Serve(srv, ln)` menjalankan `srv.Serve(ln)` dan menerjemahkan hasilnya:

- `http.ErrServerClosed` (karena `Shutdown`/`Close`) → `nil`.
- Error lain (misalnya listener sudah ditutup) → kembalikan apa adanya.

Test mengirim request, memanggil `Shutdown`, dan memastikan `Serve` kembali dengan `nil`.

<details><summary>Petunjuk</summary>

`if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) { return err }`. Ingat: `Serve` **selalu** mengembalikan error non-nil.

</details>

---

## Soal 1 — EchoLimited ⭐

**Test:** `TestSoal01EchoLimited`

Handler yang mengembalikan body request apa adanya, dengan batas `max` byte:

```
batas 10, body "halo"         → 200 "halo"
batas 10, body "0123456789"   → 200 "0123456789"   (tepat di batas)
batas 10, body 11 byte        → 413 "request body too large\n"
batas 10, body 1 MiB          → 413
```

Gunakan `http.MaxBytesReader`. Solusi dengan `io.LimitReader` akan memotong body diam-diam dan mengembalikan 200, dan test akan gagal. Ini sengaja: lihat tabel perbandingan di materi bagian 2.

<details><summary>Petunjuk</summary>

`b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, max))`, lalu `var mbe *http.MaxBytesError; if errors.As(err, &mbe) { http.Error(w, "request body too large", 413); return }`.

</details>

---

## Soal 2 — WithTimeout ⭐

**Test:** `TestSoal02WithTimeout`

Batasi waktu handler menjadi `d`:

- Handler cepat: status, header, dan body diteruskan utuh (`201`, `X-Custom: 1`, `"cepat"`).
- Handler lambat: klien menerima **503** dengan body persis `{"error":"timeout"}` sekitar `d` setelah request masuk, dan `r.Context()` milik handler selesai dengan `context.DeadlineExceeded`.

<details><summary>Petunjuk</summary>

Standard library sudah punya ini. Baca materi bagian 3, termasuk konsekuensinya: kenapa handler tetap berjalan setelah timeout?

</details>

---

## Soal 3 — Run dengan Graceful Shutdown ⭐⭐

**Test:** `TestSoal03Run`

`Run(ctx, srv, ln, grace)` menjalankan server sampai `ctx` dibatalkan (di `main`, `ctx` berasal dari `signal.NotifyContext`):

1. Jalankan `srv.Serve(ln)` di goroutine.
2. Jika `Serve` gagal **sebelum** `ctx` selesai (misalnya listener rusak), kembalikan error itu segera.
3. Saat `ctx` selesai: `srv.Shutdown` dengan batas waktu `grace`.
   - Selesai tepat waktu → tunggu `Serve` kembali, return `nil`.
   - Melewati `grace` → `srv.Close()` lalu kembalikan error yang membungkus error Shutdown, sehingga `errors.Is(err, context.DeadlineExceeded)` bernilai true.

Test memeriksa tiga skenario:

| Skenario | Harapan |
|---|---|
| Request 200 ms sedang berjalan saat `ctx` dibatalkan, grace 2s | Klien menerima `200 "selesai"`, `Run` → `nil` |
| Handler macet, grace 100 ms | `Run` kembali < 1s dengan error `DeadlineExceeded` |
| Listener sudah ditutup | `Run` langsung kembali dengan error, tanpa menunggu `ctx` |

<details><summary>Petunjuk</summary>

- `errc := make(chan error, 1)` untuk hasil `Serve` (ber-buffer, supaya goroutine tidak bocor).
- `select` antara `<-errc` dan `<-ctx.Done()`.
- Context untuk Shutdown dibuat dari `context.Background()`, **bukan** dari `ctx` (yang sudah dibatalkan).
- Bungkus error dengan `fmt.Errorf("shutdown: %w", err)`.

</details>

---

## Soal 4 — ConnTracker ⭐⭐

**Test:** `TestSoal04ConnTracker`

`ConnTracker` memberi setiap koneksi TCP ID unik (mulai 1) dan menghitung koneksi yang masih terbuka.

- `Install(srv)` memasang `srv.ConnContext` (menaruh ID ke context koneksi) dan `srv.ConnState` (menghitung koneksi). Jika `srv` **sudah** punya `ConnContext`/`ConnState`, keduanya tetap harus dipanggil (test memasang `ConnState` lebih dulu).
- `ConnID(ctx)` mengembalikan ID dari context request, atau 0.
- `Active()` = koneksi yang sudah `StateNew` dan belum `StateClosed`/`StateHijacked`.
- Zero value siap pakai dan aman untuk concurrency.

Test mengirim 3 request lewat satu klien (keep-alive: ID harus sama), 1 request dari klien kedua (ID berbeda), memeriksa `Active() == 2`, lalu menutup koneksi idle kedua klien dan menunggu `Active() == 0`.

<details><summary>Petunjuk</summary>

- ID: `atomic.Uint64` dengan `Add(1)` di dalam `ConnContext`, simpan dengan `context.WithValue` dan key bertipe privat.
- Hitungan: `map[net.Conn]struct{}` + mutex. Tambah di `StateNew`, hapus di `StateClosed` dan `StateHijacked`. (Counter biasa juga bisa, tapi map lebih tahan terhadap callback yang terduplikasi.)
- Simpan fungsi lama dulu: `prev := srv.ConnState`, lalu panggil `prev(c, s)` di dalam fungsi baru jika tidak nil.

</details>

---

## Soal 5 — Shutdown yang Membatalkan Long-Poll ⭐⭐⭐

**Test:** `TestSoal05GracefulServer`

Masalah: `Shutdown` menunggu request aktif selesai, tapi **tidak** membatalkan context request. Handler long-poll yang menunggu `r.Context().Done()` (atau event yang tidak kunjung datang) akan menahan Shutdown sampai batas waktunya habis.

`NewGracefulServer(h)` harus mengembalikan server yang:

- Context setiap request **dibatalkan saat Shutdown dimulai**.
- `ReadHeaderTimeout` terisi.

Test: handler long-poll sedang menunggu, lalu `Shutdown` dengan batas 1,5 detik. Harapan: `Shutdown` kembali `nil` dalam < 1 detik dan handler melihat pembatalan context.

<details><summary>Petunjuk</summary>

Dua field/method `http.Server` yang belum banyak dipakai: `BaseContext` (context induk semua request) dan `RegisterOnShutdown` (fungsi yang dipanggil saat Shutdown dimulai). Buat `context.WithCancel`, kembalikan context-nya dari `BaseContext`, daftarkan `cancel` ke `RegisterOnShutdown`. Lihat materi bagian 4, termasuk trade-off-nya.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis test yang membuktikan `ReadHeaderTimeout` menutup koneksi Slowloris: buka `net.Dial`, kirim header tanpa baris kosong penutup, dan ukur kapan server menutup koneksi.
2. Ubah `Run` supaya menerima daftar fungsi cleanup (`func(context.Context) error`) yang dijalankan **setelah** Shutdown selesai, berurutan, dengan sisa waktu grace yang sama.
3. Gabungkan `ConnTracker` dan Soal 5: buat versi yang hanya membatalkan request yang sudah berjalan lebih dari N detik saat shutdown, dan biarkan request pendek selesai normal.

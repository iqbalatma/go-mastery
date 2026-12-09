# Latihan: Deadline, Timeout & AfterFunc

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/05-context/02-deadline/`.

**Catatan test:** semua test punya batas waktu, jadi implementasi yang macet akan gagal dengan pesan "tidak selesai dalam ...", bukan hang. Test `Tidur` memakai `testing/synctest` (jam palsu): durasi diukur **persis**, dan "tidur satu jam" selesai seketika. Test lain memakai server lokal `httptest` dan `net.Pipe`, tanpa jaringan eksternal.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (`Deadline()`, `WithTimeout`, `defer cancel()`). Soal 1–6 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — SisaWaktu ⭐

**Test:** `TestPemanasan01SisaWaktu`

Kembalikan sisa waktu sampai deadline `ctx`.

| ctx | Output |
|---|---|
| `context.Background()` | `(0, false)` |
| `WithTimeout(bg, time.Hour)` | `(≈1h, true)` |
| deadline sudah lewat satu menit | `(0, true)` (bukan negatif) |

<details><summary>Petunjuk</summary>

`dl, ok := ctx.Deadline()`, lalu `time.Until(dl)`. Built-in `max(x, 0)` (Go 1.21+) memotong nilai negatif.

</details>

---

## Pemanasan 2 — PanggilDenganTimeout ⭐

**Test:** `TestPemanasan02PanggilDenganTimeout`

Panggil `fn` dengan context turunan dari `ctx` yang punya batas waktu `d`, dan teruskan error dari `fn` apa adanya. Context turunan harus sudah dibatalkan saat fungsimu return.

```go
err := PanggilDenganTimeout(ctx, 30*time.Millisecond, func(ctx context.Context) error {
    <-ctx.Done()
    return ctx.Err()
})
// err: context deadline exceeded (sekitar 30ms)
```

Test juga memeriksa bahwa deadline induk yang lebih pendek tetap berlaku: dengan induk 50 ms dan `d` satu jam, `fn` harus melihat sisa waktu ≤ 50 ms.

<details><summary>Petunjuk</summary>

Tiga baris: `WithTimeout`, `defer cancel()`, `return fn(ctx)`. Aturan "anak tidak melebihi induk" sudah ditangani package context.

</details>

---

## Soal 1 — Tidur ⭐

**Test:** `TestSoal01Tidur`

Versi `time.Sleep` yang bisa diinterupsi.

- Selesai karena `d` habis: `nil`.
- Selesai karena `ctx`: `ctx.Err()`.
- `d <= 0`: langsung `ctx.Err()` (nil jika ctx masih hidup).

```go
Tidur(ctx, 3*time.Second)       // nil, tepat setelah 3 detik
Tidur(ctxTimeout1s, time.Hour)  // context.DeadlineExceeded, tepat setelah 1 detik
```

Karena test memakai jam palsu, durasinya harus **persis**. Jangan memakai polling atau `time.Sleep` dalam potongan kecil.

<details><summary>Petunjuk</summary>

`time.NewTimer(d)`, `defer t.Stop()`, lalu `select` pada `t.C` dan `ctx.Done()`. Lihat "Menunggu dengan hormat" di bagian Dasar.

</details>

---

## Soal 2 — Klasifikasi ⭐

**Test:** `TestSoal02Klasifikasi`

Kelompokkan error untuk label metrik:

| Error | Output |
|---|---|
| `nil` | `"ok"` |
| membungkus `context.DeadlineExceeded` | `"timeout"` |
| membungkus `context.Canceled` | `"dibatalkan"` |
| punya method `Timeout() bool` yang `true` (misalnya `os.ErrDeadlineExceeded`, `net.Error`) | `"timeout"` |
| selain itu | `"error"` |

Test memakai error yang dibungkus berlapis, `*url.Error`, `errors.Join`, dan tipe error buatan sendiri yang `Timeout()`-nya `false`.

<details><summary>Petunjuk</summary>

`errors.Is` untuk dua error context. Untuk interface: `var te interface{ Timeout() bool }` lalu `errors.As(err, &te) && te.Timeout()`. Urutan pengecekan penting: cek `DeadlineExceeded` sebelum interface `Timeout()`. Lihat bagian 3 materi.

</details>

---

## Soal 3 — BudgetHop ⭐⭐

**Test:** `TestSoal03BudgetHop`

Siapkan context untuk satu hop, dengan menyisakan `cadangan` untuk pemanggil.

```go
// induk: deadline D (1 detik dari sekarang)
ctx, cancel, err := BudgetHop(induk, 200*time.Millisecond)
// ctx.Deadline() == D - 200ms, tepat

// induk tinggal 100ms, cadangan 200ms
ctx, cancel, err := BudgetHop(induk, 200*time.Millisecond)
// nil, nil, ErrBudgetHabis

// induk tanpa deadline
ctx, cancel, err := BudgetHop(induk, time.Second)
// ctx tanpa deadline, tetap ikut batal saat induk batal
```

<details><summary>Petunjuk</summary>

Bagian 4 materi berisi implementasinya hampir lengkap. Perhatikan bahwa deadline anak dihitung dari **deadline induk** (`dl.Add(-cadangan)`), bukan dari `time.Now()`, supaya hasilnya tepat.

</details>

---

## Soal 4 — Ambil ⭐⭐

**Test:** `TestSoal04Ambil`

GET ke `url` dengan `client` yang diberikan, dengan batas waktu `batas` untuk **seluruh** proses, termasuk membaca body.

- 2xx: kembalikan seluruh body.
- Status lain: error yang membungkus `ErrStatus` (sertakan kode status di pesan).
- Timeout: `errors.Is(err, context.DeadlineExceeded)`.
- Tutup body response.

Server uji punya endpoint `/cepat`, `/lambat` (tidak pernah membalas dalam 3 detik), `/rusak` (503), dan `/bertahap` (header langsung terkirim, body menyusul dalam 4 potongan selang 40 ms). Endpoint terakhir menangkap bug "cancel sebelum body dibaca" dari bagian 9 materi.

<details><summary>Petunjuk</summary>

`WithTimeout` + `defer cancel()`, `http.NewRequestWithContext`, `client.Do`, `defer resp.Body.Close()`, cek `resp.StatusCode`, lalu `io.ReadAll(resp.Body)` **di dalam** fungsi ini. Bungkus error status dengan `fmt.Errorf("...: %w", ErrStatus)`.

</details>

---

## Soal 5 — Cancellable (generik) ⭐⭐

**Test:** `TestSoal05Cancellable`

Jalankan `fn` (yang tidak menerima context) sehingga pemanggil bisa berhenti menunggu saat `ctx` selesai.

```go
v, err := Cancellable(ctx, func() (Laporan, error) {
    return legacy.BuatLaporan() // tidak bisa dibatalkan
})
```

Test memastikan dua hal: fungsimu kembali sekitar 30 ms saat ctx timeout, dan setelah `fn` akhirnya selesai, **goroutine-nya ikut keluar** (test menghitung `runtime.NumGoroutine()`).

<details><summary>Petunjuk</summary>

Bagian 7 materi. Kuncinya ada pada satu angka di `make(chan hasil, ?)`. Coba dulu tanpa buffer dan lihat pesan test-nya.

</details>

---

## Soal 6 — BacaDenganContext ⭐⭐⭐

**Test:** `TestSoal06BacaDenganContext`

Buat `conn.Read(buf)` bisa dibatalkan lewat `ctx`, memakai `context.AfterFunc`.

- Read selesai normal: kembalikan hasilnya apa adanya.
- `ctx` batal saat Read menunggu: kembalikan `(n, ctx.Err())`, bukan `i/o timeout`.
- Setelah return, koneksi harus bisa dibaca lagi dengan context baru (read deadline di-reset).
- `ctx` sudah batal sejak awal: segera kembali dengan `ctx.Err()`.

Test memakai `net.Pipe()`, yang mendukung `SetReadDeadline`.

<details><summary>Petunjuk</summary>

Bagian 6 materi. Di callback: `conn.SetReadDeadline(time.Now())` lalu tutup sebuah channel. Setelah `Read`: jika `stop()` mengembalikan `false`, tunggu channel itu, reset deadline dengan `conn.SetReadDeadline(time.Time{})`, dan kembalikan `ctx.Err()`. Kenapa harus menunggu callback dulu sebelum reset? Pikirkan urutan kejadian kalau callback masih berjalan.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis `Retry(ctx, n, fn)` dengan exponential backoff + jitter yang memakai `Tidur`, lalu test dengan `synctest` bahwa total waktunya tidak pernah melewati deadline ctx.
2. Buat middleware HTTP yang membaca header `X-Request-Timeout` (misalnya `350ms`), membatasinya maksimal 5 detik, lalu memasang `WithTimeout` pada `r.Context()`.
3. Implementasikan `WaitCond(ctx, cond *sync.Cond, ready func() bool) error` yang memakai `context.AfterFunc` untuk membangunkan `cond.Wait()` saat ctx batal.

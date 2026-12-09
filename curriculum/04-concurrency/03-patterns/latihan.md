# Latihan: Pola: Pipeline, Fan-in/out, Worker Pool, Semaphore

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/04-concurrency/03-patterns/`.

**Aturan main:**

- Jangan pakai `golang.org/x/sync` (errgroup, semaphore). Bangun polanya dari channel, `sync.WaitGroup`, `sync.Once`, dan `context`. Topik berikutnya membahas errgroup.
- Semua test dijalankan dengan `-race`, punya timeout, dan beberapa memeriksa **goroutine bocor** (jumlah goroutine harus kembali seperti semula setelah test).
- Soal 3, 4, dan 5 memakai `testing/synctest` (jam palsu). Durasi diperiksa dengan tepat, misalnya "20 item, 4 bersamaan, 10ms per item = tepat 50ms". Kalau implementasimu meninggalkan goroutine yang terblok selamanya, synctest akan panic dengan pesan `blocked goroutines remain`.

**Mulai dari sini:** dua soal **Pemanasan** melatih generator dan tahap pipeline dari bagian 🌱 Dasar. Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — Hitung ⭐

**Test:** `TestPemanasan01Hitung`

Generator: kembalikan channel yang mengirim `0, 1, ..., n-1`, lalu ditutup.

```go
for v := range Hitung(3) {
    fmt.Print(v, " ") // 0 1 2
}
Hitung(0)  // channel langsung ditutup
Hitung(-3) // channel langsung ditutup
```

<details><summary>Petunjuk</summary>

Ikuti tiga langkah generator di materi Dasar: `out := make(chan int)`, goroutine dengan `defer close(out)` yang mengirim nilai, lalu `return out`. Untuk n negatif, `for i := range max(n, 0)` tidak berjalan sama sekali.

</details>

---

## Pemanasan 2 — Kuadratkan ⭐

**Test:** `TestPemanasan02Kuadratkan`

Satu tahap pipeline: baca setiap nilai dari `in`, kirim kuadratnya, dengan urutan sama. Output ditutup setelah `in` ditutup.

```go
Kuadratkan(Hitung(4)) // menghasilkan 0 1 4 9, lalu ditutup
```

<details><summary>Petunjuk</summary>

Sama dengan contoh `kuadrat` di materi Dasar: goroutine dengan `defer close(out)` dan `for v := range in { out <- v * v }`.

</details>

---

## Soal 1 — Pipeline yang Bisa Dibatalkan ⭐⭐

**Test:** `TestSoal01PipelineBatal`

Implementasikan dua tahap:

- `Angka(ctx, start)`: mengirim `start, start+1, ...` **tanpa henti** sampai `ctx` dibatalkan, lalu menutup output.
- `Kali(ctx, in, k)`: mengirim `v*k` untuk setiap `v` dari `in`. Output ditutup saat `in` ditutup **atau** `ctx` dibatalkan.

```go
ctx, cancel := context.WithCancel(context.Background())
out := Kali(ctx, Angka(ctx, 1), 10)
// ambil 5 nilai: 10 20 30 40 50
cancel()
// out harus ditutup tak lama kemudian, dan semua goroutine berhenti
```

Test juga menjalankan kasus paling kejam: pipeline dibuat, **tidak ada yang membaca output sama sekali**, lalu `ctx` dibatalkan. Semua goroutine harus tetap bisa berhenti (test memeriksa jumlah goroutine).

<details><summary>Petunjuk</summary>

Setiap operasi yang bisa memblok harus berada di `select` bersama `ctx.Done()`. Di `Kali`, ada dua: menerima dari `in` **dan** mengirim ke `out`. Lihat contoh `kali` di materi bagian 2: `select` di dalam `select`. Jangan pakai `for v := range in`, karena penerimaan itu tidak bisa dibatalkan.

</details>

---

## Soal 2 — GabungSemua (Fan-in) ⭐⭐

**Test:** `TestSoal02GabungSemua`

Teruskan semua nilai dari sejumlah channel input ke satu output.

- Output ditutup setelah **semua** input ditutup.
- Atau segera setelah `ctx` dibatalkan, **walaupun ada input yang tidak pernah ditutup**.
- Tanpa input sama sekali → output langsung ditutup.

```go
out := GabungSemua(ctx, a, b, c) // a: 1,2,3   b: 10,20   c: 100..400
// out menghasilkan kesembilan nilai dalam urutan apa pun, lalu ditutup
```

<details><summary>Petunjuk</summary>

Satu goroutine penerus per input (`wg.Go`), dan satu goroutine penutup: `go func() { wg.Wait(); close(out) }()`. Supaya bisa berhenti saat input macet, penerus tidak boleh memakai `for v := range ch`. Pakai `select` pada penerimaan **dan** pengiriman, seperti Soal 1. Dengan nol input, `wg.Wait()` langsung selesai, jadi output langsung ditutup tanpa kasus khusus.

</details>

---

## Soal 3 — ProsesBerbatas ⭐⭐

**Test:** `TestSoal03ProsesBerbatas`

Jalankan `f` untuk setiap item dengan **paling banyak `n`** pemanggilan bersamaan, dan kembalikan hasil sesuai urutan input.

```go
items := []string{"a", "b", "c", "d"}
ProsesBerbatas(items, 2, strings.ToUpper) // [A B C D], paling banyak 2 f berjalan bersamaan
```

Test (dengan synctest) memakai 20 item dan `f` yang tidur 10ms:

| `n` | Puncak bersamaan | Durasi |
|---|---|---|
| 4 | tepat 4 | tepat 50ms |
| 1 | 1 | 200ms |
| 0 (dianggap 1) | 1 | 200ms |
| 100 | 20 | 10ms |

Implementasi yang menjalankan semuanya sekaligus akan gagal karena puncaknya 20. Implementasi yang terlalu hati-hati (misalnya memproses per gelombang dan menunggu satu gelombang selesai) mungkin lolos di test ini, tapi pikirkan: apa yang terjadi jika durasi `f` berbeda-beda?

<details><summary>Petunjuk</summary>

Semaphore dari buffered channel (materi bagian 4, versi B): `sem <- struct{}{}` **sebelum** `wg.Go`, dan `<-sem` di `defer` di dalam goroutine. Hasil ditulis ke `out[i]`. Atau worker pool dengan `n` worker yang mengambil index dari channel `jobs`. Keduanya benar.

</details>

---

## Soal 4 — Semaphore ⭐⭐

**Test:** `TestSoal04Semaphore`

Bungkus pola semaphore menjadi tipe yang bisa dipakai ulang:

```go
s := NewSemaphore(2)
s.TryAcquire() // true
s.TryAcquire() // true
s.TryAcquire() // false: izin habis, tidak menunggu
s.Release()
s.TryAcquire() // true

ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
err := s.Acquire(ctx) // izin habis → menunggu → context.DeadlineExceeded setelah 50ms
```

- `NewSemaphore(n)` dengan `n <= 0` dianggap 1.
- `Acquire` yang gagal karena `ctx` **tidak boleh** mengambil izin.
- Test menjalankan 50 goroutine yang berebut 3 izin dan memeriksa puncak pemegang izin.

<details><summary>Petunjuk</summary>

Field satu saja: `ch chan struct{}` berkapasitas n. `Acquire`: `select` antara `s.ch <- struct{}{}` dan `<-ctx.Done()`. `TryAcquire`: `select` dengan `default`. `Release`: `<-s.ch`.

Bonus: jika `ctx` sudah dibatalkan **dan** izin tersedia, `select` memilih acak. Periksa `ctx.Err()` lebih dulu supaya `Acquire` dengan context yang sudah mati selalu gagal.

</details>

---

## Soal 5 — AmbilHarga: Bounded Parallelism ke API Eksternal ⭐⭐⭐

**Test:** `TestSoal05AmbilHarga`

Ini skenario dari materi bagian 5. Panggil `fetch(ctx, id)` untuk setiap id:

1. Paling banyak `limit` pemanggilan bersamaan (`limit <= 0` dianggap 1).
2. Hasil sesuai urutan `ids`.
3. Jika satu `fetch` gagal: batalkan context yang diteruskan ke `fetch` lain, jangan memulai `fetch` baru, tunggu yang sedang berjalan, lalu kembalikan `(nil, error pertama)`.
4. Jika `ctx` induk dibatalkan: kembalikan `(nil, ctx.Err())`.
5. Semua goroutine sudah selesai saat fungsi return.

Yang diperiksa test (synctest, 12 id):

| Skenario | Harapan |
|---|---|
| Semua sukses, limit 3, fetch 10ms | hasil berurutan, puncak tepat 3, durasi tepat 40ms |
| Pemanggilan ke-3 gagal di t=15ms, limit 2 | `errors.Is(err, errGagal)` (bukan `context.Canceled`), hasil `nil`, return tepat di 15ms, paling banyak 6 fetch dimulai dengan ctx yang masih hidup |
| ctx induk timeout 25ms, limit 2 | `(nil, context.DeadlineExceeded)` tepat di 25ms |
| `ids` kosong | `([], nil)` |

<details><summary>Petunjuk</summary>

- `ctx, cancel := context.WithCancel(ctx)` + `defer cancel()`.
- Semaphore seperti Soal 3, tapi menunggu izin di dalam `select` bersama `ctx.Done()` supaya loop berhenti memulai fetch baru setelah ada error.
- Simpan error pertama dengan `sync.Once`: `once.Do(func() { firstErr = err; cancel() })`. Alternatifnya `context.WithCancelCause` lalu `context.Cause(ctx)`.
- `wg.Wait()` sebelum memeriksa `firstErr` dan `ctx.Err()`.
- Membaca `firstErr` setelah `wg.Wait()` aman tanpa lock: `Wait` memberi relasi happens-before.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan rate limit ke `AmbilHarga` dengan `golang.org/x/time/rate`: paling banyak 20 request per detik, selain batas concurrency. Di mana `limiter.Wait(ctx)` sebaiknya dipanggil?
2. Tulis ulang Soal 5 dengan `errgroup.WithContext` + `g.SetLimit(limit)`. Berapa baris yang hilang? Perilaku apa yang berbeda?
3. Ubah `ProsesBerbatas` menjadi versi streaming yang mengirim hasil ke channel **sesuai urutan input** secepat mungkin (reorder buffer, materi bagian 6), lalu batasi memori `tunda` dengan jendela.

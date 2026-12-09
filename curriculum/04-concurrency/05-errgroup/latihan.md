# Latihan: errgroup & Structured Concurrency

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/04-concurrency/05-errgroup/`.

**Aturan main:** boleh memakai `golang.org/x/sync/errgroup`, `golang.org/x/sync/singleflight`, `sync`, `sync/atomic`, `context`, dan `errors`. Semua test dijalankan dengan `-race`, jadi solusi yang "benar tapi ada data race" akan gagal. Prinsip structured concurrency berlaku di semua soal: **saat fungsimu kembali, semua goroutine yang ia mulai harus sudah selesai.** Beberapa test memeriksa ini secara langsung.

Test diberi batas waktu. Kalau implementasimu deadlock atau tidak membatalkan pekerjaan lain, test akan gagal dengan pesan "tidak selesai dalam ...", bukan menggantung.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (Group, Wait, hasil per index). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — JalankanSemua ⭐

**Test:** `TestPemanasan01JalankanSemua`

Jalankan setiap task di goroutine-nya sendiri, tunggu **semua** selesai, kembalikan error pertama.

```go
err := JalankanSemua([]func() error{
    func() error { time.Sleep(50 * time.Millisecond); return nil },
    func() error { return errBoom },
})
// err == errBoom, dan saat itu task pertama SUDAH selesai
JalankanSemua(nil) // nil
```

Test memeriksa tiga hal: error pertama dikembalikan, semua task sudah selesai saat fungsi kembali, dan task benar-benar berjalan **bersamaan** (task di test saling menunggu, jadi versi berurutan akan gagal).

<details><summary>Petunjuk</summary>

Tiga baris inti: `var g errgroup.Group`, `g.Go(task)` untuk setiap task, `return g.Wait()`. Karena tipe task sudah `func() error`, kamu bisa langsung `g.Go(t)`.

</details>

---

## Pemanasan 2 — KuadratParalel ⭐

**Test:** `TestPemanasan02KuadratParalel`

Hitung kuadrat setiap elemen, satu goroutine per elemen, dengan urutan hasil sama seperti input.

```go
KuadratParalel([]int{1, 2, 3})     // [1 4 9]
KuadratParalel([]int{-4, 0, 5})    // [16 0 25]
KuadratParalel(nil)                // [] (len 0)
```

Test memakai 1000 elemen dan dijalankan dengan `-race`. `append` dari banyak goroutine akan ketahuan.

<details><summary>Petunjuk</summary>

Siapkan `out := make([]int, len(nums))`, lalu di setiap goroutine tulis `out[i] = n * n`. Baca `out` hanya setelah `Wait`.

</details>

---

## Soal 1 — AmbilSemua ⭐⭐

**Test:** `TestSoal01AmbilSemua`

Pola handler agregasi: panggil `fetch(ctx, id)` untuk semua id **bersamaan**, kembalikan hasil sesuai urutan `ids`.

- Jika satu `fetch` gagal, `ctx` milik `fetch` lain harus **dibatalkan**, dan fungsi mengembalikan `(nil, errorPertama)`. Error-nya harus error asli, bukan `context.Canceled`.
- Fungsi baru boleh kembali setelah semua `fetch` selesai.
- `ids` kosong → slice kosong **non-nil**, `nil`.

```go
fetch := func(ctx context.Context, id int) (string, error) { return fmt.Sprintf("user-%d", id), nil }
AmbilSemua(ctx, []int{3, 1, 2}, fetch) // [user-3 user-1 user-2], nil
```

Di test pembatalan, empat `fetch` menunggu `ctx.Done()` selama maksimal 3 detik, dan satu `fetch` gagal setelah 20ms. Fungsimu harus kembali jauh sebelum 1 detik.

<details><summary>Petunjuk</summary>

`g, gctx := errgroup.WithContext(ctx)`, lalu teruskan `gctx` ke `fetch`. Tulis hasil ke `out[i]`. Setelah `Wait`, kalau ada error kembalikan `nil, err`.

</details>

---

## Soal 2 — ProsesTerbatas ⭐⭐

**Test:** `TestSoal02ProsesTerbatas`

Panggil `fn(ctx, item)` untuk setiap item dengan **paling banyak `limit`** pemanggilan aktif bersamaan.

- `limit <= 0` berarti tanpa batas. (Ingat apa yang terjadi pada `SetLimit(0)`!)
- Kembalikan error pertama.
- Setelah ada error, item yang **belum dimulai** tidak boleh diproses. Contoh dengan `limit = 1` dan item `[1..10]` di mana item 3 gagal: hanya `1, 2, 3` yang diproses.
- `fn` menerima ctx yang dibatalkan begitu ada error.

Test mengukur puncak goroutine aktif dan mengharapkan **tepat** `limit` (tidak lebih, dan memang tercapai).

<details><summary>Petunjuk</summary>

`errgroup.WithContext` + `SetLimit` (hanya jika `limit > 0`). Di dalam goroutine, periksa `ctx.Err()` **sebelum** memanggil `fn`. Ini berhasil karena errgroup membatalkan ctx sebelum mengembalikan slot semaphore (lihat materi bagian 2).

</details>

---

## Soal 3 — Penampung (TryGo) ⭐⭐

**Test:** `TestSoal03Penampung`

Implementasikan load shedder kecil:

- `NewPenampung(kapasitas)` membuat penampung dengan kapasitas tetap.
- `Kirim(fn)` menjalankan `fn` di background dan mengembalikan `true`, atau langsung mengembalikan `false` jika kapasitas penuh. **Tidak boleh memblokir.** Task yang ditolak tidak boleh dijalankan sama sekali.
- `Tunggu()` menunggu semua task yang diterima dan mengembalikan error pertama.

```go
p := NewPenampung(2)
p.Kirim(lama)   // true
p.Kirim(lama)   // true
p.Kirim(cepat)  // false: penuh, ditolak
// setelah salah satu task lama selesai, Kirim diterima lagi
p.Tunggu()      // error pertama dari task yang diterima
```

Struct `Penampung` sengaja kosong: tambahkan field yang kamu butuhkan.

<details><summary>Petunjuk</summary>

Simpan `errgroup.Group` sebagai field (bukan pointer, zero value-nya valid), panggil `SetLimit` di constructor, `Kirim` = `TryGo`, `Tunggu` = `Wait`. Karena `Group` berisi `sync.WaitGroup`, `Penampung` tidak boleh disalin setelah dipakai: itulah kenapa constructor mengembalikan pointer.

</details>

---

## Soal 4 — Loader anti stampede ⭐⭐⭐

**Test:** `TestSoal04Loader`

Cache read-through yang aman dipakai dari banyak goroutine:

- `Get(key)`: jika ada di cache, kembalikan. Jika tidak, panggil `load(key)`, simpan hasilnya.
- **30 `Get("a")` bersamaan hanya boleh memicu 1 pemanggilan `load`.** Semua menerima nilai yang sama.
- **Error tidak di-cache:** `Get` berikutnya untuk key yang sama mencoba `load` lagi.
- Key berbeda memanggil `load` sendiri-sendiri.

```go
l := NewLoader(func(key string) (string, error) { return "nilai-" + key, nil })
l.Get("a") // "nilai-a" (load dipanggil)
l.Get("a") // "nilai-a" (dari cache)
```

<details><summary>Petunjuk</summary>

Field: fungsi `load`, `singleflight.Group`, `sync.RWMutex`, dan `map[string]string` (inisialisasi di `NewLoader`). Di `Get`: cek cache dengan `RLock`. Jika miss, panggil `sf.Do(key, ...)`; di dalamnya panggil `load`, dan jika sukses simpan ke map dengan `Lock`. Hasil `Do` bertipe `any`, jadi perlu type assertion `.(string)`. Pastikan fungsi di dalam `Do` mengembalikan string (misalnya `""`) juga saat error, supaya assertion tidak panic.

</details>

---

## Soal 5 — CariPertama (hedged request) ⭐⭐⭐

**Test:** `TestSoal05CariPertama`

Jalankan semua sumber bersamaan, kembalikan hasil sumber **pertama yang sukses**. Ini kebalikan dari errgroup:

| | errgroup.WithContext | CariPertama |
|---|---|---|
| Membatalkan saat | ada yang **gagal** | ada yang **sukses** |
| Hasil | error pertama | sukses pertama |

Aturan:

- Begitu ada yang sukses, ctx sumber lain dibatalkan.
- Sumber yang gagal **tidak** membatalkan yang lain (sumber cadangan harus tetap diberi kesempatan).
- Semua gagal → `errors.Join` semua error **sesuai urutan index** (test memeriksa string `"dns\ntimeout"`).
- `sumber` kosong → error non-nil.
- Fungsi baru boleh kembali setelah **semua** goroutine sumber selesai (test menghitungnya).

<details><summary>Petunjuk</summary>

`ctx, cancel := context.WithCancel(ctx)` + `defer cancel()`. Simpan error di `errs[i]`. Untuk sukses, gunakan `sync.Once` yang menyimpan hasil lalu memanggil `cancel()`. Tunggu semuanya dengan `sync.WaitGroup` (`wg.Go` di Go 1.25+). Jangan pakai `errgroup.WithContext` di sini: ia akan membatalkan sumber cadangan saat sumber pertama gagal.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Ubah `Loader` agar setiap pemanggil `Get(ctx, key)` bisa berhenti menunggu ketika ctx-nya sendiri dibatalkan, tanpa membatalkan pemanggilan bersama (petunjuk: `DoChan`).
2. Tambahkan TTL pada `Loader`, lalu pikirkan: apa yang terjadi saat key populer kedaluwarsa? Bagaimana "refresh sebelum kedaluwarsa" (probabilistic early expiration) membantu?
3. Baca source `errgroup.go` di `$(go env GOMODCACHE)/golang.org/x/sync@v0.25.0/errgroup/` dan `singleflight.go` di folder sebelahnya. Bandingkan dengan solusimu.

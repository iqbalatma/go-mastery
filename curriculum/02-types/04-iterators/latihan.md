# Latihan: Iterator: range-over-func, iter.Seq & Pull

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/02-types/04-iterators/`.

**Aturan main:** semua iterator wajib patuh pada kontrak `yield`: setelah `yield` mengembalikan `false`, berhenti dan jangan panggil lagi. Test sengaja sering melakukan `break` di tengah. Iterator yang "bandel" akan panic, dan panic itu dilaporkan sebagai kegagalan test. Package `slices`, `maps`, dan `iter` boleh dipakai. Jangan ubah `soal_test.go`.

Soal 4 memakai database SQLite in-memory (`modernc.org/sqlite`, murni Go, sudah ada di `go.mod`). Kamu tidak perlu menginstal apa pun.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (menulis `iter.Seq` dan `iter.Seq2`). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — Range ⭐

**Test:** `TestPemanasan01Range`

Hasilkan `start, start+step, start+2*step, ...` selama nilainya `< end`. Jika `step <= 0`, hasilnya kosong (jangan sampai loop tak hingga!).

```go
for v := range Range(0, 10, 3) { fmt.Print(v, " ") } // 0 3 6 9
Range(5, 1, 1)   // kosong
Range(0, 10, 0)  // kosong
```

<details><summary>Petunjuk</summary>

Pakai pola dari materi: `return func(yield func(int) bool) { for ... { if !yield(i) { return } } }`. Periksa `step <= 0` di awal closure.

</details>

---

## Pemanasan 2 — SortedPairs ⭐

**Test:** `TestPemanasan02SortedPairs`

Hasilkan pasangan `(key, value)` dari map dengan key terurut menaik, sebagai `iter.Seq2[string, int]`.

```go
for k, v := range SortedPairs(map[string]int{"jeruk": 3, "apel": 1}) {
    fmt.Println(k, v)
}
// apel 1
// jeruk 3
```

Test memanggilnya 20 kali, karena urutan map acak.

<details><summary>Petunjuk</summary>

`slices.Sorted(maps.Keys(m))` memberi key terurut. Lalu `yield(k, m[k])` untuk setiap key. Map `nil` aman: `maps.Keys(nil)` tidak menghasilkan apa-apa.

</details>

---

## Soal 1 — Filter, Map, Take ⭐⭐

**Test:** `TestSoal01FilterMapTake`

Tiga adapter lazy yang bisa disusun:

```go
Filter(seq, keep)  // hanya elemen yang lolos
Map(seq, f)        // f(v) untuk setiap v
Take(seq, n)       // paling banyak n elemen pertama

p := Take(Map(Filter(naturals, kelipatan3), kuadrat), 4) // 0 9 36 81
```

Syarat yang diuji:

- **Lazy**: pipeline di atas sumber **tak hingga** harus selesai, dan sumber hanya diminta 10 elemen (0..9).
- **`Take` tidak menarik elemen ekstra**: `Take(src, 3)` meminta tepat 3 elemen dari `src`. `Take(src, 0)` tidak meminta apa pun.
- **`break` diteruskan**: saat pemakai berhenti, sumber paling bawah ikut berhenti (defer-nya berjalan).

<details><summary>Petunjuk</summary>

Ketiganya punya bentuk yang sama: `return func(yield func(U) bool) { for v := range seq { ... if !yield(x) { return } } }`. Untuk `Take`, periksa `n <= 0` sebelum me-range, dan periksa "sudah n?" **setelah** `yield`, bukan sebelum mengambil elemen berikutnya. Lihat Pendalaman bagian 5.

</details>

---

## Soal 2 — Batch ⭐⭐

**Test:** `TestSoal02Batch`

Kelompokkan elemen menjadi slice berukuran `size` (batch terakhir boleh lebih pendek). Pola ini dipakai untuk bulk insert ke database per 500 baris, atau mengirim event ke message broker per batch.

```go
Batch(1..5, 2)   // [1 2] [3 4] [5]
Batch(src, 0)    // kosong
Batch(kosong, 3) // kosong: jangan hasilkan batch kosong []
```

- **Setiap batch harus slice baru.** Test mengumpulkan semua batch, lalu mengubah batch pertama dan memeriksa batch lain tidak ikut berubah.
- **Lazy**: batch pertama dikirim begitu penuh. Untuk sumber tak hingga dan `size` 3, sumber diminta tepat 3 elemen sebelum batch pertama sampai ke pemakai.

<details><summary>Petunjuk</summary>

Kumpulkan ke `buf`, `yield(buf)` saat `len(buf) == size`, lalu mulai `buf` baru (`buf = nil` atau `make` baru). Jangan `buf = buf[:0]`: itu memakai ulang backing array yang sama, sehingga batch yang disimpan pemakai akan tertimpa (lihat Tebak Output di tab Interview). Setelah loop, kirim sisa jika `len(buf) > 0`.

</details>

---

## Soal 3 — Paginate ⭐⭐

**Test:** `TestSoal03Paginate`

Bungkus API berhalaman menjadi satu `iter.Seq2[T, error]`:

```go
for user, err := range Paginate(ctx, client.ListUsers) {
    if err != nil { return err }
    ...
}
```

- Fetch pertama dengan cursor `""`, berikutnya dengan `page.Next`. `Next == ""` berarti halaman terakhir.
- **Lazy**: jika pemakai berhenti di item ke-3 (halaman 2), halaman 3 dan seterusnya tidak boleh di-fetch.
- Halaman kosong di tengah (`Items` kosong tapi `Next` ada) harus dilewati dengan benar.
- Sebelum **setiap** fetch, cek `ctx.Err()`. Jika tidak nil: `yield(zero, ctx.Err())` lalu berhenti.
- Fetch error: `yield(zero, err)` lalu berhenti.

<details><summary>Petunjuk</summary>

Loop luar `for { ... }` untuk halaman, loop dalam untuk item. Setiap `yield` item harus diperiksa (`if !yield(it, nil) { return }`), karena di situlah "pemakai berhenti" terdeteksi. Zero value untuk `T`: `var zero T`.

</details>

---

## Soal 4 — QueryUsers di atas database/sql ⭐⭐⭐

**Test:** `TestSoal04QueryUsers`

Bungkus `sql.Rows` menjadi `iter.Seq2[User, error]` untuk query `SELECT id, name FROM users WHERE id >= ? ORDER BY id`.

Syarat yang diuji dengan SQLite in-memory dan `db.SetMaxOpenConns(1)`:

- **`rows` selalu ditutup**, termasuk saat pemakai `break` setelah satu user. Test memeriksa `db.Stats().InUse == 0` dan menjalankan query lain. Kalau koneksi bocor, query itu macet (dibatasi timeout).
- **Lazy**: membuat iterator tanpa me-range-nya tidak menjalankan query.
- **Bisa dipakai ulang**: me-range iterator yang sama dua kali memberi hasil sama.
- **Error** (misalnya tabel tidak ada) → tepat satu `(User{}, err)`.

<details><summary>Petunjuk</summary>

Jalankan `db.QueryContext` **di dalam** closure, lalu langsung `defer rows.Close()`. Loop `for rows.Next()`, `Scan`, `yield`. Setelah loop, periksa `rows.Err()`. Kode lengkapnya mirip contoh di Pendalaman bagian 7.

</details>

---

## Soal 5 — Merge dua iterator terurut ⭐⭐⭐

**Test:** `TestSoal05Merge`

Gabungkan dua iterator yang masing-masing sudah terurut menaik menjadi satu iterator terurut (seperti langkah merge di merge sort, atau menggabungkan dua feed event berdasarkan waktu).

```go
Merge(values(1, 4, 6), values(2, 3, 7, 8)) // 1 2 3 4 6 7 8
Merge(values(1, 2, 2), values(2, 3))       // 1 2 2 2 3
```

- Kedua sumber harus **berhenti dengan benar** (defer-nya berjalan) setelah Merge selesai, **termasuk** saat pemakai `break` di tengah. Test memeriksanya.

`for range` hanya bisa mengendalikan satu iterator. Untuk membandingkan "elemen berikutnya" dari dua sumber, setidaknya satu harus ditarik dengan `iter.Pull`.

<details><summary>Petunjuk</summary>

- `nextB, stopB := iter.Pull(b)` lalu **`defer stopB()`**. Tanpa `stopB`, sumber `b` tidak pernah selesai saat pemakai `break`.
- Ambil `vb, okB := nextB()` di awal. Range `a` seperti biasa: untuk setiap `va`, kirim dulu semua `vb < va` (dan tarik `vb` berikutnya), lalu kirim `va`.
- Setelah `a` habis, kirim sisa `b`.
- Setiap `yield` diperiksa; jika `false`, `return` (defer `stopB` akan menghentikan `b`, dan keluar dari `range a` menghentikan `a`).

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Ubah `QueryUsers` menjadi keyset pagination: ambil 2 baris per query (`WHERE id > ? ORDER BY id LIMIT 2`) dan lanjutkan dari id terakhir, sehingga setiap query singkat dan tidak menahan koneksi selama pemakai memproses data.
2. Tulis benchmark `Merge` versi `iter.Pull` dua sisi vs satu sisi. Seberapa besar bedanya?
3. Tulis `Lines(r io.Reader) iter.Seq2[string, error]` di atas `bufio.Scanner`. Apakah iterator ini bisa dipakai ulang? Bagaimana mendokumentasikannya?

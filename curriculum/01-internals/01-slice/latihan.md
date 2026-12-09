# Latihan: Slice: Header, Backing Array & append

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/01-internals/01-slice/`.

**Aturan main:** jangan pakai package `slices`. Built-in `append`, `copy`, `clear`, `make`, dan `min` boleh dipakai. Beberapa test mengukur alokasi dengan `testing.AllocsPerRun`, jadi solusi yang "benar tapi boros" akan gagal. Itu disengaja.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (salinan vs berbagi isi, mengubah elemen lewat index). Soal 1–6 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — Duplicate ⭐

**Test:** `TestPemanasan01Duplicate`

Kembalikan **salinan** `s` yang benar-benar terpisah. Mengubah hasilnya tidak boleh mengubah `s`.

```go
asli := []int{1, 2, 3}
c := Duplicate(asli) // [1 2 3]
c[0] = 99
fmt.Println(asli)    // [1 2 3] — tidak ikut berubah

Duplicate([]int{})   // [] (len 0)
Duplicate(nil)       // len 0 (nil juga boleh)
```

Kenapa `return s` saja tidak cukup? Karena itu hanya menyalin "bingkai". Hasil dan input akan menghadap rak yang sama, dan test memeriksanya.

<details><summary>Petunjuk</summary>

Buat rak baru dengan `make([]int, len(s))`, lalu `copy(tujuan, sumber)`. Ingat, `copy` hanya menyalin sebanyak `len` tujuan.

</details>

---

## Pemanasan 2 — AddToAll ⭐

**Test:** `TestPemanasan02AddToAll`

Tambahkan `n` ke **setiap** elemen `s`. Fungsi ini **tidak mengembalikan apa pun**. Perubahannya harus terlihat oleh pemanggil.

```go
harga := []int{1, 2, 3}
AddToAll(harga, 10)
fmt.Println(harga) // [11 12 13]

induk := []int{1, 2, 3, 4}
AddToAll(induk[1:3], 100)
fmt.Println(induk) // [1 102 103 4] — sub-slice berbagi isi dengan induk
```

Kenapa ini bisa berhasil tanpa `return`, padahal fungsi menerima salinan slice? Jawabannya ada di bagian "Slice di dalam fungsi" pada materi Dasar.

<details><summary>Petunjuk</summary>

`for _, v := range s { v += n }` tidak akan berhasil, karena `v` hanya salinan. Ubah lewat index: `s[i] += n`.

</details>

---

## Soal 1 — RemoveAt ⭐

**Test:** `TestSoal01RemoveAt`

Hapus elemen di index `i` dengan urutan tetap terjaga, **in-place tanpa alokasi**.

```go
RemoveAt([]int{1, 2, 3, 4}, 2) // [1 2 4]
RemoveAt([]int{7}, 0)          // []   (bukan nil)
RemoveAt([]int{1, 2}, 5)       // [1 2] (index di luar rentang → kembalikan s apa adanya)
```

Test memastikan hasilnya memakai backing array yang sama dengan input, dan `AllocsPerRun == 0`.

<details><summary>Petunjuk</summary>

`copy` aman untuk region yang tumpang tindih. Geser `s[i+1:]` ke `s[i:]`, lalu kembalikan slice yang lebih pendek satu elemen. Ingat: `s[:0]` bukan nil.

</details>

---

## Soal 2 — Insert ⭐

**Test:** `TestSoal02Insert`

Sisipkan `v` di posisi `i` (`0 <= i <= len(s)`). Jika `cap(s)` masih cukup, **jangan alokasi**.

```go
Insert([]int{1, 2, 3}, 1, 9) // [1 9 2 3]
Insert([]int{1, 2, 3}, 3, 9) // [1 2 3 9]
Insert(nil, 0, 9)            // [9]
```

<details><summary>Petunjuk</summary>

`append` satu elemen dummy untuk "membuka" ruang (ia hanya alokasi jika penuh), lalu `copy` untuk menggeser ke kanan. Urutan argumen `copy(dst, src)` penting: `copy(s[i+1:], s[i:])`.

</details>

---

## Soal 3 — SafeAppend ⭐⭐

**Test:** `TestSoal03SafeAppend`

Ini adalah bug `withDefaults` dari materi bagian 4. Kembalikan `s` diikuti `vs...`, **tanpa pernah menulis ke backing array milik pemanggil**, bahkan ketika `cap(s) > len(s)`.

```go
backing := []int{1, 2, 3, -1, -1, -1}
base := backing[:3]          // len 3, cap 6
x := SafeAppend(base, 10)    // [1 2 3 10]
y := SafeAppend(base, 20, 21)// [1 2 3 20 21]
// backing harus tetap [1 2 3 -1 -1 -1], x tidak boleh berubah karena y
```

Bonus: bisakah kamu menyelesaikannya dalam **satu baris**?

<details><summary>Petunjuk</summary>

Kalau cap-nya sudah penuh, `append` dipaksa mengalokasi array baru. Full slice expression `s[low:high:max]` bisa membuat cap menjadi "penuh" tanpa menyalin apa pun.

</details>

---

## Soal 4 — Chunk ⭐⭐

**Test:** `TestSoal04Chunk`

Bagi `s` menjadi potongan berukuran `size`. Ada dua syarat yang saling tarik-menarik:

1. **Zero-copy:** setiap potongan harus berbagi backing array dengan `s` (test memeriksa `&chunks[1][0] == &s[2]`).
2. **Aman:** `append(chunks[0], 99)` tidak boleh menimpa `chunks[1][0]`.

```go
Chunk([]int{1, 2, 3, 4, 5}, 2) // [[1 2] [3 4] [5]]
Chunk([]int{1, 2, 3}, 0)       // nil
Chunk(nil, 3)                  // nil
```

Pola ini dipakai saat membagi batch, misalnya insert 10.000 baris ke database per 500 baris.

<details><summary>Petunjuk</summary>

Potongan `s[i:j]` punya cap sampai akhir `s`, sehingga `append` ke potongan itu akan menulis ke wilayah potongan berikutnya. Batasi cap setiap potongan dengan `s[i:j:j]`. Gunakan `min(i+size, len(s))` untuk potongan terakhir.

</details>

---

## Soal 5 — Compact (generik) ⭐⭐

**Test:** `TestSoal05Compact`

Hapus duplikat yang **berurutan**, in-place, tanpa alokasi. Fungsinya generik `[T comparable]`.

```go
Compact([]int{1, 1, 2, 2, 2, 1, 3, 3}) // [1 2 1 3]
Compact([]string{"a", "a", "b", "a"})  // [a b a]
```

**Syarat GC:** setelah memadatkan, elemen di `s[len(hasil):len(s)]` harus di-set ke zero value. Test memakai `[]*int` dan memeriksa ekornya `nil`. Ini persis perubahan yang dilakukan `slices.Compact` di Go 1.22 untuk menutup memory leak.

<details><summary>Petunjuk</summary>

Pakai dua index: `r` (read) menyusuri semua elemen, `w` (write) menunjuk posisi tulis berikutnya. Tulis `s[r]` ke `s[w]` hanya jika berbeda dari `s[w-1]`. Di akhir, `clear(s[w:])` lalu `return s[:w]`. Perhatikan kasus `len(s) < 2`.

</details>

---

## Soal 6 — Stack dengan shrink ⭐⭐⭐

**Test:** `TestSoal06Stack`

Implementasikan `Stack[T]` yang:

- **Zero value siap pakai:** `var s Stack[string]` langsung bisa `Push`, tanpa constructor.
- `Pop` mengembalikan `(zero, false)` jika kosong.
- **Nol-kan slot** yang di-`Pop` (test memeriksa `items[:cap(items)]`).
- **Shrink:** setelah `Pop`, jika `cap(items) > 64` dan `len(items) <= cap(items)/4`, pindahkan isinya ke backing array baru dengan `cap = cap(items)/2`.

Kenapa ambangnya `1/4` lalu dibagi `1/2`, bukan langsung menyusut di `1/2`? Bayangkan stack di batas tepat setengah, lalu Push-Pop-Push-Pop bergantian. Dengan ambang 1/2, setiap operasi bisa memicu alokasi ulang (*thrashing*). Celah antara 1/4 dan 1/2 menjamin biaya teramortisasi O(1). Prinsip yang sama dipakai di banyak struktur data dinamis.

<details><summary>Petunjuk</summary>

- `Push`: cukup `s.items = append(s.items, v)`. Zero value `nil` slice aman di-append.
- `Pop`: ambil elemen terakhir, `s.items[n] = zero`, potong, lalu cek kondisi shrink.
- Shrink: `ns := make([]T, n, cap/2); copy(ns, s.items); s.items = ns`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis benchmark `RemoveAt` vs versi "swap dengan elemen terakhir" untuk slice 10.000 elemen.
2. Jalankan `go build -gcflags=-m` di folder ini. Apakah ada yang escape ke heap?
3. Bandingkan solusimu dengan source `slices.Insert`, `slices.Compact`, dan `slices.Delete` di `$(go env GOROOT)/src/slices/slices.go`.

# Latihan: Map: Hash Table, Iterasi & Concurrency

Semua soal ada di `soal.go` dalam folder topik ini. Mulailah dari dua soal **Pemanasan**, yang hanya butuh materi bagian 🌱 Dasar. Soal 1–6 memakai konsep dari 🔬 Pendalaman. Setiap fungsi masih berupa stub dengan komentar `// TODO: implementasikan`. Tugasmu mengisinya sampai test lolos. Klik **Jalankan Test** di aplikasi, atau jalankan dari root proyek:

```bash
go test -race ./curriculum/01-internals/02-map/
```

Jangan ubah `soal_test.go`. Test dijalankan dengan `-race`, dan beberapa test memanggil fungsimu berkali-kali untuk memastikan hasilnya **tidak bergantung pada urutan iterasi map** yang acak.

---

## Pemanasan 1 — HitungKata ⭐

**Test:** `TestPemanasan01HitungKata`

Implementasikan `HitungKata(words []string) map[string]int`, yang menghitung berapa kali setiap kata muncul.

- Kata dibandingkan apa adanya: `"Go"` dan `"go"` dihitung terpisah.
- Input `nil` atau kosong harus mengembalikan map **kosong tapi non-nil**.

| Input | Output |
|---|---|
| `["go", "rust", "go"]` | `map[go:2 rust:1]` |
| `["Go", "go"]` | `map[Go:1 go:1]` |
| `nil` | `map[]` (non-nil) |

<details><summary>Petunjuk</summary>

Buat map dulu dengan `make(map[string]int)` atau `map[string]int{}`, karena menulis ke map nil menyebabkan panic. Lalu untuk setiap kata cukup `m[w]++`: key yang belum ada dibaca sebagai `0`. Lihat "Zero value itu berguna: pola penghitung" di bagian Dasar.

</details>

---

## Pemanasan 2 — HargaBarang ⭐

**Test:** `TestPemanasan02HargaBarang`

Implementasikan `HargaBarang(prices map[string]int, item string) (int, bool)`, yang mengembalikan harga barang dan apakah barang itu terdaftar.

- Barang dengan harga `0` (promo gratis) **tetap terdaftar**, jadi harus mengembalikan `(0, true)`.
- Barang yang tidak ada mengembalikan `(0, false)`.
- `prices` boleh `nil`, dan fungsimu tidak boleh panic.

| prices | item | Output |
|---|---|---|
| `{"kopi": 15000, "stiker": 0}` | `"kopi"` | `(15000, true)` |
| `{"kopi": 15000, "stiker": 0}` | `"stiker"` | `(0, true)` |
| `{"kopi": 15000, "stiker": 0}` | `"teh"` | `(0, false)` |
| `nil` | `"kopi"` | `(0, false)` |

<details><summary>Petunjuk</summary>

Bentuk comma ok `v, ok := prices[item]` sudah memberikan persis dua nilai ini. Membaca dari map nil aman, jadi tidak perlu cek `nil` terpisah. Fungsinya bisa satu baris.

</details>

---

## Soal 1 — GroupByLength ⭐

**Test:** `TestSoal01GroupByLength`

Implementasikan `GroupByLength(words []string) map[int][]string`, yang mengelompokkan kata berdasarkan panjangnya **dalam byte** (`len(w)`).

- Urutan kata di dalam tiap grup **sama dengan urutan di input**.
- Input `nil` atau kosong harus mengembalikan map **kosong tapi non-nil**.
- String kosong tetap dihitung (masuk grup `0`).

```go
GroupByLength([]string{"go", "rust", "c", "java", "js"})
// map[1:[c] 2:[go js] 4:[rust java]]

GroupByLength([]string{"é"}) // "é" = 2 byte di UTF-8
// map[2:[é]]
```

<details><summary>Petunjuk</summary>

Map yang value-nya slice: `out[k] = append(out[k], w)`. Membaca key yang belum ada mengembalikan slice nil, dan `append` ke slice nil aman. Jangan lupa hasil `append` harus disimpan kembali ke map.

</details>

---

## Soal 2 — Deposit ⭐

**Test:** `TestSoal02Deposit`

Implementasikan `Deposit(accounts map[string]Account, id string, amount int) bool`.

- Jika akun `id` ada: tambahkan `amount` ke `Balance`, field lain tetap, kembalikan `true`.
- Jika akun tidak ada: kembalikan `false` dan **jangan** membuat entry baru.
- Jika `accounts` nil: kembalikan `false` tanpa panic.

```go
acc := map[string]Account{"a1": {Owner: "Budi", Balance: 100}}
Deposit(acc, "a1", 50)   // true, acc["a1"] == {Budi 150}
Deposit(acc, "x", 10)    // false, len(acc) tetap 1
Deposit(nil, "a1", 10)   // false
```

Coba tulis `accounts[id].Balance += amount` dulu dan baca pesan error compiler-nya.

<details><summary>Petunjuk</summary>

Value map tidak addressable. Pola yang benar: `a, ok := accounts[id]`, ubah `a`, lalu `accounts[id] = a`. Lookup ke nil map aman (`ok` bernilai false), jadi kamu tidak butuh pengecekan nil terpisah selama tidak menulis ke nil map.

</details>

---

## Soal 3 — TopWords ⭐⭐

**Test:** `TestSoal03TopWords`

Implementasikan `TopWords(text string, k int) []WordCount`, yang mengembalikan `k` kata paling sering muncul.

- Pisahkan kata dengan `strings.Fields`. Bandingkan dalam **lowercase** (`Go`, `go`, dan `GO` dianggap sama dan ditampilkan sebagai `go`).
- Urutkan berdasarkan `Count` **menurun**. Jika `Count` sama, urutkan `Word` **menaik** (alfabetis).
- `k <= 0` atau teks tanpa kata mengembalikan slice **kosong non-nil**.
- `k` lebih besar dari jumlah kata unik: kembalikan semua.
- Hasil harus **sama persis setiap kali dipanggil**. Test memanggilnya 50 kali.

```go
TopWords("Go go GO rust Rust zig c c zig java", 4)
// [{go 3} {c 2} {rust 2} {zig 2}]
```

<details><summary>Petunjuk</summary>

Hitung dengan `map[string]int`, pindahkan ke `[]WordCount`, lalu urutkan dengan `slices.SortFunc` dan comparator dua tingkat (`cmp.Compare`). Tanpa tie-breaker alfabetis, hasilnya akan berubah-ubah karena urutan iterasi map acak. Untuk memotong hasil dengan aman: `out[:max(0, min(k, len(out)))]`.

</details>

---

## Soal 4 — Invert ⭐⭐

**Test:** `TestSoal04Invert`

Implementasikan `Invert(m map[string]string) (map[string]string, error)`, yang menukar key dan value.

- `{"id": "Indonesia"}` menjadi `{"Indonesia": "id"}`.
- Jika dua key punya value yang sama, kembalikan `nil` dan error yang **membungkus** `ErrDuplicateValue`, sehingga `errors.Is(err, ErrDuplicateValue)` bernilai true. Sertakan value yang duplikat di pesan error supaya mudah di-debug.
- Input nil/kosong mengembalikan map kosong non-nil dan error `nil`.

```go
Invert(map[string]string{"a": "x", "b": "x"})
// nil, "value \"x\": maplab: duplicate value"
```

<details><summary>Petunjuk</summary>

Sebelum menulis `out[v] = k`, cek dulu `if _, dup := out[v]; dup`. Bungkus error dengan `fmt.Errorf("...: %w", ErrDuplicateValue)`. Pre-size map hasil dengan `make(map[string]string, len(m))`. `len` dari nil map adalah 0, jadi ini aman.

</details>

---

## Soal 5 — Union & Intersection ⭐⭐

**Test:** `TestSoal05SetOps`

Implementasikan dua fungsi set di atas slice integer:

- `Union(a, b []int) []int`: semua elemen unik dari `a` **atau** `b`.
- `Intersection(a, b []int) []int`: elemen unik yang ada di `a` **dan** `b`.

Aturan untuk keduanya:

- Hasil **unik** dan **terurut menaik**.
- Selalu **non-nil**, termasuk ketika hasilnya kosong.
- Input boleh nil, boleh berisi duplikat, dan boleh berisi angka negatif.

```go
Union([]int{5, 1, 3, 3}, []int{3, 4, 5})        // [1 3 4 5]
Intersection([]int{5, 1, 3, 3}, []int{3, 4, 5}) // [3 5]
Intersection([]int{1, 2}, []int{3})             // []
```

<details><summary>Petunjuk</summary>

Gunakan `map[int]struct{}` sebagai set. Untuk mengubah set menjadi slice terurut: `slices.Sorted(maps.Keys(set))`. Hati-hati: untuk set kosong, fungsi itu mengembalikan `nil`, sedangkan soal meminta non-nil. Untuk Intersection, masukkan `a` ke set lalu periksa elemen `b`. Pakai set kedua supaya duplikat di `b` tidak muncul dua kali.

</details>

---

## Soal 6 — Counter yang Aman untuk Concurrency ⭐⭐⭐

**Test:** `TestSoal06Counter`

Lengkapi tipe `Counter`: penghitung per-key yang aman dipanggil dari banyak goroutine.

- `Inc(key)` menambah hitungan key sebesar 1.
- `Get(key)` mengembalikan hitungan (0 jika belum pernah).
- `Snapshot()` mengembalikan **salinan** isi counter. Mengubah hasilnya tidak boleh mempengaruhi `Counter`. Counter yang masih kosong boleh mengembalikan map kosong.
- **Zero value harus bisa langsung dipakai**: `var c Counter; c.Inc("a")` tidak boleh panic.

Test menjalankan 50 goroutine × 500 operasi campuran (`Inc`, `Get`, `Snapshot`) dengan race detector aktif. Hasil total harus tepat, tidak boleh ada data race, dan tidak boleh deadlock (ada timeout 10 detik).

<details><summary>Petunjuk</summary>

Struct berisi `mu sync.Mutex` (atau `sync.RWMutex`) dan `m map[string]int`. Di `Inc`, lakukan lazy init (`if c.m == nil { c.m = make(...) }`) **di dalam lock**. Lazy init di luar lock adalah data race. `Snapshot` harus menyalin di dalam lock (`maps.Clone`). Mengembalikan `c.m` langsung akan membocorkan akses tanpa lock. Semua method memakai receiver pointer, karena struct yang berisi mutex tidak boleh di-copy.

Bonus: bandingkan versi `sync.Mutex`, `sync.RWMutex`, dan `sync.Map` dengan benchmark sendiri. Mana yang menang untuk pola akses di test ini, dan kenapa?

</details>

# Latihan: Value vs Pointer, Stack vs Heap & Escape Analysis

Semua soal ada di `soal.go` (package `pointerlab`). Edit file itu, lalu klik **Jalankan Test** di aplikasi, atau dari root proyek:

```bash
go test -race ./curriculum/01-internals/04-pointer/
# satu soal saja:
go test -race -run TestSoal03 -v ./curriculum/01-internals/04-pointer/
```

Mulai dari **Pemanasan 1–2** kalau baru selesai membaca bagian 🌱 Dasar. Dua soal ini sangat ringan dan langsung melatih `&`, `*`, dan perbedaan salinan vs alamat. Setelah itu lanjut ke Soal 1–6.

Jangan ubah `soal_test.go`. Beberapa soal (1 dan 2) sengaja sudah berisi kode yang **kelihatan benar tapi salah**. Tugasmu menemukan kenapa, lalu memperbaikinya. Soal lain berisi stub `// TODO`.

Bonus untuk tiap soal: setelah test hijau, jalankan

```bash
go build -gcflags=-m ./curriculum/01-internals/04-pointer/ 2>&1 | grep soal.go
```

dan pastikan kamu bisa menjelaskan setiap baris `escapes to heap` / `moved to heap` yang muncul.

---

## Pemanasan 1 — Tukar Nilai ⭐

**Test:** `TestPemanasan01Swap`

Implementasikan `Swap(a, b *int)` yang **menukar nilai** dua variabel milik caller.

```go
x, y := 1, 2
Swap(&x, &y)
fmt.Println(x, y) // 2 1
```

Fungsinya tidak mengembalikan apa pun. Perubahannya harus terlihat lewat pointer. Kamu boleh menganggap `a` dan `b` tidak pernah `nil`. Test juga memeriksa kasus `Swap(&x, &x)` (alamat yang sama): nilainya harus tetap.

<details><summary>Petunjuk</summary>

`*a` adalah nilai di alamat `a`. Simpan `*a` ke variabel sementara, tulis `*b` ke `*a`, lalu tulis variabel sementara ke `*b`. Atau pakai assignment ganda Go: `*a, *b = *b, *a`.

</details>

---

## Pemanasan 2 — Ubah Asli vs Ubah Salinan ⭐

**Test:** `TestPemanasan02Profile`

Ada tipe `Profile{Name string; Age int}`. Implementasikan dua fungsi yang terlihat mirip tapi kontraknya berlawanan:

1. `Birthday(p *Profile)` menaikkan `Age` sebanyak 1 **pada profile milik caller**.
2. `WithName(p Profile, name string) Profile` mengembalikan profile **baru** dengan `Name` diganti. Profile asli milik caller **tidak boleh** berubah.

```go
budi := Profile{Name: "Budi", Age: 30}

Birthday(&budi)
fmt.Println(budi.Age) // 31

baru := WithName(budi, "Budi S.")
fmt.Println(baru.Name, baru.Age) // Budi S. 31
fmt.Println(budi.Name)           // Budi   ← tidak berubah
```

Perhatikan tipe parameternya. Signature yang tepat sudah memberi tahu pembaca fungsi mana yang mengubah data dan mana yang tidak.

<details><summary>Petunjuk</summary>

- `Birthday`: `p.Age++` sudah cukup, karena Go otomatis membacanya sebagai `(*p).Age++`.
- `WithName`: `p` sudah merupakan salinan. Ubah field salinan itu lalu kembalikan. Tidak perlu `&` atau `*` sama sekali.

</details>

---

## Soal 1 — Counter yang Lupa Ingatan ⭐

**Test:** `TestSoal01Counter`

Tipe `Counter` punya method `Inc`, `Add`, dan `Value`. Kodenya compile dan tidak panic, tapi hitungannya selalu 0.

Perbaiki **hanya receiver** method yang perlu diperbaiki. Syarat dari test:

- `var c Counter; c.Inc(); c.Inc(); c.Add(5)` → `c.Value() == 7`
- Mutasi lewat elemen slice (`cs[1].Inc()`) harus tersimpan.
- `*Counter` harus mengimplementasikan `Incrementer`.
- **`Counter` (value) TIDAK boleh mengimplementasikan `Incrementer`.** Test mengeceknya pakai `reflect`. Kalau `Counter` value masih memenuhi interface itu, artinya `Inc` masih value receiver.

Pikirkan: apakah `Value()` juga perlu pointer receiver? Apa kata konvensi Go soal konsistensi receiver dalam satu tipe?

<details><summary>Petunjuk</summary>

Value receiver = method bekerja pada **salinan**. `c.n++` mengubah salinan yang langsung dibuang saat method selesai.

Ubah `Inc` dan `Add` menjadi `func (c *Counter) ...`. Method set `Counter` hanya berisi method ber-value-receiver, sedangkan method set `*Counter` berisi keduanya. Itu sebabnya setelah perbaikan, `Counter` tidak lagi memenuhi `Incrementer`.

Konvensi umum (Go Code Review Comments): kalau ada satu method yang butuh pointer receiver, buat **semua** method pakai pointer receiver supaya konsisten. Test tidak memaksa ini, tapi pertimbangkan.

</details>

---

## Soal 2 — Diskon yang Tidak Pernah Diterapkan ⭐

**Test:** `TestSoal02ApplyDiscount`

`ApplyDiscount(items []Item, percent int)` harus mengurangi `Price` setiap item secara **in-place** pada slice milik caller:

```
Price baru = Price - Price*percent/100   (aritmetika integer)
```

Contoh: `{kopi 10000} {teh 15000} {permen 999}` dengan 10% → `{kopi 9000} {teh 13500} {permen 900}`.

Edge case:
- `percent == 0` → tidak berubah
- `items == nil` → tidak panic
- Subslice `all[1:2]` → hanya elemen itu yang berubah di `all`

Kode yang ada sekarang compile tapi tidak mengubah apa pun. Perbaiki.

<details><summary>Petunjuk</summary>

`for _, it := range items` → `it` adalah **salinan** elemen. Sejak Go 1.22 `it` bahkan variabel baru di setiap iterasi, tapi tetap salinan.

Pakai index: `for i := range items { items[i].Price -= ... }`. Ini juga menghindari copy struct besar di setiap iterasi.

Kenapa perubahan lewat index terlihat oleh caller padahal slice di-pass by value? Karena yang dicopy hanya **header** slice (ptr, len, cap). Pointer-nya tetap menunjuk ke backing array yang sama.

</details>

---

## Soal 3 — Pointer ke Elemen Slice ⭐⭐

**Test:** `TestSoal03FindByName`

Implementasikan `FindByName(items []Item, name string) *Item`:

- Kembalikan pointer ke elemen **di dalam slice caller** (kemunculan pertama). Test mengecek `p == &items[1]` secara identitas.
- Mengubah `p.Price` harus mengubah `items[i].Price`.
- Tidak ketemu atau slice nil → `nil`.
- **0 alokasi heap** (dicek dengan `testing.AllocsPerRun`).

<details><summary>Petunjuk</summary>

Jebakan klasiknya begini:

```go
for _, it := range items {
    if it.Name == name {
        return &it // pointer ke SALINAN, bukan ke items[i]
    }
}
```

Kode itu mengembalikan alamat variabel loop. Variabel itu escape ke heap (1 alokasi), dan mutasi lewat pointer tersebut tidak menyentuh slice.

Yang benar: `return &items[i]`. Elemen slice **addressable** dan sudah hidup di backing array, jadi tidak ada alokasi baru.

Ingat batasannya: kalau caller nanti melakukan `append` yang memicu realokasi, pointer ini tetap menunjuk ke backing array **lama**. Baca bagian "Pointer ke elemen slice setelah append" di materi.

</details>

---

## Soal 4 — Tree yang Aman untuk Nil Receiver ⭐⭐

**Test:** `TestSoal04NilSafeTree`

`*Tree` adalah binary search tree. **`(*Tree)(nil)` adalah tree kosong yang valid**, jadi semua method harus bekerja pada receiver nil tanpa panic:

| Method | Tree nil | Keterangan |
|---|---|---|
| `Insert(v) *Tree` | mengembalikan node baru | duplikat diabaikan; pada tree tidak kosong mengembalikan **root yang sama** |
| `Contains(v) bool` | `false` | |
| `Sum() int` | `0` | |
| `Height() int` | `0` | satu node = 1 |
| `InOrder() []int` | kosong | terurut naik |

Pemakaian yang harus bisa:

```go
var t *Tree
t = t.Insert(5).Insert(3).Insert(8)
fmt.Println(t.InOrder(), t.Sum(), t.Height()) // [3 5 8] 16 2
```

<details><summary>Petunjuk</summary>

Memanggil method dengan pointer receiver pada pointer nil **tidak** panic. Method dipanggil seperti fungsi biasa dengan `t == nil` sebagai argumen. Yang panic hanyalah *dereference*-nya (`t.Val`, `t.Left`). Jadi letakkan guard di baris pertama:

```go
func (t *Tree) Sum() int {
    if t == nil {
        return 0
    }
    return t.Val + t.Left.Sum() + t.Right.Sum()
}
```

Untuk `Insert`, kembalikan `&Tree{Val: v}` saat `t == nil`, dan untuk kasus lain `t.Left = t.Left.Insert(v)`.

Pola ini dipakai di stdlib dan protobuf (getter yang nil-safe).

</details>

---

## Soal 5 — Roster dengan Defensive Copy ⭐⭐

**Test:** `TestSoal05DefensiveCopy`

`Roster` menyimpan `names []string` dan `meta map[string]string`. Caller **tidak boleh** bisa mengubah state internal kecuali lewat method `Roster`:

1. Caller mengubah slice/map yang ia oper ke `NewRoster` → Roster tidak ikut berubah.
2. Caller mengubah hasil `Names()` / `Meta()` → Roster tidak ikut berubah.
3. **Aliasing lewat kapasitas sisa.** Kalau caller mengoper slice `len 2, cap 10` lalu `append` ke slice-nya sendiri, data Roster tidak boleh tertimpa. Begitu juga sebaliknya: `r.Add` tidak boleh menimpa slice hasil `Names()` yang sudah di-append caller.
4. `meta` boleh nil. `Meta()` tidak pernah mengembalikan nil.

<details><summary>Petunjuk</summary>

Slice dan map adalah "nilai yang membawa pointer". Menyimpannya apa adanya berarti **berbagi** memori dengan caller.

- Slice: `slices.Clone(s)`. Hasilnya `cap == len`, jadi `append` berikutnya pasti realokasi.
- Map: `maps.Clone(m)`. Hati-hati, `maps.Clone(nil)` mengembalikan `nil`. Untuk `Meta()` yang tidak boleh nil, buat map baru lalu `maps.Copy`.

Kasus 3 adalah bug nyata yang sering lolos code review: mengembalikan `r.names` langsung, atau `r.names[:len(r.names)]`, tetap membagikan kapasitas sisa. Kalau tetap mau berbagi tanpa copy, pakai full slice expression `r.names[:n:n]` supaya `append` dari caller dipaksa realokasi. Tapi itu tidak mencegah caller mengubah elemen yang sudah ada.

</details>

---

## Soal 6 — Serializer Tanpa Alokasi ⭐⭐⭐

**Test:** `TestSoal06AppendUser`

Implementasikan `AppendUser(dst []byte, id int, name string, active bool) []byte` dengan gaya API `strconv.AppendInt`: tambahkan ke akhir `dst`, lalu kembalikan slice hasil.

Format persis:

```
id=<id> name=<name di-quote ala Go> active=<true|false>
```

| Input | Output |
|---|---|
| `nil, 42, "budi", true` | `id=42 name="budi" active=true` |
| `nil, -7, "he said \"hi\"\n", false` | `id=-7 name="he said \"hi\"\n" active=false` |
| `"user: ", 1, "", false` | `user: id=1 name="" active=false` |

**Syarat performa:** kalau `cap(dst)` cukup, **0 alokasi** per panggilan. Test-nya:

```go
buf := make([]byte, 0, 128)
testing.AllocsPerRun(200, func() { buf = AppendUser(buf[:0], 123456, "siti", true) })
```

<details><summary>Petunjuk</summary>

Kenapa API "append ke buffer caller" ada? Karena memori jadi **milik caller**. Caller bisa memakai ulang buffer yang sama berkali-kali (`buf[:0]`), sehingga fungsi tidak perlu membuat `[]byte`/`string` baru yang pasti escape ke heap.

Bahan dari stdlib:
- `append(dst, "id="...)`: append string literal ke `[]byte`, tanpa alokasi
- `strconv.AppendInt(dst, int64(id), 10)`
- `strconv.AppendQuote(dst, name)`
- `strconv.AppendBool(dst, active)`

`fmt.Sprintf` + `append` **pasti** gagal test, karena string hasil Sprintf adalah alokasi. Catatan menarik: di Go 1.26, `fmt.Appendf` untuk kasus ini kebetulan juga 0 alokasi berkat optimasi compiler terbaru. Tapi jangan bergantung pada itu, karena tetap lebih lambat (parsing format string + reflection). Coba benchmark kedua versi untuk membandingkan!

</details>

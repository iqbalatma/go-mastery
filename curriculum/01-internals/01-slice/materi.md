# Slice: Header, Backing Array & append

Kamu sudah memakai slice setiap hari: `[]User` dari query, `[]byte` dari request body, `append` di mana-mana. Topik ini membedah apa yang *sebenarnya* terjadi di memori saat kamu melakukan itu. Hampir semua bug slice di production (data tertimpa, memory leak, race) berasal dari satu hal: **lupa bahwa beberapa slice bisa berbagi satu backing array yang sama.**

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan apa itu `len` dan `cap`, dan kenapa hasil `append` harus di-assign.
- **(Dasar)** Tahu kapan dua slice "berbagi isi" dan cara membuat salinan yang benar-benar terpisah.
- **(Dasar)** Mengubah elemen slice di dalam loop dan di dalam fungsi tanpa terjebak salinan.
- Menggambar slice header dan backing array untuk kode apa pun, di kepala.
- Memprediksi kapan `append` menulis di tempat dan kapan memindahkan data.
- Menemukan bug aliasing sebelum ia masuk production.
- Menulis fungsi slice yang tidak mengalokasi memori bila tidak perlu.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: rak buku dan bingkai

Bayangkan sebuah **rak buku panjang** dengan beberapa slot berurutan. Rak ini adalah tempat data *benar-benar* disimpan. Di Go namanya **array**, dan karena ia "di belakang" slice, kita menyebutnya **backing array**.

Slice bukan raknya. Slice adalah **bingkai** yang kamu taruh di depan rak. Bingkai itu mencatat tiga hal:

1. **Mulai dari slot mana** (pointer)
2. **Berapa slot yang terlihat** lewat bingkai → `len`
3. **Berapa slot yang tersisa sampai ujung rak**, dihitung dari titik mulai → `cap`

```
rak (backing array):  [ A ][ B ][ C ][ D ][ E ]
bingkai (slice):            └──────────┘
                      mulai di B, len = 3 (B C D), cap = 4 (B C D E)
```

Dari analogi ini muncul tiga konsekuensi penting, dan hampir semua isi topik ini adalah turunannya:

- **Dua bingkai bisa menghadap rak yang sama.** Mengubah buku lewat satu bingkai akan terlihat dari bingkai lain.
- **Menyalin bingkai tidak menyalin bukunya.** `b := a` hanya membuat bingkai kedua.
- **Kalau rak penuh, `append` membuat rak baru yang lebih besar** dan memindahkan buku ke sana. Bingkai lama masih menghadap rak lama.

### len dan cap

```go
nilai := []int{80, 90, 75}
fmt.Println(nilai, len(nilai))
nilai = append(nilai, 100)
fmt.Println(nilai, len(nilai))
```

Output:

```
[80 90 75] 3
[80 90 75 100] 4
```

Dengan `make` kamu bisa memesan rak yang lebih panjang dari yang langsung dipakai:

```go
s := make([]int, 3, 5) // 3 slot terlihat, rak berisi 5 slot
fmt.Println(s, len(s), cap(s))
s = append(s, 7)       // masih ada ruang: tulis di slot ke-4, rak tidak berganti
fmt.Println(s, len(s), cap(s))
```

Output:

```
[0 0 0] 3 5
[0 0 0 7] 4 5
```

Elemen yang belum diisi bernilai **zero value** dari tipenya (`0` untuk `int`, `""` untuk `string`, `nil` untuk pointer).

- `len` membatasi index yang boleh dibaca/ditulis: `s[4]` di atas akan **panic**, walaupun rak punya slot ke-5.
- `cap` adalah ruang yang tersedia sebelum `append` perlu membuat rak baru.

### append wajib di-assign

```go
angka := []int{1, 2, 3}
append(angka, 4)          // compile error: append(angka, 4) (value of type []int) is not used
angka = append(angka, 4)  // benar
```

`append` **mengembalikan** bingkai baru (dengan `len` yang bertambah, dan mungkin rak yang baru). Kalau hasilnya tidak disimpan, perubahan itu hilang. Compiler Go menolak kode seperti baris kedua, tapi jebakannya muncul dalam bentuk lain, misalnya di dalam fungsi (lihat di bawah).

### Slicing: mengambil sebagian, berbagi isi

```go
hari := []string{"Sen", "Sel", "Rab", "Kam", "Jum"}
tengah := hari[1:4]   // index 1 sampai SEBELUM 4
fmt.Println(tengah, len(tengah), cap(tengah))

tengah[0] = "SELASA"
fmt.Println(hari)
```

Output:

```
[Sel Rab Kam] 3 4
[Sen SELASA Rab Kam Jum]
```

`tengah` **bukan salinan**. Ia bingkai lain ke rak yang sama, jadi mengubah `tengah[0]` ikut mengubah `hari[1]`. `cap(tengah)` adalah 4 karena dari "Sel" sampai ujung rak ada 4 slot.

Hal yang sama terjadi saat meng-assign slice:

```go
x := []int{1, 2, 3}
y := x       // bingkai kedua, rak yang sama
y[0] = 9
fmt.Println(x) // [9 2 3]
```

### Membuat salinan yang benar-benar terpisah

Kalau kamu butuh data yang **tidak saling memengaruhi**, buat rak baru lalu salin isinya:

```go
asli := []int{1, 2, 3}
salinan := make([]int, len(asli)) // rak baru dengan len yang cukup
n := copy(salinan, asli)          // copy(tujuan, sumber), mengembalikan jumlah yang disalin
salinan[0] = 100
fmt.Println(asli, salinan, n)
```

Output:

```
[1 2 3] [100 2 3] 3
```

Perhatikan bahwa `copy` hanya menyalin sebanyak `len` tujuan. Kalau `salinan` dibuat dengan `make([]int, 0)`, tidak ada yang tersalin. Di kode sehari-hari kamu juga bisa memakai `slices.Clone(asli)` (Go 1.21+), yang melakukan hal yang sama dalam satu baris.

### Slice di dalam fungsi

```go
func ubahPertama(s []string) { s[0] = "DIUBAH" }       // mengubah isi rak
func tambah(s []string)     { s = append(s, "baru") } // mengubah bingkai LOKAL

nama := []string{"andi", "budi"}
ubahPertama(nama)
tambah(nama)
fmt.Println(nama, len(nama))
```

Output:

```
[DIUBAH budi] 2
```

- `ubahPertama` berhasil karena fungsi menerima **salinan bingkai** yang menghadap rak yang sama.
- `tambah` "gagal" karena yang di-`append` adalah bingkai milik fungsi itu sendiri. Pemanggil tidak pernah melihat bingkai barunya.

Aturan praktisnya: **kalau fungsi perlu menambah atau mengurangi elemen, kembalikan slice-nya**, seperti `append` sendiri:

```go
func tambah(s []string) []string { return append(s, "baru") }
nama = tambah(nama)
```

### range memberi salinan nilai

```go
harga := []int{10, 20, 30}
for _, h := range harga {
    h = h * 2 // hanya mengubah variabel h, bukan isi slice
}
fmt.Println(harga)

for i := range harga {
    harga[i] = harga[i] * 2 // mengubah lewat index
}
fmt.Println(harga)
```

Output:

```
[10 20 30]
[20 40 60]
```

Di `for _, h := range harga`, `h` adalah **salinan** elemen. Untuk mengubah isi slice, tulis lewat index: `harga[i] = ...`. Jebakan ini paling sering muncul di slice struct: `for _, u := range users { u.Active = true }` tidak mengubah apa pun.

### nil slice: aman dipakai

```go
var kosong []int
fmt.Println(kosong, len(kosong), kosong == nil)
kosong = append(kosong, 1)
fmt.Println(kosong)
```

Output:

```
[] 0 true
[1]
```

Slice yang belum diisi bernilai `nil`, tapi tetap aman untuk `len`, `range`, dan `append`. Kamu tidak perlu `make` dulu sebelum `append`. Untuk mengecek kosong, pakai `len(s) == 0`.

### Istilah yang perlu dikenal

Istilah-istilah ini muncul di bagian Pendalaman. Cukup pahami artinya dulu.

| Istilah | Arti singkat |
|---|---|
| **Array** | Deretan elemen berukuran tetap, misalnya `[5]int`. Ukurannya bagian dari tipe. |
| **Backing array** | Array tersembunyi tempat data sebuah slice benar-benar disimpan ("rak"). |
| **Slice header** | Data kecil berisi pointer, `len`, dan `cap` yang mewakili sebuah slice ("bingkai"). |
| **Pointer** | Nilai yang berisi alamat memori sesuatu. |
| **len** | Jumlah elemen yang bisa diakses lewat index. |
| **cap** (capacity) | Jumlah slot dari awal slice sampai ujung backing array. |
| **Aliasing** | Dua variabel (atau lebih) yang menunjuk ke memori yang sama, sehingga perubahan lewat satu terlihat dari yang lain. |
| **Alokasi** | Meminta memori baru ke runtime, misalnya saat `make` atau saat `append` membuat rak baru. Alokasi punya biaya. |
| **Heap** | Area memori untuk data yang hidupnya tidak terikat satu pemanggilan fungsi. Dibersihkan oleh GC. |
| **Stack** | Area memori per goroutine untuk variabel lokal fungsi. Sangat murah, hilang saat fungsi selesai. |
| **GC** (garbage collector) | Bagian runtime Go yang membebaskan memori heap yang sudah tidak direferensikan siapa pun. |
| **Zero value** | Nilai default sebuah tipe: `0`, `""`, `false`, `nil`. |
| **In-place** | Mengubah data di memori yang sudah ada, tanpa membuat salinan baru. |
| **Amortized O(1)** | Kadang sebuah operasi mahal (misalnya `append` yang membuat rak baru), tapi kalau dirata-rata dari banyak pemanggilan, biayanya tetap konstan per operasi. |
| **Data race** | Dua goroutine mengakses memori yang sama bersamaan dan minimal satu menulis, tanpa sinkronisasi. |

### Cek pemahaman

**1.** `s := make([]int, 2, 10)`. Berapa `len(s)` dan `cap(s)`? Apa isi `s`?

<details><summary>Jawaban</summary>

`len` 2, `cap` 10, isinya `[0 0]`. Ada 8 slot cadangan yang belum terlihat.

</details>

**2.** `a := []int{1, 2, 3}; b := a; b[1] = 50`. Apa isi `a`?

<details><summary>Jawaban</summary>

`[1 50 3]`. `b := a` hanya menyalin bingkai, sedangkan rak (backing array) tetap sama.

</details>

**3.** Kenapa fungsi `func tambah(s []int) { s = append(s, 1) }` tidak menambah elemen di slice milik pemanggil?

<details><summary>Jawaban</summary>

Fungsi menerima **salinan** header slice. `append` mengembalikan header baru yang hanya disimpan ke variabel lokal `s`, jadi `len` milik pemanggil tidak berubah. Solusinya, kembalikan slice-nya: `func tambah(s []int) []int { return append(s, 1) }`, lalu panggil dengan `x = tambah(x)`.

</details>

**4.** Apa yang salah dari kode ini, dan bagaimana memperbaikinya?

```go
for _, u := range users {
    u.Verified = true
}
```

<details><summary>Jawaban</summary>

`u` adalah salinan setiap elemen, jadi yang diubah salinannya dan `users` tetap. Perbaiki dengan index: `for i := range users { users[i].Verified = true }`.

</details>

**5.** `dst := make([]int, 0, 5); copy(dst, []int{1, 2, 3})`. Berapa elemen yang tersalin?

<details><summary>Jawaban</summary>

**Nol.** `copy` menyalin sebanyak `min(len(dst), len(src))`, dan `len(dst)` adalah 0. Yang penting di sini `len`, bukan `cap`. Gunakan `make([]int, 3)`.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa slice ada: array terlalu kaku

Array di Go adalah **value** dengan ukuran yang merupakan bagian dari tipenya:

```go
var a [4]int      // tipe: [4]int
var b [5]int      // tipe: [5]int — tipe yang BERBEDA dari [4]int
b2 := a           // menyalin SELURUH 4 elemen
b2[0] = 99
fmt.Println(a[0]) // 0 — a tidak berubah
```

Konsekuensinya:

- Fungsi `func sum(a [4]int)` hanya menerima array berukuran tepat 4.
- Mengoper array besar ke fungsi menyalin semua isinya.
- Ukurannya harus diketahui saat compile.

Slice menyelesaikan ini dengan memisahkan **deskripsi** (header kecil) dari **data** (backing array). Array tetap berguna: ia comparable (`==`), bisa jadi key map, dan alokasinya bisa dikontrol penuh (misalnya `[32]byte` untuk hash SHA-256).

---

## 2. Anatomi slice: header 24 byte

Di runtime, slice adalah struct kecil (lihat `runtime/slice.go`):

```go
type slice struct {
    array unsafe.Pointer // pointer ke elemen pertama yang "terlihat"
    len   int            // jumlah elemen yang bisa diakses
    cap   int            // jumlah elemen dari array sampai akhir backing array
}
```

Di mesin 64-bit, ukurannya selalu **24 byte**, berapa pun jumlah elemennya. `unsafe.Sizeof([]int{})` dan `unsafe.Sizeof(make([]int, 1_000_000))` sama-sama `24`.

```go
s := make([]int, 3, 6)
```

```
  slice header (s)                 backing array (di heap / stack)
 ┌─────────┬─────┬─────┐         ┌────┬────┬────┬────┬────┬────┐
 │ array ──┼──┐  │     │         │ 0  │ 0  │ 0  │ 0  │ 0  │ 0  │
 ├─────────┤  └──┼─────┼───────► └────┴────┴────┴────┴────┴────┘
 │ len = 3 │                       [0]  [1]  [2]  [3]  [4]  [5]
 ├─────────┤                       ◄── terlihat ──►◄─ cadangan ─►
 │ cap = 6 │                       ◄──────────── cap ───────────►
 └─────────┘
```

Aturan akses:

- `s[i]` valid jika `0 <= i < len`. `s[3]` di atas → **panic: index out of range**, padahal memorinya ada.
- Re-slicing `s[a:b]` valid jika `0 <= a <= b <= cap`. Jadi `s[0:6]` **sah** dan membuka elemen cadangan.

> **Model mental utama:** slice adalah *jendela* ke sebuah array. `len` adalah lebar jendela, `cap` adalah seberapa jauh jendela bisa digeser ke kanan tanpa pindah rumah.

---

## 3. Slicing berbagi memori

Ekspresi `s[low:high]` **tidak menyalin data**. Ia membuat header baru yang menunjuk ke backing array yang sama:

```go
a := []int{10, 20, 30, 40, 50}
b := a[1:3]

// b.array = &a[1], b.len = 2, b.cap = 4   (cap dihitung dari low sampai akhir array)
```

```
a ──► ┌────┬────┬────┬────┬────┐
      │ 10 │ 20 │ 30 │ 40 │ 50 │
      └────┴────┴────┴────┴────┘
             ▲
b ───────────┘  len=2 (20,30), cap=4 (20,30,40,50)
```

Karena memorinya sama, menulis lewat `b` mengubah `a`:

```go
b[0] = 99
fmt.Println(a) // [10 99 30 40 50]
```

Rumus untuk `s[low:high]`:

| Field | Nilai |
|---|---|
| pointer | `&s[low]` |
| len | `high - low` |
| cap | `cap(s) - low` |

### Full slice expression: `s[low:high:max]`

Bentuk tiga indeks membatasi cap: `cap = max - low`. Ini satu-satunya cara bawaan bahasa untuk **mencegah** slice turunan "melihat" dan menimpa elemen setelahnya.

```go
a := []int{10, 20, 30, 40, 50}
b := a[1:3:3]          // len=2, cap=2
b = append(b, 99)      // cap penuh → alokasi array BARU
fmt.Println(a)         // [10 20 30 40 50] — aman, a tidak tersentuh
```

Kamu akan melihat pola `s[i:j:j]` di library yang hati-hati, misalnya saat membagi buffer menjadi potongan yang diserahkan ke kode lain.

---

## 4. append: menulis di tempat atau pindah rumah

`append(s, x)` melakukan salah satu dari dua hal:

**Kasus A, `len < cap` (masih ada ruang):** tulis `x` ke `s.array[len]`, kembalikan header dengan `len+1`. **Tidak ada alokasi. Backing array sama.**

**Kasus B, `len == cap` (penuh):** alokasikan array baru yang lebih besar, salin semua elemen, tulis `x`, kembalikan header yang menunjuk ke array **baru**. Array lama tidak berubah (dan akan di-GC jika tidak ada yang memakainya lagi).

Inilah sebabnya hasil `append` **wajib** di-assign:

```go
append(s, x)       // compile error: value is not used
s = append(s, x)   // benar
```

Karena kamu tidak tahu kasus A atau B yang terjadi, kamu tidak boleh berasumsi slice hasil `append` berbagi atau tidak berbagi memori dengan slice asal. **Inilah sumber utama bug aliasing.**

### Bug klasik: append ke sub-slice menimpa data induk

Contoh ini sudah dijalankan di Go 1.26:

```go
a := []int{1, 2, 3, 4, 5}
t := a[1:3]            // [2 3], cap=4
t = append(t, 99)      // masih ada cap → menulis ke a[3]!
fmt.Println(a)         // [1 2 3 99 5]   ← angka 4 hilang
fmt.Println(t, len(t), cap(t)) // [2 3 99] 3 4
```

Di production, bentuknya biasanya seperti ini:

```go
func withDefaults(tags []string) []string {
    return append(tags, "default")   // berbahaya!
}

base := make([]string, 0, 10)
base = append(base, "go")
x := withDefaults(base)       // menulis "default" ke base[1]
y := append(base, "rust")     // menulis "rust" ke base[1] juga!
fmt.Println(x)                // [go rust] — x ikut berubah
```

`x` dan `y` berbagi backing array `base`, jadi `append` kedua menimpa hasil yang pertama. Bug ini tidak muncul di test kecil (yang kebetulan cap-nya penuh) dan baru muncul di production ketika ada `make(..., 0, n)`.

Perbaikannya: jangan menulis ke backing array milik pemanggil. Salin dulu, atau batasi cap-nya:

```go
func withDefaults(tags []string) []string {
    out := make([]string, len(tags), len(tags)+1)
    copy(out, tags)
    return append(out, "default")
}

// atau, jika boleh berbagi elemen tapi tidak boleh menimpa:
func withDefaults(tags []string) []string {
    return append(tags[:len(tags):len(tags)], "default") // cap penuh → pasti alokasi baru
}
```

### Strategi pertumbuhan (growth)

Saat penuh, berapa cap barunya? Logikanya ada di `runtime.growslice` → `nextslicecap`:

```go
// disederhanakan dari runtime/slice.go
newcap := oldCap
doublecap := newcap + newcap
if newLen > doublecap {
    return newLen                // butuh lebih dari 2x? pakai yang dibutuhkan
}
const threshold = 256
if oldCap < threshold {
    return doublecap             // slice kecil: kali dua
}
for {
    // slice besar: transisi halus dari 2x ke ~1.25x
    newcap += (newcap + 3*threshold) >> 2
    if uint(newcap) >= uint(newLen) {
        break
    }
}
```

Setelah itu hasilnya **dibulatkan ke size class allocator** (misalnya 8, 16, 32, 48, 64, ... byte), sehingga cap akhir sering lebih besar dari hitungan di atas.

Output asli di Go 1.26 (darwin/arm64) saat melakukan `append` satu per satu ke `[]int` nil:

```
4 8 16 32 64 128 256 512 848 1280 1792 2560
```

Perhatikan:

- Mulai dari **4**, bukan 1. Alokasi pertama dibulatkan ke 32 byte (4 × 8 byte).
- 512 → **848**, bukan 1024. Rumus memberi 832 elemen (6656 byte), lalu dibulatkan ke size class 6784 byte = 848 elemen.
- `append([]byte{}, 'a')` langsung memberi cap **32**.

> **Pelajaran:** jangan pernah menulis kode yang bergantung pada nilai cap setelah `append`. Angka ini berubah antar versi Go dan antar arsitektur. Yang dijamin hanya: cap ≥ len, dan biaya `append` teramortisasi O(1).

### Pre-allocation

Jika jumlah elemen sudah diketahui (atau bisa diperkirakan), alokasikan sekali:

```go
// buruk: ~log2(n) kali alokasi + salin
var ids []int64
for _, u := range users {
    ids = append(ids, u.ID)
}

// baik: 1 alokasi
ids := make([]int64, 0, len(users))
for _, u := range users {
    ids = append(ids, u.ID)
}
```

Untuk 1 juta elemen, versi pertama melakukan puluhan alokasi dan menyalin total jutaan elemen. Di hot path (handler yang dipanggil ribuan kali per detik), perbedaan ini terlihat di profil CPU dan GC.

`slices.Grow(s, n)` berguna jika slice sudah ada dan kamu ingin memastikan ada ruang untuk `n` elemen tambahan.

---

## 5. Slice di parameter fungsi: header-nya yang disalin

Go **selalu pass-by-value**. Saat slice dioper ke fungsi, yang disalin adalah **header 24 byte**, bukan datanya:

```go
func zero(s []int) {
    s[0] = 0          // menulis ke backing array yang SAMA → terlihat oleh pemanggil
}

func grow(s []int) {
    s = append(s, 4)  // mengubah header LOKAL → pemanggil tidak melihat len baru
}

a := []int{1, 2, 3}
zero(a)
grow(a)
fmt.Println(a) // [0 2 3]
```

Ada kasus yang lebih licik. Jika `a` punya cap tersisa, `grow` **benar-benar menulis** 4 ke backing array, tapi `len(a)` di pemanggil tetap 3, jadi angka 4 "tersembunyi" di luar jendela. Nanti, `append` berikutnya dari pemanggil akan menimpanya, atau `a[:4]` akan memperlihatkannya.

Konvensi Go untuk fungsi yang mengubah panjang: **kembalikan slice baru**, seperti `append` itu sendiri.

```go
func addTag(tags []string, t string) []string { ... }
tags = addTag(tags, "go")
```

Alternatifnya adalah pointer ke slice (`*[]T`), tapi itu jarang dan kurang idiomatik. Biasanya hanya muncul di method seperti `func (s *Stack) Push(v T)`, di mana slice-nya adalah field struct.

---

## 6. nil slice vs empty slice

```go
var a []int          // nil slice:   array=nil, len=0, cap=0
b := []int{}         // empty slice: array=<alamat khusus zerobase>, len=0, cap=0
c := make([]int, 0)  // empty slice
```

Hampir semua operasi memperlakukan keduanya sama: `len`, `cap`, `range`, `append`, dan `s[0:0]` semuanya aman pada nil slice. Perbedaannya hanya terlihat di dua tempat:

```go
fmt.Println(a == nil, b == nil) // true false

j1, _ := json.Marshal(a) // null
j2, _ := json.Marshal(b) // []
```

Ini sering muncul di API web: frontend mengharapkan `[]` tapi menerima `null` karena handler mengembalikan nil slice dari query kosong. Pilihan solusinya:

- Inisialisasi eksplisit: `users := []User{}` atau `make([]User, 0)`.
- Di Go 1.24+, opsi `omitzero` pada tag JSON membantu jika field memang boleh dihilangkan. Tapi kalau API kamu berjanji selalu mengembalikan array, inisialisasi eksplisit adalah yang paling jelas.

**Best practice:** di dalam kode, jangan membedakan nil dan empty. Cek dengan `len(s) == 0`, bukan `s == nil`. Bedakan hanya di batas serialisasi.

---

## 7. copy dan cloning

```go
n := copy(dst, src) // menyalin min(len(dst), len(src)) elemen, mengembalikan jumlahnya
```

Jebakan umum: `dst` harus punya **len** yang cukup, bukan sekadar cap.

```go
dst := make([]int, 0, 10)
copy(dst, []int{1, 2, 3}) // menyalin 0 elemen! len(dst) == 0
```

Cara menyalin slice:

```go
c1 := make([]int, len(s)); copy(c1, s)  // eksplisit
c2 := append([]int(nil), s...)          // idiom lama; hasilnya nil jika s kosong
c3 := slices.Clone(s)                   // Go 1.21+, paling jelas
```

`copy` aman untuk region yang **tumpang tindih** (seperti `memmove`). Itu sebabnya pola geser-elemen di bawah ini benar:

```go
copy(s[i:], s[i+1:]) // geser kiri satu posisi, hapus s[i]
```

---

## 8. Menghapus dan menyisipkan in-place

### Hapus, urutan terjaga

```go
func removeAt(s []int, i int) []int {
    copy(s[i:], s[i+1:])
    return s[:len(s)-1]
}
```

Biayanya O(n) karena menggeser elemen, tapi **nol alokasi**.

### Hapus, urutan tidak penting: O(1)

```go
s[i] = s[len(s)-1]
s = s[:len(s)-1]
```

### Sisipkan

```go
func insertAt(s []int, i int, v int) []int {
    s = append(s, 0)       // pastikan ruang (mungkin alokasi)
    copy(s[i+1:], s[i:])   // geser kanan
    s[i] = v
    return s
}
```

### Jebakan GC: elemen pointer di "ekor"

Setelah `s = s[:len(s)-1]`, elemen terakhir **masih ada di backing array**, hanya di luar `len`. Jika elemennya pointer (`*User`, `string`, slice, map, interface), objek yang ditunjuk **tidak bisa di-GC** selama backing array hidup:

```go
// Stack berisi *Request besar
st = st[:len(st)-1]  // Request terakhir tetap tertahan di memori!
```

Perbaikannya, nol-kan dulu sebelum memotong:

```go
var zero T
st[len(st)-1] = zero
st = st[:len(st)-1]
```

Sejak Go 1.22, `slices.Delete`, `slices.Compact`, dan kawan-kawannya otomatis melakukan `clear` pada ekor yang tersisa, karena dulu ini memang menjadi sumber memory leak. Built-in `clear(s[newLen:oldLen])` (Go 1.21+) memudahkan kamu melakukan hal yang sama secara manual.

---

## 9. Memory leak lewat sub-slice

```go
func firstLine(path string) []byte {
    data, _ := os.ReadFile(path)       // misalnya 200 MB
    i := bytes.IndexByte(data, '\n')
    return data[:i]                    // 20 byte... yang menahan 200 MB
}
```

Selama hasil `firstLine` hidup, seluruh 200 MB backing array tidak bisa dibebaskan, karena GC bekerja per objek (backing array), bukan per byte yang terlihat.

Perbaikannya: salin bagian kecilnya.

```go
return bytes.Clone(data[:i])   // atau slices.Clone
```

Pola ini sering muncul di parser, cache (menyimpan potongan request body ke cache global), dan regex (`FindSubmatch` mengembalikan sub-slice dari input).

---

## 10. range: evaluasi sekali, nilai disalin

```go
r := []int{1, 2, 3}
for i := range r {
    if i == 0 {
        r = append(r, 4)  // tidak memperpanjang loop
    }
    fmt.Print(i, " ")
}
// Output: 0 1 2
```

Ekspresi range dievaluasi **sekali** di awal: header (dan len-nya) di-snapshot. Menambah elemen tidak menambah iterasi.

Variabel nilai adalah **salinan**:

```go
for _, u := range users {   // users []User
    u.Active = true         // mengubah salinan; users tidak berubah
}

for i := range users {
    users[i].Active = true  // benar
}
```

Untuk `[]BigStruct`, `for _, v := range` juga **menyalin setiap struct** di setiap iterasi. Untuk struct besar di hot path, akses lewat index lebih murah. (Sejak Go 1.22 setiap iterasi punya variabel `v` sendiri, tapi tetap salinan.)

---

## 11. Pointer ke elemen bisa basi

```go
z := make([]int, 1, 1)
p := &z[0]
z = append(z, 2)  // cap penuh → pindah ke array baru
*p = 100          // menulis ke array LAMA
fmt.Println(z[0]) // 0
```

`p` masih valid secara memori (GC menjaga array lama tetap hidup), jadi tidak crash. Tapi ia menunjuk ke data yang sudah tidak dipakai. Bug ini sangat sulit dilacak. Contoh nyatanya: menyimpan `&items[i]` ke sebuah map index, lalu `items` di-append.

**Aturan:** jangan simpan pointer ke elemen slice yang mungkin masih di-append. Simpan index, atau gunakan `[]*T`.

---

## 12. Konversi slice ↔ array

```go
s := []int{1, 2, 3, 4}

a := [4]int(s)      // Go 1.20+: SALINAN; panic jika len(s) < 4
p := (*[4]int)(s)   // Go 1.17+: pointer ke backing array yang SAMA; panic jika len(s) < 4
p[0] = 99           // s[0] ikut berubah

arr := [3]int{1, 2, 3}
t := arr[:]         // slice yang menunjuk ke arr (berbagi)
```

Array berguna sebagai key map untuk data berukuran tetap:

```go
seen := map[[32]byte]bool{}
seen[sha256.Sum256(body)] = true
```

---

## 13. Slice dan concurrency

Slice **tidak aman** untuk dipakai bersamaan:

```go
var results []int
var wg sync.WaitGroup
for i := range 100 {
    wg.Add(1)
    go func() {
        defer wg.Done()
        results = append(results, i)  // DATA RACE: baca-tulis header & backing array
    }()
}
```

Hasilnya bisa kehilangan elemen, dan `go test -race` akan berteriak.

Yang **aman** tanpa lock adalah menulis ke **index berbeda** dari slice yang sudah dialokasikan, karena tiap goroutine menyentuh memori yang berbeda dan header tidak berubah:

```go
results := make([]int, 100)
for i := range 100 {
    wg.Add(1)
    go func() {
        defer wg.Done()
        results[i] = compute(i)  // aman
    }()
}
wg.Wait()
```

Pola ini juga lebih cepat daripada mutex. Ini cara idiomatik mengumpulkan hasil fan-out yang jumlahnya diketahui.

---

## 14. Package `slices`: pakai, tapi pahami biayanya

Sejak Go 1.21, `slices` menyediakan operasi umum yang sudah dioptimasi dan benar soal edge case:

| Fungsi | Catatan |
|---|---|
| `slices.Clone(s)` | salinan dangkal |
| `slices.Insert(s, i, v...)` | bisa alokasi; hasil harus di-assign |
| `slices.Delete(s, i, j)` | in-place, meng-`clear` ekor (1.22+) |
| `slices.Compact(s)` | hapus duplikat berurutan, in-place |
| `slices.Grow(s, n)` | jamin ruang n elemen tambahan |
| `slices.Clip(s)` | `s[:len(s):len(s)]`, buang cap berlebih |
| `slices.Sort`, `SortFunc`, `BinarySearch` | lebih cepat dari `sort.Slice` (tanpa reflection/interface) |
| `slices.Equal`, `Index`, `Contains` | |
| `slices.Collect(iter)`, `slices.Values(s)` | jembatan ke iterator (Go 1.23) |

Semua fungsi yang **mengubah** slice mengikuti kontrak yang sama dengan `append`: hasilnya harus di-assign, dan slice lama tidak boleh dipakai lagi.

Di latihan topik ini, kamu akan mengimplementasikan versi sederhana dari beberapa fungsi tersebut **tanpa** package `slices`, supaya mekanismenya tertanam di kepala.

---

## 15. Checklist best practice

1. **Selalu assign hasil `append`**, dan anggap slice lama "kadaluarsa".
2. **Jangan `append` ke slice milik orang lain** (parameter, field struct yang di-expose) kecuali kontraknya jelas. Salin, atau pakai `s[:len(s):len(s)]`.
3. **Pre-allocate** dengan `make([]T, 0, n)` jika n diketahui.
4. **Cek kosong dengan `len(s) == 0`**, bukan `s == nil`.
5. **Inisialisasi `[]T{}`** untuk response JSON yang harus `[]`.
6. **Clone sub-slice kecil** dari buffer besar sebelum disimpan lama.
7. **Nol-kan ekor** saat memotong slice berisi pointer (atau pakai `slices.Delete`).
8. **Jangan simpan `&s[i]`** jika `s` masih bisa tumbuh.
9. **Tulis ke index berbeda**, bukan `append` bersama, untuk hasil dari banyak goroutine.
10. **Jangan bergantung pada nilai cap** setelah `append`.

---

## Ringkasan

- Slice = header `{ptr, len, cap}` 24 byte + backing array. Yang dioper ke fungsi adalah salinan header.
- Slicing **berbagi** backing array. `s[a:b:c]` membatasi cap untuk mencegah penimpaan.
- `append` menulis di tempat jika `len < cap`, atau alokasi + salin jika penuh. Karena kamu tidak tahu yang mana, hasilnya wajib di-assign dan aliasing harus diwaspadai.
- Pertumbuhan: ×2 untuk cap < 256, lalu transisi ke ~×1.25, lalu dibulatkan ke size class. Angka pastinya tidak dijamin.
- nil dan empty slice berperilaku sama, kecuali `== nil` dan JSON (`null` vs `[]`).
- Memory leak muncul dari sub-slice yang menahan array besar dan ekor berisi pointer yang tidak dinolkan.
- `range` menyalin nilai dan meng-snapshot panjang. Pointer ke elemen bisa basi setelah `append`.
- Slice tidak thread-safe, tapi menulis ke index berbeda tanpa mengubah header itu aman.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

# Generics: Constraint, Type Set & Kapan Tidak Memakainya

Sejak Go 1.18 kamu bisa menulis fungsi dan tipe yang bekerja untuk banyak tipe sekaligus: `slices.Contains`, `maps.Keys`, `sync.OnceValue`, `atomic.Pointer[T]`. Sebelum itu, pilihannya hanya menulis ulang kode untuk setiap tipe, atau memakai `interface{}` dan kehilangan type safety. Topik ini membahas cara menulis generics yang benar, bagaimana compiler Go mengimplementasikannya (dan kenapa itu memengaruhi performa), dan, yang sama pentingnya, **kapan tidak memakainya**.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menulis fungsi generik dengan type parameter, misalnya `Map`, `Filter`, `Contains`.
- **(Dasar)** Memilih constraint yang tepat: `any`, `comparable`, `cmp.Ordered`, atau constraint buatan sendiri.
- **(Dasar)** Membuat tipe generik seperti `Stack[T]` beserta method-nya.
- Menjelaskan type set, arti `~T`, dan kenapa interface dengan type set hanya boleh jadi constraint.
- Memahami inferensi tipe dan kapan kamu harus menulis type argument secara eksplisit.
- Menjelaskan implementasi GC shape stenciling + dictionary, dan dampaknya ke performa.
- Memutuskan kapan interface biasa lebih tepat daripada generics.
- Memakai generic type alias (Go 1.24).

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: cetakan kue

Bayangkan **cetakan kue** berbentuk bintang. Cetakannya sama, tapi adonannya bisa cokelat, pandan, atau keju. Kamu tidak perlu membeli satu cetakan untuk setiap rasa.

Fungsi generik adalah cetakan itu. **Bentuk logikanya** ditulis sekali, dan **tipe datanya** ("rasa adonan") diisi belakangan, saat fungsi dipakai.

Tanpa generics, kamu terpaksa menulis ini:

```go
func MaxInt(a, b int) int {
    if a > b {
        return a
    }
    return b
}
// MaxFloat64, MaxString, MaxInt64, ... logika yang sama, ditulis berkali-kali
```

### Fungsi generik pertama

```go
func Max[T cmp.Ordered](a, b T) T {
    if a > b {
        return a
    }
    return b
}

fmt.Println(Max(3, 7), Max(2.5, 1.5), Max("apel", "jeruk"))
```

Output:

```
7 2.5 jeruk
```

Bagian-bagiannya:

- `[T cmp.Ordered]` adalah **daftar type parameter**. `T` adalah nama "tipe yang belum ditentukan".
- `cmp.Ordered` adalah **constraint**: syarat yang harus dipenuhi `T`. Di sini, `T` harus tipe yang bisa dibandingkan dengan `<` dan `>` (angka dan string).
- `(a, b T) T`: parameter dan hasil memakai `T`.

Saat kamu memanggil `Max(3, 7)`, Go **menebak** (inferensi) bahwa `T = int`. Kamu juga boleh menulisnya eksplisit:

```go
fmt.Println(Max[float64](3, 2.5)) // 3
```

### Constraint yang paling sering dipakai

| Constraint | Artinya | Operasi yang boleh |
|---|---|---|
| `any` | tipe apa saja | assign, oper, simpan. **Tidak** bisa `==`, `<`, `+` |
| `comparable` | tipe yang bisa `==` | `==`, `!=`, jadi key map |
| `cmp.Ordered` | angka (int, float, ...) dan string | `<`, `<=`, `>`, `>=`, `==` |
| constraint buatan sendiri | sesuai yang kamu definisikan | sesuai isinya |

Compiler menolak operasi yang tidak dijamin constraint:

```go
func Max[T any](a, b T) T {
    if a > b { ... }
}
```

```
invalid operation: a > b (type parameter T cannot use operator >)
```

### Contoh: Map dan Contains

```go
func Map[T, U any](xs []T, f func(T) U) []U {
    out := make([]U, 0, len(xs))
    for _, x := range xs {
        out = append(out, f(x))
    }
    return out
}

func Contains[T comparable](xs []T, v T) bool {
    for _, x := range xs {
        if x == v {
            return true
        }
    }
    return false
}

fmt.Printf("%q\n", Map([]int{1, 2, 3}, strconv.Itoa))
fmt.Println(Contains([]string{"go", "rust"}, "go"))
```

Output:

```
["1" "2" "3"]
true
```

`Map` punya **dua** type parameter: `T` (tipe input) dan `U` (tipe output). Keduanya disimpulkan dari argumen: `[]int` memberi `T = int`, dan `strconv.Itoa` (`func(int) string`) memberi `U = string`.

### Constraint buatan sendiri

```go
type Number interface {
    ~int | ~int64 | ~float64
}

func Sum[T Number](xs []T) T {
    var total T // zero value dari T
    for _, x := range xs {
        total += x
    }
    return total
}

type Rupiah int64

fmt.Println(Sum([]int{1, 2, 3}), Sum([]float64{0.5, 0.25}))
fmt.Println(Sum([]Rupiah{10000, 2500}))
```

Output:

```
6 0.75
12500
```

- `|` artinya "salah satu dari". `Number` mengizinkan `int`, `int64`, atau `float64`.
- `~int64` (dengan tanda tilde) artinya "**semua tipe yang dasarnya** `int64`". Karena itu `Rupiah` (yang didefinisikan sebagai `int64`) diterima. Tanpa `~`, compiler menolak dengan pesan `Rupiah does not satisfy Number (possibly missing ~ for int64 in Number)`.
- `var total T` adalah cara mendapatkan **zero value** untuk tipe apa pun.

### Tipe generik

Struct juga bisa punya type parameter. Ini berguna untuk struktur data:

```go
type Stack[T any] struct {
    items []T
}

func (s *Stack[T]) Push(v T) { s.items = append(s.items, v) }

func (s *Stack[T]) Pop() (T, bool) {
    var zero T
    if len(s.items) == 0 {
        return zero, false
    }
    v := s.items[len(s.items)-1]
    s.items = s.items[:len(s.items)-1]
    return v, true
}

var s Stack[string] // tipe harus disebut lengkap: Stack[string]
s.Push("a")
s.Push("b")
v, ok := s.Pop()
fmt.Println(v, ok) // b true
```

Perhatikan receiver ditulis `(s *Stack[T])`: method memakai type parameter milik tipenya.

### Pakai yang sudah ada di stdlib

Sebelum menulis fungsi generik sendiri, cek package `slices`, `maps`, dan `cmp`:

```go
slices.Max([]int{4, 9, 2})          // 9
slices.Index([]string{"a", "b"}, "b") // 1
slices.Contains(xs, v)
slices.SortFunc(users, func(a, b User) int { return cmp.Compare(a.Age, b.Age) })
maps.Keys(m)                         // iterator (lihat topik Iterator)
```

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Generics** | Fitur untuk menulis kode yang bekerja dengan banyak tipe, dengan type safety tetap terjaga. |
| **Type parameter** | Nama tipe "sementara" di dalam `[...]`, misalnya `T` di `Max[T cmp.Ordered]`. |
| **Type argument** | Tipe sungguhan yang menggantikan type parameter, misalnya `int` di `Max[int]`. |
| **Constraint** | Interface yang membatasi type argument apa yang boleh dipakai. |
| **Type set** | Himpunan semua tipe yang memenuhi sebuah constraint. |
| **`~T`** (tilde) | Semua tipe yang underlying type-nya `T`. |
| **Underlying type** | Tipe dasar dari tipe bernama. `type Rupiah int64` punya underlying type `int64`. |
| **Union** | `A | B | C` di dalam constraint: salah satu dari tipe-tipe itu. |
| **Inferensi tipe** | Compiler menebak type argument dari argumen fungsi, sehingga kamu tidak perlu menulisnya. |
| **Instansiasi** | Proses "mengisi" type parameter dengan type argument, misalnya `Stack[string]`. |
| **Zero value** | `var x T`: nilai default untuk tipe apa pun. |
| **Stenciling** | Strategi compiler membuat salinan kode untuk setiap tipe. |
| **GC shape** | Pengelompokan tipe berdasarkan representasi memorinya; tipe dengan shape sama berbagi satu salinan kode di Go. |
| **Dictionary** | Data tersembunyi yang dioper ke kode generik berisi informasi tipe dan method. |

### Cek pemahaman

**1.** Kenapa `func Contains[T any](xs []T, v T) bool { ... x == v ... }` tidak bisa dikompilasi? Apa perbaikannya?

<details><summary>Jawaban</summary>

Constraint `any` tidak menjamin `T` bisa dibandingkan dengan `==` (misalnya slice tidak bisa). Ganti constraint-nya menjadi `comparable`.

</details>

**2.** `type Celsius float64`. Apakah `Celsius` memenuhi constraint `interface{ float64 }`? Bagaimana dengan `interface{ ~float64 }`?

<details><summary>Jawaban</summary>

`interface{ float64 }` hanya berisi tipe `float64` persis, jadi `Celsius` **tidak** memenuhi. `interface{ ~float64 }` berisi semua tipe dengan underlying type `float64`, jadi `Celsius` memenuhi.

</details>

**3.** Di fungsi `func Pertama[T any](xs []T) T`, bagaimana mengembalikan "nilai kosong" jika `xs` kosong?

<details><summary>Jawaban</summary>

Deklarasikan `var zero T` lalu `return zero`. Itu zero value untuk tipe apa pun (`0`, `""`, `nil`, struct kosong).

</details>

**4.** `func Zero[T any]() T`. Kenapa `x := Zero()` gagal dikompilasi?

<details><summary>Jawaban</summary>

Tidak ada argumen yang bisa dipakai untuk menebak `T`, jadi compiler berkata `cannot infer T`. Tulis eksplisit: `x := Zero[int]()`.

</details>

**5.** Kamu butuh fungsi yang mengambil `[]User` dan mengembalikan slice ID-nya. Perlu menulis fungsi generik baru?

<details><summary>Jawaban</summary>

Tidak harus. Loop biasa 4 baris sudah jelas. Kalau sering, `Map(users, func(u User) int64 { return u.ID })` dengan helper generik yang sudah ada juga oke. Generics bermanfaat saat logika yang **sama persis** dipakai untuk banyak tipe.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa Go butuh generics, dan kenapa terlambat

Sebelum 1.18, kode yang ingin bekerja untuk banyak tipe punya tiga pilihan, semuanya buruk:

1. **Duplikasi:** `SumInts`, `SumFloats`, ... Rawan bug saat satu salinan diperbaiki dan yang lain lupa.
2. **`interface{}` + type assertion:** `func Contains(xs []interface{}, v interface{}) bool`. Kehilangan type safety, butuh boxing (alokasi), dan pemanggil harus mengonversi `[]int` ke `[]interface{}` satu per satu.
3. **Code generation** (`go generate` + template). Berfungsi, tapi menambah langkah build dan kode yang sulit dibaca.

Tim Go menunda generics hampir 10 tahun karena tidak ingin mengorbankan kompilasi cepat, binary kecil, atau kesederhanaan bahasa. Desain akhirnya (type parameters + constraint berbasis interface) sengaja **lebih terbatas** dari C++ templates atau Java generics: tidak ada specialization, tidak ada method dengan type parameter sendiri, tidak ada metaprogramming.

---

## 2. Constraint adalah interface, dan type set adalah maknanya

Di Go 1.18, definisi interface diperluas. Interface sekarang mendefinisikan **type set**: himpunan tipe yang memenuhinya.

```go
interface{ String() string }       // type set: semua tipe yang punya method String()
interface{ int | string }          // type set: {int, string}
interface{ ~int }                  // type set: {int, Rupiah, UserID, ...semua dengan underlying int}
interface{ ~int; String() string } // irisan: underlying int DAN punya String()
any                                // type set: semua tipe
comparable                         // type set: semua tipe yang strictly comparable
```

Aturan menyusunnya:

- **Baris berbeda = irisan (AND).** `interface{ ~int; String() string }` hanya dipenuhi tipe ber-underlying `int` yang juga punya method `String()`.
- **`|` = gabungan (OR).**
- **`~T`** hanya boleh untuk `T` yang underlying type-nya dirinya sendiri (tipe bawaan atau tipe literal seperti `[]byte`). `~Rupiah` tidak valid.

Contoh nyata: constraint di stdlib.

```go
// package cmp
type Ordered interface {
    ~int | ~int8 | ~int16 | ~int32 | ~int64 |
        ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr |
        ~float32 | ~float64 |
        ~string
}
```

### Interface dengan type set hanya boleh jadi constraint

```go
type Number interface{ ~int | ~float64 }
var n Number // compile error
```

```
cannot use type Number outside a type constraint: interface contains type constraints
```

Kenapa? Nilai interface biasa (bagian topik pertama) berisi `{tipe, data}` dan memanggil method lewat itab. `Number` tidak punya method sama sekali; operasi `+` pada nilai `Number` tidak bisa didispatch saat runtime. Jadi interface jenis ini hanya bermakna saat compile.

### Operasi apa yang boleh pada `T`?

Sebuah operasi boleh dipakai pada nilai bertipe `T` hanya jika operasi itu valid untuk **semua** tipe di type set constraint-nya:

- `Number` di atas: `+`, `-`, `*`, `/`, `<` boleh (semua anggota mendukung).
- `interface{ ~int | ~string }`: `+` boleh (keduanya mendukung `+`), `-` tidak.
- `any`: hampir tidak ada operasi, selain assign, `&`, dan konversi ke `any`.

### Pola constraint dengan method dan pointer

Kadang kamu butuh `T` yang punya method dengan **receiver pointer**, sekaligus ingin membuat nilai `T` baru. Pola yang dipakai di banyak library:

```go
type Decoder[T any] interface {
    *T                    // type set: hanya *T
    Decode([]byte) error  // dan punya method Decode
}

func ParseAll[T any, PT Decoder[T]](raw [][]byte) ([]T, error) {
    out := make([]T, len(raw))
    for i, b := range raw {
        if err := PT(&out[i]).Decode(b); err != nil { // konversi *T → PT
            return nil, err
        }
    }
    return out, nil
}

users, err := ParseAll[User](raw) // PT disimpulkan sebagai *User
```

Polanya terlihat rumit, tapi menyelesaikan masalah nyata: `T` sebagai nilai (supaya bisa dibuat dalam slice), `PT` sebagai pointer yang punya method.

---

## 3. `comparable`: ketat vs longgar

`comparable` berisi tipe yang bisa `==`. Detailnya berubah di Go 1.20:

- Sebelum 1.20, tipe interface (`any`, `error`) **tidak** memenuhi `comparable`, karena `==` pada interface bisa panic.
- Sejak 1.20, tipe interface **memenuhi** `comparable` (disebut *spec-comparable* vs *strictly comparable*). Ini supaya `map[any]V` dan `Set[any]` bisa ditulis dengan generics.

Konsekuensinya, panic dari topik pertama bisa muncul di kode generik:

```go
func Eq[T comparable](a, b T) bool { return a == b }

var a, b any = []int{1}, []int{1}
fmt.Println(Eq(1, 1))
fmt.Println(Eq(a, b))
```

Output:

```
true
recover: runtime error: comparing uncomparable type []int
```

(Baris kedua didapat dengan `defer`/`recover`.) Jadi `comparable` **tidak menjamin** bebas panic jika type argument-nya interface.

---

## 4. Inferensi tipe

Compiler menyimpulkan type argument dari:

1. **Argumen fungsi** (*function argument type inference*): `Max(3, 7)` → `T = int`.
2. **Constraint** (*constraint type inference*): pada `ParseAll[User]`, `PT` disimpulkan dari constraint `*T`.
3. **Sejak Go 1.21**, juga dari **tipe tujuan** saat fungsi generik di-assign atau dioper sebagai nilai:

```go
slices.SortFunc(xs, cmp.Compare)         // cmp.Compare[int] disimpulkan
var f func(int, int) int = Max           // Max[int] disimpulkan
```

Kapan inferensi gagal:

- **Tidak ada argumen yang menyebut `T`**: `Zero[T any]() T`, atau `New[T any]() *Stack[T]`. Tulis `Zero[int]()`.
- **Konstanta untyped yang ambigu**: `Max(1, 2.5)` → `T = float64` (konstanta digabung ke tipe default yang paling "lebar"). Tapi `Max(x, 2.5)` dengan `x int` gagal, karena `2.5` tidak bisa jadi `int`.
- **Hanya sebagian type argument yang bisa disimpulkan**: kamu boleh menulis yang depan saja, `Convert[int64](xs)`; sisanya disimpulkan. Karena itu, letakkan type parameter yang **tidak bisa** disimpulkan di **depan** daftar.

---

## 5. Tipe dan method generik: satu batasan besar

Method dari tipe generik boleh memakai type parameter **milik tipenya**, tapi **tidak boleh** punya type parameter sendiri:

```go
type Box[T any] struct{ v T }

func (b Box[T]) Get() T { return b.v } // OK

func (b Box[T]) Map[U any](f func(T) U) Box[U] { ... } // compile error
```

```
method must have no type parameters
```

Kenapa? Method dipakai untuk memenuhi interface, dan pemanggilan lewat interface terjadi saat runtime lewat itab. Kalau method boleh punya type parameter sendiri, runtime harus bisa membuat instansiasi baru `Map[U]` untuk `U` apa pun yang baru diketahui saat program berjalan. Itu tidak mungkin tanpa JIT, dan Go sengaja tidak punya JIT.

Solusinya: **jadikan fungsi biasa**.

```go
func MapBox[T, U any](b Box[T], f func(T) U) Box[U] { return Box[U]{f(b.v)} }
```

Itulah sebabnya helper generik di stdlib selalu berupa fungsi (`slices.SortFunc`, `slices.Collect`, `maps.Keys`), bukan method. API fluent `xs.Filter(...).Map(...)` gaya JavaScript tidak bisa dibuat secara umum di Go.

Hal lain yang perlu diketahui tentang tipe generik:

- **Tidak ada type switch langsung pada `T`.** `switch v.(type)` dengan `v T` ditolak (`cannot use type switch on type parameter value v`). Konversi dulu ke `any`: `switch any(v).(type)`. Tapi kalau kamu sering melakukan ini, kemungkinan interface lebih cocok.
- **Tipe generik harus diinstansiasi sebelum dipakai**: `Stack[int]`, bukan `Stack`.
- **Embedding type parameter tidak boleh**: `type Wrapper[T any] struct{ T }` ditolak.

---

## 6. Implementasi: GC shape stenciling + dictionary

Ada dua strategi klasik mengimplementasikan generics:

| Strategi | Cara | Kelebihan | Kekurangan |
|---|---|---|---|
| **Full stenciling** (monomorfisasi; C++, Rust) | Salinan kode terpisah untuk setiap type argument | Kode tercepat, bisa di-inline penuh | Binary besar, compile lambat |
| **Boxing / dictionary** (Java, Swift sebagian) | Satu salinan kode, tipe dilewatkan saat runtime | Binary kecil, compile cepat | Lebih lambat, indirection |

Go (sejak 1.18) memakai jalan tengah: **GC shape stenciling with dictionaries**.

1. Tipe dikelompokkan berdasarkan **GC shape**: representasi memorinya (ukuran, alignment, letak pointer). Tipe yang underlying type-nya sama punya shape yang sama, dan **semua tipe pointer berbagi satu shape**.
2. Compiler membuat **satu salinan kode per shape**, bukan per tipe.
3. Setiap pemanggilan menyertakan **dictionary** tersembunyi: informasi tentang type argument yang sebenarnya (descriptor tipe, alamat method, cara membuat itab, dll).

Kamu bisa melihatnya sendiri. Program dengan `First[T any](xs []T) T` yang dipanggil untuk `int64`, `Rupiah` (int64), `*User`, `*int`, dan `string`, setelah di-build di Go 1.26 dan diperiksa dengan `go tool nm`:

```
main.First[go.shape.*uint8]   ← dipakai bersama oleh *User dan *int
main.First[go.shape.int64]    ← dipakai bersama oleh int64 dan Rupiah
main.First[go.shape.string]
```

Lima type argument, tiga salinan kode.

```
               First[*User]  First[*int]        First[int64]  First[Rupiah]
                     │             │                  │             │
               dict(*User)   dict(*int)         dict(int64)   dict(Rupiah)
                     └──────┬──────┘                  └──────┬──────┘
                            ▼                                ▼
              First[go.shape.*uint8]             First[go.shape.int64]
              (satu kode mesin)                  (satu kode mesin)
```

### Dampak ke performa

- **Operasi bawaan pada shape non-pointer** (`+`, `<`, `==` pada `int`, `float64`, `string`) dikompilasi langsung untuk shape tersebut. Hasilnya praktis secepat kode non-generik. Benchmark di Go 1.26 (Apple M4), menjumlahkan 1000 `int`: fungsi biasa ~249 ns, versi generik `Sum[T Number]` ~257 ns.
- **Pemanggilan method lewat type parameter** (`x.Area()` dengan `T Shape`) dilakukan lewat dictionary: **indirect call**, sama seperti interface, dan tidak bisa di-inline. Assembly `TotalGeneric[go.shape.*uint8]` menunjukkan `CALL (R2)`, bukan pemanggilan langsung. Jadi generics **tidak otomatis lebih cepat** dari interface untuk kode yang banyak memanggil method.
- Dalam benchmark kecil yang menjumlahkan `Area()` 1000 bentuk: konkret `[]*Rect` ~785 ns, generik `[]*Rect` ~751 ns, interface `[]Shape` ~2650 ns. Generik di sini menang jauh dari interface, padahal keduanya sama-sama indirect call. Perbedaannya datang dari detail lain (bentuk data, apa yang bisa dioptimasi compiler di sekitarnya). **Pelajarannya: jangan menebak, ukur dengan benchmark untuk kasusmu.**
- **Keuntungan nyata generics untuk performa**: menghindari **boxing**. `[]int` tetap `[]int` (8 byte per elemen, tanpa alokasi), sedangkan `[]any` butuh 16 byte per elemen plus alokasi untuk nilai ≥ 256. Container generik (`Set[int]`, `Cache[string, User]`) lebih hemat memori dan GC dibanding versi `any`.

Detail implementasi ini bisa berubah di versi Go mendatang (misalnya stenciling lebih agresif atau PGO), tapi semantik program tidak akan berubah.

---

## 7. Kapan TIDAK memakai generics

Panduan resmi Go blog "When To Use Generics" bisa diringkas begini.

**Pakai generics ketika:**

- Kamu menulis **kode yang sama persis** untuk beberapa tipe, dan yang berbeda hanya tipenya: fungsi slice/map (`Filter`, `GroupBy`, `Chunk`), struktur data (`Set`, `Queue`, `LRU`, `Heap`), utilitas concurrency (`Result[T]`, `Future[T]`, pool bertipe).
- Kamu ingin **menghindari `any`** yang memaksa type assertion di pemanggil, misalnya cache yang mengembalikan `any`.

**Jangan pakai generics ketika:**

- **Yang berbeda adalah perilakunya**, bukan tipenya. Kalau setiap tipe butuh implementasi berbeda (`Notifier` via email/SMS/Slack), itu tugas **interface**. Generics menulis *satu* implementasi untuk banyak tipe; interface memilih *banyak* implementasi lewat satu kontrak.
- **Hanya ada satu tipe** yang dipakai. `Repository[T]` generik untuk 3 entitas yang query-nya berbeda-beda biasanya berakhir dengan type switch di dalamnya.
- **Interface biasa sudah cukup.** `func Write[T io.Writer](w T, ...)` tidak lebih baik dari `func Write(w io.Writer, ...)`; ia hanya lebih sulit dibaca.
- **Kamu butuh type switch pada `T`** di dalam fungsi generik. Itu tanda logikanya tidak benar-benar sama untuk semua tipe.
- **Untuk "terlihat canggih".** Kode generik lebih sulit dibaca, pesan error compiler lebih panjang, dan stack trace memuat `go.shape`.

| Pertanyaan | Jawaban → pilihan |
|---|---|
| Logika sama, hanya tipe data berbeda? | Generics |
| Perilaku berbeda per tipe? | Interface |
| Hanya butuh memanggil method? | Interface (biasanya) |
| Container/algoritma umum, ingin hindari boxing? | Generics |
| Satu tipe saja? | Tipe konkret |

Contoh "generik yang seharusnya interface":

```go
// berlebihan
func Notify[T EmailSender | SMSSender](s T, msg string) error { ... }

// cukup
type Sender interface{ Send(msg string) error }
func Notify(s Sender, msg string) error { return s.Send(msg) }
```

---

## 8. Generic type alias (Go 1.24)

Type alias (`type A = B`) sejak Go 1.9 membuat nama lain untuk tipe yang sama. Sejak **Go 1.24**, alias boleh punya type parameter:

```go
type Set[T comparable] = map[T]struct{}

set := Set[string]{"x": {}}
_, ada := set["x"]
fmt.Println(ada, len(set)) // true 1
```

Bedanya dengan tipe generik biasa (`type Set[T comparable] map[T]struct{}`):

| | `type Set[T] = map[T]struct{}` (alias) | `type Set[T] map[T]struct{}` (tipe baru) |
|---|---|---|
| Identitas tipe | **sama** dengan `map[T]struct{}` | tipe berbeda |
| Bisa punya method? | Tidak | Ya |
| Konversi dari `map[string]struct{}` | tidak perlu | perlu |

Kegunaan utamanya: **refactoring dan migrasi package**. Kamu bisa memindahkan `oldpkg.Cache[K, V]` ke `newpkg.Cache[K, V]` dan meninggalkan `type Cache[K comparable, V any] = newpkg.Cache[K, V]` di package lama, sehingga kode pengguna tetap compile.

---

## 9. Jebakan dan pola umum

### Zero value dan "tidak ditemukan"

```go
func Find[T any](xs []T, pred func(T) bool) (T, bool) {
    for _, x := range xs {
        if pred(x) {
            return x, true
        }
    }
    var zero T
    return zero, false
}
```

Selalu kembalikan `(T, bool)` atau `(T, error)`. Jangan mengandalkan "zero value berarti tidak ada", karena `0` atau `""` bisa jadi nilai yang sah.

### Konversi slice tidak otomatis

`[]Rupiah` tidak bisa dioper ke parameter `[]int64`, walaupun `Rupiah` ber-underlying `int64`. Tapi fungsi generik dengan constraint `~int64` menerimanya. Kalau kamu ingin mempertahankan tipe slice pemanggil (misalnya `type IDs []int64` beserta method-nya), pakai pola dari `slices`:

```go
func Clone[S ~[]E, E any](s S) S { ... } // mengembalikan S (IDs), bukan []E
```

### Pointer receiver dan `T`

Jika constraint `interface{ Reset() }` dan method `Reset` didefinisikan pada `*Buffer`, maka `T` harus `*Buffer`. `var x T` lalu `x.Reset()` akan memanggil method pada **pointer nil**. Gunakan pola `PT interface{ *T; Reset() }` dari bagian 2.

### Pesan error panjang

Error inferensi bisa sulit dibaca. Saat bingung, tulis type argument secara eksplisit (`Map[int, string](...)`) supaya compiler menunjuk lokasi masalah yang sebenarnya.

---

## 10. Checklist best practice

1. **Cek `slices`, `maps`, `cmp`, `sync`, `atomic` dulu** sebelum menulis helper generik.
2. **Mulai dari kode konkret.** Ubah ke generik saat kamu menulis kode yang sama untuk tipe kedua.
3. **Constraint seketat mungkin**: `comparable` jika butuh `==`, `cmp.Ordered` jika butuh `<`, constraint buatan dengan `~` jika butuh aritmetika.
4. **Pakai `~T`** supaya tipe bernama pengguna (`type UserID int64`) ikut diterima.
5. **Perilaku berbeda per tipe → interface**, bukan type switch di dalam fungsi generik.
6. **Method tidak boleh punya type parameter sendiri** → tulis fungsi biasa.
7. **Letakkan type parameter yang tidak bisa disimpulkan di depan.**
8. **Kembalikan `(T, bool)`** untuk "mungkin tidak ada".
9. **Jangan berasumsi generics lebih cepat.** Ukur. Keuntungan pasti hanya hilangnya boxing.

---

## Ringkasan

- Type parameter `[T C]` menulis logika sekali untuk banyak tipe; constraint `C` adalah interface yang mendefinisikan type set.
- `any` (tanpa operasi), `comparable` (`==`), `cmp.Ordered` (`<`), dan constraint union dengan `~T` (semua tipe dengan underlying `T`).
- Interface dengan union/`~` hanya boleh dipakai sebagai constraint.
- `comparable` sejak 1.20 menerima tipe interface, sehingga `==` di kode generik tetap bisa panic.
- Inferensi bekerja dari argumen, constraint, dan (sejak 1.21) tipe tujuan. Jika gagal, tulis type argument eksplisit.
- Method tidak boleh punya type parameter sendiri, karena dispatch lewat interface terjadi saat runtime.
- Go memakai GC shape stenciling + dictionary: satu salinan kode per shape (semua pointer berbagi satu shape). Operasi bawaan cepat; pemanggilan method lewat `T` adalah indirect call seperti interface.
- Generics untuk "logika sama, tipe berbeda"; interface untuk "perilaku berbeda".
- Go 1.24 menambahkan generic type alias, berguna untuk refactoring.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

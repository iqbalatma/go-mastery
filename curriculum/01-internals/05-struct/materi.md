# Struct: Zero Value, Layout Memori & Embedding

Struct adalah tulang punggung hampir semua kode Go. Kamu sudah memakainya setiap hari untuk model, DTO, atau handler. Topik ini membahas hal yang jarang dibahas di tutorial CRUD: **bagaimana struct dirancang agar aman dipakai, hemat memori, dan sulit disalahgunakan**.

Materi ini punya dua lapis:

- **🌱 Dasar**: struct dengan bahasa sederhana. Zero value, menyalin struct, method, `==`, embedding, struct tag, dan istilah yang perlu dikenal. Mulai dari sini jika model memori struct masih terasa asing.
- **🔬 Pendalaman**: cara kerja di dalam dan desain yang matang. Isinya:

1. Filosofi *make the zero value useful*
2. Lazy initialization di method
3. Layout memori: alignment, padding, dan cara menghitungnya
4. Struct kosong `struct{}`
5. Comparability: `==`, map key, dan `reflect.DeepEqual`
6. Embedding: komposisi, bukan inheritance
7. Struct tag & sedikit reflection (`omitempty` vs `omitzero`)
8. Anonymous struct
9. Constructor `NewX` vs functional options
10. Menjaga invariant dengan field unexported, dan pola `noCopy`

---

## 🌱 Dasar

Bagian ini membangun fondasi dulu: apa itu struct, bagaimana nilainya disalin, dan kenapa semua itu penting. Bahasanya sengaja sederhana dan tanpa istilah runtime. Semua contoh bisa kamu jalankan sendiri, dan output yang ditampilkan adalah hasil asli dari Go 1.26.

### Struct itu seperti formulir

Bayangkan selembar **formulir pendaftaran**. Formulir punya kolom-kolom yang tetap (Nama, Umur, Aktif?), dan setiap kolom punya jenis isian tertentu: teks, angka, atau centang. Struct persis seperti itu:

```go
type User struct {
    Name   string   // kolom teks
    Age    int      // kolom angka
    Active bool     // kotak centang
    Tags   []string // daftar
}
```

- `type User struct { ... }` adalah **cetakan formulirnya** (tipe).
- Setiap baris di dalamnya adalah **field** (kolom).
- `var u User` adalah **satu lembar formulir** (nilai) yang dibuat dari cetakan itu.

### Formulir kosong: zero value

Di Go, formulir yang baru dibuat tidak pernah berisi "sampah". Setiap kolom otomatis terisi **nilai kosong bawaan**, yang disebut *zero value*:

```go
var u User
fmt.Printf("%+v\n", u)
fmt.Println(u.Tags == nil, len(u.Tags))
```

Output:

```
{Name: Age:0 Active:false Tags:[]}
true 0
```

| Tipe field | Zero value |
|---|---|
| `string` | `""` (string kosong) |
| `int`, `float64`, dll | `0` |
| `bool` | `false` |
| slice, map, pointer, channel, func, interface | `nil` |
| struct lain | struct itu dengan semua field-nya di-zero-kan |

Kalau kamu hanya mengisi sebagian kolom, sisanya tetap zero value:

```go
u2 := User{Name: "Budi", Age: 30}
fmt.Printf("%+v\n", u2)
// {Name:Budi Age:30 Active:false Tags:[]}
```

> **Kebiasaan baik:** selalu tulis nama field saat membuat struct (`User{Name: "Budi"}`), bukan urutan posisi (`User{"Budi", 30, false, nil}`). Kalau nanti ada field baru, kode dengan nama field tetap benar. Kode berbasis posisi akan error, atau lebih buruk lagi, diam-diam salah isi.

### Menyalin struct = memfotokopi formulir

Ini konsep paling penting di bagian Dasar. Saat kamu meng-assign struct ke variabel lain atau mengopernya ke fungsi, Go **memfotokopi seluruh isinya**. Mencoret fotokopian tidak mengubah aslinya:

```go
type Point struct{ X, Y int }

a := Point{1, 2}
b := a        // fotokopi
b.X = 100
fmt.Println(a, b)
// {1 2} {100 2}
```

Hal yang sama berlaku untuk **method**. Method dengan receiver biasa (value receiver) bekerja pada fotokopi. Method dengan receiver pointer (`*Point`) bekerja pada lembar aslinya:

```go
func (p Point) Geser(dx int) Point { p.X += dx; return p } // mengubah fotokopi, lalu mengembalikannya
func (p *Point) GeserDi(dx int)    { p.X += dx }           // mengubah aslinya

p := Point{1, 1}
q := p.Geser(5)
fmt.Println(p, q) // {1 1} {6 1}   ← p tidak berubah
p.GeserDi(5)
fmt.Println(p)    // {6 1}         ← p berubah
```

Aturan praktisnya: **kalau method perlu mengubah isi struct, pakai pointer receiver.** Topik berikutnya ("Value vs Pointer") membahas ini jauh lebih dalam.

> Hati-hati: kalau struct berisi slice atau map, yang difotokopi hanya "alamat" datanya, bukan datanya. Dua salinan struct akan berbagi isi slice yang sama. Ingat lagi topik Slice.

### Membandingkan struct dengan `==`

Dua struct bisa dibandingkan dengan `==` jika **semua field-nya bisa dibandingkan**. Hasilnya `true` jika setiap field sama:

```go
fmt.Println(Point{1, 2} == Point{1, 2}) // true

seen := map[Point]bool{{1, 2}: true}
fmt.Println(seen[Point{1, 2}], seen[Point{3, 4}]) // true false
```

Karena bisa dibandingkan, `Point` juga bisa dipakai sebagai **key map**. Ini sangat berguna untuk menghapus data duplikat.

Struct yang berisi slice, map, atau func **tidak bisa** dibandingkan dengan `==`. Struct `User` di atas punya field `Tags []string`, sehingga `u == u2` menghasilkan **error saat compile**.

### Menempelkan struct: embedding

Kamu bisa "menempelkan" satu struct ke struct lain tanpa memberi nama field. Field dan method dari struct yang ditempel bisa diakses langsung:

```go
type Waktu struct{ Dibuat string }

type Artikel struct {
    Waktu        // embedding: tanpa nama field
    Judul string
}

art := Artikel{Waktu{"2026-12-09"}, "Belajar Go"}
fmt.Println(art.Dibuat, art.Waktu.Dibuat)
// 2026-12-09 2026-12-09
```

`art.Dibuat` hanyalah singkatan dari `art.Waktu.Dibuat`. Ini **bukan** pewarisan (inheritance) seperti di Java atau PHP: `Artikel` tidak menjadi "jenis" `Waktu`. Ia hanya *berisi* sebuah `Waktu`. Bagian Pendalaman menjelaskan kenapa perbedaan ini penting.

### Label untuk JSON: struct tag

Teks di antara backtick setelah tipe field disebut **struct tag**. Tag dibaca oleh package lain, yang paling sering `encoding/json`:

```go
type Produk struct {
    Nama  string `json:"nama"`
    Harga int    `json:"harga"`
    stok  int    // huruf kecil = unexported → tidak ikut ke JSON
}

out, _ := json.Marshal(Produk{"Kopi", 25000, 10})
fmt.Println(string(out))
// {"nama":"Kopi","harga":25000}
```

Ada dua hal yang perlu diingat di sini:

1. Tag hanyalah **teks metadata**. Go tidak memvalidasinya saat compile, jadi salah ketik `josn:"nama"` akan diam-diam diabaikan.
2. Field berhuruf kecil (unexported) **tidak terlihat** oleh package lain, termasuk `encoding/json`.

### Struct tanpa nama: anonymous struct

Untuk data sekali pakai, kamu tidak perlu membuat tipe baru:

```go
anon := struct {
    OK  bool
    Msg string
}{true, "halo"}
fmt.Printf("%+v\n", anon)
// {OK:true Msg:halo}
```

Ini sering dipakai untuk response JSON sederhana di handler dan untuk table-driven test.

### Ukuran struct dan urutan field

Struct menyimpan field-field-nya berurutan di memori. Komputer lebih cepat membaca data yang posisinya "rapi", jadi Go kadang menyisipkan **ruang kosong** (padding) di antara field. Akibatnya, **urutan field bisa mengubah ukuran struct**:

```go
type A struct {
    a bool
    b int64
    c bool
}
type B struct {
    b int64
    a bool
    c bool
}

fmt.Println(unsafe.Sizeof(A{}), unsafe.Sizeof(B{}))
// 24 16
```

Isinya sama persis, tapi `A` 8 byte lebih besar. Untuk satu struct ini tidak terasa. Tapi untuk jutaan struct di memori (cache, slice besar), selisihnya bisa sampai puluhan MB. Cara menghitungnya dibahas di Pendalaman bagian 3.

### Istilah yang perlu dikenal

Istilah-istilah ini akan sering muncul di bagian Pendalaman:

- **Field**: satu "kolom" di dalam struct, punya nama dan tipe.
- **Zero value**: nilai bawaan saat variabel dibuat tanpa diisi (`0`, `""`, `false`, `nil`, atau struct dengan semua field zero).
- **Method**: fungsi yang "menempel" pada sebuah tipe, misalnya `func (p Point) Geser(...)`.
- **Receiver**: bagian `(p Point)` atau `(p *Point)` di method, yaitu nilai yang dikerjakan oleh method tersebut. *Value receiver* bekerja pada salinan, *pointer receiver* pada aslinya.
- **Exported / unexported**: nama berhuruf besar (`Name`) bisa diakses dari package lain, sedangkan huruf kecil (`stok`) hanya bisa diakses di package yang sama.
- **Embedding**: menempelkan struct (atau interface) ke struct lain tanpa nama field, sehingga field dan method-nya "naik" (dipromosikan) ke struct luar.
- **Comparable**: tipe yang bisa dibandingkan dengan `==`, sehingga bisa jadi key map. Struct comparable jika semua field-nya comparable.
- **Struct tag**: metadata teks di belakang field, misalnya `` `json:"nama"` ``, yang dibaca package lain lewat *reflection*.
- **Reflection**: kemampuan program memeriksa tipe dan field-nya sendiri saat berjalan (package `reflect`). Dipakai oleh `encoding/json` untuk membaca tag.
- **Alignment**: aturan bahwa data berukuran tertentu sebaiknya diletakkan di alamat memori kelipatan tertentu (misalnya `int64` di kelipatan 8).
- **Padding**: ruang kosong yang disisipkan Go di antara field agar aturan alignment terpenuhi.
- **Constructor**: fungsi pembuat nilai yang sudah siap pakai, biasanya bernama `NewX` (misalnya `NewServer`). Go tidak punya constructor bawaan seperti di Java; ini hanya konvensi.
- **Invariant**: aturan yang harus selalu benar tentang isi struct, misalnya "saldo tidak pernah negatif".

### Cek pemahaman

**1.** Apa output kode berikut?

```go
type Akun struct{ Saldo int }
a := Akun{Saldo: 100}
b := a
b.Saldo = 0
fmt.Println(a.Saldo)
```

<details><summary>Jawaban</summary>

`100`. `b := a` memfotokopi seluruh struct, jadi mengubah `b` tidak memengaruhi `a`.

</details>

**2.** `var c Config` dengan `type Config struct { Host string; Port int; Debug bool }`. Apa isi `c.Host`, `c.Port`, dan `c.Debug`?

<details><summary>Jawaban</summary>

`""`, `0`, dan `false`, yaitu zero value masing-masing tipe. Tidak ada error, dan tidak ada nilai "acak".

</details>

**3.** Apakah `type Order struct { ID int; Items []string }` bisa dipakai sebagai key map? Kenapa?

<details><summary>Jawaban</summary>

Tidak. Field `Items` bertipe slice, dan slice tidak comparable, jadi `Order` juga tidak comparable. `map[Order]bool` akan error saat compile.

</details>

**4.** Method `func (a Akun) Setor(n int) { a.Saldo += n }` dipanggil dengan `akun.Setor(50)`. Apakah saldo `akun` bertambah?

<details><summary>Jawaban</summary>

Tidak. Receiver-nya value (`Akun`, bukan `*Akun`), jadi method mengubah salinan yang langsung dibuang. Perbaikannya: `func (a *Akun) Setor(n int)`.

</details>

**5.** Field `password string` (huruf kecil) di sebuah struct. Apakah ia ikut muncul saat struct itu di-`json.Marshal`?

<details><summary>Jawaban</summary>

Tidak. Field unexported tidak bisa diakses oleh package `encoding/json`, jadi selalu dilewati, apa pun tag-nya.

</details>

Sudah paham semuanya? Coba kerjakan **Pemanasan 1 dan 2** di tab Latihan, lalu kembali ke sini untuk Pendalaman.

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

## 1. Make the Zero Value Useful

Di Go, setiap variabel **selalu** diinisialisasi. Tidak ada memori "sampah" seperti di C. Kalau kamu menulis `var x T`, runtime mengisi memori `x` dengan nol: `0`, `false`, `""`, `nil`, dan untuk struct, setiap field diisi zero value-nya secara rekursif.

Rob Pike merangkumnya dalam salah satu *Go Proverbs*:

> **Make the zero value useful.**

Artinya, rancang tipemu supaya `var x T` sudah **langsung bisa dipakai dengan benar** tanpa memanggil constructor.

### Contoh dari standard library

| Tipe | Zero value artinya |
|---|---|
| `sync.Mutex` | mutex dalam keadaan *unlocked*, siap dipakai |
| `sync.WaitGroup` | counter 0 |
| `sync.Once` | belum pernah dijalankan |
| `bytes.Buffer` | buffer kosong, siap `Write` |
| `strings.Builder` | builder kosong, siap `WriteString` |
| `http.Client` | memakai `http.DefaultTransport` |
| `http.Server` | `Handler` nil berarti memakai `http.DefaultServeMux` |

```go
package main

import (
	"bytes"
	"fmt"
	"sync"
)

type Counter struct {
	mu sync.Mutex // zero value: unlocked
	n  int        // zero value: 0
}

func (c *Counter) Inc() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
}

func main() {
	var buf bytes.Buffer // tidak perlu bytes.NewBuffer(nil)
	buf.WriteString("halo")
	fmt.Println(buf.String())

	var c Counter // tidak perlu NewCounter()
	c.Inc()
	fmt.Println(c.n)
}
```

### Kenapa ini penting?

1. **Tipe bisa di-embed dan dijadikan field tanpa ritual.** `Counter` di atas bisa langsung jadi field struct lain, karena `sync.Mutex` tidak butuh `NewMutex()`.
2. **Tidak ada state "belum diinisialisasi" yang membuat panic.** Kalau tipemu butuh constructor, akan selalu ada orang yang lupa memanggilnya.
3. **API lebih kecil.** Constructor tanpa argumen sering cuma noise.

### Jebakan: zero value yang *berbahaya*

Zero value yang "bisa dipakai" belum tentu *aman untuk production*. Contoh paling terkenal:

```go
var c http.Client // Timeout = 0 artinya TANPA timeout
resp, err := c.Get("https://lambat.example.com")
```

`http.Client{}` dan `http.DefaultClient` **tidak punya timeout**. Kalau server lawan menggantung, goroutine kamu ikut menggantung selamanya, koneksi menumpuk, dan file descriptor habis. Ini bug production yang sangat umum. Selalu set `Timeout`, atau pakai `context.WithTimeout` di setiap request.

Pelajarannya, saat kamu mendesain zero value: **zero value sebaiknya berarti default yang aman**, bukan cuma "tidak panic".

### Kapan zero value TIDAK bisa berguna?

Ada tipe yang memang punya dependensi wajib, misalnya `Repository` yang butuh `*sql.DB`. Di sini constructor `NewRepository(db)` wajar dan jujur, karena dependensinya memang tidak punya default yang masuk akal. Jangan memaksa zero value berguna dengan menyembunyikan dependency global.

---

## 2. Lazy Initialization di Method

Masalah klasik: tipe kamu butuh map, dan zero value map adalah `nil`. **Membaca** nil map aman (hasilnya zero value), tapi **menulis** ke nil map membuat panic.

Solusinya: inisialisasi *saat pertama kali dibutuhkan*, di dalam method dengan **pointer receiver**.

```go
type Registry struct {
	m map[string]int
}

func (r *Registry) Set(k string, v int) {
	if r.m == nil { // lazy init
		r.m = make(map[string]int)
	}
	r.m[k] = v
}

func (r *Registry) Get(k string) (int, bool) {
	v, ok := r.m[k] // membaca nil map aman
	return v, ok
}
```

Hal yang harus diperhatikan:

- **Wajib pointer receiver.** Dengan value receiver, `r.m = make(...)` hanya mengubah salinan, sehingga map baru hilang setiap kali method selesai.
- **Lazy init + concurrency = race.** Dua goroutine bisa sama-sama melihat `r.m == nil` lalu sama-sama `make`. Lakukan lazy init **di dalam lock**, atau pakai `sync.Once`:

```go
type Cache struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (c *Cache) Put(k string, v []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = make(map[string][]byte)
	}
	c.m[k] = v
}
```

`bytes.Buffer` memakai teknik serupa: buffer internalnya baru dialokasikan saat `Write` pertama.

---

## 3. Layout Memori: Alignment & Padding

### Kenapa ada alignment?

CPU membaca memori dalam potongan *word* (8 byte di arsitektur 64-bit). Membaca `int64` yang dimulai di alamat kelipatan 8 cukup satu operasi. Kalau alamatnya tidak sejajar, CPU harus membaca dua kali, atau di beberapa arsitektur malah fault. Operasi atomic 64-bit **wajib** sejajar.

Karena itu, compiler Go menjamin setiap field diletakkan di offset yang merupakan kelipatan **alignment** tipenya. Kalau perlu, compiler menyisipkan byte kosong yang disebut **padding**.

### Ukuran & alignment tipe dasar (64-bit: amd64/arm64)

| Tipe | Size | Align |
|---|---|---|
| `bool`, `int8`, `uint8` | 1 | 1 |
| `int16`, `uint16` | 2 | 2 |
| `int32`, `float32`, `rune` | 4 | 4 |
| `int64`, `float64`, `int`, `uintptr`, pointer, `map`, `chan`, `func` | 8 | 8 |
| `string` (pointer + len) | 16 | 8 |
| `[]T` (pointer + len + cap) | 24 | 8 |
| `interface{}` / `any` (type + data) | 16 | 8 |
| `struct{}`, `[0]T` | 0 | 1 (atau align T) |

Aturan untuk struct:

1. Setiap field diletakkan di offset kelipatan `Alignof(field)`.
2. Alignment struct = alignment field **terbesar**.
3. Ukuran total dibulatkan ke atas menjadi kelipatan alignment struct (*trailing padding*), supaya elemen array berikutnya tetap sejajar.

### Contoh perhitungan

```go
type Buruk struct {
	a bool  // offset 0
	b int64 // offset 8  (butuh kelipatan 8, jadi offset 1..7 padding)
	c bool  // offset 16
}           // size 17 dibulatkan ke 24
```

```
Buruk (24 byte)
offset: 0    1                 8                        16   17                 24
        +----+-----------------+------------------------+----+------------------+
        | a  |  padding (7)    |          b             | c  |  padding (7)     |
        +----+-----------------+------------------------+----+------------------+
```

```go
type Bagus struct {
	b int64 // offset 0
	a bool  // offset 8
	c bool  // offset 9
}           // size 10 dibulatkan ke 16
```

```
Bagus (16 byte)
offset: 0                        8    9    10                16
        +------------------------+----+----+-----------------+
        |          b             | a  | c  |  padding (6)    |
        +------------------------+----+----+-----------------+
```

Field dan datanya sama persis, tapi ukurannya **24 vs 16 byte**: 33% lebih hemat.

### Mengukurnya sendiri

```go
package main

import (
	"fmt"
	"unsafe"
)

type Buruk struct {
	a bool
	b int64
	c bool
}

func main() {
	var x Buruk
	fmt.Println(unsafe.Sizeof(x))    // 24
	fmt.Println(unsafe.Alignof(x))   // 8
	fmt.Println(unsafe.Offsetof(x.b)) // 8
	fmt.Println(unsafe.Offsetof(x.c)) // 16
}
```

`unsafe.Sizeof`, `Alignof`, dan `Offsetof` adalah konstanta compile-time, jadi aman dipakai. Kamu tidak sedang melakukan pointer arithmetic.

### Strategi menyusun field

Aturan praktis: **urutkan field dari alignment terbesar ke terkecil.** Field 16/24 byte (string, slice, interface) dan 8 byte di atas, lalu 4, 2, 1.

Tool `fieldalignment` dari `golang.org/x/tools` bisa melakukannya otomatis:

```bash
go run golang.org/x/tools/go/analysis/passes/fieldalignment/cmd/fieldalignment@latest ./...
# tambahkan -fix untuk menyusun ulang otomatis
```

Tool ini juga melaporkan *pointer bytes*: urutan field yang menaruh pointer di depan membuat garbage collector lebih cepat selesai memindai objek, karena GC berhenti memindai setelah pointer terakhir.

### Kapan ini penting dan kapan tidak

- **Penting:** struct yang ada **jutaan instance** di memori (cache entry, node graph, event di ring buffer), atau slice besar `[]T`. Hemat 8 byte × 10 juta = 80 MB.
- **Tidak penting:** struct konfigurasi, handler, atau service yang hanya ada satu instance. Di sini **keterbacaan menang.** Kelompokkan field secara logis, bukan berdasarkan ukuran.

Jangan jadikan fieldalignment linter wajib di seluruh codebase. Itu optimasi prematur yang mengorbankan keterbacaan.

### Jebakan: false sharing

Kebalikan dari menghemat padding: dua field yang sering ditulis oleh **goroutine berbeda** di core berbeda, kalau berada di *cache line* yang sama (biasanya 64 byte), akan saling meng-invalidasi cache. Ini disebut *false sharing*. Kadang padding justru sengaja ditambahkan:

```go
type Counters struct {
	a uint64
	_ [56]byte // padding supaya b ada di cache line berbeda
	b uint64
}
```

Runtime Go memakai teknik ini (`cpu.CacheLinePad`). Lakukan hanya setelah benchmark membuktikan manfaatnya.

---

## 4. Struct Kosong `struct{}`

`struct{}` berukuran **0 byte**. Semua variabel berukuran nol boleh berbagi alamat yang sama (runtime memakai `runtime.zerobase`). Spesifikasi Go bahkan menyatakan pointer ke dua variabel zero-size *mungkin* sama dan *mungkin* berbeda, jadi jangan pernah bergantung pada perbandingan alamatnya.

Kegunaan:

```go
// 1. Set: value tidak memakan memori
seen := make(map[string]struct{})
seen["a"] = struct{}{}
_, ok := seen["a"]

// 2. Sinyal di channel: yang penting kejadiannya, bukan datanya
done := make(chan struct{})
close(done)

// 3. Tipe yang hanya membawa method
type noopLogger struct{}
func (noopLogger) Log(string) {}
```

Bandingkan `map[string]bool` dengan `map[string]struct{}`. Selain lebih hemat, `struct{}` juga **lebih jujur**: dengan `bool` selalu muncul pertanyaan "apa beda key yang tidak ada dengan key bernilai false?".

### Jebakan: zero-size field di akhir struct

```go
type Z struct {
	x int64
	e struct{} // field terakhir
} // Sizeof = 16, bukan 8!
```

Kalau field zero-size ada di **akhir**, compiler menambah padding. Tanpa padding, `&z.e` akan menunjuk ke byte *setelah* objek, yang bisa jadi objek lain, dan itu membingungkan GC. Taruh field zero-size di awal kalau ukuran penting (`struct{ e struct{}; x int64 }` berukuran 8).

---

## 5. Comparability

### Kapan struct bisa dibandingkan dengan `==`?

Struct **comparable** jika *semua* field-nya comparable. Yang tidak comparable: **slice, map, function**, serta struct atau array yang mengandung salah satunya.

```go
type Point struct{ X, Y int }
fmt.Println(Point{1, 2} == Point{1, 2}) // true: dibandingkan field per field

type Bag struct{ Items []string }
// Bag{} == Bag{} // compile error: struct containing []string cannot be compared
```

Struct comparable bisa jadi **map key**. Ini teknik yang sangat berguna untuk key komposit:

```go
type key struct {
	UserID int
	Path   string
}
counts := map[key]int{}
counts[key{1, "/home"}]++
```

Cara ini jauh lebih baik daripada `fmt.Sprintf("%d:%s", id, path)`: tanpa alokasi string, tanpa risiko tabrakan (`"1:2:3"` bisa ambigu), dan type-safe.

### Jebakan: interface di dalam struct, panic saat runtime

```go
type K struct{ v any }

m := map[K]int{}
m[K{[]int{1}}] = 1 // PANIC: runtime error: hash of unhashable type []int
```

Struct dengan field interface **lolos compile** sebagai comparable, karena interface memang comparable. Tapi kalau *dynamic type* di dalamnya tidak comparable, `==` dan hashing akan **panic saat runtime**. Hal yang sama terjadi pada `error` yang berisi struct ber-slice, lalu dibandingkan dengan `==`.

### `==` vs `reflect.DeepEqual`

| | `==` | `reflect.DeepEqual` |
|---|---|---|
| Kapan dicek | compile time | runtime |
| Slice/map | tidak bisa | dibandingkan isinya |
| Kecepatan | cepat | lambat (reflection) |
| `nil` slice vs `[]int{}` | — | **tidak sama** |
| Pointer | bandingkan alamat | ikuti pointer, bandingkan isi |
| func | tidak bisa | sama hanya jika keduanya nil |

```go
fmt.Println(reflect.DeepEqual([]int{}, []int(nil))) // false!
```

Gunakan `reflect.DeepEqual` di **test**, atau lebih baik `slices.Equal` / `maps.Equal` / `go-cmp`. Di **kode production**, hindari: lambat, dan semantiknya sering mengejutkan.

### Konversi antar struct

Dua struct dengan field (nama, tipe, urutan) identik bisa dikonversi langsung, **tag diabaikan** (sejak Go 1.8):

```go
type dbUser struct {
	ID   int    `db:"id"`
	Name string `db:"name"`
}
type apiUser struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

u := apiUser(dbUser{1, "Ani"}) // OK
```

---

## 6. Embedding: Komposisi, Bukan Inheritance

### Mekanisme

```go
type Logger struct{ prefix string }
func (l *Logger) Log(msg string) { fmt.Println(l.prefix + msg) }

type Service struct {
	*Logger // embedded field: nama field-nya "Logger"
	name    string
}

s := Service{Logger: &Logger{"[svc] "}, name: "x"}
s.Log("start") // dipromosikan, sama dengan s.Logger.Log("start")
```

Embedding hanyalah **field tanpa nama + promosi selector**. Compiler menulis ulang `s.Log` menjadi `s.Logger.Log`. Tidak ada vtable, tidak ada `super`, tidak ada dynamic dispatch ke "subclass".

### Ini BUKAN inheritance: buktinya

```go
type Base struct{}
func (Base) Name() string   { return "base" }
func (b Base) Hello() string { return "hello from " + b.Name() }

type Derived struct{ Base }
func (Derived) Name() string { return "derived" }

fmt.Println(Derived{}.Hello()) // "hello from base", BUKAN "derived"
```

Di Java/PHP, `Hello()` akan memanggil `Name()` milik subclass. Di Go, receiver `Hello` adalah `Base`, dan `Base` tidak tahu apa-apa tentang `Derived`. **Tidak ada polymorphism lewat embedding.** Polymorphism di Go hanya lewat **interface**.

Konsekuensinya: kalau kamu butuh perilaku "template method", berikan dependency lewat interface, jangan mengandalkan embedding.

### Shadowing & aturan kedalaman

Selector dicari dari kedalaman terdangkal. Field atau method di struct luar **menutupi** (shadow) yang dipromosikan:

```go
type A struct{ ID int }
type B struct {
	A
	ID string // menutupi A.ID
}

b := B{A: A{ID: 1}, ID: "x"}
fmt.Println(b.ID, b.A.ID) // x 1
```

### Ambiguitas

Dua embedded di kedalaman sama dengan nama yang sama hanya error **kalau dipakai**:

```go
type R struct{}
func (R) Close() error { return nil }
type W struct{}
func (W) Close() error { return nil }

type RW struct {
	R
	W
}

var rw RW
// rw.Close() // compile error: ambiguous selector rw.Close
// var _ io.Closer = rw // juga error: RW tidak punya method Close
```

Solusinya: definisikan `Close` di `RW` sendiri, misalnya menutup keduanya.

### Method set & embedding pointer vs value

| Embed | Method set `S` | Method set `*S` |
|---|---|---|
| `T` | method receiver `T` | method receiver `T` dan `*T` |
| `*T` | method receiver `T` dan `*T` | method receiver `T` dan `*T` |

Kalau kamu embed `T` (value), lalu `T` punya method pointer receiver, maka hanya `*S` yang memenuhi interface yang butuh method itu.

**Jebakan nil embedded pointer:**

```go
type Service struct{ *Logger }
var s Service
s.Log("x") // PANIC: nil pointer dereference (Logger nil)
```

Embedding pointer membuat zero value **tidak berguna**. Pertimbangkan embed value, atau tolak nil di constructor.

### Embedding interface di struct

```go
type Store interface {
	Get(id int) (string, error)
	Put(id int, v string) error
	Delete(id int) error
}

// Mock parsial untuk test: cukup override Get.
type fakeStore struct {
	Store // nil interface
}

func (fakeStore) Get(int) (string, error) { return "ok", nil }
```

`fakeStore` otomatis memenuhi `Store`. Memanggil `Put` akan **panic** (nil interface), dan untuk test itu justru bagus karena langsung ketahuan kalau kode memanggil method yang tidak kamu duga. Teknik ini juga dipakai untuk **decorator**: embed implementasi asli, override satu method saja.

```go
type loggingStore struct {
	Store // implementasi asli, non-nil
}

func (s loggingStore) Put(id int, v string) error {
	log.Printf("put %d", id)
	return s.Store.Put(id, v) // panggil yang dibungkus secara eksplisit
}
```

### Jebakan besar: embed `sync.Mutex`

```go
type Cache struct {
	sync.Mutex // JANGAN untuk tipe exported
	m map[string]string
}
```

Karena dipromosikan, `Cache` sekarang punya method **publik** `Lock()` dan `Unlock()`. Siapa pun di luar package bisa mengunci cache kamu, dan detail sinkronisasi bocor menjadi bagian dari API. Lebih aman:

```go
type Cache struct {
	mu sync.Mutex // field unexported
	m  map[string]string
}
```

Aturan yang sama berlaku umum: **embedding mengekspor seluruh method set yang di-embed.** Embed hanya kalau kamu memang ingin semua method itu menjadi API tipemu.

---

## 7. Struct Tag & Reflection Singkat

Tag adalah string metadata yang hanya bisa dibaca lewat reflection:

```go
type User struct {
	ID    int    `json:"id" db:"user_id"`
	Email string `json:"email,omitempty"`
	pass  string // unexported: diabaikan encoding/json
}

f, _ := reflect.TypeFor[User]().FieldByName("ID")
fmt.Println(f.Tag.Get("db")) // user_id
```

Format konvensional: `key:"value"` dipisah spasi. Salah format (misalnya `json: "id"` dengan spasi) **tidak error saat compile**, hanya diabaikan diam-diam. `go vet` (analyzer `structtag`) menangkapnya, jadi jalankan vet di CI.

### `omitempty` vs `omitzero` (Go 1.24)

`omitempty` membuang field yang "kosong": `false`, `0`, `""`, `nil` pointer/interface, dan slice/map/array **panjang 0**. Tapi `omitempty` **tidak bekerja untuk struct**, termasuk `time.Time`:

```go
type Out struct {
	T  time.Time       `json:"t,omitempty"`
	U  time.Time       `json:"u,omitzero"`
	S  struct{ X int } `json:"s,omitempty"`
	S2 struct{ X int } `json:"s2,omitzero"`
	L  []int           `json:"l,omitempty"`
	L2 []int           `json:"l2,omitzero"`
}

b, _ := json.Marshal(Out{L2: []int{}})
// {"t":"0001-01-01T00:00:00Z","s":{"X":0},"l2":[]}
```

- `omitzero` membuang field yang **zero value**. Kalau tipenya punya method `IsZero() bool` (seperti `time.Time`), method itu yang dipakai.
- Perhatikan `L2`: `[]int{}` **bukan** zero value (zero value slice adalah `nil`), jadi tetap muncul.
- Boleh digabung: `json:"x,omitempty,omitzero"`.

---

## 8. Anonymous Struct

Struct tanpa nama tipe, cocok untuk penggunaan **sekali di satu tempat**.

```go
// Table-driven test: pola paling umum
tests := []struct {
	name string
	in   string
	want int
}{
	{"kosong", "", 0},
	{"satu", "a", 1},
}

// Response JSON ad-hoc di handler
json.NewEncoder(w).Encode(struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}{"ok", 3})

// Mengelompokkan variabel global terkait
var config struct {
	Port    int
	Verbose bool
}
```

Kalau struct anonim yang sama muncul di dua tempat, itu tanda ia layak diberi nama.

---

## 9. Constructor `NewX` vs Functional Options

### Konvensi constructor

```go
func NewClient(baseURL string) *Client
func NewClient(baseURL string) (*Client, error) // kalau validasi bisa gagal
```

Masalah muncul ketika konfigurasinya banyak dan sebagian besar opsional:

```go
NewServer(":8080", 30*time.Second, 100, true, nil, "") // apa arti true?
```

### Opsi A: config struct

```go
type Config struct {
	Timeout time.Duration // 0 berarti default 30s
	MaxConn int           // 0 berarti default 100
}
func NewServer(addr string, cfg Config) *Server
```

Sederhana dan mudah dibaca. Kelemahannya: zero value harus berarti "default". Bagaimana membedakan "tidak diisi" dari "sengaja 0"? Dan validasi baru terjadi di dalam `NewServer`.

### Opsi B: functional options (Rob Pike, dipopulerkan Dave Cheney)

```go
type Server struct {
	addr    string
	timeout time.Duration
	maxConn int
}

type Option func(*Server) error

func WithTimeout(d time.Duration) Option {
	return func(s *Server) error {
		if d <= 0 {
			return fmt.Errorf("timeout harus > 0, dapat %v", d)
		}
		s.timeout = d
		return nil
	}
}

func NewServer(addr string, opts ...Option) (*Server, error) {
	s := &Server{addr: addr, timeout: 30 * time.Second, maxConn: 100} // default
	for _, opt := range opts {
		if err := opt(s); err != nil {
			return nil, err
		}
	}
	return s, nil
}

srv, err := NewServer(":8080", WithTimeout(5*time.Second))
```

Kelebihan:

- Default ditentukan di **satu tempat**, dan "tidak diisi" benar-benar berbeda dari "diisi 0".
- **Backward compatible:** menambah option baru tidak mengubah signature.
- Setiap option bisa memvalidasi inputnya sendiri.

Kelemahan: lebih banyak kode, dan option sulit diinspeksi atau di-serialize (misalnya untuk dibaca dari file config).

**Rekomendasi:** pakai config struct untuk konfigurasi yang dimuat dari file atau env. Pakai functional options untuk **library** dengan banyak opsi yang jarang diubah, misalnya client SDK, gRPC (`grpc.WithTransportCredentials`), atau zap.

---

## 10. Invariant dengan Field Unexported & Pola noCopy

### Invariant

*Invariant* adalah kondisi yang selalu benar untuk objek yang valid, misalnya "`Money.currency` tidak pernah kosong" atau "`Range.min <= Range.max`". Kalau field-nya exported, siapa pun bisa merusaknya:

```go
r := Range{Min: 10, Max: 1} // invalid, tapi compile
```

Cara menjaganya: field **unexported**, dan satu-satunya pintu masuk adalah constructor atau method yang memvalidasi.

```go
type Range struct{ min, max int }

func NewRange(min, max int) (Range, error) {
	if min > max {
		return Range{}, errors.New("min > max")
	}
	return Range{min, max}, nil
}

func (r Range) Min() int { return r.min }
```

Ingat batasannya: di dalam package yang sama, field unexported tetap bisa disentuh. Enkapsulasi di Go berada di **level package**, bukan level tipe. Selain itu, `Range{}` (zero value) tetap bisa dibuat dari luar, jadi pastikan zero value-mu juga valid, atau dokumentasikan bahwa zero value tidak valid.

### Masalah copy

Struct di Go **disalin saat di-assign, dikirim ke fungsi, atau di-range**. Untuk tipe yang menyimpan `sync.Mutex`, menyalin itu fatal: salinannya punya mutex terpisah, sehingga lock tidak lagi melindungi apa pun.

```go
type Counter struct {
	mu sync.Mutex
	n  int
}

func (c Counter) Inc() { // BUG: value receiver menyalin mutex
	c.mu.Lock()
	c.n++ // mengubah salinan
	c.mu.Unlock()
}
```

`go vet` (analyzer `copylocks`) menangkap ini: `Inc passes lock by value`.

### Pola `noCopy`

Untuk tipe yang **tidak** mengandung mutex tapi tetap tidak boleh disalin, kamu bisa "meminjam" deteksi `copylocks`:

```go
// noCopy bisa di-embed ke struct yang tidak boleh disalin setelah dipakai.
// Ukurannya nol dan hanya berguna untuk go vet.
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

type Conn struct {
	noCopy noCopy // field bernama, bukan embedding, supaya Lock tidak dipromosikan
	fd     int
}
```

`go vet` menganggap semua tipe dengan method `Lock()` dan `Unlock()` sebagai lock, sehingga menyalin `Conn` akan memicu peringatan. `sync.WaitGroup`, `sync.Cond`, dan `sync.Pool` memakai pola ini.

`strings.Builder` memakai cara lain yang dicek saat runtime: ia menyimpan pointer ke dirinya sendiri (`addr *Builder`) dan panic kalau dipakai dari alamat berbeda (`strings: illegal use of non-zero Builder copied by value`).

---

## Ringkasan

- **Zero value harus berguna dan aman.** `var x T` sebaiknya siap pakai. Contoh di stdlib: `sync.Mutex`, `bytes.Buffer`, `strings.Builder`. Waspadai zero value yang berbahaya seperti `http.Client{}` tanpa timeout.
- **Lazy init** di method pointer receiver membuat zero value berguna walaupun ada map atau buffer. Di kode concurrent, lakukan di dalam lock.
- **Alignment:** field diletakkan di kelipatan alignment-nya, dan ukuran struct dibulatkan ke kelipatan alignment terbesar. Urutkan field dari besar ke kecil **hanya** untuk struct yang punya banyak instance. Ukur dengan `unsafe.Sizeof` dan `fieldalignment`.
- **`struct{}`** berukuran 0. Pakai untuk set dan sinyal channel. Hindari menaruhnya di akhir struct.
- **Comparable** jika semua field comparable. Struct comparable adalah map key komposit yang bagus. Field interface bisa membuat panic saat runtime. `reflect.DeepEqual` untuk test, bukan production.
- **Embedding = komposisi + promosi selector**, bukan inheritance. Tidak ada dynamic dispatch, jadi polymorphism hanya lewat interface. Hati-hati dengan shadowing, ambiguitas, nil embedded pointer, dan embed `sync.Mutex` yang membocorkan `Lock`/`Unlock`.
- **Tag** dibaca lewat reflection. Typo tidak terdeteksi compiler, jadi andalkan `go vet`. `omitzero` (Go 1.24) memperbaiki kelemahan `omitempty` untuk struct dan `time.Time`.
- **Anonymous struct** cocok untuk table test dan JSON ad-hoc.
- **Config struct vs functional options:** pilih sesuai siapa pemakainya. Functional options unggul untuk library yang API-nya harus stabil.
- **Field unexported** menjaga invariant di level package. **`noCopy`** memanfaatkan `go vet copylocks` untuk mencegah tipe disalin.

# Value vs Pointer, Stack vs Heap & Escape Analysis

Kamu pasti sudah ribuan kali menulis `func (s *Service) Create(...)` dan `return &User{...}`. Topik ini membedah **apa yang sebenarnya terjadi** di balik dua karakter kecil `&` dan `*`: apa yang dicopy, di mana memori hidup, siapa yang memutuskan, dan berapa ongkosnya.

Topik ini punya dua lapis:

- **🌱 Dasar:** apa itu pointer, kapan nilai disalin, dan kapan perubahan "terlihat" dari luar. Dijelaskan dengan bahasa sederhana dan contoh kecil. Mulai dari sini kalau `&` dan `*` masih terasa seperti hafalan.
- **🔬 Pendalaman:** cara kerja di dalam: method set, addressability, stack vs heap, escape analysis, dan biaya GC. Setelah bagian ini kamu bisa membaca kode lalu memprediksi "ini dicopy", "ini escape ke heap", dan "ini bug aliasing", lalu membuktikannya dengan tools.

---

## 🌱 Dasar

### Analogi: fotokopi vs alamat rumah

Bayangkan kamu punya dokumen berisi data rekening, lalu temanmu perlu memprosesnya. Ada dua cara memberikannya:

1. **Kasih fotokopi.** Temanmu boleh mencoret-coret fotokopinya sesuka hati, dan dokumen aslimu tetap bersih. Ini **value**.
2. **Kasih alamat rumahmu.** Temanmu datang ke rumahmu dan menulis langsung di dokumen asli. Semua perubahannya ikut kamu lihat. Ini **pointer**.

Di Go, setiap kali kamu mengoper sesuatu ke fungsi, Go **selalu memberi fotokopi**. Pointer adalah triknya: kamu memfotokopi *alamat*-nya. Fotokopi sebuah alamat tetap menunjuk ke rumah yang sama.

### Contoh 1: fungsi menerima salinan

```go
package main

import "fmt"

type Akun struct {
	Pemilik string
	Saldo   int
}

func tambahValue(a Akun) {
	a.Saldo += 100
	fmt.Println("  di dalam tambahValue:", a.Saldo)
}

func tambahPointer(a *Akun) {
	a.Saldo += 100
	fmt.Println("  di dalam tambahPointer:", a.Saldo)
}

func main() {
	akun := Akun{Pemilik: "Budi", Saldo: 50}

	tambahValue(akun)
	fmt.Println("setelah tambahValue:", akun.Saldo)

	tambahPointer(&akun)
	fmt.Println("setelah tambahPointer:", akun.Saldo)
}
```

Output:

```
  di dalam tambahValue: 150
setelah tambahValue: 50
  di dalam tambahPointer: 150
setelah tambahPointer: 150
```

Perhatikan baris kedua. Di dalam `tambahValue` saldonya memang 150, tapi itu saldo milik **salinan**. Begitu fungsi selesai, salinannya dibuang, dan `akun` di `main` tetap 50. `tambahPointer` menerima alamat `akun`, jadi yang diubah adalah `akun` itu sendiri.

Ini bug yang sering muncul di kode CRUD: fungsi "update" yang menerima `User` (bukan `*User`), mengubah field-nya, lalu heran kenapa perubahannya tidak tersimpan.

### Contoh 2: `&` dan `*`

Hanya dua simbol yang perlu kamu kuasai:

| Simbol | Dibaca | Artinya |
|---|---|---|
| `&x` | "alamat x" | ambil alamat memori variabel `x` |
| `*p` (di ekspresi) | "isi dari p" | buka alamat yang disimpan `p`, ambil/ubah nilainya (*dereference*) |
| `*T` (di tipe) | "pointer ke T" | tipe untuk variabel yang menyimpan alamat sebuah `T` |

```go
package main

import "fmt"

func main() {
	x := 10
	p := &x // p menyimpan ALAMAT x

	fmt.Println(x, *p) // *p = "nilai di alamat yang disimpan p"

	*p = 20        // ubah nilai di alamat itu
	fmt.Println(x) // x ikut berubah, karena p menunjuk ke x

	fmt.Println(p == &x) // p dan &x adalah alamat yang sama

	var q *int           // pointer yang belum menunjuk ke mana-mana
	fmt.Println(q == nil)
}
```

Output:

```
10 10
20
true
true
```

```
   variabel x                 variabel p
 ┌───────────┐             ┌─────────────┐
 │    20     │ ◄────────── │  alamat x   │
 └───────────┘             └─────────────┘
  *p membaca/menulis kotak ini
```

Untuk struct, Go membantumu: `a.Saldo` pada `a *Akun` otomatis dibaca sebagai `(*a).Saldo`. Karena itu kamu jarang menulis `*` secara eksplisit saat bekerja dengan struct.

### Contoh 3: method receiver juga salinan atau alamat

Method hanyalah fungsi dengan parameter khusus di depan, yang disebut **receiver**. Aturan fotokopi tadi berlaku persis sama:

```go
package main

import "fmt"

type Lampu struct {
	Nyala bool
}

// value receiver: method menerima SALINAN Lampu
func (l Lampu) NyalakanSalah() { l.Nyala = true }

// pointer receiver: method menerima ALAMAT Lampu
func (l *Lampu) Nyalakan() { l.Nyala = true }

func (l Lampu) Status() string {
	if l.Nyala {
		return "nyala"
	}
	return "mati"
}

func main() {
	var lampu Lampu

	lampu.NyalakanSalah()
	fmt.Println("setelah NyalakanSalah:", lampu.Status())

	lampu.Nyalakan() // Go otomatis mengubahnya jadi (&lampu).Nyalakan()
	fmt.Println("setelah Nyalakan:", lampu.Status())
}
```

Output:

```
setelah NyalakanSalah: mati
setelah Nyalakan: nyala
```

Aturan praktis: **kalau method mengubah isi struct, pakai pointer receiver (`*T`).** Method yang hanya membaca boleh memakai value receiver. Meski begitu, kebanyakan tim memilih semua method sebuah tipe memakai pointer receiver supaya konsisten. Alasannya dibahas di bagian Pendalaman.

### Contoh 4: nil pointer

Pointer yang belum diisi bernilai `nil`, artinya "tidak menunjuk ke mana pun". Mengakses isinya membuat program panic:

```go
package main

import "fmt"

type Akun struct{ Saldo int }

func main() {
	var a *Akun // nil: belum menunjuk ke Akun mana pun
	if a == nil {
		fmt.Println("a masih nil, jangan diakses")
	}
	fmt.Println(a.Saldo) // panic!
}
```

Output:

```
a masih nil, jangan diakses
panic: runtime error: invalid memory address or nil pointer dereference
```

Ini error paling umum di Go production. Biasanya terjadi karena fungsi seperti `FindUser` mengembalikan `(*User, error)`, lalu errornya tidak dicek, padahal user-nya `nil`. Selalu cek error (atau `nil`) sebelum memakai pointer hasil fungsi.

### Contoh 5: mengembalikan alamat variabel lokal itu aman

Kalau kamu datang dari C, ini terlihat menakutkan. Di Go justru normal:

```go
package main

import "fmt"

type Akun struct{ Saldo int }

func bukaAkun(saldoAwal int) *Akun {
	a := Akun{Saldo: saldoAwal} // variabel lokal...
	return &a                   // ...tapi alamatnya dikembalikan. Aman di Go!
}

func main() {
	a := bukaAkun(10)
	a.Saldo += 5 // otomatis (*a).Saldo
	fmt.Println(a.Saldo)

	b := new(Akun) // sama dengan &Akun{}
	fmt.Println(b.Saldo, b == nil)
}
```

Output:

```
15
0 false
```

Kenapa aman? Compiler melihat bahwa alamat `a` "keluar" dari fungsi, jadi `a` disimpan di **heap** (memori yang hidup lebih lama), bukan di **stack** (memori sementara milik fungsi). Analoginya, stack adalah meja kerja yang dibereskan setiap kali fungsi selesai, sedangkan heap adalah gudang yang dibersihkan petugas kebersihan (garbage collector) hanya kalau barangnya sudah tidak dipakai siapa pun. Keputusan ini disebut **escape analysis**, dan kamu bisa melihatnya sendiri:

```bash
go build -gcflags=-m main.go
# ./main.go:8:2: moved to heap: a
```

Kamu tidak perlu mengatur ini secara manual. Cukup tahu bahwa ini ada, karena di bagian Pendalaman kita akan membahas kenapa terlalu banyak alokasi heap bisa memperlambat aplikasi.

### Kapan pakai pointer? Versi sederhana

| Pakai **pointer** (`*T`) kalau… | Pakai **value** (`T`) kalau… |
|---|---|
| fungsi/method perlu **mengubah** isinya | cukup **membaca** |
| perlu menyatakan "tidak ada" lewat `nil` (mis. hasil pencarian) | nilainya selalu ada |
| struct-nya berisi `sync.Mutex` atau sejenisnya | tipe kecil: `int`, `time.Time`, struct beberapa field |
| semua method lain tipe itu sudah memakai `*T` (konsisten) | ingin data aman dari perubahan tak sengaja |

Satu hal lagi: slice, map, dan channel sudah berisi pointer di dalamnya. Jadi kamu **tidak perlu** `*[]T` atau `*map[K]V` hanya untuk mengubah elemennya.

### Istilah yang perlu dikenal

Istilah-istilah ini dipakai di bagian Pendalaman:

- **Alamat memori.** Nomor lokasi tempat sebuah nilai disimpan di RAM, misalnya `0x14000012345`.
- **Pointer.** Variabel yang isinya alamat memori. Tipenya ditulis `*T`.
- **Dereference.** Mengambil atau mengubah nilai di alamat yang disimpan pointer, ditulis `*p`.
- **nil.** Zero value untuk pointer (dan slice, map, chan, func, interface). Untuk pointer artinya "tidak menunjuk ke mana pun".
- **Pass-by-value.** Argumen fungsi selalu disalin. Go tidak punya pass-by-reference.
- **Receiver.** Parameter khusus di depan nama method, misalnya `(l *Lampu)`.
- **Value receiver / pointer receiver.** Receiver berupa salinan (`T`) atau alamat (`*T`).
- **Method set.** Daftar method yang "dimiliki" sebuah tipe. Ini menentukan interface mana yang dipenuhi tipe tersebut. `*T` memiliki semua method `T` dan `*T`, sedangkan `T` hanya memiliki method dengan value receiver.
- **Addressable.** Sesuatu yang bisa diambil alamatnya dengan `&`. Variabel dan elemen slice bisa, sedangkan elemen map dan nilai return fungsi tidak bisa.
- **Stack.** Memori sementara milik satu pemanggilan fungsi. Sangat cepat, dan otomatis dibersihkan saat fungsi selesai.
- **Heap.** Memori bersama yang hidup lebih lama dari satu fungsi, dan dibersihkan oleh GC.
- **Escape analysis.** Analisis compiler untuk memutuskan apakah sebuah variabel cukup disimpan di stack atau harus "kabur" (*escape*) ke heap.
- **GC (garbage collector).** Bagian runtime yang mencari data di heap yang sudah tidak ditunjuk siapa pun, lalu membebaskannya. Semakin banyak alokasi heap, semakin banyak kerja GC.
- **Alokasi.** Meminta memori baru di heap. Diukur dengan `testing.AllocsPerRun` atau benchmark `-benchmem`.
- **Aliasing.** Dua variabel yang menunjuk ke data yang sama, sehingga perubahan lewat salah satunya terlihat dari yang lain.

### Cek pemahaman

**1.** `func reset(u User) { u.Name = "" }` dipanggil dengan `reset(user)`. Apakah `user.Name` jadi kosong?

<details><summary>Jawaban</summary>

Tidak. `reset` menerima salinan `user`, jadi yang dikosongkan adalah salinannya. Supaya berhasil, ubah signature-nya menjadi `func reset(u *User)` lalu panggil dengan `reset(&user)`.

</details>

**2.** Apa output kode ini?

```go
x := 1
p := &x
q := p
*q = 5
fmt.Println(x, *p)
```

<details><summary>Jawaban</summary>

`5 5`. `q := p` menyalin *alamat*, sehingga `p` dan `q` sama-sama menunjuk ke `x`. Menulis lewat `*q` mengubah `x`, dan `*p` membaca `x` yang sama.

</details>

**3.** Kenapa `func (c Counter) Inc() { c.n++ }` tidak pernah menaikkan hitungan?

<details><summary>Jawaban</summary>

Karena receiver-nya value: `Inc` bekerja pada salinan `Counter`, dan salinan itu dibuang saat method selesai. Ubah menjadi `func (c *Counter) Inc()`. Ini persis Soal 1 di tab Latihan.

</details>

**4.** Apakah `return &a` di mana `a` adalah variabel lokal merupakan bug di Go?

<details><summary>Jawaban</summary>

Bukan. Escape analysis memindahkan `a` ke heap, sehingga alamatnya tetap valid setelah fungsi selesai. GC akan membersihkannya saat sudah tidak dipakai.

</details>

**5.** Perlukah `func addItem(items *[]Item)` hanya untuk mengubah `items[0].Price`?

<details><summary>Jawaban</summary>

Tidak. Slice sudah membawa pointer ke data elemennya, jadi `func f(items []Item) { items[0].Price = 10 }` sudah mengubah data caller. Pointer ke slice baru diperlukan kalau fungsi mengubah **panjang** slice (misalnya `append`). Itu pun cara yang lebih idiomatik adalah mengembalikan slice baru.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

## 1. Aturan Nomor Satu: Go Selalu Pass-by-Value

Di Go **tidak ada** pass-by-reference. Setiap kali kamu:

- memanggil fungsi dengan argumen,
- melakukan assignment `a = b`,
- mengirim nilai ke channel,
- menyimpan nilai ke interface, map, atau slice,
- melakukan `range` atas slice/array/map,

Go **menyalin nilai**. Pertanyaannya selalu: *nilai itu isinya apa?*

| Tipe | Yang dicopy (64-bit) | Efek mutasi di callee |
|---|---|---|
| `int`, `bool`, `float64` | nilainya | tidak terlihat caller |
| `[4]int` (array) | **seluruh array** (32 byte) | tidak terlihat caller |
| `struct{...}` | **seluruh field** | tidak terlihat caller |
| `*T` | 8 byte alamat | mutasi `*p` terlihat |
| `string` | header 16 byte (ptr, len) | string immutable, tidak relevan |
| `[]T` | header 24 byte (ptr, len, cap) | ubah elemen terlihat; `append`/reslice **tidak** |
| `map[K]V` | 8 byte pointer ke `runtime` map | set/delete terlihat; assign map baru tidak |
| `chan T` | 8 byte pointer ke `hchan` | send/recv/close terlihat |
| `func` | 8 byte pointer ke closure | n/a |
| `interface` | 16 byte (type/itab, data pointer) | tergantung isi dinamisnya |

Slice, map, dan chan sering disebut "tipe referensi". Istilah itu menyesatkan. Mereka tetap di-pass by value, hanya saja **nilainya berisi pointer**. Bedanya penting saat kamu reassign:

```go
package main

import "fmt"

func grow(s []int)              { s = append(s, 4); s[0] = 100 }
func reset(m map[string]int)    { m = map[string]int{"baru": 1} }
func setKey(m map[string]int)   { m["x"] = 42 }

func main() {
	s := make([]int, 3, 10)
	grow(s)
	fmt.Println(s, len(s)) // [100 0 0] 3   ← s[0] berubah, len tidak
	fmt.Println(s[:4])     // [100 0 0 4]   ← elemen ke-4 ADA di backing array!

	m := map[string]int{}
	reset(m)
	setKey(m)
	fmt.Println(m) // map[x:42]  ← reset tidak terlihat, setKey terlihat
}
```

Diagram `grow(s)`:

```
caller:  s  ┌──────┬─────┬─────┐
            │ ptr ─┼─┐   │     │  len=3 cap=10
            └──────┴─┼───┴─────┘
                     ▼
         backing  [100][0][0][4][ ][ ][ ][ ][ ][ ]
                     ▲
callee:  s' ┌──────┬─┼───┬─────┐
  (copy)    │ ptr ─┼─┘   │     │  len=4 cap=10  ← len baru hanya di salinan
            └──────┴─────┴─────┘
```

Inilah alasan `append` **mengembalikan** slice dan kenapa idiomnya `s = append(s, x)`.

### Copy struct itu murah... sampai tidak murah

Copy struct 3 field kecil hampir gratis: muat di register, tanpa alokasi. Tapi array besar atau struct berisi array besar dicopy **utuh**:

```go
type Frame struct {
	Pixels [1920 * 1080]uint32 // ~8 MB
}

func brightness(f Frame) float64 { /* ... */ } // setiap panggilan menyalin 8 MB!
```

Inilah salah satu alasan sah untuk memakai pointer.

---

## 2. Pointer di Go: Lebih Aman dari C

- `&x` mengambil alamat, `*p` men-dereference.
- **Tidak ada aritmetika pointer** (`p++` tidak ada), kecuali lewat `unsafe`.
- Zero value pointer adalah `nil`. Dereference `nil` → **panic** `invalid memory address or nil pointer dereference`, bukan undefined behavior.
- GC melacak setiap pointer, jadi memori tidak dibebaskan selama masih ada yang menunjuk.
- Mengembalikan alamat variabel lokal itu **legal dan aman**. Di C itu bug klasik (dangling pointer). Di Go, compiler otomatis memindahkan variabel itu ke heap (lihat bagian escape analysis).

### `new(T)` vs `&T{}`

```go
p1 := new(User)    // *User, menunjuk ke User zero value
p2 := &User{}      // identik secara semantik
p3 := &User{ID: 1} // bisa langsung isi field

// Go 1.26: new menerima ekspresi
p4 := new(42)          // *int berisi 42
p5 := new(time.Second) // *time.Duration
```

Tidak ada perbedaan performa. Keduanya tunduk pada escape analysis yang sama: `new` **tidak** berarti "alokasi di heap". `&T{}` lebih umum dipakai untuk struct, sedangkan `new(expr)` (Go 1.26) praktis untuk field `*int`/`*string` opsional, misalnya di struct JSON/protobuf. Dulu kamu butuh helper `func ptr[T any](v T) *T { return &v }`.

---

## 3. Addressability: Siapa yang Boleh Di-`&`

Tidak semua nilai punya alamat yang stabil. Spesifikasi Go mendefinisikan operand **addressable**:

| Addressable ✅ | Tidak addressable ❌ |
|---|---|
| variabel (`x`) | elemen map (`m[k]`) |
| elemen slice (`s[i]`) | hasil pemanggilan fungsi (`f()`) |
| field dari struct yang addressable (`x.f`) | konstanta, literal (`42`) |
| dereference pointer (`*p`, `p.f`) | byte di string (`str[i]`) |
| elemen array yang addressable (`a[i]`) | nilai di dalam interface |
| *pengecualian:* composite literal `&T{}` | elemen array dari hasil fungsi |

Kenapa elemen map tidak addressable? Karena map **memindahkan** elemen saat tumbuh (rehash/split di implementasi Swiss table Go 1.24+). Pointer ke elemen map akan menjadi basi. Jadi Go melarangnya sejak di compiler:

```go
type C struct{ n int }
func (c *C) Inc() { c.n++ }

m := map[string]C{"a": {}}
m["a"].n = 1 // compile error: cannot assign to struct field m["a"].n in map
m["a"].Inc() // compile error: cannot call pointer method Inc on C
```

Solusinya: `map[string]*C`, atau baca-ubah-tulis:

```go
c := m["a"]
c.n++
m["a"] = c
```

Elemen **slice** addressable karena backing array tidak pernah bergerak. `append` yang butuh ruang lebih akan membuat array **baru** dan menyalin isinya, tapi array lama tetap utuh di memori (lihat bagian 7).

---

## 4. Value Receiver vs Pointer Receiver

Method hanyalah fungsi dengan parameter pertama yang istimewa:

```go
func (c Counter) Value() int  // ≈ func Counter_Value(c Counter) int
func (c *Counter) Inc()       // ≈ func Counter_Inc(c *Counter)
```

Karena receiver adalah parameter, aturan pass-by-value berlaku penuh. **Value receiver bekerja pada salinan.**

```go
type Counter struct{ n int }

func (c Counter) IncWrong() { c.n++ } // menambah salinan, lalu dibuang
func (c *Counter) Inc()     { c.n++ }

var c Counter
c.IncWrong() // c.n tetap 0
c.Inc()      // compiler menulis ulang jadi (&c).Inc() → c.n = 1
```

### Gula sintaksis otomatis

- Memanggil method pointer pada **value yang addressable**: `c.Inc()` → `(&c).Inc()`
- Memanggil method value pada pointer: `p.Value()` → `(*p).Value()` (copy dari `*p`)

Gula ini **hanya** berlaku untuk pemanggilan langsung pada operand yang addressable, bukan untuk interface. Dari sinilah aturan method set muncul.

### Method set

| Tipe | Method set |
|---|---|
| `T` | hanya method dengan receiver `T` |
| `*T` | method receiver `T` **dan** `*T` |

```go
type Incrementer interface{ Inc() }

var _ Incrementer = &Counter{} // OK
var _ Incrementer = Counter{}  // ERROR:
// Counter does not implement Incrementer (method Inc has pointer receiver)
```

**Kenapa `T` tidak boleh memenuhi interface yang butuh method `*T`?** Saat kamu menyimpan `Counter{}` ke interface, interface menyimpan **salinan** di lokasi internal yang tidak addressable dari luar. Kalau Go mengizinkannya, `Inc()` akan dipanggil pada alamat salinan tersembunyi itu, lalu mutasinya diam-diam hilang (tepat bug soal 1). Go memilih menolak di compile time daripada membiarkan bug senyap.

Sebaliknya, `*T` boleh memanggil method `T` karena dereference selalu mungkin: kita punya alamatnya, tinggal salin nilainya.

### Aturan memilih receiver

Gunakan **pointer receiver** jika:
1. Method memutasi receiver.
2. Struct mengandung field yang tidak boleh dicopy (`sync.Mutex`, `sync.WaitGroup`, `atomic.Int64`, `strings.Builder`, dan sejenisnya).
3. Struct besar, sehingga copy di setiap pemanggilan mahal.
4. Identitas penting (dua `*Conn` berbeda adalah dua koneksi berbeda).

Gunakan **value receiver** jika:
1. Tipe kecil dan immutable secara semantik, misalnya `time.Time`, `netip.Addr`, `Point{X, Y}`.
2. Tipe adalah map/func/chan, atau slice yang tidak di-reslice. Ini sudah "pointer-ish".
3. Kamu ingin jaminan bahwa method **tidak bisa** memutasi caller. Ini membuat method aman dipanggil konkuren tanpa lock.

**Konsistensi:** kalau satu method butuh pointer receiver, jadikan semuanya pointer receiver. Campuran membingungkan pembaca dan membuat method set `T` "setengah jadi". Pengecualian yang dapat diterima: method seperti `String()` pada tipe value kecil.

---

## 5. Jangan Copy Lock: `copylocks`

`sync.Mutex` adalah struct berisi state (`state int32`, `sema uint32`). Menyalin mutex yang sedang terkunci menghasilkan **dua mutex independen**, dan salinannya bisa lahir dalam keadaan terkunci. Hasilnya deadlock atau proteksi yang bolong.

```go
type Store struct {
	mu sync.Mutex
	m  map[string]int
}

func (s Store) Get(k string) int { // value receiver → s.mu adalah SALINAN
	s.mu.Lock()                    // mengunci salinan, tidak melindungi apa pun
	defer s.mu.Unlock()
	return s.m[k]                  // data race dengan writer!
}
```

`go vet` menangkapnya:

```
$ go vet ./...
./store.go:10:9: Get passes lock by value: store.Store contains sync.Mutex
```

Varian lain yang juga ditangkap vet: `range var v copies lock`, `assignment copies lock value`, dan `call of f copies lock value`.

Beberapa tipe stdlib melindungi diri di **runtime**. `strings.Builder` akan panic `strings: illegal use of non-zero Builder copied by value`. Untuk tipe buatan sendiri, kamu bisa menanam penanda agar vet mengeceknya:

```go
type noCopy struct{}
func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

type Pool struct {
	noCopy noCopy // vet copylocks akan mengecek tipe ini
	// ...
}
```

**Aturan praktis:** struct yang berisi mutex harus selalu dipakai lewat pointer (`*Store`). Jangan pernah mengembalikan atau menerimanya sebagai value.

---

## 6. `range` Menyalin, dan Loop Variable Sejak Go 1.22

```go
type Item struct{ Name string; Price int }

items := []Item{{"a", 10}, {"b", 20}}
for _, it := range items {
	it.Price *= 2 // mengubah SALINAN
}
fmt.Println(items) // [{a 10} {b 20}] — tidak berubah
```

`it` adalah variabel tersendiri yang diisi salinan `items[i]` di setiap iterasi. Untuk mutasi, gunakan index:

```go
for i := range items {
	items[i].Price *= 2
}
```

Bonus performa: kalau `Item` berukuran 500 byte, `for _, it := range` menyalin 500 byte per iterasi. `for i := range` tidak menyalin apa pun.

### Go 1.22: variabel loop per-iterasi

Sebelum Go 1.22, `it` adalah **satu** variabel yang dipakai ulang. Akibatnya:

```go
var ptrs []*Item
for _, it := range items {
	ptrs = append(ptrs, &it)
}
// Go ≤1.21: semua pointer menunjuk variabel yang SAMA → semua = item terakhir
// Go ≥1.22: tiap iterasi punya variabel baru → pointer berbeda-beda
```

Bug ini juga menghantui goroutine (`go func() { use(it) }()`) dan `t.Run` paralel. Sejak 1.22 (untuk modul dengan `go 1.22`+ di `go.mod`), masalah ini hilang. Tapi perhatikan:

1. `&it` tetap pointer ke **salinan**, bukan ke `items[i]`. Mutasi lewat pointer itu tidak menyentuh slice.
2. Karena `&it` dibawa keluar loop, setiap `it` **escape ke heap**, jadi ada satu alokasi per iterasi. `&items[i]` tidak mengalokasi apa pun.

Kalau kamu butuh pointer ke elemen, ambil `&items[i]`.

---

## 7. Pointer ke Elemen Slice Setelah `append`

```go
s := make([]Item, 1, 1)          // cap 1, penuh
p := &s[0]                       // pointer ke elemen di backing array A
s = append(s, Item{"b", 2})      // butuh ruang → alokasi array B, salin isi A ke B
p.Price = 999                    // menulis ke array A (lama)!
fmt.Println(s[0].Price)          // 0 — bukan 999
```

```
sebelum append:          sesudah append:
s ──► A: [ {a 0} ]       s ──► B: [ {a 0} ][ {b 2} ]   (salinan baru)
p ──┘                    p ──► A: [ {a 999} ]           (masih hidup karena p)
```

Ini **bukan** memory corruption seperti di C. GC menjaga array A tetap hidup selama `p` ada. Tapi secara logika, `p` sudah basi: ia menunjuk data yang tidak lagi dipakai siapa pun. Bug ini sering muncul di kode yang:

- menyimpan `&slice[i]` di map/index untuk lookup cepat, lalu slice-nya tumbuh,
- membuat `[]Node` lalu menyimpan `*Node` sebagai parent/child, lalu menambah node baru.

Solusinya: simpan **index** alih-alih pointer, gunakan `[]*Item` (setiap item punya alamat stabil di heap), atau alokasikan kapasitas final di awal (`make([]Item, 0, n)`) dan jangan melebihinya.

---

## 8. Stack vs Heap

| | Stack | Heap |
|---|---|---|
| Milik | satu goroutine | semua goroutine |
| Alokasi | geser stack pointer (≈ gratis) | `runtime.mallocgc` (puluhan ns, plus lock-free per-P cache) |
| Dealokasi | otomatis saat fungsi return | oleh **garbage collector** |
| Biaya GC | tidak ada (stack di-scan sebagai root, tapi tidak "dibersihkan") | objek hidup harus di-mark; alokasi memicu siklus GC |
| Lokalitas cache | sangat baik | tersebar |

**Spesifikasi Go tidak pernah menyebut stack atau heap.** Ia hanya menjamin variabel hidup selama masih bisa dijangkau. Tempat variabel tinggal adalah **detail implementasi** yang diputuskan compiler. Karena itu kamu tidak bisa (dan tidak perlu) menulis `malloc` atau `stackalloc` sendiri.

### Stack goroutine yang tumbuh (contiguous stack)

Thread OS biasanya punya stack tetap sekitar 1–8 MB. Goroutine mulai dengan stack **kecil**: 2 KB minimum. Sejak Go 1.19, ukuran awalnya adaptif berdasarkan rata-rata pemakaian historis. Itulah kenapa satu proses bisa menjalankan jutaan goroutine.

Cara stack tumbuh:

```
1. Prolog setiap fungsi (yang bukan "nosplit") mengecek:
       if SP - framesize < stackguard { call runtime.morestack }
2. morestack mengalokasikan stack baru 2× lebih besar
3. SELURUH isi stack lama DISALIN ke stack baru
4. Semua pointer yang menunjuk ke dalam stack disesuaikan (adjust)
5. Stack lama dibebaskan; eksekusi lanjut
   (GC juga bisa MENGECILKAN stack yang pemakaiannya < 1/4)
```

Batasnya 1 GB di 64-bit. Rekursi tanpa ujung berakhir dengan `fatal error: stack overflow`, yang tidak bisa di-`recover`.

Konsekuensi penting dari langkah 3–4: **objek di stack bisa pindah alamat.** Runtime hanya bisa memperbaiki pointer yang berada di stack goroutine yang sama. Karena itu ada invarian keras yang dijaga escape analysis:

> **Tidak boleh ada pointer dari heap (atau stack goroutine lain) yang menunjuk ke stack.**

Itulah alasan sesuatu yang "dibagikan" harus pindah ke heap.

---

## 9. Escape Analysis

Escape analysis adalah analisis **compile-time** yang menentukan untuk setiap variabel: apakah ia bisa hidup di stack frame fungsi yang membuatnya, atau harus "escape" ke heap.

Prinsipnya: **variabel escape jika compiler tidak bisa membuktikan bahwa tidak ada referensi kepadanya yang hidup lebih lama dari frame-nya**, atau jika ukurannya tidak bisa/terlalu besar untuk stack.

### Melihat keputusan compiler

```bash
go build -gcflags=-m ./...        # ringkas
go build -gcflags='-m=2' ./...    # dengan alasan (rantai aliran data)
go build -gcflags='-m -l' ./...   # -l: matikan inlining agar analisis per-fungsi lebih jelas
```

Contoh program (fungsi diberi `//go:noinline` agar hasilnya tidak tertutup inlining):

```go
package main

import "fmt"

type User struct {
	ID   int
	Name string
}

//go:noinline
func newUser(id int) *User {
	u := User{ID: id} // baris 12
	return &u
}

//go:noinline
func newUserValue(id int) User {
	return User{ID: id}
}

//go:noinline
func sum(xs []int) int { // baris 22
	t := 0
	for _, x := range xs {
		t += x
	}
	return t
}

//go:noinline
func buf(n int) []byte {
	return make([]byte, n) // baris 32
}

//go:noinline
func counter() func() int {
	c := 0                              // baris 37
	return func() int { c++; return c } // baris 38
}

var sink any

//go:noinline
func store(x int) {
	sink = x // baris 45
}

func main() {
	u := newUser(1)
	v := newUserValue(2)
	xs := []int{1, 2, 3}              // baris 51
	fmt.Println(u.ID, v.ID, sum(xs))  // baris 52
	_ = buf(64)
	small := make([]byte, 64)         // baris 54
	_ = small
	_ = counter()
	store(1000)
}
```

Output asli (Go 1.26, baris inlining dibuang):

```
./main.go:12:2: moved to heap: u
./main.go:22:10: xs does not escape
./main.go:32:13: make([]byte, n) escapes to heap
./main.go:37:2: moved to heap: c
./main.go:38:9: func literal escapes to heap
./main.go:45:9: x escapes to heap
./main.go:51:13: []int{...} does not escape
./main.go:52:13: ... argument does not escape
./main.go:52:15: u.ID escapes to heap
./main.go:52:21: v.ID escapes to heap
./main.go:52:29: sum(xs) escapes to heap
./main.go:54:13: make([]byte, 64) does not escape
```

Cara membaca:
- **`moved to heap: u`**: variabel `u` dideklarasikan di stack, tapi alamatnya dikembalikan, jadi harus dipindah.
- **`xs does not escape`**: parameter `xs` tidak disimpan ke mana pun, jadi caller boleh menaruh backing array di stack (lihat baris 51).
- **`make([]byte, n) escapes to heap`**: slice dikembalikan ke caller.
- **`moved to heap: c` + `func literal escapes`**: closure yang dikembalikan membawa `c`, jadi keduanya hidup di heap.
- **`x escapes to heap`** (baris 45): `int` dikonversi ke `any` lalu disimpan ke global.
- **`u.ID escapes to heap`** (baris 52): argumen `fmt.Println` adalah `...any`, sehingga setiap argumen dikonversi ke interface. Runtime punya optimasi: nilai kecil 0–255 dan konstanta tidak dialokasi. Itulah kenapa logging di hot path dengan `fmt` bisa menghasilkan banyak alokasi.
- **`newUserValue` tidak muncul sama sekali**: mengembalikan value berarti tidak ada yang escape.

### Pola yang membuat nilai escape

1. **Mengembalikan pointer ke variabel lokal.** `return &u`, `return &T{...}`
2. **Menyimpan pointer ke tempat yang hidup lebih lama.** Global, field struct yang sudah di heap, map, slice yang escape, channel (`ch <- &x`).
3. **Konversi ke interface yang disimpan/dioper ke fungsi yang tidak bisa dianalisis.** Termasuk `fmt.*`, `any`, `error`.
4. **Closure yang meng-capture variabel lalu closure-nya escape.** Dikembalikan, dijadikan goroutine `go func(){...}()`, atau disimpan.
5. **Ukuran tidak diketahui di compile time *dan* nilai keluar dari fungsi.** `make([]T, n)` yang dikembalikan.
6. **Terlalu besar.** Di implementasi saat ini, variabel eksplisit di atas **128 KB** dan `new`/`&T{}`/`make` konstan di atas **64 KB** selalu ke heap.
7. **Pemanggilan lewat interface (dynamic dispatch).** Compiler tidak tahu implementasi mana yang akan dipanggil, jadi argumen pointer dianggap escape. PGO (`default.pgo`) bisa melakukan *devirtualization* untuk call site yang panas.

Contoh nyata pola 5 dan 6 yang sudah diperbaiki di Go modern:

```go
func D() byte { a := make([]byte, (64<<10)+1); return a[1] } // escapes to heap (terlalu besar)
func E(n int) byte { a := make([]byte, n); return a[0] }     // does not escape!
```

Sejak Go 1.25, `make` dengan ukuran variabel yang tidak keluar dari fungsi boleh memakai buffer kecil di stack (sekitar 32 byte) dan baru jatuh ke heap saat runtime kalau `n` lebih besar. **Selalu verifikasi dengan `-gcflags=-m` di versi Go yang kamu pakai.** Escape analysis terus membaik dari rilis ke rilis.

### Inlining mengubah segalanya

Tanpa `//go:noinline`, fungsi kecil seperti `newUser` akan di-*inline* ke caller. Setelah di-inline, `&u` hanya dipakai lokal di `main`, sehingga **tidak escape**. Konsekuensinya:

- Fungsi konstruktor kecil `func NewX() *X { return &X{} }` sering **tidak** menyebabkan alokasi heap, selama pointer hasilnya tidak escape dari caller.
- Hasil `-m` untuk sebuah fungsi bisa berbeda di setiap call site.
- Jangan menyimpulkan "pointer = heap". Ukur dulu.

Trik desain API yang memanfaatkan ini: buat konstruktor sekecil mungkin (cukup untuk di-inline) dan pindahkan logika berat ke fungsi/method terpisah. Dengan begitu, objek yang dikembalikan berpeluang tetap di stack caller.

### Pola "caller yang punya memori"

Bandingkan dua API ini:

```go
func Encode(v Value) []byte                 // harus alokasi buffer baru, escape
func AppendEncode(dst []byte, v Value) []byte // tulis ke buffer milik caller
```

Versi kedua memungkinkan caller memakai ulang buffer (`buf = AppendEncode(buf[:0], v)`), sehingga **0 alokasi** dalam loop. Pola ini ada di seluruh stdlib: `strconv.AppendInt`, `time.Time.AppendFormat`, `fmt.Appendf`, `encoding/binary.Append*`, `hex.AppendEncode`. Kamu akan mempraktikkannya di soal 6. Pola serupa: `io.Reader.Read(p []byte)` menerima buffer dari caller, bukan mengembalikan `[]byte` baru.

---

## 10. Berapa Ongkos Heap Sebenarnya?

Alokasi heap punya tiga ongkos:

1. **Alokasi itu sendiri.** `mallocgc` cepat (per-P `mcache`, size class) tapi jauh lebih mahal daripada menggeser stack pointer.
2. **Tekanan GC.** Setiap byte yang dialokasi mendekatkan siklus GC berikutnya. Dengan `GOGC=100`, GC berjalan saat heap tumbuh 100% dari live heap setelah GC terakhir. Lebih banyak alokasi berarti lebih sering GC dan lebih banyak CPU untuk mark assist.
3. **Kerja mark yang proporsional dengan pointer.** GC harus menelusuri setiap pointer dari objek hidup. Objek **tanpa pointer** dialokasikan di span `noscan` dan tidak perlu di-scan isinya.

Implikasi desain:

```go
// A: 1 alokasi besar, noscan (Point tidak berisi pointer), lokalitas cache sempurna
points := make([]Point, 1_000_000)

// B: 1 + 1.000.000 alokasi, setiap elemen pointer yang harus di-scan GC,
//    data tersebar → cache miss saat iterasi
points := make([]*Point, 1_000_000)
for i := range points { points[i] = &Point{} }
```

`[]T` biasanya lebih cepat daripada `[]*T` untuk `T` yang kecil–menengah, meskipun "mengcopy". Pakai `[]*T` jika butuh identitas/alamat stabil (bagian 7), `T` sangat besar, atau elemen di-share di banyak struktur.

Hal yang sama untuk string: `map[string]X` dengan jutaan key berarti jutaan pointer string yang harus di-scan. Karena itu cache besar kadang memakai key integer atau `[N]byte`.

### Mengukur, bukan menebak

```go
func BenchmarkEncode(b *testing.B) {
	b.ReportAllocs()
	buf := make([]byte, 0, 256)
	for b.Loop() { // Go 1.24+
		buf = AppendUser(buf[:0], 1, "x", true)
	}
}
// BenchmarkEncode-10   48000000   24.1 ns/op   0 B/op   0 allocs/op   (angka ilustrasi)
```

```go
// di test biasa — mengunci properti "0 alokasi" agar tidak regresi:
allocs := testing.AllocsPerRun(100, func() { f() })
if allocs != 0 { t.Fatalf("alokasi: %v", allocs) }
```

Untuk aplikasi utuh: `go tool pprof -sample_index=alloc_space http://.../debug/pprof/heap` menunjukkan siapa yang paling banyak mengalokasi. Itu dibahas lengkap di modul Performa.

**Disclaimer penting:** jangan mengoptimasi escape secara membabi buta. Di handler HTTP biasa yang menunggu 20 ms untuk database, tiga alokasi tambahan tidak berarti apa-apa. Optimasi alokasi relevan di **hot path**: parser, encoder, middleware yang dipanggil di setiap request, dan loop di jalur data.

---

## 11. Nil Pointer: Musuh dan Teman

### Musuh: dereference

```go
var u *User
fmt.Println(u.Name) // panic: runtime error: invalid memory address or nil pointer dereference
```

Panic di goroutine tanpa `recover` mematikan **seluruh proses**. `net/http` me-recover panic per request di goroutine handler, tapi tidak di goroutine yang kamu spawn sendiri dari handler.

### Teman: method dengan nil receiver itu legal

Memanggil method pada pointer nil **tidak** panic. Yang panic hanyalah ketika method itu men-dereference receiver.

```go
type Tree struct {
	Left, Right *Tree
	Val         int
}

func (t *Tree) Sum() int {
	if t == nil { // nil = tree kosong yang valid
		return 0
	}
	return t.Val + t.Left.Sum() + t.Right.Sum()
}

var t *Tree
fmt.Println(t.Sum()) // 0, tanpa panic
```

Ini membuat struktur rekursif sangat bersih: tidak perlu `if t.Left != nil` di mana-mana. Kode protobuf yang di-generate juga memakai pola ini: `msg.GetUser().GetName()` aman meskipun `msg` atau `User` nil.

### Jebakan: nil pointer di dalam interface

```go
func find() *MyErr { return nil }

var err error = find()
fmt.Println(err == nil) // false!
```

Interface berisi `(type=*MyErr, data=nil)`, dan itu **bukan** interface nil. Aturannya: fungsi yang mengembalikan `error` harus `return nil` secara eksplisit, bukan mengembalikan variabel pointer bertipe konkret yang kebetulan nil. Topik ini dibahas mendalam di modul Interface.

---

## 12. Kapan Pointer, Kapan Value: Tabel Keputusan

| Situasi | Pilih | Alasan |
|---|---|---|
| Method/fungsi perlu memutasi argumen | `*T` | value = salinan |
| Struct berisi `sync.Mutex`/atomic/`noCopy` | `*T` | dilarang dicopy |
| Struct sangat besar (ratusan byte+), dipanggil sering | `*T` | hemat copy |
| Butuh identitas (koneksi, session, node graf) | `*T` | dua objek sama isi ≠ objek yang sama |
| "Tidak ada nilai" harus dibedakan dari zero value | `*T` (atau `(T, bool)`) | nil sebagai sentinel; tapi pertimbangkan `ok bool` |
| Field opsional di JSON (`null` vs `0`) | `*int`, `*string` | `omitempty` + nil; atau `omitzero` (Go 1.24) |
| Tipe kecil, immutable (koordinat, uang, waktu, ID) | `T` | murah, aman konkuren, tidak ada aliasing |
| Tipe yang sudah berisi pointer: map, chan, func | `T` | `*map` hampir tidak pernah perlu |
| Slice yang hanya dibaca atau elemennya diubah | `[]T` | header sudah membawa pointer |
| Slice yang perlu di-append oleh callee | kembalikan slice baru | idiom `s = f(s)`, lebih jelas dari `*[]T` |
| Return dari konstruktor | biasanya `*T` | konsisten dengan pointer receiver |
| Koleksi jutaan objek kecil | `[]T` | lebih sedikit alokasi, GC noscan, cache-friendly |
| Ragu-ragu | value, lalu ukur | korektness dulu, lalu profil |

**Mitos yang perlu dibuang:** "pakai pointer biar cepat, karena tidak dicopy". Untuk struct kecil, pointer sering **lebih lambat**: indirection, kemungkinan escape ke heap, dan kerja GC. Mengcopy 3–4 word itu murah.

---

## 13. Jebakan di Production (Kumpulan Kasus Nyata)

1. **Value receiver pada tipe bermutex.** Lock tidak melindungi apa pun, lalu muncul data race yang hanya terlihat di bawah beban. *Deteksi:* `go vet`, `-race`.
2. **`for _, v := range` lalu `v.Field = x`.** Update tidak tersimpan, dan test unit sering tidak menangkapnya karena hanya mengecek return error.
3. **Menyimpan `&slice[i]` lalu slice di-append.** Update "hilang" secara intermiten, tergantung apakah append memicu realokasi atau tidak. Bug yang non-deterministik.
4. **Getter mengembalikan slice/map internal.** Caller memutasi, lalu state service rusak. Atau lebih buruk: caller membaca map sambil service menulis, menghasilkan `fatal error: concurrent map read and map write`, yang tidak bisa di-recover.
5. **Konstruktor menyimpan slice input tanpa copy.** Caller memakai ulang buffer-nya, misalnya buffer dari `bufio.Scanner.Bytes()` yang **ditimpa di setiap Scan**, lalu data tersimpan berubah diam-diam.
6. **Menyimpan pointer ke variabel loop di goroutine (Go < 1.22, atau modul dengan `go` directive lama di `go.mod`).** Semua goroutine memproses item terakhir.
7. **Map of struct lalu mencoba mutasi field.** Compile error, lalu "diperbaiki" dengan `map[K]*V` tanpa memikirkan konkurensi, sehingga sekarang data race di level field.
8. **Logging `fmt.Sprintf` di hot path.** Setiap argumen di-box ke interface, sehingga ribuan alokasi/detik dan GC lebih sering. Gunakan `slog` dengan `slog.Int(...)`/`LogAttrs`, atau cek level sebelum format.
9. **Struct raksasa dioper by value ke setiap fungsi.** Misalnya config 2 KB atau request context buatan sendiri. Tidak salah secara logika, tapi menghabiskan CPU untuk `memmove`.
10. **Nil pointer di interface `error`.** `if err != nil` selalu true, jadi request sukses dilaporkan gagal.

---

## 14. Best Practice

- Default ke **value semantics** untuk tipe data kecil. Pindah ke pointer karena alasan yang jelas (mutasi, identitas, nocopy, ukuran).
- **Konsisten** dalam receiver per tipe.
- Tipe yang mengandung lock, atau yang dipakai lewat pointer, sebaiknya dibuat lewat konstruktor yang mengembalikan `*T`. Dokumentasikan "must not be copied after first use".
- **Defensive copy** di boundary: saat menerima slice/map dari luar dan menyimpannya, dan saat mengembalikan state internal yang mutable. Gunakan `slices.Clone` dan `maps.Clone`.
- Gunakan **index** atau `[]*T` alih-alih menyimpan `&s[i]` jangka panjang.
- Untuk hot path, desain API ala `AppendX(dst []byte, ...)` dan terima buffer dari caller.
- Jalankan `go vet` dan `go test -race` di CI. Gunakan `-gcflags=-m` dan benchmark `-benchmem` untuk keputusan performa, **bukan intuisi**.
- Kunci properti performa penting dengan `testing.AllocsPerRun` di test supaya tidak regresi diam-diam.
- Jangan pakai `*[]T` atau `*map[K]V` kecuali benar-benar perlu mengganti header milik caller. Mengembalikan nilai baru hampir selalu lebih jelas.

---

## Ringkasan

- Go **selalu pass-by-value**. Slice/map/chan/interface/string membawa pointer di dalam nilainya, sehingga yang dicopy adalah header atau pointer, bukan datanya.
- **Value receiver = salinan.** Method set `T` hanya berisi method `T`. Method set `*T` berisi keduanya. Itu sebabnya `T` tidak memenuhi interface yang butuh method `*T`: interface menyimpan salinan yang tidak addressable.
- Elemen **map tidak addressable** (karena elemen bisa pindah saat map tumbuh). Elemen **slice addressable**.
- Jangan copy struct yang berisi **lock**. `go vet` copylocks menangkapnya.
- `range` memberi **salinan**. Sejak Go 1.22 variabel loop dibuat baru per iterasi, tapi tetap salinan. Gunakan `items[i]` untuk mutasi dan `&items[i]` untuk pointer.
- Pointer ke elemen slice menjadi **basi** setelah `append` yang realokasi.
- Stack goroutine mulai kecil (≥2 KB) dan tumbuh dengan **menyalin seluruh stack**. Itu sebabnya tidak boleh ada pointer dari heap ke stack.
- **Escape analysis** (compile time) memindah variabel ke heap jika referensinya bisa hidup lebih lama dari frame, jika dikonversi ke interface yang disimpan, ditangkap closure yang escape, atau ukurannya tak diketahui/terlalu besar. Lihat dengan `go build -gcflags=-m`.
- **Inlining** bisa membuat `return &T{}` tidak escape. Jangan berasumsi, ukur.
- Ongkos heap = alokasi + tekanan GC + kerja scan pointer. `[]T` tanpa pointer bersifat noscan dan cache-friendly.
- Method dengan **nil receiver** itu legal dan berguna. Pointer nil di dalam interface **bukan** interface nil.
- Pilih pointer untuk: mutasi, nocopy, ukuran besar, identitas. Pilih value untuk: tipe kecil/immutable, keamanan konkurensi, dan kesederhanaan.

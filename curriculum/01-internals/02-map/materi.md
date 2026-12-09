# Map: Hash Table, Iterasi & Concurrency

Kamu sudah memakai `map` setiap hari: cache sederhana, lookup by ID, menghitung frekuensi, deduplikasi. Tapi banyak bug production berasal dari asumsi yang salah tentang map: urutan iterasi yang "kebetulan" stabil di lokal, `fatal error: concurrent map writes` yang membunuh seluruh proses, memori yang tidak pernah turun setelah jutaan `delete`, atau nilai struct di map yang "tidak bisa diubah".

Topik ini dibagi dua. **🌱 Dasar** membangun pondasi: cara memakai map dengan benar dan istilah-istilah yang perlu dikenal. **🔬 Pendalaman** membongkar map dari dalam: bagaimana runtime menyimpannya, kenapa Go sengaja membuat beberapa perilakunya "menyebalkan", dan bagaimana memakainya dengan benar di sistem yang konkuren.

---

## 🌱 Dasar

Bagian ini membangun pondasinya dulu dengan bahasa sederhana. Kalau kamu sudah nyaman dengan semua isinya, langsung saja ke **🔬 Pendalaman**.

### Map itu seperti buku telepon

Bayangkan buku telepon: kamu mencari **nama** (key) dan mendapatkan **nomor** (value). Kamu tidak membaca halaman satu per satu dari depan; kamu langsung lompat ke tempat yang tepat. Itulah gunanya map: **mencari value berdasarkan key dengan cepat**, berapa pun banyaknya data.

Bandingkan dengan slice. Untuk mencari user bernama "citra" di `[]User`, kamu harus memeriksa elemen satu per satu (semakin banyak data, semakin lama). Dengan `map[string]User`, kamu langsung menulis `users["citra"]`.

| | Slice `[]V` | Map `map[K]V` |
|---|---|---|
| Diakses dengan | index angka `0, 1, 2…` | key bertipe apa saja yang bisa dibandingkan (`string`, `int`, struct…) |
| Urutan | terjaga | **tidak ada urutan** |
| Mencari elemen tertentu | periksa satu per satu | langsung |
| Cocok untuk | daftar berurutan | lookup by ID, hitung frekuensi, cek "sudah pernah ada?" |

### Operasi dasar

```go
umur := map[string]int{"andi": 25, "budi": 30} // buat dengan isi awal
umur["citra"] = 28                              // tambah / ubah
fmt.Println(umur["andi"], len(umur))            // baca, jumlah entry
delete(umur, "budi")                            // hapus
fmt.Println(len(umur))
```

Output:

```
25 3
2
```

`delete` untuk key yang tidak ada **tidak error**, ia tidak melakukan apa-apa.

### Key yang tidak ada → zero value, dan "comma ok"

Membaca key yang tidak ada **tidak panic**. Map mengembalikan *zero value* tipe value-nya (`0` untuk int, `""` untuk string, `nil` untuk pointer, struct kosong untuk struct).

Masalahnya: bagaimana membedakan "key tidak ada" dengan "key ada dan nilainya memang 0"? Pakai bentuk dua nilai, yang biasa disebut **comma ok**:

```go
fmt.Println(umur["zaki"]) // 0 — tidak ada, tapi tidak kelihatan bedanya

v, ok := umur["zaki"]
fmt.Println(v, ok)        // ok = false → key tidak ada

v, ok = umur["andi"]
fmt.Println(v, ok)        // ok = true → key ada
```

Output:

```
0
0 false
25 true
```

Contoh nyata di aplikasi web: map harga barang, di mana barang promo harganya `0`. Tanpa `ok`, barang gratis dan barang yang tidak terdaftar terlihat sama.

### Zero value itu berguna: pola penghitung

Karena key yang belum ada dibaca sebagai `0`, kamu bisa langsung `++` tanpa cek dulu:

```go
hitung := map[string]int{}
for _, w := range []string{"go", "rust", "go", "go"} {
    hitung[w]++ // sama dengan: hitung[w] = hitung[w] + 1
}
fmt.Println(hitung)
```

Output:

```
map[go:3 rust:1]
```

(`fmt.Println` selalu mencetak map dengan key terurut supaya mudah dibaca. Itu fitur `fmt`, bukan urutan asli map.)

### Map dioper ke fungsi: isinya bisa diubah

Variabel map sebenarnya menyimpan *penunjuk* ke data map. Saat dioper ke fungsi, fungsi itu menunjuk ke data yang **sama**, jadi perubahan isinya terlihat oleh pemanggil:

```go
func tambahStok(stok map[string]int, barang string) {
    stok[barang]++
}

stok := map[string]int{"apel": 1}
tambahStok(stok, "apel")
tambahStok(stok, "jeruk")
fmt.Println(stok)
```

Output:

```
map[apel:2 jeruk:1]
```

Ini berbeda dengan struct biasa, yang disalin utuh saat dioper ke fungsi.

### Urutan iterasi selalu acak

`for k, v := range m` mengunjungi semua entry, tapi **urutannya tidak dijamin**, dan Go sengaja mengacaknya. Program ini menjalankan loop yang sama 3 kali pada satu map:

```go
m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5}
for i := 0; i < 3; i++ {
    for k := range m {
        fmt.Print(k, " ")
    }
    fmt.Println()
}
```

Salah satu output yang pernah keluar (punyamu hampir pasti berbeda):

```
e a b c d
d e a b c
d e a b c
```

Kalau butuh urutan (misalnya untuk response API atau test), **urutkan key-nya dulu**:

```go
for _, k := range slices.Sorted(maps.Keys(hitung)) {
    fmt.Println(k, hitung[k])
}
```

Output:

```
go 3
rust 1
```

### Map nil: bisa dibaca, tidak bisa ditulis

Map yang dideklarasikan tanpa `make` atau literal bernilai `nil`. Membaca darinya aman (hasilnya zero value), tapi **menulis ke map nil langsung panic**:

```go
var kosong map[string]int
fmt.Println(kosong["x"], len(kosong)) // 0 0 — aman
kosong["x"] = 1                       // panic: assignment to entry in nil map
```

Selalu buat map dengan `make(map[K]V)` atau `map[K]V{}` sebelum mengisinya. Ini paling sering terlupa pada **field struct** bertipe map.

### Value berupa struct: ambil, ubah, simpan kembali

```go
type User struct {
    Name string
    Age  int
}

users := map[int]User{1: {"Andi", 25}}
users[1].Age = 26 // compile error!
```

```
cannot assign to struct field users[1].Age in map
```

`users[1]` memberikan **salinan** struct, bukan struct aslinya, jadi Go menolak mengubah field-nya. Caranya: ambil, ubah, lalu simpan kembali.

```go
u := users[1]
u.Age = 26
users[1] = u
fmt.Println(users[1]) // {Andi 26}
```

(Alternatifnya, simpan pointer: `map[int]*User`. Alasan lengkapnya ada di Pendalaman bagian 6.)

### Map dan goroutine

Map biasa **tidak boleh** ditulis oleh beberapa goroutine sekaligus. Kalau itu terjadi, program bisa mati dengan `fatal error: concurrent map writes`. Untuk sekarang cukup ingat aturannya: kalau beberapa goroutine (misalnya beberapa request HTTP yang berjalan bersamaan) mengakses map yang sama dan salah satunya menulis, lindungi map itu dengan `sync.Mutex`. Detailnya ada di Pendalaman bagian 11.

### Istilah yang perlu dikenal

- **Key / value**: pasangan yang disimpan map. Key dipakai untuk mencari, value adalah datanya.
- **Hash (fungsi hash)**: fungsi yang mengubah key menjadi angka. Key yang sama selalu menghasilkan angka yang sama. Angka ini dipakai untuk menentukan di "laci" mana data disimpan.
- **Hash table**: struktur data di balik map. Data disimpan di banyak "laci", dan hash menentukan laci mana yang dibuka. Karena itu lookup tidak perlu memeriksa semua data.
- **Collision (tabrakan)**: dua key berbeda yang hash-nya mengarah ke laci yang sama. Hash table harus menanganinya, misalnya dengan menyimpan beberapa entry dalam satu laci lalu membandingkan key-nya satu per satu.
- **Bucket / group / slot**: nama "laci" tadi. *Bucket* adalah istilah desain map lama (Go ≤ 1.23). *Group* dan *slot* adalah istilah desain Swiss Table (Go 1.24+).
- **Load factor**: seberapa penuh hash table. Kalau terlalu penuh, map **tumbuh** (pindah ke tempat yang lebih besar) supaya tetap cepat.
- **O(1)**: waktu operasi kira-kira tetap, tidak bergantung pada jumlah data. Lookup map rata-rata O(1); mencari di slice O(n).
- **Zero value**: nilai default tipe saat belum diisi: `0`, `""`, `false`, `nil`, atau struct dengan semua field zero value.
- **Comparable**: tipe yang bisa dibandingkan dengan `==`. Hanya tipe comparable yang boleh jadi key (string, angka, bool, pointer, array, struct yang semua field-nya comparable). Slice, map, dan func **tidak** bisa.
- **Addressable**: sesuatu yang punya alamat memori tetap sehingga bisa diambil `&`-nya dan diubah sebagian. Elemen slice addressable; value di dalam map **tidak**.
- **Race condition / data race**: dua goroutine mengakses data yang sama secara bersamaan dan minimal satu menulis. Hasilnya tidak bisa diprediksi. Deteksi dengan `go test -race`.
- **Mutex**: "kunci" (`sync.Mutex`) yang memastikan hanya satu goroutine yang masuk ke bagian kode tertentu pada satu waktu. `RWMutex` mengizinkan banyak pembaca sekaligus, tapi hanya satu penulis.
- **Set**: kumpulan nilai unik tanpa duplikat. Di Go dibuat dengan `map[T]bool` atau `map[T]struct{}`.

### Cek pemahaman

**1.** `m := map[string]int{}` lalu `fmt.Println(m["tidak-ada"])`. Apa outputnya? Apakah panic?

<details><summary>Jawaban</summary>

Output `0`, tidak panic. Key yang tidak ada menghasilkan zero value tipe value-nya.

</details>

**2.** Bagaimana cara membedakan "harga barang 0" dengan "barang tidak terdaftar"?

<details><summary>Jawaban</summary>

Pakai comma ok: `harga, ok := prices[item]`. Jika `ok == false`, barang tidak terdaftar. Jika `ok == true` dan `harga == 0`, barang terdaftar dengan harga 0.

</details>

**3.** Kode ini panic. Kenapa, dan bagaimana memperbaikinya?

```go
type Cache struct{ data map[string]string }
var c Cache
c.data["a"] = "b"
```

<details><summary>Jawaban</summary>

Field `data` bernilai nil karena tidak pernah dibuat, dan menulis ke map nil menyebabkan panic. Buat dulu dengan `c.data = make(map[string]string)` (misalnya di constructor, atau cek `if c.data == nil` sebelum menulis).

</details>

**4.** Test kamu kadang lulus, kadang gagal, padahal kodenya tidak berubah. Fungsi yang diuji mengembalikan slice yang dibangun dengan `for k := range m`. Apa penyebab yang paling mungkin?

<details><summary>Jawaban</summary>

Urutan iterasi map acak, jadi isi slice-nya kadang berbeda urutan. Urutkan hasilnya (misalnya `slices.Sorted(maps.Keys(m))` atau `slices.Sort`) sebelum dikembalikan atau dibandingkan.

</details>

**5.** Boleh tidak `map[[]string]int`? Bagaimana dengan `map[[2]string]int`?

<details><summary>Jawaban</summary>

`[]string` (slice) tidak comparable, jadi tidak boleh jadi key (compile error). `[2]string` (array) comparable, jadi boleh.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

## 1. Apa sebenarnya sebuah map?

Secara konsep, `map[K]V` adalah **hash table**: struktur yang memetakan key ke value dengan lookup rata-rata **O(1)**.

Secara teknis, variabel bertipe map hanyalah **sebuah pointer** ke struktur runtime. Sejak Go 1.24, struktur itu adalah `internal/runtime/maps.Map`. Sebelumnya, namanya `runtime.hmap`.

```go
var m map[string]int   // m == nil, pointer nil
m = make(map[string]int) // m menunjuk ke struktur runtime yang baru dialokasikan
```

Konsekuensi penting dari "map adalah pointer":

- `unsafe.Sizeof(m)` selalu 8 byte di arsitektur 64-bit, sebesar apa pun isinya.
- Saat map di-pass ke fungsi, yang disalin hanya pointernya. Fungsi itu bisa mengubah isi map milik caller.
- Tapi meng-*assign ulang* variabel map di dalam fungsi **tidak** terlihat oleh caller.

```go
package main

import "fmt"

func addItem(m map[string]int) {
	m["apel"] = 10 // terlihat oleh caller: memodifikasi struktur yang sama
}

func replace(m map[string]int) {
	m = map[string]int{"jeruk": 5} // hanya mengubah salinan lokal pointer
}

func initMap(m map[string]int) {
	if m == nil {
		m = make(map[string]int) // caller tetap memegang nil!
	}
	m["x"] = 1
}

func main() {
	m := map[string]int{}
	addItem(m)
	replace(m)
	fmt.Println(m) // map[apel:10]

	var nilMap map[string]int
	initMap(nilMap)
	fmt.Println(nilMap == nil) // true
}
```

Karena itu orang sering bilang map adalah tipe "reference-like". Lebih tepatnya, Go **selalu** pass-by-value, dan value sebuah map memang berupa pointer.

---

## 2. Internals: dari bucket ke Swiss Table

### 2.1 Desain lama (Go ≤ 1.23): bucket + overflow

Sampai Go 1.23, map memakai *chained hashing* versi khusus:

```
hmap
 ├── count, B (jumlah bucket = 2^B), hash0 (seed acak)
 ├── buckets ──► [bucket 0][bucket 1][bucket 2] ... [bucket 2^B - 1]
 └── oldbuckets (dipakai saat proses growth)

bucket (bmap):
 ┌───────────────────────────────────────────┐
 │ tophash[8]  (8 bit teratas hash per slot) │
 │ keys[8]                                   │
 │ values[8]                                 │
 │ overflow *bmap ──► bucket overflow ──► ...│
 └───────────────────────────────────────────┘
```

Cara kerjanya:

1. `hash = hash(key, seed)`.
2. Bit bawah hash menentukan bucket (`hash & (2^B - 1)`).
3. 8 bit teratas (`tophash`) dibandingkan cepat dengan tiap slot. Key penuh baru dibandingkan kalau tophash cocok.
4. Kalau bucket penuh (8 slot), dibuat **overflow bucket** yang dirangkai seperti linked list.
5. Saat rata-rata isi melewati **6.5 per bucket** (load factor), atau overflow terlalu banyak, map **tumbuh 2x**. Proses evakuasinya *inkremental*: tiap operasi tulis memindahkan sebagian bucket lama ke array baru.

Desain ini solid, tapi overflow chain merusak cache locality dan memboroskan memori.

### 2.2 Desain baru (Go 1.24+): Swiss Table

Go 1.24 mengganti implementasinya dengan **Swiss Table**, desain open-addressing yang dipopulerkan oleh Google (Abseil, C++). Desainnya diadaptasi supaya pertumbuhan tetap inkremental.

Komponen utamanya:

```
Map
 ├── seed, used (jumlah elemen)
 └── directory ──► [table 0][table 1][table 1][table 2] ...
                    (extendible hashing: beberapa entry
                     directory bisa menunjuk table yang sama)

table (maksimal 1024 slot):
 ├── groups ──► [group 0][group 1] ... [group N]
 └── growthLeft

group:
 ┌──────────────────────────────────────────────────────┐
 │ control word: 8 control byte (1 per slot)            │
 │   tiap byte: 0b1xxxxxxx = kosong / deleted (tombstone)│
 │              0b0hhhhhhh = terisi, h = H2 (7 bit hash)│
 ├──────────────────────────────────────────────────────┤
 │ slot 0: key | value                                   │
 │ slot 1: key | value                                   │
 │ ...                                                   │
 │ slot 7: key | value                                   │
 └──────────────────────────────────────────────────────┘
```

Hash 64-bit dipecah dua:

- **H1** (57 bit atas): menentukan *group* awal di dalam table.
- **H2** (7 bit bawah): disimpan di control byte sebagai "sidik jari" pendek.

Langkah lookup `m[k]`:

1. Hitung hash, ambil bit atas untuk memilih **table** lewat directory.
2. Pakai H1 untuk memilih group awal.
3. Bandingkan H2 dengan **8 control byte sekaligus**. Ini trik bit-paralel (SWAR/SIMD): satu operasi 64-bit menghasilkan bitmask slot yang mungkin cocok.
4. Hanya slot kandidat yang key-nya dibandingkan penuh.
5. Kalau group punya slot kosong (bukan tombstone) dan key belum ketemu, key pasti tidak ada. Selesai.
6. Kalau group penuh, lanjut ke group berikutnya (*quadratic probing* antar group).

Kenapa ini lebih cepat?

- **Tanpa pointer chasing.** Tidak ada overflow linked list, jadi data berdekatan di memori dan ramah cache CPU.
- **Filter murah.** 7 bit H2 menyaring hampir semua slot yang tidak cocok (peluang false positive sekitar 1/128) sebelum perbandingan key yang mahal, misalnya string panjang.
- **Load factor lebih tinggi** (7/8), sehingga memori lebih hemat.

### 2.3 Growth tanpa "stop the world"

Swiss Table klasik me-rehash seluruh table saat penuh. Pada map berisi jutaan elemen, itu berarti latensi tail yang besar dalam satu operasi insert. Go mengakalinya dengan **extendible hashing**:

- Map dipecah menjadi beberapa **table**, masing-masing maksimal 1024 slot.
- Kalau sebuah table penuh, **hanya table itu** yang di-*split* menjadi dua, dan directory diperbarui.
- Biaya rehash terburuk per insert dibatasi ukuran satu table, bukan ukuran seluruh map.

Map kecil (≤ 8 elemen) bahkan cukup disimpan sebagai **satu group saja**, tanpa directory dan tanpa table.

> **Yang perlu kamu ingat untuk interview:** Go 1.24+ memakai Swiss Table (open addressing, group berisi 8 slot + control byte, H1/H2, load factor 7/8, extendible hashing per table maksimal 1024 slot). Sebelumnya memakai bucket berisi 8 slot + overflow bucket + evakuasi inkremental, dengan load factor 6.5. Perilaku yang terlihat dari luar (semantik bahasa) **tidak berubah**.

### 2.4 Hash seed per map

Setiap map punya **seed acak**. Ini melindungi dari *hash flooding*: penyerang yang mengirim ribuan key dengan hash sama (misalnya dari query string atau JSON body) supaya map degradasi menjadi O(n) per operasi. Seed acak juga salah satu alasan urutan iterasi berbeda antar map dan antar run.

---

## 3. Urutan iterasi: acak, dan memang disengaja

```go
package main

import "fmt"

func main() {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5}
	for i := 0; i < 3; i++ {
		for k := range m {
			fmt.Print(k, " ")
		}
		fmt.Println()
	}
}
// Contoh output (bisa beda setiap run):
// c d e a b
// e a b c d
// a b c d e
```

Spesifikasi Go hanya bilang urutan iterasi **tidak dispesifikasikan**. Runtime melangkah lebih jauh: titik awal iterasi **sengaja diacak** setiap kali `range` dimulai.

Kenapa? Di versi awal Go, urutan map *kelihatan* stabil untuk map kecil. Programmer lalu (tanpa sadar) bergantung pada urutan itu. Saat implementasi berubah, kode mereka rusak. Dengan mengacak secara aktif, tim Go memaksa bug semacam ini muncul **saat development**, bukan saat upgrade versi.

Konsekuensi praktis:

- Output JSON dari `map` lewat `encoding/json` **diurutkan berdasarkan key**. Itu dilakukan oleh encoder, bukan oleh map. `fmt.Println(m)` juga mencetak key terurut (sejak Go 1.12) supaya output debug mudah dibandingkan.
- Kalau kamu butuh urutan deterministik (response API, hasil test, signature/hash dari isi map), **urutkan key secara eksplisit**:

```go
import (
	"maps"
	"slices"
)

keys := slices.Sorted(maps.Keys(m)) // Go 1.23+: maps.Keys mengembalikan iterator
for _, k := range keys {
	fmt.Println(k, m[k])
}
```

### Modifikasi saat iterasi

Spesifikasi Go mengizinkan `delete` dan insert selama `range`:

- Entry yang **dihapus** sebelum tercapai tidak akan muncul.
- Entry yang **ditambahkan** selama iterasi *mungkin* muncul, mungkin juga tidak.

```go
for k, v := range m {
	if v == 0 {
		delete(m, k) // aman dan idiomatik
	}
}
```

Menambah entry sambil iterasi itu legal, tapi hasilnya nondeterministik. Hindari.

---

## 4. Nil map: baca boleh, tulis panic

```go
var m map[string]int // nil

fmt.Println(m["x"])  // 0: baca dari nil map mengembalikan zero value
fmt.Println(len(m))  // 0
for k := range m {}  // tidak melakukan apa-apa
delete(m, "x")       // no-op, tidak panic
v, ok := m["x"]      // 0, false

m["x"] = 1 // panic: assignment to entry in nil map
```

Nil map berperilaku seperti map kosong yang **read-only**. Ini berguna untuk API: fungsi yang mengembalikan "tidak ada data" bisa mengembalikan `nil` dan caller tetap bisa membacanya dengan aman.

Jebakan umum ada di struct:

```go
type Registry struct {
	handlers map[string]Handler
}

func (r *Registry) Register(name string, h Handler) {
	r.handlers[name] = h // panic kalau Registry dibuat dengan Registry{} / var r Registry
}
```

Solusinya: **lazy init**, supaya zero value bisa langsung dipakai.

```go
func (r *Registry) Register(name string, h Handler) {
	if r.handlers == nil {
		r.handlers = make(map[string]Handler)
	}
	r.handlers[name] = h
}
```

---

## 5. Key harus *comparable*

Tipe key harus mendukung `==`. Yang **boleh**: bool, angka, string, pointer, channel, interface, array dari tipe comparable, dan struct yang semua field-nya comparable. Yang **tidak boleh**: slice, map, dan function. Ini dicek saat **compile time**:

```go
var m map[[]int]string // compile error: invalid map key type []int
```

### 5.1 Jebakan: key interface → panic saat runtime

Kalau tipe key adalah interface (`any`, `error`, `fmt.Stringer`, ...), compiler tidak tahu tipe dinamisnya. Tipe yang tidak hashable baru ketahuan saat **runtime**:

```go
m := map[any]int{}
m[1] = 1         // ok
m["a"] = 2       // ok
m[[]int{1}] = 3  // panic: runtime error: hash of unhashable type []int
```

Ini sering terjadi di cache generik atau deduplikasi data hasil decode JSON (`[]any`, `map[string]any`). Kalau harus memakai `map[any]V`, validasi tipe dulu sebelum menyimpan.

### 5.2 Jebakan: NaN sebagai key

`NaN != NaN`. Akibatnya:

```go
m := map[float64]int{}
nan := math.NaN()
m[nan] = 1
m[nan] = 2
fmt.Println(len(m))  // 2: dua entry berbeda!
fmt.Println(m[nan])  // 0: tidak akan pernah ketemu
delete(m, nan)       // tidak menghapus apa pun
clear(m)             // satu-satunya cara menghapusnya (Go 1.21+)
```

Salah satu motivasi ditambahkannya builtin `clear()` di Go 1.21 adalah supaya map berisi key NaN bisa dikosongkan. Pelajarannya: hindari float sebagai key. Kalau terpaksa, normalisasi dulu, misalnya bulatkan atau konversi ke representasi integer.

### 5.3 Struct dan array sebagai key

Struct key berguna untuk *composite key* tanpa konkatenasi string:

```go
type cacheKey struct {
	UserID int64
	Locale string
}

cache := map[cacheKey]string{}
cache[cacheKey{42, "id-ID"}] = "Halo"
```

Ini lebih cepat dan lebih aman daripada `fmt.Sprintf("%d:%s", id, locale)`: tidak ada alokasi string, dan tidak ada risiko tabrakan seperti `"1:2:3"`, yang ambigu kalau salah satu field mengandung `:`.

Hati-hati dengan struct yang berisi **pointer** atau **interface**. Kesetaraannya membandingkan *alamat* atau tipe+nilai dinamis, bukan isi yang ditunjuk.

---

## 6. Value map tidak *addressable*

```go
type Account struct{ Balance int }

m := map[string]Account{"a": {100}}
m["a"].Balance += 50 // compile error: cannot assign to struct field m["a"].Balance in map
p := &m["a"]         // compile error: cannot take address of m["a"]
```

**Kenapa?** Karena elemen map bisa **berpindah lokasi memori** saat map tumbuh (split table, rehash). Kalau Go mengizinkan `&m["a"]`, pointer itu bisa menunjuk ke memori lama setelah growth (*dangling pointer*). Daripada menambah kompleksitas runtime, Go melarangnya di level bahasa.

Ada tiga solusi, masing-masing dengan trade-off:

**a. Copy, modifikasi, simpan kembali** (default yang direkomendasikan)

```go
acc := m["a"]
acc.Balance += 50
m["a"] = acc
```

Sederhana, value semantics jelas, tidak ada aliasing. Biayanya satu copy struct, yang murah untuk struct kecil sampai sedang.

**b. Simpan pointer: `map[string]*Account`**

```go
m := map[string]*Account{"a": {100}}
m["a"].Balance += 50 // ok: yang di-dereference adalah pointer, bukan slot map
```

Trade-off-nya:

- Setiap value adalah alokasi heap terpisah, sehingga beban GC lebih besar dan cache locality lebih buruk.
- **Aliasing**: pointer bisa bocor keluar dan dimodifikasi di tempat lain, termasuk dari goroutine lain *tanpa lock map*.
- `m["missing"].Balance` panic karena nil pointer dereference.

**c. Map ke index slice: `map[string]int` + `[]Account`**

Cocok kalau datanya besar dan banyak diiterasi. Slice memberi locality yang bagus, dan map hanya menjadi index.

Catatan: map berisi **slice** sebagai value juga mengikuti aturan yang sama. `m[k] = append(m[k], v)` harus disimpan kembali, karena `append` bisa mengembalikan slice header baru.

---

## 7. Map tidak pernah menyusut

```go
m := make(map[int][128]byte)
for i := 0; i < 1_000_000; i++ {
	m[i] = [128]byte{}
}
for i := 0; i < 1_000_000; i++ {
	delete(m, i)
}
// len(m) == 0, tapi memori untuk ~1 juta slot TETAP dipegang.
```

`delete` hanya menandai slot sebagai kosong/tombstone. Runtime Go **tidak pernah mengecilkan** struktur internal map. Begitu juga `clear(m)`: semua entry dihapus, tapi kapasitas yang sudah dialokasikan tetap ada supaya bisa dipakai ulang.

Ini bug production klasik di:

- cache in-memory yang di-"bersihkan" dengan `delete`,
- map session/koneksi yang sempat lonjak saat traffic spike,
- map deduplikasi di worker berumur panjang.

Solusinya: kalau map pernah sangat besar lalu menyusut drastis, **buat map baru** dan salin entry yang masih hidup. Lepaskan map lama supaya bisa di-GC.

```go
func shrink[K comparable, V any](m map[K]V) map[K]V {
	n := make(map[K]V, len(m))
	for k, v := range m {
		n[k] = v
	}
	return n
}
// Jangan andalkan maps.Clone untuk ini: implementasi runtime-nya boleh
// mempertahankan ukuran struktur internal map lama. Loop manual dengan hint
// len(m) memberi jaminan ukurannya pas dengan isi saat ini.
```

Atau lakukan rotasi periodik, misalnya pola dua generasi: `current` dan `previous`, ditukar setiap N menit.

Tips memori lain: kalau key **dan** value sama-sama tidak mengandung pointer (misalnya `map[int64]int32`), GC tidak perlu memindai isinya. Map berisi `string` atau pointer harus dipindai GC. Pada map raksasa, perbedaan ini terasa di pause dan CPU GC.

---

## 8. Pre-size dengan `make(map, n)`

```go
users := make(map[int64]User, len(rows))
for _, r := range rows {
	users[r.ID] = r
}
```

Argumen kedua `make` adalah **hint** kapasitas. Runtime langsung mengalokasikan ruang yang cukup sehingga tidak ada growth/split berulang selama pengisian. Untuk map yang ukurannya diketahui (hasil query, konversi slice → map), ini menghemat alokasi dan rehash secara signifikan.

```go
func BenchmarkNoHint(b *testing.B) {
	for b.Loop() {
		m := map[int]int{}
		for i := range 10_000 {
			m[i] = i
		}
	}
}

func BenchmarkHint(b *testing.B) {
	for b.Loop() {
		m := make(map[int]int, 10_000)
		for i := range 10_000 {
			m[i] = i
		}
	}
}
// Versi dengan hint biasanya jauh lebih cepat dan alokasinya jauh lebih sedikit.
```

Catatan: `len(m)` adalah jumlah elemen. Tidak ada `cap()` untuk map.

---

## 9. Set: `map[T]struct{}`

Go tidak punya tipe set bawaan. Idiomnya:

```go
seen := make(map[string]struct{})
seen["a"] = struct{}{}

if _, ok := seen["a"]; ok {
	fmt.Println("ada")
}
```

Kenapa `struct{}` dan bukan `bool`?

- `struct{}` berukuran **0 byte**, jadi slot value tidak memakan memori.
- Secara semantik jelas: yang penting hanya keberadaan key.

`map[string]bool` juga sah dan kadang lebih enak dibaca (`if seen[k]`). Untuk set besar, `struct{}` lebih hemat.

Operasi set umum:

```go
func union[T comparable](a, b map[T]struct{}) map[T]struct{} {
	out := make(map[T]struct{}, len(a)+len(b))
	for k := range a {
		out[k] = struct{}{}
	}
	for k := range b {
		out[k] = struct{}{}
	}
	return out
}

func intersect[T comparable](a, b map[T]struct{}) map[T]struct{} {
	if len(a) > len(b) {
		a, b = b, a // iterasi yang lebih kecil
	}
	out := make(map[T]struct{})
	for k := range a {
		if _, ok := b[k]; ok {
			out[k] = struct{}{}
		}
	}
	return out
}
```

---

## 10. Package `maps` dan `clear`

Sejak Go 1.21 ada package `maps`, dan sejak Go 1.23 package ini bekerja dengan **iterator** (`iter.Seq`):

```go
import (
	"maps"
	"slices"
)

m := map[string]int{"b": 2, "a": 1, "c": 3}

keys := slices.Sorted(maps.Keys(m))      // [a b c]
vals := slices.Collect(maps.Values(m))   // urutan acak

for k, v := range maps.All(m) { _ = k; _ = v } // iterator pasangan key-value

c := maps.Clone(m)                       // shallow copy
fmt.Println(maps.Equal(m, c))            // true

maps.DeleteFunc(c, func(k string, v int) bool { return v < 2 })

dst := map[string]int{"z": 26}
maps.Copy(dst, m)                        // merge m ke dst (menimpa key yang sama)

clear(m)                                 // kosongkan map (builtin, Go 1.21+)
```

Hal yang perlu diperhatikan:

- `maps.Clone` itu **shallow copy**. Kalau value-nya pointer, slice, atau map, kedua map berbagi data yang ditunjuk.
- Map **tidak bisa dibandingkan** dengan `==` (kecuali dengan `nil`). Gunakan `maps.Equal` atau `maps.EqualFunc`. `reflect.DeepEqual` juga bisa, tapi lebih lambat dan biasanya hanya untuk test.
- `maps.Keys` mengembalikan **iterator**, bukan slice. Pakai `slices.Collect` atau `slices.Sorted` untuk mendapatkan slice.

---

## 11. Map dan concurrency

### 11.1 Map biasa TIDAK aman untuk akses concurrent

Aturannya:

- Banyak goroutine **hanya membaca** dari map yang sama: **aman**.
- Ada **minimal satu penulis** bersamaan dengan pembaca atau penulis lain: **tidak aman**.

Runtime mendeteksi sebagian kasus ini dengan flag internal "sedang ditulis". Kalau terdeteksi:

```
fatal error: concurrent map writes
fatal error: concurrent map read and map write
```

Perhatikan kata **fatal error**. Ini **bukan `panic`**. Runtime memanggil `throw`/`fatal`, yang:

- **tidak bisa di-`recover()`**,
- langsung menghentikan **seluruh proses**, termasuk semua request lain yang sedang diproses server kamu.

Go sengaja membuatnya fatal. Map yang ditulis bersamaan bisa berada dalam state internal yang korup, sehingga melanjutkan eksekusi jauh lebih berbahaya daripada crash.

Deteksi runtime ini juga **best-effort**: tidak selalu tertangkap. Alat yang benar untuk menemukannya adalah **race detector**:

```bash
go test -race ./...
go run -race main.go
```

Contoh bug klasik di HTTP server:

```go
var visits = map[string]int{} // global, diakses dari banyak handler

func handler(w http.ResponseWriter, r *http.Request) {
	visits[r.URL.Path]++ // setiap request berjalan di goroutine sendiri → RACE
}
```

Di lokal dengan satu request per detik, kode ini kelihatan aman. Di production dengan load tinggi, prosesnya mati mendadak.

### 11.2 Solusi 1: `sync.Mutex` / `sync.RWMutex` (default)

```go
type Counter struct {
	mu sync.Mutex
	m  map[string]int
}

func (c *Counter) Inc(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = make(map[string]int)
	}
	c.m[key]++
}

func (c *Counter) Get(key string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[key]
}
```

Prinsipnya:

- Mutex dan map yang dilindunginya ditaruh **bersebelahan** dalam struct. Field `mu` ditulis di atas field yang dijaganya; ini konvensi Go.
- Struct yang berisi mutex **jangan di-copy**. Pakai receiver pointer. `go vet` (copylocks) akan memperingatkan.
- **Jangan return map internal** ke caller. Itu membocorkan akses tanpa lock. Kembalikan salinan (`maps.Clone`) di dalam lock.
- `RWMutex` mengizinkan banyak pembaca paralel. Gunakan **hanya kalau** baca jauh lebih dominan dan critical section-nya tidak sangat pendek. RWMutex punya overhead lebih besar daripada Mutex, dan pada critical section yang sangat singkat sering kali **lebih lambat**. Ukur dengan benchmark.

### 11.3 Solusi 2: `sync.Map`

`sync.Map` adalah map concurrent bawaan, dengan API `Load`, `Store`, `LoadOrStore`, `LoadAndDelete`, `Delete`, `Range`, `Swap`, `CompareAndSwap`, dan `Clear`.

```go
var cache sync.Map

cache.Store("k", 42)
if v, ok := cache.Load("k"); ok {
	n := v.(int) // butuh type assertion: sync.Map tidak bertipe (any)
	_ = n
}
actual, loaded := cache.LoadOrStore("k", 100) // atomik: get-or-insert
```

Dokumentasi resmi menyebut `sync.Map` dioptimalkan untuk dua kasus:

1. **Key ditulis sekali, dibaca berkali-kali.** Contohnya cache yang hanya bertambah (*append-only*).
2. **Banyak goroutine membaca/menulis key yang saling lepas** (disjoint).

Untuk kasus lain, map biasa + Mutex biasanya **lebih cepat**, **type-safe**, dan lebih mudah dipahami. Di Go 1.24, implementasi `sync.Map` ditulis ulang di atas *concurrent hash-trie*, sehingga performanya di beban campuran membaik. Tapi kekurangan API-nya tetap: tidak bertipe (`any`), tidak ada `Len()`, dan `Range` bukan snapshot konsisten.

Panduan memilih:

| Situasi | Pilihan |
|---|---|
| Default, operasi campuran, butuh `len`, butuh invariant lintas beberapa key | `map` + `sync.Mutex` |
| Baca sangat dominan, critical section cukup panjang | `map` + `sync.RWMutex` (benchmark dulu) |
| Cache append-only, key stabil, banyak core | `sync.Map` |
| Contention sangat tinggi pada satu map besar | *sharding*: N map + N mutex, pilih shard dari `hash(key) % N` |
| Data jarang berubah, dibaca sangat sering | *copy-on-write* + `atomic.Pointer[map[K]V]` |

### 11.4 Jebakan: check-then-act

Operasi tunggal yang aman tidak otomatis membuat **urutan** operasi menjadi aman:

```go
// SALAH: dua operasi atomik terpisah, di antaranya goroutine lain bisa masuk
if _, ok := c.Load(key); !ok {
	c.Store(key, expensiveInit()) // bisa dijalankan dua kali, saling menimpa
}

// BENAR untuk sync.Map:
v, _ := c.LoadOrStore(key, initValue)

// BENAR dengan Mutex: seluruh check-then-act di dalam satu lock
mu.Lock()
if _, ok := m[key]; !ok {
	m[key] = initValue
}
mu.Unlock()
```

Untuk inisialisasi mahal yang hanya boleh terjadi sekali per key, kombinasikan dengan `singleflight` (`golang.org/x/sync/singleflight`) atau simpan `*sync.Once`/future per key.

### 11.5 Copy-on-write untuk konfigurasi/routing table

Kalau data dibaca di setiap request tapi hanya diperbarui sesekali (feature flag, routing table, config), pembaca bisa dibuat **tanpa lock sama sekali**:

```go
type Config struct {
	data atomic.Pointer[map[string]string]
}

func (c *Config) Get(k string) string {
	m := c.data.Load()
	if m == nil {
		return ""
	}
	return (*m)[k]
}

// Penulis: buat map BARU, isi lengkap, lalu publish secara atomik.
// Map yang sudah dipublish TIDAK BOLEH diubah lagi.
func (c *Config) Replace(newData map[string]string) {
	cp := maps.Clone(newData)
	c.data.Store(&cp)
}
```

Kalau ada banyak penulis, serialisasikan penulisnya dengan mutex terpisah supaya update tidak saling menimpa.

---

## 12. Performa: hal kecil yang berdampak besar

1. **Hindari double lookup**:
   ```go
   // dua kali hash + probe
   if _, ok := m[k]; ok {
   	v := m[k]
   }
   // satu kali
   if v, ok := m[k]; ok { _ = v }
   ```
2. **Hindari membangun key string** di hot path (`a + ":" + b`). Pakai struct key.
3. **Optimasi compiler**: `m[string(byteSlice)]` pada operasi *lookup* tidak mengalokasikan string baru. Compiler mengenali pola ini. Ini berguna di parser.
4. **Increment idiom** `m[k]++` hanya menghitung hash sekali.
5. **Pre-size** saat ukuran diketahui (bagian 8).
6. **Value besar** (di atas 128 byte) disimpan secara tidak langsung oleh runtime. Pertimbangkan menyimpan pointer, atau memisahkan data panas/dingin.
7. **Iterasi map lebih lambat** daripada iterasi slice. Kalau datanya sering diiterasi berurutan, simpan juga dalam slice.

---

## 13. Rangkuman jebakan production

| Gejala | Penyebab | Solusi |
|---|---|---|
| Test lolos di lokal, gagal di CI secara acak | Bergantung pada urutan iterasi map | Urutkan key secara eksplisit |
| `panic: assignment to entry in nil map` | Struct zero value / lupa `make` | Lazy init atau constructor |
| `fatal error: concurrent map writes`, proses mati | Map diakses banyak goroutine tanpa sinkronisasi | Mutex / sync.Map; jalankan `-race` di CI |
| Memori tidak turun setelah data dihapus | Map tidak menyusut | Buat map baru / rotasi |
| `hash of unhashable type` | Key interface berisi slice/map | Validasi tipe atau pakai key konkret |
| `len(m)` bertambah tapi lookup gagal | Key NaN | Hindari float key |
| `cannot assign to struct field m[k].f in map` | Value map tidak addressable | Copy-modify-store atau `map[K]*V` |
| Data berubah "sendiri" | Map internal dikembalikan ke caller | Kembalikan `maps.Clone` |

---

## Ringkasan

- Variabel map adalah **pointer** ke struktur runtime. Pass ke fungsi berbagi isi, tapi assign ulang tidak terlihat oleh caller.
- **Go 1.24+**: Swiss Table. Group berisi 8 slot + control byte (H2 7 bit), H1 memilih group, probing antar group, load factor 7/8, dan extendible hashing per table (maks 1024 slot) supaya growth tetap inkremental. **≤ 1.23**: bucket berisi 8 slot + tophash + overflow chain + evakuasi inkremental.
- **Urutan iterasi sengaja diacak**. Butuh urutan? `slices.Sorted(maps.Keys(m))`.
- **Nil map**: baca, `len`, `delete`, dan `range` aman; **tulis panic**.
- Key harus **comparable**. Key interface bisa **panic saat runtime**. **NaN** menjadi entry "hantu" yang hanya bisa dihapus dengan `clear`.
- Value map **tidak addressable**, karena elemen bisa pindah saat growth. Gunakan copy-modify-store atau `map[K]*V` dengan sadar trade-off-nya.
- Map **tidak pernah menyusut**. Buat map baru untuk melepas memori.
- **Pre-size** dengan `make(map[K]V, n)` bila ukuran diketahui.
- Set idiomatik: `map[T]struct{}`.
- Akses concurrent dengan minimal satu penulis menyebabkan **fatal error yang tidak bisa di-recover**. Default solusinya **Mutex + map**. `sync.Map` untuk kasus append-only / disjoint keys. Sharding atau copy-on-write untuk skala besar. Selalu jalankan `-race`.

# Interface dari Dalam: itab, Dynamic Dispatch & nil Interface

Kamu sudah memakai interface setiap hari, walau mungkin tidak sadar: `error` adalah interface, `http.Handler` adalah interface, `io.Reader` dari request body adalah interface, dan `any` yang kamu oper ke `json.Marshal` juga interface. Topik ini membedah apa isi sebuah nilai interface di memori, apa yang terjadi saat kamu memanggil method lewat interface, dan kenapa ada bug terkenal di mana `err != nil` bernilai `true` padahal "tidak ada error".

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan apa itu interface dan bagaimana sebuah tipe "memenuhi" interface tanpa deklarasi `implements`.
- **(Dasar)** Memakai type assertion (`v.(T)`) dan type switch dengan aman, tanpa panic.
- **(Dasar)** Menjelaskan kenapa fungsi yang mengembalikan `error` harus menulis `return nil`, bukan variabel pointer yang kebetulan nil.
- Menggambar isi nilai interface (`eface` dan `iface`) beserta `itab`-nya.
- Memperkirakan biaya dynamic dispatch dan boxing, dan tahu kapan itu penting.
- Menjelaskan method set `T` vs `*T` dan memakai compile-time assertion `var _ I = (*T)(nil)`.
- Menghindari panic saat membandingkan interface atau memakainya sebagai key map.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: colokan listrik

Bayangkan **stopkontak** di dinding. Stopkontak tidak peduli apa yang kamu colokkan: charger HP, rice cooker, atau kipas angin. Yang ia minta hanya satu: **steker dengan bentuk yang cocok**. Selama bentuk stekernya pas, alat apa pun bisa dipakai.

Interface di Go adalah "bentuk steker" itu. Ia hanya berisi **daftar method** yang harus dimiliki sebuah tipe:

```go
type Notifier interface {
    Kirim(pesan string) error
}
```

Tipe apa pun yang punya method `Kirim(string) error` otomatis cocok dengan `Notifier`. Tidak ada kata `implements`, tidak ada pendaftaran. Kalau stekernya pas, ia masuk.

### Contoh: satu fungsi, banyak tipe

```go
type Email struct{ Alamat string }

func (e Email) Kirim(pesan string) error {
    fmt.Println("email ke", e.Alamat+":", pesan)
    return nil
}

type SMS struct{ Nomor string }

func (s SMS) Kirim(pesan string) error {
    fmt.Println("sms ke", s.Nomor+":", pesan)
    return nil
}

func Broadcast(ns []Notifier, pesan string) {
    for _, n := range ns {
        n.Kirim(pesan)
    }
}

func main() {
    Broadcast([]Notifier{Email{"a@x.id"}, SMS{"0812"}}, "halo")
}
```

Output:

```
email ke a@x.id: halo
sms ke 0812: halo
```

`Broadcast` tidak tahu dan tidak peduli apakah yang ia pegang Email atau SMS. Ia hanya tahu "benda ini bisa `Kirim`". Pemilihan method mana yang benar-benar dijalankan terjadi **saat program berjalan**. Itulah yang disebut **dynamic dispatch**.

### Nilai interface punya dua bagian

Variabel bertipe interface menyimpan dua hal:

1. **Tipe konkret** dari nilai yang dimasukkan (misalnya `SMS`).
2. **Nilainya** (misalnya `SMS{"0813"}`).

```go
var n Notifier
fmt.Println(n == nil)          // belum diisi apa pun
n = SMS{"0813"}
fmt.Printf("%T %v\n", n, n == nil)
```

Output:

```
true
main.SMS false
```

Interface yang belum diisi bernilai `nil`: **kedua** bagiannya kosong. Ingat kalimat ini, karena ia kunci bug paling terkenal di Go (lihat "Jebakan nil" di bawah).

### Memasukkan nilai ke interface = menyalin

```go
type Suhu struct{ C float64 }

func (s Suhu) String() string { return fmt.Sprintf("%.1f°C", s.C) }

s := Suhu{30}
var st fmt.Stringer = s // salinan s masuk ke interface
s.C = 99
fmt.Println(st, s)
```

Output:

```
30.0°C 99.0°C
```

Interface menyimpan **salinan** `s`. Mengubah `s` setelahnya tidak memengaruhi isi interface. (Kalau yang dimasukkan pointer `&s`, yang disalin pointernya, sehingga perubahan akan terlihat.)

### Receiver pointer: yang cocok hanya pointer

```go
type Penghitung struct{ n int }

func (p *Penghitung) Tambah() { p.n++ }

type Penambah interface{ Tambah() }

var p Penambah = &Penghitung{} // OK
p.Tambah()
p.Tambah()
fmt.Println(p.(*Penghitung).n) // 2

var q Penambah = Penghitung{} // compile error
```

Pesan error compiler:

```
cannot use Penghitung{} (value of struct type Penghitung) as Penambah value in variable declaration: Penghitung does not implement Penambah (method Tambah has pointer receiver)
```

Aturan praktisnya: **kalau method-nya pakai receiver pointer (`*T`), yang memenuhi interface hanya `*T`**. Alasannya dibahas di Pendalaman bagian 8.

### Type assertion: "isinya tipe apa?"

Dari nilai interface, kamu bisa mengambil kembali nilai konkretnya dengan **type assertion** `v.(T)`. Selalu pakai bentuk dua nilai (**comma ok**) kalau tidak 100% yakin:

```go
var v any = "golang"
str, ok := v.(string)
fmt.Println(str, ok)
num, ok := v.(int)
fmt.Println(num, ok)
```

Output:

```
golang true
0 false
```

Bentuk satu nilai `v.(int)` akan **panic** kalau tebakannya salah:

```
panic: interface conversion: interface {} is string, not int
```

### Type switch: banyak kemungkinan sekaligus

```go
for _, x := range []any{7, "go", true, nil, 2.5} {
    switch t := x.(type) {
    case int:
        fmt.Println("int, dikali 2 =", t*2)
    case string:
        fmt.Println("string, upper =", strings.ToUpper(t))
    case nil:
        fmt.Println("nil")
    default:
        fmt.Printf("tipe lain: %T\n", t)
    }
}
```

Output:

```
int, dikali 2 = 14
string, upper = GO
tipe lain: bool
nil
tipe lain: float64
```

Di dalam setiap `case`, variabel `t` sudah bertipe sesuai case itu (`int`, `string`, ...), jadi `t*2` dan `strings.ToUpper(t)` langsung bisa dipakai.

### Jebakan nil: error yang "tidak nil"

Ini bug yang hampir pasti pernah (atau akan) kamu temui:

```go
type NotFound struct{ ID int }

func (e *NotFound) Error() string { return fmt.Sprintf("id %d tidak ditemukan", e.ID) }

func cari(id int) error {
    var err *NotFound // pointer nil
    if id > 100 {
        err = &NotFound{ID: id}
    }
    return err // BUG
}

err := cari(1)
fmt.Println(err == nil)
if err != nil {
    fmt.Println("ERROR:", err)
}
```

Output:

```
false
ERROR: <nil>
```

`cari(1)` seharusnya sukses, tapi `err != nil`. Kenapa? Ingat dua bagian interface tadi. Saat `err` (bertipe `*NotFound`, nilainya nil) dikembalikan sebagai `error`, interface-nya terisi:

- tipe: `*NotFound` ← **terisi**
- nilai: `nil`

Interface hanya `== nil` kalau **kedua** bagian kosong. Di sini bagian tipe terisi, jadi hasilnya `false`. Handler HTTP kamu akan mengembalikan 500 untuk request yang sebenarnya sukses.

Perbaikannya: **kembalikan `nil` secara literal** untuk kasus sukses.

```go
func cari(id int) error {
    if id > 100 {
        return &NotFound{ID: id}
    }
    return nil
}
```

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Interface** | Tipe yang berisi daftar method. Nilai apa pun yang punya semua method itu bisa disimpan di dalamnya. |
| **Tipe konkret** | Tipe "asli" seperti `int`, `SMS`, `*NotFound`. Lawan dari tipe interface. |
| **Tipe dinamis** | Tipe konkret yang *sedang* disimpan di sebuah nilai interface. Bisa berubah saat program berjalan. |
| **Implisit** | Tipe memenuhi interface otomatis, tanpa deklarasi `implements`. |
| **`any`** | Nama lain `interface{}`: interface tanpa method, jadi semua tipe memenuhinya. |
| **Method set** | Kumpulan method yang dimiliki sebuah tipe. Method set `T` dan `*T` bisa berbeda. |
| **Receiver** | Bagian `(p *Penghitung)` di depan nama method. Bisa value (`T`) atau pointer (`*T`). |
| **Type assertion** | `v.(T)`: mengambil nilai konkret dari interface, atau mengecek apakah ia memenuhi interface lain. |
| **Type switch** | `switch t := v.(type)`: type assertion untuk banyak kemungkinan sekaligus. |
| **Dynamic dispatch** | Memilih method yang dijalankan saat runtime berdasarkan tipe dinamis. |
| **Boxing** | Membungkus nilai konkret ke dalam interface. Kadang butuh alokasi heap. |
| **itab** | Tabel runtime yang menghubungkan pasangan (interface, tipe konkret) dengan alamat method-nya. |
| **Comparable** | Bisa dibandingkan dengan `==`. Slice, map, dan func tidak comparable. |
| **Panic** | Error fatal saat runtime yang menghentikan goroutine kecuali di-`recover`. |

### Cek pemahaman

**1.** Tipe `File` punya method `Read(p []byte) (int, error)`. Apakah `File` memenuhi `io.Reader`? Perlu menulis apa supaya memenuhinya?

<details><summary>Jawaban</summary>

Ya, memenuhi. `io.Reader` hanya meminta method `Read(p []byte) (n int, err error)`. Tidak perlu menulis apa pun. Di Go, pemenuhan interface bersifat implisit.

</details>

**2.** `var v any = 3.14`. Apa hasil `n, ok := v.(int)`? Apa yang terjadi dengan `n := v.(int)`?

<details><summary>Jawaban</summary>

`n` bernilai `0` dan `ok` bernilai `false`, karena tipe dinamisnya `float64`, bukan `int`. Bentuk satu nilai `v.(int)` akan panic: `interface conversion: interface {} is float64, not int`.

</details>

**3.** Method `Simpan` didefinisikan dengan receiver `*Repo`. Apakah `Repo{}` (bukan pointer) bisa dimasukkan ke variabel interface `Penyimpan{ Simpan() }`?

<details><summary>Jawaban</summary>

Tidak, compile error: "method Simpan has pointer receiver". Yang memenuhi interface hanya `&Repo{}`.

</details>

**4.** Kenapa fungsi berikut bisa membuat handler mengembalikan 500 walaupun tidak ada masalah?

```go
func validasi(u User) error {
    var verr *ValidationError
    if u.Email == "" {
        verr = &ValidationError{Field: "email"}
    }
    return verr
}
```

<details><summary>Jawaban</summary>

Saat `verr` (pointer nil) dikembalikan sebagai `error`, interface-nya berisi tipe `*ValidationError` dengan nilai nil. Interface itu **tidak** sama dengan `nil`, jadi `if err != nil` di handler bernilai true. Perbaiki dengan `return nil` secara eksplisit di jalur sukses.

</details>

**5.** Di dalam `case int, string:` sebuah type switch `switch t := v.(type)`, apa tipe `t`?

<details><summary>Jawaban</summary>

Tipenya sama dengan `v` (misalnya `any`), karena compiler tidak tahu apakah isinya `int` atau `string`. Hanya case dengan **satu** tipe yang membuat `t` bertipe spesifik.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa implisit: structural typing

Di Java atau C#, kelas harus menyatakan `implements Reader`. Akibatnya, interface harus ada **lebih dulu** dan pembuat kelas harus tahu tentangnya. Go membalik hubungan ini: tipe cukup punya method yang cocok. Konsekuensinya:

- **Interface bisa ditulis belakangan, oleh siapa pun.** Kamu bisa membuat interface `type Getter interface{ Get(key string) (string, error) }` untuk klien Redis dari library pihak ketiga, tanpa mengubah library itu.
- **Package tidak perlu saling import** hanya untuk menyatakan hubungan tipe. Ini mengurangi coupling dan mencegah import cycle.
- **Interface kecil jadi murah.** `io.Reader` hanya satu method, dan ratusan tipe di stdlib memenuhinya tanpa saling tahu.

Harganya: tidak ada yang memberitahumu kalau sebuah tipe *tidak sengaja* berhenti memenuhi interface (misalnya karena signature method diubah). Solusinya compile-time assertion di bagian 9.

Desain interface yang baik (kecil, didefinisikan di sisi konsumen) dibahas di topik berikutnya. Topik ini fokus ke mekanismenya.

---

## 2. Anatomi nilai interface: `eface` dan `iface`

Di runtime, setiap nilai interface berukuran **dua word** (16 byte di 64-bit). `unsafe.Sizeof` untuk `any` maupun `io.Reader` sama-sama `16`. Ada dua bentuk (lihat `runtime/runtime2.go`):

```go
// interface tanpa method: any / interface{}
type eface struct {
    _type *_type         // tipe dinamis
    data  unsafe.Pointer // pointer ke nilai
}

// interface dengan method: io.Reader, error, Notifier, ...
type iface struct {
    tab  *itab           // (interface, tipe dinamis) + tabel method
    data unsafe.Pointer  // pointer ke nilai
}
```

Contoh `var r io.Reader = strings.NewReader("hi")`:

```
  r (iface, 16 byte)
 ┌────────────┐      itab (io.Reader, *strings.Reader)
 │ tab  ──────┼────► ┌──────────────────────────────────┐
 ├────────────┤      │ Inter → descriptor io.Reader      │
 │ data ──┐   │      │ Type  → descriptor *strings.Reader│
 └────────┼───┘      │ Hash  (salinan hash tipe)         │
          │          │ Fun[0] → (*strings.Reader).Read   │
          │          └──────────────────────────────────┘
          ▼
   strings.Reader{ s: "hi", i: 0, ... }   (objek di heap)
```

Untuk `eface` tidak ada tabel method (karena `any` tidak punya method), jadi word pertama langsung menunjuk ke descriptor tipe.

**Interface nil** adalah kedua word bernilai nol: `tab == nil` (atau `_type == nil`) dan `data == nil`. Pegang ini, karena bagian 6 bergantung padanya.

---

## 3. itab: kartu nama pasangan (interface, tipe)

`itab` di Go 1.26 didefinisikan di `internal/abi/iface.go`:

```go
type ITab struct {
    Inter *InterfaceType // interface-nya, misalnya io.Reader
    Type  *Type          // tipe konkretnya, misalnya *strings.Reader
    Hash  uint32         // salinan Type.Hash, dipakai type switch
    Fun   [1]uintptr     // ukuran variabel: alamat method, urut sesuai nama
                         // Fun[0] == 0 berarti Type TIDAK memenuhi Inter
}
```

Satu itab mewakili **satu pasangan** (interface, tipe konkret). `(io.Reader, *os.File)` dan `(io.Writer, *os.File)` adalah dua itab berbeda.

### Kapan itab dibuat?

1. **Saat compile**, jika compiler tahu kedua tipenya. `var r io.Reader = f` (dengan `f *os.File`) memakai itab statis yang sudah ditulis compiler ke binary. Tidak ada kerja runtime.
2. **Saat runtime**, jika tipe dinamis baru diketahui saat program jalan. Contohnya assertion **ke interface lain**: `w, ok := r.(io.Writer)`. Runtime memanggil `getitab(inter, typ, canfail)`:
   - Cari dulu di **cache global** `itabTable` (hash table berdasarkan pasangan interface+tipe).
   - Kalau belum ada, bangun itab baru: cocokkan daftar method interface dengan method tipe (keduanya sudah terurut berdasarkan nama, jadi cukup satu kali lewat, O(m+n)), lalu simpan ke cache.
   - Kalau tidak cocok, itab "negatif" (`Fun[0] == 0`) juga disimpan, supaya assertion gagal berikutnya tetap murah.

Selain cache global, compiler modern menyisipkan **cache kecil per lokasi kode** untuk type assertion dan type switch ke interface (`abi.TypeAssertCache`, `abi.InterfaceSwitchCache` di source runtime). Jadi di hot loop, `v.(io.WriterTo)` dengan tipe dinamis yang sama berulang-ulang hanya butuh satu lookup cepat.

**Pelajarannya:** type assertion ke interface itu murah setelah pertama kali, jadi pola "upgrade via interface opsional" (seperti `io.Copy` mengecek `io.WriterTo`) aman dipakai di hot path.

---

## 4. Boxing: kapan memasukkan nilai ke interface mengalokasi memori

Word `data` selalu **pointer**. Jadi bagaimana `var x any = 1000` disimpan? Nilai `1000` harus diletakkan di suatu tempat, lalu alamatnya disimpan. Proses ini disebut **boxing**, dan sering berarti **alokasi heap**.

Hasil benchmark di Go 1.26 (darwin/arm64, Apple M4), menyimpan ke variabel global `sinkAny any`:

| Yang dimasukkan | Alokasi | Byte |
|---|---|---|
| `int` antara 0–255 | 0 | 0 |
| `int` ≥ 256 | 1 | 8 |
| `string` (non-konstan) | 1 | 16 |
| pointer (`*T`) | 0 | 0 |

Penjelasannya:

- **Tipe "berbentuk pointer"** (pointer, map, chan, func, struct/array satu field pointer) disimpan **langsung** di word `data`. Tidak perlu box.
- **Integer kecil** (< 256) memakai array statis `runtime.staticuint64s`, jadi tidak alokasi (lihat `convT64` di `runtime/iface.go`).
- **String kosong** dan **nilai zero** tertentu memakai `zeroVal` statis.
- **Konstanta** (`var x any = "halo"`) dibox saat compile ke data read-only.
- Selain itu, runtime memanggil `mallocgc` dan menyalin nilainya.

Dampaknya di aplikasi web: `log.Printf("user %d", id)`, `fmt.Sprintf`, `json.Marshal(v)`, dan `slog.Info("x", "id", id)` semuanya menerima `any`. Di hot path dengan ribuan request per detik, boxing ikut menambah beban GC. Itulah sebabnya `slog` punya `slog.Int("id", id)` dan `zap` punya field ber-tipe: mereka menghindari boxing.

Boxing juga berarti **escape**: nilai yang dimasukkan ke interface biasanya tidak bisa tinggal di stack, karena compiler tidak tahu siapa yang akan memegangnya. Cek dengan `go build -gcflags=-m`.

---

## 5. Dynamic dispatch: berapa mahal?

Pemanggilan `r.Read(buf)` lewat interface dikompilasi kira-kira menjadi:

```
fn := r.tab.Fun[i]     // i = posisi Read di daftar method io.Reader (diketahui saat compile)
fn(r.data, buf)        // panggil tidak langsung (indirect call), receiver = data
```

Itu hanya dua load memori dan satu indirect call. Di CPU modern dengan branch predictor yang baik, selisihnya dengan pemanggilan langsung biasanya **di bawah 1–2 nanodetik**. Di benchmark kecil di mesin yang sama, method sederhana yang dipanggil langsung dan lewat interface memberi angka yang nyaris sama (sekitar 1,4 ns/op).

Biaya sebenarnya ada di tempat lain:

1. **Tidak bisa di-inline.** Compiler tidak tahu method mana yang akan dipanggil, jadi tidak bisa menempelkan isinya ke pemanggil. Optimasi lanjutan (constant folding, bounds-check elimination) ikut hilang.
2. **Escape ke heap.** Argumen yang dioper ke method interface sering dianggap escape, karena compiler tidak bisa melihat apa yang dilakukan implementasinya.
3. **Boxing** (bagian 4) saat nilai masuk interface.

Compiler bisa melakukan **devirtualization**: kalau ia bisa membuktikan tipe dinamisnya (misalnya interface diisi tepat sebelum dipanggil di fungsi yang sama), panggilannya diubah jadi panggilan langsung. Dengan **PGO** (Profile-Guided Optimization, `default.pgo`), compiler juga bisa men-devirtualize call site yang di profil didominasi satu tipe.

**Kesimpulan praktis:** jangan menghindari interface karena takut lambat. Di aplikasi web, satu query database 1000× lebih mahal dari jutaan dynamic dispatch. Pikirkan biayanya hanya di loop yang sangat panas (parser, encoder, kompresi), dan ukur dulu dengan benchmark serta profiler.

---

## 6. nil interface vs interface berisi nil pointer

Ini bagian terpenting topik ini. Ulangi lagi contoh dari Dasar dengan gambar memori:

```go
var p *NotFound = nil
var err error = p
```

```
  err (iface)
 ┌──────────────┐      itab (error, *NotFound)
 │ tab ─────────┼────► { Inter: error, Type: *NotFound, Fun[0]: (*NotFound).Error }
 ├──────────────┤
 │ data = nil   │
 └──────────────┘

  err == nil ?  →  tab != nil  →  FALSE
```

Dibandingkan dengan interface yang benar-benar nil:

```
 ┌──────────────┐
 │ tab  = nil   │
 ├──────────────┤      err == nil ?  →  TRUE
 │ data = nil   │
 └──────────────┘
```

Aturannya: **`iface == nil` hanya jika tipe dinamisnya kosong.** Nilai di dalamnya tidak diperiksa.

### Kenapa Go tidak "memperbaikinya"?

Karena interface berisi pointer nil adalah nilai yang **sah dan berguna**. Method bisa dipanggil pada receiver nil:

```go
type Ayam struct{ nama string }

func (a *Ayam) Suara() string {
    if a == nil {
        return "ayam nil"
    }
    return "kukuruyuk " + a.nama
}

var p *Ayam
var b Bebek = p
fmt.Println(b == nil, b.Suara())
```

Output:

```
false ayam nil
```

`b.Suara()` berhasil karena tipe dinamisnya diketahui (`*Ayam`), jadi dispatch bisa dilakukan. Linked list dan tree sering memanfaatkan ini (`func (n *Node) Len() int { if n == nil { return 0 } ... }`). Kalau `b == nil` dibuat `true`, informasi tipe itu akan hilang.

Perhatikan juga output `ERROR: <nil>` dari contoh Dasar: `(*NotFound).Error()` mengakses `e.ID` pada pointer nil, sehingga panic. Package `fmt` menangkap panic itu dan mencetak `<nil>`. Di log production, baris `ERROR: <nil>` adalah **tanda khas** bug ini.

### Bentuk-bentuk bug ini di production

```go
// 1. Variabel error bertipe konkret
func (s *Svc) Do() error {
    var err *AppError
    if bad { err = &AppError{} }
    return err                        // bug
}

// 2. Fungsi helper mengembalikan tipe konkret
func validate(u User) *ValidationError { ... return nil }
func Create(u User) error {
    return validate(u)                // bug: *ValidationError(nil) → error non-nil
}

// 3. Menyimpan ke field/variabel interface
var lastErr error = getErr()          // getErr() *MyErr → bug yang sama

// 4. Interface selain error
func newCache(enabled bool) Cache {
    var c *redisCache
    if enabled { c = &redisCache{} }
    return c                          // if cache != nil { cache.Get(...) } → nil pointer panic
}
```

Perbaikannya selalu sama:

```go
func Create(u User) error {
    if verr := validate(u); verr != nil { // bandingkan saat masih bertipe konkret
        return verr
    }
    return nil
}
```

**Best practice:**

- Fungsi yang gagal/sukses **selalu** mengembalikan tipe `error`, bukan `*MyError`.
- Jalur sukses menulis `return nil` secara literal.
- Jangan menyimpan error di variabel bertipe konkret lalu mengembalikannya.
- Kalau benar-benar perlu mengecek "nil di dalam interface", gunakan `reflect.ValueOf(v).IsNil()` dengan hati-hati (lihat Soal 3 di Latihan). Tapi kalau kode kamu butuh ini, biasanya desainnya yang perlu diperbaiki.

---

## 7. Type assertion dan type switch di dalam

### Dua jenis assertion

```go
s, ok := v.(string)      // ke tipe KONKRET
w, ok := r.(io.Writer)   // ke tipe INTERFACE
```

- **Ke tipe konkret**: cukup bandingkan pointer descriptor tipe (`eface._type == &stringType`, atau `iface.tab.Type == ...`). Satu perbandingan pointer, sangat murah.
- **Ke interface**: perlu tahu apakah tipe dinamis punya semua method interface tujuan, jadi runtime memakai `getitab` + cache (bagian 3).

Bentuk tanpa `ok` panic saat gagal, dengan pesan yang cukup informatif:

```
panic: interface conversion: interface {} is int, not string
```

Assertion pada interface nil selalu gagal (`ok == false`), termasuk `v.(any)`.

### Type switch

```go
switch t := v.(type) {
case nil:            // HANYA interface nil; typed nil pointer TIDAK masuk sini
case int, float64:   // t bertipe sama dengan v (karena bisa dua kemungkinan)
case string:         // t bertipe string
case fmt.Stringer:   // t bertipe fmt.Stringer; bisa menangkap banyak tipe
default:             // t bertipe sama dengan v
}
```

Hal yang perlu diingat:

- **Case dievaluasi berurutan dari atas.** Kalau `case error:` ditulis sebelum `case *NotFound:`, case kedua tidak akan pernah tercapai untuk `*NotFound` (karena ia juga `error`). Compiler tidak memperingatkan ini. Tulis tipe konkret dulu, interface umum belakangan.
- **`case nil`** hanya cocok dengan interface nil, bukan interface yang berisi pointer nil.
- Untuk case tipe konkret, compiler bisa memakai `itab.Hash` / `_type.Hash` untuk pencarian cepat (mirip switch pada integer). Untuk case interface, dipakai cache per lokasi.

### Assertion dari error: pakai `errors.As`

Untuk error, `err.(*NotFound)` hanya melihat lapisan terluar. Kalau error dibungkus (`fmt.Errorf("...: %w", err)`), assertion gagal. Gunakan `errors.As(err, &target)`, yang menelusuri rantai wrap. Detailnya ada di modul Error Handling.

---

## 8. Method set: kenapa `T` tidak memenuhi interface dengan method `*T`

Aturan spesifikasi Go:

| Tipe | Method set |
|---|---|
| `T` | method dengan receiver `T` saja |
| `*T` | method dengan receiver `T` **dan** `*T` |

Jadi `*T` selalu "lebih kaya". Kenapa `T` tidak mendapat method `*T`?

Pikirkan apa yang terjadi di dalam interface. Saat `Penghitung{}` dimasukkan ke interface, yang disimpan adalah **salinan** (bagian 4). Kalau Go mengizinkan `Tambah()` (receiver `*Penghitung`) dipanggil lewat interface itu, method tersebut akan mengubah **salinan tersembunyi** di dalam box, bukan variabel aslimu. Hasilnya bug yang membingungkan: "kenapa `Tambah()` tidak berefek?". Go memilih menolaknya saat compile.

Sebaliknya, `*T` aman memanggil method receiver `T`: cukup dereference pointernya lalu salin nilainya.

> Ini berbeda dengan pemanggilan langsung. `var c Penghitung; c.Tambah()` **boleh**, karena `c` adalah variabel yang addressable, sehingga compiler otomatis menulis `(&c).Tambah()`. Nilai di dalam interface tidak addressable.

### Embedding dan method set

Saat struct meng-embed tipe lain, method-nya ikut "naik" (promoted), dengan aturan method set yang sama:

```go
type Logger struct{}
func (Logger) Log(s string) {}
func (*Logger) Reset()     {}

type Service struct{ Logger }   // embed by value

var svc Service
_, ok1 := any(svc).(Resetter)   // false: Service hanya dapat Log
_, ok2 := any(&svc).(Resetter)  // true:  *Service dapat Log dan Reset
```

Output (dijalankan di Go 1.26): `false` dan `true`. Jika yang di-embed `*Logger`, maka `Service` (value) juga mendapat `Reset`.

### Konsistensi receiver

Panduan praktis: kalau **satu** method tipe memakai receiver pointer (karena memodifikasi state, atau struct-nya besar, atau berisi `sync.Mutex`), buat **semua** method-nya pointer receiver, lalu selalu oper `*T` ke interface. Mencampur keduanya membuat method set membingungkan.

---

## 9. Compile-time assertion: `var _ I = (*T)(nil)`

Karena pemenuhan interface implisit, mengubah signature method bisa diam-diam membuat tipe berhenti memenuhi interface. Error-nya baru muncul jauh di tempat lain (atau tidak muncul sama sekali kalau tipe itu hanya dipakai lewat `any` dan type assertion).

Tambahkan baris ini di dekat definisi tipe:

```go
var _ http.Handler = (*Server)(nil)
var _ io.ReadWriteCloser = (*Conn)(nil)
var _ fmt.Stringer = Status(0)
```

- `var _` artinya "deklarasikan lalu buang". Tidak ada nama yang bocor ke package.
- `(*Server)(nil)` adalah pointer nil bertipe `*Server`. Tidak ada alokasi, tidak ada biaya runtime.
- Kalau `*Server` berhenti memenuhi `http.Handler`, build langsung gagal **di baris ini**, dengan pesan yang jelas.

Pola ini sangat umum di kode Go production: repository yang memenuhi interface service, adapter yang memenuhi interface library, mock yang harus selalu sinkron dengan interface aslinya.

---

## 10. Membandingkan interface: `==` yang bisa panic

Dua nilai interface **sama** jika tipe dinamisnya identik **dan** nilainya sama menurut `==` untuk tipe itu.

```go
var a, b any = 3, int64(3)
fmt.Println(a == b, a == 3) // false true — int vs int64 beda tipe

var e1 error = &MyErr{"a"}
var e2 error = &MyErr{"a"}
fmt.Println(e1 == e2)       // false — dua pointer berbeda
```

Masalahnya, `==` pada interface **lolos compile** walaupun tipe dinamisnya tidak comparable. Hasilnya **panic saat runtime**:

```go
var k1, k2 any = []int{1}, []int{1}
fmt.Println(k1 == k2)
// panic: runtime error: comparing uncomparable type []int
```

Detail penting yang sering terlewat:

- Panic **hanya** terjadi jika kedua tipe dinamis **sama** dan tidak comparable. `any([]int{1}) == any("x")` langsung `false` tanpa panic, karena tipenya sudah beda.
- Struct yang field-nya interface juga bisa panic: `struct{ X any }{[]int{1}}` dibandingkan dengan sesamanya → `comparing uncomparable type []int`.
- Key map bertipe interface sama bahayanya: `m := map[any]int{}; m[[]int{1}] = 1` → `panic: runtime error: hash of unhashable type []int`.

Di mana ini muncul di production? Cache generik `map[any]V`, deduplikasi event bertipe `any`, membandingkan `ctx.Value(key)`, atau `errors.Is` dengan target error bertipe struct berisi slice. Kalau tipe key tidak kamu kontrol, validasi dulu dengan `reflect.TypeOf(v).Comparable()` atau, lebih tepat untuk kasus struct berisi interface, `reflect.ValueOf(v).Comparable()` (Go 1.20+), atau tangkap panic-nya (lihat Soal 4).

---

## 11. Rangkuman jebakan production

| Gejala | Penyebab | Solusi |
|---|---|---|
| `err != nil` padahal sukses, log `ERROR: <nil>` | Pointer nil bertipe konkret dikembalikan sebagai `error` | `return nil` literal; jangan pakai variabel error bertipe konkret |
| `panic: interface conversion: ... is X, not Y` | Type assertion satu nilai yang salah tebak | Selalu `v, ok := x.(T)` kecuali benar-benar pasti |
| `panic: comparing uncomparable type` | `==` pada interface berisi slice/map/func | Validasi tipe, hindari `map[any]` dengan input bebas |
| `panic: hash of unhashable type` | Key map interface berisi tipe tidak comparable | Key konkret, atau validasi sebelum insert |
| "X does not implement Y (method has pointer receiver)" | Mengoper `T` padahal method pakai `*T` | Oper `&t`; konsisten pakai pointer receiver |
| Tipe diam-diam tidak lagi memenuhi interface | Signature method berubah | `var _ I = (*T)(nil)` |
| Case type switch tidak pernah tercapai | Case interface umum ditulis sebelum tipe konkret | Urutkan dari paling spesifik |
| Alokasi tinggi di hot path logging | Boxing argumen `any` | Field bertipe (`slog.Int`), atau `LogAttrs` |

---

## 12. Checklist best practice

1. **Kembalikan `error`, bukan `*MyError`.** Jalur sukses: `return nil` literal.
2. **Pakai comma-ok** untuk type assertion kecuali kegagalan memang bug program.
3. **Urutkan case type switch** dari yang paling spesifik.
4. **Tambahkan `var _ I = (*T)(nil)`** untuk setiap tipe yang sengaja memenuhi interface penting.
5. **Konsisten receiver**: kalau ada satu pointer receiver, jadikan semua pointer receiver.
6. **Jangan `==` atau jadikan key map** interface yang isinya tidak kamu kontrol.
7. **Pakai `errors.As`/`errors.Is`** untuk error, bukan assertion/`==` langsung.
8. **Jangan takut dynamic dispatch**, tapi waspadai boxing di loop panas. Ukur sebelum mengoptimasi.

---

## Ringkasan

- Nilai interface = 2 word: `eface{_type, data}` untuk `any`, `iface{tab, data}` untuk interface bermethod.
- `itab` menghubungkan pasangan (interface, tipe konkret) dengan tabel alamat method. Dibuat saat compile jika bisa, atau saat runtime lewat `getitab` dengan cache global plus cache per lokasi.
- Memasukkan nilai ke interface menyalin nilai tersebut dan sering mengalokasi (boxing). Pointer dan integer kecil tidak.
- Dynamic dispatch = load `tab.Fun[i]` + indirect call. Biaya utamanya hilangnya inlining dan escape, bukan call-nya.
- Interface `== nil` hanya jika tipe dinamisnya kosong. Pointer nil di dalam interface membuat `err != nil`.
- Type assertion ke tipe konkret = perbandingan pointer tipe. Ke interface = lookup itab. Type switch dievaluasi berurutan.
- Method set `T` tidak mencakup method `*T`, karena nilai di dalam interface tidak addressable.
- `var _ I = (*T)(nil)` mengunci pemenuhan interface saat compile.
- `==` pada interface bisa panic jika tipe dinamisnya tidak comparable. Hal yang sama berlaku untuk key map.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

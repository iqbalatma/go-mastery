# Wrapping, errors.Is/As & errors.Join

Di handler web kamu, `if err != nil { return err }` mungkin muncul puluhan kali. Pertanyaannya: ketika error itu akhirnya sampai di log atau di response, apakah ia masih **bisa dikenali** ("ini user tidak ditemukan, balas 404") dan apakah ia **cukup jelas** untuk di-debug ("gagal di query mana, untuk ID berapa")? Topik ini membahas cara Go menjawab dua kebutuhan itu sekaligus: **wrapping**. Kita membedah `fmt.Errorf` dengan `%w`, cara `errors.Is` dan `errors.As` menelusuri "pohon" error, dan `errors.Join` untuk menggabungkan banyak error.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan kenapa di Go error adalah *nilai* biasa, dan menulis pola `if err != nil` dengan benar.
- **(Dasar)** Menambah konteks ke error dengan `fmt.Errorf("...: %w", err)`.
- **(Dasar)** Memakai `errors.Is` untuk mengecek "error jenis apa" dan `errors.As` untuk mengambil detailnya.
- **(Dasar)** Menggabungkan beberapa error dengan `errors.Join`.
- Menggambar pohon error dan memprediksi urutan penelusuran `errors.Is`/`errors.As`.
- Menulis method `Is`/`As`/`Unwrap` kustom yang benar.
- Memutuskan kapan memakai `%w` dan kapan `%v`, dengan sadar bahwa `%w` menjadikan error di dalamnya bagian dari API.
- Menulis pesan error yang informatif tanpa duplikasi.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: surat keterangan, bukan alarm kebakaran

Di banyak bahasa (Java, Python, PHP), error adalah **alarm kebakaran**: begitu dilempar (`throw`), alur program melompat jauh ke `catch` terdekat, melewati semua baris di antaranya. Kamu sering tidak tahu fungsi mana yang bisa melempar apa.

Di Go, error adalah **surat keterangan** yang dikembalikan seperti nilai lain. Fungsi yang bisa gagal mengembalikan dua hal: hasilnya, dan sebuah surat yang isinya "berhasil" (`nil`) atau "gagal, karena ...". Pemanggil **wajib membaca surat itu** dan memutuskan sendiri: menangani, atau meneruskan ke atasannya dengan catatan tambahan.

Catatan tambahan itulah inti topik ini. Saat surat diteruskan ke atas, setiap lapisan bisa **membungkusnya** (wrapping) dalam amplop baru yang bertuliskan konteksnya, tanpa merusak surat aslinya. Di lapisan paling atas, kamu masih bisa membuka amplop demi amplop untuk melihat surat asli.

### error hanyalah interface

```go
type error interface {
    Error() string
}
```

Apa pun yang punya method `Error() string` adalah error. Cara paling sederhana membuatnya:

```go
func bagi(a, b int) (int, error) {
    if b == 0 {
        return 0, errors.New("tidak bisa membagi dengan nol")
    }
    return a / b, nil
}

fmt.Println(bagi(10, 2))
if _, err := bagi(10, 0); err != nil {
    fmt.Println("gagal:", err)
}
```

Output:

```
5 <nil>
gagal: tidak bisa membagi dengan nol
```

Konvensinya:

- Error selalu **nilai kembalian terakhir**.
- Jika `err != nil`, nilai kembalian lain biasanya tidak boleh dipakai (di sini `0`).
- Cek error **segera** setelah pemanggilan, lalu `return` lebih awal. Jalur "sukses" tetap rata kiri, tidak bersarang di dalam `else`.

### Menambah konteks dengan `%w`

Error mentah sering terlalu pendek. Bayangkan log yang hanya berisi `stok habis`. Stok apa? Dari operasi apa? Lapisan pemanggil sebaiknya menambah konteks:

```go
var ErrStokHabis = errors.New("stok habis")

func ambilStok(id string) error { return ErrStokHabis }

func pesan(id string) error {
    if err := ambilStok(id); err != nil {
        return fmt.Errorf("pesan %s: %w", id, err)
    }
    return nil
}

err := pesan("kopi")
fmt.Println(err)
fmt.Println(err == ErrStokHabis)
fmt.Println(errors.Is(err, ErrStokHabis))
```

Output:

```
pesan kopi: stok habis
false
true
```

Tiga hal penting di sini:

1. `%w` (huruf **w** untuk *wrap*) memasukkan error lama ke dalam error baru. Pesannya tergabung: `pesan kopi: stok habis`.
2. `err == ErrStokHabis` sekarang **false**, karena `err` adalah amplop baru, bukan surat aslinya.
3. `errors.Is(err, ErrStokHabis)` **true**, karena `errors.Is` membuka amplop satu per satu sampai menemukan yang cocok.

Jadi aturannya: **untuk mengecek error, pakai `errors.Is`, jangan `==`**. Ini berlaku juga untuk error dari standard library:

```go
_, err := os.Open("/tidak/ada.txt")
fmt.Println(err)
fmt.Println(errors.Is(err, fs.ErrNotExist), err == fs.ErrNotExist)
```

Output:

```
open /tidak/ada.txt: no such file or directory
true false
```

### `%v`: pesan ikut, identitas hilang

Kalau kamu memakai `%v` alih-alih `%w`, pesannya **sama persis**, tapi amplop lama tidak ikut, hanya teksnya yang disalin:

```go
w := fmt.Errorf("cari user 42: %w", ErrNotFound)
v := fmt.Errorf("cari user 42: %v", ErrNotFound)
fmt.Println(w, "|", v)
fmt.Println(errors.Is(w, ErrNotFound), errors.Is(v, ErrNotFound))
```

Output:

```
cari user 42: not found | cari user 42: not found
true false
```

Kapan `%v` justru lebih tepat dibahas di Pendalaman bagian 8. Untuk sekarang: kalau ragu dan error itu dari kodemu sendiri, pakai `%w`.

### `errors.As`: mengambil detail dari error

`errors.Is` menjawab "apakah ini error X?". Kadang kamu butuh lebih: **data** di dalam error. `os.Open` mengembalikan `*fs.PathError` yang punya field `Op`, `Path`, dan `Err`. Untuk mengambilnya:

```go
_, err := os.Open("/tidak/ada.txt")
var pe *fs.PathError
if errors.As(err, &pe) {
    fmt.Println("operasi:", pe.Op, "| path:", pe.Path, "| penyebab:", pe.Err)
}
```

Output:

```
operasi: open | path: /tidak/ada.txt | penyebab: no such file or directory
```

Perhatikan polanya: siapkan variabel bertipe yang dicari (`*fs.PathError`), lalu oper **alamatnya** (`&pe`). Jika ketemu, `errors.As` mengisi variabel itu dan mengembalikan `true`. Seperti `errors.Is`, ia juga membuka amplop berlapis.

### `errors.Join`: banyak error sekaligus

Validasi form biasanya ingin melaporkan **semua** kesalahan, bukan berhenti di yang pertama:

```go
err := errors.Join(
    errors.New("email wajib diisi"),
    nil, // nil diabaikan
    errors.New("umur minimal 17"),
)
fmt.Println(err)
```

Output:

```
email wajib diisi
umur minimal 17
```

- Pesan digabung dengan **baris baru**.
- Argumen `nil` dibuang. Kalau semuanya `nil`, hasilnya `nil`, jadi aman dipakai untuk "kumpulkan error kalau ada".
- `errors.Is` dan `errors.As` tetap bisa menemukan setiap error di dalamnya.

### Istilah yang perlu dikenal

Istilah-istilah ini muncul di bagian Pendalaman. Cukup pahami artinya dulu.

| Istilah | Arti singkat |
|---|---|
| **Error value** | Nilai bertipe `error` yang dikembalikan fungsi, diperlakukan seperti data biasa. |
| **Wrapping** | Membungkus error lama di dalam error baru yang menambah konteks, tanpa menghilangkan error lama. |
| **Unwrap** | Membuka satu lapis pembungkus. Method `Unwrap() error` mengembalikan error di dalamnya. |
| **Chain / rantai** | Urutan error dari luar ke dalam jika setiap lapis hanya membungkus satu error. |
| **Tree / pohon** | Bentuk umum: satu error bisa membungkus beberapa error (`Unwrap() []error`), dan masing-masing bisa membungkus lagi. |
| **Sentinel error** | Variabel error tetap yang dibandingkan identitasnya, misalnya `io.EOF`, `fs.ErrNotExist`. |
| **Custom error type** | Tipe buatan sendiri (biasanya struct) yang mengimplementasikan `Error()`, bisa membawa data. |
| **Target** | Argumen kedua `errors.Is`/`errors.As`: yang sedang dicari di dalam pohon. |
| **Comparable** | Tipe yang boleh dibandingkan dengan `==`. Slice, map, dan func tidak comparable. |
| **Depth-first (DFS)** | Cara menelusuri pohon: masuk sedalam mungkin ke anak pertama dulu, baru ke saudaranya. |
| **Typed nil** | Interface yang berisi pointer nil bertipe. Interface-nya sendiri **tidak** nil. |
| **Detail implementasi** | Hal internal yang seharusnya boleh berubah tanpa merusak pemanggil. |

### Cek pemahaman

**1.** `err := fmt.Errorf("simpan order: %w", io.EOF)`. Berapa nilai `err == io.EOF` dan `errors.Is(err, io.EOF)`?

<details><summary>Jawaban</summary>

`false` dan `true`. `err` adalah error baru yang membungkus `io.EOF`. Perbandingan `==` hanya melihat lapisan terluar, sedangkan `errors.Is` membuka lapisan sampai menemukan `io.EOF`.

</details>

**2.** Apa beda `fmt.Errorf("x: %w", err)` dan `fmt.Errorf("x: %v", err)` dari sisi pesan dan dari sisi `errors.Is`?

<details><summary>Jawaban</summary>

Pesannya sama persis. Bedanya, `%w` menyimpan `err` di dalam error baru sehingga `errors.Is`/`errors.As` bisa menemukannya. `%v` hanya menyalin teks, jadi hubungan dengan `err` putus.

</details>

**3.** Kenapa argumen kedua `errors.As` harus `&pe`, bukan `pe`?

<details><summary>Jawaban</summary>

Karena `errors.As` perlu **mengisi** variabel milikmu dengan error yang ditemukan. Untuk mengubah variabel milik pemanggil, fungsi butuh alamatnya. Kalau yang dioper bukan pointer, `errors.As` akan panic (`errors: target must be a non-nil pointer`), dan `go vet` juga memperingatkannya.

</details>

**4.** `errors.Join(nil, nil)` mengembalikan apa? Kenapa itu berguna?

<details><summary>Jawaban</summary>

`nil`. Jadi kamu bisa mengumpulkan hasil beberapa langkah validasi dengan `errors.Join(a, b, c)` dan langsung mengembalikannya: kalau tidak ada yang gagal, pemanggil menerima `nil` seperti biasa.

</details>

**5.** Kamu ingin tahu path file yang gagal dibuka dari sebuah error yang sudah dibungkus tiga lapis. `errors.Is` atau `errors.As`?

<details><summary>Jawaban</summary>

`errors.As` dengan target `*fs.PathError`. `errors.Is` hanya menjawab ya/tidak untuk satu nilai tertentu, sedangkan `errors.As` memberikan nilai error-nya sehingga kamu bisa membaca field `Path`.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Error sebagai value: alasan desain

Go sengaja tidak punya exception untuk alur error biasa. Alasannya:

- **Alur kontrol terlihat.** Setiap titik yang bisa gagal tampak di kode (`if err != nil`). Reviewer tidak perlu menebak fungsi mana yang "mungkin melempar".
- **Error bisa diprogram.** Karena error adalah nilai, kamu bisa menyimpannya, mengumpulkannya ke slice, mengirim lewat channel, membungkus, dan memeriksanya dengan logika biasa. ("Errors are values", Rob Pike, 2015.)
- **Biaya jelas.** Tidak ada stack unwinding tersembunyi. Return error sama murahnya dengan return nilai lain.

Harga yang dibayar adalah kode yang lebih panjang. Topik ini dan topik berikutnya adalah tentang membuat "kode panjang" itu **bernilai**: setiap `return err` sebaiknya menambah informasi atau sengaja meneruskan apa adanya.

### Jebakan pertama: typed nil

`error` adalah interface, dan interface terdiri dari dua kata: **tipe** dan **nilai**. Interface baru `nil` jika **keduanya** kosong.

```go
type QueryError struct{ Query string; Err error }
func (e *QueryError) Error() string { return "query " + e.Query + ": " + e.Err.Error() }

func cari() error {
    var p *QueryError   // pointer nil
    return p            // dikonversi ke error: tipe=*QueryError, nilai=nil
}

fmt.Println(cari() == nil) // false
```

```
 interface error hasil cari()
 ┌──────────────┬───────────┐
 │ tipe ────────┼─► *QueryError        → bukan nil!
 ├──────────────┼───────────┤
 │ nilai = nil  │           │
 └──────────────┴───────────┘
```

Di production ini muncul sebagai handler yang selalu menganggap request gagal, lalu memanggil `err.Error()` dan panic karena method-nya mengakses field dari pointer nil. **Aturan:** fungsi yang mengembalikan `error` harus menulis `return nil` secara literal untuk sukses, jangan mengembalikan variabel bertipe pointer konkret.

---

## 2. Anatomi `fmt.Errorf`

`fmt.Errorf` mengembalikan tipe yang berbeda tergantung jumlah `%w` (dicek dengan `%T` di Go 1.26):

| Format | Tipe hasil | Method unwrap |
|---|---|---|
| tanpa `%w` | `*errors.errorString` | tidak ada |
| satu `%w` | `*fmt.wrapError` | `Unwrap() error` |
| dua `%w` atau lebih (Go 1.20+) | `*fmt.wrapErrors` | `Unwrap() []error` |

Secara konsep, `*fmt.wrapError` hanyalah:

```go
type wrapError struct {
    msg string // pesan yang sudah diformat lengkap
    err error  // error yang dibungkus
}
func (e *wrapError) Error() string { return e.msg }
func (e *wrapError) Unwrap() error { return e.err }
```

Perhatikan: **pesan dihitung sekali saat pembungkusan** dan disimpan sebagai string. Error dalam tetap disimpan utuh sebagai nilai, bukan string.

```
fmt.Errorf("service: %w", fmt.Errorf("repo: %w", sql.ErrNoRows))

 ┌─────────────────────────────────────────┐
 │ *fmt.wrapError                          │
 │ msg: "service: repo: sql: no rows ..."  │
 │ err ─┐                                  │
 └──────┼──────────────────────────────────┘
        ▼
 ┌─────────────────────────────────────────┐
 │ *fmt.wrapError                          │
 │ msg: "repo: sql: no rows in result set" │
 │ err ─┐                                  │
 └──────┼──────────────────────────────────┘
        ▼
 ┌─────────────────────────────────────────┐
 │ sql.ErrNoRows (*errors.errorString)     │
 └─────────────────────────────────────────┘
```

### Jebakan di format string

```go
fmt.Println(fmt.Errorf("x: %w", "bukan error"))
n := fmt.Errorf("x: %w", nil)
fmt.Println(n, n == nil, errors.Unwrap(n))
```

Output:

```
x: %!w(string=bukan error)
x: %!w(<nil>) false <nil>
```

- `%w` dengan argumen non-error menghasilkan teks rusak. `go vet` (printf check) menangkap ini, jadi pastikan vet jalan di CI.
- `fmt.Errorf("...: %w", nil)` **tidak** mengembalikan nil. Kamu mendapat error non-nil dengan pesan aneh. Selalu cek `err != nil` sebelum membungkus.

---

## 3. `Unwrap() error` vs `Unwrap() []error`

Ada dua bentuk method unwrap, dan sebuah tipe sebaiknya hanya punya salah satu:

```go
interface{ Unwrap() error }    // membungkus SATU error → rantai
interface{ Unwrap() []error }  // membungkus BANYAK error → pohon
```

Yang memakai bentuk kedua: `errors.Join` dan `fmt.Errorf` dengan beberapa `%w`.

```go
ea, eb := errors.New("a"), errors.New("b")
m := fmt.Errorf("gabung: %w dan %w", ea, eb)
fmt.Printf("%v | %T | Unwrap=%v | Is a=%v b=%v\n",
    m, m, errors.Unwrap(m), errors.Is(m, ea), errors.Is(m, eb))
```

Output:

```
gabung: a dan b | *fmt.wrapErrors | Unwrap=<nil> | Is a=true b=true
```

Pelajaran penting: **`errors.Unwrap` hanya memanggil `Unwrap() error`**. Untuk error dengan `Unwrap() []error`, `errors.Unwrap` mengembalikan `nil`. Jadi kode lama yang menelusuri rantai dengan loop `for err != nil { err = errors.Unwrap(err) }` akan **berhenti** di `errors.Join`, padahal `errors.Is` bisa masuk lebih dalam. Jangan menulis loop unwrap sendiri untuk mencari error. Pakai `errors.Is`/`errors.As`.

---

## 4. Algoritma `errors.Is`

Ini kode aslinya (`src/errors/wrap.go`, Go 1.26), sedikit dirapikan:

```go
func Is(err, target error) bool {
    if err == nil || target == nil {
        return err == target
    }
    isComparable := reflectlite.TypeOf(target).Comparable()
    return is(err, target, isComparable)
}

func is(err, target error, targetComparable bool) bool {
    for {
        if targetComparable && err == target {
            return true
        }
        if x, ok := err.(interface{ Is(error) bool }); ok && x.Is(target) {
            return true
        }
        switch x := err.(type) {
        case interface{ Unwrap() error }:
            err = x.Unwrap()
            if err == nil {
                return false
            }
        case interface{ Unwrap() []error }:
            for _, err := range x.Unwrap() {
                if is(err, target, targetComparable) {
                    return true
                }
            }
            return false
        default:
            return false
        }
    }
}
```

Langkah per simpul:

1. Bandingkan dengan `==`, **hanya jika tipe target comparable**. Ini mencegah panic saat target bertipe slice/map.
2. Jika simpul punya method `Is(error) bool`, tanya dia.
3. Turun: satu anak (loop), atau banyak anak (rekursi, berurutan).

### Urutan penelusuran: depth-first, pre-order

```
            A  (Unwrap() []error)
          ┌─┴──────┐
          B        C
          │
          D

urutan dikunjungi: A → B → D → C
```

Kode dengan `node` kustom yang membentuk pohon di atas dan menelusurinya dengan aturan yang sama menghasilkan:

```
[A B D C]
```

Kenapa urutan penting? Untuk `errors.Is` hasilnya hanya ya/tidak, jadi urutan jarang terasa. Tapi untuk `errors.As`, **yang pertama ditemukan yang menang**. Jika `B` dan `C` sama-sama `*FieldError`, `errors.As` mengembalikan `B`.

### Kenapa `comparable` dicek?

```go
type sliceErr []string
func (s sliceErr) Error() string { return "slice" }

var a, b error = sliceErr{"x"}, sliceErr{"x"}
_ = a == b                                  // panic
_ = errors.Is(sliceErr{"x"}, sliceErr{"x"}) // false, tidak panic
```

Membandingkan dua interface yang berisi tipe sama yang tidak comparable menghasilkan `runtime error: comparing uncomparable type main.sliceErr`. `errors.Is` melewati `==` jika target tidak comparable, sehingga hasilnya cukup `false`. Pelajaran desain: **buat tipe error kustom yang comparable** (struct dengan field sederhana, atau pointer), atau sediakan method `Is`.

### Kontrak method `Is`

Dokumentasi `errors` menyebut: method `Is` sebaiknya hanya **membandingkan secara dangkal**, jangan memanggil `Unwrap` sendiri. Penelusuran adalah tugas `errors.Is`. Contoh di stdlib, `syscall.Errno`:

```go
fmt.Println(errors.Is(syscall.ENOENT, fs.ErrNotExist)) // true
```

`syscall.Errno.Is` menyatakan bahwa `ENOENT` **setara** dengan `fs.ErrNotExist`. Itu sebabnya `errors.Is(err, fs.ErrNotExist)` bekerja untuk error dari `os.Open`, walaupun yang ada di dasar rantainya adalah `syscall.ENOENT`.

---

## 5. Algoritma `errors.As` dan `errors.AsType`

`errors.As(err, target any) bool` berjalan dengan pola penelusuran yang sama, tapi pengecekan per simpulnya berbeda:

```go
// disederhanakan
if reflectlite.TypeOf(err).AssignableTo(targetType) {
    targetVal.Elem().Set(reflectlite.ValueOf(err)) // isi *target
    return true
}
if x, ok := err.(interface{ As(any) bool }); ok && x.As(target) {
    return true
}
```

Dan sebelum menelusur, ia memvalidasi target:

| Kondisi | Akibat |
|---|---|
| `target == nil` | panic `errors: target cannot be nil` |
| bukan pointer, atau pointer nil | panic `errors: target must be a non-nil pointer` |
| `*target` bukan interface dan tidak mengimplementasi error | panic `errors: *target must be interface or implement error` |

### Jebakan: pointer receiver vs value receiver

Tipe yang kamu cari harus **sama persis** dengan tipe dinamis error di dalam pohon (atau interface yang dipenuhinya):

```go
type MyErr struct{ Code int }
func (e MyErr) Error() string { return "kode " + strconv.Itoa(e.Code) }

e7 := fmt.Errorf("lapis: %w", MyErr{Code: 7}) // yang dibungkus: NILAI MyErr

var me MyErr
fmt.Println(errors.As(e7, &me), me.Code) // true 7

var pme *MyErr
fmt.Println(errors.As(e7, &pme))         // false: di pohon tidak ada *MyErr
```

Kebalikannya juga berlaku: kalau `Error()` didefinisikan pada pointer receiver dan kamu mengembalikan `&MyErr{}`, mencari `MyErr` (bukan pointer) akan gagal. **Konsisten:** pilih satu bentuk per tipe (biasanya pointer untuk struct) dan dokumentasikan.

### Target interface

`*target` boleh interface. Ini cara mencari **perilaku**, bukan tipe:

```go
var t interface{ Timeout() bool }
if errors.As(err, &t) && t.Timeout() { /* retry */ }
```

Topik berikutnya (opaque error) memakai pola ini secara luas.

### `errors.AsType` (Go 1.26)

Go 1.26 menambahkan versi generik yang lebih aman dan tidak memakai reflection untuk pengecekan tipe:

```go
got, ok := errors.AsType[MyErr](e7)
fmt.Println(got, ok) // kode 7 true
```

Keuntungannya: tidak mungkin salah oper target (tidak ada `&`), tidak ada panic validasi, dan type assertion biasa (`err.(E)`) lebih cepat daripada reflection. Dokumentasi Go 1.26 bahkan menyarankan "for most uses, prefer AsType". Di codebase yang masih mendukung Go lama, kamu akan tetap banyak melihat `errors.As`.

### Method `As` kustom

Jarang diperlukan, tapi berguna untuk adapter: tipe error lama yang ingin "menyamar" sebagai tipe lain.

```go
type legacy struct{ code int }
func (l legacy) Error() string { return fmt.Sprintf("legacy %d", l.code) }
func (l legacy) As(target any) bool {
    if t, ok := target.(**TimeoutError); ok && l.code == 504 {
        *t = &TimeoutError{Op: "legacy"}
        return true
    }
    return false
}

var te *TimeoutError
fmt.Println(errors.As(fmt.Errorf("x: %w", legacy{504}), &te), te) // true legacy: timeout
fmt.Println(errors.As(legacy{500}, &te))                          // false
```

Perhatikan tipe assertion-nya: target adalah **pointer ke variabel** `*TimeoutError`, jadi `**TimeoutError`.

---

## 6. Menulis tipe error yang bisa dibungkus

Pola standar untuk error yang membawa data **dan** penyebab:

```go
type QueryError struct {
    Query string
    Err   error
}

func (e *QueryError) Error() string { return "query " + e.Query + ": " + e.Err.Error() }
func (e *QueryError) Unwrap() error { return e.Err }
```

```go
qe := fmt.Errorf("service: %w", &QueryError{Query: "SELECT 1", Err: ErrNotFound})
var q *QueryError
fmt.Println(qe, errors.As(qe, &q), q.Query, errors.Is(qe, ErrNotFound))
```

Output:

```
service: query SELECT 1: not found true SELECT 1 true
```

Satu error memberi dua jalur pemeriksaan: `errors.As` untuk mengambil `Query`, dan `errors.Is` untuk mengenali `ErrNotFound` di dasarnya. `*fs.PathError`, `*net.OpError`, `*url.Error`, dan `*json.SyntaxError` dibangun dengan pola yang sama.

Checklist tipe error kustom:

- `Error()` tidak boleh panic, termasuk saat field-nya kosong (cek `e.Err != nil` jika perlu).
- Sediakan `Unwrap()` jika tipe membawa penyebab.
- Comparable, atau sediakan method `Is`.
- Pilih pointer atau value receiver secara konsisten.

---

## 7. `errors.Join`: detail dan pola pakai

```go
j := errors.Join(errors.New("email wajib diisi"), nil, errors.New("umur minimal 17"))
fmt.Printf("%q\n", j.Error())
fmt.Println(errors.Unwrap(j), errors.Join(nil, nil) == nil)
```

Output:

```
"email wajib diisi\numur minimal 17"
<nil> true
```

Dari source `join.go`: nil dibuang saat konstruksi, hasilnya `*errors.joinError` dengan `Unwrap() []error`, dan `Error()` menggabungkan dengan `'\n'`. Jika hanya ada satu error non-nil, pesannya sama dengan error itu, tapi tipenya **tetap** `*joinError` (bukan error aslinya), jadi `==` terhadap error asli akan gagal. Lagi-lagi: pakai `errors.Is`.

### Pola 1: validasi multi-field

```go
func validasi(r Pendaftaran) error {
    var errs []error
    if r.Nama == "" {
        errs = append(errs, &FieldError{Field: "nama", Pesan: "wajib diisi"})
    }
    if r.Umur < 17 {
        errs = append(errs, &FieldError{Field: "umur", Pesan: "minimal 17"})
    }
    return errors.Join(errs...) // nil jika errs kosong
}
```

Handler bisa mengambil semua `*FieldError` dengan type switch pada `Unwrap() []error` untuk dijadikan JSON `{"errors": [...]}`. Topik berikutnya membahas ini lebih jauh.

### Pola 2: error dari `Close` di `defer`

Error dari `Close` saat menulis file sering diabaikan, padahal di situlah data di-flush ke disk. Dengan named return dan `errors.Join`, kedua error tidak ada yang hilang:

```go
func proses() (err error) {
    f := buka()
    defer func() { err = errors.Join(err, f.Close()) }()
    return tulis(f)
}
```

Jika `tulis` gagal dengan `tulis baris 3: format salah` dan `Close` gagal dengan `close laporan.csv: disk penuh`, hasilnya (sudah dijalankan):

```
"tulis baris 3: format salah\nclose laporan.csv: disk penuh"
```

Jika keduanya sukses, `errors.Join(nil, nil)` memberi `nil`.

### Kapan tidak memakai Join

- Untuk menambah konteks pada satu error, pakai `fmt.Errorf("...: %w", err)`, bukan `errors.Join(errors.New("konteks"), err)`. Join tidak dirancang untuk konteks: pesannya jadi dua baris.
- Pesan multi-baris bisa merusak format log yang berbasis baris. Untuk log terstruktur, iterasi anak-anaknya dan log sebagai array.

---

## 8. `%w` vs `%v`: wrapping adalah keputusan API

Begitu kamu menulis `%w`, pemanggilmu **bisa** dan **akan** menulis `errors.Is(err, X)` terhadap error di dalamnya. Error yang dibungkus menjadi bagian dari kontrak publik fungsimu, sama seperti tipe kembaliannya.

Contoh nyata di aplikasi web:

```go
// repository/user.go
func (r *Repo) ByEmail(ctx context.Context, email string) (*User, error) {
    err := r.db.QueryRowContext(ctx, q, email).Scan(&u.ID, &u.Name)
    if err != nil {
        return nil, fmt.Errorf("user by email: %w", err) // membocorkan sql.ErrNoRows
    }
    ...
}

// handler
if errors.Is(err, sql.ErrNoRows) { // handler kini bergantung pada database/sql
    http.Error(w, "not found", 404)
}
```

Masalahnya muncul saat repository pindah ke Redis, MongoDB, atau gRPC: tidak ada lagi `sql.ErrNoRows`, dan semua `errors.Is` di handler diam-diam berhenti bekerja (tidak ada compile error!). Ini disebut **bocornya detail implementasi**.

Pilihan yang lebih baik: **terjemahkan** di batas lapisan.

```go
var ErrUserNotFound = errors.New("user not found") // milik package domain/repository

if errors.Is(err, sql.ErrNoRows) {
    return nil, ErrUserNotFound
}
if err != nil {
    return nil, fmt.Errorf("user by email: %v", err) // pesan tetap ada untuk log
}
```

Panduan praktis:

| Situasi | Pilihan |
|---|---|
| Error dari package internal/milik sendiri yang memang ingin diperiksa pemanggil | `%w` |
| Sentinel/tipe yang didokumentasikan sebagai bagian API (`io.EOF`, `context.Canceled`) | `%w` |
| Error dari library pihak ketiga/driver yang tidak ingin kamu janjikan | terjemahkan ke error domain, atau `%v` |
| Batas API publik (library yang dipakai tim lain) | sangat selektif dengan `%w` |

Catatan: `%v` tidak menghapus informasi untuk manusia (pesan lengkap tetap ada di log), hanya menghapus informasi untuk **mesin** (`errors.Is`/`As`). Pengecualian penting: `context.Canceled` dan `context.DeadlineExceeded` hampir selalu layak dipertahankan dengan `%w`, karena middleware sering perlu membedakan "klien membatalkan" dari "server error".

---

## 9. Menambah konteks tanpa duplikasi

Bandingkan dua pembungkusan untuk error dari `os.Open("config.yaml")`:

```go
fmt.Errorf("open config.yaml: %w", err)
fmt.Errorf("muat config: %w", err)
```

Output:

```
open config.yaml: open config.yaml: no such file or directory
muat config: open config.yaml: no such file or directory
```

Error dari `os.Open` sudah menyebut operasi dan path-nya. Mengulanginya hanya membuat log berisik. **Aturan:** setiap lapisan menambahkan apa yang **diketahuinya tapi tidak diketahui lapisan di bawahnya**, biasanya nama operasi tingkat lebih tinggi dan ID bisnis.

```
handler:  "create order 981"            ← tahu ID order
service:  "reserve stock sku=KOPI-01"   ← tahu SKU
repo:     "update stock"                ← tahu operasinya
driver:   "pq: deadlock detected"
=> create order 981: reserve stock sku=KOPI-01: update stock: pq: deadlock detected
```

Konvensi gaya (dari Go Code Review Comments dan kode stdlib):

- **Huruf kecil**, tanpa titik di akhir. Pesan akan digabung dengan `: `.
- Hindari kata yang tidak menambah informasi: `"failed to ..."`, `"error: ..."`, `"error occurred"`. Semua yang ada di rantai sudah pasti tentang kegagalan.
- Jangan masukkan data sensitif (password, token, isi body) ke pesan. Pesan error sering berakhir di log dan kadang di response.
- Jangan membungkus jika tidak ada konteks baru. `return err` apa adanya itu sah.
- Jangan wrap sekaligus log di lapisan yang sama (dibahas di topik berikutnya).

---

## 10. Biaya dan performa

- `errors.New` di level package (sentinel) dialokasikan sekali saat init. Mengembalikannya gratis.
- `fmt.Errorf` mem-parsing format string dan mengalokasikan pesan plus struct pembungkus di setiap panggilan. Di jalur error itu wajar. Tapi jika "error" adalah bagian dari alur normal yang sangat sering (misalnya `io.EOF` di loop baca, atau "cache miss"), kembalikan sentinel tanpa bungkus.
- `errors.Is`/`As` berbiaya O(jumlah simpul di pohon), plus reflection di `errors.As`. Untuk rantai biasa (2–6 lapis) ini bukan bottleneck. `errors.AsType` menghindari reflection untuk pengecekan tipe.
- `Error()` pada `wrapError` hanya mengembalikan string yang sudah disimpan, jadi memanggilnya berulang kali murah. Kebalikannya, tipe kustom yang membangun string di `Error()` akan mengalokasi setiap kali dipanggil.

---

## 11. Checklist best practice

1. **Cek dengan `errors.Is`/`errors.As`**, jangan `==` atau type assertion langsung (kecuali kamu tahu error itu tidak pernah dibungkus, misalnya `io.EOF` dari `Read` sesuai kontraknya).
2. **Bungkus dengan konteks yang belum ada**, huruf kecil, tanpa "failed to".
3. **Jangan `fmt.Errorf("...: %w", nil)`**. Cek `err != nil` dulu.
4. **`%w` adalah janji API.** Terjemahkan error driver/pihak ketiga di batas lapisan.
5. **Kembalikan `nil` secara literal** untuk sukses, hindari typed nil.
6. **Tipe error kustom:** comparable, `Error()` tidak panic, sediakan `Unwrap()` jika membawa penyebab, receiver konsisten.
7. **Method `Is`/`As` dangkal**, jangan memanggil `Unwrap` di dalamnya.
8. **`errors.Join`** untuk banyak error setara (validasi, cleanup), bukan untuk konteks.
9. **Jangan menulis loop `errors.Unwrap` sendiri** untuk mencari error: ia berhenti di simpul multi-error.
10. **Jalankan `go vet`**: ia menangkap `%w` yang salah dan target `errors.As` yang bukan pointer.

---

## Ringkasan

- Error di Go adalah nilai dengan interface `Error() string`. Typed nil membuat `err != nil` padahal "isinya" nil.
- `fmt.Errorf` dengan satu `%w` menghasilkan `Unwrap() error`. Dengan beberapa `%w` menghasilkan `Unwrap() []error`. Tanpa `%w`, hubungan ke error asal putus.
- `errors.Is` menelusuri pohon secara depth-first pre-order, membandingkan dengan `==` (jika target comparable) dan method `Is`. `errors.As` mencari simpul pertama yang tipenya cocok, atau method `As`. Go 1.26 menambah `errors.AsType`.
- `errors.Unwrap` hanya membuka `Unwrap() error`, jadi berhenti di `errors.Join`.
- `errors.Join` membuang nil, mengembalikan nil jika semua nil, dan menggabungkan pesan dengan newline. Cocok untuk validasi dan error `Close` di defer.
- `%w` menjadikan error dalam bagian dari API. Terjemahkan error detail implementasi (misalnya `sql.ErrNoRows`) menjadi error domain di batas lapisan.
- Setiap lapisan menambah konteks yang belum ada, tanpa mengulang informasi dari lapisan bawah.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

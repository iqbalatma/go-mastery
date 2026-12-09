# Interview: Interface dari Dalam: itab, Dynamic Dispatch & nil Interface

Pertanyaan "kenapa `err != nil` padahal saya return nil?" adalah salah satu pertanyaan interview Go paling populer. Junior diharapkan tahu jawabannya. Senior diharapkan bisa menggambar isi interface di memori, menjelaskan itab, biaya dispatch dan boxing, serta kapan type assertion bisa panic. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Bagaimana nilai interface direpresentasikan di memori?

<details><summary>Lihat jawaban</summary>

Dua word (16 byte di 64-bit):

- **`eface`** untuk `any`/`interface{}`: `{_type *_type, data unsafe.Pointer}`.
- **`iface`** untuk interface bermethod: `{tab *itab, data unsafe.Pointer}`. `itab` berisi pointer ke descriptor interface, descriptor tipe konkret, hash tipe, dan array alamat method (`Fun`).

`data` selalu pointer. Nilai berbentuk pointer disimpan langsung, nilai lain dibox (sering alokasi heap).

Poin plus: sebutkan bahwa interface nil berarti kedua word nol, dan itulah dasar bug "typed nil".

</details>

### Apa itu itab, dan kapan ia dibuat?

<details><summary>Lihat jawaban</summary>

itab adalah struktur runtime untuk satu pasangan (interface, tipe konkret): `{Inter, Type, Hash, Fun[]}`. `Fun` berisi alamat method tipe konkret sesuai urutan method interface, sehingga pemanggilan method cukup `tab.Fun[i]`.

- Jika compiler tahu kedua tipe (assignment biasa `var r io.Reader = f`), itab dibuat **statis** saat compile.
- Jika baru diketahui saat runtime (assertion ke interface `r.(io.Writer)`), runtime memanggil `getitab`, yang mencari di cache global `itabTable` dan membangun itab baru jika belum ada (mencocokkan daftar method yang sudah terurut). Hasil negatif juga di-cache. Selain itu ada cache per lokasi kode untuk assertion dan type switch.

</details>

### Kenapa fungsi ini mengembalikan error non-nil saat sukses?

```go
func load() error {
    var err *LoadError
    if bad { err = &LoadError{} }
    return err
}
```

<details><summary>Lihat jawaban</summary>

Saat `err` (bertipe `*LoadError`, bernilai nil) dikonversi ke `error`, interface-nya berisi `tab` = itab `(error, *LoadError)` dan `data = nil`. Interface hanya `== nil` jika **tipe dinamisnya** kosong, jadi hasilnya non-nil.

Perbaikan: jalur sukses menulis `return nil` literal; fungsi mengembalikan tipe `error`, bukan `*LoadError`; bandingkan dengan nil selagi nilainya masih bertipe konkret. Gejala khasnya di log: `error: <nil>`.

Poin plus: jelaskan kenapa Go tidak "memperbaikinya": interface berisi pointer nil sah dan bisa dipakai untuk memanggil method yang menangani receiver nil.

</details>

### Berapa biaya memanggil method lewat interface dibanding langsung?

<details><summary>Lihat jawaban</summary>

Pemanggilan dinamis = load `itab`, load `Fun[i]`, lalu indirect call. Dengan branch prediction yang baik, selisihnya biasanya hanya sekitar satu nanodetik atau kurang.

Biaya yang lebih besar: (1) **tidak bisa di-inline**, sehingga optimasi turunan hilang; (2) argumen dan receiver cenderung **escape ke heap**; (3) **boxing** saat nilai non-pointer dimasukkan ke interface. Compiler bisa melakukan devirtualization jika tipe dinamis bisa dibuktikan, dan PGO bisa men-devirtualize call site yang panas.

Jawaban senior: "Di aplikasi web, biaya ini hampir selalu tidak relevan dibanding I/O. Saya hanya mengoptimasi setelah profil menunjukkan hot spot."

</details>

### Kapan memasukkan nilai ke interface mengalokasi memori?

<details><summary>Lihat jawaban</summary>

Ketika nilainya tidak berbentuk pointer dan tidak termasuk optimasi khusus. Runtime (`convT64`, `convTstring`, `convT`, ...) memanggil `mallocgc` lalu menyalin nilainya.

Tidak mengalokasi: pointer, map, chan, func (disimpan langsung di word `data`), integer 0–255 (`staticuint64s`), nilai zero tertentu, dan konstanta (dibox saat compile). Contoh pengukuran di Go 1.26: `int` ≥ 256 → 1 alokasi 8 byte; `string` → 1 alokasi 16 byte (header string).

Ini alasan logger seperti `slog` dan `zap` menyediakan API field bertipe untuk menghindari `...any`.

</details>

### Kenapa `T` tidak memenuhi interface yang method-nya didefinisikan dengan receiver `*T`?

<details><summary>Lihat jawaban</summary>

Method set `T` hanya berisi method receiver `T`; method set `*T` berisi keduanya. Alasannya, nilai di dalam interface adalah **salinan** dan **tidak addressable**. Jika method `*T` boleh dipanggil lewat interface berisi `T`, method itu akan memodifikasi salinan tersembunyi, bukan nilai asli pemanggil. Go menolaknya saat compile.

Pemanggilan langsung `t.M()` pada variabel tetap boleh karena variabel addressable (compiler menulis `(&t).M()`).

</details>

### Apa beda type assertion ke tipe konkret dan ke interface?

<details><summary>Lihat jawaban</summary>

- **Ke konkret** (`v.(*User)`): bandingkan pointer descriptor tipe di interface dengan descriptor `*User`. Satu perbandingan, sangat murah.
- **Ke interface** (`v.(io.WriterTo)`): perlu memastikan tipe dinamis punya semua method, lewat `getitab` + cache, lalu membangun `iface` baru dengan itab yang sesuai.

Keduanya panic tanpa comma-ok jika gagal (`interface conversion: ...`). Assertion pada interface nil selalu gagal.

</details>

### Kapan `==` pada interface bisa panic?

<details><summary>Lihat jawaban</summary>

Saat kedua operand punya tipe dinamis **identik** yang tidak comparable (slice, map, func, atau struct/array yang mengandung nilai seperti itu, termasuk lewat field interface). Pesannya `runtime error: comparing uncomparable type []int`. Jika tipe dinamis berbeda, hasilnya langsung `false` tanpa panic.

Hal serupa terjadi pada key map bertipe interface: `hash of unhashable type`. Ini muncul di cache generik `map[any]V`, deduplikasi event, atau `errors.Is` dengan error struct berisi slice. Mitigasi: key konkret, validasi `reflect.ValueOf(v).Comparable()`, atau recover di batas yang tepat.

</details>

### Apa gunanya `var _ io.Writer = (*Buffer)(nil)`?

<details><summary>Lihat jawaban</summary>

Compile-time assertion bahwa `*Buffer` memenuhi `io.Writer`. Karena pemenuhan interface implisit, perubahan signature method bisa diam-diam memutus hubungan itu. Baris ini membuat build gagal tepat di lokasinya. `var _` tidak membuat nama, dan `(*Buffer)(nil)` tidak mengalokasi apa pun, jadi biaya runtime-nya nol.

</details>

---

## Tebak Output

### Soal 1

```go
type MyErr struct{}
func (*MyErr) Error() string { return "my" }

func do(fail bool) *MyErr {
    if fail { return &MyErr{} }
    return nil
}

func run() error { return do(false) }

func main() {
    err := run()
    fmt.Println(err == nil, err != nil)
}
```

<details><summary>Lihat jawaban</summary>

`false true`

`do` mengembalikan `*MyErr` nil. `run` mengonversinya ke `error`, sehingga interface berisi tipe `*MyErr` dengan nilai nil. Bentuk ini lebih licik dari contoh klasik karena tidak ada variabel `var err *MyErr` yang mencurigakan.

</details>

### Soal 2

```go
type Point struct{ X int }
func (p Point) String() string { return fmt.Sprint("P", p.X) }

func main() {
    p := Point{1}
    var s fmt.Stringer = p
    var s2 fmt.Stringer = &p
    p.X = 2
    fmt.Println(s, s2)
}
```

<details><summary>Lihat jawaban</summary>

`P1 P2`

`s` menyimpan **salinan** `p` saat assignment. `s2` menyimpan pointer ke `p`, dan `*Point` juga memenuhi `fmt.Stringer` (method set `*T` mencakup method receiver `T`), sehingga `String()` dipanggil pada nilai terbaru.

</details>

### Soal 3

```go
type NotFound struct{}
func (*NotFound) Error() string { return "nf" }

func main() {
    var nf *NotFound
    var e error = nf
    switch e.(type) {
    case nil:
        fmt.Println("nil")
    case *NotFound:
        fmt.Println("*NotFound")
    }
}
```

<details><summary>Lihat jawaban</summary>

`*NotFound`

`case nil` hanya cocok untuk interface yang tipe dinamisnya kosong. Di sini tipe dinamisnya `*NotFound`.

</details>

### Soal 4

```go
var a, b any = 1, 1.0
var c, d any = "x", "x"
fmt.Println(a == b, c == d)
```

<details><summary>Lihat jawaban</summary>

`false true`

Konstanta `1` menjadi `int`, sedangkan `1.0` menjadi `float64`. Tipe dinamis berbeda, jadi tidak sama, walaupun "nilainya" sama secara matematis.

</details>

### Soal 5

```go
defer func() { fmt.Println("recovered:", recover()) }()
set := map[any]bool{}
set["a"] = true
set[1] = true
set[[]string{"b"}] = true
fmt.Println(len(set))
```

<details><summary>Lihat jawaban</summary>

```
recovered: runtime error: hash of unhashable type []string
```

Kode lolos compile karena key bertipe `any`. Saat runtime, `[]string` tidak bisa di-hash, jadi panic sebelum `len(set)` dicetak.

</details>

---

## Live Coding

### Kumpulkan beberapa error validasi menjadi satu `error`. Jika tidak ada yang gagal, hasilnya harus `nil` yang sungguhan.

<details><summary>Lihat jawaban</summary>

```go
type FieldError struct{ Field, Msg string }

func (e *FieldError) Error() string { return e.Field + ": " + e.Msg }

type Errors []*FieldError

func (es Errors) Error() string {
    parts := make([]string, len(es))
    for i, e := range es {
        parts[i] = e.Error()
    }
    return strings.Join(parts, "; ")
}

// Err mengubah Errors menjadi error dengan aman.
func (es Errors) Err() error {
    if len(es) == 0 {
        return nil // BUKAN `return es`: slice nil bertipe Errors tetap error non-nil
    }
    return es
}

func ValidateUser(u User) error {
    var errs Errors
    if u.Name == "" {
        errs = append(errs, &FieldError{"name", "required"})
    }
    if !strings.Contains(u.Email, "@") {
        errs = append(errs, &FieldError{"email", "invalid"})
    }
    return errs.Err()
}
```

Yang dicari interviewer:

- Sadar bahwa `return errs` dengan `errs` nil tetap menghasilkan error non-nil.
- Fungsi publik mengembalikan `error`, bukan `Errors`.
- Bonus: menyebut `errors.Join` (Go 1.20+) yang sudah mengembalikan nil jika semua input nil, dan menambahkan method `Unwrap() []error` supaya `errors.As` bekerja.

</details>

### Tulis fungsi yang menutup sebuah nilai jika (dan hanya jika) ia memenuhi `io.Closer`, dan memanggil `Flush()` dulu jika tersedia.

<details><summary>Lihat jawaban</summary>

```go
type flusher interface{ Flush() error }

func Shutdown(v any) error {
    var errs []error
    if f, ok := v.(flusher); ok {
        errs = append(errs, f.Flush())
    }
    if c, ok := v.(io.Closer); ok {
        errs = append(errs, c.Close())
    }
    return errors.Join(errs...) // nil jika semua nil
}
```

Yang dicari interviewer:

- Type assertion ke interface dengan comma-ok, tanpa panic.
- Interface kecil yang didefinisikan di tempat pemakaian (`flusher` tidak perlu diekspor).
- Tidak ada `return err` dengan variabel bertipe konkret.
- Bonus: sebutkan biaya assertion ke interface (lookup itab, di-cache) dan bahwa pola "upgrade via optional interface" ini dipakai stdlib (`io.Copy` dengan `WriterTo`/`ReaderFrom`, `http.Flusher`).

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Gambar dua kotak.** Saat ditanya soal nil interface, gambar `[tab | data]` dan tunjukkan bagian mana yang nil. Ini langsung membuktikan pemahaman, bukan hafalan.
- **Kaitkan ke bug nyata.** "Handler kami pernah mengembalikan 500 untuk request sukses karena helper validasi mengembalikan `*ValidationError`" jauh lebih meyakinkan daripada definisi.
- **Proporsional soal performa.** Tahu bahwa dispatch itu murah, boxing kadang mahal, dan semua itu tidak relevan dibanding I/O sampai profiler berkata lain.

**Red flag yang harus dihindari:**

- Mengatakan "interface itu pointer". Interface adalah nilai dua word; ia **berisi** pointer.
- Memakai type assertion satu nilai (`v.(T)`) pada input yang tidak dikontrol.
- Mengembalikan `*MyError` dari fungsi publik.
- Menyarankan `reflect` untuk mengecek nil sebagai solusi utama bug typed nil. Itu menambal gejala; perbaikannya ada di sisi yang mengembalikan error.
- Tidak tahu bahwa `==` pada `any` bisa panic.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari struktur: "Interface itu dua word: tipe (atau itab) dan pointer data."
2. Turunkan aturannya: "Nil hanya jika word tipe kosong. Assertion ke konkret membandingkan word tipe; ke interface mencari itab."
3. Tunjukkan konsekuensi lewat contoh kecil, lalu pencegahannya (`return nil`, comma-ok, `var _ I = (*T)(nil)`).
4. Tutup dengan trade-off: "Interface memberi decoupling dengan biaya kecil: dispatch tidak langsung dan kadang alokasi. Di hot path, saya ukur dulu."

**Pertanyaan balik yang bagus:** "Apakah tim memakai linter seperti `nilnil` atau `nilerr` di CI untuk menangkap masalah nil interface?" Pertanyaan ini menunjukkan kamu memikirkan pencegahan di level tim.

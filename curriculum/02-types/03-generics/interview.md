# Interview: Generics: Constraint, Type Set & Kapan Tidak Memakainya

Generics di Go masih relatif baru, sehingga interviewer sering memakainya untuk membedakan kandidat yang benar-benar paham bahasa dari yang hanya mengikuti tren. Pertanyaan yang umum: sintaks dan constraint, perbedaan dengan interface, batasan (method tanpa type parameter), dan implementasinya (GC shape stenciling). Jawaban terbaik hampir selalu menyertakan "kapan **tidak** memakainya". Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda generics dan interface? Kapan memakai masing-masing?

<details><summary>Lihat jawaban</summary>

- **Generics**: satu implementasi untuk banyak tipe. Tipe ditentukan saat compile, tanpa boxing. Cocok untuk algoritma dan struktur data yang logikanya identik untuk semua tipe (`Filter`, `Set[T]`, `Cache[K, V]`).
- **Interface**: banyak implementasi di balik satu kontrak. Tipe dinamis dipilih saat runtime. Cocok ketika perilakunya berbeda per tipe (`Notifier` lewat email/SMS, `io.Reader` dari file/jaringan).

Ringkasnya: "logika sama, tipe berbeda → generics; perilaku berbeda → interface". Tanda salah pilih: type switch pada `T` di dalam fungsi generik.

</details>

### Apa itu type set? Apa arti `~int`?

<details><summary>Lihat jawaban</summary>

Sejak Go 1.18, interface mendefinisikan type set: himpunan tipe yang memenuhinya. `interface{ String() string }` = semua tipe dengan method itu; `interface{ int | string }` = tepat `{int, string}`; baris-baris dalam interface adalah irisan.

`~int` berarti semua tipe yang **underlying type**-nya `int`, termasuk `type UserID int`. Tanpa `~`, `UserID` tidak memenuhi constraint `int`. Constraint di stdlib (`cmp.Ordered`) memakai `~` untuk semua anggotanya.

</details>

### Kenapa `var n Number` (dengan `Number interface{ ~int | ~float64 }`) tidak bisa dikompilasi?

<details><summary>Lihat jawaban</summary>

Interface yang berisi union atau `~T` hanya boleh dipakai sebagai constraint (`cannot use type Number outside a type constraint`). Nilai interface biasa bekerja lewat method dispatch saat runtime, sedangkan `Number` tidak punya method; operasi seperti `+` hanya bisa diselesaikan saat compile ketika tipe konkretnya diketahui.

</details>

### Kenapa method tidak boleh punya type parameter sendiri?

<details><summary>Lihat jawaban</summary>

Method dipakai untuk memenuhi interface, dan pemanggilan lewat interface terjadi saat runtime lewat itab. Jika `func (b Box[T]) Map[U any](...)` diizinkan, runtime harus bisa membuat instansiasi `Map[U]` untuk `U` yang baru diketahui saat runtime (misalnya lewat type assertion ke interface yang berisi `Map`). Tanpa JIT, itu tidak mungkin. Solusinya fungsi top-level: `func MapBox[T, U any](b Box[T], f func(T) U) Box[U]`. Inilah alasan API fluent ala JavaScript tidak bisa dibuat secara umum di Go.

</details>

### Bagaimana Go mengimplementasikan generics?

<details><summary>Lihat jawaban</summary>

**GC shape stenciling + dictionaries.** Compiler membuat satu salinan kode untuk setiap **GC shape** (representasi memori: ukuran, alignment, posisi pointer), bukan untuk setiap tipe. Tipe dengan underlying type sama berbagi shape, dan semua pointer berbagi satu shape (`go.shape.*uint8`). Informasi tipe yang sebenarnya dioper lewat **dictionary** tersembunyi.

Jalan tengah ini menjaga binary dan waktu compile tetap kecil (dibanding full monomorfisasi C++/Rust), dengan performa yang baik untuk operasi bawaan pada tipe non-pointer. Pemanggilan method lewat type parameter tetap indirect call lewat dictionary.

</details>

### Apakah kode generik selalu lebih cepat dari kode berbasis interface?

<details><summary>Lihat jawaban</summary>

Tidak. Keuntungan pasti: tidak ada **boxing**, sehingga `[]int` tetap padat dan tanpa alokasi, sedangkan `[]any` butuh 16 byte per elemen plus alokasi. Operasi `+`, `<`, `==` pada shape non-pointer praktis secepat kode biasa.

Tapi pemanggilan method lewat `T` (terutama untuk tipe pointer yang berbagi satu shape) adalah indirect call lewat dictionary, sama seperti interface, dan tidak di-inline. Hasil benchmark bisa berbeda per kasus. Jawaban senior: "Saya memilih generics untuk type safety dan menghindari boxing, bukan karena asumsi performa. Kalau performa penting, saya ukur."

</details>

### Apa yang berubah pada `comparable` di Go 1.20, dan apa risikonya?

<details><summary>Lihat jawaban</summary>

Sejak 1.20, tipe interface (`any`, `error`) memenuhi `comparable`, supaya `Set[any]` atau `map[K]V` generik dengan key interface bisa ditulis. Risikonya, `==` di kode generik bisa **panic saat runtime** jika type argument-nya interface yang berisi nilai tidak comparable (`comparing uncomparable type []int`). Jadi `comparable` tidak menjamin bebas panic.

</details>

### Kapan inferensi tipe gagal, dan apa yang kamu lakukan?

<details><summary>Lihat jawaban</summary>

Ketika type parameter tidak muncul di argumen (`Zero[T any]() T`, constructor `New[T]()`), ketika konstanta untyped tidak cocok dengan tipe yang disimpulkan (`Max(x, 2.5)` dengan `x int`), atau ketika tipe hanya muncul di hasil. Solusinya menulis type argument secara eksplisit, sebagian dari depan (`Convert[int64](xs)`). Karena itu, type parameter yang tidak bisa disimpulkan sebaiknya diletakkan paling depan. Sejak 1.21, inferensi juga bekerja dari tipe tujuan, misalnya `slices.SortFunc(xs, cmp.Compare)`.

</details>

---

## Tebak Output

### Soal 1

```go
func Max[T cmp.Ordered](a, b T) T {
    if a > b {
        return a
    }
    return b
}

fmt.Printf("%v %T\n", Max(1, 2.5), Max(1, 2.5))
```

<details><summary>Lihat jawaban</summary>

`2.5 float64`

Kedua argumen adalah konstanta untyped. Go memilih tipe default yang bisa menampung keduanya (`float64`), lalu `1` dikonversi menjadi `1.0`. Kalau salah satu argumen variabel `int`, kode ini tidak bisa dikompilasi.

</details>

### Soal 2

```go
type Stack[T any] struct{ items []T }
type Set[T comparable] = map[T]struct{}
type Bag[T comparable] map[T]int

fmt.Printf("%T | %T\n", Stack[int]{}, Stack[string]{})
fmt.Printf("%T | %T\n", Set[string]{}, Bag[string]{})
```

<details><summary>Lihat jawaban</summary>

```
main.Stack[int] | main.Stack[string]
map[string]struct {} | main.Bag[string]
```

Setiap instansiasi tipe generik adalah tipe berbeda. `Set` adalah **alias** generik (Go 1.24), jadi identitasnya sama persis dengan `map[string]struct{}`. `Bag` adalah tipe bernama baru.

</details>

### Soal 3

```go
func Pertama[T any](xs []T) T {
    var zero T
    if len(xs) == 0 {
        return zero
    }
    return xs[0]
}

fmt.Println(Pertama([]*User{}) == nil, Pertama([]string{}) == "", Pertama([]int{}))
```

<details><summary>Lihat jawaban</summary>

`true true 0`

`var zero T` adalah zero value untuk tipe apa pun: `nil` untuk pointer, `""` untuk string, `0` untuk int. Inilah alasan fungsi seperti ini sebaiknya mengembalikan `(T, bool)`: pemanggil tidak bisa membedakan "kosong" dari elemen pertama yang kebetulan bernilai 0.

</details>

### Soal 4

```go
type Rupiah int64

func Sum[T ~int64](xs []T) T {
    var t T
    for _, x := range xs {
        t += x
    }
    return t
}

r := Sum([]Rupiah{100, 250})
fmt.Printf("%v %T\n", r, r)
```

<details><summary>Lihat jawaban</summary>

`350 main.Rupiah`

`~int64` menerima `Rupiah`, dan `T` disimpulkan sebagai `Rupiah` (bukan `int64`), sehingga hasilnya juga `Rupiah`. Method milik `Rupiah` (misalnya `String()` untuk format "Rp350") tetap tersedia pada hasilnya.

</details>

### Soal 5

```go
func Eq[T comparable](a, b T) bool { return a == b }

func main() {
    defer func() { fmt.Println("recover:", recover()) }()
    var a, b any = []int{1}, []int{1}
    fmt.Println(Eq(1, 1))
    fmt.Println(Eq(a, b))
}
```

<details><summary>Lihat jawaban</summary>

```
true
recover: runtime error: comparing uncomparable type []int
```

Sejak Go 1.20, `any` memenuhi `comparable`, jadi kode lolos compile. `==` pada interface tetap bisa panic saat runtime.

</details>

---

## Live Coding

### Tulis `Map`, `Filter`, dan `Reduce` generik. Lalu jelaskan kenapa tidak bisa ditulis sebagai method `xs.Map(f).Filter(g)`.

<details><summary>Lihat jawaban</summary>

```go
func Map[T, U any](xs []T, f func(T) U) []U {
    out := make([]U, len(xs))
    for i, x := range xs {
        out[i] = f(x)
    }
    return out
}

func Filter[T any](xs []T, keep func(T) bool) []T {
    var out []T
    for _, x := range xs {
        if keep(x) {
            out = append(out, x)
        }
    }
    return out
}

func Reduce[T, A any](xs []T, init A, f func(A, T) A) A {
    acc := init
    for _, x := range xs {
        acc = f(acc, x)
    }
    return acc
}

// total harga produk aktif
total := Reduce(
    Filter(products, func(p Product) bool { return p.Active }),
    0,
    func(sum int, p Product) int { return sum + p.Price },
)
```

Yang dicari interviewer:

- Pre-alokasi di `Map` (panjang hasil diketahui).
- Penjelasan bahwa `Map` sebagai method butuh type parameter `U` milik method, yang dilarang Go.
- Bonus: menyebut bahwa sejak Go 1.23 komposisi seperti ini bisa dibuat lazy dengan iterator (`iter.Seq`), tanpa slice perantara, dan bahwa loop biasa sering lebih mudah dibaca untuk kasus sederhana.

</details>

### Implementasikan `Result[T]` untuk mengumpulkan hasil pekerjaan paralel, lalu fungsi `ParallelMap` dengan batas concurrency.

<details><summary>Lihat jawaban</summary>

```go
type Result[T any] struct {
    Val T
    Err error
}

func ParallelMap[T, U any](ctx context.Context, xs []T, limit int, f func(context.Context, T) (U, error)) []Result[U] {
    out := make([]Result[U], len(xs))
    sem := make(chan struct{}, limit)
    var wg sync.WaitGroup
    for i, x := range xs {
        wg.Add(1)
        go func() {
            defer wg.Done()
            select {
            case sem <- struct{}{}:
                defer func() { <-sem }()
            case <-ctx.Done():
                out[i] = Result[U]{Err: ctx.Err()}
                return
            }
            v, err := f(ctx, x)
            out[i] = Result[U]{Val: v, Err: err} // index berbeda → aman tanpa lock
        }()
    }
    wg.Wait()
    return out
}
```

Yang dicari interviewer:

- Tipe generik untuk hasil, tanpa `interface{}`.
- Semaphore berbasis channel untuk membatasi concurrency, dan menghormati `ctx`.
- Menulis ke index berbeda dari slice yang sudah dialokasikan (aman tanpa mutex).
- Bonus: menyebut `errgroup.Group.SetLimit` sebagai alternatif siap pakai bila cukup dengan error pertama.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Pertimbangan, bukan antusiasme.** Kandidat yang langsung membuat `Repository[T]` generik untuk semua entitas sering kesulitan saat ditanya "bagaimana kalau query `Order` berbeda dari `User`?". Tunjukkan bahwa kamu tahu kapan berhenti.
- **Pengetahuan stdlib.** Sebut `slices`, `maps`, `cmp`, `sync.OnceValue`, `atomic.Pointer[T]` sebagai contoh generics yang baik.
- **Pemahaman implementasi secukupnya.** "GC shape stenciling + dictionary, pointer berbagi satu shape, method lewat dictionary itu indirect" sudah lebih dari cukup untuk kebanyakan posisi.

**Red flag yang harus dihindari:**

- Menyebut generics Go sama dengan C++ templates (tidak ada specialization, tidak ada full monomorfisasi).
- Memakai `any` sebagai constraint lalu melakukan type switch di dalamnya.
- Mengklaim generics "pasti lebih cepat" dari interface.
- Tidak tahu `~` dan bingung kenapa `type UserID int64` ditolak.
- Mencoba menulis method dengan type parameter.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari masalah: "Tanpa generics, pilihannya duplikasi atau `interface{}` dengan boxing dan type assertion."
2. Jelaskan alat: type parameter, constraint sebagai type set, `~`, inferensi.
3. Sebut batasan dan alasannya: tidak ada method dengan type parameter karena dispatch interface terjadi saat runtime.
4. Tutup dengan kriteria: "Saya pakai generics untuk container dan algoritma yang identik untuk banyak tipe; interface untuk perilaku yang berbeda."

**Pertanyaan balik yang bagus:** "Apakah tim punya pedoman kapan boleh memakai generics di kode bisnis, atau dibatasi untuk package utilitas?" Ini menunjukkan kamu memikirkan keterbacaan kode untuk seluruh tim.

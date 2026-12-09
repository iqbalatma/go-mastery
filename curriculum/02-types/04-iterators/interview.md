# Interview: Iterator: range-over-func, iter.Seq & Pull

Iterator adalah fitur Go yang paling baru di topik ini (Go 1.23), jadi pertanyaannya sering menguji apakah kamu mengikuti perkembangan bahasa: bentuk `iter.Seq`, kontrak `yield`, perbedaan push dan pull, serta penerapannya untuk data besar atau berhalaman. Kandidat senior diharapkan bisa membahas resource cleanup, error handling, dan biaya `iter.Pull`. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa itu `iter.Seq` dan bagaimana `for range` atas fungsi bekerja?

<details><summary>Lihat jawaban</summary>

`iter.Seq[V]` adalah `func(yield func(V) bool)`. Compiler menulis ulang `for v := range seq { body }` menjadi `seq(func(v V) bool { body; return true })`: body loop menjadi closure `yield`. `break` atau `return` di body membuat `yield` mengembalikan `false`; `continue` mengembalikan `true`.

Compiler juga menjaga semantik `return`, `defer`, `goto`, dan label seolah-olah ini loop biasa: `return` di body keluar dari fungsi luar, dan `defer` di body terdaftar pada fungsi luar. Semuanya berjalan di goroutine yang sama, tanpa channel.

</details>

### Apa kontrak yang harus dipatuhi sebuah iterator?

<details><summary>Lihat jawaban</summary>

1. Setelah `yield` mengembalikan `false`, iterator harus berhenti dan tidak memanggil `yield` lagi.
2. Jangan memanggil `yield` setelah iterator selesai (misalnya dari goroutine yang tersisa).
3. Jangan `recover` panic dari body loop lalu melanjutkan.
4. Jangan memanggil `yield` dari beberapa goroutine bersamaan.

Pelanggaran 1–3 dideteksi runtime dengan panic, misalnya `range function continued iteration after function for loop body returned false`. Resource dibersihkan dengan `defer` di dalam iterator, yang tetap berjalan saat `break` maupun saat body panic.

</details>

### Apa beda push iterator dan pull iterator? Kapan butuh `iter.Pull`?

<details><summary>Lihat jawaban</summary>

- **Push** (`iter.Seq`): iterator mengendalikan loop dan *mendorong* nilai ke body lewat `yield`. Murah, satu goroutine, cocok untuk hampir semua kasus.
- **Pull** (`next()`/`stop()` dari `iter.Pull`): pemakai *menarik* nilai kapan saja. Dibutuhkan saat harus membaca beberapa iterator berselang-seling (zip, merge), atau saat kontrol aliran tidak bisa dinyatakan dengan satu `for range` (parser, state machine).

`iter.Pull` memakai coroutine runtime: lebih mahal (dalam benchmark Go 1.26 di Apple M4, ~38 ns per elemen vs ~1,3 ns untuk push), dan `stop()` wajib dipanggil jika berhenti sebelum habis. `next`/`stop` tidak boleh dipanggil dari banyak goroutine bersamaan.

</details>

### Kenapa iterator lebih baik daripada channel + goroutine untuk menghasilkan rangkaian nilai?

<details><summary>Lihat jawaban</summary>

Pola lama `func Items() <-chan T` punya tiga masalah: (1) setiap nilai melewati channel dan scheduler, jauh lebih lambat; (2) jika pemakai berhenti di tengah, goroutine produsen tertahan selamanya di `ch <- v` (goroutine leak), kecuali ditambah `context` atau channel `done`; (3) error dan cleanup sulit disampaikan.

Push iterator berjalan di goroutine yang sama, `break` langsung menghentikan produsen, dan cleanup cukup `defer`. Channel tetap tepat jika produsen memang harus berjalan **paralel** dengan konsumen.

</details>

### Bagaimana kamu menangani error di iterator yang membaca dari database atau API?

<details><summary>Lihat jawaban</summary>

Pola yang umum: `iter.Seq2[T, error]`. Saat error, iterator memanggil `yield(zero, err)` **sekali** lalu berhenti. Pemakai memeriksa `err` di setiap iterasi, sehingga error tidak bisa terlewat diam-diam.

Alternatifnya iterator `iter.Seq[T]` plus method `Err()` seperti `bufio.Scanner`, berguna jika ingin langsung dioper ke `slices.Collect`, tapi pemakai bisa lupa memanggil `Err()`.

Untuk I/O, hormati `context.Context`: oper `ctx` ke query/HTTP dan cek `ctx.Err()` di antara halaman.

</details>

### Apa yang harus diperhatikan saat membungkus `sql.Rows` menjadi iterator?

<details><summary>Lihat jawaban</summary>

- Jalankan query **di dalam** closure, sehingga iterator lazy (tidak ada query sebelum di-range) dan bisa dipakai ulang.
- `defer rows.Close()` tepat setelah query sukses. Tanpa ini, `break` dari pemakai membuat koneksi tertahan, dan pool koneksi habis setelah beberapa request.
- Periksa error `Scan` dan `rows.Err()` setelah loop, kirim lewat `yield(zero, err)`.
- Untuk data besar, pertimbangkan keyset pagination di dalam iterator supaya setiap query singkat.

</details>

### Apa yang dimaksud iterator "lazy", dan kenapa penting untuk adapter seperti `Take`?

<details><summary>Lihat jawaban</summary>

Lazy berarti nilai baru dihitung saat diminta. Pipeline `Take(Map(Filter(src)))` tidak membuat slice perantara; setiap lapisan meminta satu nilai dari lapisan di bawahnya. Ini memungkinkan sumber tak hingga dan mencegah kerja yang tidak perlu.

`Take(src, n)` harus berhenti **setelah** mengirim elemen ke-n, bukan saat menerima elemen ke-(n+1). Kalau tidak, ia menarik satu elemen ekstra dari sumber, yang pada sumber berupa API berhalaman bisa berarti satu request HTTP sia-sia.

</details>

### Iterator mana di stdlib yang sering kamu pakai?

<details><summary>Lihat jawaban</summary>

`slices.All`, `slices.Values`, `slices.Backward`, `slices.Chunk`, `slices.Collect`, `slices.Sorted`, `maps.Keys`, `maps.Values`, `maps.All`, `maps.Collect`, dan sejak Go 1.24 `strings.Lines`, `strings.SplitSeq`, `strings.FieldsSeq` (serta versi `bytes`). Contoh paling umum: `slices.Sorted(maps.Keys(m))` untuk key map yang terurut.

Poin plus: menyebut bahwa stdlib belum menyediakan `Filter`/`Map`/`Take` generik, dan loop biasa sering lebih jelas untuk kasus sederhana.

</details>

---

## Tebak Output

### Soal 1

```go
func Gen(yield func(int) bool) {
    for i := range 5 {
        fmt.Println("gen", i)
        if !yield(i) {
            fmt.Println("stop")
            return
        }
    }
}

func main() {
    for v := range Gen {
        if v == 1 {
            break
        }
    }
}
```

<details><summary>Lihat jawaban</summary>

```
gen 0
gen 1
stop
```

`break` saat `v == 1` membuat `yield(1)` mengembalikan `false`. Iterator mencetak `stop` lalu berhenti. Elemen 2–4 tidak pernah dihasilkan.

</details>

### Soal 2

```go
func Tiga(yield func(int) bool) {
    defer fmt.Println("iterator selesai")
    for i := range 3 {
        if !yield(i) {
            return
        }
    }
}

func cari() int {
    defer fmt.Println("defer fungsi cari")
    for v := range Tiga {
        defer fmt.Println("defer dari body, v =", v)
        if v == 1 {
            return v * 100
        }
    }
    return -1
}

func main() { fmt.Println("hasil", cari()) }
```

<details><summary>Lihat jawaban</summary>

```
iterator selesai
defer dari body, v = 1
defer dari body, v = 0
defer fungsi cari
hasil 100
```

`return` di body membuat `yield` mengembalikan `false`, iterator keluar dan defer-nya berjalan lebih dulu. `defer` di body loop terdaftar pada `cari` (bukan pada closure), jadi berjalan saat `cari` selesai, dalam urutan LIFO, sebelum defer pertama milik `cari`.

</details>

### Soal 3

```go
func Bandel(yield func(int) bool) {
    yield(1)
    yield(2)
}

func main() {
    for v := range Bandel {
        fmt.Println("dapat", v)
        break
    }
}
```

<details><summary>Lihat jawaban</summary>

```
dapat 1
panic: runtime error: range function continued iteration after function for loop body returned false
```

`Bandel` mengabaikan hasil `yield`. Runtime mendeteksi pemanggilan `yield(2)` setelah loop berhenti dan langsung panic.

</details>

### Soal 4

```go
func BatchBug(seq iter.Seq[int], size int) iter.Seq[[]int] {
    return func(yield func([]int) bool) {
        buf := make([]int, 0, size)
        for v := range seq {
            buf = append(buf, v)
            if len(buf) == size {
                if !yield(buf) {
                    return
                }
                buf = buf[:0]
            }
        }
        if len(buf) > 0 {
            yield(buf)
        }
    }
}

fmt.Println(slices.Collect(BatchBug(slices.Values([]int{1, 2, 3, 4, 5}), 2)))
```

<details><summary>Lihat jawaban</summary>

`[[5 4] [5 4] [5]]`

Semua batch berbagi backing array yang sama karena `buf[:0]`. `slices.Collect` menyimpan ketiga slice header, lalu batch berikutnya menimpa isinya. Hasil akhir: dua batch pertama menunjuk ke array yang berisi `[5 4]`, dan batch terakhir (`len` 1) berisi `[5]`. Ini bug aliasing dari topik Slice yang muncul lagi di iterator. Perbaikan: buat slice baru untuk setiap batch, atau dokumentasikan bahwa batch hanya valid sampai iterasi berikutnya (seperti `bufio.Scanner.Bytes`).

</details>

### Soal 5

```go
next, stop := iter.Pull(Countdown(3)) // 3 2 1
defer stop()
for {
    v, ok := next()
    if !ok {
        break
    }
    fmt.Print(v, " ")
}
v, ok := next()
fmt.Println(v, ok)
```

<details><summary>Lihat jawaban</summary>

`3 2 1 0 false`

Setelah sumber habis, `next()` terus mengembalikan zero value dan `false`. Itu perilaku yang dijamin dokumentasi `iter.Pull`. Memanggil `stop()` setelah habis juga aman.

</details>

---

## Live Coding

### Tulis iterator yang menelusuri semua item dari API berhalaman berbasis cursor.

<details><summary>Lihat jawaban</summary>

```go
type Page[T any] struct {
    Items []T
    Next  string
}

func Paginate[T any](ctx context.Context,
    fetch func(context.Context, string) (Page[T], error)) iter.Seq2[T, error] {
    return func(yield func(T, error) bool) {
        var zero T
        cursor := ""
        for {
            if err := ctx.Err(); err != nil {
                yield(zero, err)
                return
            }
            page, err := fetch(ctx, cursor)
            if err != nil {
                yield(zero, err)
                return
            }
            for _, it := range page.Items {
                if !yield(it, nil) {
                    return
                }
            }
            if page.Next == "" {
                return
            }
            cursor = page.Next
        }
    }
}
```

Yang dicari interviewer:

- Fetch halaman hanya saat dibutuhkan (lazy), dan berhenti segera setelah `yield` mengembalikan `false`.
- Error dikirim sekali lalu berhenti; `ctx` dihormati di antara halaman.
- Generik untuk tipe item apa pun.
- Bonus: membahas rate limit (`golang.org/x/time/rate`) dan retry di dalam `fetch`, bukan di iterator; serta kapan prefetch paralel masuk akal.

</details>

### Tulis `Zip` untuk dua iterator. Kenapa butuh `iter.Pull`, dan apa yang terjadi jika `stop` lupa dipanggil?

<details><summary>Lihat jawaban</summary>

```go
func Zip[A, B any](a iter.Seq[A], b iter.Seq[B]) iter.Seq2[A, B] {
    return func(yield func(A, B) bool) {
        nextB, stopB := iter.Pull(b)
        defer stopB()
        for va := range a {
            vb, ok := nextB()
            if !ok || !yield(va, vb) {
                return
            }
        }
    }
}
```

Yang dicari interviewer:

- Penjelasan bahwa satu `for range` hanya bisa mengendalikan satu push iterator, jadi minimal satu sisi harus ditarik dengan `Pull`. Cukup satu sisi; sisi lain tetap push (lebih murah).
- `defer stopB()`: tanpa ini, jika `a` habis duluan atau pemakai `break`, iterator `b` tidak pernah selesai. `defer` di dalam `b` (misalnya `rows.Close()`) tidak berjalan, dan resource coroutine-nya tertahan.
- Bonus: menyebut biaya `Pull` (coroutine switch per elemen) dan bahwa `next`/`stop` tidak boleh dipakai dari banyak goroutine.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Hafal pola `if !yield(v) { return }`** dan bisa menjelaskan kenapa runtime panic jika dilanggar.
- **Pikiran tentang resource.** Untuk setiap iterator I/O, sebutkan siapa yang menutup resource dan kapan (`defer` di dalam closure).
- **Proporsional.** Iterator bukan pengganti semua slice. Tunjukkan kamu tahu kapan slice biasa lebih sederhana dan kapan iterator benar-benar membantu (data besar, tak hingga, berhalaman, streaming).

**Red flag yang harus dihindari:**

- Menjawab "iterator di Go pakai channel" (itu pola lama yang punya masalah leak).
- Membuka query/file **di luar** closure iterator, sehingga iterator jadi sekali pakai dan resource terbuka walau tidak pernah di-range.
- Lupa `stop()` setelah `iter.Pull`.
- Memakai ulang buffer untuk setiap elemen tanpa mendokumentasikannya.
- Menelan error di iterator I/O (`log` lalu `continue`) tanpa memberi tahu pemakai.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari bentuk: "`iter.Seq` itu `func(yield func(V) bool)`; body loop menjadi `yield`."
2. Jelaskan kontrak: "`false` berarti berhenti; cleanup dengan `defer`."
3. Tunjukkan kegunaan nyata: "Endpoint export memakai iterator di atas query berhalaman, jadi memori tetap kecil dan request bisa dibatalkan."
4. Tutup dengan trade-off: "Push untuk hampir semua kasus; Pull hanya untuk zip/merge, karena ia ~30× lebih mahal."

**Pertanyaan balik yang bagus:** "Apakah tim sudah memakai Go 1.23+ di production, dan apakah ada konvensi untuk API repository yang mengembalikan banyak baris (slice vs iterator)?" Ini menunjukkan kamu memikirkan adopsi fitur di level tim, bukan sekadar sintaks.

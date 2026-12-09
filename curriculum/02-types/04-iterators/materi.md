# Iterator: range-over-func, iter.Seq & Pull

Sejak Go 1.23, `for ... range` tidak hanya bekerja untuk slice, map, string, dan channel, tapi juga untuk **fungsi**. Perubahan kecil ini memberi Go bentuk iterator standar: `iter.Seq[T]`. Hasilnya terlihat di mana-mana: `maps.Keys(m)`, `slices.Sorted(...)`, `strings.Lines(s)`, dan iterator buatan sendiri untuk menelusuri hasil query database atau API yang berhalaman, tanpa memuat semuanya ke memori.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Memakai `range` atas integer (Go 1.22) dan atas fungsi (Go 1.23).
- **(Dasar)** Menulis iterator sederhana bertipe `iter.Seq[T]` dan `iter.Seq2[K, V]`, dan menghentikannya dengan `break`.
- **(Dasar)** Memakai iterator dari stdlib: `slices.All`, `slices.Values`, `maps.Keys`, `slices.Collect`, `slices.Sorted`.
- Menjelaskan bagaimana compiler menulis ulang loop `range` atas fungsi, dan kontrak `yield`.
- Menyusun iterator secara lazy: `Filter`, `Map`, `Take`, `Batch`.
- Memakai `iter.Pull` untuk kasus yang butuh "tarik satu per satu", dan tahu biayanya.
- Membuat iterator di atas data berhalaman (API, `database/sql`) yang menangani error, `context`, dan pembersihan resource.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: mesin antrian di bank

Bayangkan **mesin nomor antrian** di bank. Petugas tidak mencetak seluruh 500 nomor antrian di pagi hari lalu membagikannya sekaligus. Setiap kali petugas siap, ia menekan tombol, dan mesin **memberikan satu nomor berikutnya**. Kalau bank tutup lebih awal, sisa nomor tidak pernah dicetak.

Iterator bekerja seperti itu: ia **menghasilkan nilai satu per satu, hanya saat dibutuhkan**. Bandingkan dengan fungsi yang mengembalikan `[]T`: semua nilai dibuat dulu, disimpan di memori, baru dipakai.

### range atas integer (Go 1.22)

```go
for i := range 3 {
    fmt.Print(i, " ")
}
```

Output:

```
0 1 2
```

Ini singkatan dari `for i := 0; i < 3; i++`. Cocok untuk "ulangi N kali".

### range atas fungsi (Go 1.23)

Iterator di Go adalah **fungsi yang menerima fungsi `yield`**. Setiap kali iterator memanggil `yield(v)`, isi loop `for` dijalankan dengan `v`:

```go
func Countdown(n int) iter.Seq[int] {
    return func(yield func(int) bool) {
        for i := n; i >= 1; i-- {
            if !yield(i) { // kirim i ke body loop
                return     // pemanggil sudah break → berhenti
            }
        }
    }
}

for v := range Countdown(3) {
    fmt.Print(v, " ")
}
```

Output:

```
3 2 1
```

`iter.Seq[int]` hanyalah nama untuk tipe `func(yield func(int) bool)`. Dua hal penting:

1. **`yield(v)` menjalankan body loop** dengan nilai `v`.
2. **`yield` mengembalikan `false` jika loop berhenti** (karena `break`, `return`, dan sebagainya). Iterator **wajib** berhenti saat itu.

### Iterator tak hingga + break

Karena nilai dibuat satu per satu, iterator boleh tidak pernah selesai:

```go
func Fibonacci() iter.Seq[int] {
    return func(yield func(int) bool) {
        a, b := 0, 1
        for {
            if !yield(a) {
                return
            }
            a, b = b, a+b
        }
    }
}

for v := range Fibonacci() {
    if v > 50 {
        break // yield akan mengembalikan false
    }
    fmt.Print(v, " ")
}
```

Output:

```
0 1 1 2 3 5 8 13 21 34
```

Kalau `Fibonacci` mengembalikan `[]int`, kamu harus memutuskan dulu berapa banyak angka yang dibuat. Dengan iterator, pemakai yang memutuskan kapan berhenti.

### Dua nilai: iter.Seq2

`iter.Seq2[K, V]` adalah iterator yang menghasilkan **pasangan** nilai, seperti `for i, v := range slice` atau `for k, v := range map`:

```go
for i, s := range slices.All([]string{"a", "b"}) {
    fmt.Println(i, s)
}
```

Output:

```
0 a
1 b
```

Bentuk fungsinya: `func(yield func(K, V) bool)`.

### Iterator siap pakai di stdlib

| Fungsi | Hasil |
|---|---|
| `slices.All(s)` | `Seq2[int, E]`: index dan elemen |
| `slices.Values(s)` | `Seq[E]`: elemen saja |
| `slices.Backward(s)` | `Seq2[int, E]`: dari belakang |
| `slices.Chunk(s, n)` | `Seq[[]E]`: potongan berukuran n |
| `maps.Keys(m)`, `maps.Values(m)`, `maps.All(m)` | key, value, atau pasangan (urutan acak, seperti map) |
| `slices.Collect(seq)` | kumpulkan `Seq[E]` menjadi `[]E` |
| `slices.Sorted(seq)` | kumpulkan lalu urutkan |
| `maps.Collect(seq2)` | kumpulkan `Seq2[K, V]` menjadi `map[K]V` |
| `strings.Lines(s)`, `strings.SplitSeq(s, sep)` (Go 1.24) | baris/potongan string tanpa membuat slice |

Contoh yang paling sering dipakai, key map yang terurut:

```go
m := map[string]int{"b": 2, "a": 1, "c": 3}
fmt.Println(slices.Sorted(maps.Keys(m)))  // [a b c]
fmt.Println(slices.Collect(Countdown(4))) // [4 3 2 1]
```

### Menulis iterator: pola yang selalu sama

```go
func NamaIterator(...) iter.Seq[T] {
    return func(yield func(T) bool) {
        for /* setiap nilai v */ {
            if !yield(v) {
                return
            }
        }
    }
}
```

Hafalkan bentuk `if !yield(v) { return }`. Hampir semua bug iterator berasal dari melupakannya.

### Apa yang terjadi kalau lupa memeriksa yield?

```go
func Bandel(yield func(int) bool) {
    yield(1) // hasilnya diabaikan
    yield(2)
}

for v := range Bandel {
    fmt.Println("dapat", v)
    break
}
```

Output:

```
dapat 1
panic: runtime error: range function continued iteration after function for loop body returned false
```

Go mendeteksi iterator yang "bandel" dan langsung panic, supaya bug-nya ketahuan saat development.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Iterator** | Sesuatu yang menghasilkan rangkaian nilai satu per satu. |
| **`iter.Seq[V]`** | Tipe iterator satu nilai: `func(yield func(V) bool)`. |
| **`iter.Seq2[K, V]`** | Tipe iterator dua nilai: `func(yield func(K, V) bool)`. |
| **yield** | Fungsi yang dipanggil iterator untuk "mengirim" nilai ke body loop. Mengembalikan `false` jika loop berhenti. |
| **Push iterator** | Iterator yang *mendorong* nilai ke pemakai lewat `yield` (bentuk `iter.Seq`). |
| **Pull iterator** | Iterator yang nilainya *ditarik* pemakai lewat `next()`, misalnya hasil `iter.Pull`. |
| **Lazy** | Nilai baru dihitung saat dibutuhkan, bukan di awal. |
| **Eager** | Semua nilai dihitung di awal, misalnya fungsi yang mengembalikan slice. |
| **Komposisi** | Menyusun iterator dari iterator lain, misalnya `Take(Filter(src, f), 10)`. |
| **Paging / pagination** | Mengambil data per halaman (misalnya 100 baris per request) dari API atau database. |
| **Cursor** | Penanda posisi untuk halaman berikutnya, misalnya token `next` dari API. |
| **Closure** | Fungsi yang "membawa" variabel dari lingkungannya. Iterator biasanya closure. |
| **Coroutine** | Dua alur eksekusi yang bergantian jalan secara terkoordinasi. `iter.Pull` memakainya. |

### Cek pemahaman

**1.** Apa tipe asli di balik `iter.Seq[string]`?

<details><summary>Jawaban</summary>

`func(yield func(string) bool)`: fungsi yang menerima fungsi `yield`, dan `yield` menerima satu `string` lalu mengembalikan `bool`.

</details>

**2.** Di dalam iterator, `yield(v)` mengembalikan `false`. Apa artinya dan apa yang harus dilakukan iterator?

<details><summary>Jawaban</summary>

Artinya loop pemakai sudah berhenti (`break`, `return`, `goto` keluar, atau panic). Iterator harus segera `return` dan tidak boleh memanggil `yield` lagi. Kalau tetap memanggil, program panic.

</details>

**3.** Bagaimana cara mendapatkan key map yang terurut dalam satu baris?

<details><summary>Jawaban</summary>

`slices.Sorted(maps.Keys(m))`. `maps.Keys` menghasilkan iterator key, `slices.Sorted` mengumpulkannya ke slice lalu mengurutkannya.

</details>

**4.** Apa kelebihan iterator dibanding fungsi yang mengembalikan `[]T` untuk membaca 10 juta baris dari database?

<details><summary>Jawaban</summary>

Iterator tidak perlu menyimpan 10 juta baris di memori sekaligus. Baris diproses satu per satu, dan kalau pemakai berhenti di tengah, sisa baris tidak perlu dibaca sama sekali.

</details>

**5.** Apa output `for i := range 0 { fmt.Println(i) }`?

<details><summary>Jawaban</summary>

Tidak ada output. `range 0` berarti nol kali perulangan. (Angka negatif juga nol kali.)

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa Go butuh bentuk iterator standar

Sebelum Go 1.23, setiap package membuat gaya iterasinya sendiri:

| Gaya | Contoh | Masalah |
|---|---|---|
| Method `Next()` + `Err()` | `bufio.Scanner`, `sql.Rows` | Setiap tipe beda API; mudah lupa cek `Err()` atau `Close()` |
| Callback | `filepath.WalkDir(root, fn)`, `sync.Map.Range(fn)` | Tidak bisa `break` (harus return nilai khusus), tidak bisa pakai `for` |
| Channel + goroutine | `func Items() <-chan T` | Lambat, goroutine bocor jika pemakai berhenti di tengah |
| Kembalikan slice | `func All() []T` | Memuat semua ke memori; tidak bisa tak hingga |

Range-over-func menyatukannya: satu bentuk (`iter.Seq`), bisa dipakai dengan `for ... range`, `break`/`continue`/`return` bekerja normal, tanpa goroutine, dan bisa dikomposisi oleh fungsi generik.

---

## 2. Bagaimana compiler menjalankan range atas fungsi

Compiler **menulis ulang** loop menjadi pemanggilan iterator dengan body loop sebagai closure `yield`. Kira-kira:

```go
// yang kamu tulis
for v := range seq {
    if v == 3 {
        break
    }
    fmt.Println(v)
}

// yang dijalankan (disederhanakan)
seq(func(v int) bool {
    if v == 3 {
        return false // break → yield mengembalikan false
    }
    fmt.Println(v)
    return true      // akhir body / continue → lanjut
})
```

```
pemakai (for range)                  iterator
────────────────────                 ────────────────────────────
panggil seq(yieldBody) ───────────►  loop internal
                                      yield(1) ──► body(1) → true
                                      yield(2) ──► body(2) → true
                                      yield(3) ──► body(3): break → false
                                      return  ◄──
lanjut setelah loop ◄───────────────
```

Semuanya berjalan di **goroutine yang sama**. Tidak ada channel, tidak ada scheduler. Itu sebabnya push iterator murah.

### Semantik kontrol aliran tetap terjaga

Compiler menjaga agar `return`, `defer`, `goto`, dan `break` berlabel di body loop berperilaku **seolah-olah** ini loop biasa:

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
            return v * 100 // return dari cari(), bukan dari closure
        }
    }
    return -1
}

fmt.Println("hasil", cari())
```

Output (Go 1.26):

```
iterator selesai
defer dari body, v = 1
defer dari body, v = 0
defer fungsi cari
hasil 100
```

Perhatikan urutannya:

1. `return` di body membuat `yield` mengembalikan `false`. Iterator berhenti dan **defer iterator berjalan duluan**.
2. `defer` di body loop terdaftar pada **fungsi `cari`**, bukan pada closure, sehingga baru berjalan saat `cari` selesai, sama seperti loop biasa.

---

## 3. Kontrak yield

Spesifikasi dan dokumentasi package `iter` menetapkan aturan yang harus dipatuhi iterator:

1. **Setelah `yield` mengembalikan `false`, jangan panggil lagi.** Runtime mendeteksinya: `range function continued iteration after function for loop body returned false`.
2. **Jangan panggil `yield` setelah iterator `return`**, misalnya dari goroutine yang masih berjalan. Ini juga dideteksi (`range function continued iteration after whole loop exit`).
3. **Jangan menelan panic dari body loop.** Jika body panic, panic itu melewati iterator. Iterator boleh membersihkan resource dengan `defer`, tapi tidak boleh `recover` lalu lanjut. Jika dilakukan:

   ```
   runtime error: range function recovered a loop body panic and did not resume panicking
   ```

4. **`yield` tidak boleh dipanggil dari goroutine lain secara bersamaan.** Body loop bukan fungsi yang thread-safe.
5. **Berhenti secepatnya** setelah `false`, dan bersihkan resource (tutup file, `rows.Close()`) lewat `defer` di dalam iterator.

Panic pada body loop tetap menjalankan `defer` di iterator. Ini yang membuat pola "buka resource, `defer` tutup, `yield` nilai" aman:

```go
for v := range Tiga {
    if v == 1 {
        panic("body panic")
    }
}
// Output sebelum panic diteruskan:
// iterator selesai
```

### Single-use vs reusable

Iterator yang hanya membungkus data di memori (`slices.Values(s)`) bisa di-range berkali-kali dengan hasil sama. Iterator di atas aliran data (`bufio.Scanner`, `sql.Rows`, response API) biasanya **sekali pakai**: range kedua tidak menghasilkan apa-apa atau menghasilkan data berbeda. Dokumentasikan perilakunya. Pola yang aman: fungsi constructor membuka resource **di dalam** iterator (saat range dimulai), bukan di luar, sehingga setiap range memulai dari awal.

---

## 4. Seq2 untuk iterator yang bisa gagal

Iterator atas I/O bisa gagal di tengah jalan. Ada dua pola:

**a. `iter.Seq2[T, error]`**, error sebagai nilai kedua:

```go
for u, err := range store.AllUsers(ctx) {
    if err != nil {
        return fmt.Errorf("baca user: %w", err)
    }
    process(u)
}
```

Konvensinya: saat terjadi error, iterator memanggil `yield(zero, err)` **satu kali** lalu berhenti. Pemakai tidak mungkin lupa memeriksa error, karena error muncul di setiap iterasi.

**b. Iterator + method `Err()`**, seperti `bufio.Scanner`:

```go
it := store.Users(ctx)
for u := range it.All() {
    process(u)
}
if err := it.Err(); err != nil { ... } // mudah terlupa
```

Pola (a) lebih populer untuk API baru karena error tidak bisa diabaikan diam-diam. Pola (b) cocok jika kamu ingin iterator bertipe `iter.Seq[T]` agar bisa dioper langsung ke `slices.Collect` dan kawan-kawan.

---

## 5. Komposisi: pipeline yang lazy

Karena iterator hanyalah fungsi, kamu bisa membuat fungsi generik yang menerima iterator dan mengembalikan iterator baru:

```go
func Filter[T any](seq iter.Seq[T], keep func(T) bool) iter.Seq[T] {
    return func(yield func(T) bool) {
        for v := range seq {
            if keep(v) && !yield(v) {
                return
            }
        }
    }
}

func Map[T, U any](seq iter.Seq[T], f func(T) U) iter.Seq[U] {
    return func(yield func(U) bool) {
        for v := range seq {
            if !yield(f(v)) {
                return
            }
        }
    }
}

func Take[T any](seq iter.Seq[T], n int) iter.Seq[T] {
    return func(yield func(T) bool) {
        if n <= 0 {
            return
        }
        i := 0
        for v := range seq {
            if !yield(v) {
                return
            }
            i++
            if i == n {
                return // jangan tarik elemen ke-(n+1)
            }
        }
    }
}

genap := Take(Map(Filter(Fibonacci(), func(n int) bool { return n%2 == 0 }),
    func(n int) string { return fmt.Sprintf("<%d>", n) }), 4)
fmt.Println(slices.Collect(genap))
```

Output:

```
[<0> <2> <8> <34>]
```

Walaupun `Fibonacci()` tak hingga, program selesai, karena setiap lapisan hanya meminta nilai saat lapisan di atasnya meminta:

```
Collect ──meminta──► Take ──meminta──► Map ──meminta──► Filter ──meminta──► Fibonacci
                     (berhenti setelah 4: return → yield Map false → ... → Fibonacci berhenti)
```

Tidak ada slice perantara. Bandingkan dengan `Map(Filter(xs))` versi slice yang membuat dua slice sementara.

Hal penting saat menulis adapter seperti ini:

- **Teruskan `false` ke atas.** Kalau `yield` ke pemakai mengembalikan `false`, adapter harus `return`, yang membuat `range seq` di dalamnya berhenti dan sumber ikut berhenti.
- **`Take` tidak boleh menarik satu elemen ekstra.** Kalau mengecek `i == n` *sebelum* `yield`, iterator sumber sudah menghasilkan elemen ke-(n+1). Pada sumber berupa API berhalaman, itu bisa berarti satu request HTTP sia-sia.
- **Jangan buat slice di dalam adapter** kecuali memang perlu (misalnya `Batch`). Kalau butuh slice, `slices.Collect` di ujung pipeline.

Stdlib sengaja **belum** menyediakan `Filter`/`Map`/`Take` (sampai Go 1.26). Untuk kasus sederhana, loop `for` dengan `if` dan `break` sering lebih mudah dibaca daripada pipeline. Pakai adapter saat pipeline-nya dipakai ulang atau dioper sebagai nilai.

---

## 6. iter.Pull: dari push ke pull

Push iterator nyaman untuk satu sumber. Tapi bagaimana kalau kamu harus membaca **dua iterator berselang-seling**, misalnya menggabungkan dua sumber yang sudah terurut (merge) atau memasangkan elemen (zip)? `for range` hanya bisa mengendalikan satu iterator.

`iter.Pull` mengubah push iterator menjadi pasangan fungsi `next` dan `stop`:

```go
next, stop := iter.Pull(Countdown(3))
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

Output:

```
3 2 1 0 false
```

Aturannya (dari dokumentasi `iter.Pull`):

- `next()` mengembalikan `(nilai, true)`, atau `(zero, false)` jika sudah habis. Memanggil `next()` setelah habis atau setelah `stop()` aman dan terus mengembalikan `false`.
- **`stop()` wajib dipanggil** jika kamu berhenti sebelum `next()` mengembalikan `false`. Tanpa itu, iterator (beserta `defer`-nya, misalnya `rows.Close()`) tidak pernah selesai. Biasakan `defer stop()`.
- `next` dan `stop` **tidak boleh** dipanggil dari beberapa goroutine bersamaan.

### Cara kerja dan biayanya

`iter.Pull` menjalankan iterator di **coroutine** terpisah (struktur runtime khusus, bukan goroutine biasa yang dijadwalkan scheduler). `next()` memindahkan eksekusi ke iterator sampai ia memanggil `yield`, lalu kembali. Perpindahan ini lebih mahal dari pemanggilan fungsi biasa.

Benchmark di Go 1.26 (Apple M4), menjumlahkan 1000 `int`:

| Cara | ns/op | Per elemen | Alokasi |
|---|---|---|---|
| `for _, v := range xs` | ~505 | ~0,5 ns | 0 |
| `for v := range slices.Values(xs)` (push) | ~1340 | ~1,3 ns | 0 |
| `iter.Pull(slices.Values(xs))` + `next()` | ~38400 | ~38 ns | 7 (256 B) |

Pull sekitar 30× lebih lambat dari push untuk kasus ini. Masih jauh lebih murah daripada channel + goroutine, dan tidak masalah untuk data dari I/O, tapi **jangan pakai Pull jika `for range` cukup**.

### Contoh: Zip dua iterator

```go
func Zip[A, B any](a iter.Seq[A], b iter.Seq[B]) iter.Seq2[A, B] {
    return func(yield func(A, B) bool) {
        nextB, stopB := iter.Pull(b)
        defer stopB()
        for va := range a {            // a tetap push
            vb, ok := nextB()          // b ditarik satu per satu
            if !ok || !yield(va, vb) {
                return
            }
        }
    }
}
```

Hanya satu sisi yang perlu di-Pull; sisi lain tetap `for range`. Lebih sedikit Pull berarti lebih murah.

---

## 7. Iterator di atas data berhalaman (API dan database)

Ini kegunaan iterator yang paling terasa di aplikasi backend.

### API dengan cursor

```go
type Page struct {
    Items []string
    Next  string // "" berarti halaman terakhir
}

func AllUsers(ctx context.Context) iter.Seq2[string, error] {
    return func(yield func(string, error) bool) {
        cursor := ""
        for {
            page, err := fetch(ctx, cursor)
            if err != nil {
                yield("", err)
                return
            }
            for _, u := range page.Items {
                if !yield(u, nil) {
                    return // pemakai berhenti: jangan ambil halaman berikutnya
                }
            }
            if page.Next == "" {
                return
            }
            cursor = page.Next
        }
    }
}

for u, err := range AllUsers(ctx) {
    if err != nil {
        fmt.Println("error:", err)
        break
    }
    fmt.Println(u)
    if u == "u3" {
        break
    }
}
```

Dengan `fetch` palsu yang mencetak setiap request (halaman 1: u1–u2, halaman 2: u3–u4, halaman 3: u5), outputnya:

```
  [fetch halaman ]
u1
u2
  [fetch halaman p2]
u3
```

Halaman `p3` tidak pernah diminta karena pemakai berhenti di `u3`. Pemakai tidak perlu tahu ada pagination sama sekali.

Hal yang perlu diperhatikan:

- **Hormati `ctx`.** Cek `ctx.Err()` sebelum mengambil halaman berikutnya, dan oper `ctx` ke klien HTTP. Iterator yang berjalan lama (export jutaan baris) harus bisa dibatalkan.
- **Error = `yield(zero, err)` sekali, lalu `return`.**
- **Jangan prefetch** di iterator dasar. Kalau butuh mengambil halaman berikutnya secara paralel, itu keputusan eksplisit dengan goroutine dan harus menangani pembatalan.

### database/sql

`sql.Rows` adalah iterator gaya lama (`Next`/`Scan`/`Err`/`Close`). Membungkusnya menjadi `iter.Seq2` memberi API yang lebih bersih, tetapi ada satu syarat mutlak: **`rows.Close()` harus terpanggil**, termasuk ketika pemakai `break`. Kalau tidak, koneksi database tetap tertahan, dan setelah beberapa request pool koneksi habis.

```go
func (s *Store) AllUsers(ctx context.Context) iter.Seq2[User, error] {
    return func(yield func(User, error) bool) {
        rows, err := s.db.QueryContext(ctx, `SELECT id, name FROM users ORDER BY id`)
        if err != nil {
            yield(User{}, err)
            return
        }
        defer rows.Close() // berjalan saat selesai, saat break, dan saat body panic

        for rows.Next() {
            var u User
            if err := rows.Scan(&u.ID, &u.Name); err != nil {
                yield(User{}, err)
                return
            }
            if !yield(u, nil) {
                return
            }
        }
        if err := rows.Err(); err != nil {
            yield(User{}, err)
        }
    }
}
```

Perhatikan bahwa query dijalankan **di dalam** closure, bukan saat `AllUsers` dipanggil. Akibatnya:

- Memanggil `AllUsers(ctx)` tanpa me-range-nya tidak membuka koneksi apa pun.
- Setiap `range` menjalankan query baru (iterator bisa dipakai ulang).
- Seluruh siklus hidup `rows` ada di satu tempat, dengan `defer`.

Untuk tabel yang sangat besar, gabungkan dengan **keyset pagination** (`WHERE id > ? ORDER BY id LIMIT 1000`) di dalam iterator, supaya satu query tidak menahan koneksi atau transaksi terlalu lama.

---

## 8. Performa dan kapan tidak memakai iterator

- **Push iterator murah.** Setelah inlining, `for v := range slices.Values(xs)` bisa mendekati loop biasa. Di benchmark di atas tetap ~2,5× lebih lambat dari loop slice langsung karena tidak semua lapisan di-inline. Untuk loop terpanas, slice biasa tetap paling cepat.
- **Closure bisa escape ke heap** jika iterator disimpan atau dioper jauh. Biasanya kecil, tapi cek `-gcflags=-m` di hot path.
- **Pull mahal** (~38 ns per elemen). Gunakan hanya jika benar-benar butuh dua sumber atau kontrol manual.
- **Jangan ganti semua slice dengan iterator.** Jika datanya sudah ada di memori, kecil, dan dipakai berkali-kali (sort, index, len), slice lebih sederhana. Iterator unggul saat data besar, tak hingga, mahal dihasilkan, atau berasal dari I/O.
- **Mengembalikan `[]T` tetap API yang baik** untuk hasil kecil. Iterator cocok untuk API "semua data", ekspor, dan streaming.

---

## 9. Rangkuman jebakan production

| Gejala | Penyebab | Solusi |
|---|---|---|
| `range function continued iteration after function for loop body returned false` | Iterator mengabaikan hasil `yield` | `if !yield(v) { return }` di setiap `yield` |
| Pool koneksi DB habis setelah beberapa request | `rows.Close()` tidak terpanggil saat pemakai `break` | `defer rows.Close()` di dalam iterator |
| Request API ekstra saat pemakai hanya butuh N item | Adapter menarik elemen ke-(n+1), atau iterator prefetch | Cek batas **setelah** `yield`; fetch hanya saat dibutuhkan |
| Iterator kedua kalinya kosong | Resource dibuka di luar closure (single-use) | Buka resource di dalam closure, atau dokumentasikan |
| Resource bocor saat memakai `iter.Pull` | `stop()` tidak dipanggil | `defer stop()` |
| `range function recovered a loop body panic...` | Iterator `recover()` panic dari body | Jangan recover; cukup `defer` untuk cleanup |
| Export besar tidak bisa dibatalkan | `ctx` tidak dicek di antara halaman | Oper `ctx` ke query/HTTP, cek `ctx.Err()` |
| Error baca diam-diam terlewat | Pola `Err()` yang lupa dipanggil | Pakai `iter.Seq2[T, error]` |

---

## 10. Checklist best practice

1. **Selalu `if !yield(v) { return }`.**
2. **Bersihkan resource dengan `defer` di dalam iterator**; jangan `recover` panic dari body.
3. **Buka resource di dalam closure** supaya iterator lazy dan bisa dipakai ulang.
4. **Error di iterator I/O → `iter.Seq2[T, error]`**, `yield(zero, err)` sekali, lalu berhenti.
5. **Hormati `context.Context`** di iterator yang melakukan I/O.
6. **Adapter harus lazy**: tidak membuat slice perantara, tidak menarik elemen ekstra, meneruskan `false`.
7. **Pakai `iter.Pull` hanya jika perlu**, dan selalu `defer stop()`.
8. **Pakai stdlib dulu**: `slices.Collect`, `slices.Sorted`, `maps.Keys`, `slices.Chunk`, `strings.Lines`.
9. **Slice tetap pilihan default** untuk data kecil yang sudah ada di memori.

---

## Ringkasan

- `range` atas integer (1.22) dan atas fungsi (1.23). `iter.Seq[V]` = `func(yield func(V) bool)`, `iter.Seq2[K, V]` = `func(yield func(K, V) bool)`.
- Compiler mengubah body loop menjadi closure `yield`. `break`/`return` membuat `yield` mengembalikan `false`; `defer` dan `return` di body tetap milik fungsi luar.
- Kontrak: berhenti setelah `false`, jangan panggil `yield` setelah selesai atau dari goroutine lain, jangan menelan panic body. Pelanggaran dideteksi runtime dengan panic.
- Iterator I/O memakai `Seq2[T, error]`, membuka resource di dalam closure, dan menutupnya dengan `defer`.
- Adapter `Filter`/`Map`/`Take` membentuk pipeline lazy tanpa slice perantara.
- `iter.Pull` mengubah push menjadi pull (`next`, `stop`) memakai coroutine; ~30× lebih mahal dari push. Wajib `stop()`.
- Iterator unggul untuk data besar, tak hingga, berhalaman, atau dari I/O. Untuk data kecil di memori, slice tetap paling sederhana.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

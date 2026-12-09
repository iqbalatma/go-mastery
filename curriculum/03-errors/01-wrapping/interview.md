# Interview: Wrapping, errors.Is/As & errors.Join

Pertanyaan error handling muncul di hampir semua interview Go untuk posisi backend. Junior diharapkan tahu `if err != nil` dan `%w`. Mid-level diharapkan paham `errors.Is` vs `errors.As` dan typed nil. Senior diharapkan bisa membahas wrapping sebagai keputusan API, algoritma penelusuran pohon, dan desain error di batas lapisan. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Kenapa Go memakai error sebagai nilai, bukan exception?

<details><summary>Lihat jawaban</summary>

- **Alur kontrol eksplisit:** setiap titik gagal terlihat di kode, reviewer tidak perlu menebak siapa yang melempar apa.
- **Error bisa diprogram:** disimpan, dikumpulkan, dikirim lewat channel, dibungkus, diperiksa dengan logika biasa.
- **Biaya jelas:** tidak ada stack unwinding tersembunyi.

Trade-off yang perlu diakui: kode lebih verbose. Jawaban senior menambahkan bahwa Go tetap punya `panic`, tapi untuk kondisi yang benar-benar tidak terduga (bug, invariant rusak), bukan untuk alur error biasa.

</details>

### Apa beda `%w` dan `%v` di `fmt.Errorf`?

<details><summary>Lihat jawaban</summary>

Pesannya identik. `%w` menyimpan error asli sehingga hasilnya punya `Unwrap()` dan bisa diperiksa dengan `errors.Is`/`errors.As`. `%v` hanya menyalin teks, jadi hubungan ke error asli putus.

Poin senior: `%w` membuat error dalam menjadi **bagian dari kontrak API**. Membungkus `sql.ErrNoRows` dengan `%w` di repository berarti handler boleh bergantung padanya, dan mengganti database nanti akan diam-diam merusak handler. Di batas lapisan, terjemahkan ke error domain atau pakai `%v`.

</details>

### Apa beda `errors.Is` dan `errors.As`?

<details><summary>Lihat jawaban</summary>

`errors.Is(err, target)` menjawab "apakah ada simpul di pohon yang **sama dengan** (atau menyatakan setara dengan) nilai ini?". Cocok untuk sentinel seperti `io.EOF`, `fs.ErrNotExist`.

`errors.As(err, &target)` mencari simpul pertama yang **tipenya** cocok dengan tipe target, lalu mengisinya ke target. Cocok untuk mengambil data, seperti `Path` dari `*fs.PathError`, atau untuk mencari perilaku lewat interface (`interface{ Timeout() bool }`).

Di Go 1.26 ada `errors.AsType[E](err) (E, bool)` yang generik, tanpa pointer target, dan direkomendasikan dokumentasi untuk kebanyakan kasus.

</details>

### Jelaskan algoritma `errors.Is` secara rinci.

<details><summary>Lihat jawaban</summary>

1. Jika `err` atau `target` nil, kembalikan `err == target`.
2. Cek apakah tipe target comparable (sekali, dengan reflection).
3. Untuk setiap simpul, mulai dari `err`: cocok jika `target comparable && simpul == target`, atau simpul punya `Is(error) bool` yang mengembalikan true.
4. Jika tidak cocok: punya `Unwrap() error` → lanjut ke anaknya (berhenti jika nil). Punya `Unwrap() []error` → rekursi ke setiap anak berurutan. Tidak punya keduanya → false.

Hasilnya penelusuran depth-first pre-order. Pengecekan comparable mencegah panic `comparing uncomparable type` jika target bertipe slice/map.

</details>

### Apa itu masalah "typed nil" pada error?

<details><summary>Lihat jawaban</summary>

Interface `error` nil hanya jika tipe **dan** nilainya kosong. Mengembalikan `var p *MyErr` (nil) sebagai `error` menghasilkan interface bertipe `*MyErr` bernilai nil, sehingga `err != nil` true. Pemanggil mengira gagal, lalu `err.Error()` bisa panic.

Pencegahan: selalu `return nil` secara literal untuk sukses, jangan pakai variabel bertipe pointer konkret sebagai nilai kembalian `error`. Linter seperti `nilness` dan beberapa aturan staticcheck membantu menangkapnya.

</details>

### `errors.Unwrap` vs `Unwrap() []error`: apa yang terjadi pada `errors.Unwrap(errors.Join(a, b))`?

<details><summary>Lihat jawaban</summary>

Hasilnya `nil`. `errors.Unwrap` hanya memanggil method `Unwrap() error`, sedangkan `errors.Join` dan `fmt.Errorf` dengan beberapa `%w` mengimplementasikan `Unwrap() []error`. Akibatnya, loop manual `for err != nil { err = errors.Unwrap(err) }` berhenti di simpul multi-error. Ini alasan untuk selalu memakai `errors.Is`/`As` daripada menelusur sendiri.

</details>

### Kapan sebuah tipe error sebaiknya punya method `Is`? Apa aturannya?

<details><summary>Lihat jawaban</summary>

Ketika tipe itu ingin dianggap **setara** dengan error lain yang identitasnya berbeda. Contoh stdlib: `syscall.Errno.Is` menyatakan `ENOENT` setara dengan `fs.ErrNotExist`. Contoh aplikasi: `*NotFoundError{Resource, ID}` setara dengan `ErrNotFound`, sehingga handler cukup memeriksa sentinel tapi log tetap punya detail.

Aturannya (dari dokumentasi): `Is` hanya membandingkan secara dangkal, **tidak** memanggil `Unwrap`. Penelusuran adalah tanggung jawab `errors.Is`. `Is` juga harus aman jika target nil atau bertipe lain.

</details>

### Kapan memakai `errors.Join`? Kapan tidak?

<details><summary>Lihat jawaban</summary>

Pakai untuk **beberapa error setara** yang semuanya penting: validasi multi-field, error dari beberapa goroutine/task, error operasi utama plus error `Close` di `defer` (`err = errors.Join(err, f.Close())`).

Jangan pakai untuk menambah konteks pada satu error (pakai `%w`), dan hati-hati dengan log berbasis baris karena pesannya dipisah newline. `Join` membuang nil dan mengembalikan nil jika semua nil, jadi aman di jalur sukses.

</details>

### Bagaimana menulis pesan error yang baik?

<details><summary>Lihat jawaban</summary>

- Huruf kecil, tanpa titik, karena akan digabung dengan `: `.
- Tambahkan hanya yang **tidak diketahui** lapisan bawah: nama operasi tingkat tinggi, ID bisnis. Jangan ulang path yang sudah ada di `*fs.PathError`.
- Hindari "failed to", "error:", "an error occurred".
- Jangan masukkan rahasia (password, token, body request).
- Jika tidak ada konteks baru, `return err` saja.

Hasil yang baik dibaca seperti breadcrumb: `create order 981: reserve stock sku=KOPI-01: update stock: deadlock detected`.

</details>

---

## Tebak Output

### Soal 1

```go
err := fmt.Errorf("a: %w", io.EOF)
fmt.Println(err == io.EOF, errors.Is(err, io.EOF), errors.Unwrap(err) == io.EOF)
```

<details><summary>Lihat jawaban</summary>

```
false true true
```

`err` adalah `*fmt.wrapError` baru, jadi `==` gagal. `errors.Is` menelusur ke dalam, dan `errors.Unwrap` membuka tepat satu lapis yang berisi `io.EOF`.

</details>

### Soal 2

```go
type E struct{}
func (*E) Error() string { return "E" }

func f(fail bool) error {
    var e *E
    if fail {
        e = &E{}
    }
    return e
}

fmt.Println(f(false) == nil, f(true) == nil)
```

<details><summary>Lihat jawaban</summary>

```
false false
```

Typed nil. Walaupun `e` nil di cabang `fail == false`, nilai kembaliannya adalah interface `error` bertipe `*E`, sehingga tidak sama dengan `nil`. Perbaikan: `if fail { return &E{} }; return nil`.

</details>

### Soal 3

```go
a := errors.New("a")
j := errors.Join(a)
fmt.Println(j.Error() == a.Error(), j == a, errors.Unwrap(j) == nil, errors.Is(j, a))
```

<details><summary>Lihat jawaban</summary>

```
true false true true
```

Dengan satu error, pesannya sama, tapi `j` tetap `*errors.joinError` (bukan `a`). `errors.Unwrap` tidak tahu `Unwrap() []error` sehingga mengembalikan nil. `errors.Is` tahu, jadi true.

</details>

### Soal 4

```go
x := fmt.Errorf("lapis2: %w", fmt.Errorf("lapis1: %v", io.EOF))
fmt.Println(x, errors.Is(x, io.EOF))
```

<details><summary>Lihat jawaban</summary>

```
lapis2: lapis1: EOF false
```

Satu `%v` di mana pun dalam rantai cukup untuk memutus hubungan. `lapis2` membungkus `lapis1`, tapi `lapis1` hanya berisi teks "EOF", bukan `io.EOF`.

</details>

### Soal 5

```go
type CodeErr struct{ Code int }
func (e *CodeErr) Error() string { return fmt.Sprintf("code %d", e.Code) }

err := fmt.Errorf("w: %w", &CodeErr{404})
var v CodeErr
fmt.Println(errors.As(err, &v))
```

<details><summary>Lihat jawaban</summary>

`go vet` menolak: `second argument to errors.As must be a non-nil pointer to either a type that implements error, or to any interface type`. Jika tetap dijalankan, **panic**: `errors: *target must be interface or implement error`.

`Error()` didefinisikan pada `*CodeErr`, jadi `CodeErr` (nilai) tidak mengimplementasikan error. Target yang benar: `var v *CodeErr; errors.As(err, &v)`, atau `errors.AsType[*CodeErr](err)`.

</details>

### Soal 6

```go
a, b := errors.New("a"), errors.New("b")
m := fmt.Errorf("%w | %w", a, b)
fmt.Println(errors.Unwrap(m) == nil, errors.Is(m, b))
```

<details><summary>Lihat jawaban</summary>

```
true true
```

Dua `%w` menghasilkan `*fmt.wrapErrors` dengan `Unwrap() []error` (Go 1.20+). `errors.Unwrap` mengembalikan nil, tapi `errors.Is` menelusuri kedua anak.

</details>

---

## Live Coding

### Tulis fungsi generik yang mengumpulkan SEMUA error bertipe `E` dari sebuah pohon error

<details><summary>Lihat jawaban</summary>

```go
func CollectAll[E error](err error) []E {
    var out []E
    var walk func(error)
    walk = func(e error) {
        if e == nil {
            return
        }
        if v, ok := e.(E); ok {
            out = append(out, v)
        }
        switch x := e.(type) {
        case interface{ Unwrap() error }:
            walk(x.Unwrap())
        case interface{ Unwrap() []error }:
            for _, c := range x.Unwrap() {
                walk(c)
            }
        }
    }
    walk(err)
    return out
}

// handler validasi:
for _, fe := range CollectAll[*FieldError](err) {
    resp.Errors[fe.Field] = fe.Pesan
}
```

Yang dicari interviewer:

- Tahu bahwa `errors.As` hanya mengembalikan yang **pertama**, jadi butuh penelusuran sendiri untuk mengambil semuanya.
- Menangani kedua bentuk `Unwrap` dan anak `nil`.
- Memakai generic + type assertion, bukan reflection.
- Bonus: menyebut bahwa simpul yang cocok tetap ditelusuri anaknya (mungkin juga berisi `E`), dan bahwa method `As` kustom tidak didukung di versi sederhana ini.

</details>

### Rancang tipe `OpError` untuk lapisan service yang menambah nama operasi, tetap bisa di-`errors.Is` ke penyebabnya, dan tidak membungkus nil

<details><summary>Lihat jawaban</summary>

```go
type OpError struct {
    Op  string
    Err error
}

func (e *OpError) Error() string {
    if e.Err == nil {
        return e.Op
    }
    return e.Op + ": " + e.Err.Error()
}

func (e *OpError) Unwrap() error { return e.Err }

func wrapOp(op string, err error) error {
    if err == nil {
        return nil // literal nil, hindari typed nil
    }
    return &OpError{Op: op, Err: err}
}
```

Poin diskusi:

- Kenapa tidak cukup `fmt.Errorf`? Tipe sendiri memungkinkan `errors.As` mengambil `Op` untuk metrics/log terstruktur (label `op="reserve_stock"`).
- `Error()` aman saat `Err` nil.
- `wrapOp` mengembalikan `error`, bukan `*OpError`, untuk menghindari typed nil.
- Pointer receiver konsisten, sehingga target `errors.As` adalah `*OpError`.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Kebiasaan yang benar secara refleks:** `errors.Is` bukan `==`, `return nil` literal, tidak membungkus nil, `%w` untuk error yang memang boleh diperiksa.
- **Kesadaran API:** kandidat senior membedakan "error yang saya janjikan ke pemanggil" dan "detail implementasi". Menyebut contoh `sql.ErrNoRows` yang bocor ke handler adalah sinyal kuat.
- **Paham mekanisme, bukan hanya fungsi:** bisa menjelaskan bahwa `errors.Is` menelusuri pohon depth-first, dan kenapa `errors.Unwrap` berhenti di `errors.Join`.

**Red flag yang harus dihindari:**

- Membandingkan `err.Error()` dengan string (`strings.Contains(err.Error(), "not found")`). Rapuh dan rusak begitu pesan diubah.
- Membungkus di setiap lapisan dengan pesan yang mengulang ("failed to get user: failed to query user: failed to scan user").
- Mengatakan `errors.Join` untuk menambah konteks.
- Tidak tahu bahwa `fmt.Errorf("...: %w", nil)` menghasilkan error non-nil.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari model: "Error adalah nilai. Wrapping membentuk pohon. `Is`/`As` menelusuri pohon itu depth-first."
2. Tunjukkan dengan contoh kecil: `fmt.Errorf("x: %w", io.EOF)` lalu `==` vs `errors.Is`.
3. Naik ke desain: "Tapi `%w` itu janji API, jadi di repository saya terjemahkan `sql.ErrNoRows` ke `ErrUserNotFound`."
4. Tutup dengan praktik: pesan huruf kecil tanpa duplikasi, `go vet` di CI.

**Pertanyaan balik yang bagus:** "Di codebase kalian, error domain didefinisikan di package mana, dan di lapisan mana error diterjemahkan ke status HTTP?" Ini menunjukkan kamu memikirkan arsitektur error, bukan hanya sintaks, dan menjadi jembatan ke topik berikutnya.

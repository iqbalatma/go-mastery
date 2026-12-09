# Latihan: Wrapping, errors.Is/As & errors.Join

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/03-errors/01-wrapping/`.

**File pendukung:** `pendukung.go` berisi `ErrNotFound`, `Pendaftaran`, dan `FieldError`. Kamu tidak perlu mengubahnya, cukup dipakai.

**Aturan main:** di Soal 1, Soal 4, dan Soal 5, **jangan** memanggil `errors.Is`, `errors.As`, `errors.AsType`, atau `errors.Unwrap`. Tujuannya supaya kamu menulis sendiri penelusuran rantai dan pohon error. Di soal lain, semua isi `errors` dan `fmt` boleh dipakai.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (membuat error, membungkus dengan `%w`). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — CekUmur ⭐

**Test:** `TestPemanasan01CekUmur`

Kembalikan `nil` jika `0 <= umur <= 150`. Selain itu, kembalikan error dengan pesan **persis** `umur tidak valid: <umur>`.

```go
CekUmur(25)   // nil
CekUmur(0)    // nil
CekUmur(-3)   // error: "umur tidak valid: -3"
CekUmur(151)  // error: "umur tidak valid: 151"
```

<details><summary>Petunjuk</summary>

`fmt.Errorf` dengan `%d` membuat error berisi angka. Untuk jalur sukses, tulis `return nil` secara literal.

</details>

---

## Pemanasan 2 — Bungkus ⭐

**Test:** `TestPemanasan02Bungkus`

Tambahkan konteks `op` ke `err` sehingga pesannya menjadi `<op>: <pesan err>`, **tanpa** memutus hubungan dengan `err`.

```go
dasar := errors.New("disk penuh")
w := Bungkus("simpan order", dasar)
fmt.Println(w)                  // simpan order: disk penuh
fmt.Println(errors.Is(w, dasar)) // true
fmt.Println(errors.Unwrap(w) == dasar) // true

Bungkus("simpan", nil) // nil, bukan error berpesan "simpan: %!w(<nil>)"
```

<details><summary>Petunjuk</summary>

Verb `%w`, bukan `%v`. Cek `err == nil` lebih dulu: `fmt.Errorf` dengan `%w` dan argumen nil tetap mengembalikan error non-nil.

</details>

---

## Soal 1 — Rantai ⭐

**Test:** `TestSoal01Rantai`

Kembalikan pesan setiap error di sepanjang rantai `Unwrap() error`, dari luar ke dalam, termasuk `err` itu sendiri.

```go
a := errors.New("a")
Rantai(fmt.Errorf("c: %w", fmt.Errorf("b: %w", a)))
// ["c: b: a", "b: a", "a"]

Rantai(fmt.Errorf("x: %w", fmt.Errorf("y: %v", a)))
// ["x: y: a", "y: a"]          ← %v memutus rantai

Rantai(fmt.Errorf("x: %w", errors.Join(a, b)))
// ["x: a\nb", "a\nb"]          ← Join punya Unwrap() []error: dianggap ujung

Rantai(nil) // nil
```

Edge case: tipe kustom yang `Unwrap()`-nya mengembalikan `nil` harus berhenti tanpa panic.

<details><summary>Petunjuk</summary>

Loop selama `err != nil`: catat `err.Error()`, lalu `u, ok := err.(interface{ Unwrap() error })`. Jika `!ok`, berhenti. Jika ok, `err = u.Unwrap()`. Ingat bahwa `errors.Join` tidak punya `Unwrap() error`, jadi type assertion-nya otomatis gagal.

</details>

---

## Soal 2 — NotFoundError ⭐⭐

**Test:** `TestSoal02NotFoundError`

Lengkapi tipe `*NotFoundError`:

- `Error()` → `"<Resource> <ID> tidak ditemukan"`.
- `Is(target error) bool` → `true` **hanya** jika `target` adalah `ErrNotFound` (identitas, bukan pesan yang sama).

Hasilnya, handler bisa memakai `errors.Is(err, ErrNotFound)` untuk memilih status 404, sementara log masih bisa mengambil detailnya dengan `errors.As`:

```go
e := &NotFoundError{Resource: "user", ID: "42"}
w := fmt.Errorf("handler: %w", fmt.Errorf("service: %w", e))

fmt.Println(w)                          // handler: service: user 42 tidak ditemukan
fmt.Println(errors.Is(w, ErrNotFound))  // true
var nf *NotFoundError
fmt.Println(errors.As(w, &nf), nf.ID)   // true 42
fmt.Println(errors.Is(e, errors.New("not found"))) // false
```

<details><summary>Petunjuk</summary>

`Is` cukup `return target == ErrNotFound`. Jangan memanggil `Unwrap` atau `errors.Is` di dalam method `Is`: penelusuran adalah tugas `errors.Is` (lihat materi bagian 4, "Kontrak method Is").

</details>

---

## Soal 3 — ValidasiPendaftaran ⭐⭐

**Test:** `TestSoal03ValidasiPendaftaran`

Periksa semua field dan kembalikan **semua** kesalahan sekaligus dengan `errors.Join`, setiap kesalahan berupa `*FieldError`, dengan urutan nama → email → umur.

| Kondisi | FieldError |
|---|---|
| `Nama == ""` | `{"nama", "wajib diisi"}` |
| `Email == ""` | `{"email", "wajib diisi"}` |
| Email tanpa `@` | `{"email", "format tidak valid"}` |
| `Umur < 17` | `{"umur", "minimal 17"}` |

```go
err := ValidasiPendaftaran(Pendaftaran{})
fmt.Println(err)
// nama: wajib diisi
// email: wajib diisi
// umur: minimal 17

ValidasiPendaftaran(Pendaftaran{Nama: "Budi", Email: "budi@contoh.id", Umur: 17}) // nil
```

Test memeriksa bahwa hasilnya punya `Unwrap() []error`, jumlah dan urutan anaknya, dan bahwa `errors.As` menemukan `*FieldError` pertama. Untuk data valid, hasilnya harus benar-benar `nil`.

<details><summary>Petunjuk</summary>

Kumpulkan ke `var errs []error`, lalu `return errors.Join(errs...)`. Kalau `errs` kosong, `errors.Join` sudah mengembalikan `nil`. Email kosong dan email tanpa `@` adalah dua kondisi yang saling eksklusif: pakai `switch`.

</details>

---

## Soal 4 — Walk ⭐⭐

**Test:** `TestSoal04Walk`

Telusuri pohon error dengan urutan yang **sama** dengan `errors.Is`/`errors.As`: depth-first, pre-order. Panggil `fn` untuk setiap simpul. Jika `fn` mengembalikan `false`, **seluruh** penelusuran berhenti.

```
            A
          ┌─┴──────┐
          B        C
          │
          D
```

```go
Walk(pohon, fn)                       // fn dipanggil untuk A, B, D, C
Walk(pohon, fn yang false di "D")     // A, B, D  (C tidak boleh dikunjungi)
Walk(nil, fn)                         // fn tidak dipanggil
```

Edge case: anak `nil` (dari `Unwrap() error` yang mengembalikan nil, atau di dalam `Unwrap() []error`) dilewati.

Test terakhir memastikan `*FieldError` pertama yang kamu temukan dengan `Walk` sama dengan yang ditemukan `errors.As`.

<details><summary>Petunjuk</summary>

Tulis fungsi rekursif pembantu yang **mengembalikan bool**: `false` berarti "sudah disuruh berhenti". Setelah memanggil rekursi untuk setiap anak, jika hasilnya `false`, langsung `return false` ke atas. Tanpa nilai kembalian ini, berhenti di `D` tidak akan mencegah kunjungan ke `C`.

</details>

---

## Soal 5 — Is buatan sendiri ⭐⭐⭐

**Test:** `TestSoal05Is`

Implementasikan ulang `errors.Is`. Test membandingkan hasilmu dengan `errors.Is` asli untuk 20 kasus, termasuk:

- `nil` di salah satu atau kedua sisi.
- Rantai `%w`, beberapa `%w`, dan `errors.Join` bersarang.
- Tipe dengan method `Is` (termasuk `syscall.ENOENT` yang setara dengan `fs.ErrNotExist`).
- Target yang **tidak comparable** (tipe error berbasis slice): tidak boleh panic.

```go
Is(fmt.Errorf("open: %w", syscall.ENOENT), fs.ErrNotExist) // true
Is(errSlice{"x"}, errSlice{"x"})                            // false, tanpa panic
```

<details><summary>Petunjuk</summary>

Kamu sudah punya `Walk`. Untuk setiap simpul, cocok jika `targetComparable && e == target`, atau `e` punya method `Is(error) bool` yang mengembalikan true. Hitung `targetComparable` sekali dengan `reflect.TypeOf(target).Comparable()`. Kasus nil ditangani di awal: `if err == nil || target == nil { return err == target }`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Implementasikan `AsType[E error](err error) (E, bool)` memakai `Walk`, lalu bandingkan dengan source `errors.AsType` di `$(go env GOROOT)/src/errors/wrap.go`. Bagaimana source asli menangani method `As(any) bool`?
2. Ubah `ValidasiPendaftaran` sehingga handler bisa menghasilkan JSON `{"errors": {"nama": "wajib diisi", ...}}`. Fungsi apa yang kamu butuhkan untuk mengekstrak semua `*FieldError` dari pohon?
3. Tulis benchmark `errors.Is` untuk rantai 3 lapis vs 30 lapis, dan `errors.As` vs `errors.AsType`.

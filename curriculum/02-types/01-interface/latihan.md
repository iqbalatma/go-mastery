# Latihan: Interface dari Dalam: itab, Dynamic Dispatch & nil Interface

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/02-types/01-interface/`.

Tipe pendukung (`Status`, `User`, `ValidationError`, `Akun`, `Penamaan`, `PengubahNama`, dan fungsi `cekNama`/`cekEmail`/`cekUmur`) ada di `pendukung.go`. Kamu **tidak perlu** mengubah file itu, cukup baca isinya. Jangan ubah `soal_test.go`.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (type switch, memenuhi interface). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — Describe ⭐

**Test:** `TestPemanasan01Describe`

Deskripsikan isi `v` dengan **type switch**:

| Isi `v` | Hasil |
|---|---|
| `nil` | `nil` |
| `42` (int) | `int 42` |
| `"halo"` | `string "halo"` (pakai `%q`) |
| `true` | `bool true` |
| `[]int{1, 2, 3}` | `[]int len=3` |
| `Status(1)` (memenuhi `fmt.Stringer`) | `stringer aktif` |
| `3.5` | `lain float64` |
| `int64(42)` | `lain int64` |

Perhatikan `Status` tipenya **bukan** `int`, walaupun dasarnya `int`. Ia masuk ke case `fmt.Stringer`.

<details><summary>Petunjuk</summary>

`switch t := v.(type) { case nil: ... case int: ... case fmt.Stringer: ... default: ... }`. Di case satu tipe, `t` sudah bertipe spesifik. Untuk nama tipe di `default`, pakai `fmt.Sprintf("lain %T", t)`.

</details>

---

## Pemanasan 2 — TotalLuas ⭐

**Test:** `TestPemanasan02TotalLuas`

Lengkapi method `Luas()` milik `Persegi` (sisi × sisi) dan `Lingkaran` (π × r²), lalu `TotalLuas(bs []Bangun) float64` yang menjumlahkan luas semua bangun.

```go
TotalLuas([]Bangun{Persegi{2}, Lingkaran{1}}) // 4 + π ≈ 7.1416
TotalLuas(nil)                                // 0
```

Perhatikan baris `var _ Bangun = Persegi{}` di `soal.go`. Coba ganti receiver `Luas` milik `Persegi` menjadi `*Persegi` lalu build. Baca pesan error-nya, lalu kembalikan.

<details><summary>Petunjuk</summary>

`TotalLuas` cukup `for _, b := range bs { total += b.Luas() }`. Itulah dynamic dispatch: kode yang sama memanggil method yang berbeda tergantung isi interface. Pakai `math.Pi`.

</details>

---

## Soal 1 — Validate (jebakan nil error) ⭐

**Test:** `TestSoal01Validate`

Jalankan `cekNama`, `cekEmail`, lalu `cekUmur` (ada di `pendukung.go`) **dengan urutan itu**, dan kembalikan kegagalan pertama sebagai `error`. Ketiganya mengembalikan `*ValidationError`, **bukan** `error`.

```go
Validate(User{Nama: "Budi", Email: "budi@x.id", Umur: 20}) // nil   (harus err == nil!)
Validate(User{Nama: "Ani", Email: "ani.x.id", Umur: 30})   // email: format tidak valid
Validate(User{})                                           // nama: wajib diisi
```

Test memeriksa `err == nil` untuk user yang valid. Implementasi yang "kelihatan benar" ini **gagal**:

```go
var err *ValidationError
for _, f := range checks {
    if err = f(u); err != nil {
        break
    }
}
return err
```

Pahami kenapa sebelum menulis versimu.

<details><summary>Petunjuk</summary>

Bandingkan hasil `cekX(u)` dengan `nil` **saat masih bertipe `*ValidationError`**, dan kembalikan hanya jika tidak nil. Di akhir, tulis `return nil` secara literal. Lihat Pendalaman bagian 6.

</details>

---

## Soal 2 — Kemampuan (method set) ⭐

**Test:** `TestSoal02Kemampuan`

Kembalikan nama-nama interface yang dipenuhi `v`, dengan urutan tetap `"fmt.Stringer"`, `"error"`, `"Penamaan"`, `"PengubahNama"`. Jika tidak ada satu pun (atau `v` nil), kembalikan slice kosong **non-nil**.

```go
Kemampuan(Akun{"a"})            // [Penamaan]
Kemampuan(&Akun{"a"})           // [Penamaan PengubahNama]
Kemampuan(&ValidationError{})   // [error]
Kemampuan(ValidationError{})    // []   ← Error() memakai receiver pointer
Kemampuan(new(Status))          // [fmt.Stringer] ← *T mendapat method receiver T
```

<details><summary>Petunjuk</summary>

Empat type assertion ke interface dengan bentuk comma-ok: `if _, ok := v.(fmt.Stringer); ok { ... }`. Mulai dari `out := []string{}` supaya hasilnya non-nil. Hasil test ini adalah tabel method set `T` vs `*T` dari Pendalaman bagian 8.

</details>

---

## Soal 3 — IsNil ⭐⭐

**Test:** `TestSoal03IsNil`

`v == nil` hanya mendeteksi interface yang benar-benar kosong. Tulis `IsNil(v any) bool` yang juga mendeteksi interface yang **berisi** nilai nil:

| `v` | Hasil |
|---|---|
| `nil` | `true` |
| `(*int)(nil)`, `(*ValidationError)(nil)` | `true` |
| `error` berisi `*ValidationError` nil | `true` |
| map/slice/chan/func nil | `true` |
| `0`, `""`, `struct{}{}`, `[2]int{}` | `false` (tipe ini tidak bisa nil) |
| `[]int{}`, `map[string]int{}`, `&x` | `false` |

Fungsi ini tidak boleh panic untuk input apa pun.

<details><summary>Petunjuk</summary>

Cek `v == nil` dulu. Lalu pakai `reflect.ValueOf(v)`, periksa `Kind()`: hanya untuk `Pointer`, `Map`, `Slice`, `Chan`, `Func`, `Interface` (dan `UnsafePointer`) kamu boleh memanggil `IsNil()`. Memanggil `IsNil()` pada `Int` atau `Struct` akan panic.

</details>

---

## Soal 4 — SafeEqual ⭐⭐

**Test:** `TestSoal04SafeEqual`

`a == b` pada dua `any` bisa panic saat runtime. Tulis `SafeEqual(a, b any) (bool, error)` yang mengikuti semantik `==` persis, tetapi mengembalikan `(false, ErrNotComparable)` alih-alih panic.

```go
SafeEqual(1, 1)                   // true,  nil
SafeEqual(1, int64(1))            // false, nil   (tipe dinamis beda)
SafeEqual([]int{1}, []int{1})     // false, ErrNotComparable
SafeEqual([]int{1}, "x")          // false, nil   (tipe beda → tidak panic!)
SafeEqual(wadah{[]int{1}}, wadah{[]int{1}}) // false, ErrNotComparable
                                  // wadah = struct{ X any }
```

Kasus terakhir penting: `reflect.TypeOf(v).Comparable()` bernilai `true` untuk `struct{ X any }`, padahal perbandingannya tetap bisa panic karena isi field `X`.

<details><summary>Petunjuk</summary>

Cara paling sederhana dan paling akurat: lakukan `a == b` di dalam fungsi yang punya `defer` + `recover()`. Pakai **named result** (`func SafeEqual(a, b any) (eq bool, err error)`) supaya fungsi `defer` bisa mengubah nilai kembalian saat panic tertangkap. Alternatifnya `reflect.ValueOf(a).Comparable()` (Go 1.20+), tapi ingat aturan "tipe berbeda → false tanpa panic".

</details>

---

## Soal 5 — Dispatcher berdasarkan tipe ⭐⭐⭐

**Test:** `TestSoal05Dispatcher`

Pola ini dipakai di event bus, message consumer (Kafka/NATS), dan router command: handler dipilih berdasarkan **tipe dinamis** pesan.

Lengkapi `Dispatcher`, fungsi generik `Register[T](d, fn)`, dan method `Dispatch(v)`:

1. Jika ada handler untuk tipe dinamis `v` **persis**, pakai itu.
2. Jika tidak, periksa handler yang didaftarkan untuk tipe **interface**, sesuai urutan pendaftaran. Pakai yang pertama yang dipenuhi `v`.
3. Tidak ada yang cocok, atau `v == nil`: kembalikan `("", false)`.
4. Mendaftarkan tipe yang sama dua kali **mengganti** handler lama (posisi dalam urutan tetap).
5. Zero value `Dispatcher` langsung bisa dipakai.

```go
var d Dispatcher
Register(&d, func(n int) string { return fmt.Sprint("int ", n) })
Register(&d, func(e error) string { return "error " + e.Error() })
Register(&d, func(ve *ValidationError) string { return "validasi " + ve.Field })

d.Dispatch(5)                               // "int 5", true
d.Dispatch(&ValidationError{Field: "email"}) // "validasi email", true  (persis menang)
d.Dispatch(errors.New("boom"))              // "error boom", true      (lewat interface)
d.Dispatch(int64(5))                        // "", false
```

<details><summary>Petunjuk</summary>

- Ambil tipe `T` dengan `reflect.TypeFor[T]()` (Go 1.22+), dan tipe dinamis `v` dengan `reflect.TypeOf(v)`.
- Simpan handler dalam bentuk seragam `func(any) string { return fn(v.(T)) }`. Type assertion `v.(T)` bekerja untuk `T` konkret maupun interface.
- Pisahkan penyimpanan: `map[reflect.Type]func(any) string` untuk tipe konkret, dan slice berurutan untuk tipe interface (`t.Kind() == reflect.Interface`).
- Cek kecocokan interface dengan `tipeDinamis.Implements(tipeInterface)`.
- Lazy init map di `Register` supaya zero value bisa dipakai.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis benchmark yang memanggil method lewat interface vs langsung, lalu jalankan `go build -gcflags='-m'` untuk melihat mana yang di-inline dan mana yang escape.
2. Buat `Dispatcher` aman dipakai banyak goroutine (`Register` saat startup, `Dispatch` dari banyak request). Apakah `sync.RWMutex` atau `atomic.Pointer` ke map yang immutable lebih cocok?
3. Cari di codebase kerjamu: adakah fungsi yang mengembalikan `*SomeError` atau menyimpan error di variabel bertipe konkret? Tambahkan juga `var _ I = (*T)(nil)` untuk tipe yang sengaja memenuhi interface.

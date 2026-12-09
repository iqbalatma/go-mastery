# Latihan: Struct: Zero Value, Layout Memori & Embedding

Semua soal ada di `soal.go`. Tiap soal berisi stub bertanda `// TODO: implementasikan`. Edit file itu di editor kamu, lalu klik **Jalankan Test** di aplikasi, atau jalankan dari root proyek:

```bash
go test -race ./curriculum/01-internals/05-struct/
# satu soal saja:
go test -race -run TestSoal03 ./curriculum/01-internals/05-struct/
```

Mulai dari **Pemanasan 1–2** (latihan ringan untuk bagian 🌱 Dasar di materi), lalu lanjut ke Soal 1–6, yang disusun dari mudah ke sulit. Test dijalankan dengan `-race`, jadi kode concurrent yang tidak aman akan gagal walaupun hasilnya kebetulan benar.

---

## Pemanasan 1 — Config dengan Nilai Default ⭐

**Test:** `TestPemanasan01ConfigAddr`

Latihan ringan tentang **zero value**. Struct `Config` punya field `Host string` dan `Port int`. Implementasikan method `Addr()` yang mengembalikan `"host:port"`, dengan aturan berikut:

- `Host` kosong (`""`) → pakai `"localhost"`
- `Port` nol (`0`) → pakai `8080`

```go
Config{}.Addr()                                // "localhost:8080"
Config{Host: "api.local"}.Addr()               // "api.local:8080"
Config{Port: 3000}.Addr()                      // "localhost:3000"
Config{Host: "10.0.0.1", Port: 9000}.Addr()    // "10.0.0.1:9000"
```

Perhatikan: `var c Config` langsung bisa dipakai tanpa constructor. Inilah inti dari "zero value yang berguna".

<details><summary>Petunjuk</summary>

Salin field ke variabel lokal, ganti yang masih zero value dengan default, lalu gabungkan. `fmt.Sprintf("%s:%d", host, port)` sudah cukup. (Di kode produksi, `net.JoinHostPort` lebih tepat karena menangani alamat IPv6.) Karena receiver-nya value, mengubah `c.Host` di dalam method juga tidak akan memengaruhi pemanggil.

</details>

---

## Pemanasan 2 — Hitung Titik Unik ⭐

**Test:** `TestPemanasan02CountUnique`

Latihan ringan tentang **struct yang comparable**. `Point` berisi `X, Y int`. Semua field-nya comparable, jadi `Point` bisa dibandingkan dengan `==` dan dipakai sebagai **key map**. Hitung berapa titik yang berbeda di dalam slice.

```go
CountUnique([]Point{{1, 2}, {3, 4}, {1, 2}})  // 2
CountUnique([]Point{{1, 2}, {2, 1}})          // 2  (urutan X,Y penting)
CountUnique(nil)                              // 0
```

<details><summary>Petunjuk</summary>

Buat `seen := map[Point]bool{}` (atau `map[Point]struct{}`), masukkan setiap titik, lalu kembalikan `len(seen)`. Map tidak menyimpan key ganda, jadi duplikat otomatis tersaring.

</details>

---

## Soal 1 — Susun Ulang Field ⭐

**Test:** `TestSoal01SusunUlangField`

Struct `Event` di `soal.go` berukuran **64 byte** karena padding. Susun ulang urutan field-nya sehingga `unsafe.Sizeof(Event{})` menjadi **48 byte** di arsitektur 64-bit.

Aturan:
- Nama dan tipe tiap field **tidak boleh** diubah.
- Tidak boleh menambah atau menghapus field (test memeriksanya dengan reflection).

Sebelum mengubah apa pun, hitung dulu di kertas offset tiap field pada urutan awal, lalu buktikan kenapa hasilnya 64. Setelah itu hitung kenapa 48 adalah ukuran minimum.

<details><summary>Petunjuk</summary>

Ukuran: `string` 16, `int64`/`float64` 8, `int32` 4, `uint16` 2, `bool`/`uint8` 1. Total data = 16+8+8+4+2+1+1+1 = 41 byte, lalu dibulatkan ke kelipatan 8 (alignment terbesar), hasilnya 48. Urutkan dari alignment terbesar ke terkecil.

</details>

---

## Soal 2 — Stack dengan Zero Value Berguna ⭐

**Test:** `TestSoal02StackZeroValue`

Implementasikan `Stack[T any]` (LIFO) dengan method `Push`, `Pop`, `Peek`, `Len`.

Syarat:
- `var s Stack[int]` langsung bisa dipakai, **tanpa** constructor.
- `Pop`/`Peek` pada stack kosong mengembalikan `(zero value T, false)`. Tidak boleh panic.
- `Peek` tidak mengubah isi stack.
- Stack bisa dipakai lagi setelah dikosongkan, dan bisa menjadi field struct lain.

```go
var s Stack[string]
s.Push("a"); s.Push("b")
s.Pop() // "b", true
s.Len() // 1
```

<details><summary>Petunjuk</summary>

Satu field `[]T` sudah cukup, karena `append` ke nil slice aman. Pakai pointer receiver. Bonus: saat `Pop`, isi slot terakhir dengan zero value sebelum memotong slice. Kalau `T` berisi pointer, slot itu tetap menahan objek dari garbage collector selama backing array masih hidup (memory leak halus).

</details>

---

## Soal 3 — SafeSet: Aman Concurrent, Zero Value Berguna ⭐⭐

**Test:** `TestSoal03SafeSet`

Implementasikan `SafeSet`, himpunan string yang aman dipakai banyak goroutine, dengan method:

- `Add(s) bool`: `true` bila `s` baru ditambahkan, `false` bila sudah ada
- `Has(s) bool`
- `Remove(s) bool`: `true` bila `s` tadinya ada
- `Len() int`

Syarat:
- Zero value langsung bisa dipakai (`var s SafeSet`).
- Lolos race detector saat 50 goroutine memanggil `Add`/`Has`/`Len` bersamaan.
- `Add` harus atomik: kalau 50 goroutine menambahkan elemen yang sama, **tepat satu** yang mendapat `true`.
- `*SafeSet` **tidak boleh** punya method publik `Lock`, `Unlock`, `RLock`, `RUnlock`, atau `TryLock`. Test memeriksanya dengan reflection.

<details><summary>Petunjuk</summary>

Field `mu sync.RWMutex` (bernama, bukan embedding) dan `m map[string]struct{}`. Lazy init map **di dalam** `Lock()`. Cek keberadaan dan menulis harus terjadi di dalam satu critical section yang sama. Kalau kamu cek di `RLock` lalu menulis di `Lock` terpisah, dua goroutine bisa sama-sama mendapat `true`.

</details>

---

## Soal 4 — Functional Options ⭐⭐

**Test:** `TestSoal04FunctionalOptions`

Implementasikan `NewServer(addr string, opts ...Option) (*Server, error)` dan option `WithTimeout`, `WithMaxConn`, `WithTLS`.

Spesifikasi:
- Default: `timeout = 30s`, `maxConn = 100`, `tls = false`.
- Option diterapkan **berurutan**. Kalau option yang sama dipakai dua kali, yang terakhir menang.
- Error bila:
  - `addr == ""`
  - `WithTimeout(d)` dengan `d <= 0`
  - `WithMaxConn(n)` dengan `n < 1`
- Saat error, kembalikan `nil, err`. Jangan pernah mengembalikan Server setengah jadi.

```go
s, err := NewServer(":443", WithTimeout(5*time.Second), WithTLS())
// s = &Server{addr: ":443", timeout: 5s, maxConn: 100, tls: true}
```

<details><summary>Petunjuk</summary>

Buat `&Server{...}` berisi default dulu, lalu loop `opts` dan panggil `opt(s)`. Validasi ada **di dalam closure option**. Itulah keunggulan pola ini: tiap option bertanggung jawab atas inputnya sendiri.

</details>

---

## Soal 5 — Dedupe dengan Struct sebagai Map Key ⭐⭐

**Test:** `TestSoal05DedupeVisits`

`Visit` **tidak comparable** karena punya field `Tags []string`, jadi tidak bisa langsung dijadikan map key. Implementasikan `DedupeVisits(vs []Visit) []Visit` yang membuang duplikat berdasarkan pasangan `(UserID, Path)`.

Syarat:
- Pertahankan kemunculan **pertama** dan urutan aslinya.
- **Jangan** memodifikasi slice input.
- Input `nil` atau kosong menghasilkan slice dengan panjang 0.

```go
in := []Visit{{1, "/a", []string{"x"}}, {2, "/a", nil}, {1, "/a", []string{"dupe"}}}
DedupeVisits(in) // [{1 /a [x]} {2 /a []}]
```

Jangan memakai `fmt.Sprintf` sebagai key. Cari cara yang type-safe dan bebas alokasi string.

<details><summary>Petunjuk</summary>

Definisikan struct lokal `type key struct{ UserID int; Path string }`. Struct itu comparable, jadi bisa jadi key `map[key]struct{}`. Hasil ditampung di slice **baru**, bukan teknik filter in-place `vs[:0]`, karena teknik itu menimpa input.

</details>

---

## Soal 6 — Embedding & Override Method ⭐⭐⭐

**Test:** `TestSoal06EmbeddingOverride`

`RateLimitedNotifier` meng-embed `*BaseNotifier`. Implementasikan dua method yang meng-*override* method promosi:

**`Notify(to, msg string) error`**
- Meneruskan ke `BaseNotifier` selama jumlah pesan yang **berhasil** dikirim ke `to` belum mencapai `Limit`.
- Setelah batas tercapai, kembalikan `ErrRateLimited` **tanpa** mengirim.
- Kuota dihitung **per penerima**.
- `Limit <= 0` berarti tanpa batas.
- `RateLimitedNotifier{BaseNotifier: b, Limit: 2}` (dibuat dengan struct literal, tanpa constructor) harus langsung bekerja. Field tambahan yang kamu buat harus aman sebagai zero value.

**`Name() string`**
- Mengembalikan `"ratelimited(" + <nama notifier yang dibungkus> + ")"`, yaitu `"ratelimited(base)"`.

Selain itu, `*RateLimitedNotifier` harus memenuhi interface `Notifier`, dan field promosi `r.Sent` tetap bisa diakses.

<details><summary>Petunjuk</summary>

Tambah field `counts map[string]int` dengan lazy init. Untuk memanggil versi "asli" dari method yang kamu override, tulis eksplisit `r.BaseNotifier.Notify(...)`. Kalau kamu menulis `r.Notify(...)`, method itu memanggil dirinya sendiri (rekursi tak berhingga). Go tidak punya `super`, dan embedding bukan inheritance.

</details>

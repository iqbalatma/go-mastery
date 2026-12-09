# Mengurangi Alokasi

Di topik pprof kamu melihat fungsi yang 20× lebih lambat hanya karena alokasi berlebihan. Di Go, **alokasi heap adalah sumber biaya tersembunyi yang paling umum**: setiap alokasi memakan waktu allocator, dan setiap byte yang dialokasikan menambah kerja garbage collector. Topik ini mengajarkan cara melihat alokasi (escape analysis, `-benchmem`, `AllocsPerRun`), teknik menguranginya, dan yang sama pentingnya: **kapan tidak perlu repot**.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan beda stack dan heap, dan kenapa alokasi heap punya biaya.
- **(Dasar)** Mengukur alokasi dengan `go test -benchmem` dan `testing.AllocsPerRun`.
- **(Dasar)** Memakai pre-allocation (`make` dengan kapasitas) dan `strings.Builder`.
- Membaca output `go build -gcflags=-m` dan tahu apa yang membuat variabel "escape" ke heap.
- Menulis fungsi dengan pola `AppendXxx(dst []byte, ...) []byte` dan memakai `strconv.Append*`.
- Menghindari boxing ke interface (`fmt`, `any`) di hot path.
- Memakai `sync.Pool` dengan benar, termasuk jebakannya.
- Memilih layout data yang ramah GC (nilai vs pointer, struct of arrays).
- Memutuskan kapan optimasi alokasi **tidak** sepadan.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Semua angka benchmark berasal dari run nyata di **Apple M4 (darwin/arm64), Go 1.26.0**.

---

## 🌱 Dasar

### Analogi: meja kerja dan gudang

Bayangkan kamu bekerja di sebuah **meja**. Barang yang hanya kamu butuhkan selama satu tugas kamu taruh di meja. Saat tugas selesai, meja langsung bersih: cukup sapu semuanya sekaligus. Cepat dan gratis.

Barang yang harus **bertahan setelah tugas selesai** (misalnya diserahkan ke orang lain) harus disimpan di **gudang**. Menyimpan ke gudang butuh mencari rak kosong, dan secara berkala ada petugas kebersihan yang berkeliling gudang memeriksa barang mana yang sudah tidak dipakai siapa pun.

- **Meja = stack.** Setiap pemanggilan fungsi punya "meja"-nya sendiri. Variabel lokal di sana hilang otomatis saat fungsi selesai.
- **Gudang = heap.** Data yang hidupnya lebih lama dari fungsi pembuatnya, atau yang ukurannya tidak diketahui saat compile, disimpan di sini.
- **Petugas kebersihan = garbage collector (GC).** Makin banyak barang masuk gudang, makin sering dan makin lama ia bekerja.

Di Go, **kamu tidak memilih** stack atau heap secara langsung. Compiler yang memutuskan lewat **escape analysis**. Tugasmu adalah menulis kode yang tidak memaksa compiler mengirim barang ke gudang tanpa alasan.

### Kenapa alokasi heap mahal?

1. **Biaya langsung:** allocator harus mencari ruang kosong (puluhan nanodetik per alokasi kecil).
2. **Biaya GC:** setiap byte yang dialokasikan mendekatkan GC berikutnya. Program yang mengalokasikan 1 GB/detik memicu GC jauh lebih sering daripada yang mengalokasikan 10 MB/detik.
3. **Biaya cache CPU:** data yang tersebar di heap lebih lambat dibaca daripada data yang berdempetan.

### Mengukur: `-benchmem`

```go
func BenchmarkSprintf(b *testing.B) {
    for i := 0; b.Loop(); i++ {
        sink = fmt.Sprintf("id=%d", i)
    }
}

func BenchmarkAppendInt(b *testing.B) {
    buf := make([]byte, 0, 32)
    for i := 0; b.Loop(); i++ {
        buf = strconv.AppendInt(append(buf[:0], "id="...), int64(i), 10)
    }
}
```

```
go test -run='^$' -bench=. -benchmem
```

Output:

```
BenchmarkSprintf-10      	31283469	        39.09 ns/op	      23 B/op	       2 allocs/op
BenchmarkAppendInt-10    	189635672	         6.551 ns/op	       0 B/op	       0 allocs/op
```

Dua kolom terakhir berasal dari `-benchmem`:

- **B/op**: rata-rata byte yang dialokasikan per operasi.
- **allocs/op**: rata-rata jumlah alokasi per operasi.

Versi `AppendInt` sekitar 6× lebih cepat dan **nol alokasi**, karena menulis ke buffer yang dipakai ulang.

### Mengukur di test: `testing.AllocsPerRun`

Benchmark bagus untuk angka waktu, tapi waktu bergantung mesin. **Jumlah alokasi** tidak. Kamu bisa mengunci perilaku ini di unit test:

```go
func TestAppendUserNoAlloc(t *testing.T) {
    buf := make([]byte, 0, 256)
    allocs := testing.AllocsPerRun(100, func() {
        buf = AppendUser(buf[:0], u)
    })
    if allocs != 0 {
        t.Errorf("AppendUser melakukan %.0f alokasi, mau 0", allocs)
    }
}
```

`AllocsPerRun` menjalankan fungsi sekali untuk pemanasan, lalu 100 kali, dan mengembalikan rata-rata jumlah alokasi. Hasilnya deterministik, jadi aman dipakai di CI. Semua soal di topik ini memakai cara ini.

### Teknik 1: pre-allocation

```go
// Tanpa kapasitas: slice tumbuh berkali-kali (alokasi + salin setiap penuh)
var s []int
for i := range 1000 {
    s = append(s, i)
}

// Dengan kapasitas: satu alokasi
s := make([]int, 0, 1000)
for i := range 1000 {
    s = append(s, i)
}
```

```
BenchmarkAppendNoPrealloc-10    	  395946	      3046 ns/op	   25208 B/op	      12 allocs/op
BenchmarkAppendPrealloc-10      	  575810	      2031 ns/op	    8192 B/op	       1 allocs/op
```

12 alokasi menjadi 1, dan total byte turun 3× (slice yang tumbuh meninggalkan backing array lama sebagai sampah). Berlaku juga untuk map: `make(map[K]V, n)`.

### Teknik 2: `strings.Builder`, bukan `+=` di loop

```go
s := ""
for _, w := range words {   // 1000 kata
    s += w + ","            // setiap iterasi: string BARU + salin semua isi lama
}
```

```go
var sb strings.Builder
for _, w := range words {
    sb.WriteString(w)
    sb.WriteByte(',')
}
s := sb.String()
```

```
BenchmarkConcatLoop-10    	    5514	    215485 ns/op	 3085143 B/op	    1000 allocs/op
BenchmarkBuilder-10       	  204505	      5857 ns/op	   24824 B/op	      14 allocs/op
```

37× lebih cepat. `+=` di loop membuat biaya O(n²) karena setiap langkah menyalin seluruh string sebelumnya. Satu atau dua `+` di luar loop tidak masalah; compiler menggabungkannya menjadi satu alokasi.

### Teknik 3: `strconv` alih-alih `fmt` untuk konversi sederhana

| Butuh | Hindari di hot path | Pakai |
|---|---|---|
| int → string | `fmt.Sprintf("%d", n)` | `strconv.Itoa(n)` |
| int → tambah ke buffer | `fmt.Fprintf(buf, "%d", n)` | `strconv.AppendInt(buf, n, 10)` |
| string → int | `fmt.Sscanf(s, "%d", &n)` | `strconv.Atoi(s)` |
| bool → string | `fmt.Sprint(b)` | `strconv.FormatBool(b)` |

`fmt` sangat fleksibel karena menerima `any`, tapi fleksibilitas itu dibayar dengan alokasi dan refleksi.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Stack** | Memori per goroutine untuk variabel lokal. Alokasi dan pembebasannya hampir gratis. |
| **Heap** | Memori bersama untuk data yang hidup lebih lama dari fungsi pembuatnya. Dibersihkan GC. |
| **Alokasi** | Meminta memori heap baru. Yang dihitung `allocs/op` adalah alokasi heap. |
| **Escape analysis** | Analisis compiler untuk memutuskan apakah variabel boleh di stack atau harus "kabur" (escape) ke heap. |
| **Escape** | Variabel dipindah ke heap karena mungkin masih dipakai setelah fungsi selesai. |
| **Boxing** | Membungkus nilai konkret ke dalam interface (`any`). Sering memicu alokasi. |
| **Hot path** | Kode yang dijalankan sangat sering (per request, per baris, per pesan). |
| **Pre-allocation** | Memesan kapasitas di awal (`make([]T, 0, n)`) supaya tidak tumbuh berkali-kali. |
| **Pool** | Tempat menyimpan objek bekas supaya bisa dipakai ulang (`sync.Pool`). |
| **B/op, allocs/op** | Byte dan jumlah alokasi per operasi, dilaporkan oleh `-benchmem`. |
| **Inlining** | Compiler menyalin isi fungsi kecil ke pemanggilnya. Sering membuat escape analysis lebih baik. |

### Cek pemahaman

**1.** `BenchmarkX` melaporkan `0 B/op 0 allocs/op` tapi `120 ns/op`. Apakah fungsi itu pasti tidak memakai memori sama sekali?

<details><summary>Jawaban</summary>

Tidak. Ia tidak melakukan alokasi **heap**. Ia tetap bisa memakai stack (variabel lokal) dan memori yang sudah ada (buffer yang dipakai ulang). Yang nol adalah beban baru untuk allocator dan GC.

</details>

**2.** Kenapa `s += w` di dalam loop 1000 kali jauh lebih lambat daripada `strings.Builder`?

<details><summary>Jawaban</summary>

String di Go immutable. Setiap `+=` membuat string baru dan menyalin seluruh isi lama, sehingga total salinan tumbuh kuadratik (O(n²)), dan setiap string lama menjadi sampah. `strings.Builder` menulis ke satu buffer yang tumbuh secara teramortisasi.

</details>

**3.** Kamu tahu akan ada tepat `len(users)` elemen. Tulis deklarasi slice hasil yang hanya butuh satu alokasi.

<details><summary>Jawaban</summary>

`ids := make([]int64, 0, len(users))` lalu `append`. Atau `ids := make([]int64, len(users))` lalu isi lewat index `ids[i] = ...`.

</details>

**4.** Kenapa `testing.AllocsPerRun` lebih cocok untuk test otomatis di CI daripada `ns/op`?

<details><summary>Jawaban</summary>

Jumlah alokasi deterministik: sama di laptop, di CI, dan di mesin rekan kerja (untuk versi Go yang sama). `ns/op` bergantung pada CPU, beban mesin, dan noise, sehingga test berbasis waktu sering flaky.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Dari mana biaya alokasi berasal

```
  new(T) / make / &T{} / konversi ke interface / closure ...
          │
          ▼
  escape analysis (compile time) ──► tidak escape ──► STACK (gratis, hilang saat return)
          │
          │ escape
          ▼
  runtime.mallocgc (run time)
    ├─ ukuran kecil (≤ 32 KiB): ambil slot dari mcache per-P, per size class
    │     (cepat, tanpa lock pada kasus umum)
    ├─ objek tanpa pointer: span "noscan" → GC tidak perlu memindainya
    └─ ukuran besar: alokasi span khusus langsung dari heap (lebih mahal)
          │
          ▼
  heap tumbuh → mendekati target GOGC → GC berjalan (topik 03)
```

Biaya alokasi kecil memang hanya puluhan nanodetik. Masalahnya muncul di **skala**: handler yang melakukan 2.000 alokasi per request, dikali 5.000 request per detik, menghasilkan 10 juta alokasi per detik. Biaya GC kira-kira sebanding dengan:

- **seberapa sering** GC berjalan: ditentukan **laju alokasi** (byte/detik) dibanding ukuran heap hidup, dan
- **seberapa banyak** yang harus dipindai setiap kali: heap hidup yang **berisi pointer**.

Mengurangi alokasi menyerang faktor pertama. Mengurangi pointer menyerang faktor kedua (bagian 10).

---

## 2. Escape analysis dan `-gcflags=-m`

Compiler menandai variabel yang harus pindah ke heap. Kamu bisa melihat keputusannya:

```go
func newUserPtr(id int) *User {
    u := User{ID: id}
    return &u                   // pointer keluar dari fungsi
}

func newUserVal(id int) User {
    u := User{ID: id}
    return u                    // nilai disalin ke pemanggil
}

func local() int {
    xs := make([]int, 8)        // ukuran konstan, tidak keluar
    return sum(xs)
}

func dynamic(n int) int {
    xs := make([]int, n)        // ukuran tidak diketahui saat compile
    return sum(xs)
}

func logID(id int) {
    fmt.Println("id:", id)      // id dikonversi ke any
}

var global *User
func keep(u *User) { global = u } // parameter disimpan ke global

func closure() func() int {
    n := 0
    return func() int { n++; return n } // closure menangkap n dan keluar
}
```

```
go build -gcflags=-m .
```

Output (Go 1.26.0):

```
./esc.go:10:6: can inline newUserPtr
./esc.go:15:6: can inline newUserVal
./esc.go:30:12: inlining call to sum
./esc.go:39:13: inlining call to fmt.Println
./esc.go:11:2: moved to heap: u
./esc.go:20:10: xs does not escape
./esc.go:29:12: make([]int, 8) does not escape
./esc.go:34:12: make([]int, n) does not escape
./esc.go:39:13: ... argument does not escape
./esc.go:39:14: "id:" escapes to heap
./esc.go:39:21: id escapes to heap
./esc.go:44:11: leaking param: u
./esc.go:47:2: moved to heap: n
./esc.go:48:9: func literal escapes to heap
```

Cara membaca:

| Pesan | Arti |
|---|---|
| `moved to heap: u` | Variabel `u` dialokasikan di heap. |
| `does not escape` | Aman di stack. |
| `escapes to heap` | Nilai ini (sering: hasil konversi ke interface) disimpan di heap. **Belum tentu** berarti alokasi runtime, lihat di bawah. |
| `leaking param: u` | Parameter `u` "bocor" (disimpan ke tempat yang hidup lebih lama), jadi pemanggil harus menaruh argumennya di heap. |
| `can inline` / `inlining call to` | Fungsi kecil di-inline. Ini sering menyelamatkan alokasi, karena escape analysis bekerja di dalam satu fungsi setelah inlining. |

Untuk alasan detail, pakai `-gcflags='-m -m'` (lebih verbose).

### Memverifikasi dengan `AllocsPerRun`

`-m` adalah petunjuk; ukuran sebenarnya tetap harus diukur:

```
newUserPtr        1 alokasi     (moved to heap: u)
newUserVal        0
local             0
dynamic(4)        0
dynamic(8)        1
dynamic(100)      1
fmt.Fprintln(io.Discard, "id:", v)  v=7 → 0,  v=7000 → 1
```

Dua hal menarik:

- **`make([]int, n)` dengan n variabel:** compiler bilang "does not escape", tapi `dynamic(8)` tetap mengalokasi. Sejak Go 1.25, compiler menyediakan buffer kecil di stack (32 byte) untuk `make` berukuran variabel; jika `n` muat (4 × int = 32 byte), tidak ada alokasi heap, jika tidak, jatuh ke heap. Detail ini bisa berubah antar versi.
- **Boxing integer kecil gratis:** `v=7` tidak mengalokasi karena runtime punya tabel statis untuk nilai 0–255. `v=7000` mengalokasi 8 byte. String konstan seperti `"id:"` juga tidak dialokasi walau `-m` bilang "escapes to heap".

### Penyebab escape yang paling umum

1. Mengembalikan pointer ke variabel lokal (`return &u`).
2. Menyimpan pointer ke global, field struct yang escape, map, channel, atau slice di heap.
3. Konversi ke interface (`any`, `error`, `fmt.Stringer`) ketika compiler tidak bisa membuktikan nilainya tidak keluar, misalnya argumen ke `fmt.*`.
4. Closure yang menangkap variabel dan closure-nya sendiri keluar dari fungsi.
5. Ukuran tidak diketahui saat compile dan terlalu besar untuk buffer stack kecil, atau ukuran konstan yang sangat besar (lebih dari puluhan KiB).
6. Memanggil method lewat interface: compiler sering tidak tahu implementasinya, jadi argumen pointer dianggap escape. (PGO dan devirtualisasi kadang membantu.)

> **Aturan praktis:** "kembalikan nilai, terima pointer". Fungsi yang **menerima** `*T` atau `[]byte` dari pemanggil (dan tidak menyimpannya) membuat pemanggil bebas menaruhnya di stack. Fungsi yang **mengembalikan** `*T` baru hampir selalu mengalokasi.

---

## 3. Mengukur dengan benar

1. **Benchmark dengan `-benchmem`** dan **`-count=10`**, lalu bandingkan dengan `benchstat` (`go install golang.org/x/perf/cmd/benchstat@latest`). Satu run bisa menipu.
2. **`go test -memprofile mem.out`** lalu `go tool pprof -sample_index=alloc_objects -top mem.out` untuk mencari **siapa** yang mengalokasi.
3. **`testing.AllocsPerRun`** untuk mengunci jumlah alokasi di unit test.
4. **Simpan hasil ke variabel global (sink)** di benchmark dan di `AllocsPerRun`. Jika hasil dibuang (`_ = f()`), compiler bisa meng-inline lalu menaruh semuanya di stack atau menghapusnya, sehingga angka 0 alokasi yang kamu lihat tidak mencerminkan pemakaian nyata. Ini terjadi sungguhan saat menulis test topik ini: `_ = Squares(1000)` menghasilkan 0 alokasi, `sink = Squares(1000)` menghasilkan 1.

```go
var sink []int

allocs := testing.AllocsPerRun(50, func() { sink = Squares(1000) }) // 1
```

---

## 4. Pre-size slice dan map

Untuk slice, lihat topik Slice: `make([]T, 0, n)` mengubah ~log₂(n) alokasi menjadi 1.

Untuk map, efeknya bahkan lebih besar karena map yang tumbuh harus **memindahkan semua entri** (rehash):

```go
m := map[int]*User{}                    // tanpa hint
m := make(map[int]*User, len(users))    // dengan hint
```

Mengindeks 1000 user:

```
BenchmarkMapNoHint-10    	   40587	     29599 ns/op	   74456 B/op	      22 allocs/op
BenchmarkMapHint-10      	  157044	      7668 ns/op	   36992 B/op	       6 allocs/op
```

Hampir 4× lebih cepat dengan separuh memori. `AllocsPerRun` untuk berbagai ukuran:

| n | tanpa hint | dengan hint |
|---|---|---|
| 10 | 3 | 3 |
| 100 | 9 | 3 |
| 1000 | 20 | 5 |

Perhatikan juga bahwa contoh ini menyimpan `&users[i]` (pointer ke elemen slice yang sudah ada), bukan `&User{...}` baru. Itu nol alokasi tambahan per entri. (Ingat jebakan dari topik Slice: pointer ke elemen basi jika slice-nya di-`append` lalu pindah.)

Jangan berlebihan: hint yang **jauh lebih besar** dari kebutuhan membuang memori. Pakai bila ukurannya diketahui atau bisa diperkirakan dengan baik.

---

## 5. Membangun string dan byte

### `strings.Builder` vs `bytes.Buffer`

| | `strings.Builder` | `bytes.Buffer` |
|---|---|---|
| Hasil akhir | `String()` **tanpa salinan** | `String()` **menyalin** (1 alokasi); `Bytes()` tanpa salinan |
| Bisa dibaca | Tidak | Ya (`Read`, `ReadString`, ...) |
| Dipakai ulang | `Reset()` membuang buffer lama | `Reset()` **mempertahankan** kapasitas |
| Disalin by value | Panic (dicek) | Jangan |

Diukur dengan `AllocsPerRun`: `buf.String()` pada `bytes.Buffer` = 1 alokasi, `sb.String()` pada `strings.Builder` = 0. Pilih `Builder` untuk menghasilkan string sekali jadi; pilih `Buffer` bila perlu dipakai ulang (misalnya lewat `sync.Pool`) atau dibaca sebagai `io.Reader`.

### `Grow`: lebih sedikit alokasi, belum tentu lebih cepat

```
BenchmarkBuilder-10        	  204505	      5857 ns/op	   24824 B/op	      14 allocs/op
BenchmarkBuilderGrow-10    	  166386	      6783 ns/op	    6144 B/op	       1 allocs/op
```

Dengan `sb.Grow(n)` (setelah menghitung panjang total), alokasi turun dari 14 ke 1 dan byte turun 4×, tapi **waktunya sedikit lebih lambat** di microbenchmark ini karena ada loop tambahan untuk menghitung `n`. Mana yang lebih baik di production? Versi `Grow` menghasilkan sampah 4× lebih sedikit, yang meringankan GC untuk seluruh program, bukan hanya fungsi ini. Pelajarannya: **ukur dua-duanya, dan pahami bahwa ns/op microbenchmark tidak menangkap biaya GC global**.

### Konversi `[]byte` ↔ `string`

Konversi biasanya menyalin (1 alokasi), tapi compiler punya beberapa pengecualian yang nol alokasi:

| Kode | Alokasi (diukur) |
|---|---|
| `m[string(b)]` (lookup map) | 0 |
| `string(b) == "hello"` (perbandingan) | 0 |
| `s := string(b)` (disimpan) | 1 |
| `b := []byte(s)` (disimpan) | 1 |

Jadi `if v, ok := cache[string(keyBytes)]` aman tanpa alokasi. `unsafe.String`/`unsafe.Slice` ada untuk kasus ekstrem, tapi melanggar immutability string jika byte-nya diubah. Hindari kecuali kamu sangat yakin.

---

## 6. Pola `AppendXxx`: biarkan pemanggil memiliki buffer

Library standar punya banyak fungsi berbentuk:

```go
func AppendInt(dst []byte, i int64, base int) []byte
func AppendQuote(dst []byte, s string) []byte
func (t Time) AppendFormat(b []byte, layout string) []byte
func AppendEncode(dst, src []byte) []byte   // hex, base64 (Go 1.22)
```

Polanya: **pemanggil memberi buffer, fungsi menambahkan ke situ, lalu mengembalikan slice hasil** (seperti `append`). Keuntungannya:

- Fungsi tidak perlu mengalokasi jika `cap(dst)` cukup.
- Pemanggil bisa memakai ulang buffer yang sama untuk ribuan operasi (`buf = f(buf[:0], ...)`).
- Fungsi bisa dirangkai: `buf = AppendA(buf, ...); buf = AppendB(buf, ...)`.

```go
func AppendUser(dst []byte, u User) []byte {
    dst = append(dst, "id="...)
    dst = strconv.AppendInt(dst, int64(u.ID), 10)
    dst = append(dst, " name="...)
    dst = strconv.AppendQuote(dst, u.Name)
    dst = append(dst, " active="...)
    dst = strconv.AppendBool(dst, u.Active)
    return dst
}
```

Bandingkan dengan `fmt.Sprintf("id=%d", i)` yang **2 alokasi**: satu untuk boxing `i` ke `any` (karena `i` > 255) dan satu untuk string hasil. Versi `AppendInt`: 0 alokasi, ~6× lebih cepat (angka di bagian Dasar).

Jika API kamu juga butuh versi yang mengembalikan string, tulis versi `Append` sebagai inti, lalu bungkus:

```go
func FormatUser(u User) string { return string(AppendUser(nil, u)) }
```

---

## 7. Boxing ke interface

Interface di Go adalah dua word: pointer tipe dan pointer data. Menaruh nilai non-pointer ke interface sering berarti **menyalinnya ke heap** supaya interface bisa menunjuk ke sana.

```go
var sinkAny any

sinkAny = i & 0xff   // nilai 0..255
sinkAny = i + 1000   // nilai besar
```

```
BenchmarkBoxSmall-10    	670517017	         1.790 ns/op	       0 B/op	       0 allocs/op
BenchmarkBoxLarge-10    	198386060	         6.053 ns/op	       8 B/op	       1 allocs/op
```

Runtime punya optimasi untuk nilai kecil (integer 0–255, nilai zero, string/slice kosong), tapi secara umum **anggap konversi ke interface bisa mengalokasi**.

Di mana boxing bersembunyi di aplikasi web:

- `fmt.Sprintf`, `fmt.Fprintf`, `log.Printf`: setiap argumen di-box ke `any`.
- Logger berbasis `map[string]any` atau `...any` (`log.Info("msg", "user", id, "latency", d)`).
- `errors.New` dan `fmt.Errorf` di hot path (error itu sendiri alokasi).
- Menyimpan nilai ke `context.WithValue` per request.
- Generic yang di-instantiate dengan interface.

Solusi yang dipakai logger berperforma tinggi (`zap`, `log/slog`): **atribut bertipe**. `slog.Int("status", 200)` menyimpan int di field khusus, bukan di `any`, sehingga tidak ada boxing. Soal 5 meminta kamu membuat versi mini dari pola ini.

> **Catatan jujur:** di handler HTTP yang memanggil database 2 ms, `fmt.Sprintf` 40 ns tidak relevan. Boxing menjadi masalah di loop yang memproses jutaan item atau di logging yang sangat sering. Lihat bagian 11.

---

## 8. `sync.Pool`

`sync.Pool` menyimpan objek bekas supaya bisa dipakai ulang tanpa alokasi baru:

```go
var bufPool = sync.Pool{
    New: func() any { return new(bytes.Buffer) },
}

func render(w io.Writer, data Page) error {
    buf := bufPool.Get().(*bytes.Buffer)
    buf.Reset()                 // WAJIB: buffer bekas masih berisi data lama
    defer bufPool.Put(buf)

    if err := tmpl.Execute(buf, data); err != nil {
        return err
    }
    _, err := w.Write(buf.Bytes())
    return err
}
```

```
BenchmarkBufferNew-10     	 2372626	       504.9 ns/op	    4039 B/op	       7 allocs/op
BenchmarkBufferPool-10    	 8955598	       134.2 ns/op	       7 B/op	       0 allocs/op
```

### Cara kerja singkat

```
  P0                P1                P2              (satu "local" per P)
 ┌────────────┐   ┌────────────┐   ┌────────────┐
 │ private    │   │ private    │   │ private    │  ← akses tanpa lock
 │ shared ◄───┼───┼── steal ───┼───┤ shared     │  ← antrian lock-free
 └────────────┘   └────────────┘   └────────────┘
        GC #1: isi pool dipindah ke "victim" cache
        GC #2: victim yang tidak diambil dibuang
```

Pool **dikosongkan secara bertahap oleh GC** (sejak Go 1.13 lewat victim cache, objek bertahan sekitar dua siklus GC). Pool bukan cache: jangan menyimpan sesuatu yang harus bertahan (koneksi, hasil query).

### Jebakan sync.Pool

1. **Lupa `Reset`.** Data request sebelumnya bocor ke response berikutnya. Ini bug keamanan, bukan sekadar bug tampilan.
2. **Menyimpan buffer raksasa.** Satu request yang membuat buffer 50 MB lalu mengembalikannya ke pool akan membuat memori 50 MB itu tertahan dan dipakai ulang untuk request kecil. Buang buffer yang terlalu besar (`if buf.Cap() > 64<<10 { return }`). Soal 3 menguji ini.
3. **Menyimpan nilai non-pointer.** `pool.Put(b)` dengan `b []byte` mem-box slice header ke `any`, yaitu satu alokasi setiap `Put`. Simpan pointer (`*[]byte` atau `*bytes.Buffer`):

   ```
   pool []byte    1 alokasi per Get/Put  (diukur dengan AllocsPerRun)
   pool *[]byte   0 alokasi
   ```

4. **Memakai objek setelah `Put`.** Setelah `Put`, objek milik pool dan bisa diberikan ke goroutine lain. Jangan simpan referensinya.
5. **Mengharapkan objek yang sama kembali.** `Get` boleh mengembalikan objek baru kapan saja. Di bawah race detector, `Put` bahkan sengaja membuang sebagian objek secara acak untuk memancing bug. Test yang bergantung pada "objek yang sama kembali" akan flaky.
6. **Pool untuk objek murah.** Untuk struct kecil, `Get`/`Put` bisa lebih mahal daripada alokasi itu sendiri. Pool berguna untuk objek yang **mahal dibuat atau besar** (buffer, encoder, gzip writer).

---

## 9. Pointer-heavy vs value-heavy

```go
type Point struct{ X, Y, Z float64 }

ps := make([]*Point, 10000)   // slice pointer
for i := range ps {
    ps[i] = &Point{X: float64(i)}   // 10.000 alokasi terpisah
}

vs := make([]Point, 10000)    // slice nilai
for i := range vs {
    vs[i] = Point{X: float64(i)}    // satu blok memori berurutan
}
```

Membuat lalu menjumlahkan `X`:

```
BenchmarkPointers-10    	   10000	    114056 ns/op	  321920 B/op	   10001 allocs/op
BenchmarkValues-10      	   43300	     27490 ns/op	  245760 B/op	       1 allocs/op
```

Sekitar 4× lebih cepat, 10.001 alokasi menjadi 1. Keuntungan `[]Point` bukan hanya saat membuat:

- **Locality:** elemen berdampingan di memori, sehingga prefetch CPU bekerja maksimal.
- **GC:** `[]Point` berisi float saja, **tanpa pointer**. GC menandai blok ini sebagai *noscan* dan tidak perlu memindai isinya. `[]*Point` memaksa GC mengikuti 10.000 pointer setiap siklus.

### Struct of arrays (SoA)

Untuk data besar yang sering dipindai per kolom:

```go
// Array of structs (AoS): baik bila biasanya memakai semua field sekaligus
type Order struct {
    ID     int64
    Amount int64
    Note   string // pointer di dalam string membuat seluruh slice di-scan GC
}
orders []Order

// Struct of arrays (SoA): baik bila sering memindai satu kolom
type Orders struct {
    IDs     []int64  // noscan
    Amounts []int64  // noscan; total amount hanya menyentuh kolom ini
    Notes   []string
}
```

Memisahkan field tanpa pointer dari field berpointer membuat sebagian besar memori bersifat noscan. Ini teknik untuk cache in-memory berukuran besar; untuk kode biasa, struct biasa sudah cukup.

---

## 10. Tips kecil yang sering berguna

- **Pakai ulang slice:** `buf = buf[:0]` mempertahankan kapasitas. `clear(m)` (Go 1.21) mengosongkan map tanpa membuang bucket-nya.
- **Terima `io.Writer`, jangan kembalikan `[]byte` baru** bila hasilnya hanya akan ditulis.
- **`bufio.Scanner` dengan `Bytes()`** (bukan `Text()`) jika tidak perlu string per baris.
- **`strings.Cut`, `strings.Index`** daripada `strings.Split` bila hanya butuh satu bagian. `Split` mengalokasi slice hasil (diukur: 1 alokasi untuk `"a=1;b=2;c=3"`). Soal 2 memakai ini.
- **Substring tidak menyalin:** `s[i:j]` berbagi memori dengan `s`. Waspadai jebakan sebaliknya: substring kecil dari string besar menahan seluruh string besar (pakai `strings.Clone` untuk menyimpannya lama).
- **`errors.New` di level package**, bukan di dalam fungsi yang sering dipanggil.
- **`time.Time.AppendFormat`** daripada `Format` di logger.

---

## 11. Kapan TIDAK perlu dioptimasi

Optimasi alokasi membuat kode lebih panjang dan lebih sulit dibaca. Pertimbangkan biaya itu:

1. **Belum ada bukti.** Tanpa profil yang menunjukkan alokasi/GC sebagai masalah, jangan mulai. Ingat contoh pprof: CPU profile didominasi runtime/GC adalah buktinya.
2. **Bukan hot path.** Kode inisialisasi, handler admin, cron harian: `fmt.Sprintf` di sana tidak berarti apa-apa.
3. **Didominasi I/O.** Handler yang menunggu database 2 ms dan memanggil API eksternal 50 ms tidak akan terasa lebih cepat karena kamu menghemat 40 ns dari `Sprintf`. Hitung dulu: `jumlah alokasi × ~20–50 ns` dibanding latensi total.
4. **Mengorbankan kebenaran atau keamanan.** `unsafe` untuk konversi string, `sync.Pool` yang lupa `Reset`, buffer yang dipakai ulang setelah diserahkan ke goroutine lain: semua ini menukar beberapa nanodetik dengan bug yang sangat sulit dilacak.
5. **Hasilnya tidak terukur.** Jika benchmark dan metrik production tidak berubah, kembalikan ke versi yang lebih mudah dibaca.

Kapan **layak**: parser/encoder yang memproses jutaan item, middleware dan logger yang dijalankan di setiap request, loop batch besar, library yang dipakai banyak service, dan kode yang profilnya jelas menunjukkan GC/malloc sebagai biaya utama.

---

## 12. Checklist best practice

1. **Ukur dulu:** `-benchmem`, `-memprofile` (`alloc_objects`), `AllocsPerRun`.
2. **Pre-size** slice dan map bila ukuran diketahui.
3. **`strings.Builder`** untuk membangun string di loop; `Grow` bila panjang bisa dihitung murah.
4. **`strconv`** alih-alih `fmt` di hot path; sediakan varian **`AppendXxx(dst []byte, ...)`**.
5. **Hindari `any`** di hot path; pakai atribut bertipe (`slog.Int`, dll.).
6. **`sync.Pool`** hanya untuk objek mahal; selalu `Reset`, simpan pointer, buang yang terlalu besar.
7. **Utamakan nilai** (`[]T`) daripada pointer (`[]*T`) untuk koleksi besar; pisahkan data tanpa pointer.
8. **Kunci hasil optimasi** dengan test `AllocsPerRun` supaya tidak mundur diam-diam.
9. **Berhenti** saat alokasi sudah bukan bottleneck.

---

## Ringkasan

- Alokasi heap punya biaya langsung (allocator) dan tidak langsung (GC lebih sering, lebih banyak yang dipindai). Stack hampir gratis.
- Compiler memutuskan stack/heap lewat **escape analysis**; lihat dengan `-gcflags=-m`, verifikasi dengan `AllocsPerRun`.
- Penyebab escape umum: mengembalikan pointer, menyimpan ke global/heap, konversi ke interface, closure yang keluar, ukuran dinamis yang besar.
- Teknik utama: pre-size, `strings.Builder`, `strconv` + pola `AppendXxx`, atribut bertipe alih-alih `any`, `sync.Pool` yang benar, nilai alih-alih pointer.
- Angka nyata (M4, Go 1.26): `Sprintf` 39 ns/2 alloc vs `AppendInt` 6,6 ns/0 alloc; concat loop 215 µs vs Builder 5,9 µs; map hint 7,7 µs vs 29,6 µs; `[]Point` 27 µs vs `[]*Point` 114 µs.
- Optimasi alokasi hanya di hot path yang terbukti; jangan korbankan keterbacaan dan kebenaran.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

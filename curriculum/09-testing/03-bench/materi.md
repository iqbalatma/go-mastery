# Benchmark yang Benar (b.Loop)

"Versi baru 30% lebih cepat" adalah kalimat yang sering muncul di PR, dan sering salah. Angkanya datang dari satu kali run di laptop yang sedang membuka 40 tab browser, dari benchmark yang loop-nya sudah dihapus compiler, atau dari setup yang ikut terukur. Topik ini membahas cara menulis benchmark Go yang mengukur hal yang benar, dan cara membaca angkanya dengan jujur.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menulis benchmark dengan `for b.Loop()`, menjalankannya dengan `go test -bench`, dan membaca kolom outputnya.
- **(Dasar)** Mengukur alokasi dengan `-benchmem` / `b.ReportAllocs()`, dan menaruh setup di luar loop.
- **(Dasar)** Membandingkan dua versi kode dengan beberapa sampel, bukan satu angka.
- Menjelaskan kenapa `b.Loop` (Go 1.24) lebih benar daripada `for i := 0; i < b.N; i++`.
- Mengenali dead code elimination dan jebakan micro-benchmark lain.
- Memakai sub-benchmark, `ReportMetric`, `SetBytes`, `-cpu`, `RunParallel`.
- Memahami variance, `-count`, uji Mann-Whitney, dan cara benchstat memutuskan "signifikan".
- Menulis test performa yang deterministik dengan `testing.AllocsPerRun` dan hitungan operasi.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.
>
> Semua angka di topik ini adalah hasil run sungguhan di Apple M4 (10 core), Go 1.26, darwin/arm64. Di mesinmu angkanya akan berbeda. Yang penting adalah **perbandingan dan polanya**.

---

## 🌱 Dasar

### Analogi: mengukur waktu lari

Kamu ingin tahu siapa yang lebih cepat lari 100 meter. Cara yang buruk: masing-masing lari **sekali**, stopwatch dipencet tangan, dan salah satunya lari sambil membawa tas belanja. Cara yang benar:

- **Ulangi berkali-kali** dan lihat sebarannya, bukan satu angka.
- **Jangan ukur pemanasan.** Stopwatch mulai saat pelari di garis start, bukan saat ia mengikat tali sepatu.
- **Kondisi sama**: lintasan sama, cuaca sama, bergantian, bukan satu pagi dan satu siang.
- **Pastikan dia benar-benar lari.** Kalau pelari memotong lewat tengah lapangan, waktunya bagus tapi tidak berarti apa-apa.

Benchmark punya semua masalah ini. "Mengikat tali sepatu" adalah setup data. "Memotong lewat tengah lapangan" adalah compiler yang menghapus kode yang hasilnya tidak dipakai.

### Benchmark pertama

```go
// k.go
func builder(parts []string) string {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	var b strings.Builder
	b.Grow(n)
	for _, p := range parts {
		b.WriteString(p)
	}
	return b.String()
}
```

```go
// k_test.go
func BenchmarkBuilder(b *testing.B) {
	parts := strings.Fields(strings.Repeat("kata ", 100)) // setup: tidak diukur
	for b.Loop() {
		builder(parts) // yang diukur
	}
}
```

Aturannya:

- Nama diawali `Benchmark`, menerima `*testing.B`, di file `_test.go`.
- **`for b.Loop() { ... }`** (Go 1.24+): isi loop adalah yang diukur. Package testing memutuskan berapa kali loop berjalan.
- Kode sebelum loop adalah setup dan **tidak** ikut diukur.

### Menjalankan dan membaca output

Benchmark **tidak** jalan dengan `go test` biasa. Kamu harus meminta dengan `-bench`:

```bash
go test -run '^$' -bench . -benchmem .
```

`-run '^$'` mencegah test biasa ikut jalan, `-bench .` menjalankan semua benchmark, `-benchmem` menampilkan alokasi. Output asli:

```
goos: darwin
goarch: arm64
pkg: bl
cpu: Apple M4
BenchmarkGabung/concat/n=10-10 	 8709386	       136.8 ns/op	     248 B/op	       9 allocs/op
BenchmarkGabung/builder/n=10-10         	28438545	        42.19 ns/op	      48 B/op	       1 allocs/op
BenchmarkGabung/concat/n=100-10         	  463725	      2579 ns/op	   21080 B/op	      99 allocs/op
BenchmarkGabung/builder/n=100-10        	 3419268	       341.7 ns/op	     416 B/op	       1 allocs/op
BenchmarkGabung/concat/n=1000-10        	    7452	    155159 ns/op	 2137581 B/op	     999 allocs/op
BenchmarkGabung/builder/n=1000-10       	  343059	      3353 ns/op	    4096 B/op	       1 allocs/op
```

| Kolom | Arti |
|---|---|
| `BenchmarkGabung/builder/n=100-10` | nama (dengan sub-benchmark), `-10` = GOMAXPROCS saat itu |
| `3419268` | jumlah iterasi yang dijalankan (`b.N`) |
| `341.7 ns/op` | rata-rata waktu per iterasi |
| `416 B/op` | rata-rata byte yang dialokasikan per iterasi |
| `1 allocs/op` | rata-rata jumlah alokasi heap per iterasi |

Dari tabel ini terlihat kenapa `s += p` dalam loop buruk: setiap `+=` membuat string baru (99 alokasi untuk 100 kata), dan biayanya tumbuh **kuadratik** (n=1000 → 2 MB per operasi). Versi `strings.Builder` + `Grow` selalu 1 alokasi.

### `b.ReportAllocs()`

Daripada mengingat `-benchmem`, panggil di dalam benchmark:

```go
func BenchmarkBuilder(b *testing.B) {
	parts := ...
	b.ReportAllocs()
	for b.Loop() {
		builder(parts)
	}
}
```

Untuk kode di hot path (handler HTTP, serializer), **jumlah alokasi** sering lebih penting daripada ns/op, karena setiap alokasi menambah kerja garbage collector untuk seluruh program, bukan hanya untuk fungsi itu.

### Satu angka bukan hasil

Benchmark yang sama, kode yang sama, dijalankan 10 kali (`-count 10`), hasil asli:

```
BenchmarkVersiA-10    	 3607558	       310.3 ns/op
BenchmarkVersiA-10    	 3985989	       301.7 ns/op
BenchmarkVersiA-10    	 3954724	       304.0 ns/op
BenchmarkVersiA-10    	 3845401	       324.2 ns/op
BenchmarkVersiA-10    	 3762456	       318.0 ns/op
BenchmarkVersiA-10    	 3658046	       326.4 ns/op
BenchmarkVersiA-10    	 3775165	       318.9 ns/op
BenchmarkVersiA-10    	 3649506	       329.6 ns/op
BenchmarkVersiA-10    	 3613546	       329.5 ns/op
BenchmarkVersiA-10    	 3632911	       323.8 ns/op
```

Rentangnya 301,7 sampai 329,6 ns/op, selisih hampir 10%, padahal kodenya tidak berubah sama sekali. Jika kamu membandingkan dua versi kode dari satu run masing-masing, perbedaan 5% bisa saja hanya noise. **Selalu jalankan dengan `-count` (minimal 6, idealnya 10) dan bandingkan secara statistik.** Alat standarnya adalah `benchstat` (dibahas di Pendalaman bagian 6).

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Benchmark** | Fungsi `BenchmarkXxx(b *testing.B)` yang mengukur performa. |
| **`b.N`** | Jumlah iterasi yang diminta package testing. Di gaya lama, kamu sendiri yang melakukan loop sampai `b.N`. |
| **`b.Loop()`** | Cara modern (Go 1.24): loop yang otomatis mengatur jumlah iterasi dan timer. |
| **ns/op** | Nanodetik per operasi (per iterasi loop). |
| **B/op, allocs/op** | Byte dan jumlah alokasi heap per operasi. |
| **Setup** | Persiapan data sebelum pengukuran. Tidak boleh ikut terukur. |
| **Dead code elimination (DCE)** | Optimasi compiler yang menghapus kode yang hasilnya tidak dipakai. |
| **Inlining** | Compiler menyalin isi fungsi kecil ke pemanggilnya, membuka peluang optimasi lain (termasuk DCE). |
| **Noise / variance** | Variasi hasil antar run yang tidak berasal dari perubahan kode. |
| **benchstat** | Alat (`golang.org/x/perf/cmd/benchstat`) untuk meringkas dan membandingkan hasil benchmark secara statistik. |
| **Micro-benchmark** | Benchmark untuk potongan kode sangat kecil. Paling rawan menyesatkan. |

### Cek pemahaman

**1.** Kenapa `go test ./...` tidak menjalankan benchmark?

<details><summary>Jawaban</summary>

Benchmark hanya dijalankan jika diminta dengan flag `-bench <regexp>`. Tanpa itu, `go test` hanya menjalankan test (dan seed fuzz, dan example). Benchmark memang lama dan hasilnya hanya berguna saat diminta.

</details>

**2.** Di mana kamu menaruh kode yang membaca file fixture 5 MB untuk benchmark parser?

<details><summary>Jawaban</summary>

Sebelum `for b.Loop()`. `b.Loop` me-reset timer saat pertama kali dipanggil, jadi setup itu tidak ikut terukur, dan fungsi benchmark hanya dipanggil sekali sehingga file juga hanya dibaca sekali.

</details>

**3.** Benchmark A: `412 ns/op, 3 allocs/op`. Benchmark B: `398 ns/op, 0 allocs/op`. Mana yang lebih baik untuk handler yang dipanggil 50.000 kali per detik?

<details><summary>Jawaban</summary>

Kemungkinan besar B. Selisih ns/op-nya kecil (dan bisa saja noise), tapi 0 alokasi berarti tidak menambah beban GC. Pada 50.000 request/detik, A menghasilkan 150.000 alokasi per detik yang harus dibersihkan GC dan ikut memperlambat bagian program lain. Tetap perlu dikonfirmasi dengan `-count` dan, untuk keputusan besar, profil seluruh program.

</details>

**4.** Rekanmu menjalankan benchmark sekali sebelum dan sekali sesudah perubahan, lalu melaporkan "lebih cepat 4%". Apa yang kamu minta?

<details><summary>Jawaban</summary>

Jalankan masing-masing dengan `-count 10` (lebih baik bergantian atau diacak), lalu bandingkan dengan benchstat. Dari contoh di atas, kode yang identik saja bisa bervariasi hampir 10% antar run.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Cara kerja `testing.B`: dari `b.N` ke `b.Loop`

### Gaya lama: `b.N`

Sebelum Go 1.24, semua benchmark ditulis seperti ini:

```go
func BenchmarkLama(b *testing.B) {
	data := siapkan()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		proses(data)
	}
}
```

Package testing tidak tahu berapa lama satu iterasi. Jadi ia **memanggil fungsi benchmark berkali-kali** dengan `b.N` yang makin besar (1, lalu perkiraan berikutnya, dst.) sampai satu run mencapai `-benchtime` (default 1 detik). Hanya run terakhir yang dilaporkan.

```
panggilan 1: b.N = 1          → terlalu cepat, perkirakan N berikutnya
panggilan 2: b.N = 100        → ...
...
panggilan 6: b.N = 1000000000 → ≥ 1 detik, laporkan
```

Konsekuensinya: **setup dijalankan setiap panggilan**. Hasil asli menghitung panggilan dengan `testing.Benchmark` (benchtime default):

```
Loop: calls 1 setup 1 kerja 608340216 N 608340216
b.N: calls 6 setup 6 kerja 1101010101 N 1000000000
```

Gaya `b.N` memanggil fungsi 6 kali, setup 6 kali, dan total iterasi 1,1 miliar walaupun yang dilaporkan hanya 1 miliar. Dengan `-benchtime 500x` (jumlah iterasi tetap), hasil asli:

```
loop calls 1 setup 1 kerja 500 N 500
n calls 2 setup 2 kerja 501 N 500
```

Gaya `b.N` tetap memanggil fungsi sekali dengan `b.N = 1` dulu sebelum run 500.

### Gaya baru: `b.Loop` (Go 1.24)

```go
func BenchmarkBaru(b *testing.B) {
	data := siapkan()
	for b.Loop() {
		proses(data)
	}
}
```

Menurut dokumentasi `testing.B.Loop`:

1. Fungsi benchmark dipanggil **sekali per pengukuran**. Penambahan jumlah iterasi terjadi di dalam `b.Loop`. Setup mahal hanya berjalan sekali.
2. Panggilan pertama `b.Loop()` **me-reset timer**, dan saat mengembalikan `false` ia **menghentikan timer**. Setup dan cleanup tidak terukur tanpa `ResetTimer`/`StopTimer`.
3. Di dalam badan `for b.Loop() { ... }`, argumen dan hasil pemanggilan fungsi **dijaga tetap hidup**, sehingga compiler tidak bisa menghapus pekerjaan yang diukur (lihat bagian 2). Ini hanya berlaku untuk statement yang secara sintaksis ada di dalam kurung kurawal loop, dan kondisinya harus ditulis persis `b.Loop()`.
4. Setelah loop selesai, `b.N` berisi total iterasi, sehingga kamu bisa menghitung metrik rata-rata sendiri.

Jangan mencampur keduanya: benchmark memakai `b.Loop` **atau** loop `b.N`, bukan dua-duanya.

---

## 2. Dead code elimination: saat benchmark mengukur ketiadaan

```go
func kuadrat(x int) int { return x * x }

func BenchmarkKuadratN(b *testing.B) {
	for i := 0; i < b.N; i++ {
		kuadrat(12345) // hasil dibuang
	}
}

func BenchmarkKuadratLoop(b *testing.B) {
	for b.Loop() {
		kuadrat(12345)
	}
}
```

Output asli (`-count 3`):

```
BenchmarkKuadratN-10       	1000000000	         0.2294 ns/op
BenchmarkKuadratN-10       	1000000000	         0.2301 ns/op
BenchmarkKuadratN-10       	1000000000	         0.2288 ns/op
BenchmarkKuadratLoop-10    	752438761	         1.603 ns/op
BenchmarkKuadratLoop-10    	751565958	         1.637 ns/op
BenchmarkKuadratLoop-10    	747973262	         1.605 ns/op
```

0,23 ns adalah kurang dari satu siklus CPU. Itu bukan waktu menghitung kuadrat, itu waktu **loop kosong**. Compiler meng-inline `kuadrat`, melihat argumennya konstan dan hasilnya tidak dipakai, lalu menghapus semuanya. `go build -gcflags=-m` mengonfirmasi `can inline kuadrat`.

Dengan `b.Loop`, pemanggilan tetap terjadi dan hasilnya tetap dihitung. Contoh lain, `jumlahDigit(987654321)` (loop pembagian), hasil asli: gaya `b.N` 2,48 ns/op, gaya `b.Loop` 3,81 ns/op. Pada kasus ini compiler tidak menghapus semuanya, tapi tetap bisa mengoptimasi lebih agresif karena argumennya konstan dan hasilnya dibuang. Angka `b.N` di sini **terlalu optimis** dengan cara yang sulit ditebak.

### Cara lama mencegah DCE: sink

Sebelum `b.Loop`, pola yang dipakai adalah menyimpan hasil ke variabel package-level:

```go
var sink int

func BenchmarkKuadratSink(b *testing.B) {
	for i := 0; i < b.N; i++ {
		sink = kuadrat(12345)
	}
}
```

Ini masih berguna jika kamu harus mendukung Go < 1.24. Tapi sink tidak mencegah **constant folding** dari argumen konstan, dan mudah lupa. `b.Loop` menyelesaikan keduanya untuk kode di dalam badan loop.

### Batas perlindungan `b.Loop`

Perlindungan hanya untuk statement di dalam kurung kurawal loop. Jika pekerjaan dibungkus di closure yang didefinisikan di luar, atau loop ditulis `for ok := b.Loop(); ok; ok = b.Loop()`, transformasinya tidak berlaku. Tulis bentuk standar.

---

## 3. Kontrol timer dan setup

Perbandingan asli, setup 200 ms (`time.Sleep`) lalu `builder(100 kata)`:

```go
func BenchmarkSetupTanpaReset(b *testing.B) {
	parts := setupMahal()
	for i := 0; i < b.N; i++ { builder(parts) }
}
func BenchmarkSetupReset(b *testing.B) {
	parts := setupMahal()
	b.ResetTimer()
	for i := 0; i < b.N; i++ { builder(parts) }
}
func BenchmarkSetupLoop(b *testing.B) {
	parts := setupMahal()
	for b.Loop() { builder(parts) }
}
```

```
BenchmarkSetupTanpaReset-10    	 2701885	       391.2 ns/op	     416 B/op	       1 allocs/op
BenchmarkSetupReset-10         	 3304215	       342.5 ns/op	     416 B/op	       1 allocs/op
BenchmarkSetupLoop-10          	 3472596	       327.2 ns/op	     416 B/op	       1 allocs/op
```

Tanpa `ResetTimer`, 200 ms setup dibagi ke 2,7 juta iterasi menambah sekitar 70 ns/op. Hasilnya meleset ~20%, cukup untuk membuat keputusan yang salah. Dengan `b.N`, setup juga dijalankan berkali-kali, sehingga benchmark ini butuh waktu lebih lama secara keseluruhan.

Fungsi kontrol timer:

| Fungsi | Kapan |
|---|---|
| `b.ResetTimer()` | Gaya `b.N`: setelah setup. Tidak perlu dengan `b.Loop`. |
| `b.StopTimer()` / `b.StartTimer()` | Pekerjaan per iterasi yang tidak ingin diukur (misalnya mengisi ulang data yang dirusak operasi). Mahal, jangan dipanggil di setiap iterasi micro-benchmark karena overhead-nya bisa lebih besar dari yang diukur. |

Jika setiap iterasi butuh input "segar" (misalnya sort yang mengubah slice), lebih baik siapkan banyak salinan di setup, atau ukur `copy + sort` lalu kurangi dengan benchmark `copy` saja, daripada `StopTimer` per iterasi.

---

## 4. Sub-benchmark, metrik kustom, dan throughput

### Sub-benchmark

```go
func BenchmarkGabung(b *testing.B) {
	for _, n := range []int{10, 100, 1000} {
		parts := strings.Fields(strings.Repeat("kata ", n))
		b.Run(fmt.Sprintf("concat/n=%d", n), func(b *testing.B) {
			for b.Loop() {
				concat(parts)
			}
		})
		b.Run(fmt.Sprintf("builder/n=%d", n), func(b *testing.B) {
			for b.Loop() {
				builder(parts)
			}
		})
	}
}
```

Sama seperti subtest: nama dipisah `/`, dan `-bench 'Gabung/builder'` memilih sebagian. Pola nama `n=100` atau `size=1KB` umum karena benchstat bisa mengelompokkan berdasarkan pasangan `key=value` di nama. Menguji beberapa ukuran input penting, karena perbandingan bisa berbalik: algoritma O(n²) yang sederhana sering menang untuk n kecil dan kalah telak untuk n besar.

### `b.ReportMetric` dan `b.SetBytes`

```go
func BenchmarkMetrik(b *testing.B) {
	total := 0
	for b.Loop() {
		total += len(builder(parts100))
	}
	b.ReportMetric(float64(total)/float64(b.N), "byte-hasil/op")
}
```

Output asli:

```
BenchmarkMetrik             	 3555272	       317.9 ns/op	       400.0 byte-hasil/op	     416 B/op	       1 allocs/op
```

Konvensi: unit per iterasi diakhiri `/op`, dan bagi dengan `b.N` sendiri. Contoh nyata: `rows/op`, `cache-miss/op`, `bytes-on-wire/op`. Perhatikan juga hasil 400 byte membutuhkan alokasi 416 byte: allocator Go membulatkan ke *size class* terdekat.

`b.SetBytes(n)` menyatakan setiap iterasi memproses `n` byte, dan output akan menambah kolom `MB/s`. Cocok untuk parser, hash, dan kompresi.

---

## 5. Alokasi dan test performa yang deterministik

Waktu tidak deterministik, jadi **jangan** menulis test seperti `if durasi > 100*time.Microsecond { t.Fatal() }`. Test itu akan flaky di CI yang sibuk. Yang deterministik:

**Jumlah alokasi**, dengan `testing.AllocsPerRun`:

```go
func TestEncodeTanpaAlokasi(t *testing.T) {
	buf := make([]byte, 0, 256)
	allocs := testing.AllocsPerRun(100, func() {
		buf = AppendAngka(buf[:0], xs)
	})
	if allocs != 0 {
		t.Errorf("AppendAngka: %.0f alokasi, mau 0", allocs)
	}
}
```

Test seperti ini menjaga **regresi alokasi**: jika seseorang menambahkan `fmt.Sprintf` di hot path, CI langsung merah. Pola API *append-style* (`AppendXxx(dst []byte, ...) []byte`, seperti `strconv.AppendInt`, `time.Time.AppendFormat`) memungkinkan pemanggil memakai ulang buffer, sehingga 0 alokasi bisa dicapai.

**Jumlah operasi**: hitung perbandingan, query database, panggilan jaringan, atau iterasi. Test Latihan memakai cara ini untuk memeriksa struktur benchmark-mu: setup dipanggil sekali, fungsi yang diukur dipanggil tepat `N` kali dengan `-benchtime Nx`.

**`testing.Benchmark`** menjalankan fungsi benchmark dari kode biasa dan mengembalikan `BenchmarkResult` (`N`, `T`, `MemAllocs`, `Extra` untuk metrik kustom). Berguna untuk alat internal, tapi sama tidak deterministiknya untuk waktu.

---

## 6. Variance, `-count`, dan statistik

### Sumber noise

- **Frekuensi CPU** berubah (turbo, thermal throttling, mode hemat daya laptop).
- **Proses lain**: browser, IDE, indexer, antivirus.
- **GC**: alokasi di satu benchmark memicu GC yang terhitung di benchmark berikutnya.
- **Tata letak memori dan cache**: alignment kode dan data bisa berubah antar build.
- **Urutan**: benchmark yang jalan belakangan bisa lebih lambat karena CPU sudah panas.

### Kode identik, "beda signifikan"

Dua benchmark dengan isi **identik** (`BenchmarkVersiA` dan `BenchmarkVersiB`, sama-sama `builder(100 kata)`), `-count 10`, A selalu jalan sebelum B. Diringkas dengan fungsi `Ringkas` dan `Bandingkan` dari Latihan (hasil asli):

```
A {Mean:318.64 Median:321.35 StdDev:10.15 CV:3.19}
B {Mean:334.45 Median:332.25 StdDev:5.80  CV:1.73}
+3.39% (p=0.000)
```

Kode yang sama dinyatakan 3,4% lebih lambat dengan p sangat kecil. Penyebabnya bukan kode, tapi **urutan**: 10 run A berturut-turut, lalu 10 run B saat kondisi mesin sudah berbeda. Diulang dengan 10 kali `go test -bench Versi -count 1 -shuffle on` (urutan diacak setiap run):

```
A {Mean:327.05 Median:324.9 StdDev:7.81 CV:2.39}
B {Mean:330.15 Median:331.35 StdDev:10.89 CV:3.30}
~ (p=0.529)
```

Sekarang tidak signifikan, sesuai kenyataan. Pelajaran:

1. **A/A test** (membandingkan kode dengan dirinya sendiri) adalah cara bagus untuk mengetahui seberapa berisik mesinmu.
2. Jalankan versi lama dan baru **bergantian** atau diacak, bukan semua lama lalu semua baru.
3. Perbedaan di bawah noise floor mesinmu (di sini beberapa persen) jangan dipercaya, berapa pun p-nya.

### Bagaimana benchstat memutuskan

benchstat (`golang.org/x/perf/cmd/benchstat`) membaca output `go test -bench` dari dua file, lalu untuk setiap benchmark:

- Menampilkan **median** dan rentang kepercayaan (bukan mean, karena median tahan terhadap outlier).
- Membandingkan dua kelompok sampel dengan **uji Mann-Whitney U**, uji non-parametrik yang tidak mengasumsikan distribusi normal (waktu benchmark biasanya miring ke kanan).
- Jika p > 0.05, menampilkan `~` (tidak ada perbedaan yang bisa dibuktikan). Jika tidak, menampilkan persentase perubahan dan p-value.

Alur kerjanya:

```bash
go test -run '^$' -bench Parse -count 10 . > lama.txt
# ... ubah kode ...
go test -run '^$' -bench Parse -count 10 . > baru.txt
benchstat lama.txt baru.txt
```

### Kenapa `-count 3` tidak pernah cukup

Uji Mann-Whitney exact menghitung peluang mendapatkan pemisahan sekuat itu secara kebetulan. Dengan 3 sampel vs 3 sampel, ada C(6,3) = 20 susunan yang sama mungkinnya. Pemisahan **total** (semua sampel baru lebih cepat dari semua sampel lama) terjadi di 2 dari 20 susunan (dua arah), jadi p = 0.1. **Tidak mungkin** mencapai p ≤ 0.05 dengan 3 sampel, sebaik apa pun perubahanmu.

| Sampel per sisi | p minimum (pemisahan total) |
|---|---|
| 3 | 2/20 = 0.100 |
| 4 | 2/70 ≈ 0.029 |
| 5 | 2/252 ≈ 0.008 |
| 10 | 2/184756 ≈ 0.00001 |

Soal 4 dan 5 Latihan memintamu mengimplementasikan uji ini dan format "~" ala benchstat.

---

## 7. `-cpu`, `-benchtime`, dan `RunParallel`

```bash
go test -run '^$' -bench 'Metrik|MutexParalel' -benchmem -cpu 1,4,10 .
```

`-cpu` menjalankan setiap benchmark dengan beberapa nilai GOMAXPROCS. Akhiran nama (`-4`, `-10`) menunjukkan nilainya; tanpa akhiran berarti 1. Output asli:

```
BenchmarkMetrik             	 3555272	       317.9 ns/op	...
BenchmarkMetrik-4           	 3428199	       341.1 ns/op	...
BenchmarkMetrik-10          	 3421087	       328.0 ns/op	...
BenchmarkMutexParalel       	589587393	         1.949 ns/op	       0 B/op	       0 allocs/op
BenchmarkMutexParalel-4     	21628928	        63.01 ns/op	       0 B/op	       0 allocs/op
BenchmarkMutexParalel-10    	16086940	        76.73 ns/op	       0 B/op	       0 allocs/op
```

`BenchmarkMutexParalel` memakai `b.RunParallel`, yang menjalankan badan benchmark di GOMAXPROCS goroutine sekaligus:

```go
func BenchmarkMutexParalel(b *testing.B) {
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			mu.Lock()
			counter++
			mu.Unlock()
		}
	})
}
```

Dengan 1 CPU, lock tidak pernah diperebutkan: 1,9 ns. Dengan 4 dan 10 goroutine yang berebut satu mutex: 63 dan 77 ns per operasi. Ini gambaran nyata **contention**: menambah CPU membuat setiap operasi jauh lebih mahal. `RunParallel` + `-cpu` adalah cara mengukur skalabilitas struktur data concurrent.

`BenchmarkMetrik` (single goroutine) hampir tidak berubah dengan `-cpu`, karena kodenya tidak paralel. Variasi 318–341 ns adalah noise.

`-benchtime` menerima durasi (`-benchtime 3s`) atau jumlah iterasi tetap (`-benchtime 1000x`). Iterasi tetap berguna untuk benchmark yang sangat lambat, atau untuk memeriksa struktur benchmark di test (seperti di Latihan).

---

## 8. Jebakan micro-benchmark

1. **Input konstan.** Compiler bisa menghitung sebagian hasil saat compile. Ambil input dari variabel yang disiapkan di setup, bukan literal.
2. **Data terlalu kecil dan terlalu "hangat".** Data 1 KB muat di cache L1. Di production, data 100 MB tidak. Benchmark lookup map dengan 10 key tidak mewakili map dengan 10 juta key.
3. **Input yang sama setiap iterasi.** Branch predictor CPU "menghafal" pola. Untuk kode yang bercabang berdasarkan data, putar beberapa input yang berbeda (seperti `data[i%len(data)]` di Latihan).
4. **Mengukur hal yang salah.** `fmt.Sprintf` untuk membuat input di dalam loop bisa lebih mahal dari fungsi yang diukur.
5. **GC dari benchmark lain.** Benchmark yang banyak alokasi membuat benchmark berikutnya terkena GC. Jalankan benchmark yang dibandingkan secara terpisah atau acak urutannya.
6. **`-race` atau `-cover` aktif.** Instrumentasi mengubah hasil secara drastis. Jangan benchmark dengan flag itu.
7. **Membandingkan antar mesin** atau antar versi Go tanpa menyebutkannya.
8. **Micro-benchmark menang, program kalah.** Fungsi yang 20% lebih cepat secara terisolasi belum tentu membuat request 1% lebih cepat. Untuk keputusan besar, ukur end-to-end dan gunakan profiler (topik Performa & Profiling).

---

## 9. Checklist best practice

1. **`for b.Loop()`** untuk benchmark baru (Go 1.24+). Setup sebelum loop.
2. **`b.ReportAllocs()`** atau `-benchmem`; perhatikan allocs/op, bukan hanya ns/op.
3. **Beberapa ukuran input** lewat sub-benchmark `n=...`.
4. **`-count 10`**, jalankan lama/baru **bergantian atau diacak**, bandingkan dengan benchstat.
5. **Abaikan perbedaan di bawah noise floor** mesinmu. Lakukan A/A test sesekali.
6. **Mesin tenang**: tutup aplikasi berat, colokkan charger laptop, hindari mesin CI bersama untuk angka absolut.
7. **Jangan benchmark dengan `-race`/`-cover`.**
8. **Test regresi yang deterministik** dengan `testing.AllocsPerRun` atau hitungan operasi, bukan batas waktu.
9. **Sebutkan konteks** saat melaporkan: CPU, OS, versi Go, perintah yang dipakai.

---

## Ringkasan

- Benchmark: `BenchmarkXxx(b *testing.B)`, dijalankan dengan `go test -run '^$' -bench . -benchmem`.
- `b.Loop` (Go 1.24) memanggil fungsi benchmark sekali, mengatur timer otomatis, dan menjaga hasil di dalam loop tetap hidup sehingga tidak dihapus compiler. Gaya `b.N` memanggil fungsi (dan setup) berkali-kali.
- Dead code elimination bisa membuat benchmark mengukur loop kosong (0,23 ns/op). Waspadai angka di bawah ~1 ns.
- `ResetTimer` (gaya lama), sub-benchmark `b.Run`, `ReportMetric`, `SetBytes`, `RunParallel`, `-cpu`, `-benchtime Nx`.
- Satu run bukan hasil. Noise beberapa persen normal. Kode identik bisa tampak "signifikan" jika urutan run tidak diacak.
- benchstat: median + Mann-Whitney U; `~` berarti tidak terbukti beda. Butuh minimal 4–5 sampel per sisi untuk bisa signifikan.
- Test performa di CI harus deterministik: hitung alokasi dan operasi, jangan waktu.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

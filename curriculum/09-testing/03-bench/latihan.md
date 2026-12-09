# Latihan: Benchmark yang Benar (b.Loop)

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/09-testing/03-bench/`.

**Test di topik ini tidak pernah mengukur waktu**, karena waktu tidak deterministik dan akan membuat test flaky. Yang diperiksa:

- **Jumlah alokasi** dengan `testing.AllocsPerRun` (Pemanasan 1, Soal 2).
- **Struktur benchmark-mu** (Pemanasan 2, Soal 1). Kamu menulis fungsi benchmark di `soal.go` (`BenchParse`, `BenchUkuran`). Test menjalankannya lewat `testing.Benchmark` dengan `-benchtime` jumlah iterasi tetap (mis. `400x`), lalu menghitung berapa kali fungsi-fungsi di `pendukung.go` dipanggil. Fungsi itu (`MuatData`, `ParseBaris`, `BuatData`, `Jumlahkan`) mencatat setiap panggilan.
- **Statistik** untuk membandingkan hasil benchmark (Soal 3–5), seperti benchstat.

File `pendukung.go` tidak perlu diubah.

---

## Pemanasan 1 — Gabung ⭐

**Test:** `TestPemanasan01Gabung`

Gabungkan `parts` dengan pemisah `sep`, dengan **tepat satu** alokasi.

```go
Gabung([]string{"a", "b", "c"}, ", ") // "a, b, c"
Gabung([]string{"", ""}, "|")         // "|"
Gabung(nil, ",")                      // ""
```

Test memakai 200 kata dan memeriksa `testing.AllocsPerRun(...) == 1`.

<details><summary>Petunjuk</summary>

Hitung panjang total dulu: jumlah `len(p)` ditambah `len(sep) * (len(parts)-1)`. Lalu `var b strings.Builder; b.Grow(total)` dan tulis semua bagian. `b.String()` tidak menyalin, jadi satu-satunya alokasi adalah dari `Grow`. Tanpa `Grow`, Builder tumbuh beberapa kali seperti `append`.

</details>

---

## Pemanasan 2 — BenchParse ⭐

**Test:** `TestPemanasan02BenchParse`

Tulis benchmark untuk `ParseBaris`:

```go
func BenchParse(b *testing.B) {
	data := MuatData() // setup mahal: sekali saja
	b.ReportAllocs()
	// for b.Loop() { ... ParseBaris(baris ke-i, bergiliran) ... }
	// b.ReportMetric(float64(len(data)), "baris")
}
```

Test menjalankannya dengan `-benchtime 400x` dan memeriksa:

- `MuatData` dipanggil **1 kali**. Dengan gaya `for i := 0; i < b.N; i++`, fungsi benchmark dipanggil dua kali (sekali dengan `b.N = 1`), jadi setup juga dua kali dan test gagal. Ini disengaja: kamu harus memakai `b.Loop`.
- `ParseBaris` dipanggil **tepat 400 kali**.
- Metrik kustom `"baris"` bernilai 4.

<details><summary>Petunjuk</summary>

Pakai counter `i` di luar loop: `ParseBaris(data[i%len(data)]); i++`. Memutar beberapa input menghindari branch predictor "menghafal" satu input (materi bagian 8).

</details>

---

## Soal 1 — BenchUkuran (sub-benchmark) ⭐⭐

**Test:** `TestSoal01BenchUkuran`

Tulis benchmark dengan satu sub-benchmark per nilai di `Ukuran` (`10, 100, 1000`), bernama `n=10`, `n=100`, `n=1000`. Di setiap sub-benchmark: `data := BuatData(n)` sekali, lalu `for b.Loop()` yang memanggil `Jumlahkan(data)`.

Test memeriksa bahwa `BuatData` dipanggil dengan urutan `[10 100 1000]` (sekali per ukuran), dan `Jumlahkan` dipanggil tepat 300 kali untuk setiap ukuran (`-benchtime 300x`).

Jalankan sendiri versimu sebagai benchmark sungguhan untuk melihat nama sub-benchmark-nya. Buat file `bench_test.go` di folder ini (hapus lagi setelahnya):

```go
func BenchmarkUkuran(b *testing.B) { BenchUkuran(b) }
```

```bash
go test -run '^$' -bench Ukuran -benchmem ./curriculum/09-testing/03-bench/
```

<details><summary>Petunjuk</summary>

Setup harus berada **di dalam** closure `b.Run` (sebelum `b.Loop`), bukan di luar. Kalau dibuat di luar, data untuk semua ukuran dibuat di awal; itu juga sah secara pengukuran, tapi bentuk yang diminta adalah setup per sub-benchmark. Ingat loop variable `n` aman ditangkap closure sejak Go 1.22.

</details>

---

## Soal 2 — AppendAngka ⭐⭐

**Test:** `TestSoal02AppendAngka`

Tulis API gaya *append* (seperti `strconv.AppendInt`): tambahkan angka-angka ke `dst`, dipisah koma, dan kembalikan slice hasilnya.

```go
AppendAngka([]byte("x="), []int{1, -2, 30}) // "x=1,-2,30"
AppendAngka(nil, nil)                       // ""
```

Jika `cap(dst)` cukup, **0 alokasi**, dan hasilnya memakai backing array `dst`. Test memakai ulang buffer: `buf = AppendAngka(buf[:0], xs)`.

<details><summary>Petunjuk</summary>

`strconv.AppendInt(dst, int64(x), 10)` tidak mengalokasi jika cap cukup. Jangan pakai `strconv.Itoa` atau `fmt.Sprint` (keduanya membuat string baru).

</details>

---

## Soal 3 — Ringkas ⭐⭐

**Test:** `TestSoal03Ringkas`

Hitung statistik dari sampel benchmark (misalnya ns/op dari `-count 10`): `Mean`, `Median`, `StdDev` (sampel, pembagi `n-1`), dan `CV` (koefisien variasi, `StdDev/Mean*100`).

```go
Ringkas([]float64{2, 4, 4, 4, 5, 5, 7, 9})
// Mean 5, Median 4.5, StdDev √(32/7) ≈ 2.138, CV ≈ 42.76
```

Jangan mengubah `xs` (urutkan salinannya untuk median). Jaga kasus tepi: kosong, satu elemen (`StdDev` 0), `Mean` 0 (`CV` 0).

<details><summary>Petunjuk</summary>

`slices.Sorted(slices.Values(xs))` membuat salinan terurut. CV berguna untuk membandingkan noise antar benchmark yang skalanya berbeda: CV 3% pada benchmark 300 ns sama berisiknya dengan CV 3% pada benchmark 3 ms.

</details>

---

## Soal 4 — MannWhitneyP ⭐⭐⭐

**Test:** `TestSoal04MannWhitney`

Implementasikan p-value dua sisi uji Mann-Whitney U exact (algoritma di doc comment).

```go
MannWhitneyP([]float64{1, 2, 3}, []float64{4, 5, 6})                 // 0.1      (2/20)
MannWhitneyP([]float64{1, 2, 3, 4}, []float64{5, 6, 7, 8})           // 0.02857  (2/70)
MannWhitneyP([]float64{100, 101, 102, 103, 104}, []float64{90, 91, 92, 93, 94}) // 0.00794 (2/252)
MannWhitneyP([]float64{1, 4, 5, 8}, []float64{2, 3, 6, 7})           // 1
```

<details><summary>Petunjuk</summary>

Hitung U dengan dua loop bersarang. Untuk distribusi exact, pakai DP: `f(i, j, k)` = banyaknya cara menyusun `i` elemen a dan `j` elemen b (berurutan dari kecil ke besar) dengan U = k. Lihat elemen **terbesar**: jika milik a, ia tidak lebih kecil dari elemen b mana pun, jadi U tidak bertambah → `f(i-1, j, k)`. Jika milik b, semua `i` elemen a lebih kecil darinya → `f(i, j-1, k-i)`. Basis: `f(0, j, 0) = f(i, 0, 0) = 1`. Total semua `f(n1, n2, k)` adalah `C(n1+n2, n1)`.

</details>

---

## Soal 5 — Bandingkan ⭐⭐

**Test:** `TestSoal05Bandingkan`

Tiru satu baris benchstat: persentase perubahan median, atau `~` jika tidak signifikan.

```go
Bandingkan([]float64{100, 101, 102, 103, 104}, []float64{80, 81, 82, 83, 84})
// "-19.61% (p=0.008)"
Bandingkan([]float64{100, 101, 102}, []float64{50, 51, 52})
// "~ (p=0.100)"   ← turun 50%, tapi 3 sampel tidak pernah cukup
```

<details><summary>Petunjuk</summary>

`fmt.Sprintf("%+.2f%% (p=%.3f)", delta, p)`. Flag `+` memaksa tanda muncul untuk angka positif. Pakai `Ringkas(...).Median` dari Soal 3.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Lakukan A/A test di mesinmu: dua benchmark identik, `-count 10`, lalu bandingkan dengan `Bandingkan`. Ulangi dengan `-shuffle on` dan `-count 1` sepuluh kali. Seberapa besar noise floor mesinmu?
2. Tulis `BenchParse` versi `b.N` dengan `b.ResetTimer()` di file `_test.go` terpisah, jalankan keduanya, dan bandingkan hasil serta lama total run-nya.
3. Jalankan `go build -gcflags=-m ./curriculum/09-testing/03-bench/` dan cari fungsi mana di `pendukung.go` yang di-inline.

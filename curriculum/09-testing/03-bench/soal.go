// Package benchlab berisi latihan untuk topik "Benchmark yang Benar (b.Loop)".
//
// Test di topik ini TIDAK mengukur waktu (waktu tidak deterministik). Yang
// diperiksa: jumlah alokasi (testing.AllocsPerRun), jumlah pemanggilan fungsi
// di dalam benchmark-mu, dan perhitungan statistik untuk membandingkan hasil.
package benchlab

import "testing"

// Gabung menggabungkan semua parts dengan pemisah sep, dengan TEPAT SATU
// alokasi (untuk hasil string-nya). Jangan pakai strings.Join (latihannya
// adalah strings.Builder + Grow). Hasil untuk parts kosong: "".
//
//	Gabung([]string{"a", "b", "c"}, ", ") == "a, b, c"
func Gabung(parts []string, sep string) string {
	// TODO: implementasikan
	return ""
}

// BenchParse adalah BENCHMARK untuk ParseBaris. Test menjalankannya lewat
// testing.Benchmark. Syarat:
//
//   - Panggil MuatData() TEPAT SEKALI (setup, di luar loop).
//   - Pakai b.Loop() (bukan b.N), dan di setiap iterasi panggil ParseBaris
//     TEPAT SEKALI, bergiliran untuk setiap baris data.
//   - Panggil b.ReportAllocs().
//   - Setelah loop, laporkan jumlah baris data sebagai metrik kustom:
//     b.ReportMetric(float64(len(data)), "baris").
func BenchParse(b *testing.B) {
	// TODO: implementasikan
}

// BenchUkuran adalah benchmark dengan SUB-BENCHMARK, satu per nilai di Ukuran
// (urut), bernama fmt.Sprintf("n=%d", n). Di setiap sub-benchmark:
//
//   - setup: data := BuatData(n), TEPAT SEKALI per sub-benchmark;
//   - loop b.Loop() yang memanggil Jumlahkan(data) sekali per iterasi.
func BenchUkuran(b *testing.B) {
	// TODO: implementasikan
}

// AppendAngka menambahkan bilangan-bilangan xs ke dst dalam format desimal
// dipisah koma (tanpa spasi), lalu mengembalikan slice hasilnya, seperti
// strconv.AppendInt. Jika cap(dst) cukup, JANGAN alokasi sama sekali.
//
//	AppendAngka([]byte("x="), []int{1, -2, 30}) → "x=1,-2,30"
//	AppendAngka(nil, nil)                       → "" (len 0)
func AppendAngka(dst []byte, xs []int) []byte {
	// TODO: implementasikan
	return nil
}

// Ringkasan adalah statistik dari beberapa sampel hasil benchmark (mis. ns/op
// dari -count=10).
type Ringkasan struct {
	Mean   float64
	Median float64 // untuk jumlah genap: rata-rata dua nilai tengah
	StdDev float64 // simpangan baku SAMPEL (pembagi n-1); 0 jika n < 2
	CV     float64 // koefisien variasi dalam persen: StdDev / Mean * 100; 0 jika Mean == 0
}

// Ringkas menghitung Ringkasan dari xs. xs tidak boleh diubah.
// xs kosong → Ringkasan{} (semua nol).
func Ringkas(xs []float64) Ringkasan {
	// TODO: implementasikan
	return Ringkasan{}
}

// MannWhitneyP mengembalikan p-value DUA SISI uji Mann-Whitney U (exact) untuk
// sampel a dan b, seperti yang dipakai benchstat. Langkah:
//
//  1. U = jumlah pasangan (x di a, y di b) dengan x < y, ditambah 0.5 untuk
//     setiap pasangan x == y.
//  2. Umin = min(U, len(a)*len(b) - U).
//  3. Di bawah hipotesis nol (tanpa nilai kembar), hitung distribusi exact U:
//     banyaknya cara = C(n1+n2, n1). p = 2 * P(U' <= Umin), maksimum 1.
//
// a atau b kosong → 1.
func MannWhitneyP(a, b []float64) float64 {
	// TODO: implementasikan
	return 0
}

// Bandingkan meniru satu baris output benchstat untuk metrik "lebih kecil
// lebih baik" (mis. ns/op):
//
//   - delta = (median(baru) - median(lama)) / median(lama) * 100
//   - p = MannWhitneyP(lama, baru)
//   - jika p > 0.05 → "~ (p=0.310)"   (tidak signifikan, format p 3 desimal)
//   - selain itu    → "-12.34% (p=0.008)" atau "+5.00% (p=0.029)"
//     (delta 2 desimal, selalu dengan tanda + atau -).
func Bandingkan(lama, baru []float64) string {
	// TODO: implementasikan
	return ""
}

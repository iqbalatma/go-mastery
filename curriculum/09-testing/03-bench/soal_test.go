package benchlab

import (
	"flag"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

// jalankanBench menjalankan fungsi benchmark f dengan jumlah iterasi tetap
// (-test.benchtime=Nx), supaya hasilnya deterministik dan cepat.
func jalankanBench(t *testing.T, n int, f func(*testing.B)) (r testing.BenchmarkResult, ok bool) {
	t.Helper()
	fl := flag.Lookup("test.benchtime")
	lama := fl.Value.String()
	if err := flag.Set("test.benchtime", fmt.Sprintf("%dx", n)); err != nil {
		t.Fatal(err)
	}
	defer flag.Set("test.benchtime", lama)
	resetPenghitung()
	defer func() {
		if p := recover(); p != nil {
			t.Errorf("benchmark panic: %v", p)
			ok = false
		}
	}()
	return testing.Benchmark(f), true
}

func TestPemanasan01Gabung(t *testing.T) {
	tests := []struct {
		parts []string
		sep   string
		want  string
	}{
		{[]string{"a", "b", "c"}, ", ", "a, b, c"},
		{[]string{"satu"}, "-", "satu"},
		{[]string{"", ""}, "|", "|"},
		{[]string{"x", "y"}, "", "xy"},
		{nil, ",", ""},
		{[]string{}, ",", ""},
	}
	for _, tc := range tests {
		if got := Gabung(tc.parts, tc.sep); got != tc.want {
			t.Errorf("Gabung(%q, %q) = %q, mau %q", tc.parts, tc.sep, got, tc.want)
		}
	}
	parts := strings.Fields(strings.Repeat("kata ", 200))
	allocs := testing.AllocsPerRun(50, func() { _ = Gabung(parts, ", ") })
	if allocs != 1 {
		t.Errorf("Gabung 200 kata: %.0f alokasi, mau tepat 1 (Grow dengan ukuran yang tepat)", allocs)
	}
	if got := Gabung(parts, ", "); got != strings.Join(parts, ", ") {
		t.Errorf("Gabung 200 kata salah")
	}
}

func TestPemanasan02BenchParse(t *testing.T) {
	const n = 400
	r, ok := jalankanBench(t, n, BenchParse)
	if !ok {
		return
	}
	if got := jumlahMuatData.Load(); got != 1 {
		t.Errorf("MuatData dipanggil %d kali, mau 1. Setup harus di luar loop, dan b.Loop menjalankan fungsi benchmark sekali saja (b.N memanggilnya berkali-kali)", got)
	}
	if got := jumlahParse.Load(); got != n {
		t.Errorf("ParseBaris dipanggil %d kali dengan -benchtime=%dx, mau %d (sekali per iterasi b.Loop)", got, n, n)
	}
	if r.N != n {
		t.Errorf("BenchmarkResult.N = %d, mau %d", r.N, n)
	}
	if got, ok := r.Extra["baris"]; !ok || got != 4 {
		t.Errorf(`metrik "baris" = %v (ada=%v), mau 4: panggil b.ReportMetric(float64(len(data)), "baris")`, got, ok)
	}
}

func TestSoal01BenchUkuran(t *testing.T) {
	const n = 300
	if _, ok := jalankanBench(t, n, BenchUkuran); !ok {
		return
	}
	if !slices.Equal(ukuranDibuat, Ukuran) {
		t.Errorf("BuatData dipanggil dengan ukuran %v, mau %v (sekali per sub-benchmark, urut)", ukuranDibuat, Ukuran)
	}
	for _, u := range Ukuran {
		if got := ukuranDiproses[u]; got != n {
			t.Errorf("Jumlahkan(data n=%d) dipanggil %d kali, mau %d", u, got, n)
		}
	}
	if len(ukuranDiproses) > len(Ukuran) {
		t.Errorf("Jumlahkan dipanggil dengan ukuran tak terduga: %v", ukuranDiproses)
	}

}

func TestSoal02AppendAngka(t *testing.T) {
	tests := []struct {
		dst  string
		xs   []int
		want string
	}{
		{"x=", []int{1, -2, 30}, "x=1,-2,30"},
		{"", []int{0}, "0"},
		{"", nil, ""},
		{"[", []int{math.MaxInt64, math.MinInt64}, "[9223372036854775807,-9223372036854775808"},
		{"", []int{7, 7, 7}, "7,7,7"},
	}
	for _, tc := range tests {
		got := AppendAngka([]byte(tc.dst), tc.xs)
		if string(got) != tc.want {
			t.Errorf("AppendAngka(%q, %v) = %q, mau %q", tc.dst, tc.xs, got, tc.want)
		}
	}
	buf := make([]byte, 0, 256)
	xs := []int{12, -345, 6789, 0, 42}
	allocs := testing.AllocsPerRun(100, func() { buf = AppendAngka(buf[:0], xs) })
	if allocs != 0 {
		t.Errorf("AppendAngka dengan cap cukup: %.0f alokasi, mau 0", allocs)
	}
	if string(buf) != "12,-345,6789,0,42" {
		t.Errorf("hasil dengan buffer dipakai ulang = %q", buf)
	}
	// Harus memakai backing array dst bila cap cukup.
	dst := make([]byte, 2, 64)
	copy(dst, "a:")
	got := AppendAngka(dst, []int{5})
	if len(got) > 0 && &got[0] != &dst[0] {
		t.Error("cap(dst) cukup tapi hasil pindah ke backing array baru")
	}
}

func dekat(a, b float64) bool { return math.Abs(a-b) < 1e-9*math.Max(1, math.Abs(b)) }

func TestSoal03Ringkas(t *testing.T) {
	tests := []struct {
		xs   []float64
		want Ringkasan
	}{
		{nil, Ringkasan{}},
		{[]float64{5}, Ringkasan{Mean: 5, Median: 5}},
		{[]float64{2, 4, 4, 4, 5, 5, 7, 9}, Ringkasan{Mean: 5, Median: 4.5, StdDev: math.Sqrt(32.0 / 7), CV: math.Sqrt(32.0/7) / 5 * 100}},
		{[]float64{10, 1, 4}, Ringkasan{Mean: 5, Median: 4, StdDev: math.Sqrt(21), CV: math.Sqrt(21) / 5 * 100}},
		{[]float64{-1, 1}, Ringkasan{Mean: 0, Median: 0, StdDev: math.Sqrt(2), CV: 0}},
	}
	for _, tc := range tests {
		in := slices.Clone(tc.xs)
		got := Ringkas(in)
		if !dekat(got.Mean, tc.want.Mean) || !dekat(got.Median, tc.want.Median) ||
			!dekat(got.StdDev, tc.want.StdDev) || !dekat(got.CV, tc.want.CV) {
			t.Errorf("Ringkas(%v) = %+v, mau %+v", tc.xs, got, tc.want)
		}
		if !slices.Equal(in, tc.xs) {
			t.Errorf("Ringkas mengubah input menjadi %v", in)
		}
	}
}

func TestSoal04MannWhitney(t *testing.T) {
	lima := []float64{100, 101, 102, 103, 104}
	tests := []struct {
		nama string
		a, b []float64
		want float64
	}{
		{"5v5 terpisah total", lima, []float64{90, 91, 92, 93, 94}, 2.0 / 252},
		{"5v5 terpisah, arah lain", []float64{90, 91, 92, 93, 94}, lima, 2.0 / 252},
		{"3v3 terpisah total", []float64{1, 2, 3}, []float64{4, 5, 6}, 2.0 / 20},
		{"4v4 terpisah total", []float64{1, 2, 3, 4}, []float64{5, 6, 7, 8}, 2.0 / 70},
		{"satu tumpang tindih", []float64{1, 2, 3, 5}, []float64{4, 6, 7, 8}, 4.0 / 70},
		{"bercampur", []float64{1, 4, 5, 8}, []float64{2, 3, 6, 7}, 1},
		{"sama persis", []float64{1, 1, 1}, []float64{1, 1, 1}, 1},
		{"ukuran beda", []float64{1, 2}, []float64{3, 4, 5}, 2.0 / 10},
		{"kosong", nil, []float64{1}, 1},
	}
	for _, tc := range tests {
		if got := MannWhitneyP(tc.a, tc.b); !dekat(got, tc.want) {
			t.Errorf("%s: MannWhitneyP(%v, %v) = %.6f, mau %.6f", tc.nama, tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSoal05Bandingkan(t *testing.T) {
	tests := []struct {
		lama, baru []float64
		want       string
	}{
		{[]float64{100, 101, 102, 103, 104}, []float64{80, 81, 82, 83, 84}, "-19.61% (p=0.008)"},
		{[]float64{100, 101, 102, 103, 104}, []float64{110, 111, 112, 113, 114}, "+9.80% (p=0.008)"},
		{[]float64{100, 101, 102}, []float64{50, 51, 52}, "~ (p=0.100)"},
		{[]float64{10, 12, 11, 13}, []float64{11, 10, 13, 12}, "~ (p=1.000)"},
		{[]float64{1, 2, 3, 4}, []float64{5, 6, 7, 8}, "+160.00% (p=0.029)"},
		{[]float64{1, 2, 3, 5}, []float64{4, 6, 7, 8}, "~ (p=0.057)"},
	}
	for _, tc := range tests {
		if got := Bandingkan(tc.lama, tc.baru); got != tc.want {
			t.Errorf("Bandingkan(%v, %v) = %q, mau %q", tc.lama, tc.baru, got, tc.want)
		}
	}
}

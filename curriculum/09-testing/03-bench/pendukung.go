package benchlab

import (
	"strings"
	"sync/atomic"
)

// File ini berisi kode pendukung untuk soal. Kamu TIDAK perlu mengubahnya.
// Fungsi-fungsi di sini MENGHITUNG berapa kali dipanggil, supaya test bisa
// memeriksa struktur benchmark-mu tanpa bergantung pada waktu.

// Penghitung panggilan. Test me-reset-nya sebelum menjalankan benchmark-mu.
var (
	jumlahMuatData  atomic.Int64
	jumlahParse     atomic.Int64
	jumlahBuatData  atomic.Int64
	jumlahJumlahkan atomic.Int64
	ukuranDibuat    []int // urutan argumen BuatData
	ukuranDiproses  = map[int]int{}
)

// MuatData mensimulasikan setup yang MAHAL (membaca file fixture, dsb.).
// Panggil sekali saja per benchmark, di luar loop.
func MuatData() []string {
	jumlahMuatData.Add(1)
	return []string{
		"budi,25,jakarta",
		"siti,31,bandung",
		"andi,19,surabaya",
		"rina,42,medan",
	}
}

// Baris adalah hasil ParseBaris.
type Baris struct {
	Nama string
	Umur int
	Kota string
}

// ParseBaris adalah kode yang ingin di-benchmark di Pemanasan 2.
func ParseBaris(s string) Baris {
	jumlahParse.Add(1)
	nama, sisa, _ := strings.Cut(s, ",")
	umurStr, kota, _ := strings.Cut(sisa, ",")
	umur := 0
	for _, c := range umurStr {
		umur = umur*10 + int(c-'0')
	}
	return Baris{nama, umur, kota}
}

// Ukuran adalah ukuran input untuk sub-benchmark di Soal 1.
var Ukuran = []int{10, 100, 1000}

// BuatData membuat slice berisi n bilangan (setup per sub-benchmark).
func BuatData(n int) []int {
	jumlahBuatData.Add(1)
	ukuranDibuat = append(ukuranDibuat, n)
	s := make([]int, n)
	for i := range s {
		s[i] = i
	}
	return s
}

// Jumlahkan adalah kode yang di-benchmark di Soal 1.
func Jumlahkan(xs []int) int {
	jumlahJumlahkan.Add(1)
	ukuranDiproses[len(xs)]++
	t := 0
	for _, x := range xs {
		t += x
	}
	return t
}

func resetPenghitung() {
	jumlahMuatData.Store(0)
	jumlahParse.Store(0)
	jumlahBuatData.Store(0)
	jumlahJumlahkan.Store(0)
	ukuranDibuat = nil
	ukuranDiproses = map[int]int{}
}

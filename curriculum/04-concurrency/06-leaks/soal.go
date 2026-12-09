// Package leaklab berisi latihan untuk topik "Race Condition, Deadlock & Goroutine Leak".
//
// Semua test dijalankan dengan -race. Tipe Akun dan error-nya ada di pendukung.go
// (tidak perlu diubah).
package leaklab

import (
	"context"
	"net/http"
	"time"
)

// Counter adalah penghitung yang aman dipakai dari banyak goroutine.
// Zero value siap pakai.
type Counter struct {
	// TODO: tambahkan field yang kamu perlukan
}

// Inc menambah penghitung sebanyak 1.
func (c *Counter) Inc() {
	// TODO: implementasikan
}

// Value mengembalikan nilai penghitung saat ini.
func (c *Counter) Value() int {
	// TODO: implementasikan
	return 0
}

// Pertama menjalankan setiap fungsi di goroutine-nya sendiri dan mengembalikan
// hasil yang PERTAMA tersedia. Goroutine yang kalah tidak boleh bocor: semuanya
// harus bisa selesai walaupun hasilnya tidak pernah dibaca.
// fns kosong → 0.
func Pertama(fns []func() int) int {
	// TODO: implementasikan
	return 0
}

// Inventori menyimpan stok barang dan aman dipakai dari banyak goroutine.
type Inventori struct {
	// TODO: tambahkan field yang kamu perlukan
}

// NewInventori membuat inventori dari stok awal (map boleh disalin).
func NewInventori(stok map[string]int) *Inventori {
	// TODO: implementasikan
	return &Inventori{}
}

// Ambil mengurangi stok item sebanyak n HANYA jika stok mencukupi, secara atomik
// (pemeriksaan dan pengurangan tidak boleh disela goroutine lain).
// Kembalikan true jika berhasil. n <= 0 atau item tidak dikenal → false.
func (inv *Inventori) Ambil(item string, n int) bool {
	// TODO: implementasikan
	return false
}

// Sisa mengembalikan stok item saat ini (0 untuk item tidak dikenal).
func (inv *Inventori) Sisa(item string) int {
	// TODO: implementasikan
	return 0
}

// Transfer memindahkan n dari akun dari ke akun ke, secara atomik terhadap kedua akun.
//
//   - Tidak boleh deadlock walaupun Transfer(a, b) dan Transfer(b, a) berjalan bersamaan.
//   - n <= 0 atau dari == ke → ErrTransferTidakValid.
//   - Saldo dari < n → ErrSaldoKurang (tidak ada yang berubah).
func Transfer(dari, ke *Akun, n int) error {
	// TODO: implementasikan
	return nil
}

// Angka mengembalikan channel yang mengirim 0, 1, 2, ... tanpa henti.
// Saat ctx dibatalkan, goroutine pengirim harus berhenti dan MENUTUP channel,
// walaupun tidak ada lagi yang membaca.
func Angka(ctx context.Context) <-chan int {
	// TODO: implementasikan
	return nil
}

// Heartbeat memanggil beat setiap interval sampai ctx dibatalkan, lalu kembali.
// Pakai time.Ticker dan pastikan ticker dihentikan sebelum kembali.
// interval <= 0 → langsung kembali tanpa memanggil beat.
func Heartbeat(ctx context.Context, interval time.Duration, beat func(time.Time)) {
	// TODO: implementasikan
}

// HitungBocor menjalankan fn, lalu mengembalikan berapa goroutine yang masih
// tersisa dibanding sebelum fn dijalankan (minimal 0).
//
// Goroutine butuh waktu untuk selesai, jadi jangan langsung menghitung: periksa
// berulang kali (misalnya tiap 1ms) sampai jumlahnya kembali ke awal atau batas
// waktu habis. Jika sudah kembali ke awal, langsung kembalikan 0 tanpa menunggu batas.
func HitungBocor(fn func(), batas time.Duration) int {
	// TODO: implementasikan
	return 0
}

// AmbilDenganTimeout melakukan GET ke url memakai client, dengan batas waktu timeout
// untuk SELURUH request (termasuk membaca body), dan mengembalikan body-nya.
//
//   - Request harus memakai context turunan ctx, sehingga pembatalan ctx juga menghentikannya.
//   - Body response harus selalu ditutup.
//   - Status di luar 2xx → error.
func AmbilDenganTimeout(ctx context.Context, client *http.Client, url string, timeout time.Duration) ([]byte, error) {
	// TODO: implementasikan
	return nil, nil
}

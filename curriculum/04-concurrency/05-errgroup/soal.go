// Package errgrouplab berisi latihan untuk topik "errgroup & Structured Concurrency".
//
// Boleh memakai golang.org/x/sync/errgroup dan golang.org/x/sync/singleflight
// (keduanya sudah ada di go.mod), serta sync, sync/atomic, context, errors.
// Aturan structured concurrency berlaku di SEMUA soal: saat fungsi kembali,
// tidak boleh ada goroutine milik fungsi itu yang masih berjalan.
package errgrouplab

import (
	"context"
)

// JalankanSemua menjalankan setiap task di goroutine-nya sendiri (bersamaan),
// menunggu SEMUA task selesai, lalu mengembalikan error pertama yang terjadi
// (atau nil jika semua sukses). tasks kosong → nil.
func JalankanSemua(tasks []func() error) error {
	// TODO: implementasikan
	return nil
}

// KuadratParalel menghitung kuadrat setiap elemen nums, satu goroutine per elemen,
// dan mengembalikan hasilnya dengan URUTAN yang sama dengan input.
// nums kosong/nil → slice dengan len 0.
func KuadratParalel(nums []int) []int {
	// TODO: implementasikan
	return nil
}

// AmbilSemua memanggil fetch untuk setiap id secara bersamaan dan mengembalikan
// hasilnya dengan urutan yang sama dengan ids.
//
//   - Jika ada fetch yang gagal, ctx yang diterima fetch lain harus DIBATALKAN,
//     dan AmbilSemua mengembalikan (nil, error pertama).
//   - AmbilSemua baru boleh kembali setelah semua pemanggilan fetch selesai.
//   - ids kosong → (slice len 0, nil).
func AmbilSemua(ctx context.Context, ids []int, fetch func(ctx context.Context, id int) (string, error)) ([]string, error) {
	// TODO: implementasikan
	return nil, nil
}

// ProsesTerbatas memanggil fn untuk setiap item dengan paling banyak `limit`
// pemanggilan yang berjalan bersamaan. limit <= 0 berarti tanpa batas.
//
//   - Kembalikan error pertama (atau nil).
//   - Setelah ada error, item yang BELUM dimulai tidak boleh diproses lagi
//     (fn tidak boleh dipanggil untuk item tersebut).
//   - fn menerima ctx yang dibatalkan begitu ada error.
func ProsesTerbatas(ctx context.Context, items []int, limit int, fn func(ctx context.Context, item int) error) error {
	// TODO: implementasikan
	return nil
}

// Penampung menjalankan task di background dengan kapasitas tetap.
// Jika kapasitas penuh, task baru DITOLAK (bukan menunggu): ini pola load shedding.
type Penampung struct {
	// TODO: tambahkan field yang kamu perlukan
}

// NewPenampung membuat Penampung yang menjalankan paling banyak `kapasitas`
// task bersamaan (kapasitas >= 1).
func NewPenampung(kapasitas int) *Penampung {
	// TODO: implementasikan
	return &Penampung{}
}

// Kirim mencoba menjalankan fn di goroutine baru. Kembalikan true jika fn
// dijalankan, false jika kapasitas sedang penuh. Kirim TIDAK BOLEH memblokir.
func (p *Penampung) Kirim(fn func() error) bool {
	// TODO: implementasikan
	return false
}

// Tunggu menunggu semua task yang diterima selesai, lalu mengembalikan
// error pertama dari task-task tersebut (atau nil).
func (p *Penampung) Tunggu() error {
	// TODO: implementasikan
	return nil
}

// Loader adalah cache read-through yang kebal cache stampede.
//
//   - Get(key) mengembalikan nilai dari cache jika sudah ada.
//   - Jika belum ada, panggil load(key). Banyak Get bersamaan untuk key yang SAMA
//     hanya boleh memicu SATU pemanggilan load; semuanya menerima hasil yang sama.
//   - Hasil sukses disimpan di cache. Error TIDAK disimpan: Get berikutnya mencoba lagi.
//   - Aman dipakai dari banyak goroutine.
type Loader struct {
	// TODO: tambahkan field yang kamu perlukan
}

// NewLoader membuat Loader yang memakai load untuk mengisi cache.
func NewLoader(load func(key string) (string, error)) *Loader {
	// TODO: implementasikan
	return &Loader{}
}

// Get mengembalikan nilai untuk key (lihat aturan di doc Loader).
func (l *Loader) Get(key string) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// CariPertama menjalankan semua sumber bersamaan dan mengembalikan hasil dari
// sumber PERTAMA yang sukses.
//
//   - Begitu ada yang sukses, ctx sumber lain dibatalkan.
//   - Sumber yang GAGAL tidak boleh membatalkan yang lain (berbeda dengan errgroup.WithContext).
//   - Jika semua gagal, kembalikan errors.Join dari semua error (urutan sesuai index).
//   - sumber kosong → error (bebas, asal non-nil).
//   - Fungsi baru boleh kembali setelah SEMUA goroutine sumber selesai.
func CariPertama(ctx context.Context, sumber []func(ctx context.Context) (string, error)) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// Package cancellab berisi latihan untuk topik "Cancel Propagation & Context Tree".
//
// Semua fungsi menerima context.Context sebagai parameter pertama, sesuai konvensi Go.
// Paket golang.org/x/sync/errgroup TIDAK dipakai di sini: tujuannya membangun
// mekanismenya sendiri dengan context, goroutine, dan sync.
package cancellab

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// ===== Pemanasan 1 =====

// SudahBatal melaporkan apakah ctx sudah dibatalkan (Done sudah tertutup).
// Fungsi ini TIDAK BOLEH memblokir: jika ctx belum batal, langsung kembalikan false.
func SudahBatal(ctx context.Context) bool {
	// TODO: implementasikan
	return false
}

// ===== Pemanasan 2 =====

// Jumlahkan menjumlahkan semua angka dari channel angka sampai channel itu ditutup,
// lalu mengembalikan (total, nil).
//
// Jika ctx dibatalkan sebelum channel ditutup, berhenti dan kembalikan
// (total sejauh ini, ctx.Err()).
func Jumlahkan(ctx context.Context, angka <-chan int) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// ===== Soal 1 =====

// Hitung mengembalikan channel yang mengirim mulai, mulai+1, mulai+2, ... tanpa henti.
//
//   - Pengiriman dilakukan oleh SATU goroutine yang dibuat di dalam Hitung.
//   - Saat ctx dibatalkan, goroutine itu harus berhenti dan MENUTUP channel,
//     walaupun tidak ada lagi yang membaca channel (jangan sampai macet di send).
//   - Hitung sendiri tidak boleh memblokir.
func Hitung(ctx context.Context, mulai int) <-chan int {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// NewHandler membungkus fungsi kerja menjadi http.Handler.
//
//   - kerja HARUS dipanggil dengan context milik request (r.Context()), supaya
//     kerja ikut batal saat client memutus koneksi.
//   - Sukses: status 200, body persis string hasil kerja.
//   - kerja gagal DAN context request sudah batal (client pergi): jangan menulis
//     apa pun ke response, langsung return.
//   - kerja gagal karena hal lain: http.Error dengan status 500 dan pesan
//     "internal error". Jangan bocorkan isi error ke client.
func NewHandler(kerja func(ctx context.Context) (string, error)) http.Handler {
	// TODO: implementasikan
	return nil
}

// ===== Soal 3 =====

// JalankanSemua menjalankan semua tugas secara bersamaan (satu goroutine per tugas)
// dengan context turunan dari ctx yang dibuat lewat context.WithCancelCause.
//
//   - Tugas pertama yang mengembalikan error membatalkan context turunan dengan
//     error itu sebagai cause, sehingga tugas lain bisa membaca context.Cause(ctx).
//   - Tunggu SEMUA tugas selesai sebelum return.
//   - Kembalikan error pertama, atau nil jika semua tugas sukses.
//   - Setelah JalankanSemua return, context yang diberikan ke tugas harus sudah
//     dibatalkan (jangan bocorkan context).
func JalankanSemua(ctx context.Context, tugas ...func(ctx context.Context) error) error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 4 =====

// JalankanDiBelakang menjalankan job di goroutine baru, misalnya menulis audit log
// setelah response HTTP terkirim. Context yang diberikan ke job harus:
//
//   - tetap membawa semua value dari ctx (request ID, trace, dsb.),
//   - TIDAK ikut batal ketika ctx dibatalkan,
//   - punya batas waktu sendiri selama batas sejak JalankanDiBelakang dipanggil,
//   - dibatalkan (cancel dipanggil) setelah job selesai.
//
// Kembalikan fungsi tunggu yang memblokir sampai job selesai.
func JalankanDiBelakang(ctx context.Context, batas time.Duration, job func(ctx context.Context)) (tunggu func()) {
	// TODO: implementasikan
	return nil
}

// ===== Soal 5 =====

// ErrTanpaSumber dikembalikan Tercepat bila tidak ada sumber sama sekali.
var ErrTanpaSumber = errors.New("cancellab: tidak ada sumber")

// Tercepat menjalankan semua sumber secara bersamaan dan mengembalikan hasil
// sukses PERTAMA. Contoh nyata: query ke beberapa replica, ambil yang paling cepat.
//
//   - Setelah ada yang sukses, batalkan context sumber lain.
//   - Tunggu SEMUA goroutine sumber selesai sebelum return (tidak ada goroutine bocor).
//   - Semua sumber gagal: kembalikan errors.Join dari semua error.
//   - ctx dibatalkan sebelum ada yang sukses: kembalikan error yang
//     errors.Is(err, ctx.Err()) bernilai true.
//   - Tanpa sumber: kembalikan ErrTanpaSumber.
func Tercepat(ctx context.Context, sumber ...func(ctx context.Context) (string, error)) (string, error) {
	// TODO: implementasikan
	return "", nil
}

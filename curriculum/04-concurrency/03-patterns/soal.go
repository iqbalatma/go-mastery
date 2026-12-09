// Package patternlab berisi latihan untuk topik
// "Pola: Pipeline, Fan-in/out, Worker Pool, Semaphore".
//
// Aturan umum: setiap goroutine yang kamu buat harus punya jalan keluar, dan
// setiap channel output ditutup oleh goroutine yang mengirim ke sana.
// Jangan pakai golang.org/x/sync (errgroup/semaphore): tujuannya membangun
// pola ini dari channel, sync.WaitGroup, dan context.
package patternlab

import "context"

// ===== Pemanasan 1 =====

// Hitung adalah generator: mengembalikan channel yang mengirim 0, 1, ..., n-1
// lalu ditutup. n <= 0 → channel langsung ditutup tanpa nilai.
func Hitung(n int) <-chan int {
	// TODO: implementasikan
	return nil
}

// ===== Pemanasan 2 =====

// Kuadratkan adalah satu tahap pipeline: membaca setiap nilai dari in dan
// mengirim kuadratnya ke channel output, dengan urutan yang sama. Output
// ditutup setelah in ditutup.
func Kuadratkan(in <-chan int) <-chan int {
	// TODO: implementasikan
	return nil
}

// ===== Soal 1 =====

// Angka mengirim start, start+1, start+2, ... TANPA HENTI sampai ctx
// dibatalkan, lalu menutup channel output.
func Angka(ctx context.Context, start int) <-chan int {
	// TODO: implementasikan
	return nil
}

// Kali mengirim v*k untuk setiap v dari in. Output ditutup saat in ditutup
// ATAU saat ctx dibatalkan (mana yang lebih dulu). Goroutine Kali tidak boleh
// terblok selamanya walaupun tidak ada lagi yang membaca output.
func Kali(ctx context.Context, in <-chan int, k int) <-chan int {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// GabungSemua (fan-in) meneruskan semua nilai dari chs ke satu channel
// output. Output ditutup setelah SEMUA input ditutup, atau segera setelah ctx
// dibatalkan (walaupun input belum ditutup). Tanpa input → output langsung
// ditutup.
func GabungSemua(ctx context.Context, chs ...<-chan int) <-chan int {
	// TODO: implementasikan
	return nil
}

// ===== Soal 3 =====

// ProsesBerbatas (fan-out berbatas) menjalankan f untuk setiap item dengan
// paling banyak n pemanggilan f yang berjalan BERSAMAAN, dan mengembalikan
// hasil dengan urutan yang sama dengan items. n <= 0 dianggap 1.
// items kosong → slice kosong (len 0).
func ProsesBerbatas(items []string, n int, f func(string) string) []string {
	// TODO: implementasikan
	return nil
}

// ===== Soal 4 =====

// Semaphore membatasi jumlah pemegang izin yang aktif bersamaan.
// Implementasikan dengan buffered channel.
type Semaphore struct {
	// TODO: tambahkan field yang dibutuhkan
}

// NewSemaphore membuat semaphore dengan n izin (n <= 0 dianggap 1).
func NewSemaphore(n int) *Semaphore {
	// TODO: implementasikan
	return &Semaphore{}
}

// Acquire mengambil satu izin, menunggu bila semua izin sedang dipakai.
// Jika ctx dibatalkan sebelum izin didapat, kembalikan ctx.Err() (dan izin
// TIDAK diambil).
func (s *Semaphore) Acquire(ctx context.Context) error {
	// TODO: implementasikan
	return nil
}

// TryAcquire mengambil satu izin tanpa menunggu. true jika berhasil.
func (s *Semaphore) TryAcquire() bool {
	// TODO: implementasikan
	return false
}

// Release mengembalikan satu izin.
func (s *Semaphore) Release() {
	// TODO: implementasikan
}

// ===== Soal 5 =====

// AmbilHarga memanggil fetch untuk setiap id dengan paling banyak `limit`
// pemanggilan bersamaan (limit <= 0 dianggap 1), dan mengembalikan hasil
// sesuai urutan ids.
//
//   - Jika satu fetch gagal: batalkan context yang diteruskan ke fetch lain,
//     jangan memulai fetch baru, tunggu fetch yang sedang berjalan selesai,
//     lalu kembalikan (nil, error pertama).
//   - Jika ctx induk dibatalkan: kembalikan (nil, ctx.Err()) dengan cara yang
//     sama.
//   - ids kosong → (slice kosong, nil).
//
// Semua goroutine harus sudah selesai saat AmbilHarga return.
func AmbilHarga(ctx context.Context, ids []int, limit int, fetch func(ctx context.Context, id int) (int, error)) ([]int, error) {
	// TODO: implementasikan
	return nil, nil
}

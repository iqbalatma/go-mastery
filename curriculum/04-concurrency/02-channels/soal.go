// Package chanlab berisi latihan untuk topik "Channel: Semantik, Buffer & select".
//
// Semua test dijalankan dengan -race. Goroutine yang kamu buat harus selalu
// punya jalan keluar (jangan sampai terblok selamanya setelah input habis).
package chanlab

import (
	"errors"
	"time"
)

// ===== Pemanasan 1 =====

// Kumpulkan membaca SEMUA nilai dari ch sampai ch ditutup, lalu
// mengembalikannya sesuai urutan diterima. Channel kosong yang langsung
// ditutup → slice kosong (len 0).
func Kumpulkan(ch <-chan int) []int {
	// TODO: implementasikan
	return nil
}

// ===== Pemanasan 2 =====

// Status adalah hasil percobaan membaca channel tanpa menunggu.
type Status int

const (
	Kosong   Status = iota // belum ada nilai, channel masih terbuka
	Ada                    // berhasil mendapat nilai
	Tertutup               // channel sudah ditutup dan isinya habis
)

// CobaTerima mencoba membaca satu nilai dari ch TANPA blocking.
//
//   - Ada nilai → (nilai, Ada).
//   - Tidak ada nilai dan ch masih terbuka (termasuk ch nil) → (0, Kosong).
//   - ch sudah ditutup dan buffer-nya habis → (0, Tertutup).
func CobaTerima(ch <-chan int) (int, Status) {
	// TODO: implementasikan
	return 0, Kosong
}

// ===== Soal 1 =====

// PingPong menjalankan dua goroutine, "ping" dan "pong", yang bergantian
// menambahkan namanya ke log sebanyak n kali masing-masing, dimulai dari ping:
// ["ping" "pong" "ping" "pong" ...] (panjang 2n). Giliran diatur dengan
// channel UNBUFFERED (bola dioper bolak-balik). Kedua goroutine harus sudah
// selesai saat PingPong return. n <= 0 → slice kosong.
func PingPong(n int) []string {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// ErrTimeout dan ErrTertutup dikembalikan oleh TerimaDenganTimeout.
var (
	ErrTimeout  = errors.New("chanlab: timeout")
	ErrTertutup = errors.New("chanlab: channel tertutup")
)

// TerimaDenganTimeout menunggu satu nilai dari ch paling lama d.
//
//   - Dapat nilai sebelum d habis → (nilai, nil).
//   - ch ditutup sebelum ada nilai → (0, ErrTertutup).
//   - d habis → (0, ErrTimeout).
//
// Hentikan timer yang kamu buat sebelum return.
func TerimaDenganTimeout(ch <-chan int, d time.Duration) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// ===== Soal 3 =====

// Gabung meneruskan semua nilai dari a dan b ke satu channel output, dalam
// urutan apa pun nilai itu tiba. Channel output ditutup setelah a DAN b
// sama-sama ditutup dan semua nilainya sudah diteruskan.
//
// Kerjakan dengan SATU goroutine dan satu select (petunjuk: channel nil).
func Gabung(a, b <-chan int) <-chan int {
	// TODO: implementasikan
	return nil
}

// ===== Soal 4 =====

// Sinyal adalah "pengumuman sekali jalan" yang bisa ditunggu banyak goroutine
// sekaligus, mirip ctx.Done(). Zero value TIDAK harus siap pakai: selalu buat
// dengan BuatSinyal.
type Sinyal struct {
	// TODO: tambahkan field yang dibutuhkan
}

// BuatSinyal membuat Sinyal yang belum dikirim.
func BuatSinyal() *Sinyal {
	// TODO: implementasikan
	return &Sinyal{}
}

// Tunggu mengembalikan channel yang ditutup saat Kirim dipanggil. Semua
// pemanggil mendapat channel yang SAMA.
func (s *Sinyal) Tunggu() <-chan struct{} {
	// TODO: implementasikan
	return nil
}

// Kirim membangunkan semua yang menunggu. Aman dipanggil berkali-kali dan dari
// banyak goroutine sekaligus (tidak boleh panic). Kembalikan true hanya untuk
// pemanggilan yang benar-benar mengirim (yang pertama), false untuk sisanya.
func (s *Sinyal) Kirim() bool {
	// TODO: implementasikan
	return false
}

// ===== Soal 5 =====

// Batch mengelompokkan nilai dari in menjadi slice berukuran maksimal size.
// Sebuah batch dikirim ke output saat:
//
//   - isinya mencapai size, ATAU
//   - sudah lewat `tunggu` sejak nilai PERTAMA di batch itu diterima, ATAU
//   - in ditutup (sisa batch yang belum kosong dikirim, lalu output ditutup).
//
// Batch kosong tidak pernah dikirim. Setiap batch adalah slice baru (jangan
// memakai ulang backing array yang sama). size <= 0 dianggap 1.
func Batch(in <-chan int, size int, tunggu time.Duration) <-chan []int {
	// TODO: implementasikan
	return nil
}

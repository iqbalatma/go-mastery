// Package bufferinglab berisi latihan untuk topik "bufio, Buffer Pooling & Backpressure".
//
// Hanya stdlib. Package bufio, bytes, sync, context, io, dan errors boleh dipakai,
// KECUALI di Soal 5 (BufWriter): jangan bungkus bufio.Writer, tulis sendiri.
package bufferinglab

import (
	"bytes"
	"context"
	"io"
	"sync"
)

// CountLines menghitung jumlah baris di r memakai bufio.Scanner.
//
//   - Baris terakhir tanpa '\n' tetap dihitung. Input kosong → 0.
//   - Error dari r harus dikembalikan (jangan lupa sc.Err()).
//
// Di soal ini semua baris lebih pendek dari 64 KB.
func CountLines(r io.Reader) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// WriteLines menulis setiap elemen lines diikuti '\n' ke w, memakai bufio.Writer
// supaya w hanya menerima sedikit panggilan Write. Kembalikan error tulis jika ada.
func WriteLines(w io.Writer, lines []string) error {
	// TODO: implementasikan
	return nil
}

// LongestLine mengembalikan baris terpanjang di r (tanpa '\n'). Jika ada beberapa
// yang sama panjang, kembalikan yang pertama.
//
//   - Baris sampai maxLen byte (tidak termasuk '\n') HARUS didukung, walaupun maxLen
//     jauh di atas 64 KB.
//   - Baris yang lebih panjang dari maxLen → kembalikan error yang memenuhi
//     errors.Is(err, bufio.ErrTooLong).
//   - Input di soal ini tidak memakai "\r\n".
func LongestLine(r io.Reader, maxLen int) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// TailLines mengembalikan n baris TERAKHIR dari r (tanpa '\n'), urut dari yang
// paling lama. Jika r punya kurang dari n baris, kembalikan semuanya. n <= 0 → slice kosong.
//
// Simpan paling banyak n baris di memori (jangan simpan semua baris lalu potong).
// Ingat: sc.Bytes() menunjuk ke buffer internal Scanner yang dipakai ulang.
func TailLines(r io.Reader, n int) ([][]byte, error) {
	// TODO: implementasikan
	return nil, nil
}

// BufferPool adalah pool *bytes.Buffer di atas sync.Pool.
//
//   - Get selalu mengembalikan buffer yang KOSONG (Len() == 0), bekas atau baru.
//   - Put membuang buffer dengan Cap() > maxCap (jangan dikembalikan ke pool).
//
// Boleh mengubah field struct ini.
type BufferPool struct {
	pool   sync.Pool
	maxCap int
}

// NewBufferPool membuat pool yang menolak buffer berkapasitas lebih dari maxCap.
func NewBufferPool(maxCap int) *BufferPool {
	// TODO: implementasikan
	return &BufferPool{}
}

// Get mengambil buffer kosong dari pool (atau membuat baru).
func (p *BufferPool) Get() *bytes.Buffer {
	// TODO: implementasikan
	return nil
}

// Put mengembalikan b ke pool, kecuali b terlalu besar.
func (p *BufferPool) Put(b *bytes.Buffer) {
	// TODO: implementasikan
}

// Produce mengirim items secara berurutan ke channel ber-buffer berkapasitas capacity
// (capacity < 0 diperlakukan sebagai 0), dari goroutine terpisah, lalu menutup channel.
//
//   - Backpressure: saat channel penuh, producer MENUNGGU (jangan buang item,
//     jangan menampung di slice lain).
//   - Jika ctx dibatalkan, producer berhenti mengirim, menutup channel, dan goroutine-nya
//     selesai, walaupun tidak ada yang membaca lagi.
func Produce(ctx context.Context, items []int, capacity int) <-chan int {
	// TODO: implementasikan
	return nil
}

// BufWriter adalah versi sederhana bufio.Writer. JANGAN memakai bufio di sini.
//
// Aturan (sama dengan bufio.Writer):
//   - Write menampung data di buffer berukuran tetap. Saat buffer penuh, isinya ditulis
//     ke w dalam SATU panggilan Write, lalu buffer dikosongkan.
//   - Jika buffer KOSONG dan sisa p lebih besar dari kapasitas buffer, tulis p langsung
//     ke w (tanpa menyalin ke buffer).
//   - Flush menulis isi buffer (jika ada) ke w dalam satu panggilan.
//   - Error bersifat sticky: setelah w gagal sekali, Write dan Flush selalu mengembalikan
//     error yang sama tanpa memanggil w lagi.
//   - Jika w menulis lebih sedikit dari yang diminta tanpa error, anggap io.ErrShortWrite.
//
// Boleh mengubah field struct ini.
type BufWriter struct {
	w   io.Writer
	buf []byte
	n   int
	err error
}

// NewBufWriter membuat BufWriter dengan buffer berukuran size (size <= 0 → 4096).
func NewBufWriter(w io.Writer, size int) *BufWriter {
	// TODO: implementasikan
	return &BufWriter{}
}

// Write menampung p. Kembalikan jumlah byte dari p yang diterima (ditampung atau ditulis).
func (b *BufWriter) Write(p []byte) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// Flush menulis isi buffer ke w.
func (b *BufWriter) Flush() error {
	// TODO: implementasikan
	return nil
}

// Buffered mengembalikan jumlah byte yang sedang ditampung.
func (b *BufWriter) Buffered() int {
	// TODO: implementasikan
	return 0
}

// Package designlab berisi latihan untuk topik
// "Desain Interface: Kecil, di Sisi Konsumen".
package designlab

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
)

// ===== Pemanasan 1 =====

// HitungByte membaca r sampai habis dan mengembalikan jumlah byte yang terbaca.
// io.EOF bukan error (kembalikan nil). Error lain dikembalikan bersama jumlah
// byte yang sempat terbaca.
func HitungByte(r io.Reader) (int64, error) {
	// TODO: implementasikan
	return 0, nil
}

// ===== Pemanasan 2 =====

// Greeter menyapa seseorang.
type Greeter interface {
	Greet(name string) string
}

// GreeterFunc adalah adapter: fungsi biasa yang memenuhi Greeter
// (pola yang sama dengan http.HandlerFunc).
type GreeterFunc func(name string) string

var _ Greeter = GreeterFunc(nil)

// Greet memanggil f(name).
func (f GreeterFunc) Greet(name string) string {
	// TODO: implementasikan
	return ""
}

// SapaSemua mengembalikan hasil g.Greet untuk setiap nama, dengan urutan yang sama.
// names kosong → slice kosong (boleh nil).
func SapaSemua(g Greeter, names []string) []string {
	// TODO: implementasikan
	return nil
}

// ===== Soal 1 =====

// User adalah data pengguna.
type User struct {
	ID    int64
	Nama  string
	Email string
}

var (
	// ErrNotFound dikembalikan UserGetter jika user tidak ada.
	ErrNotFound = errors.New("designlab: user tidak ditemukan")
	// ErrNoEmail dikembalikan Remind jika user tidak punya email.
	ErrNoEmail = errors.New("designlab: user tidak punya email")
)

// UserGetter dan Sender adalah interface di SISI KONSUMEN: hanya berisi method
// yang benar-benar dipakai Reminder.
type UserGetter interface {
	GetUser(ctx context.Context, id int64) (User, error)
}

type Sender interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Reminder mengirim email pengingat.
type Reminder struct {
	Users UserGetter
	Mail  Sender
}

// Remind mengambil user id lalu mengirim email pengingat:
//
//   - Error dari GetUser dibungkus: fmt.Errorf("ambil user %d: %w", id, err).
//   - Email kosong → kembalikan ErrNoEmail, JANGAN memanggil Send.
//   - Send(ctx, user.Email, "Pengingat", "Halo <Nama>, jangan lupa menyelesaikan pesananmu.")
//   - Error dari Send dibungkus: fmt.Errorf("kirim: %w", err).
//   - Sukses → nil.
func (r *Reminder) Remind(ctx context.Context, id int64) error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// Size mencoba mengetahui jumlah byte yang tersisa di r TANPA membacanya,
// memakai interface opsional:
//
//  1. Jika r punya method Len() int (strings.Reader, bytes.Reader, bytes.Buffer),
//     kembalikan (int64(Len()), true).
//  2. Jika r punya method Stat() (fs.FileInfo, error) (misalnya *os.File), Stat
//     sukses, dan hasilnya file biasa (Mode().IsRegular()), kembalikan (Size(), true).
//  3. Selain itu kembalikan (0, false).
func Size(r io.Reader) (int64, bool) {
	// TODO: implementasikan
	return 0, false
}

// ===== Soal 3 =====

// Middleware membungkus sebuah handler.
type Middleware func(http.Handler) http.Handler

// Chain membungkus h dengan mws. mws[0] adalah lapisan TERLUAR:
// Chain(h, A, B) sama dengan A(B(h)). Tanpa middleware, kembalikan h.
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	// TODO: implementasikan
	return nil
}

// RequireHeader mengembalikan middleware yang menolak request tanpa header name
// (atau header kosong) dengan http.Error(w, "header <name> wajib", http.StatusBadRequest).
// Request yang valid diteruskan ke handler berikutnya.
func RequireHeader(name string) Middleware {
	// TODO: implementasikan
	return nil
}

// ===== Soal 4 =====

// CountingConn adalah net.Conn yang menghitung byte yang dibaca dan ditulis.
// Ia meng-embed net.Conn sehingga semua method lain (Close, SetDeadline, ...)
// otomatis diteruskan. Penghitung harus aman dipakai banyak goroutine
// (Read dan Write sering berjalan di goroutine berbeda).
type CountingConn struct {
	net.Conn
	// TODO: tambahkan field penghitung
}

var _ net.Conn = (*CountingConn)(nil)

// NewCountingConn membungkus c.
func NewCountingConn(c net.Conn) *CountingConn {
	// TODO: implementasikan
	return nil
}

// Read meneruskan ke conn asli dan menambah penghitung byte terbaca.
func (c *CountingConn) Read(p []byte) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// Write meneruskan ke conn asli dan menambah penghitung byte tertulis.
func (c *CountingConn) Write(p []byte) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// BytesRead mengembalikan total byte yang sudah dibaca.
func (c *CountingConn) BytesRead() int64 {
	// TODO: implementasikan
	return 0
}

// BytesWritten mengembalikan total byte yang sudah ditulis.
func (c *CountingConn) BytesWritten() int64 {
	// TODO: implementasikan
	return 0
}

// ===== Soal 5 =====

// StatusRecorder membungkus http.ResponseWriter untuk mencatat status code dan
// jumlah byte body, TANPA menyembunyikan kemampuan opsional ResponseWriter asli.
type StatusRecorder struct {
	http.ResponseWriter
	// TODO: tambahkan field
}

// NewStatusRecorder membungkus w.
func NewStatusRecorder(w http.ResponseWriter) *StatusRecorder {
	// TODO: implementasikan
	return nil
}

// WriteHeader mencatat status code PERTAMA saja, lalu meneruskannya.
func (s *StatusRecorder) WriteHeader(code int) {
	// TODO: implementasikan
}

// Write meneruskan p. Jika belum ada status tercatat, catat 200 (seperti
// perilaku ResponseWriter asli). Tambahkan jumlah byte yang berhasil ditulis.
func (s *StatusRecorder) Write(p []byte) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// Status mengembalikan status yang tercatat, atau 0 jika belum ada yang ditulis.
func (s *StatusRecorder) Status() int {
	// TODO: implementasikan
	return 0
}

// BytesWritten mengembalikan jumlah byte body yang sudah ditulis.
func (s *StatusRecorder) BytesWritten() int64 {
	// TODO: implementasikan
	return 0
}

// Flush meneruskan ke ResponseWriter asli jika ia memenuhi http.Flusher;
// jika tidak, tidak melakukan apa-apa.
func (s *StatusRecorder) Flush() {
	// TODO: implementasikan
}

// Unwrap mengembalikan ResponseWriter asli, supaya http.ResponseController bisa
// menemukan kemampuan lain (Hijack, SetReadDeadline, ...).
func (s *StatusRecorder) Unwrap() http.ResponseWriter {
	// TODO: implementasikan
	return nil
}

// LogStatus adalah middleware yang memanggil logFn(status, bytes) SETELAH next
// selesai. Jika handler tidak menulis apa pun, status yang dilaporkan 200
// (default net/http).
func LogStatus(next http.Handler, logFn func(status int, bytes int64)) http.Handler {
	// TODO: implementasikan
	return nil
}

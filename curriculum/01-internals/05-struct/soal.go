// Package structlab berisi latihan topik "Struct: Zero Value, Layout Memori & Embedding".
//
// Baca latihan.md untuk spesifikasi lengkap tiap soal.
package structlab

import (
	"errors"
	"time"
)

// =====================================================================
// Pemanasan 1 — Config dengan Nilai Default
// =====================================================================

// Config menyimpan pengaturan server. Zero value-nya (Config{}) harus tetap
// bisa dipakai: field yang kosong berarti "pakai nilai default".
type Config struct {
	Host string
	Port int
}

// Addr mengembalikan alamat "host:port".
//
//   - Host kosong ("") → pakai "localhost".
//   - Port 0 → pakai 8080.
//
// Contoh: Config{}.Addr() == "localhost:8080",
// Config{Host: "api.local", Port: 9000}.Addr() == "api.local:9000".
func (c Config) Addr() string {
	// TODO: implementasikan
	return ""
}

// =====================================================================
// Pemanasan 2 — Hitung Titik Unik
// =====================================================================

// Point adalah titik di bidang 2D. Semua field-nya comparable,
// jadi Point bisa dibandingkan dengan == dan dipakai sebagai key map.
type Point struct {
	X, Y int
}

// CountUnique mengembalikan jumlah titik yang berbeda di ps.
// Contoh: [{1 2} {3 4} {1 2}] → 2. Slice kosong atau nil → 0.
func CountUnique(ps []Point) int {
	// TODO: implementasikan
	return 0
}

// =====================================================================
// Soal 1 — Susun Ulang Field
// =====================================================================

// Event menyimpan satu kejadian analitik. Urutan field di bawah boros
// memori karena padding. Susun ulang field-nya (JANGAN ganti nama/tipe,
// jangan tambah/hapus field) agar unsafe.Sizeof(Event{}) seminimal mungkin.
type Event struct {
	// TODO: susun ulang field di bawah ini
	Active bool
	ID     int64
	Flag   bool
	Count  int32
	Name   string
	Level  uint8
	Score  float64
	Kind   uint16
}

// =====================================================================
// Soal 2 — Stack dengan Zero Value Berguna
// =====================================================================

// Stack adalah stack LIFO generik. Zero value Stack[T] harus langsung bisa
// dipakai tanpa constructor: `var s Stack[int]; s.Push(1)`.
type Stack[T any] struct {
	// TODO: tambahkan field yang dibutuhkan
}

// Push menaruh v di puncak stack.
func (s *Stack[T]) Push(v T) {
	// TODO: implementasikan
}

// Pop mengambil elemen puncak. ok=false bila stack kosong (v = zero value T).
func (s *Stack[T]) Pop() (v T, ok bool) {
	// TODO: implementasikan
	return v, false
}

// Peek melihat elemen puncak tanpa mengambilnya. ok=false bila kosong.
func (s *Stack[T]) Peek() (v T, ok bool) {
	// TODO: implementasikan
	return v, false
}

// Len mengembalikan jumlah elemen.
func (s *Stack[T]) Len() int {
	// TODO: implementasikan
	return 0
}

// =====================================================================
// Soal 3 — SafeSet: Aman Concurrent, Zero Value Berguna
// =====================================================================

// SafeSet adalah himpunan string yang aman dipakai banyak goroutine.
// Zero value harus langsung bisa dipakai. Method Lock/Unlock TIDAK boleh
// bocor menjadi API publik.
type SafeSet struct {
	// TODO: tambahkan field yang dibutuhkan
}

// Add menambahkan s. Mengembalikan true bila s belum ada sebelumnya.
func (ss *SafeSet) Add(s string) bool {
	// TODO: implementasikan
	return false
}

// Has melaporkan apakah s ada di set.
func (ss *SafeSet) Has(s string) bool {
	// TODO: implementasikan
	return false
}

// Remove menghapus s. Mengembalikan true bila s tadinya ada.
func (ss *SafeSet) Remove(s string) bool {
	// TODO: implementasikan
	return false
}

// Len mengembalikan jumlah elemen.
func (ss *SafeSet) Len() int {
	// TODO: implementasikan
	return 0
}

// =====================================================================
// Soal 4 — Functional Options
// =====================================================================

// Server adalah konfigurasi server. Field sengaja unexported: satu-satunya
// cara membuat Server yang valid adalah lewat NewServer.
type Server struct {
	addr    string
	timeout time.Duration
	maxConn int
	tls     bool
}

// Option mengubah konfigurasi Server dan boleh menolak nilai tidak valid.
type Option func(*Server) error

// NewServer membuat Server dengan default timeout 30s, maxConn 100, tls false,
// lalu menerapkan opts secara berurutan.
// Error bila addr kosong atau ada option yang mengembalikan error.
func NewServer(addr string, opts ...Option) (*Server, error) {
	// TODO: implementasikan
	return nil, errors.New("TODO: implementasikan NewServer")
}

// WithTimeout mengatur timeout. Error bila d <= 0.
func WithTimeout(d time.Duration) Option {
	// TODO: implementasikan
	return func(*Server) error { return nil }
}

// WithMaxConn mengatur jumlah koneksi maksimum. Error bila n < 1.
func WithMaxConn(n int) Option {
	// TODO: implementasikan
	return func(*Server) error { return nil }
}

// WithTLS mengaktifkan TLS.
func WithTLS() Option {
	// TODO: implementasikan
	return func(*Server) error { return nil }
}

// =====================================================================
// Soal 5 — Dedupe dengan Struct sebagai Map Key
// =====================================================================

// Visit adalah satu kunjungan halaman. Visit TIDAK comparable karena Tags slice.
type Visit struct {
	UserID int
	Path   string
	Tags   []string
}

// DedupeVisits membuang Visit duplikat berdasarkan pasangan (UserID, Path),
// mempertahankan kemunculan PERTAMA dan urutan aslinya.
// Tidak boleh memodifikasi slice input. Input kosong/nil -> slice panjang 0.
func DedupeVisits(vs []Visit) []Visit {
	// TODO: implementasikan
	return nil
}

// =====================================================================
// Soal 6 — Embedding & Override Method
// =====================================================================

// ErrRateLimited dikembalikan saat penerima melewati batas kirim.
var ErrRateLimited = errors.New("rate limited")

// Notifier adalah kontrak pengirim notifikasi.
type Notifier interface {
	Notify(to, msg string) error
	Name() string
}

// BaseNotifier mencatat semua pesan terkirim dalam format "to:msg".
// JANGAN ubah BaseNotifier.
type BaseNotifier struct {
	Sent []string
}

// Notify mencatat pesan.
func (b *BaseNotifier) Notify(to, msg string) error {
	b.Sent = append(b.Sent, to+":"+msg)
	return nil
}

// Name mengembalikan nama notifier.
func (b *BaseNotifier) Name() string { return "base" }

// RateLimitedNotifier membungkus *BaseNotifier lewat embedding.
// Limit <= 0 berarti tanpa batas.
type RateLimitedNotifier struct {
	*BaseNotifier
	Limit int
	// TODO: tambahkan field yang dibutuhkan
}

// Notify meneruskan ke BaseNotifier selama jumlah pesan untuk `to` belum
// melewati Limit. Bila sudah, kembalikan ErrRateLimited dan JANGAN kirim.
func (r *RateLimitedNotifier) Notify(to, msg string) error {
	// TODO: implementasikan
	return errors.New("TODO: implementasikan Notify")
}

// Name mengembalikan "ratelimited(" + nama notifier yang dibungkus + ")".
func (r *RateLimitedNotifier) Name() string {
	// TODO: implementasikan
	return ""
}

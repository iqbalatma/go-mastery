// Package synclab berisi latihan untuk topik
// "sync: Mutex, RWMutex, Once, Cond, Pool & atomic".
//
// Semua test dijalankan dengan -race. Tipe yang berisi mutex/atomic jangan
// di-copy: selalu pakai receiver pointer (go vet copylocks akan mengingatkan).
package synclab

import (
	"bytes"
	"time"
)

// ===== Pemanasan 1 =====

// Saldo adalah saldo rekening yang aman dipakai banyak goroutine.
// Zero value siap pakai (saldo 0).
type Saldo struct {
	// TODO: tambahkan field yang dibutuhkan
}

// Setor menambah saldo sebesar n (n > 0).
func (s *Saldo) Setor(n int64) {
	// TODO: implementasikan
}

// Tarik mengurangi saldo sebesar n jika saldo cukup dan mengembalikan true.
// Jika saldo kurang, saldo tidak berubah dan kembalikan false.
// Saldo TIDAK PERNAH boleh negatif, walaupun banyak goroutine menarik bersamaan.
func (s *Saldo) Tarik(n int64) bool {
	// TODO: implementasikan
	return false
}

// Nilai mengembalikan saldo saat ini.
func (s *Saldo) Nilai() int64 {
	// TODO: implementasikan
	return 0
}

// ===== Pemanasan 2 =====

// MuatSekali membungkus load supaya hanya dijalankan SEKALI, saat fungsi
// hasil pertama kali dipanggil (lazy). Semua pemanggilan, termasuk yang
// bersamaan dari banyak goroutine, mendapat nilai dan error yang sama.
// load tidak boleh dipanggil sebelum fungsi hasil dipanggil.
func MuatSekali(load func() (string, error)) func() (string, error) {
	// TODO: implementasikan
	return nil
}

// ===== Soal 1 =====

// Ringkasan adalah potret Statistik pada satu saat.
type Ringkasan struct {
	Request     int64
	Error       int64
	MaksLatensi time.Duration
}

// Statistik mengumpulkan metrik request dari banyak goroutine TANPA mutex:
// gunakan tipe di sync/atomic. Zero value siap pakai.
type Statistik struct {
	// TODO: tambahkan field yang dibutuhkan
}

// Catat mencatat satu request: Request bertambah 1, Error bertambah 1 jika
// err != nil, dan MaksLatensi diperbarui jika latensi lebih besar.
func (s *Statistik) Catat(latensi time.Duration, err error) {
	// TODO: implementasikan
}

// Snapshot mengembalikan nilai-nilai saat ini.
func (s *Statistik) Snapshot() Ringkasan {
	// TODO: implementasikan
	return Ringkasan{}
}

// ===== Soal 2 =====

// Config adalah konfigurasi aplikasi. Setelah disimpan di ConfigStore,
// sebuah *Config TIDAK BOLEH diubah lagi (immutable).
type Config struct {
	Versi int
	Fitur map[string]bool
}

// ConfigStore menyimpan konfigurasi yang dibaca di setiap request dan
// diperbarui sesekali. Load harus lock-free (pakai atomic.Pointer).
type ConfigStore struct {
	// TODO: tambahkan field yang dibutuhkan
}

// NewConfigStore membuat store dengan konfigurasi awal.
func NewConfigStore(awal Config) *ConfigStore {
	// TODO: implementasikan
	return &ConfigStore{}
}

// Load mengembalikan konfigurasi saat ini (tidak pernah nil).
func (s *ConfigStore) Load() *Config {
	// TODO: implementasikan
	return nil
}

// Update menghitung konfigurasi baru dari yang lama dengan f, lalu
// menyimpannya secara atomik. Update yang berjalan bersamaan TIDAK BOLEH
// saling menimpa (tidak ada update yang hilang). f boleh dipanggil lebih
// dari sekali jika terjadi balapan, jadi f harus bebas efek samping dan
// tidak boleh mengubah config lama (buat map baru bila perlu).
func (s *ConfigStore) Update(f func(lama Config) Config) {
	// TODO: implementasikan
}

// ===== Soal 3 =====

// MaksKapasitas: buffer yang kapasitasnya lebih besar dari ini tidak
// dikembalikan ke pool (supaya satu request besar tidak menahan memori besar).
const MaksKapasitas = 64 << 10

// BufPool adalah pool *bytes.Buffer di atas sync.Pool. Zero value siap pakai.
type BufPool struct {
	// TODO: tambahkan field yang dibutuhkan
}

// Ambil mengembalikan buffer KOSONG (Len 0) dari pool, atau buffer baru.
// Tidak pernah nil.
func (p *BufPool) Ambil() *bytes.Buffer {
	// TODO: implementasikan
	return nil
}

// Kembalikan menaruh b ke pool untuk dipakai ulang. Buffer dengan
// Cap() > MaksKapasitas dibuang (tidak disimpan). b nil diabaikan.
func (p *BufPool) Kembalikan(b *bytes.Buffer) {
	// TODO: implementasikan
}

// Gabung menyambung parts dengan sep, memakai buffer dari p.
// Contoh: Gabung(p, []string{"a","b"}, ", ") → "a, b".
func Gabung(p *BufPool, parts []string, sep string) string {
	// TODO: implementasikan
	return ""
}

// ===== Soal 4 =====

// Memo menyimpan hasil compute per key. Zero value siap pakai.
//
//   - compute untuk sebuah key dipanggil PALING BANYAK SEKALI pada satu waktu:
//     pemanggil lain untuk key yang sama menunggu dan mendapat hasil yang sama.
//   - Key berbeda dihitung PARALEL (jangan memegang lock global selama compute).
//   - Hasil sukses disimpan selamanya. Hasil error TIDAK disimpan: semua yang
//     sedang menunggu mendapat error itu, tapi Get berikutnya menghitung ulang.
type Memo[K comparable, V any] struct {
	// TODO: tambahkan field yang dibutuhkan
}

// Get mengembalikan nilai untuk key, menghitungnya dengan compute bila perlu.
func (m *Memo[K, V]) Get(key K, compute func(K) (V, error)) (V, error) {
	// TODO: implementasikan
	var zero V
	return zero, nil
}

// ===== Soal 5 =====

// Antrian adalah antrian FIFO berkapasitas tetap yang memblok:
// Put menunggu saat penuh, Get menunggu saat kosong.
type Antrian struct {
	// TODO: tambahkan field yang dibutuhkan
}

// NewAntrian membuat antrian berkapasitas kapasitas (<= 0 dianggap 1).
func NewAntrian(kapasitas int) *Antrian {
	// TODO: implementasikan
	return &Antrian{}
}

// Put menambah v ke ekor antrian, menunggu bila penuh. Kembalikan false
// (tanpa menambah) jika antrian sudah ditutup, termasuk bila ditutup saat
// Put sedang menunggu.
func (q *Antrian) Put(v int) bool {
	// TODO: implementasikan
	return false
}

// Get mengambil dari kepala antrian, menunggu bila kosong. Setelah Close,
// sisa isi tetap bisa diambil; setelah habis, kembalikan (0, false).
func (q *Antrian) Get() (int, bool) {
	// TODO: implementasikan
	return 0, false
}

// Close menutup antrian dan membangunkan semua yang sedang menunggu.
// Aman dipanggil berkali-kali.
func (q *Antrian) Close() {
	// TODO: implementasikan
}

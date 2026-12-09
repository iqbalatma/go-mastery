// Package breakerlab berisi latihan untuk topik "Circuit Breaker & Bulkhead".
//
// Logika berbasis waktu memakai clock yang disuntikkan (Settings.Now, parameter now),
// sehingga test bisa memajukan waktu tanpa time.Sleep.
package breakerlab

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Error yang dipakai di seluruh soal. Jangan diubah.
var (
	ErrOpen          = errors.New("circuit breaker terbuka")
	ErrTooManyProbes = errors.New("circuit breaker half-open: kuota probe penuh")
	ErrBulkheadFull  = errors.New("bulkhead penuh")
)

// State adalah keadaan circuit breaker. Tipe pendukung ini sudah lengkap.
type State int

const (
	Closed State = iota
	Open
	HalfOpen
)

func (s State) String() string {
	switch s {
	case Closed:
		return "closed"
	case Open:
		return "open"
	case HalfOpen:
		return "half-open"
	}
	return "unknown"
}

// FailureCounter menghitung kegagalan BERTURUT-TURUT.
// Zero value field internal siap dipakai: &FailureCounter{Threshold: 3}.
type FailureCounter struct {
	Threshold int
	n         int
}

// Record mencatat satu hasil. Sukses me-reset hitungan ke 0.
// Kembalikan true jika hitungan kegagalan berturut-turut sudah >= Threshold.
func (c *FailureCounter) Record(success bool) bool {
	// TODO: implementasikan
	return false
}

// CountsAsFailure memutuskan apakah hasil panggilan ke dependency HTTP
// dihitung sebagai kegagalan DEPENDENCY oleh circuit breaker:
//
//   - err != nil → true, KECUALI errors.Is(err, context.Canceled) (pemanggil sendiri yang membatalkan).
//   - err == nil: status >= 500 → true; selain itu (2xx, 3xx, 4xx termasuk 429) → false.
func CountsAsFailure(status int, err error) bool {
	// TODO: implementasikan
	return false
}

// Settings mengatur Breaker.
type Settings struct {
	// FailureThreshold: jumlah kegagalan berturut-turut di Closed untuk membuka. <= 0 berarti 5.
	FailureThreshold int
	// OpenTimeout: lama di Open sebelum boleh mencoba (HalfOpen).
	OpenTimeout time.Duration
	// HalfOpenMax: maksimal probe yang berjalan BERSAMAAN di HalfOpen, sekaligus jumlah
	// sukses berturut-turut yang dibutuhkan untuk kembali Closed. <= 0 berarti 1.
	HalfOpenMax int
	// IsFailure memutuskan apakah error dihitung kegagalan. nil berarti err != nil.
	// Error yang tidak dihitung diperlakukan seperti sukses (tetap dikembalikan ke pemanggil).
	IsFailure func(error) bool
	// Now adalah clock. nil berarti time.Now.
	Now func() time.Time
}

// Breaker adalah circuit breaker dengan ambang kegagalan berturut-turut.
//
// Aturan:
//   - Closed: jalankan fn. Kegagalan menambah hitungan; jika mencapai FailureThreshold → Open.
//     Sukses me-reset hitungan.
//   - Open: JANGAN jalankan fn, kembalikan ErrOpen. Begitu now - waktuDibuka >= OpenTimeout,
//     breaker menjadi HalfOpen (juga terlihat lewat State()).
//   - HalfOpen: izinkan maksimal HalfOpenMax probe bersamaan; selebihnya ErrTooManyProbes
//     tanpa menjalankan fn. Satu probe gagal → Open lagi (waktuDibuka = sekarang).
//     HalfOpenMax sukses → Closed.
//   - Hasil dari panggilan yang dimulai di "generasi" lain (state sudah berganti sejak
//     panggilan itu dimulai) harus DIABAIKAN.
//   - fn dijalankan TANPA memegang lock. Aman dipakai dari banyak goroutine.
//   - Do mengembalikan error dari fn apa adanya.
type Breaker struct {
	// TODO: tambahkan field yang kamu butuhkan
}

// NewBreaker membuat Breaker dalam keadaan Closed.
func NewBreaker(s Settings) *Breaker {
	// TODO: implementasikan
	return nil
}

// State mengembalikan keadaan saat ini (termasuk transisi Open → HalfOpen bila waktunya tiba).
func (b *Breaker) State() State {
	// TODO: implementasikan
	return Closed
}

// Do menjalankan fn melalui breaker.
func (b *Breaker) Do(fn func() error) error {
	// TODO: implementasikan
	return nil
}

// RollingWindow menghitung total dan kegagalan dalam jendela bergulir,
// dibagi menjadi beberapa bucket berukuran window/buckets.
//
// Bucket ditentukan dari waktu absolut: id = now.UnixNano() / ukuranBucket.
// Counts(now) menjumlahkan bucket dengan id dalam (idSekarang - buckets, idSekarang].
// Aman dipakai dari banyak goroutine.
type RollingWindow struct {
	// TODO: tambahkan field yang kamu butuhkan
}

// NewRollingWindow membuat jendela kosong.
func NewRollingWindow(window time.Duration, buckets int) *RollingWindow {
	// TODO: implementasikan
	return nil
}

// Record mencatat satu hasil pada waktu now.
func (w *RollingWindow) Record(now time.Time, success bool) {
	// TODO: implementasikan
}

// Counts mengembalikan jumlah total dan kegagalan dalam jendela yang berakhir di now.
func (w *RollingWindow) Counts(now time.Time) (total, failures int) {
	// TODO: implementasikan
	return 0, 0
}

// ShouldTrip melaporkan apakah breaker sebaiknya terbuka: total >= minRequests
// DAN failures/total >= ratio.
func (w *RollingWindow) ShouldTrip(now time.Time, minRequests int, ratio float64) bool {
	// TODO: implementasikan
	return false
}

// Bulkhead membatasi jumlah panggilan bersamaan ke satu dependency (semaphore).
// Slot HARUS dikembalikan walaupun fn panic.
type Bulkhead struct {
	// TODO: tambahkan field yang kamu butuhkan
}

// NewBulkhead membuat bulkhead dengan max slot.
func NewBulkhead(max int) *Bulkhead {
	// TODO: implementasikan
	return nil
}

// TryDo menjalankan fn jika ada slot kosong; jika penuh, langsung kembalikan
// ErrBulkheadFull tanpa menjalankan fn.
func (b *Bulkhead) TryDo(fn func() error) error {
	// TODO: implementasikan
	return nil
}

// Do menunggu slot kosong lalu menjalankan fn. Jika ctx selesai sebelum mendapat slot,
// kembalikan error yang membungkus ErrBulkheadFull DAN ctx.Err().
func (b *Bulkhead) Do(ctx context.Context, fn func() error) error {
	// TODO: implementasikan
	return nil
}

// InFlight mengembalikan jumlah slot yang sedang terpakai.
func (b *Bulkhead) InFlight() int {
	// TODO: implementasikan
	return 0
}

// Shed adalah middleware load shedding: jika request yang sedang diproses sudah
// mencapai maxInFlight, balas 503 dengan header Retry-After: 1 tanpa memanggil next.
// Request yang diterima harus dihitung sampai next selesai (termasuk jika next panic).
func Shed(maxInFlight int, next http.Handler) http.Handler {
	// TODO: implementasikan
	return next
}

// Fallback menyimpan hasil sukses terakhir untuk degradasi yang anggun.
//
//   - Get memanggil fn. Sukses → simpan nilainya (beserta waktunya) dan kembalikan (v, false, nil).
//   - fn gagal → jika ada nilai tersimpan yang umurnya <= MaxAge (MaxAge 0 = tanpa batas),
//     kembalikan (nilaiLama, true, nil). Jika tidak ada, kembalikan (zero, false, err).
//   - Now nil berarti time.Now. Aman dipakai dari banyak goroutine (fn dipanggil tanpa lock).
type Fallback[T any] struct {
	MaxAge time.Duration
	Now    func() time.Time

	// TODO: tambahkan field yang kamu butuhkan
}

// Get mengambil nilai lewat fn, atau nilai lama jika fn gagal.
func (f *Fallback[T]) Get(fn func() (T, error)) (v T, stale bool, err error) {
	// TODO: implementasikan
	return v, false, nil
}

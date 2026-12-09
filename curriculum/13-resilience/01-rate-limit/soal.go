// Package ratelimitlab berisi latihan untuk topik "Rate Limiter: Token Bucket & Sliding Window".
//
// Semua fungsi menerima waktu "sekarang" sebagai parameter (now time.Time) atau
// lewat fungsi clock. Jangan panggil time.Now() di dalam limiter: dengan begitu
// test bisa memutar waktu maju mundur secara deterministik tanpa time.Sleep.
package ratelimitlab

import (
	"net/http"
	"time"

	"golang.org/x/time/rate"
)

// FixedWindow membatasi maksimal Limit request per jendela waktu Window.
// Jendela disejajarkan dengan now.Truncate(Window): untuk Window = 1 menit,
// jendelanya 10:00:00–10:00:59, 10:01:00–10:01:59, dan seterusnya.
//
// Zero value field internal siap dipakai: cukup &FixedWindow{Limit: 3, Window: time.Minute}.
// Request yang ditolak tidak ikut dihitung. Tidak perlu aman untuk banyak goroutine.
type FixedWindow struct {
	Limit  int
	Window time.Duration

	start time.Time // awal jendela yang sedang berjalan
	count int       // jumlah request yang lolos di jendela ini
}

// Allow melaporkan apakah request pada waktu now boleh lewat.
func (f *FixedWindow) Allow(now time.Time) bool {
	// TODO: implementasikan
	return false
}

// HitungLolos membuat SATU rate.Limiter (golang.org/x/time/rate) dengan rate r dan
// burst, lalu mengirim satu request di setiap waktu pada times (berurutan) dengan
// AllowN(t, 1). Kembalikan jumlah request yang lolos.
func HitungLolos(r rate.Limit, burst int, times []time.Time) int {
	// TODO: implementasikan
	return 0
}

// TokenBucket adalah token bucket buatan sendiri.
//
//   - Bucket mulai PENUH (burst token) pada waktu now yang diberikan ke NewTokenBucket.
//   - Token bertambah ratePerSec per detik secara kontinu (boleh pecahan), maksimal burst.
//   - Allow mengambil 1 token jika ada (>= 1), dan mengembalikan true.
//   - Jika now mundur (lebih awal dari waktu terakhir), jangan menambah atau mengurangi token.
//   - Aman dipakai dari banyak goroutine.
type TokenBucket struct {
	// TODO: tambahkan field yang kamu butuhkan
}

// NewTokenBucket membuat bucket penuh pada waktu now.
func NewTokenBucket(ratePerSec float64, burst int, now time.Time) *TokenBucket {
	// TODO: implementasikan
	return nil
}

// Allow mengambil satu token pada waktu now jika tersedia.
func (b *TokenBucket) Allow(now time.Time) bool {
	// TODO: implementasikan
	return false
}

// SlidingLog adalah sliding window log: simpan timestamp setiap request yang LOLOS,
// dan izinkan request baru jika jumlah timestamp dalam jendela (now-window, now]
// masih kurang dari limit. Timestamp yang sudah keluar jendela harus dibuang
// (memori maksimal sebanding dengan limit). Request yang ditolak tidak dicatat.
type SlidingLog struct {
	// TODO: tambahkan field yang kamu butuhkan
}

// NewSlidingLog membuat SlidingLog kosong.
func NewSlidingLog(limit int, window time.Duration) *SlidingLog {
	// TODO: implementasikan
	return nil
}

// Allow melaporkan apakah request pada waktu now boleh lewat.
func (s *SlidingLog) Allow(now time.Time) bool {
	// TODO: implementasikan
	return false
}

// Len mengembalikan jumlah timestamp yang sedang disimpan.
func (s *SlidingLog) Len() int {
	// TODO: implementasikan
	return 0
}

// SlidingCounter adalah sliding window counter (aproksimasi ala Cloudflare).
//
// Jendela disejajarkan dengan now.Truncate(window). Simpan hanya dua angka:
// jumlah request lolos di jendela sebelumnya (prev) dan jendela sekarang (curr).
// Perkiraan jumlah request dalam satu jendela terakhir:
//
//	estimasi = prev * (1 - elapsed/window) + curr
//
// dengan elapsed = now - awal jendela sekarang. Request diizinkan jika
// estimasi + 1 <= limit (request ini sendiri ikut dihitung), lalu curr++.
// Jika jendela sebelumnya tidak bersebelahan (ada jendela kosong di antaranya), prev = 0.
type SlidingCounter struct {
	// TODO: tambahkan field yang kamu butuhkan
}

// NewSlidingCounter membuat SlidingCounter kosong.
func NewSlidingCounter(limit int, window time.Duration) *SlidingCounter {
	// TODO: implementasikan
	return nil
}

// Allow melaporkan apakah request pada waktu now boleh lewat.
func (s *SlidingCounter) Allow(now time.Time) bool {
	// TODO: implementasikan
	return false
}

// Decision adalah hasil pemeriksaan rate limit untuk satu request.
type Decision struct {
	Allowed    bool
	Remaining  int           // token utuh yang tersisa SETELAH request ini (minimal 0)
	RetryAfter time.Duration // jika ditolak: berapa lama sampai 1 token tersedia; 0 jika lolos
}

// KeyedLimiter memberi setiap key (mis. IP atau API key) rate.Limiter sendiri.
//
//   - Limiter dibuat saat key pertama kali terlihat: rate.NewLimiter(r, burst).
//   - Catat kapan key terakhir dipakai, supaya Cleanup bisa membuang key yang
//     menganggur lebih lama dari idleTTL (mencegah map tumbuh tanpa batas).
//   - Aman dipakai dari banyak goroutine.
type KeyedLimiter struct {
	// TODO: tambahkan field yang kamu butuhkan
}

// NewKeyedLimiter membuat KeyedLimiter kosong.
func NewKeyedLimiter(r rate.Limit, burst int, idleTTL time.Duration) *KeyedLimiter {
	// TODO: implementasikan
	return nil
}

// Allow memeriksa satu request untuk key pada waktu now.
func (k *KeyedLimiter) Allow(key string, now time.Time) Decision {
	// TODO: implementasikan
	return Decision{}
}

// Cleanup menghapus key yang terakhir dipakai LEBIH dari idleTTL sebelum now
// (now - lastSeen > idleTTL), dan mengembalikan jumlah key yang dihapus.
func (k *KeyedLimiter) Cleanup(now time.Time) int {
	// TODO: implementasikan
	return 0
}

// Len mengembalikan jumlah key yang sedang dilacak.
func (k *KeyedLimiter) Len() int {
	// TODO: implementasikan
	return 0
}

// Burst mengembalikan burst yang dipakai setiap limiter.
func (k *KeyedLimiter) Burst() int {
	// TODO: implementasikan
	return 0
}

// Middleware membatasi request per client memakai kl dan clock now.
//
//   - Key: header X-API-Key jika ada, selain itu host dari r.RemoteAddr
//     (pakai net.SplitHostPort; jika gagal, pakai RemoteAddr apa adanya).
//   - SETIAP response (lolos maupun ditolak) diberi header
//     RateLimit-Limit: <burst> dan RateLimit-Remaining: <Decision.Remaining>.
//   - Jika ditolak: status 429, header Retry-After berisi detik dibulatkan KE ATAS
//     (minimal 1), dan next TIDAK dipanggil.
func Middleware(kl *KeyedLimiter, now func() time.Time, next http.Handler) http.Handler {
	// TODO: implementasikan
	return next
}

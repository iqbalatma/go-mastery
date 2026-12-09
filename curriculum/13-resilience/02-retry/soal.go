// Package retrylab berisi latihan untuk topik "Retry, Backoff & Jitter".
//
// Semua fungsi yang perlu "tidur" menerima fungsi Sleep yang bisa disuntikkan,
// dan semua keacakan memakai *rand.Rand dari parameter. Dengan begitu test bisa
// berjalan deterministik tanpa benar-benar menunggu.
package retrylab

import (
	"context"
	"math/rand/v2"
	"net/http"
	"time"
)

// IsRetryableStatus melaporkan apakah status HTTP layak di-retry karena
// kemungkinan besar bersifat sementara (transient):
// 408, 429, 500, 502, 503, 504 → true. Selain itu (termasuk 2xx, 4xx lain, 501) → false.
func IsRetryableStatus(code int) bool {
	// TODO: implementasikan
	return false
}

// Backoff mengembalikan jeda exponential: base * 2^attempt, dibatasi max.
// attempt 0 → base, 1 → 2*base, 2 → 4*base, ...
//
//   - Tidak boleh overflow untuk attempt besar (mis. 100): hasilnya tetap max.
//   - attempt < 0 diperlakukan seperti 0. base <= 0 → 0.
func Backoff(base, max time.Duration, attempt int) time.Duration {
	// TODO: implementasikan
	return 0
}

// FullJitter mengembalikan durasi acak dalam rentang [0, d].
// d <= 0 → 0.
func FullJitter(d time.Duration, r *rand.Rand) time.Duration {
	// TODO: implementasikan
	return 0
}

// EqualJitter mengembalikan d/2 + acak dalam [0, d/2], jadi hasilnya dalam [d/2, d].
// d <= 0 → 0.
func EqualJitter(d time.Duration, r *rand.Rand) time.Duration {
	// TODO: implementasikan
	return 0
}

// DecorrelatedJitter (resep AWS): jeda berikutnya acak dalam [base, prev*3],
// lalu dibatasi max. Jika prev < base, anggap prev = base.
// Hasil selalu dalam [base, max] (dengan asumsi base <= max).
func DecorrelatedJitter(base, max, prev time.Duration, r *rand.Rand) time.Duration {
	// TODO: implementasikan
	return 0
}

// ParseRetryAfter mem-parse nilai header Retry-After, yang bisa berupa:
//
//   - jumlah detik (bilangan bulat >= 0), mis. "120" → 2 menit;
//   - HTTP-date, mis. "Wed, 01 Jan 2025 10:00:30 GMT" → selisihnya dengan now
//     (jika tanggalnya sudah lewat, kembalikan 0, true).
//
// Nilai kosong, negatif, atau tidak valid → 0, false.
func ParseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	// TODO: implementasikan
	return 0, false
}

// Policy mengatur perilaku Retry.
type Policy struct {
	// MaxAttempts adalah jumlah TOTAL percobaan, termasuk yang pertama. <= 0 berarti 1.
	MaxAttempts int
	// Base dan Max dipakai untuk Backoff(Base, Max, n) dengan n = 0 setelah kegagalan pertama.
	Base, Max time.Duration
	// Jitter (opsional) mengubah jeda hasil Backoff. nil = tanpa jitter.
	Jitter func(time.Duration) time.Duration
	// Sleep (opsional) dipakai untuk menunggu. nil = tunggu sungguhan yang
	// langsung berhenti saat ctx selesai (kembalikan ctx.Err()).
	Sleep func(ctx context.Context, d time.Duration) error
}

// Permanent membungkus err sebagai kegagalan permanen: Retry tidak akan mencoba lagi.
// Permanent(nil) mengembalikan nil.
func Permanent(err error) error {
	// TODO: implementasikan
	return err
}

// RetryAfterError adalah error yang membawa saran jeda dari server
// (mis. dari header Retry-After). Tipe pendukung ini sudah lengkap.
type RetryAfterError struct {
	Err   error
	After time.Duration
}

func (e *RetryAfterError) Error() string { return e.Err.Error() }
func (e *RetryAfterError) Unwrap() error { return e.Err }

// Retry menjalankan op sampai berhasil, sesuai Policy.
//
//   - Sebelum SETIAP percobaan, cek ctx. Jika sudah selesai, berhenti.
//   - op sukses → kembalikan hasilnya.
//   - Error permanen (dibungkus Permanent) → berhenti segera dan kembalikan
//     error ASLI-nya (tanpa pembungkus Permanent), sehingga errors.Is bekerja.
//   - Jika masih ada sisa percobaan, tunggu dulu. Jeda: jika error (lewat errors.As)
//     adalah *RetryAfterError dengan After > 0, pakai After apa adanya. Selain itu
//     Backoff(Base, Max, n) lalu Jitter (jika ada), dengan n = 0, 1, 2, ...
//   - Percobaan habis → kembalikan error yang membungkus error terakhir (%w).
//   - ctx selesai (sebelum percobaan atau saat Sleep) → kembalikan error yang
//     membungkus ctx.Err() DAN error terakhir (jika ada), sehingga
//     errors.Is(err, context.DeadlineExceeded) dan errors.Is(err, errTerakhir) sama-sama true.
//
// Pada kegagalan, nilai T yang dikembalikan adalah zero value.
func Retry[T any](ctx context.Context, p Policy, op func(ctx context.Context) (T, error)) (T, error) {
	// TODO: implementasikan
	var zero T
	return zero, nil
}

// RetryBudget membatasi retry secara global (pola "retry throttling" gRPC).
//
//   - Token mulai dari maxTokens.
//   - OnFailure: token -= 1 (minimal 0).
//   - OnSuccess: token += ratio (maksimal maxTokens).
//   - CanRetry: true jika token > maxTokens/2.
//
// Aman dipakai dari banyak goroutine.
type RetryBudget struct {
	// TODO: tambahkan field yang kamu butuhkan
}

// NewRetryBudget membuat budget penuh.
func NewRetryBudget(maxTokens, ratio float64) *RetryBudget {
	// TODO: implementasikan
	return nil
}

// OnSuccess dicatat setiap kali request berhasil.
func (b *RetryBudget) OnSuccess() {
	// TODO: implementasikan
}

// OnFailure dicatat setiap kali request gagal.
func (b *RetryBudget) OnFailure() {
	// TODO: implementasikan
}

// CanRetry melaporkan apakah retry masih diizinkan.
func (b *RetryBudget) CanRetry() bool {
	// TODO: implementasikan
	return false
}

// RetryTransport adalah http.RoundTripper yang me-retry request secara aman.
type RetryTransport struct {
	// Base dipakai untuk mengirim request. nil = http.DefaultTransport.
	Base http.RoundTripper
	// MaxAttempts adalah jumlah TOTAL percobaan. <= 0 berarti 1.
	MaxAttempts int
	// Backoff mengembalikan jeda sebelum retry ke-n (n = 0, 1, ...). nil = tanpa jeda.
	Backoff func(n int) time.Duration
	// Sleep seperti di Policy. nil = tunggu sungguhan yang menghormati ctx request.
	Sleep func(ctx context.Context, d time.Duration) error
}

// RoundTrip mengirim req dan me-retry bila aman dan perlu.
//
//   - Hanya retry jika method idempotent (GET, HEAD, OPTIONS, PUT, DELETE)
//     ATAU request punya header Idempotency-Key.
//   - Request dengan body hanya bisa di-retry jika req.GetBody != nil; jika nil, kirim sekali saja.
//     Setiap percobaan ulang memakai salinan request (req.Clone) dengan body baru dari GetBody.
//     Jangan mengubah req asli.
//   - Retry jika Base mengembalikan error, atau status IsRetryableStatus.
//   - Sebelum retry, body response yang dibuang WAJIB dibaca habis dan ditutup.
//   - Jeda: jika response punya header Retry-After yang valid (ParseRetryAfter dengan
//     time.Now()), pakai itu; selain itu Backoff(n).
//   - Percobaan habis → kembalikan response/error terakhir apa adanya (body belum ditutup).
//   - ctx request selesai saat menunggu → kembalikan (nil, error yang membungkus ctx.Err()).
func (t *RetryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// TODO: implementasikan
	return nil, nil
}

// Package clientlab berisi latihan untuk topik "http.Client: Transport, Connection Pool & Timeout".
//
// Semua test memakai server lokal dari httptest (127.0.0.1, port acak), tanpa jaringan luar.
// Beberapa test menghitung berapa koneksi TCP baru yang dibuka server, jadi solusi yang
// "jalan tapi boros koneksi" akan gagal. Itu disengaja.
package clientlab

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

// NewClient mengembalikan *http.Client BARU (bukan http.DefaultClient) dengan
// Timeout = timeout. Client ini dimaksudkan untuk dibuat sekali lalu dipakai ulang.
func NewClient(timeout time.Duration) *http.Client {
	// TODO: implementasikan
	return nil
}

// GetBody melakukan GET ke url dengan context ctx memakai client c, lalu
// mengembalikan isi body sebagai string.
//
//   - Request wajib membawa ctx (pakai http.NewRequestWithContext).
//   - Body SELALU ditutup, apa pun hasilnya.
//   - Status di luar 2xx → kembalikan error yang pesannya memuat kode status
//     (misalnya "status 404"), body tetap dibaca habis lalu ditutup.
//   - Baca body maksimal 1 MiB (1<<20 byte); sisanya diabaikan.
func GetBody(ctx context.Context, c *http.Client, url string) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// NewTransport mengembalikan *http.Transport untuk client yang memanggil
// SATU atau sedikit host dengan trafik tinggi (misalnya service internal).
//
// Mulai dari salinan http.DefaultTransport (supaya Proxy, DialContext, HTTP/2, dll.
// tetap terisi), lalu set:
//
//	MaxIdleConns          = 200
//	MaxIdleConnsPerHost   = 50
//	IdleConnTimeout       = 90 * time.Second
//	TLSHandshakeTimeout   = 5 * time.Second
//	ResponseHeaderTimeout = 10 * time.Second
//
// JANGAN mengubah http.DefaultTransport itu sendiri.
func NewTransport() *http.Transport {
	// TODO: implementasikan
	return nil
}

// MaxDrain adalah batas byte yang dibuang DrainAndClose sebelum menyerah.
const MaxDrain = 256 << 10 // 256 KiB

// DrainAndClose membuang sisa body (maksimal MaxDrain byte) lalu menutupnya,
// supaya koneksi bisa dikembalikan ke pool dan dipakai ulang.
//
// Jika sisa body lebih besar dari MaxDrain, berhenti membaca dan tutup saja
// (lebih murah membuka koneksi baru daripada membaca body raksasa).
// Kembalikan error dari Close (error dari proses membuang boleh diabaikan).
func DrainAndClose(body io.ReadCloser) error {
	// TODO: implementasikan
	return nil
}

// AuthTransport adalah http.RoundTripper yang menambahkan header
// "Authorization: Bearer <Token>" ke setiap request.
//
//   - Base nil → pakai http.DefaultTransport.
//   - JANGAN mengubah *http.Request milik pemanggil (kontrak RoundTripper):
//     clone dulu, baru set header di clone.
type AuthTransport struct {
	Base  http.RoundTripper
	Token string
}

// RoundTrip mengimplementasikan http.RoundTripper.
func (t *AuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// TODO: implementasikan
	return nil, nil
}

// RetryTransport adalah http.RoundTripper yang mengulang request yang AMAN diulang.
//
// Aturan:
//   - Jumlah percobaan total = MaxAttempts (nilai < 1 dianggap 1). Base nil → http.DefaultTransport.
//   - Request boleh diulang hanya jika method-nya idempotent (GET, HEAD, OPTIONS,
//     TRACE, PUT, DELETE) ATAU header "Idempotency-Key" tidak kosong.
//   - Jika request punya Body, ia hanya boleh diulang bila req.GetBody != nil;
//     setiap percobaan ulang memakai body baru dari GetBody.
//   - Ulangi jika Base mengembalikan error, atau status 5xx (500–599).
//     Status lain (2xx, 3xx, 4xx) langsung dikembalikan.
//   - Sebelum mengulang: buang & tutup body response yang gagal, lalu tunggu
//     Backoff * 2^(n-1) (n = nomor percobaan yang barusan gagal: Backoff, 2*Backoff, 4*Backoff, ...).
//     Jika context request selesai saat menunggu, kembalikan (nil, ctx.Err()).
//   - Percobaan terakhir dikembalikan apa adanya (response 5xx-nya atau error-nya).
//   - Request milik pemanggil tidak boleh diubah.
type RetryTransport struct {
	Base        http.RoundTripper
	MaxAttempts int
	Backoff     time.Duration
}

// RoundTrip mengimplementasikan http.RoundTripper.
func (t *RetryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// TODO: implementasikan
	return nil, nil
}

// ErrTooManyRedirects dikembalikan oleh kebijakan redirect saat batas terlampaui.
var ErrTooManyRedirects = errors.New("clientlab: terlalu banyak redirect")

// SameHostRedirect mengembalikan fungsi untuk http.Client.CheckRedirect yang:
//
//   - Mengizinkan redirect ke host yang SAMA dengan request pertama (via[0].URL.Host,
//     termasuk port), maksimal max kali. Redirect ke-(max+1) → kembalikan ErrTooManyRedirects.
//   - Redirect ke host LAIN → jangan diikuti: kembalikan http.ErrUseLastResponse
//     supaya pemanggil menerima response 3xx-nya.
func SameHostRedirect(max int) func(req *http.Request, via []*http.Request) error {
	// TODO: implementasikan
	return nil
}

// ErrKind adalah kategori error dari http.Client.
type ErrKind int

const (
	KindNone     ErrKind = iota // err == nil
	KindTimeout                 // Client.Timeout, deadline context, atau net.Error dengan Timeout() == true
	KindCanceled                // context dibatalkan (context.Canceled)
	KindOther                   // selain itu (koneksi ditolak, URL salah, ...)
)

// Classify mengelompokkan error dari client.Do/Get ke salah satu ErrKind.
// Error biasanya terbungkus *url.Error, jadi pakai errors.Is / errors.As.
func Classify(err error) ErrKind {
	// TODO: implementasikan
	return KindNone
}

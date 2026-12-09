// Package serverlab berisi latihan untuk topik "http.Server: Timeout, Graceful Shutdown & Limit".
//
// Semua test menjalankan server di 127.0.0.1 dengan port acak (atau httptest), tanpa jaringan luar.
package serverlab

import (
	"context"
	"net"
	"net/http"
	"time"
)

// NewServer membuat *http.Server yang aman untuk production:
//
//	Addr: addr, Handler: h,
//	ReadHeaderTimeout 5s, ReadTimeout 10s, WriteTimeout 30s, IdleTimeout 120s,
//	MaxHeaderBytes 1 MiB (1 << 20).
func NewServer(addr string, h http.Handler) *http.Server {
	// TODO: implementasikan
	return nil
}

// Serve menjalankan srv.Serve(ln) sampai server berhenti.
// http.ErrServerClosed (hasil normal dari Shutdown/Close) dikembalikan sebagai nil;
// error lain diteruskan apa adanya.
func Serve(srv *http.Server, ln net.Listener) error {
	// TODO: implementasikan
	return nil
}

// EchoLimited mengembalikan handler yang membalas body request apa adanya (status 200),
// dengan batas max byte:
//
//   - body > max → 413 dengan http.Error(w, "request body too large", 413)
//   - error baca lain → 400
//
// Gunakan http.MaxBytesReader, bukan io.LimitReader (kenapa? lihat materi).
func EchoLimited(max int64) http.Handler {
	// TODO: implementasikan
	return nil
}

// WithTimeout membatasi waktu pemrosesan h menjadi d. Jika lewat, klien menerima
// 503 dengan body persis {"error":"timeout"} dan context request h dibatalkan.
// Response dari handler yang cepat (status, header, body) harus diteruskan utuh.
func WithTimeout(h http.Handler, d time.Duration) http.Handler {
	// TODO: implementasikan
	return h
}

// Run melayani srv di ln sampai ctx dibatalkan, lalu melakukan graceful shutdown:
//
//   - Jika srv.Serve gagal lebih dulu (bukan ErrServerClosed), kembalikan error itu segera.
//   - Saat ctx selesai: srv.Shutdown dengan batas waktu grace.
//   - Shutdown selesai tepat waktu → tunggu Serve kembali, return nil.
//   - Shutdown melewati grace → srv.Close() (putus paksa) lalu kembalikan error yang
//     membungkus error Shutdown (errors.Is(err, context.DeadlineExceeded) == true).
func Run(ctx context.Context, srv *http.Server, ln net.Listener, grace time.Duration) error {
	// TODO: implementasikan
	return nil
}

// ConnTracker memberi ID unik (mulai dari 1) untuk setiap koneksi TCP dan menghitung
// koneksi yang masih terbuka. Zero value siap pakai.
type ConnTracker struct {
	// TODO: tambahkan field yang kamu perlukan
}

// Install memasang tracker ke srv lewat srv.ConnContext dan srv.ConnState.
// Jika srv sudah punya ConnContext/ConnState, keduanya tetap harus dipanggil.
func (t *ConnTracker) Install(srv *http.Server) {
	// TODO: implementasikan
}

// Active mengembalikan jumlah koneksi yang belum ditutup (new, active, atau idle).
func (t *ConnTracker) Active() int {
	// TODO: implementasikan
	return 0
}

// ConnID mengembalikan ID koneksi yang disimpan ConnContext, atau 0 jika tidak ada.
func ConnID(ctx context.Context) uint64 {
	// TODO: implementasikan
	return 0
}

// NewGracefulServer membuat server dengan handler h yang context request-nya
// DIBATALKAN begitu Shutdown dimulai, sehingga handler yang menunggu lama (long-poll,
// streaming) bisa berhenti dan Shutdown tidak tertahan. Isi juga ReadHeaderTimeout.
func NewGracefulServer(h http.Handler) *http.Server {
	// TODO: implementasikan
	return &http.Server{Handler: h}
}

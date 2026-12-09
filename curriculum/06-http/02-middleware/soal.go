// Package middlewarelab berisi latihan untuk topik "Middleware Chain & ResponseWriter Wrapping".
//
// Semua middleware di sini memakai bentuk standar func(http.Handler) http.Handler,
// sehingga bisa dipasang di http.ServeMux maupun router lain yang kompatibel net/http.
package middlewarelab

import (
	"context"
	"net/http"
	"time"
)

// Middleware adalah fungsi yang membungkus sebuah handler dan mengembalikan handler baru.
type Middleware func(http.Handler) http.Handler

// AddHeader mengembalikan middleware yang MENAMBAHKAN (Header().Add) header key: value
// ke response, lalu memanggil handler berikutnya.
func AddHeader(key, value string) Middleware {
	// TODO: implementasikan
	return nil
}

// Chain membungkus h dengan mws. Middleware PERTAMA adalah lapisan TERLUAR:
//
//	Chain(h, A, B, C) == A(B(C(h)))
//
// Tanpa middleware, kembalikan h apa adanya.
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	// TODO: implementasikan
	return h
}

// Recover menangkap panic dari handler berikutnya:
//
//   - panic biasa: panggil logf sekali (pesannya harus memuat nilai panic, mis. "panic: %v"),
//     lalu balas 500 dengan http.Error(w, "internal server error", 500).
//   - panic(http.ErrAbortHandler): jangan ditelan, panic-kan ulang.
//   - tanpa panic: tidak melakukan apa-apa.
func Recover(logf func(format string, args ...any)) Middleware {
	// TODO: implementasikan
	return nil
}

// RequestID adalah middleware yang memastikan setiap request punya ID:
//
//   - Jika header request X-Request-ID valid (1–64 karakter, hanya huruf, angka, '-'), pakai itu.
//   - Jika tidak, buat ID baru: 8 byte acak dari crypto/rand, di-encode menjadi 16 karakter hex kecil.
//   - Set header response X-Request-ID SEBELUM memanggil handler berikutnya.
//   - Simpan ID ke context request, sehingga RequestIDFrom(r.Context()) mengembalikannya.
//     Gunakan tipe key privat (bukan string).
func RequestID(next http.Handler) http.Handler {
	// TODO: implementasikan
	return next
}

// RequestIDFrom mengembalikan request ID dari context, atau "" jika tidak ada.
func RequestIDFrom(ctx context.Context) string {
	// TODO: implementasikan
	return ""
}

// StatusRecorder membungkus http.ResponseWriter untuk mencatat status code dan jumlah
// byte body yang ditulis.
//
//   - Status(): status PERTAMA yang ditulis. Write tanpa WriteHeader berarti 200.
//     Jika belum ada yang ditulis sama sekali, kembalikan 200 (itu yang akan diterima klien).
//   - Bytes(): total byte yang berhasil ditulis lewat Write.
//   - Unwrap() mengembalikan ResponseWriter asli, supaya http.ResponseController bisa
//     menemukan Flusher/Hijacker/deadline milik writer asli.
type StatusRecorder struct {
	http.ResponseWriter
	// TODO: tambahkan field yang kamu perlukan
}

// NewStatusRecorder membungkus w.
func NewStatusRecorder(w http.ResponseWriter) *StatusRecorder {
	// TODO: implementasikan
	return nil
}

// Status mengembalikan status code yang tercatat.
func (s *StatusRecorder) Status() int {
	// TODO: implementasikan
	return 0
}

// Bytes mengembalikan jumlah byte body yang ditulis.
func (s *StatusRecorder) Bytes() int {
	// TODO: implementasikan
	return 0
}

// LogEntry adalah satu baris access log.
type LogEntry struct {
	Method   string
	Path     string        // r.URL.Path
	Pattern  string        // r.Pattern, dibaca SETELAH handler berikutnya selesai
	Status   int           // dari StatusRecorder
	Bytes    int           // dari StatusRecorder
	Duration time.Duration // lama pemrosesan
}

// Logging membungkus ResponseWriter dengan StatusRecorder, memanggil handler berikutnya,
// lalu memanggil logf tepat sekali per request dengan LogEntry yang terisi.
func Logging(logf func(LogEntry)) Middleware {
	// TODO: implementasikan
	return nil
}

// Auth memeriksa header "Authorization: Bearer <token>" (skema "Bearer" case-insensitive).
//
//   - Token ada di map tokens → simpan nama user (value map) ke context, panggil handler berikutnya.
//   - Header tidak ada, skema bukan Bearer, token kosong, atau token tidak dikenal → 401 dengan
//     header WWW-Authenticate: Bearer, Content-Type: application/json, body {"error":"unauthorized"},
//     dan handler berikutnya TIDAK dipanggil.
func Auth(tokens map[string]string) Middleware {
	// TODO: implementasikan
	return nil
}

// UserFrom mengembalikan user yang disimpan Auth di context.
func UserFrom(ctx context.Context) (string, bool) {
	// TODO: implementasikan
	return "", false
}

// CORS mengizinkan origin yang ada di allowed (dicocokkan persis). Aturan lengkap ada di
// latihan.md (Soal 5): tanpa Origin → teruskan apa adanya; dengan Origin → tambah Vary: Origin;
// preflight (OPTIONS + Access-Control-Request-Method) dijawab 204 atau 403 tanpa memanggil
// handler berikutnya; request biasa dari origin yang diizinkan mendapat
// Access-Control-Allow-Origin.
func CORS(allowed []string) Middleware {
	// TODO: implementasikan
	return nil
}

// NewApp merakit aplikasi kecil dengan http.ServeMux:
//
//	GET /public       → "public"
//	GET /admin/stats  → "stats untuk <user>", HANYA route ini yang dilindungi Auth(tokens)
//	GET /panic        → panic (harus menjadi 500)
//
// RequestID dan Recover berlaku global (untuk semua request, termasuk 404).
func NewApp(tokens map[string]string) http.Handler {
	// TODO: implementasikan
	return nil
}

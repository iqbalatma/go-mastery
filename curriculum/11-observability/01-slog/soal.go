// Package sloglab berisi latihan untuk topik "log/slog: Structured Logging & Handler Kustom".
//
// Semua soal cukup memakai standard library (log/slog, context, net/http, ...).
package sloglab

import (
	"context"
	"io"
	"log/slog"
	"net/http"
)

// NewJSONLogger membuat *slog.Logger yang menulis JSON ke w.
// Log dengan level di bawah level tidak boleh ditulis.
func NewJSONLogger(w io.Writer, level slog.Level) *slog.Logger {
	// TODO: implementasikan
	return nil
}

// LogOrder menulis SATU log level INFO lewat l dengan pesan "order dibuat" dan atribut:
//
//	order_id (string), total (int),
//	grup "customer" berisi id (int) dan plan (string).
//
// Contoh output JSON (tanpa time):
//
//	{"level":"INFO","msg":"order dibuat","order_id":"A-1","total":150000,"customer":{"id":7,"plan":"pro"}}
func LogOrder(l *slog.Logger, orderID string, total int, customerID int, plan string) {
	// TODO: implementasikan
}

// RequestLogger mengembalikan logger turunan dari base yang SELALU membawa atribut
// request_id, method (r.Method), dan path (r.URL.Path). base tidak boleh berubah.
func RequestLogger(base *slog.Logger, r *http.Request, requestID string) *slog.Logger {
	// TODO: implementasikan
	return nil
}

// Secret adalah string rahasia (token, API key). Di log, nilainya harus selalu
// tampil sebagai "[REDACTED]".
type Secret string

// LogValue mengimplementasikan slog.LogValuer.
func (s Secret) LogValue() slog.Value {
	// TODO: implementasikan
	return slog.Value{}
}

// User adalah data user. Saat di-log, User harus tampil sebagai grup berisi
// HANYA "id" (int) dan "email" (string, sudah dimasking dengan MaskEmail).
// Password dan Token tidak boleh muncul sama sekali.
type User struct {
	ID       int
	Email    string
	Password string
	Token    Secret
}

// LogValue mengimplementasikan slog.LogValuer.
func (u User) LogValue() slog.Value {
	// TODO: implementasikan
	return slog.Value{}
}

// MaskEmail menyamarkan email: huruf pertama bagian lokal dipertahankan, sisanya
// diganti "***", domain dipertahankan.
//
//	"andi@example.com" → "a***@example.com"
//	"x@y.id"           → "x***@y.id"
//	"tanpa-at", "@x.com", "" → "***"
//
// Gunakan '@' TERAKHIR sebagai pemisah. Huruf pertama dihitung per rune (bukan byte).
func MaskEmail(email string) string {
	// TODO: implementasikan
	return ""
}

// NewSafeJSONHandler membuat JSONHandler (level minimum Info) yang menulis ke w dengan aturan:
//
//   - Atribut "time" di level teratas dibuang (output jadi deterministik).
//   - Atribut yang key-nya (tidak peka huruf besar/kecil) ada di sensitiveKeys,
//     di level mana pun (termasuk di dalam grup dan yang ditambah lewat With),
//     nilainya diganti string "[REDACTED]".
//
// Petunjuk: HandlerOptions.ReplaceAttr.
func NewSafeJSONHandler(w io.Writer, sensitiveKeys ...string) slog.Handler {
	// TODO: implementasikan
	return nil
}

// LevelEndpoint mengembalikan http.Handler untuk melihat & mengubah level log saat runtime.
//
//   - GET  → 200, body = lv.Level().String() (mis. "INFO").
//   - PUT  → body berisi nama level ("debug", "WARN", "INFO+2"; spasi/newline di ujung diabaikan).
//     Valid → level diubah, 200, body = level baru (mis. "DEBUG").
//     Tidak valid → 400, level TIDAK berubah.
//   - Method lain → 405 dengan header "Allow: GET, PUT".
func LevelEndpoint(lv *slog.LevelVar) http.Handler {
	// TODO: implementasikan
	return nil
}

// requestIDKey adalah tipe key context yang tidak bisa bentrok dengan paket lain.
type requestIDKey struct{}

// WithRequestID mengembalikan ctx turunan yang membawa request ID.
func WithRequestID(ctx context.Context, id string) context.Context {
	// TODO: implementasikan
	return ctx
}

// RequestIDFrom mengambil request ID dari ctx, atau "" bila tidak ada.
func RequestIDFrom(ctx context.Context) string {
	// TODO: implementasikan
	return ""
}

// ContextHandler membungkus Inner dan menambahkan atribut "request_id" ke setiap
// record bila ctx membawa request ID (lihat WithRequestID). Bila tidak ada,
// record diteruskan apa adanya.
//
// Syarat: Enabled mengikuti Inner, dan logger turunan (With / WithGroup) TETAP
// menambahkan request_id.
type ContextHandler struct {
	Inner slog.Handler
}

// Enabled mengimplementasikan slog.Handler.
func (h ContextHandler) Enabled(ctx context.Context, l slog.Level) bool {
	// TODO: implementasikan
	return false
}

// Handle mengimplementasikan slog.Handler.
func (h ContextHandler) Handle(ctx context.Context, r slog.Record) error {
	// TODO: implementasikan
	return nil
}

// WithAttrs mengimplementasikan slog.Handler.
func (h ContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	// TODO: implementasikan
	return h
}

// WithGroup mengimplementasikan slog.Handler.
func (h ContextHandler) WithGroup(name string) slog.Handler {
	// TODO: implementasikan
	return h
}

// LineHandler adalah handler buatan sendiri yang menulis SATU baris per record:
//
//	LEVEL pesan key=value key=value\n
//
// Aturan format:
//   - Tidak ada waktu. LEVEL = r.Level.String(). Pesan ditulis apa adanya.
//   - Setiap atribut ditulis " key=value" (diawali satu spasi), urutannya:
//     atribut dari WithAttrs (urutan pemanggilan), lalu atribut record.
//   - value = Value.String() setelah Resolve(). Jika hasilnya kosong atau mengandung
//     spasi, '"' atau '=', tulis dengan strconv.Quote.
//   - Grup: key anggota diberi prefix "grup." (bersarang: "a.b.key").
//     Grup dengan key kosong → anggotanya di-inline (tanpa prefix tambahan).
//     Grup tanpa anggota → tidak ditulis.
//   - WithGroup(name) memberi prefix "name." ke semua atribut SESUDAHNYA (With berikutnya
//     dan atribut record). WithGroup("") mengembalikan receiver.
//   - Attr kosong (a.Equal(slog.Attr{})) diabaikan.
//   - Enabled: level >= Level.Level() (Level nil → Info). Level dibaca SETIAP kali,
//     supaya *slog.LevelVar bisa diubah saat runtime.
//   - Aman dipakai banyak goroutine; semua handler turunan berbagi satu mutex dan
//     setiap record ditulis dengan SATU panggilan Write.
//   - WithAttrs/WithGroup tidak boleh mengubah handler asal.
type LineHandler struct {
	// TODO: tambahkan field yang kamu butuhkan, misalnya:
	//   mu *sync.Mutex (DIBAGI semua turunan), w io.Writer, level slog.Leveler,
	//   atribut dari WithAttrs yang sudah diformat, dan prefix grup yang terbuka.
}

// NewLineHandler membuat LineHandler yang menulis ke w.
func NewLineHandler(w io.Writer, level slog.Leveler) *LineHandler {
	// TODO: implementasikan
	return nil
}

// Enabled mengimplementasikan slog.Handler.
func (h *LineHandler) Enabled(_ context.Context, l slog.Level) bool {
	// TODO: implementasikan
	return false
}

// Handle mengimplementasikan slog.Handler.
func (h *LineHandler) Handle(_ context.Context, r slog.Record) error {
	// TODO: implementasikan
	return nil
}

// WithAttrs mengimplementasikan slog.Handler.
func (h *LineHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	// TODO: implementasikan
	return h
}

// WithGroup mengimplementasikan slog.Handler.
func (h *LineHandler) WithGroup(name string) slog.Handler {
	// TODO: implementasikan
	return h
}

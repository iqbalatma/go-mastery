// Package valuelab berisi latihan untuk topik "context.Value: Kapan Boleh, Kapan Dosa".
//
// Aturan main: semua key context di package ini harus bertipe unexported milik
// package ini sendiri. Jangan pernah memakai string atau tipe bawaan sebagai key.
package valuelab

import (
	"context"
	"log/slog"
	"net/http"
)

// ===== Pemanasan 1 =====

// DenganRequestID mengembalikan context turunan dari ctx yang membawa request ID.
func DenganRequestID(ctx context.Context, id string) context.Context {
	// TODO: implementasikan
	return nil
}

// RequestID mengambil request ID yang disimpan DenganRequestID.
// Jika tidak ada, kembalikan ("", false). Value yang disimpan package lain
// (misalnya dengan key string "request_id") TIDAK BOLEH terbaca.
func RequestID(ctx context.Context) (string, bool) {
	// TODO: implementasikan
	return "", false
}

// ===== Pemanasan 2 =====

// TambahLangkah mengembalikan context turunan yang daftar langkahnya adalah
// daftar langkah ctx ditambah langkah. Context lama (dan cabang lain dari
// context yang sama) tidak boleh ikut berubah.
func TambahLangkah(ctx context.Context, langkah string) context.Context {
	// TODO: implementasikan
	return nil
}

// Langkah mengembalikan SALINAN daftar langkah di ctx (nil jika belum ada).
// Mengubah slice hasil tidak boleh mengubah isi context.
func Langkah(ctx context.Context) []string {
	// TODO: implementasikan
	return nil
}

// ===== Soal 1 =====

// RequestIDMiddleware memastikan setiap request punya request ID.
//
//   - Jika header X-Request-ID ada dan valid, pakai nilainya. Valid berarti:
//     panjang 1 sampai 64 karakter, hanya huruf A-Z a-z, angka 0-9, '-' dan '_'.
//   - Jika tidak ada atau tidak valid, buat ID baru dengan buatID().
//   - Simpan ID di context (lewat DenganRequestID) sebelum memanggil next.
//   - Set header response X-Request-ID dengan ID yang sama, sebelum memanggil next.
func RequestIDMiddleware(buatID func() string, next http.Handler) http.Handler {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// User adalah user yang sudah terautentikasi.
type User struct {
	ID    int64
	Nama  string
	Admin bool
}

// AuthMiddleware memeriksa header "Authorization: Bearer <token>".
//
//   - Token ada di map tokens: simpan User-nya di context (lewat DenganUser),
//     lalu panggil next.
//   - Header tidak ada, formatnya salah, atau token tidak dikenal: balas 401
//     (http.Error dengan pesan "unauthorized") dan JANGAN panggil next.
func AuthMiddleware(tokens map[string]User, next http.Handler) http.Handler {
	// TODO: implementasikan
	return nil
}

// DenganUser mengembalikan context turunan yang membawa u.
// AuthMiddleware memakai fungsi ini untuk menyimpan user.
func DenganUser(ctx context.Context, u User) context.Context {
	// TODO: implementasikan
	return nil
}

// UserDari mengambil User yang disimpan DenganUser / AuthMiddleware.
func UserDari(ctx context.Context) (User, bool) {
	// TODO: implementasikan
	return User{}, false
}

// ===== Soal 3 =====

// Key adalah key context bertipe (type-safe) untuk value bertipe T.
// Dua Key yang dibuat dengan NewKey terpisah TIDAK BOLEH bertabrakan,
// walaupun nama dan T-nya sama.
type Key[T any] struct {
	nama string
}

// NewKey membuat Key baru. nama hanya untuk keperluan debugging.
func NewKey[T any](nama string) *Key[T] {
	// TODO: implementasikan
	return nil
}

// With mengembalikan context turunan yang membawa v di bawah key k.
func (k *Key[T]) With(ctx context.Context, v T) context.Context {
	// TODO: implementasikan
	return nil
}

// Get mengambil value di bawah key k. Jika tidak ada, kembalikan (zero, false).
func (k *Key[T]) Get(ctx context.Context) (T, bool) {
	// TODO: implementasikan
	var zero T
	return zero, false
}

// ===== Soal 4 =====

// ContextHandler adalah slog.Handler yang membungkus Inner dan menambahkan
// atribut dari context ke setiap log:
//
//   - "request_id" jika RequestID(ctx) ada,
//   - "user_id" (int64) jika UserDari(ctx) ada.
//
// Semua method lain diteruskan ke Inner. WithAttrs dan WithGroup harus
// mengembalikan ContextHandler yang membungkus hasil dari Inner, supaya
// logger.With(...) tetap menambahkan atribut context.
type ContextHandler struct {
	Inner slog.Handler
}

// Enabled meneruskan ke Inner.
func (h ContextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	// TODO: implementasikan
	return false
}

// Handle menambahkan atribut dari ctx lalu meneruskan record ke Inner.
func (h ContextHandler) Handle(ctx context.Context, r slog.Record) error {
	// TODO: implementasikan
	return nil
}

// WithAttrs membungkus Inner.WithAttrs.
func (h ContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	// TODO: implementasikan
	return nil
}

// WithGroup membungkus Inner.WithGroup.
func (h ContextHandler) WithGroup(name string) slog.Handler {
	// TODO: implementasikan
	return nil
}

// ===== Soal 5 =====

// GabungValue mengembalikan context yang:
//
//   - Deadline, Done, dan Err-nya berasal dari lifetime,
//   - Value-nya dicari di lifetime dulu; jika hasilnya nil, dicari di values.
//
// Contoh pemakaian: job background yang lifetime-nya milik worker pool, tapi
// tetap membawa request ID dan trace dari request asal.
//
// Turunan dari context hasil (misalnya WithCancel) harus ikut batal saat lifetime
// batal, TANPA membuat goroutine tambahan per turunan.
func GabungValue(lifetime, values context.Context) context.Context {
	// TODO: implementasikan
	return nil
}

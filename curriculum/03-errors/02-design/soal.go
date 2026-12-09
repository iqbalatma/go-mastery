// Package designlab berisi latihan untuk topik "Sentinel vs Custom Type vs Opaque Error".
//
// Error domain (ErrNotFound, ErrUnauthorized, ErrConflict), FieldViolation, User,
// UserStore, dan ErrorResponse ada di pendukung.go.
package designlab

import (
	"context"
	"io"
	"log/slog"
	"net/http"
)

// CariHarga mengembalikan harga produk sku dari katalog.
//
//   - Ada → (harga, nil).
//   - Tidak ada → (0, error) dengan pesan "produk <sku>: produk tidak ada" yang membungkus
//     ErrProdukTidakAda, sehingga errors.Is(err, ErrProdukTidakAda) bernilai true.
func CariHarga(katalog map[string]int, sku string) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// HitungByte membaca r sampai habis dan mengembalikan jumlah byte yang terbaca.
//
//   - Pakai r.Read dengan buffer sendiri (jangan io.ReadAll / io.Copy).
//   - io.EOF berarti selesai dengan sukses: kembalikan (total, nil).
//   - Error lain: kembalikan (total byte sejauh ini, err) apa adanya.
//   - Ingat kontrak io.Reader: Read boleh mengembalikan n > 0 BERSAMAAN dengan error
//     (termasuk io.EOF). Byte itu tetap harus dihitung.
func HitungByte(r io.Reader) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// ValidationError mengumpulkan pelanggaran validasi dari banyak field.
// Zero value-nya siap dipakai: var v ValidationError; v.Add(...).
type ValidationError struct {
	Fields []FieldViolation
}

// Add menambahkan satu pelanggaran (urutan penambahan dipertahankan).
func (e *ValidationError) Add(field, pesan string) {
	// TODO: implementasikan
}

// Error mengembalikan "validasi gagal: <field>: <pesan>; <field>: <pesan>"
// sesuai urutan penambahan, misalnya "validasi gagal: nama: wajib diisi; umur: minimal 17".
// Jika kosong, kembalikan "validasi gagal".
func (e *ValidationError) Error() string {
	// TODO: implementasikan
	return ""
}

// Err mengembalikan nil (nil LITERAL, bukan typed nil) jika tidak ada pelanggaran,
// dan e sendiri jika ada.
func (e *ValidationError) Err() error {
	// TODO: implementasikan
	return nil
}

// StatusHTTP menerjemahkan error menjadi status HTTP. Error bisa dibungkus berlapis.
//
//	nil                         → 200
//	*ValidationError            → 400
//	ErrUnauthorized             → 401
//	ErrNotFound                 → 404
//	ErrConflict                 → 409
//	context.Canceled            → 499
//	context.DeadlineExceeded    → 504
//	lainnya                     → 500
//
// Jika satu error cocok dengan beberapa aturan (misalnya hasil errors.Join), pakai
// aturan yang paling ATAS di tabel ini.
func StatusHTTP(err error) int {
	// TODO: implementasikan
	return 0
}

// BisaDiulang melaporkan apakah err layak di-retry: true jika ADA SATU SAJA simpul di
// pohon error (termasuk err sendiri, menelusuri Unwrap() error dan Unwrap() []error)
// yang punya method Timeout() bool yang mengembalikan true, ATAU method
// Temporary() bool yang mengembalikan true.
//
// Perhatikan: errors.As dengan target interface hanya memeriksa simpul PERTAMA yang
// tipenya cocok. Simpul pertama itu bisa saja mengembalikan false.
// err == nil → false.
func BisaDiulang(err error) bool {
	// TODO: implementasikan
	return false
}

// UserRepo adalah lapisan repository di atas UserStore.
type UserRepo struct {
	Store UserStore
}

// ByID mengambil user dan MENERJEMAHKAN error dari Store:
//
//   - Sukses → (user, nil).
//   - Store mengembalikan sql.ErrNoRows (mungkin dibungkus) → error dengan pesan
//     "user <id>: not found" yang membungkus ErrNotFound. errors.Is(err, sql.ErrNoRows)
//     HARUS false (jangan bocorkan database/sql ke atas).
//   - Error context (context.Canceled / context.DeadlineExceeded, mungkin dibungkus) →
//     pertahankan identitasnya: errors.Is(hasil, context.Canceled) dst. tetap true.
//     Pesan: "user repo by id <id>: <pesan asli>".
//   - Error lain → pesan "user repo by id <id>: <pesan asli>", tetapi OPAQUE:
//     errors.Unwrap(hasil) == nil dan tipe error driver tidak bisa diambil dengan errors.As.
func (r UserRepo) ByID(ctx context.Context, id int) (User, error) {
	// TODO: implementasikan
	return User{}, nil
}

// UserHandler membuat handler untuk GET /users?id=<id>.
//
//  1. Ambil query "id". Jika bukan bilangan bulat atau <= 0, respons error dengan
//     *ValidationError berisi satu pelanggaran {"id", "harus bilangan bulat positif"}.
//  2. Panggil find(r.Context(), id).
//  3. Sukses → status 200, header Content-Type "application/json", body JSON dari User.
//  4. Gagal → status = StatusHTTP(err), header Content-Type "application/json",
//     body JSON ErrorResponse dengan:
//     - Error  = http.StatusText(status) (untuk 499 boleh apa saja)
//     - Fields = pelanggaran dari *ValidationError jika ada (selain itu kosong)
//     Body TIDAK BOLEH memuat pesan error internal.
//  5. Log: panggil log.Error TEPAT SEKALI untuk status >= 500, dengan atribut "err"
//     berisi err.Error(). Untuk status < 500, jangan log apa pun di level Error.
func UserHandler(find func(ctx context.Context, id int) (User, error), log *slog.Logger) http.Handler {
	// TODO: implementasikan
	return http.NotFoundHandler()
}

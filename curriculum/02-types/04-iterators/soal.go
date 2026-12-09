// Package iterlab berisi latihan untuk topik
// "Iterator: range-over-func, iter.Seq & Pull".
//
// Aturan untuk SEMUA iterator di sini: setelah yield mengembalikan false,
// iterator harus segera berhenti dan tidak boleh memanggil yield lagi.
package iterlab

import (
	"cmp"
	"context"
	"database/sql"
	"iter"
)

// ===== Pemanasan 1 =====

// Range menghasilkan start, start+step, start+2*step, ... selama nilainya < end.
// Jika step <= 0, hasilnya kosong.
// Contoh: Range(0, 10, 3) → 0 3 6 9.
func Range(start, end, step int) iter.Seq[int] {
	// TODO: implementasikan
	return nil
}

// ===== Pemanasan 2 =====

// SortedPairs menghasilkan pasangan (key, value) dari m dengan key terurut menaik.
func SortedPairs(m map[string]int) iter.Seq2[string, int] {
	// TODO: implementasikan
	return nil
}

// ===== Soal 1 =====

// Filter menghasilkan elemen seq yang membuat keep bernilai true. Lazy.
func Filter[T any](seq iter.Seq[T], keep func(T) bool) iter.Seq[T] {
	// TODO: implementasikan
	return nil
}

// Map menghasilkan f(v) untuk setiap v di seq. Lazy.
func Map[T, U any](seq iter.Seq[T], f func(T) U) iter.Seq[U] {
	// TODO: implementasikan
	return nil
}

// Take menghasilkan paling banyak n elemen pertama seq. n <= 0 → kosong.
// Take TIDAK BOLEH meminta elemen ke-(n+1) dari seq.
func Take[T any](seq iter.Seq[T], n int) iter.Seq[T] {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// Batch mengelompokkan elemen seq menjadi slice berukuran size; batch terakhir
// boleh lebih pendek. size <= 0 → kosong. Setiap batch harus slice BARU
// (jangan memakai ulang buffer), karena pemakai boleh menyimpannya.
// Contoh: Batch(1..5, 2) → [1 2] [3 4] [5].
func Batch[T any](seq iter.Seq[T], size int) iter.Seq[[]T] {
	// TODO: implementasikan
	return nil
}

// ===== Soal 3 =====

// Page adalah satu halaman hasil API. Next == "" berarti halaman terakhir.
type Page[T any] struct {
	Items []T
	Next  string
}

// Paginate menghasilkan semua item dari semua halaman, mengambil halaman secara
// LAZY (halaman berikutnya hanya diambil jika pemakai masih meminta item).
//
//   - Panggilan fetch pertama memakai cursor "", berikutnya memakai Page.Next.
//   - Sebelum SETIAP fetch, cek ctx.Err(); jika tidak nil → yield(zero, ctx.Err()) lalu berhenti.
//   - Jika fetch error → yield(zero, err) lalu berhenti.
//   - Item normal dikirim sebagai yield(item, nil).
func Paginate[T any](ctx context.Context, fetch func(ctx context.Context, cursor string) (Page[T], error)) iter.Seq2[T, error] {
	// TODO: implementasikan
	return nil
}

// ===== Soal 4 =====

// User adalah baris tabel users(id INTEGER, name TEXT).
type User struct {
	ID   int64
	Name string
}

// QueryUsers menghasilkan user dengan id >= minID, terurut berdasarkan id, dari
// query "SELECT id, name FROM users WHERE id >= ? ORDER BY id".
//
//   - Query baru dijalankan saat iterator di-range (bukan saat QueryUsers dipanggil).
//   - rows HARUS ditutup, termasuk saat pemakai berhenti di tengah (break).
//   - Error (query, scan, rows.Err) → yield(User{}, err) sekali lalu berhenti.
func QueryUsers(ctx context.Context, db *sql.DB, minID int64) iter.Seq2[User, error] {
	// TODO: implementasikan
	return nil
}

// ===== Soal 5 =====

// Merge menggabungkan dua iterator yang masing-masing SUDAH TERURUT menaik
// menjadi satu iterator terurut menaik (duplikat dipertahankan). Kedua sumber
// harus dihentikan dengan benar (cleanup/defer mereka berjalan), termasuk saat
// pemakai berhenti di tengah.
func Merge[T cmp.Ordered](a, b iter.Seq[T]) iter.Seq[T] {
	// TODO: implementasikan
	return nil
}

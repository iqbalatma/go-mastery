// Package txlab berisi latihan untuk topik "Transaction Pattern & Isolation Level".
//
// Semua soal memakai SQLite (modernc.org/sqlite, driver "sqlite", placeholder ?).
// Skema yang dipakai test:
//
//	CREATE TABLE accounts(id INTEGER PRIMARY KEY, balance INTEGER NOT NULL, version INTEGER NOT NULL DEFAULT 1);
//	CREATE TABLE orders(id INTEGER PRIMARY KEY AUTOINCREMENT, customer TEXT NOT NULL);
//	CREATE TABLE order_items(order_id INTEGER NOT NULL, sku TEXT NOT NULL, qty INTEGER NOT NULL);
//	CREATE TABLE idempotency_keys(key TEXT PRIMARY KEY, account_id INTEGER NOT NULL, amount INTEGER NOT NULL);
package txlab

import (
	"context"
	"database/sql"
	"errors"

	_ "modernc.org/sqlite" // mendaftarkan driver "sqlite"
)

var (
	ErrInvalidItem         = errors.New("txlab: item tidak valid")
	ErrInvalidAmount       = errors.New("txlab: jumlah tidak valid")
	ErrNotFound            = errors.New("txlab: akun tidak ditemukan")
	ErrInsufficientFunds   = errors.New("txlab: saldo tidak cukup")
	ErrConflict            = errors.New("txlab: data sudah diubah pihak lain")
	ErrIdempotencyMismatch = errors.New("txlab: idempotency key dipakai ulang dengan data berbeda")
)

// Item adalah satu baris pesanan.
type Item struct {
	SKU string
	Qty int
}

// CreateOrder menyimpan satu order beserta semua item-nya dalam SATU transaksi.
//
//   - INSERT INTO orders(customer) lalu INSERT INTO order_items untuk setiap item,
//     dengan order_id = id order yang baru dibuat. Kembalikan id order tersebut.
//   - items kosong, atau ada item dengan Qty <= 0 → error yang membungkus
//     ErrInvalidItem, dan TIDAK ADA baris yang tersimpan (rollback).
func CreateOrder(ctx context.Context, db *sql.DB, customer string, items []Item) (int64, error) {
	// TODO: implementasikan
	return 0, nil
}

// WithTx menjalankan fn di dalam transaksi baru.
//
//   - fn mengembalikan nil → Commit, kembalikan error Commit (jika ada).
//   - fn mengembalikan error → Rollback, kembalikan error fn (errors.Is harus tetap bekerja).
//   - fn panic → Rollback, lalu panic lagi dengan nilai yang sama.
//
// Dalam semua kasus koneksi harus kembali ke pool.
func WithTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	// TODO: implementasikan
	return nil
}

// Transfer memindahkan amount dari akun from ke akun to secara atomik.
//
//   - amount <= 0 atau from == to → ErrInvalidAmount.
//   - Salah satu akun tidak ada → ErrNotFound.
//   - Saldo from kurang dari amount → ErrInsufficientFunds.
//   - Jika gagal, tidak boleh ada perubahan sama sekali.
//
// Test memakai pool dengan SATU koneksi: semua query harus lewat tx, bukan db.
func Transfer(ctx context.Context, db *sql.DB, from, to, amount int64) error {
	// TODO: implementasikan
	return nil
}

// UpdateBalanceIfVersion mengubah balance akun id menjadi newBalance dan menaikkan
// version sebesar 1, HANYA jika version saat ini sama dengan expectedVersion.
// Jika tidak ada baris yang berubah → ErrConflict.
func UpdateBalanceIfVersion(ctx context.Context, db *sql.DB, id, newBalance, expectedVersion int64) error {
	// TODO: implementasikan
	return nil
}

// MaxOptimisticAttempts adalah jumlah maksimum percobaan Withdraw.
const MaxOptimisticAttempts = 5

// Withdraw mengurangi saldo akun id sebesar amount dengan optimistic locking:
// baca (balance, version), periksa saldo, lalu UpdateBalanceIfVersion.
//
//   - amount <= 0 → ErrInvalidAmount. Akun tidak ada → ErrNotFound.
//   - Saldo kurang → ErrInsufficientFunds (tanpa retry).
//   - ErrConflict → ulangi dari membaca, maksimal MaxOptimisticAttempts kali total;
//     jika masih konflik, kembalikan error yang membungkus ErrConflict.
//
// Jangan memakai transaksi atau UPDATE balance = balance - ?: tujuan soal ini adalah
// mendeteksi konflik lewat kolom version.
func Withdraw(ctx context.Context, db *sql.DB, id, amount int64) error {
	// TODO: implementasikan
	return nil
}

// IsRetryable melaporkan apakah err (atau error yang dibungkusnya) adalah kegagalan
// transaksi yang aman diulang. Error dari driver Postgres (mis. *pgconn.PgError) punya
// method SQLState() string. Kode yang retryable:
//
//	40001 serialization_failure
//	40P01 deadlock_detected
//
// Selain itu (termasuk nil dan error context) → false.
func IsRetryable(err error) bool {
	// TODO: implementasikan
	return false
}

// RunTxWithRetry menjalankan fn di dalam transaksi (pakai WithTx), dan mengulanginya
// dengan transaksi BARU selama error-nya IsRetryable, maksimal maxAttempts kali total
// (maxAttempts < 1 dianggap 1).
//
//   - Error yang tidak retryable → langsung dikembalikan.
//   - Percobaan habis → kembalikan error terakhir.
//   - Sebelum mengulang, berhenti jika ctx sudah selesai (kembalikan ctx.Err()).
//     Boleh menunggu sebentar (backoff) di antara percobaan, tapi harus menghormati ctx.
func RunTxWithRetry(ctx context.Context, db *sql.DB, maxAttempts int, fn func(tx *sql.Tx) error) error {
	// TODO: implementasikan
	return nil
}

// ApplyPayment menambahkan amount ke saldo accountID SEKALI SAJA untuk setiap key,
// berapa kali pun dipanggil (termasuk bersamaan). Dalam satu transaksi:
//
//  1. Simpan (key, accountID, amount) ke idempotency_keys.
//  2. Jika key sudah ada:
//     - dengan accountID dan amount yang sama → (false, nil), tanpa efek apa pun;
//     - dengan data berbeda → (false, ErrIdempotencyMismatch).
//  3. Jika key baru → tambahkan saldo dan kembalikan (true, nil).
//     Akun tidak ada → ErrNotFound, dan key TIDAK boleh tersimpan.
func ApplyPayment(ctx context.Context, db *sql.DB, key string, accountID, amount int64) (applied bool, err error) {
	// TODO: implementasikan
	return false, nil
}

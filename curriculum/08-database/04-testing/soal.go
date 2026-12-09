// Package dbtestlab berisi latihan untuk topik "Testing dengan Database Asli".
//
// Semua soal memakai SQLite (modernc.org/sqlite, driver "sqlite", placeholder ?).
// Berbeda dari topik lain, sebagian fungsi di sini adalah HELPER TEST (menerima
// testing.TB) yang biasanya kamu taruh di package internal/testutil di proyek nyata.
package dbtestlab

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	_ "modernc.org/sqlite" // mendaftarkan driver "sqlite"
)

// Migrations adalah daftar migrasi skema, berurutan. Versi migrasi = index + 1.
var Migrations = []string{
	`CREATE TABLE users(
		id    INTEGER PRIMARY KEY,
		email TEXT NOT NULL UNIQUE,
		name  TEXT NOT NULL
	)`,
	`CREATE TABLE posts(
		id      INTEGER PRIMARY KEY,
		user_id INTEGER NOT NULL REFERENCES users(id),
		title   TEXT NOT NULL
	)`,
	`CREATE INDEX posts_user_id ON posts(user_id)`,
}

// DBTX dipenuhi oleh *sql.DB, *sql.Tx, dan *sql.Conn, sehingga repository bisa
// dipakai di dalam maupun di luar transaksi.
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// User adalah satu baris tabel users.
type User struct {
	ID    int64
	Email string
	Name  string
}

// OpenTestDB membuat database SQLite BARU untuk satu test:
//
//   - file di t.TempDir() (otomatis dihapus setelah test),
//   - semua Migrations dijalankan berurutan,
//   - db.Close didaftarkan lewat t.Cleanup,
//   - error apa pun → t.Fatal.
//
// Setiap panggilan menghasilkan database terpisah, sehingga aman untuk t.Parallel().
func OpenTestDB(t testing.TB) *sql.DB {
	t.Helper()
	// TODO: implementasikan
	return nil
}

// MakeUser adalah factory fixture: menyimpan user dengan nilai default yang valid
// dan UNIK, lalu menerapkan opts untuk menimpa field tertentu sebelum disimpan.
//
//   - Default: Name "User <n>", Email "user<n>@example.test", dengan n yang berbeda
//     di setiap panggilan (aman dipanggil dari test paralel).
//   - Kembalikan User yang tersimpan, dengan ID terisi.
//   - Error → t.Fatal.
func MakeUser(t testing.TB, q DBTX, opts ...func(*User)) User {
	t.Helper()
	// TODO: implementasikan
	return User{}
}

// Migrate menjalankan migrasi yang BELUM pernah dijalankan dan mengembalikan jumlah
// migrasi yang baru diterapkan.
//
//   - Catat versi yang sudah diterapkan di tabel schema_migrations(version INTEGER PRIMARY KEY);
//     buat tabelnya jika belum ada. Versi migrasi ke-i (mulai 0) adalah i+1.
//   - Setiap migrasi berjalan di transaksinya sendiri BERSAMA pencatatan versinya.
//   - Migrasi gagal → berhenti, kembalikan (jumlah yang sudah berhasil, error).
//     Migrasi yang gagal tidak boleh tercatat, dan migrasi sebelumnya tetap tercatat.
func Migrate(ctx context.Context, db *sql.DB, migrations []string) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

var (
	ErrNotFound       = errors.New("dbtestlab: tidak ditemukan")
	ErrDuplicateEmail = errors.New("dbtestlab: email sudah terdaftar")
)

// sqliteConstraintUnique adalah extended result code SQLite untuk pelanggaran UNIQUE.
// Error dari modernc.org/sqlite punya method Code() int.
const sqliteConstraintUnique = 2067

// UserStore adalah repository users di atas DBTX.
type UserStore struct {
	q DBTX
}

// NewUserStore membuat store yang memakai q (bisa *sql.DB atau *sql.Tx).
func NewUserStore(q DBTX) *UserStore {
	// TODO: implementasikan
	return nil
}

// Create menyimpan user baru dan mengembalikannya dengan ID terisi.
// Email yang sudah ada → error yang membungkus ErrDuplicateEmail.
func (s *UserStore) Create(ctx context.Context, email, name string) (User, error) {
	// TODO: implementasikan
	return User{}, nil
}

// ByEmail mencari user berdasarkan email (persis). Tidak ada → ErrNotFound.
func (s *UserStore) ByEmail(ctx context.Context, email string) (User, error) {
	// TODO: implementasikan
	return User{}, nil
}

// TxForTest memulai transaksi untuk satu test dan mendaftarkan Rollback lewat
// t.Cleanup, sehingga semua perubahan test hilang setelah test selesai.
// Error → t.Fatal.
func TxForTest(t testing.TB, db *sql.DB) *sql.Tx {
	t.Helper()
	// TODO: implementasikan
	return nil
}

// UserCreator adalah interface di sisi KONSUMEN: hanya method yang dibutuhkan Signup.
// *UserStore memenuhinya, dan test bisa memakai fake sederhana.
type UserCreator interface {
	Create(ctx context.Context, email, name string) (User, error)
}

var (
	ErrInvalidInput = errors.New("dbtestlab: input tidak valid")
	ErrEmailTaken   = errors.New("dbtestlab: email sudah dipakai")
)

// Signup mendaftarkan user baru:
//
//   - email dinormalisasi: spasi di tepi dibuang, huruf kecil semua;
//     name: spasi di tepi dibuang.
//   - email tanpa '@', atau name kosong → ErrInvalidInput, dan users.Create TIDAK dipanggil.
//   - users.Create mengembalikan error yang membungkus ErrDuplicateEmail → kembalikan
//     error yang membungkus ErrEmailTaken. Error lain diteruskan.
func Signup(ctx context.Context, users UserCreator, email, name string) (User, error) {
	// TODO: implementasikan
	return User{}, nil
}

// ErrBadIdentifier dikembalikan DumpTable jika nama tabel/kolom tidak aman.
var ErrBadIdentifier = errors.New("dbtestlab: identifier tidak valid")

// DumpTable menghasilkan snapshot teks deterministik dari isi tabel, untuk golden test:
//
//	baris 1     : nama kolom dipisah TAB
//	baris lain  : nilai dipisah TAB, urut berdasarkan kolom orderBy
//	setiap baris diakhiri "\n"
//
// Format nilai: NULL → "NULL", int64 → desimal, string/[]byte → teks apa adanya.
// table dan orderBy tidak bisa dikirim sebagai placeholder, jadi WAJIB divalidasi:
// hanya huruf kecil a-z, angka, dan underscore, tidak diawali angka, tidak kosong.
// Selain itu → error yang membungkus ErrBadIdentifier.
func DumpTable(ctx context.Context, db DBTX, table, orderBy string) (string, error) {
	// TODO: implementasikan
	return "", nil
}

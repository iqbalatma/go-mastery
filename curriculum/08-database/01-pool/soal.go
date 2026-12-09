// Package poollab berisi latihan untuk topik "Connection Pool & Tuning".
//
// Semua soal memakai SQLite lewat driver murni Go modernc.org/sqlite (nama driver "sqlite").
// Database dibuat test di folder sementara, jadi kamu tidak perlu menyiapkan apa pun.
package poollab

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	_ "modernc.org/sqlite" // mendaftarkan driver "sqlite"
)

// OpenDB membuka pool ke database SQLite di dsn dan MEMASTIKAN database benar-benar
// bisa dihubungi sebelum dikembalikan.
//
//   - sql.Open tidak membuka koneksi apa pun. Pakai PingContext(ctx) untuk memaksanya.
//   - Jika ping gagal: tutup pool yang sudah dibuat, kembalikan (nil, error).
//   - Jika berhasil: kembalikan pool yang siap dipakai.
func OpenDB(ctx context.Context, dsn string) (*sql.DB, error) {
	// TODO: implementasikan
	return nil, nil
}

// PoolConfig adalah pengaturan pool yang ingin diterapkan.
type PoolConfig struct {
	MaxOpen     int           // batas koneksi terbuka (0 = tanpa batas)
	MaxIdle     int           // batas koneksi idle yang disimpan
	MaxLifetime time.Duration // umur maksimum satu koneksi (0 = selamanya)
	MaxIdleTime time.Duration // lama maksimum koneksi boleh idle (0 = selamanya)
}

// ConfigurePool menerapkan keempat pengaturan cfg ke db.
func ConfigurePool(db *sql.DB, cfg PoolConfig) {
	// TODO: implementasikan
}

// Names menjalankan query yang mengembalikan SATU kolom teks, lalu mengumpulkan
// semua nilainya secara berurutan.
//
//   - Koneksi HARUS kembali ke pool di semua jalur, termasuk saat Scan gagal.
//   - Error yang muncul di tengah iterasi (rows.Err) HARUS dikembalikan, jangan
//     mengembalikan hasil setengah jadi dengan error nil.
//   - Hasil kosong boleh nil.
func Names(ctx context.Context, db *sql.DB, query string, args ...any) ([]string, error) {
	// TODO: implementasikan
	return nil, nil
}

// ErrNotFound dikembalikan GetName jika user tidak ada.
var ErrNotFound = errors.New("poollab: tidak ditemukan")

// QueryTimeout adalah batas waktu satu panggilan GetName, TERMASUK waktu menunggu
// koneksi kosong dari pool.
const QueryTimeout = 200 * time.Millisecond

// GetName mengambil kolom name dari tabel users berdasarkan id.
//
//   - Batasi waktunya dengan QueryTimeout (turunkan dari ctx milik pemanggil).
//     Jika pool penuh, fungsi harus menyerah dengan error yang membungkus
//     context.DeadlineExceeded, bukan menunggu selamanya.
//   - Baris tidak ada → error yang membungkus ErrNotFound (errors.Is harus true).
func GetName(ctx context.Context, db *sql.DB, id int64) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// CountDistinctViaTemp menghitung jumlah nama unik di names memakai tabel TEMP
// SQLite (tabel TEMP hanya terlihat oleh koneksi yang membuatnya):
//
//  1. CREATE TEMP TABLE scratch(name TEXT)
//  2. INSERT setiap nama
//  3. SELECT count(DISTINCT name) FROM scratch
//  4. DROP TABLE scratch, supaya koneksi kembali ke pool dalam keadaan bersih
//
// Semua langkah HARUS berjalan di koneksi yang sama, dan koneksi harus dikembalikan
// ke pool setelah selesai. Fungsi ini boleh dipanggil berulang kali.
func CountDistinctViaTemp(ctx context.Context, db *sql.DB, names []string) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// Issue adalah kode masalah pool yang ditemukan Diagnose.
type Issue string

const (
	IssueUnlimited    Issue = "unlimited"      // MaxOpenConnections == 0
	IssueSaturated    Issue = "saturated"      // saat snapshot, semua koneksi sedang dipakai
	IssueSlowWait     Issue = "slow-wait"      // rata-rata menunggu koneksi >= SlowWait
	IssueIdleTooSmall Issue = "idle-too-small" // terlalu banyak koneksi dibuang karena MaxIdle
)

// SlowWait adalah ambang rata-rata waktu tunggu yang dianggap lambat.
const SlowWait = 10 * time.Millisecond

// Diagnose membandingkan dua snapshot db.Stats() (prev diambil lebih dulu, cur
// sesudahnya) dan mengembalikan masalah yang terdeteksi, dalam urutan berikut:
//
//  1. IssueUnlimited:    cur.MaxOpenConnections == 0
//  2. IssueSaturated:    cur.MaxOpenConnections > 0 && cur.InUse >= cur.MaxOpenConnections
//  3. IssueSlowWait:     selisih WaitCount > 0 dan selisih WaitDuration / selisih WaitCount >= SlowWait
//  4. IssueIdleTooSmall: selisih MaxIdleClosed > 10
//
// Counter di DBStats bersifat kumulatif sejak pool dibuat, jadi yang dinilai adalah
// SELISIH cur - prev, bukan nilai mentahnya. Tidak ada masalah → kembalikan nil.
func Diagnose(prev, cur sql.DBStats) []Issue {
	// TODO: implementasikan
	return nil
}

// ErrCacheClosed dikembalikan StmtCache.Get setelah Close dipanggil.
var ErrCacheClosed = errors.New("poollab: stmt cache sudah ditutup")

// StmtCache menyimpan prepared statement per teks query supaya setiap query hanya
// di-Prepare sekali. Aman dipakai dari banyak goroutine.
type StmtCache struct {
	db     *sql.DB
	mu     sync.Mutex
	stmts  map[string]*sql.Stmt
	closed bool
}

// NewStmtCache membuat cache kosong untuk db.
func NewStmtCache(db *sql.DB) *StmtCache {
	// TODO: implementasikan
	return nil
}

// Get mengembalikan *sql.Stmt untuk query. Panggilan dengan query yang sama (termasuk
// dari goroutine berbeda secara bersamaan) HARUS mendapat pointer yang sama.
// Prepare yang gagal tidak boleh disimpan. Setelah Close → ErrCacheClosed.
func (c *StmtCache) Get(ctx context.Context, query string) (*sql.Stmt, error) {
	// TODO: implementasikan
	return nil, nil
}

// Len mengembalikan jumlah statement yang tersimpan.
func (c *StmtCache) Len() int {
	// TODO: implementasikan
	return 0
}

// Close menutup semua statement yang tersimpan dan membuat Get berikutnya gagal.
// Memanggil Close lebih dari sekali aman.
func (c *StmtCache) Close() error {
	// TODO: implementasikan
	return nil
}

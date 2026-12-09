// Package idempotencylab berisi latihan untuk topik "Idempotency Key & Exactly-Once Semantik".
//
// Tipe pendukung (Response, BeginStatus, Store, Event, SetupSchema) ada di pendukung.go.
package idempotencylab

import (
	"context"
	"database/sql"
	"net/http"
	"time"
)

// Fingerprint menghitung sidik jari isi request: SHA-256 dari
//
//	method + " " + path + "\n" + body
//
// dalam bentuk hex huruf kecil (64 karakter).
func Fingerprint(method, path string, body []byte) string {
	// TODO: implementasikan
	return ""
}

// Deduper mencatat ID yang sudah pernah dilihat. Zero value siap dipakai,
// dan aman dipakai dari banyak goroutine.
type Deduper struct {
	// TODO: tambahkan field yang kamu butuhkan
}

// Seen mengembalikan false saat id pertama kali dilihat (dan mencatatnya),
// lalu true untuk pemanggilan berikutnya dengan id yang sama.
func (d *Deduper) Seen(id string) bool {
	// TODO: implementasikan
	return false
}

// MemoryStore adalah Store di memori. Aman dipakai dari banyak goroutine.
// Response yang disimpan dan dikembalikan harus berupa SALINAN (Header dan Body),
// supaya pemanggil tidak bisa mengubah isi store.
type MemoryStore struct {
	// TODO: tambahkan field yang kamu butuhkan
}

// NewMemoryStore membuat MemoryStore dengan masa berlaku key ttl.
func NewMemoryStore(ttl time.Duration) *MemoryStore {
	// TODO: implementasikan
	return nil
}

// Begin: lihat dokumentasi Store di pendukung.go.
func (m *MemoryStore) Begin(ctx context.Context, key, fingerprint string, now time.Time) (BeginStatus, *Response, error) {
	// TODO: implementasikan
	return BeginUnknown, nil, nil
}

// Complete: lihat dokumentasi Store di pendukung.go.
func (m *MemoryStore) Complete(ctx context.Context, key string, resp Response) error {
	// TODO: implementasikan
	return nil
}

// Abort: lihat dokumentasi Store di pendukung.go.
func (m *MemoryStore) Abort(ctx context.Context, key string) error {
	// TODO: implementasikan
	return nil
}

// Purge menghapus semua key yang sudah kedaluwarsa pada waktu now
// (now - dibuat >= ttl) dan mengembalikan jumlahnya.
func (m *MemoryStore) Purge(now time.Time) int {
	// TODO: implementasikan
	return 0
}

// Middleware menerapkan idempotency key ala Stripe pada request POST.
//
//   - Selain POST, atau POST tanpa header Idempotency-Key → teruskan ke next apa adanya.
//   - Key lebih dari 255 karakter → 400.
//   - Baca body, hitung Fingerprint(method, r.URL.Path, body), lalu kembalikan body
//     supaya next tetap bisa membacanya.
//   - store.Begin dengan waktu now():
//     error → 500; BeginMismatch → 422; BeginInProgress → 409;
//     BeginReplay → tulis ulang header tersimpan, tambahkan header
//     Idempotent-Replayed: true, lalu status dan body tersimpan (next TIDAK dipanggil);
//     BeginNew → jalankan next sambil merekam status, header, dan body yang ditulis
//     (tetap diteruskan ke client).
//   - Setelah next selesai: status >= 500 → store.Abort (supaya bisa dicoba lagi),
//     selain itu store.Complete dengan response yang direkam.
//     Jika next panic → store.Abort, lalu teruskan panic-nya.
//   - Jika next tidak memanggil WriteHeader, statusnya 200.
func Middleware(store Store, now func() time.Time, next http.Handler) http.Handler {
	// TODO: implementasikan
	return next
}

// SQLiteStore adalah Store yang tahan restart, di atas database/sql (driver "sqlite").
// Gunakan UNIQUE/PRIMARY KEY constraint pada kolom key untuk menjamin hanya SATU
// request yang mendapat BeginNew walaupun banyak request datang bersamaan
// (misalnya INSERT ... ON CONFLICT(key) DO NOTHING lalu cek RowsAffected).
type SQLiteStore struct {
	// TODO: tambahkan field yang kamu butuhkan
}

// NewSQLiteStore membuat tabel yang dibutuhkan (jika belum ada) dan mengembalikan store.
// Memanggilnya dua kali pada database yang sama tidak boleh error.
func NewSQLiteStore(ctx context.Context, db *sql.DB, ttl time.Duration) (*SQLiteStore, error) {
	// TODO: implementasikan
	return nil, nil
}

// Begin: lihat dokumentasi Store di pendukung.go.
func (s *SQLiteStore) Begin(ctx context.Context, key, fingerprint string, now time.Time) (BeginStatus, *Response, error) {
	// TODO: implementasikan
	return BeginUnknown, nil, nil
}

// Complete: lihat dokumentasi Store di pendukung.go.
func (s *SQLiteStore) Complete(ctx context.Context, key string, resp Response) error {
	// TODO: implementasikan
	return nil
}

// Abort: lihat dokumentasi Store di pendukung.go.
func (s *SQLiteStore) Abort(ctx context.Context, key string) error {
	// TODO: implementasikan
	return nil
}

// CreateOrder menyimpan order DAN event outbox-nya dalam SATU transaksi:
//
//	INSERT INTO orders(id, amount)
//	INSERT INTO outbox(event_id, topic, payload) dengan
//	  event_id = "order-created:" + orderID
//	  topic    = "order.created"
//	  payload  = JSON {"order_id":"<orderID>","amount":<amount>}
//
// Jika salah satu gagal, tidak boleh ada yang tersimpan.
func CreateOrder(ctx context.Context, db *sql.DB, orderID string, amount int) error {
	// TODO: implementasikan
	return nil
}

// RelayOutbox mengambil event outbox yang belum dipublikasikan (published_at IS NULL),
// urut menurut id, memanggil publish untuk setiap event, dan menandai event itu
// published_at = now.Unix() SETELAH publish sukses.
//
// Jika publish gagal, berhenti dan kembalikan jumlah event yang sudah dipublikasikan
// pada pemanggilan ini beserta error-nya. Event yang gagal akan dicoba lagi di
// pemanggilan berikutnya (at-least-once).
func RelayOutbox(ctx context.Context, db *sql.DB, now time.Time, publish func(Event) error) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// ProcessOnce membuat consumer at-least-once menjadi "efektif exactly-once":
// dalam SATU transaksi, catat (consumer, eventID) di processed_events lalu jalankan apply.
//
//   - Jika (consumer, eventID) sudah pernah diproses → jangan jalankan apply, kembalikan (false, nil).
//   - apply error → rollback (event TIDAK tercatat), kembalikan (false, err).
//   - Sukses → commit, kembalikan (true, nil).
func ProcessOnce(ctx context.Context, db *sql.DB, consumer, eventID string, apply func(tx *sql.Tx) error) (bool, error) {
	// TODO: implementasikan
	return false, nil
}

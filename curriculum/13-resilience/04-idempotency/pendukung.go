package idempotencylab

// File ini berisi tipe dan fixture pendukung. Kamu TIDAK perlu mengubahnya.

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"
)

// ErrNotFound dikembalikan Complete jika key tidak sedang diproses.
var ErrNotFound = errors.New("idempotency key tidak ditemukan")

// Response adalah response HTTP yang disimpan untuk diputar ulang.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// BeginStatus adalah hasil Store.Begin.
type BeginStatus int

const (
	BeginUnknown    BeginStatus = iota // zero value, tidak pernah dikembalikan implementasi yang benar
	BeginNew                           // key baru: proses request ini, lalu Complete atau Abort
	BeginInProgress                    // key yang sama sedang diproses request lain → 409
	BeginReplay                        // sudah selesai: putar ulang response tersimpan
	BeginMismatch                      // key sama, fingerprint (isi request) beda → 422
)

func (s BeginStatus) String() string {
	return [...]string{"unknown", "new", "in-progress", "replay", "mismatch"}[s]
}

// Store menyimpan status idempotency key. MemoryStore dan SQLiteStore mengimplementasikannya.
//
//   - Begin: jika key belum ada (atau sudah kedaluwarsa: now - dibuat >= ttl), catat key
//     sebagai "sedang diproses" dengan fingerprint-nya dan kembalikan BeginNew.
//     Jika key ada dan belum kedaluwarsa: fingerprint beda → BeginMismatch;
//     belum selesai → BeginInProgress; sudah selesai → BeginReplay beserta response tersimpan.
//   - Complete: simpan response untuk key yang sedang diproses (ErrNotFound jika tidak ada).
//   - Abort: hapus key (mis. karena handler gagal 5xx) sehingga client boleh mencoba lagi.
type Store interface {
	Begin(ctx context.Context, key, fingerprint string, now time.Time) (BeginStatus, *Response, error)
	Complete(ctx context.Context, key string, resp Response) error
	Abort(ctx context.Context, key string) error
}

// Event adalah satu baris outbox.
type Event struct {
	ID      int64  // urutan di tabel outbox
	EventID string // id unik event, dipakai consumer untuk deduplikasi
	Topic   string
	Payload []byte
}

// SetupSchema membuat tabel untuk Soal 4 dan 5:
//
//	orders(id TEXT PRIMARY KEY, amount INTEGER)
//	outbox(id INTEGER PRIMARY KEY AUTOINCREMENT, event_id TEXT UNIQUE, topic TEXT,
//	       payload BLOB, published_at INTEGER NULL)
//	processed_events(consumer TEXT, event_id TEXT, PRIMARY KEY(consumer, event_id))
//	points(user_id TEXT PRIMARY KEY, total INTEGER)
func SetupSchema(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS orders (
	id     TEXT PRIMARY KEY,
	amount INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS outbox (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	event_id     TEXT NOT NULL UNIQUE,
	topic        TEXT NOT NULL,
	payload      BLOB NOT NULL,
	published_at INTEGER
);
CREATE TABLE IF NOT EXISTS processed_events (
	consumer TEXT NOT NULL,
	event_id TEXT NOT NULL,
	PRIMARY KEY (consumer, event_id)
);
CREATE TABLE IF NOT EXISTS points (
	user_id TEXT PRIMARY KEY,
	total   INTEGER NOT NULL
);`)
	return err
}

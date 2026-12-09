package linkshiplab

// File ini berisi kode JADI dari tahap sebelumnya (tahap 1: Config).
// Kamu tidak perlu mengubahnya. Tahap ini hanya membutuhkan bentuk Config;
// LoadConfig dan validasinya sudah kamu tulis di tahap 01-design.

import (
	"context"
	"time"
)

// Config adalah konfigurasi Linkpendek yang dibaca dari environment
// (lihat tahap 01-design, Soal LoadConfig).
type Config struct {
	Addr            string        // LINKPENDEK_ADDR, default ":8080"
	BaseURL         string        // LINKPENDEK_BASE_URL, wajib
	DBPath          string        // LINKPENDEK_DB_PATH, default "linkpendek.db"
	Secret          string        // LINKPENDEK_SECRET, wajib, >= 32 byte
	CodeLength      int           // LINKPENDEK_CODE_LENGTH, default 7
	RatePerMin      int           // LINKPENDEK_RATE_PER_MIN, default 10
	ShutdownTimeout time.Duration // LINKPENDEK_SHUTDOWN_TIMEOUT, default 10s
	AdminAddr       string        // LINKPENDEK_ADMIN_ADDR, default "127.0.0.1:6060"
}

// Pinger dipenuhi oleh *sql.DB. Dipakai readiness check untuk memastikan
// database bisa dijangkau tanpa bergantung langsung pada database/sql.
type Pinger interface {
	PingContext(ctx context.Context) error
}

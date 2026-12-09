// Package linkshiplab berisi latihan tahap 4 Proyek Akhir Linkpendek:
// "Graceful Shutdown, Docker & Deploy".
//
// Tipe Config dan interface Pinger ada di pendukung.go (kode jadi dari tahap sebelumnya).
package linkshiplab

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// ===== Pemanasan 1 =====

// Info adalah informasi versi build yang ditampilkan di log startup dan endpoint /version.
type Info struct {
	Version   string // versi rilis, mis. "v1.4.0"
	Commit    string // 12 karakter pertama vcs.revision, atau "unknown"
	Dirty     bool   // true jika build dari working tree yang belum di-commit
	GoVersion string // mis. "go1.26.0"
}

// String memformat Info menjadi "<Version> (<Commit>, <GoVersion>)",
// mis. "v1.4.0 (f570872188ca, go1.26.0)". Bila Dirty, Commit diberi akhiran "-dirty":
// "dev (f570872188ca-dirty, go1.26.0)".
func (i Info) String() string {
	// TODO: implementasikan
	return ""
}

// BuildVersion menyusun Info dari variabel ldflags (version) dan hasil
// debug.ReadBuildInfo() (bi, ok).
//
//   - Version: version bila tidak kosong; jika kosong pakai bi.Main.Version;
//     jika itu kosong atau "(devel)" (atau build info tidak ada) → "dev".
//   - Commit: 12 karakter pertama setting "vcs.revision" (atau seluruhnya bila lebih
//     pendek); "unknown" bila tidak ada.
//   - Dirty: setting "vcs.modified" bernilai "true".
//   - GoVersion: bi.GoVersion; bila build info tidak ada → runtime.Version().
func BuildVersion(version string, bi *debug.BuildInfo, ok bool) Info {
	// TODO: implementasikan
	return Info{}
}

// ===== Pemanasan 2 =====

// NewHTTPServer mengembalikan *http.Server untuk production dengan Addr = cfg.Addr,
// Handler = h, ReadHeaderTimeout 5s, ReadTimeout 10s, WriteTimeout 30s,
// IdleTimeout 120s, dan MaxHeaderBytes 1 MiB.
func NewHTTPServer(cfg Config, h http.Handler) *http.Server {
	// TODO: implementasikan
	return nil
}

// ===== Soal 1 =====

// Health menyimpan status liveness/readiness aplikasi. Method-nya dipanggil dari
// banyak goroutine (handler HTTP dan Run), jadi harus aman secara konkuren.
type Health struct {
	db           Pinger
	ready        atomic.Bool
	shuttingDown atomic.Bool
}

// NewHealth membuat Health. db boleh nil (readiness tidak memeriksa database).
func NewHealth(db Pinger) *Health {
	// TODO: implementasikan
	return nil
}

// SetReady menandai aplikasi siap (true) atau belum siap (false) menerima trafik.
func (h *Health) SetReady(ready bool) {
	// TODO: implementasikan
}

// StartShutdown menandai bahwa shutdown sudah dimulai. Tidak bisa dibatalkan.
func (h *Health) StartShutdown() {
	// TODO: implementasikan
}

// Live melayani GET /healthz: SELALU 200 {"status":"ok"} selama proses hidup,
// bahkan saat shutdown atau database mati.
//
// Semua response Live/Ready: Content-Type application/json, body {"status":"..."}.
func (h *Health) Live(w http.ResponseWriter, r *http.Request) {
	// TODO: implementasikan
}

// Ready melayani GET /readyz, diperiksa berurutan:
//
//   - shutdown sudah dimulai → 503 {"status":"shutting_down"} (tanpa ping DB)
//   - belum SetReady(true)   → 503 {"status":"starting"}
//   - db != nil dan PingContext gagal → 503 {"status":"db_unavailable"}
//     (ping memakai context dengan timeout 1 detik; JANGAN tulis isi error ke response)
//   - selain itu             → 200 {"status":"ok"}
func (h *Health) Ready(w http.ResponseWriter, r *http.Request) {
	// TODO: implementasikan
}

// ===== Soal 2 & 3 =====

// Deps adalah dependency yang sudah dirakit oleh main dan dioper ke Run.
type Deps struct {
	Handler    http.Handler  // handler aplikasi (API + redirect) dari tahap 2-3
	Health     *Health       // wajib; dipasang di GET /healthz dan GET /readyz
	Closers    *Closers      // ditutup SETELAH server berhenti; boleh nil
	Logger     *slog.Logger  // boleh nil
	DrainDelay time.Duration // jeda antara "not ready" dan Shutdown; 0 = langsung
}

// Run menjalankan server publik Linkpendek sampai ctx dibatalkan, lalu shutdown dengan rapi.
//
//  1. net.Listen("tcp", cfg.Addr). Gagal → kembalikan error (onListen tidak dipanggil).
//  2. Buat mux SENDIRI: GET /healthz → Health.Live, GET /readyz → Health.Ready,
//     "/" → deps.Handler. Bungkus dengan NewHTTPServer lalu Serve(ln) di goroutine.
//  3. Health.SetReady(true), lalu panggil onListen(alamat listener) bila tidak nil.
//  4. Tunggu ctx.Done() (atau Serve gagal → kembalikan error-nya).
//  5. Health.StartShutdown(), tunggu deps.DrainDelay (server tetap melayani).
//  6. srv.Shutdown dengan context baru bertimeout cfg.ShutdownTimeout (bukan ctx yang
//     sudah batal!). Bila Shutdown gagal (timeout): srv.Close() untuk memutus paksa,
//     dan kembalikan error yang membungkus error Shutdown (errors.Is DeadlineExceeded).
//  7. Dalam SEMUA kasus (termasuk listen gagal), panggil deps.Closers.Close()
//     sebelum kembali dan gabungkan error-nya (errors.Join).
//
// Shutdown bersih → kembalikan nil.
func Run(ctx context.Context, cfg Config, deps Deps, onListen func(addr string)) error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 4 =====

// Closers menutup resource dalam urutan terbalik dari pendaftarannya (LIFO):
// yang dibuka terakhir ditutup pertama. Zero value siap dipakai dan aman dipakai
// dari banyak goroutine.
type Closers struct {
	mu     sync.Mutex
	names  []string
	fns    []func() error
	closed bool
}

// Add mendaftarkan fungsi penutup dengan nama (dipakai di pesan error).
func (c *Closers) Add(name string, fn func() error) {
	// TODO: implementasikan
}

// Close memanggil SEMUA fungsi penutup dari yang terakhir didaftarkan, walaupun ada
// yang gagal. Error tiap fungsi dibungkus "<name>: %w" lalu digabung dengan errors.Join
// (urutan sesuai urutan penutupan). Close kedua kali adalah no-op (nil). Receiver nil
// mengembalikan nil.
func (c *Closers) Close() error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 5 =====

// AdminHandler mengembalikan handler untuk port admin (bukan port publik), berisi
// mux BARU (bukan http.DefaultServeMux) dengan:
//
//   - /debug/pprof/ (pprof.Index), /debug/pprof/cmdline, /debug/pprof/profile,
//     /debug/pprof/symbol, /debug/pprof/trace dari net/http/pprof
//   - GET /metrics → metrics, hanya bila metrics tidak nil
//
// Path lain → 404.
func AdminHandler(metrics http.Handler) http.Handler {
	// TODO: implementasikan
	return nil
}

// ===== Soal 6 =====

// CheckProduction memeriksa Config untuk kesalahan yang aman di laptop tapi berbahaya
// di production. Setiap peringatan diawali nama env-nya lalu titik dua, mis.
// "LINKPENDEK_SECRET: terlalu pendek". Urutan pemeriksaan (dan urutan hasil):
//
//  1. LINKPENDEK_BASE_URL: scheme bukan "https".
//  2. LINKPENDEK_SECRET: kurang dari 32 byte, atau mengandung "changeme" (case-insensitive).
//  3. LINKPENDEK_ADMIN_ADDR: host bukan loopback ("localhost", 127.0.0.0/8, ::1);
//     host kosong (":6060") atau "0.0.0.0" berarti semua interface → peringatan.
//  4. LINKPENDEK_ADMIN_ADDR: port admin sama dengan port cfg.Addr.
//  5. LINKPENDEK_SHUTDOWN_TIMEOUT: <= 0 atau > 25s (harus di bawah grace period
//     Kubernetes yang default-nya 30s).
//  6. LINKPENDEK_DB_PATH: bukan path absolut.
//
// Tidak ada masalah → kembalikan slice kosong (nil boleh).
func CheckProduction(cfg Config) []string {
	// TODO: implementasikan
	return nil
}

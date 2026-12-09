// Package tracelab berisi latihan untuk topik "Execution Tracer".
//
// Test tidak mengukur kecepatan. Test merekam execution trace ke buffer lalu
// memeriksa bahwa trace valid dan memuat anotasi (task, region, log) yang
// diminta, serta perilaku flight recorder.
package tracelab

import (
	"context"
	"io"
	"net/http"
	"time"
)

// ===== Pemanasan 1 =====

// CaptureTrace merekam execution trace selama work() berjalan dan menulisnya ke w.
//
//   - Jika tracing tidak bisa dimulai (mis. sudah ada trace.Start lain yang aktif),
//     kembalikan error tersebut dan JANGAN jalankan work.
//   - Setelah fungsi kembali, tracer harus sudah berhenti.
func CaptureTrace(w io.Writer, work func()) error {
	// TODO: implementasikan
	return nil
}

// ===== Pemanasan 2 =====

// ProcessOrder memproses satu pesanan dengan anotasi trace:
//
//   - task bertipe "order" (trace.NewTask), diakhiri saat fungsi selesai;
//   - log kategori "orderID" berisi id (trace.Log);
//   - region "validate" yang membungkus validate(ctx), lalu region "save" yang
//     membungkus save(ctx). ctx yang diberikan adalah ctx milik task.
func ProcessOrder(ctx context.Context, id string, validate, save func(ctx context.Context)) {
	// TODO: implementasikan
}

// ===== Soal 1 =====

// TraceMiddleware membungkus next sehingga setiap request menjadi satu task
// bertipe "http.request" (tipe task harus terbatas jumlahnya: JANGAN pakai path
// sebagai tipe). Catat dua log: kategori "method" berisi r.Method dan kategori
// "path" berisi r.URL.Path. Teruskan request ke next dengan ctx milik task.
func TraceMiddleware(next http.Handler) http.Handler {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// Symptom adalah gejala yang terlihat di production.
type Symptom int

const (
	HighCPU               Symptom = iota + 1 // CPU tinggi terus-menerus
	MemoryGrowing                            // memori (heap) naik terus
	GoroutineCountGrowing                    // jumlah goroutine naik terus
	LockContention                           // banyak goroutine antre di mutex yang sama
	ChannelWaiting                           // goroutine lama menunggu channel/select
	PoorParallelism                          // ada 8 worker tapi hanya ~1 core yang sibuk
	RareLatencySpikes                        // p99 melonjak sesekali, tidak bisa direproduksi
	SchedulerLatency                         // goroutine runnable lama sebelum benar-benar jalan
)

// Tool adalah alat diagnosis.
type Tool int

const (
	CPUProfile Tool = iota + 1
	HeapProfile
	GoroutineProfile
	MutexProfile
	BlockProfile
	ExecutionTrace
	FlightRecorder
)

// ChooseTool memilih alat PERTAMA yang paling tepat untuk sebuah gejala.
// Lihat tabel "trace vs pprof" di materi. Gejala tidak dikenal → 0.
func ChooseTool(s Symptom) Tool {
	// TODO: implementasikan
	return 0
}

// ===== Soal 3 =====

// RunBatch memproses semua jobs dengan `workers` goroutine (workers <= 0 → 1).
//
//   - Seluruh batch adalah satu task bertipe "batch".
//   - Setiap job: region bertipe "job" (dimulai DAN diakhiri di goroutine yang
//     sama), log kategori "job" berisi nama job, lalu fn(ctx, job) dengan ctx
//     milik task.
//   - Setiap job diproses tepat sekali; paling banyak `workers` job berjalan
//     bersamaan. RunBatch kembali setelah semua job selesai.
func RunBatch(ctx context.Context, jobs []string, workers int, fn func(ctx context.Context, job string)) {
	// TODO: implementasikan
}

// ===== Soal 4 =====

// SlowDumper menyimpan jejak beberapa detik terakhir dengan trace.FlightRecorder
// dan menulis snapshot ketika ada request yang lambat. Tambahkan field yang
// kamu butuhkan.
type SlowDumper struct {
	// TODO: tambahkan field
}

// NewSlowDumper membuat dan MENJALANKAN flight recorder (mis. MinAge 5 detik,
// MaxBytes 16 MiB). Snapshot ditulis bila durasi >= threshold, maksimal
// maxDumps kali sepanjang umur SlowDumper.
func NewSlowDumper(threshold time.Duration, maxDumps int) (*SlowDumper, error) {
	// TODO: implementasikan
	return nil, nil
}

// Observe dilaporkan setelah setiap request selesai dengan durasinya.
//
//   - dur < threshold → (false, nil), tidak menulis apa pun.
//   - Jatah dump habis → (false, nil).
//   - Selain itu tulis snapshot ke w (FlightRecorder.WriteTo) → (true, nil).
//
// Aman dipanggil dari banyak goroutine. Ingat: hanya satu WriteTo boleh
// berjalan pada satu waktu.
func (d *SlowDumper) Observe(dur time.Duration, w io.Writer) (bool, error) {
	// TODO: implementasikan
	return false, nil
}

// Close menghentikan flight recorder sehingga recorder baru bisa dimulai.
func (d *SlowDumper) Close() {
	// TODO: implementasikan
}

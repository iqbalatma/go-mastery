// Package gclab berisi latihan untuk topik "Garbage Collector, GOGC & GOMEMLIMIT".
//
// Test tidak mengukur kecepatan. Yang diperiksa: rumus pacer, pembacaan metrik
// runtime, pengaturan GC yang dipulihkan dengan benar, parsing gctrace, dan
// perilaku cleanup/weak pointer setelah runtime.GC().
package gclab

import (
	"sync"
	"time"
	"weak"
)

// ===== Pemanasan 1 =====

// NextGCTarget menghitung target ukuran heap (heap goal) berikutnya menurut GOGC:
//
//	goal = live + (live + roots) * gogc / 100
//
// live = heap hidup setelah GC terakhir (byte), roots = ukuran stack + global
// yang dipindai (byte). gogc < 0 berarti GOGC=off → kembalikan math.MaxUint64.
// (Model ini mengabaikan heap minimum 4 MiB milik runtime.)
func NextGCTarget(live, roots uint64, gogc int) uint64 {
	// TODO: implementasikan
	return 0
}

// ===== Pemanasan 2 =====

// GCStats adalah ringkasan metrik GC dari runtime/metrics.
type GCStats struct {
	NumGC    uint64 // /gc/cycles/total:gc-cycles
	HeapLive uint64 // /gc/heap/live:bytes
	HeapGoal uint64 // /gc/heap/goal:bytes
	GOGC     uint64 // /gc/gogc:percent
	MemLimit uint64 // /gc/gomemlimit:bytes
}

// ReadGCStats membaca kelima metrik di atas dengan satu panggilan metrics.Read.
func ReadGCStats() GCStats {
	// TODO: implementasikan
	return GCStats{}
}

// ===== Soal 1 =====

// SimulateGC mensimulasikan pacer GC versi sederhana dan mengembalikan jumlah
// siklus GC.
//
//   - goal = NextGCTarget(live, roots, gogc). Jika limit > 0 dan limit < goal,
//     goal = limit (memory limit "menang").
//   - Jika goal == math.MaxUint64 (GOGC=off tanpa limit) → tidak pernah GC → 0.
//   - heap mula-mula = live. Untuk setiap a di allocs: heap += a; jika heap >= goal,
//     terjadi GC: hitung +1 dan heap kembali ke live (semua sampah dibebaskan).
//
// Perhatikan kasus live >= limit: GC terjadi setiap alokasi (death spiral).
func SimulateGC(allocs []uint64, live, roots uint64, gogc int, limit uint64) int {
	// TODO: implementasikan
	return 0
}

// ===== Soal 2 =====

// WithGCSettings menjalankan fn dengan GOGC = gogc dan memory limit = limit (byte),
// lalu MEMULIHKAN nilai sebelumnya, termasuk bila fn panic.
//
//   - Pakai runtime/debug.SetGCPercent dan debug.SetMemoryLimit (keduanya
//     mengembalikan nilai sebelumnya).
//   - limit < 0 → jangan ubah memory limit.
func WithGCSettings(gogc int, limit int64, fn func()) {
	// TODO: implementasikan
}

// ===== Soal 3 =====

// GCTrace adalah isi satu baris output GODEBUG=gctrace=1. Ukuran heap dalam MB.
type GCTrace struct {
	Num        int           // nomor siklus GC
	At         time.Duration // waktu sejak program mulai (@0.005s)
	CPUPercent int           // persentase CPU yang dipakai GC sejak program mulai (7%)
	STW1       time.Duration // fase 1 wall clock: stop-the-world sweep termination
	Mark       time.Duration // fase 2 wall clock: concurrent mark
	STW2       time.Duration // fase 3 wall clock: stop-the-world mark termination
	HeapStart  int           // heap saat GC mulai   (19->22->18 MB: 19)
	HeapEnd    int           // heap saat mark selesai                (22)
	HeapLive   int           // heap hidup yang ditandai              (18)
	Goal       int           // heap goal (22 MB goal)
	Procs      int           // jumlah P (10 P)
	Forced     bool          // diakhiri " (forced)" → dipicu runtime.GC()
}

// ParseGCTrace mem-parse satu baris gctrace, misalnya:
//
//	gc 4 @0.005s 7%: 0.005+1.6+0.008 ms clock, 0.054+0.051/1.5/1.4+0.087 ms cpu, 19->22->18 MB, 22 MB goal, 0 MB stacks, 0 MB globals, 10 P
//
// Baris yang bukan gctrace atau formatnya rusak → error.
func ParseGCTrace(line string) (GCTrace, error) {
	// TODO: implementasikan
	return GCTrace{}, nil
}

// ===== Soal 4 =====

// Handle mewakili resource (mis. file descriptor) yang harus dirilis.
// Tambahkan field yang kamu butuhkan.
type Handle struct {
	ID int
	// TODO: tambahkan field (channel released, runtime.Cleanup, sync.Once, ...)
}

// Open membuat Handle dan memasang runtime.AddCleanup sebagai jaring pengaman:
// jika Handle tidak pernah di-Close dan menjadi tidak terjangkau, id dikirim ke
// released oleh cleanup.
//
// PENTING: fungsi cleanup dan argumennya tidak boleh mereferensikan Handle itu
// sendiri, kalau tidak Handle tidak akan pernah dikoleksi.
func Open(id int, released chan<- int) *Handle {
	// TODO: implementasikan
	return nil
}

// Close merilis resource secara eksplisit: kirim ID ke released TEPAT SEKALI
// (Close berikutnya tidak melakukan apa pun) dan batalkan cleanup supaya tidak
// ada rilis ganda.
func (h *Handle) Close() {
	// TODO: implementasikan
}

// ===== Soal 5 =====

// Blob adalah nilai yang disimpan di WeakCache.
type Blob struct {
	Name string
	Data []byte
}

// WeakCache memetakan key ke *Blob lewat weak pointer: cache TIDAK membuat Blob
// tetap hidup. Aman dipakai banyak goroutine.
type WeakCache struct {
	mu sync.Mutex
	m  map[string]weak.Pointer[Blob]
}

// NewWeakCache membuat cache kosong.
func NewWeakCache() *WeakCache {
	// TODO: implementasikan
	return nil
}

// Put menyimpan v di bawah key (menimpa nilai lama). v == nil → hapus key.
//
// Pasang runtime.AddCleanup pada v yang menghapus entri key saat v dikoleksi,
// TAPI hanya jika entri itu masih milik v (bisa saja key sudah diisi nilai baru).
// Petunjuk: weak.Pointer bisa dibandingkan dengan ==.
func (c *WeakCache) Put(key string, v *Blob) {
	// TODO: implementasikan
}

// Get mengembalikan Blob untuk key, atau nil jika tidak ada / sudah dikoleksi GC.
func (c *WeakCache) Get(key string) *Blob {
	// TODO: implementasikan
	return nil
}

// Len mengembalikan jumlah entri di map (termasuk yang belum sempat dibersihkan).
func (c *WeakCache) Len() int {
	// TODO: implementasikan
	return 0
}

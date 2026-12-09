// Package metricslab berisi latihan untuk topik "Metrics: Counter, Histogram & RED Method".
//
// Aturan main: JANGAN pakai library metrik (Prometheus client, OpenTelemetry metric).
// Semua dibangun dari standard library: sync/atomic, sync, math, strconv, net/http.
package metricslab

import (
	"errors"
	"net/http"
	"time"
)

// Counter adalah penghitung yang hanya bisa naik. Zero value siap pakai dan
// aman dipakai banyak goroutine TANPA mutex (pakai sync/atomic).
type Counter struct {
	// TODO: tambahkan field (mis. atomic.Uint64)
}

// Inc menambah 1.
func (c *Counter) Inc() {
	// TODO: implementasikan
}

// Add menambah n.
func (c *Counter) Add(n uint64) {
	// TODO: implementasikan
}

// Value mengembalikan nilai saat ini.
func (c *Counter) Value() uint64 {
	// TODO: implementasikan
	return 0
}

// Gauge adalah nilai yang bisa naik-turun (mis. jumlah request yang sedang diproses).
// Zero value siap pakai dan aman dipakai banyak goroutine.
type Gauge struct {
	// TODO: tambahkan field (mis. atomic.Int64)
}

// Inc menambah 1.
func (g *Gauge) Inc() {
	// TODO: implementasikan
}

// Dec mengurangi 1.
func (g *Gauge) Dec() {
	// TODO: implementasikan
}

// Set mengganti nilai.
func (g *Gauge) Set(v int64) {
	// TODO: implementasikan
}

// Value mengembalikan nilai saat ini.
func (g *Gauge) Value() int64 {
	// TODO: implementasikan
	return 0
}

// ErrBuckets dikembalikan NewHistogram untuk batas bucket yang tidak valid.
var ErrBuckets = errors.New("metrics: bucket harus naik tegas dan berhingga")

// Histogram mencatat distribusi nilai (mis. durasi request dalam detik) ke bucket
// dengan batas atas tetap. Aman dipakai banyak goroutine.
type Histogram struct {
	// TODO: tambahkan field, misalnya batas bucket, hitungan per bucket
	// ([]atomic.Uint64), dan sum (float64 disimpan sebagai bit di atomic.Uint64).
}

// NewHistogram membuat histogram dengan batas atas bucket bounds.
//
//   - bounds harus naik tegas (b[i] < b[i+1]) dan tidak boleh NaN/±Inf → ErrBuckets.
//   - bounds kosong boleh (hanya ada bucket +Inf).
//   - Bucket +Inf selalu ada secara implisit di akhir.
//   - Salin bounds: mengubah slice milik pemanggil setelahnya tidak boleh berpengaruh.
func NewHistogram(bounds []float64) (*Histogram, error) {
	// TODO: implementasikan
	return nil, nil
}

// Observe mencatat satu nilai v. Nilai masuk ke bucket pertama dengan v <= batas
// (batas atas INKLUSIF, seperti Prometheus "le"); lebih besar dari semua batas → +Inf.
// Sum bertambah v.
func (h *Histogram) Observe(v float64) {
	// TODO: implementasikan
}

// HistogramSnapshot adalah salinan isi histogram pada satu saat.
type HistogramSnapshot struct {
	Bounds     []float64 // batas atas bucket berhingga (tanpa +Inf)
	Cumulative []uint64  // len(Bounds)+1; Cumulative[i] = jumlah observasi <= Bounds[i]; terakhir = +Inf = Count
	Sum        float64
	Count      uint64
}

// Snapshot mengembalikan salinan isi histogram (Cumulative bersifat KUMULATIF).
func (h *Histogram) Snapshot() HistogramSnapshot {
	// TODO: implementasikan
	return HistogramSnapshot{}
}

// Quantile memperkirakan kuantil q (0..1) dari snapshot dengan interpolasi linear
// di dalam bucket, seperti histogram_quantile di Prometheus:
//
//  1. Count == 0, q NaN, q < 0, atau q > 1 → NaN.
//  2. rank = q * Count.
//  3. Cari bucket pertama i dengan Cumulative[i] >= rank DAN Cumulative[i] > 0.
//  4. Jika i adalah bucket +Inf → kembalikan batas berhingga tertinggi (NaN bila tidak ada).
//  5. Batas bawah = Bounds[i-1] (atau 0 untuk bucket pertama); jika i == 0 dan
//     Bounds[0] <= 0, kembalikan Bounds[0].
//  6. hasil = bawah + (atas-bawah) * (rank - Cumulative[i-1]) / (Cumulative[i] - Cumulative[i-1]).
func (s HistogramSnapshot) Quantile(q float64) float64 {
	// TODO: implementasikan
	return 0
}

var (
	// ErrLabelCount: jumlah label value tidak sama dengan jumlah label name.
	ErrLabelCount = errors.New("metrics: jumlah label value tidak sesuai")
	// ErrTooManySeries: series baru akan melewati batas maxSeries.
	ErrTooManySeries = errors.New("metrics: batas jumlah series terlampaui")
)

// CounterVec adalah sekumpulan Counter yang dibedakan oleh kombinasi label value
// (satu kombinasi = satu "series"). Aman dipakai banyak goroutine.
type CounterVec struct {
	// TODO: tambahkan field: nama, label names, maxSeries, mutex, dan map series.
}

// NewCounterVec membuat CounterVec bernama name dengan label labelNames.
// maxSeries <= 0 berarti tanpa batas. Salin labelNames.
func NewCounterVec(name string, labelNames []string, maxSeries int) *CounterVec {
	// TODO: implementasikan
	return nil
}

// With mengembalikan Counter untuk kombinasi label values (urutan sesuai labelNames),
// membuatnya bila belum ada.
//
//   - len(values) != len(labelNames) → (nil, ErrLabelCount).
//   - Series BARU yang membuat jumlah series > maxSeries → (nil, ErrTooManySeries).
//     Series yang sudah ada tetap bisa diambil.
//   - Panggilan dengan values yang sama selalu mengembalikan *Counter yang sama.
//   - Kombinasi berbeda tidak boleh tertukar, mis. ("a,b","c") vs ("a","b,c").
func (v *CounterVec) With(values ...string) (*Counter, error) {
	// TODO: implementasikan
	return nil, nil
}

// Series berisi satu kombinasi label value dan nilai counter-nya.
type Series struct {
	LabelValues []string
	Value       uint64
}

// Series mengembalikan semua series, terurut berdasarkan LabelValues
// (dibandingkan elemen per elemen, seperti slices.Compare).
func (v *CounterVec) Series() []Series {
	// TODO: implementasikan
	return nil
}

// FormatCounterVec menulis v dalam Prometheus text exposition format:
//
//		# HELP <name> <help>
//		# TYPE <name> counter
//		<name>{<l1>="<v1>",<l2>="<v2>"} <nilai>
//
//	  - Satu baris per series, urutan sesuai v.Series(). Setiap baris diakhiri "\n".
//	  - Tanpa label (labelNames kosong) → "<name> <nilai>" tanpa kurung kurawal.
//	  - Label value di-escape: \ → \\, " → \", newline → \n.
//	  - help di-escape: \ → \\, newline → \n.
//	  - Tidak ada series → hanya baris HELP dan TYPE.
func FormatCounterVec(v *CounterVec, help string) string {
	// TODO: implementasikan
	return ""
}

// FormatHistogram menulis snapshot histogram dalam Prometheus text exposition format:
//
//	# HELP <name> <help>
//	# TYPE <name> histogram
//	<name>_bucket{le="<batas>"} <kumulatif>     (satu baris per batas berhingga)
//	<name>_bucket{le="+Inf"} <count>
//	<name>_sum <sum>
//	<name>_count <count>
//
// Angka float (le dan sum) diformat dengan strconv.FormatFloat(x, 'g', -1, 64).
func FormatHistogram(name, help string, s HistogramSnapshot) string {
	// TODO: implementasikan
	return ""
}

// HTTPMetrics mengumpulkan metrik RED untuk server HTTP.
type HTTPMetrics struct {
	// Requests: label "method", "route", "code" (lihat Middleware).
	Requests *CounterVec
	// InFlight: jumlah request yang sedang diproses.
	InFlight Gauge
	// Now dipakai untuk mengukur durasi; nil → time.Now. Test menggantinya dengan jam palsu.
	Now func() time.Time

	// TODO: tambahkan field internal, mis. buckets dan histogram per route.
}

// NewHTTPMetrics membuat HTTPMetrics. buckets adalah batas bucket histogram durasi
// (dalam DETIK) untuk setiap route. Requests dibuat dengan nama "http_requests_total",
// label ["method", "route", "code"], dan maxSeries 1000.
func NewHTTPMetrics(buckets []float64) *HTTPMetrics {
	// TODO: implementasikan
	return nil
}

// Middleware membungkus next dan, untuk SETIAP request:
//
//   - InFlight naik selama request diproses, lalu turun lagi.
//   - Requests{method, route, code} bertambah 1 SETELAH next selesai:
//     method: GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS apa adanya; selain itu "OTHER"
//     (method dari klien adalah input bebas, jangan jadi label mentah).
//     route : r.Pattern dibaca SETELAH next.ServeHTTP (ServeMux mengisinya); kosong → "unmatched".
//     JANGAN pakai r.URL.Path (cardinality tak terbatas).
//     code  : status code sebagai string ("200"); jika handler tidak memanggil
//     WriteHeader, anggap 200; jika WriteHeader dipanggil lebih dari sekali, yang
//     PERTAMA yang berlaku (seperti net/http).
//   - Durasi (detik, dari m.Now) dicatat ke histogram milik route tersebut.
func (m *HTTPMetrics) Middleware(next http.Handler) http.Handler {
	// TODO: implementasikan
	return nil
}

// Duration mengembalikan snapshot histogram durasi untuk route, dan false bila
// belum ada request untuk route itu.
func (m *HTTPMetrics) Duration(route string) (HistogramSnapshot, bool) {
	// TODO: implementasikan
	return HistogramSnapshot{}, false
}

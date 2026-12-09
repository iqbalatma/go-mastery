// Package tracinglab berisi latihan untuk topik "Distributed Tracing dengan OpenTelemetry".
//
// Soal memakai OpenTelemetry Go API (go.opentelemetry.io/otel/trace, attribute, codes,
// propagation). Test memasang SDK (sdk/trace + tracetest.SpanRecorder) untuk memeriksa
// span yang kamu buat. Kode di soal TIDAK boleh bergantung pada global (otel.Tracer,
// otel.GetTextMapPropagator): tracer dan propagator selalu diberikan lewat parameter.
package tracinglab

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// ProcessOrder membuat span "process_order" (atribut "order.id" = orderID) yang
// memiliki DUA child span berurutan: "validate" lalu "save". Keduanya harus anak
// langsung dari "process_order" (bukan "save" anak dari "validate").
// Semua span harus di-End.
func ProcessOrder(ctx context.Context, tr trace.Tracer, orderID string) {
	// TODO: implementasikan
}

// IDs mengembalikan trace ID dan span ID (hex huruf kecil) dari span yang aktif di ctx.
// Jika ctx tidak membawa SpanContext yang valid, kembalikan "", "".
func IDs(ctx context.Context) (traceID, spanID string) {
	// TODO: implementasikan
	return "", ""
}

// ErrTraceparent dikembalikan ParseTraceparent untuk header yang tidak valid.
var ErrTraceparent = errors.New("tracing: traceparent tidak valid")

// Traceparent adalah isi header W3C traceparent versi 00.
type Traceparent struct {
	TraceID  string // 32 hex huruf kecil
	ParentID string // 16 hex huruf kecil
	Sampled  bool   // bit 0 dari trace-flags
}

// ParseTraceparent mem-parse header "traceparent" (W3C Trace Context) TANPA library:
//
//	00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01
//	│  │                                │                └ trace-flags (2 hex)
//	│  │                                └ parent-id (16 hex)
//	│  └ trace-id (32 hex)
//	└ version (hanya "00" yang diterima)
//
// Tidak valid (→ ErrTraceparent) jika: panjang bukan 55, pemisah bukan '-', ada karakter
// selain 0-9a-f (huruf besar juga tidak valid), version bukan "00", trace-id semuanya 0,
// atau parent-id semuanya 0. Sampled = (flags & 0x01) != 0.
func ParseTraceparent(s string) (Traceparent, error) {
	// TODO: implementasikan
	return Traceparent{}, nil
}

// String menghasilkan header traceparent: "00-<TraceID>-<ParentID>-01" bila Sampled,
// "-00" bila tidak.
func (t Traceparent) String() string {
	// TODO: implementasikan
	return ""
}

// ErrInvalidAmount dikembalikan Charge bila amount <= 0.
var ErrInvalidAmount = errors.New("tracing: amount harus positif")

// Charge membungkus pemanggilan payment gateway dengan span "payment.charge"
// (kind Client, atribut "payment.amount" bertipe int).
//
//   - amount <= 0 → JANGAN panggil gw; span tetap dibuat dan ditandai error; kembalikan ErrInvalidAmount.
//   - gw dipanggil dengan ctx yang membawa span "payment.charge" (supaya span di dalam gw menjadi anaknya).
//   - gw error → span.RecordError(err) DAN span.SetStatus(codes.Error, err.Error()); kembalikan err.
//   - Sukses → status dibiarkan Unset.
//   - Span selalu di-End.
func Charge(ctx context.Context, tr trace.Tracer, amount int, gw func(ctx context.Context) error) error {
	// TODO: implementasikan
	return nil
}

// TraceMiddleware membuat span server untuk setiap request:
//
//   - Parent diambil dari header request lewat prop.Extract (HeaderCarrier). Tanpa header
//     yang valid, span menjadi root.
//   - Kind Server. Nama awal = r.Method (mis. "GET").
//   - Handler berikutnya menerima request yang ctx-nya membawa span ini.
//   - Setelah next selesai, baca Pattern dari request yang DITERUSKAN ke next (ServeMux
//     mengisinya). Jika tidak kosong: buang awalan method ("GET /orders/{id}" → "/orders/{id}"),
//     ganti nama span jadi r.Method + " " + route, dan set atribut "http.route" = route.
//   - Atribut: "http.request.method" (string), "url.path" (string),
//     "http.response.status_code" (int; default 200 bila handler tidak memanggil WriteHeader).
//   - Status codes.Error bila status >= 500 (4xx BUKAN error untuk span server).
func TraceMiddleware(tr trace.Tracer, prop propagation.TextMapPropagator, next http.Handler) http.Handler {
	// TODO: implementasikan
	return nil
}

// Transport adalah http.RoundTripper yang membuat span client untuk setiap request
// keluar dan menyuntikkan konteks trace ke header.
type Transport struct {
	Base       http.RoundTripper // nil → http.DefaultTransport
	Tracer     trace.Tracer
	Propagator propagation.TextMapPropagator
}

// RoundTrip mengimplementasikan http.RoundTripper:
//
//   - Span kind Client, nama = req.Method, parent = span di req.Context().
//   - Atribut: "http.request.method", "server.address" (req.URL.Hostname()), dan
//     "http.response.status_code" (int) bila ada response.
//   - Header trace disuntikkan ke SALINAN request (req.Clone); request asli milik
//     pemanggil TIDAK boleh diubah (aturan http.RoundTripper).
//   - Error dari Base → RecordError + SetStatus(codes.Error, err.Error()), kembalikan error.
//   - Status >= 400 → SetStatus(codes.Error, ...) (untuk span client, 4xx juga error).
//   - Span di-End sebelum RoundTrip kembali.
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	// TODO: implementasikan
	return nil, nil
}

// TraceHandler membungkus Inner dan menambahkan atribut "trace_id" dan "span_id"
// (hex) ke setiap record bila ctx membawa SpanContext yang valid. Tanpa span,
// record diteruskan apa adanya. Logger turunan (With/WithGroup) harus tetap
// menambahkan atribut ini; Enabled mengikuti Inner.
type TraceHandler struct {
	Inner slog.Handler
}

// Enabled mengimplementasikan slog.Handler.
func (h TraceHandler) Enabled(ctx context.Context, l slog.Level) bool {
	// TODO: implementasikan
	return false
}

// Handle mengimplementasikan slog.Handler.
func (h TraceHandler) Handle(ctx context.Context, r slog.Record) error {
	// TODO: implementasikan
	return nil
}

// WithAttrs mengimplementasikan slog.Handler.
func (h TraceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	// TODO: implementasikan
	return h
}

// WithGroup mengimplementasikan slog.Handler.
func (h TraceHandler) WithGroup(name string) slog.Handler {
	// TODO: implementasikan
	return h
}

// Package grpcerrlab berisi latihan untuk topik "Status Code, Deadline & Metadata".
//
// File pendukung.go berisi tipe pesan, codec JSON, dan ServiceDesc/client yang biasanya
// di-generate oleh protoc. Jangan ubah file itu.
package grpcerrlab

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
)

// ===== Pemanasan 1 =====

// HTTPStatus memetakan status code gRPC ke HTTP status (pemetaan grpc-gateway):
//
//	OK 200, Canceled 499, Unknown 500, InvalidArgument 400, DeadlineExceeded 504,
//	NotFound 404, AlreadyExists 409, PermissionDenied 403, ResourceExhausted 429,
//	FailedPrecondition 400, Aborted 409, OutOfRange 400, Unimplemented 501,
//	Internal 500, Unavailable 503, DataLoss 500, Unauthenticated 401.
//
// Code lain yang tidak dikenal → 500.
func HTTPStatus(c codes.Code) int {
	// TODO: implementasikan
	return 0
}

// ===== Pemanasan 2 =====

// CodeOf mengembalikan status code untuk err apa pun:
//
//   - nil → codes.OK
//   - error status gRPC (termasuk yang dibungkus fmt.Errorf("...: %w", st)) → code-nya
//   - context.DeadlineExceeded / context.Canceled (termasuk yang dibungkus) → DeadlineExceeded / Canceled
//   - selain itu → codes.Unknown
func CodeOf(err error) codes.Code {
	// TODO: implementasikan
	return 0
}

// ===== Soal 1 =====

// Error domain milik aplikasi (lapisan service/repository), bebas dari gRPC.
var (
	ErrNotFound     = errors.New("tidak ditemukan")
	ErrInvalidInput = errors.New("input tidak valid")
	ErrConflict     = errors.New("sudah ada")
	ErrForbidden    = errors.New("tidak diizinkan")
)

// ToStatus mengubah error domain menjadi error status gRPC di batas handler.
//
//   - nil → nil
//   - sudah berupa error status gRPC (termasuk yang dibungkus dengan %w) → kembalikan err apa adanya
//   - errors.Is ErrNotFound → NotFound, ErrInvalidInput → InvalidArgument,
//     ErrConflict → AlreadyExists, ErrForbidden → PermissionDenied;
//     message = err.Error() (pesan lengkap termasuk konteks pembungkus)
//   - errors.Is context.DeadlineExceeded → DeadlineExceeded, context.Canceled → Canceled
//   - selain itu → Internal dengan message persis "internal error" (JANGAN bocorkan detail)
func ToStatus(err error) error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// Budget membuat context untuk memanggil service lain dengan menyisakan waktu "reserve"
// bagi pekerjaan setelah panggilan itu (mis. menulis respons, fallback).
//
//   - ctx punya deadline: sisa = deadline - now - reserve.
//     sisa <= 0 → kembalikan (nil, nil, error status DeadlineExceeded) TANPA membuat context.
//     sisa > 0  → context.WithTimeout(ctx, sisa).
//   - ctx tanpa deadline: context.WithTimeout(ctx, fallback).
//
// Pemanggil wajib memanggil cancel yang dikembalikan.
func Budget(ctx context.Context, reserve, fallback time.Duration) (context.Context, context.CancelFunc, error) {
	// TODO: implementasikan
	return nil, nil, nil
}

// ===== Soal 3 =====

// Frontend mengimplementasikan FrontendServer dan memanggil Backend.
type Frontend struct {
	Backend *BackendClient
}

// Get memanggil Backend.Lookup dengan key yang sama dan mengembalikan nilainya.
//
//   - Key kosong → InvalidArgument, Backend TIDAK dipanggil.
//   - Deadline klien harus ikut sampai ke Backend: pakai ctx yang diterima (jangan context.Background()).
//   - Metadata "x-request-id" dari request masuk diteruskan ke metadata keluar (jika ada).
//   - Error Backend: NotFound, DeadlineExceeded, Canceled, Unavailable diteruskan apa adanya
//     (code + message). Code lain dari Backend → Internal dengan message "backend gagal".
func (f *Frontend) Get(ctx context.Context, req *GetRequest) (*GetReply, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 4 =====

// Meta mengimplementasikan MetaServer.
type Meta struct{}

// Ping:
//
//   - Baca metadata masuk "x-client" (tidak ada → "anon").
//   - Kirim HEADER "x-server: lab" (grpc.SetHeader atau grpc.SendHeader).
//   - Kirim TRAILER "x-echo-client: <nilai x-client>" (grpc.SetTrailer), juga saat gagal.
//   - req.Fail → kembalikan status FailedPrecondition "diminta gagal".
//   - Selain itu balas PingReply{Message: "pong"}.
func (Meta) Ping(ctx context.Context, req *PingRequest) (*PingReply, error) {
	// TODO: implementasikan
	return nil, nil
}

// PingWithMeta (client) memanggil "/lab.Meta/Ping" dengan metadata keluar "x-client: <client>",
// lalu mengembalikan nilai header "x-server" dan trailer "x-echo-client" (string kosong jika
// tidak ada) beserta error RPC. Trailer harus tetap dikembalikan walaupun RPC gagal.
func PingWithMeta(ctx context.Context, cc grpc.ClientConnInterface, client string, fail bool) (server, echo string, err error) {
	// TODO: implementasikan
	return "", "", nil
}

// ===== Soal 5 =====

// RetryPolicy mirip retryPolicy di service config gRPC (tanpa jitter supaya deterministik).
type RetryPolicy struct {
	MaxAttempts    int           // total percobaan, termasuk yang pertama (< 1 dianggap 1)
	InitialBackoff time.Duration // jeda sebelum percobaan ke-2
	MaxBackoff     time.Duration // batas atas jeda
	Multiplier     float64       // jeda berikutnya = jeda sebelumnya × Multiplier
}

// Retry menjalankan call sampai berhasil atau menyerah.
//
//   - idempotent == false → call tepat sekali, apa pun hasilnya.
//   - idempotent == true  → ulangi HANYA jika CodeOf(err) adalah Unavailable, ResourceExhausted,
//     atau Aborted, maksimal p.MaxAttempts percobaan. Error lain langsung dikembalikan.
//   - Jeda ke-n (n mulai 1) = min(InitialBackoff × Multiplier^(n-1), MaxBackoff).
//   - Jika ctx selesai saat menunggu jeda (atau sebelum percobaan), berhenti dan kembalikan
//     error status dari context (DeadlineExceeded atau Canceled).
//   - Kehabisan percobaan → kembalikan error dari percobaan terakhir.
func Retry(ctx context.Context, p RetryPolicy, idempotent bool, call func(context.Context) error) error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 6 =====

// Ticker mengimplementasikan TickerServer.
type Ticker struct{}

// Watch mengirim Tick{N: 1}, Tick{N: 2}, ... setiap IntervalMs milidetik (tick pertama
// SETELAH satu interval). IntervalMs <= 0 → InvalidArgument.
// Berhenti segera saat context stream selesai (klien cancel atau deadline lewat), dan
// kembalikan error status dari context (Canceled / DeadlineExceeded).
func (Ticker) Watch(req *WatchRequest, stream grpc.ServerStreamingServer[Tick]) error {
	// TODO: implementasikan
	return nil
}

// Package grpclab berisi latihan untuk topik "gRPC: Unary, Streaming & Interceptor".
//
// File pendukung.go berisi tipe pesan, codec JSON, dan service Calculator yang biasanya
// di-generate oleh protoc. Jangan ubah file itu; cukup baca untuk memahami bentuknya.
package grpclab

import (
	"context"
	"errors"

	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"
)

// ===== Pemanasan 1 =====

// EncodeFrame membungkus satu pesan dengan prefix 5 byte gRPC:
// 1 byte compressed flag (0 = tidak dikompresi) + 4 byte panjang pesan (big-endian uint32).
//
//	EncodeFrame([]byte("hi")) → [0 0 0 0 2 'h' 'i']
func EncodeFrame(msg []byte) []byte {
	// TODO: implementasikan
	return nil
}

// ===== Pemanasan 2 =====

// ErrBadFrame dikembalikan DecodeFrames untuk data yang rusak.
var ErrBadFrame = errors.New("frame gRPC rusak")

// DecodeFrames memecah b (gabungan beberapa frame) menjadi daftar pesan.
//
//   - b kosong → nil, nil.
//   - Header kurang dari 5 byte, panjang melebihi sisa data, atau flag bukan 0/1
//     → nil dan error yang dibungkus dari ErrBadFrame (errors.Is harus true).
//   - Pesan berukuran 0 sah dan menghasilkan slice kosong (bukan dilewati).
func DecodeFrames(b []byte) ([][]byte, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 1 =====

// Dial membuat *grpc.ClientConn ke server yang mendengarkan di lis (bufconn, tanpa jaringan).
//
//   - Pakai grpc.NewClient (BUKAN grpc.Dial yang deprecated) dengan target "passthrough:///bufnet".
//   - Koneksi lewat lis.DialContext (grpc.WithContextDialer), tanpa TLS (insecure).
//   - Semua panggilan memakai codec JSON: default call option grpc.CallContentSubtype(CodecName).
//   - opts tambahan dari pemanggil (mis. interceptor) ikut dipasang.
func Dial(lis *bufconn.Listener, opts ...grpc.DialOption) (*grpc.ClientConn, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 2 =====

// GreeterServer adalah interface service berikut:
//
//	service Greeter { rpc SayHello(HelloRequest) returns (HelloReply); }
type GreeterServer interface {
	SayHello(context.Context, *HelloRequest) (*HelloReply, error)
}

// Greeter mengimplementasikan GreeterServer.
type Greeter struct{}

// SayHello membalas "Halo, <name>!". Nama kosong → "Halo, teman!".
func (Greeter) SayHello(ctx context.Context, req *HelloRequest) (*HelloReply, error) {
	// TODO: implementasikan
	return nil, nil
}

// GreeterServiceDesc mengembalikan ServiceDesc untuk service "lab.Greeter" yang biasanya
// di-generate: ServiceName "lab.Greeter", HandlerType (*GreeterServer)(nil), satu MethodDesc
// "SayHello" yang handler-nya men-decode HelloRequest, lalu memanggil SayHello LEWAT
// interceptor bila interceptor != nil (FullMethod "/lab.Greeter/SayHello").
func GreeterServiceDesc() grpc.ServiceDesc {
	// TODO: implementasikan
	return grpc.ServiceDesc{}
}

// SayHello adalah sisi client: panggil "/lab.Greeter/SayHello" lewat cc.Invoke dan kembalikan
// HelloReply.Message.
func SayHello(ctx context.Context, cc grpc.ClientConnInterface, name string) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// ===== Soal 3 =====

// Calculator mengimplementasikan CalculatorServer (lihat pendukung.go).
type Calculator struct{}

// Range (server streaming) mengirim Number untuk setiap nilai From..To (inklusif), berurutan.
// From > To → tidak mengirim apa pun. Berhenti dan kembalikan error jika Send gagal
// atau context stream sudah selesai (klien membatalkan).
func (Calculator) Range(req *RangeRequest, stream grpc.ServerStreamingServer[Number]) error {
	// TODO: implementasikan
	return nil
}

// CollectRange (client) memanggil Range dan mengumpulkan semua nilai sampai stream selesai (io.EOF).
// Error selain io.EOF dikembalikan apa adanya.
func CollectRange(ctx context.Context, c *CalculatorClient, from, to int64) ([]int64, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 4 =====

// Sum (client streaming) menerima Number sampai klien selesai mengirim (io.EOF),
// lalu membalas sekali dengan SumReply{Total, Count} lewat SendAndClose.
func (Calculator) Sum(stream grpc.ClientStreamingServer[Number, SumReply]) error {
	// TODO: implementasikan
	return nil
}

// RunningTotal (bidi streaming): untuk SETIAP Number yang diterima, langsung kirim balik
// total kumulatif sejauh ini. Selesai (return nil) ketika klien menutup pengiriman (io.EOF).
func (Calculator) RunningTotal(stream grpc.BidiStreamingServer[Number, Number]) error {
	// TODO: implementasikan
	return nil
}

// SumAll (client) mengirim semua nums lewat Sum, lalu mengembalikan balasan server.
func SumAll(ctx context.Context, c *CalculatorClient, nums []int64) (*SumReply, error) {
	// TODO: implementasikan
	return nil, nil
}

// RunningTotals (client) mengirim nums lewat RunningTotal dan mengumpulkan semua balasan.
// Kirim dan terima harus berjalan BERSAMAAN (goroutine pengirim + loop penerima),
// karena server membalas sambil klien masih mengirim.
func RunningTotals(ctx context.Context, c *CalculatorClient, nums []int64) ([]int64, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 5 =====

// RecoveryUnary mengubah panic di handler menjadi error status codes.Internal dengan
// pesan "panic: <nilai panic>" (format "panic: %v"). Server tidak boleh crash.
func RecoveryUnary() grpc.UnaryServerInterceptor {
	// TODO: implementasikan
	return nil
}

// AuthUnary menolak request yang metadata "authorization"-nya bukan tepat "Bearer <token>"
// dengan status codes.Unauthenticated (handler TIDAK dipanggil). Method yang diawali
// "/grpc.health.v1.Health/" selalu diloloskan tanpa cek.
func AuthUnary(token string) grpc.UnaryServerInterceptor {
	// TODO: implementasikan
	return nil
}

// BearerToken adalah interceptor CLIENT yang menambahkan metadata
// "authorization: Bearer <token>" ke setiap panggilan unary.
func BearerToken(token string) grpc.UnaryClientInterceptor {
	// TODO: implementasikan
	return nil
}

// ===== Soal 6 =====

// AuthStream adalah versi stream dari AuthUnary (aturan yang sama, termasuk pengecualian health).
func AuthStream(token string) grpc.StreamServerInterceptor {
	// TODO: implementasikan
	return nil
}

// CountingStream membungkus ServerStream untuk menghitung pesan yang BERHASIL diterima
// (RecvMsg tanpa error) dan dikirim (SendMsg tanpa error). Setelah handler selesai,
// panggil report(info.FullMethod, recv, sent) tepat sekali, lalu kembalikan error handler.
func CountingStream(report func(method string, recv, sent int)) grpc.StreamServerInterceptor {
	// TODO: implementasikan
	return nil
}

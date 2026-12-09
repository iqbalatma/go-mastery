package wslab

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

// websocketGUID adalah konstanta "ajaib" dari RFC 6455 bagian 1.3.
const websocketGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// ===== Pemanasan 1 =====

// ComputeAccept menghitung nilai header Sec-WebSocket-Accept dari
// Sec-WebSocket-Key: base64(SHA-1(key + websocketGUID)).
//
//	ComputeAccept("dGhlIHNhbXBsZSBub25jZQ==") == "s3pPLMBiTxaQ9kYGzzhZRbK+xOo="
func ComputeAccept(key string) string {
	// TODO: implementasikan
	return ""
}

// ===== Pemanasan 2 =====

// UpperEcho adalah handler WebSocket (pakai github.com/coder/websocket):
// terima koneksi, lalu untuk setiap pesan teks balas dengan versi HURUF BESAR,
// dan untuk pesan biner balas dengan isi yang sama persis (tetap biner).
// Berhenti (return) saat Read mengembalikan error, misalnya client menutup koneksi.
func UpperEcho(w http.ResponseWriter, r *http.Request) {
	// TODO: implementasikan
}

// ===== Soal 1 =====

var (
	ErrMethod     = errors.New("wslab: method harus GET")
	ErrNotUpgrade = errors.New("wslab: bukan request upgrade websocket")
	ErrVersion    = errors.New("wslab: Sec-WebSocket-Version harus 13")
	ErrKey        = errors.New("wslab: Sec-WebSocket-Key tidak valid")
)

// ValidateHandshake memeriksa request handshake WebSocket dari client dan,
// jika valid, mengembalikan nilai Sec-WebSocket-Accept untuk response 101.
// Urutan pengecekan dan error yang dikembalikan dijelaskan di latihan.md.
func ValidateHandshake(r *http.Request) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// ===== Soal 2 & 3 =====

// Opcode adalah 4 bit jenis frame.
type Opcode byte

const (
	OpContinuation Opcode = 0x0
	OpText         Opcode = 0x1
	OpBinary       Opcode = 0x2
	OpClose        Opcode = 0x8
	OpPing         Opcode = 0x9
	OpPong         Opcode = 0xA
)

// Frame adalah satu frame WebSocket. Payload selalu berisi data ASLI (tidak
// ter-mask). Jika Masked, payload di wire di-XOR dengan MaskKey.
type Frame struct {
	Fin     bool
	Opcode  Opcode
	Masked  bool
	MaskKey [4]byte
	Payload []byte
}

var (
	ErrProtocol    = errors.New("wslab: pelanggaran protokol")
	ErrTooLarge    = errors.New("wslab: payload terlalu besar")
	ErrInvalidUTF8 = errors.New("wslab: pesan teks bukan UTF-8 valid")
)

// EncodeFrame menyusun f menjadi byte wire format RFC 6455 bagian 5.2,
// memakai panjang payload sependek mungkin (7, 7+16, atau 7+64 bit).
// Tidak boleh mengubah f.Payload milik pemanggil.
func EncodeFrame(f Frame) []byte {
	// TODO: implementasikan
	return nil
}

// DecodeFrame membaca TEPAT satu frame dari r dan mengembalikan Frame dengan
// payload yang sudah di-unmask. Lihat latihan.md untuk daftar error
// (io.EOF, io.ErrUnexpectedEOF, ErrProtocol, ErrTooLarge).
func DecodeFrame(r io.Reader, maxPayload int64) (Frame, error) {
	// TODO: implementasikan
	return Frame{}, nil
}

// ===== Soal 4 =====

// Message adalah satu pesan data utuh (gabungan satu atau beberapa frame).
type Message struct {
	Opcode Opcode // OpText atau OpBinary
	Data   []byte
}

// Assemble menggabungkan urutan frame (yang mungkin terfragmentasi dan
// diselingi control frame) menjadi pesan-pesan utuh. Control frame dilewati.
// Error: ErrProtocol untuk urutan fragmen yang salah, io.ErrUnexpectedEOF jika
// frame habis di tengah pesan, ErrInvalidUTF8 untuk pesan teks yang bukan
// UTF-8. Saat error, kembalikan nil dan error-nya.
func Assemble(frames []Frame) ([]Message, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 5 =====

// Request adalah pesan JSON dari client ke RPCHandler.
type Request struct {
	ID     int    `json:"id"`
	Method string `json:"method"`
	Params []int  `json:"params"`
}

// Response adalah balasan JSON dari RPCHandler.
type Response struct {
	ID     int    `json:"id"`
	Result int    `json:"result"`
	Error  string `json:"error,omitempty"`
}

// RPCHandler mengembalikan handler WebSocket JSON-RPC mini:
//   - Origin lintas domain hanya diizinkan untuk pola di allowedOrigins.
//   - Batas ukuran pesan masuk 1024 byte.
//   - Setiap Request dibalas satu Response dengan ID yang sama:
//     "sum" → jumlah Params, "max" → nilai terbesar (Params kosong → Error),
//     method lain → Error tidak kosong.
func RPCHandler(allowedOrigins []string) http.HandlerFunc {
	// TODO: implementasikan
	return nil
}

// ===== Soal 6 =====

// Heartbeat mengirim ping ke peer setiap interval dan menunggu pong paling
// lama timeout. Jika ctx selesai, kembalikan ctx.Err(). Jika ping gagal
// (peer tidak menjawab), tutup koneksi (CloseNow) dan kembalikan error yang
// membungkus error ping.
//
// Ingat: Ping di coder/websocket hanya selesai jika ada goroutine lain yang
// sedang membaca koneksi (Read/Reader/CloseRead).
func Heartbeat(ctx context.Context, c *websocket.Conn, interval, timeout time.Duration) error {
	// TODO: implementasikan
	return nil
}

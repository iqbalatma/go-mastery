package sselab

import (
	"context"
	"io"
	"net/http"
	"time"
)

// Event adalah satu event Server-Sent Events.
//   - ID:    nilai field "id" (boleh kosong).
//   - Event: nama event dari field "event". Saat parsing, kosong berarti "message".
//   - Data:  isi event; boleh berisi beberapa baris (dipisah "\n").
type Event struct {
	ID    string `json:"id"`
	Event string `json:"event,omitempty"`
	Data  string `json:"data"`
}

// ===== Pemanasan 1 =====

// FormatSSE mengubah e menjadi teks wire format SSE, diakhiri satu baris kosong.
// Urutan baris: "id: ..." (jika ID tidak kosong), "event: ..." (jika Event tidak
// kosong), lalu satu baris "data: ..." untuk SETIAP baris di Data.
//
//	FormatSSE(Event{ID: "7", Data: "a\nb"}) == "id: 7\ndata: a\ndata: b\n\n"
func FormatSSE(e Event) string {
	// TODO: implementasikan
	return ""
}

// ===== Pemanasan 2 =====

// LastEventID membaca posisi terakhir yang sudah diterima client.
// Ambil dari header "Last-Event-ID"; jika header kosong, dari query
// "lastEventId". Nilai harus bilangan bulat >= 0; selain itu (kosong, bukan
// angka, negatif) kembalikan 0.
func LastEventID(r *http.Request) int {
	// TODO: implementasikan
	return 0
}

// ===== Soal 1 =====

// ParseSSE membaca stream SSE dari r dan memanggil emit untuk setiap event
// yang lengkap (diakhiri baris kosong), sesuai aturan di latihan.md:
// komentar ":", "field: value" (satu spasi setelah ':' dibuang), data
// multi-baris, ID yang "menempel" ke event berikutnya, event tanpa data tidak
// dikirim, dan event terakhir tanpa baris kosong dibuang.
// Kembalikan nil saat EOF, atau error baca selain EOF.
func ParseSSE(r io.Reader, emit func(Event)) error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// SSEHandler mengalirkan event dari log sebagai text/event-stream.
// Kirim dulu semua event setelah LastEventID(r), lalu tunggu dan kirim event
// baru begitu di-Append, sampai client memutus koneksi (r.Context() selesai).
// Wajib: header Content-Type "text/event-stream" dan Cache-Control "no-cache",
// serta Flush setelah setiap kiriman.
func SSEHandler(log *EventLog) http.HandlerFunc {
	// TODO: implementasikan
	return nil
}

// ===== Soal 3 =====

// LongPollHandler melayani GET ?after=N (tanpa after berarti 0).
//   - after bukan bilangan bulat >= 0 → 400.
//   - Ada event dengan ID > N → 200, Content-Type application/json, body
//     array JSON []Event.
//   - Belum ada → tunggu sampai ada event baru (lalu balas 200 seperti di
//     atas), atau sampai timeout (balas 204 tanpa body), atau sampai client
//     memutus koneksi (langsung return).
func LongPollHandler(log *EventLog, timeout time.Duration) http.HandlerFunc {
	// TODO: implementasikan
	return nil
}

// ===== Soal 4 =====

// PollLoop adalah client long polling. Ulangi GET baseURL+"?after=N":
//   - 200: decode []Event, panggil handle untuk tiap event berurutan, lalu
//     N = ID event terakhir.
//   - 204: langsung poll lagi dengan N yang sama.
//   - status lain: kembalikan error (sebutkan status kodenya).
//
// Jika ctx selesai, kembalikan ctx.Err(). Mulai dari N = after.
func PollLoop(ctx context.Context, client *http.Client, baseURL string, after int, handle func(Event)) error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 5 =====

// Follow adalah client SSE yang tahan putus, seperti EventSource di browser.
// Buka GET url dengan header Accept "text/event-stream" dan (jika lastID tidak
// kosong) header "Last-Event-ID: lastID". Baca event dengan ParseSSE, panggil
// handle untuk setiap event, dan ingat ID terakhir yang diterima.
//   - Stream berakhir (EOF / koneksi putus): tunggu retry, lalu sambung lagi
//     dengan Last-Event-ID terbaru.
//   - Status 204: server menyuruh berhenti → kembalikan nil.
//   - Status lain selain 200: kembalikan error.
//   - ctx selesai: kembalikan ctx.Err().
func Follow(ctx context.Context, client *http.Client, url, lastID string, retry time.Duration, handle func(Event)) error {
	// TODO: implementasikan
	return nil
}

// Package streaminglab berisi latihan untuk topik "Streaming & Server-Sent Events".
//
// Semua test memakai httptest (server lokal 127.0.0.1 port acak atau ResponseRecorder),
// tanpa jaringan luar. Untuk flush, pakai http.NewResponseController(w).Flush():
// cara ini juga bekerja ketika w dibungkus middleware yang menyediakan Unwrap().
package streaminglab

import (
	"io"
	"iter"
	"net/http"
	"time"
)

// Event adalah satu pesan Server-Sent Events.
type Event struct {
	ID    string // field "id:"; kosong → tidak ditulis
	Event string // field "event:" (nama event); kosong → tidak ditulis
	Data  string // field "data:"; boleh berisi banyak baris
	Retry int    // field "retry:" dalam milidetik; <= 0 → tidak ditulis
}

// FormatSSE mengubah ev menjadi teks wire format SSE.
//
// Urutan field: id, event, retry, lalu data. Setiap field ditulis "nama: nilai\n".
//
//   - Data dipecah per baris ("\r\n", "\r", dan "\n" semuanya dianggap pemisah baris);
//     setiap baris menjadi satu "data: <baris>\n". Data kosong tetap menghasilkan "data: \n".
//   - Karakter "\r" dan "\n" di ID dan Event DIBUANG (cegah injeksi field).
//   - Diakhiri satu baris kosong ("\n") sebagai penutup event.
//
// Contoh: Event{ID: "7", Event: "harga", Data: "a\nb"} →
//
//	"id: 7\nevent: harga\ndata: a\ndata: b\n\n"
func FormatSSE(ev Event) string {
	// TODO: implementasikan
	return ""
}

// StreamLines menulis setiap elemen lines diikuti "\n" ke w, dan MEM-FLUSH setelah
// setiap baris supaya client menerimanya saat itu juga.
//
// Kembalikan error pertama dari Write atau Flush (misalnya http.ErrNotSupported jika
// w tidak bisa di-flush). lines kosong → tidak menulis apa pun, kembalikan nil.
func StreamLines(w http.ResponseWriter, lines []string) error {
	// TODO: implementasikan
	return nil
}

// SSEHandler mengalirkan setiap Event dari events ke client sebagai SSE.
//
//   - Header: "Content-Type: text/event-stream" dan "Cache-Control: no-cache".
//   - Header langsung di-flush sebelum menunggu event pertama, supaya client tahu
//     stream sudah terbuka.
//   - Setiap event ditulis dengan FormatSSE lalu di-flush.
//   - Jika heartbeat > 0, kirim komentar ": ping\n\n" (lalu flush) setiap kali
//     heartbeat berlalu.
//   - Handler selesai (return) ketika events ditutup ATAU client disconnect
//     (r.Context() selesai), atau ketika Write/Flush gagal.
func SSEHandler(events <-chan Event, heartbeat time.Duration) http.Handler {
	// TODO: implementasikan
	return http.NotFoundHandler()
}

// ReadSSE membaca stream SSE dari r dan memanggil fn untuk setiap event yang lengkap.
//
// Aturan parsing (versi sederhana dari spesifikasi HTML):
//   - Baca per baris (akhiran "\n" atau "\r\n").
//   - Baris kosong → kirim event yang sedang dikumpulkan ke fn, lalu mulai event baru.
//     Jika belum ada satu pun baris "data", event TIDAK dikirim (tapi tetap di-reset).
//   - Baris diawali ":" adalah komentar → abaikan.
//   - "nama: nilai" atau "nama:nilai": satu spasi setelah ":" (jika ada) dibuang.
//     Baris tanpa ":" berarti nama = seluruh baris, nilai = "".
//   - data  → tambahkan nilai ke Data; beberapa baris data digabung dengan "\n".
//   - event → Event, id → ID.
//   - retry → Retry, hanya jika nilainya bilangan bulat >= 0; selain itu abaikan.
//   - Nama field lain diabaikan. Event yang belum ditutup baris kosong saat EOF dibuang.
//
// Jika fn mengembalikan false, berhenti dan kembalikan nil.
// Kembalikan error baca dari r (selain EOF).
func ReadSSE(r io.Reader, fn func(Event) bool) error {
	// TODO: implementasikan
	return nil
}

// NDJSONHandler mengalirkan setiap item dari items sebagai NDJSON (satu nilai JSON per baris).
//
//   - Header "Content-Type: application/x-ndjson".
//   - Setiap item di-encode ke JSON diikuti "\n", lalu di-flush.
//   - Berhenti (keluar dari loop range, sehingga iterator berhenti) jika client
//     disconnect (cek r.Context() sebelum menulis setiap item) atau encode/tulis/flush gagal.
func NDJSONHandler(items iter.Seq[any]) http.Handler {
	// TODO: implementasikan
	return http.NotFoundHandler()
}

// UploadResult adalah body JSON response UploadHandler.
type UploadResult struct {
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"` // hex huruf kecil
}

// UploadHandler menerima body request berukuran besar SECARA STREAMING (tanpa
// menampung seluruhnya di memori) dan menjawab dengan UploadResult dalam JSON.
//
//   - Batasi body dengan http.MaxBytesReader(w, r.Body, maxBytes).
//   - Hitung jumlah byte dan SHA-256 sambil membaca (io.Copy ke hash).
//   - Body melebihi maxBytes → 413 Request Entity Too Large.
//   - Error baca lain → 400 Bad Request.
//   - Sukses → 200, "Content-Type: application/json", body UploadResult.
func UploadHandler(maxBytes int64) http.Handler {
	// TODO: implementasikan
	return http.NotFoundHandler()
}

// TickerHandler mengirim n event SSE "data: <i>\n\n" (i = 1..n) dengan jeda interval
// di antara event, dan dirancang untuk tetap jalan di server yang punya WriteTimeout pendek.
//
//   - Header "Content-Type: text/event-stream".
//   - SEBELUM setiap penulisan event, perpanjang write deadline menjadi
//     time.Now().Add(perWrite) lewat http.ResponseController.SetWriteDeadline.
//     Jika SetWriteDeadline gagal (misalnya http.ErrNotSupported), tetap lanjut.
//   - Flush setelah setiap event.
//   - Tunggu interval di antara event (bukan setelah event terakhir); berhenti jika
//     client disconnect selama menunggu.
func TickerHandler(n int, interval, perWrite time.Duration) http.Handler {
	// TODO: implementasikan
	return http.NotFoundHandler()
}

// Package httptestlab berisi latihan untuk topik "Testing Handler dengan httptest".
//
// Di topik ini kamu menulis HELPER TEST: fungsi-fungsi kecil yang membuat test handler
// dan test client lebih ringkas dan lebih ketat. Semua berbasis net/http/httptest,
// tanpa library assertion pihak ketiga dan tanpa jaringan luar.
package httptestlab

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// DoRequest membuat request ke h (tanpa server sungguhan) dan mengembalikan recorder-nya.
//
// method kosong → GET. body boleh nil. target boleh path saja ("/users?id=1").
func DoRequest(h http.Handler, method, target string, body io.Reader) *httptest.ResponseRecorder {
	// TODO: implementasikan
	return nil
}

// DecodeJSON men-decode body rec ke v dengan KETAT:
//
//   - Header Content-Type harus diawali "application/json"; jika tidak → error.
//   - Field yang tidak dikenal di v → error (DisallowUnknownFields).
//   - Ada data lain setelah nilai JSON pertama (misalnya `{"a":1}{"b":2}`) → error.
//     Whitespace/newline di akhir boleh.
func DecodeJSON(rec *httptest.ResponseRecorder, v any) error {
	// TODO: implementasikan
	return nil
}

// JSONEqual melaporkan apakah a dan b adalah JSON yang SETARA secara makna:
// urutan key object dan whitespace diabaikan, angka dibandingkan nilainya (1 == 1.0),
// urutan elemen array tetap penting.
//
// Jika salah satu bukan JSON valid (termasuk ada data sisa setelah nilai pertama),
// kembalikan false dan error.
func JSONEqual(a, b []byte) (bool, error) {
	// TODO: implementasikan
	return false, nil
}

// Case adalah satu baris tabel test untuk RunTable.
type Case struct {
	Name       string
	Method     string            // kosong → GET
	Target     string            // path + query, misalnya "/users/42?verbose=1"
	Body       string            // body request (boleh kosong)
	PathValues map[string]string // dipasang dengan req.SetPathValue (handler membaca r.PathValue)
	WantStatus int               // 0 → tidak dicek
	WantBody   string            // substring yang harus ada di body; "" → tidak dicek
	WantHeader map[string]string // setiap header harus sama persis
}

// RunTable menjalankan setiap Case terhadap h memakai httptest.NewRequest + NewRecorder.
//
//   - Panggil t.Helper() supaya lokasi error menunjuk ke pemanggil.
//   - Setiap ketidaksesuaian dilaporkan dengan t.Errorf (BUKAN Fatal, supaya semua kasus
//     tetap diperiksa), dan pesannya WAJIB memuat Case.Name.
//   - Kasus yang lolos tidak boleh menghasilkan pesan apa pun.
func RunTable(t testing.TB, h http.Handler, cases []Case) {
	// TODO: implementasikan
}

// CheckGolden membandingkan got dengan isi file golden di path.
//
//   - update == true → tulis got ke path (buat direktori induk bila perlu), kembalikan nil.
//   - File tidak ada → kembalikan error yang membungkus fs.ErrNotExist (pakai %w).
//   - Isi sama persis → nil.
//   - Berbeda → error yang memuat nomor baris pertama yang berbeda dengan format
//     "baris N" (N mulai dari 1), beserta isi baris itu di got dan di golden.
func CheckGolden(path string, got []byte, update bool) error {
	// TODO: implementasikan
	return nil
}

// FakeUpstream adalah server palsu untuk menguji kode CLIENT HTTP.
//
// Buat dengan NewFakeUpstream; server ditutup otomatis lewat t.Cleanup.
// Aman dipakai banyak goroutine sekaligus (test dijalankan dengan -race).
type FakeUpstream struct {
	// TODO: tambahkan field yang kamu butuhkan
}

// NewFakeUpstream menjalankan httptest.Server baru dan mendaftarkan penutupannya
// ke t.Cleanup. Path yang belum didaftarkan lewat Reply dijawab 404.
func NewFakeUpstream(t testing.TB) *FakeUpstream {
	// TODO: implementasikan
	return nil
}

// URL mengembalikan base URL server, misalnya "http://127.0.0.1:54321".
func (f *FakeUpstream) URL() string {
	// TODO: implementasikan
	return ""
}

// Reply membuat setiap request yang cocok dengan pattern (sintaks http.ServeMux,
// misalnya "GET /users/{id}") dijawab dengan status dan body tersebut.
// Memanggil Reply lagi dengan pattern yang SAMA mengganti jawabannya (tidak panic).
func (f *FakeUpstream) Reply(pattern string, status int, body string) {
	// TODO: implementasikan
}

// Calls mengembalikan berapa kali pattern sudah dipanggil.
func (f *FakeUpstream) Calls(pattern string) int {
	// TODO: implementasikan
	return 0
}

// ChunkRecorder adalah ResponseRecorder yang juga mencatat isi body per Flush,
// untuk menguji handler streaming.
type ChunkRecorder struct {
	*httptest.ResponseRecorder
	Chunks []string // body yang ditulis sejak Flush sebelumnya, satu elemen per Flush
	// TODO: tambahkan field yang kamu butuhkan
}

// NewChunkRecorder membuat ChunkRecorder siap pakai.
func NewChunkRecorder() *ChunkRecorder {
	// TODO: implementasikan
	return nil
}

// Flush mencatat body yang ditulis sejak Flush sebelumnya sebagai satu chunk
// (lewati jika kosong), lalu meneruskan Flush ke ResponseRecorder (rec.Flushed = true).
// Harus bekerja lewat http.NewResponseController(w).Flush().
func (c *ChunkRecorder) Flush() {
	// TODO: implementasikan
}

// BlockingHandler mengembalikan handler yang TIDAK PERNAH menjawab sampai request-nya
// dibatalkan (r.Context() selesai), dan channel yang ditutup saat pembatalan pertama
// terdeteksi. Dipakai untuk membuktikan bahwa timeout/cancel di sisi client benar-benar
// sampai ke server. Handler boleh menerima banyak request; channel hanya ditutup sekali.
func BlockingHandler() (http.Handler, <-chan struct{}) {
	// TODO: implementasikan
	return http.NotFoundHandler(), nil
}

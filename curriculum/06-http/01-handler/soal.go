// Package handlerlab berisi latihan untuk topik "Handler, ServeMux & Pattern Routing Go 1.22+".
//
// Semua test memakai httptest (ResponseRecorder atau server lokal), tanpa jaringan luar.
// Untuk Soal 4 dan 5, jangan pakai http.ServeMux: tujuannya membangun pencocokan
// pattern sendiri supaya kamu paham apa yang dilakukan ServeMux di dalam.
package handlerlab

import (
	"net/http"
	"sync"
)

// Hello adalah http.HandlerFunc yang membalas "Halo, <nama>!" dengan nama diambil dari
// query string ?nama=. Jika nama kosong atau tidak ada, pakai "dunia".
// Content-Type response harus "text/plain; charset=utf-8".
func Hello(w http.ResponseWriter, r *http.Request) {
	// TODO: implementasikan
}

// NewMux membuat *http.ServeMux dengan dua route:
//
//	GET /ping        → body "pong"
//	GET /users/{id}  → body "user <id>"
//
// Method lain ke path yang terdaftar harus otomatis 405, path lain 404.
func NewMux() *http.ServeMux {
	// TODO: implementasikan
	return http.NewServeMux()
}

// WriteJSON menulis v sebagai JSON dengan status code status.
//
//   - Content-Type: application/json (header harus di-set SEBELUM WriteHeader).
//   - Encode dulu ke memori. Jika encode gagal, tulis status 500 dengan body
//     {"error":"internal server error"} dan kembalikan error encode-nya.
//   - Body boleh diakhiri newline.
func WriteJSON(w http.ResponseWriter, status int, v any) error {
	// TODO: implementasikan
	return nil
}

// HitCounter adalah http.Handler yang menghitung jumlah request per path (r.URL.Path)
// dan membalas "<path>: <hitungan>", misalnya "/a: 2".
//
// Zero value harus siap pakai, dan ServeHTTP akan dipanggil dari banyak goroutine
// sekaligus (satu goroutine per request), jadi state harus dilindungi.
type HitCounter struct {
	mu   sync.Mutex
	hits map[string]int
}

// ServeHTTP menambah hitungan path lalu membalas "<path>: <hitungan setelah ditambah>".
func (c *HitCounter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// TODO: implementasikan
}

// Hits mengembalikan jumlah request yang sudah diterima untuk path.
func (c *HitCounter) Hits(path string) int {
	// TODO: implementasikan
	return 0
}

// Item adalah resource untuk NewItemAPI.
type Item struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// NewItemAPI mengembalikan handler REST in-memory (pakai http.ServeMux Go 1.22+):
//
//	GET    /items       → 200, JSON array semua item terurut ID ([] jika kosong)
//	POST   /items       → body {"name":"..."}; 201 + JSON item baru + header Location: /items/<id>
//	                      JSON rusak atau name kosong → 400
//	GET    /items/{id}  → 200 + JSON item; id bukan angka → 400; tidak ada → 404
//	DELETE /items/{id}  → 204; id bukan angka → 400; tidak ada → 404
//
// ID dimulai dari 1 dan naik terus (tidak dipakai ulang). Method lain → 405 (otomatis
// oleh ServeMux). Handler dipanggil bersamaan dari banyak goroutine.
func NewItemAPI() http.Handler {
	// TODO: implementasikan
	return http.NotFoundHandler()
}

// MatchPattern mencocokkan path dengan pattern sederhana gaya ServeMux.
//
//   - Pattern dan path dipisah per "/". Jumlah segmen harus sama, kecuali ada {nama...}.
//   - Segmen literal harus sama persis.
//   - {nama} cocok dengan tepat satu segmen yang tidak kosong.
//   - {nama...} hanya boleh di segmen terakhir, cocok dengan sisa path (boleh kosong):
//     "/files/{p...}" cocok dengan "/files/a/b" (p="a/b") dan "/files/" (p=""), tapi
//     tidak dengan "/files".
//
// Jika cocok, kembalikan map wildcard (non-nil, kosong bila tanpa wildcard) dan true.
// Jika tidak cocok, kembalikan nil, false.
func MatchPattern(pattern, path string) (map[string]string, bool) {
	// TODO: implementasikan
	return nil, false
}

// Router adalah mini-router buatan sendiri. Zero value siap pakai dan ServeHTTP aman
// dipanggil bersamaan. Lihat latihan.md (Soal 5) untuk aturan lengkapnya:
// presedensi (literal > {x} > {x...}, lalu method spesifik > method kosong),
// GET juga melayani HEAD, 404 bila tidak ada path yang cocok, 405 + header Allow
// bila path cocok tapi method tidak, dan r.SetPathValue untuk setiap wildcard.
type Router struct {
	// TODO: tambahkan field yang kamu perlukan
}

// Handle mendaftarkan h untuk method dan pattern. method "" berarti semua method.
func (rt *Router) Handle(method, pattern string, h http.Handler) {
	// TODO: implementasikan
}

// ServeHTTP memilih route yang paling cocok lalu memanggil handler-nya.
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// TODO: implementasikan
}

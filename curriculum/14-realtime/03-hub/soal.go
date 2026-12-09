package hublab

import (
	"context"
	"net/http"
	"time"
)

// Client mewakili satu koneksi di mata hub: identitas dan antrean pesan
// keluar (buffered). Hanya SATU goroutine writer yang membaca dari Send.
// Tipe ini sudah jadi; kamu tidak perlu mengubahnya.
type Client struct {
	ID   string
	Send chan []byte
}

// NewClient membuat Client dengan antrean berkapasitas buf.
func NewClient(id string, buf int) *Client {
	return &Client{ID: id, Send: make(chan []byte, buf)}
}

// ===== Pemanasan 1 =====

// TrySend mencoba mengirim msg ke ch TANPA menunggu. Kembalikan true jika
// terkirim, false jika buffer ch penuh.
func TrySend(ch chan<- []byte, msg []byte) bool {
	// TODO: implementasikan
	return false
}

// ===== Pemanasan 2 =====

// BroadcastAll mengirim msg ke setiap channel di clients tanpa menunggu
// (pakai TrySend). Kembalikan ID client yang pesannya TERBUANG karena buffer
// penuh, terurut menaik. Jika tidak ada yang terbuang, slice kosong (boleh nil).
func BroadcastAll(clients map[string]chan []byte, msg []byte) []string {
	// TODO: implementasikan
	return nil
}

// ===== Soal 1, 2, 3 =====

// Policy menentukan apa yang dilakukan hub saat antrean client penuh.
type Policy int

const (
	// DropMessage: buang pesan untuk client itu saja; client tetap terdaftar.
	DropMessage Policy = iota
	// DropClient: client dianggap terlalu lambat; keluarkan dari hub dan
	// tutup channel Send-nya.
	DropClient
)

// Hub menyimpan daftar client dan menyebarkan pesan ke semuanya.
// State hub hanya boleh disentuh oleh goroutine Run (atau dilindungi mutex).
type Hub struct {
	// TODO: tambahkan field yang dibutuhkan
}

// NewHub membuat hub dengan kebijakan policy. Hub baru bekerja setelah
// Run dijalankan (biasanya di goroutine sendiri).
func NewHub(policy Policy) *Hub {
	// TODO: implementasikan
	return nil
}

// Run menjalankan loop hub sampai ctx selesai. Saat berhenti, semua client
// yang masih terdaftar dikeluarkan dan channel Send-nya ditutup.
func (h *Hub) Run(ctx context.Context) {
	// TODO: implementasikan
}

// Register mendaftarkan c. Kembali setelah hub memprosesnya. Jika hub sudah
// berhenti, jangan menunggu: langsung tutup c.Send.
func (h *Hub) Register(c *Client) {
	// TODO: implementasikan
}

// Unregister mengeluarkan c dan menutup c.Send (hanya jika c memang terdaftar;
// tidak boleh menutup dua kali). Kembali setelah hub memprosesnya. Tidak boleh
// menunggu jika hub sudah berhenti.
func (h *Hub) Unregister(c *Client) {
	// TODO: implementasikan
}

// Broadcast mengirim msg ke semua client tanpa pernah menunggu client yang
// lambat, menerapkan Policy untuk client yang antreannya penuh. Kembalikan
// jumlah client yang menerima msg. Setelah hub berhenti: 0, tanpa menunggu.
func (h *Hub) Broadcast(msg []byte) int {
	// TODO: implementasikan
	return 0
}

// Count mengembalikan jumlah client terdaftar (0 setelah hub berhenti).
func (h *Hub) Count() int {
	// TODO: implementasikan
	return 0
}

// ===== Soal 4 =====

// Rooms mengelompokkan client per room/topic. Zero value siap dipakai dan
// aman dipanggil dari banyak goroutine. Rooms TIDAK memiliki client: ia tidak
// pernah menutup channel Send.
type Rooms struct {
	// TODO: tambahkan field yang dibutuhkan
}

// Join memasukkan c ke room (idempoten).
func (r *Rooms) Join(room string, c *Client) {
	// TODO: implementasikan
}

// Leave mengeluarkan c dari room. Room yang menjadi kosong dihapus.
func (r *Rooms) Leave(room string, c *Client) {
	// TODO: implementasikan
}

// LeaveAll mengeluarkan c dari semua room (dipanggil saat client disconnect).
func (r *Rooms) LeaveAll(c *Client) {
	// TODO: implementasikan
}

// Publish mengirim msg ke semua anggota room tanpa menunggu (pesan dibuang
// untuk anggota yang antreannya penuh). Kembalikan jumlah yang menerima.
func (r *Rooms) Publish(room string, msg []byte) int {
	// TODO: implementasikan
	return 0
}

// Members mengembalikan jumlah anggota room.
func (r *Rooms) Members(room string) int {
	// TODO: implementasikan
	return 0
}

// RoomCount mengembalikan jumlah room yang punya anggota.
func (r *Rooms) RoomCount() int {
	// TODO: implementasikan
	return 0
}

// ===== Soal 5 =====

// WritePump adalah satu-satunya writer untuk satu koneksi: ambil pesan dari
// send satu per satu dan tulis dengan write, masing-masing dengan context
// ber-timeout `timeout` (turunan ctx).
//   - send ditutup → kembalikan nil.
//   - write error → kembalikan error itu (jangan menulis lagi).
//   - ctx selesai → kembalikan ctx.Err().
func WritePump(ctx context.Context, send <-chan []byte, write func(context.Context, []byte) error, timeout time.Duration) error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 6 =====

// ServeWS menghubungkan koneksi WebSocket (github.com/coder/websocket) ke hub:
// Accept, daftarkan Client (buffer 16), jalankan WritePump di goroutine
// sendiri, dan broadcast setiap pesan yang dibaca dari koneksi. Saat client
// putus: Unregister. Saat Send ditutup oleh hub (shutdown / client lambat):
// tutup koneksi dengan websocket.StatusGoingAway.
func ServeWS(h *Hub) http.HandlerFunc {
	// TODO: implementasikan
	return nil
}

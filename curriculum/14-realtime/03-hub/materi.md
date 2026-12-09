# Hub & Broadcast dengan Backpressure

Satu koneksi WebSocket itu mudah. Seribu koneksi yang semuanya harus menerima pesan yang sama, di mana sebagian ada di Wi-Fi kafe yang lemot, sebagian sudah putus tanpa pamit, dan server harus bisa di-deploy ulang tanpa drama, adalah persoalan yang berbeda. Di sinilah pola **hub** dipakai: satu komponen yang mencatat siapa saja yang terhubung dan menyebarkan pesan ke mereka.

Kebanyakan bug realtime di production bukan bug protokol, melainkan bug **hub**: broadcast yang macet karena satu client lambat, `panic: send on closed channel`, goroutine yang bocor setiap kali client putus, memori yang naik karena room kosong tidak pernah dihapus, dan server yang menggantung saat shutdown.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan kenapa broadcast tidak boleh menunggu client yang lambat.
- **(Dasar)** Memakai `select` dengan `default` untuk mengirim tanpa menunggu.
- **(Dasar)** Membuat hub sederhana (join, leave, broadcast) yang aman untuk banyak goroutine.
- Mendesain hub dengan satu goroutine pemilik state, atau dengan mutex, dan tahu trade-off-nya.
- Menerapkan pola satu goroutine writer per koneksi dengan antrean (buffered channel) per client.
- Memilih kebijakan backpressure: buang pesan, putuskan client lambat, atau gabungkan pesan.
- Mengelola room/topic, membersihkan state saat disconnect, dan melakukan graceful shutdown.
- Menjelaskan cara menskalakan hub ke banyak instance dengan pub/sub (Redis/NATS).
- Menguji hub tanpa jaringan (client palsu) dan dengan `coder/websocket` di `httptest`.

> **Cara membaca topik ini:** mulai dari **🌱 Dasar**, kerjakan dua soal **Pemanasan**, lalu lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: grup WhatsApp dan kurir

Bayangkan kamu admin grup yang meneruskan pengumuman ke 100 anggota. Kamu punya 100 kurir, satu per anggota. Setiap kurir membawa **tas** yang muat beberapa surat.

- Kamu (hub) tidak mengantar surat sendiri. Kamu hanya **memasukkan surat ke tas** setiap kurir, lalu lanjut ke pengumuman berikutnya.
- Setiap kurir (goroutine writer) mengantar surat dari tasnya ke anggotanya, satu per satu.
- Kalau satu anggota tinggal di pelosok dan kurirnya lambat, tasnya lama-lama **penuh**. Kamu tidak boleh berdiri menunggu tas itu kosong, karena 99 anggota lain juga menunggu pengumuman. Kamu harus memutuskan: **buang surat** untuk anggota itu, atau **keluarkan** dia dari grup.

Itulah seluruh isi topik ini:

| Analogi | Di kode |
|---|---|
| admin grup | **hub** |
| anggota | **client** (satu koneksi WebSocket/SSE) |
| tas kurir | **antrean per client**: `chan []byte` dengan buffer |
| kurir | **goroutine writer** per koneksi |
| tas penuh | **backpressure**: penerima lebih lambat dari pengirim |

### Masalahnya: satu client lambat menahan semua

Kirim ke channel **menunggu** kalau buffer-nya penuh. Program ini menunjukkan broadcast naif yang macet karena satu client tidak membaca, lalu versi yang tidak menunggu:

```go
package main

import (
	"fmt"
	"sync/atomic"
	"time"
)

func main() {
	// andi selalu membaca antreannya; budi tidak pernah (koneksinya lambat).
	var diterimaAndi atomic.Int32
	andi, budi := make(chan string, 2), make(chan string, 2)
	go func() {
		for range andi {
			diterimaAndi.Add(1)
		}
	}()

	// Versi naif: kirim dengan blocking.
	go func() {
		for i := 1; i <= 5; i++ {
			andi <- fmt.Sprint("pesan ", i)
			budi <- fmt.Sprint("pesan ", i) // macet saat antrean budi penuh
		}
	}()
	time.Sleep(200 * time.Millisecond)
	fmt.Println("naif: andi menerima", diterimaAndi.Load(), "dari 5 pesan")

	// Versi non-blocking: select + default, dengan antrean baru.
	andi2, budi2 := make(chan string, 10), make(chan string, 2)
	dibuang := 0
	for i := 1; i <= 5; i++ {
		for _, ch := range []chan string{andi2, budi2} {
			select {
			case ch <- fmt.Sprint("pesan ", i):
			default:
				dibuang++ // antrean penuh: buang pesan untuk client ini saja
			}
		}
	}
	fmt.Println("non-blocking: andi", len(andi2), "pesan, budi", len(budi2), "pesan, dibuang", dibuang)
}
```

Output:

```
naif: andi menerima 3 dari 5 pesan
non-blocking: andi 5 pesan, budi 2 pesan, dibuang 3
```

Pada versi naif, andi yang sehat ikut menjadi korban: ia hanya menerima 3 pesan karena broadcaster tertahan di antrean budi. Pada versi non-blocking, andi menerima semuanya dan hanya budi yang kehilangan pesan.

`select` dengan `default` adalah alat utamanya: kalau tidak ada `case` yang bisa jalan **sekarang**, `default` langsung dijalankan.

```go
select {
case ch <- msg: // terkirim
default:        // antrean penuh, jangan menunggu
}
```

### Hub sederhana dengan mutex

Hub minimal: map berisi antrean setiap client, dilindungi `sync.Mutex` karena dipakai banyak goroutine (setiap koneksi punya goroutine sendiri).

```go
type Hub struct {
	mu      sync.Mutex
	clients map[string]chan string
}

func (h *Hub) Join(id string) <-chan string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients == nil {
		h.clients = map[string]chan string{}
	}
	ch := make(chan string, 8) // antrean per client
	h.clients[id] = ch
	return ch
}

func (h *Hub) Leave(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ch, ok := h.clients[id]; ok {
		delete(h.clients, id)
		close(ch) // beri tahu writer client ini untuk berhenti
	}
}

func (h *Hub) Broadcast(msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ch := range h.clients {
		select {
		case ch <- msg:
		default: // antrean penuh: jangan menunggu
		}
	}
}

func main() {
	var h Hub
	andi := h.Join("andi")
	budi := h.Join("budi")
	h.Broadcast("selamat datang")
	h.Leave("budi")
	h.Broadcast("budi sudah pergi")
	h.Leave("andi")

	for m := range andi {
		fmt.Println("andi:", m)
	}
	for m := range budi {
		fmt.Println("budi:", m)
	}
}
```

Output:

```
andi: selamat datang
andi: budi sudah pergi
budi: selamat datang
```

Perhatikan tiga hal:

1. `Broadcast` tidak pernah menunggu, jadi aman dilakukan sambil memegang lock.
2. `Leave` **menutup** channel client. `for m := range ch` di sisi writer berhenti dengan sendirinya setelah pesan yang tersisa habis.
3. Yang menutup channel adalah **hub**, pemilik channel itu, dan dilakukan di dalam lock yang sama dengan `Broadcast`. Jadi tidak mungkin ada pengiriman ke channel yang sudah ditutup.

### Di mana koneksinya?

Di aplikasi sungguhan, setiap koneksi WebSocket punya dua goroutine:

```
           ┌─────────────── goroutine handler (pembaca) ───────────────┐
browser ──►│ for { msg := conn.Read(); hub.Broadcast(msg) }             │
           └────────────────────────────────────────────────────────────┘
           ┌─────────────── goroutine writer ──────────────────────────┐
browser ◄──│ for msg := range client.Send { conn.Write(msg) }           │
           └────────────────────────────────────────────────────────────┘
```

Hub hanya menyentuh `client.Send`. Ia tidak pernah memanggil `conn.Write` sendiri, sehingga jaringan yang lambat tidak pernah menahan hub.

### Istilah yang perlu dikenal

| Istilah | Arti |
|---|---|
| **Hub** | Komponen pusat yang mencatat client dan menyebarkan pesan. |
| **Fan-out / broadcast** | Satu pesan dikirim ke banyak penerima. |
| **Register / unregister** | Mendaftarkan dan mengeluarkan client dari hub. |
| **Send channel** | Antrean pesan keluar per client (`chan []byte` dengan buffer). |
| **Write pump / read pump** | Goroutine yang menulis ke koneksi (dari antrean) dan goroutine yang membaca dari koneksi. |
| **Backpressure** | Tekanan balik saat penerima lebih lambat dari pengirim; harus ditangani dengan kebijakan yang jelas. |
| **Slow consumer** | Client yang tidak sanggup mengikuti laju pesan. |
| **Drop** | Membuang pesan (untuk satu client) atau membuang client (memutusnya). |
| **Room / topic / channel** | Kelompok client yang berlangganan pesan yang sama (misalnya satu ruang chat). |
| **Owner goroutine** | Satu goroutine yang menjadi satu-satunya pemegang state, dan goroutine lain berkomunikasi dengannya lewat channel. |
| **Graceful shutdown** | Mematikan server dengan rapi: berhenti menerima koneksi baru, memberi tahu client, membersihkan goroutine. |
| **Pub/Sub** | Sistem pesan (Redis, NATS) untuk menyebarkan pesan antar instance server. |

### Cek pemahaman

**1.** Kenapa `Broadcast` tidak boleh memakai `ch <- msg` biasa tanpa `select`?

<details><summary>Jawaban</summary>

Kalau antrean salah satu client penuh (client lambat atau koneksinya macet), `ch <- msg` menunggu tanpa batas. Selama itu broadcast tertahan, sehingga semua client lain ikut tidak menerima pesan, dan kalau `Broadcast` memegang lock, `Join`/`Leave` juga ikut macet.

</details>

**2.** Siapa yang seharusnya menutup channel `Send` milik client, hub atau goroutine writer?

<details><summary>Jawaban</summary>

Hub, karena hub yang **mengirim** ke channel itu. Aturan Go: yang menutup channel adalah pengirim. Kalau writer (penerima) yang menutup, hub bisa mengirim ke channel yang sudah tertutup dan memicu `panic: send on closed channel`.

</details>

**3.** Apa yang terjadi kalau `Leave` dipanggil dua kali untuk client yang sama pada hub di atas?

<details><summary>Jawaban</summary>

Aman. Pemanggilan kedua tidak menemukan `id` di map (`ok == false`), jadi tidak ada `close` kedua. Tanpa pengecekan itu, `close` dua kali akan panic (`close of closed channel`).

</details>

**4.** Kenapa hub tidak memanggil `conn.Write` langsung untuk setiap client?

<details><summary>Jawaban</summary>

Karena `conn.Write` bisa lambat (jaringan client lemot, buffer TCP penuh). Hub yang menulis langsung akan menunggu client paling lambat. Dengan antrean per client dan satu goroutine writer per koneksi, hub hanya memasukkan pesan ke antrean (cepat, tanpa menunggu), dan kelambatan satu koneksi hanya dirasakan koneksi itu sendiri.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

## 1. Anatomi sistem broadcast

```
                       ┌──────────────── Hub ────────────────┐
 conn A ─read pump──►  │ clients: {A, B, C}                  │
 conn B ─read pump──►  │ Broadcast(msg):                     │
 conn C ─read pump──►  │   for c := range clients {          │
                       │     select { case c.Send <- msg:    │
                       │              default: <kebijakan> } │
                       │   }                                 │
                       └───┬──────────────┬──────────────┬───┘
                           ▼              ▼              ▼
                     A.Send [■■□□]  B.Send [■■■■]  C.Send [□□□□]
                           │              │ penuh!       │
                     write pump     write pump     write pump
                           ▼              ▼              ▼
                        conn A        conn B          conn C
```

Tiga aturan desain yang membuat sistem ini sehat:

1. **State hub (daftar client, room) punya satu pemilik yang jelas**: satu goroutine, atau satu mutex.
2. **Setiap koneksi punya tepat satu writer.** Hanya write pump yang memanggil `conn.Write`.
3. **Hub tidak pernah menunggu.** Semua pengiriman ke antrean bersifat non-blocking, dan antrean penuh ditangani dengan kebijakan eksplisit.

---

## 2. Pemilik state: satu goroutine atau mutex?

### 2.1 Gaya "satu goroutine pemilik" (klasik)

Contoh chat di `gorilla/websocket` mempopulerkan gaya ini:

```go
type Hub struct {
	clients    map[*Client]bool
	register   chan *Client
	unregister chan *Client
	broadcast  chan []byte
}

func (h *Hub) Run() {
	for {
		select {
		case c := <-h.register:
			h.clients[c] = true
		case c := <-h.unregister:
			if h.clients[c] {
				delete(h.clients, c)
				close(c.Send)
			}
		case msg := <-h.broadcast:
			for c := range h.clients {
				select {
				case c.Send <- msg:
				default:
					delete(h.clients, c) // client lambat: putus
					close(c.Send)
				}
			}
		}
	}
}
```

Kelebihan: `clients` hanya disentuh satu goroutine, jadi tidak ada lock dan tidak ada data race. `close(c.Send)` dan `c.Send <- msg` terjadi di goroutine yang sama, sehingga *send on closed channel* mustahil terjadi.

Kekurangan yang sering terlupa:

- **Tidak bisa mengembalikan hasil.** `h.register <- c` tidak memberi tahu kapan pendaftaran selesai, dan tidak ada cara bersih untuk bertanya "berapa client sekarang?".
- **Urutan antar channel tidak dijamin** bila channel-nya buffered. `select` memilih acak di antara case yang siap. Kalau `register` dan `broadcast` sama-sama punya isi, broadcast bisa diproses sebelum register yang dikirim lebih dulu.
- **Tidak ada jalan keluar.** `Run` di atas tidak pernah berhenti, dan pengirim ke `h.register` setelah hub mati akan menunggu selamanya.

### 2.2 Variasi: kirim fungsi ke goroutine pemilik

Satu channel berisi **fungsi** menyelesaikan ketiga masalah itu: urutan terjaga (satu channel), hasil bisa dikembalikan lewat closure, dan ada jalan keluar saat hub berhenti.

```go
type Hub struct {
	ops     chan func()
	done    chan struct{} // ditutup saat Run selesai
	clients map[*Client]bool
}

func (h *Hub) Run(ctx context.Context) {
	defer close(h.done)
	for {
		select {
		case op := <-h.ops:
			op() // dijalankan di goroutine hub
		case <-ctx.Done():
			for c := range h.clients {
				close(c.Send) // writer semua client akan berhenti
			}
			clear(h.clients)
			return
		}
	}
}

// do menjalankan f di goroutine hub dan menunggu selesai.
// Mengembalikan false bila hub sudah berhenti.
func (h *Hub) do(f func()) bool {
	done := make(chan struct{})
	select {
	case h.ops <- func() { f(); close(done) }:
		<-done
		return true
	case <-h.done:
		return false
	}
}

func (h *Hub) Count() int {
	n := 0
	h.do(func() { n = len(h.clients) })
	return n
}
```

Method yang dipanggil setelah hub berhenti tidak menggantung: cabang `<-h.done` langsung terpilih. Ini pola yang dipakai solusi Soal 1–3.

### 2.3 Gaya mutex

```go
type Hub struct {
	mu      sync.Mutex
	clients map[*Client]bool
}

func (h *Hub) Broadcast(msg []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c.Send <- msg:
		default:
		}
	}
}
```

Lebih pendek, mudah dibaca, dan cepat. Syarat mutlaknya: **tidak ada operasi yang bisa menunggu di dalam lock**. Tidak boleh ada `c.Send <- msg` tanpa `default`, `conn.Write`, panggilan jaringan, atau callback ke kode lain yang mungkin mengambil lock yang sama.

| | Satu goroutine pemilik | Mutex |
|---|---|---|
| Data race | mustahil (hanya satu goroutine) | tergantung disiplin lock |
| Kode | lebih panjang (channel, Run, shutdown) | pendek |
| Throughput | semua operasi antre di satu goroutine | bisa sedikit lebih tinggi, tapi tetap satu lock |
| Shutdown | alami (`ctx.Done()` di loop) | perlu flag `closed` di bawah lock |
| Kapan dipilih | banyak state yang saling terkait, butuh event loop (timer, presence) | hub sederhana, operasi pendek |

Keduanya benar. Yang salah adalah **campuran**: sebagian state diubah lewat channel, sebagian lagi diakses langsung dari goroutine lain tanpa lock.

Untuk hub sangat besar (ratusan ribu client), satu lock atau satu goroutine bisa menjadi bottleneck. Solusinya **sharding**: N hub kecil, client dibagi berdasarkan hash ID, dan broadcast dikirim ke semua shard secara paralel.

---

## 3. Satu writer per koneksi

### 3.1 Kenapa satu writer?

- Di beberapa library (misalnya `gorilla/websocket`), `Write` dari dua goroutine sekaligus **tidak aman** dan bisa merusak frame. `coder/websocket` menyerialisasi `Write`, tapi tetap ada masalah kedua.
- **Kelambatan harus terisolasi.** Kalau hub atau handler lain menulis langsung ke koneksi, koneksi yang lambat menahan mereka. Dengan satu writer yang membaca antrean, hanya writer itu yang menunggu.
- **Urutan terjaga.** Satu antrean, satu writer: pesan keluar dengan urutan yang sama seperti masuk.

### 3.2 Write pump

```go
func WritePump(ctx context.Context, send <-chan []byte,
	write func(context.Context, []byte) error, timeout time.Duration) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msg, ok := <-send:
			if !ok {
				return nil // hub menutup antrean: selesai dengan normal
			}
			wctx, cancel := context.WithTimeout(ctx, timeout)
			err := write(wctx, msg)
			cancel()
			if err != nil {
				return err // koneksi rusak atau terlalu lambat
			}
		}
	}
}
```

Parameter `write` berupa fungsi (bukan `*websocket.Conn`) supaya pump bisa diuji tanpa jaringan dengan fake, dan bisa dipakai untuk SSE juga.

**Timeout per write itu wajib.** Antrean yang penuh menangani client yang lambat *membaca dari antrean*. Tapi client yang TCP-nya macet membuat `Write` sendiri tertahan. Tanpa timeout, writer tergantung selamanya, antrean penuh, dan (dengan kebijakan DropClient) client baru dikeluarkan setelah antreannya penuh. Dengan timeout, write yang macet gagal dalam hitungan detik, dan koneksi ditutup.

Optimasi umum: setelah menerima satu pesan, ambil juga semua pesan yang sudah mengantre (`len(send)`) dan kirim sekaligus (misalnya digabung dalam array JSON). Ini mengurangi jumlah frame saat beban tinggi.

### 3.3 Read pump dan siklus hidup koneksi

```go
func ServeWS(h *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()             // (4) koneksi pasti ditutup

		c := NewClient(r.RemoteAddr, 16)
		h.Register(c)
		defer h.Unregister(c)             // (3) keluar dari hub → Send ditutup → writer berhenti

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()                    // (2) hentikan writer bila masih jalan
		go func() {
			err := WritePump(ctx, c.Send, func(ctx context.Context, b []byte) error {
				return conn.Write(ctx, websocket.MessageText, b)
			}, 5*time.Second)
			if err == nil { // Send ditutup hub: shutdown atau client lambat
				conn.Close(websocket.StatusGoingAway, "server shutdown atau client terlalu lambat")
			} else {
				conn.CloseNow()
			}
		}()

		for {                             // (1) read pump di goroutine handler
			_, msg, err := conn.Read(ctx)
			if err != nil {
				return
			}
			h.Broadcast(msg)
		}
	}
}
```

Alur saat client menutup tab: `Read` error → handler return → `defer` berjalan terbalik: `cancel()`, `Unregister` (Send ditutup), `CloseNow`. Writer melihat `Send` tertutup atau `ctx` batal, lalu keluar. Tidak ada goroutine yang tertinggal.

Alur saat hub mengeluarkan client lambat: hub menutup `Send` → writer mendapat `ok == false` → `Close(1001)` → `Read` di handler error → handler return → `Unregister` (no-op, sudah dikeluarkan).

Dua arah penutupan bertemu di tempat yang sama. Itulah ciri desain siklus hidup yang benar: tidak peduli siapa yang memulai, semua sumber daya dibersihkan tepat sekali.

---

## 4. Backpressure: kebijakan saat antrean penuh

Antrean per client (`make(chan []byte, N)`) menyerap lonjakan sementara. Tapi kalau client **terus-menerus** lebih lambat dari laju pesan, antrean akan penuh, dan kamu harus memilih:

| Kebijakan | Cara | Cocok untuk | Risiko |
|---|---|---|---|
| **Drop message** | `select { case ch <- m: default: }` | data yang cepat basi: harga, posisi, metrik | client melewatkan pesan tanpa tahu |
| **Drop client** | keluarkan dari hub, tutup `Send`, tutup koneksi | chat, notifikasi (pesan tidak boleh hilang diam-diam) | client lambat putus-sambung; harus bisa resume |
| **Latest-only / coalesce** | simpan hanya nilai terbaru per key; writer mengirim snapshot | dashboard, presence, cursor kolaborasi | butuh struktur data tambahan |
| **Block dengan timeout** | `select { case ch <- m: case <-time.After(d): }` | hampir tidak pernah | satu client lambat menahan broadcast selama `d` × jumlah client lambat |
| **Antrean tanpa batas** | slice yang terus tumbuh | **jangan** | memori naik tanpa batas → OOM |

Kenapa **drop client** sering menjadi pilihan terbaik untuk data yang tidak boleh hilang? Karena ia mengubah masalah diam-diam (pesan hilang) menjadi masalah yang terlihat (koneksi putus), dan client sudah punya mekanisme untuk itu: reconnect lalu resume dari ID terakhir (`Last-Event-ID` di SSE, atau `{"type":"resume","after":120}` di protokol WebSocket-mu).

**Latest-only** contohnya untuk dashboard:

```go
type latest struct {
	mu    sync.Mutex
	val   []byte
	ready chan struct{} // kapasitas 1: sinyal "ada nilai baru"
}

func (l *latest) Set(v []byte) {
	l.mu.Lock()
	l.val = v // timpa nilai lama: client lambat hanya melewatkan nilai antara
	l.mu.Unlock()
	select {
	case l.ready <- struct{}{}:
	default: // sinyal sudah ada, tidak perlu dua
	}
}
```

Writer menunggu `ready`, lalu mengambil `val` terbaru. Client lambat tidak pernah menumpuk antrean; ia hanya menerima update lebih jarang.

### Ukuran buffer

- Buffer menyerap **burst**, bukan kelambatan permanen. Ukurannya kira-kira laju burst × durasi gangguan jaringan yang ingin ditoleransi (misalnya 50 pesan/detik × 1 detik).
- Buffer yang terlalu besar menunda deteksi client lambat dan memakan memori: 100.000 client × 256 slot × pesan 1 KB yang ditahan = puluhan GB pada kasus terburuk.
- Ingat bahwa pesan yang sama dibagikan ke banyak antrean sebagai **slice yang sama** (tidak disalin). Jangan ubah isi `[]byte` setelah di-broadcast.

**Ukur**: panjang antrean (`len(c.Send)`), jumlah pesan yang dibuang, jumlah client yang diputus karena lambat. Tanpa metrik ini kamu buta terhadap backpressure.

---

## 5. Kepemilikan channel dan panic yang klasik

Dua panic yang paling sering muncul di kode hub:

```
panic: send on closed channel
panic: close of closed channel
```

Keduanya terjadi karena **lebih dari satu pihak** merasa berhak menutup atau mengirim ke `Send`. Aturan yang mencegahnya:

1. **Hanya hub yang mengirim ke `c.Send` dan hanya hub yang menutupnya.** Writer hanya membaca.
2. Pengiriman dan penutupan terjadi di **satu goroutine** (owner) atau di bawah **lock yang sama** (mutex).
3. Penutupan **idempoten**: cek keanggotaan dulu (`if h.clients[c]`), hapus dari map, baru `close`. Pemanggilan kedua tidak menemukan client, sehingga tidak ada `close` kedua.
4. Writer **tidak pernah** menutup `Send`. Kalau writer gagal menulis, ia cukup keluar dan menutup koneksi; read pump akan error dan memanggil `Unregister`.

Jebakan halus: `Register` setelah hub berhenti. Kalau tidak ditangani, client didaftarkan ke hub yang sudah mati, dan writer-nya menunggu `Send` selamanya. Solusinya, `Register` langsung menutup `c.Send` bila hub sudah berhenti, sehingga writer langsung selesai.

---

## 6. Room dan topic

Chat jarang berupa satu ruang global. Struktur yang umum:

```go
type Rooms struct {
	mu    sync.Mutex
	rooms map[string]map[*Client]struct{} // room → anggota
}

func (r *Rooms) Leave(room string, c *Client) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.rooms[room], c)
	if len(r.rooms[room]) == 0 {
		delete(r.rooms, room) // room kosong WAJIB dihapus
	}
}
```

Hal yang perlu diperhatikan:

- **Hapus room kosong.** Tanpa ini, setiap room yang pernah dibuat (satu per percakapan, per dokumen, per order) tetap ada di map selamanya: memory leak pelan yang baru terasa setelah berminggu-minggu.
- **`LeaveAll` saat disconnect.** Iterasi semua room itu O(jumlah room). Untuk banyak room, simpan **indeks balik** `map[*Client]map[string]struct{}` supaya `LeaveAll` hanya menyentuh room milik client itu.
- **Rooms tidak memiliki client.** Room hanya mengirim ke `Send` dan tidak pernah menutupnya; yang menutup tetap hub/pemilik koneksi. Kalau room dan hub bisa sama-sama menutup, kamu kembali ke panic di bagian 5.
- **Otorisasi join.** "Boleh tidak user ini masuk room `order:123`?" harus dicek di server, bukan dipercaya dari pesan client.

---

## 7. Graceful shutdown

`http.Server.Shutdown` menutup listener dan menunggu koneksi HTTP yang aktif menjadi idle. Tapi koneksi WebSocket sudah di-hijack, sehingga `Shutdown` **tidak menunggu dan tidak menutupnya**. Kamu yang harus melakukannya:

```go
hubCtx, stopHub := context.WithCancel(context.Background())
go hub.Run(hubCtx)

srv := &http.Server{Addr: ":8080", Handler: mux}
srv.RegisterOnShutdown(stopHub) // dipanggil saat Shutdown dimulai

// ... saat menerima SIGTERM:
ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
defer cancel()
srv.Shutdown(ctx) // stopHub → semua Send ditutup → writer mengirim close 1001
```

Urutannya:

1. Berhenti menerima koneksi baru (`Shutdown` menutup listener).
2. Batalkan context hub. Hub menutup semua `Send`.
3. Setiap writer mengirim frame close **1001 Going Away** (atau **1012 Service Restart**) supaya client tahu harus reconnect, bukan menampilkan error.
4. Read pump error, handler return, dan goroutine bersih.
5. Kalau perlu menunggu semua handler selesai, lacak dengan `sync.WaitGroup` (Add di awal handler, Done di akhir) dan tunggu dengan batas waktu.

Di sisi client, ribuan koneksi yang ditutup bersamaan akan reconnect bersamaan. Tambahkan jitter acak pada jeda reconnect, dan lakukan rolling deploy supaya tidak semua instance restart sekaligus.

---

## 8. Skala horizontal: pub/sub antar instance

Hub di memori hanya mengenal client di **instance-nya sendiri**. Begitu ada dua instance di belakang load balancer, user A (di instance 1) mengirim pesan, dan user B (di instance 2) tidak menerimanya.

```
            ┌────────── instance 1 ──────────┐      ┌────────── instance 2 ──────────┐
 user A ──► │ read pump → bus.Publish("room:7")│      │                                │
            │                                  │      │                                │
            │ bus.Subscribe("room:7") → hub   │      │ bus.Subscribe("room:7") → hub  │ ──► user B
            └────────────────┬─────────────────┘      └────────────────┬───────────────┘
                             │            ┌────────────────┐           │
                             └──────────► │ Redis / NATS   │ ◄─────────┘
                                          └────────────────┘
```

Polanya: read pump **tidak** memanggil `hub.Broadcast` langsung. Ia mem-*publish* ke bus. Setiap instance berlangganan topik yang relevan, dan saat pesan datang dari bus, instance itu memanggil `Broadcast` ke client lokalnya.

Ilustrasi dengan interface (bukan kode yang dijalankan; implementasinya tergantung library Redis/NATS yang dipakai):

```go
// Bus menyembunyikan Redis Pub/Sub, NATS, dsb.
type Bus interface {
	Publish(ctx context.Context, topic string, msg []byte) error
	Subscribe(ctx context.Context, topic string) (<-chan []byte, error)
}

// Di setiap instance:
func relay(ctx context.Context, bus Bus, rooms *Rooms, topic string) error {
	ch, err := bus.Subscribe(ctx, topic)
	if err != nil {
		return err
	}
	for msg := range ch {
		rooms.Publish(topic, msg) // ke client LOKAL saja
	}
	return ctx.Err()
}

// Di read pump:
//   bus.Publish(ctx, "room:7", msg)   // bukan rooms.Publish langsung
```

Hal yang perlu dipahami:

- **Redis Pub/Sub dan NATS core bersifat at-most-once.** Instance yang sedang putus dari Redis kehilangan pesan selama itu. Kalau pesan tidak boleh hilang, simpan dulu di storage tahan lama (database, Redis Streams, NATS JetStream, Kafka) dengan ID naik, lalu publish notifikasinya. Client yang tertinggal melakukan resume dari storage.
- **Subscribe per topik vs satu topik global.** Satu topik global sederhana tapi setiap instance menerima semua pesan (boros bila room tersebar). Subscribe per room lebih efisien, tapi instance harus subscribe/unsubscribe saat room pertama kali dipakai/kosong.
- **Sticky session** tidak dibutuhkan untuk broadcast, tapi berguna kalau state per koneksi mahal dibangun ulang. Jangan menjadikannya syarat kebenaran.
- **Presence** ("siapa yang online") butuh state bersama (Redis set dengan TTL + heartbeat), karena tidak ada satu instance yang tahu semua koneksi.
- Pesan yang dikirim user juga kembali ke instance pengirim lewat bus. Kalau pengirim tidak boleh menerima pesannya sendiri, sertakan ID pengirim atau ID instance di pesan.

---

## 9. Menguji hub

### 9.1 Tanpa jaringan: client palsu

Karena hub hanya berinteraksi dengan `Client.Send`, "client palsu" cukup berupa `NewClient("a", 2)` yang channel-nya dibaca langsung oleh test:

```go
func TestDropClient(t *testing.T) {
	h := NewHub(DropClient)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.Run(ctx)

	lambat := NewClient("lambat", 1)
	h.Register(lambat)
	h.Broadcast([]byte("1")) // mengisi antrean
	h.Broadcast([]byte("2")) // penuh → dikeluarkan

	<-lambat.Send // pesan "1" yang sempat masuk
	if _, ok := <-lambat.Send; ok {
		t.Fatal("Send client lambat harus ditutup")
	}
}
```

Tips:

- Buat API hub **sinkron** (method kembali setelah diproses). Test menjadi deterministik tanpa `time.Sleep`.
- Bungkus operasi yang bisa deadlock dengan timeout (`select` + `time.After`) supaya bug tidak membuat test menggantung.
- Selalu jalankan dengan `-race`.
- Untuk logika berbasis waktu (heartbeat, coalesce per 500ms), `testing/synctest` (Go 1.25+) membuat waktu berjalan virtual.

### 9.2 Dengan jaringan: `httptest` + `coder/websocket`

```go
srv := httptest.NewServer(ServeWS(hub))
defer srv.Close()
c1, _, _ := websocket.Dial(ctx, srv.URL, nil)
c2, _, _ := websocket.Dial(ctx, srv.URL, nil)
c1.Write(ctx, websocket.MessageText, []byte("halo"))
_, got, _ := c2.Read(ctx) // "halo"
```

Jebakan:

- `Dial` kembali setelah handshake 101, **sebelum** handler sempat memanggil `Register`. Jangan langsung `Broadcast`; tunggu `hub.Count()` mencapai angka yang diharapkan (polling singkat dengan batas waktu).
- `httptest.Server.Close` menunggu semua handler selesai. Tutup koneksi client (atau hentikan hub) dulu.

---

## 10. Jebakan production

| Gejala | Penyebab | Solusi |
|---|---|---|
| Semua client berhenti menerima saat satu client lemot | Broadcast blocking / hub memanggil `conn.Write` | Antrean per client + `select default` + writer terpisah |
| `panic: send on closed channel` | `Send` ditutup oleh pihak selain pengirim, atau di luar lock | Hanya hub yang mengirim dan menutup, di satu goroutine/lock |
| `panic: close of closed channel` | Unregister dua kali, atau hub dan room sama-sama menutup | Close idempoten (cek keanggotaan dulu), satu pemilik |
| Goroutine naik terus | Writer tidak berhenti saat client putus; `Register` ke hub yang sudah mati | Close `Send` saat unregister/shutdown; `Register` setelah stop menutup `Send` |
| Memori naik pelan berminggu-minggu | Room kosong tidak dihapus; buffer antrean terlalu besar | Hapus room kosong; batasi buffer; ukur |
| Client "kadang tidak menerima pesan" | Kebijakan drop message tanpa metrik/resume | Hitung pesan yang dibuang; pakai drop client + resume untuk data penting |
| Shutdown menggantung atau client menampilkan error | Koneksi hijacked tidak diurus `Shutdown` | `RegisterOnShutdown`, close 1001/1012 |
| Pesan dari user di instance lain tidak sampai | Hub hanya lokal | Pub/sub antar instance |
| Pesan hilang saat Redis berkedip | Pub/Sub at-most-once | Storage tahan lama + resume |
| Test hub kadang gagal | API asinkron + `time.Sleep` | API sinkron, polling dengan deadline, `-race` |

---

## 11. Best practice (checklist)

- [ ] Satu pemilik state hub (goroutine atau mutex), tidak dicampur.
- [ ] Satu writer per koneksi; hub hanya menyentuh antrean.
- [ ] Antrean per client berkapasitas terbatas; kirim selalu non-blocking.
- [ ] Kebijakan backpressure eksplisit dan terdokumentasi (drop message / drop client / latest-only).
- [ ] Setiap write ke jaringan punya timeout.
- [ ] Hanya pengirim yang menutup `Send`; penutupan idempoten.
- [ ] Room kosong dihapus; `LeaveAll` saat disconnect.
- [ ] Shutdown: hentikan hub, kirim close 1001/1012, tunggu handler dengan batas waktu.
- [ ] Multi-instance: pub/sub untuk fan-out, storage tahan lama untuk pesan yang tidak boleh hilang.
- [ ] Metrik: client aktif, panjang antrean, pesan dibuang, client diputus karena lambat, laju reconnect.
- [ ] Test hub tanpa jaringan dengan client palsu, plus satu test end-to-end dengan `httptest`.

---

## Ringkasan

- **Hub** mencatat client dan menyebarkan pesan. Ia tidak pernah menunggu: setiap client punya **antrean berbatas** dan **satu goroutine writer**.
- **Pemilik state**: satu goroutine (aman dari race, shutdown alami; varian "kirim fungsi" menjaga urutan dan bisa mengembalikan hasil) atau mutex (pendek; tidak boleh ada operasi yang menunggu di dalam lock).
- **Backpressure**: `select` + `default`. Pilih kebijakan: buang pesan (data cepat basi), putus client (data penting + resume), latest-only (dashboard). Jangan antrean tanpa batas, jangan block.
- **Kepemilikan channel**: hanya hub yang mengirim dan menutup `Send`, close idempoten, writer hanya membaca. Ini mencegah *send on closed channel* dan *close of closed channel*.
- **Siklus hidup**: read pump error → Unregister → Send ditutup → writer keluar → koneksi ditutup. Hub menutup Send → writer kirim close 1001 → read pump error. Semua jalur bersih tepat sekali.
- **Room**: map room → anggota, hapus room kosong, `LeaveAll` saat disconnect.
- **Shutdown**: `Shutdown` tidak mengurus koneksi hijacked; hentikan hub sendiri dan kirim close 1001/1012.
- **Skala**: pub/sub (Redis/NATS) untuk fan-out antar instance; pub/sub biasa at-most-once, jadi pesan penting butuh storage + resume.
- **Test**: client palsu berupa channel untuk logika hub; `httptest` + `coder/websocket` untuk end-to-end; selalu `-race`.

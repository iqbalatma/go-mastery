# Interview: Hub & Broadcast dengan Backpressure

"Desain sistem chat" atau "desain notifikasi realtime untuk 1 juta user" adalah soal system design yang sangat umum. Setelah membahas protokol, interviewer hampir selalu masuk ke pertanyaan berikut: bagaimana menyebarkan pesan ke banyak koneksi, apa yang terjadi dengan client yang lambat, dan bagaimana sistem ini berjalan di banyak instance. Di interview coding Go, mereka sering meminta kamu menulis hub-nya langsung.

---

## Pertanyaan Konseptual

### Bagaimana kamu mendesain broadcast ke banyak koneksi WebSocket di satu server Go?

<details><summary>Lihat jawaban</summary>

- Sebuah **hub** memegang daftar client. State-nya dimiliki **satu goroutine** (komunikasi lewat channel) atau dilindungi **mutex**.
- Setiap client punya **antrean keluar berbatas** (`chan []byte` dengan buffer) dan **tepat satu goroutine writer** yang membaca antrean dan menulis ke koneksi dengan timeout.
- Goroutine handler menjadi **read pump**: membaca pesan dari koneksi lalu memanggil `hub.Broadcast`.
- `Broadcast` hanya memasukkan pesan ke antrean secara **non-blocking** (`select` + `default`). Antrean penuh ditangani dengan kebijakan eksplisit.
- Saat client putus: read pump error → unregister → hub menutup antrean → writer keluar → koneksi ditutup.

Inti jawabannya: **hub tidak pernah menunggu jaringan**.

</details>

### Kenapa satu client lambat bisa merusak semua client lain, dan bagaimana mencegahnya?

<details><summary>Lihat jawaban</summary>

Kalau broadcast mengirim dengan blocking (`ch <- msg` tanpa `default`, atau `conn.Write` langsung dari hub), broadcaster menunggu client paling lambat. Semua client lain tertunda, dan kalau broadcaster memegang lock, register/unregister juga macet. Ini **head-of-line blocking**.

Pencegahannya:

1. Antrean per client sehingga pengiriman ke satu client tidak menunggu client lain.
2. Pengiriman non-blocking ke antrean.
3. Kebijakan saat antrean penuh: buang pesan, putus client, atau simpan nilai terbaru saja.
4. Timeout di setiap write ke jaringan, supaya writer yang TCP-nya macet tidak menggantung selamanya.

</details>

### Apa saja kebijakan backpressure dan kapan memakai masing-masing?

<details><summary>Lihat jawaban</summary>

- **Drop message**: buang pesan untuk client itu. Cocok untuk data yang cepat basi (harga, posisi, metrik), di mana pesan berikutnya membuat pesan lama tidak relevan.
- **Drop client**: keluarkan dan putus koneksi client lambat. Cocok untuk data yang tidak boleh hilang diam-diam (chat, notifikasi), dikombinasikan dengan **reconnect + resume** dari ID terakhir. Masalah diam-diam berubah menjadi masalah yang terlihat dan bisa dipulihkan.
- **Latest-only / coalescing**: simpan hanya nilai terbaru per key; writer mengirim snapshot. Cocok untuk dashboard dan presence.
- **Block dengan timeout**: hampir tidak pernah tepat, karena biaya per client lambat ditanggung semua.
- **Antrean tanpa batas**: jangan. Memori naik tanpa batas sampai OOM.

Jawaban kuat menyebut **metrik**: panjang antrean, jumlah pesan dibuang, jumlah client yang diputus karena lambat.

</details>

### Satu goroutine pemilik state atau mutex? Apa trade-off-nya?

<details><summary>Lihat jawaban</summary>

**Satu goroutine pemilik** (register/unregister/broadcast lewat channel):

- Tidak mungkin ada data race pada state hub.
- Close dan send ke antrean terjadi di goroutine yang sama, jadi *send on closed channel* mustahil.
- Shutdown alami lewat `ctx.Done()` di loop.
- Kekurangan: lebih banyak kode; versi klasik tidak bisa mengembalikan hasil, tidak menjamin urutan antar channel yang buffered, dan bisa membuat pengirim menunggu selamanya kalau hub sudah berhenti. Varian "kirim fungsi + channel done" menyelesaikan ini.

**Mutex**:

- Kode lebih pendek dan mudah dibaca.
- Syarat: tidak ada operasi yang bisa menunggu di dalam lock (send blocking, I/O, callback).

Keduanya punya satu titik serialisasi. Untuk skala sangat besar, **sharding** (N hub berdasarkan hash ID client) mengurangi contention.

</details>

### Siapa yang boleh menutup channel antrean milik client? Kenapa?

<details><summary>Lihat jawaban</summary>

Hanya **pengirim**, yaitu hub. Aturan Go: menutup channel adalah sinyal dari pengirim ke penerima bahwa tidak ada data lagi. Kalau penerima (writer) yang menutup, hub bisa mengirim ke channel yang sudah tertutup dan panic. Kalau dua pihak (hub dan room manager) sama-sama bisa menutup, terjadi `close of closed channel`.

Penutupan harus **idempoten**: cek keanggotaan, hapus dari map, lalu tutup, semuanya di goroutine pemilik atau di bawah lock yang sama dengan pengiriman.

</details>

### Apa yang terjadi saat client menutup tab browser? Jelaskan alurnya di server.

<details><summary>Lihat jawaban</summary>

1. Browser mengirim close frame (atau koneksi TCP terputus).
2. `conn.Read` di read pump mengembalikan error.
3. Handler keluar dari loop; `defer` memanggil `hub.Unregister(c)`.
4. Hub menghapus client dan menutup `c.Send`.
5. Writer melihat channel tertutup (atau context dibatalkan) dan keluar.
6. `defer conn.CloseNow()` membebaskan koneksi.

Kalau koneksi mati **tanpa** pamit (half-open), langkah 2 tidak pernah terjadi. Karena itu dibutuhkan heartbeat ping/pong dengan timeout, atau write timeout yang akhirnya gagal.

</details>

### Bagaimana melakukan graceful shutdown untuk server WebSocket?

<details><summary>Lihat jawaban</summary>

`http.Server.Shutdown` tidak mengurus koneksi yang sudah di-hijack. Langkahnya:

1. `Shutdown` menutup listener (tidak ada koneksi baru).
2. Lewat `RegisterOnShutdown` (atau langsung), batalkan context hub.
3. Hub menutup semua antrean; setiap writer mengirim close **1001 Going Away** atau **1012 Service Restart**.
4. Read pump error, handler selesai. Tunggu dengan `WaitGroup` dan batas waktu.
5. Client reconnect ke instance lain dengan **jitter**, dan deploy dilakukan bertahap (rolling) supaya tidak terjadi reconnect storm.

</details>

### Bagaimana menskalakan hub ke beberapa instance server?

<details><summary>Lihat jawaban</summary>

Hub in-memory hanya mengenal client lokal. Untuk banyak instance:

- Read pump mem-*publish* pesan ke **bus** (Redis Pub/Sub, NATS). Setiap instance *subscribe* ke topik yang relevan dan mem-broadcast ke client lokalnya.
- Redis Pub/Sub dan NATS core bersifat **at-most-once**. Untuk pesan yang tidak boleh hilang, tulis dulu ke storage tahan lama (database, Redis Streams, JetStream, Kafka) dengan ID naik, lalu client melakukan resume dari ID terakhir setelah reconnect.
- **Presence** butuh state bersama (misalnya Redis set dengan TTL).
- Subscribe per room lebih efisien daripada satu topik global saat room tersebar di banyak instance.
- Sticky session bukan syarat kebenaran, hanya optimasi.

</details>

### Bagaimana kamu menguji hub?

<details><summary>Lihat jawaban</summary>

- **Tanpa jaringan**: client palsu cukup berupa struct dengan `Send chan []byte` yang dibaca langsung oleh test. Desain API hub **sinkron** (method kembali setelah diproses) sehingga test deterministik tanpa `time.Sleep`.
- **Writer** diuji dengan fungsi `write` palsu: urutan, error, timeout.
- **End-to-end**: `httptest.NewServer` + `websocket.Dial`. Tunggu `hub.Count()` dengan polling ber-deadline, karena `Dial` kembali sebelum handler sempat mendaftar.
- Selalu `-race`, bungkus operasi yang bisa deadlock dengan timeout, dan gunakan `testing/synctest` untuk logika waktu.

</details>

---

## Tebak Output

### Apa output program ini?

```go
ch := make(chan string, 3)
ch <- "a"
ch <- "b"
close(ch)
fmt.Println(len(ch))
for i := 0; i < 3; i++ {
	v, ok := <-ch
	fmt.Printf("%q %v\n", v, ok)
}
```

<details><summary>Lihat jawaban</summary>

```
2
"a" true
"b" true
"" false
```

Menutup channel **tidak membuang** isi buffer. Penerima tetap mendapat semua pesan yang sudah mengantre, baru setelah itu `ok == false`. Inilah alasan hub boleh menutup `Send` saat shutdown: writer tetap mengirim pesan terakhir yang sudah mengantre sebelum berhenti.

</details>

### Apakah `select` dengan `default` melindungi dari panic di sini?

```go
ch := make(chan string, 3)
close(ch)

defer func() { fmt.Println("recover:", recover()) }()
select {
case ch <- "c":
	fmt.Println("terkirim")
default:
	fmt.Println("antrean penuh, dibuang")
}
```

<details><summary>Lihat jawaban</summary>

```
recover: send on closed channel
```

Tidak. Mengirim ke channel tertutup **selalu panic**, termasuk di dalam `select` yang punya `default`. `default` hanya dipilih bila pengiriman akan *menunggu*, bukan bila channel tertutup. Satu-satunya pencegahan adalah desain: pengiriman dan penutupan dilakukan oleh pemilik yang sama, di goroutine atau lock yang sama.

</details>

### Apa yang dicetak?

```go
var nilch chan string
select {
case nilch <- "x":
	fmt.Println("terkirim")
default:
	fmt.Println("default")
}
```

<details><summary>Lihat jawaban</summary>

```
default
```

Mengirim ke channel `nil` menunggu selamanya, jadi `case` itu tidak pernah siap dan `default` dipilih. Tanpa `default`, goroutine ini akan menggantung selamanya. Ini jebakan nyata ketika `Client.Send` lupa di-`make`: broadcast non-blocking "berhasil" tapi client tidak pernah menerima apa pun, tanpa error.

</details>

---

## Live Coding

### Tulis hub dengan register, unregister, broadcast non-blocking, dan kebijakan putus client lambat.

<details><summary>Lihat jawaban</summary>

```go
type Hub struct {
	mu      sync.Mutex
	clients map[*Client]bool
	closed  bool
}

func NewHub() *Hub { return &Hub{clients: map[*Client]bool{}} }

func (h *Hub) Register(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		close(c.Send) // hub sudah berhenti: writer client ini langsung selesai
		return
	}
	h.clients[c] = true
}

func (h *Hub) Unregister(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.remove(c)
}

func (h *Hub) remove(c *Client) { // dipanggil dengan lock dipegang
	if h.clients[c] {
		delete(h.clients, c)
		close(c.Send)
	}
}

func (h *Hub) Broadcast(msg []byte) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for c := range h.clients {
		select {
		case c.Send <- msg:
			n++
		default:
			h.remove(c) // client lambat: putus, dia akan reconnect + resume
		}
	}
	return n
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for c := range h.clients {
		h.remove(c)
	}
}
```

Poin yang dinilai: tidak ada operasi blocking di dalam lock, close idempoten oleh satu pemilik, penanganan register setelah close, dan kamu bisa menjelaskan kenapa memilih mutex di sini (hub sederhana, operasi pendek) dibanding goroutine pemilik.

</details>

### Tulis writer per koneksi yang aman terhadap client lambat dan bisa diuji tanpa jaringan.

<details><summary>Lihat jawaban</summary>

```go
func WritePump(ctx context.Context, send <-chan []byte,
	write func(context.Context, []byte) error, timeout time.Duration) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msg, ok := <-send:
			if !ok {
				return nil
			}
			wctx, cancel := context.WithTimeout(ctx, timeout)
			err := write(wctx, msg)
			cancel()
			if err != nil {
				return err
			}
		}
	}
}

// Test tanpa jaringan:
func TestWritePumpTimeout(t *testing.T) {
	send := make(chan []byte, 1)
	send <- []byte("a")
	err := WritePump(context.Background(), send, func(ctx context.Context, _ []byte) error {
		<-ctx.Done() // pura-pura TCP macet
		return ctx.Err()
	}, 50*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}
```

Hal yang biasanya ditanyakan lanjut: bagaimana menggabungkan beberapa pesan yang mengantre menjadi satu frame (ambil semua `len(send)` pesan sekaligus), dan kenapa `cancel()` dipanggil langsung, bukan dengan `defer` di dalam loop (supaya timer tidak menumpuk sampai fungsi selesai).

</details>

---

## Tips Interview

**Apa yang dicari interviewer**

- Kalimat kunci: "hub tidak pernah menunggu jaringan; setiap koneksi punya antrean berbatas dan satu writer."
- Kamu menyebut **backpressure** tanpa ditanya, dan bisa memilih kebijakan berdasarkan jenis data.
- Kamu memahami **siklus hidup** koneksi dan siapa yang menutup apa.
- Kamu tahu batas hub in-memory dan cara melewatinya dengan pub/sub, termasuk semantik **at-most-once**.
- Kamu memikirkan operasional: metrik, shutdown, reconnect storm.

**Red flag yang harus dihindari**

- Broadcast dengan `conn.Write` langsung di dalam loop atau di dalam lock.
- Antrean tanpa batas ("pakai slice saja supaya tidak ada yang hilang").
- Writer yang menutup channel antrean, atau `close` tanpa pengecekan idempoten.
- Tidak tahu bahwa `http.Server.Shutdown` tidak mengurus koneksi WebSocket.
- Menganggap Redis Pub/Sub menjamin pengiriman.
- Test yang penuh `time.Sleep`.

**Cara menjelaskan dengan meyakinkan**

- Gambar diagram: read pump → hub → antrean per client → write pump → koneksi. Lalu tunjuk di mana tiap kegagalan ditangani.
- Kaitkan kebijakan dengan produk: "untuk ticker harga saya buang pesan lama; untuk chat saya putus client lambat karena client kami bisa resume dari message ID."
- Ceritakan insiden: "Satu client di jaringan seluler pernah membuat semua dashboard terlambat 30 detik. Penyebabnya broadcast yang menulis langsung ke koneksi. Setelah dipisah menjadi antrean per client dengan write timeout, masalahnya hilang, dan kami menambahkan metrik pesan yang dibuang."

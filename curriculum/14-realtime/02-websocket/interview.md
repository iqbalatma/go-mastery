# Interview: WebSocket: Handshake, Frame & Ping/Pong

Pertanyaan WebSocket di interview backend biasanya dimulai dari "jelaskan handshake-nya", lalu turun ke detail yang membedakan kandidat yang pernah mengoperasikan WebSocket di production: koneksi mati yang tidak terdeteksi, client lambat, batas ukuran pesan, dan keamanan `Origin`.

---

## Pertanyaan Konseptual

### Jelaskan alur handshake WebSocket.

<details><summary>Lihat jawaban</summary>

1. Client mengirim `GET` HTTP/1.1 dengan `Upgrade: websocket`, `Connection: Upgrade`, `Sec-WebSocket-Version: 13`, dan `Sec-WebSocket-Key` (16 byte acak, base64). Browser juga mengirim `Origin`, dan opsional `Sec-WebSocket-Protocol` (subprotocol) serta `Sec-WebSocket-Extensions` (misalnya kompresi).
2. Server memvalidasi, lalu membalas `101 Switching Protocols` dengan `Upgrade`, `Connection`, dan `Sec-WebSocket-Accept = base64(SHA-1(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))`.
3. Client memverifikasi Accept. Setelah itu koneksi TCP yang sama dipakai untuk frame WebSocket dua arah.

Poin plus: di Go, server mengambil alih koneksi lewat **Hijack**, sehingga middleware, `WriteTimeout`, dan `Shutdown` milik `net/http` tidak lagi mengurusnya.

</details>

### Untuk apa `Sec-WebSocket-Key` dan `Sec-WebSocket-Accept`? Apakah itu mekanisme keamanan?

<details><summary>Lihat jawaban</summary>

Bukan mekanisme keamanan; rumusnya publik. Tujuannya membuktikan bahwa yang menjawab adalah server yang **memahami WebSocket**, bukan server HTTP biasa atau cache yang mengembalikan response lama. Karena key acak per koneksi, response cache tidak mungkin cocok.

Header berawalan `Sec-` juga tidak bisa di-set oleh JavaScript lewat `fetch`/XHR, sehingga halaman web tidak bisa memalsukan handshake lewat API HTTP biasa. Keamanan sebenarnya datang dari TLS (`wss://`), autentikasi, dan cek `Origin`.

</details>

### Jelaskan struktur frame WebSocket.

<details><summary>Lihat jawaban</summary>

- Byte 1: **FIN** (frame terakhir dari pesan), 3 bit **RSV** (untuk ekstensi, misalnya RSV1 untuk kompresi), 4 bit **opcode** (0 continuation, 1 text, 2 binary, 8 close, 9 ping, A pong).
- Byte 2: bit **MASK** dan panjang payload 7 bit. Nilai 126 berarti panjang ada di 16 bit berikutnya; 127 berarti 64 bit berikutnya (MSB harus 0). Semua big-endian, dan harus memakai bentuk terpendek.
- 4 byte **masking key** bila MASK = 1.
- Payload.

Total header 2–14 byte. Frame client → server minimal 6 byte karena selalu ada kunci mask.

</details>

### Kenapa frame dari client harus di-mask, sementara dari server tidak?

<details><summary>Lihat jawaban</summary>

Untuk melindungi **proxy perantara** yang tidak memahami WebSocket. Penelitian tahun 2011 menunjukkan skrip jahat bisa menyusun payload WebSocket yang terlihat seperti request HTTP. Proxy transparan lalu memprosesnya sebagai request sungguhan dan meng-cache response palsu untuk domain lain (cache poisoning).

Dengan masking, browser memilih kunci acak 4 byte per frame yang tidak bisa dikontrol skrip, sehingga byte di kabel tidak bisa ditebak penyerang. Ini bukan enkripsi: kuncinya ikut dikirim. Server tidak perlu me-mask karena kode di server dianggap tepercaya; ancamannya adalah konten yang dikendalikan skrip di browser.

Server wajib menutup koneksi (1002) bila menerima frame client tanpa mask.

</details>

### Apa itu control frame dan apa aturannya?

<details><summary>Lihat jawaban</summary>

Close (0x8), ping (0x9), dan pong (0xA). Aturannya:

- Payload maksimal 125 byte.
- Tidak boleh difragmentasi (FIN selalu 1).
- **Boleh menyelip di tengah pesan yang terfragmentasi**, supaya ping atau close tidak tertahan oleh pesan besar.
- Ping wajib dijawab pong dengan payload yang sama. Pong tanpa diminta boleh dikirim sebagai heartbeat satu arah.

</details>

### Bagaimana mendeteksi koneksi WebSocket yang sudah mati?

<details><summary>Lihat jawaban</summary>

TCP tidak memberi tahu ketika lawan hilang tanpa pamit (kabel dicabut, NAT timeout, HP masuk terowongan). Koneksi menjadi **half-open**: server masih memegang goroutine dan buffer untuk client yang sudah tidak ada.

Solusinya heartbeat di level aplikasi: kirim ping setiap N detik dan tunggu pong dengan timeout. Kalau pong tidak datang, tutup koneksi. Interval harus lebih pendek dari idle timeout proxy/LB (sering 60 detik), sehingga ping sekaligus menjaga koneksi tidak dianggap idle.

Di `coder/websocket`, `c.Ping(ctx)` mengirim ping dan menunggu pong, tapi pong hanya terbaca bila ada goroutine yang sedang `Read`/`CloseRead`. TCP keepalive bisa membantu, tapi intervalnya biasanya terlalu lama dan tidak melewati proxy L7.

</details>

### Apa itu Cross-Site WebSocket Hijacking dan bagaimana mencegahnya?

<details><summary>Lihat jawaban</summary>

Browser tidak menerapkan CORS pada WebSocket dan menyertakan cookie domain tujuan saat handshake. Kalau server mengautentikasi dengan cookie dan tidak memeriksa `Origin`, halaman di `evil.example` bisa membuka WebSocket ke servermu atas nama korban, lalu membaca dan mengirim pesan.

Pencegahan:

- Validasi header `Origin` terhadap allowlist. `coder/websocket` melakukannya secara default; tambahkan domain frontend lewat `OriginPatterns`. Jangan pakai `"*"` atau `InsecureSkipVerify` di production.
- Opsional: token CSRF atau token sekali pakai di handshake, bukan hanya cookie.
- Cookie `SameSite=Lax/Strict` membantu untuk konteks lintas situs.

</details>

### Kenapa server WebSocket wajib membatasi ukuran pesan?

<details><summary>Lihat jawaban</summary>

Header frame 10 byte bisa mengklaim payload hingga 2^63 − 1 byte, dan pesan terfragmentasi bisa terus bertambah tanpa batas. Tanpa batas, satu client bisa membuat server mengalokasikan memori raksasa (DoS). Decoder yang benar mengecek panjang **sebelum** mengalokasikan buffer.

`coder/websocket` membatasi 32 KB per pesan secara default (`SetReadLimit` untuk mengubah). Bila terlampaui, koneksi ditutup dengan **1009** (Message Too Big). Batas sebaiknya diturunkan sesuai protokol aplikasi.

</details>

### Sebutkan close code yang penting dan kapan dipakai.

<details><summary>Lihat jawaban</summary>

- **1000** normal, **1001** going away (server shutdown, tab ditutup), **1002** protocol error, **1003** tipe data tidak didukung, **1007** data tidak valid (misalnya teks bukan UTF-8, JSON rusak), **1008** policy violation (auth gagal), **1009** pesan terlalu besar, **1011** error internal, **1012** service restart, **1013** try again later.
- **1005** (tidak ada kode), **1006** (putus tanpa frame close), dan **1015** (gagal TLS) **tidak pernah dikirim**; hanya dilaporkan secara lokal.
- **4000–4999** bebas untuk aplikasi (misalnya 4001 token expired, supaya client tahu harus refresh token sebelum reconnect).

Di log, banyaknya 1006 biasanya menunjuk ke proxy/LB yang memutus koneksi idle, atau server yang mati tanpa menutup koneksi dengan sopan.

</details>

### Apa saja jebakan memakai `coder/websocket`?

<details><summary>Lihat jawaban</summary>

- **Harus selalu ada pembaca.** Control frame hanya diproses saat `Read` berjalan. Untuk koneksi tulis-saja, panggil `CloseRead`.
- **`Ping` butuh pembaca** yang berjalan bersamaan; tanpa itu selalu timeout.
- **Error apa pun menutup koneksi**, termasuk context yang kedaluwarsa di `Read`. Jangan pakai `Read` dengan timeout pendek sebagai "polling".
- Hanya **satu** `Reader`/`Read` pada satu waktu. `Write` aman dipanggil konkuren.
- **Jangan pakai `r.Context()`** setelah `Accept`, karena koneksi sudah di-hijack.
- Kompresi default mati; mengaktifkannya menambah memori per koneksi secara signifikan.
- `httptest.Server.Close` menunggu handler selesai; handler WebSocket yang tidak keluar membuat test menggantung.

</details>

---

## Tebak Output

### Apa isi frame ini?

```
81 83 01 02 03 04 49 6b 22
```

<details><summary>Lihat jawaban</summary>

- `81`: FIN = 1, opcode 1 (text).
- `83`: MASK = 1, panjang 3.
- `01 02 03 04`: kunci mask.
- `49 6b 22` di-XOR dengan kunci: `0x49^0x01 = 0x48 'H'`, `0x6b^0x02 = 0x69 'i'`, `0x22^0x03 = 0x21 '!'`.

Hasilnya pesan teks **`"Hi!"`** yang dikirim oleh **client** (karena ter-mask). Kalau server menerima frame seperti ini tanpa bit MASK, ia wajib menutup koneksi dengan 1002.

</details>

### Apa output program ini?

```go
fmt.Println(websocket.CloseStatus(nil))
fmt.Println(websocket.CloseStatus(fmt.Errorf("baca: %w", websocket.CloseError{Code: 1001, Reason: "restart"})))
fmt.Println(websocket.CloseStatus(errors.New("EOF")))
```

<details><summary>Lihat jawaban</summary>

```
StatusCode(-1)
StatusGoingAway
StatusCode(-1)
```

`CloseStatus` memakai `errors.As` untuk mencari `CloseError`, jadi error yang dibungkus dengan `%w` tetap terbaca. Untuk `nil` atau error yang bukan `CloseError`, hasilnya `-1`. `StatusCode` punya method `String()`, sehingga nilai yang dikenal dicetak dengan namanya.

</details>

### Server memanggil `Ping` tanpa pernah membaca. Client membaca. Apa yang dicetak?

```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	fmt.Println("ping:", c.Ping(ctx)) // server TIDAK membaca
}))
defer srv.Close()
ctx := context.Background()
c, _, _ := websocket.Dial(ctx, srv.URL, nil)
go c.Read(ctx) // client membaca → client membalas pong
time.Sleep(500 * time.Millisecond)
c.CloseNow()
```

<details><summary>Lihat jawaban</summary>

```
ping: failed to ping: failed to wait for pong: context deadline exceeded
```

Client memang membalas pong, tapi frame pong itu duduk di socket server tanpa ada yang membacanya. `Ping` hanya **menunggu** sinyal dari goroutine pembaca. Perbaikannya: panggil `c.CloseRead(ctx)` (atau jalankan `Read` loop) di server sebelum `Ping`.

</details>

---

## Live Coding

### Tulis fungsi yang men-decode satu frame WebSocket dari `io.Reader` dengan aman.

<details><summary>Lihat jawaban</summary>

```go
func DecodeFrame(r io.Reader, maxPayload int64) (Frame, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Frame{}, err // io.EOF bersih, atau ErrUnexpectedEOF
	}
	f := Frame{Fin: hdr[0]&0x80 != 0, Opcode: Opcode(hdr[0] & 0x0F), Masked: hdr[1]&0x80 != 0}
	if hdr[0]&0x70 != 0 {
		return Frame{}, ErrProtocol // RSV tanpa ekstensi
	}
	switch f.Opcode {
	case OpContinuation, OpText, OpBinary, OpClose, OpPing, OpPong:
	default:
		return Frame{}, ErrProtocol
	}
	n := uint64(hdr[1] & 0x7F)
	if f.Opcode&0x8 != 0 && (!f.Fin || n > 125) {
		return Frame{}, ErrProtocol // aturan control frame
	}
	readFull := func(b []byte) error {
		_, err := io.ReadFull(r, b)
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return err
	}
	switch n {
	case 126:
		var b [2]byte
		if err := readFull(b[:]); err != nil {
			return Frame{}, err
		}
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if err := readFull(b[:]); err != nil {
			return Frame{}, err
		}
		if n = binary.BigEndian.Uint64(b[:]); n>>63 != 0 {
			return Frame{}, ErrProtocol
		}
	}
	if n > uint64(maxPayload) {
		return Frame{}, ErrTooLarge // SEBELUM alokasi
	}
	if f.Masked {
		if err := readFull(f.MaskKey[:]); err != nil {
			return Frame{}, err
		}
	}
	f.Payload = make([]byte, n)
	if err := readFull(f.Payload); err != nil {
		return Frame{}, err
	}
	for i := range f.Payload {
		if f.Masked {
			f.Payload[i] ^= f.MaskKey[i%4]
		}
	}
	return f, nil
}
```

Yang dinilai: cek batas sebelum `make`, perbedaan `io.EOF` vs `io.ErrUnexpectedEOF`, validasi RSV/opcode/control frame, dan big-endian untuk panjang extended. Pertanyaan lanjutan yang umum: "bagaimana kalau total pesan terfragmentasi melebihi batas?" Jawabannya: hitung batas pada **akumulasi** pesan, bukan hanya per frame.

</details>

### Tulis handler WebSocket yang hanya mengirim notifikasi ke client, dengan heartbeat dan penutupan yang benar.

<details><summary>Lihat jawaban</summary>

```go
func Notifications(sub func(ctx context.Context) <-chan []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil) // origin dicek default
		if err != nil {
			return
		}
		defer c.CloseNow()

		ctx := c.CloseRead(context.Background()) // urus ping/pong/close; batal saat koneksi tutup
		events := sub(ctx)
		ping := time.NewTicker(20 * time.Second)
		defer ping.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-events:
				if !ok {
					c.Close(websocket.StatusGoingAway, "server shutdown")
					return
				}
				wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				err := c.Write(wctx, websocket.MessageText, msg)
				cancel()
				if err != nil {
					return
				}
			case <-ping.C:
				pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				err := c.Ping(pctx)
				cancel()
				if err != nil {
					return
				}
			}
		}
	}
}
```

Poin yang dinilai: `CloseRead` karena tidak ada pesan masuk (sekaligus membuat `Ping` bisa bekerja), timeout pada `Write` dan `Ping`, close code yang bermakna saat sumber event selesai, dan `defer CloseNow()`. Untuk banyak client, interviewer biasanya melanjutkan ke desain hub dengan antrean per client (topik berikutnya).

</details>

---

## Tips Interview

**Apa yang dicari interviewer**

- Kamu bisa menjelaskan handshake dan frame **sampai level byte** tanpa harus hafal seluruh RFC.
- Kamu tahu **kenapa** desainnya begitu: Accept untuk membuktikan pemahaman protokol, masking untuk melindungi proxy, control frame boleh menyelip.
- Kamu langsung memikirkan **batas**: ukuran pesan, timeout tulis, timeout pong.
- Kamu menyebut **`Origin`** tanpa ditanya saat membahas keamanan WebSocket.
- Kamu tahu perilaku library yang kamu pakai, termasuk jebakannya.

**Red flag yang harus dihindari**

- Menyebut masking atau `Sec-WebSocket-Accept` sebagai enkripsi atau autentikasi.
- Tidak tahu bahwa koneksi bisa mati tanpa error (half-open) dan tidak punya heartbeat.
- Endpoint WebSocket tanpa batas ukuran pesan atau tanpa timeout tulis.
- Mematikan cek origin (`InsecureSkipVerify`) "supaya jalan di lokal" lalu terbawa ke production.
- Menganggap close code 1006 dikirim oleh pihak lain.

**Cara menjelaskan dengan meyakinkan**

- Gambar frame di papan: "byte pertama FIN dan opcode, byte kedua mask dan panjang 7 bit, lalu extended length, kunci, payload."
- Kaitkan dengan insiden: "Kami pernah melihat goroutine naik terus padahal user aktif stabil. Ternyata koneksi half-open dari client mobile. Setelah ada ping 20 detik dengan timeout pong 5 detik, angkanya stabil."
- Bedakan dengan jelas apa yang diurus library (framing, masking, UTF-8, close handshake) dan apa yang tetap tanggung jawabmu (auth, origin, batas, heartbeat, protokol aplikasi, resume).

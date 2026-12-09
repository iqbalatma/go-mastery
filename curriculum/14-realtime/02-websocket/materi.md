# WebSocket: Handshake, Frame & Ping/Pong

Di topik sebelumnya kamu sudah tahu **kapan** memakai WebSocket. Sekarang kita membongkar **bagaimana** ia bekerja. Banyak developer memakai library WebSocket bertahun-tahun tanpa tahu apa yang terjadi di kabel, lalu bingung saat menghadapi `close 1006` di log, koneksi yang mati diam-diam di balik load balancer, server yang kehabisan memori karena satu client mengirim pesan 2 GB, atau celah keamanan karena `Origin` tidak dicek.

Kabar baiknya, protokol WebSocket (RFC 6455) cukup kecil untuk dipahami seluruhnya. Di topik ini kamu akan menulis sendiri bagian-bagian intinya (handshake dan frame), lalu memakai library `github.com/coder/websocket` dengan benar.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan alur handshake: request `Upgrade`, response `101`, dan peran `Sec-WebSocket-Key`/`Sec-WebSocket-Accept`.
- **(Dasar)** Menjelaskan apa itu frame, opcode, dan bedanya pesan teks, biner, ping, pong, dan close.
- **(Dasar)** Membuat server dan client WebSocket sederhana dengan `coder/websocket`.
- Menghitung `Sec-WebSocket-Accept` dan memvalidasi request handshake.
- Menulis encoder/decoder frame: FIN, opcode, mask, panjang payload 7/16/64 bit.
- Menjelaskan kenapa client wajib melakukan masking.
- Menangani fragmentasi, control frame, dan close code.
- Mengamankan endpoint: cek `Origin` (CSWSH), batas ukuran pesan, deadline baca/tulis.
- Mendeteksi koneksi mati dengan ping/pong.

> **Cara membaca topik ini:** mulai dari **🌱 Dasar**, kerjakan dua soal **Pemanasan**, lalu lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: menyambung telepon lewat operator

Dulu, menelepon antar kota harus lewat operator. Kamu bilang ke operator: "Tolong sambungkan saya ke nomor ini, dan saya mau bicara dalam bahasa X." Operator memeriksa, lalu menjawab "Tersambung." Setelah itu, operator keluar dari percakapan; kamu dan lawan bicara langsung bicara ke dua arah.

WebSocket persis seperti itu:

1. **Minta sambung (handshake)**: client mengirim request HTTP biasa dengan header "saya mau pindah ke protokol WebSocket".
2. **Tersambung**: server menjawab `101 Switching Protocols`.
3. **Bicara bebas**: koneksi TCP yang sama sekarang dipakai untuk mengirim **frame** WebSocket ke dua arah. HTTP sudah tidak terlibat lagi.

### Handshake: seperti apa sebenarnya?

Ini request handshake sungguhan yang dikirim `websocket.Dial` dari `coder/websocket` (dicetak dari handler di server):

```
GET /ws HTTP/1.1
Accept-Encoding: gzip
Connection: Upgrade
Sec-Websocket-Key: vujxGtklYI776LIASLelfg==
Sec-Websocket-Version: 13
Upgrade: websocket
User-Agent: Go-http-client/1.1
```

Dan response dari server:

```
101 Switching Protocols
Upgrade: websocket
Connection: Upgrade
Sec-Websocket-Accept: /v/kpcBIeiw6xylrkmcI99Kvgj8=
```

(Key-nya acak setiap kali, jadi nilai Accept-mu akan berbeda.)

Header yang penting:

| Header | Dari | Arti |
|---|---|---|
| `Upgrade: websocket` | client & server | "ganti protokol ke websocket" |
| `Connection: Upgrade` | client & server | header `Upgrade` berlaku untuk koneksi ini |
| `Sec-WebSocket-Version: 13` | client | versi protokol; yang berlaku hanya 13 |
| `Sec-WebSocket-Key` | client | 16 byte acak, di-encode base64 |
| `Sec-WebSocket-Accept` | server | bukti bahwa server benar-benar paham WebSocket |

`Sec-WebSocket-Accept` dihitung dengan rumus tetap: ambil key dari client, sambung dengan string "ajaib" `258EAFA5-E914-47DA-95CA-C5AB0DC85B11`, hitung SHA-1, lalu encode base64.

```go
h := sha1.Sum([]byte("dGhlIHNhbXBsZSBub25jZQ==" + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
fmt.Println(base64.StdEncoding.EncodeToString(h[:]))
```

Output (sama dengan contoh di RFC 6455):

```
s3pPLMBiTxaQ9kYGzzhZRbK+xOo=
```

Ini **bukan** fitur keamanan. Tujuannya hanya memastikan yang menjawab adalah server WebSocket sungguhan, bukan server HTTP biasa atau cache yang kebetulan membalas.

### Frame: amplop untuk setiap pesan

Setelah handshake, data dikirim dalam **frame**. Bayangkan frame sebagai amplop kecil dengan label di depannya:

```
┌──────────────────────── label (2–14 byte) ───────────────────────┐┌── isi ──┐
│ FIN? │ jenis (opcode) │ di-mask? │ panjang isi │ kunci mask (opsional) ││ payload │
└──────────────────────────────────────────────────────────────────┘└─────────┘
```

Jenis frame (**opcode**) yang perlu kamu kenal:

| Opcode | Nama | Untuk apa |
|---|---|---|
| `0x1` | text | pesan teks UTF-8 (misalnya JSON) |
| `0x2` | binary | pesan biner (protobuf, gambar) |
| `0x0` | continuation | lanjutan pesan yang dipecah menjadi beberapa frame |
| `0x8` | close | "saya mau menutup koneksi", berisi kode alasan |
| `0x9` | ping | "kamu masih hidup?" |
| `0xA` | pong | "masih!" (jawaban otomatis untuk ping) |

Tiga yang terakhir disebut **control frame**: mereka mengurus koneksi, bukan membawa data aplikasi.

### Close code: kenapa koneksi ditutup

Saat menutup koneksi dengan sopan, masing-masing pihak mengirim frame close berisi **kode** dan alasan singkat. Kode yang sering muncul:

| Kode | Nama di `coder/websocket` | Arti |
|---|---|---|
| 1000 | `StatusNormalClosure` | selesai normal |
| 1001 | `StatusGoingAway` | server shutdown / tab browser ditutup |
| 1006 | `StatusAbnormalClosure` | koneksi putus **tanpa** frame close (tidak pernah dikirim, hanya dilaporkan) |
| 1008 | `StatusPolicyViolation` | melanggar aturan (auth gagal, dsb.) |
| 1009 | `StatusMessageTooBig` | pesan melebihi batas |
| 1011 | `StatusInternalError` | error di server |

Kode **1006** yang sering muncul di log browser berarti "kabel putus": proxy memutus koneksi idle, server crash, atau jaringan hilang.

### Server dan client dengan `coder/websocket`

```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil) // 1. handshake
	if err != nil {
		return // Accept sudah menulis response error ke w
	}
	defer c.CloseNow() // 4. pastikan koneksi selalu ditutup
	for {
		typ, msg, err := c.Read(context.Background()) // 2. tunggu pesan
		if err != nil {
			return // client menutup koneksi, atau error
		}
		c.Write(context.Background(), typ, msg) // 3. kirim balik (echo)
	}
}))
defer srv.Close()

ctx := context.Background()
c, resp, err := websocket.Dial(ctx, srv.URL, nil) // URL http:// otomatis dianggap ws://
if err != nil {
	panic(err)
}
fmt.Println("status handshake:", resp.StatusCode) // 101
c.Write(ctx, websocket.MessageText, []byte("halo"))
_, balasan, _ := c.Read(ctx)
fmt.Println(string(balasan)) // halo
c.Close(websocket.StatusNormalClosure, "selesai")
```

Aturan dasar `coder/websocket`:

- `Accept` untuk server, `Dial` untuk client. Keduanya menghasilkan `*websocket.Conn`.
- `Read` mengembalikan satu **pesan utuh**. Kamu tidak perlu mengurus frame sendiri.
- **Selalu ada yang membaca.** Ping, pong, dan close hanya diproses saat ada `Read` yang berjalan. Kalau handler-mu hanya menulis, panggil `c.CloseRead(ctx)`.
- `Close(code, reason)` menutup dengan sopan (kirim frame close, tunggu balasan). `CloseNow()` langsung memutus.
- Untuk JSON, pakai sub-paket `wsjson`: `wsjson.Write(ctx, c, v)` dan `wsjson.Read(ctx, c, &v)`.

### Istilah yang perlu dikenal

| Istilah | Arti |
|---|---|
| **Handshake** | Request HTTP `GET` + `Upgrade: websocket` dan response `101` yang membuka koneksi WebSocket. |
| **`Sec-WebSocket-Key` / `Accept`** | Tantangan acak dari client dan jawabannya (SHA-1 + GUID, base64) dari server. |
| **Hijack** | Mengambil alih koneksi TCP mentah dari `net/http` setelah handshake, supaya bisa dipakai untuk protokol lain. |
| **Frame** | Unit data di kabel: header kecil + payload. Satu pesan bisa terdiri dari satu atau beberapa frame. |
| **Opcode** | 4 bit jenis frame: text, binary, continuation, close, ping, pong. |
| **FIN** | Bit penanda "ini frame terakhir dari pesan ini". |
| **Masking** | Payload frame dari client di-XOR dengan kunci acak 4 byte. Wajib untuk client → server. |
| **Fragmentasi** | Satu pesan dipecah menjadi beberapa frame (frame pertama text/binary, sisanya continuation). |
| **Control frame** | Close, ping, pong. Maksimal 125 byte, tidak boleh dipecah. |
| **Close code** | Angka 16 bit di frame close yang menjelaskan alasan penutupan. |
| **Origin** | Header berisi asal halaman web yang membuka koneksi. Dipakai untuk mencegah CSWSH. |
| **CSWSH** | *Cross-Site WebSocket Hijacking*: situs jahat membuka WebSocket ke servermu memakai cookie korban. |

### Cek pemahaman

**1.** Status HTTP apa yang menandakan handshake WebSocket berhasil?

<details><summary>Jawaban</summary>

`101 Switching Protocols`. Status lain (200, 400, 403, ...) berarti handshake gagal, dan `websocket.Dial` mengembalikan error.

</details>

**2.** Apakah `Sec-WebSocket-Accept` melindungi server dari penyerang?

<details><summary>Jawaban</summary>

Tidak. Rumusnya publik (SHA-1 dari key + GUID tetap). Gunanya hanya membuktikan bahwa server benar-benar memahami protokol WebSocket, sehingga client tidak salah mengira response HTTP biasa atau response dari cache sebagai handshake yang berhasil. Keamanan datang dari TLS (`wss://`), autentikasi, dan cek `Origin`.

</details>

**3.** Handler-mu hanya mengirim notifikasi ke client dan tidak pernah memanggil `Read`. Kenapa itu masalah di `coder/websocket`, dan apa solusinya?

<details><summary>Jawaban</summary>

Control frame (ping, pong, close) hanya diproses saat ada yang membaca. Tanpa `Read`, ping dari client tidak dijawab dan close dari client tidak diketahui. Solusinya: panggil `ctx := c.CloseRead(ctx)` di awal. Ia menjalankan goroutine pembaca yang mengurus control frame, dan context yang dikembalikan akan dibatalkan saat koneksi tertutup.

</details>

**4.** Browser melaporkan `close code 1006`. Apa artinya?

<details><summary>Jawaban</summary>

Koneksi putus **tanpa** frame close yang sopan: misalnya proxy memutus koneksi idle, server crash atau di-restart tanpa menutup koneksi, atau jaringan hilang. Kode 1006 tidak pernah dikirim lewat kabel; ia hanya dilaporkan secara lokal.

</details>

**5.** Opcode apa yang dipakai untuk frame kedua dan seterusnya dari pesan yang dipecah?

<details><summary>Jawaban</summary>

`0x0` (continuation). Hanya frame pertama yang membawa opcode text atau binary, dan frame terakhir punya bit FIN = 1.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

## 1. Handshake lebih dalam

### 1.1 Syarat request yang valid

Menurut RFC 6455 bagian 4.2.1, server harus memeriksa:

1. Method `GET` dengan HTTP/1.1 atau lebih baru.
2. Header `Upgrade` berisi token `websocket` (case-insensitive).
3. Header `Connection` berisi token `Upgrade` (case-insensitive). Header ini adalah **daftar** yang dipisah koma; browser lama dan beberapa proxy mengirim `Connection: keep-alive, Upgrade`.
4. `Sec-WebSocket-Version: 13`. Kalau tidak cocok, server sebaiknya membalas `426 Upgrade Required` dengan header `Sec-WebSocket-Version: 13`.
5. `Sec-WebSocket-Key` yang, setelah di-decode base64, panjangnya **16 byte**.

Jebakan saat memeriksa token: `strings.Contains(conn, "upgrade")` akan menerima `Connection: upgraded`. Pecah dulu di koma, trim spasi, lalu bandingkan dengan `strings.EqualFold`.

```go
func hasToken(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) { // header bisa muncul beberapa kali
		for _, t := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(t), token) {
				return true
			}
		}
	}
	return false
}
```

### 1.2 Kenapa ada Key dan Accept?

Bayangkan server HTTP biasa (bukan WebSocket) yang menerima request ini. Ia mungkin membalas `200 OK` dengan halaman HTML. Atau lebih buruk, proxy cache di tengah jalan membalas dengan response yang di-cache. Tanpa Accept, client bisa mengira koneksi WebSocket sudah terbuka, lalu mengirim frame yang diinterpretasikan sebagai HTTP oleh server.

Dengan key acak per koneksi dan Accept yang harus dihitung dari key itu:

- Response cache tidak mungkin cocok (key-nya selalu baru).
- Server yang tidak paham WebSocket tidak akan tahu GUID-nya.

Header berawalan `Sec-` juga tidak bisa di-set oleh JavaScript lewat `fetch`/XHR. Jadi halaman web tidak bisa memalsukan handshake lewat API HTTP biasa.

### 1.3 Handshake manual dengan Hijack

Setelah memvalidasi request, server mengambil alih koneksi TCP dari `net/http` dengan **Hijack**, lalu menulis response 101 sendiri:

```go
acc, err := ValidateHandshake(r)
if err != nil {
	http.Error(w, err.Error(), http.StatusBadRequest)
	return
}
conn, brw, err := http.NewResponseController(w).Hijack()
if err != nil {
	return
}
defer conn.Close()
fmt.Fprintf(brw, "HTTP/1.1 101 Switching Protocols\r\n"+
	"Upgrade: websocket\r\nConnection: Upgrade\r\n"+
	"Sec-WebSocket-Accept: %s\r\n\r\n", acc)
brw.Flush()
// mulai sekarang: baca dan tulis frame lewat brw / conn
```

Setelah Hijack, `net/http` tidak lagi mengurus koneksi itu: tidak ada middleware, tidak ada `WriteTimeout`, dan `http.Server.Shutdown` **tidak** menunggu atau menutupnya. Dokumentasi `Hijack` juga mengingatkan bahwa koneksi yang dikembalikan mungkin sudah punya read/write deadline dari konfigurasi server; pengaturannya sekarang tanggung jawabmu. Inilah sebabnya library seperti `coder/websocket` ada: banyak detail kecil yang mudah salah.

Soal 1 memintamu menulis `ValidateHandshake`, dan test-nya membuktikan bahwa handshake manual buatanmu diterima oleh client `coder/websocket` sungguhan.

---

## 2. Format frame

### 2.1 Diagram bit (RFC 6455 bagian 5.2)

```
 0                   1                   2                   3
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
+-+-+-+-+-------+-+-------------+-------------------------------+
|F|R|R|R| opcode|M| Payload len |    Extended payload length    |
|I|S|S|S|  (4)  |A|     (7)     |             (16/64)           |
|N|V|V|V|       |S|             |   (if payload len==126/127)   |
| |1|2|3|       |K|             |                               |
+-+-+-+-+-------+-+-------------+ - - - - - - - - - - - - - - - +
|     Extended payload length continued, if payload len == 127  |
+ - - - - - - - - - - - - - - - +-------------------------------+
|                               |Masking-key, if MASK set to 1  |
+-------------------------------+-------------------------------+
| Masking-key (continued)       |          Payload Data         |
+-------------------------------- - - - - - - - - - - - - - - - +
```

Byte pertama: `FIN` (1 bit) + `RSV1-3` (3 bit, harus 0 kecuali ekstensi seperti kompresi menyetujuinya) + `opcode` (4 bit).
Byte kedua: `MASK` (1 bit) + panjang payload 7 bit.

### 2.2 Panjang payload 7/16/64 bit

| Nilai 7 bit | Panjang sebenarnya | Byte header tambahan |
|---|---|---|
| 0–125 | nilai itu sendiri | 0 |
| 126 | 16 bit berikutnya (big-endian), 126–65535 | 2 |
| 127 | 64 bit berikutnya (big-endian), MSB harus 0 | 8 |

Encoder wajib memakai bentuk **terpendek**. Contoh dari RFC 6455 bagian 5.7 (diverifikasi oleh test Soal 2):

```
"Hello" teks, tanpa mask:     81 05 48 65 6c 6c 6f
                              │  │  └─ "Hello"
                              │  └─ MASK=0, len=5
                              └─ FIN=1, opcode=1 (text)

"Hello" teks, dengan mask:    81 85 37 fa 21 3d 7f 9f 4d 51 58
                                 │  └─ kunci ─┘ └ payload ter-mask ┘
                                 └─ MASK=1, len=5

256 byte biner:               82 7e 01 00 <256 byte>
65536 byte biner:             82 7f 00 00 00 00 00 01 00 00 <65536 byte>
```

Di Go, `encoding/binary` mengurus big-endian:

```go
switch n := len(p); {
case n <= 125:
	out = append(out, mask|byte(n))
case n <= 0xFFFF:
	out = binary.BigEndian.AppendUint16(append(out, mask|126), uint16(n))
default:
	out = binary.BigEndian.AppendUint64(append(out, mask|127), uint64(n))
}
```

### 2.3 Decoder yang defensif

Decoder membaca data dari pihak yang **tidak dipercaya**. Urutan pengecekan yang aman:

1. Baca 2 byte header. EOF di sini (0 byte) berarti stream selesai dengan bersih; EOF setelah sebagian byte berarti `io.ErrUnexpectedEOF`.
2. Tolak bit RSV yang menyala (tanpa ekstensi) dan opcode yang tidak dikenal (`0x3`–`0x7`, `0xB`–`0xF`).
3. Control frame harus FIN = 1 dan panjangnya ≤ 125.
4. Baca panjang extended. Tolak panjang 64 bit dengan MSB menyala.
5. **Bandingkan dengan batas maksimum SEBELUM mengalokasikan buffer.**
6. Baca kunci mask (bila ada), baca payload, unmask.

Langkah 5 adalah pertahanan terpenting. Header 10 byte bisa mengklaim payload 2^62 byte. Decoder naif yang menjalankan `make([]byte, n)` langsung panic (atau mencoba mengalokasikan memori raksasa) hanya karena 10 byte dari penyerang.

```go
if n > uint64(maxPayload) {
	return Frame{}, ErrTooLarge // sebelum make([]byte, n)
}
```

`io.ReadFull` membantu: ia mengembalikan `io.EOF` jika 0 byte terbaca dan `io.ErrUnexpectedEOF` jika terbaca sebagian.

---

## 3. Masking: kenapa client wajib melakukannya

Setiap frame dari **client ke server** wajib di-mask: payload di-XOR dengan kunci acak 4 byte yang baru untuk setiap frame.

```go
for i := range payload {
	payload[i] ^= key[i%4]
}
// XOR dua kali dengan kunci yang sama mengembalikan data asli,
// jadi fungsi yang sama dipakai untuk mask dan unmask.
```

Masking **bukan enkripsi**: kuncinya dikirim di frame yang sama. Tujuannya melindungi **infrastruktur perantara**. Penelitian tahun 2011 ("Talking to Yourself for Fun and Profit", Huang dkk.) menunjukkan bahwa pada draf awal WebSocket, skrip jahat di browser bisa mengirim byte yang **terlihat seperti request HTTP** di dalam koneksi WebSocket. Proxy transparan yang tidak memahami WebSocket akan membacanya sebagai request sungguhan lalu meng-cache response palsu untuk domain lain (*cache poisoning*). Karena kunci mask dipilih browser secara acak dan tidak bisa ditebak skrip, penyerang tidak bisa mengontrol byte yang benar-benar muncul di kabel.

Aturan RFC:

- Client **harus** me-mask setiap frame. Server **harus** menutup koneksi bila menerima frame yang tidak di-mask (close 1002).
- Server **tidak boleh** me-mask frame. Client harus menolak frame ter-mask dari server.

Itu sebabnya header frame client → server minimal 6 byte (2 + 4 kunci), sedangkan server → client minimal 2 byte.

---

## 4. Control frame: ping, pong, close

### 4.1 Aturan umum

- Payload maksimal **125 byte**, dan tidak boleh difragmentasi (FIN selalu 1).
- **Boleh muncul di tengah pesan yang terfragmentasi.** Ini supaya ping/close tidak harus menunggu pesan 100 MB selesai dikirim.

### 4.2 Ping dan pong

- Penerima ping **harus** membalas pong dengan payload yang sama, secepatnya.
- Pong tanpa diminta boleh dikirim (sebagai heartbeat satu arah) dan tidak perlu dijawab.

Untuk apa? TCP sendiri tidak memberi tahu saat lawan bicara hilang tanpa pamit (kabel dicabut, HP masuk terowongan, NAT membuang entry-nya). Koneksi semacam ini disebut **half-open**: servermu masih mengira client ada, dan terus menyimpan goroutine serta buffer untuknya. Ping berkala dengan timeout pong mendeteksi kondisi ini. Ping juga menjaga proxy/LB tidak memutus koneksi karena idle.

Dengan `coder/websocket`:

```go
func Heartbeat(ctx context.Context, c *websocket.Conn, interval, timeout time.Duration) error {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
		pctx, cancel := context.WithTimeout(ctx, timeout)
		err := c.Ping(pctx) // kirim ping, TUNGGU pong
		cancel()
		if err != nil {
			c.CloseNow()
			return fmt.Errorf("heartbeat: %w", err)
		}
	}
}
```

Jebakan penting: `c.Ping` hanya **menunggu** pong; yang membaca frame pong dari koneksi adalah goroutine `Read`/`Reader`/`CloseRead` milikmu. Tanpa pembaca yang berjalan bersamaan, `Ping` selalu timeout, dan kamu akan memutus client yang sebenarnya sehat.

Nilai yang umum: interval 15–30 detik, timeout 5–10 detik, dan interval lebih pendek dari idle timeout LB (sering 60 detik).

### 4.3 Close handshake dan close code

Payload frame close: 2 byte kode (big-endian) + alasan UTF-8 opsional (maksimal 123 byte, karena 125 − 2). Payload kosong juga sah, dan dilaporkan sebagai 1005 (`StatusNoStatusRcvd`).

```
Pihak A                                Pihak B
   │── close(1001, "restart") ─────────►│
   │                                    │ berhenti mengirim data
   │◄──────────────── close(1001) ──────│
   │ tutup TCP                          │
```

Kode yang tidak boleh dikirim lewat kabel: **1005**, **1006**, dan **1015**. Ketiganya hanya untuk dilaporkan secara lokal. Kode 3000–3999 untuk library/framework (terdaftar di IANA), dan 4000–4999 bebas dipakai aplikasi (misalnya `4001` = token kedaluwarsa).

`c.Close(code, reason)` di `coder/websocket` menulis frame close (timeout 5 detik), menunggu frame close balasan (timeout 5 detik), lalu menutup TCP. Kalau kamu tidak peduli dengan handshake penutupan, pakai `c.CloseNow()`.

Membaca alasan penutupan di sisi penerima:

```go
_, _, err := c.Read(ctx)
switch websocket.CloseStatus(err) { // -1 bila err bukan CloseError
case websocket.StatusNormalClosure, websocket.StatusGoingAway:
	// normal
case -1:
	// putus tanpa frame close (setara 1006) atau error lain
default:
	log.Printf("ditutup: %v", err)
}
```

---

## 5. Fragmentasi

Satu pesan boleh dipecah menjadi beberapa frame:

```
frame 1: FIN=0 opcode=text          "Hel"
frame 2: FIN=1 opcode=ping          "p"     ← control frame boleh menyelip
frame 3: FIN=1 opcode=continuation  "lo"
→ pesan text "Hello"
```

Aturannya:

- Frame pertama: opcode text/binary dengan FIN = 0. Frame berikutnya: continuation. Frame terakhir: continuation dengan FIN = 1.
- Pesan yang tidak dipecah = satu frame text/binary dengan FIN = 1.
- **Tidak boleh** memulai pesan data baru sebelum pesan sebelumnya selesai.
- Continuation tanpa pesan yang sedang berjalan adalah pelanggaran protokol.

Kenapa ada fragmentasi? Pengirim bisa mulai mengirim sebelum tahu ukuran total (streaming), dan control frame bisa menyelip di antara bagian-bagian pesan besar.

Jebakan UTF-8: validasi pesan teks harus dilakukan pada **pesan utuh** (atau dengan validator streaming), bukan per frame. Karakter multi-byte seperti `é` (`c3 a9`) bisa terbelah di antara dua frame. Pesan teks yang bukan UTF-8 valid harus ditutup dengan kode **1007**.

Di `coder/websocket`, `c.Reader(ctx)` mengembalikan `io.Reader` yang membaca semua fragmen sebagai satu aliran, dan `c.Writer(ctx, typ)` mengirim pesan besar sebagai beberapa frame tanpa harus menampung semuanya di memori.

---

## 6. Keamanan

### 6.1 Origin check dan CSWSH

Browser tidak menerapkan CORS pada WebSocket. Halaman `https://evil.example` bisa menjalankan `new WebSocket("wss://api.bankmu.com/ws")`, dan browser akan **menyertakan cookie** `api.bankmu.com`. Kalau autentikasimu berbasis cookie dan server tidak memeriksa `Origin`, penyerang mendapatkan koneksi WebSocket yang terautentikasi sebagai korban. Ini *Cross-Site WebSocket Hijacking*.

`coder/websocket` menolak origin lintas domain secara default:

```go
_, resp, err := websocket.Dial(ctx, srv.URL, &websocket.DialOptions{
	HTTPHeader: http.Header{"Origin": {"https://evil.example"}},
})
fmt.Println("Dial:", err)
fmt.Println("status:", resp.StatusCode)
```

Output (port berbeda setiap run). Di sisi server `Accept` mengembalikan:

```
Accept: failed to accept WebSocket connection: request Origin "evil.example" is not authorized for Host "127.0.0.1:58576"
```

dan di sisi client:

```
Dial: failed to WebSocket dial: expected handshake response status code 101 but got 403
status: 403
```

Untuk mengizinkan frontend di domain lain, pakai `AcceptOptions.OriginPatterns` (pola `path.Match`, misalnya `"app.example.com"` atau `"*.example.com"`). **Jangan** pakai `"*"`; dokumentasi library menyarankan `InsecureSkipVerify` bila memang ingin mematikan cek, supaya bahayanya terlihat jelas di code review.

Request tanpa header `Origin` (client non-browser seperti CLI atau service lain) tetap diterima. CSWSH memang hanya relevan untuk browser.

### 6.2 Batas ukuran pesan

`coder/websocket` membatasi pesan masuk **32768 byte** secara default. Ubah per koneksi dengan `c.SetReadLimit(n)`. Saat batas terlampaui, koneksi ditutup dengan **1009**:

```go
c.SetReadLimit(16) // di server
// client mengirim JSON yang lebih dari 16 byte, lalu membaca
fmt.Println("server Read:", err)
fmt.Println("client Read:", err)
fmt.Println("CloseStatus:", websocket.CloseStatus(err), int(websocket.CloseStatus(err)))
```

Output:

```
server Read: failed to read JSON message: failed to read: websocket: message too big: read limited at 17 bytes
client Read: failed to get reader: received close frame: status = StatusMessageTooBig and reason = "read limited at 17 bytes"
CloseStatus: StatusMessageTooBig 1009
```

Pilih batas berdasarkan protokol aplikasimu. Pesan chat jarang butuh lebih dari beberapa KB. Jangan set `-1` (tanpa batas) untuk endpoint publik.

### 6.3 Autentikasi

Lakukan autentikasi **sebelum** `Accept`, selagi masih HTTP. Middleware auth biasa bekerja di sini, dan kamu bisa membalas 401/403 dengan benar. Setelah `Accept`, satu-satunya cara menolak adalah menutup koneksi dengan close code (misalnya 1008 atau 4001).

---

## 7. Deadline dan timeout

Koneksi panjang butuh tiga jenis batas waktu:

| Batas | Kenapa | Di `coder/websocket` |
|---|---|---|
| **Read idle** | mendeteksi client yang diam terlalu lama | `context.WithTimeout` pada `Read`, atau heartbeat ping/pong |
| **Write** | client lambat atau TCP buffer penuh membuat `Write` terblokir selamanya | `context.WithTimeout` pada `Write` |
| **Pong** | peer mati tanpa pamit (half-open) | `context.WithTimeout` pada `Ping` |

Library lain (misalnya `gorilla/websocket`) memakai `SetReadDeadline`/`SetWriteDeadline`. `coder/websocket` memakai **context**, dan ada satu perilaku yang wajib kamu tahu: menurut dokumentasinya, **error apa pun dari method mana pun menutup koneksi, termasuk context yang kedaluwarsa**. Jadi `Read` dengan timeout 30 detik bukan "coba baca, kalau belum ada lanjut kerjakan yang lain"; kalau timeout tercapai, koneksinya ikut ditutup. Itu cocok untuk idle timeout, tapi salah untuk polling.

```go
// Write dengan batas waktu: client lambat tidak boleh menahan goroutine selamanya.
wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
err := c.Write(wctx, websocket.MessageText, msg)
cancel()
if err != nil {
	return // koneksi sudah ditutup oleh library
}
```

---

## 8. `coder/websocket` dalam praktik

### 8.1 API penting

| API | Catatan |
|---|---|
| `Accept(w, r, opts)` | Server. Menulis response error sendiri bila gagal (mis. 400, 403, 405, 426). Jangan pakai `r.Context()` setelah Accept (koneksi sudah di-hijack). |
| `Dial(ctx, url, opts)` | Client. `http://`/`https://` dianggap `ws://`/`wss://`. |
| `Read(ctx)` / `Reader(ctx)` | **Hanya satu pembaca** pada satu waktu. `Reader` harus dibaca sampai EOF. |
| `Write(ctx, typ, p)` / `Writer(ctx, typ)` | Aman dipanggil dari banyak goroutine (diserialisasi di dalam). `Writer` harus di-`Close`. |
| `wsjson.Read` / `wsjson.Write` | JSON helper. JSON tidak valid → koneksi ditutup dengan 1007. |
| `CloseRead(ctx)` | Untuk koneksi yang hanya menulis: membaca di background untuk mengurus control frame, menutup dengan 1008 bila ada pesan data masuk. |
| `Ping(ctx)` | Kirim ping dan tunggu pong. Butuh pembaca yang berjalan bersamaan. |
| `SetReadLimit(n)` | Default 32768 byte. |
| `Close(code, reason)` / `CloseNow()` | Penutupan sopan vs langsung. Hanya penutupan pertama yang berlaku. |
| `CloseStatus(err)` | Ambil close code dari error, `-1` bila bukan close frame. |
| `AcceptOptions.OriginPatterns` | Daftar origin lintas domain yang diizinkan. |
| `AcceptOptions.CompressionMode` | Default **mati**. Kompresi menghemat bandwidth tapi memakan memori per koneksi (bisa >1 MB untuk context takeover); ukur dulu. |

### 8.2 Kerangka handler yang benar

```go
func handler(w http.ResponseWriter, r *http.Request) {
	user, err := auth(r) // 1. auth selagi masih HTTP
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: []string{"app.example.com"}, // 2. origin
	})
	if err != nil {
		return
	}
	defer c.CloseNow() // 3. selalu dibersihkan
	c.SetReadLimit(4096) // 4. batas pesan

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Heartbeat(ctx, c, 20*time.Second, 5*time.Second) // 5. deteksi koneksi mati

	for { // 6. satu goroutine pembaca
		var msg Incoming
		if err := wsjson.Read(ctx, c, &msg); err != nil {
			return
		}
		handle(ctx, user, c, msg)
	}
}
```

### 8.3 Menguji WebSocket

`httptest.NewServer` + `websocket.Dial` ke `srv.URL` sudah cukup untuk test end-to-end tanpa jaringan eksternal. Tiga hal yang perlu diingat:

- Beri setiap `Read` di test context dengan timeout, supaya bug tidak membuat test hang.
- `httptest.Server.Close` menunggu semua handler selesai. Handler WebSocket yang tidak pernah keluar akan membuat `Close` menggantung; tutup koneksi client dulu.
- Untuk logika protokol (frame, parsing, routing pesan), pisahkan menjadi fungsi murni yang bisa diuji tanpa jaringan, seperti `EncodeFrame`/`DecodeFrame`/`Assemble` di latihan.

---

## 9. Jebakan production

| Gejala | Penyebab | Solusi |
|---|---|---|
| Handshake gagal 400 di balik nginx | Proxy tidak meneruskan `Upgrade`/`Connection` | nginx: `proxy_http_version 1.1; proxy_set_header Upgrade $http_upgrade; proxy_set_header Connection "upgrade";` |
| Koneksi putus tiap 60 detik dengan 1006 | Idle timeout proxy/LB | Ping berkala < idle timeout |
| Goroutine dan memori naik, padahal user sedikit | Koneksi half-open tidak pernah terdeteksi | Heartbeat ping/pong dengan timeout |
| `Ping` selalu timeout padahal client sehat | Tidak ada goroutine pembaca | Jalankan `Read` loop atau `CloseRead` |
| Server OOM karena satu client | Tidak ada batas ukuran pesan, atau decoder mengalokasi sebelum cek | `SetReadLimit`; cek panjang sebelum `make` |
| Situs lain bisa memakai sesi user | Origin tidak dicek (CSWSH) | Default `coder/websocket`, `OriginPatterns` spesifik |
| Satu client lambat membuat broadcast macet | `Write` tanpa timeout di jalur broadcast | Write dengan timeout + antrean per client (topik Hub) |
| Shutdown server menggantung / client tidak tahu server restart | Koneksi hijacked tidak diurus `Shutdown` | Lacak koneksi sendiri, kirim close 1001/1012 saat shutdown |
| `Read` dengan timeout menutup koneksi | Perilaku `coder/websocket`: error context menutup koneksi | Pakai timeout di `Read` hanya sebagai idle timeout |
| Memori per koneksi tinggi | Kompresi permessage-deflate aktif | Matikan (default) atau ukur dulu |

---

## 10. Best practice (checklist)

- [ ] Auth sebelum `Accept`; tolak dengan status HTTP selagi bisa.
- [ ] Jangan pakai `InsecureSkipVerify` atau pola `"*"`; daftarkan origin spesifik.
- [ ] `SetReadLimit` sesuai protokol aplikasi.
- [ ] Selalu ada satu goroutine pembaca (`Read` loop atau `CloseRead`).
- [ ] Heartbeat ping dengan timeout, interval < idle timeout infrastruktur.
- [ ] Setiap `Write` punya timeout.
- [ ] `defer c.CloseNow()` di setiap handler; `Close` dengan kode yang bermakna (1000, 1001, 1008, 4xxx).
- [ ] Log close code untuk diagnosis (1006 = putus tanpa pamit).
- [ ] Desain protokol aplikasi: field `type`, versi, dan cara resume setelah reconnect.
- [ ] Uji dengan `httptest` + `Dial`, plus uji unit untuk logika protokol.

---

## Ringkasan

- Handshake: `GET` + `Upgrade: websocket` + `Connection: Upgrade` + `Sec-WebSocket-Version: 13` + `Sec-WebSocket-Key` (16 byte base64) → `101` + `Sec-WebSocket-Accept = base64(SHA-1(key + GUID))`. Ini bukti protokol, bukan keamanan.
- Setelah handshake, koneksi di-**hijack** dan HTTP tidak terlibat lagi: middleware, `WriteTimeout`, dan `Shutdown` tidak mengurusnya.
- Frame: FIN, RSV, opcode (text/binary/continuation/close/ping/pong), MASK, panjang 7/16/64 bit (bentuk terpendek), kunci mask, payload. Decoder harus mengecek batas **sebelum** alokasi.
- Client **wajib** mask (melindungi proxy dari cache poisoning); server tidak boleh mask.
- Control frame ≤ 125 byte, tidak difragmentasi, boleh menyelip di tengah pesan. Ping/pong mendeteksi koneksi half-open. Close membawa kode; 1005/1006/1015 tidak pernah dikirim.
- Fragmentasi: text/binary FIN=0 → continuation... → continuation FIN=1. Validasi UTF-8 pada pesan utuh.
- Keamanan: cek `Origin` (CSWSH), batas ukuran pesan, auth sebelum upgrade.
- `coder/websocket`: `Accept`/`Dial`, satu pembaca, `Write` aman konkuren, `wsjson`, `CloseRead` untuk koneksi tulis-saja, `Ping` butuh pembaca, timeout lewat context (error context menutup koneksi), batas default 32 KB.

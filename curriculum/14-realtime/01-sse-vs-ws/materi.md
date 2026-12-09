# SSE vs WebSocket vs Long Polling

Cepat atau lambat, aplikasi web yang kamu bangun akan butuh fitur "realtime": notifikasi pesanan baru, status pembayaran yang berubah sendiri, chat, dashboard yang angkanya bergerak. HTTP biasa bekerja dengan pola **client bertanya, server menjawab**. Masalahnya, untuk fitur realtime yang tahu kapan ada data baru justru **server**.

Ada tiga cara populer untuk "membalik arah" itu: **polling** (short dan long), **Server-Sent Events (SSE)**, dan **WebSocket**. Banyak tim langsung memilih WebSocket karena terdengar paling canggih, lalu kerepotan dengan load balancer, autentikasi, dan reconnect. Padahal untuk sebagian besar kasus, SSE atau long polling sudah cukup dan jauh lebih sederhana dioperasikan.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan perbedaan short polling, long polling, SSE, dan WebSocket dengan analogi sederhana.
- **(Dasar)** Membaca dan menulis format teks SSE (`id:`, `event:`, `data:`, baris kosong).
- **(Dasar)** Menulis endpoint SSE dan long polling sederhana di Go.
- Mengimplementasikan long polling dengan timeout dan pembatalan saat client pergi.
- Membuat SSE yang bisa dilanjutkan setelah putus dengan `Last-Event-ID`.
- Menimbang trade-off: proxy/load balancer, HTTP/2, jumlah koneksi, dan autentikasi.
- Memilih teknik yang tepat untuk notifikasi, chat, dan dashboard live, dengan alasan.

> **Cara membaca topik ini:** mulai dari **🌱 Dasar**, kerjakan dua soal **Pemanasan**, lalu lanjut ke **🔬 Pendalaman**. Detail protokol WebSocket (handshake, frame) dibahas di topik berikutnya; di sini kita fokus memilih alat yang tepat.

---

## 🌱 Dasar

### Analogi: menunggu paket kiriman

Bayangkan kamu menunggu paket dari kurir.

- **Short polling**: kamu menelepon kantor kurir setiap 5 menit. "Paket saya sudah sampai?" "Belum." Telepon ditutup. Lima menit kemudian, telepon lagi. Kebanyakan telepon sia-sia, dan kalau paket datang tepat setelah kamu menutup telepon, kamu baru tahu 5 menit kemudian.
- **Long polling**: kamu menelepon, dan petugas bilang "tunggu di telepon ya". Ia baru menjawab saat paket datang, atau setelah 30 detik bilang "belum ada, silakan telepon lagi". Lebih sedikit telepon sia-sia, dan kabar datang hampir seketika.
- **SSE (Server-Sent Events)**: kamu berlangganan SMS. Satu kali daftar, lalu kurir mengirim kabar **satu arah** setiap ada perkembangan. Kalau HP-mu mati sebentar, setelah nyala kamu bilang "kabar terakhir yang saya terima nomor 12" dan kurir mengirim sisanya.
- **WebSocket**: kamu dan kurir membuka **sambungan telepon yang tidak pernah ditutup**. Dua-duanya bisa bicara kapan saja, ke dua arah.

| | Short polling | Long polling | SSE | WebSocket |
|---|---|---|---|---|
| Arah data | client tanya | client tanya, server menahan jawaban | server → client | dua arah |
| Koneksi | request baru tiap interval | request baru tiap event/timeout | satu response HTTP yang panjang | satu koneksi TCP yang di-*upgrade* |
| Protokol | HTTP biasa | HTTP biasa | HTTP biasa (`text/event-stream`) | protokol sendiri setelah handshake HTTP |
| Latensi | sampai 1 interval | hampir seketika | seketika | seketika |
| Reconnect otomatis di browser | n/a | kamu tulis sendiri | **ya** (`EventSource`) | **tidak**, tulis sendiri |

### Short polling: paling sederhana, paling boros

```js
// di browser
setInterval(async () => {
  const res = await fetch("/api/orders/12/status");
  render(await res.json());
}, 5000);
```

Di server tidak ada yang istimewa, hanya handler GET biasa. Kelebihannya: mudah, bisa di-cache, tidak ada koneksi panjang. Kekurangannya: 10.000 user × 1 request/5 detik = 2.000 request/detik, padahal mungkin hanya 3 yang membawa data baru.

### Long polling: server menahan jawaban

Server menunggu sampai ada data **atau** sampai timeout. Contoh lengkap yang bisa dijalankan:

```go
package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"time"
)

func main() {
	pesan := make(chan string, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case m := <-pesan: // ada data → balas segera
			fmt.Fprint(w, m)
		case <-time.After(200 * time.Millisecond): // terlalu lama → "belum ada apa-apa"
			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done(): // client pergi → berhenti menunggu
		}
	}))
	defer srv.Close()

	poll := func() {
		start := time.Now()
		resp, err := http.Get(srv.URL)
		if err != nil {
			panic(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		fmt.Printf("status=%d body=%q (±%dms)\n", resp.StatusCode, body,
			time.Since(start).Round(100*time.Millisecond).Milliseconds())
	}

	poll() // tidak ada pesan: menunggu sampai timeout

	go func() {
		time.Sleep(100 * time.Millisecond)
		pesan <- "pesanan #12 dikirim"
	}()
	poll() // pesan datang di tengah penantian
}
```

Output:

```
status=204 body="" (±200ms)
status=200 body="pesanan #12 dikirim" (±100ms)
```

Tiga cabang `select` itu adalah inti long polling: **data datang**, **timeout**, dan **client pergi**. Lupa cabang ketiga berarti goroutine handler tetap menunggu untuk client yang sudah lama menutup tab.

### SSE: satu response yang tidak pernah selesai

SSE adalah response HTTP biasa dengan `Content-Type: text/event-stream` yang **tidak ditutup**. Server terus menulis potongan teks dengan format sederhana:

```
id: 12
event: order
data: {"id":12,"status":"dikirim"}

```

Aturannya:

- Setiap baris berbentuk `field: value`.
- Satu event diakhiri **baris kosong**.
- `data:` boleh muncul beberapa kali; di client baris-barisnya digabung dengan `\n`.
- `id:` adalah nomor urut event. Browser mengingatnya, dan saat reconnect mengirim header `Last-Event-ID`.
- `event:` adalah nama event (default `message`).
- Baris yang diawali `:` adalah komentar; biasanya dipakai sebagai *keep-alive*.

Server SSE di Go:

```go
package main

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"
)

func main() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		for i := 1; i <= 3; i++ {
			fmt.Fprintf(w, "id: %d\ndata: harga BTC update ke-%d\n\n", i, i)
			w.(http.Flusher).Flush() // tanpa ini, data tertahan di buffer
			time.Sleep(100 * time.Millisecond)
		}
	}))
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	fmt.Println("Content-Type:", resp.Header.Get("Content-Type"))
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		fmt.Printf("%q\n", sc.Text())
	}
}
```

Output:

```
Content-Type: text/event-stream
"id: 1"
"data: harga BTC update ke-1"
""
"id: 2"
"data: harga BTC update ke-2"
""
"id: 3"
"data: harga BTC update ke-3"
""
```

Di browser, client-nya cukup beberapa baris:

```js
const es = new EventSource("/events");
es.onmessage = (e) => console.log(e.lastEventId, e.data);
es.addEventListener("order", (e) => updateOrder(JSON.parse(e.data)));
// putus? EventSource menyambung ulang sendiri, dengan header Last-Event-ID.
```

Kata kuncinya **`Flush`**. `http.ResponseWriter` menampung output di buffer. Tanpa `Flush`, client baru menerima data saat buffer penuh atau handler selesai, dan untuk SSE itu berarti "tidak pernah".

### WebSocket: sambungan dua arah

WebSocket dimulai sebagai request HTTP dengan header `Upgrade: websocket`. Kalau server setuju, ia membalas `101 Switching Protocols`, lalu koneksi TCP yang sama dipakai untuk protokol WebSocket: dua arah, berbasis pesan, teks atau biner. Contoh dengan library `github.com/coder/websocket`:

```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil) // handshake: HTTP → WebSocket
	if err != nil {
		return
	}
	defer c.CloseNow()
	for {
		_, msg, err := c.Read(context.Background())
		if err != nil {
			return // client menutup koneksi
		}
		c.Write(context.Background(), websocket.MessageText, []byte(strings.ToUpper(string(msg))))
	}
}))
defer srv.Close()

ctx := context.Background()
c, resp, err := websocket.Dial(ctx, srv.URL, nil)
if err != nil {
	panic(err)
}
fmt.Println("status handshake:", resp.StatusCode)
for _, m := range []string{"halo", "apa kabar"} {
	c.Write(ctx, websocket.MessageText, []byte(m))
	_, balasan, _ := c.Read(ctx)
	fmt.Printf("kirim %q → terima %q\n", m, balasan)
}
c.Close(websocket.StatusNormalClosure, "selesai")
```

Output:

```
status handshake: 101
kirim "halo" → terima "HALO"
kirim "apa kabar" → terima "APA KABAR"
```

Cara kerja di balik `Accept` dan `Read` dibahas di topik berikutnya.

### Jadi pakai yang mana?

Aturan praktis untuk mulai:

1. **Server saja yang perlu mengirim update** (notifikasi, progres upload, status pesanan, dashboard)? → **SSE**.
2. **Client juga sering mengirim data lewat jalur yang sama, dengan latensi rendah** (chat dengan indikator "sedang mengetik", game, editor kolaboratif)? → **WebSocket**.
3. **Lingkungan yang tidak ramah koneksi panjang**, atau update sangat jarang? → **long polling** (atau bahkan short polling).

Ingat: pada SSE, client tetap bisa mengirim data ke server lewat **POST biasa**. Chat sederhana pun bisa dibuat dengan SSE + POST.

### Istilah yang perlu dikenal

| Istilah | Arti |
|---|---|
| **Polling** | Client bertanya berulang-ulang. *Short*: langsung dijawab. *Long*: server menahan jawaban sampai ada data atau timeout. |
| **SSE (Server-Sent Events)** | Standar HTML: response HTTP `text/event-stream` yang terus mengalirkan event dari server ke client. |
| **`EventSource`** | API browser untuk SSE. Otomatis reconnect dan mengirim `Last-Event-ID`. |
| **`Last-Event-ID`** | Header yang dikirim client saat reconnect, berisi `id:` event terakhir yang diterima. Server memakainya untuk mengirim event yang terlewat. |
| **WebSocket** | Protokol (RFC 6455) dua arah di atas satu koneksi TCP, dimulai dengan handshake HTTP `Upgrade`. |
| **Upgrade / 101 Switching Protocols** | Mekanisme HTTP/1.1 untuk berganti protokol di koneksi yang sama. |
| **Flush** | Memaksa data di buffer response segera dikirim ke jaringan. |
| **Keep-alive / heartbeat** | Pesan kecil berkala supaya proxy tidak menganggap koneksi menganggur lalu memutusnya. |
| **Fan-out** | Satu event dikirim ke banyak client sekaligus. |
| **Backpressure** | Cara menangani penerima yang lebih lambat dari pengirim. Dibahas di topik Hub. |

### Cek pemahaman

**1.** Kenapa endpoint SSE yang lupa memanggil `Flush` terlihat "tidak mengirim apa-apa"?

<details><summary>Jawaban</summary>

Output `ResponseWriter` ditampung di buffer (beberapa KB di `net/http`). Event kecil tidak memenuhi buffer, dan handler SSE tidak pernah selesai, jadi buffer tidak pernah dikirim. `Flush` memaksa isi buffer dikirim ke client sekarang.

</details>

**2.** Dalam long polling, apa yang terjadi kalau handler tidak memperhatikan `r.Context().Done()`?

<details><summary>Jawaban</summary>

Saat client menutup tab atau membatalkan request, handler tetap menunggu sampai ada data atau timeout. Goroutine, memori, dan (kalau ada) langganan ke sumber event tetap terpakai untuk client yang sudah tidak ada. Dengan ribuan client, ini menjadi kebocoran sumber daya.

</details>

**3.** Dashboard admin menampilkan jumlah order per menit yang diperbarui server. Admin tidak mengirim apa pun lewat jalur realtime. SSE atau WebSocket?

<details><summary>Jawaban</summary>

SSE. Arahnya hanya server → client, browser sudah mengurus reconnect, dan semuanya tetap HTTP biasa (middleware auth, logging, proxy berjalan seperti biasa). WebSocket tidak memberi keuntungan apa pun di sini.

</details>

**4.** Apa gunanya `id:` di event SSE?

<details><summary>Jawaban</summary>

Browser mengingat `id` event terakhir. Kalau koneksi putus, `EventSource` menyambung lagi dan mengirim header `Last-Event-ID: <id>`. Server bisa mengirim ulang event setelah id itu, sehingga client tidak kehilangan event.

</details>

**5.** Apakah chat wajib memakai WebSocket?

<details><summary>Jawaban</summary>

Tidak. Chat bisa dibuat dengan SSE (server → client) ditambah `POST /messages` (client → server). WebSocket lebih efisien kalau client sangat sering mengirim pesan kecil (indikator mengetik, posisi kursor, game), karena tidak ada overhead request HTTP per pesan.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

## 1. Empat teknik, satu masalah

Masalah dasarnya: HTTP adalah protokol **request/response**, dan hanya client yang boleh memulai. Keempat teknik adalah cara berbeda untuk mengakalinya.

```
Short polling           Long polling             SSE                       WebSocket
C ──GET──► S            C ──GET──► S             C ──GET──► S              C ──GET Upgrade──► S
C ◄──[]─── S            │   (server menunggu)    C ◄─200 + header── S      C ◄──101─────────── S
  ...5 detik...         C ◄──[event]── S         C ◄── event 1 ──── S      C ◄══ frame ════► S
C ──GET──► S            C ──GET──► S             C ◄── event 2 ──── S      C ◄══ frame ════► S
C ◄──[event]── S        │   (menunggu lagi)      C ◄── : ping ───── S      C ◄══ ping/pong ═► S
                        C ◄──204 (timeout)── S   ...response tidak         ...bukan HTTP lagi
                                                    pernah selesai
```

Yang membedakan secara mendasar:

- **Siapa yang memegang state "sampai mana client sudah menerima"?** Pada polling, client mengirim cursor (`?after=12`). Pada SSE, browser mengirim `Last-Event-ID` otomatis saat reconnect. Pada WebSocket, **tidak ada mekanisme bawaan**; kamu mendesain sendiri.
- **Apakah tetap HTTP?** Polling dan SSE adalah HTTP biasa dari awal sampai akhir: middleware, status code, header, cookie, HTTP/2, semuanya berlaku. WebSocket hanya memakai HTTP untuk handshake; setelah `101`, semua middleware HTTP-mu sudah tidak relevan.
- **Berapa lama satu request hidup?** Polling: pendek. Long polling: sampai timeout (biasanya 20–60 detik). SSE dan WebSocket: menit sampai jam. Request yang hidup lama mengubah cara kamu memikirkan timeout, deploy, dan load balancer.

---

## 2. Long polling yang benar

### 2.1 Cursor, bukan "kirim yang baru"

Kesalahan paling umum: server menyimpan "pesan baru" per client dan menghapusnya setelah dikirim. Kalau response hilang di jalan (koneksi putus tepat setelah server menulis), pesan itu hilang selamanya.

Polanya yang benar: **client mengirim cursor** (ID terakhir yang ia terima), server mengirim semua yang lebih baru. Kalau response hilang, client mengulang dengan cursor yang sama dan menerima data yang sama lagi. Request menjadi **idempoten**.

```
GET /poll?after=0   → 200 [{id:1},{id:2}]
GET /poll?after=2   → (menunggu... 30 detik) → 204
GET /poll?after=2   → (menunggu... event 3 datang) → 200 [{id:3}]
GET /poll?after=3   → ...
```

### 2.2 Menunggu tanpa kehilangan event

Bagian yang licin adalah celah antara "cek apakah ada event" dan "mulai menunggu". Kalau event datang tepat di celah itu, handler bisa tertidur padahal datanya sudah ada.

```go
// SALAH: event yang di-Append di antara baris 1 dan 2 terlewat
evs := store.Since(after)          // 1. cek → kosong
<-store.WaitForNext()              // 2. mulai menunggu → event barusan tidak membangunkan kita
```

Solusinya: ambil snapshot **dan** channel notifikasi di dalam lock yang sama. Itulah yang dilakukan `EventLog.Since` di soal: ia mengembalikan event plus channel yang akan **ditutup** saat ada Append berikutnya. Menutup channel membangunkan **semua** penunggu sekaligus, cocok untuk fan-out.

```go
func (l *EventLog) Since(after int) ([]Event, <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// ... salin event setelah 'after' ...
	if l.notify == nil {
		l.notify = make(chan struct{})
	}
	return out, l.notify // Append akan close(l.notify) lalu set nil
}
```

Handler long polling menjadi loop sederhana:

```go
timer := time.NewTimer(timeout)
defer timer.Stop()
for {
	evs, wait := log.Since(after)
	if len(evs) > 0 {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(evs)
		return
	}
	select {
	case <-wait: // ada Append: ulangi loop, ambil event-nya
	case <-timer.C:
		w.WriteHeader(http.StatusNoContent)
		return
	case <-r.Context().Done():
		return
	}
}
```

Perhatikan `time.NewTimer` di luar loop: timeout dihitung sejak request datang, bukan di-reset setiap kali dibangunkan.

### 2.3 Memilih timeout

- Lebih pendek dari **idle timeout** proxy/load balancer di depanmu. Nginx `proxy_read_timeout` default 60 detik, AWS ALB idle timeout default 60 detik. Timeout 25–30 detik adalah pilihan aman.
- Lebih pendek dari `http.Server.WriteTimeout` milikmu (lihat bagian 3.4).
- `204 No Content` adalah sinyal yang jelas untuk "tidak ada apa-apa, poll lagi". Sebagian API memilih `200` dengan array kosong; yang penting konsisten.

### 2.4 Client long polling

```go
for {
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"?after="+strconv.Itoa(after), nil)
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err() // dibatalkan pemanggil: bukan error jaringan
		}
		return err // atau: tunggu dengan backoff lalu coba lagi
	}
	// 200 → proses, majukan 'after'; 204 → langsung ulang; lainnya → error
	resp.Body.Close()
}
```

Jebakan client:

- `http.Client.Timeout` **harus lebih besar** dari timeout long poll server. Kalau client timeout 10 detik sementara server menahan 30 detik, setiap poll berakhir error.
- Setelah error (server restart, 502), **jangan langsung mengulang** dalam loop ketat. Pakai backoff dengan jitter (topik Retry), supaya ribuan client tidak menghantam server yang baru bangun secara bersamaan.

---

## 3. SSE lebih dalam

### 3.1 Format wire lengkap

Spesifikasi SSE ada di standar HTML (WHATWG). Aturan parsing yang perlu kamu tahu:

```
: ini komentar, diabaikan                 ← keep-alive
retry: 5000                               ← ubah jeda reconnect browser (ms)
id: 42                                    ← "last event ID" sekarang = 42
event: order                              ← tipe event
data: {"id":42,                           ← data baris 1
data: "status":"paid"}                    ← data baris 2 → digabung dengan "\n"
                                          ← baris kosong = kirim event
```

Detail yang sering salah:

| Aturan | Akibatnya |
|---|---|
| Satu spasi setelah `:` dibuang, **hanya satu** | `data:  x` (dua spasi) menghasilkan `" x"` |
| Baris tanpa `:` dianggap nama field dengan value kosong | `data` sendirian = data kosong |
| Akhir baris boleh `\n`, `\r\n`, atau `\r` | Parser harus menerima ketiganya |
| `id` **menempel**: tetap berlaku untuk event berikutnya sampai diganti | Event tanpa `id:` tetap punya `lastEventId` |
| Event tanpa `data:` tidak dikirim, tapi nama `event:` di-reset | Blok berisi `id:` saja hanya mengubah last event ID |
| Event di akhir stream tanpa baris kosong **dibuang** | Jangan lupa `\n\n` di akhir setiap event |
| Field tak dikenal diabaikan | Aman untuk ekstensi |

Karena `data:` tidak boleh mengandung baris baru mentah, payload JSON biasanya dikirim dalam **satu baris** (`json.Marshal` tidak menghasilkan newline). Kalau data mengandung `\n`, pecah menjadi beberapa baris `data:`, persis seperti `FormatSSE` di Pemanasan 1.

### 3.2 Resume dengan `Last-Event-ID`

```
Browser                                   Server
  │ GET /events                              │
  │ ◄── id: 1 / id: 2 / id: 3 ───────────────│
  │        ✂ koneksi putus (deploy, Wi-Fi)    │
  │  ...jeda `retry` (default beberapa detik)│
  │ GET /events                              │
  │ Last-Event-ID: 3 ───────────────────────►│ cari event > 3
  │ ◄── id: 4 / id: 5 ───────────────────────│
```

Supaya ini bekerja, server harus bisa **mengulang event lama**. Artinya event perlu disimpan, minimal di buffer dalam memori (misalnya 1.000 event terakhir), atau di storage yang lebih tahan lama (Redis Stream, tabel database, Kafka). Kalau `Last-Event-ID` terlalu lama dan event-nya sudah dibuang, kirim event khusus (misalnya `event: reset`) supaya client memuat ulang state penuh lewat REST.

ID harus **naik secara monoton** dan bermakna di semua instance server. ID berupa counter in-memory per proses akan kacau begitu ada dua instance di belakang load balancer: `Last-Event-ID: 50` dari instance A tidak berarti apa-apa bagi instance B.

### 3.3 Handler SSE produksi

```go
func SSEHandler(log *EventLog) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		rc.SetWriteDeadline(time.Time{}) // stream panjang: matikan WriteTimeout untuk request ini

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no") // minta nginx tidak mem-buffer
		w.WriteHeader(http.StatusOK)
		rc.Flush() // kirim header sekarang, supaya client tahu stream sudah terbuka

		last := LastEventID(r)
		ping := time.NewTicker(15 * time.Second)
		defer ping.Stop()
		for {
			evs, wait := log.Since(last)
			for _, e := range evs {
				if _, err := io.WriteString(w, FormatSSE(e)); err != nil {
					return // client sudah pergi
				}
				last, _ = strconv.Atoi(e.ID)
			}
			if err := rc.Flush(); err != nil {
				return
			}
			select {
			case <-wait:
			case <-ping.C:
				io.WriteString(w, ": ping\n\n") // keep-alive untuk proxy
			case <-r.Context().Done():
				return
			}
		}
	}
}
```

`http.NewResponseController` (Go 1.20+) adalah cara modern untuk `Flush`, `SetWriteDeadline`, dan `SetReadDeadline`. Ia juga menembus wrapper `ResponseWriter` dari middleware selama wrapper itu menyediakan method `Unwrap() http.ResponseWriter`. Type assertion `w.(http.Flusher)` gagal (atau diam-diam tidak bekerja) begitu middleware membungkus `w` tanpa meneruskan `Flush`.

### 3.4 Jebakan: `WriteTimeout` memotong stream

`http.Server.WriteTimeout` menetapkan deadline **untuk seluruh response**. Untuk SSE, itu berarti stream dipotong setelah N detik. Program berikut membuktikannya dengan `WriteTimeout` 300ms dan event setiap 150ms:

```go
stream := func(fix bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		if fix {
			rc.SetWriteDeadline(time.Time{}) // nol = tanpa deadline untuk request ini
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 1; i <= 4; i++ {
			fmt.Fprintf(w, "data: %d\n\n", i)
			if err := rc.Flush(); err != nil {
				return
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
}
// ... jalankan http.Server{WriteTimeout: 300 * time.Millisecond} untuk fix=false dan fix=true,
// lalu hitung event yang diterima client.
```

Output:

```
fix=false: event diterima=2 err=unexpected EOF
fix=true: event diterima=4 err=<nil>
```

Di production gejalanya: "SSE kami putus setiap 30 detik persis". Browser menyambung ulang secara otomatis, jadi bug ini sering tidak disadari sampai ada yang melihat log reconnect yang membanjir.

### 3.5 Jebakan lain di jalur SSE

- **Kompresi gzip di middleware** biasanya mem-buffer output sampai cukup besar untuk dikompres. Hasilnya event tertahan. Kecualikan `text/event-stream` dari middleware kompresi, atau pastikan middleware meneruskan `Flush`.
- **Proxy yang mem-buffer response.** Nginx secara default mem-buffer response dari upstream (`proxy_buffering on`). Set `proxy_buffering off` untuk lokasi SSE, atau kirim header `X-Accel-Buffering: no`.
- **Idle timeout proxy/LB.** Kalau tidak ada event selama 60 detik, LB memutus koneksi. Kirim komentar `: ping` setiap 15–30 detik.
- **Batas koneksi per domain di HTTP/1.1.** Browser membatasi sekitar 6 koneksi HTTP/1.1 per origin. Setiap tab yang membuka `EventSource` memakan satu. Buka 6 tab, dan tab ke-7 tidak bisa memuat apa pun dari domain itu. Dengan **HTTP/2**, semua stream berbagi satu koneksi TCP (multiplexing), sehingga masalah ini praktis hilang. Ini alasan kuat untuk menyajikan SSE lewat HTTP/2 (Go otomatis memakai HTTP/2 untuk server TLS).
- **Hanya teks UTF-8.** Data biner harus di-encode (base64), yang menambah ukuran sekitar 33%.

### 3.6 Client SSE di Go

Kadang service backend juga perlu mengonsumsi SSE (misalnya API LLM yang men-*stream* token, atau feed dari service lain). Tidak ada `EventSource` di stdlib, jadi kamu menulis sendiri: GET dengan `Accept: text/event-stream`, parse per baris dengan `bufio`, dan reconnect dengan `Last-Event-ID`. Aturan reconnect dari spesifikasi yang patut ditiru:

- Status **204** berarti server menyuruh **berhenti**, jangan reconnect.
- Status selain 200, atau `Content-Type` yang salah, berarti gagal permanen.
- Stream yang berakhir normal (EOF) atau error jaringan berarti **reconnect** setelah jeda `retry`.

Jangan baca body dengan `io.ReadAll`: stream SSE tidak pernah selesai, jadi `ReadAll` tidak pernah kembali.

---

## 4. WebSocket dalam satu halaman

Detailnya di topik berikutnya. Yang perlu kamu tahu untuk memilih:

- Dimulai dengan `GET` + `Upgrade: websocket` + `Connection: Upgrade`. Server membalas **101**, lalu koneksi TCP dipakai untuk **frame** WebSocket dua arah.
- Berbasis **pesan** (bukan stream byte): teks UTF-8 atau biner.
- Ada **ping/pong** bawaan untuk mendeteksi koneksi mati, dan **close frame** dengan kode status.
- **Tidak ada** reconnect otomatis, resume, maupun ack bawaan. Semua itu kamu desain sendiri di protokol aplikasi (misalnya setiap pesan membawa `seq`, client mengirim `{"type":"resume","after":120}` setelah reconnect).
- API `WebSocket` di browser **tidak bisa** menambahkan header custom seperti `Authorization` saat handshake. Pilihannya: cookie, token di query string (hati-hati, query string sering tercatat di log), token sekali pakai yang diambil lewat REST, atau kirim token sebagai pesan pertama.
- Browser **selalu** mengirim header `Origin`, tapi **tidak** menerapkan CORS ke WebSocket. Server wajib memeriksa `Origin` sendiri; kalau tidak, situs jahat bisa membuka WebSocket ke servermu memakai cookie korban (*Cross-Site WebSocket Hijacking*). `coder/websocket` memeriksanya secara default.

---

## 5. Tabel trade-off

| Aspek | Short polling | Long polling | SSE | WebSocket |
|---|---|---|---|---|
| Arah | C→S tanya | C→S tanya | S→C | dua arah |
| Latensi | ≤ interval | ~seketika | seketika | seketika |
| Overhead per pesan | 1 request HTTP penuh | 1 request HTTP penuh | beberapa byte teks | 2–14 byte header frame |
| Proxy / LB | tanpa masalah | perlu timeout > durasi poll | matikan buffering, keep-alive, timeout panjang | butuh dukungan `Upgrade` (nginx: `proxy_http_version 1.1` + header `Upgrade`/`Connection`), keep-alive |
| HTTP/2 | ya | ya | ya, multiplexing menghapus batas 6 koneksi | umumnya tetap koneksi HTTP/1.1 terpisah per socket |
| Auth | header biasa | header biasa | cookie (EventSource tidak bisa set header); `fetch` streaming bisa | cookie / token di query / pesan pertama |
| Reconnect & resume | tidak relevan | cursor di query | **bawaan** (`retry`, `Last-Event-ID`) | tulis sendiri |
| Biner | ya | ya | tidak (teks) | ya |
| Biaya server per client idle | ~0 di antara request | 1 goroutine + koneksi selama menunggu | 1 goroutine + koneksi | 1–2 goroutine + koneksi + buffer |
| Middleware HTTP (auth, log, metrics) | berlaku | berlaku | berlaku | hanya saat handshake |
| Deploy / restart | tidak terasa | poll berikutnya ke instance baru | browser reconnect otomatis | semua client putus, harus reconnect sendiri |

Catatan skala koneksi: goroutine Go murah (stack awal beberapa KB), jadi 10.000–100.000 koneksi panjang per instance masih wajar. Batas yang lebih sering kena adalah **file descriptor** (`ulimit -n`), memori buffer per koneksi (buffer baca/tulis, buffer kompresi WebSocket bisa ratusan KB), dan **kapasitas koneksi load balancer**.

---

## 6. Memilih untuk kasus nyata

### Notifikasi (bell icon, "pesanan dibayar")

**SSE.** Satu arah, frekuensi rendah, perlu resume setelah putus (notifikasi tidak boleh hilang). Simpan notifikasi di database dengan ID naik, jadikan ID itu `id:` SSE. Saat reconnect, `Last-Event-ID` langsung menjadi query `WHERE id > ?`. Kalau infrastrukturnya tidak mengizinkan koneksi panjang, long polling dengan cursor yang sama bisa menjadi fallback.

### Chat

- **Chat sederhana** (customer support, komentar live): SSE untuk menerima + `POST` untuk mengirim. Semua lewat HTTP biasa: auth, rate limit, dan validasi memakai middleware yang sudah ada.
- **Chat kaya** (indikator mengetik, read receipt, presence, ribuan pesan kecil): **WebSocket**. Overhead per pesan kecil, dan dua arah dalam satu koneksi. Konsekuensinya, kamu perlu mendesain protokol pesan (`type`, `seq`, ack), reconnect, dan resume sendiri.

### Dashboard live (metrik, harga, status server)

**SSE.** Server mendorong snapshot atau delta secara berkala. Kalau update sangat sering (puluhan per detik), **jangan kirim setiap perubahan**. Gabungkan (*coalesce*) dan kirim snapshot terbaru setiap 500ms–1 detik. Mata manusia tidak membutuhkan 100 update per detik, dan client yang lambat tidak menumpuk antrean.

### Game multiplayer, editor kolaboratif, trading terminal

**WebSocket.** Dua arah, latensi rendah, pesan kecil sangat sering, sering biner.

### Pohon keputusan

```
Client perlu sering mengirim data dengan latensi rendah lewat jalur yang sama?
├── ya  → WebSocket
└── tidak
    ├── Update perlu sampai < 1 detik?
    │   ├── ya → SSE (fallback: long polling bila koneksi panjang dilarang)
    │   └── tidak → short polling (+ ETag/If-None-Match) mungkin sudah cukup
    └── Data biner berukuran besar? → WebSocket, atau notifikasi lewat SSE + unduh via HTTP
```

---

## 7. Jebakan production (ringkasan)

| Gejala | Penyebab | Solusi |
|---|---|---|
| SSE "tidak mengirim apa-apa" sampai handler selesai | Tidak `Flush`, atau gzip/proxy mem-buffer | `rc.Flush()`, kecualikan dari gzip, `X-Accel-Buffering: no` |
| SSE/long poll putus tepat setiap N detik | `WriteTimeout` server atau idle timeout LB | `rc.SetWriteDeadline(time.Time{})`, keep-alive `: ping`, timeout poll < idle timeout |
| Event hilang setelah reconnect | Server tidak menyimpan event / tidak membaca `Last-Event-ID` | Buffer/stream event dengan ID monoton, replay dari ID |
| Event terkirim dua kali | Client tidak mendeduplikasi setelah replay | Deduplikasi berdasarkan ID di client |
| Goroutine & memori naik terus | Handler tidak berhenti saat `r.Context().Done()` | Selalu `select` pada `r.Context().Done()` |
| Tab ke-7 tidak bisa memuat halaman | Batas ~6 koneksi HTTP/1.1 per origin | HTTP/2, atau satu koneksi SSE dibagi antar tab |
| Setelah deploy, server baru langsung kelebihan beban | Semua client reconnect serentak | `retry:` dengan jitter, backoff di client, rolling deploy |
| Situs lain bisa membuka WebSocket atas nama user | `Origin` tidak dicek (CSWSH) | Validasi `Origin` (default di `coder/websocket`) |
| Long poll client selalu error timeout | `http.Client.Timeout` < timeout server | Timeout client > timeout poll server |

---

## 8. Best practice (checklist)

- [ ] Pilih teknik paling sederhana yang memenuhi kebutuhan; WebSocket bukan default.
- [ ] Event punya **ID monoton** dari sumber bersama (database/stream), bukan counter per proses.
- [ ] Endpoint SSE: `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `Flush` setiap event, keep-alive berkala, tanpa write deadline.
- [ ] Long polling: cursor di query, timeout < idle timeout LB, `204` saat kosong, berhenti saat client pergi.
- [ ] Semua handler panjang `select` pada `r.Context().Done()`.
- [ ] Client: reconnect dengan backoff + jitter, deduplikasi berdasarkan ID, hormati `204` (berhenti).
- [ ] Uji di balik proxy yang sama dengan production (nginx/ALB/Cloudflare): buffering dan timeout sering berbeda dari lokal.
- [ ] Pantau jumlah koneksi aktif dan laju reconnect sebagai metrik.

---

## Ringkasan

- **Short polling**: sederhana, boros, latensi sampai satu interval. **Long polling**: server menahan jawaban sampai ada data, timeout, atau client pergi; pakai cursor supaya idempoten.
- **SSE**: response HTTP `text/event-stream` yang terus mengalir, satu arah server → client. Format teks `id:`/`event:`/`data:` + baris kosong. Browser reconnect otomatis dan mengirim `Last-Event-ID`.
- **WebSocket**: handshake HTTP `Upgrade` → 101 → protokol frame dua arah. Tidak ada reconnect, resume, atau ack bawaan. Wajib cek `Origin`.
- Di Go: `Flush` (lewat `http.NewResponseController`), matikan write deadline untuk stream panjang, dan selalu dengarkan `r.Context().Done()`.
- Trade-off utama ada di **infrastruktur**: buffering proxy, idle timeout, batas koneksi HTTP/1.1 (hilang di HTTP/2), dan cara autentikasi.
- Notifikasi dan dashboard → **SSE**. Chat sederhana → SSE + POST. Chat kaya, game, kolaborasi → **WebSocket**. Lingkungan yang membatasi koneksi panjang → **long polling**.

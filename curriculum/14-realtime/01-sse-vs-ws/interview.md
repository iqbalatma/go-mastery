# Interview: SSE vs WebSocket vs Long Polling

Pertanyaan "bagaimana kamu membuat fitur realtime?" adalah favorit di interview system design dan backend. Interviewer jarang ingin mendengar "pakai WebSocket". Mereka ingin melihat apakah kamu bisa **memilih** dengan alasan, dan apakah kamu tahu masalah operasional yang muncul saat koneksi hidup berjam-jam.

---

## Pertanyaan Konseptual

### Jelaskan perbedaan short polling, long polling, SSE, dan WebSocket.

<details><summary>Lihat jawaban</summary>

- **Short polling**: client mengirim request berkala; server langsung menjawab, ada data atau tidak. Sederhana dan cache-friendly, tapi boros dan latensinya sampai satu interval.
- **Long polling**: client mengirim request; server **menahan** jawaban sampai ada data atau timeout, lalu client langsung mengirim request berikutnya. Latensi hampir seketika, tetap HTTP biasa.
- **SSE**: satu response HTTP `text/event-stream` yang tidak pernah selesai; server menulis event teks kapan saja. Satu arah (server → client). Browser (`EventSource`) reconnect otomatis dan mengirim `Last-Event-ID`.
- **WebSocket**: handshake HTTP `Upgrade` → `101 Switching Protocols`, lalu koneksi TCP dipakai untuk frame dua arah, teks atau biner. Tidak ada reconnect atau resume bawaan.

Poin plus: sebutkan bahwa polling dan SSE **tetap HTTP** (middleware, auth, HTTP/2 berlaku), sedangkan WebSocket keluar dari HTTP setelah handshake.

</details>

### Kapan kamu memilih SSE dibanding WebSocket?

<details><summary>Lihat jawaban</summary>

SSE ketika data mengalir **dari server ke client** dan client jarang mengirim, atau cukup mengirim lewat request HTTP biasa: notifikasi, progres job, status pesanan, dashboard, streaming token LLM.

Alasannya:

- Reconnect dan resume (`Last-Event-ID`) sudah bawaan browser.
- Tetap HTTP: auth middleware, rate limit, logging, tracing, dan HTTP/2 multiplexing berjalan seperti biasa.
- Lebih mudah lewat proxy dan CDN (cukup matikan buffering).

WebSocket ketika client **sering** mengirim pesan kecil dengan latensi rendah lewat jalur yang sama (game, editor kolaboratif, chat dengan presence/typing), atau butuh data biner.

</details>

### Bagaimana SSE menangani koneksi yang putus?

<details><summary>Lihat jawaban</summary>

`EventSource` menyambung ulang otomatis setelah jeda (default beberapa detik, bisa diubah server dengan field `retry:` dalam milidetik). Saat menyambung, browser mengirim header `Last-Event-ID` berisi `id:` event terakhir yang diterima. Server membaca header itu dan mengirim ulang event setelah ID tersebut.

Syaratnya di sisi server: event disimpan (buffer, Redis Stream, tabel), ID naik monoton dan konsisten di semua instance. Kalau ID sudah terlalu lama dan event-nya sudah dibuang, server mengirim sinyal "reset" supaya client memuat ulang state penuh.

Server bisa menyuruh client **berhenti** reconnect dengan membalas `204 No Content`.

</details>

### Apa saja yang perlu diperhatikan agar SSE bekerja di balik nginx atau load balancer?

<details><summary>Lihat jawaban</summary>

- **Buffering**: nginx mem-buffer response upstream secara default. Matikan dengan `proxy_buffering off` atau header `X-Accel-Buffering: no`. Middleware gzip juga bisa menahan event.
- **Idle timeout**: nginx `proxy_read_timeout` dan AWS ALB idle timeout default-nya 60 detik. Kirim komentar `: ping` berkala (15–30 detik).
- **Write timeout server Go**: `http.Server.WriteTimeout` memotong stream. Matikan per request dengan `http.NewResponseController(w).SetWriteDeadline(time.Time{})`.
- **Flush** setelah setiap event.
- **HTTP/2**: di HTTP/1.1 browser membatasi sekitar 6 koneksi per origin, dan setiap tab SSE memakan satu. HTTP/2 multiplexing menghilangkan masalah ini.

</details>

### Bagaimana autentikasi untuk SSE dan WebSocket dari browser?

<details><summary>Lihat jawaban</summary>

Baik `EventSource` maupun `new WebSocket()` **tidak bisa** menambahkan header custom seperti `Authorization`. Opsi yang umum:

1. **Cookie** (session/HttpOnly). Paling sederhana. Untuk WebSocket wajib disertai **cek `Origin`** untuk mencegah Cross-Site WebSocket Hijacking.
2. **Token di query string**. Mudah, tapi URL sering tercatat di access log, riwayat browser, dan header `Referer`. Kalau terpaksa, pakai token **sekali pakai berumur pendek** yang diambil lewat REST sesaat sebelum connect.
3. **Token sebagai pesan pertama** (WebSocket): server menerima koneksi, lalu menutupnya bila pesan pertama bukan auth yang valid dalam beberapa detik.
4. Untuk SSE, `fetch()` dengan `ReadableStream` bisa memakai header `Authorization`, tapi kehilangan reconnect otomatis `EventSource`.

Jangan lupa: token bisa kedaluwarsa saat koneksi masih hidup. Tentukan kebijakannya (putus saat expired, atau refresh lewat pesan).

</details>

### Kenapa WebSocket tidak terkena CORS, dan apa akibatnya?

<details><summary>Lihat jawaban</summary>

CORS adalah mekanisme browser untuk `fetch`/XHR. Handshake WebSocket tidak tunduk pada CORS: browser akan membuka koneksi ke domain mana pun dan **mengirim cookie** domain tujuan. Browser memang selalu mengirim header `Origin`, tapi yang harus memeriksanya adalah **server**.

Akibatnya, tanpa cek `Origin`, halaman di `evil.com` bisa membuka WebSocket ke `api.bank.com` memakai cookie korban, lalu membaca dan mengirim pesan atas nama korban (CSWSH). `coder/websocket` menolak origin lintas domain secara default; `OriginPatterns` dipakai untuk mengizinkan domain tertentu secara eksplisit.

</details>

### Bagaimana long polling yang benar didesain agar tidak kehilangan event?

<details><summary>Lihat jawaban</summary>

- **Cursor dari client**: `GET /poll?after=<id terakhir>`. Server mengirim semua event dengan ID lebih besar. Kalau response hilang, client mengulang dengan cursor yang sama, sehingga request idempoten.
- **Tidak ada celah antara cek dan tunggu**: ambil snapshot event dan channel notifikasi di dalam lock yang sama. Kalau tidak, event yang datang di antara keduanya tidak membangunkan handler.
- **Tiga jalan keluar**: data datang (200), timeout (204), client pergi (`r.Context().Done()`, langsung return).
- **Timeout** lebih pendek dari idle timeout LB, dan `http.Client.Timeout` di sisi client lebih panjang dari timeout server.

</details>

### Berapa banyak koneksi SSE/WebSocket yang bisa ditangani satu server Go? Apa yang membatasi?

<details><summary>Lihat jawaban</summary>

Goroutine murah (stack awal beberapa KB), jadi puluhan sampai ratusan ribu koneksi per instance masih realistis. Yang biasanya membatasi:

- **File descriptor** (`ulimit -n`), satu per koneksi.
- **Memori per koneksi**: buffer baca/tulis `bufio`, antrean pesan per client, dan buffer kompresi WebSocket (bisa ratusan KB per koneksi bila kompresi aktif).
- **Load balancer**: batas koneksi bersamaan dan idle timeout.
- **Fan-out CPU**: mengirim satu event ke 100 ribu client berarti 100 ribu write.
- **Reconnect storm**: setelah deploy, semua client menyambung bersamaan. Mitigasi: jitter di `retry`, rolling deploy, rate limit handshake.

Jawaban yang baik menyebut bahwa angka pastinya harus diukur dengan load test, bukan ditebak.

</details>

### Apa yang terjadi pada koneksi SSE dan WebSocket saat kamu melakukan deploy?

<details><summary>Lihat jawaban</summary>

Semua koneksi ke instance lama putus. `http.Server.Shutdown` **tidak** menunggu koneksi yang di-hijack (WebSocket) dan akan menunggu handler SSE yang tidak pernah selesai sampai context shutdown habis. Jadi kamu perlu sinyal sendiri: saat shutdown, tutup stream SSE (browser reconnect ke instance lain) dan kirim close frame `1001 Going Away` atau `1012 Service Restart` ke client WebSocket.

Di sisi client: SSE reconnect otomatis; WebSocket harus punya logika reconnect + backoff + resume. Tambahkan jitter supaya tidak terjadi thundering herd ke instance baru.

</details>

---

## Tebak Output

### Event apa saja yang diterima `EventSource` dari stream ini?

```
id: 1
data: a

event: x

data: b
data:

```

<details><summary>Lihat jawaban</summary>

Dua event (dicetak dengan parser dari Soal 1):

```
{ID:1 Event:message Data:a}
{ID:1 Event:message Data:b
}
```

- Event pertama: `id` 1, nama default `message`, data `a`.
- Blok `event: x` tidak punya `data:`, jadi **tidak dikirim**, dan nama `x` di-reset.
- Event kedua tidak punya `id:`, tapi last event ID **tetap 1** (menempel). Data-nya `"b\n"`: baris `data:` kosong menambahkan baris baru, dan hanya satu `\n` terakhir yang dibuang.

</details>

### Data apa yang diterima client?

```go
fmt.Fprintf(w, "data: %s\n\n", "baris1\nbaris2")
```

<details><summary>Lihat jawaban</summary>

```
"baris1"
```

String yang ditulis menjadi `data: baris1\nbaris2\n\n`. Baris `baris2` dibaca sebagai **field** bernama `baris2` tanpa value, dan field tak dikenal diabaikan. Data multi-baris harus dipecah menjadi beberapa baris `data:` (atau di-encode, misalnya dengan JSON satu baris).

</details>

### Apa yang dicetak program ini?

```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprint(w, "data: halo\n\n")
	time.Sleep(time.Second)
}))
defer srv.Close()
c := &http.Client{Timeout: 300 * time.Millisecond}
_, err := c.Get(srv.URL)
fmt.Println(err)
```

<details><summary>Lihat jawaban</summary>

```
Get "http://127.0.0.1:57537": context deadline exceeded (Client.Timeout exceeded while awaiting headers)
```

(Nomor port berbeda di setiap run.) Handler tidak memanggil `Flush`, jadi bahkan **header** pun belum dikirim: semuanya masih di buffer. Client menunggu header lebih dari 300ms lalu timeout. Ada dua pelajaran: SSE wajib flush, dan `http.Client.Timeout` mencakup seluruh request termasuk membaca body, sehingga tidak cocok untuk stream panjang. Gunakan context atau timeout per tahap (`Transport.ResponseHeaderTimeout`).

</details>

---

## Live Coding

### Tulis handler long polling `GET /poll?after=N` dengan timeout dan pembatalan.

<details><summary>Lihat jawaban</summary>

```go
func LongPoll(log *EventLog, timeout time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		after := 0
		if v := r.URL.Query().Get("after"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				http.Error(w, "after tidak valid", http.StatusBadRequest)
				return
			}
			after = n
		}
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		for {
			evs, wait := log.Since(after) // snapshot + channel dalam satu lock
			if len(evs) > 0 {
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(evs)
				return
			}
			select {
			case <-wait:
			case <-timer.C:
				w.WriteHeader(http.StatusNoContent)
				return
			case <-r.Context().Done():
				return
			}
		}
	}
}
```

Hal yang dinilai:

- Validasi input (400).
- Tidak ada celah race antara cek dan tunggu.
- Timer dibuat sekali, bukan `time.After` di setiap iterasi (yang me-reset timeout setiap kali dibangunkan).
- Berhenti saat client pergi.
- Bisa menjelaskan pilihan 204 vs 200 dengan array kosong.

</details>

### Tulis handler SSE yang mendukung resume dan keep-alive.

<details><summary>Lihat jawaban</summary>

```go
func Stream(log *EventLog) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		rc.SetWriteDeadline(time.Time{})
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		rc.Flush()

		last, _ := strconv.Atoi(r.Header.Get("Last-Event-ID"))
		ping := time.NewTicker(15 * time.Second)
		defer ping.Stop()
		for {
			evs, wait := log.Since(last)
			for _, e := range evs {
				fmt.Fprintf(w, "id: %s\ndata: %s\n\n", e.ID, e.Data) // Data harus satu baris
				last, _ = strconv.Atoi(e.ID)
			}
			if err := rc.Flush(); err != nil {
				return
			}
			select {
			case <-wait:
			case <-ping.C:
				io.WriteString(w, ": ping\n\n")
			case <-r.Context().Done():
				return
			}
		}
	}
}
```

Poin yang biasanya ditanyakan lanjut: bagaimana jika ada 3 instance di belakang LB (ID harus dari sumber bersama, event dibagikan lewat pub/sub), bagaimana membatasi buffer replay, dan bagaimana menutup semua stream saat shutdown.

</details>

---

## Tips Interview

**Apa yang dicari interviewer**

- Kamu memulai dari **kebutuhan** (arah data, frekuensi, latensi, perlu resume?) sebelum menyebut teknologi.
- Kamu tahu SSE ada dan kapan ia lebih baik dari WebSocket. Banyak kandidat tidak tahu.
- Kamu memikirkan **operasional**: proxy buffering, idle timeout, deploy, reconnect storm, batas file descriptor.
- Kamu mendesain **resume**: ID monoton, `Last-Event-ID`/cursor, deduplikasi di client.
- Kamu menyebut **keamanan**: auth tanpa header custom, cek `Origin` untuk WebSocket.

**Red flag yang harus dihindari**

- "Realtime berarti WebSocket" tanpa membandingkan alternatif.
- Tidak menyebut apa yang terjadi saat koneksi putus, atau mengira WebSocket reconnect sendiri.
- Handler streaming tanpa `Flush` dan tanpa memperhatikan `r.Context().Done()`.
- Menaruh token panjang umur di query string tanpa menyadari risikonya.
- ID event berupa counter in-memory di sistem multi-instance.

**Cara menjelaskan dengan meyakinkan**

- Pakai pohon keputusan: "Apakah client perlu sering mengirim lewat jalur yang sama? Tidak → SSE. Ya → WebSocket. Infrastruktur melarang koneksi panjang → long polling."
- Ceritakan jebakan nyata: "Stream kami putus setiap 30 detik persis. Ternyata `WriteTimeout` server. Sejak itu handler streaming mematikan write deadline lewat `ResponseController`."
- Untuk skala, sebutkan apa yang diukur (koneksi aktif, laju reconnect, latensi fan-out) dan bagaimana event dibagikan antar instance (Redis Pub/Sub, NATS). Detailnya dibahas di topik Hub.

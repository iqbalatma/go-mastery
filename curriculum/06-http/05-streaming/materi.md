# Streaming & Server-Sent Events

Kebanyakan handler bekerja dengan pola "hitung semuanya, lalu kirim sekaligus". Tapi ada banyak kasus di mana pola itu buruk: progress job panjang, notifikasi real-time, harga yang berubah tiap detik, ekspor jutaan baris, jawaban LLM yang keluar kata per kata, upload file berukuran gigabyte. Untuk semua itu kamu perlu **streaming**: mengirim (atau menerima) data sedikit demi sedikit selama request masih berlangsung. Topik ini membahas cara melakukannya dengan `net/http` saja: Flush, chunked encoding, Server-Sent Events, NDJSON, deteksi client yang pergi, dan interaksinya dengan timeout server.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan kenapa data yang ditulis handler tidak langsung sampai ke client, dan memakai `Flush` untuk mengirimnya sekarang.
- **(Dasar)** Menulis endpoint Server-Sent Events sederhana dan membaca formatnya.
- **(Dasar)** Menghentikan handler streaming saat client menutup koneksi lewat `r.Context()`.
- Menjelaskan chunked transfer encoding dan kapan Go memakainya.
- Menjalankan stream panjang di server yang punya `WriteTimeout`, dengan write deadline per pesan.
- Menerima upload besar secara streaming dengan batas ukuran.
- Memilih format yang tepat: SSE, NDJSON, atau WebSocket.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: keran dan ember

Bayangkan handler kamu mengisi air untuk client. Di antara handler dan client ada **ember** (buffer). Setiap `w.Write` menuang air ke ember. Ember baru dituang ke pipa menuju client kalau:

1. embernya **penuh**, atau
2. handler **selesai** (return), atau
3. kamu **sengaja menuangnya**: itulah `Flush`.

Untuk response biasa, ember ini bagus: banyak tulisan kecil digabung menjadi sedikit paket jaringan. Tapi untuk streaming, ember membuat client menunggu sampai semuanya selesai, dan itu justru yang ingin dihindari.

### Tanpa Flush vs dengan Flush

Handler ini menulis satu baris setiap 300 ms. Client mencetak kapan setiap baris *tiba*.

```go
func progress(flush bool) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        rc := http.NewResponseController(w)
        for i := 1; i <= 3; i++ {
            fmt.Fprintf(w, "langkah %d selesai\n", i)
            if flush {
                rc.Flush() // tuang ember sekarang
            }
            time.Sleep(300 * time.Millisecond)
        }
    }
}
```

Output (client membaca per baris dengan `bufio.Scanner`, Go 1.26):

```
tanpa Flush:
[900ms] langkah 1 selesai
[900ms] langkah 2 selesai
[900ms] langkah 3 selesai
dengan Flush:
[0s] langkah 1 selesai
[300ms] langkah 2 selesai
[600ms] langkah 3 selesai
```

Tanpa Flush, ketiga baris menunggu di ember sampai handler selesai di detik ke-0,9. Dengan Flush, setiap baris dikirim saat itu juga.

`http.NewResponseController(w)` (Go 1.20+) adalah cara modern memanggil Flush. Cara lama, `w.(http.Flusher).Flush()`, gagal kalau `w` dibungkus middleware yang tidak meneruskan method `Flush`. `ResponseController` bisa "membuka bungkus" lewat method `Unwrap()`, dan mengembalikan error `http.ErrNotSupported` (bukan panic) kalau memang tidak bisa.

### Server-Sent Events: format teks paling sederhana untuk push

**Server-Sent Events (SSE)** adalah standar browser untuk menerima aliran event dari server lewat satu request HTTP biasa. Formatnya teks polos:

```
id: 1
event: harga
data: {"btc": 1001}

id: 2
event: harga
data: {"btc": 1002}

```

Aturannya:

- Setiap baris berbentuk `nama: nilai`.
- **Baris kosong** menandai akhir satu event.
- `data:` adalah isinya (boleh beberapa baris `data:`, digabung dengan newline).
- `event:` nama event (opsional, default `message`).
- `id:` nomor event, dipakai browser untuk melanjutkan setelah koneksi putus.
- `retry:` jeda reconnect dalam milidetik.
- Baris yang diawali `:` adalah komentar, biasanya untuk *heartbeat*.

Handler SSE minimal:

```go
func harga(w http.ResponseWriter, r *http.Request) {
    w.Header().Set("Content-Type", "text/event-stream")
    w.Header().Set("Cache-Control", "no-cache")
    rc := http.NewResponseController(w)
    for i := 1; i <= 3; i++ {
        fmt.Fprintf(w, "id: %d\nevent: harga\ndata: {\"btc\": %d}\n\n", i, 1000+i)
        rc.Flush()
        time.Sleep(100 * time.Millisecond)
    }
}
```

Client membaca per baris (dicetak dengan `%q`):

```
text/event-stream
"id: 1"
"event: harga"
"data: {\"btc\": 1001}"
""
"id: 2"
...
```

Di browser, cukup:

```js
const es = new EventSource("/harga");
es.addEventListener("harga", (e) => console.log(JSON.parse(e.data)));
```

Browser otomatis reconnect kalau koneksi putus, dan mengirim header `Last-Event-ID` berisi `id` terakhir yang diterimanya.

### Mendeteksi client yang pergi

Handler streaming bisa berjalan lama. Kalau user menutup tab, handler harus berhenti, kalau tidak goroutine dan resource-nya terus hidup. Sinyalnya adalah `r.Context()`:

```go
selesai := make(chan string, 1)
h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    rc := http.NewResponseController(w)
    tick := time.NewTicker(100 * time.Millisecond)
    defer tick.Stop()
    n := 0
    for {
        select {
        case <-r.Context().Done(): // client menutup koneksi
            selesai <- fmt.Sprintf("client pergi setelah %d pesan: %v", n, r.Context().Err())
            return
        case <-tick.C:
            n++
            fmt.Fprintf(w, "data: %d\n\n", n)
            rc.Flush()
        }
    }
})
// client memakai context dengan timeout 350 ms, lalu membaca sampai error
```

Output:

```
client: context deadline exceeded
server: client pergi setelah 3 pesan: context canceled
```

Di sisi server, context request dibatalkan (`context canceled`) begitu server mendeteksi koneksi tertutup. Pola `select` dengan `r.Context().Done()` adalah inti setiap handler streaming.

### Streaming ke arah sebaliknya: membaca body besar

`r.Body` juga stream. Jangan menampung semuanya di memori dengan `io.ReadAll` kalau ukurannya bisa besar. Alirkan langsung ke tujuan:

```go
func upload(w http.ResponseWriter, r *http.Request) {
    r.Body = http.MaxBytesReader(w, r.Body, 100<<20) // batas 100 MiB
    f, err := os.CreateTemp("", "upload-*")
    if err != nil { ... }
    defer f.Close()
    n, err := io.Copy(f, r.Body) // dibaca dan ditulis per potongan kecil
    ...
}
```

`io.Copy` memakai buffer kecil berulang kali, jadi memori yang dipakai tetap kecil walaupun file-nya berukuran gigabyte.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Streaming** | Mengirim/menerima data bertahap selama request berlangsung, bukan sekaligus di akhir. |
| **Buffer** | Penampung sementara sebelum data benar-benar dikirim ("ember"). |
| **Flush** | Memaksa isi buffer dikirim sekarang. |
| **`http.ResponseController`** | Pembantu Go 1.20+ untuk Flush, deadline baca/tulis, dan Hijack, yang bisa menembus wrapper. |
| **Chunked transfer encoding** | Cara HTTP/1.1 mengirim body yang panjangnya belum diketahui: potongan demi potongan, masing-masing diawali ukurannya. |
| **Content-Length** | Header berisi panjang body dalam byte, hanya bisa dikirim jika panjangnya diketahui sejak awal. |
| **SSE** (Server-Sent Events) | Format teks `text/event-stream` untuk push satu arah server → client, didukung `EventSource` di browser. |
| **Heartbeat** | Pesan kecil berkala (komentar `: ping`) agar koneksi tidak dianggap mati oleh proxy/load balancer. |
| **NDJSON** | Newline-Delimited JSON: satu nilai JSON per baris. |
| **Write deadline** | Batas waktu absolut untuk menulis ke koneksi; lewat dari itu, Write gagal. |
| **Backpressure** | Kondisi ketika penerima lebih lambat dari pengirim, sehingga pengirim harus menunggu atau membuang data. |

### Cek pemahaman

**1.** Handler menjalankan loop 3 kali: tulis satu baris pendek, lalu `time.Sleep(time.Second)`. Tidak ada Flush. Kapan client menerima baris pertama?

<details><summary>Jawaban</summary>

Sekitar detik ke-3, saat handler selesai. Ketiga baris (total jauh di bawah 2 KB) tertahan di buffer response sampai handler return, persis seperti contoh "tanpa Flush" di atas.

</details>

**2.** Apa yang menandai akhir satu event di SSE?

<details><summary>Jawaban</summary>

Satu baris kosong (`\n\n` setelah baris terakhir event). Tanpa baris kosong, browser belum mengirim event ke JavaScript.

</details>

**3.** Kenapa `http.NewResponseController(w).Flush()` lebih aman daripada `w.(http.Flusher).Flush()`?

<details><summary>Jawaban</summary>

Type assertion akan panic (atau gagal dengan bentuk `, ok`) jika `w` adalah wrapper middleware yang tidak mengimplementasikan `Flush`. `ResponseController` mencoba `Unwrap()` untuk mencari writer asli dan mengembalikan `http.ErrNotSupported` jika tetap tidak bisa.

</details>

**4.** Bagaimana handler streaming tahu bahwa user sudah menutup tab?

<details><summary>Jawaban</summary>

`r.Context().Done()` tertutup saat server mendeteksi koneksi client tertutup. Selain itu, `Write` atau `Flush` ke koneksi yang sudah mati akan mengembalikan error. Handler harus memeriksa keduanya dan berhenti.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Lapisan buffer di dalam ResponseWriter

`http.ResponseWriter` milik server HTTP/1.1 (tipe internal `*http.response`) punya dua lapis buffer:

```
handler: w.Write(p)
   │
   ▼
┌──────────────────────────────┐
│ w.w  bufio.Writer (2048 byte) │  ← "bufferBeforeChunkingSize"
│   menampung awal body, supaya │
│   Content-Length bisa dihitung│
└──────────────┬───────────────┘
               ▼
┌──────────────────────────────┐
│ chunkWriter                   │  menulis header saat pertama dibutuhkan,
│   + framing chunked bila perlu│  lalu membungkus data dengan ukuran chunk
└──────────────┬───────────────┘
               ▼
┌──────────────────────────────┐
│ conn.bufw  bufio.Writer (4KB) │
└──────────────┬───────────────┘
               ▼
           net.Conn (TCP)
```

`Flush` mendorong data melewati **semua** lapisan sampai ke socket. Saat handler return, server melakukan hal yang sama secara otomatis.

### Kapan Content-Length, kapan chunked

Keputusannya diambil saat header benar-benar dikirim:

- Jika handler **selesai** sebelum buffer pertama (2048 byte) penuh dan tanpa Flush, server tahu panjang total body dan mengirim `Content-Length`.
- Jika buffer penuh, atau handler memanggil `Flush`, panjang total belum diketahui. Untuk HTTP/1.1 server memakai `Transfer-Encoding: chunked`.

Hasil uji di Go 1.26 (handler menulis `n` byte lalu return):

```
n=2000  ContentLength=2000  TransferEncoding=[]
n=2048  ContentLength=2048  TransferEncoding=[]
n=2049  ContentLength=-1    TransferEncoding=[chunked]
n=4000  ContentLength=-1    TransferEncoding=[chunked]
```

Kalau kamu menyetel `Content-Length` sendiri, server tidak memakai chunked, dan kamu **wajib** menulis tepat sebanyak itu.

---

## 2. Chunked transfer encoding di kabel

Handler `Write("halo")`, `Flush()`, `Write(" dunia")`, lalu return. Byte mentah yang diterima client (dibaca dengan `net.Dial`, baris dipisah `\r\n`, header `Date` dihilangkan):

```
"HTTP/1.1 200 OK"
"Content-Type: text/plain; charset=utf-8"
"Connection: close"
"Transfer-Encoding: chunked"
""
"4"
"halo"
"6"
" dunia"
"0"
""
""
```

Setiap chunk = ukuran dalam **heksadesimal**, `\r\n`, data, `\r\n`. Chunk berukuran `0` menandai akhir body. Client Go (`http.Client`) membuka framing ini secara otomatis, jadi `resp.Body` hanya berisi `halo dunia`, dan `resp.ContentLength` bernilai `-1`.

Hal penting:

- Batas chunk **bukan** batas pesan. Proxy boleh menggabung atau memecah chunk. Jangan merancang protokol yang bergantung pada "satu Write = satu chunk = satu pesan di client". Itulah kenapa SSE dan NDJSON punya delimiter sendiri (baris kosong / newline).
- HTTP/2 tidak memakai chunked encoding. Ia punya DATA frame sendiri, tapi `Flush` tetap bekerja sama dari sudut pandang handler.

---

## 3. http.ResponseController

```go
rc := http.NewResponseController(w)
rc.Flush() error
rc.SetWriteDeadline(t time.Time) error
rc.SetReadDeadline(t time.Time) error
rc.EnableFullDuplex() error   // Go 1.21+: baca body sambil menulis response (HTTP/1.1)
rc.Hijack() (net.Conn, *bufio.ReadWriter, error)
```

Cara kerjanya: untuk setiap method, ResponseController mencari method dengan nama yang sama di `w`. Jika tidak ada, ia memanggil `w.Unwrap()` (jika ada) dan mencoba lagi pada hasilnya, berulang. Jika tetap tidak ketemu, ia mengembalikan error yang `errors.Is(err, http.ErrNotSupported)`.

Konsekuensinya untuk middleware yang membungkus `ResponseWriter` (misalnya status recorder di topik Middleware): **sediakan `Unwrap() http.ResponseWriter`**. Tanpa itu, handler streaming di belakang middleware tersebut tidak bisa Flush.

```go
type statusRecorder struct {
    http.ResponseWriter
    status int
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }
```

Uji di Go 1.26:

```
httptest.ResponseRecorder: Flush → rec.Flushed = true
writer tanpa Flush:        Flush → "feature not supported", errors.Is(err, http.ErrNotSupported) == true
ResponseRecorder:          SetWriteDeadline → "feature not supported"
```

Karena `ResponseRecorder` tidak punya `SetWriteDeadline`, handler yang memanggilnya harus **mentoleransi** `ErrNotSupported` supaya tetap bisa diuji dengan recorder.

---

## 4. Server-Sent Events secara lengkap

### Wire format

```
event-stream = *( event )
event        = *( comment / field ) end-of-line
comment      = ":" *any-char end-of-line
field        = name [ ":" [ " " ] value ] end-of-line
end-of-line  = CRLF / LF / CR
```

Aturan parsing di sisi browser (disederhanakan dari spesifikasi HTML):

| Baris | Efek |
|---|---|
| kosong | kirim event jika buffer `data` tidak kosong, lalu reset |
| `: apa saja` | komentar, diabaikan |
| `data: x` | tambahkan `x` + `\n` ke buffer data |
| `event: x` | set nama event |
| `id: x` | set last event ID |
| `retry: 3000` | set jeda reconnect (hanya jika angka) |
| `x` tanpa titik dua | nama field = `x`, nilai kosong |

Satu spasi setelah titik dua dibuang, jadi `data:halo` dan `data: halo` sama. `data:  halo` (dua spasi) menghasilkan `" halo"`.

### Data multi-baris dan injeksi

Data yang mengandung newline harus dipecah menjadi beberapa baris `data:`. Kalau tidak, baris kedua dianggap field lain:

```go
// BAHAYA: msg berasal dari user, misalnya "hai\nevent: logout\ndata: x"
fmt.Fprintf(w, "data: %s\n\n", msg)
```

Client akan menerima event `logout` palsu. Ini kelas bug yang sama dengan *header injection*. Perbaikannya: pecah data per baris, dan buang `\r`/`\n` dari `id` dan `event`. Untuk data terstruktur, kirim JSON (`json.Marshal` tidak menghasilkan newline mentah, karena newline di dalam string di-escape menjadi `\n`).

### Reconnect dan Last-Event-ID

```
browser                         server
   │  GET /events                  │
   │──────────────────────────────►│
   │◄── id: 41 / data: ...  ───────│
   │◄── id: 42 / data: ...  ───────│
   │        ✕ koneksi putus         │
   │  (tunggu `retry` ms)           │
   │  GET /events                   │
   │  Last-Event-ID: 42             │
   │──────────────────────────────►│  server mengirim ulang mulai event 43
```

Untuk mendukung ini, server perlu menyimpan riwayat event (misalnya ring buffer per topik, atau tabel/stream di Redis) dan membaca `r.Header.Get("Last-Event-ID")` saat request masuk.

### Heartbeat

Load balancer, proxy, dan NAT sering memutus koneksi yang **diam** terlalu lama (misalnya 60 detik). Event bisnis mungkin jarang, jadi kirim komentar berkala:

```go
case <-ticker.C:
    io.WriteString(w, ": ping\n\n")
    rc.Flush()
```

Heartbeat juga membuat server lebih cepat **mendeteksi** client mati: Write ke koneksi yang sudah putus pada akhirnya gagal, sedangkan koneksi yang diam tidak pernah ketahuan.

### Header yang perlu

```go
w.Header().Set("Content-Type", "text/event-stream")
w.Header().Set("Cache-Control", "no-cache")
w.Header().Set("X-Accel-Buffering", "no") // minta nginx tidak mem-buffer response ini
```

Flush header di awal (`w.WriteHeader(200)` lalu `rc.Flush()`) supaya `EventSource` langsung masuk status `open` walaupun event pertama belum ada.

### Batas koneksi browser

Di HTTP/1.1, browser membatasi sekitar 6 koneksi per origin. Setiap `EventSource` memakan satu koneksi selama hidupnya, sehingga membuka banyak tab bisa membuat request biasa ke origin yang sama mengantre. Dengan HTTP/2, semua stream berbagi satu koneksi dan masalah ini hilang. Ini salah satu alasan SSE sebaiknya disajikan lewat HTTPS + HTTP/2.

---

## 5. Pola handler SSE yang benar

```go
func SSE(events <-chan Event, heartbeat time.Duration) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        rc := http.NewResponseController(w)
        w.Header().Set("Content-Type", "text/event-stream")
        w.Header().Set("Cache-Control", "no-cache")
        w.WriteHeader(http.StatusOK)
        if err := rc.Flush(); err != nil {
            return // tidak bisa streaming di writer ini
        }

        var tick <-chan time.Time // nil channel: case ini tidak pernah terpilih
        if heartbeat > 0 {
            t := time.NewTicker(heartbeat)
            defer t.Stop()
            tick = t.C
        }
        for {
            var msg string
            select {
            case <-r.Context().Done():
                return
            case ev, ok := <-events:
                if !ok {
                    return
                }
                msg = FormatSSE(ev)
            case <-tick:
                msg = ": ping\n\n"
            }
            if _, err := io.WriteString(w, msg); err != nil {
                return
            }
            if err := rc.Flush(); err != nil {
                return
            }
        }
    })
}
```

Perhatikan trik **nil channel**: kalau heartbeat dimatikan, `tick` tetap nil, dan `case <-tick` tidak pernah siap. Tidak perlu dua versi `select`.

### Fan-out ke banyak client: broker

Di aplikasi nyata, satu sumber event (misalnya perubahan harga) harus dikirim ke banyak client. Pola umumnya **broker** dengan satu channel ber-buffer per subscriber:

```go
type Broker struct {
    mu   sync.Mutex
    subs map[chan Event]struct{}
}

func (b *Broker) Subscribe() (<-chan Event, func()) {
    ch := make(chan Event, 16)
    b.mu.Lock()
    b.subs[ch] = struct{}{}
    b.mu.Unlock()
    return ch, func() {
        b.mu.Lock()
        delete(b.subs, ch)
        b.mu.Unlock()
    }
}

func (b *Broker) Publish(ev Event) {
    b.mu.Lock()
    defer b.mu.Unlock()
    for ch := range b.subs {
        select {
        case ch <- ev:
        default: // subscriber lambat: buang (atau putuskan dia)
        }
    }
}
```

Keputusan penting ada di `default`: **subscriber yang lambat tidak boleh memperlambat semua orang**. Pilihannya membuang event untuk subscriber itu, atau menutup koneksinya supaya ia reconnect dan mengejar lewat `Last-Event-ID`. Yang tidak boleh adalah mengirim dengan blocking sambil memegang lock: satu client dengan jaringan lambat akan membekukan seluruh broker.

Handler memanggil `Subscribe`, lalu `defer unsubscribe()`, sehingga client yang pergi otomatis berhenti menerima.

---

## 6. Deteksi client disconnect lebih dalam

Server HTTP/1.1 Go menjalankan **background read** pada koneksi setelah body request habis dibaca. Kalau background read mendapat EOF atau error (client menutup socket), server membatalkan context request. Untuk HTTP/2, pembatalan datang dari frame `RST_STREAM` atau koneksi yang putus.

Ada beberapa batasan:

- **Client yang hilang tanpa menutup socket** (kabel dicabut, HP masuk terowongan) tidak terdeteksi lewat background read. Yang akhirnya mendeteksinya adalah Write yang gagal (setelah buffer TCP penuh dan timeout TCP), atau write deadline. Heartbeat + write deadline mempercepat deteksi.
- **Handler yang tidak memeriksa context** tetap berjalan sampai Write berikutnya gagal. Kalau handler sedang menunggu sesuatu yang lama (query DB, channel), ia harus `select` dengan `r.Context().Done()`.
- **Context dibatalkan, tapi Write belum tentu gagal seketika**. Jangan mengandalkan salah satu saja; periksa keduanya.

---

## 7. WriteTimeout vs streaming

`http.Server.WriteTimeout` adalah **deadline absolut** untuk menulis response, dihitung sejak header request selesai dibaca. Untuk response biasa itu perlindungan yang bagus. Untuk stream yang berjalan beberapa menit, itu berarti stream **diputus paksa** setelah WriteTimeout.

Uji di Go 1.26: server dengan `WriteTimeout = 150ms`, handler mengirim 5 event berjeda 60 ms (total ~240 ms):

```
tanpa perpanjangan deadline: got=[data: 1 data: 2 data: 3] err=unexpected EOF
dengan SetWriteDeadline per event: got=[data: 1 data: 2 data: 3 data: 4 data: 5] err=<nil>
```

Solusinya bukan mematikan WriteTimeout untuk seluruh server (itu membuka celah untuk client lambat yang sengaja menahan koneksi), tapi **memperpanjang deadline per pesan** di handler streaming saja:

```go
rc := http.NewResponseController(w)
for ev := range events {
    _ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second)) // pesan ini harus terkirim dalam 10 detik
    if _, err := io.WriteString(w, FormatSSE(ev)); err != nil {
        return
    }
    if err := rc.Flush(); err != nil {
        return
    }
}
```

Maknanya berubah dari "seluruh stream harus selesai dalam X" menjadi "**setiap pesan** harus bisa ditulis dalam X". Client yang terlalu lambat membaca (buffer TCP penuh) tetap terputus, dan itulah yang diinginkan. Deadline nol (`time.Time{}`) berarti tanpa batas, jarang dibutuhkan.

Hal yang sama berlaku untuk **upload streaming**: `ReadTimeout` server membatasi seluruh pembacaan request termasuk body. Untuk endpoint upload besar, perpanjang dengan `rc.SetReadDeadline` di handler tersebut.

---

## 8. Streaming body request: upload besar

```go
func Upload(max int64) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        body := http.MaxBytesReader(w, r.Body, max)
        h := sha256.New()
        n, err := io.Copy(h, body)
        if err != nil {
            var mbe *http.MaxBytesError
            if errors.As(err, &mbe) {
                http.Error(w, "terlalu besar", http.StatusRequestEntityTooLarge)
                return
            }
            http.Error(w, "gagal membaca", http.StatusBadRequest)
            return
        }
        ...
    })
}
```

`http.MaxBytesReader` mengembalikan `*http.MaxBytesError` (Go 1.19+) saat batas terlampaui. Dari uji di Go 1.26, membaca body 20 byte dengan batas 10:

```
MaxBytes: 10 http: request body too large true 10
```

(10 byte terbaca, pesan error, `errors.As` berhasil, `mbe.Limit` = 10.) Selain mengembalikan error, `MaxBytesReader` memberi tahu server untuk **menutup koneksi** setelah response, karena sisa body yang belum dibaca tidak bisa dibuang dengan aman.

Kenapa tidak `io.ReadAll`? Upload 2 GB dengan `io.ReadAll` membutuhkan setidaknya 2 GB memori (sebenarnya lebih, karena slice tumbuh bertahap). Sepuluh upload bersamaan bisa membuat proses OOM. `io.Copy` hanya memakai buffer 32 KiB, berapa pun ukuran file-nya.

Untuk `multipart/form-data`, gunakan `r.MultipartReader()` untuk membaca part satu per satu secara streaming, bukan `r.ParseMultipartForm`, yang menampung file kecil di memori dan file besar di file sementara.

---

## 9. NDJSON: streaming data terstruktur

NDJSON (juga disebut JSON Lines) = satu nilai JSON per baris:

```
{"id":1,"nama":"Andi"}
{"id":2,"nama":"Budi"}
```

Kelebihannya dibanding satu array JSON raksasa:

- Server bisa mengirim baris pertama sebelum baris terakhir dihitung (ekspor jutaan baris dari DB tanpa menampungnya).
- Client bisa memproses per baris dengan memori konstan.
- Kalau stream terputus di tengah, baris yang sudah diterima tetap valid.

Server:

```go
func Export(rows iter.Seq[any]) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "application/x-ndjson")
        rc := http.NewResponseController(w)
        enc := json.NewEncoder(w) // Encode menambahkan "\n" di akhir
        for row := range rows {
            if r.Context().Err() != nil {
                return // break dari range → iterator berhenti (yield mengembalikan false)
            }
            if enc.Encode(row) != nil || rc.Flush() != nil {
                return
            }
        }
    })
}
```

Client Go:

```go
dec := json.NewDecoder(resp.Body)
for {
    var row Row
    if err := dec.Decode(&row); err == io.EOF {
        break
    } else if err != nil {
        return err
    }
    process(row)
}
```

Catatan: Flush setiap baris itu mahal untuk jutaan baris kecil (setiap Flush = satu syscall dan satu chunk). Untuk ekspor massal, Flush setiap N baris atau setiap beberapa ratus milidetik. Untuk event real-time, Flush per pesan.

### Kesalahan di tengah stream

Setelah byte pertama terkirim, **status code sudah tidak bisa diubah**. Kalau terjadi error di baris ke-5000, kamu tidak bisa lagi mengirim 500. Pilihannya:

- Kirim baris error khusus (`{"error":"..."}`) yang dikenali client, lalu berhenti.
- Putus koneksi tanpa chunk penutup (`0\r\n\r\n`), sehingga client mendapat `unexpected EOF` dan tahu stream tidak lengkap. Di Go, cara paling jelas adalah `panic(http.ErrAbortHandler)`.

Desain protokol streaming yang baik selalu punya cara bagi client untuk membedakan "selesai" dan "terputus".

---

## 10. Graceful shutdown dan stream panjang

`http.Server.Shutdown` berhenti menerima koneksi baru, lalu **menunggu** koneksi aktif menjadi idle. Ia **tidak** membatalkan context request yang sedang berjalan. Uji di Go 1.26: handler SSE yang menunggu `r.Context().Done()`, lalu `Shutdown` dengan context 500 ms:

```
Shutdown: context deadline exceeded 500ms
handler: ctx done
```

Shutdown habis waktunya; handler baru berhenti setelah `srv.Close()` memutus koneksinya. Untuk menutup stream dengan rapi, beri handler sinyal sendiri:

```go
shutdownCtx, stopStreams := context.WithCancel(context.Background())
srv.RegisterOnShutdown(stopStreams) // dipanggil saat Shutdown dimulai

// di handler streaming:
select {
case <-r.Context().Done():
case <-shutdownCtx.Done():
    io.WriteString(w, "event: bye\ndata: server restart\n\n") // opsional
    rc.Flush()
    return
}
```

Alternatif: `http.Server.BaseContext` yang mengembalikan context bisa-dibatalkan, sehingga semua `r.Context()` turunannya ikut batal.

---

## 11. Memilih format

| | SSE | NDJSON (fetch streaming) | WebSocket |
|---|---|---|---|
| Arah | server → client | server → client (atau sebaliknya) | dua arah |
| Protokol | HTTP biasa | HTTP biasa | upgrade ke protokol lain |
| Reconnect otomatis | ya (`EventSource`) | tidak | tidak |
| Data biner | tidak (teks) | tidak (teks) | ya |
| Lewat proxy/CDN | biasanya mulus (matikan buffering) | sama | perlu dukungan upgrade |
| Cocok untuk | notifikasi, progress, feed, token LLM | ekspor data, log | chat, game, kolaborasi |

Mulai dari SSE kalau datanya satu arah. Alasannya: ia hanya HTTP, sehingga middleware, auth, logging, dan load balancer yang sudah ada tetap bekerja.

---

## 12. Bug production yang sering muncul

| Gejala | Penyebab | Perbaikan |
|---|---|---|
| Event datang bergerombol, tidak real-time | Tidak Flush, atau middleware gzip/proxy mem-buffer | Flush per pesan, `X-Accel-Buffering: no`, kecualikan stream dari gzip |
| Panic `interface conversion: ... is not http.Flusher` | Type assertion ke `http.Flusher` di belakang wrapper | `http.NewResponseController(w).Flush()` + `Unwrap()` di wrapper |
| Stream selalu putus setelah N detik | `WriteTimeout` server, atau idle timeout load balancer | `SetWriteDeadline` per pesan, heartbeat |
| Goroutine terus bertambah | Handler tidak memantau `r.Context()` | `select` dengan `Done()`, cek error Write/Flush |
| Satu client lambat membekukan semua | Broker mengirim blocking sambil memegang lock | Channel ber-buffer + `select default` |
| OOM saat upload | `io.ReadAll(r.Body)` | `MaxBytesReader` + `io.Copy` |
| Event palsu muncul di client | Data berisi newline ditulis mentah ke `data:` | Pecah per baris / JSON |
| Deploy menunggu lama / stream terpotong kasar | Shutdown tidak memberi sinyal ke stream | `RegisterOnShutdown` / `BaseContext` |

---

## 13. Checklist best practice

1. **Flush lewat `http.NewResponseController(w)`**, dan tangani errornya.
2. **Wrapper `ResponseWriter` wajib punya `Unwrap()`.**
3. **Selalu `select` dengan `r.Context().Done()`** di loop streaming, dan berhenti saat Write/Flush gagal.
4. **Header SSE**: `text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no`; flush header di awal.
5. **Pecah data multi-baris**, bersihkan `id`/`event` dari newline.
6. **Heartbeat** lebih pendek dari idle timeout proxy/LB.
7. **Write deadline per pesan**, bukan mematikan `WriteTimeout` global.
8. **Upload: `MaxBytesReader` + `io.Copy`**, jangan `io.ReadAll`.
9. **Broker: jangan pernah blocking ke satu subscriber** sambil memegang lock.
10. **Rancang cara memberi tahu error di tengah stream** (baris error atau putus tanpa terminator).
11. **Beri sinyal shutdown** ke handler streaming.

---

## Ringkasan

- ResponseWriter mem-buffer output. Data baru sampai ke client saat buffer penuh, handler selesai, atau `Flush`.
- Body pendek yang selesai tanpa Flush mendapat `Content-Length`. Selebihnya, HTTP/1.1 memakai chunked encoding. Batas chunk bukan batas pesan.
- `http.ResponseController` memberi Flush dan deadline yang bisa menembus wrapper (via `Unwrap`) dan mengembalikan `ErrNotSupported` alih-alih panic.
- SSE: teks `field: value`, baris kosong sebagai pemisah event, `id` + `Last-Event-ID` untuk melanjutkan, komentar sebagai heartbeat.
- Client disconnect terlihat lewat `r.Context()` dan error Write. Periksa keduanya.
- `WriteTimeout` memutus stream panjang. Perpanjang dengan `SetWriteDeadline` per pesan.
- Upload besar: `MaxBytesReader` + `io.Copy`, memori konstan.
- NDJSON cocok untuk ekspor data terstruktur. Setelah byte pertama, status tidak bisa diubah.
- `Shutdown` tidak membatalkan stream. Beri sinyal sendiri.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

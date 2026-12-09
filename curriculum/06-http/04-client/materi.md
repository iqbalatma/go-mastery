# http.Client: Transport, Connection Pool & Timeout

Backend jarang hidup sendirian. Handler kamu memanggil payment gateway, service internal, API pihak ketiga, object storage. Semua itu lewat `http.Client`. Masalahnya, `http.Get(url)` yang terlihat polos menyimpan beberapa jebakan yang baru terasa saat trafik naik: request yang menggantung selamanya, ribuan koneksi TCP baru per menit, file descriptor habis, retry yang menggandakan transaksi. Topik ini membedah apa yang terjadi di balik `client.Do(req)` supaya kamu bisa memakai client dengan benar di production.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Mengirim request dengan `http.Client` yang punya timeout, membaca body, dan selalu menutupnya.
- **(Dasar)** Membedakan "request gagal" (`err != nil`) dan "server menjawab error" (status 4xx/5xx).
- **(Dasar)** Menjelaskan kenapa satu client harus dibuat sekali lalu dipakai ulang.
- Menjelaskan peran `http.Transport` dan connection pool, termasuk jebakan `MaxIdleConnsPerHost` default 2.
- Memilih timeout yang tepat: `Client.Timeout`, context, dan timeout per fase di `Transport`.
- Menulis `RoundTripper` kustom (auth, logging, retry, test double) tanpa melanggar kontraknya.
- Membuat retry yang aman (hanya untuk request idempotent) dan kebijakan redirect sendiri.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: kantor kurir

Bayangkan kamu mengirim surat lewat **kantor kurir**.

- **`http.Client`** adalah *loket* tempat kamu menyerahkan surat. Di loket ada aturan: "kalau dalam 10 detik tidak ada balasan, batalkan" (**timeout**), dan "kalau alamat dipindah, ikuti atau tidak" (**redirect policy**).
- **`http.Transport`** adalah *armada motor kurir* di belakang loket. Ia yang benar-benar berangkat: membuka koneksi TCP, melakukan TLS handshake, mengirim byte, menunggu balasan.
- **Connection pool** adalah *parkiran motor*. Motor yang sudah pernah ke alamat tertentu dan masih panas diparkir di sana, supaya pengiriman berikutnya ke alamat yang sama tidak perlu menyalakan motor dari nol (handshake TCP + TLS itu mahal).

Dari analogi ini ada tiga konsekuensi:

1. Kalau kamu membuat **loket baru untuk setiap surat** (`&http.Client{}` per request dengan Transport baru), parkirannya selalu kosong. Setiap pengiriman menyalakan motor dari nol.
2. Kalau kurir **tidak menunggu tanda terima selesai dibaca** (body tidak dibaca habis dan ditutup), motornya tidak bisa kembali ke parkiran.
3. Kalau loket **tidak punya batas waktu**, kamu bisa menunggu selamanya untuk balasan yang tidak pernah datang.

### Request pertama yang benar

Semua contoh di topik ini memakai `httptest.NewServer` sebagai server lokal, jadi bisa dijalankan tanpa internet.

```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    switch r.URL.Path {
    case "/halo":
        fmt.Fprint(w, "halo dari server")
    default:
        http.Error(w, "tidak ditemukan", http.StatusNotFound)
    }
}))
defer srv.Close()

client := &http.Client{Timeout: 2 * time.Second} // 1. selalu ada timeout

resp, err := client.Get(srv.URL + "/halo")
if err != nil { // 2. gagal mengirim / tidak ada jawaban
    fmt.Println("error:", err)
    return
}
defer resp.Body.Close() // 3. selalu tutup body

body, _ := io.ReadAll(resp.Body)
fmt.Println(resp.StatusCode, resp.Header.Get("Content-Type"))
fmt.Println(string(body))
```

Output:

```
200 text/plain; charset=utf-8
halo dari server
```

Tiga kebiasaan yang wajib jadi refleks:

1. **Timeout.** `http.Client{}` tanpa `Timeout` (termasuk `http.DefaultClient` yang dipakai `http.Get`) akan menunggu **selamanya**.
2. **Cek `err` dulu.** Kalau `err != nil`, `resp` bernilai `nil`, jangan disentuh.
3. **`defer resp.Body.Close()`** segera setelah `err` dicek.

### Status 404/500 BUKAN error

Ini kejutan pertama untuk banyak orang:

```go
resp2, err := client.Get(srv.URL + "/tidak-ada")
fmt.Println("err:", err)
fmt.Println("status:", resp2.Status)
resp2.Body.Close()
```

Output:

```
err: <nil>
status: 404 Not Found
```

Bagi `http.Client`, server yang menjawab "404" atau "500" adalah **request yang sukses**: pesan terkirim dan balasan diterima. `err` hanya terisi kalau balasan *tidak* didapat: DNS gagal, koneksi ditolak, timeout, context dibatalkan, terlalu banyak redirect. Jadi kamu **wajib** memeriksa `resp.StatusCode` sendiri:

```go
if resp.StatusCode < 200 || resp.StatusCode > 299 {
    return fmt.Errorf("upstream: status %d", resp.StatusCode)
}
```

### Timeout: dua cara

**Cara 1, `Client.Timeout`**: batas total untuk satu request, dari mulai konek sampai body selesai dibaca.

**Cara 2, context**: batas yang dibawa request itu sendiri, biasanya diturunkan dari `r.Context()` milik handler kamu.

```go
start := time.Now()
c := &http.Client{Timeout: 500 * time.Millisecond}
_, err = c.Get(srv.URL + "/lambat") // server butuh 3 detik
fmt.Println(err != nil, time.Since(start).Round(100*time.Millisecond))

ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
defer cancel()
req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/lambat", nil)
_, err = client.Do(req)
fmt.Println(err != nil, time.Since(start).Round(100*time.Millisecond))
```

Output (waktu kumulatif sejak `start`):

```
true 500ms
true 800ms
```

Keduanya bisa dipakai bersamaan, dan yang **lebih dulu habis** yang menang. Pola production yang umum: `Client.Timeout` sebagai jaring pengaman global, context untuk mengikuti umur request masuk.

### Satu client, dipakai ulang

```go
// SALAH: client (dan Transport) baru di setiap request
func ambilUser(id string) (*User, error) {
    c := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
    ...
}

// BENAR: dibuat sekali, disimpan di struct, dipakai semua goroutine
type UserAPI struct {
    client  *http.Client
    baseURL string
}
```

`http.Client` dan `http.Transport` **aman dipakai banyak goroutine sekaligus**. Membuatnya sekali di `main` (atau di constructor service) lalu menyuntikkannya adalah pola yang benar. Kalau tiap request membuat Transport baru, connection pool-nya ikut baru, dan setiap request membayar handshake penuh plus meninggalkan koneksi yang tidak pernah dipakai lagi.

### Body harus dibaca habis dan ditutup

Eksperimen di Go 1.26: lima request berurutan ke server yang sama, menghitung berapa koneksi TCP baru yang dibuka server.

| Cara memperlakukan body | Koneksi baru untuk 5 request |
|---|---|
| `resp.Body.Close()` tanpa membaca | 5 |
| `io.Copy(io.Discard, resp.Body)` lalu `Close()` | 1 |

Kalau body ditutup sebelum dibaca habis, Transport tidak tahu apakah sisa byte di koneksi itu masih ada, jadi koneksi **dibuang**. Kalau dibaca sampai EOF lalu ditutup, koneksi kembali ke pool dan dipakai request berikutnya.

```go
defer func() {
    io.Copy(io.Discard, resp.Body) // buang sisa (bila ada)
    resp.Body.Close()
}()
```

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **`http.Client`** | Objek tingkat tinggi: timeout total, redirect, cookie jar. Mendelegasikan pengiriman ke `Transport`. |
| **`http.Transport`** | Implementasi `RoundTripper` bawaan: dial TCP, TLS, HTTP/1.1 & HTTP/2, connection pool. |
| **`RoundTripper`** | Interface satu method `RoundTrip(*Request) (*Response, error)`: "kirim satu request, kembalikan satu response". |
| **Connection pool** | Kumpulan koneksi TCP yang sudah terbuka dan sedang menganggur (*idle*), siap dipakai ulang. |
| **Keep-alive** | Fitur HTTP/1.1: satu koneksi TCP dipakai untuk banyak request berurutan. |
| **Idle connection** | Koneksi yang terbuka tapi sedang tidak membawa request. |
| **Handshake** | Pertukaran awal sebelum data mengalir: TCP (1 RTT) dan TLS (1–2 RTT tambahan). |
| **RTT** (round-trip time) | Waktu bolak-balik satu paket ke server dan kembali. |
| **Idempotent** | Operasi yang hasilnya sama bila dijalankan sekali atau berkali-kali (GET, PUT, DELETE). |
| **Redirect** | Response 3xx dengan header `Location` yang menyuruh client pindah ke URL lain. |
| **Ephemeral port** | Port lokal sementara yang dipakai setiap koneksi keluar; jumlahnya terbatas. |
| **TIME_WAIT** | Status koneksi TCP yang baru ditutup; port-nya tertahan beberapa saat sebelum bisa dipakai lagi. |

### Cek pemahaman

**1.** `resp, err := client.Get(url)` dan server menjawab 503. Berapa nilai `err`?

<details><summary>Jawaban</summary>

`nil`. Status 503 adalah balasan yang sah. Kamu harus memeriksa `resp.StatusCode` sendiri.

</details>

**2.** Kenapa `http.Get(url)` berbahaya di production?

<details><summary>Jawaban</summary>

Ia memakai `http.DefaultClient`, yang `Timeout`-nya 0 (tanpa batas). Kalau server tujuan menggantung, goroutine pemanggil ikut menggantung selamanya, bersama koneksi dan memorinya.

</details>

**3.** Kode ini memanggil API 1000 kali per detik. Apa masalahnya?

```go
func call(url string) {
    c := &http.Client{Transport: &http.Transport{}, Timeout: time.Second}
    resp, _ := c.Get(url)
    resp.Body.Close()
}
```

<details><summary>Jawaban</summary>

Tiga masalah: (1) Transport baru per panggilan, jadi tidak ada connection reuse, setiap request membayar handshake; (2) body ditutup tanpa dibaca, sehingga koneksi dibuang meskipun pool-nya dipakai ulang; (3) error diabaikan, sehingga `resp` bisa nil dan panic. Ribuan koneksi baru per detik juga cepat menghabiskan ephemeral port (TIME_WAIT).

</details>

**4.** `Client.Timeout = 10s` dan context request punya deadline 2 detik. Kapan request dibatalkan?

<details><summary>Jawaban</summary>

Setelah 2 detik. Batas yang lebih dulu tercapai yang berlaku.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Lapisan-lapisan: Client → RoundTripper → Transport

```
 client.Do(req)
    │
    ▼
┌──────────────────────────────┐
│ http.Client                  │  Timeout total, CheckRedirect, Jar (cookie)
│  loop redirect:              │
│   send(req) ─────────────┐   │
└──────────────────────────┼───┘
                           ▼
┌──────────────────────────────┐
│ RoundTripper (interface)     │  default: http.DefaultTransport
│  RoundTrip(req) (resp, err)  │  bisa dibungkus: Auth → Retry → Logging → Transport
└──────────────┬───────────────┘
               ▼
┌──────────────────────────────┐
│ *http.Transport              │
│  ┌────────────────────────┐  │
│  │ idle pool per host     │◄─┼── koneksi kembali ke sini saat body EOF/Close
│  │ "https|api.x.com:443"  │  │
│  │   [conn][conn]         │  │
│  └────────────────────────┘  │
│  dial TCP → TLS → HTTP/1.1   │
│              atau HTTP/2     │
└──────────────────────────────┘
```

Pembagian tugasnya:

- **`Client`** mengurus hal yang melibatkan *beberapa* request: mengikuti redirect, menyimpan cookie, dan timeout total (termasuk semua redirect dan pembacaan body).
- **`RoundTripper`** mengurus *satu* request: kirim, terima header response, kembalikan body sebagai stream.
- **`Transport`** adalah implementasi `RoundTripper` yang sebenarnya bicara ke jaringan, dan pemilik connection pool.

Karena `Client.Transport` bertipe interface `http.RoundTripper`, kamu bisa menyisipkan lapisan sendiri di antaranya (bagian 7).

---

## 2. http.DefaultClient dan http.DefaultTransport

`http.Get`, `http.Post`, dan `http.Head` memakai variabel global `http.DefaultClient`, yang isinya `&http.Client{}`: Transport nil (artinya `http.DefaultTransport`), **Timeout 0**.

Nilai `http.DefaultTransport` di Go 1.26 (dicetak dari program):

```
MaxIdleConns 100  MaxIdleConnsPerHost 0  (DefaultMaxIdleConnsPerHost = 2)
IdleConnTimeout 1m30s  TLSHandshakeTimeout 10s  ResponseHeaderTimeout 0s
ExpectContinueTimeout 1s  MaxConnsPerHost 0  ForceAttemptHTTP2 true
DefaultClient.Timeout 0s
```

Masalahnya ada tiga:

1. **Tanpa timeout total.** `ResponseHeaderTimeout` 0 dan `Client.Timeout` 0. Server yang menerima koneksi lalu diam akan menahan goroutine kamu selamanya.
2. **Global dan bisa dimutasi siapa saja.** Library pihak ketiga yang menulis `http.DefaultClient.Timeout = ...` atau mengganti `http.DefaultTransport` mengubah perilaku seluruh program.
3. **`MaxIdleConnsPerHost` efektif 2** (bagian 4).

Aturan praktis: **jangan pakai `http.Get`/`http.DefaultClient` di kode production**. Buat client sendiri dan suntikkan.

```go
func NewHTTPClient() *http.Client {
    t := http.DefaultTransport.(*http.Transport).Clone()
    t.MaxIdleConns = 200
    t.MaxIdleConnsPerHost = 50
    t.TLSHandshakeTimeout = 5 * time.Second
    t.ResponseHeaderTimeout = 10 * time.Second
    return &http.Client{Transport: t, Timeout: 30 * time.Second}
}
```

`Clone()` penting: ia menyalin semua field (termasuk `Proxy: http.ProxyFromEnvironment`, `DialContext` dengan keep-alive TCP, dan `ForceAttemptHTTP2`). Kalau kamu menulis `&http.Transport{MaxIdleConnsPerHost: 50}` dari nol, field-field itu kosong: proxy dari environment tidak dihormati dan HTTP/2 tidak otomatis aktif ketika kamu memasang `TLSClientConfig` kustom.

---

## 3. Connection reuse: syarat body

Transport HTTP/1.1 hanya bisa mengembalikan koneksi ke pool kalau ia yakin **seluruh response sebelumnya sudah dikonsumsi**. Kalau tidak, byte sisa body lama akan terbaca sebagai awal response berikutnya.

```
koneksi TCP:  [header resp1][body resp1 ......... ][header resp2]...
                               ▲
                       kamu berhenti membaca di sini dan Close()
                       → Transport tidak mau menebak; koneksi DITUTUP
```

Eksperimen di Go 1.26 (5 request berurutan, body 4 KB, Transport baru per skenario):

```
tanpa baca, 5 request -> koneksi baru: 5
baca habis + close, 5 request -> koneksi baru: 1
baca habis tanpa close, 5 request -> koneksi baru: 1
```

Baris ketiga menarik: begitu body terbaca sampai `io.EOF`, Transport sudah mengembalikan koneksinya ke pool. Tapi **jangan bergantung pada ini**. Kontrak dokumentasinya tetap: "caller harus menutup `Body`". Body yang tidak di-Close pada jalur error (misalnya decode JSON gagal di tengah) akan membocorkan koneksi dan goroutine milik Transport.

### Pola drain yang aman

Membaca habis body yang sangat besar (atau tanpa ujung) hanya untuk menyelamatkan satu koneksi itu rugi. Batasi:

```go
func drainAndClose(body io.ReadCloser) error {
    io.Copy(io.Discard, io.LimitReader(body, 256<<10)) // maksimal 256 KiB
    return body.Close()
}
```

Kalau sisanya lebih dari batas, `Close()` membuang koneksi, dan itu lebih murah daripada menyedot megabyte data yang tidak kamu perlukan.

### Jebakan: decode JSON tidak membaca sampai EOF

```go
var u User
err := json.NewDecoder(resp.Body).Decode(&u)
resp.Body.Close()
```

`Decoder.Decode` berhenti setelah satu nilai JSON. Kalau server menambahkan `\n` di akhir (yang dilakukan `json.Encoder`), byte itu belum terbaca. Pada praktiknya Transport sering sudah menyangga byte terakhir, tapi untuk jaminan, drain dulu sebelum Close (pola di atas).

---

## 4. Connection pool dan MaxIdleConnsPerHost = 2

Pool di `Transport` dikelompokkan per **connectMethodKey**: kira-kira `scheme + host:port + proxy`. Ada empat knob:

| Field | Default (DefaultTransport) | Arti |
|---|---|---|
| `MaxIdleConns` | 100 | Total koneksi idle di semua host. |
| `MaxIdleConnsPerHost` | 0 → pakai `DefaultMaxIdleConnsPerHost` = **2** | Koneksi idle yang **disimpan** per host. |
| `MaxConnsPerHost` | 0 (tanpa batas) | Total koneksi (aktif + idle + sedang dial) per host. |
| `IdleConnTimeout` | 90s | Koneksi idle lebih lama dari ini ditutup. |

`MaxIdleConnsPerHost` **tidak membatasi** jumlah koneksi aktif. Ia hanya membatasi berapa yang boleh *menunggu* di parkiran. Misalkan 20 goroutine memanggil service yang sama bersamaan:

```
gelombang 1: 20 request paralel → 20 koneksi dibuka
selesai      → pool cuma menyimpan 2, 18 koneksi DITUTUP
gelombang 2: 20 request paralel → 2 dari pool + 18 koneksi BARU
selesai      → 18 ditutup lagi ...
```

Eksperimen di Go 1.26, 3 gelombang × 20 request paralel ke satu host:

```
MaxIdleConnsPerHost=0, 3 gelombang x 20 request paralel -> koneksi baru: 56
MaxIdleConnsPerHost=20, 3 gelombang x 20 request paralel -> koneksi baru: 20
```

(Angka 56 bisa sedikit berbeda antar run karena urutan goroutine, tapi polanya selalu sama.)

Di production, gejalanya: latensi p99 tinggi karena handshake TLS berulang, ribuan socket `TIME_WAIT` di `netstat`, dan pada kasus parah error `connect: cannot assign requested address` karena ephemeral port habis.

**Menentukan angkanya:** untuk client yang memanggil satu service internal dengan konkurensi puncak ~N request bersamaan, set `MaxIdleConnsPerHost` mendekati N. `MaxIdleConns` harus ≥ jumlah host × `MaxIdleConnsPerHost`, kalau tidak, batas total yang menang.

### MaxConnsPerHost: rem darurat

`MaxConnsPerHost` membatasi total koneksi. Request ke-(N+1) **menunggu** sampai ada koneksi bebas (di HTTP/1.1). Ini berguna untuk melindungi upstream yang rapuh, tapi hati-hati: antrean ini tidak terlihat, dan hanya context/timeout yang menghentikannya.

### HTTP/2 berbeda

Untuk HTTPS dengan HTTP/2, satu koneksi TCP membawa banyak stream paralel. Pool HTTP/2 biasanya hanya butuh 1 koneksi per host, sehingga `MaxIdleConnsPerHost` jauh kurang berpengaruh. Kebanyakan service internal berbicara HTTP/1.1 polos (tanpa TLS), jadi jebakan angka 2 tetap nyata.

---

## 5. Peta timeout

Satu request melewati beberapa fase, dan masing-masing punya knob sendiri:

```
├─ dial TCP ──┼─ TLS handshake ─┼─ kirim request ─┼─ tunggu header ─┼─ baca body ─┤
  Dialer.Timeout  TLSHandshakeTimeout              ResponseHeaderTimeout
                                  ExpectContinueTimeout (hanya Expect: 100-continue)
│◄──────────────────────── Client.Timeout / deadline context ─────────────────────►│
```

| Knob | Menjaga | Catatan |
|---|---|---|
| `net.Dialer{Timeout}` (di `DialContext`) | konek TCP | DefaultTransport: 30s |
| `Transport.TLSHandshakeTimeout` | handshake TLS | DefaultTransport: 10s |
| `Transport.ResponseHeaderTimeout` | dari request terkirim sampai header response diterima | Default 0. Pas untuk "server diam saja". |
| `Transport.IdleConnTimeout` | umur koneksi idle di pool | Bukan timeout request. |
| `Client.Timeout` | **seluruh** request, termasuk redirect dan **membaca body** | Satu angka yang mudah dipahami. |
| context deadline | seluruh request, termasuk membaca body | Per request, bisa diturunkan dari request masuk. |

### Client.Timeout ikut menjaga pembacaan body

Ini sering terlewat. Server yang mengirim header dengan cepat lalu meneteskan body perlahan tetap akan dipotong:

```go
c := &http.Client{Timeout: 100 * time.Millisecond}
resp, err := c.Get(srv2.URL) // server: kirim "awal", flush, lalu diam 1 detik
fmt.Println("header ok err:", err)
_, err = io.ReadAll(resp.Body)
fmt.Println("read body err:", err)
```

Output (Go 1.26):

```
header ok err: <nil>
read body err: context deadline exceeded (Client.Timeout or context cancellation while reading body)
```

Konsekuensinya: **`Client.Timeout` tidak cocok untuk download besar atau streaming** (SSE, file besar). Untuk itu, pakai `Client` tanpa `Timeout` (atau Timeout besar), lalu jaga fase-fase awal lewat `Dialer.Timeout`, `TLSHandshakeTimeout`, `ResponseHeaderTimeout`, dan jaga total umur lewat context yang bisa kamu perpanjang atau batalkan.

### Seperti apa error-nya

Dari program uji di Go 1.26 (URL disingkat):

```
Client.Timeout:          Get ".../slow": context deadline exceeded (Client.Timeout exceeded while awaiting headers)
context deadline:        Get ".../slow": context deadline exceeded
context dibatalkan:      Get ".../slow": context canceled
ResponseHeaderTimeout:   Get ".../slow": net/http: timeout awaiting response headers
```

Semua dibungkus `*url.Error`, yang mengimplementasikan `net.Error` dan `Unwrap`. Cara memeriksanya:

```go
var ne net.Error
switch {
case errors.Is(err, context.Canceled):
    // pemanggil membatalkan (misalnya client kita disconnect): jangan di-retry, jangan alarm
case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
    // timeout: upstream lambat
default:
    // koneksi ditolak, DNS, TLS, ...
}
```

Hasil pengecekan di Go 1.26: error `Client.Timeout` dan deadline context sama-sama `errors.Is(err, context.DeadlineExceeded) == true` **dan** `net.Error.Timeout() == true`. Error `ResponseHeaderTimeout` hanya memenuhi `Timeout() == true`. Jadi cek keduanya.

Membedakan `Canceled` dan `DeadlineExceeded` penting untuk observability: request yang dibatalkan karena *user kita* menutup browser bukan kesalahan upstream, dan tidak boleh memicu alarm "payment gateway lambat".

---

## 6. Context: propagasi dari request masuk

Di handler, request keluar hampir selalu harus mewarisi context request masuk:

```go
func (h *Handler) GetOrder(w http.ResponseWriter, r *http.Request) {
    ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
    defer cancel()

    req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.inventoryURL+"/stock/"+id, nil)
    if err != nil { ... }
    resp, err := h.client.Do(req)
    ...
}
```

Manfaatnya:

- User menutup tab → `r.Context()` dibatalkan → request ke inventory ikut dibatalkan, koneksi dibebaskan.
- Server sedang graceful shutdown → context dibatalkan → tidak ada request keluar yang menggantung.
- Budget waktu menyusut sepanjang rantai: kalau handler punya sisa 2 detik, upstream tidak boleh diberi 10.

`http.NewRequest` (tanpa context) memakai `context.Background()`. Di kode handler, anggap itu **bau kode**.

---

## 7. RoundTripper kustom

`http.RoundTripper` hanya satu method, sehingga mudah dibungkus seperti middleware:

```go
type RoundTripperFunc func(*http.Request) (*http.Response, error)

func (f RoundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
```

### Kontraknya (dari dokumentasi `net/http`)

1. **Jangan memodifikasi request.** RoundTrip "should not modify the request". Kalau perlu menambah header, `req.Clone(req.Context())` dulu.
2. **Jangan menginterpretasi response.** Status 500 bukan error dari sisi RoundTripper; kembalikan saja.
3. **Kembalikan error hanya bila tidak ada response.** Kalau `err != nil`, response harus nil.
4. **Body request harus ditutup**, bahkan saat error (Transport melakukannya; wrapper yang tidak memanggil base harus menutupnya sendiri).

Melanggar poin 1 adalah bug klasik: request yang sama di-retry, atau dipakai ulang oleh pemanggil, dan header `Authorization` menumpuk atau bocor ke request lain.

### Auth header

```go
type AuthTransport struct {
    Base  http.RoundTripper
    Token string
}

func (t *AuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
    base := t.Base
    if base == nil {
        base = http.DefaultTransport
    }
    r := req.Clone(req.Context()) // salinan dalam: Header ikut di-clone
    r.Header.Set("Authorization", "Bearer "+t.Token)
    return base.RoundTrip(r)
}
```

### Logging

```go
func Logging(base http.RoundTripper, log *slog.Logger) http.RoundTripper {
    return RoundTripperFunc(func(r *http.Request) (*http.Response, error) {
        start := time.Now()
        resp, err := base.RoundTrip(r)
        attrs := []any{"method", r.Method, "url", r.URL.Redacted(), "dur", time.Since(start)}
        if err != nil {
            log.Warn("upstream gagal", append(attrs, "err", err)...)
            return nil, err
        }
        log.Info("upstream", append(attrs, "status", resp.StatusCode)...)
        return resp, nil
    })
}
```

Catatan: durasi di sini adalah waktu sampai **header** diterima, bukan sampai body selesai dibaca. `r.URL.Redacted()` menyembunyikan password di URL.

### Test double

RoundTripper juga cara termurah memalsukan upstream di unit test, tanpa server sama sekali:

```go
c := &http.Client{Transport: RoundTripperFunc(func(r *http.Request) (*http.Response, error) {
    return &http.Response{
        StatusCode: 200,
        Header:     http.Header{"Content-Type": {"application/json"}},
        Body:       io.NopCloser(strings.NewReader(`{"stock":3}`)),
        Request:    r,
    }, nil
})}
```

Untuk test yang perlu perilaku jaringan sungguhan (timeout, koneksi), `httptest.NewServer` lebih jujur. Topik 6 modul ini membahasnya.

### Menyusun lapisan

```go
client := &http.Client{
    Timeout: 10 * time.Second,
    Transport: Logging(
        &RetryTransport{
            Base:        &AuthTransport{Base: NewTransport(), Token: token},
            MaxAttempts: 3,
            Backoff:     100 * time.Millisecond,
        }, logger),
}
```

Urutan menentukan perilaku: dengan susunan ini, setiap percobaan ulang mendapat header auth, dan log hanya mencatat hasil akhir. Kalau Logging ditaruh paling dalam, setiap percobaan tercatat.

---

## 8. Retry: hanya untuk yang aman

Retry yang naif bisa **menggandakan transaksi**: request `POST /payments` terkirim, server memprosesnya, lalu koneksi putus sebelum response sampai. Client melihat error, retry, dan pelanggan ditagih dua kali.

### Kapan aman

| Kondisi | Retry? |
|---|---|
| Method GET, HEAD, OPTIONS, TRACE (safe) | Ya |
| PUT, DELETE (idempotent menurut spesifikasi HTTP) | Ya, *jika* server mengimplementasikannya idempotent |
| POST, PATCH | **Tidak**, kecuali ada `Idempotency-Key` yang dihormati server |
| Error jaringan / status 502, 503, 504 | Kandidat retry |
| Status 4xx (400, 401, 404, 422) | Tidak: mengulang tidak akan mengubah jawaban |
| Context dibatalkan / deadline habis | Tidak |

`Idempotency-Key` adalah konvensi (dipakai Stripe dan banyak API pembayaran): client membuat UUID per *operasi logis*, mengirimnya di header, dan server menyimpan hasil pertama untuk key itu. Retry dengan key yang sama mendapat hasil yang sama, bukan transaksi baru.

### Body harus bisa diputar ulang

`req.Body` adalah stream. Setelah percobaan pertama, isinya sudah habis. `http.NewRequest` mengisi `req.GetBody` otomatis bila body-nya `*bytes.Buffer`, `*bytes.Reader`, atau `*strings.Reader`. Untuk reader lain, `GetBody` nil dan request **tidak bisa** di-retry dengan aman.

```go
for n := 1; ; n++ {
    r := req
    if n > 1 && req.Body != nil {
        body, err := req.GetBody() // body baru, dari awal
        if err != nil { return nil, err }
        r = req.Clone(req.Context())
        r.Body = body
    }
    resp, err := base.RoundTrip(r)
    ...
}
```

### Backoff dan context

Retry langsung tanpa jeda ke service yang sedang kewalahan memperparah keadaan (*retry storm*). Minimal pakai exponential backoff (100ms, 200ms, 400ms, ...), dan di production tambahkan **jitter** acak supaya ribuan client tidak retry serentak. Tunggu dengan `select` agar context bisa memotong:

```go
timer := time.NewTimer(backoff << (n - 1))
select {
case <-timer.C:
case <-req.Context().Done():
    timer.Stop()
    return nil, req.Context().Err()
}
```

Jangan lupa: response yang gagal harus di-drain dan di-Close sebelum retry, kalau tidak koneksinya bocor.

### Transport juga melakukan retry diam-diam

`http.Transport` sendiri mengulang request secara otomatis dalam kasus sempit: koneksi dari pool ternyata sudah ditutup server sebelum satu byte response pun diterima. Syaratnya (fungsi `isReplayable` di `net/http/request.go`): body kosong atau bisa diputar ulang lewat `GetBody`, **dan** method-nya GET/HEAD/OPTIONS/TRACE atau request membawa header `Idempotency-Key`/`X-Idempotency-Key`. Perhatikan PUT dan DELETE tidak termasuk. Ini menutup race klasik "server menutup koneksi idle bersamaan dengan client memakainya". Retry di lapisanmu tetap diperlukan untuk 5xx dan kegagalan lain.

---

## 9. Redirect

`Client` mengikuti redirect otomatis. Dengan `CheckRedirect` nil, kebijakannya: berhenti setelah 10 redirect.

```
redirect loop: Get "/loop": stopped after 10 redirects
```

Perilaku method saat redirect (diuji di Go 1.26):

```
POST /302
  POST /302 body="data"
  GET /tujuan body=""          ← 301/302/303: POST berubah jadi GET tanpa body
POST /307
  POST /307 body="data"
  POST /tujuan body="data"     ← 307/308: method & body dipertahankan (butuh GetBody)
POST 307 body io.Reader tanpa GetBody
  -> 307 <nil>                 ← tidak bisa memutar ulang body: response 307 dikembalikan
```

### CheckRedirect

```go
CheckRedirect func(req *http.Request, via []*http.Request) error
```

- `req` adalah request **berikutnya** yang akan dikirim.
- `via` berisi request yang sudah dikirim, terlama dulu. `len(via)` = jumlah redirect sejauh ini.
- Kembalikan `nil` → ikuti. Kembalikan `http.ErrUseLastResponse` → berhenti, response 3xx terakhir dikembalikan **tanpa error** (body-nya belum ditutup). Kembalikan error lain → `client.Do` mengembalikan error itu (dibungkus `*url.Error`), dan body response terakhir sudah ditutup.

Kegunaan nyata:

```go
// Jangan ikuti redirect sama sekali (misalnya untuk membaca Location dari OAuth)
c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
    return http.ErrUseLastResponse
}}
```

Pembatasan host juga alat **keamanan**. Kalau service kamu mengambil URL yang diberikan user (webhook, preview link), redirect bisa membawa request ke `http://169.254.169.254/` (metadata cloud) atau ke service internal. Ini disebut **SSRF**. Validasi host di `CheckRedirect` (dan di dialer, untuk IP hasil DNS) adalah bagian dari pertahanannya.

### Header sensitif

Saat redirect ke domain yang berbeda (bukan domain yang sama atau subdomainnya), Client membuang header sensitif yang diset manual: `Authorization`, `Www-Authenticate`, `Cookie`, `Cookie2`, `Proxy-Authorization`, dan `Proxy-Authenticate`. Perbandingannya berdasarkan nama host, **tanpa port**: di uji coba kami, redirect dari `127.0.0.1:portA` ke `127.0.0.1:portB` tetap membawa `Authorization`. Jangan menjadikan perilaku ini satu-satunya pengaman; header auth yang ditambahkan lewat RoundTripper kustom (seperti `AuthTransport`) dipasang ulang di **setiap** hop, termasuk hop ke host lain. Itulah alasan kebijakan redirect yang ketat penting.

---

## 10. Membaca response dengan aman

```go
resp, err := c.Do(req)
if err != nil {
    return fmt.Errorf("panggil inventory: %w", err)
}
defer resp.Body.Close()

if resp.StatusCode != http.StatusOK {
    msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10)) // potongan pesan untuk log
    return fmt.Errorf("inventory: status %d: %s", resp.StatusCode, msg)
}

var out Stock
if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
    return fmt.Errorf("decode inventory: %w", err)
}
```

- `io.LimitReader` melindungi dari upstream yang mengirim body raksasa (bug atau serangan). Tanpa batas, `io.ReadAll` bisa menghabiskan memori.
- Pesan error memuat status dan potongan body, berguna saat debugging tanpa membanjiri log.

---

## 11. Bug production yang sering muncul

| Gejala | Penyebab | Perbaikan |
|---|---|---|
| Goroutine menumpuk, request "hang" | `http.DefaultClient` tanpa timeout | Client sendiri dengan `Timeout` / context |
| `too many open files` | Body tidak ditutup di jalur error | `defer resp.Body.Close()` tepat setelah cek `err` |
| Ribuan `TIME_WAIT`, latensi TLS tinggi | Transport baru per request, atau `MaxIdleConnsPerHost` = 2 | Satu Transport bersama, naikkan `MaxIdleConnsPerHost` |
| `cannot assign requested address` | Ephemeral port habis karena koneksi tidak dipakai ulang | Sama seperti di atas, plus drain body |
| Pembayaran ganda | Retry otomatis untuk POST | Retry hanya untuk idempotent / pakai `Idempotency-Key` |
| Download besar selalu gagal di detik ke-30 | `Client.Timeout = 30s` ikut membatasi body | Timeout per fase + context |
| Header auth menumpuk / data race | RoundTripper memodifikasi `req` asli | `req.Clone` |
| Token bocor ke domain lain | RoundTripper menambah auth di semua hop redirect | `CheckRedirect` yang membatasi host |

---

## 12. Checklist best practice

1. **Satu `*http.Client` per upstream (atau per aplikasi)**, dibuat sekali, disuntikkan, dipakai semua goroutine.
2. **Jangan pakai `http.Get` / `http.DefaultClient`** di kode production.
3. **Selalu ada batas waktu**: `Client.Timeout` untuk request biasa, timeout per fase + context untuk streaming/download.
4. **`NewRequestWithContext(r.Context(), ...)`** di handler.
5. **Cek `err`, lalu `defer resp.Body.Close()`**, lalu cek `StatusCode`.
6. **Drain body (dengan batas)** sebelum Close bila belum dibaca habis.
7. **Batasi ukuran body** dengan `io.LimitReader`.
8. **Mulai dari `DefaultTransport.Clone()`** dan set `MaxIdleConnsPerHost` sesuai konkurensi.
9. **RoundTripper tidak boleh memodifikasi request**: clone dulu.
10. **Retry hanya request idempotent**, dengan backoff + jitter, body yang bisa diputar ulang, dan hormati context.
11. **Bedakan `context.Canceled` dan timeout** di log dan metrik.
12. **Batasi redirect** untuk URL yang berasal dari user.

---

## Ringkasan

- `Client` mengurus redirect, cookie, dan timeout total. `Transport` (sebuah `RoundTripper`) mengurus koneksi dan pool.
- `http.DefaultClient` tidak punya timeout. Buat client sendiri dan pakai ulang.
- Status 4xx/5xx bukan `err`. Periksa `StatusCode` sendiri.
- Koneksi kembali ke pool hanya jika body dibaca sampai EOF; selalu Close, dan drain dengan batas.
- `MaxIdleConnsPerHost` default 2 membuat burst paralel membuka koneksi baru terus-menerus. Naikkan untuk upstream bertrafik tinggi.
- `Client.Timeout` mencakup pembacaan body. Untuk streaming, pakai timeout per fase dan context.
- RoundTripper kustom: clone request, jangan menafsirkan status, kembalikan error hanya bila tidak ada response.
- Retry hanya untuk request idempotent (atau yang punya `Idempotency-Key`), dengan `GetBody`, backoff, dan context.
- `CheckRedirect` + `http.ErrUseLastResponse` mengendalikan redirect, termasuk sebagai pertahanan SSRF.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

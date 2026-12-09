# Rate Limiter: Token Bucket & Sliding Window

API kamu jalan normal sampai suatu pagi satu client salah konfigurasi dan mengirim 5.000 request per detik dalam loop. CPU 100%, connection pool database habis, dan semua client lain ikut kena timeout. Atau kebalikannya: service kamu yang memanggil API pihak ketiga (payment gateway, SMS provider) terlalu bersemangat, lalu akunnya diblokir karena melanggar kuota. **Rate limiter** adalah pagar sederhana yang mencegah kedua skenario itu: ia memutuskan, untuk setiap request, "boleh lewat sekarang atau tidak".

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan kenapa rate limit dibutuhkan, baik untuk melindungi service sendiri maupun dependency.
- **(Dasar)** Memahami token bucket dengan dua angka: **rate** (kecepatan isi ulang) dan **burst** (kapasitas).
- **(Dasar)** Memakai `golang.org/x/time/rate` (`Allow`, `Wait`, `Reserve`) dan membalas `429 Too Many Requests` dengan benar.
- Membandingkan token bucket, leaky bucket, fixed window, sliding window log, dan sliding window counter, termasuk kelemahan masing-masing.
- Membuat limiter per-client (per IP / per API key) yang tidak bocor memori.
- Menulis middleware HTTP dengan header `Retry-After` dan `RateLimit-*`.
- Menjelaskan kenapa rate limit di banyak instance butuh penyimpanan bersama (Redis), dan jebakannya.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: pintu masuk konser

Bayangkan pintu masuk konser dijaga satu petugas yang memegang **kantong berisi gelang**. Setiap orang yang masuk harus mengambil satu gelang. Kalau kantongnya kosong, orang itu harus menunggu (atau disuruh pulang). Setiap detik, panitia memasukkan 2 gelang baru ke kantong, tapi kantongnya hanya muat 3 gelang. Kalau sudah penuh, gelang tambahan dibuang.

Itulah **token bucket**:

- **Gelang** = token. Satu request butuh satu token.
- **2 gelang per detik** = **rate**. Rata-rata jangka panjang, maksimal 2 request per detik.
- **Kantong muat 3** = **burst**. Setelah sepi lama, boleh ada 3 request sekaligus.

Dua angka ini menjawab dua pertanyaan berbeda. Rate menjawab "berapa banyak dalam jangka panjang?", burst menjawab "seberapa toleran terhadap lonjakan sesaat?". Browser yang membuka halaman biasanya mengirim 10 request sekaligus lalu diam. Burst membuat pola seperti itu tetap lolos tanpa menaikkan rata-rata.

### Kenapa rate limit?

| Melindungi | Contoh |
|---|---|
| **Diri sendiri** | Satu client yang bug tidak boleh menghabiskan CPU/DB untuk semua orang. |
| **Keadilan antar client** | Paket gratis 60 request/menit, paket bayar 1.000. |
| **Dependency** | Payment gateway membatasi 100 request/detik; kamu harus di bawah itu. |
| **Keamanan** | Memperlambat brute force login, scraping, dan enumerasi. |
| **Biaya** | API AI/SMS dibayar per panggilan; bug loop bisa jadi tagihan jutaan. |

Rate limit **bukan** pengganti autoscaling atau optimasi. Ia adalah rem darurat yang membuat sistem gagal dengan **sopan** (status 429 yang jelas) alih-alih gagal dengan **berantakan** (timeout di semua endpoint).

### Mencoba `golang.org/x/time/rate`

Go tidak punya rate limiter di stdlib, tapi tim Go memelihara `golang.org/x/time/rate`, sebuah token bucket yang aman untuk banyak goroutine. Di contoh ini waktunya kita tentukan sendiri (`AllowN(t, 1)`) supaya hasilnya pasti:

```go
t := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
lim := rate.NewLimiter(2, 3) // 2 token per detik, burst 3
for i := 1; i <= 4; i++ {
    fmt.Println("request", i, lim.AllowN(t, 1))
}
fmt.Println("+500ms", lim.AllowN(t.Add(500*time.Millisecond), 1))
fmt.Println("+600ms", lim.AllowN(t.Add(600*time.Millisecond), 1))
fmt.Printf("token tersisa di +1s: %.1f\n", lim.TokensAt(t.Add(time.Second)))
```

Output:

```
request 1 true
request 2 true
request 3 true
request 4 false
+500ms true
+600ms false
token tersisa di +1s: 1.0
```

- Bucket mulai **penuh** (3 token), jadi tiga request pertama lolos di detik yang sama.
- Request ke-4 ditolak: kantong kosong.
- Setelah 500 ms, 2 token/detik × 0,5 detik = 1 token baru. Lolos.
- Di +600 ms baru ada 0,2 token. Ditolak.

Di kode sungguhan kamu cukup memanggil `lim.Allow()`, yang memakai `time.Now()`.

### Fixed window: cara paling sederhana (dan kelemahannya)

Cara yang paling mudah terpikir: "hitung request per menit, reset setiap menit". Ini disebut **fixed window**. Jendela 10:00:00–10:00:59 punya counter sendiri, 10:01:00–10:01:59 punya counter sendiri.

```
limit 3 per menit
10:00:00 -> true
10:00:10 -> true
10:00:20 -> true
10:00:30 -> false
10:01:01 -> true     ← jendela baru, counter mulai dari 0
```

Masalahnya ada di **batas jendela**. Client bisa mengirim 3 request di 10:00:59 dan 3 lagi di 10:01:00. Keduanya berada di jendela berbeda, jadi semuanya lolos:

```
lolos dalam 2 detik: 6
```

Enam request dalam dua detik, padahal limitnya "3 per menit". Untuk limit yang longgar ini sering bisa diterima. Untuk login atau API berbayar, tidak. Bagian Pendalaman membahas **sliding window** yang memperbaikinya.

### Membalas dengan 429

Saat request ditolak, balas dengan status **`429 Too Many Requests`** dan beri tahu kapan boleh mencoba lagi lewat header **`Retry-After`** (dalam detik):

```go
func limitGlobal(lim *rate.Limiter, next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if !lim.Allow() {
            w.Header().Set("Retry-After", "1")
            http.Error(w, "terlalu banyak request", http.StatusTooManyRequests)
            return
        }
        next.ServeHTTP(w, r)
    })
}
```

Dengan `rate.NewLimiter(1, 2)` dan tiga request beruntun:

```
1 200 
2 200 
3 429 1
```

Limiter ini **global**: satu client yang rakus bisa menghabiskan kuota semua client. Versi per-client dibahas di bagian 6.

Kenapa 429, bukan 503? `503 Service Unavailable` berarti "server sedang tidak sanggup", sedangkan `429` berarti "**kamu** sudah melebihi jatah". Client yang baik memperlakukan keduanya berbeda: 429 berarti mengurangi kecepatan, 503 berarti server sedang bermasalah.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Rate** | Jumlah rata-rata request yang diizinkan per satuan waktu, mis. 10/detik. |
| **Burst** | Jumlah maksimal request yang boleh datang sekaligus (kapasitas bucket). |
| **Token** | "Tiket" untuk satu request. Diisi ulang sesuai rate, maksimal sebanyak burst. |
| **Token bucket** | Algoritma rate limit dengan bucket token yang terisi ulang terus-menerus. |
| **Leaky bucket** | Algoritma yang mengeluarkan request dengan kecepatan konstan, seperti ember bocor. |
| **Fixed window** | Counter per jendela waktu tetap (per menit, per jam) yang di-reset di awal jendela. |
| **Sliding window** | Jendela yang "bergeser" bersama waktu: selalu melihat N detik terakhir. |
| **429 Too Many Requests** | Status HTTP untuk "kamu melebihi batas". |
| **Retry-After** | Header response: berapa detik (atau sampai tanggal berapa) client harus menunggu. |
| **Throttling** | Memperlambat (menunda) request, bukan menolaknya. |
| **Load shedding** | Menolak sebagian request saat server kelebihan beban, apa pun client-nya. |
| **Key** | Identitas yang dibatasi: IP, user ID, API key, atau kombinasi dengan endpoint. |

### Cek pemahaman

**1.** `rate.NewLimiter(5, 10)`. Setelah 1 jam tanpa request, berapa request yang bisa lolos di detik yang sama?

<details><summary>Jawaban</summary>

**10**, sebanyak burst. Token tidak menumpuk melebihi kapasitas bucket, berapa pun lamanya sepi. Setelah 10 itu habis, request berikutnya hanya lolos sekitar 5 per detik.

</details>

**2.** Limit fixed window 100 request per menit. Berapa maksimal request yang bisa lolos dalam rentang 2 detik?

<details><summary>Jawaban</summary>

**200**: 100 di detik terakhir jendela pertama dan 100 di detik pertama jendela berikutnya. Inilah masalah batas jendela.

</details>

**3.** Kenapa status yang tepat untuk rate limit adalah 429, bukan 500 atau 503?

<details><summary>Jawaban</summary>

500 berarti bug di server. 503 berarti server sedang tidak sanggup melayani siapa pun. 429 berarti client ini melebihi jatahnya, jadi client tahu masalahnya ada di kecepatan dia sendiri dan bisa membaca `Retry-After` untuk menunggu dengan benar.

</details>

**4.** Kamu memanggil API pihak ketiga yang membatasi 50 request/detik. Di sisi mana rate limiter dipasang?

<details><summary>Jawaban</summary>

Di sisi **client** (service kamu), sebelum memanggil API itu, biasanya dengan `lim.Wait(ctx)` agar request menunggu giliran alih-alih ditolak. Rate limit tidak hanya untuk melindungi server sendiri, tapi juga untuk menjadi "tetangga yang sopan" bagi dependency.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Lima algoritma dalam satu gambar

Semua algoritma rate limit menjawab pertanyaan yang sama dengan trade-off berbeda: **akurasi**, **memori per key**, dan **toleransi burst**.

```
waktu ─────────────────────────────────────────────────►

Fixed window     |■■■      |■■■      |      ■■■|■■■      |   counter per kotak
                 10:00     10:01     10:02     10:03         lonjakan di batas: 2×

Sliding log      ●  ●   ●     ●  ●   ●   ●                   simpan SETIAP timestamp
                      [────── 60 detik terakhir ──────]       akurat, memori O(limit)

Sliding counter  prev: 80      curr: 30   (25% masuk jendela)
                 estimasi = 80 × 0.75 + 30 = 90                2 angka, aproksimasi

Token bucket     ▓▓▓░░  +2 token/detik, maks 5                 2 angka (token, waktu)
                                                               burst eksplisit

Leaky bucket     antrean → keluar 1 setiap 100ms               output rata, menambah latency
```

| Algoritma | Memori per key | Akurasi | Burst | Catatan |
|---|---|---|---|---|
| Fixed window | 1 counter + awal jendela | rendah di batas | hingga 2× limit di batas | paling murah, mudah di Redis (`INCR` + `EXPIRE`) |
| Sliding log | semua timestamp dalam jendela | tepat | tidak ada | mahal untuk limit besar (10.000/jam = 10.000 timestamp) |
| Sliding counter | 2 counter + awal jendela | aproksimasi (asumsi request tersebar rata) | kecil | dipakai Cloudflare; error < 1% di trafik nyata |
| Token bucket | token (float) + waktu terakhir | tepat untuk rate | eksplisit (burst) | `x/time/rate`, Stripe, AWS API Gateway |
| Leaky bucket | antrean | tepat | tidak ada (dihaluskan) | cocok untuk shaping output, misalnya kirim SMS |

---

## 2. Token bucket dari dalam

Implementasi naif akan menjalankan goroutine yang menambah token setiap 1/rate detik. Itu boros (satu goroutine dan ticker per key) dan tidak akurat. Implementasi yang benar menghitung token secara **malas** (*lazy refill*): saat ada request, hitung berapa token yang *seharusnya* sudah bertambah sejak terakhir dilihat.

```
state: tokens = 0.4, last = 10:00:00.000
rate = 2/detik, burst = 3

request datang di 10:00:00.500
  elapsed  = 0.5 detik
  tokens   = min(burst, 0.4 + 0.5 × 2) = 1.4
  last     = 10:00:00.500
  tokens >= 1 → lolos, tokens = 0.4
```

Dua angka per key: `tokens` (float) dan `last` (waktu). Tidak ada goroutine, tidak ada timer. Itulah kenapa token bucket bisa dipakai untuk jutaan key.

Kerangka implementasinya:

```go
type Bucket struct {
    mu     sync.Mutex
    rate   float64 // token per detik
    burst  float64
    tokens float64
    last   time.Time
}

func (b *Bucket) allow(now time.Time) bool {
    b.mu.Lock()
    defer b.mu.Unlock()
    // 1. refill sesuai waktu yang berlalu (abaikan jika now mundur)
    // 2. batasi dengan burst
    // 3. ambil 1 token jika tokens >= 1
    ...
}
```

Detail yang sering terlewat:

- **Waktu mundur.** Jam sistem bisa melompat mundur (NTP). `now.Sub(last)` negatif akan *mengurangi* token. Jangan refill jika `now` tidak setelah `last`. Di Go, `time.Now()` membawa *monotonic clock* sehingga `Sub` antar dua `time.Now()` aman dari lompatan jam dinding, tapi waktu dari `time.Date` atau hasil parsing tidak punya monotonic reading.
- **Float.** Token boleh pecahan. Kalau kamu memakai `int`, rate 0,5/detik tidak mungkin diwakili.
- **Bucket mulai penuh.** `x/time/rate` memulai dengan `burst` token. Ini disengaja: client baru tidak perlu menunggu.

### `x/time/rate`: Allow, Reserve, Wait

`rate.Limiter` punya tiga gaya pemakaian untuk tiga kebutuhan berbeda:

| Method | Perilaku | Cocok untuk |
|---|---|---|
| `Allow()` / `AllowN(t, n)` | Ambil token jika ada, **jangan tunggu** | Server: tolak dengan 429 |
| `Reserve()` / `ReserveN(t, n)` | Ambil token **sekarang atau di masa depan**, beri tahu harus menunggu berapa lama | Menghitung `Retry-After`, scheduling manual |
| `Wait(ctx)` / `WaitN(ctx, n)` | **Blokir** sampai token tersedia atau ctx selesai | Client: memanggil API pihak ketiga dengan sopan |

`Reserve` itu menarik: ia **berutang** token. Token boleh menjadi negatif, dan reservasi berikutnya antre di belakangnya:

```go
l2 := rate.NewLimiter(1, 1)
r1 := l2.ReserveN(t, 1)
r2 := l2.ReserveN(t, 1)
r3 := l2.ReserveN(t, 1)
fmt.Println(r1.OK(), r1.DelayFrom(t), r2.DelayFrom(t), r3.DelayFrom(t))
r3.CancelAt(t)
fmt.Printf("token setelah cancel r3: %.1f\n", l2.TokensAt(t))
r4 := l2.ReserveN(t, 5)
fmt.Println("reserve 5 dengan burst 1:", r4.OK())
```

Output:

```
true 0s 1s 2s
token setelah cancel r3: -1.0
reserve 5 dengan burst 1: false
```

- `r2` harus menunggu 1 detik, `r3` 2 detik. Token di bucket sekarang −2.
- `CancelAt` mengembalikan token r3. Token jadi −1 karena r2 masih memegang utangnya.
- Meminta lebih dari burst tidak akan pernah bisa dipenuhi, jadi `OK()` bernilai false.

**Jebakan:** kalau kamu memakai `Reserve` hanya untuk "melihat" berapa lama harus menunggu, lalu menolak request, kamu **wajib** memanggil `Cancel`. Kalau tidak, request yang ditolak tetap menghabiskan token, dan client yang patuh `Retry-After` akan ditolak lagi.

`Wait` cukup pintar untuk tidak tidur sia-sia. Jika waktu tunggunya melewati deadline context, ia langsung mengembalikan error:

```go
l3 := rate.NewLimiter(1, 1)
l3.Allow()
ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
defer cancel()
start := time.Now()
err := l3.Wait(ctx)
fmt.Println(err, time.Since(start) < 10*time.Millisecond)
```

Output:

```
rate: Wait(n=1) would exceed context deadline true
```

Konstruktor kecil yang berguna: `rate.Every(100*time.Millisecond)` sama dengan `rate.Limit(10)`, dan `rate.Inf` berarti tanpa batas (burst diabaikan).

---

## 3. Leaky bucket: menghaluskan output

Leaky bucket membalik sudut pandang. Request masuk ke antrean (ember), lalu "bocor" keluar dengan kecepatan konstan. Kalau ember penuh, request baru ditolak.

```
request masuk (tidak beraturan)
   ▼ ▼▼▼   ▼    ▼▼
 ┌─────────────────┐
 │ ● ● ● ● ●       │  kapasitas antrean = 10
 └────────┬────────┘
          ▼  satu request setiap 100 ms (rata)
      ke dependency
```

Di Go, leaky bucket paling alami ditulis dengan channel dan ticker:

```go
queue := make(chan Job, 10)           // ember
go func() {
    tick := time.NewTicker(100 * time.Millisecond)
    defer tick.Stop()
    for job := range queue {
        <-tick.C                      // satu per tick
        send(job)
    }
}()

select {
case queue <- job:                    // masuk ember
default:
    return ErrBucketFull              // ember penuh → tolak
}
```

Bedanya dengan token bucket: token bucket mengizinkan burst lewat **seketika**, sedangkan leaky bucket selalu meratakan output dan menambah latency. Untuk API server (yang ingin menjawab secepatnya), token bucket lebih tepat. Untuk *traffic shaping* ke dependency yang sensitif terhadap lonjakan (kirim email massal, webhook ke sistem lama), leaky bucket lebih tepat. Token bucket dengan `burst = 1` dan `Wait` memberi efek yang mirip leaky bucket.

---

## 4. Fixed window dan masalah batas

Fixed window populer karena gampang dibuat di Redis dengan dua perintah:

```
INCR   rl:user42:202501011000     → 1, 2, 3, ...
EXPIRE rl:user42:202501011000 60
```

Kuncinya adalah awal jendela (`now.Truncate(window)`). Setiap jendela punya counter sendiri, dan counter lama kedaluwarsa sendiri.

Kelemahan utamanya (lonjakan 2× di batas) sudah kita lihat di bagian Dasar. Kelemahan kedua yang jarang disadari adalah **thundering herd di awal jendela**: semua client yang ditolak di menit ini akan mencoba lagi tepat di detik :00 berikutnya, sehingga server menerima lonjakan setiap menit. Sliding window dan token bucket tidak punya "titik reset" yang sama untuk semua orang.

---

## 5. Sliding window: log dan counter

### Sliding window log

Simpan timestamp setiap request yang lolos. Saat request baru datang, buang timestamp yang lebih lama dari `now - window`, lalu hitung sisanya.

```
limit 3, window 60s, request di 10:01:10

log: [10:00:05, 10:00:30, 10:00:59, 10:01:05]
      └─ dibuang (≤ 10:00:10)
sisa: 3 → tolak
```

Akurat, tapi memorinya sebanding dengan limit. Untuk "10.000 request per jam per user" × 100.000 user, itu satu miliar timestamp. Di Redis, ini biasanya dibuat dengan sorted set (`ZADD`, `ZREMRANGEBYSCORE`, `ZCARD`).

Detail implementasi di Go: timestamp tersimpan berurutan, jadi cukup buang dari depan. Hati-hati dengan `s.ts = s.ts[i:]`: pointer slice terus maju, dan backing array lama baru dilepas saat `append` mengalokasi ulang (lihat topik Slice). Menyalin ke depan (`append(s.ts[:0], s.ts[i:]...)`) menjaga memori tetap terbatas.

### Sliding window counter

Kompromi cerdas: simpan hanya counter jendela **sebelumnya** dan **sekarang**, lalu anggap request di jendela sebelumnya tersebar rata.

```
window = 60s, limit = 100, sekarang 10:01:15 (25% masuk jendela 10:01)

 jendela 10:00 (prev = 80)       jendela 10:01 (curr = 30)
 ├───────────────────────────────┼──────────────────────────────┤
           ◄──────── 60 detik terakhir ────────►
           75% dari prev               25% berlalu

 estimasi = 80 × (1 − 0.25) + 30 = 90
 request ini ikut dihitung: 90 + 1 = 91 ≤ 100 → lolos, curr = 31
```

Cloudflare melaporkan algoritma ini hanya salah memutuskan sekitar 0,003% request di trafik nyata. Memorinya dua counter per key, dan di Redis cukup dua key fixed window yang sudah ada.

Dua detail yang sering salah:

- **Jendela yang tidak bersebelahan.** Jika request terakhir di 10:00 dan sekarang 10:05, counter 10:00 bukan "jendela sebelumnya". Prev harus 0.
- **Request yang ditolak tidak dihitung.** Kalau dihitung, client yang terus mencoba akan terkunci selamanya, karena setiap percobaan memperpanjang hukumannya. Kadang perilaku itu justru diinginkan (anti brute force), tapi putuskan dengan sadar.

---

## 6. Limiter per client

Limiter global melindungi server, tapi tidak adil. Yang biasanya kamu mau adalah **satu bucket per client**:

```go
type entry struct {
    lim      *rate.Limiter
    lastSeen time.Time
}

type PerClient struct {
    mu sync.Mutex
    m  map[string]*entry
    r  rate.Limit
    b  int
}

func (p *PerClient) get(key string, now time.Time) *rate.Limiter {
    p.mu.Lock()
    defer p.mu.Unlock()
    e, ok := p.m[key]
    if !ok {
        e = &entry{lim: rate.NewLimiter(p.r, p.b)}
        p.m[key] = e
    }
    e.lastSeen = now
    return e.lim
}
```

### Jebakan 1: map yang tumbuh tanpa batas

Setiap IP baru menambah entry. Penyerang dengan IP acak (atau sekadar trafik normal selama berminggu-minggu) membuat map tumbuh sampai OOM. Solusinya, **bersihkan entry yang lama tidak dipakai**:

```go
func (p *PerClient) cleanupLoop(ctx context.Context, every, idle time.Duration) {
    t := time.NewTicker(every)
    defer t.Stop()
    for {
        select {
        case <-ctx.Done():
            return
        case now := <-t.C:
            p.mu.Lock()
            for k, e := range p.m {
                if now.Sub(e.lastSeen) > idle {
                    delete(p.m, k)
                }
            }
            p.mu.Unlock()
        }
    }
}
```

Menghapus entry aman: client yang kembali akan mendapat bucket **penuh**, dan itu wajar karena ia sudah diam lebih lama dari waktu yang dibutuhkan untuk mengisi bucket. Pilih `idle` minimal `burst / rate` supaya penghapusan tidak memberi token gratis. Alternatif lain adalah LRU cache berukuran tetap.

### Jebakan 2: key yang salah

- **`r.RemoteAddr` berisi port** (`10.0.0.1:52344`). Setiap koneksi baru punya port berbeda, jadi tanpa `net.SplitHostPort` setiap koneksi dapat bucket sendiri.
- **Di belakang load balancer**, `RemoteAddr` adalah IP load balancer. Semua client berbagi satu bucket. Gunakan `X-Forwarded-For`, tapi **hanya** jika request memang datang dari proxy tepercaya. Kalau tidak, penyerang bisa mengisi header itu dengan nilai acak dan lolos dari limit.
- **NAT kantor/kampus**: ratusan user berbagi satu IP. Untuk endpoint yang butuh login, key yang lebih adil adalah user ID atau API key, dengan IP sebagai cadangan untuk request anonim.
- **IPv6**: satu client biasanya memegang satu blok `/64` utuh. Membatasi per alamat IPv6 penuh praktis tidak membatasi apa pun.

### Jebakan 3: lock global sebagai bottleneck

Satu mutex untuk semua key berarti semua request antre di lock yang sama. Untuk trafik besar, pecah map menjadi beberapa shard (`hash(key) % 64`) yang masing-masing punya mutex, atau gunakan `sync.Map` jika pola aksesnya banyak membaca. Ukur dulu: untuk ribuan request per detik, satu mutex biasanya bukan masalah.

---

## 7. Middleware HTTP: 429, Retry-After, dan header RateLimit

Response 429 yang baik memberi tahu client **kapan** ia boleh mencoba lagi dan **berapa sisa** kuotanya, supaya client bisa memperlambat diri sebelum ditolak.

```
HTTP/1.1 429 Too Many Requests
Retry-After: 2
RateLimit-Limit: 100
RateLimit-Remaining: 0
Content-Type: text/plain; charset=utf-8

rate limit exceeded
```

| Header | Isi | Status |
|---|---|---|
| `Retry-After` | detik (`120`) atau HTTP-date | standar (RFC 9110) |
| `X-RateLimit-Limit`, `X-RateLimit-Remaining`, `X-RateLimit-Reset` | konvensi lama, dipakai GitHub dll. | de facto |
| `RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset` | draft IETF versi awal | banyak dipakai |
| `RateLimit-Policy: "default";q=100;w=60` dan `RateLimit: "default";r=0;t=2` | draft IETF terbaru (format structured fields) | masih draft |

Karena standarnya belum final, pilih satu konvensi, dokumentasikan, dan konsisten. Di latihan kita memakai `RateLimit-Limit` dan `RateLimit-Remaining`.

Menghitung `Retry-After` dari token bucket: kalau token sekarang `t` (< 1) dan rate `r` per detik, waktu sampai 1 token adalah `(1 − t) / r` detik. **Bulatkan ke atas.** Kalau kamu membulatkan ke bawah, `Retry-After: 0` untuk tunggu 0,4 detik akan membuat client langsung mencoba lagi dan ditolak lagi.

Hal lain yang perlu diperhatikan:

- **Pasang header di response yang lolos juga**, bukan hanya di 429. Client yang membaca `RateLimit-Remaining: 2` bisa melambat sebelum ditolak.
- **Jangan panggil `next`** setelah menulis 429.
- **Letakkan rate limit sedini mungkin** di rantai middleware, sebelum parsing body, query database, atau verifikasi password yang mahal. Tapi untuk limit per user, autentikasi harus jalan dulu supaya user ID-nya diketahui. Pola umumnya dua lapis: limit per IP yang longgar di depan, limit per user yang lebih ketat setelah auth.
- **Bedakan per endpoint.** `POST /login` (target brute force) butuh limit jauh lebih ketat dari `GET /products`. Key bisa berupa `user:42:POST /login`.

---

## 8. Rate limit terdistribusi

Limiter di memori hanya benar jika ada **satu** instance. Dengan 4 instance di belakang load balancer, limit "100/menit" efektif menjadi sampai 400/menit, karena setiap instance punya bucket sendiri.

```
             ┌─► instance A (bucket sendiri: 100)
client ──LB──┼─► instance B (bucket sendiri: 100)    efektif: 400/menit
             ├─► instance C (bucket sendiri: 100)
             └─► instance D (bucket sendiri: 100)
```

Pilihannya:

1. **Bagi limit per instance** (`100/4`). Murah, tapi meleset jika load balancer tidak membagi rata atau jumlah instance berubah saat autoscaling.
2. **Penyimpanan bersama**, biasanya Redis. Semua instance membaca dan menulis state yang sama.
3. **Rate limit di gateway** (Nginx `limit_req`, Envoy, API gateway cloud). Satu titik yang melihat semua trafik.

Ilustrasi fixed window di Redis (pseudo-code, tidak dipakai di latihan):

```go
// key per jendela: "rl:{client}:{awal jendela}"
key := fmt.Sprintf("rl:%s:%d", client, now.Truncate(time.Minute).Unix())
n, err := rdb.Incr(ctx, key).Result()
if err != nil {
    return allowOnError // putuskan: fail-open atau fail-closed?
}
if n == 1 {
    rdb.Expire(ctx, key, 2*time.Minute)
}
allowed := n <= limit
```

Untuk token bucket atau sliding window yang benar, logika baca-hitung-tulis harus **atomik**. Dua instance yang membaca `tokens = 1` bersamaan akan sama-sama meloloskan request. Solusinya adalah script Lua yang dijalankan Redis secara atomik (`EVAL`). Library seperti `go-redis/redis_rate` (algoritma GCRA) sudah melakukannya.

Keputusan penting yang harus dibuat dengan sadar: **apa yang terjadi jika Redis mati?**

- **Fail-open** (izinkan semua): API tetap jalan, tapi tanpa perlindungan. Cocok untuk limit keadilan.
- **Fail-closed** (tolak semua): aman, tapi Redis menjadi single point of failure untuk seluruh API. Cocok untuk limit keamanan (login, OTP).
- **Fallback lokal**: kembali ke limiter di memori dengan limit per instance. Sering menjadi kompromi terbaik.

Tambahkan timeout pendek (mis. 50 ms) untuk panggilan ke Redis. Rate limiter yang lambat membuat semua request lambat.

---

## 9. Bug production yang sering terjadi

| Gejala | Penyebab |
|---|---|
| Limit tidak pernah tercapai | key memakai `RemoteAddr` dengan port, atau limiter dibuat baru di setiap request (`rate.NewLimiter` di dalam handler) |
| Semua user kena 429 bersamaan | di belakang LB/proxy, semua key = IP proxy |
| Memori naik pelan berhari-hari | map per client tanpa cleanup |
| Client patuh Retry-After tapi tetap ditolak | request yang ditolak tetap memakan token (`Reserve` tanpa `Cancel`), atau Retry-After dibulatkan ke bawah |
| Lonjakan setiap pergantian menit | fixed window + semua client retry di detik :00 |
| Limit bisa dilewati dengan header palsu | `X-Forwarded-For` dipercaya dari mana saja |
| Latency semua endpoint naik | rate limiter terdistribusi tanpa timeout ke Redis |

---

## 10. Checklist best practice

1. **Token bucket** sebagai default (`x/time/rate`). Rate untuk rata-rata, burst untuk lonjakan wajar.
2. **Satu limiter per key, dibuat sekali**, bukan di setiap request. Bersihkan key yang menganggur.
3. **Pilih key dengan hati-hati**: user/API key jika ada, IP tanpa port jika anonim, `X-Forwarded-For` hanya dari proxy tepercaya.
4. **Balas 429** dengan `Retry-After` yang dibulatkan ke atas, plus header sisa kuota.
5. **Request yang ditolak tidak boleh memakan token**, kecuali kamu sengaja menghukum.
6. **Limit berbeda per endpoint**: login dan OTP jauh lebih ketat.
7. **Di sisi client**, pakai `Wait(ctx)` untuk menghormati limit dependency.
8. **Multi-instance**: tentukan strategi (bagi limit, Redis atomik, atau gateway) dan perilaku saat Redis mati.
9. **Jangan panggil `time.Now()` langsung di logika limiter.** Terima waktu sebagai parameter supaya bisa dites tanpa `time.Sleep`.
10. **Pantau**: hitung jumlah 429 per key/endpoint. Lonjakan 429 adalah sinyal (client bug, serangan, atau limit terlalu ketat).

---

## Ringkasan

- Rate limit melindungi service sendiri, keadilan antar client, dan dependency. Ia membuat kegagalan menjadi sopan (429) alih-alih berantakan.
- **Token bucket** = rate (isi ulang) + burst (kapasitas), dihitung malas dengan dua angka per key. `x/time/rate` menyediakan `Allow` (tolak), `Reserve` (hitung tunggu, wajib `Cancel` jika tidak dipakai), dan `Wait` (blokir dengan ctx).
- **Leaky bucket** meratakan output dengan antrean, cocok untuk shaping ke dependency.
- **Fixed window** murah tapi bisa meloloskan 2× limit di batas jendela. **Sliding log** akurat tapi mahal. **Sliding counter** adalah aproksimasi murah yang cukup akurat.
- Limiter per client butuh cleanup, key yang benar (tanpa port, proxy tepercaya), dan perhatian ke NAT/IPv6.
- Response 429 yang baik memuat `Retry-After` (dibulatkan ke atas) dan header sisa kuota.
- Di banyak instance, limit di memori menjadi N× lebih longgar. Gunakan penyimpanan bersama yang atomik dan putuskan fail-open atau fail-closed.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

# Interview: Rate Limiter: Token Bucket & Sliding Window

Rate limiter adalah soal favorit di interview backend dan system design ("rancang rate limiter untuk API publik"). Junior diharapkan tahu token bucket dan status 429. Senior diharapkan bisa membandingkan algoritma, menjelaskan jebakan per-client (key, memori), dan merancang versi terdistribusi beserta perilaku saat Redis mati. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Jelaskan token bucket. Apa arti rate dan burst?

<details><summary>Lihat jawaban</summary>

Bucket berisi token dengan kapasitas `burst`. Token diisi ulang dengan kecepatan `rate` per detik, tidak pernah melebihi kapasitas. Setiap request mengambil satu token; jika kosong, request ditolak (atau menunggu).

- **Rate** membatasi rata-rata jangka panjang.
- **Burst** menentukan seberapa besar lonjakan sesaat yang ditoleransi setelah periode sepi.

Implementasinya tidak memakai timer: token dihitung malas saat request datang, `tokens = min(burst, tokens + elapsed × rate)`. State per key hanya dua angka.

</details>

### Apa beda token bucket dan leaky bucket?

<details><summary>Lihat jawaban</summary>

Token bucket mengizinkan burst lewat **seketika** selama token ada. Leaky bucket memasukkan request ke antrean lalu mengeluarkannya dengan kecepatan **konstan**, sehingga output selalu rata tetapi latency bertambah. Token bucket cocok untuk API server yang ingin menjawab secepatnya; leaky bucket cocok untuk traffic shaping ke dependency yang sensitif lonjakan. Token bucket dengan burst 1 plus `Wait` berperilaku mirip leaky bucket.

</details>

### Apa masalah fixed window, dan bagaimana sliding window memperbaikinya?

<details><summary>Lihat jawaban</summary>

Fixed window me-reset counter di batas jendela, sehingga client bisa mengirim `limit` request di akhir jendela dan `limit` lagi di awal jendela berikutnya, total 2× limit dalam waktu singkat. Selain itu semua client yang ditolak cenderung retry tepat di awal jendela (lonjakan periodik).

- **Sliding log** menyimpan setiap timestamp dan menghitung yang ada di `(now−window, now]`. Akurat, tapi memori O(limit) per key.
- **Sliding counter** menyimpan counter jendela sebelumnya dan sekarang, lalu mengestimasi `prev × (1 − elapsed/window) + curr`. Memori konstan, akurasi cukup baik dengan asumsi request tersebar rata.

</details>

### Kapan memakai `Allow`, `Reserve`, dan `Wait` di `x/time/rate`?

<details><summary>Lihat jawaban</summary>

- `Allow`: di sisi **server**, untuk menolak dengan 429 tanpa menunggu.
- `Wait(ctx)`: di sisi **client**, untuk menunggu giliran sebelum memanggil dependency yang punya kuota. Ia menghormati ctx dan langsung gagal jika waktu tunggunya melewati deadline.
- `Reserve`: saat kamu perlu tahu **berapa lama** harus menunggu (menghitung `Retry-After`, menjadwalkan pekerjaan). Reservasi memakai token di muka (token bisa negatif), jadi jika tidak jadi dipakai harus `Cancel`.

</details>

### Kamu membuat limiter per IP dengan map. Apa saja yang bisa salah?

<details><summary>Lihat jawaban</summary>

1. **Memori tumbuh tanpa batas**: setiap IP baru menambah entry. Perlu cleanup berkala berdasarkan last-seen, atau LRU berukuran tetap.
2. **Key salah**: `RemoteAddr` berisi port (setiap koneksi dapat bucket baru); di belakang load balancer semua request punya IP yang sama; `X-Forwarded-For` bisa dipalsukan jika dipercaya dari mana saja.
3. **NAT dan IPv6**: banyak user di balik satu IP (terlalu ketat), atau satu user memegang satu blok /64 (terlalu longgar).
4. **Kontensi lock**: satu mutex global untuk semua key. Solusinya sharding.
5. **Data race**: map diakses tanpa lock dari banyak goroutine handler.

</details>

### Bagaimana menghitung `Retry-After` dari token bucket, dan kenapa harus dibulatkan ke atas?

<details><summary>Lihat jawaban</summary>

Jika token sekarang `t < 1` dan rate `r` per detik, waktu sampai satu token adalah `(1 − t) / r` detik. `Retry-After` dalam detik bulat, jadi harus dibulatkan **ke atas**: membulatkan 0,4 detik menjadi 0 membuat client patuh langsung mencoba lagi dan ditolak lagi, sehingga terjadi loop request sia-sia. Minimal 1.

</details>

### Rate limit di 5 instance. Limitnya 100/menit per user. Bagaimana desainnya?

<details><summary>Lihat jawaban</summary>

Limiter di memori membuat limit efektif sampai 500/menit. Opsi:

1. **Bagi limit per instance** (20 per instance). Murah, tapi meleset jika distribusi load balancer tidak rata atau jumlah instance berubah.
2. **State bersama di Redis**: fixed window dengan `INCR` + `EXPIRE`, sliding window dengan sorted set, atau token bucket/GCRA dengan script Lua agar baca-hitung-tulis atomik.
3. **Di gateway** (Envoy, Nginx, API gateway) yang melihat semua trafik.

Hal yang harus dibahas: atomisitas (dua instance membaca token yang sama), latency (timeout pendek ke Redis), dan **fail-open vs fail-closed** saat Redis mati. Jawaban senior: fail-open atau fallback ke limiter lokal untuk limit keadilan, fail-closed untuk limit keamanan seperti login/OTP.

</details>

### Kenapa limiter sebaiknya menerima waktu sebagai parameter alih-alih memanggil `time.Now()`?

<details><summary>Lihat jawaban</summary>

Supaya bisa dites **deterministik**: test bisa memajukan waktu 1 jam dalam satu baris tanpa `time.Sleep`, dan hasilnya selalu sama di CI. `x/time/rate` sendiri menyediakan varian `AllowN(t, n)`, `ReserveN(t, n)`, dan `TokensAt(t)` untuk alasan ini. Alternatifnya adalah menyuntikkan interface clock, atau memakai `testing/synctest` (Go 1.25) yang menjalankan test dengan jam virtual.

</details>

### Request yang ditolak, apakah sebaiknya ikut dihitung?

<details><summary>Lihat jawaban</summary>

Umumnya **tidak**. Jika dihitung, client yang terus mencoba akan terkunci selamanya karena setiap percobaan memperpanjang hukumannya, dan client patuh `Retry-After` tetap ditolak. Pengecualian yang disengaja: proteksi brute force (login, OTP), di mana menghukum percobaan berulang memang tujuannya. Yang penting keputusannya disadari dan didokumentasikan.

</details>

---

## Tebak Output

### Soal 1

```go
t := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
lim := rate.NewLimiter(1, 3)
n := 0
for range 5 {
    if lim.AllowN(t, 1) {
        n++
    }
}
a := lim.AllowN(t.Add(2*time.Second), 1)
b := lim.AllowN(t.Add(2*time.Second), 1)
c := lim.AllowN(t.Add(2*time.Second), 1)
fmt.Println(n, a, b, c)
```

<details><summary>Lihat jawaban</summary>

`3 true true false`

Bucket mulai penuh (3 token), jadi 3 dari 5 request pertama lolos. Dua detik kemudian ada 2 token baru (1/detik × 2), jadi dua lolos dan yang ketiga ditolak.

</details>

### Soal 2

```go
l := rate.NewLimiter(1, 1)
for i := range 3 {
    r := l.ReserveN(t, 1)
    if r.DelayFrom(t) > 0 {
        fmt.Println(i, "tolak, tunggu", r.DelayFrom(t))
        continue
    }
    fmt.Println(i, "lolos")
}
fmt.Println("+1s:", l.AllowN(t.Add(time.Second), 1), "+3s:", l.AllowN(t.Add(3*time.Second), 1))
```

<details><summary>Lihat jawaban</summary>

```
0 lolos
1 tolak, tunggu 1s
2 tolak, tunggu 2s
+1s: false +3s: true
```

Request 1 dan 2 "ditolak", tapi reservasinya tidak di-`Cancel`, jadi token tetap terpakai dan bucket berutang sampai −2. Satu detik kemudian token baru −1, sehingga request yang seharusnya lolos ditolak. Baru di +3s token kembali ke 1. Inilah bug "client patuh Retry-After tapi tetap ditolak". Perbaikannya: `r.CancelAt(t)` sebelum `continue`.

</details>

### Soal 3

```go
fmt.Println(
    rate.NewLimiter(10, 0).Allow(),
    rate.NewLimiter(rate.Inf, 0).Allow(),
    rate.NewLimiter(0, 2).Allow(),
)
```

<details><summary>Lihat jawaban</summary>

`false true true`

- Burst 0: bucket tidak pernah bisa menampung satu token pun, jadi selalu menolak walaupun rate 10.
- `rate.Inf`: semua request lolos, burst diabaikan.
- Rate 0 burst 2: bucket mulai penuh, jadi dua request pertama lolos, lalu selamanya ditolak.

</details>

### Soal 4

```go
wib := time.FixedZone("WIB", 7*3600)
x := time.Date(2025, 1, 1, 10, 30, 0, 0, wib)
fmt.Println(x.Truncate(time.Hour))
fmt.Println(x.Truncate(24 * time.Hour))
```

<details><summary>Lihat jawaban</summary>

```
2025-01-01 10:00:00 +0700 WIB
2025-01-01 07:00:00 +0700 WIB
```

`Truncate` bekerja pada waktu absolut (sejak zero time, praktis UTC), bukan jam lokal. Untuk jendela per jam hasilnya sama karena offset WIB adalah jam bulat, tapi jendela "per hari" berganti pukul 07:00 WIB, bukan tengah malam. Kalau kuota harian harus reset tengah malam waktu lokal, hitung awal hari dengan `time.Date(y, m, d, 0, 0, 0, 0, loc)`.

</details>

### Soal 5

```go
ok := 0
for range 5 {
    if rate.NewLimiter(1, 1).Allow() {
        ok++
    }
}
fmt.Println(ok)
```

<details><summary>Lihat jawaban</summary>

`5`

Setiap iterasi membuat limiter baru yang penuh. Di production bentuknya `lim := rate.NewLimiter(...)` di dalam handler: rate limit yang tidak pernah membatasi apa pun. Limiter harus dibuat sekali dan dibagi (per server atau per key).

</details>

---

## Live Coding

### Tulis token bucket yang aman untuk banyak goroutine, tanpa goroutine pengisi ulang.

<details><summary>Lihat jawaban</summary>

```go
type Bucket struct {
    mu     sync.Mutex
    rate   float64
    burst  float64
    tokens float64
    last   time.Time
}

func NewBucket(rate float64, burst int, now time.Time) *Bucket {
    return &Bucket{rate: rate, burst: float64(burst), tokens: float64(burst), last: now}
}

func (b *Bucket) Allow(now time.Time) bool {
    b.mu.Lock()
    defer b.mu.Unlock()
    if now.After(b.last) {
        b.tokens = min(b.burst, b.tokens+now.Sub(b.last).Seconds()*b.rate)
        b.last = now
    }
    if b.tokens < 1 {
        return false
    }
    b.tokens--
    return true
}
```

Yang dicari interviewer:

- **Lazy refill** dengan dua angka, bukan ticker per bucket.
- `min(burst, ...)` agar token tidak menumpuk.
- Guard waktu mundur.
- Mutex (atau atomic CAS) karena dipanggil dari banyak handler.
- Bonus: menerima `now` sebagai parameter agar mudah dites.

</details>

### Tulis middleware rate limit per IP yang tidak bocor memori.

<details><summary>Lihat jawaban</summary>

```go
type perIP struct {
    mu sync.Mutex
    m  map[string]*entry
    r  rate.Limit
    b  int
}

type entry struct {
    lim  *rate.Limiter
    seen time.Time
}

func (p *perIP) Middleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        host, _, err := net.SplitHostPort(r.RemoteAddr)
        if err != nil {
            host = r.RemoteAddr
        }
        now := time.Now()
        p.mu.Lock()
        e := p.m[host]
        if e == nil {
            e = &entry{lim: rate.NewLimiter(p.r, p.b)}
            p.m[host] = e
        }
        e.seen = now
        p.mu.Unlock()

        if !e.lim.AllowN(now, 1) {
            w.Header().Set("Retry-After", "1")
            http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
            return
        }
        next.ServeHTTP(w, r)
    })
}

func (p *perIP) Janitor(ctx context.Context, idle time.Duration) {
    t := time.NewTicker(time.Minute)
    defer t.Stop()
    for {
        select {
        case <-ctx.Done():
            return
        case now := <-t.C:
            p.mu.Lock()
            for k, e := range p.m {
                if now.Sub(e.seen) > idle {
                    delete(p.m, k)
                }
            }
            p.mu.Unlock()
        }
    }
}
```

Poin diskusi: `rate.Limiter` sudah thread-safe sehingga `AllowN` boleh dipanggil di luar lock map, janitor berhenti lewat ctx (tidak ada goroutine leak), `Retry-After` sebaiknya dihitung dari token sebenarnya, dan di belakang proxy key harus diambil dari `X-Forwarded-For` hanya jika proxy-nya tepercaya.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Trade-off, bukan satu jawaban benar.** Sebut minimal tiga algoritma dan bandingkan dari akurasi, memori per key, dan perilaku burst. Lalu pilih satu dengan alasan.
- **Pertanyaan klarifikasi dulu** di soal system design: limit per apa (user, IP, API key, endpoint)? Berapa instance? Boleh sedikit tidak akurat? Apa yang terjadi saat limiter sendiri rusak?
- **Kaitan ke operasional:** header `Retry-After`, metrik jumlah 429, limit berbeda untuk login, dan perilaku fail-open/fail-closed.

**Red flag yang harus dihindari:**

- Menjawab "pakai `time.Sleep`" untuk membatasi rate di server. Itu menahan goroutine dan koneksi, bukan menolak.
- Membuat goroutine/ticker per key untuk mengisi token.
- Tidak menyebut cleanup untuk map per client.
- Memakai `X-Forwarded-For` mentah-mentah sebagai key.
- Menganggap limiter di memori tetap benar setelah aplikasi di-scale ke banyak instance.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari tujuan: "Rate limit melindungi server dan dependency, dan membuat kegagalan jadi 429 yang jelas."
2. Jelaskan token bucket dengan dua angka (rate, burst) dan lazy refill.
3. Sebut alternatif (fixed/sliding window) beserta kelemahannya.
4. Naik level: per-client (key, cleanup), lalu terdistribusi (Redis atomik, fail-open/closed).
5. Tutup dengan cara mengetesnya: waktu disuntikkan, bukan `time.Sleep`.

**Pertanyaan balik yang bagus:** "Rate limit di sini dipasang di gateway atau di tiap service? Bagaimana kalian memutuskan limit untuk tiap paket pelanggan?" Ini menunjukkan kamu memikirkan rate limit sebagai fitur produk, bukan hanya teknis.

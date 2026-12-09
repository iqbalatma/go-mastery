# Latihan: Rate Limiter: Token Bucket & Sliding Window

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/13-resilience/01-rate-limit/`.

**Aturan main:** semua limiter menerima waktu sebagai parameter (`now time.Time`) atau lewat fungsi clock. **Jangan panggil `time.Now()`** di dalam limiter. Test memakai jam palsu dan "memutar waktu" sesukanya, jadi tidak ada `time.Sleep` dan hasilnya selalu sama. Boleh memakai `golang.org/x/time/rate`, `sync`, `math`, `net`, dan `strconv`.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (fixed window dan `x/time/rate`). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — FixedWindow ⭐

**Test:** `TestPemanasan01FixedWindow`

Lengkapi method `Allow` pada `FixedWindow`. Maksimal `Limit` request per jendela; jendela disejajarkan dengan `now.Truncate(Window)`. Request yang ditolak tidak dihitung.

```go
f := &FixedWindow{Limit: 3, Window: time.Minute}
f.Allow(10:00:00) // true
f.Allow(10:00:10) // true
f.Allow(10:00:20) // true
f.Allow(10:00:59) // false — jatah 10:00 habis
f.Allow(10:01:00) // true  — jendela baru
```

Test juga mendemonstrasikan **masalah batas jendela**: 3 request di 10:00:59 dan 3 di 10:01:00 semuanya lolos. Itu perilaku yang benar untuk fixed window (dan alasan kita butuh sliding window).

<details><summary>Petunjuk</summary>

Hitung `ws := now.Truncate(f.Window)`. Jika `ws` berbeda dari `f.start` (bandingkan dengan `Equal`), mulai jendela baru: `f.start = ws`, `f.count = 0`. Lalu tolak jika `f.count >= f.Limit`, selain itu `f.count++`.

</details>

---

## Pemanasan 2 — HitungLolos ⭐

**Test:** `TestPemanasan02HitungLolos`

Buat **satu** `rate.NewLimiter(r, burst)`, kirim satu request di setiap waktu pada `times` dengan `AllowN(t, 1)`, dan kembalikan jumlah yang lolos.

```go
// 1 token/detik, burst 1, request di 0s, 0.5s, 1s, 1.5s, 2s
HitungLolos(1, 1, times) // 3

// burst 3, lima request di detik yang sama
HitungLolos(1, 3, times) // 3

HitungLolos(100, 0, times)     // 0 — burst 0 tidak pernah mengizinkan apa pun
HitungLolos(rate.Inf, 0, times) // semua lolos
```

Tujuan soal ini: merasakan beda **rate** dan **burst**, dan bahwa `AllowN(t, n)` bisa dites dengan waktu buatan.

<details><summary>Petunjuk</summary>

Tiga baris: buat limiter di luar loop (bukan di dalamnya!), loop `times`, tambah counter jika `lim.AllowN(t, 1)`.

</details>

---

## Soal 1 — TokenBucket ⭐⭐

**Test:** `TestSoal01TokenBucket`

Tulis token bucket sendiri, tanpa `x/time/rate`.

- `NewTokenBucket(ratePerSec, burst, now)` membuat bucket **penuh** pada waktu `now`.
- Token bertambah `ratePerSec` per detik secara kontinu (boleh pecahan), maksimal `burst`.
- `Allow(now)` mengambil 1 token jika ada (`>= 1`).
- Jika `now` lebih awal dari waktu terakhir (jam mundur), jangan ubah token atau waktu terakhir.
- Aman dipakai dari banyak goroutine (test menjalankan 200 `Allow` bersamaan dengan burst 100 dan mengharapkan tepat 100 lolos).

```go
b := NewTokenBucket(2, 3, t0)
// t0: true true true false
// t0+250ms: false (0.5 token)   t0+500ms: true, lalu false
// t0+1 jam: hanya 3 yang lolos (dibatasi burst)
```

<details><summary>Petunjuk</summary>

Simpan `tokens float64` dan `last time.Time`, dilindungi `sync.Mutex`. Di `Allow`: jika `now.After(last)`, `tokens = min(burst, tokens + now.Sub(last).Seconds()*rate)` dan `last = now`. Lalu cek `tokens < 1`.

</details>

---

## Soal 2 — SlidingLog ⭐⭐

**Test:** `TestSoal02SlidingLog`

Sliding window log: simpan timestamp setiap request yang **lolos**. Request baru diizinkan jika jumlah timestamp dalam jendela `(now−window, now]` kurang dari `limit`.

```go
s := NewSlidingLog(2, 10*time.Second)
// 0s ✓  1s ✓  5s ✗  10s ✓ (0s keluar jendela)  10.5s ✗  11s ✓
s.Len() // 2
```

Edge case:

- Timestamp tepat di `now−window` sudah **keluar** jendela.
- Memori harus terbatas: setelah 10.000 request dengan limit 5, `Len()` tidak boleh lebih dari 5.
- Tidak perlu aman untuk banyak goroutine.

<details><summary>Petunjuk</summary>

Timestamp tersimpan berurutan, jadi cari index pertama yang `After(now.Add(-window))` lalu buang semua sebelumnya. `s.ts = append(s.ts[:0], s.ts[i:]...)` menggeser ke depan tanpa membuat backing array tumbuh terus.

</details>

---

## Soal 3 — SlidingCounter ⭐⭐

**Test:** `TestSoal03SlidingCounter`

Sliding window counter (aproksimasi ala Cloudflare). Simpan hanya `prev`, `curr`, dan awal jendela sekarang.

```
estimasi = prev × (1 − elapsed/window) + curr
izinkan jika estimasi + 1 <= limit, lalu curr++
```

```go
s := NewSlidingCounter(10, time.Minute)
// 10:00:01 ×12 → 10 lolos
// 10:01:30 ×8  → bobot prev 0.5, estimasi 5 → 5 lolos
// 10:01:45 ×5  → 2.5 + 5 = 7.5 → 2 lolos
// 10:02:00 ×5  → prev = 7 → 3 lolos
// 10:05:00 ×11 → jendela 10:04 kosong, prev = 0 → 10 lolos
```

Edge case: jika jendela sebelumnya **tidak bersebelahan** dengan jendela sekarang, `prev = 0`.

<details><summary>Petunjuk</summary>

`cs := now.Truncate(window)`. Jika `cs` berbeda dari awal jendela tersimpan: jika `cs == start + window`, `prev = curr`, selain itu `prev = 0`; lalu `curr = 0`, `start = cs`. Bobot: `1 - float64(now.Sub(cs))/float64(window)`.

</details>

---

## Soal 4 — KeyedLimiter ⭐⭐⭐

**Test:** `TestSoal04KeyedLimiter`

Limiter per client di atas `x/time/rate`.

- `Allow(key, now)` membuat `rate.NewLimiter(r, burst)` saat key pertama kali terlihat, mencatat waktu terakhir dipakai, dan mengembalikan `Decision`:
  - `Allowed`: lolos atau tidak.
  - `Remaining`: token **utuh** yang tersisa setelah request ini (`floor`, minimal 0).
  - `RetryAfter`: jika ditolak, waktu sampai 1 token tersedia; 0 jika lolos.
- **Request yang ditolak tidak boleh menghabiskan token.**
- `Cleanup(now)` menghapus key dengan `now − lastSeen > idleTTL` dan mengembalikan jumlahnya.
- `Len()`, `Burst()`. Semua method aman dipakai dari banyak goroutine.

```go
k := NewKeyedLimiter(1, 2, time.Minute)
k.Allow("a", t0)          // {true 1 0}
k.Allow("a", t0)          // {true 0 0}
k.Allow("a", t0+250ms)    // {false 0 750ms}
k.Allow("b", t0+250ms)    // {true ...} — bucket sendiri
k.Allow("a", t0+1s)       // {true ...}
```

<details><summary>Petunjuk</summary>

Satu `sync.Mutex` untuk map `key → *entry{lim, lastSeen}`. Setelah `AllowN(now, 1)`, baca `lim.TokensAt(now)`. Jika ditolak, `RetryAfter = (1 − tokens) / rate` detik. Hati-hati jika kamu memakai `ReserveN`: panggil `CancelAt` saat menolak, kalau tidak token ikut termakan.

</details>

---

## Soal 5 — Middleware ⭐⭐⭐

**Test:** `TestSoal05Middleware`

Middleware HTTP di atas `KeyedLimiter` dengan clock `now()`:

- **Key:** header `X-API-Key` jika ada; selain itu host dari `r.RemoteAddr` tanpa port (`net.SplitHostPort`; jika gagal, pakai `RemoteAddr` apa adanya).
- **Setiap response** diberi `RateLimit-Limit: <burst>` dan `RateLimit-Remaining: <remaining>`.
- **Ditolak:** status `429`, `Retry-After` dalam detik **dibulatkan ke atas, minimal 1**, dan `next` tidak dipanggil.

```
rate 0.5/detik, burst 2, IP 10.0.0.1
req 1 → 200  RateLimit-Remaining: 1
req 2 → 200  RateLimit-Remaining: 0
req 3 → 429  Retry-After: 2
t0+1.9s → 429  Retry-After: 1   (butuh 0.1s → dibulatkan ke atas)
```

<details><summary>Petunjuk</summary>

Set header `RateLimit-*` **sebelum** `WriteHeader`/`http.Error`, karena header yang di-set setelah status ditulis akan diabaikan. Untuk pembulatan: `max(1, int(math.Ceil(d.RetryAfter.Seconds())))`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Ubah `KeyedLimiter` menjadi 16 shard (map + mutex per shard, dipilih dengan `hash/maphash`). Tulis benchmark paralel (`b.RunParallel`) untuk membandingkan dengan versi satu mutex.
2. Implementasikan GCRA (*Generic Cell Rate Algorithm*): token bucket yang hanya menyimpan **satu** angka per key, yaitu "theoretical arrival time". Inilah yang dipakai `redis_rate`.
3. Tambahkan header `RateLimit-Reset` (detik sampai bucket penuh lagi) ke middleware.

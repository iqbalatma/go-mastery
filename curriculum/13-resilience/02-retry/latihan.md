# Latihan: Retry, Backoff & Jitter

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/13-resilience/02-retry/`.

**Aturan main:** fungsi yang perlu menunggu menerima `Sleep` yang bisa disuntikkan, dan keacakan memakai `*rand.Rand` dari parameter (`math/rand/v2`). Test memakai `Sleep` palsu yang hanya **mencatat** durasi jeda, jadi kamu bisa memeriksa urutan jeda persis tanpa benar-benar menunggu. Beberapa test memakai `Sleep` bawaan (nil) dengan deadline pendek, jadi implementasi bawaanmu harus berhenti saat ctx selesai. Tipe pendukung `RetryAfterError` sudah lengkap di `soal.go`.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (klasifikasi status dan exponential backoff). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — IsRetryableStatus ⭐

**Test:** `TestPemanasan01IsRetryableStatus`

Kembalikan `true` untuk status yang kemungkinan besar sementara: **408, 429, 500, 502, 503, 504**. Selain itu `false`, termasuk 2xx, 4xx lain, dan **501** (Not Implemented itu permanen).

```go
IsRetryableStatus(503) // true
IsRetryableStatus(404) // false
IsRetryableStatus(501) // false
```

<details><summary>Petunjuk</summary>

Satu `switch` dengan beberapa nilai dalam satu `case`.

</details>

---

## Pemanasan 2 — Backoff ⭐

**Test:** `TestPemanasan02Backoff`

`base × 2^attempt`, dibatasi `max`.

```go
Backoff(100*ms, 10*time.Second, 0) // 100ms
Backoff(100*ms, 10*time.Second, 3) // 800ms
Backoff(100*ms, time.Second, 4)    // 1s (1.6s dibatasi)
Backoff(time.Second, time.Hour, 62) // 1h — tidak boleh overflow!
Backoff(100*ms, time.Second, -1)   // 100ms
Backoff(0, time.Second, 3)         // 0
```

<details><summary>Petunjuk</summary>

Gandakan dalam loop, tapi berhenti dan kembalikan `max` begitu `d >= max/2` (penggandaan berikutnya pasti melewati max). Dengan begitu `d` tidak pernah overflow. `for range attempt` dengan attempt negatif tidak berjalan sama sekali.

</details>

---

## Soal 1 — Jitter ⭐⭐

**Test:** `TestSoal01Jitter`

Implementasikan tiga resep jitter:

| Fungsi | Rentang hasil |
|---|---|
| `FullJitter(d, r)` | `[0, d]` |
| `EqualJitter(d, r)` | `[d/2, d]` |
| `DecorrelatedJitter(base, max, prev, r)` | acak dalam `[base, prev×3]`, lalu dibatasi `max`; `prev < base` dianggap `base` |

`d <= 0` → 0. Test memakai `rand.New(rand.NewPCG(1, 2))` dan memeriksa rentang, keragaman nilai, dan rata-rata (harus dekat tengah rentang, artinya distribusinya merata).

<details><summary>Petunjuk</summary>

`r.Int64N(n)` menghasilkan `[0, n)`. Untuk rentang inklusif `[0, d]`, pakai `r.Int64N(int64(d) + 1)`. Untuk decorrelated: `base + rand[0, prev*3 - base]`, lalu `min(v, max)`.

</details>

---

## Soal 2 — ParseRetryAfter ⭐

**Test:** `TestSoal02ParseRetryAfter`

Parse header `Retry-After`: detik (bilangan bulat ≥ 0) atau HTTP-date.

```go
now := 2025-01-01 10:00:00 UTC
ParseRetryAfter("120", now)                           // 2m0s, true
ParseRetryAfter("Wed, 01 Jan 2025 10:00:30 GMT", now) // 30s, true
ParseRetryAfter("Wed, 01 Jan 2025 09:59:00 GMT", now) // 0, true (sudah lewat)
ParseRetryAfter("-5", now)                            // 0, false
ParseRetryAfter("1.5", now)                           // 0, false
ParseRetryAfter("99999999999999999999", now)          // 0, false
```

<details><summary>Petunjuk</summary>

Coba `strconv.ParseInt` dulu (ia menolak `1.5` dan angka yang terlalu besar untuk int64). Hati-hati: detik yang valid sebagai int64 bisa tetap overflow saat dikali `time.Second`. Jika gagal, coba `http.ParseTime`, yang menerima ketiga format tanggal HTTP.

</details>

---

## Soal 3 — Retry[T] ⭐⭐⭐

**Test:** `TestSoal03Retry`

Helper retry generik. Spesifikasi lengkap ada di doc comment `Retry`. Ringkasnya:

- `MaxAttempts` = total percobaan (≤ 0 berarti 1). **Jangan tidur setelah percobaan terakhir.**
- Cek ctx sebelum **setiap** percobaan.
- Jeda ke-n (n = 0, 1, ...) = `Backoff(Base, Max, n)` lalu `Jitter` (jika ada), **kecuali** error-nya `*RetryAfterError` dengan `After > 0` (cari dengan `errors.As`, karena bisa terbungkus): pakai `After` apa adanya, tanpa jitter.
- `Permanent(err)` → berhenti, kembalikan **err asli** (test membandingkan dengan `==`).
- Percobaan habis → error membungkus error terakhir.
- ctx selesai → error membungkus `ctx.Err()` **dan** error terakhir.
- `Sleep == nil` → tunggu sungguhan dengan `time.NewTimer` + `select` pada `ctx.Done()`.

```go
// gagal, gagal, sukses dengan Base 100ms
v, err := Retry(ctx, Policy{MaxAttempts: 5, Base: 100*ms, Max: time.Second, Sleep: s},
    func(ctx context.Context) (string, error) { ... })
// v = "ok", err = nil, jeda = [100ms 200ms]
```

<details><summary>Petunjuk</summary>

- `Permanent` cukup membungkus error dalam tipe privat `*permanentError` yang punya `Unwrap`. Di `Retry`, `errors.As(err, &pe)` lalu kembalikan `pe.err`.
- Untuk membungkus dua error: `fmt.Errorf("retry: %w (error terakhir: %w)", ctx.Err(), last)`.
- Jika ctx sudah selesai sebelum percobaan pertama, belum ada error terakhir: kembalikan `ctx.Err()` saja.

</details>

---

## Soal 4 — RetryBudget ⭐⭐

**Test:** `TestSoal04RetryBudget`

Retry throttling ala gRPC:

- Token mulai `maxTokens`.
- `OnFailure`: −1, minimal 0.
- `OnSuccess`: +ratio, maksimal `maxTokens`.
- `CanRetry`: `token > maxTokens/2`.
- Aman dari banyak goroutine.

```go
b := NewRetryBudget(10, 0.1)
// 4× OnFailure → token 6 → CanRetry true
// 1× lagi     → token 5 → CanRetry false (harus LEBIH dari 5)
```

<details><summary>Petunjuk</summary>

Satu `sync.Mutex` dan tiga float. Built-in `min` dan `max` bekerja untuk float64.

</details>

---

## Soal 5 — RetryTransport ⭐⭐⭐

**Test:** `TestSoal05RetryTransport`

`http.RoundTripper` yang me-retry dengan aman. Spesifikasi lengkap di doc comment. Yang diuji:

1. `GET` yang dijawab 503, 503, 200 → sukses di percobaan ke-3, jeda `Backoff(0)`, `Backoff(1)`.
2. Percobaan habis → response **terakhir** dikembalikan dengan body masih bisa dibaca.
3. **Setiap body response yang dibuang harus ditutup** (test menghitung `Close`).
4. `404` tidak di-retry.
5. `POST` tanpa `Idempotency-Key` hanya dikirim sekali; dengan key, di-retry dan **setiap percobaan mengirim body yang sama**.
6. Body tanpa `GetBody` hanya dikirim sekali.
7. `Retry-After: 3` dari server → jeda 3 detik (bukan Backoff).
8. Error jaringan di-retry.
9. Deadline ctx habis saat menunggu → `(nil, error membungkus DeadlineExceeded)`.

<details><summary>Petunjuk</summary>

- Hitung `n` (jumlah percobaan) di awal: jadikan 1 jika method tidak idempotent tanpa key, atau jika `req.Body != nil && req.Body != http.NoBody && req.GetBody == nil`.
- Percobaan pertama boleh memakai `req` asli. Percobaan berikutnya: `r := req.Clone(ctx)`, lalu `r.Body, err = req.GetBody()` jika `GetBody` ada.
- Setelah percobaan yang gagal (dan bukan yang terakhir): ambil jeda dari `Retry-After` jika valid, lalu `io.Copy(io.Discard, resp.Body)` dan `resp.Body.Close()`, baru tidur.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan ke `Retry` optimasi "jangan tidur jika deadline ctx tidak cukup": jika sisa waktu lebih kecil dari jeda, langsung kembalikan error.
2. Gabungkan `RetryBudget` ke `RetryTransport`: retry hanya jika `CanRetry()`, dan catat setiap sukses/gagal.
3. Tulis ulang test `Sleep bawaan benar-benar menunggu` memakai `testing/synctest` sehingga test selesai seketika walaupun jedanya 1 jam.

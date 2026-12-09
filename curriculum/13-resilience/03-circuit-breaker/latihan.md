# Latihan: Circuit Breaker & Bulkhead

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/13-resilience/03-circuit-breaker/`.

**Aturan main:** logika waktu memakai clock yang disuntikkan (`Settings.Now`, parameter `now`), jadi test memajukan waktu tanpa `time.Sleep`. Error (`ErrOpen`, `ErrTooManyProbes`, `ErrBulkheadFull`) dan tipe `State` sudah disediakan di `soal.go`; jangan diubah. Semua test dijalankan dengan `-race`, dan beberapa test menjalankan probe yang "menggantung" di goroutine lain untuk memastikan kamu tidak memegang lock saat menjalankan `fn`. Test punya batas waktu, jadi implementasi yang deadlock akan gagal dengan pesan "timeout menunggu", bukan hang.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (menghitung kegagalan dan memilah error). Soal 1–6 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — FailureCounter ⭐

**Test:** `TestPemanasan01FailureCounter`

Hitung kegagalan **berturut-turut**. Sukses me-reset ke 0. `Record` mengembalikan `true` jika hitungan sudah `>= Threshold`.

```go
c := &FailureCounter{Threshold: 3}
c.Record(false) // false (1)
c.Record(false) // false (2)
c.Record(true)  // false (0)
c.Record(false) // false (1)
c.Record(false) // false (2)
c.Record(false) // true  (3)
c.Record(false) // true  (4)
```

<details><summary>Petunjuk</summary>

Dua cabang: sukses → `c.n = 0`, gagal → `c.n++`. Lalu `return c.n >= c.Threshold`.

</details>

---

## Pemanasan 2 — CountsAsFailure ⭐

**Test:** `TestPemanasan02CountsAsFailure`

Putuskan apakah hasil panggilan HTTP menandakan **dependency** bermasalah:

| Hasil | Hasil fungsi |
|---|---|
| `err != nil` | `true`, kecuali `errors.Is(err, context.Canceled)` |
| status ≥ 500 | `true` |
| 2xx, 3xx, 4xx (termasuk 429) | `false` |

```go
CountsAsFailure(503, nil)                                  // true
CountsAsFailure(404, nil)                                  // false
CountsAsFailure(0, context.DeadlineExceeded)               // true
CountsAsFailure(0, fmt.Errorf("get: %w", context.Canceled)) // false
```

<details><summary>Petunjuk</summary>

Pakai `errors.Is`, bukan `==`, karena error-nya bisa terbungkus.

</details>

---

## Soal 1 — Breaker: Closed → Open ⭐⭐

**Test:** `TestSoal01BreakerOpen`

Mulai `NewBreaker`, `State`, dan `Do` (spesifikasi lengkap di doc comment `Breaker`). Soal ini menguji bagian closed dan open:

- `FailureThreshold` kegagalan berturut-turut → Open. Sukses me-reset. Default 5.
- Saat Open: `Do` mengembalikan `ErrOpen` dan **tidak menjalankan `fn`**.
- `Do` mengembalikan error dari `fn` apa adanya.
- `IsFailure` menentukan error mana yang dihitung. Error yang tidak dihitung diperlakukan seperti sukses (me-reset hitungan) tapi tetap dikembalikan.

```go
b := NewBreaker(Settings{FailureThreshold: 3, OpenTimeout: 10*time.Second, Now: clk.Now})
b.Do(gagal); b.Do(gagal); b.Do(sukses); b.Do(gagal); b.Do(gagal) // masih closed
b.Do(gagal)  // open
b.Do(apaSaja) // ErrOpen, apaSaja tidak dipanggil
```

<details><summary>Petunjuk</summary>

Normalisasi `Settings` di `NewBreaker` (default threshold, `HalfOpenMax`, `IsFailure`, `Now`). Struktur `Do`: kunci → putuskan → **buka kunci** → `err := fn()` → kunci lagi → catat hasil → kembalikan `err`. Buat satu fungsi `setState(st, now)` yang mereset semua counter supaya transisi selalu konsisten.

</details>

---

## Soal 2 — Breaker: Half-Open ⭐⭐⭐

**Test:** `TestSoal02BreakerHalfOpen`

Lengkapi breaker yang sama dengan state half-open:

1. Setelah `now − waktuDibuka >= OpenTimeout`, state menjadi HalfOpen (cek secara malas di `State` dan `Do`).
2. Maksimal `HalfOpenMax` probe **bersamaan**; selebihnya `ErrTooManyProbes` tanpa menjalankan `fn`.
3. `HalfOpenMax` sukses → Closed. Satu gagal → Open dengan timer baru.
4. **Generasi:** hasil dari panggilan yang dimulai sebelum state berganti harus diabaikan. Test menjalankan dua probe; probe A gagal (breaker open), lalu probe B sukses. Breaker harus tetap open.

```
t0      : gagal → open
t0+9.999: open
t0+10s  : half-open → probe sukses (1/2) → probe sukses (2/2) → closed
```

<details><summary>Petunjuk</summary>

Simpan `gen uint64` yang naik setiap `setState`. Di awal `Do`, setelah memutuskan boleh jalan, simpan `gen := b.gen` (dan `inflight++` jika half-open). Setelah `fn` selesai, jika `gen != b.gen`, langsung `return err` tanpa mencatat apa pun. Ingat `inflight--` saat probe selesai di generasi yang sama.

</details>

---

## Soal 3 — RollingWindow ⭐⭐

**Test:** `TestSoal03RollingWindow`

Jendela bergulir dengan bucket melingkar untuk ambang berbasis rasio.

- Ukuran bucket = `window / buckets`; `id = now.UnixNano() / ukuranBucket`; `slot = id % buckets`.
- `Record`: jika `slot.id != id`, kosongkan bucket itu dulu.
- `Counts(now)`: jumlahkan bucket dengan `id` dalam `(idSekarang − buckets, idSekarang]`.
- `ShouldTrip(now, minRequests, ratio)`: `total >= minRequests` dan `failures/total >= ratio`. Jendela kosong tidak pernah trip.
- Aman dari banyak goroutine.

```go
w := NewRollingWindow(10*time.Second, 10)
// t0: 3 sukses, 2 gagal         → Counts(t0)     = (5, 2)
// t0+5s: 1 gagal                → Counts(t0+5s)  = (6, 3)
//                                  Counts(t0+10s) = (1, 1)  bucket t0 keluar
```

<details><summary>Petunjuk</summary>

`type bucket struct{ id int64; total, fails int }` dalam slice berukuran tetap, plus satu mutex. Hati-hati pembagian float di `ShouldTrip`, dan cek `total > 0` lebih dulu.

</details>

---

## Soal 4 — Bulkhead ⭐⭐

**Test:** `TestSoal04Bulkhead`

Semaphore per dependency.

- `TryDo`: penuh → `ErrBulkheadFull` seketika, `fn` tidak dijalankan.
- `Do(ctx, fn)`: tunggu slot; jika ctx selesai lebih dulu, kembalikan error yang membungkus **`ErrBulkheadFull` dan `ctx.Err()`**.
- `InFlight()`: slot terpakai.
- Slot **wajib** kembali walaupun `fn` panic.

<details><summary>Petunjuk</summary>

`sem chan struct{}` berkapasitas `max`. Ambil slot dengan `select` (pakai `default` untuk `TryDo`, `<-ctx.Done()` untuk `Do`), lalu `defer func() { <-b.sem }()`. `len(b.sem)` adalah jumlah slot terpakai. Untuk membungkus dua error: `fmt.Errorf("%w: %w", ErrBulkheadFull, ctx.Err())`.

</details>

---

## Soal 5 — Shed ⭐⭐

**Test:** `TestSoal05Shed`

Middleware load shedding: jika request yang sedang diproses sudah `maxInFlight`, balas `503` dengan `Retry-After: 1` tanpa memanggil `next`. Hitungan harus turun walaupun `next` panic.

<details><summary>Petunjuk</summary>

`atomic.Int64` di dalam closure. `if n.Add(1) > max { n.Add(-1); ...503...; return }`, lalu `defer n.Add(-1)` sebelum memanggil `next`. Bisa juga memakai semaphore channel seperti Soal 4.

</details>

---

## Soal 6 — Fallback ⭐⭐

**Test:** `TestSoal06Fallback`

Degradasi anggun dengan nilai sukses terakhir.

- `fn` sukses → simpan nilai + waktu, kembalikan `(v, false, nil)`.
- `fn` gagal → jika ada nilai tersimpan dengan umur `<= MaxAge` (0 = tanpa batas), kembalikan `(nilaiLama, true, nil)`; jika tidak, `(zero, false, err)`.
- `fn` dipanggil **tanpa** lock. Aman dari banyak goroutine.

```go
f := &Fallback[string]{MaxAge: time.Minute, Now: clk.Now}
f.Get(gagal)                       // ("", false, errDown)
f.Get(sukses "kurs: 15000")        // ("kurs: 15000", false, nil)
// +30s
f.Get(gagal ErrOpen)               // ("kurs: 15000", true, nil)
// +61s
f.Get(gagal)                       // ("", false, errDown) — terlalu basi
```

<details><summary>Petunjuk</summary>

Tambahkan field privat `mu sync.Mutex`, `last T`, `at time.Time`, `has bool`. Panggil `fn` dulu, baru kunci untuk membaca/menulis cache. Buat helper `now()` yang memakai `f.Now` jika tidak nil.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Gabungkan `Breaker` dan `RollingWindow`: tambahkan opsi `ReadyToTrip func(total, failures int) bool` sehingga breaker bisa memakai ambang rasio.
2. Tambahkan callback `OnStateChange(from, to State)` dan pastikan dipanggil **setelah** lock dilepas (kenapa?).
3. Gabungkan dengan `Retry[T]` dari topik sebelumnya: pastikan `ErrOpen` diperlakukan sebagai permanen, lalu tulis test yang membuktikan retry tidak menunggu saat breaker terbuka.

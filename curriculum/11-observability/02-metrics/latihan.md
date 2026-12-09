# Latihan: Metrics: Counter, Histogram & RED Method

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi dan struct yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/11-observability/02-metrics/`.

**Aturan main:** jangan pakai library metrik (Prometheus client, OpenTelemetry metric). Semua dibangun dari `sync/atomic`, `sync`, `math`, `strconv`, `strings`, `slices`, `sort`, dan `net/http`. Struct `Counter`, `Gauge`, `Histogram`, dan `CounterVec` di `soal.go` masih kosong; tambahkan field yang kamu butuhkan. Banyak test berjalan dari puluhan goroutine sekaligus dengan `-race`, jadi solusi yang "hampir benar" soal concurrency akan ketahuan.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (counter dan gauge dengan atomic). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman dan saling membangun: Soal 5 memakai `Histogram` (Soal 1) dan `CounterVec` (Soal 3).

---

## Pemanasan 1 — Counter ⭐

**Test:** `TestPemanasan01Counter`

`Counter` dengan `Inc`, `Add`, `Value`. Zero value harus langsung bisa dipakai, dan 50 goroutine × 1.000 `Inc` harus menghasilkan tepat 50.000.

```go
var c Counter
c.Inc()
c.Add(4)
c.Value() // 5
```

<details><summary>Petunjuk</summary>

Field `v atomic.Uint64`. `Inc` → `c.v.Add(1)`, `Value` → `c.v.Load()`. Jangan pakai `int` biasa dengan `++`: lihat contoh `tanpa atomic: 56568` di materi.

</details>

---

## Pemanasan 2 — Gauge ⭐

**Test:** `TestPemanasan02Gauge`

`Gauge` dengan `Inc`, `Dec`, `Set`, `Value`. Bisa negatif. 40 goroutine `Inc` dan 40 goroutine `Dec` (masing-masing 500 kali) harus berakhir di 0.

<details><summary>Petunjuk</summary>

`atomic.Int64`. `Dec` = `Add(-1)`.

</details>

---

## Soal 1 — Histogram ⭐⭐

**Test:** `TestSoal01Histogram`

`NewHistogram(bounds)`, `Observe(v)`, dan `Snapshot()`.

```go
h, _ := NewHistogram([]float64{0.1, 0.5, 1})
for _, v := range []float64{0.05, 0.1, 0.3, 0.5, 0.8, 1, 5} {
    h.Observe(v)
}
h.Snapshot()
// {Bounds:[0.1 0.5 1] Cumulative:[2 4 6 7] Sum:7.75 Count:7}
```

Yang diuji:

- Batas atas **inklusif**: `0.1` masuk bucket `le=0.1`.
- `Cumulative` bersifat kumulatif dan punya satu elemen ekstra untuk `+Inf`; `Count` sama dengan elemen terakhirnya.
- Bounds tidak naik tegas, `NaN`, atau `±Inf` → `ErrBuckets`. Bounds kosong boleh.
- Bounds disalin (pemanggil mengubah slice-nya setelah `NewHistogram` tidak berpengaruh).
- 20 goroutine × 500 `Observe` bersamaan: hitungan dan sum tepat.

<details><summary>Petunjuk</summary>

- Simpan hitungan **per bucket** di `[]atomic.Uint64` dengan panjang `len(bounds)+1`, lalu jadikan kumulatif di `Snapshot`.
- `sort.SearchFloat64s(bounds, v)` mengembalikan indeks pertama dengan `bounds[i] >= v`, persis semantik `le`. Kalau `v` lebih besar dari semua batas, hasilnya `len(bounds)`, yaitu indeks bucket `+Inf`.
- Sum: `atomic.Uint64` berisi `math.Float64bits(...)`, update dengan CAS loop (materi bagian 9).

</details>

---

## Soal 2 — Quantile ⭐⭐

**Test:** `TestSoal02Quantile`

Perkirakan kuantil dari `HistogramSnapshot` dengan interpolasi linear, mengikuti langkah di doc comment `Quantile` (sama dengan `histogram_quantile` Prometheus).

```go
s := HistogramSnapshot{Bounds: []float64{0.1, 0.5, 1}, Cumulative: []uint64{2, 4, 5, 5}, Count: 5}
s.Quantile(0.5) // 0.2   (rank 2.5 di bucket (0.1, 0.5]: 0.1 + 0.4 × 0.5/2)
s.Quantile(0.2) // 0.05
s.Quantile(1)   // 1
```

Edge case yang diuji:

- Kuantil jatuh di bucket `+Inf` → batas berhingga tertinggi.
- Bucket kosong di depan (`Cumulative: [0 0 4 4]`) dilewati.
- Bucket pertama dengan batas ≤ 0 → kembalikan batas itu.
- `Count == 0`, `q < 0`, `q > 1`, `q` NaN, atau tidak ada batas berhingga → `NaN`.

<details><summary>Petunjuk</summary>

Cari `i` pertama dengan `float64(Cumulative[i]) >= rank && Cumulative[i] > 0`. Syarat `> 0` mencegah pembagian 0/0 saat `q = 0`. Ingat bahwa `Cumulative` punya satu elemen lebih banyak daripada `Bounds`.

</details>

---

## Soal 3 — CounterVec dengan batas cardinality ⭐⭐

**Test:** `TestSoal03CounterVec`

Sekumpulan counter yang dibedakan label.

```go
v := NewCounterVec("jobs_total", []string{"queue", "status"}, 3)
c, _ := v.With("email", "ok")
c.Inc()
v.With("email")                // nil, ErrLabelCount
// setelah 3 series ada:
v.With("sms", "fail")          // nil, ErrTooManySeries
v.With("email", "ok")          // series lama tetap bisa diambil
v.Series()                     // terurut berdasarkan label values
```

Yang diuji:

- `With` dengan label yang sama mengembalikan `*Counter` **yang sama** (pointer identik).
- `("a,b", "c")` dan `("a", "b,c")` adalah dua series berbeda. Hati-hati memilih cara membuat key map dari beberapa string.
- Batas `maxSeries` hanya menolak series **baru**.
- 20 goroutine memanggil `With` + `Inc` bersamaan.

<details><summary>Petunjuk</summary>

- Key map: `strings.Join(values, "\xff")` (byte `0xff` tidak pernah muncul di UTF-8 valid). Alternatif lain: key berupa array/struct, tapi jumlah label bervariasi.
- Pola *double-checked*: `RLock` → cari → `RUnlock`; kalau tidak ada, `Lock` → cari lagi (mungkin goroutine lain sudah membuatnya) → cek batas → buat.
- Simpan `Counter` di dalam struct entry yang dialokasikan sekali (`*entry`), supaya pointer `&e.c` stabil.
- `slices.SortFunc` + `slices.Compare` untuk mengurutkan series.

</details>

---

## Soal 4 — Exposition format ⭐⭐

**Test:** `TestSoal04Exposition`

Tulis `FormatCounterVec` dan `FormatHistogram` sesuai Prometheus text exposition format (materi bagian 10).

```
# HELP http_requests_total Total request HTTP.\nper route
# TYPE http_requests_total counter
http_requests_total{method="GET",route="/a\"b\\c\n"} 1
http_requests_total{method="GET",route="/orders/{id}"} 3
http_requests_total{method="POST",route="/orders"} 1
```

```
# HELP http_request_duration_seconds Durasi request.
# TYPE http_request_duration_seconds histogram
http_request_duration_seconds_bucket{le="0.005"} 1
http_request_duration_seconds_bucket{le="0.1"} 3
http_request_duration_seconds_bucket{le="2.5"} 4
http_request_duration_seconds_bucket{le="10"} 4
http_request_duration_seconds_bucket{le="+Inf"} 6
http_request_duration_seconds_sum 31.255
http_request_duration_seconds_count 6
```

Test membandingkan string **persis**, termasuk `\n` di baris terakhir, escape di HELP dan nilai label, serta metrik tanpa label (`up_total 2`, tanpa `{}`).

<details><summary>Petunjuk</summary>

- `strings.NewReplacer` untuk escape (urutan pasangan tidak masalah karena Replacer memproses input dari kiri ke kanan sekali jalan).
- `strings.Builder` + `fmt.Fprintf`.
- Angka float: `strconv.FormatFloat(x, 'g', -1, 64)` menghasilkan `0.005`, `10`, `31.255`.

</details>

---

## Soal 5 — Middleware RED per route ⭐⭐⭐

**Test:** `TestSoal05Middleware`

Gabungkan semuanya menjadi middleware yang mencatat Rate, Errors, dan Duration per route. Spesifikasi lengkap ada di doc comment `Middleware`. Test memasang middleware di depan `ServeMux` dengan route `GET /orders/{id}`, `POST /orders`, dan `GET /fail`, lalu mengirim request:

```
GET  /orders/1, /orders/2, /orders/999   → 200 (masing-masing 300ms)
POST /orders                            → 201 (lalu WriteHeader(500) yang harus diabaikan), 2s
GET  /fail                              → 500
GET  /tidak-ada                         → 404
BREW /orders                            → 405 (method aneh dari klien)
```

Hasil `m.Requests.Series()` yang diharapkan:

```
[GET GET /fail 500] 1
[GET GET /orders/{id} 200] 3       ← satu series untuk tiga ID berbeda
[GET unmatched 404] 1
[OTHER unmatched 405] 1            ← method dinormalisasi
[POST POST /orders 201] 1
```

Durasi diukur dengan `m.Now` (test memasang jam palsu yang dimajukan handler), dalam **detik**: `Duration("GET /orders/{id}")` harus punya `Cumulative [0 3 3 3]` dan `Sum 0.9` dengan bucket `0.1, 0.5, 1`. `InFlight` bernilai 1 saat handler berjalan dan 0 setelahnya.

<details><summary>Petunjuk</summary>

- Baca `r.Pattern` **setelah** `next.ServeHTTP(sw, r)`. Kosong → `"unmatched"`.
- `statusWriter` dengan field `code` (default 200) dan flag `wroteHeader`; hanya `WriteHeader` pertama yang dicatat. `Write` tanpa `WriteHeader` juga mengunci status 200.
- Histogram per route: `map[string]*Histogram` dilindungi mutex, dibuat saat route pertama kali muncul.
- `now := m.Now; if now == nil { now = time.Now }`, lalu `now().Sub(start).Seconds()`.
- `m.InFlight.Inc()` + `defer m.InFlight.Dec()`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan `func (m *HTTPMetrics) ServeHTTP(w, r)` yang menulis semua metrik (`http_requests_total`, histogram durasi dengan label `route`, dan gauge `http_requests_in_flight`) dalam satu response `/metrics` dengan Content-Type `text/plain; version=0.0.4; charset=utf-8`. Untuk histogram berlabel, label `le` digabung dengan label lain: `{route="...",le="0.1"}`.
2. Tulis benchmark `Counter.Inc` dengan `b.RunParallel`, lalu bandingkan dengan versi `sync.Mutex` dan versi yang memanggil `CounterVec.With` setiap kali. Seberapa besar selisihnya di mesinmu?
3. Ekspos `Counter` lewat `expvar.Func` dan lihat hasilnya di `/debug/vars`. Apa yang terjadi kalau test memanggil `expvar.Publish` dengan nama yang sama dua kali?

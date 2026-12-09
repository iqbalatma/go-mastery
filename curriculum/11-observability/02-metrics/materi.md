# Metrics: Counter, Histogram & RED Method

Log menjawab "apa yang terjadi pada request **ini**?". Tapi ketika on-call ditanya "apakah checkout sedang lambat?", "berapa persen request yang error sejak deploy jam 14.00?", atau "kapan disk penuh kalau trennya begini?", membaca jutaan baris log terlalu lambat dan mahal. Untuk pertanyaan tentang **tren dan agregat**, alatnya adalah **metrics**: angka yang dicatat terus-menerus dan bisa digambar sebagai grafik serta dijadikan dasar alert.

Di Go, kebanyakan tim memakai library Prometheus client atau OpenTelemetry. Topik ini sengaja membangun counter, histogram, dan format Prometheus **dari nol** dengan `sync/atomic`, supaya kamu paham apa yang terjadi di balik `promhttp.Handler()` dan, yang lebih penting, kenapa aturan seperti "jangan taruh `user_id` di label" itu ada.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Membedakan counter, gauge, histogram, dan summary, serta memilih yang tepat untuk sebuah pertanyaan.
- **(Dasar)** Menjelaskan RED method (Rate, Errors, Duration) untuk service HTTP.
- **(Dasar)** Menulis counter yang aman dipakai banyak goroutine.
- Menjelaskan kenapa rata-rata latensi menyesatkan dan bagaimana percentile diperkirakan dari histogram.
- Mendesain label tanpa meledakkan cardinality.
- Menulis Prometheus text exposition format sendiri.
- Menulis middleware HTTP yang mencatat metrik per route memakai `r.Pattern`.
- Mengenal `expvar` dari standard library dan batasannya.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: dashboard mobil

Dashboard mobil tidak mencatat setiap putaran roda. Ia menampilkan beberapa **angka ringkas** yang terus diperbarui:

- **Odometer**: total kilometer. Hanya bisa naik. → **Counter**
- **Speedometer** dan **indikator bensin**: nilai saat ini, bisa naik dan turun. → **Gauge**
- Kalau kamu ingin tahu "berapa persen perjalanan saya yang lebih dari 30 menit", kamu perlu mengelompokkan durasi perjalanan ke dalam rentang (0–10 menit, 10–30 menit, >30 menit) dan menghitung masing-masing. → **Histogram**

Metrics bekerja dengan cara yang sama: setiap service menyimpan beberapa angka di memori, lalu sistem monitoring (misalnya Prometheus) **mengambil** angka-angka itu secara berkala (misalnya setiap 15 detik) dan menyimpannya sebagai deret waktu (*time series*) yang bisa digambar.

### Empat tipe metrik

| Tipe | Perilaku | Contoh | Pertanyaan yang dijawab |
|---|---|---|---|
| **Counter** | Hanya naik (reset ke 0 saat restart) | `http_requests_total`, `orders_created_total` | "Berapa request per detik?" (dari laju kenaikannya) |
| **Gauge** | Naik dan turun | `http_requests_in_flight`, `queue_length`, `memory_bytes` | "Berapa nilainya sekarang?" |
| **Histogram** | Menghitung observasi per rentang (bucket), plus total dan jumlah | `http_request_duration_seconds` | "Berapa persen request di bawah 300ms? Berapa p99?" |
| **Summary** | Menghitung percentile langsung di aplikasi | (jarang dipakai sekarang) | "Berapa p99 di instance ini?" |

Aturan praktis: kalau sesuatu **terjadi** (request, error, order), pakai counter. Kalau sesuatu **adalah** (jumlah koneksi, ukuran antrean), pakai gauge. Kalau kamu peduli **distribusi** (durasi, ukuran payload), pakai histogram.

### Counter yang aman untuk banyak goroutine

Server HTTP menjalankan setiap request di goroutine sendiri, jadi counter akan di-`++` dari banyak goroutine bersamaan. Ini **tidak** aman:

```go
var n int
var wg sync.WaitGroup
for range 100 {
    wg.Add(1)
    go func() {
        defer wg.Done()
        for range 1000 {
            n++
        }
    }()
}
wg.Wait()
fmt.Println("tanpa atomic:", n)
```

Salah satu output yang keluar saat dijalankan (punyamu hampir pasti berbeda):

```
tanpa atomic: 56568
```

Seharusnya 100.000. `n++` sebenarnya tiga langkah (baca, tambah, tulis), dan dua goroutine bisa membaca nilai yang sama lalu sama-sama menulis nilai+1, sehingga satu kenaikan hilang. `go test -race` akan melaporkannya sebagai **data race**.

Perbaikannya dengan `sync/atomic`, yang melakukan baca-tambah-tulis sebagai satu operasi tak terpisahkan:

```go
type Counter struct {
    v atomic.Uint64
}

func (c *Counter) Inc()          { c.v.Add(1) }
func (c *Counter) Value() uint64 { return c.v.Load() }
```

Zero value `Counter{}` langsung bisa dipakai, tanpa constructor, dan hasilnya selalu tepat 100.000.

### RED method: tiga angka untuk setiap service

Kalau kamu hanya boleh punya tiga grafik untuk sebuah API, pilih ini:

| Huruf | Artinya | Metrik |
|---|---|---|
| **R**ate | Berapa request per detik | counter `http_requests_total` |
| **E**rrors | Berapa yang gagal (atau persentasenya) | counter yang sama, dengan label `code="5xx"` |
| **D**uration | Berapa lama request diproses | histogram `http_request_duration_seconds` |

Ketiganya menggambarkan pengalaman **pengguna**: apakah layanan dipakai, apakah berhasil, apakah cepat. Hampir semua alert penting untuk API bisa ditulis dari tiga angka ini.

### Label: satu metrik, banyak garis

Satu counter `http_requests_total` untuk seluruh server terlalu kasar. Dengan **label**, satu metrik dipecah menjadi beberapa deret:

```
http_requests_total{method="GET",route="/orders/{id}",code="200"} 1027
http_requests_total{method="GET",route="/orders/{id}",code="500"} 3
http_requests_total{method="POST",route="/orders",code="201"} 88
```

Setiap **kombinasi** label adalah satu *time series* terpisah yang disimpan sistem monitoring. Karena itu nilai label harus berasal dari himpunan yang **kecil dan terbatas**. `route="/orders/{id}"` itu bagus (jumlah route di aplikasimu terbatas). `path="/orders/98123"` atau `user_id="42"` itu bencana: setiap user atau ID baru menciptakan deret baru, dan sistem monitoring kehabisan memori. Bagian Pendalaman membahasnya dengan angka.

### Kenapa rata-rata tidak cukup

Bayangkan 100 request: 98 selesai dalam 50ms, 2 butuh 2 detik.

- Rata-rata: (98 × 0,05 + 2 × 2) / 100 = **0,089 detik**. Kelihatan sehat.
- Tapi 2 dari setiap 100 pengguna menunggu **2 detik**. Di halaman yang memanggil 20 API, peluang seorang pengguna terkena salah satunya jauh lebih besar.

Karena itu latensi diukur dengan **percentile**: p50 (median), p95, p99. "p99 = 2 detik" artinya 99% request selesai dalam ≤ 2 detik, dan 1% lebih lambat. Histogram adalah cara menghitung percentile secara efisien.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Metric** | Angka yang diukur terus-menerus, punya nama (mis. `http_requests_total`). |
| **Time series** | Deret nilai sebuah metrik (dengan kombinasi label tertentu) dari waktu ke waktu. |
| **Label** | Pasangan key-value yang membedakan deret dalam satu metrik (`method="GET"`). |
| **Cardinality** | Jumlah kombinasi label unik = jumlah time series. Makin besar, makin mahal. |
| **Counter / Gauge / Histogram / Summary** | Empat tipe metrik (lihat tabel di atas). |
| **Bucket** | Rentang nilai di histogram, ditandai batas atasnya (`le` = *less or equal*). |
| **Percentile / quantile** | p99 = nilai yang di bawahnya ada 99% observasi. Quantile 0,99 = percentile 99. |
| **Scrape** | Prometheus mengambil metrik dari endpoint `/metrics` service secara berkala (model *pull*). |
| **Exposition format** | Format teks yang dipakai Prometheus untuk membaca metrik dari `/metrics`. |
| **RED** | Rate, Errors, Duration: metrik untuk service yang melayani request. |
| **USE** | Utilization, Saturation, Errors: metrik untuk resource (CPU, disk, pool koneksi). |
| **Atomic** | Operasi memori yang tidak bisa terpotong oleh goroutine lain (`sync/atomic`). |
| **SLO** | *Service Level Objective*: target seperti "99% request < 300ms dalam 30 hari". |

### Cek pemahaman

**1.** Kamu ingin tahu jumlah koneksi database yang sedang dipakai. Counter atau gauge?

<details><summary>Jawaban</summary>

**Gauge**. Jumlah koneksi bisa naik dan turun; yang ditanyakan adalah nilai saat ini.

</details>

**2.** Kenapa `n++` dari banyak goroutine bisa menghasilkan angka lebih kecil dari seharusnya?

<details><summary>Jawaban</summary>

`n++` terdiri dari baca, tambah, tulis. Dua goroutine bisa membaca nilai yang sama, lalu keduanya menulis nilai+1, sehingga satu kenaikan hilang. Ini data race. Pakai `atomic.Uint64.Add` atau mutex.

</details>

**3.** Sebutkan tiga metrik RED untuk endpoint `POST /checkout`.

<details><summary>Jawaban</summary>

Rate: request per detik ke `POST /checkout`. Errors: jumlah atau persentase response 5xx (dan mungkin 4xx tertentu). Duration: distribusi durasi (p50/p95/p99) dari histogram.

</details>

**4.** Rekan kerja menambahkan label `user_id` ke `http_requests_total`. Apa masalahnya?

<details><summary>Jawaban</summary>

Setiap user menciptakan time series baru. Dengan 1 juta user, jumlah deret bisa jutaan dikali kombinasi label lain, sehingga memori dan penyimpanan sistem monitoring meledak dan query melambat. Data per user lebih cocok di log atau trace.

</details>

**5.** Rata-rata latensi 90ms. Apakah itu berarti hampir semua pengguna mendapat respons sekitar 90ms?

<details><summary>Jawaban</summary>

Tidak. Rata-rata bisa menyembunyikan ekor yang lambat (misalnya 98% di 50ms dan 2% di 2 detik). Lihat percentile seperti p95/p99.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Log, metrics, trace: kapan memakai yang mana

| | Log | Metrics | Trace |
|---|---|---|---|
| Unit | satu kejadian | angka agregat per interval | satu request lintas service |
| Biaya per request | naik linear dengan traffic | **hampir konstan** (hanya `Add` ke angka di memori) | naik dengan traffic (biasanya di-sampling) |
| Cocok untuk | detail "kenapa" | tren, alert, SLO | "di mana waktunya habis" |
| Contoh pertanyaan | "error apa untuk order 9812?" | "error rate 5 menit terakhir?" | "kenapa request ini 3 detik?" |

Poin kuncinya ada di baris "biaya": counter yang di-`Inc` sejuta kali per detik tetap satu angka saat di-scrape. Inilah alasan metrics dipakai untuk alert. Sinyalnya murah, stabil, dan tidak tergantung sampling.

Konsekuensinya: metrics **membuang detail**. Kamu tahu error rate naik ke 3%, tapi tidak tahu request mana. Untuk itu kamu pindah ke log/trace, idealnya dengan label yang sama (`route`) sehingga transisinya mulus.

---

## 2. Model data: nama + label = time series

```
                 nama metrik              label set                         nilai
          ┌──────────────────────┐ ┌────────────────────────────────────┐ ┌────┐
          http_requests_total     {method="GET",route="/orders/{id}",code="200"}  1027
                                                                                  ▲
 Prometheus scrape tiap 15 detik ────────────────────────────────────────────────┘
 menyimpan (timestamp, nilai):  (t0, 1000) (t0+15s, 1012) (t0+30s, 1027) ...
```

- **Identitas** sebuah time series adalah nama + label set lengkap. Menambah satu label baru berarti semua deret lama "berganti identitas".
- Model **pull**: service hanya menyimpan angka terkini di memori dan menyediakan endpoint `/metrics`. Prometheus yang datang mengambil. Service tidak perlu tahu ke mana metrik dikirim, dan Prometheus langsung tahu kalau service mati (scrape gagal → metrik `up` = 0).
- Model **push** (StatsD, OTLP ke collector) juga umum, terutama untuk job singkat yang mungkin selesai sebelum di-scrape. Konsep tipe metrik dan cardinality tetap sama.

Konvensi penamaan Prometheus yang sebaiknya diikuti:

- `snake_case`, diawali nama domain/subsystem: `http_`, `db_`, `orders_`.
- Satuan dasar di akhir nama: `_seconds` (bukan ms), `_bytes` (bukan KB).
- Counter diakhiri `_total`.
- Jangan masukkan nama label ke nama metrik (`http_requests_get_total` ✗ → label `method="GET"` ✓).

---

## 3. Counter: monoton, reset, dan rate

Counter **hanya naik**. Kenapa tidak menyimpan "request per detik" langsung sebagai gauge?

1. **Tidak ada yang hilang di antara scrape.** Kalau service menyimpan "request di detik terakhir" dan Prometheus scrape tiap 15 detik, 14 detik datanya tidak pernah terlihat. Counter kumulatif selalu menyimpan total, jadi laju bisa dihitung untuk jendela berapa pun: `(nilai sekarang − nilai 5 menit lalu) / 300`.
2. **Agregasi mudah.** Total dari 10 instance = jumlah counter. Menjumlahkan "rate per instance" yang dihitung di aplikasi dengan jendela berbeda-beda itu tidak akurat.
3. **Reset terdeteksi.** Kalau proses restart, counter kembali ke 0. Fungsi `rate()` di Prometheus mendeteksi penurunan dan menganggapnya reset, bukan nilai negatif.

PromQL untuk RED (sebagai ilustrasi; topik ini tidak menjalankan Prometheus):

```
# Rate: request per detik per route
sum by (route) (rate(http_requests_total[5m]))

# Errors: rasio error 5xx
sum(rate(http_requests_total{code=~"5.."}[5m])) / sum(rate(http_requests_total[5m]))

# Duration: p99 per route dari histogram
histogram_quantile(0.99, sum by (le, route) (rate(http_request_duration_seconds_bucket[5m])))
```

**Jebakan: series yang belum pernah muncul.** `http_requests_total{code="500"}` baru ada setelah error **pertama**. Sebelum itu, query rasio error mengembalikan "no data" alih-alih 0, dan alert berbasis `rate` bisa melewatkan lonjakan pertama. Library Prometheus menyediakan cara untuk menginisialisasi kombinasi label yang diketahui ke 0; di implementasi sendiri, panggil `With(...)` untuk kombinasi penting saat startup.

---

## 4. Gauge

Gauge cocok untuk nilai "saat ini": request in-flight, panjang antrean, jumlah goroutine, koneksi pool terpakai.

Dua cara mengisinya:

- **Diperbarui saat kejadian**: `inFlight.Inc()` di awal request, `defer inFlight.Dec()`. Wajib dipasangkan dengan `defer` supaya panic atau early return tidak membuat gauge "bocor" naik terus.
- **Dihitung saat scrape** (*gauge func*): misalnya `runtime.NumGoroutine()` atau `db.Stats().InUse`. Tidak perlu menyimpan apa pun, cukup panggil fungsi saat `/metrics` diminta.

Jangan pakai gauge untuk menghitung kejadian ("jumlah error sejak start"); itu counter. Gauge yang di-`Inc` terus menerus kehilangan kemampuan reset-detection dan agregasi `rate()`.

---

## 5. Histogram: bucket, kumulatif, dan estimasi percentile

Histogram menyimpan:

- **Hitungan per bucket**, dengan batas atas tetap yang ditentukan di awal, misalnya `0.05, 0.1, 0.25, 0.5, 1, 2.5` detik, ditambah bucket `+Inf` untuk sisanya.
- **`_sum`**: total semua nilai yang diobservasi.
- **`_count`**: jumlah observasi.

Di format Prometheus, bucket ditulis **kumulatif**: `le="0.1"` berarti "jumlah observasi ≤ 0.1", termasuk yang ≤ 0.05.

```
observasi: 98 × 0.05s, 2 × 2s

bucket (le)   0.05  0.1  0.25  0.5   1   2.5  +Inf
per-bucket     98    0     0    0    0    2     0
kumulatif      98   98    98   98   98  100   100
                │                          │
                └── batas INKLUSIF:        └── _count = 100
                    0.05 masuk le="0.05"       _sum   = 8.9
```

Output asli dari implementasi di latihan (sama dengan yang akan kamu tulis di Soal 1 dan 4):

```
# HELP http_request_duration_seconds Durasi request HTTP.
# TYPE http_request_duration_seconds histogram
http_request_duration_seconds_bucket{le="0.05"} 98
http_request_duration_seconds_bucket{le="0.1"} 98
http_request_duration_seconds_bucket{le="0.25"} 98
http_request_duration_seconds_bucket{le="0.5"} 98
http_request_duration_seconds_bucket{le="1"} 98
http_request_duration_seconds_bucket{le="2.5"} 100
http_request_duration_seconds_bucket{le="+Inf"} 100
http_request_duration_seconds_sum 8.899999999999991
http_request_duration_seconds_count 100
```

Perhatikan `_sum` = `8.899999999999991`, bukan 8.9. Menjumlahkan float berulang kali menumpuk galat pembulatan. Ini wajar dan tidak masalah untuk metrik; yang penting kamu tidak kaget.

### Bagaimana percentile diperkirakan

Histogram **tidak menyimpan nilai asli**, hanya hitungan per bucket. Percentile diperkirakan dengan **interpolasi linear** di dalam bucket, dengan asumsi nilai tersebar rata di dalamnya (cara yang sama dengan `histogram_quantile` di Prometheus):

```
p99 dari 100 observasi → rank = 0.99 × 100 = 99

kumulatif:  le=1 → 98     le=2.5 → 100
rank 99 jatuh di bucket (1, 2.5], yang berisi 100 − 98 = 2 observasi
posisi di dalam bucket: (99 − 98) / 2 = 0.5
estimasi = 1 + (2.5 − 1) × 0.5 = 1.75
```

Hasil asli dari data di atas:

```
rata-rata: 0.089s
p50 estimasi: 0.026s  p99 estimasi: 1.750s
p99 asli (sorted[98]): 2.000s
```

Dua pelajaran:

1. **Rata-rata 89ms menyembunyikan 2% request yang 2 detik.** p99 menunjukkannya.
2. **Estimasi hanya seakurat bucket-nya.** p99 asli 2 detik, estimasi 1,75 detik. p50 asli 50ms, estimasi 26ms (karena semua nilai tepat di batas 0,05, sedangkan interpolasi mengasumsikan sebaran rata di (0, 0,05]). Galatnya dibatasi lebar bucket tempat percentile jatuh.

### Memilih bucket

- Tempatkan batas di sekitar **angka yang kamu pedulikan**: target SLO (misalnya 0,3 detik) sebaiknya menjadi batas bucket, sehingga "persentase request ≤ 300ms" bisa dihitung **tepat**, bukan diestimasi.
- Bucket eksponensial (`0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10`, default Prometheus client) cocok untuk latensi yang rentangnya lebar.
- Setiap bucket adalah **satu time series tambahan** per kombinasi label. 11 bucket berhingga + bucket `+Inf` + `_sum` + `_count` = 14 series per kombinasi label. Ingat ini saat menghitung cardinality.
- Satuan harus konsisten: bucket dalam **detik** dan nilai yang diobservasi juga detik. Mengobservasi milidetik ke bucket detik membuat semua request jatuh ke `+Inf`.

---

## 6. Summary dan kenapa histogram lebih disukai

**Summary** menghitung percentile di dalam aplikasi (dengan algoritma streaming) dan mengekspos `{quantile="0.99"}` langsung. Kelihatannya lebih akurat, tapi ada masalah besar: **percentile tidak bisa dijumlahkan atau dirata-rata**.

Contoh: instance A melayani 1.000 request dengan p99 = 100ms, instance B melayani 10 request dengan p99 = 2s. Rata-rata kedua p99 itu 1,05 detik, angka yang tidak berarti apa-apa. p99 gabungan yang sebenarnya hanya bisa dihitung dari data mentah atau dari **bucket**. Histogram bisa digabung: jumlahkan hitungan bucket dari semua instance, lalu hitung percentile-nya.

Ringkasnya:

| | Histogram | Summary |
|---|---|---|
| Percentile dihitung di | server monitoring (saat query) | aplikasi |
| Bisa diagregasi lintas instance | **ya** | tidak |
| Percentile bisa dipilih belakangan | ya | tidak (ditetapkan di kode) |
| Akurasi | dibatasi lebar bucket | dibatasi parameter error |
| Biaya di aplikasi | murah (cari bucket + `Add`) | lebih mahal (struktur streaming + lock) |

Karena itu, default untuk latensi di sistem modern adalah histogram. Prometheus dan OpenTelemetry juga punya **native/exponential histogram** yang memilih bucket otomatis dengan resolusi tinggi, tapi konsep dasarnya tetap sama.

---

## 7. RED dan USE

**RED** (untuk service yang melayani request, dari Tom Wilkie):

- **Rate**: request per detik.
- **Errors**: request gagal per detik (atau rasionya).
- **Duration**: distribusi durasi.

**USE** (untuk resource, dari Brendan Gregg):

- **Utilization**: persentase waktu resource sibuk (CPU 70%, pool koneksi 18/20 terpakai).
- **Saturation**: pekerjaan yang mengantre karena resource penuh (goroutine menunggu koneksi DB, panjang antrean).
- **Errors**: error dari resource itu (koneksi gagal, disk error).

Keduanya saling melengkapi saat debugging:

```
Alert: p99 /checkout naik (RED: Duration)
   │
   ├── Errors juga naik?  → lihat log/trace error
   └── Tidak → resource apa yang jenuh? (USE)
         ├── db_pool_in_use = 20/20, db_pool_wait_seconds naik  ← Saturation
         └── CPU normal
       → penyebab: pool koneksi DB terlalu kecil / query lambat
```

Di Go, `sql.DB.Stats()` sudah menyediakan data USE untuk pool koneksi (`InUse`, `Idle`, `WaitCount`, `WaitDuration`). Ekspos sebagai gauge/counter saat scrape.

**Hati-hati mendefinisikan "error".** 4xx biasanya kesalahan klien (validasi, 404) dan tidak berarti service bermasalah. Kebanyakan tim memakai 5xx (plus timeout) untuk error rate SLO, dan memantau 4xx terpisah untuk mendeteksi masalah seperti klien versi baru yang rusak.

---

## 8. Label dan cardinality: musuh nomor satu

Jumlah time series = **hasil kali** jumlah nilai unik setiap label (yang benar-benar muncul).

```
http_request_duration_seconds dengan 11 bucket berhingga (+Inf +_sum +_count = 14 series)

label         nilai unik
method              5
route              40
code                8
────────────────────────
5 × 40 × 8 × 14 = 22.400 series        ← masih wajar

+ user_id     100.000
5 × 40 × 8 × 14 × 100.000 = 2.240.000.000 series   ← sistem monitoring tumbang
```

Setiap series memakan memori di server monitoring (indeks + sampel terbaru) dan memperlambat query. Ledakan cardinality adalah penyebab insiden monitoring yang paling umum.

Sumber cardinality tak terbatas yang sering tidak disadari:

| Label | Masalah | Gantinya |
|---|---|---|
| `path="/orders/98123"` | satu series per ID | `route="/orders/{id}"` (pakai `r.Pattern`) |
| `user_id`, `email`, `order_id` | satu series per entitas | log/trace; atau label tier (`plan="pro"`) |
| `error="dial tcp 10.0.3.7:5432: ..."` | pesan error mengandung IP/port/ID | kategori tetap: `error="db_timeout"` |
| `method` mentah dari klien | penyerang bisa mengirim method acak `FOO1`, `FOO2`, ... | normalisasi ke daftar tetap + `OTHER` |
| `user_agent`, `ip` | tak terbatas | jangan |

Untuk route yang tidak cocok dengan pattern mana pun (404), pakai satu label tetap seperti `route="unmatched"`. Jangan pakai path-nya, karena scanner bot akan mencoba ribuan path acak.

**Pertahanan terakhir di kode**: batasi jumlah series per metrik (`maxSeries`). Kalau batas tercapai, tolak series baru dan catat ke log/counter terpisah, alih-alih membiarkan memori aplikasi tumbuh tanpa batas. Ini yang kamu implementasikan di Soal 3.

---

## 9. Implementasi yang aman untuk banyak goroutine

### Counter dan gauge: atomic

`atomic.Uint64` dan `atomic.Int64` (Go 1.19+) adalah tipe dengan method `Add`, `Load`, `Store`, `CompareAndSwap`. Mereka juga menjamin alignment 64-bit, yang dulu menjadi jebakan di arsitektur 32-bit saat memakai fungsi `atomic.AddUint64(&x, 1)` pada field biasa.

Benchmark di mesin pengembangan topik ini (darwin/arm64, 10 core, `b.RunParallel`, Go 1.26):

```
BenchmarkMutexCounter-10            76.52 ns/op
BenchmarkAtomicCounter-10           26.13 ns/op
BenchmarkMapLookupWithLabels-10     97.63 ns/op   (RLock + map lookup + atomic Add)
```

Angka absolut akan berbeda di mesinmu. Yang konsisten:

- Atomic lebih murah daripada mutex di bawah kontensi.
- **Mencari series berdasarkan label setiap kali** (`RLock` + lookup map) lebih mahal daripada increment-nya sendiri. `RWMutex` pun punya biaya di bawah kontensi tinggi karena counter pembacanya sendiri diperebutkan antar core. Kalau label sudah diketahui di awal (misalnya per route saat registrasi), **simpan `*Counter` hasil `With(...)`** dan pakai ulang.

Untuk counter yang sangat panas (jutaan/detik dari banyak core), semua core memperebutkan satu cache line. Teknik lanjutannya adalah *sharding*: beberapa counter per CPU yang dijumlahkan saat dibaca. Jarang dibutuhkan di aplikasi web biasa.

### Histogram: atomic per bucket, CAS untuk sum

```go
type Histogram struct {
    bounds  []float64
    counts  []atomic.Uint64 // per bucket, +1 untuk +Inf
    sumBits atomic.Uint64   // float64 disimpan sebagai bit
}
```

- Mencari bucket: `sort.SearchFloat64s(bounds, v)` mengembalikan indeks pertama dengan `bounds[i] >= v`. Itu persis semantik `le` yang inklusif. Untuk bucket sedikit, loop linear juga cukup.
- Tidak ada `atomic.Float64`. Simpan bit-nya di `atomic.Uint64` dan update dengan **CAS loop**:

```go
for {
    old := h.sumBits.Load()
    nw := math.Float64bits(math.Float64frombits(old) + v)
    if h.sumBits.CompareAndSwap(old, nw) {
        return
    }
    // goroutine lain mengubah sum di antara Load dan CAS: ulangi
}
```

- Simpan hitungan **per bucket** (non-kumulatif) saat observe, lalu hitung kumulatif saat **snapshot**. Observe jadi satu `Add`, bukan `Add` ke semua bucket di atasnya.

### Konsistensi snapshot

Snapshot membaca bucket satu per satu. Kalau ada `Observe` di tengahnya, `_count` dan jumlah bucket bisa berbeda satu-dua untuk scrape itu. Untuk monitoring ini bisa diterima (scrape berikutnya konsisten lagi). Library Prometheus memakai teknik "hot/cold" dua salinan untuk snapshot yang konsisten, dengan biaya kompleksitas. Cara sederhana yang dipakai di latihan: hitung `Count` dari bucket kumulatif terakhir, sehingga `_count` dan `le="+Inf"` selalu sama.

---

## 10. Prometheus text exposition format

Format yang dibaca Prometheus dari `/metrics` adalah teks per baris:

```
# HELP http_requests_total Total request HTTP.
# TYPE http_requests_total counter
http_requests_total{method="GET",route="/orders/{id}",code="200"} 1027
http_requests_total{method="GET",route="/orders/{id}",code="500"} 3
http_requests_total{method="POST",route="/orders",code="201"} 88
```

Aturannya:

- `# HELP <nama> <teks>`: deskripsi. Di teks HELP, `\` → `\\` dan newline → `\n`.
- `# TYPE <nama> <counter|gauge|histogram|summary|untyped>`, sekali per metrik, sebelum sampelnya.
- Sampel: `nama{label="nilai",...} angka`. Tanpa label, kurung kurawal dihilangkan: `up 1`.
- Nilai label di-escape: `\` → `\\`, `"` → `\"`, newline → `\n`.
- Histogram ditulis sebagai `_bucket{le="..."}` (kumulatif, wajib ada `le="+Inf"`), `_sum`, dan `_count`.
- Setiap baris diakhiri `\n`, termasuk baris terakhir.
- Content-Type: `text/plain; version=0.0.4; charset=utf-8`.

Lupa escape adalah bug nyata: satu nilai label yang mengandung `"` merusak parsing seluruh scrape, dan **semua** metrik service itu hilang dari dashboard, bukan hanya satu.

Ada juga format **OpenMetrics** (penerus format ini, dengan `# EOF` di akhir dan beberapa aturan tambahan) dan protokol **OTLP** dari OpenTelemetry. Library resmi menangani negosiasi formatnya. Menulis format teks sendiri seperti di latihan cocok untuk memahami isinya, atau untuk tool kecil tanpa dependency.

---

## 11. Middleware HTTP: metrik per route dengan r.Pattern

Sejak Go 1.22, `http.ServeMux` mendukung pattern dengan method dan wildcard (`GET /orders/{id}`). Sejak Go 1.23, `ServeMux` mengisi field `r.Pattern` dengan pattern yang cocok. Ini label route yang ideal: jumlahnya terbatas dan bermakna.

`ServeMux.ServeHTTP` mengisi `r.Pattern` **pada objek request yang sama** yang diterimanya. Jadi middleware yang membungkus mux bisa membacanya **setelah** `next.ServeHTTP` kembali. Hasil asli di Go 1.26 (dari wrapper yang mencetak `r.Pattern` setelah `mux.ServeHTTP`):

```
GET /orders/42     → 200 pattern="GET /orders/{id}"
POST /orders/42    → 405 pattern=""
GET /nope          → 404 pattern=""
GET /static/a.css  → 200 pattern="/static/"
GET /static        → 307 pattern="/static/"
```

Untuk 404 dan 405, pattern kosong, jadi petakan ke label tetap `"unmatched"`.

```go
func (m *HTTPMetrics) Middleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        m.InFlight.Inc()
        defer m.InFlight.Dec()

        start := time.Now()
        sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
        next.ServeHTTP(sw, r)

        route := r.Pattern // dibaca SETELAH mux berjalan
        if route == "" {
            route = "unmatched"
        }
        // catat counter {method, route, code} dan histogram durasi per route ...
    })
}
```

### Jebakan 1: request di-clone di tengah jalan

Kalau di antara middleware metrik dan mux ada middleware lain yang memanggil `r.WithContext(...)` (sangat umum: middleware auth, request ID, timeout), mux mengisi `Pattern` pada **salinan** request, bukan yang dipegang middleware luar:

```go
inner := func(w http.ResponseWriter, r *http.Request) {
    mux.ServeHTTP(w, r.WithContext(ctx)) // mux menerima SALINAN
}
// middleware luar setelah inner selesai:
fmt.Printf("pattern di middleware luar: %q\n", r.Pattern)
```

```
pattern di middleware luar: ""
```

Semua request akan tercatat sebagai `unmatched`. Solusinya: pasang middleware metrik **paling dalam** (tepat membungkus mux, atau membungkus setiap handler saat registrasi), atau biarkan handler/mux "melaporkan" pattern ke objek bersama yang ditaruh di context oleh middleware luar.

### Jebakan 2: status code

`http.ResponseWriter` tidak punya getter status. Bungkus dengan struct yang mencatat `WriteHeader` **pertama** (panggilan berikutnya diabaikan net/http, dan dicatat sebagai "superfluous WriteHeader"). Kalau handler langsung `Write` tanpa `WriteHeader`, statusnya 200.

Wrapper ini menyembunyikan interface opsional seperti `http.Flusher` dan `http.Hijacker`. Sediakan method `Unwrap() http.ResponseWriter` supaya `http.NewResponseController(w).Flush()` tetap bisa menemukan writer aslinya.

### Jebakan 3: apa yang sebenarnya diukur

Durasi di middleware hanya mencakup waktu **setelah** request sampai di handler. Waktu antre di load balancer, TLS handshake, dan membaca body yang lambat (kalau dibaca sebelum middleware) tidak terlihat. Untuk response streaming, durasi diukur sampai handler kembali, bukan sampai klien selesai menerima. Bandingkan dengan metrik dari load balancer kalau ada selisih yang aneh.

---

## 12. expvar: metrik bawaan standard library

Paket `expvar` menyediakan variabel global yang diekspos sebagai JSON di `/debug/vars` (otomatis terdaftar di `http.DefaultServeMux` saat paket di-import):

```go
hits := expvar.NewInt("hits")
hits.Add(3)
m := expvar.NewMap("status")
m.Add("200", 5)
m.Add("500", 1)
```

Potongan output `GET /debug/vars` (Go 1.26; `memstats` dan sebagian `cmdline` dipotong):

```
{
"cmdline": ["/var/folders/.../exe/metricsdemo"],
"hits": 3,
"status": {"200": 5, "500": 1}
}
```

Content-Type-nya `application/json; charset=utf-8`. Selain variabel buatanmu, `expvar` otomatis menyertakan `cmdline` dan `memstats` (statistik `runtime.MemStats`).

Kelebihan: nol dependency, cukup untuk tool internal atau debugging cepat. Kekurangan:

- Tidak ada konsep tipe metrik, label, atau histogram. `Map` bisa meniru label satu dimensi, tapi tanpa batas cardinality.
- Nama bersifat **global** dan `Publish` panic kalau nama yang sama didaftarkan dua kali (sering terjadi di test).
- Mengekspos `cmdline` dan `memstats`. Jangan buka `/debug/vars` ke publik, karena argumen command line bisa berisi secret.

---

## 13. Bug dan jebakan production

1. **Cardinality meledak** dari `URL.Path`, ID, pesan error, atau method mentah. Gejala: memori Prometheus naik terus, query lambat, scrape timeout.
2. **Counter dipakai sebagai gauge** (`Set` ke nilai turun) sehingga `rate()` salah menganggapnya reset.
3. **Series error yang belum ada** sehingga rasio error "no data", bukan 0. Inisialisasi kombinasi penting.
4. **Satuan campur**: mengobservasi milidetik ke bucket detik; nama `_seconds` berisi milidetik.
5. **Rata-rata dipakai untuk alert latensi**, sehingga ekor yang lambat tidak terlihat.
6. **Merata-rata percentile** dari beberapa instance atau summary.
7. **Gauge in-flight bocor** karena `Dec` tidak di-`defer` dan handler panic.
8. **Label route dari request clone** selalu `unmatched` (bagian 11).
9. **`/metrics` terbuka ke internet**, membocorkan nama route internal, versi, dan volume bisnis. Pasang di port admin atau lindungi.
10. **Lookup label di hot path** setiap kali, padahal `*Counter` bisa disimpan.
11. **Membuat metrik baru per request** (`NewHistogram` di dalam handler) sehingga memori dan jumlah series tumbuh tanpa batas.

---

## 14. Checklist best practice

1. Mulai dari **RED** untuk setiap service HTTP/gRPC dan **USE** untuk resource utama (pool DB, antrean, worker).
2. Counter untuk kejadian (`_total`), gauge untuk nilai saat ini, histogram untuk distribusi. Hindari summary untuk latensi.
3. Satuan dasar (`_seconds`, `_bytes`) dan konsisten antara nama dan nilai.
4. Label hanya dari himpunan kecil dan terbatas. Route dari `r.Pattern`, method dinormalisasi, 404 → `unmatched`.
5. Pasang batas series per metrik sebagai pengaman.
6. Bucket histogram mencakup target SLO sebagai batas.
7. Implementasi concurrent: atomic untuk counter/gauge, CAS untuk sum float, simpan `*Counter` hasil `With`.
8. Middleware metrik paling dalam (dekat mux), status dari `WriteHeader` pertama, `InFlight` dengan `defer`.
9. Endpoint `/metrics` dan `/debug/vars` tidak terbuka ke publik.
10. Alert dari rasio error dan percentile, bukan rata-rata.

---

## Ringkasan

- Metrics = angka agregat murah yang di-scrape berkala; cocok untuk tren, alert, dan SLO. Log/trace untuk detail.
- Counter (naik terus, `rate()` di query), gauge (naik-turun), histogram (bucket kumulatif + sum + count), summary (percentile di aplikasi, tidak bisa diagregasi).
- RED (Rate, Errors, Duration) untuk service; USE (Utilization, Saturation, Errors) untuk resource.
- Setiap kombinasi label = satu time series. Cardinality adalah hasil kali nilai unik label; ID, path mentah, dan pesan error dilarang jadi label.
- Percentile dari histogram adalah estimasi dengan interpolasi linear; akurasinya dibatasi lebar bucket.
- Implementasi concurrent: `atomic.Uint64` untuk counter, CAS loop pada bit float untuk sum, hitungan per bucket yang dijadikan kumulatif saat snapshot.
- Exposition format Prometheus: `# HELP`, `# TYPE`, sampel `nama{label="nilai"} angka`, escape `\`, `"`, newline.
- Middleware per route memakai `r.Pattern` setelah mux berjalan, hati-hati dengan request yang di-clone.
- `expvar` adalah alternatif nol-dependency yang sederhana, tanpa label dan histogram.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

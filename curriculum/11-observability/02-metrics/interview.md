# Interview: Metrics: Counter, Histogram & RED Method

Pertanyaan metrics biasanya muncul di interview backend tingkat menengah ke atas dan di semua interview SRE/platform. Polanya: "bagaimana kamu tahu service ini sehat?", "kenapa dashboard bilang p99 bagus tapi user komplain?", atau "kenapa Prometheus kami kehabisan memori?". Jawaban yang baik menggabungkan pemahaman tipe metrik, statistik dasar (percentile), dan biaya (cardinality). Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Jelaskan beda counter, gauge, histogram, dan summary. Kapan memakai masing-masing?

<details><summary>Lihat jawaban</summary>

- **Counter**: hanya naik, reset saat restart. Untuk kejadian (request, error, byte terkirim). Laju dihitung saat query (`rate()`).
- **Gauge**: naik-turun. Untuk nilai saat ini (in-flight, panjang antrean, memori).
- **Histogram**: hitungan per bucket + sum + count. Untuk distribusi (latensi, ukuran payload). Percentile diestimasi di server monitoring, dan bisa diagregasi lintas instance.
- **Summary**: percentile dihitung di aplikasi. Tidak bisa diagregasi lintas instance, percentile harus ditetapkan di kode. Jarang dipilih untuk latensi sekarang.

Poin plus: sebutkan bahwa counter dipilih alih-alih gauge "request per detik" supaya tidak ada data hilang di antara scrape dan reset bisa dideteksi.

</details>

### Apa itu RED method dan USE method?

<details><summary>Lihat jawaban</summary>

**RED** untuk service yang melayani request: **R**ate (request/detik), **E**rrors (request gagal/detik atau rasionya), **D**uration (distribusi latensi). Menggambarkan pengalaman pengguna.

**USE** untuk resource: **U**tilization (seberapa sibuk), **S**aturation (antrean karena penuh), **E**rrors. Menjelaskan *kenapa* RED memburuk.

Alurnya saat insiden: alert dari RED (p99 naik), lalu cari resource yang jenuh lewat USE (pool DB penuh, CPU throttling).

</details>

### Kenapa rata-rata latensi tidak cukup? Kenapa p99?

<details><summary>Lihat jawaban</summary>

Rata-rata menyembunyikan ekor distribusi. 98 request 50ms + 2 request 2s menghasilkan rata-rata 89ms, padahal 2% pengguna menunggu 2 detik. Percentile tinggi (p95/p99) menunjukkan pengalaman pengguna yang paling buruk. Di sistem dengan fan-out (satu halaman memanggil banyak service), latensi ekor tiap service saling menumpuk, sehingga p99 per service sangat berpengaruh pada pengalaman total.

</details>

### Bagaimana percentile dihitung dari histogram? Seberapa akurat?

<details><summary>Lihat jawaban</summary>

Hitung rank = q × count, cari bucket kumulatif pertama yang ≥ rank, lalu interpolasi linear antara batas bawah dan atas bucket itu dengan asumsi nilai tersebar rata. Akurasinya dibatasi **lebar bucket** tempat percentile jatuh: kalau p99 jatuh di bucket (1s, 2.5s], estimasi bisa meleset sampai 1,5 detik. Karena itu target SLO sebaiknya dijadikan batas bucket, sehingga "persentase request ≤ target" bisa dihitung tepat tanpa interpolasi.

</details>

### Apa itu cardinality, dan kenapa user_id tidak boleh jadi label?

<details><summary>Lihat jawaban</summary>

Cardinality adalah jumlah kombinasi label unik, yaitu jumlah time series. Setiap series memakan memori dan indeks di server monitoring. Jumlahnya adalah **hasil kali** nilai unik semua label, dikali jumlah series per metrik (histogram 11 bucket = 13 series). Menambahkan `user_id` dengan 100.000 user mengalikan semuanya dengan 100.000.

Sumber lain yang sering lolos: URL path mentah, pesan error yang berisi IP/ID, method HTTP dari klien, user agent. Gantinya: route pattern, kategori error tetap, normalisasi method, dan data per-entitas di log/trace.

</details>

### Bagaimana menulis counter yang aman diakses banyak goroutine? Kenapa bukan mutex?

<details><summary>Lihat jawaban</summary>

`atomic.Uint64` dengan `Add(1)` dan `Load()`. Mutex juga benar, tapi lebih mahal di bawah kontensi (di benchmark topik ini sekitar 3× lebih lambat) dan berisiko lupa unlock. Untuk float (sum histogram), tidak ada `atomic.Float64`, jadi simpan bit-nya di `atomic.Uint64` dan update dengan CAS loop.

Poin senior: lookup series berdasarkan label (map + RWMutex) sering lebih mahal dari increment-nya, jadi simpan `*Counter` hasil `With` bila label diketahui di awal. Untuk counter yang sangat panas, sharding per CPU mengurangi perebutan cache line.

</details>

### Kenapa label route sebaiknya dari r.Pattern, bukan r.URL.Path?

<details><summary>Lihat jawaban</summary>

`r.URL.Path` berisi ID (`/orders/98123`), sehingga setiap ID menjadi series baru (cardinality tak terbatas), dan scanner bot bisa menciptakan ribuan series dengan path acak. `r.Pattern` (Go 1.23+) berisi pattern yang cocok (`GET /orders/{id}`), jumlahnya terbatas sebanyak route yang kamu daftarkan. Untuk 404/405 pattern-nya kosong, petakan ke `"unmatched"`.

Jebakannya: `ServeMux` mengisi `Pattern` pada request yang ia terima. Kalau ada middleware di tengah yang meng-clone request (`r.WithContext`), middleware metrik di luar melihat `Pattern` kosong. Pasang middleware metrik paling dalam.

</details>

### Kenapa histogram bisa diagregasi lintas instance tapi summary tidak?

<details><summary>Lihat jawaban</summary>

Hitungan bucket adalah angka yang bisa dijumlahkan: bucket `le=0.1` dari 10 instance dijumlah tetap bermakna "jumlah request ≤ 0.1 detik di semua instance", lalu percentile gabungan dihitung dari situ. Summary mengekspos percentile per instance, dan percentile tidak bisa dijumlah atau dirata-rata (p99 instance kecil dan instance besar punya bobot berbeda dan distribusi berbeda). Merata-rata p99 menghasilkan angka tanpa makna statistik.

</details>

---

## Tebak Output

### Soal 1

```go
h, _ := NewHistogram([]float64{0.1, 0.5})
for range 10 {
    h.Observe(0.1)
}
s := h.Snapshot()
fmt.Println(s.Cumulative, s.Sum, s.Count)
```

<details><summary>Lihat jawaban</summary>

```
[10 10 10] 0.9999999999999999 10
```

Batas atas inklusif, jadi semua `0.1` masuk bucket `le=0.1`, dan karena kumulatif, bucket berikutnya juga 10. Sum bukan tepat 1 karena 0.1 tidak bisa direpresentasikan persis di float64 dan galatnya menumpuk.

</details>

### Soal 2

```go
h, _ := NewHistogram([]float64{0.1, 0.2, 0.4})
for _, v := range []float64{0.15, 0.15, 0.15, 0.3} {
    h.Observe(v)
}
s := h.Snapshot()
fmt.Println(s.Cumulative, s.Quantile(0.5), s.Quantile(0.9))
```

<details><summary>Lihat jawaban</summary>

```
[0 3 4 4] 0.16666666666666669 0.32000000000000006
```

- p50: rank 2, jatuh di bucket (0.1, 0.2] yang berisi 3 → 0.1 + 0.1 × 2/3 ≈ 0.1667. Nilai aslinya 0.15.
- p90: rank 3.6, jatuh di bucket (0.2, 0.4] yang berisi 1 → 0.2 + 0.2 × 0.6 = 0.32. Nilai aslinya 0.3.

Estimasi meleset karena interpolasi mengasumsikan sebaran rata di dalam bucket.

</details>

### Soal 3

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
fmt.Println(n)
```

<details><summary>Lihat jawaban</summary>

**Tidak bisa ditebak.** Biasanya kurang dari 100000 (saat topik ini ditulis, satu percobaan mencetak `56568`), dan `-race` melaporkan data race. `n++` bukan operasi atomik. Perbaikan: `atomic.Int64` atau mutex.

</details>

### Soal 4

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /orders/{id}", func(w http.ResponseWriter, r *http.Request) {})
inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), k{}, 1)))
})
outer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    inner.ServeHTTP(w, r)
    fmt.Printf("%q\n", r.Pattern)
})
outer.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/orders/1", nil))
```

<details><summary>Lihat jawaban</summary>

`""`

`r.WithContext` membuat salinan request. Mux mengisi `Pattern` pada salinan itu, bukan pada `r` milik `outer`. Middleware metrik yang dipasang di posisi `outer` akan mencatat semua request sebagai `unmatched`.

</details>

### Soal 5

Metrik `http_request_duration_seconds` punya 11 bucket, label `method` (5 nilai), `route` (30 nilai), `code` (6 nilai). Berapa maksimum time series-nya? Lalu ada yang menambah label `tenant_id` dengan 2.000 tenant.

<details><summary>Lihat jawaban</summary>

Per kombinasi label: 11 bucket + `+Inf` + `_sum` + `_count` = 14 series (`+Inf` adalah bucket sendiri di output). Maksimum: 5 × 30 × 6 × 14 = **12.600**. Dengan `tenant_id`: 12.600 × 2.000 = **25.200.000**. Itu dari satu metrik saja. Dalam praktik tidak semua kombinasi muncul, tapi angka ini menunjukkan arah risikonya.

</details>

---

## Live Coding

### Implementasikan counter berlabel yang aman concurrent dengan batas cardinality.

<details><summary>Lihat jawaban</summary>

```go
var ErrTooManySeries = errors.New("too many series")

type CounterVec struct {
    max    int
    mu     sync.RWMutex
    series map[string]*atomic.Uint64
}

func (v *CounterVec) With(values ...string) (*atomic.Uint64, error) {
    key := strings.Join(values, "\xff")
    v.mu.RLock()
    c, ok := v.series[key]
    v.mu.RUnlock()
    if ok {
        return c, nil
    }
    v.mu.Lock()
    defer v.mu.Unlock()
    if c, ok := v.series[key]; ok { // goroutine lain mungkin sudah membuatnya
        return c, nil
    }
    if v.max > 0 && len(v.series) >= v.max {
        return nil, ErrTooManySeries
    }
    c = new(atomic.Uint64)
    v.series[key] = c
    return c, nil
}
```

Yang dicari interviewer:

- Double-checked locking yang benar (cek ulang setelah `Lock`).
- Separator key yang tidak bisa muncul di nilai (`"\xff"`), bukan `","`.
- Counter dialokasikan sekali dan pointer-nya stabil, supaya pemanggil bisa menyimpannya.
- Kebijakan saat batas tercapai: tolak series baru (dan laporkan), bukan panic atau tumbuh tanpa batas.

</details>

### Tulis middleware yang mencatat jumlah request per route dan status.

<details><summary>Lihat jawaban</summary>

```go
type statusWriter struct {
    http.ResponseWriter
    code        int
    wroteHeader bool
}

func (s *statusWriter) WriteHeader(code int) {
    if !s.wroteHeader {
        s.code, s.wroteHeader = code, true
    }
    s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(p []byte) (int, error) {
    s.wroteHeader = true
    return s.ResponseWriter.Write(p)
}

func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func Metrics(reqs *CounterVec, next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
        next.ServeHTTP(sw, r)
        route := r.Pattern
        if route == "" {
            route = "unmatched"
        }
        if c, err := reqs.With(route, strconv.Itoa(sw.code)); err == nil {
            c.Add(1)
        }
    })
}
```

Poin yang perlu disebut tanpa ditanya: `r.Pattern` dibaca setelah `next` (bukan `URL.Path`), default 200, hanya `WriteHeader` pertama, `Unwrap` untuk `http.ResponseController`, dan posisi middleware relatif terhadap middleware yang meng-clone request.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Mulai dari pertanyaan bisnis/pengguna**, bukan dari alat. "Saya ingin tahu apakah pengguna bisa checkout dengan cepat dan sukses" → RED untuk `/checkout` → counter + histogram.
- **Paham statistik dasar**: percentile vs rata-rata, kenapa percentile tidak bisa dirata-rata, keterbatasan estimasi dari bucket.
- **Sadar biaya**: cardinality adalah topik favorit karena banyak orang pernah membuat insiden karenanya. Menyebutnya tanpa ditanya adalah sinyal pengalaman.

**Red flag yang harus dihindari:**

- Menaruh `user_id`, `path`, atau pesan error mentah di label.
- Menghitung "request per detik" di aplikasi lalu mengeksposnya sebagai gauge.
- Alert berdasarkan rata-rata latensi.
- Merata-rata p99 dari beberapa instance.
- Counter dengan `int` biasa dan `++` dari banyak goroutine.
- Tidak tahu bahwa `/metrics` sebaiknya tidak terbuka ke publik.

**Cara menjelaskan dengan meyakinkan:**

1. Definisikan sinyal: "Untuk service ini saya pakai RED: `http_requests_total{method,route,code}` dan `http_request_duration_seconds{route}`."
2. Jelaskan desain label dan cardinality-nya dengan angka kasar ("5 × 30 × 6 × 14 ≈ 12 ribu series, aman").
3. Tunjukkan alert yang bermakna: rasio 5xx di atas 1% selama 5 menit; p99 di atas target SLO.
4. Tutup dengan hubungan ke log dan trace: label `route` yang sama di metrik dan atribut log/span memudahkan pindah dari grafik ke detail. Bonus: *exemplar*, yaitu trace ID yang ditempel ke sampel histogram.

**Pertanyaan balik yang bagus:** "Apa SLO service ini, dan apakah alert kalian berbasis error budget atau ambang statis?" Pertanyaan ini menunjukkan kamu melihat metrik sebagai alat pengambilan keputusan, bukan sekadar grafik.

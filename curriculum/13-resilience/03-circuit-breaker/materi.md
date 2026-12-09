# Circuit Breaker & Bulkhead

Service kamu memanggil service rekomendasi. Suatu hari service itu tidak mati, tapi **lambat**: setiap request butuh 30 detik sebelum timeout. Dalam beberapa menit, semua goroutine handler-mu sedang menunggu service rekomendasi, connection pool habis, memori naik, dan halaman checkout (yang sama sekali tidak butuh rekomendasi) ikut timeout. Satu dependency yang sakit menjatuhkan seluruh service. Inilah **cascading failure**, dan dua pola klasik untuk mencegahnya adalah **circuit breaker** (berhenti memanggil dependency yang jelas sedang rusak) dan **bulkhead** (mengurung dampak satu dependency agar tidak menghabiskan semua sumber daya).

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan tiga state circuit breaker: closed, open, half-open, dan kapan berpindah.
- **(Dasar)** Membedakan error yang menandakan dependency rusak (5xx, timeout) dari error yang bukan (4xx, dibatalkan pemanggil).
- **(Dasar)** Membatasi konkurensi ke satu dependency dengan semaphore (bulkhead).
- Memilih ambang: kegagalan berturut-turut vs rasio kegagalan dalam jendela bergulir.
- Mengimplementasikan half-open dengan probe terbatas, dan mengabaikan hasil dari "generasi" lama.
- Merancang fallback dan degradasi yang masuk akal.
- Menerapkan load shedding di sisi server.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: sekring listrik

Di rumah ada **sekring** (MCB). Saat terjadi korsleting, sekring **memutus** aliran listrik supaya kabel tidak terbakar. Kamu tidak terus-menerus menyalakan alat yang korslet. Setelah beberapa saat, kamu mencoba menaikkan sekringnya lagi. Kalau masih korslet, ia turun lagi.

Circuit breaker di software bekerja sama persis, dengan tiga keadaan:

```
            gagal berturut-turut >= ambang
   ┌────────┐ ───────────────────────────► ┌────────┐
   │ CLOSED │                              │  OPEN  │  semua panggilan langsung ditolak
   │ normal │ ◄──────┐                     │        │  (fail fast, dependency tidak disentuh)
   └────────┘        │                     └────────┘
        ▲            │ probe sukses            │
        │            │                         │ timeout (mis. 30 detik) berlalu
        │       ┌───────────┐                  │
        └───────│ HALF-OPEN │ ◄────────────────┘
   probe sukses │  coba 1-2 │
                │  panggilan│ ──── probe gagal ────► kembali OPEN
                └───────────┘
```

- **Closed** (tertutup, arus mengalir): semua panggilan diteruskan ke dependency. Kegagalan dihitung.
- **Open** (terbuka, arus diputus): panggilan **langsung ditolak** tanpa menyentuh dependency. Ini memberi dependency waktu untuk pulih dan membuat service-mu menjawab cepat (dengan error atau fallback) alih-alih menunggu timeout.
- **Half-open** (setengah terbuka): setelah beberapa waktu, sedikit panggilan "percobaan" (*probe*) diizinkan. Kalau sukses, kembali closed. Kalau gagal, kembali open.

Perhatikan istilahnya: seperti sirkuit listrik, **closed berarti normal** dan **open berarti terputus**. Ini sering terbalik di kepala orang.

### Breaker paling sederhana

```go
var ErrOpen = errors.New("circuit breaker terbuka")

type SimpleBreaker struct {
    mu        sync.Mutex
    threshold int
    timeout   time.Duration
    fails     int
    open      bool
    openedAt  time.Time
}

func (b *SimpleBreaker) Do(now time.Time, fn func() error) error {
    b.mu.Lock()
    if b.open && now.Sub(b.openedAt) < b.timeout {
        b.mu.Unlock()
        return ErrOpen // fail fast: dependency tidak disentuh
    }
    b.mu.Unlock()

    err := fn()

    b.mu.Lock()
    defer b.mu.Unlock()
    if err != nil {
        b.fails++
        if b.fails >= b.threshold {
            b.open, b.openedAt = true, now
        }
        return err
    }
    b.fails, b.open = 0, false
    return nil
}
```

Dengan ambang 3 dan dependency yang mati:

```
panggilan 1: dependency mati
panggilan 2: dependency mati
panggilan 3: dependency mati
panggilan 4: circuit breaker terbuka
panggilan 5: circuit breaker terbuka
dependency benar-benar dipanggil: 3 kali
31 detik kemudian: <nil>
```

Panggilan 4 dan 5 selesai **seketika** tanpa menyentuh dependency. Kalau dependency itu lambat (timeout 30 detik), bedanya adalah 30 detik per request versi mikrodetik. Setelah timeout lewat, satu panggilan dicoba lagi dan breaker menutup.

Versi sederhana ini punya beberapa kelemahan (setelah timeout, **semua** panggilan langsung lolos bersamaan, dan semua error dihitung). Bagian Pendalaman memperbaikinya.

### Tidak semua error berarti dependency rusak

Breaker harus menghitung kegagalan **dependency**, bukan kesalahan pemanggil.

| Hasil | Hitung sebagai kegagalan? | Kenapa |
|---|---|---|
| timeout, koneksi ditolak | **ya** | dependency tidak sehat |
| `500`, `502`, `503`, `504` | **ya** | dependency gagal |
| `404 Not Found` | tidak | dependency sehat, datanya saja yang tidak ada |
| `400`, `422` | tidak | input dari kita yang salah |
| `context.Canceled` | tidak | pemanggil sendiri yang membatalkan |

Kalau 404 dihitung, user yang mencari produk yang tidak ada bisa membuka breaker dan memutus akses semua user lain ke service produk yang sebenarnya sehat. Dengan breaker sederhana di atas (ambang 5) dan lima kali 404, panggilan berikutnya yang seharusnya sukses mendapat `circuit breaker terbuka`.

### Bulkhead: sekat kapal

Kapal besar dibagi menjadi beberapa **sekat** kedap air (*bulkhead*). Kalau satu ruangan bocor, airnya tidak membanjiri seluruh kapal.

Di service, "air" adalah goroutine, koneksi, dan memori yang tertahan oleh dependency yang lambat. Bulkhead membatasi **berapa banyak panggilan bersamaan** yang boleh menuju satu dependency. Cara paling sederhana di Go adalah channel berkapasitas sebagai **semaphore**:

```go
sem := make(chan struct{}, 3) // maksimal 3 panggilan bersamaan

for range 10 {
    wg.Go(func() {
        sem <- struct{}{}        // ambil slot (menunggu jika penuh)
        defer func() { <-sem }() // kembalikan slot
        panggilDependency()
    })
}
```

Dengan 10 goroutine dan semaphore 3:

```
maks bersamaan: 3
```

Kalau service rekomendasi lambat, paling banyak 3 goroutine yang tertahan di sana. Sisa kapasitas server tetap melayani checkout.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Cascading failure** | Kegagalan satu komponen merambat dan menjatuhkan komponen lain. |
| **Circuit breaker** | Komponen yang berhenti memanggil dependency yang sedang gagal. |
| **Closed / Open / Half-open** | Normal / memutus semua panggilan / mencoba sedikit panggilan. |
| **Fail fast** | Gagal seketika alih-alih menunggu timeout. |
| **Probe** | Panggilan percobaan di state half-open. |
| **Threshold** | Ambang kegagalan untuk membuka breaker. |
| **Rolling window** | Jendela waktu bergulir (mis. 10 detik terakhir) untuk menghitung rasio kegagalan. |
| **Bulkhead** | Sekat yang membatasi sumber daya untuk satu dependency. |
| **Semaphore** | Penghitung slot yang membatasi jumlah pekerjaan bersamaan. |
| **Fallback** | Jawaban alternatif saat dependency gagal (cache lama, nilai default). |
| **Graceful degradation** | Fitur berkurang tapi layanan inti tetap jalan. |
| **Load shedding** | Server menolak sebagian request saat kelebihan beban agar sisanya tetap terlayani. |

### Cek pemahaman

**1.** Breaker dalam state **open**. Apa yang terjadi saat ada panggilan baru?

<details><summary>Jawaban</summary>

Panggilan langsung ditolak dengan error (misalnya `ErrOpen`) **tanpa** menyentuh dependency. Pemanggil bisa memakai fallback. Ini memberi dependency waktu pulih dan membuat service tetap responsif.

</details>

**2.** Kenapa 404 sebaiknya tidak dihitung sebagai kegagalan oleh breaker?

<details><summary>Jawaban</summary>

404 berarti dependency **sehat** dan menjawab dengan benar bahwa datanya tidak ada. Jika dihitung, request yang wajar (mencari data yang memang tidak ada) bisa membuka breaker dan memutus akses semua user ke dependency yang sebenarnya baik-baik saja.

</details>

**3.** Apa bedanya circuit breaker dan bulkhead?

<details><summary>Jawaban</summary>

Breaker memutuskan **apakah** memanggil dependency berdasarkan riwayat kegagalan. Bulkhead membatasi **berapa banyak** panggilan bersamaan, apa pun kondisinya. Breaker bereaksi setelah kegagalan terdeteksi; bulkhead membatasi kerusakan bahkan sebelum breaker sempat terbuka (misalnya saat dependency lambat tapi belum timeout).

</details>

**4.** Kenapa half-open hanya mengizinkan sedikit panggilan?

<details><summary>Jawaban</summary>

Karena dependency mungkin belum pulih. Jika semua trafik dilepas sekaligus, dependency yang baru bangun langsung kebanjiran dan jatuh lagi. Beberapa probe cukup untuk menguji kondisinya dengan risiko kecil.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa dependency lambat lebih berbahaya daripada dependency mati

Dependency yang **mati** (koneksi ditolak) gagal dalam milidetik. Dependency yang **lambat** menahan sumber daya selama durasi timeout. Hukum Little memberi gambaran kasarnya:

```
request bersamaan = laju kedatangan × waktu tunggu

normal :  200 req/detik × 0,05 detik =    10 goroutine menunggu
lambat :  200 req/detik × 30 detik   = 6.000 goroutine menunggu
```

Enam ribu goroutine masing-masing memegang koneksi HTTP, buffer, dan mungkin koneksi database. Pool koneksi ke dependency itu habis, lalu request lain yang memakai pool yang sama ikut menunggu. Inilah jalur cascading failure.

Tiga lapis pertahanan, dari yang paling dasar:

1. **Timeout** di setiap panggilan (topik Context & HTTP Client). Tanpa timeout, dua lapis lainnya tidak banyak membantu.
2. **Bulkhead** membatasi berapa banyak yang boleh tertahan sekaligus.
3. **Circuit breaker** berhenti mencoba sama sekali saat kegagalan jelas terlihat.

---

## 2. Mesin state yang lengkap

```
                 ┌──────────────────────────────────────────────┐
                 │                 CLOSED                       │
                 │  jalankan fn                                 │
                 │  gagal  → fails++ ; fails >= ambang → OPEN   │
                 │  sukses → fails = 0                          │
                 └───────────────┬──────────────────────────────┘
                                 │ trip
                                 ▼
                 ┌──────────────────────────────────────────────┐
                 │                  OPEN                        │
                 │  tolak dengan ErrOpen, fn tidak dijalankan   │
                 │  now - openedAt >= OpenTimeout → HALF-OPEN   │
                 └───────────────┬──────────────────────────────┘
                                 │ timeout
                                 ▼
                 ┌──────────────────────────────────────────────┐
                 │               HALF-OPEN                      │
                 │  inflight < HalfOpenMax → jalankan (probe)   │
                 │  selain itu → ErrTooManyProbes               │
                 │  probe gagal  → OPEN (openedAt = now)        │
                 │  HalfOpenMax sukses → CLOSED                 │
                 └──────────────────────────────────────────────┘
```

Beberapa keputusan implementasi penting:

**Transisi Open → Half-open dilakukan secara malas.** Tidak perlu timer atau goroutine. Setiap kali `Do` atau `State` dipanggil, periksa apakah `now - openedAt >= OpenTimeout`. Sama seperti token bucket di topik rate limit.

**`fn` dijalankan tanpa memegang lock.** `fn` bisa berjalan 30 detik. Kalau lock dipegang, breaker berubah menjadi antrean global yang membuat semua panggilan serial. Polanya: kunci → baca state dan putuskan → buka kunci → jalankan `fn` → kunci lagi → catat hasil.

**Generasi.** Karena `fn` berjalan tanpa lock, state bisa berubah di tengah jalan. Bayangkan dua probe half-open berjalan; probe A gagal dan breaker kembali open. Lalu probe B selesai dengan sukses. Kalau B dihitung, breaker bisa menutup padahal kegagalan baru saja terjadi. Solusinya, setiap transisi state menaikkan **nomor generasi**. `Do` mengingat generasi saat mulai, dan hasilnya diabaikan jika generasinya sudah berganti.

```go
b.mu.Lock()
// ... putuskan boleh jalan atau tidak
gen := b.gen
b.mu.Unlock()

err := fn()

b.mu.Lock()
defer b.mu.Unlock()
if gen != b.gen {
    return err // hasil dari dunia yang sudah lewat
}
// ... catat hasil
```

Pola ini dipakai oleh `sony/gobreaker`, library breaker Go yang paling populer.

**Probe terbatas.** Di half-open, hitung probe yang sedang berjalan. Selebihnya ditolak dengan error yang **berbeda** dari `ErrOpen` (mis. `ErrTooManyProbes`) agar metrik bisa membedakannya.

---

## 3. Ambang: berturut-turut atau rasio?

### Kegagalan berturut-turut (*consecutive failures*)

"Buka setelah 5 kegagalan berturut-turut." Sederhana dan bereaksi cepat saat dependency mati total. Kelemahannya: pada trafik tinggi dengan kegagalan sebagian, satu sukses di antara kegagalan me-reset hitungan.

```
50% gagal, berselang-seling:  ✗ ✓ ✗ ✓ ✗ ✓ ✗ ✓ ...
hitungan berturut-turut:      1 0 1 0 1 0 1 0     → tidak pernah trip
```

Separuh user mendapat error, tapi breaker tidak pernah terbuka.

### Rasio dalam jendela bergulir

"Buka jika ≥ 50% gagal dalam 10 detik terakhir, **dengan minimal 20 request**." Ini menangkap kegagalan sebagian. Syarat minimal request mencegah breaker terbuka hanya karena 1 dari 1 request gagal di jam sepi.

Jendela bergulir yang efisien dibagi menjadi beberapa **bucket** (misalnya 10 bucket × 1 detik). Setiap bucket menyimpan jumlah total dan gagal. Bucket dipakai melingkar seperti ring buffer:

```
window 10s, 10 bucket, sekarang detik ke-23 → id valid: 14..23

slot:   0    1    2    3    4    5    6    7    8    9
id:    20   21   22   23    4   15   16   17   18   19
                             ▲
                             detik ke-14 sepi, slot ini masih berisi data detik ke-4:
                             id 4 <= 23-10, basi → abaikan saat membaca
```

- `id = now.UnixNano() / ukuranBucket`, `slot = id % jumlahBucket`.
- Saat mencatat, jika `slot.id != id`, bucket itu basi: kosongkan dulu.
- Saat membaca, jumlahkan hanya bucket dengan `id` dalam `(idSekarang − jumlahBucket, idSekarang]`.

Memorinya konstan, dan tidak perlu goroutine untuk "menggeser" jendela.

| | Consecutive | Rasio + jendela |
|---|---|---|
| Bereaksi pada mati total | sangat cepat | cepat (setelah min request) |
| Menangkap kegagalan sebagian | tidak | ya |
| Trafik rendah | baik | perlu `minRequests` |
| Kompleksitas | sangat rendah | sedang |

Di production, banyak library menggabungkan keduanya (gobreaker menerima fungsi `ReadyToTrip(counts)` sehingga kamu bisa menulis aturan apa pun).

### Latency sebagai kegagalan

Panggilan yang **sukses tapi lambat** juga berbahaya. Resilience4j (Java) punya "slow call rate threshold": panggilan di atas, misalnya, 2 detik dihitung sebagai lambat, dan breaker terbuka jika rasio panggilan lambat terlalu tinggi. Di Go, cara termudah adalah timeout per panggilan: panggilan lambat berubah menjadi `context.DeadlineExceeded` yang dihitung sebagai kegagalan.

---

## 4. Error mana yang dihitung

Aturan praktis:

```go
func countsAsFailure(status int, err error) bool {
    if err != nil {
        return !errors.Is(err, context.Canceled) // dibatalkan pemanggil: bukan salah dependency
    }
    return status >= 500
}
```

Diskusi untuk kasus abu-abu:

- **`context.DeadlineExceeded`**: dihitung. Kalau dependency tidak menjawab dalam batas waktu, itu masalah dependency (atau timeout kita terlalu ketat).
- **`429 Too Many Requests`**: dependency sehat tapi kita melebihi jatah. Lebih tepat ditangani rate limiter di sisi client dan `Retry-After`, bukan breaker. Tapi jika 429 terus-menerus, beberapa tim memilih menghitungnya.
- **`ErrOpen` dari breaker lain** di lapisan bawah: hati-hati dengan breaker berlapis yang saling memicu.
- **Error validasi lokal** (sebelum memanggil apa pun): jangan lewatkan melalui breaker sama sekali.

Error yang tidak dihitung tetap **dikembalikan** ke pemanggil apa adanya. Breaker hanya memperlakukannya seperti sukses untuk keperluan statistik.

---

## 5. Timeout reset dan probe

`OpenTimeout` adalah trade-off:

- Terlalu pendek (1 detik): breaker sering half-open, probe gagal terus, dan dependency yang sedang restart terus diganggu.
- Terlalu panjang (5 menit): setelah dependency pulih, user masih mendapat fallback selama menit-menit yang tidak perlu.

Nilai umum adalah 10 sampai 60 detik. Beberapa implementasi memakai **backoff** untuk timeout ini juga: setiap kali probe gagal, `OpenTimeout` berikutnya digandakan (dengan batas atas).

Siapa yang menjadi probe? Dalam implementasi sederhana, request user berikutnya yang kebetulan datang. Itu berarti user tersebut menanggung risiko lambat. Alternatifnya adalah **health check aktif** di background yang memanggil endpoint ringan dependency, lalu menutup breaker jika sehat, sehingga request user tidak pernah menjadi kelinci percobaan.

---

## 6. Bulkhead lebih dalam

Semaphore channel punya dua mode yang sama-sama berguna:

```go
// Non-blocking: langsung tolak jika penuh (untuk request user yang butuh jawaban cepat)
select {
case sem <- struct{}{}:
    defer func() { <-sem }()
    return fn()
default:
    return ErrBulkheadFull
}

// Blocking dengan batas waktu: antre sebentar, menyerah jika ctx habis
select {
case sem <- struct{}{}:
    defer func() { <-sem }()
    return fn()
case <-ctx.Done():
    return fmt.Errorf("%w: %w", ErrBulkheadFull, ctx.Err())
}
```

Error yang membungkus keduanya bisa diperiksa dengan `errors.Is` untuk masing-masing:

```
bulkhead penuh: context deadline exceeded true
```

Hal-hal yang perlu diperhatikan:

- **Lepaskan slot dengan `defer`**, supaya slot kembali walaupun `fn` panic. Slot yang bocor satu per satu akhirnya membuat bulkhead penuh permanen, dan dependency yang sehat terlihat "penuh".
- **Satu bulkhead per dependency**, bukan satu untuk semua. Intinya adalah isolasi.
- **Ukurannya**: mulai dari hukum Little. Jika dependency normalnya menjawab dalam 50 ms dan kamu memanggilnya 200 kali per detik, kebutuhan normal sekitar 10 slot. Beri ruang 2-3×, misalnya 30.
- `golang.org/x/sync/semaphore` menyediakan semaphore berbobot (`Acquire(ctx, n)`) jika setiap pekerjaan butuh jumlah slot berbeda.
- Connection pool (`http.Transport.MaxConnsPerHost`, `sql.DB.SetMaxOpenConns`) sebenarnya juga bulkhead, tapi tanpa penolakan cepat: request menunggu di dalam pool.

---

## 7. Fallback dan degradasi

Saat breaker terbuka atau bulkhead penuh, apa yang dikembalikan ke user? Pilihan dari yang terbaik:

| Strategi | Contoh |
|---|---|
| **Data cache yang sedikit basi** | kurs terakhir yang berhasil diambil 30 detik lalu |
| **Nilai default yang aman** | rekomendasi kosong → tampilkan "produk terlaris" statis |
| **Fitur disembunyikan** | bagian "ulasan" tidak tampil, halaman produk tetap tampil |
| **Antre untuk nanti** | email konfirmasi masuk outbox, dikirim saat layanan email pulih |
| **Error yang jelas dan cepat** | `503` dengan pesan yang jujur, dalam 5 ms, bukan 30 detik |

Fallback dengan cache basi perlu **batas umur**. Kurs berumur 5 menit mungkin bisa diterima untuk tampilan, tapi stok barang berumur 1 jam bisa membuat overselling. Tentukan per jenis data.

Fallback yang **tidak** boleh dilakukan:

- Fallback yang memanggil dependency lain yang sama rapuhnya, atau yang lebih mahal (misalnya query berat ke database utama saat cache mati). Saat sistem sedang sakit, fallback-lah yang menjatuhkannya.
- Fallback diam-diam untuk operasi yang mengubah data (pembayaran "dianggap sukses"). Untuk operasi tulis, lebih baik gagal dengan jelas atau antre.

Selalu beri tanda bahwa respons ini hasil degradasi (`stale: true`, header, metrik), supaya bisa dipantau dan, jika perlu, ditampilkan ke user.

---

## 8. Load shedding

Breaker dan bulkhead melindungi service **dari dependency-nya**. Load shedding melindungi service **dari pemanggilnya**. Saat request yang sedang diproses sudah terlalu banyak, menerima satu lagi hanya membuat **semua** request lebih lambat, sampai semuanya timeout. Lebih baik menolak sebagian dengan cepat:

```go
func Shed(maxInFlight int, next http.Handler) http.Handler {
    var n atomic.Int64
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if n.Add(1) > int64(maxInFlight) {
            n.Add(-1)
            w.Header().Set("Retry-After", "1")
            http.Error(w, "server sibuk", http.StatusServiceUnavailable)
            return
        }
        defer n.Add(-1)
        next.ServeHTTP(w, r)
    })
}
```

`n.Add(1)` lalu cek adalah pola "reservasi optimis": tidak ada celah antara cek dan increment, jadi aman tanpa mutex. `defer` memastikan hitungan turun walaupun handler panic.

Bedanya dengan rate limit: rate limit membatasi **per client** berdasarkan kuota; load shedding membatasi **total** berdasarkan kapasitas server saat ini, tanpa peduli siapa client-nya. Status yang tepat adalah `503` (server sedang tidak sanggup), bukan `429`.

Load shedding yang lebih canggih memprioritaskan: request health check dan checkout tetap diterima, request analitik atau rekomendasi ditolak lebih dulu. Beberapa sistem juga menolak berdasarkan **umur request di antrean**: request yang sudah menunggu lebih lama dari deadline client-nya tidak perlu diproses sama sekali.

---

## 9. Menyusun semuanya

Urutan pembungkusan yang umum untuk satu panggilan ke dependency:

```
pemanggil
   │
   ▼
fallback ── menangkap error apa pun di bawah ini dan mengembalikan data cadangan
   │
   ▼
retry ───── hanya error transient, dengan backoff + jitter, menghormati ctx
   │
   ▼
circuit breaker ── ErrOpen menghentikan retry (anggap permanen!)
   │
   ▼
bulkhead ── membatasi panggilan bersamaan
   │
   ▼
timeout per panggilan (ctx)
   │
   ▼
dependency
```

Interaksi penting: **retry harus memperlakukan `ErrOpen` sebagai permanen**. Kalau tidak, retry akan menunggu dan mencoba lagi breaker yang jelas-jelas terbuka, membuang waktu user tanpa hasil. Dan setiap percobaan retry dihitung oleh breaker, sehingga breaker cepat terbuka saat dependency benar-benar mati.

---

## 10. Bug production yang sering terjadi

| Gejala | Penyebab |
|---|---|
| Breaker terbuka padahal dependency sehat | 4xx atau `context.Canceled` dihitung sebagai kegagalan |
| Breaker tidak pernah terbuka padahal 40% error | ambang consecutive dengan kegagalan berselang-seling |
| Breaker terbuka di jam sepi karena 1 error | rasio tanpa `minRequests` |
| Dependency jatuh lagi tepat setelah pulih | half-open meloloskan semua trafik sekaligus |
| Semua panggilan jadi serial dan lambat | `fn` dijalankan sambil memegang mutex breaker |
| Bulkhead penuh permanen | slot tidak dilepas saat `fn` panic atau return lebih awal |
| Satu breaker untuk semua endpoint | `/search` yang rusak memutus `/checkout` yang sehat |
| Fallback menjatuhkan database | fallback memanggil query mahal saat cache mati |

---

## 11. Checklist best practice

1. **Timeout dulu**, baru breaker dan bulkhead.
2. **Satu breaker dan satu bulkhead per dependency** (atau per endpoint kritis), bukan global.
3. **Hitung hanya kegagalan dependency**: 5xx, timeout, error jaringan. Bukan 4xx, bukan `Canceled`.
4. **Pakai rasio + `minRequests`** untuk trafik tinggi; consecutive cukup untuk trafik rendah.
5. **Half-open dengan probe terbatas**, dan abaikan hasil dari generasi lama.
6. **Jangan pegang lock saat menjalankan `fn`.**
7. **Lepaskan slot bulkhead dengan `defer`.**
8. **Fallback yang murah dan bertanda** (stale), dengan batas umur.
9. **Retry memperlakukan `ErrOpen` sebagai permanen.**
10. **Load shedding** di depan service: 503 cepat lebih baik daripada timeout lambat.
11. **Ekspor metrik dan log transisi state.** "Breaker X terbuka" adalah alert yang sangat berharga.

---

## Ringkasan

- Dependency yang lambat lebih berbahaya daripada yang mati, karena menahan sumber daya selama timeout dan memicu cascading failure.
- Circuit breaker punya tiga state: **closed** (normal, hitung kegagalan), **open** (tolak seketika), **half-open** (probe terbatas). Transisi dihitung malas tanpa timer.
- Jalankan `fn` tanpa lock dan pakai nomor generasi agar hasil lama tidak mengacaukan state baru.
- Ambang consecutive sederhana tapi buta terhadap kegagalan sebagian; rasio dalam jendela bergulir (bucket melingkar) dengan `minRequests` lebih tangguh.
- Hanya kegagalan dependency yang dihitung: 5xx, timeout, error jaringan.
- Bulkhead (semaphore channel) membatasi konkurensi per dependency; slot dilepas dengan `defer`.
- Fallback mengembalikan data cadangan yang murah dan bertanda; load shedding menolak kelebihan beban dengan 503 cepat.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

# Retry, Backoff & Jitter

Jaringan itu tidak bisa diandalkan. Koneksi ke database putus sesaat karena failover, load balancer me-restart satu pod, API pihak ketiga membalas `503` selama dua detik. Sebagian besar kegagalan seperti ini **sementara**: kalau dicoba lagi sebentar kemudian, berhasil. Retry adalah cara paling murah untuk membuat sistem terlihat stabil. Tapi retry yang ceroboh adalah salah satu penyebab outage terbesar: ribuan client yang me-retry bersamaan bisa menenggelamkan server yang baru saja mulai pulih, dan retry pada operasi yang tidak idempotent bisa menagih pelanggan dua kali.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Membedakan error **transient** (layak dicoba lagi) dan **permanen** (percuma dicoba lagi).
- **(Dasar)** Menjelaskan kenapa retry hanya aman untuk operasi **idempotent**.
- **(Dasar)** Menulis loop retry dengan **exponential backoff** dan batas percobaan.
- Menambahkan **jitter** (full, equal, decorrelated) dan menjelaskan masalah *thundering herd*.
- Membatasi retry dengan **total deadline** lewat `context`, dan menghormati header `Retry-After`.
- Menjelaskan **retry amplification** dan memakai **retry budget** untuk mencegahnya.
- Menulis helper generik `Retry[T]` dan `http.RoundTripper` yang me-retry dengan aman.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: menelepon nomor yang sibuk

Kamu menelepon kantor yang nadanya sibuk. Apa yang kamu lakukan?

- **Langsung menelepon lagi 100 kali per detik?** Tidak. Itu tidak membantu, dan kalau semua orang melakukannya, jaringan teleponnya ikut macet.
- **Menunggu sebentar, lalu mencoba lagi, dan menunggu lebih lama kalau masih sibuk?** Ya. Itu **backoff**.
- **Kalau semua orang menunggu tepat 1 menit lalu menelepon bersamaan**, kantornya sibuk lagi. Jadi masing-masing menunggu waktu yang sedikit berbeda. Itu **jitter**.
- **Kalau operatornya bilang "nomor yang Anda tuju tidak terdaftar"**, menelepon lagi percuma. Itu **error permanen**.
- **Kalau kamu menelepon untuk memesan pizza dan sambungannya putus setelah kamu menyebut pesanan**, menelepon lagi bisa membuat pizza datang dua. Itu masalah **idempotency**.

### Error transient vs permanen

| Transient (boleh dicoba lagi) | Permanen (jangan dicoba lagi) |
|---|---|
| koneksi ditolak / reset, timeout | `400 Bad Request`, validasi gagal |
| `503 Service Unavailable`, `502`, `504` | `401`, `403`: kredensial salah |
| `429 Too Many Requests` (dengan menunggu) | `404 Not Found` |
| deadlock / serialization failure di database | `409 Conflict` karena data memang bentrok |
| leader election, failover | `422` input tidak valid |

Aturan praktis untuk HTTP: **5xx dan 429 biasanya transient, 4xx lainnya permanen**. Mengirim request yang sama ke server yang menolak inputnya tidak akan mengubah apa pun. (`501 Not Implemented` adalah 5xx yang permanen: server memang tidak mendukungnya.)

### Idempotent: aman diulang

Operasi **idempotent** memberi hasil yang sama walaupun dijalankan sekali atau berkali-kali.

| Operasi | Idempotent? | Kenapa |
|---|---|---|
| `GET /users/42` | ya | hanya membaca |
| `PUT /users/42 {"name":"Andi"}` | ya | menetapkan nilai yang sama |
| `DELETE /users/42` | ya | sudah terhapus tetap terhapus |
| `POST /payments {"amount":100}` | **tidak** | dua kali = dua pembayaran |
| `UPDATE saldo SET x = x - 100` | **tidak** | dua kali = berkurang 200 |

Kenapa ini penting untuk retry? Karena saat request **timeout**, kamu **tidak tahu** apakah server sudah memprosesnya. Mungkin request tidak pernah sampai, mungkin sudah diproses tapi response-nya yang hilang. Untuk operasi idempotent, retry selalu aman. Untuk yang tidak, retry bisa menggandakan efek. (Topik **Idempotency Key** di modul ini membahas cara membuat `POST` aman di-retry.)

### Exponential backoff

Retry langsung tanpa jeda hampir selalu gagal lagi, karena penyebabnya belum hilang. Backoff berarti **menunggu semakin lama** di setiap percobaan: 100ms, 200ms, 400ms, 800ms, ... sampai batas atas.

```go
func backoff(base, max time.Duration, attempt int) time.Duration {
    d := base
    for range attempt {
        if d >= max/2 {
            return max
        }
        d *= 2
    }
    return min(d, max)
}

for i := range 7 {
    fmt.Printf("percobaan ulang ke-%d: tunggu %v\n", i+1, backoff(100*time.Millisecond, 2*time.Second, i))
}
```

Output:

```
percobaan ulang ke-1: tunggu 100ms
percobaan ulang ke-2: tunggu 200ms
percobaan ulang ke-3: tunggu 400ms
percobaan ulang ke-4: tunggu 800ms
percobaan ulang ke-5: tunggu 1.6s
percobaan ulang ke-6: tunggu 2s
percobaan ulang ke-7: tunggu 2s
```

Kenapa eksponensial? Kalau server butuh 5 detik untuk pulih, jeda yang tumbuh cepat menemukan "jendela pulih" itu dengan sedikit percobaan, dan beban dari client yang menunggu juga turun cepat. Batas atas (`max`) mencegah jeda menjadi berjam-jam.

### Loop retry sederhana

```go
func fetchWithRetry(ctx context.Context, url string) (*http.Response, error) {
    var lastErr error
    for attempt := range 4 { // total 4 percobaan
        resp, err := get(ctx, url)
        if err == nil && resp.StatusCode < 500 {
            return resp, nil // sukses, atau 4xx yang tidak perlu di-retry
        }
        if err == nil {
            resp.Body.Close() // buang response gagal, jangan bocorkan koneksi
            err = fmt.Errorf("status %d", resp.StatusCode)
        }
        lastErr = err
        if attempt == 3 {
            break // jangan tidur setelah percobaan terakhir
        }
        select {
        case <-time.After(backoff(100*time.Millisecond, 2*time.Second, attempt)):
        case <-ctx.Done():
            return nil, ctx.Err() // pemanggil sudah tidak mau menunggu
        }
    }
    return nil, fmt.Errorf("menyerah: %w", lastErr)
}
```

Empat hal yang sudah benar di loop ini:

1. **Ada batas percobaan.** Retry tanpa batas adalah bom waktu.
2. **4xx tidak di-retry.**
3. **Body response yang gagal ditutup.** Kalau tidak, koneksi HTTP tidak bisa dipakai ulang dan akhirnya habis.
4. **Menunggu dengan `select` pada `ctx.Done()`**, bukan `time.Sleep`. Kalau request user sudah dibatalkan, kita berhenti saat itu juga.

### Jitter dalam satu kalimat

Kalau 1.000 client gagal di detik yang sama dan semuanya menunggu **tepat** 1 detik, server menerima 1.000 request lagi di detik yang sama. Jitter menambahkan keacakan supaya retry mereka tersebar. Detailnya ada di bagian Pendalaman.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Retry** | Mengulang operasi yang gagal. |
| **Transient error** | Kegagalan sementara yang kemungkinan hilang sendiri (timeout, 503). |
| **Permanent error** | Kegagalan yang akan terulang persis sama (400, 404, validasi). |
| **Idempotent** | Dijalankan berkali-kali hasilnya sama dengan sekali. |
| **Backoff** | Jeda sebelum retry. *Exponential*: jeda berlipat setiap percobaan. |
| **Jitter** | Keacakan yang ditambahkan ke jeda agar retry banyak client tidak serempak. |
| **Thundering herd** | Banyak client menyerbu server pada saat yang sama. |
| **Retry-After** | Header dari server: berapa lama client harus menunggu. |
| **Deadline** | Batas waktu absolut untuk seluruh operasi, termasuk semua retry. |
| **Retry amplification** | Retry di banyak lapisan yang saling mengalikan jumlah request. |
| **Retry budget** | Batas global jumlah retry (mis. maksimal 10% dari request). |

### Cek pemahaman

**1.** Request `POST /orders` timeout. Bolehkah langsung di-retry?

<details><summary>Jawaban</summary>

Tidak tanpa pengaman. Timeout berarti kamu tidak tahu apakah order sudah dibuat. Retry bisa membuat order ganda. Retry baru aman jika server mendukung **idempotency key** (request kedua dengan key yang sama dikenali sebagai duplikat).

</details>

**2.** API membalas `422 Unprocessable Entity`. Berapa kali sebaiknya di-retry?

<details><summary>Jawaban</summary>

Nol. Input ditolak karena isinya, dan request yang sama akan ditolak lagi. Retry hanya membuang waktu dan beban.

</details>

**3.** Dengan base 100ms dan max 2s, berapa total waktu tunggu untuk 5 percobaan (4 jeda) tanpa jitter?

<details><summary>Jawaban</summary>

100 + 200 + 400 + 800 = **1,5 detik**, ditambah durasi setiap percobaan itu sendiri.

</details>

**4.** Kenapa memakai `select` dengan `ctx.Done()` alih-alih `time.Sleep` saat menunggu?

<details><summary>Jawaban</summary>

`time.Sleep` tidak bisa dibatalkan. Jika user menutup browser atau deadline request habis, goroutine tetap tidur dan lalu me-retry pekerjaan yang hasilnya sudah tidak ditunggu siapa pun. Dengan `select`, retry berhenti begitu context selesai.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kapan retry aman: tiga syarat

Retry layak dilakukan hanya jika **ketiganya** terpenuhi:

1. **Kegagalannya kemungkinan transient.** Timeout, koneksi putus, 502/503/504, 429, serialization failure database.
2. **Operasinya idempotent**, atau dibuat idempotent (idempotency key, `INSERT ... ON CONFLICT DO NOTHING`, versi optimistic lock).
3. **Masih ada waktu.** Pemanggil masih menunggu hasilnya (deadline belum lewat), dan sistem tidak sedang kelebihan beban.

Klasifikasi error di Go sebaiknya eksplisit. Pola yang umum:

```go
func retryable(err error) bool {
    switch {
    case errors.Is(err, context.Canceled):
        return false // pemanggil sendiri yang membatalkan
    case errors.Is(err, context.DeadlineExceeded):
        return false // waktu total habis; retry tidak akan menolong
    }
    var netErr net.Error
    if errors.As(err, &netErr) && netErr.Timeout() {
        return true // timeout per-percobaan
    }
    var ae *APIError
    if errors.As(err, &ae) {
        return ae.Status == 429 || ae.Status >= 500 && ae.Status != 501
    }
    return false // ragu? jangan retry
}
```

Perhatikan default-nya: **jika ragu, jangan retry**. Retry error yang tidak dikenal (misalnya bug yang menghasilkan panic → 500 yang konsisten) hanya mengalikan beban.

Banyak library memakai pendekatan kebalikan: error dianggap retryable, kecuali dibungkus penanda **permanen**. Di latihan kamu akan menulis `Permanent(err)`:

```go
if resp.StatusCode == 400 {
    return Permanent(fmt.Errorf("input ditolak: %s", body))
}
```

Loop retry memeriksanya dengan `errors.As` dan berhenti seketika, mengembalikan error aslinya.

---

## 2. Exponential backoff dan jebakan overflow

Rumusnya sederhana: `delay = min(max, base × 2^attempt)`. Implementasi naif dengan perkalian berulang atau `base << attempt` akan **overflow** untuk attempt besar, karena `time.Duration` adalah `int64` nanodetik (maksimal sekitar 292 tahun):

```go
d := time.Second
for range 40 {
    d *= 2
}
fmt.Println(d)
```

Output:

```
-2025837h57m26.57309696s
```

Jeda negatif berarti `time.After` langsung terpicu, dan loop retry berubah menjadi busy loop yang menghajar server. Ini bisa terjadi di worker yang me-retry pekerjaan antrean ratusan kali. Pertahanannya: hentikan penggandaan begitu melewati `max/2` (seperti contoh di bagian Dasar), atau batasi `attempt` sebelum menghitung.

---

## 3. Jitter dan thundering herd

Bayangkan database restart dan 1.000 instance service gagal di detik yang sama. Tanpa jitter, mereka semua menunggu 100ms, lalu 200ms, lalu 400ms **bersamaan**. Setiap gelombang retry adalah lonjakan 1.000 request, persis saat database sedang paling rapuh.

Simulasi 1.000 client dengan jeda 1 detik, dihitung per slot 100ms:

```
tanpa jitter, slot tersibuk: 1000 | full jitter, slot tersibuk: 112
```

Dengan full jitter, beban tersebar ke 10 slot. Puncaknya turun hampir 9 kali lipat.

```
tanpa jitter                       full jitter
req │       █                      req │ ▅ ▆ ▅ ▆ ▅ ▅ ▆ ▅ ▆ ▅
    │       █                          │ █ █ █ █ █ █ █ █ █ █
    └───────┴──────── waktu            └─────────────────── waktu
          1.0s                          0s               1.0s
```

Tiga resep jitter populer (dari artikel AWS Architecture Blog "Exponential Backoff and Jitter"):

| Resep | Rumus | Rentang | Sifat |
|---|---|---|---|
| **Full jitter** | `rand(0, backoff)` | `[0, d]` | penyebaran paling lebar, total beban paling kecil |
| **Equal jitter** | `d/2 + rand(0, d/2)` | `[d/2, d]` | menjamin jeda minimal, sedikit kurang tersebar |
| **Decorrelated jitter** | `min(max, rand(base, prev × 3))` | `[base, max]` | jeda berikutnya bergantung pada jeda sebelumnya, bukan nomor percobaan |

Di Go, pakai `math/rand/v2`. Untuk test, suntikkan `*rand.Rand` dengan seed tetap supaya hasilnya bisa diulang:

```go
r := rand.New(rand.NewPCG(1, 2))
for range 5 {
    fmt.Print(time.Duration(r.Int64N(int64(time.Second)+1)).Round(time.Millisecond), " ")
}
```

Output:

```
769ms 616ms 784ms 797ms 234ms 
```

Di production, fungsi top-level `rand.Int64N` (tanpa seed manual) sudah aman untuk banyak goroutine dan di-seed acak otomatis. Jangan memakai `rand.New` bersama dari banyak goroutine: `*rand.Rand` **tidak** thread-safe.

Mana yang dipilih? Full jitter adalah default yang bagus. Equal jitter berguna jika jeda yang terlalu pendek merugikan (misalnya kamu tahu server butuh minimal 1 detik untuk failover). Decorrelated jitter populer di library AWS SDK.

---

## 4. Batas percobaan dan total deadline

Batas jumlah percobaan saja tidak cukup. Dengan `MaxAttempts: 5` dan timeout per percobaan 10 detik, satu request user bisa tertahan hampir satu menit. User sudah lama menutup halaman, tapi server masih bekerja.

Yang benar adalah **dua batas**:

```
┌──────────────────── deadline total (ctx), mis. 3s ────────────────────┐
│ [percobaan 1: timeout 1s] jeda [percobaan 2: timeout 1s] jeda [perc...│✗
└────────────────────────────────────────────────────────────────────────┘
```

- **Timeout per percobaan** memastikan satu percobaan yang macet tidak menghabiskan semua waktu.
- **Deadline total** lewat `context.WithTimeout` di pemanggil (biasanya sudah ada dari request HTTP masuk) memastikan semua retry berhenti tepat waktu.

```go
for attempt := 0; ; attempt++ {
    actx, cancel := context.WithTimeout(ctx, time.Second) // per percobaan
    err := call(actx)
    cancel()
    if err == nil || !retryable(err) || attempt == max-1 {
        return err
    }
    if err := sleep(ctx, backoff(attempt)); err != nil { // ikut deadline total
        return errors.Join(err, lastErr)
    }
}
```

Optimasi yang sering dilupakan: **jangan tidur jika toh deadline akan lewat**. Jika sisa waktu ctx 200ms dan jeda berikutnya 800ms, retry itu mustahil berhasil. Kembalikan error sekarang daripada menahan goroutine 200ms lagi:

```go
if dl, ok := ctx.Deadline(); ok && time.Until(dl) < delay {
    return fmt.Errorf("deadline tidak cukup untuk retry: %w", lastErr)
}
```

Saat retry berhenti karena context, error yang dikembalikan sebaiknya membawa **dua** informasi: kenapa berhenti (`context.DeadlineExceeded`) dan apa kegagalan terakhirnya (misalnya "connection refused"). Sejak Go 1.20, `fmt.Errorf` boleh memakai `%w` lebih dari sekali:

```go
errX := errors.New("timeout ke db")
err := fmt.Errorf("retry: %w (error terakhir: %w)", context.Canceled, errX)
fmt.Println(errors.Is(err, context.Canceled), errors.Is(err, errX))
fmt.Println(err)
```

Output:

```
true true
retry: context canceled (error terakhir: timeout ke db)
```

Tanpa error terakhir, log hanya berbunyi "context deadline exceeded", dan kamu tidak tahu dependency mana yang sebenarnya bermasalah.

---

## 5. Menghormati `Retry-After`

Server yang kelebihan beban (`503`) atau yang membatasi rate (`429`) sering memberi tahu kapan harus kembali lewat header `Retry-After`. Nilainya bisa dua bentuk (RFC 9110):

```
Retry-After: 120
Retry-After: Wed, 01 Jan 2025 10:00:30 GMT
```

`http.ParseTime` mem-parse ketiga format tanggal HTTP yang sah (RFC 1123, RFC 850, dan ANSI C asctime):

```go
fmt.Println(http.ParseTime("Wed, 01 Jan 2025 10:00:30 GMT"))
// 2025-01-01 10:00:30 +0000 UTC <nil>
```

Aturan memakainya:

- **Jika ada, `Retry-After` mengalahkan backoff hitunganmu.** Server tahu kondisinya lebih baik.
- **Jangan di-jitter ke bawah.** Datang lebih awal dari yang diminta hanya akan ditolak lagi.
- **Tetap hormati deadline.** Jika server minta 60 detik dan deadline-mu 3 detik, menyerahlah sekarang.
- **Validasi**: nilai negatif atau sampah diabaikan; tanggal yang sudah lewat berarti boleh langsung.

---

## 6. Retry amplification: jangan retry berlapis

Ini penyebab klasik outage berantai. Sebuah request melewati tiga lapisan, dan setiap lapisan me-retry 3 kali:

```
client (3×) ──► API gateway (3×) ──► service A (3×) ──► database
```

Kalau database mati, satu klik user menjadi **3 × 3 × 3 = 27** query ke database. Dengan lima lapisan, 243. Tepat saat database paling butuh istirahat, ia menerima beban berlipat puluhan kali.

Prinsip untuk mencegahnya:

1. **Retry di satu lapisan saja**, biasanya yang paling dekat dengan operasi yang gagal (yang paling tahu apakah aman di-retry) atau yang paling luar (yang memegang deadline user). Lapisan lain meneruskan error dengan cepat.
2. **Beri tanda "sudah di-retry"**. Misalnya lapisan dalam membalas dengan status atau header yang berarti "jangan retry lagi, saya sudah mencoba". gRPC punya mekanisme pushback serupa.
3. **Gunakan retry budget** (bagian 7) agar total retry dibatasi secara global.
4. **Gabungkan dengan circuit breaker** (topik berikutnya) agar saat dependency jelas mati, tidak ada retry sama sekali.

---

## 7. Retry budget

Batas per request (`MaxAttempts: 3`) tidak membatasi beban **total**. Kalau 100% request gagal, setiap request di-retry 2 kali, dan beban ke dependency naik 3×. Retry budget membatasi rasio retry terhadap trafik normal, misalnya "retry tidak boleh lebih dari 10% dari request yang sukses".

gRPC mengimplementasikannya sebagai *retry throttling* dengan token:

```
token mulai = maxTokens (mis. 10)
setiap kegagalan:  token -= 1        (minimal 0)
setiap sukses:     token += ratio    (mis. 0.1, maksimal maxTokens)
retry diizinkan hanya jika token > maxTokens / 2
```

```
token
10 ┤▀▀▀▀▀▀▄
   │       ▀▄          dependency mati: setiap kegagalan -1
 5 ┤─────────▀▄────────── ambang: di bawah ini retry dimatikan
   │           ▀▄▁▁▁▁▁▁▁▁▁▁▂▂▃▃▄▄▅▅  pulih pelan lewat sukses (+0.1)
 0 ┤
   └────────────────────────────────► waktu
```

Saat sehat, kegagalan sesekali tetap di-retry. Saat dependency benar-benar mati, setelah 5 kegagalan retry otomatis berhenti, dan hanya request pertama setiap user yang sampai ke dependency. Beban turun dari 3× ke 1×. Retry baru hidup lagi setelah cukup banyak sukses yang mengisi kembali token.

---

## 8. Implementasi generik `Retry[T]`

Dengan generics, satu helper bisa dipakai untuk semua jenis operasi:

```go
type Policy struct {
    MaxAttempts int
    Base, Max   time.Duration
    Jitter      func(time.Duration) time.Duration
    Sleep       func(ctx context.Context, d time.Duration) error // disuntikkan untuk test
}

func Retry[T any](ctx context.Context, p Policy, op func(ctx context.Context) (T, error)) (T, error)
```

Pemakaiannya:

```go
user, err := Retry(ctx, policy, func(ctx context.Context) (User, error) {
    return client.GetUser(ctx, id)
})
```

Keputusan desain yang perlu dibuat (dan kamu kerjakan di latihan):

| Pertanyaan | Jawaban di latihan |
|---|---|
| Cek ctx kapan? | sebelum **setiap** percobaan dan saat menunggu |
| Error permanen? | berhenti, kembalikan error **asli** (tanpa pembungkus) |
| Server minta jeda tertentu? | `*RetryAfterError` → pakai `After` apa adanya |
| Percobaan habis? | bungkus error terakhir dengan `%w` |
| Nilai saat gagal? | zero value `T`, jangan kembalikan hasil setengah jadi |
| Tidur setelah percobaan terakhir? | **jangan**, itu waktu yang terbuang |

Kenapa `Sleep` disuntikkan? Test retry yang benar-benar tidur itu lambat dan *flaky*. Dengan `Sleep` palsu yang hanya mencatat durasi, kamu bisa memastikan urutan jeda `[100ms, 200ms, 400ms]` dalam mikrodetik. Alternatif di Go 1.25+ adalah `testing/synctest`, yang menjalankan test di "gelembung" dengan jam virtual sehingga `time.Sleep` sungguhan selesai seketika.

---

## 9. Retry di level HTTP: `RoundTripper`

Membungkus `http.RoundTripper` membuat semua request lewat client tertentu otomatis di-retry. Tapi ada beberapa jebakan yang khas HTTP:

**Body hanya bisa dibaca sekali.** Setelah percobaan pertama, `req.Body` sudah habis. Untuk mengirim ulang, kamu butuh `req.GetBody`, fungsi yang membuat salinan body baru. `http.NewRequest` mengisinya otomatis **hanya** untuk `*bytes.Buffer`, `*bytes.Reader`, dan `*strings.Reader`:

```go
r1, _ := http.NewRequest("POST", "http://x", strings.NewReader("a"))
r2, _ := http.NewRequest("POST", "http://x", io.NopCloser(strings.NewReader("a")))
fmt.Println(r1.GetBody != nil, r2.GetBody != nil)
// true false
```

Body streaming (file upload dari `io.Pipe`, misalnya) tidak bisa di-retry. Kirim sekali saja.

**RoundTripper tidak boleh mengubah request asli.** Kontrak di dokumentasi `http.RoundTripper` menyatakannya dengan tegas. Untuk percobaan ulang, buat `req.Clone(ctx)` lalu pasang body baru.

**Body response yang dibuang wajib dibaca habis dan ditutup.** Koneksi keep-alive baru dikembalikan ke pool setelah body dibaca sampai EOF dan ditutup. Lupa menutupnya berarti setiap retry membocorkan satu koneksi, dan setelah beberapa jam client kehabisan file descriptor.

```go
io.Copy(io.Discard, resp.Body)
resp.Body.Close()
```

**Hanya method idempotent.** `GET`, `HEAD`, `OPTIONS`, `PUT`, `DELETE` boleh. `POST` dan `PATCH` hanya jika ada `Idempotency-Key`. Transport bawaan Go sendiri menerapkan aturan yang mirip: ia hanya mengirim ulang otomatis request yang idempotent (atau punya header `Idempotency-Key`/`X-Idempotency-Key`) ketika koneksi keep-alive ternyata sudah ditutup server sebelum request terkirim.

**Percobaan habis → kembalikan response terakhir apa adanya.** Pemanggil berhak melihat `503` beserta body-nya untuk logging.

---

## 10. Bug production yang sering terjadi

| Gejala | Penyebab |
|---|---|
| Pelanggan ditagih dua kali | `POST` di-retry setelah timeout tanpa idempotency key |
| Database tidak bisa pulih setelah restart | ribuan client retry serempak tanpa jitter |
| Satu dependency lambat → semua service tumbang | retry berlapis (amplification) + timeout panjang |
| Worker CPU 100%, log penuh "retrying" | backoff overflow jadi negatif, atau retry tanpa batas |
| "too many open files" setelah beberapa jam | body response yang di-retry tidak ditutup |
| Request user selesai 30 detik setelah user pergi | retry tidak memakai ctx / tidak ada deadline total |
| Retry request ke-2 mengirim body kosong | body tidak diputar ulang (`GetBody` tidak dipakai) |
| Log hanya "context deadline exceeded" | error terakhir tidak dibungkus saat ctx habis |

---

## 11. Checklist best practice

1. **Retry hanya error transient**; jika ragu, jangan.
2. **Retry hanya operasi idempotent**, atau pakai idempotency key.
3. **Exponential backoff dengan batas atas**, aman dari overflow.
4. **Selalu pakai jitter** (full jitter sebagai default).
5. **Batas percobaan + deadline total lewat ctx**. Jangan tidur jika deadline tidak cukup.
6. **Hormati `Retry-After`.**
7. **Retry di satu lapisan saja**. Pertimbangkan retry budget.
8. **Tutup body response** yang dibuang. Putar ulang body request dengan `GetBody`.
9. **Bungkus error terakhir** agar log bermakna.
10. **Suntikkan `Sleep`/clock dan sumber acak** agar logika retry bisa dites deterministik.
11. **Ukur**: jumlah retry per dependency adalah sinyal dini sebuah masalah.

---

## Ringkasan

- Retry menutupi kegagalan transient, tapi hanya aman untuk operasi idempotent dan error yang memang sementara (5xx, 429, timeout). 4xx lainnya permanen.
- Exponential backoff menunggu semakin lama; batasi dengan `max` dan waspadai overflow `time.Duration`.
- Jitter menyebarkan retry banyak client sehingga mencegah thundering herd. Full jitter adalah default yang baik.
- Gunakan dua batas: jumlah percobaan dan deadline total lewat `context`. Bungkus ctx error dan error terakhir sekaligus.
- `Retry-After` dari server mengalahkan backoff hitunganmu.
- Retry di banyak lapisan saling mengalikan beban. Retry di satu lapisan, pakai retry budget, dan gabungkan dengan circuit breaker.
- Di HTTP: putar ulang body dengan `GetBody`, jangan ubah request asli, dan tutup body response yang dibuang.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

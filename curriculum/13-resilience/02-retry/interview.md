# Interview: Retry, Backoff & Jitter

Retry terlihat sepele ("coba lagi kalau gagal"), dan justru karena itu interviewer suka menanyakannya: jawaban yang naif langsung ketahuan. Junior diharapkan tahu backoff dan bahwa 4xx tidak di-retry. Senior diharapkan membahas idempotency, jitter, deadline total, retry amplification, dan interaksinya dengan circuit breaker. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Kapan sebuah operasi aman untuk di-retry?

<details><summary>Lihat jawaban</summary>

Tiga syarat: (1) kegagalannya kemungkinan **transient** (timeout, koneksi putus, 502/503/504, 429, serialization failure), (2) operasinya **idempotent** atau dibuat idempotent dengan idempotency key, dan (3) **masih ada waktu**: deadline pemanggil belum lewat dan sistem tidak sedang kelebihan beban (retry budget masih ada, circuit breaker tertutup).

Poin penting: setelah timeout, kamu tidak tahu apakah server sudah memproses request. Karena itu idempotency adalah syarat, bukan bonus.

</details>

### Kenapa exponential backoff, bukan jeda tetap?

<details><summary>Lihat jawaban</summary>

Jeda tetap yang pendek terus membebani server yang sedang bermasalah; jeda tetap yang panjang membuat pemulihan dari gangguan singkat terasa lambat. Exponential backoff mencoba cepat di awal (gangguan singkat langsung tertutupi) lalu mundur cepat jika masalahnya berlanjut, sehingga beban dari client turun secara eksponensial. Batas atas mencegah jeda tumbuh tidak masuk akal, dan implementasinya harus aman dari overflow `time.Duration`.

</details>

### Apa itu thundering herd, dan bagaimana jitter mencegahnya?

<details><summary>Lihat jawaban</summary>

Banyak client yang gagal bersamaan (misalnya karena database restart) akan me-retry bersamaan juga jika jedanya deterministik. Setiap gelombang retry menjadi lonjakan yang bisa menjatuhkan server lagi tepat saat ia mulai pulih. Jitter mengacak jeda sehingga retry tersebar dalam rentang waktu. Full jitter (`rand[0, d]`) memberi penyebaran terlebar; equal jitter (`d/2 + rand[0, d/2]`) menjamin jeda minimal; decorrelated jitter (`min(cap, rand[base, prev×3])`) dipakai AWS SDK.

</details>

### Apa bedanya batas jumlah percobaan dan deadline total? Kenapa butuh keduanya?

<details><summary>Lihat jawaban</summary>

Batas percobaan membatasi beban per request, tapi tidak membatasi **waktu**: 5 percobaan × timeout 10 detik ditambah jeda bisa hampir semenit. Deadline total (biasanya dari `context` request masuk) memastikan semua retry berhenti saat pemanggil berhenti menunggu. Idealnya ada juga timeout per percobaan agar satu percobaan yang macet tidak menghabiskan seluruh deadline. Optimasi tambahan: jangan tidur jika sisa deadline lebih kecil dari jeda berikutnya.

</details>

### Jelaskan retry amplification.

<details><summary>Lihat jawaban</summary>

Jika setiap lapisan dalam rantai panggilan me-retry, jumlah request ke lapisan terbawah dikalikan: 3 lapisan × 3 percobaan = 27 request untuk satu aksi user. Saat dependency terbawah bermasalah, ia menerima beban berlipat puluhan kali dan tidak bisa pulih. Solusi: retry di satu lapisan saja, beri sinyal "jangan retry lagi" ke lapisan atas, pakai retry budget, dan circuit breaker.

</details>

### Apa itu retry budget?

<details><summary>Lihat jawaban</summary>

Batas global retry relatif terhadap trafik, misalnya "retry maksimal 10% dari request yang sukses". Implementasi gRPC memakai token: mulai penuh, setiap kegagalan −1, setiap sukses +ratio, dan retry hanya diizinkan selama token di atas setengah kapasitas. Saat dependency mati total, retry otomatis padam sehingga beban kembali ke 1×; saat sehat, kegagalan sesekali tetap di-retry. Batas per-request (`MaxAttempts`) tidak bisa melakukan ini karena tidak melihat kondisi global.

</details>

### Bagaimana memperlakukan header `Retry-After`?

<details><summary>Lihat jawaban</summary>

Jika ada dan valid, ia mengalahkan backoff hitungan client karena server tahu kondisinya. Nilainya detik atau HTTP-date (`http.ParseTime` menangani ketiga format). Jangan di-jitter ke bawah. Tetap hormati deadline: jika server minta 60 detik dan sisa deadline 2 detik, kembalikan error sekarang. Validasi nilai negatif atau sampah, dan tanggal yang sudah lewat berarti boleh langsung.

</details>

### Apa saja jebakan me-retry request HTTP di level `RoundTripper`?

<details><summary>Lihat jawaban</summary>

1. **Body request habis** setelah percobaan pertama; butuh `req.GetBody` untuk membuat ulang. Body streaming tanpa `GetBody` tidak bisa di-retry.
2. **Tidak boleh mengubah request asli** (kontrak `RoundTripper`); gunakan `req.Clone(ctx)`.
3. **Body response yang dibuang** harus dibaca habis dan ditutup, kalau tidak koneksi bocor.
4. **Method non-idempotent** (`POST`, `PATCH`) hanya boleh di-retry jika ada `Idempotency-Key`.
5. **Context**: jeda harus berhenti saat ctx request selesai.

</details>

### Kenapa error `context.Canceled` biasanya tidak di-retry?

<details><summary>Lihat jawaban</summary>

Karena itu bukan kegagalan dependency, melainkan pemanggil sendiri yang berhenti menunggu (user menutup halaman, request induk gagal). Me-retry pekerjaan yang hasilnya tidak ditunggu siapa pun hanya membuang sumber daya. `context.DeadlineExceeded` dari ctx **induk** juga tidak di-retry karena waktunya habis; yang di-retry adalah timeout **per percobaan** (ctx anak) yang masih menyisakan waktu di ctx induk.

</details>

---

## Tebak Output

### Soal 1

```go
d := time.Second
for range 40 {
    d *= 2
}
fmt.Println(d)
```

<details><summary>Lihat jawaban</summary>

```
-2025837h57m26.57309696s
```

`time.Duration` adalah `int64` nanodetik, maksimal sekitar 292 tahun. 1s × 2⁴⁰ jauh melewatinya sehingga overflow menjadi angka negatif (nilai pastinya tidak penting). Jeda negatif membuat timer langsung terpicu, dan loop retry menjadi busy loop. Batasi sebelum menggandakan.

</details>

### Soal 2

```go
r1, _ := http.NewRequest("POST", "http://x", strings.NewReader("a"))
r2, _ := http.NewRequest("POST", "http://x", io.NopCloser(strings.NewReader("a")))
fmt.Println(r1.GetBody != nil, r2.GetBody != nil)
```

<details><summary>Lihat jawaban</summary>

`true false`

`http.NewRequest` hanya mengisi `GetBody` (dan `ContentLength`) untuk `*bytes.Buffer`, `*bytes.Reader`, dan `*strings.Reader`. Setelah dibungkus `io.NopCloser`, tipenya tidak dikenali lagi, sehingga request itu tidak bisa diputar ulang untuk retry.

</details>

### Soal 3

```go
errX := errors.New("timeout ke db")
err := fmt.Errorf("retry: %w (error terakhir: %w)", context.Canceled, errX)
fmt.Println(errors.Is(err, context.Canceled), errors.Is(err, errX))
fmt.Println(err)
```

<details><summary>Lihat jawaban</summary>

```
true true
retry: context canceled (error terakhir: timeout ke db)
```

Sejak Go 1.20, `fmt.Errorf` dengan beberapa `%w` menghasilkan error dengan `Unwrap() []error`, dan `errors.Is` memeriksa semua cabangnya. Cocok untuk melaporkan alasan berhenti sekaligus kegagalan terakhir.

</details>

### Soal 4

```go
total := 1
for range 3 { // 3 lapisan
    total *= 3 // setiap lapisan mencoba 3 kali
}
fmt.Println(total)
```

<details><summary>Lihat jawaban</summary>

`27`

Satu request user menjadi 27 request ke dependency terbawah saat dependency itu gagal. Inilah retry amplification dalam satu baris aritmetika.

</details>

---

## Live Coding

### Tulis `Retry` generik dengan exponential backoff, full jitter, dan dukungan context.

<details><summary>Lihat jawaban</summary>

```go
func Retry[T any](ctx context.Context, attempts int, base, maxD time.Duration,
    op func(context.Context) (T, error)) (T, error) {
    var zero T
    var last error
    attempts = max(attempts, 1)
    for i := range attempts {
        if err := ctx.Err(); err != nil {
            return zero, errors.Join(err, last)
        }
        v, err := op(ctx)
        if err == nil {
            return v, nil
        }
        last = err
        if i == attempts-1 {
            break
        }
        d := base << min(i, 30) // aman dari overflow untuk base wajar
        d = min(d, maxD)
        d = time.Duration(rand.Int64N(int64(d) + 1)) // full jitter
        t := time.NewTimer(d)
        select {
        case <-ctx.Done():
            t.Stop()
            return zero, errors.Join(ctx.Err(), last)
        case <-t.C:
        }
    }
    return zero, fmt.Errorf("menyerah setelah %d percobaan: %w", attempts, last)
}
```

Yang dicari interviewer: batas percobaan, tidak tidur setelah percobaan terakhir, jitter, menunggu dengan `select` pada ctx, error terakhir tidak hilang, dan pertanyaan balik soal klasifikasi error (error mana yang permanen?). Bonus: menyebut bahwa `Sleep` dan sumber acak sebaiknya disuntikkan untuk test.

</details>

### Klien API pembayaran timeout saat `POST /charges`. Rancang retry yang aman.

<details><summary>Lihat jawaban</summary>

1. Client membuat **idempotency key** (UUID) **sekali** per niat pembayaran, sebelum percobaan pertama, dan menyimpannya bersama order.
2. Setiap percobaan (termasuk retry) mengirim header `Idempotency-Key` yang sama dan body yang sama.
3. Retry hanya untuk timeout, error jaringan, 5xx, dan 429 (dengan `Retry-After`). 4xx seperti kartu ditolak adalah permanen.
4. Exponential backoff dengan jitter, batas percobaan, dan deadline total.
5. Jika semua percobaan gagal, status order "pending verifikasi", lalu job rekonsiliasi menanyakan status ke API (`GET /charges?idempotency_key=...`) alih-alih membuat charge baru.

Kuncinya: server mengenali key yang sama dan mengembalikan hasil pertama, sehingga retry tidak pernah menagih dua kali.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Kesadaran bahwa retry bisa berbahaya.** Kalimat "retry hanya untuk operasi idempotent dan error transient" seharusnya keluar sebelum kamu menulis kode apa pun.
- **Pemahaman sistemik.** Bukan hanya satu loop, tapi efeknya ke dependency: thundering herd, amplification, budget.
- **Detail Go yang tepat:** `select` dengan `ctx.Done()`, `time.NewTimer` + `Stop`, `GetBody`, menutup body response, `%w` ganda / `errors.Join`.

**Red flag yang harus dihindari:**

- `for { if err := call(); err == nil { break } }` tanpa batas dan tanpa jeda.
- `time.Sleep` di dalam handler yang tidak menghormati ctx.
- Me-retry semua error termasuk 400/404.
- Me-retry `POST` pembayaran tanpa menyebut idempotency.
- Tidak menyebut jitter sama sekali.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari klasifikasi: "Pertama, apakah error ini transient dan operasinya idempotent?"
2. Lalu mekanisme: backoff eksponensial dengan batas, jitter, batas percobaan, deadline ctx.
3. Lalu level sistem: satu lapisan retry, budget, circuit breaker, `Retry-After`.
4. Tutup dengan observabilitas: "Saya akan mengukur jumlah retry per dependency, karena lonjakan retry adalah gejala awal masalah."

**Pertanyaan balik yang bagus:** "Di arsitektur kalian, lapisan mana yang bertanggung jawab atas retry? Apakah ada aturan agar service internal tidak me-retry berlapis?" Pertanyaan ini menunjukkan kamu memikirkan retry sebagai kebijakan sistem, bukan potongan kode.

# Deadline, Timeout & AfterFunc

Di topik sebelumnya, pembatalan selalu dipicu oleh seseorang yang memanggil `cancel()`. Di production, pemicu yang paling sering justru **waktu**: query yang tidak boleh lebih dari 2 detik, panggilan ke payment gateway yang harus selesai dalam 5 detik, request yang secara keseluruhan punya SLA 300 ms. Tanpa batas waktu, satu dependency yang lambat bisa menahan goroutine, koneksi database, dan memori sampai seluruh service ikut tumbang. Topik ini membahas cara memberi batas waktu yang benar, cara membagi "anggaran waktu" ke beberapa langkah, dan cara membuat kode yang tidak mengenal context tetap bisa dihentikan.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Memakai `context.WithTimeout` dan `WithDeadline`, dan tahu bedanya.
- **(Dasar)** Membedakan `context.DeadlineExceeded` dari `context.Canceled`, dan memeriksanya dengan `errors.Is`.
- **(Dasar)** Menulis loop dan operasi tunggu yang berhenti saat waktu habis.
- Menjelaskan kenapa deadline anak tidak pernah bisa melebihi induknya, dan apa akibatnya.
- Membagi budget waktu ke beberapa hop (database, service lain) dengan cadangan.
- Memakai `context.AfterFunc` (Go 1.21) untuk menghubungkan context dengan API yang tidak mengenal context, misalnya `net.Conn`.
- Membuat fungsi blocking menjadi cancellable tanpa membocorkan goroutine.
- Memasang timeout yang tepat di `database/sql`, `http.Client`, dan `http.Server`.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: parkir berbayar

Saat masuk parkir, kamu mendapat karcis bertuliskan **jam keluar paling lambat**. Ada dua cara menulis batas itu:

- "Keluar paling lambat **jam 14.30**" → ini **deadline**: titik waktu yang pasti.
- "Boleh parkir **2 jam** dari sekarang" → ini **timeout**: durasi, yang dihitung menjadi titik waktu saat karcis dicetak.

Kalau kamu menitipkan mobil ke valet, valet tidak bisa memegang mobil lebih lama dari karcismu. Ia boleh memakai batas yang lebih pendek ("saya cuci 30 menit"), tapi tidak bisa melewati jam keluar di karcis. Itulah aturan deadline di context: **turunan boleh lebih ketat, tidak boleh lebih longgar.**

### WithTimeout dan WithDeadline

```go
ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
defer cancel()
start := time.Now()
<-ctx.Done()
fmt.Println(ctx.Err(), time.Since(start).Round(10*time.Millisecond))
```

Output:

```
context deadline exceeded 50ms
```

`WithTimeout(parent, d)` hanyalah singkatan dari `WithDeadline(parent, time.Now().Add(d))`. Pilih yang paling alami untuk kasusmu:

- `WithTimeout`: "query ini maksimal 2 detik" (paling sering).
- `WithDeadline`: "semua harus selesai sebelum jam X", misalnya deadline yang diterima dari client.

Keduanya mengembalikan `cancel` seperti `WithCancel`, dan aturan `defer cancel()` tetap berlaku. Kalau pekerjaan selesai lebih cepat, `cancel()` menghentikan timer internal dan melepas context dari induknya.

### Dua jenis "batal"

```go
c3, cancel3 := context.WithTimeout(context.Background(), time.Hour)
cancel3()
fmt.Println(c3.Err())

c4, cancel4 := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
defer cancel4()
fmt.Println(c4.Err())
```

Output:

```
context canceled
context deadline exceeded
```

- `context.Canceled`: seseorang memanggil `cancel()` (atau induknya batal karena itu).
- `context.DeadlineExceeded`: waktunya habis.
- Deadline yang **sudah lewat** saat context dibuat langsung menghasilkan context yang sudah batal.

Di log dan metrik, keduanya punya arti berbeda. `DeadlineExceeded` biasanya berarti ada yang **lambat** (perlu diselidiki). `Canceled` biasanya berarti client pergi atau saudara di grup gagal (sering bukan masalah).

Cara memeriksanya selalu dengan `errors.Is`, karena error sering dibungkus:

```go
if errors.Is(err, context.DeadlineExceeded) {
    metrics.Timeouts.Inc()
}
```

### Deadline anak tidak bisa melebihi induk

```go
parent, pc := context.WithTimeout(context.Background(), 100*time.Millisecond)
defer pc()
child, cc := context.WithTimeout(parent, 5*time.Second) // minta 5 detik
defer cc()
pd, _ := parent.Deadline()
cd, _ := child.Deadline()
fmt.Println(pd.Equal(cd), time.Until(cd).Round(100*time.Millisecond))
```

Output:

```
true 100ms
```

Anak meminta 5 detik, tapi deadline-nya tetap milik induk: 100 ms. Ini bukan bug, ini fitur. Fungsi di lapisan bawah tidak tahu berapa sisa waktu request secara keseluruhan; dengan aturan ini mereka cukup menulis batas versi mereka sendiri, dan yang lebih ketat otomatis menang.

Sebaliknya, anak yang lebih ketat bekerja normal dan tidak memengaruhi induk:

```go
child2, cc2 := context.WithTimeout(parent, 10*time.Millisecond)
defer cc2()
<-child2.Done()
fmt.Println(child2.Err(), parent.Err())
```

Output:

```
context deadline exceeded <nil>
```

### Membaca deadline

```go
if dl, ok := ctx.Deadline(); ok {
    fmt.Println("sisa waktu:", time.Until(dl))
}
```

`ok == false` berarti context tidak punya deadline (misalnya `Background()` atau hanya `WithCancel`). Informasi ini berguna untuk memutuskan apakah layak memulai pekerjaan mahal: kalau sisa waktu tinggal 5 ms, jangan mulai query 200 ms.

### Menunggu dengan hormat

Ganti `time.Sleep` dengan `select` yang juga mendengarkan context:

```go
func tunggu(ctx context.Context, d time.Duration) error {
    t := time.NewTimer(d)
    defer t.Stop()
    select {
    case <-t.C:
        return nil
    case <-ctx.Done():
        return ctx.Err()
    }
}
```

`time.Sleep(5 * time.Second)` di dalam handler tidak bisa diinterupsi. Kalau request batal di detik pertama, goroutine tetap tidur 4 detik lagi. Pola di atas dipakai di retry dengan backoff, polling, dan rate limiter.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Deadline** | Titik waktu absolut kapan context otomatis batal. |
| **Timeout** | Durasi relatif dari sekarang. `WithTimeout(d)` = `WithDeadline(now + d)`. |
| **DeadlineExceeded** | Error context saat batal karena waktu habis. Teksnya `context deadline exceeded`. |
| **Canceled** | Error context saat batal karena `cancel()`. Teksnya `context canceled`. |
| **Budget waktu** | Sisa waktu yang dimiliki sebuah request, dibagi ke langkah-langkahnya. |
| **Hop** | Satu panggilan ke sistem lain (database, service, cache) dalam rangkaian satu request. |
| **Timer** | Objek runtime yang memicu sesuatu setelah durasi tertentu (`time.NewTimer`, `time.AfterFunc`). |
| **AfterFunc** | `context.AfterFunc(ctx, f)`: jalankan `f` di goroutine sendiri setelah ctx batal (Go 1.21). |
| **Blocking call** | Pemanggilan fungsi yang menunggu (I/O, lock, channel) dan tidak kembali sampai selesai. |
| **net.Error** | Interface error jaringan dengan method `Timeout() bool`. |
| **Tail latency** | Latency persentil tinggi (p99, p999): request paling lambat. Timeout yang tepat memotong ekor ini. |

### Cek pemahaman

**1.** Induk punya timeout 1 detik. Anak dibuat dengan `WithTimeout(induk, 10*time.Second)`. Kapan anak batal?

<details><summary>Jawaban</summary>

Paling lambat 1 detik, mengikuti induk. `Deadline()` anak mengembalikan deadline induk. Deadline anak hanya bisa lebih ketat, tidak lebih longgar.

</details>

**2.** `ctx, cancel := context.WithTimeout(bg, time.Hour); cancel()`. Apa nilai `ctx.Err()`?

<details><summary>Jawaban</summary>

`context canceled`, bukan `deadline exceeded`. Yang menentukan adalah *apa yang terjadi lebih dulu*: cancel dipanggil sebelum satu jam habis.

</details>

**3.** Kenapa `errors.Is(err, context.DeadlineExceeded)` lebih baik daripada `err == context.DeadlineExceeded`?

<details><summary>Jawaban</summary>

Library hampir selalu membungkus error, misalnya `http.Client` mengembalikan `*url.Error` dan repository menulis `fmt.Errorf("find user: %w", err)`. `==` hanya cocok dengan nilai persis, sedangkan `errors.Is` menelusuri rantai pembungkusan.

</details>

**4.** Apa masalahnya `time.Sleep(backoff)` di dalam loop retry di handler HTTP?

<details><summary>Jawaban</summary>

`time.Sleep` tidak bisa diinterupsi. Kalau client pergi atau deadline request habis, goroutine tetap tidur sampai backoff selesai, lalu mencoba lagi dengan context yang sudah batal. Ganti dengan `select` pada timer dan `ctx.Done()`.

</details>

**5.** Context mana yang tidak punya deadline: `Background()`, `WithCancel(Background())`, atau `WithTimeout(Background(), time.Second)`?

<details><summary>Jawaban</summary>

Dua yang pertama. `Deadline()` mereka mengembalikan `ok == false`. Hanya `WithTimeout`/`WithDeadline` (atau turunan dari context yang punya deadline) yang punya deadline.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa timeout itu wajib, bukan opsional

Tanpa timeout, latency dependency kamu menjadi latency kamu, dan **concurrency** kamu ikut naik. Hukum Little: jumlah request yang sedang berjalan = laju kedatangan × latency. Kalau service menerima 500 request/detik dengan latency normal 20 ms, ada sekitar 10 request yang berjalan bersamaan. Kalau database tiba-tiba lambat menjadi 10 detik, jumlah itu menjadi 5.000. Setiap request memegang goroutine, memori buffer, dan (paling parah) koneksi database dari pool yang ukurannya terbatas.

```
tanpa timeout:   dependency lambat → request menumpuk → pool habis → semua endpoint lambat
dengan timeout:  dependency lambat → request gagal cepat (504/503) → endpoint lain tetap sehat
```

Gagal cepat (*fail fast*) lebih baik daripada gagal lambat. Error yang cepat bisa di-retry, di-fallback, atau ditampilkan ke user. Request yang menggantung 60 detik tidak berguna bagi siapa pun.

---

## 2. Cara kerja di dalam: timerCtx

`WithDeadline` membuat `timerCtx`, yaitu `cancelCtx` ditambah timer (disederhanakan dari `context/context.go`, Go 1.26):

```go
type timerCtx struct {
    cancelCtx
    timer *time.Timer
    deadline time.Time
}

func WithDeadlineCause(parent Context, d time.Time, cause error) (Context, CancelFunc) {
    if cur, ok := parent.Deadline(); ok && cur.Before(d) {
        // Deadline induk sudah lebih awal: cukup WithCancel biasa.
        return WithCancel(parent)
    }
    c := &timerCtx{deadline: d}
    c.cancelCtx.propagateCancel(parent, c)
    dur := time.Until(d)
    if dur <= 0 {
        c.cancel(true, DeadlineExceeded, cause) // sudah lewat
        return c, func() { c.cancel(false, Canceled, nil) }
    }
    c.timer = time.AfterFunc(dur, func() {
        c.cancel(true, DeadlineExceeded, cause)
    })
    return c, func() { c.cancel(true, Canceled, nil) }
}
```

Tiga hal yang bisa langsung dibaca dari kode ini:

1. **Deadline anak yang lebih longgar tidak pernah dibuat.** Jika induk lebih awal, yang dikembalikan hanyalah `WithCancel(parent)`. Itu sebabnya `fmt.Println(child)` pada contoh di bagian Dasar mencetak:

   ```
   context.Background.WithDeadline(2026-12-09 15:35:01.76958 +0700 WIB m=+0.151792376 [99.601041ms]).WithCancel
   ```

   Tidak ada lapisan `WithDeadline` kedua.

2. **Satu timer per context.** `time.AfterFunc` tidak membuat goroutine sampai timer berbunyi. Saat berbunyi, callback memanggil `cancel` dengan `DeadlineExceeded`.

3. **`cancel()` menghentikan timer.** Method `cancel` milik `timerCtx` memanggil `c.timer.Stop()`. Ini salah satu alasan nyata `defer cancel()` penting: tanpa itu, timer dan context tetap hidup sampai deadline tercapai, walaupun pekerjaannya sudah selesai sejak lama. Untuk timeout 30 detik di endpoint dengan 5.000 request/detik, itu 150.000 timer dan context yang menunggu tanpa guna.

### Cause untuk timeout

`WithTimeoutCause` dan `WithDeadlineCause` (Go 1.21) memberi alasan yang lebih jelas:

```go
ctx, cancel := context.WithTimeoutCause(context.Background(), time.Millisecond, errors.New("budget habis"))
defer cancel()
<-ctx.Done()
fmt.Println(ctx.Err(), "|", context.Cause(ctx))
```

Output:

```
context deadline exceeded | budget habis
```

Perhatikan bahwa cause **hanya dipakai saat timer berbunyi**. Jika kamu memanggil `cancel()` lebih dulu, cause-nya `context.Canceled`. Cause yang baik menyebutkan *batas mana* yang terlampaui, misalnya `fmt.Errorf("timeout query laporan %v", d)`, karena di request yang rumit ada banyak timeout yang berlapis.

---

## 3. DeadlineExceeded adalah net.Error

`context.DeadlineExceeded` punya method `Timeout() bool` yang mengembalikan `true`. Ini disengaja supaya kode yang menangani timeout jaringan secara generik ikut mengenalinya:

```go
var te interface{ Timeout() bool }
fmt.Println(errors.As(context.DeadlineExceeded, &te), te.Timeout())
fmt.Println(errors.Is(context.DeadlineExceeded, os.ErrDeadlineExceeded))
```

Output:

```
true true
false
```

Ada **dua** error "deadline" yang berbeda di stdlib:

| Error | Sumber | Teks |
|---|---|---|
| `context.DeadlineExceeded` | context habis waktunya | `context deadline exceeded` |
| `os.ErrDeadlineExceeded` | deadline I/O pada `net.Conn`/`os.File` (`SetReadDeadline`) | `i/o timeout` |

Keduanya punya `Timeout() == true`, tapi `errors.Is` satu terhadap yang lain bernilai `false`. Saat mengklasifikasikan error untuk metrik, periksa keduanya, atau periksa interface `Timeout()`.

---

## 4. Budget waktu per hop

Satu request sering melewati beberapa langkah. Misalnya SLA endpoint 1 detik:

```
request masuk (budget 1000ms)
 ├─ auth service        ≤ 100ms
 ├─ query database      ≤ 300ms
 ├─ panggil pricing svc ≤ 400ms
 └─ render + kirim      sisa
```

Ada dua pendekatan, dan di sistem nyata keduanya dipakai bersamaan:

**a. Timeout per langkah.** Setiap pemanggilan punya batas sendiri, diturunkan dari context request:

```go
func (s *Service) Harga(ctx context.Context, id int64) (Harga, error) {
    ctx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
    defer cancel()
    return s.pricing.Get(ctx, id)
}
```

Karena aturan "anak tidak bisa melebihi induk", jika request hanya punya 150 ms tersisa, pricing otomatis mendapat 150 ms, bukan 400 ms.

**b. Menyisakan cadangan.** Kalau langkah terakhir (misalnya menulis ke cache dan merender response) butuh 50 ms, jangan biarkan hop sebelumnya memakan seluruh sisa waktu:

```go
func BudgetHop(ctx context.Context, cadangan time.Duration) (context.Context, context.CancelFunc, error) {
    dl, ok := ctx.Deadline()
    if !ok {
        c, cancel := context.WithCancel(ctx)
        return c, cancel, nil
    }
    if time.Until(dl) <= cadangan {
        return nil, nil, ErrBudgetHabis // jangan mulai sesuatu yang pasti gagal
    }
    c, cancel := context.WithDeadline(ctx, dl.Add(-cadangan))
    return c, cancel, nil
}
```

Kalau budget sudah habis, lebih baik **tidak memulai** hop sama sekali. Memulai query yang pasti terpotong hanya menambah beban ke database yang mungkin sedang kesulitan.

### Deadline lintas service

Context hanya hidup di dalam satu proses. Agar service berikutnya tahu sisa budget, deadline harus dikirim lewat jaringan:

- **gRPC** melakukannya otomatis: deadline context dikirim sebagai header `grpc-timeout`, dan server membuat context dengan deadline yang sama. Inilah salah satu alasan gRPC populer untuk komunikasi antar-service.
- **HTTP** tidak punya standar. Beberapa tim mengirim header sendiri (misalnya `X-Request-Timeout: 350ms`) dan server membuat `WithTimeout` dari nilai itu, dengan batas atas supaya client tidak bisa meminta waktu tak terbatas.

Kirim **durasi**, bukan timestamp absolut, karena jam antar mesin tidak pernah sinkron sempurna.

---

## 5. Menghormati ctx di loop dan I/O

### Loop CPU-bound

Loop yang tidak pernah menunggu tidak akan melihat `ctx.Done()` kecuali kamu memeriksanya:

```go
for i, row := range rows {
    if i%1000 == 0 { // cek berkala, bukan setiap iterasi
        if err := ctx.Err(); err != nil {
            return err
        }
    }
    proses(row)
}
```

`ctx.Err()` murah (load atomic), tapi bukan gratis. Memeriksa setiap 1.000 iterasi biasanya cukup responsif.

### Loop dengan channel

Setiap operasi channel yang bisa memblokir harus berada di `select` bersama `ctx.Done()`:

```go
for {
    select {
    case <-ctx.Done():
        return ctx.Err()
    case job, ok := <-jobs:
        if !ok {
            return nil
        }
        if err := handle(ctx, job); err != nil {
            return err
        }
    }
}
```

### Retry dengan backoff

```go
for attempt := 0; ; attempt++ {
    err := call(ctx)
    if err == nil || attempt == maxAttempt || ctx.Err() != nil {
        return err
    }
    backoff := time.Duration(1<<attempt) * 100 * time.Millisecond
    t := time.NewTimer(backoff)
    select {
    case <-ctx.Done():
        t.Stop()
        return ctx.Err()
    case <-t.C:
    }
}
```

Catatan soal `time.After`: di Go 1.23+, timer yang sudah tidak direferensikan bisa di-GC walaupun belum berbunyi atau belum di-`Stop`, sehingga `time.After` di dalam loop tidak lagi menimbun memori seperti di versi lama. Tetap saja `NewTimer` + `Stop` lebih eksplisit dan melepas timer lebih awal.

### Testing kode berbasis waktu

Kode dengan timeout sulit di-test dengan jam sungguhan: test jadi lambat dan flaky. Sejak Go 1.25, `testing/synctest` menjalankan test di dalam "bubble" dengan jam palsu. Waktu hanya maju ketika semua goroutine di bubble sedang menunggu, sehingga durasi bisa diukur **persis**:

```go
func TestTidur(t *testing.T) {
    synctest.Test(t, func(t *testing.T) {
        ctx, cancel := context.WithTimeout(context.Background(), time.Second)
        defer cancel()
        mulai := time.Now()
        err := Tidur(ctx, time.Hour)
        // time.Since(mulai) == 1s tepat, dan test selesai seketika
    })
}
```

Test soal `Tidur` di latihan memakai teknik ini.

---

## 6. context.AfterFunc (Go 1.21)

`AfterFunc(ctx, f)` menjadwalkan `f` untuk dijalankan **di goroutine sendiri** setelah `ctx` batal. Ia mengembalikan `stop` untuk membatalkan penjadwalan.

```go
c5, cancel5 := context.WithCancel(context.Background())
done := make(chan struct{})
stop := context.AfterFunc(c5, func() { fmt.Println("AfterFunc jalan:", c5.Err()); close(done) })
cancel5()
<-done
fmt.Println("stop setelah jalan:", stop())

c6, cancel6 := context.WithCancel(context.Background())
stop6 := context.AfterFunc(c6, func() { fmt.Println("tidak boleh tercetak") })
fmt.Println("stop sebelum batal:", stop6(), stop6())
cancel6()
```

Output:

```
AfterFunc jalan: context canceled
stop setelah jalan: false
stop sebelum batal: true false
```

Kontrak `stop()`:

- `true`: penjadwalan berhasil dihentikan, `f` **tidak akan** jalan.
- `false`: `f` sudah dimulai (ctx sudah batal), atau sudah pernah di-stop. `stop` **tidak menunggu** `f` selesai. Kalau perlu tahu, koordinasikan sendiri (misalnya dengan channel).
- Jika ctx sudah batal saat `AfterFunc` dipanggil, `f` langsung dijalankan di goroutine baru.

### Kenapa ini penting: tanpa goroutine penunggu

Sebelum Go 1.21, untuk bereaksi pada pembatalan kamu harus menulis:

```go
go func() {
    select {
    case <-ctx.Done():
        conn.SetReadDeadline(time.Now())
    case <-selesai:
    }
}()
```

Itu satu goroutine per operasi yang menunggu, walaupun context hampir tidak pernah batal. `AfterFunc` pada context bawaan hanya mendaftarkan callback di map `children` milik context (mirip turunan), tanpa goroutine, sampai benar-benar batal.

### Menjembatani API tanpa context: net.Conn

`net.Conn.Read` tidak menerima context, tapi mendukung deadline. `AfterFunc` menghubungkan keduanya. Pola ini diambil dari contoh di dokumentasi resmi package `context`:

```go
func BacaDenganContext(ctx context.Context, conn net.Conn, buf []byte) (int, error) {
    selesai := make(chan struct{})
    stop := context.AfterFunc(ctx, func() {
        conn.SetReadDeadline(time.Now()) // bangunkan Read yang sedang menunggu
        close(selesai)
    })
    n, err := conn.Read(buf)
    if !stop() {
        // callback sudah (atau sedang) jalan: tunggu dia selesai,
        // lalu kembalikan deadline supaya conn bisa dipakai lagi
        <-selesai
        conn.SetReadDeadline(time.Time{})
        return n, ctx.Err()
    }
    return n, err
}
```

```
Read menunggu ─────────────────┐
ctx batal → AfterFunc jalan    │
   SetReadDeadline(now) ───────┤→ Read kembali dengan i/o timeout
                               │
stop() == false → tunggu callback selesai → reset deadline → return ctx.Err()
```

Dua detail yang sering salah:

1. **Tunggu callback selesai.** Kalau kamu langsung me-reset deadline setelah `stop()` mengembalikan `false`, callback yang masih berjalan bisa memasang deadline *setelah* reset-mu, dan pembacaan berikutnya gagal misterius.
2. **Kembalikan `ctx.Err()`**, bukan `i/o timeout` dari koneksi. Pemanggil peduli bahwa *context* yang batal.

### Pola lain dengan AfterFunc

- **Membangunkan `sync.Cond`.** `Cond.Wait` tidak mengenal context. `AfterFunc(ctx, func(){ mu.Lock(); cond.Broadcast(); mu.Unlock() })` membangunkan penunggu saat batal.
- **Menutup resource.** `stop := context.AfterFunc(ctx, func(){ listener.Close() })` membuat `Accept` berhenti saat context server batal.

---

## 7. Membuat fungsi blocking menjadi cancellable

Kadang kamu memanggil fungsi yang sama sekali tidak bisa diinterupsi: library lama, CGo, perhitungan berat. Satu-satunya yang bisa kamu lakukan adalah **berhenti menunggu**:

```go
func Cancellable[T any](ctx context.Context, fn func() (T, error)) (T, error) {
    type hasil struct {
        v   T
        err error
    }
    ch := make(chan hasil, 1) // buffer 1: WAJIB
    go func() {
        v, err := fn()
        ch <- hasil{v, err}
    }()
    select {
    case h := <-ch:
        return h.v, h.err
    case <-ctx.Done():
        var zero T
        return zero, ctx.Err()
    }
}
```

Dua kejujuran tentang pola ini:

- **Buffer 1 itu wajib.** Tanpa buffer, saat pemanggil sudah pergi karena timeout, goroutine macet selamanya di `ch <-`: goroutine leak. Dengan buffer, ia menaruh hasil dan keluar, lalu channel di-GC.
- **`fn` tetap berjalan sampai selesai.** Pola ini hanya membebaskan *pemanggil*. CPU, memori, dan koneksi yang dipakai `fn` tetap terpakai. Kalau `fn` sering lambat, kamu bisa menumpuk ribuan goroutine "yatim" yang masih bekerja. Batasi dengan semaphore, atau lebih baik, cari versi API yang menerima context.

---

## 8. Timeout di database/sql

Semua method `database/sql` punya versi `...Context`: `QueryContext`, `QueryRowContext`, `ExecContext`, `BeginTx`, `PingContext`, `Conn`. Selalu pakai yang itu.

Contoh dengan driver `modernc.org/sqlite`, query rekursif tanpa akhir dengan batas 100 ms:

```go
ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
defer cancel()
start := time.Now()
var n int64
err = db.QueryRowContext(ctx,
    `WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c) SELECT count(*) FROM c`).Scan(&n)
fmt.Println(err)
fmt.Println(errors.Is(err, context.DeadlineExceeded), time.Since(start).Round(100*time.Millisecond))
```

Output:

```
context deadline exceeded
true 100ms
```

Apa yang terjadi di dalam saat context batal bergantung driver: SQLite menginterupsi eksekusi, driver PostgreSQL seperti pgx mengirim *cancel request* ke server, sebagian driver lain menutup koneksinya. Yang penting dari sisi kamu:

- **Context berlaku sampai rows selesai dibaca.** `rows.Next()` setelah context batal akan berhenti dan `rows.Err()` berisi error context. Jangan `defer cancel()` di fungsi yang mengembalikan `*sql.Rows` ke pemanggil (bug "cancel terlalu awal" di topik sebelumnya).
- **Transaksi:** `db.BeginTx(ctx, nil)` mengikat transaksi ke ctx. Jika ctx batal sebelum `Commit`, transaksi di-rollback oleh `database/sql`.
- **Menunggu koneksi juga ikut timeout.** Kalau pool penuh (`SetMaxOpenConns`), `QueryContext` menunggu koneksi kosong, dan menunggu itu pun dibatasi ctx. Tanpa ctx, request bisa menunggu pool selamanya.
- **Timeout di server database** (misalnya `statement_timeout` di PostgreSQL) adalah lapisan pertahanan kedua yang bagus, untuk query dari klien yang lupa memasang ctx.

---

## 9. Timeout di HTTP

### Sisi client

Ada tiga lapis, dan ketiganya saling melengkapi:

```go
client := &http.Client{
    Timeout: 10 * time.Second, // batas atas SELURUH request, termasuk membaca body
    Transport: &http.Transport{
        DialContext:           (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
        TLSHandshakeTimeout:   2 * time.Second,
        ResponseHeaderTimeout: 5 * time.Second,
        IdleConnTimeout:       90 * time.Second,
    },
}

req, _ := http.NewRequestWithContext(ctx, "GET", url, nil) // batas per request
```

Error yang dihasilkan sedikit berbeda (output asli, port disamarkan):

```
// http.Client{Timeout: 50ms}
Get "http://127.0.0.1:PORT": context deadline exceeded (Client.Timeout exceeded while awaiting headers)

// request dengan ctx WithTimeout 50ms
Get "http://127.0.0.1:PORT": context deadline exceeded
```

Untuk keduanya `errors.Is(err, context.DeadlineExceeded)` bernilai `true`.

**Jangan pernah memakai `http.DefaultClient` untuk memanggil service eksternal di production:** `Timeout`-nya nol, artinya tidak terbatas. Satu server yang menerima koneksi lalu diam saja akan menahan goroutine-mu selamanya, kecuali kamu selalu memberi ctx ber-deadline.

### Body juga dihitung

Context request berlaku sampai body selesai dibaca. Bug klasik:

```go
func ambil(ctx context.Context, url string) (io.ReadCloser, error) {
    ctx, cancel := context.WithTimeout(ctx, time.Second)
    defer cancel() // dipanggil saat return...
    req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
    resp, err := http.DefaultClient.Do(req)
    if err != nil {
        return nil, err
    }
    return resp.Body, nil // ...sehingga body yang dikembalikan sudah "mati"
}
```

Pemanggil mendapat `context canceled` saat membaca body. Baca body sampai habis di dalam fungsi yang memegang `cancel`, atau kembalikan `cancel` bersama body.

### Sisi server

```go
srv := &http.Server{
    ReadHeaderTimeout: 5 * time.Second,  // lindungi dari Slowloris
    ReadTimeout:       10 * time.Second, // membaca seluruh request
    WriteTimeout:      15 * time.Second, // menulis response
    IdleTimeout:       60 * time.Second, // koneksi keep-alive yang diam
    Handler:           http.TimeoutHandler(mux, 10*time.Second, "timeout"),
}
```

Hal penting yang sering disalahpahami: **`WriteTimeout` tidak membatalkan `r.Context()`.** Ia hanya membuat penulisan ke koneksi gagal setelah batas waktu, sementara handler tetap berjalan. Untuk membatasi kerja handler, gunakan `http.TimeoutHandler` (yang membungkus `r.Context()` dengan `WithTimeout` dan membalas 503 jika lewat), atau `context.WithTimeout` di middleware sendiri.

---

## 10. Bug production yang nyata

**1. Timeout yang lebih panjang di lapisan bawah.** Gateway punya timeout 3 detik, service A memanggil service B dengan timeout 5 detik, B memanggil database dengan timeout 10 detik. Saat database lambat, gateway sudah menyerah di detik ke-3, tapi A dan B masih bekerja 7 detik lagi untuk hasil yang tidak akan pernah diterima. Aturan: timeout lapisan dalam harus **lebih pendek** dari lapisan luar, dan deadline sebaiknya dipropagasi lintas service.

**2. Retry yang melipatgandakan beban.** Client dengan timeout 1 detik dan 3 retry, di depan service yang lambat karena overload. Setiap timeout menambah request baru, sehingga service yang sedang kesulitan menerima 4× beban. Retry harus menghormati budget total (ctx yang sama untuk semua percobaan), memakai backoff dengan jitter, dan idealnya dibatasi *retry budget*.

**3. `http.DefaultClient` tanpa timeout** di integrasi pihak ketiga. Saat vendor bermasalah, goroutine menumpuk tanpa batas sampai OOM.

**4. Context dari `time.AfterFunc` yang tidak pernah berhenti.** Membuat `WithTimeout(ctx, 30*time.Second)` di hot path tanpa `cancel()`: ratusan ribu timer aktif. Terlihat di profil heap sebagai `context.WithDeadlineCause` dan `time.newTimer`.

**5. Menganggap timeout berarti "gagal".** Timeout pada operasi tulis (INSERT, transfer saldo, panggilan payment) berarti **tidak diketahui**: operasinya mungkin sudah berhasil di sisi server, hanya responsnya yang tidak sampai. Retry buta bisa menyebabkan transaksi ganda. Gunakan idempotency key.

---

## 11. Checklist best practice

1. **Setiap panggilan ke luar proses punya batas waktu**, entah dari ctx request atau `WithTimeout` lokal.
2. **`defer cancel()`** tepat setelah `WithTimeout`/`WithDeadline`, untuk menghentikan timer lebih awal.
3. **Timeout lapisan dalam lebih pendek dari lapisan luar.** Biarkan aturan "anak tidak melebihi induk" bekerja untukmu.
4. **Cek sisa budget sebelum memulai kerja mahal**, dan jangan memulai hop yang pasti gagal.
5. **Bedakan `DeadlineExceeded` dan `Canceled`** di log dan metrik, dengan `errors.Is`.
6. **Ganti `time.Sleep` dengan `select` pada timer dan `ctx.Done()`.**
7. **Untuk API tanpa context, pakai `context.AfterFunc`**, dan tunggu callback selesai sebelum me-reset state.
8. **Pola "berhenti menunggu" butuh channel ber-buffer**, dan ingat bahwa kerja di belakangnya tetap jalan.
9. **Jangan pakai `http.DefaultClient`** untuk dependency eksternal. Atur `http.Server` timeouts dan pakai `TimeoutHandler`.
10. **Test kode berbasis waktu dengan `testing/synctest`**, bukan `time.Sleep` di test.

---

## Ringkasan

- `WithTimeout(d)` adalah `WithDeadline(now + d)`. Keduanya membuat `timerCtx`: `cancelCtx` + satu timer.
- Deadline anak tidak pernah lebih longgar dari induk. Jika diminta, yang dibuat hanyalah `WithCancel`.
- `DeadlineExceeded` berarti waktu habis, `Canceled` berarti ada yang memanggil cancel. Periksa dengan `errors.Is`. `DeadlineExceeded` juga memenuhi `Timeout() bool`, tapi berbeda dari `os.ErrDeadlineExceeded`.
- Budget waktu dibagi per hop. Sisakan cadangan, dan jangan mulai kerja yang pasti terpotong. gRPC mempropagasi deadline otomatis, HTTP tidak.
- `context.AfterFunc` menjalankan callback saat batal tanpa goroutine penunggu. Gunakan untuk menjembatani `net.Conn`, `sync.Cond`, dan resource lain.
- Fungsi blocking tanpa context hanya bisa "ditinggalkan", tidak dihentikan. Channel hasil harus ber-buffer agar goroutine tidak bocor.
- Di `database/sql` pakai method `...Context`. Di HTTP client, atur `Timeout` dan ctx per request. Di server, `WriteTimeout` tidak membatalkan context handler.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

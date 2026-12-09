# Interview: Pola: Pipeline, Fan-in/out, Worker Pool, Semaphore

Di interview Go, pola concurrency biasanya muncul sebagai **live coding**: "ambil data 100 URL secara paralel, maksimal 10 bersamaan", "buat worker pool", "gabungkan beberapa channel". Interviewer jarang peduli kamu hafal nama pola. Yang diperhatikan adalah apakah setiap goroutine punya jalan keluar, siapa yang menutup channel, bagaimana error dan pembatalan ditangani, dan apakah kamu memikirkan downstream. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa itu pipeline di Go, dan bagaimana membuatnya aman dari goroutine leak?

<details><summary>Lihat jawaban</summary>

Pipeline adalah rangkaian tahap yang dihubungkan channel. Setiap tahap adalah goroutine yang menerima dari channel input, mengolah, lalu mengirim ke channel output miliknya, dan menutup output itu saat input habis (`defer close(out)`).

Supaya aman dari leak, setiap operasi yang bisa memblok harus bisa dibatalkan:

```go
select {
case out <- v:
case <-ctx.Done():
    return
}
```

Pemakai pipeline memanggil `defer cancel()`. Tanpa ini, jika pemakai berhenti membaca di tengah jalan (`break`, error, timeout), semua tahap di hulu terblok selamanya di `out <- v`.

</details>

### Jelaskan fan-out dan fan-in.

<details><summary>Lihat jawaban</summary>

- **Fan-out**: beberapa goroutine membaca dari satu channel input untuk membagi pekerjaan. Channel aman untuk banyak pembaca, dan setiap nilai diterima tepat oleh satu pembaca.
- **Fan-in**: menggabungkan banyak channel ke satu output. Implementasi umum: satu goroutine penerus per input, dan satu goroutine penutup yang menunggu semua penerus (`wg.Wait()`) lalu `close(out)`.

Poin penting: di fan-in ada banyak pengirim ke `out`, jadi tidak ada penerus yang boleh menutup `out`. Hanya penutup setelah `wg.Wait()` yang boleh.

</details>

### Worker pool atau goroutine-per-tugas dengan semaphore? Kapan memilih yang mana?

<details><summary>Lihat jawaban</summary>

- **Worker pool** (N goroutine tetap membaca channel `jobs`): cocok untuk aliran job yang tak berujung (consumer antrian), atau saat setiap worker butuh state mahal yang dipakai ulang (koneksi, buffer, client).
- **Goroutine per tugas + semaphore**: cocok untuk daftar tugas yang sudah diketahui (slice). Kodenya lebih ringkas, dan urutan hasil mudah dijaga dengan `out[i]`.

Detail yang membedakan kandidat: di versi semaphore, izin harus diambil **sebelum** `go`. Kalau di dalam goroutine, loop membuat semua goroutine sekaligus (bisa jutaan), dan yang dibatasi hanya pekerjaannya, bukan memorinya.

Di production, `errgroup.Group` dengan `SetLimit(n)` mengemas versi semaphore ditambah error dan context.

</details>

### Bagaimana menentukan ukuran worker pool?

<details><summary>Lihat jawaban</summary>

- **CPU-bound**: `runtime.GOMAXPROCS(0)`. Di atas itu tidak menambah throughput.
- **I/O-bound**: ditentukan oleh **kapasitas sistem yang dipanggil**: ukuran connection pool DB, batas concurrency atau rate limit API pihak ketiga, hasil load test. Bukan jumlah CPU-mu.

Jawaban senior: jadikan konfigurasi, mulai dari angka konservatif, pantau latensi dan error downstream (429/503/timeout), dan naikkan berdasarkan data. Sebutkan juga Little's Law: concurrency yang dibutuhkan ≈ throughput × latensi. Contohnya, 200 request/detik × 50ms = 10 bersamaan.

</details>

### Bagaimana membuat semaphore di Go?

<details><summary>Lihat jawaban</summary>

Buffered channel berkapasitas N:

```go
sem := make(chan struct{}, N)
sem <- struct{}{}        // acquire: blok jika N pemegang sudah aktif
defer func() { <-sem }() // release
```

Versi yang bisa dibatalkan: `select { case sem <- struct{}{}: case <-ctx.Done(): return ctx.Err() }`. Non-blocking: `select` dengan `default`.

Alternatif: `golang.org/x/sync/semaphore.Weighted` (izin berbobot, misalnya membatasi total memori, bukan jumlah tugas) dan `errgroup.SetLimit`.

</details>

### Bagaimana menjaga urutan hasil saat memproses paralel?

<details><summary>Lihat jawaban</summary>

1. **Tulis ke index**: alokasikan `out := make([]R, len(items))`, dan goroutine ke-i menulis `out[i]`. Tanpa lock karena index berbeda. Ini paling sederhana jika semua hasil ditunggu.
2. **Bawa index bersama hasil**, lalu urutkan di akhir.
3. **Reorder buffer** untuk streaming: simpan hasil yang datang lebih cepat di map, lalu keluarkan begitu giliran `next` tersedia. Waspadai head-of-line blocking: item lambat membuat buffer menumpuk. Batasi dengan jendela.

</details>

### Apa itu backpressure, dan apa pilihanmu ketika consumer lebih lambat dari producer?

<details><summary>Lihat jawaban</summary>

Backpressure adalah mekanisme di mana hilir yang lambat membuat hulu melambat. Channel unbuffered atau buffer kecil memberikannya secara alami: producer memblok.

Pilihan ketika producer tidak boleh memblok lama:

- **Blok dengan batas waktu**: `select` dengan `ctx.Done()`.
- **Tolak** (load shedding): `select` dengan `default`, kembalikan 503/429. Lebih baik gagal cepat daripada latensi meledak.
- **Buang data** (lama atau baru): cocok untuk telemetri.
- **Batasi laju**: `rate.Limiter`.
- **Batch**: kurangi overhead per item.

Red flag: "tambah buffer jadi 100.000". Itu hanya menunda masalah, menaikkan latensi dan memori, dan job hilang saat restart.

</details>

### Kamu memanggil API eksternal untuk 50 item secara paralel. Satu panggilan gagal. Apa yang seharusnya terjadi?

<details><summary>Lihat jawaban</summary>

Tergantung kebutuhan bisnis, tapi untuk "semua atau tidak sama sekali":

1. Simpan **error pertama** (bukan error terakhir, yang biasanya `context canceled`).
2. **Batalkan context** bersama, sehingga panggilan yang sedang berjalan berhenti (asalkan HTTP client memakai `NewRequestWithContext`).
3. **Jangan mulai** panggilan baru.
4. **Tunggu** semua goroutine selesai sebelum return, supaya tidak ada yang bocor atau menulis ke hasil setelah fungsi return.

Untuk "sebisanya" (partial results): kumpulkan error per item (`errors.Join`), dan jangan batalkan yang lain.

`errgroup.WithContext` mengimplementasikan versi pertama: `Wait` mengembalikan error pertama yang bukan nil, dan context dibatalkan saat itu.

</details>

### Apa beda membatasi concurrency dan membatasi rate?

<details><summary>Lihat jawaban</summary>

- **Concurrency limit** (semaphore): paling banyak N request **sedang berjalan** pada satu waktu. Melindungi resource yang terpakai selama request (koneksi, thread di server lawan).
- **Rate limit** (`x/time/rate`, token bucket): paling banyak R request **per detik**. Melindungi kuota.

Keduanya berbeda: dengan concurrency 10 dan latensi 10ms, kamu bisa menembak 1.000 request/detik. API pihak ketiga sering punya keduanya, jadi pakai keduanya: `limiter.Wait(ctx)` lalu ambil izin semaphore.

</details>

### Kapan pipeline justru lebih lambat daripada loop biasa?

<details><summary>Lihat jawaban</summary>

Ketika pekerjaan per item sangat kecil. Setiap perpindahan item antar tahap adalah operasi channel (puluhan sampai ~100 ns, plus kemungkinan context switch). Jika tiap tahap hanya `v * 2`, overhead channel mendominasi dan satu loop biasa jauh lebih cepat.

Solusinya: gabungkan tahap-tahap kecil, kirim **batch** (`chan []T`), atau paralelkan hanya bagian yang mahal (I/O, parsing, kompresi).

</details>

---

## Tebak Output

### Soal 1

```go
func main() {
    jobs := make(chan int, 10)
    var wg sync.WaitGroup
    for range 3 {
        wg.Go(func() {
            for j := range jobs {
                _ = j
            }
        })
    }
    for j := range 5 {
        jobs <- j
    }
    wg.Wait()
    fmt.Println("selesai")
}
```

<details><summary>Lihat jawaban</summary>

```
fatal error: all goroutines are asleep - deadlock!
```

`jobs` tidak pernah ditutup, jadi ketiga worker menunggu selamanya di `range jobs`, dan `wg.Wait()` tidak pernah selesai. Perbaikan: `close(jobs)` setelah loop pengiriman.

</details>

### Soal 2

```go
func main() {
    sem := make(chan struct{}, 0)
    var wg sync.WaitGroup
    for i := range 3 {
        wg.Go(func() {
            sem <- struct{}{}
            defer func() { <-sem }()
            fmt.Println("kerja", i)
        })
    }
    wg.Wait()
}
```

<details><summary>Lihat jawaban</summary>

```
fatal error: all goroutines are asleep - deadlock!
```

Tanpa satu pun `kerja` tercetak. Semaphore berkapasitas 0 adalah channel unbuffered: `sem <- struct{}{}` menunggu penerima, dan penerimanya hanya ada di `defer` goroutine yang sedang menunggu itu sendiri. Kapasitas semaphore harus ≥ 1. Ini bug nyata ketika N diambil dari konfigurasi yang kosong. Validasi dengan `max(n, 1)`.

</details>

### Soal 3

```go
func main() {
    out := make(chan int)
    var wg sync.WaitGroup
    for i := range 3 {
        wg.Go(func() {
            defer close(out)
            out <- i
        })
    }
    sum := 0
    for v := range out {
        sum += v
    }
    wg.Wait()
    fmt.Println(sum)
}
```

<details><summary>Lihat jawaban</summary>

```
panic: send on closed channel
```

Worker pertama yang selesai menutup `out`. `range` di `main` berhenti, dan worker lain yang masih mencoba `out <- i` panic. Di fan-in dengan banyak pengirim, penutupan harus dilakukan satu goroutine terpisah setelah `wg.Wait()`.

</details>

### Soal 4

```go
func main() {
    fmt.Println("sebelum:", runtime.NumGoroutine())
    for v := range kuadrat(angka(1000)) { // angka & kuadrat: generator/tahap tanpa ctx
        if v > 10 {
            break
        }
    }
    time.Sleep(10 * time.Millisecond)
    fmt.Println("sesudah:", runtime.NumGoroutine())
}
```

<details><summary>Lihat jawaban</summary>

```
sebelum: 1
sesudah: 3
```

Dua goroutine (tahap `angka` dan `kuadrat`) terblok selamanya di pengiriman, karena tidak ada lagi yang membaca. Perbaikan: tahap menerima `ctx` dan `select` pada `ctx.Done()`, pemakai memanggil `defer cancel()`.

</details>

---

## Live Coding

### Ambil isi N URL secara paralel, maksimal `limit` bersamaan. Kembalikan hasil sesuai urutan input. Error pertama membatalkan sisanya.

<details><summary>Lihat jawaban</summary>

Versi dengan `errgroup` (yang biasanya diharapkan di production):

```go
func FetchAll(ctx context.Context, client *http.Client, urls []string, limit int) ([][]byte, error) {
    g, ctx := errgroup.WithContext(ctx)
    g.SetLimit(max(limit, 1))
    out := make([][]byte, len(urls))
    for i, u := range urls {
        g.Go(func() error {
            req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
            if err != nil {
                return err
            }
            resp, err := client.Do(req)
            if err != nil {
                return fmt.Errorf("GET %s: %w", u, err)
            }
            defer resp.Body.Close()
            if resp.StatusCode != http.StatusOK {
                return fmt.Errorf("GET %s: status %d", u, resp.StatusCode)
            }
            out[i], err = io.ReadAll(io.LimitReader(resp.Body, 10<<20))
            return err
        })
    }
    if err := g.Wait(); err != nil {
        return nil, err
    }
    return out, nil
}
```

Yang dicari interviewer:

- Batas concurrency (`SetLimit`, atau semaphore manual jika diminta tanpa library).
- `NewRequestWithContext` supaya pembatalan benar-benar menghentikan request.
- Hasil ke `out[i]`: urutan terjaga, tanpa lock.
- `resp.Body.Close()`, cek status code, dan `LimitReader` (jangan percaya ukuran response).
- `Wait` sebelum memakai hasil. Error pertama dikembalikan.
- Bonus: menyebut retry dengan backoff untuk error sementara, dan rate limiter jika API punya kuota per detik.

Kalau diminta tanpa errgroup, tulis versi semaphore + `sync.Once` + `context.WithCancel` seperti materi bagian 5.

</details>

### Implementasikan worker pool yang bisa di-shutdown dengan rapi: job yang sudah diterima tetap diselesaikan, job baru ditolak.

<details><summary>Lihat jawaban</summary>

```go
var ErrClosed = errors.New("pool ditutup")

type Pool struct {
    jobs   chan func()
    wg     sync.WaitGroup
    mu     sync.RWMutex
    closed bool
}

func NewPool(workers, queue int) *Pool {
    p := &Pool{jobs: make(chan func(), queue)}
    for range workers {
        p.wg.Go(func() {
            for job := range p.jobs {
                job()
            }
        })
    }
    return p
}

// Submit menolak jika pool ditutup atau antrian penuh (backpressure eksplisit).
func (p *Pool) Submit(job func()) error {
    p.mu.RLock()
    defer p.mu.RUnlock()
    if p.closed {
        return ErrClosed
    }
    select {
    case p.jobs <- job:
        return nil
    default:
        return errors.New("antrian penuh")
    }
}

// Shutdown berhenti menerima job, lalu menunggu semua job yang sudah diterima selesai.
func (p *Pool) Shutdown(ctx context.Context) error {
    p.mu.Lock()
    if !p.closed {
        p.closed = true
        close(p.jobs) // pemilik channel = Pool; ditutup sekali, di bawah lock
    }
    p.mu.Unlock()

    done := make(chan struct{})
    go func() { p.wg.Wait(); close(done) }()
    select {
    case <-done:
        return nil
    case <-ctx.Done():
        return ctx.Err()
    }
}
```

Poin yang dicari:

- `Submit` dan `close(p.jobs)` tidak boleh balapan, karena kirim ke channel tertutup itu panic. `RWMutex` membuat banyak `Submit` bisa berjalan paralel, sementara `Shutdown` eksklusif.
- Kirim di `Submit` non-blocking, jadi aman dilakukan sambil memegang read lock.
- Worker keluar dengan sendirinya setelah `jobs` ditutup dan kosong. Job yang sudah diterima tetap diproses.
- `Shutdown` punya batas waktu lewat `ctx`, mirip `http.Server.Shutdown`.
- Bonus: menyebut panic di dalam job akan membunuh worker (dan seluruh proses). Pertimbangkan `recover` per job di lapisan ini, sambil mencatat panic-nya.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Jalan keluar untuk setiap goroutine.** Setelah menulis kode, telusuri dengan suara keras: "kalau konsumen berhenti, goroutine ini keluar lewat `ctx.Done()`; kalau input habis, keluar lewat `range`."
- **Kepemilikan channel yang jelas.** Sebutkan siapa yang menutup setiap channel, dan kenapa hanya dia.
- **Batas.** Setiap fan-out dari input luar harus dibatasi, dan kamu bisa menjelaskan dari mana angka batasnya.
- **Error dan pembatalan.** Error pertama, `cancel()`, tunggu semua, baru return.
- **Tahu kapan memakai library.** "Di production saya pakai `errgroup.SetLimit`, tapi ini cara kerjanya di dalam..." adalah jawaban ideal.

**Red flag yang harus dihindari:**

- `go fetch(url)` dalam loop tanpa batas dan tanpa menunggu.
- Worker yang menutup channel hasil bersama.
- Semaphore yang diambil di dalam goroutine untuk jutaan item.
- `time.Sleep` untuk "menunggu worker selesai".
- Mengembalikan `context canceled` sebagai error, padahal penyebab aslinya hilang.
- Buffer channel raksasa sebagai solusi "lonjakan traffic".

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari kebutuhan: berapa item, sumbernya dari mana, downstream sanggup berapa, perlu urutan atau tidak, apa yang terjadi saat error.
2. Pilih pola dan sebutkan alasannya: worker pool vs semaphore.
3. Tulis kodenya dengan `ctx` sejak baris pertama, bukan ditambahkan belakangan.
4. Telusuri skenario gagal: satu item error, klien putus, downstream lambat.
5. Tutup dengan observability: metrik panjang antrian, jumlah goroutine, latensi per item, dan error downstream.

**Pertanyaan balik yang bagus:** "Untuk job background di sistem kalian, apakah antriannya in-memory atau di broker seperti Kafka/SQS? Bagaimana menangani job yang sedang berjalan saat deploy?"

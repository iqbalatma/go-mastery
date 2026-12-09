# Pola: Pipeline, Fan-in/out, Worker Pool, Semaphore

Kamu sudah tahu goroutine dan channel. Masalahnya, menyusun keduanya menjadi kode production yang benar itu tidak mudah: pipeline yang meninggalkan goroutine menggantung ketika pembacanya berhenti, "worker pool" yang ternyata menjalankan 10.000 request ke API pihak ketiga sekaligus sampai kena rate limit, atau hasil paralel yang urutannya acak padahal frontend mengharapkan urutan tertentu. Topik ini mengumpulkan pola-pola baku yang dipakai komunitas Go untuk masalah-masalah tersebut, lengkap dengan cara menghentikannya dengan rapi.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menulis generator dan tahap pipeline yang menutup channel output-nya dengan benar.
- **(Dasar)** Membuat worker pool sederhana dengan channel `jobs` dan `WaitGroup`.
- **(Dasar)** Membatasi jumlah pekerjaan bersamaan dengan semaphore dari buffered channel.
- Membuat pipeline yang bisa dibatalkan dengan `context` tanpa goroutine leak.
- Menerapkan fan-out dan fan-in, dan memilih di antara worker pool vs goroutine-per-tugas + semaphore.
- Memanggil API eksternal dengan bounded parallelism, error-first cancellation, dan urutan hasil terjaga.
- Menjelaskan backpressure dan memilih antara memblok, menolak, atau membatasi laju.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: jalur produksi pabrik

Bayangkan pabrik roti:

- **Pipeline**: adonan → oven → potong → kemas. Setiap stasiun mengerjakan satu tahap, lalu menyerahkan hasilnya ke stasiun berikutnya lewat ban berjalan. Semua stasiun bekerja **bersamaan** pada roti yang berbeda.
- **Fan-out**: stasiun oven lambat, jadi dipasang **tiga oven** yang mengambil dari ban berjalan yang sama.
- **Fan-in**: hasil tiga oven itu **digabung** lagi ke satu ban berjalan menuju stasiun potong.
- **Worker pool**: jumlah oven tetap (3), tidak peduli seberapa banyak adonan yang datang.
- **Semaphore**: ruang pendingin hanya muat 5 loyang. Siapa pun yang mau masuk harus mengambil kartu izin. Kartu habis, ya menunggu.
- **Backpressure**: kalau stasiun kemas macet, ban berjalan penuh, dan stasiun sebelumnya **otomatis melambat** karena tidak bisa menaruh hasil.

Di Go: stasiun = goroutine, ban berjalan = channel.

### Generator: fungsi yang mengembalikan channel

```go
func angka(n int) <-chan int {
    out := make(chan int)
    go func() {
        defer close(out) // generator memiliki out: dia yang menutup
        for i := 1; i <= n; i++ {
            out <- i
        }
    }()
    return out
}
```

Polanya selalu sama:

1. Buat channel output.
2. Jalankan goroutine yang mengirim ke sana dan **menutupnya** setelah selesai (`defer close`).
3. Kembalikan channel sebagai `<-chan T` (hanya-terima), supaya pemanggil tidak bisa menulis atau menutupnya.

### Tahap pipeline: terima, olah, kirim

```go
func kuadrat(in <-chan int) <-chan int {
    out := make(chan int)
    go func() {
        defer close(out)
        for v := range in { // berhenti saat in ditutup
            out <- v * v
        }
    }()
    return out
}

for v := range kuadrat(angka(5)) {
    fmt.Print(v, " ")
}
```

Output:

```
1 4 9 16 25
```

Penutupan "mengalir" dari hulu ke hilir: `angka` menutup channel-nya → `range` di `kuadrat` selesai → `kuadrat` menutup channel-nya → `range` di `main` selesai. Tidak ada yang perlu menghitung berapa nilai yang akan datang.

### Jebakan: pembaca berhenti di tengah jalan

```go
fmt.Println("goroutine sebelum:", runtime.NumGoroutine())
for v := range kuadrat(angka(1000)) {
    if v > 10 {
        break // berhenti di tengah jalan
    }
}
time.Sleep(10 * time.Millisecond)
fmt.Println("goroutine sesudah break:", runtime.NumGoroutine())
```

Output:

```
goroutine sebelum: 1
goroutine sesudah break: 3
```

Setelah `break`, tidak ada lagi yang membaca dari `kuadrat`. Goroutine `kuadrat` terblok selamanya di `out <- v * v`, dan goroutine `angka` terblok di `out <- i`. Dua goroutine bocor. Di server yang menjalankan pipeline ini per request, kebocoran ini menumpuk sampai OOM. Solusinya, memberi setiap tahap cara untuk **berhenti**, dibahas di Pendalaman bagian 2 dan dilatih di Soal 1.

### Worker pool: jumlah pekerja tetap

```go
jobs := make(chan int)
hasil := make(chan string)
var wg sync.WaitGroup
for w := 1; w <= 3; w++ { // 3 worker
    wg.Go(func() {
        for j := range jobs {
            time.Sleep(100 * time.Millisecond) // pura-pura kerja
            hasil <- fmt.Sprintf("worker %d: job %d", w, j)
        }
    })
}
go func() { // pengirim job
    for j := 1; j <= 9; j++ {
        jobs <- j
    }
    close(jobs) // tidak ada job lagi → worker keluar dari range
}()
go func() { // penutup hasil: setelah SEMUA worker selesai
    wg.Wait()
    close(hasil)
}()

start := time.Now()
n := 0
for range hasil {
    n++
}
fmt.Println(n, "job selesai dalam", time.Since(start).Round(10*time.Millisecond))
```

Output:

```
9 job selesai dalam 310ms
```

9 job × 100ms dengan 3 worker = 3 gelombang ≈ 300ms. Berapa pun job yang datang, hanya ada 3 goroutine yang bekerja. Perhatikan tiga peran yang jelas: **pengirim** menutup `jobs`, **worker** membaca `jobs` dengan `range`, dan **penutup** menutup `hasil` setelah `wg.Wait()`.

### Semaphore: kartu izin dari buffered channel

Kadang kamu tidak butuh worker tetap, hanya **batas** berapa yang boleh jalan bersamaan:

```go
func panggilAPI(id int) { time.Sleep(50 * time.Millisecond) }

sem := make(chan struct{}, 3) // maksimal 3 bersamaan
var wg sync.WaitGroup
start := time.Now()
for id := range 10 {
    wg.Go(func() {
        sem <- struct{}{}        // ambil izin (blok jika sudah ada 3 pemegang)
        defer func() { <-sem }() // kembalikan izin
        panggilAPI(id)
    })
}
wg.Wait()
fmt.Println("durasi:", time.Since(start).Round(10*time.Millisecond))
```

Output:

```
durasi: 210ms
```

10 panggilan, 3 bersamaan, 50ms per panggilan = 4 gelombang ≈ 200ms. Buffered channel berkapasitas N bekerja sebagai **N kartu izin**: mengirim = mengambil kartu, menerima = mengembalikan kartu. Saat buffer penuh, pengirim berikutnya menunggu.

### Kapan pola-pola ini dipakai di aplikasi web?

| Kebutuhan | Pola |
|---|---|
| Import CSV 1 juta baris: parse → validasi → simpan ke DB | Pipeline |
| Kirim 5.000 email notifikasi tanpa membanjiri SMTP server | Worker pool / semaphore |
| Ambil data 50 produk dari API pihak ketiga yang dibatasi 10 request bersamaan | Semaphore + urutan hasil |
| Gabungkan event dari beberapa sumber (Kafka partition, websocket) | Fan-in |
| Resize gambar upload memakai semua core | Fan-out ke `GOMAXPROCS` worker |

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Generator** | Fungsi yang mengembalikan channel dan mengisinya dari goroutine sendiri. |
| **Pipeline** | Rangkaian tahap yang dihubungkan channel; output satu tahap adalah input tahap berikutnya. |
| **Stage / tahap** | Satu goroutine (atau sekelompok) yang menerima, mengolah, dan mengirim. |
| **Fan-out** | Membagi pekerjaan dari satu sumber ke banyak goroutine. |
| **Fan-in** | Menggabungkan output banyak goroutine/channel ke satu channel. |
| **Worker pool** | Sejumlah tetap goroutine yang mengambil pekerjaan dari satu channel. |
| **Semaphore** | Penghitung izin untuk membatasi jumlah pekerjaan yang berjalan bersamaan. |
| **Bounded parallelism** | Paralel, tapi dengan batas atas jumlah yang bersamaan. |
| **Backpressure** | Hulu melambat atau ditolak karena hilir belum sanggup menerima. |
| **Cancellation** | Menghentikan pekerjaan yang sedang berjalan, di Go lewat `context.Context`. |
| **Goroutine leak** | Goroutine yang terblok selamanya karena tidak ada lagi yang membaca/menulis channel-nya. |
| **Rate limit** | Batas jumlah request per satuan waktu (berbeda dengan batas jumlah bersamaan). |

### Cek pemahaman

**1.** Di pola generator, kenapa tipe kembaliannya `<-chan int`, bukan `chan int`?

<details><summary>Jawaban</summary>

Supaya pemanggil hanya bisa **menerima**. Compiler menolak jika pemanggil mencoba mengirim atau menutup channel itu. Kepemilikan (dan tanggung jawab menutup) tetap ada di generator.

</details>

**2.** Di contoh worker pool, apa yang terjadi kalau `close(jobs)` dilupakan?

<details><summary>Jawaban</summary>

Worker tidak pernah keluar dari `for j := range jobs`, sehingga `wg.Wait()` tidak pernah selesai, `hasil` tidak pernah ditutup, dan loop `for range hasil` di `main` menunggu selamanya. Karena semua goroutine terblok, program mati dengan `all goroutines are asleep - deadlock!`.

</details>

**3.** Kenapa `close(hasil)` dilakukan di goroutine terpisah setelah `wg.Wait()`, bukan oleh masing-masing worker?

<details><summary>Jawaban</summary>

Ada 3 pengirim ke `hasil`. Worker yang selesai duluan tidak tahu apakah worker lain masih mengirim. Kalau ia menutup `hasil`, worker lain akan panic `send on closed channel`. Hanya setelah semua worker selesai (`wg.Wait()`), channel aman ditutup.

</details>

**4.** Semaphore `make(chan struct{}, 5)`: apa artinya angka 5, dan apa yang terjadi pada goroutine ke-6?

<details><summary>Jawaban</summary>

5 adalah jumlah izin: paling banyak 5 goroutine boleh berada di antara "ambil izin" dan "kembalikan izin" pada saat yang sama. Goroutine ke-6 memblok di `sem <- struct{}{}` sampai salah satu dari 5 pemegang mengembalikan izin.

</details>

**5.** Kenapa pipeline yang pembacanya `break` di tengah jalan menyebabkan goroutine leak?

<details><summary>Jawaban</summary>

Tahap-tahap di hulu masih mencoba mengirim ke channel yang tidak lagi dibaca siapa pun, sehingga terblok selamanya di `out <- v`. Mereka butuh sinyal berhenti, biasanya `ctx.Done()` di dalam `select` bersama pengiriman.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Aturan emas semua pola: kepemilikan dan jalan keluar

Sebelum masuk ke pola, pegang dua pertanyaan untuk **setiap** goroutine yang kamu tulis:

1. **Siapa pemilik setiap channel?** Pemilik membuat, menulis, dan menutup. Yang lain hanya membaca (`<-chan T`).
2. **Bagaimana goroutine ini berhenti?** Harus ada jalan keluar untuk *setiap* operasi yang bisa memblok: input habis (channel ditutup), atau dibatalkan (`ctx.Done()`).

Hampir semua bug di pola concurrency adalah pelanggaran salah satu dari dua aturan ini: dua pihak menutup channel yang sama (panic), atau goroutine tanpa jalan keluar (leak).

---

## 2. Pipeline yang bisa dibatalkan

Tahap pipeline punya **dua** titik yang bisa memblok: menerima dari `in` dan mengirim ke `out`. Keduanya harus bisa dibatalkan.

```go
func kali(ctx context.Context, in <-chan int, k int) <-chan int {
    out := make(chan int)
    go func() {
        defer close(out)
        for {
            select {
            case v, ok := <-in:
                if !ok {
                    return // hulu selesai
                }
                select {
                case out <- v * k:
                case <-ctx.Done():
                    return // hilir tidak membaca lagi
                }
            case <-ctx.Done():
                return // dibatalkan saat menunggu hulu
            }
        }
    }()
    return out
}
```

Kenapa `select` di dalam `select`? Pengiriman `out <- v * k` bisa memblok selamanya jika hilir sudah berhenti membaca. Itulah kebocoran dari contoh Dasar. Bentuk `for v := range in { out <- f(v) }` hanya benar jika **hilir dijamin membaca sampai habis**.

Pemakai pipeline:

```go
ctx, cancel := context.WithCancel(ctx)
defer cancel() // apa pun yang terjadi, semua tahap berhenti saat fungsi ini selesai

for v := range kali(ctx, angka(ctx, 1), 10) { // angka versi ber-ctx: deret tanpa henti (Soal 1)
    if v > 50 {
        break // aman: defer cancel() menghentikan semua tahap
    }
}
```

Alur penghentian:

```
              cancel()
                 │
  ┌──────────────┼───────────────────┐
  ▼              ▼                   ▼
angka         kali                 (pembaca sudah break)
select:       select:
  out<-i  ✗     out<-v*k ✗
  Done()  ✓     Done()   ✓
  return        return
  close(out)    close(out)
```

Sebelum ada `context` (Go 1.7), pola ini memakai channel `done chan struct{}` yang ditutup untuk broadcast. Mekanismenya identik: `ctx.Done()` adalah channel yang ditutup saat context dibatalkan. Kamu masih akan menemukan `done` di kode lama dan di artikel "Go Concurrency Patterns: Pipelines" di blog Go.

### Seberapa granular tahap pipeline?

Setiap tahap = satu goroutine + satu channel. Satu operasi channel antar goroutine memakan puluhan sampai sekitar 100 ns (topik Channel bagian 2). Kalau pekerjaan per item hanya beberapa nanodetik (`v * k`), overhead channel jauh lebih besar dari pekerjaannya, dan pipeline lebih lambat daripada satu loop biasa. Pipeline berguna saat setiap tahap melakukan pekerjaan yang berarti (I/O, parsing, kompresi), atau saat tahap-tahap punya karakter berbeda (tahap I/O bisa diparalelkan terpisah dari tahap CPU). Untuk pekerjaan kecil, kirim **batch** (`chan []T`), bukan item tunggal.

---

## 3. Fan-out dan fan-in

### Fan-out

Beberapa goroutine membaca dari **channel yang sama**. Channel sudah aman untuk banyak pembaca: setiap nilai diterima tepat oleh satu pembaca.

```go
for range workers {
    go func() {
        for v := range in { // banyak goroutine, satu channel
            ...
        }
    }()
}
```

### Fan-in (merge)

Satu goroutine penerus per input, ditambah goroutine penutup:

```go
func gabung(ctx context.Context, chs ...<-chan int) <-chan int {
    out := make(chan int)
    var wg sync.WaitGroup
    for _, ch := range chs {
        wg.Go(func() {
            for v := range ch {
                select {
                case out <- v:
                case <-ctx.Done():
                    return
                }
            }
        })
    }
    go func() {
        wg.Wait()
        close(out) // ditutup sekali, setelah semua penerus selesai
    }()
    return out
}
```

```
 ch1 ──► [penerus 1] ──┐
 ch2 ──► [penerus 2] ──┼──► out ──► konsumen
 ch3 ──► [penerus 3] ──┘
                         ▲
          [penutup: wg.Wait(); close(out)]
```

Ada satu kekurangan di versi ini: `for v := range ch` memblok di **penerimaan** tanpa memeriksa `ctx`. Jika sebuah input tidak pernah ditutup dan tidak pernah mengirim, penerusnya tidak pernah keluar walaupun `ctx` dibatalkan. Soal 2 meminta versi yang juga bisa berhenti dalam kasus itu, dengan `select` pada penerimaan, seperti tahap `kali` di bagian 2.

Untuk tepat 2 input, versi satu goroutine dengan trik channel nil (topik Channel bagian 5) lebih hemat. Untuk N input yang tidak diketahui, versi goroutine-per-input di atas lebih sederhana.

---

## 4. Worker pool vs goroutine-per-tugas + semaphore

Dua cara membatasi concurrency:

**A. Worker pool**: N goroutine tetap, membaca dari channel `jobs`.

```go
jobs := make(chan Job)
for range n {
    wg.Go(func() {
        for j := range jobs {
            proses(j)
        }
    })
}
```

**B. Goroutine per tugas + semaphore**: satu goroutine per tugas, tapi hanya N yang boleh bekerja.

```go
sem := make(chan struct{}, n)
for _, j := range jobs {
    sem <- struct{}{} // ambil izin SEBELUM membuat goroutine
    wg.Go(func() {
        defer func() { <-sem }()
        proses(j)
    })
}
```

| | Worker pool | Goroutine + semaphore |
|---|---|---|
| Jumlah goroutine | Tetap N | Paling banyak N (jika izin diambil sebelum `go`) |
| Cocok untuk | Aliran job tak berujung (consumer antrian), state per worker (koneksi, buffer) | Daftar tugas yang sudah diketahui (slice) |
| Kode | Lebih banyak (channel jobs, penutup) | Lebih ringkas |
| Urutan hasil | Perlu index atau reorder | Mudah: tulis ke `out[i]` |

Perhatikan posisi `sem <- struct{}{}` di versi B: **sebelum** `go`. Jika diletakkan di dalam goroutine, loop langsung membuat semua goroutine sekaligus (misalnya 1 juta), dan masing-masing menunggu izin. Pekerjaannya tetap dibatasi, tapi memorinya tidak.

Di Go modern, `errgroup.Group` dengan `SetLimit(n)` (paket `golang.org/x/sync/errgroup`) mengemas versi B ditambah penanganan error dan context. Topik berikutnya membahasnya. Di topik ini kita membangunnya dari dasar supaya kamu paham apa yang terjadi di dalamnya.

### Berapa N?

- **CPU-bound**: `runtime.GOMAXPROCS(0)`. Lebih dari itu tidak menambah kecepatan (topik Scheduler).
- **I/O-bound ke sistem lain**: ditentukan oleh **kapasitas sistem lain itu**, bukan oleh CPU-mu. Ukuran pool koneksi DB, batas concurrency API pihak ketiga, atau hasil load test. Mulai dari angka kecil (5–20), ukur, lalu naikkan.
- Jadikan konfigurasi, dan pantau metriknya (antrian, latensi, error 429/503 dari downstream).

---

## 5. Bounded parallelism untuk API eksternal

Skenario nyata: endpoint `GET /cart` harus mengambil harga terbaru 50 produk dari pricing service. Pricing service mengizinkan paling banyak 10 request bersamaan dari klienmu, dan endpoint harus gagal cepat jika satu harga gagal diambil.

Persyaratan yang harus dipenuhi:

1. **Paling banyak N** request bersamaan.
2. **Urutan hasil** sesuai urutan input.
3. **Error pertama membatalkan sisanya**: request yang sedang berjalan dibatalkan lewat `ctx`, dan request baru tidak dimulai.
4. **Pembatalan dari luar** (klien menutup koneksi, timeout handler) menghentikan semuanya.
5. **Tidak ada goroutine yang tersisa** setelah fungsi return.

```go
func AmbilHarga(ctx context.Context, ids []int, limit int,
    fetch func(context.Context, int) (int, error)) ([]int, error) {

    ctx, cancel := context.WithCancel(ctx)
    defer cancel()

    out := make([]int, len(ids))       // (2) tulis ke index sendiri
    sem := make(chan struct{}, max(limit, 1)) // (1)
    var (
        wg       sync.WaitGroup
        once     sync.Once
        firstErr error
    )

loop:
    for i, id := range ids {
        select {
        case sem <- struct{}{}:        // tunggu izin...
        case <-ctx.Done():             // ...atau berhenti jika sudah dibatalkan (3)(4)
            break loop
        }
        wg.Go(func() {
            defer func() { <-sem }()
            v, err := fetch(ctx, id)
            if err != nil {
                once.Do(func() { firstErr = err; cancel() }) // (3) hanya error PERTAMA
                return
            }
            out[i] = v
        })
    }
    wg.Wait()                          // (5)

    if firstErr != nil {
        return nil, firstErr
    }
    if err := ctx.Err(); err != nil {  // (4) dibatalkan dari luar
        return nil, err
    }
    return out, nil
}
```

Detail yang sering salah:

- **Error pertama, bukan `context.Canceled`.** Setelah `cancel()`, fetch lain akan gagal dengan `context.Canceled`. Kalau kamu mengembalikan error terakhir, pemanggil melihat "context canceled" dan tidak tahu penyebab aslinya. `sync.Once` memastikan hanya error pertama yang disimpan. Alternatif modern: `context.WithCancelCause` + `context.Cause(ctx)`.
- **Ada sedikit jendela balapan**: `select` bisa memilih `sem <- struct{}{}` walaupun `ctx` baru saja dibatalkan (pilihan acak jika keduanya siap). Fetch yang dimulai saat itu menerima `ctx` yang sudah batal dan seharusnya langsung return. Kalau ingin ketat, periksa `ctx.Err()` lagi setelah mendapat izin.
- **`fetch` harus menghormati `ctx`.** Membatalkan context hanya berguna jika HTTP client-nya memakai `http.NewRequestWithContext(ctx, ...)`.
- **Retry dan rate limit** adalah lapisan terpisah. Semaphore membatasi **jumlah bersamaan**. Untuk membatasi **request per detik**, gunakan `golang.org/x/time/rate` (`limiter.Wait(ctx)` sebelum fetch). Banyak API pihak ketiga punya keduanya.

Soal 5 di latihan memintamu mengimplementasikan fungsi ini, dan test-nya memeriksa setiap persyaratan dengan jam palsu `testing/synctest`.

---

## 6. Menjaga urutan hasil

Tiga teknik, dari yang paling sederhana:

**A. Tulis ke index** (jika jumlah item diketahui): `out[i] = f(items[i])`. Tanpa lock, karena setiap goroutine menulis ke index berbeda. Kekurangannya, hasil baru tersedia setelah **semua** selesai.

**B. Kirim `(index, hasil)` lalu urutkan** di akhir. Berguna jika hasil dikumpulkan dari channel.

**C. Reorder buffer untuk streaming**: hasil dikirim ke hilir **sesegera mungkin**, tapi tetap berurutan.

```go
type hasil struct {
    idx int
    val string
}

out := make(chan string)
go func() {
    defer close(out)
    tunda := map[int]string{} // hasil yang datang lebih cepat dari gilirannya
    next := 0
    for r := range selesai {  // selesai: chan hasil dari para worker
        tunda[r.idx] = r.val
        for v, ok := tunda[next]; ok; v, ok = tunda[next] {
            out <- v
            delete(tunda, next)
            next++
        }
    }
}()
```

Dengan 3 worker dan durasi acak per item, output tetap:

```
aa bb cc dd ee ff
```

Waspadai *head-of-line blocking*: jika item 0 sangat lambat, item 1..N yang sudah selesai menumpuk di `tunda`, dan memorinya bisa tumbuh tanpa batas. Di production, batasi dengan "jendela": jangan kirim job ke-`next+W` sebelum `next` maju.

---

## 7. Backpressure: apa yang terjadi ketika hilir lebih lambat?

Channel unbuffered (atau buffered berukuran kecil) memberi backpressure **gratis**: producer otomatis memblok saat consumer belum siap. Itu sering kali perilaku yang benar. Pertanyaannya, apa yang harus dilakukan ketika producer **tidak boleh** memblok terlalu lama, misalnya HTTP handler yang menaruh job ke antrian background?

| Strategi | Cara | Kapan |
|---|---|---|
| **Blok** | `jobs <- j` | Producer internal yang boleh melambat (pipeline batch) |
| **Blok dengan batas waktu** | `select { case jobs <- j: case <-ctx.Done(): }` | Request handler: tunggu sebentar, lalu gagal dengan timeout |
| **Tolak (load shedding)** | `select { case jobs <- j: default: return ErrBusy }` | Lebih baik menolak cepat (HTTP 503/429) daripada antrian dan latensi meledak |
| **Buang yang lama/baru** | Ring buffer, atau `default` yang mengganti item | Metrik/telemetri, di mana data terbaru lebih penting |
| **Batasi laju** | `rate.Limiter` sebelum mengirim | Downstream punya kuota per detik |
| **Batch** | Kumpulkan beberapa item lalu kirim sekaligus | Overhead per item mahal (insert DB, network call) |

**Jebakan production:** antrian in-memory yang sangat besar (`make(chan Job, 100000)`) untuk "menyerap lonjakan". Saat consumer lambat, antrian penuh perlahan, latensi job naik ke menit-an, memori membengkak, dan saat pod di-restart semua job di buffer hilang. Antrian yang perlu bertahan dari restart harus di luar proses (Redis, SQS, Kafka, tabel DB). Buffer channel sebaiknya kecil dan disertai keputusan eksplisit untuk kasus penuh.

---

## 8. Pola-pola lain yang perlu dikenal

- **Or-done**: membungkus pembacaan dari channel asing dengan `ctx.Done()`, supaya tahap berikutnya bisa memakai `range` sederhana.
- **Tee**: menduplikasi setiap nilai ke dua channel output (hati-hati: tahap paling lambat menentukan kecepatan keduanya).
- **Bridge**: meratakan `<-chan <-chan T` menjadi `<-chan T`.
- **Heartbeat**: goroutine panjang mengirim sinyal "masih hidup" berkala, supaya supervisor bisa me-restart yang macet.
- **Singleflight** (`golang.org/x/sync/singleflight`): banyak request untuk key yang sama hanya memicu satu pemanggilan downstream, dan hasilnya dibagi. Sangat berguna untuk cache miss di bawah beban tinggi.
- **Pub/sub dalam proses**: satu broker, banyak channel subscriber, dengan kebijakan untuk subscriber lambat (lihat Live Coding di interview topik Channel).

---

## 9. Jebakan production

| Gejala | Penyebab | Solusi |
|---|---|---|
| `NumGoroutine` naik per request | Tahap pipeline terblok di `out <-` setelah pembaca berhenti | `select` dengan `ctx.Done()` pada setiap kirim; `defer cancel()` di pemakai |
| Downstream kena 10.000 request sekaligus, 429/timeout | `go fetch(id)` per item tanpa batas | Semaphore / worker pool, N dari kapasitas downstream |
| Memori melonjak walau concurrency dibatasi | Semaphore diambil **di dalam** goroutine; jutaan goroutine menunggu izin | Ambil izin sebelum `go`, atau worker pool |
| `panic: send on closed channel` di fan-in | Setiap worker menutup channel hasil | Satu goroutine penutup setelah `wg.Wait()` |
| Error yang dilaporkan "context canceled" | Mengembalikan error terakhir, bukan yang pertama | `sync.Once` / `WithCancelCause` |
| Endpoint tetap lambat setelah klien putus | `fetch` tidak memakai `ctx` | `http.NewRequestWithContext`, `db.QueryContext` |
| Hasil acak urutannya | Mengumpulkan dari channel dengan `append` | Tulis ke `out[i]` atau reorder buffer |
| Pipeline lebih lambat dari loop biasa | Tahap terlalu kecil, overhead channel dominan | Gabungkan tahap atau kirim batch |
| Job hilang saat deploy | Antrian besar di buffered channel | Antrian persisten di luar proses, buffer kecil, graceful shutdown |

---

## 10. Checklist best practice

1. Setiap goroutine: **siapa pemilik channel-nya** dan **bagaimana ia berhenti**.
2. Setiap kirim/terima yang bisa lama berada di `select` bersama `ctx.Done()`.
3. Pemakai pipeline memanggil `defer cancel()`.
4. Fan-in dengan banyak pengirim: **satu penutup** setelah `wg.Wait()`.
5. Batasi concurrency untuk setiap fan-out yang jumlahnya ditentukan input. Ambil izin **sebelum** `go`.
6. N untuk I/O ditentukan oleh **downstream**, bukan jumlah CPU. Jadikan konfigurasi.
7. Simpan **error pertama**, batalkan sisanya, tunggu semua goroutine sebelum return.
8. Jaga urutan dengan index, bukan dengan berharap.
9. Putuskan secara eksplisit apa yang terjadi saat antrian penuh: blok, tolak, atau buang.
10. Untuk kode production, pertimbangkan `errgroup` (`SetLimit`) dan `x/time/rate` daripada menulis ulang semuanya, setelah kamu paham cara kerjanya.

---

## Ringkasan

- **Generator** dan **tahap pipeline**: buat channel, isi dari goroutine, `defer close`, kembalikan `<-chan T`. Penutupan mengalir dari hulu ke hilir.
- Pipeline yang aman memiliki **jalan keluar** di setiap operasi blocking: `select` dengan `ctx.Done()`, dan pemakai memanggil `defer cancel()`.
- **Fan-out**: banyak pembaca dari satu channel. **Fan-in**: satu penerus per input + satu penutup setelah `wg.Wait()`.
- **Worker pool** (N goroutine tetap) cocok untuk aliran job tak berujung. **Goroutine + semaphore** (izin diambil sebelum `go`) cocok untuk daftar tugas yang diketahui.
- **Bounded parallelism** ke API eksternal: semaphore, hasil ke `out[i]`, error pertama membatalkan sisanya, tunggu semua sebelum return.
- **Urutan hasil**: index, sort di akhir, atau reorder buffer (waspadai head-of-line blocking).
- **Backpressure**: channel kecil memblok producer secara alami. Saat producer tidak boleh menunggu, tolak (`select default`), beri batas waktu, atau batasi laju.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

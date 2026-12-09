# sync: Mutex, RWMutex, Once, Cond, Pool & atomic

Channel bagus untuk koordinasi, tapi sebagian besar state bersama di aplikasi web (cache in-memory, counter metrik, konfigurasi yang di-reload, connection registry) lebih sederhana dan lebih cepat dilindungi dengan paket `sync` dan `sync/atomic`. Topik ini membahas setiap alatnya: kapan dipakai, bagaimana cara kerjanya, dan jebakan yang sering muncul di production, mulai dari mutex yang tidak sengaja di-copy sampai `RWMutex` yang membuat deadlock.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan apa itu data race dan melindungi data bersama dengan `sync.Mutex`.
- **(Dasar)** Memakai `sync.WaitGroup`, `sync.Once`, dan counter `atomic.Int64` dengan benar.
- **(Dasar)** Menjalankan race detector dan membaca laporannya.
- Menjelaskan mode normal dan starvation pada `Mutex`, dan kapan `RWMutex` menang atau kalah.
- Memakai `sync.OnceFunc`/`OnceValue`/`OnceValues` untuk inisialisasi lazy.
- Menjelaskan `sync.Cond` dan kenapa jarang dipakai.
- Memakai `sync.Pool` untuk buffer dengan benar, dan memahami kenapa isinya hilang saat GC.
- Memilih antara `map` + `Mutex`, `sync.Map`, dan copy-on-write dengan `atomic.Pointer`.
- Menulis loop compare-and-swap, dan menghindari penyalinan lock (`go vet` copylocks).

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: kamar pas di toko baju

Sebuah toko punya satu **kamar pas**. Kalau dua orang masuk bersamaan, hasilnya kacau. Solusinya sederhana: ada **kunci** di pintu. Siapa yang memegang kunci boleh masuk, yang lain antre di luar. Begitu selesai, kunci dikembalikan dan orang berikutnya masuk.

`sync.Mutex` (*mutual exclusion*) adalah kunci itu. Bagian kode di antara `Lock()` dan `Unlock()` disebut **critical section**: hanya satu goroutine yang boleh berada di sana pada satu waktu.

### Data race: kenapa `counter++` tidak aman

```go
counter := 0
var wg sync.WaitGroup
for range 1000 {
    wg.Go(func() {
        counter++ // baca, tambah, tulis: tiga langkah, tidak atomik
    })
}
wg.Wait()
fmt.Println("counter:", counter)
```

Tiga kali dijalankan:

```
counter: 970
counter: 971
counter: 965
```

Seharusnya 1000. `counter++` sebenarnya tiga langkah: **baca** nilai, **tambah** satu, **tulis** kembali. Dua goroutine bisa membaca nilai yang sama (misalnya 500), sama-sama menambah jadi 501, lalu sama-sama menulis 501. Satu penambahan hilang.

Ini disebut **data race**: dua goroutine mengakses memori yang sama secara bersamaan, minimal satu menulis, tanpa sinkronisasi. Hasilnya tidak bisa diprediksi, dan menurut memory model Go, program dengan data race bisa berperilaku *apa saja*.

### Race detector

Go punya alat bawaan untuk menemukannya: tambahkan `-race`.

```bash
go run -race main.go
go test -race ./...
```

Output untuk program di atas (dipotong):

```
==================
WARNING: DATA RACE
Read at 0x00c000012158 by goroutine 9:
  main.main.func1()
      .../main.go:13 +0x2c

Previous write at 0x00c000012158 by goroutine 7:
  main.main.func1()
      .../main.go:13 +0x3c
```

Laporan ini menunjukkan **dua akses yang bertabrakan**: siapa membaca, siapa menulis sebelumnya, di baris berapa. Race detector hanya menemukan race yang **benar-benar terjadi** saat program berjalan, jadi test-mu harus menjalankan jalur kode yang concurrent. Jalankan `-race` di CI untuk semua test.

### Memperbaiki dengan Mutex

```go
var (
    mu      sync.Mutex
    counter int
)
for range 1000 {
    wg.Go(func() {
        mu.Lock()
        counter++
        mu.Unlock()
    })
}
```

Sekarang hasilnya selalu `1000`, dan race detector diam. Pola yang paling umum adalah menaruh mutex **di dalam struct** bersama data yang dilindunginya:

```go
type Cache struct {
    mu   sync.Mutex        // melindungi field di bawahnya
    data map[string]string
}

func (c *Cache) Get(k string) (string, bool) {
    c.mu.Lock()
    defer c.mu.Unlock() // defer: tetap terbuka walau ada return di tengah atau panic
    v, ok := c.data[k]
    return v, ok
}
```

Tiga kebiasaan yang perlu langsung kamu pakai:

1. **Receiver pointer** (`func (c *Cache)`). Struct berisi mutex tidak boleh di-copy, karena salinannya punya kunci sendiri yang tidak melindungi apa-apa.
2. **`defer mu.Unlock()`** tepat setelah `Lock()`, kecuali ada alasan kuat untuk membuka lebih awal.
3. **Zero value Mutex siap pakai.** Tidak perlu `sync.NewMutex()` (memang tidak ada).

### Mengulang WaitGroup

`sync.WaitGroup` menunggu sekumpulan goroutine selesai (dibahas di topik Scheduler):

```go
var wg sync.WaitGroup
for _, u := range users {
    wg.Go(func() { kirimEmail(u) }) // Go 1.25+
}
wg.Wait()
```

Pada kode sebelum Go 1.25: `wg.Add(1)` **sebelum** `go`, dan `defer wg.Done()` di dalam goroutine.

### sync.Once: jalankan tepat sekali

```go
var (
    once sync.Once
    db   *sql.DB
)

func getDB() *sql.DB {
    once.Do(func() {
        db = connect() // hanya dijalankan pada panggilan PERTAMA, walau dipanggil dari 100 goroutine
    })
    return db
}
```

Semua pemanggil `once.Do` menunggu sampai fungsi pertama selesai, jadi tidak ada yang melihat `db` setengah jadi. Sejak Go 1.21 ada versi yang lebih ringkas:

```go
var getDB = sync.OnceValue(func() *sql.DB { return connect() })

db := getDB() // pemanggilan pertama menjalankan connect, berikutnya mengembalikan hasil yang sama
```

### Counter atomik

Untuk counter sederhana, ada yang lebih ringan dari mutex:

```go
var hits atomic.Int64 // paket sync/atomic, zero value = 0

hits.Add(1)           // aman dari banyak goroutine
fmt.Println(hits.Load())
```

Operasi atomik dikerjakan langsung oleh CPU sebagai satu instruksi yang tidak bisa disela. Cocok untuk satu angka. Begitu kamu perlu mengubah **dua nilai atau lebih secara konsisten** (misalnya saldo dan riwayat transaksi), kembali ke mutex.

### Kapan pakai apa (versi singkat)

| Kebutuhan | Alat |
|---|---|
| Melindungi struct/map yang dibaca dan ditulis banyak goroutine | `sync.Mutex` |
| Banyak pembaca, jarang penulis, critical section agak panjang | `sync.RWMutex` |
| Menunggu sekumpulan goroutine selesai | `sync.WaitGroup` |
| Inisialisasi sekali (koneksi, config, template) | `sync.Once`, `sync.OnceValue` |
| Counter / flag sederhana | `atomic.Int64`, `atomic.Bool` |
| Memakai ulang buffer sementara | `sync.Pool` |
| Mengirim data / sinyal antar goroutine | channel (topik sebelumnya) |

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Data race** | Dua goroutine mengakses memori yang sama bersamaan, minimal satu menulis, tanpa sinkronisasi. |
| **Race condition** | Hasil program bergantung pada urutan/timing goroutine. Lebih luas dari data race: bisa terjadi walau setiap akses sudah di-lock. |
| **Critical section** | Bagian kode yang hanya boleh dijalankan satu goroutine pada satu waktu. |
| **Mutex** | Kunci untuk critical section. `Lock` menunggu jika sedang dipegang. |
| **Contention** | Banyak goroutine berebut lock yang sama, sehingga banyak yang menunggu. |
| **Deadlock** | Goroutine saling menunggu lock/channel sehingga tidak ada yang maju. |
| **Atomic operation** | Operasi yang dijalankan CPU sebagai satu kesatuan tak terpisahkan, misalnya tambah atau tukar. |
| **CAS (compare-and-swap)** | "Ganti nilai menjadi B *hanya jika* nilainya masih A." Dasar algoritme lock-free. |
| **Happens-before** | Jaminan bahwa tulisan sebelum suatu operasi sinkronisasi terlihat oleh goroutine lain setelah operasi pasangannya. |
| **Lazy initialization** | Menunda pembuatan sesuatu sampai pertama kali dibutuhkan. |
| **Copy-on-write** | Tidak mengubah data yang sedang dibaca orang lain; buat salinan baru, lalu tukar pointernya. |
| **Race detector** | Alat `-race` yang mendeteksi data race saat program berjalan. |

### Cek pemahaman

**1.** Kenapa `counter++` dari banyak goroutine bisa menghasilkan angka kurang dari seharusnya?

<details><summary>Jawaban</summary>

`counter++` terdiri dari baca, tambah, tulis. Dua goroutine bisa membaca nilai yang sama lalu menulis hasil yang sama, sehingga satu penambahan hilang. Lindungi dengan `Mutex`, atau pakai `atomic.Int64.Add`.

</details>

**2.** Apa yang salah dari method ini?

```go
func (c Cache) Set(k, v string) {
    c.mu.Lock()
    defer c.mu.Unlock()
    c.data[k] = v
}
```

<details><summary>Jawaban</summary>

Receiver-nya value, jadi `c` adalah **salinan** struct, termasuk salinan mutex-nya. Setiap pemanggilan mengunci mutex miliknya sendiri, sehingga tidak ada perlindungan sama sekali, dan map-nya (yang dibagi karena map adalah pointer) ditulis tanpa lock. `go vet` melaporkan `Set passes lock by value`. Pakai `func (c *Cache)`.

</details>

**3.** Race detector tidak melaporkan apa pun di test-mu. Apakah berarti kode bebas data race?

<details><summary>Jawaban</summary>

Belum tentu. Race detector hanya menemukan race yang terjadi pada eksekusi itu. Jika test tidak menjalankan jalur kode secara concurrent, race tidak akan terlihat. Tulis test yang memang memanggil kode dari banyak goroutine.

</details>

**4.** Kamu punya counter request dan counter error, dan dashboard perlu rasio error yang konsisten. Cukup dua `atomic.Int64` terpisah?

<details><summary>Jawaban</summary>

Untuk metrik biasa, cukup: selisih sesaat antara dua counter tidak masalah. Tapi kalau kamu butuh keduanya **konsisten satu sama lain** pada satu titik waktu (misalnya invariant `error <= request` harus selalu terlihat benar), dua atomic terpisah tidak menjamin itu. Pakai mutex yang melindungi keduanya.

</details>

**5.** Apa beda `sync.Once` dan sekadar `if db == nil { db = connect() }`?

<details><summary>Jawaban</summary>

Versi `if` adalah data race (baca dan tulis `db` tanpa sinkronisasi), dan `connect()` bisa dijalankan beberapa kali bersamaan. `sync.Once` menjamin fungsi dijalankan tepat sekali, dan semua pemanggil menunggu sampai selesai sehingga melihat nilai yang sudah lengkap.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Data race vs race condition

Dua istilah yang sering tertukar:

- **Data race**: akses memori yang bertabrakan tanpa sinkronisasi. Bisa dideteksi `-race`. Hasilnya *undefined*: nilai robek (*torn read*), compiler boleh mengoptimasi dengan asumsi tidak ada race, dan sebagainya.
- **Race condition**: kesalahan logika karena urutan kejadian. Bisa terjadi walaupun **setiap akses sudah di-lock**:

```go
// Setiap method aman, tapi KOMBINASINYA tidak.
if s.Nilai() >= 100 { // goroutine lain bisa menarik di sini
    s.Kurangi(100)    // saldo bisa jadi negatif
}
```

Perbaikannya, jadikan "cek lalu ubah" (*check-then-act*) satu operasi di dalam satu lock: `func (s *Saldo) Tarik(n int64) bool`. Inilah alasan API yang aman untuk concurrency biasanya menyediakan operasi gabungan (`LoadOrStore`, `CompareAndSwap`, `Tarik`), bukan hanya getter dan setter.

Go menjamin sinkronisasi lewat aturan **happens-before** di memory model: `Unlock` pada sebuah mutex terjadi sebelum `Lock` berikutnya pada mutex yang sama berhasil. Jadi semua tulisan di critical section sebelumnya terlihat oleh pemegang lock berikutnya. Topik Memory Model membahasnya secara formal.

---

## 2. `sync.Mutex` dari dalam

Mutex Go adalah struct 8 byte (`unsafe.Sizeof(sync.Mutex{})` = 8): `state int32` dan `sema uint32`. Sejak Go 1.24 implementasinya ada di `internal/sync/mutex.go`.

```
state (int32):
 ┌──────────────────────────────┬──────────┬───────┬───────┐
 │   jumlah waiter (29 bit)     │ starving │ woken │ locked│
 └──────────────────────────────┴──────────┴───────┴───────┘
```

### Fast path dan slow path

- **Fast path**: `Lock` mencoba satu CAS `0 → locked`. Kalau berhasil (tidak ada yang memegang), selesai. Ini sebabnya mutex yang tidak diperebutkan sangat murah: sekitar 3–4 ns per `Lock`+`Unlock` di laptop modern.
- **Slow path**: kalau sudah terkunci, goroutine mungkin **spin** sebentar (hanya jika ada beberapa CPU dan P lain sedang aktif), berharap pemegang segera melepas. Jika tidak, ia menambah hitungan waiter dan **tidur** di semaphore runtime (diparkir, tidak memakan CPU).

### Mode normal vs mode starvation

**Mode normal**: waiter dibangunkan dalam urutan FIFO, tapi waiter yang baru bangun harus **bersaing** dengan goroutine yang baru datang dan sedang berjalan di CPU. Goroutine yang baru datang punya keunggulan (sudah di CPU, cache-nya hangat), jadi sering menang. Ini memberi throughput tinggi, tapi waiter lama bisa terus kalah.

**Mode starvation** (sejak Go 1.9): jika sebuah waiter gagal mendapatkan lock selama **lebih dari 1ms** (`starvationThresholdNs = 1e6`), mutex beralih mode:

- Kepemilikan lock **diserahkan langsung** dari `Unlock` ke waiter terdepan.
- Goroutine yang baru datang tidak mencoba mengambil lock dan tidak spin. Mereka langsung antre di belakang.
- Mutex kembali ke mode normal ketika waiter yang mendapat lock adalah waiter terakhir, atau ia menunggu kurang dari 1ms.

Trade-off-nya: mode normal mengutamakan throughput, mode starvation mengutamakan keadilan dan latensi ekor (tail latency).

### Aturan yang perlu diingat

- Mutex Go **tidak reentrant**. Memanggil `Lock` dua kali dari goroutine yang sama = deadlock. Kalau method A (yang memegang lock) memanggil method B yang juga mengunci, pecah menjadi versi internal yang mengasumsikan lock sudah dipegang (konvensi nama: `bLocked()`).
- Mutex **tidak terikat ke goroutine**. Goroutine lain boleh melakukan `Unlock`. Legal, tapi jarang merupakan desain yang baik.
- `Unlock` pada mutex yang tidak terkunci adalah **fatal error**, bukan panic:

```
fatal error: sync: unlock of unlocked mutex
```

  Tidak bisa di-`recover`. Proses mati.
- Tidak ada `TryLock` yang disarankan untuk logika biasa. `TryLock` ada sejak Go 1.18, tapi dokumentasinya sendiri menyebut penggunaan yang benar jarang. Kebutuhan `TryLock` sering menandakan desain locking yang bermasalah.
- **Jaga critical section tetap pendek**. Jangan melakukan I/O (query DB, HTTP call) sambil memegang lock. Satu request lambat akan menahan semua request lain.

---

## 3. `sync.RWMutex`: kapan menang, kapan kalah

`RWMutex` mengizinkan **banyak pembaca bersamaan** (`RLock`) atau **satu penulis** (`Lock`).

Pengukuran di laptop 10 core (Go 1.26), 100% operasi baca dengan `b.RunParallel`:

| Critical section | 1 CPU: Mutex / RWMutex | 8 CPU: Mutex / RWMutex |
|---|---|---|
| Pendek (baca satu elemen slice) | 3.4 / 3.7 ns | 65.8 / 54.8 ns |
| Panjang (menjumlah 1.000 elemen) | 256 / 257 ns | 355 / 90 ns |

Cara membacanya:

- **Critical section panjang + banyak pembaca**: RWMutex menang telak (90 vs 355 ns), karena pembaca benar-benar berjalan paralel.
- **Critical section pendek**: bedanya kecil, dan **keduanya** melambat sekitar 15–20 kali dibanding tanpa contention. Penyebabnya, setiap `RLock` tetap menulis ke penghitung pembaca bersama (operasi atomic pada cache line yang sama), sehingga CPU saling berebut cache line itu. RWMutex tidak menghilangkan biaya contention ini.
- Dengan 1 CPU tidak ada bedanya, karena tidak ada paralelisme.

Kesimpulan praktis: mulai dengan `Mutex`. Pindah ke `RWMutex` hanya jika profiling menunjukkan contention pada lock yang **dominan baca dan critical section-nya tidak trivial**. Untuk data yang sangat sering dibaca dan jarang berubah, copy-on-write dengan `atomic.Pointer` (bagian 9) biasanya jauh lebih baik dari keduanya.

### Jebakan: RLock rekursif bisa deadlock

RWMutex Go **memprioritaskan penulis**: begitu ada penulis yang menunggu, `RLock` **baru** ikut menunggu (supaya penulis tidak kelaparan). Akibatnya:

```go
func (c *Cache) A() {
    c.mu.RLock()
    defer c.mu.RUnlock()
    c.B() // B juga RLock
}

func (c *Cache) B() {
    c.mu.RLock() // jika di antara A.RLock dan ini ada goroutine lain memanggil Lock → deadlock
    defer c.mu.RUnlock()
}
```

Urutannya: A memegang read lock → penulis memanggil `Lock` dan menunggu A selesai → B memanggil `RLock`, tapi harus menunggu penulis → penulis menunggu A, A menunggu B. Deadlock yang hanya muncul di bawah beban. Dokumentasi `sync.RWMutex` melarang pola ini secara eksplisit. Jangan memanggil `RLock` secara rekursif.

---

## 4. Keluarga `Once`

### `sync.Once`

```go
type Once struct {
    _    noCopy
    done atomic.Bool
    m    Mutex
}
```

Fast path-nya hanya `done.Load()`, sangat murah setelah inisialisasi. Slow path mengunci mutex, menjalankan `f`, lalu set `done`. Karena semua pemanggil menunggu mutex itu, **tidak ada yang return sebelum `f` selesai**.

Perilaku penting:

- Jika `f` **panic**, `Once` menganggapnya sudah selesai. Pemanggilan berikutnya **tidak** mencoba lagi.
- Memanggil `once.Do` dari dalam `f` milik `once` yang sama = deadlock.
- `Once` tidak punya mekanisme retry. Jika inisialisasi bisa gagal sementara (koneksi DB saat startup) dan kamu ingin mencoba lagi, `Once` bukan alat yang tepat. Pakai mutex + flag, atau `Memo` seperti di Soal 4.

### `OnceFunc`, `OnceValue`, `OnceValues` (Go 1.21)

```go
var muatConfig = sync.OnceValues(func() (*Config, error) {
    return bacaFile("config.yaml")
})

cfg, err := muatConfig() // dibaca sekali; error juga disimpan dan dikembalikan ke semua pemanggil
```

Lebih ringkas daripada `Once` + variabel global, dan nilai serta error-nya tidak bisa diubah sembarangan dari luar. Jika `f` panic, **setiap** pemanggilan berikutnya panic dengan nilai yang sama (berbeda dengan `Once.Do` yang diam):

```go
n := 0
f := sync.OnceValue(func() int {
    n++
    panic("gagal init")
})
for range 2 {
    func() {
        defer func() { fmt.Println("recover:", recover(), "n:", n) }()
        f()
    }()
}
```

Output:

```
recover: gagal init n: 1
recover: gagal init n: 1
```

Fungsi init hanya berjalan sekali (`n` tetap 1), tapi panic-nya diulang ke setiap pemanggil.

---

## 5. `sync.WaitGroup` lebih dalam

Aturan yang sering dilanggar:

1. **`Add` sebelum goroutine dimulai.** `Add` di dalam goroutine bisa kalah cepat dari `Wait`. Sejak Go 1.25, `go vet` punya analyzer `waitgroup` yang menangkap pola ini:

   ```
   main.go:12:10: WaitGroup.Add called from inside new goroutine
   ```

2. **`wg.Go(f)` (Go 1.25)** menggabungkan `Add(1)`, `go`, dan `defer Done()`. Pakai ini di kode baru, dan kesalahan nomor 1 tidak mungkin terjadi.
3. **Counter negatif panic**: `Done` lebih banyak dari `Add` menghasilkan `panic: sync: negative WaitGroup counter`.
4. **WaitGroup tidak membawa error dan tidak membatalkan apa pun.** Untuk itu, ada `errgroup` (topik berikutnya).
5. **Pakai ulang** WaitGroup boleh, asalkan `Wait` sebelumnya sudah return sebelum `Add` baru dipanggil.
6. WaitGroup juga tidak boleh di-copy. Kirim sebagai `*sync.WaitGroup` jika harus dioper ke fungsi (atau lebih baik, jangan oper: biarkan pemanggil yang memegangnya dan pakai `wg.Go`).

---

## 6. `sync.Cond`: dan kenapa jarang dipakai

`Cond` adalah *condition variable*: goroutine menunggu sampai sebuah **kondisi** pada state bersama menjadi benar.

```go
type Antrian struct {
    mu       sync.Mutex
    notEmpty sync.Cond // notEmpty.L = &mu
    items    []int
}

func (q *Antrian) Get() int {
    q.mu.Lock()
    defer q.mu.Unlock()
    for len(q.items) == 0 { // WAJIB loop, bukan if
        q.notEmpty.Wait()   // atomik: lepas mu, tidur; saat bangun, ambil mu lagi
    }
    v := q.items[0]
    q.items = q.items[1:]
    return v
}

func (q *Antrian) Put(v int) {
    q.mu.Lock()
    q.items = append(q.items, v)
    q.mu.Unlock()
    q.notEmpty.Signal() // bangunkan satu penunggu (Broadcast: bangunkan semua)
}
```

Kenapa `Wait` harus di dalam `for`? Saat goroutine bangun dan mengambil lock lagi, goroutine lain mungkin sudah lebih dulu mengambil item. Kondisinya harus diperiksa ulang.

Kenapa jarang dipakai di Go?

- **Tidak bisa dipakai di `select`**, jadi tidak bisa digabung dengan timeout atau `ctx.Done()`. Goroutine yang menunggu `Cond` tidak bisa dibatalkan, kecuali kamu menambah flag "ditutup" dan `Broadcast` manual (seperti `Close` di Soal 5).
- Mudah salah: lupa loop, lupa memegang lock saat memeriksa kondisi, `Signal` padahal butuh `Broadcast`.
- Hampir semua kasusnya bisa ditulis lebih jelas dengan channel. Antrian berbatas = buffered channel. Broadcast sekali jalan = `close(ch)`.

`Cond` masih berguna untuk kasus di mana kondisinya kompleks dan dibentuk dari banyak field state, dengan banyak penunggu yang menunggu kondisi berbeda. Di standard library pemakaiannya sedikit, misalnya di `net/http` (server dan HTTP/2). Di kode aplikasi, pilih channel kecuali ada alasan jelas.

---

## 7. `sync.Pool`: memakai ulang objek sementara

`sync.Pool` menyimpan objek yang bisa dipakai ulang untuk mengurangi alokasi dan beban GC, misalnya buffer untuk encode JSON di setiap request.

```go
var bufPool = sync.Pool{
    New: func() any { return new(bytes.Buffer) },
}

func render(w io.Writer, data any) error {
    buf := bufPool.Get().(*bytes.Buffer)
    buf.Reset()                 // WAJIB: isinya sisa pemakai sebelumnya
    defer bufPool.Put(buf)
    if err := json.NewEncoder(buf).Encode(data); err != nil {
        return err
    }
    _, err := w.Write(buf.Bytes())
    return err
}
```

### Isinya hilang saat GC

Pool **bukan cache**. Runtime boleh membuang isinya kapan saja, khususnya saat GC:

```go
dibuat := 0
p := sync.Pool{New: func() any { dibuat++; return new([64]byte) }}
x := p.Get()
p.Put(x)
fmt.Println("sama setelah Put/Get:", p.Get() == x, "dibuat:", dibuat)
p.Put(x)
runtime.GC()
fmt.Println("setelah 1x GC, masih ada:", p.Get() == x, "dibuat:", dibuat)
p.Put(x)
runtime.GC()
runtime.GC()
fmt.Println("setelah 2x GC, masih ada:", p.Get() == x, "dibuat:", dibuat)
```

Hasil yang paling sering (12 dari 20 kali dijalankan, Go 1.26 tanpa `-race`):

```
sama setelah Put/Get: true dibuat: 1
setelah 1x GC, masih ada: true dibuat: 1
setelah 2x GC, masih ada: false dibuat: 2
```

Tapi 8 kali lainnya baris kedua sudah `false`. Dengan `-race`, bahkan baris pertama kadang `false`. Kenapa tidak konsisten?

- Sejak Go 1.13, pool punya **victim cache**: saat GC, isi pool dipindah ke "victim", dan baru dibuang pada GC berikutnya. Jadi objek *bisa* bertahan satu siklus GC. Ini mencegah lonjakan alokasi tepat setelah setiap GC.
- Pool punya **cache per-P** (topik Scheduler). `Put` menaruh objek di slot privat milik P yang sedang menjalankan goroutine. Jika goroutine pindah ke P lain (misalnya setelah `runtime.GC()`), `Get` tidak melihat slot privat itu dan memanggil `New`.
- Dalam mode `-race`, pool sengaja membuang sebagian objek secara acak supaya kode yang bergantung pada isi pool cepat ketahuan.

Pelajarannya sama: **jangan pernah mengandalkan objek tetap ada di pool**. Cache per-P inilah yang membuat `Get`/`Put` hampir tidak menyentuh lock dan cepat di bawah concurrency tinggi.

### Aturan pemakaian

- **Selalu `Reset`** objek sebelum dipakai (atau sebelum `Put`).
- **Jangan simpan objek berukuran sangat bervariasi tanpa batas.** Satu request dengan body 50 MB akan menaruh buffer 50 MB ke pool, dan buffer itu dipakai ulang untuk request kecil berikutnya, menahan memori besar. Buang buffer yang terlalu besar sebelum `Put` (Soal 3). Paket `fmt` mengalami masalah ini (issue golang/go#23199), dan sejak itu `fmt` membuang buffer di atas 64 KB sebelum mengembalikannya ke pool.
- **Jangan untuk sumber daya yang harus ditutup** (koneksi DB, file). Pool bisa membuangnya tanpa memanggil `Close`. Untuk koneksi, pakai pool khusus (`database/sql` sudah punya).
- **Simpan pointer** (`*bytes.Buffer`, `*[]byte`), bukan nilai. Menyimpan `[]byte` langsung ke `any` menyebabkan alokasi tambahan.
- **Ukur dulu.** Pool menambah kompleksitas. Pakai hanya jika profil alokasi menunjukkan objek itu memang hot.

---

## 8. `sync.Map`

`sync.Map` adalah map concurrent bawaan (`Load`, `Store`, `LoadOrStore`, `LoadAndDelete`, `CompareAndSwap`, `Range`, `Clear`). Dokumentasinya menyebut dua kasus di mana ia lebih baik dari `map` + `Mutex`:

1. Key **ditulis sekali, dibaca berkali-kali** (cache yang hanya bertambah).
2. Banyak goroutine membaca/menulis **set key yang saling lepas**.

Sejak Go 1.24 implementasinya adalah *concurrent hash-trie*, yang lebih baik untuk beban campuran dibanding versi lama (read map + dirty map). Tapi kekurangan API-nya tetap: tidak bertipe (`any`), tidak ada `Len`, dan `Range` bukan snapshot konsisten.

Topik Map sudah membahas tabel pemilihannya. Ringkasnya: default `map` + `Mutex`. `sync.Map` untuk cache append-only. Sharding untuk contention tinggi. Copy-on-write untuk data yang jarang berubah.

---

## 9. `sync/atomic`

### Tipe atomic (Go 1.19+)

```go
var (
    n     atomic.Int64
    siap  atomic.Bool
    cfg   atomic.Pointer[Config]
)
n.Add(1)
siap.Store(true)
cfg.Store(&Config{})
```

Selalu pakai tipe-tipe ini, bukan fungsi lama `atomic.AddInt64(&x, 1)`:

- Tidak mungkin tidak sengaja mengakses field yang sama tanpa atomic (`x++` di tempat lain).
- `atomic.Int64` dijamin **8-byte aligned**, bahkan di platform 32-bit. Dengan fungsi lama, `int64` di dalam struct pada ARM 32-bit/386 bisa tidak ter-align dan panic.
- `go vet` (copylocks) mencegah penyalinan tipe-tipe ini.

### Compare-and-swap loop

Untuk operasi yang tidak tersedia langsung (misalnya "simpan maksimum"), pakai CAS dalam loop:

```go
func (s *Statistik) catatMaks(v int64) {
    for {
        cur := s.maks.Load()
        if v <= cur {
            return // tidak perlu diubah
        }
        if s.maks.CompareAndSwap(cur, v) {
            return // berhasil
        }
        // gagal: goroutine lain mengubahnya duluan. Baca ulang, coba lagi.
    }
}
```

Polanya selalu: **baca → hitung nilai baru → CAS → ulangi jika gagal**. Jangan melakukan efek samping (log, I/O) di dalam loop, karena badan loop bisa dijalankan berkali-kali.

### Copy-on-write dengan `atomic.Pointer`

Untuk data yang **dibaca di setiap request tapi jarang berubah** (konfigurasi, feature flag, routing table):

```go
type ConfigStore struct{ p atomic.Pointer[Config] }

func (s *ConfigStore) Load() *Config { return s.p.Load() } // lock-free, sangat murah

func (s *ConfigStore) Update(f func(Config) Config) {
    for {
        lama := s.p.Load()
        baru := f(*lama) // salinan baru; config lama TIDAK diubah
        if s.p.CompareAndSwap(lama, &baru) {
            return
        }
    }
}
```

Aturan emasnya: **objek yang sudah dipublikasikan tidak boleh diubah lagi.** Pembaca yang sedang memegang pointer lama tetap melihat versi lama yang konsisten. Kalau map di dalam config perlu diubah, `maps.Clone` dulu.

### `atomic.Value`

Versi lama (sebelum generics) dari `atomic.Pointer`. Ia menyimpan `any`, dan **semua `Store` harus bertipe konkret sama**:

```go
var v atomic.Value
v.Store("teks")
v.Store(42) // panic: sync/atomic: store of inconsistently typed value into Value
```

Di kode baru, `atomic.Pointer[T]` lebih aman karena tipenya dicek compiler.

### Jangan berlebihan

Kode lock-free sangat sulit dibuat benar. Satu `atomic` untuk counter atau pointer: baik. Algoritme lock-free yang melibatkan beberapa variabel atomic yang saling bergantung: hampir selalu bug. Kalau kamu butuh invariant di antara beberapa nilai, pakai mutex.

### False sharing

Dua variabel atomic yang **bersebelahan di memori** dan ditulis oleh core berbeda akan berada di **cache line** yang sama (64 byte di kebanyakan CPU x86, 128 byte di Apple M-series: `sysctl hw.cachelinesize` di laptop ini menghasilkan 128). Setiap tulisan memaksa core lain membuang cache line itu, sehingga performanya merosot walaupun secara logika tidak ada yang berbagi data. Di struktur yang sangat panas (counter per-shard), beri padding: `_ [64]byte` di antara field. Ini optimasi tingkat lanjut. Ukur dulu sebelum menerapkannya.

---

## 10. Jangan menyalin lock: `go vet` copylocks

Semua tipe di `sync` dan tipe atomic **tidak boleh di-copy setelah dipakai**. Salinan mutex adalah mutex terpisah dengan state yang ikut tersalin (bisa saja tersalin dalam keadaan terkunci).

```go
type Akun struct {
    mu    sync.Mutex
    saldo int
}

func (a Akun) Saldo() int { // receiver value: menyalin mutex
    a.mu.Lock()
    defer a.mu.Unlock()
    return a.saldo
}

for _, a := range akun { // range menyalin setiap elemen
    fmt.Println(a.Saldo())
}
```

`go vet` (Go 1.26):

```
main.go:13:9: Saldo passes lock by value: command-line-arguments.Akun contains sync.Mutex
main.go:21:9: range var a copies lock: command-line-arguments.Akun contains sync.Mutex
```

Tempat penyalinan yang sering tidak disadari: receiver value, `range` atas slice struct, mengembalikan struct by value dari constructor (`func New() Akun`), assignment `b := a`, dan mengoper struct sebagai argumen.

Tipe-tipe `sync` memakai trik `noCopy`: struct kosong dengan method `Lock`/`Unlock`, yang dikenali analyzer copylocks. Kamu bisa memakai trik yang sama di tipe sendiri yang tidak boleh disalin:

```go
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

type Pool struct {
    noCopy noCopy
    // ...
}
```

`go test` hanya menjalankan sebagian kecil analyzer `vet` secara otomatis (atomic, bool, buildtags, directive, errorsas, ifaceassert, nilfunc, printf, stringintconv, tests). **copylocks dan waitgroup tidak termasuk**, jadi jalankan `go vet ./...` di CI.

---

## 11. Memilih alat yang tepat

| Situasi | Pilihan | Catatan |
|---|---|---|
| State bersama dengan beberapa field / invariant | `Mutex` | Default. Critical section pendek, tanpa I/O |
| Banyak baca, critical section tidak trivial | `RWMutex` | Ukur dulu. Jangan RLock rekursif |
| Dibaca setiap request, jarang berubah | `atomic.Pointer` + copy-on-write | Objek yang dipublikasikan immutable |
| Satu counter / flag | `atomic.Int64` / `atomic.Bool` | |
| Maksimum/minimum bersama | CAS loop | |
| Inisialisasi sekali | `OnceValue(s)` / `Once` | Tidak ada retry |
| Inisialisasi per key, sekali per key | Map + entry dengan channel `done` (Soal 4), atau `singleflight` | Jangan pegang lock selama compute |
| Buffer sementara di hot path | `sync.Pool` | Reset, buang yang terlalu besar |
| Cache append-only, banyak core | `sync.Map` | |
| Menunggu kondisi kompleks pada state | `Cond` | Biasanya channel lebih baik |
| Menunggu goroutine selesai | `WaitGroup` (`wg.Go`) | Error/cancel → errgroup |

---

## 12. Jebakan production

| Gejala | Penyebab | Solusi |
|---|---|---|
| Lock "tidak bekerja", race detector melapor | Receiver value / struct di-copy | Receiver pointer; `go vet` di CI |
| Seluruh service macet di bawah beban | `RLock` rekursif + penulis menunggu | Jangan RLock dari dalam RLock |
| Latensi p99 tinggi, CPU rendah | I/O (DB, HTTP) di dalam critical section | Ambil data dulu, lock hanya untuk update state |
| `fatal error: sync: unlock of unlocked mutex` | `Unlock` ganda, atau `Unlock` di jalur error tanpa `Lock` | `defer mu.Unlock()` tepat setelah `Lock()` |
| Saldo negatif walau setiap method di-lock | Check-then-act di luar satu lock | Operasi gabungan di dalam satu critical section |
| Memori tinggi permanen setelah satu request besar | Buffer raksasa dikembalikan ke `sync.Pool` | Buang buffer di atas batas |
| Data "terkontaminasi" antar request | Lupa `Reset` objek dari pool | `Reset` sebelum dipakai |
| Inisialisasi gagal sekali, service tak pernah pulih | `sync.Once` dengan error sementara | Mekanisme retry eksplisit, bukan Once |
| Panic `inconsistently typed value` | `atomic.Value` menyimpan tipe berbeda | `atomic.Pointer[T]` |
| Config berubah di tengah request | Config yang sudah dipublikasikan dimutasi | Copy-on-write; objek immutable |

---

## 13. Checklist best practice

1. Jalankan **`go test -race`** dan **`go vet`** di CI. Tanpa pengecualian.
2. Mutex diletakkan **di atas field yang dilindunginya**, dengan komentar jika tidak jelas.
3. **Receiver pointer** untuk semua method tipe yang berisi `sync`/atomic.
4. **`defer Unlock()`** tepat setelah `Lock()`.
5. **Tidak ada I/O** di dalam critical section.
6. Operasi gabungan (**check-then-act**) dalam satu lock.
7. Mulai dari **`Mutex`**. RWMutex dan atomic hanya setelah ada data profiling.
8. **Tipe atomic** (`atomic.Int64`, `atomic.Pointer[T]`), bukan fungsi lama.
9. Data yang dipublikasikan lewat pointer atomic bersifat **immutable**.
10. `sync.Pool`: **Reset**, **batasi ukuran**, hanya untuk objek sementara.
11. **`wg.Go`** di Go 1.25+, dan jangan pernah `Add` di dalam goroutine.

---

## Ringkasan

- **Data race** = akses bertabrakan tanpa sinkronisasi, deteksi dengan `-race`. **Race condition** = kesalahan urutan, bisa terjadi walau semua akses di-lock. Solusinya operasi gabungan.
- **Mutex**: fast path satu CAS. Slow path spin lalu parkir. **Mode starvation** setelah waiter menunggu > 1ms: lock diserahkan langsung ke waiter terdepan. Tidak reentrant. Unlock ganda = fatal error.
- **RWMutex**: menang pada critical section panjang yang dominan baca. Bedanya kecil pada critical section pendek. Memprioritaskan penulis, sehingga RLock rekursif bisa deadlock.
- **Once / OnceValue(s)**: sekali dan semua menunggu. Panic dianggap selesai (OnceValue mengulang panic-nya). Tidak ada retry.
- **WaitGroup**: `Add` sebelum `go`, atau `wg.Go` (1.25). Vet analyzer `waitgroup` menangkap `Add` di dalam goroutine.
- **Cond**: Wait di dalam loop. Tidak bisa di-`select`, jadi jarang dipakai. Channel biasanya lebih baik.
- **Pool**: cache per-P, dibersihkan GC (bisa bertahan satu siklus lewat victim cache, tapi tidak dijamin). Untuk buffer: Reset dan batasi ukuran.
- **sync.Map**: untuk cache append-only / key yang saling lepas.
- **atomic**: pakai tipe (`Int64`, `Pointer[T]`). CAS loop untuk max/min. Copy-on-write untuk config.
- **Jangan menyalin lock**: `go vet` copylocks.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

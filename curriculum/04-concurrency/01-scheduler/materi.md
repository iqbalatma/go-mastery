# Goroutine & Scheduler G-M-P

Setiap request yang masuk ke `net/http` server kamu dilayani oleh sebuah goroutine. Kamu menulis `go kirimEmail(u)` tanpa berpikir dua kali. Tapi apa yang terjadi saat 10.000 klien terhubung bersamaan? Kenapa server Go sanggup menahan ribuan koneksi dengan beberapa thread saja, sementara model "satu thread per request" kewalahan? Jawabannya ada di **scheduler** Go: komponen runtime yang memutuskan goroutine mana yang jalan, di thread mana, dan kapan.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjalankan fungsi di goroutine dan menunggu semuanya selesai dengan `sync.WaitGroup`.
- **(Dasar)** Menjelaskan beda concurrency dan parallelism, dan apa arti `GOMAXPROCS`.
- **(Dasar)** Tahu kenapa goroutine yang sedang menunggu (sleep, I/O) hampir tidak memakan apa-apa.
- Menggambar model G-M-P dan menjelaskan run queue lokal, global, `runnext`, dan work stealing.
- Menjelaskan preemption (kooperatif vs asinkron sejak Go 1.14) dan akibatnya ke loop CPU-bound.
- Menjelaskan kenapa syscall blocking dan netpoller membuat ribuan koneksi HTTP tetap murah.
- Mengatur `GOMAXPROCS` dengan benar di container (container-aware sejak Go 1.25).
- Membaca output `GODEBUG=schedtrace` untuk mendiagnosis masalah scheduling.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: dapur restoran

Bayangkan dapur sebuah restoran:

- **Pesanan** yang masuk adalah pekerjaan yang harus diselesaikan. Jumlahnya bisa ribuan.
- **Kompor** jumlahnya terbatas, misalnya 4. Masakan hanya bisa dimasak di atas kompor.
- **Koki** berdiri di depan kompor dan memasak satu pesanan dalam satu waktu.

Kalau sebuah pesanan harus **menunggu** (adonan harus didiamkan 10 menit), koki tidak berdiri bengong di depan kompor. Ia menaruh pesanan itu di samping, lalu mengambil pesanan berikutnya. Kalau satu koki kehabisan pesanan sementara koki lain antriannya panjang, ia **mengambil sebagian** antrian temannya.

Di Go, pesanan adalah **goroutine**, kompor adalah **P** (processor), dan koki adalah **thread OS** (disebut **M**, machine). Bagian Dasar ini fokus pada cara *memakai* goroutine. Bagian Pendalaman membedah dapurnya.

### Goroutine pertama: kata kunci `go`

Menaruh `go` di depan pemanggilan fungsi menjalankan fungsi itu **di goroutine baru**, dan pemanggil langsung lanjut tanpa menunggu:

```go
func sapa(nama string) {
    fmt.Println("halo,", nama)
}

func main() {
    go sapa("andi")
    fmt.Println("main selesai")
}
```

Hasil tiga kali menjalankan program ini di mesin yang sama:

```
main selesai
```

```
main selesai
```

```
halo, andi
main selesai
```

Kadang `halo, andi` tercetak, kadang tidak. Kenapa? Karena **program berhenti begitu `main` return**, tanpa peduli goroutine lain masih jalan atau belum. Goroutine `sapa` kadang sempat jalan duluan, kadang tidak. Ini pelajaran pertama: **tidak ada yang otomatis menunggu goroutine**. Kamu harus menunggunya secara eksplisit.

### Menunggu dengan `sync.WaitGroup`

`sync.WaitGroup` adalah penghitung: tambah saat memulai pekerjaan, kurangi saat selesai, dan `Wait()` memblok sampai hitungannya nol.

```go
func kirimEmail(ke string) {
    time.Sleep(100 * time.Millisecond) // pura-pura lambat
    fmt.Println("terkirim ke", ke)
}

func main() {
    mulai := time.Now()
    var wg sync.WaitGroup
    for _, ke := range []string{"andi", "budi", "citra"} {
        wg.Go(func() { kirimEmail(ke) }) // Go 1.25+
    }
    wg.Wait()
    fmt.Println("total:", time.Since(mulai).Round(10*time.Millisecond))
}
```

Dua kali dijalankan:

```
terkirim ke budi
terkirim ke andi
terkirim ke citra
total: 100ms
```

```
terkirim ke andi
terkirim ke budi
terkirim ke citra
total: 100ms
```

Perhatikan dua hal:

1. **Urutannya berubah-ubah.** Tiga goroutine berjalan bersamaan, dan tidak ada jaminan siapa yang selesai duluan.
2. **Totalnya 100ms, bukan 300ms.** Ketiganya menunggu *bersamaan*.

`wg.Go(f)` (Go 1.25+) adalah singkatan dari pola klasik yang akan sering kamu lihat di kode lama:

```go
wg.Add(1)
go func() {
    defer wg.Done()
    kirimEmail(ke)
}()
```

Aturan pola klasik: `wg.Add(1)` dipanggil **sebelum** `go`, bukan di dalam goroutine. Kalau `Add` ada di dalam goroutine, `Wait()` bisa saja jalan duluan saat hitungan masih nol, lalu langsung return.

### Goroutine itu murah

Seberapa murah? Program ini membuat 100.000 goroutine yang semuanya menunggu, lalu mengukur memori stack yang terpakai:

```go
var before, after runtime.MemStats
runtime.GC()
runtime.ReadMemStats(&before)

const n = 100_000
var wg sync.WaitGroup
stop := make(chan struct{})
wg.Add(n)
for range n {
    go func() { defer wg.Done(); <-stop }()
}
runtime.ReadMemStats(&after)
fmt.Println("goroutine:", runtime.NumGoroutine())
fmt.Printf("StackInuse naik %.1f MB, ~%d byte/goroutine\n",
    float64(after.StackInuse-before.StackInuse)/1e6, (after.StackInuse-before.StackInuse)/n)
close(stop)
wg.Wait()
```

Output di Go 1.26 (darwin/arm64):

```
goroutine: 100001
StackInuse naik 205.0 MB, ~2049 byte/goroutine
```

Sekitar **2 KB per goroutine**. Sebagai pembanding, thread OS biasanya memesan stack 1–8 MB. 100.000 thread OS akan menghabiskan ratusan GB ruang alamat dan kernel akan menolaknya jauh sebelum itu. 100.000 goroutine cukup 200 MB.

> "Murah" bukan berarti "gratis". 100.000 goroutine yang tidak pernah selesai tetap 200 MB yang bocor. Topik *Goroutine Leak* nanti membahasnya.

### Concurrency vs parallelism

Dua kata ini sering tertukar:

- **Concurrency**: menangani banyak pekerjaan dalam rentang waktu yang sama, bergantian. Satu koki yang memasak tiga pesanan bergantian itu concurrent.
- **Parallelism**: benar-benar mengerjakan beberapa hal **pada detik yang sama**, butuh lebih dari satu CPU. Tiga koki di tiga kompor itu parallel.

Goroutine adalah alat untuk **concurrency**. Apakah mereka juga berjalan paralel bergantung pada jumlah "kompor", yaitu `GOMAXPROCS`.

### GOMAXPROCS: berapa yang benar-benar jalan bersamaan

```go
fmt.Println("NumCPU:", runtime.NumCPU(), "GOMAXPROCS:", runtime.GOMAXPROCS(0))
```

Output di laptop 10 core:

```
NumCPU: 10 GOMAXPROCS: 10
```

`GOMAXPROCS` adalah jumlah maksimum goroutine yang **menjalankan kode Go** pada saat yang sama. Defaultnya mengikuti jumlah CPU (dan sejak Go 1.25, batas CPU container). `runtime.GOMAXPROCS(0)` hanya membaca nilainya tanpa mengubah.

Jadi 100.000 goroutine di laptop ini bergantian memakai 10 "kompor". Itu tidak masalah, karena sebagian besar goroutine di aplikasi web sedang **menunggu**, bukan menghitung.

### Goroutine yang menunggu tidak memakan CPU

```go
var wg sync.WaitGroup
start := time.Now()
for range 10_000 {
    wg.Go(func() { time.Sleep(100 * time.Millisecond) })
}
wg.Wait()
fmt.Println("10.000 goroutine x sleep 100ms selesai dalam", time.Since(start).Round(10*time.Millisecond))
```

Output:

```
10.000 goroutine x sleep 100ms selesai dalam 120ms
```

10.000 goroutine, padahal hanya ada 10 "kompor", tapi selesai dalam ~120ms (100ms tidur + overhead membuat 10.000 goroutine). Goroutine yang sedang tidur, menunggu balasan database, atau menunggu data dari jaringan **disingkirkan dari kompor**. Kompornya dipakai goroutine lain. Inilah kenapa satu server Go bisa melayani ribuan request yang sebagian besar waktunya habis untuk menunggu database.

Sebaliknya, kalau pekerjaannya **menghitung terus** (hash password, kompres gambar), menambah goroutine melebihi `GOMAXPROCS` tidak membuatnya lebih cepat. Kompornya sudah penuh.

### Istilah yang perlu dikenal

Istilah-istilah ini muncul di bagian Pendalaman. Cukup pahami artinya dulu.

| Istilah | Arti singkat |
|---|---|
| **Goroutine (G)** | Fungsi yang berjalan secara concurrent, dikelola runtime Go, bukan OS. |
| **Thread OS (M)** | Unit eksekusi yang dikelola kernel. Go menyebutnya **M** (machine). |
| **Processor (P)** | "Izin" untuk menjalankan kode Go. Jumlahnya = `GOMAXPROCS`. Sebuah M harus memegang P untuk menjalankan goroutine. |
| **Scheduler** | Bagian runtime yang memilih goroutine mana yang jalan di M/P mana. |
| **Run queue** | Antrian goroutine yang siap jalan (*runnable*). Ada antrian lokal per P dan satu antrian global. |
| **Work stealing** | P yang menganggur mencuri goroutine dari antrian P lain. |
| **Preemption** | Menghentikan paksa goroutine yang sedang jalan supaya goroutine lain kebagian giliran. |
| **Syscall** | Panggilan ke kernel OS, misalnya membaca file. Bisa memblok thread. |
| **Netpoller** | Komponen runtime yang memakai epoll/kqueue/IOCP untuk menunggu banyak koneksi jaringan sekaligus tanpa memblok thread. |
| **Context switch** | Berpindah dari satu pekerjaan yang sedang jalan ke pekerjaan lain. Thread OS: oleh kernel. Goroutine: oleh runtime Go, jauh lebih murah. |
| **CPU-bound** | Pekerjaan yang dibatasi kecepatan CPU (menghitung). |
| **I/O-bound** | Pekerjaan yang sebagian besar waktunya menunggu (jaringan, disk, database). |
| **cgroup** | Fitur Linux yang dipakai Docker/Kubernetes untuk membatasi CPU dan memori sebuah container. |

### Cek pemahaman

**1.** Kenapa program di bawah ini kadang tidak mencetak apa pun?

```go
func main() {
    go fmt.Println("hai")
}
```

<details><summary>Jawaban</summary>

Program berakhir saat `main` return, tanpa menunggu goroutine lain. Goroutine `fmt.Println` belum tentu sempat dijadwalkan. Tunggu dengan `sync.WaitGroup` (atau channel).

</details>

**2.** Apa salahnya pola berikut?

```go
for _, u := range users {
    go func() {
        wg.Add(1)
        defer wg.Done()
        kirim(u)
    }()
}
wg.Wait()
```

<details><summary>Jawaban</summary>

`wg.Add(1)` dipanggil di dalam goroutine. `wg.Wait()` bisa dieksekusi sebelum goroutine mana pun sempat memanggil `Add`, sehingga hitungan masih 0 dan `Wait` langsung return. Panggil `wg.Add(1)` sebelum `go`, atau pakai `wg.Go(...)`.

</details>

**3.** Laptop kamu punya 8 core. Kamu menjalankan 1.000 goroutine yang masing-masing menghitung SHA-256 dari data besar (murni CPU). Apakah lebih cepat daripada 8 goroutine yang membagi pekerjaan yang sama?

<details><summary>Jawaban</summary>

Tidak, kira-kira sama (atau sedikit lebih lambat karena overhead). Paling banyak hanya `GOMAXPROCS` = 8 goroutine yang benar-benar jalan bersamaan. Untuk pekerjaan CPU-bound, jumlah worker sekitar `GOMAXPROCS` sudah optimal.

</details>

**4.** Kenapa 10.000 goroutine yang masing-masing `time.Sleep(100ms)` bisa selesai dalam ~100ms walaupun hanya ada 10 CPU?

<details><summary>Jawaban</summary>

Goroutine yang tidur tidak memakai CPU. Runtime menyingkirkannya dari P sampai waktunya habis, jadi semua 10.000 bisa "tidur bersamaan". Yang terbatas oleh `GOMAXPROCS` hanya goroutine yang sedang *menjalankan kode*.

</details>

**5.** Apa beda concurrency dan parallelism dalam satu kalimat?

<details><summary>Jawaban</summary>

Concurrency adalah *menangani* banyak hal sekaligus (struktur program), parallelism adalah *mengerjakan* banyak hal pada detik yang sama (butuh banyak CPU). Program concurrent bisa berjalan di 1 CPU tanpa parallelism.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa tidak pakai thread OS saja?

Bahasa seperti Java (sebelum virtual thread) dan PHP-FPM memakai model "satu request = satu thread/proses". Masalahnya:

| | Thread OS | Goroutine |
|---|---|---|
| Stack awal | Dipesan 1–8 MB (tergantung OS/konfigurasi) | ~2 KB, tumbuh sesuai kebutuhan |
| Dibuat & dihancurkan oleh | Kernel (syscall) | Runtime Go (user space) |
| Context switch | Masuk kernel, simpan semua register, ganti page table bila beda proses: orde mikrodetik | Simpan beberapa register di user space: orde ratusan nanodetik |
| Jumlah realistis | Ribuan | Ratusan ribu sampai jutaan |
| Penjadwalan | Kernel tidak tahu apa-apa tentang channel atau mutex Go | Runtime tahu goroutine sedang menunggu apa |

Go memakai **M:N scheduling**: M goroutine dijalankan di atas N thread OS, dan runtime yang menjadi "kernel kecil" untuk goroutine. Poin terakhir di tabel itu penting: karena runtime tahu sebuah goroutine sedang menunggu channel, ia bisa langsung memindahkannya keluar dari thread tanpa melibatkan kernel.

---

## 2. Model G-M-P

Tiga entitas di `runtime/runtime2.go`:

- **G** (`runtime.g`): sebuah goroutine. Berisi stack, instruction pointer, status (`_Grunnable`, `_Grunning`, `_Gwaiting`, ...), dan info lain.
- **M** (`runtime.m`): sebuah thread OS. Hanya M yang benar-benar mengeksekusi instruksi CPU.
- **P** (`runtime.p`): konteks untuk menjalankan kode Go. Berisi **run queue lokal**, cache alokasi memori (`mcache`), dan state lain. Jumlah P = `GOMAXPROCS`.

Aturan utamanya: **M harus memegang P untuk menjalankan G.**

```
                      antrian global (sched.runq, dilindungi lock)
                      ┌───┬───┬───┐
                      │ G │ G │ G │ ...
                      └───┴───┴───┘
                            ▲  diambil sesekali
        ┌───────────────────┼───────────────────┐
        │                   │                   │
   ┌────┴────┐         ┌────┴────┐         ┌────┴────┐
   │   P0    │         │   P1    │         │   P2    │     jumlah P = GOMAXPROCS
   │ runnext │         │ runnext │         │ runnext │
   │ [G G G] │◄─curi───│ [     ] │         │ [G    ] │     run queue lokal (maks 256)
   └────┬────┘         └────┬────┘         └────┬────┘
        │                   │                   │
   ┌────┴────┐         ┌────┴────┐         ┌────┴────┐
   │   M0    │         │   M1    │         │   M2    │     thread OS
   │ jalan G │         │ mencari │         │ jalan G │
   └─────────┘         └─────────┘         └─────────┘

   M3 ── sedang di syscall, P-nya sudah dilepas (lihat bagian 6)
   M4 ── idle, tidur menunggu dibangunkan
```

Kenapa butuh P, bukan langsung G dan M? Desain awal Go (sebelum 1.1) hanya punya G dan M dengan **satu antrian global ber-lock**. Semua thread berebut lock yang sama, dan skalabilitasnya buruk. Dmitry Vyukov memperkenalkan P di Go 1.1: setiap P punya antrian lokal tanpa lock global, dan sumber daya per-P (seperti cache alokasi) tidak perlu dimiliki setiap M. Jumlah M bisa jauh lebih banyak dari P (misalnya karena banyak yang terblok di syscall), tapi hanya P yang dibatasi.

---

## 3. Run queue: runnext, lokal, global

Setiap P punya:

- **`runnext`**: satu slot khusus untuk goroutine yang **baru saja dibuat** atau baru dibangunkan oleh P ini.
- **Run queue lokal**: ring buffer berkapasitas **256** goroutine, bisa dibaca P lain tanpa lock global (memakai atomic).

Plus ada satu **run queue global** yang dilindungi `sched.lock`.

### Saat `go f()` dipanggil

```
1. G baru masuk runnext milik P saat ini.
2. G yang sebelumnya ada di runnext (jika ada) ditendang ke ekor antrian lokal.
3. Jika antrian lokal penuh (256): setengahnya (128) + G yang ditendang
   dipindah ke antrian global (runqputslow).
```

Kenapa `runnext`? Pola umum di Go adalah "goroutine A membuat goroutine B lalu menunggu B" (misalnya mengirim ke channel lalu menunggu jawaban). Menjalankan B segera berarti data yang baru disentuh A masih hangat di cache CPU.

### Saat P mencari pekerjaan (`findRunnable`, disederhanakan)

```
1. Setiap 61 kali penjadwalan: cek antrian global dulu (supaya global tidak kelaparan).
2. runnext.
3. Antrian lokal.
4. Antrian global (ambil beberapa sekaligus).
5. Netpoller: ada koneksi jaringan yang siap?
6. Curi dari P lain (work stealing).
7. Tidak ada apa-apa: lepas P, M tidur.
```

Angka 61 dipilih karena prima: menghindari pola sinkron dengan perilaku aplikasi yang periodik. Tanpa langkah 1, dua goroutine yang saling membangunkan lewat `runnext` bisa memonopoli P selamanya dan goroutine di antrian global tidak pernah jalan.

### Bukti: urutan dengan `runtime.Gosched`

```go
runtime.GOMAXPROCS(1)
var wg sync.WaitGroup
for _, nama := range []string{"A", "B"} {
    wg.Add(1)
    go func() {
        defer wg.Done()
        for i := range 3 {
            fmt.Println(nama, i)
            runtime.Gosched() // serahkan giliran
        }
    }()
}
wg.Wait()
```

Output (stabil di beberapa kali run, Go 1.26):

```
B 0
A 0
B 1
A 1
B 2
A 2
```

Kenapa **B duluan**, padahal A dibuat lebih dulu? Dengan satu P:

1. `go` A → A di `runnext`.
2. `go` B → B masuk `runnext`, A ditendang ke antrian lokal.
3. `main` blok di `wg.Wait()` → scheduler mengambil `runnext` = **B**.
4. B mencetak, lalu `Gosched` → B masuk **antrian global**.
5. Antrian lokal: A jalan, mencetak, `Gosched` → A ke global.
6. Lokal kosong → ambil dari global: B, lalu A, dan seterusnya.

> **Jangan bergantung pada urutan ini.** Ini detail implementasi yang bisa berubah, dan dengan GOMAXPROCS > 1 urutannya acak. Contoh ini hanya untuk menunjukkan bahwa `runnext` dan antrian itu nyata. Kode yang benar menyinkronkan dengan channel/mutex, bukan dengan asumsi urutan scheduling.

---

## 4. Work stealing

Kalau sebuah P kehabisan pekerjaan (runnext, lokal, global, dan netpoller kosong), M-nya menjadi **spinning thread**: ia memilih P lain secara acak dan mencuri **setengah** antrian lokalnya (dibulatkan ke atas, diambil dari kepala).

```
Sebelum:                          Sesudah P1 mencuri dari P0:
P0: [G1 G2 G3 G4 G5]              P0: [G4 G5]
P1: [ ]                           P1: jalankan G1, antrian [G2 G3]
```

Detail yang menarik:

- Pencurian memakai operasi atomic pada `runqhead`/`runqtail`, tanpa lock global.
- Urutan korban diacak supaya pencuri tidak semuanya menyerbu P yang sama.
- Pencuri juga bisa mengambil `runnext` korban, tapi hanya sebagai upaya terakhir dan setelah menunggu sebentar, karena goroutine di `runnext` biasanya akan segera dijalankan pemiliknya.
- Jumlah M yang spinning dibatasi (kurang lebih maksimal setengah dari P yang sibuk) supaya mencari pekerjaan tidak membakar CPU.

Hasilnya: beban otomatis tersebar. Kamu tidak perlu memikirkan "goroutine ini jalan di CPU mana". Di soal latihan terakhir kamu akan membuat simulasi kecil dari aturan run queue dan work stealing ini.

---

## 5. Preemption: kooperatif lalu asinkron

Scheduler perlu cara menghentikan goroutine yang terlalu lama memakai P. Thread **sysmon** (thread khusus runtime yang berjalan tanpa P) memeriksa secara periodik, dan menandai goroutine yang sudah jalan lebih dari **10ms** (`forcePreemptNS`) untuk di-preempt.

### Sebelum Go 1.14: kooperatif

Preemption hanya terjadi di **titik aman**, terutama di prolog fungsi (pemeriksaan stack). Akibatnya, loop yang tidak memanggil fungsi tidak pernah bisa dihentikan:

```go
runtime.GOMAXPROCS(1)
go func() {
    for {
    } // loop tanpa pemanggilan fungsi
}()
time.Sleep(10 * time.Millisecond)
fmt.Println("main tetap jalan")
```

Di Go modern output-nya:

```
main tetap jalan
```

Tapi kalau async preemption dimatikan (meniru perilaku Go ≤ 1.13):

```bash
$ GODEBUG=asyncpreemptoff=1 ./prog
# hang selamanya: P satu-satunya dimonopoli loop, main tidak pernah bangun
```

Program itu benar-benar hang (kami menghentikannya dengan `timeout`). Dengan GOMAXPROCS lebih dari 1 masalahnya tidak hilang. Saat GC butuh *stop the world*, ia harus menunggu semua goroutine berhenti, dan satu loop ketat bisa membuat seluruh program berhenti menunggu.

### Sejak Go 1.14: asynchronous preemption

sysmon mengirim **sinyal `SIGURG`** ke thread yang menjalankan goroutine tersebut. Signal handler memeriksa apakah posisi instruksi saat itu aman, lalu "menyuntikkan" pemanggilan ke fungsi runtime yang memindahkan goroutine kembali ke antrian. Kenapa `SIGURG`? Sinyal ini hampir tidak pernah dipakai aplikasi, dan default-nya diabaikan.

Konsekuensi praktis:

- Loop CPU-bound tidak lagi membekukan scheduler atau GC.
- Kamu mungkin melihat `EINTR` dari syscall di kode yang memakai `syscall` langsung atau cgo. Library standar sudah menangani retry-nya.
- Preemption **tidak** sama dengan pembatalan. Goroutine yang di-preempt akan dilanjutkan nanti. Untuk *menghentikan* pekerjaan, goroutine itu sendiri harus memeriksa sinyal berhenti (`ctx.Done()` atau channel `stop`). Soal 2 di latihan melatih ini.

---

## 6. Syscall blocking: P dilepas

Saat goroutine melakukan syscall yang bisa memblok (membaca file, `fsync`, cgo), **thread-nya ikut terblok di kernel**. Runtime tidak bisa menyelamatkan thread itu, tapi bisa menyelamatkan **P**-nya:

```
Sebelum syscall:          Syscall lama (> ~20µs):         Syscall selesai:
  M0 ── P0 ── G1            M0 ── G1 (blok di kernel)        M0 ── G1
                            M5 ── P0 ── G2 (lanjut kerja)    G1 coba ambil P kosong;
                                                             kalau tidak ada → G1 ke
                                                             antrian global, M0 tidur
```

1. `entersyscall`: G1 menandai P0 sedang "di syscall", tapi belum melepasnya (banyak syscall selesai sangat cepat).
2. Jika syscall belum selesai dalam satu siklus pemeriksaan **sysmon** (mulai dari 20µs), sysmon **merebut P0** (`retake`) dan memberikannya ke M lain (`handoffp`), membuat M baru bila perlu.
3. Saat syscall selesai (`exitsyscall`), G1 mencoba mendapatkan P lagi.

Inilah sebabnya jumlah thread proses Go bisa jauh lebih banyak dari `GOMAXPROCS`. `GOMAXPROCS` membatasi thread yang **menjalankan kode Go**, bukan thread yang terblok di syscall.

**Jebakan production:** ribuan goroutine yang bersamaan melakukan I/O disk yang lambat (misalnya ke NFS yang macet) atau cgo yang blocking bisa menciptakan ribuan thread. Batas default-nya **10.000 thread** (`debug.SetMaxThreads`). Kalau terlampaui, program crash dengan `runtime: program exceeds 10000-thread limit`. Batasi concurrency untuk operasi semacam ini (lihat topik Pola: Semaphore).

---

## 7. Netpoller: kenapa ribuan koneksi HTTP murah

Untuk **socket jaringan**, Go tidak memakai syscall blocking. Semua socket dibuat dalam mode **non-blocking** dan didaftarkan ke **netpoller** (epoll di Linux, kqueue di macOS/BSD, IOCP di Windows).

```
G membaca dari koneksi:
  read(fd) → EAGAIN (belum ada data)
     │
     ▼
  G di-park (status waiting), dicatat "menunggu fd 42 siap dibaca"
  M dan P langsung menjalankan G lain       ← thread TIDAK terblok
     │
     ...  data tiba di kernel ...
     ▼
  netpoller (epoll_wait / kqueue) melaporkan fd 42 siap
  G ditandai runnable dan masuk run queue → read(fd) lagi, kali ini berhasil
```

`net/http` membuat **satu goroutine per koneksi** (`go c.serve(connCtx)` di `net/http/server.go`). Kode handler-mu terlihat blocking dan sinkron (`r.Body.Read`, `db.QueryContext`), tapi di bawahnya setiap "blok" hanyalah goroutine yang di-park di netpoller. 10.000 koneksi idle = 10.000 goroutine yang di-park (~puluhan MB) + **beberapa thread saja**.

Ini memberikan yang terbaik dari dua dunia:

- **Model pemrograman sederhana**: kode lurus dari atas ke bawah, tanpa callback atau `async/await`.
- **Efisiensi event loop**: di bawahnya sama dengan Node.js atau nginx, satu thread menunggu ribuan socket sekaligus.

Yang **tidak** lewat netpoller: file biasa di disk (di Linux, epoll tidak mendukung file reguler), DNS resolver berbasis cgo, dan panggilan cgo. Semuanya masuk jalur syscall blocking di bagian 6.

Timer (`time.Sleep`, `time.After`, `context.WithTimeout`) juga dikelola runtime per P, bukan dengan thread terpisah. Itulah sebabnya 10.000 goroutine yang tidur di contoh Dasar tidak butuh 10.000 thread.

---

## 8. GOMAXPROCS dan container (Go 1.25+)

### Masalah lama

Sebelum Go 1.25, default `GOMAXPROCS` = `runtime.NumCPU()` = jumlah CPU **mesin host**. Di Kubernetes, pod dengan `limits.cpu: 2` yang berjalan di node 64 core akan mendapat `GOMAXPROCS=64`. Akibatnya:

- 64 thread berebut kuota CPU 2 core (CFS quota).
- Kuota habis di awal setiap periode 100ms, lalu **seluruh proses di-throttle** sampai periode berikutnya.
- Gejalanya: latensi p99 melonjak puluhan milidetik tanpa CPU terlihat penuh.

Solusi lama yang sangat populer adalah `import _ "go.uber.org/automaxprocs"`, atau menyetel env `GOMAXPROCS` manual di manifest.

### Sejak Go 1.25: container-aware

Di Linux, runtime membaca batas CPU cgroup (`cpu.max` di cgroup v2, `cpu.cfs_quota_us`/`cpu.cfs_period_us` di v1) dan memakai nilai **minimum** dari: jumlah CPU logis, CPU affinity mask, dan batas cgroup.

Detail dari dokumentasi `runtime.GOMAXPROCS`:

- Batas pecahan **dibulatkan ke atas**: `limits.cpu: 1.5` → `GOMAXPROCS=2`.
- Tidak akan kurang dari **2**, kecuali mesinnya memang hanya punya 1 CPU.
- Yang dipakai adalah **CPU limit**, bukan **CPU request**.
- Runtime **memperbarui** nilainya secara periodik (paling sering sekali per detik) jika limit berubah, misalnya karena in-place pod resize.
- Menyetel env `GOMAXPROCS` atau memanggil `runtime.GOMAXPROCS(n)` **mematikan** pembaruan otomatis. `runtime.SetDefaultGOMAXPROCS()` mengembalikannya.
- Perilaku ini aktif hanya jika `go.mod` menyatakan `go 1.25` atau lebih baru. Bisa dimatikan dengan `GODEBUG=containermaxprocs=0` dan `GODEBUG=updatemaxprocs=0`.

Implikasi praktis: untuk service Go 1.25+, **hapus `automaxprocs`** dan jangan menyetel `GOMAXPROCS` manual kecuali punya alasan terukur. Pod tanpa CPU limit (hanya request) tetap mendapat jumlah CPU node.

### Kapan mengubah GOMAXPROCS manual?

Jarang. Contoh yang sah: benchmark yang ingin mengukur skalabilitas (`go test -cpu 1,2,4,8`), atau proses yang sengaja dibatasi supaya tidak mengganggu proses lain di mesin yang sama. `runtime.GOMAXPROCS(n)` memicu *stop the world*, jadi jangan dipanggil di hot path.

---

## 9. Biaya goroutine dan pertumbuhan stack

Goroutine dimulai dengan stack kecil: minimum **2 KB** (`stackMin = 2048` di `runtime/stack.go`). Sejak Go 1.19, runtime bisa memulai dengan stack yang lebih besar berdasarkan **rata-rata pemakaian stack** goroutine yang diamati saat GC (`GODEBUG=adaptivestackstart`, aktif secara default). Untuk program dengan goroutine yang sangat dangkal, hasilnya tetap 2 KB, seperti pengukuran di bagian Dasar.

Saat butuh lebih, stack **tumbuh dengan disalin**:

```
1. Prolog setiap fungsi membandingkan stack pointer dengan batas (stackguard).
2. Jika tidak cukup → morestack → alokasi stack baru 2x lebih besar.
3. Seluruh isi stack disalin, dan pointer yang menunjuk ke dalam stack disesuaikan.
4. Stack juga bisa MENYUSUT saat GC jika pemakaiannya < 1/4.
```

Batas maksimum stack adalah **1 GB** di sistem 64-bit. Rekursi tanpa ujung berakhir dengan `fatal error: stack overflow` (`goroutine stack exceeds 1000000000-byte limit`), bukan segfault.

Karena stack bisa pindah, Go **tidak** mengizinkan pointer ke stack disimpan di luar kendali runtime (inilah salah satu alasan aturan ketat cgo tentang pointer).

Biaya lain yang perlu diingat:

- Membuat goroutine butuh alokasi struct `g` (atau mengambil dari cache goroutine mati) dan stack. Murah, tapi bukan nol: ratusan nanodetik sampai mikrodetik.
- Goroutine yang **tidak pernah selesai** menahan stack-nya dan semua objek yang direferensikan stack itu. Inilah goroutine leak.
- Tidak ada goroutine ID publik dan tidak ada cara "membunuh" goroutine dari luar. Ini disengaja: goroutine harus dihentikan secara kooperatif lewat `context` atau channel.

**Jebakan production:** "goroutine murah" sering diartikan "boleh spawn tanpa batas". Handler yang membuat satu goroutine per item dari input user (`for _, id := range req.IDs { go fetch(id) }`) bisa membuat jutaan goroutine dari satu request jahat, dan jutaan koneksi ke downstream. Murah per buah, mahal kalau tak terbatas. Batasi dengan worker pool atau semaphore (topik 3).

---

## 10. Fungsi `runtime` yang (jarang) kamu butuhkan

| Fungsi | Kegunaan | Kapan dipakai |
|---|---|---|
| `runtime.NumGoroutine()` | Jumlah goroutine hidup | Metrik dan deteksi leak di test |
| `runtime.GOMAXPROCS(0)` | Membaca jumlah P | Menentukan jumlah worker CPU-bound |
| `runtime.NumCPU()` | CPU logis yang bisa dipakai proses | Informasi; untuk worker, pakai `GOMAXPROCS(0)` |
| `runtime.Gosched()` | Menyerahkan giliran; goroutine masuk antrian global | Hampir tidak pernah perlu sejak async preemption |
| `runtime.LockOSThread()` | Mengikat goroutine ke thread saat ini | Library C yang butuh thread-local state, OpenGL, namespace Linux |
| `debug.SetMaxThreads(n)` | Mengubah batas 10.000 thread | Hampir tidak pernah; lebih baik batasi syscall |

`runtime.Gosched` dulu dipakai untuk "memberi napas" goroutine lain dalam loop panjang. Sejak Go 1.14 itu tidak lagi diperlukan untuk kebenaran. Jika kamu melihatnya di kode baru, biasanya ia menutupi masalah sinkronisasi yang sebenarnya, misalnya busy-wait yang seharusnya memakai channel.

---

## 11. Observability: melihat scheduler bekerja

### GODEBUG=schedtrace

```bash
GODEBUG=schedtrace=1000 ./server   # cetak ringkasan setiap 1000ms ke stderr
```

Program yang menjalankan 8 goroutine CPU-bound dengan `GOMAXPROCS=4` menghasilkan (Go 1.26):

```
SCHED 0ms: gomaxprocs=4 idleprocs=2 threads=3 spinningthreads=1 needspinning=0 idlethreads=0 runqueue=0 [ 0 0 0 0 ] schedticks=[ 0 0 0 0 ]
SCHED 1001ms: gomaxprocs=4 idleprocs=0 threads=6 spinningthreads=0 needspinning=1 idlethreads=1 runqueue=2 [ 0 1 0 1 ] schedticks=[ 44 43 45 46 ]
SCHED 2011ms: gomaxprocs=4 idleprocs=0 threads=6 spinningthreads=0 needspinning=1 idlethreads=1 runqueue=3 [ 0 0 0 1 ] schedticks=[ 86 85 87 88 ]
```

| Field | Arti | Tanda bahaya |
|---|---|---|
| `gomaxprocs` | Jumlah P | Tidak sesuai CPU limit container |
| `idleprocs` | P yang menganggur | 0 terus-menerus = CPU jenuh |
| `threads` | Jumlah M (thread OS) | Terus naik = banyak syscall/cgo blocking |
| `spinningthreads` | M yang sedang mencari pekerjaan | |
| `idlethreads` | M yang tidur | |
| `runqueue` | Panjang antrian global | Terus besar = goroutine menunggu CPU |
| `[ 0 1 0 1 ]` | Panjang antrian lokal setiap P | Angka besar = backlog pekerjaan |
| `schedticks` | Jumlah penjadwalan per P | Naik ~44 per detik di sini: tiap goroutine CPU-bound jalan sekitar 20ms sebelum di-preempt (minimal 10ms `forcePreemptNS`, ditambah jeda sampai sysmon memeriksa) |

Tambahkan `scheddetail=1` (`GODEBUG=schedtrace=1000,scheddetail=1`) untuk melihat status setiap G, M, dan P. Output-nya sangat panjang, jadi pakai hanya saat mendiagnosis.

### Alat lain

- **`go tool trace`**: rekam dengan `runtime/trace` atau `go test -trace trace.out`, lalu lihat timeline per P: kapan goroutine jalan, terblok, di-preempt, dan GC. Ini alat terbaik untuk masalah latensi.
- **pprof goroutine** (`/debug/pprof/goroutine?debug=2`): stack semua goroutine. Ribuan goroutine dengan stack yang sama = leak atau antrian macet.
- **Metrik `runtime/metrics`**: `/sched/latencies:seconds` (berapa lama goroutine menunggu di run queue sebelum jalan) dan `/sched/goroutines:goroutines`. Bagus untuk dashboard production.

---

## 12. Jebakan production

| Gejala | Penyebab | Solusi |
|---|---|---|
| p99 latensi melonjak di Kubernetes, CPU tidak penuh | GOMAXPROCS > CPU limit, kena CFS throttling (Go < 1.25 atau GOMAXPROCS di-hardcode) | Upgrade ke 1.25+ dan hapus override, atau setel sesuai limit |
| Thread OS ribuan, crash `exceeds 10000-thread limit` | Banyak goroutine di syscall/cgo blocking (disk lambat, NFS, cgo) | Batasi concurrency operasi blocking |
| Memori naik pelan, `NumGoroutine` terus bertambah | Goroutine leak: menunggu channel/lock yang tak pernah datang | `context` + timeout, pastikan setiap goroutine punya jalan keluar |
| Satu request membuat server OOM | Spawn goroutine per item input tanpa batas | Worker pool / semaphore |
| Tes concurrency lulus di laptop, gagal di CI 2 core | Kode bergantung pada urutan scheduling atau `time.Sleep` sebagai sinkronisasi | Sinkronkan dengan channel/WaitGroup; pakai `testing/synctest` |
| Pekerjaan berat tidak bisa dibatalkan | Loop CPU-bound tidak memeriksa `ctx.Done()` | Periksa `ctx.Err()` setiap N iterasi |
| `runqueue` global dan `/sched/latencies` tinggi | CPU jenuh: lebih banyak pekerjaan CPU daripada P | Profiling CPU, scale out, atau kurangi pekerjaan |

---

## 13. Checklist best practice

1. **Setiap goroutine punya pemilik** yang menunggunya (`WaitGroup`, `errgroup`) dan **jalan keluar** (`ctx.Done()`, channel tertutup).
2. **Pakai `wg.Go`** (Go 1.25+) atau panggil `wg.Add` sebelum `go`.
3. **Pekerjaan CPU-bound**: jumlah worker ≈ `runtime.GOMAXPROCS(0)`, bukan `NumCPU()`.
4. **Pekerjaan I/O-bound**: goroutine per tugas boleh, tapi **batasi** jumlahnya bila tugas datang dari input luar.
5. **Jangan sinkronisasi dengan `time.Sleep`** atau asumsi urutan scheduling.
6. **Jangan hardcode GOMAXPROCS** di Go 1.25+; biarkan runtime membaca batas container.
7. **Loop panjang memeriksa pembatalan** secara periodik.
8. **Batasi operasi yang memblok thread** (cgo, file I/O masif).
9. **Pantau** `NumGoroutine`, jumlah thread, dan `/sched/latencies:seconds` di production.
10. **Hindari `runtime.Gosched` dan `LockOSThread`** kecuali tahu persis alasannya.

---

## Ringkasan

- Goroutine adalah thread ringan yang dijadwalkan runtime Go (M:N). Stack awal ~2 KB yang tumbuh dengan disalin, sampai maksimal 1 GB.
- **G** = goroutine, **M** = thread OS, **P** = konteks eksekusi (jumlahnya `GOMAXPROCS`). M harus memegang P untuk menjalankan G.
- Setiap P punya `runnext` + antrian lokal (256). Ada satu antrian global yang dicek setiap 61 penjadwalan. P yang menganggur **mencuri setengah** antrian P lain.
- Preemption asinkron (Go 1.14+, sinyal `SIGURG`, setelah ~10ms) mencegah loop ketat memonopoli P. Tapi preemption bukan pembatalan.
- Syscall blocking: P dilepas dan diberikan ke M lain, sehingga jumlah thread bisa > GOMAXPROCS (batas 10.000).
- Socket jaringan lewat **netpoller** (epoll/kqueue/IOCP): goroutine di-park, thread tidak terblok. Inilah kenapa satu goroutine per koneksi HTTP itu murah.
- Go 1.25+: default GOMAXPROCS mengikuti CPU limit cgroup (dibulatkan ke atas, minimum 2) dan diperbarui otomatis.
- Diagnosis dengan `GODEBUG=schedtrace=1000`, `go tool trace`, pprof goroutine, dan `runtime/metrics`.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

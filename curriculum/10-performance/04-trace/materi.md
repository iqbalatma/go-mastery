# Execution Tracer

pprof menjawab "**di mana** waktu dan memori dihabiskan" dengan cara menjumlahkan sampel. Tapi ada pertanyaan yang tidak bisa dijawab penjumlahan: "kenapa request **yang ini** lambat padahal CPU menganggur?", "kenapa 8 worker hanya memakai 1 core?", "apa yang terjadi tepat sebelum p99 melonjak?". Untuk itu Go punya **execution tracer**: rekaman kronologis setiap kejadian penting di runtime, per goroutine, per nanodetik.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan beda execution trace dan profil pprof.
- **(Dasar)** Merekam trace dengan `go test -trace`, `runtime/trace`, dan `/debug/pprof/trace`, lalu membukanya dengan `go tool trace`.
- **(Dasar)** Menambahkan anotasi: task, region, dan log.
- Membaca apa yang terlihat di trace: status goroutine, GC, syscall, network blocking, latensi scheduler.
- Membuat profil turunan dari trace (`go tool trace -pprof=sched|net|sync|syscall`).
- Memakai **flight recorder** (`trace.FlightRecorder`, Go 1.25) untuk menangkap kejadian langka di production.
- Memilih alat yang tepat: trace atau pprof.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Semua output berasal dari run nyata di **Apple M4 (darwin/arm64, 10 core), Go 1.26.0**.

---

## 🌱 Dasar

### Analogi: statistik vs rekaman CCTV

CPU profile seperti **laporan bulanan**: "70% waktu karyawan dihabiskan di ruang rapat". Berguna, tapi kamu tidak tahu **kapan** dan **kenapa**.

Execution trace seperti **rekaman CCTV** dengan cap waktu: "pukul 10:03:12.004 Andi menunggu lift, 10:03:12.090 lift datang, 10:03:12.091 Andi masuk ruang rapat, ...". Kamu bisa memutar ulang dan melihat urutan kejadian untuk **satu** orang di **satu** momen.

| | pprof (CPU/heap/block) | Execution trace |
|---|---|---|
| Bentuk data | Jumlah/sampel per stack | Urutan kejadian dengan timestamp |
| Pertanyaan | "Fungsi mana yang mahal secara total?" | "Apa yang terjadi pada goroutine X dari t1 ke t2?" |
| Waktu menunggu | Sebagian (block/mutex profile) | Ya: setiap blokir, wake-up, dan jadwal ulang |
| Ukuran file | Kecil (KB) | Besar (MB per detik untuk program sibuk) |
| Durasi rekaman | 30 detik wajar | Beberapa detik saja |

### Apa saja yang dicatat

Tracer mencatat kejadian runtime, antara lain:

- Goroutine **dibuat, mulai jalan, berhenti, selesai**, beserta alasannya: menunggu channel, `select`, mutex, network, syscall, dipreempt, dll.
- **Processor (P)** mana yang menjalankan goroutine mana.
- **GC:** kapan mulai, fase STW, mark assist, sweep.
- **Syscall** dan **network poller**: kapan goroutine masuk/keluar.
- Ukuran heap dan metrik runtime lain secara berkala.
- **Anotasi milikmu**: task, region, log.

### Cara 1: dari test

```bash
go test -run TestWeb -trace trace.out ./...
go tool trace trace.out
```

`go tool trace` membuka web UI di browser. Untuk test kecil di topik ini (20 goroutine × 20 request HTTP ke `httptest.Server`), file `trace.out` berukuran **590 KB**.

### Cara 2: dari kode

```go
f, _ := os.Create("trace.out")
defer f.Close()
if err := trace.Start(f); err != nil {   // package runtime/trace
    log.Fatal(err)
}
defer trace.Stop()

runBatchJob()
```

Hanya satu `trace.Start` boleh aktif per proses. Memanggilnya dua kali menghasilkan error:

```
execution tracer already enabled
```

### Cara 3: dari server

Jika `net/http/pprof` terpasang (di port admin, lihat topik pprof):

```bash
curl -o trace.out 'http://127.0.0.1:6060/debug/pprof/trace?seconds=5'
go tool trace trace.out
```

Lima detik biasanya cukup. Trace yang lebih panjang menghasilkan file besar dan UI yang lambat.

### Anotasi: task, region, log

Tanpa anotasi, trace hanya berisi kejadian runtime. Dengan anotasi, kamu bisa menghubungkan kejadian ke **logika bisnis**:

```go
func handleOrder(ctx context.Context, id string) {
    ctx, task := trace.NewTask(ctx, "order")   // satu unit kerja logis
    defer task.End()

    trace.Log(ctx, "orderID", id)              // catatan dengan cap waktu

    trace.WithRegion(ctx, "validate", func() { // potongan waktu di goroutine ini
        validate(ctx, id)
    })
    trace.WithRegion(ctx, "save", func() {
        save(ctx, id)
    })
}
```

- **Task**: satu operasi logis (request, job), bisa melintasi banyak goroutine lewat `ctx`. `go tool trace` menampilkan distribusi latensi per tipe task.
- **Region**: rentang waktu di **satu goroutine** ("validasi", "query DB").
- **Log**: pesan pendek dengan kategori, tertempel di task.

Program contoh di atas, dijalankan untuk 3 order paralel, lalu di-dump dengan `go tool trace -d=parsed trace.out` (potongan):

```
M=8672334592 P=8 G=40 TaskBegin Time=11013687786688 ID=1 Parent=18446744073709551615 Type="order"
M=6136295424 P=9 G=39 Log Time=11013687790400 Task=2 Category="orderID" Message="ord-1"
M=8672334592 P=8 G=40 RegionBegin Time=11013687790912 Task=1 Type="validate"
M=6135148544 P=7 G=38 RegionEnd Time=11013690063872 Task=3 Type="validate"
M=6135148544 P=7 G=38 RegionBegin Time=11013690064960 Task=3 Type="save"
```

Setiap baris mencatat M (thread OS), P (processor), G (goroutine), dan timestamp nanodetik. Tidak perlu menghafal format ini; web UI menampilkannya secara visual.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Execution trace** | Rekaman kronologis kejadian runtime Go. |
| **Event** | Satu kejadian tercatat: goroutine berubah status, GC mulai, syscall, log, ... |
| **G, M, P** | Goroutine; thread OS (machine); processor (slot eksekusi, jumlahnya GOMAXPROCS). |
| **Runnable** | Goroutine siap jalan tapi sedang menunggu giliran di P. |
| **Scheduler latency** | Waktu dari runnable sampai benar-benar running. |
| **Task** | Unit kerja logis buatanmu (`trace.NewTask`), bisa lintas goroutine. |
| **Region** | Rentang waktu bernama di satu goroutine (`trace.WithRegion`). |
| **Flight recorder** | Mode tracer yang menyimpan beberapa detik terakhir di memori, lalu di-snapshot saat diperlukan. |
| **Off-CPU time** | Waktu goroutine tidak memakai CPU (menunggu). Tidak terlihat di CPU profile, terlihat di trace. |

### Cek pemahaman

**1.** Endpoint kamu lambat (p99 800 ms) tapi CPU profile hampir kosong. Kenapa CPU profile tidak membantu, dan apa yang bisa membantu?

<details><summary>Jawaban</summary>

CPU profile hanya melihat waktu on-CPU. Request yang lambat karena menunggu (network, lock, channel, scheduler) tidak memakan CPU. Execution trace (atau block profile) menunjukkan di mana dan berapa lama goroutine menunggu.

</details>

**2.** Kenapa jangan merekam trace selama 10 menit di production?

<details><summary>Jawaban</summary>

Trace mencatat setiap kejadian, sehingga ukurannya besar (ratusan MB bahkan GB untuk service sibuk) dan UI menjadi sangat lambat. Rekam beberapa detik di sekitar masalah, atau pakai flight recorder.

</details>

**3.** Apa beda task dan region?

<details><summary>Jawaban</summary>

Task adalah unit kerja logis yang bisa melintasi banyak goroutine (dibawa lewat `ctx`). Region adalah rentang waktu di satu goroutine, harus dimulai dan diakhiri di goroutine yang sama, dan biasanya berada di dalam sebuah task.

</details>

**4.** Bolehkah dua `trace.Start` berjalan bersamaan?

<details><summary>Jawaban</summary>

Tidak. Yang kedua mengembalikan error `execution tracer already enabled`. (Flight recorder adalah pengecualian: ia boleh aktif bersamaan dengan satu `trace.Start`.)

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Cara kerja tracer

```
   goroutine / scheduler / GC / syscall
              │  (titik instrumentasi di runtime)
              ▼
   buffer per-M (tanpa lock) ──► batch ──► goroutine penulis ──► io.Writer
                                                                (file, HTTP, buffer)
   Format: "go 1.26 trace\x00\x00\x00" + batch event terkompresi (varint)
           + tabel string + tabel stack
```

- Instrumentasi ada di runtime: setiap perubahan status goroutine, awal/akhir GC, syscall, dll., menulis event kecil ke buffer milik thread.
- String (nama task, region, kategori log) disimpan sekali di **tabel string**. Itulah kenapa test di Latihan bisa memeriksa anotasi cukup dengan mencari string di byte trace.
- Stack trace disimpan untuk banyak event (misalnya saat goroutine blok), sehingga kamu bisa melihat **di baris mana** goroutine menunggu.

### Overhead

Tracer Go ditulis ulang di Go 1.21–1.22. Blog resmi Go ("More powerful Go execution traces", 2024) menyebut overhead CPU turun dari 10–20% menjadi sekitar 1–2% untuk banyak aplikasi, berkat unwinding stack yang lebih murah (frame pointer), dan trace dipecah menjadi potongan yang bisa diproses terpisah. Angka ini klaim dokumentasi, bukan hasil pengukuran di topik ini. Yang **diukur** di sini: trace 590 KB untuk test HTTP singkat, berisi ~90.000 event.

---

## 2. Apa yang terlihat di trace

Isi trace test HTTP tadi, dihitung dari `go tool trace -d=parsed`:

```
46574 StateTransition      ← perubahan status goroutine / P
29825 Metric               ← ukuran heap, GOMAXPROCS, dll.
 7246 RangeBegin / RangeEnd ← rentang runtime (GC, mark assist, sweep, STW)
  517 Label
```

Transisi status goroutine terbanyak beserta alasannya:

```
12640 Runnable->Running
 8163 Waiting->Runnable
 4365 Running->Syscall
 4287 Syscall->Running
 2980 Running->Runnable Reason="runtime.Gosched"
 1977 Running->Waiting  Reason="GC mark assist wait for work"
 1702 Running->Waiting  Reason="select"
 1495 Running->Waiting  Reason="sync"
 1330 Running->Waiting  Reason="network"
  695 Running->Runnable Reason="preempted"
  413 Running->Waiting  Reason="chan receive"
  400 Running->Waiting  Reason="sync.(*Cond).Wait"
```

Rentang runtime yang tercatat:

```
3714 GC mark assist
3300 GC incremental sweep
  77 stop-the-world (GC sweep termination)
  77 stop-the-world (GC mark termination)
  77 GC concurrent mark phase
   1 stop-the-world (start trace)
```

Dari angka ini saja kita belajar: handler test ini sangat boros alokasi (77 siklus GC dalam test singkat, ribuan mark assist yang langsung membebani goroutine handler). Kaitkan dengan topik 02 dan 03.

### Status goroutine

```
              go f()
                │
                ▼
   NotExist ─► Runnable ──────► Running ──────► NotExist (selesai)
                 ▲  ▲             │  │  │
                 │  └─ preempted ─┘  │  └──► Syscall ──► Running
                 │                   ▼
                 └──── wake-up ── Waiting (channel, select, mutex,
                                           network, sleep, GC assist, ...)
```

Pertanyaan yang dijawab trace:

- **Waiting → Runnable → Running** lama di bagian "Runnable"? Itu **latensi scheduler**: semua P sibuk, atau GOMAXPROCS terlalu kecil (misalnya batas CPU container).
- **Running → Waiting "network"** lalu lama? Menunggu jaringan/dependency.
- **Running → Waiting "sync"** atau **"chan receive"** sering? Contention atau pipeline yang tidak seimbang.
- **Banyak "GC mark assist"**? Alokasi terlalu cepat; goroutine handler ikut bekerja untuk GC.

---

## 3. `go tool trace`: tampilan yang penting

`go tool trace trace.out` membuka web UI. Halaman utamanya berisi tautan ke beberapa tampilan:

| Tampilan | Gunanya |
|---|---|
| **View trace by proc** | Timeline per P: goroutine mana yang jalan di setiap processor, GC, STW. Cek apakah semua core terpakai. |
| **View trace by thread** | Timeline per thread OS; berguna untuk syscall dan cgo. |
| **Goroutine analysis** | Daftar goroutine per fungsi awal, dengan rincian waktu: eksekusi, menunggu sync, network, syscall, scheduler. |
| **Network / Synchronization / Syscall blocking profile** | Profil pprof turunan dari trace. |
| **Scheduler latency profile** | Di mana goroutine menunggu untuk dijadwalkan. |
| **User-defined tasks** | Distribusi latensi per tipe task; klik untuk melihat task terlambat beserta event-nya. |
| **User-defined regions** | Distribusi durasi per tipe region. |
| **Minimum mutator utilization (MMU)** | Seberapa banyak CPU tersedia untuk program (bukan GC) di jendela waktu tertentu. Bagus untuk menilai dampak GC ke latensi. |

Menurut bantuan `go tool trace`, timeline viewer berasal dari proyek Chrome/Chromium dan paling teruji di browser itu. Navigasi: `W`/`S` zoom, `A`/`D` geser.

### Profil turunan tanpa browser

```bash
go tool trace -pprof=sched trace.out > sched.pprof   # latensi scheduler
go tool trace -pprof=net   trace.out > net.pprof     # menunggu network
go tool trace -pprof=sync  trace.out > sync.pprof    # menunggu sinkronisasi
go tool trace -pprof=syscall trace.out > sys.pprof
go tool pprof -top net.pprof
```

Output nyata dari trace test HTTP:

```
$ go tool pprof -top -nodecount=5 net.pprof
Type: delay
Showing nodes accounting for 1752.30ms, 99.67% of 1758.02ms total
      flat  flat%   sum%        cum   cum%
 1706.34ms 97.06% 97.06%  1706.34ms 97.06%  internal/poll.(*FD).Read
   45.96ms  2.61% 99.67%    45.96ms  2.61%  internal/poll.(*FD).Accept
         0     0% 99.67%  1062.33ms 60.43%  bufio.(*Reader).Peek
```

```
$ go tool pprof -top -nodecount=8 sched.pprof
Type: delay
Showing nodes accounting for 227.49ms, 85.09% of 267.35ms total
      flat  flat%   sum%        cum   cum%
   81.88ms 30.63% 30.63%    81.88ms 30.63%  runtime.systemstack_switch
   49.78ms 18.62% 49.25%    49.78ms 18.62%  runtime.traceLocker.stack
   41.95ms 15.69% 64.94%   101.36ms 37.91%  runtime.gcMarkDone
   14.33ms  5.36% 70.29%    34.82ms 13.02%  runtime.gcStart
   13.72ms  5.13% 80.72%    69.28ms 25.91%  strings.Repeat
```

Satuannya **delay** (total waktu menunggu, dijumlahkan dari semua goroutine), bukan waktu CPU. Total network delay 1,76 detik dalam test yang hanya berjalan sebentar: itu jumlah dari banyak goroutine yang menunggu bersamaan (koneksi keep-alive yang idle membaca `FD.Read`). Profil scheduler menunjukkan goroutine sering tertunda di sekitar GC (`gcMarkDone`, `gcStart`) dan alokasi (`strings.Repeat`).

Ada juga mode debug: `go tool trace -d=parsed trace.out` mencetak semua event sebagai teks, berguna untuk skrip atau ketika browser tidak tersedia.

---

## 4. Anotasi secara detail

### Task

```go
ctx, task := trace.NewTask(ctx, "http.request")
defer task.End()
```

- Jika `ctx` sudah membawa task, task baru menjadi **subtask**.
- Task dibawa lewat `context`. Goroutine lain yang menerima `ctx` yang sama dan membuat region/log akan terhubung ke task itu. Inilah yang membuat task bisa melintasi goroutine.
- **Tipe task harus terbatas jumlahnya.** Dokumentasi `NewTask` menyebut tool analisis boleh berasumsi jumlah tipe unik terbatas. Pakai `"http.request"` atau nama route (`"GET /orders/{id}"`), jangan path mentah (`"/orders/123"`). Detail spesifik taruh di `trace.Log`.
- Jika `End` dipanggil berkali-kali, hanya yang pertama dihitung.

### Region

```go
trace.WithRegion(ctx, "db.query", func() { rows, err = db.QueryContext(ctx, q) })

// atau bentuk manual:
r := trace.StartRegion(ctx, "render")
defer r.End()
```

- Region **harus dimulai dan diakhiri di goroutine yang sama**, dan bersarang dengan benar (seperti stack). Region yang "bocor" ke goroutine lain menghasilkan trace yang tidak valid untuk region itu.
- Region tanpa task tetap tercatat, tapi tidak masuk analisis per task.

### Log

```go
trace.Log(ctx, "orderID", id)
trace.Logf(ctx, "retry", "attempt=%d", n)
```

Log menempel pada task di `ctx` dan muncul di timeline. Gunakan untuk ID yang membantu korelasi dengan log aplikasi.

### Biaya anotasi saat tracing mati

Fungsi anotasi sangat murah ketika tracer tidak aktif: runtime hanya memeriksa flag. `trace.IsEnabled()` bisa dipakai untuk menghindari pekerjaan mahal yang hanya diperlukan untuk anotasi (misalnya memformat string besar untuk `Logf`).

### Hubungan dengan OpenTelemetry

Task/region Go bersifat **lokal untuk satu proses** dan level runtime. Distributed tracing (OpenTelemetry, topik observability) bersifat **lintas service**. Keduanya saling melengkapi: OTel memberi tahu service mana yang lambat, execution trace memberi tahu kenapa goroutine di service itu lambat. Middleware bisa memasang keduanya sekaligus.

---

## 5. Flight recorder (Go 1.25)

Masalah klasik: latensi melonjak **sesekali**, misalnya sekali per jam. Merekam trace terus-menerus terlalu mahal, dan saat kamu sempat menjalankan `curl /debug/pprof/trace`, momennya sudah lewat.

**Flight recorder** seperti kotak hitam pesawat: tracer berjalan terus, tapi hanya **beberapa detik terakhir** yang disimpan di buffer melingkar di memori. Saat program mendeteksi sesuatu yang aneh, ia memanggil `WriteTo` dan mendapatkan trace tepat **sebelum dan saat** kejadian.

API di Go 1.25+ (diverifikasi dengan `go doc runtime/trace`):

```go
fr := trace.NewFlightRecorder(trace.FlightRecorderConfig{
    MinAge:   5 * time.Second, // simpan minimal 5 detik terakhir (petunjuk)
    MaxBytes: 16 << 20,        // tapi maksimal ~16 MiB (petunjuk, menang atas MinAge)
})
if err := fr.Start(); err != nil {
    log.Fatal(err)
}
defer fr.Stop()

// di middleware, setelah request selesai:
if elapsed > 500*time.Millisecond {
    f, _ := os.Create(fmt.Sprintf("slow-%d.trace", time.Now().Unix()))
    fr.WriteTo(f)
    f.Close()
}
```

Perilaku yang diuji di mesin ini:

```
WriteTo sebelum Start: cannot snapshot a disabled flight recorder
Start: <nil> Enabled: true
Start recorder kedua: flight recorder already enabled
trace.Start bersamaan: <nil>
WriteTo: n=11156 err=<nil> header="go 1.26 trace\x00\x00\x00"
Enabled setelah Stop: false
WriteTo setelah Stop: cannot snapshot a disabled flight recorder
```

Aturan penting:

- Saat ini hanya **satu flight recorder** boleh aktif per program, tapi ia boleh berjalan bersamaan dengan satu `trace.Start` biasa.
- **Hanya satu `WriteTo` boleh berjalan pada satu waktu**; panggilan bersamaan mendapat error. Lindungi dengan mutex dan batasi jumlah dump (Soal 4), supaya badai request lambat tidak menghasilkan ratusan file.
- Snapshot ditulis dalam format trace biasa, dibuka dengan `go tool trace`.
- Biayanya adalah overhead tracer yang selalu menyala ditambah memori buffer. Ukur di service-mu sebelum menyalakannya permanen.

---

## 6. Kapan trace, kapan pprof

| Gejala | Alat pertama | Kenapa |
|---|---|---|
| CPU tinggi terus-menerus | CPU profile | Menjumlahkan waktu CPU per fungsi |
| Memori naik terus | Heap profile (inuse) | Siapa menahan memori |
| Jumlah goroutine naik | Goroutine profile | Stack dan jumlah per lokasi |
| Banyak goroutine antre di lock | Mutex profile | Siapa penahan lock |
| Goroutine lama menunggu channel/select | Block profile | Di mana menunggu, total waktunya |
| 8 worker tapi hanya ~1 core sibuk | **Execution trace** | Timeline per P memperlihatkan serialisasi |
| Goroutine runnable lama sebelum jalan | **Execution trace** (scheduler latency) | Hanya trace yang mencatat transisi runnable → running |
| p99 melonjak sesekali, sulit direproduksi | **Flight recorder** | Menangkap detik-detik tepat sebelum kejadian |
| Dampak GC ke latensi | Trace (MMU, mark assist) + gctrace | Melihat kapan GC mencuri waktu dari request |

Aturan praktis: **mulai dari pprof** (murah, ringkas, bisa direkam lama). Pindah ke **trace** ketika pertanyaannya tentang **urutan, waktu tunggu, dan paralelisme**, atau ketika profil terlihat "normal" padahal latensi buruk.

---

## 7. Studi kasus: 8 worker yang bekerja satu per satu

Kode berikut terlihat paralel: 8 goroutine memproses 800 item, masing-masing menghitung 2000 putaran SHA-256 lalu menyimpan hasil ke map bersama. Tapi lock dipasang terlalu lebar:

```go
func work(i int) {
    mu.Lock()           // lock SEBELUM kerja berat
    defer mu.Unlock()
    h := sha256.Sum256([]byte(fmt.Sprint(i)))
    for range 2000 {
        h = sha256.Sum256(h[:])
    }
    cache[i] = h        // hanya baris ini yang butuh lock
}
```

Versi perbaikan hanya mengunci saat menulis ke map:

```go
func work(i int) {
    h := sha256.Sum256([]byte(fmt.Sprint(i)))
    for range 2000 {
        h = sha256.Sum256(h[:])
    }
    mu.Lock()
    cache[i] = h
    mu.Unlock()
}
```

Dijalankan dengan `trace.Start` di mesin ini (dua run masing-masing):

```
locked   81ms, 71ms
unlocked 14ms, 13ms
```

Apa kata trace? Jumlah transisi `Running->Waiting Reason="sync"` (goroutine terblokir di primitif sinkronisasi): **800** di versi lock lebar (setiap item menunggu), **3** di versi perbaikan. Profil turunan `go tool trace -pprof=sync`:

```
locked:
  420.09ms 83.78% 83.78%   420.09ms 83.78%  sync.(*Mutex).Lock
   81.34ms 16.22%   100%    81.34ms 16.22%  sync.(*WaitGroup).Wait

unlocked:
   13.56ms 98.93% 98.93%    13.56ms 98.93%  sync.(*WaitGroup).Wait
    0.15ms  1.07%   100%     0.15ms  1.07%  sync.(*Mutex).Lock
```

Konsekuensinya di timeline "View trace by proc": pada versi pertama hanya satu P yang bisa berada di dalam `work` pada satu waktu (800 kali menunggu dari 800 item), sementara P lain menganggur; versi kedua bisa memakai semua P. CPU profile versi pertama tidak akan menunjukkan masalah ini dengan jelas: ia hanya melihat `sha256` sebagai fungsi terpanas, dan memang benar. Yang salah adalah **urutannya**, dan urutan hanya terlihat di trace.

(Block/mutex profile juga akan menunjuk `Mutex.Lock`. Trace menambahkan gambaran visual tentang paralelisme yang hilang, dan bisa membuktikan bahwa setelah perbaikan semua core terpakai.)

---

## 8. Jebakan yang sering terjadi

1. **Trace terlalu panjang.** Puluhan detik di service sibuk menghasilkan file raksasa yang sulit dibuka. Mulai dari 1–5 detik.
2. **Tipe task tak terbatas** (`trace.NewTask(ctx, r.URL.Path)`). Analisis per tipe menjadi tidak berguna. Pakai tipe tetap, taruh detail di `trace.Log`.
3. **Region lintas goroutine.** `StartRegion` di satu goroutine dan `End` di goroutine lain. Region harus dibuka dan ditutup di goroutine yang sama.
4. **Lupa `task.End()`.** Task terlihat tidak pernah selesai.
5. **Menafsirkan delay sebagai waktu nyata.** Profil `-pprof=net/sync/sched` menjumlahkan waktu tunggu semua goroutine; totalnya bisa jauh melebihi durasi trace.
6. **Membuka `/debug/pprof/trace` di port publik.** Sama berbahayanya dengan pprof (topik 01): overhead dan kebocoran informasi.
7. **Mengabaikan GOMAXPROCS.** "Paralelisme buruk" kadang hanya karena batas CPU container (Go 1.25+ sudah membacanya dari cgroup). Cek jumlah P di trace (metrik `/sched/gomaxprocs:threads`).
8. **Flight recorder tanpa batas dump.** Setiap request lambat menulis snapshot megabyte. Batasi jumlah dan beri jeda.

---

## 9. Checklist best practice

1. Diagnosis awal dengan metrik dan pprof; pakai trace untuk pertanyaan waktu/urutan.
2. Rekam trace pendek (1–5 detik) saat masalah terjadi, atau pakai flight recorder untuk kejadian langka.
3. Tambahkan task per request/job dengan **tipe terbatas**, region untuk tahap penting (DB, render, panggilan eksternal), dan log berisi ID untuk korelasi.
4. Buka "User-defined tasks" untuk melihat distribusi latensi dan klik task yang paling lambat.
5. Pakai `-pprof=sched/net/sync` untuk ringkasan tanpa browser.
6. Lindungi endpoint trace seperti endpoint pprof.
7. Batasi dan serialisasi `FlightRecorder.WriteTo`.

---

## Ringkasan

- Execution trace adalah rekaman kronologis kejadian runtime (goroutine, P, GC, syscall, network, anotasi), berbeda dengan pprof yang menjumlahkan sampel.
- Rekam dengan `go test -trace`, `runtime/trace.Start/Stop`, atau `/debug/pprof/trace?seconds=N`; buka dengan `go tool trace` (web UI) atau `-pprof=TYPE` / `-d=parsed`.
- Trace menjawab pertanyaan off-CPU: menunggu network/lock/channel, latensi scheduler, paralelisme, dampak GC (mark assist, STW, MMU).
- Anotasi: `NewTask` (lintas goroutine lewat ctx, tipe terbatas), `WithRegion`/`StartRegion` (satu goroutine), `Log`.
- Flight recorder (Go 1.25) menyimpan beberapa detik terakhir di memori; snapshot dengan `WriteTo` saat ada anomali. Satu recorder aktif, satu `WriteTo` pada satu waktu.
- Mulai dari pprof; pakai trace untuk urutan, waktu tunggu, dan kejadian langka.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

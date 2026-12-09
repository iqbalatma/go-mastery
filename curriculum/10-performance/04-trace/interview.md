# Interview: Execution Tracer

Execution tracer jarang ditanyakan ke junior, tapi sering muncul di interview senior/staff untuk tim yang peduli latensi. Interviewer ingin tahu apakah kamu bisa membedakan masalah "CPU" dari masalah "menunggu", tahu kapan profil saja tidak cukup, dan bisa menangkap kejadian langka di production. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda execution trace dan CPU profile?

<details><summary>Lihat jawaban</summary>

CPU profile adalah sampling statistik (~100 Hz) yang menjumlahkan waktu on-CPU per stack: "fungsi mana yang mahal secara total". Execution trace adalah rekaman kronologis setiap kejadian runtime (goroutine dibuat/berjalan/blok/bangun, GC, syscall, network, anotasi) dengan timestamp: "apa yang terjadi pada goroutine ini dari t1 ke t2". Trace melihat waktu off-CPU dan paralelisme; profil tidak. Trace jauh lebih besar dan biasanya direkam hanya beberapa detik.

</details>

### Kapan kamu memilih trace dibanding pprof?

<details><summary>Lihat jawaban</summary>

Ketika pertanyaannya tentang **urutan, waktu tunggu, dan paralelisme**: latensi tinggi padahal CPU rendah, worker pool yang tidak memakai semua core, goroutine lama dalam status runnable (latensi scheduler), dampak GC ke request tertentu (mark assist, STW), atau lonjakan latensi langka (flight recorder). Untuk CPU tinggi, memori naik, atau goroutine leak, mulai dari pprof karena lebih murah dan ringkas.

</details>

### Jelaskan task, region, dan log di `runtime/trace`.

<details><summary>Lihat jawaban</summary>

- **Task** (`trace.NewTask(ctx, tipe)`): unit kerja logis, dibawa lewat `context`, sehingga bisa melintasi goroutine. `go tool trace` menampilkan distribusi latensi per tipe task. Tipe harus terbatas jumlahnya.
- **Region** (`trace.WithRegion` / `StartRegion` + `End`): rentang waktu di satu goroutine, harus dibuka dan ditutup di goroutine yang sama dan bersarang dengan benar.
- **Log** (`trace.Log(ctx, kategori, pesan)`): catatan bertimestamp yang menempel ke task, misalnya ID request.

</details>

### Apa yang dimaksud latensi scheduler dan bagaimana melihatnya?

<details><summary>Lihat jawaban</summary>

Waktu antara goroutine menjadi runnable (misalnya data channel sudah tersedia) dan benar-benar berjalan di sebuah P. Penyebabnya: semua P sibuk, GOMAXPROCS terlalu kecil, goroutine CPU-bound yang lama tidak dipreempt, atau GC. Di trace terlihat sebagai jarak Runnable → Running; `go tool trace -pprof=sched` meringkasnya per stack.

</details>

### Apa itu flight recorder dan masalah apa yang diselesaikannya?

<details><summary>Lihat jawaban</summary>

Mode tracer (API publik sejak Go 1.25, `trace.NewFlightRecorder`) yang terus merekam tapi hanya menyimpan jendela beberapa detik terakhir di memori (`MinAge`, `MaxBytes`). Saat aplikasi mendeteksi anomali (request lambat, error rate naik), ia memanggil `WriteTo` dan mendapat trace tepat sebelum dan saat kejadian. Ini menyelesaikan masalah kejadian langka yang sudah lewat saat kamu sempat merekam manual.

Batasan: hanya satu flight recorder aktif per program (boleh bersamaan dengan satu `trace.Start`), dan hanya satu `WriteTo` pada satu waktu.

</details>

### Kenapa tipe task harus terbatas jumlahnya?

<details><summary>Lihat jawaban</summary>

Tool analisis mengelompokkan task per tipe untuk menampilkan distribusi latensi; dokumentasi `NewTask` menyebut tool boleh berasumsi jumlah tipe unik terbatas. Memakai path mentah atau ID sebagai tipe menghasilkan ribuan kelompok berisi satu task, sehingga analisis tidak berguna. Pakai tipe tetap atau pola route, dan taruh detail unik di `trace.Log`.

</details>

### Seberapa besar overhead tracer?

<details><summary>Lihat jawaban</summary>

Sejak tracer ditulis ulang (Go 1.21–1.22), blog resmi Go menyebut overhead CPU turun ke sekitar 1–2% untuk banyak aplikasi (sebelumnya 10–20%). Biaya lain adalah ukuran data: program sibuk bisa menghasilkan beberapa MB per detik. Jawaban senior: "cukup murah untuk dinyalakan beberapa detik di production, atau terus-menerus lewat flight recorder setelah diukur di service kita."

</details>

### Bagaimana trace membantu memahami dampak GC ke latensi?

<details><summary>Lihat jawaban</summary>

Trace mencatat rentang GC (STW sweep termination, concurrent mark, STW mark termination), mark assist per goroutine, dan incremental sweep. Kamu bisa melihat apakah request yang lambat kebetulan dipaksa mark assist atau tertahan STW. Tampilan **Minimum Mutator Utilization** menunjukkan berapa persen CPU yang tersisa untuk program dalam jendela waktu tertentu. Jika mark assist sering, solusinya biasanya mengurangi alokasi (topik 02) atau menyesuaikan GOGC/GOMEMLIMIT (topik 03).

</details>

---

## Tebak Output

Semua output dijalankan di Go 1.26.0, darwin/arm64.

### Soal 1

```go
var buf bytes.Buffer
trace.Start(&buf)
err := trace.Start(&buf)
trace.Stop()
fmt.Println(err)
```

<details><summary>Lihat jawaban</summary>

`execution tracer already enabled`

Hanya satu `trace.Start` boleh aktif. Ini juga berarti dua request `/debug/pprof/trace` bersamaan: salah satunya gagal.

</details>

### Soal 2

```go
a := trace.IsEnabled()
trace.Start(io.Discard)
b := trace.IsEnabled()
trace.Stop()
c := trace.IsEnabled()

fr := trace.NewFlightRecorder(trace.FlightRecorderConfig{})
fr.Start()
d := trace.IsEnabled()
fr.Stop()

fmt.Println(a, b, c, d)
```

<details><summary>Lihat jawaban</summary>

`false true false true`

`IsEnabled` bernilai true selama ada konsumen trace, termasuk flight recorder. Artinya anotasi (`Log`, region) ikut tercatat ke buffer flight recorder, dan pekerjaan yang dijaga `if trace.IsEnabled()` ikut berjalan selama recorder aktif.

</details>

### Soal 3

```go
fr := trace.NewFlightRecorder(trace.FlightRecorderConfig{MinAge: time.Second, MaxBytes: 1 << 20})
_, err := fr.WriteTo(io.Discard)
fmt.Println(err)

fmt.Println(fr.Start())
fr2 := trace.NewFlightRecorder(trace.FlightRecorderConfig{})
fmt.Println(fr2.Start())
fmt.Println(trace.Start(io.Discard))
trace.Stop()
fr.Stop()
```

<details><summary>Lihat jawaban</summary>

```
cannot snapshot a disabled flight recorder
<nil>
flight recorder already enabled
<nil>
```

`WriteTo` sebelum `Start` gagal. Flight recorder kedua ditolak (saat ini hanya satu per program), tapi `trace.Start` biasa boleh berjalan bersamaan dengan flight recorder.

</details>

### Soal 4

Dua versi worker pool (8 goroutine, 800 item, masing-masing 2000 putaran SHA-256, lalu menulis ke map bersama). Versi A mengunci mutex di awal `work`; versi B hanya mengunci saat menulis ke map. Berapa kira-kira transisi `Running->Waiting Reason="sync"` di trace masing-masing?

<details><summary>Lihat jawaban</summary>

Diukur: **A = 800**, **B = 3**. Waktu total A sekitar 71–81 ms, B sekitar 13–14 ms.

Di versi A setiap item harus menunggu lock, sehingga pekerjaan berat berjalan serial. `go tool trace -pprof=sync` versi A menunjukkan 420 ms total waktu tunggu di `sync.(*Mutex).Lock`, versi B hanya 0,15 ms.

</details>

---

## Live Coding

### Tulis middleware yang menyimpan snapshot flight recorder ketika request lebih lambat dari ambang, maksimal satu snapshot per menit.

<details><summary>Lihat jawaban</summary>

```go
type slowTracer struct {
    fr        *trace.FlightRecorder
    threshold time.Duration
    dir       string

    mu   sync.Mutex
    last time.Time
}

func newSlowTracer(threshold time.Duration, dir string) (*slowTracer, error) {
    fr := trace.NewFlightRecorder(trace.FlightRecorderConfig{
        MinAge:   10 * time.Second,
        MaxBytes: 32 << 20,
    })
    if err := fr.Start(); err != nil {
        return nil, err
    }
    return &slowTracer{fr: fr, threshold: threshold, dir: dir}, nil
}

func (s *slowTracer) Middleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        ctx, task := trace.NewTask(r.Context(), "http.request")
        trace.Log(ctx, "path", r.URL.Path)
        start := time.Now()
        next.ServeHTTP(w, r.WithContext(ctx))
        task.End()

        if time.Since(start) < s.threshold {
            return
        }
        s.mu.Lock()
        defer s.mu.Unlock()
        if time.Since(s.last) < time.Minute {
            return // rate limit snapshot
        }
        s.last = time.Now()
        name := filepath.Join(s.dir, fmt.Sprintf("slow-%d.trace", s.last.Unix()))
        f, err := os.Create(name)
        if err != nil {
            return
        }
        defer f.Close()
        s.fr.WriteTo(f)
    })
}
```

Yang dicari interviewer:

- `WriteTo` diserialisasi (mutex), dan dibatasi frekuensinya.
- Task diakhiri **sebelum** snapshot, supaya task lengkap ada di dalam jendela.
- Tipe task tetap, path di log.
- Poin plus: menulis snapshot di goroutine terpisah supaya response tidak tertahan (dengan tetap menjaga satu `WriteTo` pada satu waktu), menyebut biaya memori `MaxBytes`, dan membersihkan file lama.

</details>

### Worker pool-mu memakai 8 goroutine tapi throughput tidak naik dibanding 1 goroutine. Bagaimana kamu menyelidikinya?

<details><summary>Lihat jawaban</summary>

1. Ambil execution trace beberapa detik (`go test -trace` pada benchmark, atau `/debug/pprof/trace?seconds=5`).
2. Buka "View trace by proc": apakah semua P terisi, atau hanya satu P yang bekerja bergantian?
3. Lihat "Goroutine analysis" untuk fungsi worker: porsi waktu eksekusi vs menunggu sync/network/scheduler.
4. `go tool trace -pprof=sync` untuk menemukan mutex/channel yang menjadi titik serialisasi; `-pprof=sched` bila goroutine banyak runnable tapi tidak jalan (cek GOMAXPROCS).
5. Perbaiki (kecilkan critical section, sharding lock, buffer channel, kurangi alokasi bila mark assist dominan), lalu rekam trace lagi untuk membuktikan semua P terpakai.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Membedakan on-CPU dan off-CPU.** Kalimat kunci: "CPU profile tidak melihat waktu menunggu; untuk itu saya pakai block profile atau execution trace."
- **Pengalaman memakai anotasi.** Task per request, region per tahap, log berisi ID. Menyebut batas jumlah tipe task menunjukkan kamu pernah memakainya sungguhan.
- **Strategi production.** Rekam pendek, lindungi endpoint, flight recorder untuk kejadian langka.

**Red flag yang harus dihindari:**

- Merekam trace 10 menit lalu bingung UI-nya tidak bisa dibuka.
- Menyamakan execution trace dengan distributed tracing (OpenTelemetry). Keduanya saling melengkapi: OTel lintas service, execution trace di dalam satu proses.
- Memakai path atau ID sebagai tipe task.
- Membuka region di satu goroutine dan menutupnya di goroutine lain.

**Cara menjelaskan dengan meyakinkan:**

1. "Profil memberi tahu di mana biaya terkumpul; trace memberi tahu kapan dan dalam urutan apa."
2. Beri contoh konkret: "Worker pool 8 goroutine yang ternyata serial karena lock lebar: trace-nya menunjukkan 800 kali tunggu sync untuk 800 item."
3. Tutup dengan production: "Untuk lonjakan langka saya pasang flight recorder dengan snapshot yang dibatasi."

**Pertanyaan balik yang bagus:** "Apakah tim kalian punya cara menangkap jejak saat latensi melonjak, misalnya flight recorder atau continuous profiling?" Pertanyaan ini menunjukkan kamu memikirkan diagnosis kejadian yang sulit direproduksi.

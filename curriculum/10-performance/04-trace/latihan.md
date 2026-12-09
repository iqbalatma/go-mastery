# Latihan: Execution Tracer

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/10-performance/04-trace/`.

**Aturan main:** hanya stdlib (`runtime/trace`, `net/http`, `sync`, `context`, `time`, `io`). Test tidak mengukur kecepatan. Test merekam execution trace ke buffer di memori, lalu memeriksa:

- trace valid (diawali header `go 1.xx trace`),
- anotasi yang diminta (nama task, region, kategori dan isi log) benar-benar tercatat. Karena string anotasi disimpan di tabel string trace, test cukup mencarinya di byte trace,
- perilaku flight recorder dan konkurensi.

Hanya satu `trace.Start` boleh aktif per proses, jadi test di paket ini tidak dijalankan paralel.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (merekam trace, task/region/log). Soal 1–4 memakai konsep di 🔬 Pendalaman.

Bonus: setelah test lulus, coba `go test -run TestSoal03RunBatch -trace /tmp/batch.out ./curriculum/10-performance/04-trace/` lalu `go tool trace /tmp/batch.out` dan buka **User-defined tasks**.

---

## Pemanasan 1 — CaptureTrace ⭐

**Test:** `TestPemanasan01CaptureTrace`

Rekam execution trace selama `work()` berjalan, tulis ke `w`.

```go
var buf bytes.Buffer
err := CaptureTrace(&buf, func() { kerjakanSesuatu() })
// err == nil, buf diawali "go 1.26 trace"
```

Edge case:

- Tracer **sudah aktif** → kembalikan error dari `trace.Start` (`execution tracer already enabled`) dan jangan jalankan `work`.
- Setelah kembali, tracer harus berhenti (`trace.IsEnabled()` false).

<details><summary>Petunjuk</summary>

Polanya sama dengan `CaptureCPUProfile` di topik pprof: `if err := trace.Start(w); err != nil { return err }`, `defer trace.Stop()`, `work()`.

</details>

---

## Pemanasan 2 — ProcessOrder ⭐

**Test:** `TestPemanasan02ProcessOrder`

Tambahkan anotasi ke alur pemrosesan pesanan:

```go
ProcessOrder(ctx, "ord-42", validate, save)
// task   "order"
//   log  kategori "orderID", pesan "ord-42"
//   region "validate" → validate(ctx)
//   region "save"     → save(ctx)
```

`validate` dipanggil sebelum `save`, keduanya menerima `ctx` milik task.

<details><summary>Petunjuk</summary>

```go
ctx, task := trace.NewTask(ctx, "order")
defer task.End()
trace.Log(ctx, "orderID", id)
trace.WithRegion(ctx, "validate", func() { validate(ctx) })
```

</details>

---

## Soal 1 — TraceMiddleware ⭐

**Test:** `TestSoal01TraceMiddleware`

Middleware HTTP yang menjadikan setiap request satu task:

```go
h := TraceMiddleware(appHandler)
// PATCH /orders/123 →
//   task "http.request"
//   log "method" = "PATCH"
//   log "path"   = "/orders/123"
//   appHandler menerima r.WithContext(ctxTask)
```

Status dan body dari handler berikutnya harus diteruskan apa adanya.

Kenapa tipe task `"http.request"` dan bukan path? Dokumentasi `trace.NewTask` menyebut tool analisis boleh berasumsi jumlah tipe task terbatas. Path mentah (`/orders/123`, `/orders/124`, ...) membuat analisis latensi per tipe tidak berguna. Detail yang unik masuk ke `trace.Log`.

<details><summary>Petunjuk</summary>

`ctx, task := trace.NewTask(r.Context(), "http.request")`, `defer task.End()`, dua `trace.Log`, lalu `next.ServeHTTP(w, r.WithContext(ctx))`.

</details>

---

## Soal 2 — ChooseTool ⭐

**Test:** `TestSoal02ChooseTool`

Petakan gejala ke alat diagnosis **pertama** yang paling tepat. Ini soal konsep: jawabannya ada di tabel materi bagian 6.

| Gejala | Alat |
|---|---|
| `HighCPU` | ? |
| `MemoryGrowing` | ? |
| `GoroutineCountGrowing` | ? |
| `LockContention` | ? |
| `ChannelWaiting` | ? |
| `PoorParallelism` | ? |
| `SchedulerLatency` | ? |
| `RareLatencySpikes` | ? |

Gejala tidak dikenal → `0`.

<details><summary>Petunjuk</summary>

Lima gejala pertama dijawab profil pprof yang sesuai (CPU, heap, goroutine, mutex, block). Pertanyaan tentang **urutan dan paralelisme** (paralelisme buruk, latensi scheduler) butuh execution trace. Kejadian langka yang tidak bisa direproduksi butuh flight recorder.

</details>

---

## Soal 3 — RunBatch ⭐⭐

**Test:** `TestSoal03RunBatch`

Worker pool beranotasi:

```go
RunBatch(ctx, jobs, 4, func(ctx context.Context, job string) { ... })
```

- Seluruh batch: satu task `"batch"`.
- Setiap job: region `"job"` yang **dimulai dan diakhiri di goroutine worker yang sama**, log kategori `"job"` berisi nama job, lalu `fn(ctx, job)` dengan ctx milik task.
- Setiap job diproses **tepat sekali**; paling banyak `workers` job berjalan bersamaan (test mengukur puncak konkurensi dengan atomic counter dan juga memastikan lebih dari satu worker benar-benar dipakai).
- `workers <= 0` diperlakukan sebagai 1. Fungsi kembali setelah semua job selesai.

Karena task dibawa lewat `ctx`, region dan log yang dibuat di goroutine worker tetap terhubung ke task `"batch"`. Itulah keunggulan task dibanding region.

<details><summary>Petunjuk</summary>

- Channel `jobs` tanpa buffer + `workers` goroutine yang `range` channel itu + `sync.WaitGroup`.
- Di dalam loop worker: `r := trace.StartRegion(ctx, "job")`, `trace.Log(ctx, "job", job)`, `fn(ctx, job)`, `r.End()`.
- Jangan memulai region di goroutine pengirim lalu mengakhirinya di worker.

</details>

---

## Soal 4 — SlowDumper (flight recorder) ⭐⭐⭐

**Test:** `TestSoal04SlowDumper`

Bungkus `trace.FlightRecorder` (Go 1.25) untuk menangkap jejak request lambat:

```go
d, err := NewSlowDumper(100*time.Millisecond, 2) // flight recorder langsung berjalan
defer d.Close()

d.Observe(5*time.Millisecond, w)  // false, nil: tidak menulis apa pun
d.Observe(time.Second, w1)        // true, nil: w1 berisi snapshot trace
d.Observe(time.Second, w2)        // true, nil
d.Observe(time.Second, w3)        // false, nil: jatah dump (2) sudah habis
```

Test memanggil `Observe` dari **10 goroutine bersamaan** dengan durasi lambat, lalu memeriksa tepat 2 dump, setiap dump adalah trace valid, dan goroutine yang mendapat `false` tidak menulis apa pun. Setelah `Close`, `NewSlowDumper` baru harus bisa dimulai (hanya satu flight recorder boleh aktif per program).

Kenapa perlu mutex? Dokumentasi `FlightRecorder.WriteTo`: "Only one goroutine may execute WriteTo at a time"; panggilan bersamaan mendapat error. Dan tanpa batas, badai request lambat akan menghasilkan ratusan snapshot megabyte.

<details><summary>Petunjuk</summary>

- Field: `fr *trace.FlightRecorder`, `threshold`, `mu sync.Mutex`, `left int`.
- `NewSlowDumper`: `trace.NewFlightRecorder(trace.FlightRecorderConfig{MinAge: 5 * time.Second, MaxBytes: 16 << 20})`, lalu `fr.Start()`; kembalikan error bila gagal.
- `Observe`: cek threshold di luar lock (murah), lalu di bawah lock cek dan kurangi `left`, panggil `d.fr.WriteTo(w)` masih di bawah lock.
- `Close`: `d.fr.Stop()`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Rekam trace dari test `RunBatch` dengan `-trace`, buka `go tool trace`, dan cari distribusi latensi task `batch` serta region `job`.
2. Gabungkan `TraceMiddleware` dan `SlowDumper`: middleware mengukur durasi request dan memanggil `Observe` dengan file bernama `slow-<unix>.trace`.
3. Jalankan studi kasus "lock lebar" dari materi bagian 7 di mesinmu, lalu bandingkan `go tool trace -pprof=sync` kedua versi.

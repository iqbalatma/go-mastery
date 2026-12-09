# Latihan: Garbage Collector, GOGC & GOMEMLIMIT

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/10-performance/03-gc/`.

**Aturan main:** hanya stdlib (`runtime`, `runtime/debug`, `runtime/metrics`, `weak`, `sync`, `strings`, `fmt`, `time`, `math`). Test tidak mengukur kecepatan. Soal 4 dan 5 memanggil `runtime.GC()` berulang lalu menunggu (maksimal beberapa detik) sampai cleanup/weak pointer bereaksi; solusi yang benar selesai jauh lebih cepat.

Beberapa test mengubah pengaturan GC global (GOGC, memory limit) dan selalu memulihkannya di akhir.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (rumus GOGC, membaca metrik). Soal 1–5 memakai konsep di 🔬 Pendalaman.

---

## Pemanasan 1 — NextGCTarget ⭐

**Test:** `TestPemanasan01NextGCTarget`

Hitung heap goal berikutnya:

```
goal = live + (live + roots) * gogc / 100
```

```go
const MB = 1 << 20
NextGCTarget(100*MB, 0, 100)      // 200 MB
NextGCTarget(100*MB, 0, 50)       // 150 MB
NextGCTarget(100*MB, 10*MB, 100)  // 210 MB  (stack + global ikut dihitung)
NextGCTarget(21528680, 193434, 100) // 43250794  ← angka nyata dari runtime/metrics
NextGCTarget(100*MB, 0, -1)       // math.MaxUint64  (GOGC=off)
```

Model ini mengabaikan heap minimum 4 MiB milik runtime.

<details><summary>Petunjuk</summary>

Tangani `gogc < 0` lebih dulu. Lalu `live + (live+roots)*uint64(gogc)/100`. Kalikan dulu baru bagi, supaya pembulatan sama dengan runtime.

</details>

---

## Pemanasan 2 — ReadGCStats ⭐

**Test:** `TestPemanasan02ReadGCStats`

Baca lima metrik dengan **satu** panggilan `metrics.Read`:

| Field | Metrik |
|---|---|
| `NumGC` | `/gc/cycles/total:gc-cycles` |
| `HeapLive` | `/gc/heap/live:bytes` |
| `HeapGoal` | `/gc/heap/goal:bytes` |
| `GOGC` | `/gc/gogc:percent` |
| `MemLimit` | `/gc/gomemlimit:bytes` |

Test men-set GOGC=150, memanggil `runtime.GC()` dua kali, lalu memeriksa `NumGC` naik minimal 2, `GOGC == 150`, `MemLimit` sama dengan `debug.SetMemoryLimit(-1)`, dan `HeapGoal > HeapLive`.

<details><summary>Petunjuk</summary>

```go
s := []metrics.Sample{{Name: "/gc/cycles/total:gc-cycles"}, ...}
metrics.Read(s)
return GCStats{NumGC: s[0].Value.Uint64(), ...}
```

Semua metrik ini bertipe `KindUint64`.

</details>

---

## Soal 1 — SimulateGC ⭐⭐

**Test:** `TestSoal01SimulateGC`

Simulasikan pacer sederhana dan hitung berapa kali GC terjadi:

1. `goal = NextGCTarget(live, roots, gogc)`; jika `limit > 0 && limit < goal`, maka `goal = limit`.
2. Jika `goal == math.MaxUint64` (GOGC=off tanpa limit) → kembalikan 0.
3. `heap = live`. Untuk setiap `a` di `allocs`: `heap += a`; jika `heap >= goal` → GC (hitung +1) dan `heap = live`.

Dengan 100 × alokasi 1 MB:

| live | gogc | limit | GC |
|---|---|---|---|
| 20 MB | 100 | - | 5 (goal 40 MB, GC tiap 20 MB sampah) |
| 20 MB | 50 | - | 10 |
| 20 MB | 400 | - | 1 |
| 20 MB | off | - | 0 |
| 20 MB | off | 30 MB | 10 (limit yang menentukan) |
| 30 MB | 100 | 30 MB | **100** (death spiral: GC setiap alokasi) |

Bandingkan tabel ini dengan angka nyata di materi bagian 6: polanya sama.

<details><summary>Petunjuk</summary>

Pakai `NextGCTarget` dari Pemanasan 1. Death spiral muncul sendiri dari aturan: jika `goal <= live`, setelah `heap = live` lalu `heap += a`, kondisi `heap >= goal` langsung terpenuhi lagi.

</details>

---

## Soal 2 — WithGCSettings ⭐

**Test:** `TestSoal02WithGCSettings`

Jalankan `fn` dengan pengaturan GC sementara, lalu pulihkan:

```go
WithGCSettings(-1, 512<<20, func() {
    // GOGC=off, memory limit 512 MiB
    jalankanBatchJob()
})
// GOGC dan memory limit kembali ke nilai sebelumnya

WithGCSettings(80, -1, fn) // limit < 0 → memory limit tidak diubah
```

Syarat: nilai lama dipulihkan **walau `fn` panic**. Ini pola untuk job batch yang ingin GC lebih santai sementara, atau test yang butuh pengaturan GC tertentu.

<details><summary>Petunjuk</summary>

`debug.SetGCPercent` dan `debug.SetMemoryLimit` mengembalikan nilai sebelumnya. Simpan, lalu `defer` pemulihannya, baru panggil `fn()`. `defer` tetap berjalan saat panic.

</details>

---

## Soal 3 — ParseGCTrace ⭐⭐

**Test:** `TestSoal03ParseGCTrace`

Parse satu baris `GODEBUG=gctrace=1` (fixture di test adalah baris asli dari Go 1.26):

```
gc 4 @0.005s 7%: 0.005+1.6+0.008 ms clock, 0.054+0.051/1.5/1.4+0.087 ms cpu, 19->22->18 MB, 22 MB goal, 0 MB stacks, 0 MB globals, 10 P
```

menjadi

```go
GCTrace{Num: 4, At: 5*time.Millisecond, CPUPercent: 7,
    STW1: 5*time.Microsecond, Mark: 1600*time.Microsecond, STW2: 8*time.Microsecond,
    HeapStart: 19, HeapEnd: 22, HeapLive: 18, Goal: 22, Procs: 10, Forced: false}
```

Baris yang diakhiri ` (forced)` → `Forced: true`. Baris yang bukan gctrace (`""`, `"scvg: ..."`, header rusak, fase clock bukan tiga angka) → error.

<details><summary>Petunjuk</summary>

- `strings.Cut(line, ": ")` memisahkan header `gc 4 @0.005s 7%` dari sisanya.
- `fmt.Sscanf(head, "gc %d @%s %d%%", &num, &at, &pct)`; `%s` berhenti di spasi, lalu `time.ParseDuration(at)` untuk `"0.005s"`.
- `strings.CutSuffix(rest, " (forced)")`, lalu `strings.Split(rest, ", ")`.
- Fase clock: buang `" ms clock"`, `strings.Split(x, "+")` harus 3 bagian, lalu `time.ParseDuration(bagian + "ms")`.
- `fmt.Sscanf(part, "%d->%d->%d MB", ...)`, `"%d MB goal"`, dan `"%d P"` untuk bagian terakhir.

</details>

---

## Soal 4 — Handle dengan AddCleanup ⭐⭐

**Test:** `TestSoal04HandleCleanup`

Buat `Handle` yang punya jaring pengaman `runtime.AddCleanup`:

```go
released := make(chan int, 16)

func() { _ = Open(1, released) }() // lupa Close, handle tidak terjangkau
runtime.GC()
// beberapa saat kemudian: <-released == 1   (dirilis oleh cleanup)

h := Open(2, released)
h.Close()     // released menerima 2
h.Close()     // tidak terjadi apa-apa (idempoten)
// setelah GC berkali-kali: 2 TIDAK dirilis lagi oleh cleanup
```

Jebakan yang diuji:

- Jika fungsi cleanup atau argumennya mereferensikan `h` (misalnya `func(int) { released <- h.ID }`), `h` tidak pernah dikoleksi dan cleanup **tidak pernah berjalan**. Go 1.26 mendeteksi tangkapan langsung seperti ini dan panic (`cleanup function closes over ptr`); test menangkap panic itu dan melaporkannya sebagai kegagalan. Referensi tidak langsung tidak terdeteksi: test akan gagal setelah menunggu.
- Jika `Close` lupa memanggil `Cleanup.Stop()`, resource dirilis dua kali.
- Struct `Handle` kamu berisi channel (pointer), jadi tidak terkena masalah tiny allocator.

<details><summary>Petunjuk</summary>

```go
h := &Handle{ID: id, released: released}
h.cleanup = runtime.AddCleanup(h, func(id int) { released <- id }, id)
```

Closure hanya menangkap `released` dan menerima `id` sebagai argumen. `Close`: pakai `sync.Once`, di dalamnya `h.cleanup.Stop()` lalu `h.released <- h.ID`.

</details>

---

## Soal 5 — WeakCache ⭐⭐⭐

**Test:** `TestSoal05WeakCache`

Cache `string → *Blob` yang **tidak** membuat Blob tetap hidup:

```go
c := NewWeakCache()
keep := &Blob{Name: "dipakai"}
c.Put("keep", keep)
c.Put("tmp", &Blob{Name: "sementara"}) // tidak ada yang memegang

runtime.GC()
c.Get("keep") == keep  // masih ada, karena keep masih dipakai
c.Get("tmp")           // nil (dikoleksi)
c.Len()                // 1: entri "tmp" dihapus otomatis oleh cleanup

c.Put("keep", nil)     // menghapus key
```

Syarat:

- Simpan `weak.Pointer[Blob]` di map, bukan `*Blob`.
- Saat `Put`, pasang `runtime.AddCleanup` pada `v` yang menghapus entri map ketika `v` dikoleksi.
- **Kasus licik:** `Put("k", v1)` lalu `Put("k", v2)`. Saat v1 dikoleksi, cleanup v1 **tidak boleh** menghapus entri yang sekarang milik v2. Test memeriksa ini.
- Aman untuk banyak goroutine (cleanup berjalan di goroutine lain!), jadi lindungi map dengan mutex.

<details><summary>Petunjuk</summary>

- `wp := weak.Make(v)`, simpan `c.m[key] = wp` di bawah lock.
- Argumen cleanup: struct `{key string; wp weak.Pointer[Blob]}`. Di dalam cleanup: lock, lalu `if c.m[e.key] == e.wp { delete(c.m, e.key) }`. `weak.Pointer` bisa dibandingkan dengan `==`.
- Closure cleanup boleh menangkap `c` (cache), tapi jangan `v`.
- `Get`: `wp.Value()` mengembalikan nil jika objek sudah dikoleksi.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Jalankan sebuah service atau benchmark-mu dengan `GODEBUG=gctrace=1`, salin beberapa baris, dan parse dengan `ParseGCTrace`. Berapa rata-rata jeda STW-nya?
2. Tambahkan `HeapMinimum` ke `SimulateGC` (goal tidak boleh di bawah 4 MiB × gogc/100) dan bandingkan hasilnya untuk heap kecil.
3. Ubah `WeakCache` menjadi generik `WeakCache[K comparable, V any]`. Apa yang terjadi bila `V` adalah tipe kecil tanpa pointer seperti `struct{ n int }`? (Lihat materi bagian 10, tiny allocator.)

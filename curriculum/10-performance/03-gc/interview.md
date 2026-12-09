# Interview: Garbage Collector, GOGC & GOMEMLIMIT

Pertanyaan GC adalah favorit interview Go level menengah ke atas, terutama untuk tim yang menjalankan service di Kubernetes. Junior cukup tahu bahwa Go punya GC dan apa itu GOGC. Senior diharapkan bisa menjelaskan tri-color dan write barrier, menghitung heap goal, menjelaskan GOMEMLIMIT beserta death spiral, dan menceritakan cara men-tuning GC di container. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Jelaskan cara kerja GC Go secara singkat.

<details><summary>Lihat jawaban</summary>

Concurrent tri-color mark-sweep, non-moving, non-generational. Siklusnya: STW singkat (sweep termination, aktifkan write barrier) → mark concurrent (worker GC memakai ~25% GOMAXPROCS, goroutine yang mengalokasi bisa dipaksa mark assist) → STW singkat (mark termination) → sweep concurrent dan lazy. Jeda STW biasanya puluhan mikrodetik. Sejak Go 1.26 fase mark memakai algoritma Green Tea (memindai per span untuk locality yang lebih baik).

</details>

### Apa itu tri-color invariant dan kenapa butuh write barrier?

<details><summary>Lihat jawaban</summary>

Objek putih (belum ditemukan), abu-abu (ditemukan, isinya belum diperiksa), hitam (selesai). Invarian: objek hitam tidak boleh menunjuk langsung ke objek putih. Karena program terus berjalan selama mark, program bisa menyimpan pointer ke objek putih di objek hitam lalu memutus jalur lain ke objek itu; tanpa pencegahan, objek yang masih dipakai akan dibebaskan. Write barrier (hybrid, sejak Go 1.8) mewarnai pointer yang ditimpa dan pointer baru menjadi abu-abu setiap kali program menulis pointer selama fase mark.

</details>

### Bagaimana GOGC menentukan kapan GC berjalan?

<details><summary>Lihat jawaban</summary>

Heap goal = heap hidup + (heap hidup + stack + global yang dipindai) × GOGC/100, dengan minimum sekitar 4 MiB × GOGC/100. GC dimulai sedikit sebelum heap mencapai goal (pacer memperkirakan kapan harus mulai supaya mark selesai tepat waktu). GOGC=100 berarti heap boleh tumbuh sekitar 2× heap hidup. Menggandakan GOGC kira-kira memotong separuh frekuensi GC (diukur: GOGC 100 → 27 siklus, 200 → 12, 400 → 6 untuk workload yang sama).

</details>

### Apa itu GOMEMLIMIT dan kenapa disebut "soft"?

<details><summary>Lihat jawaban</summary>

Batas total memori yang dikelola runtime Go (heap, stack, metadata; tidak termasuk memori cgo). Saat mendekati batas, GC berjalan lebih sering walau GOGC belum tercapai. Disebut soft karena runtime tidak akan membekukan program demi batas itu: GC CPU limiter membatasi GC ke sekitar 50% CPU, dan jika itu tidak cukup, memori dibiarkan melewati batas. Jadi masih bisa OOMKilled jika data hidup memang lebih besar dari limit.

</details>

### Apa itu death spiral dan bagaimana mencegahnya?

<details><summary>Lihat jawaban</summary>

Kondisi saat heap hidup mendekati atau melewati GOMEMLIMIT: setiap GC hanya membebaskan sedikit, heap langsung menyentuh batas lagi, GC berjalan terus-menerus. CPU habis untuk GC (diukur: 90 MB hidup dengan limit 100 MiB → 122 siklus dan ~47% CPU untuk GC, dibanding 13 siklus dan 15% tanpa limit).

Pencegahan: limit dengan ruang cukup di atas heap hidup puncak, pantau `/gc/heap/live:bytes` dibanding limit dan rasio CPU GC, kurangi data hidup, atau tambah memori. GOMEMLIMIT bukan pengganti kapasitas.

</details>

### Bagaimana kamu mengatur GC untuk service Go di Kubernetes?

<details><summary>Lihat jawaban</summary>

- Set GOMEMLIMIT sekitar 80–90% dari memory limit container (env var, atau dari Downward API `limits.memory` lalu `debug.SetMemoryLimit`). Go tidak membaca batas memori cgroup sendiri.
- GOMAXPROCS sudah sadar batas CPU cgroup sejak Go 1.25; untuk versi lama pakai `go.uber.org/automaxprocs`.
- Jika CPU GC tinggi dan memori longgar: naikkan GOGC bersama GOMEMLIMIT (atau GOGC=off + GOMEMLIMIT bila heap hidup kecil dan stabil).
- Pantau metrik GC dan heap hidup; investigasi dengan gctrace dan heap profile sebelum tuning.

</details>

### Apa beda `runtime.SetFinalizer` dan `runtime.AddCleanup`?

<details><summary>Lihat jawaban</summary>

Finalizer menerima objeknya sendiri, sehingga bisa menghidupkan kembali objek (butuh dua siklus GC), objek dalam siklus referensi dengan finalizer tidak pernah dikoleksi, dan hanya satu finalizer per objek. `AddCleanup` (Go 1.24) menerima argumen terpisah, tidak bisa resurrection, bekerja untuk siklus, boleh lebih dari satu per objek, dan bisa dibatalkan dengan `Cleanup.Stop()`.

Keduanya bukan pengganti `Close()`: tidak ada jaminan kapan (atau apakah) berjalan, dan objek kecil tanpa pointer (tiny allocator) mungkin tidak pernah dikoleksi.

</details>

### Untuk apa package `weak`?

<details><summary>Lihat jawaban</summary>

`weak.Make(p)` membuat referensi yang tidak mencegah objek dikoleksi; `wp.Value()` mengembalikan nil setelah objek dikoleksi. Dipakai untuk cache yang tidak menahan memori dan kanonikalisasi (package `unique` memakai mekanisme serupa). Biasanya dipasangkan dengan `AddCleanup` untuk membersihkan entri map yang mati. `weak.Pointer` comparable, berguna untuk memastikan cleanup nilai lama tidak menghapus entri nilai baru.

</details>

### Kenapa struktur data tanpa pointer lebih murah untuk GC?

<details><summary>Lihat jawaban</summary>

Objek tanpa pointer dialokasikan di span noscan: GC menandainya hidup tanpa membaca isinya. Diukur: 2 juta struct 64 byte, versi dengan satu field pointer → 122 MB heap yang dipindai, `runtime.GC()` ~2 ms; versi tanpa pointer → 0 MB dipindai, ~0,1 ms. Ingat `string`, slice, map, interface, dan `time.Time` mengandung pointer.

</details>

---

## Tebak Output

Semua output dijalankan di Go 1.26.0, darwin/arm64, tanpa env GOGC/GOMEMLIMIT.

### Soal 1

```go
fmt.Println(debug.SetGCPercent(50), debug.SetGCPercent(-1), debug.SetGCPercent(100))
fmt.Println(debug.SetMemoryLimit(-1))
```

<details><summary>Lihat jawaban</summary>

```
100 50 -1
9223372036854775807
```

`SetGCPercent` mengembalikan nilai sebelumnya (default 100, lalu 50, lalu -1 = off). `SetMemoryLimit` dengan argumen negatif hanya membaca; default-nya `math.MaxInt64`, artinya tidak ada batas.

</details>

### Soal 2

```go
type Node struct {
    name string
    peer *Node
}

func() {
    a, b := &Node{name: "a"}, &Node{name: "b"}
    a.peer, b.peer = b, a
    runtime.SetFinalizer(a, func(n *Node) { ch <- "finalizer " + n.name })
    runtime.SetFinalizer(b, func(n *Node) { ch <- "finalizer " + n.name })
}()
// runtime.GC() berulang, kumpulkan isi ch selama 500 ms
```

Berapa finalizer yang berjalan? Bagaimana jika diganti `runtime.AddCleanup(a, func(s string) { ch <- "cleanup " + s }, "a")` (dan sama untuk `b`)?

<details><summary>Lihat jawaban</summary>

Finalizer: **0**. Cleanup: **2**.

Objek dalam siklus referensi yang punya finalizer tidak pernah dikoleksi, karena runtime tidak tahu urutan aman untuk menjalankan finalizer (finalizer `a` bisa saja memakai `b`). Cleanup tidak menerima objeknya, jadi siklus bukan masalah.

</details>

### Soal 3

```go
n := &Node{name: "x"}
runtime.AddCleanup(n, func(s string) { ch <- "cleanup " + n.name }, "x")
```

<details><summary>Lihat jawaban</summary>

Panic:

```
runtime.AddCleanup: cleanup function closes over ptr, cleanup will never run
```

Closure menangkap `n`, sehingga `n` selalu terjangkau dan cleanup tidak akan pernah berjalan. Go 1.26 mendeteksi tangkapan langsung ini. Tangkapan tidak langsung (closure menangkap `w := &struct{ n *Node }{n}`) tidak terdeteksi: tidak panic, dan cleanup diam-diam tidak pernah berjalan.

</details>

### Soal 4

```go
type Tiny struct{ fd int }
type File struct {
    fd   int
    name string
}

func() {
    f := &File{fd: 42}
    runtime.AddCleanup(f, func(fd int) { done <- fd }, f.fd)
}()
runtime.GC()
// tunggu done maksimal 1 detik

func() {
    t := &Tiny{fd: 99}
    runtime.AddCleanup(t, func(fd int) { done <- fd }, t.fd)
}()
runtime.GC()
// tunggu done maksimal 1 detik
```

<details><summary>Lihat jawaban</summary>

```
cleanup jalan, fd 42
cleanup Tiny (8 byte, tanpa pointer) belum jalan
```

`Tiny` adalah objek 8 byte tanpa pointer, sehingga dialokasikan lewat tiny allocator yang menggabungkan beberapa objek kecil dalam satu blok 16 byte. Blok baru dibebaskan jika semua isinya mati. `File` berisi string (pointer), jadi tidak lewat tiny allocator.

</details>

### Soal 5

```go
v := &File{fd: 7}
wp := weak.Make(v)
fmt.Println(wp.Value() != nil, wp.Value() == v)
runtime.KeepAlive(v)
runtime.GC()
fmt.Println(wp.Value())
```

<details><summary>Lihat jawaban</summary>

```
true true
<nil>
```

Setelah `runtime.KeepAlive(v)`, tidak ada lagi pemakaian `v`, sehingga objeknya tidak terjangkau dan dikoleksi oleh `runtime.GC()`. Weak pointer tidak menahannya.

</details>

---

## Live Coding

### Tulis fungsi yang mengatur GOMEMLIMIT dari limit container saat startup.

<details><summary>Lihat jawaban</summary>

```go
// ConfigureMemoryLimit membaca limit memori container (byte) dari env
// MEM_LIMIT_BYTES (Downward API) dan memasang GOMEMLIMIT = ratio × limit.
// Jika GOMEMLIMIT sudah diset eksplisit, hormati itu.
func ConfigureMemoryLimit(ratio float64) (int64, bool) {
    if os.Getenv("GOMEMLIMIT") != "" {
        return debug.SetMemoryLimit(-1), false
    }
    v, err := strconv.ParseInt(os.Getenv("MEM_LIMIT_BYTES"), 10, 64)
    if err != nil || v <= 0 || ratio <= 0 || ratio > 1 {
        return debug.SetMemoryLimit(-1), false
    }
    limit := int64(float64(v) * ratio)
    debug.SetMemoryLimit(limit)
    return limit, true
}
```

Poin yang dicari interviewer: menghormati konfigurasi eksplisit, validasi input (env kosong, rasio aneh), menyisakan headroom (0,8–0,9) untuk memori non-Go, dan log nilai akhir saat startup. Poin plus: menyebut bahwa di Linux limit juga bisa dibaca dari `/sys/fs/cgroup/memory.max` (bisa bernilai `max`), dan library seperti `automemlimit` melakukannya.

</details>

### Service-mu terkena OOMKilled setiap beberapa jam. Ceritakan langkah investigasinya.

<details><summary>Lihat jawaban</summary>

1. Lihat metrik sebelum OOM: apakah `/gc/heap/live:bytes` naik terus (leak) atau melonjak tiba-tiba (request besar)? Bandingkan RSS dengan heap.
2. Jika naik terus: ambil heap profile berkala dan `-diff_base`; cek juga jumlah goroutine (goroutine leak menahan memori).
3. Jika melonjak: cari endpoint yang memuat data besar sekaligus (ekspor, query tanpa limit, body tanpa batas). Batasi ukuran, stream data.
4. Cek pengaturan: GOGC tinggi tanpa GOMEMLIMIT? Pasang GOMEMLIMIT 80–90% limit.
5. Cek memori non-Go (cgo, mmap) bila RSS jauh di atas metrik runtime.
6. Setelah perbaikan, verifikasi dengan load test dan metrik yang sama.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Tawar-menawar, bukan hafalan.** GC Go mengutamakan latensi; GOGC menukar CPU dengan memori; GOMEMLIMIT menambah batas atas. Jelaskan dengan bahasa trade-off.
- **Pengalaman operasional.** Cerita tentang OOMKilled, GOMEMLIMIT di Kubernetes, atau CPU GC yang turun setelah mengurangi alokasi jauh lebih meyakinkan daripada definisi.
- **Tahu versi.** Menyebut GOMEMLIMIT (1.19), AddCleanup/weak (1.24), GOMAXPROCS sadar cgroup (1.25), dan Green Tea default (1.26) menunjukkan kamu mengikuti perkembangan.

**Red flag yang harus dihindari:**

- "Panggil `runtime.GC()` secara berkala supaya memori tidak bocor."
- "Go punya GC, jadi tidak mungkin memory leak."
- "GOGC=off supaya cepat" tanpa menyebut GOMEMLIMIT dan risiko OOM.
- Mengandalkan finalizer untuk menutup file atau koneksi.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari model: "GC menandai yang terjangkau dari root, sisanya disapu; berjalan concurrent dengan jeda kecil."
2. Kaitkan ke tombol: "Frekuensinya ditentukan GOGC, batas atasnya GOMEMLIMIT."
3. Beri angka: "GOGC dua kali lipat ≈ GC separuh lebih jarang; limit terlalu dekat heap hidup → death spiral."
4. Tutup dengan observabilitas: "Saya pantau heap hidup, CPU GC, dan jeda lewat runtime/metrics."

**Pertanyaan balik yang bagus:** "Bagaimana kalian mengatur GOMEMLIMIT dan GOGC di deployment sekarang, dan apakah ada dashboard untuk CPU GC?" Pertanyaan ini menunjukkan kamu memikirkan operasional, bukan hanya kode.

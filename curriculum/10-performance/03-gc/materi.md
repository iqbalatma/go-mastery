# Garbage Collector, GOGC & GOMEMLIMIT

Kamu tidak pernah memanggil `free` di Go. Yang membereskan memori adalah **garbage collector (GC)**, yang berjalan bersamaan dengan program kamu. Di sebagian besar aplikasi web ia tidak terasa. Tapi saat pod terkena **OOMKilled**, CPU naik tanpa sebab jelas, atau p99 melonjak secara berkala, kamu perlu tahu cara kerja GC dan dua tombol pengaturnya: **GOGC** dan **GOMEMLIMIT**.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan apa yang dikerjakan GC dan kapan ia berjalan.
- **(Dasar)** Mengatur GOGC dan GOMEMLIMIT, dan menjelaskan dampaknya ke CPU dan memori.
- **(Dasar)** Melihat aktivitas GC dengan `GODEBUG=gctrace=1` dan `runtime/metrics`.
- Menjelaskan algoritma tri-color concurrent mark-sweep, write barrier, mark assist, dan pacer.
- Menghitung heap goal dari GOGC, dan mengenali **death spiral** akibat memory limit yang terlalu ketat.
- Mengatur GC dengan benar di container (Kubernetes).
- Memakai `runtime.AddCleanup` dan package `weak` (Go 1.24) dengan benar, serta tahu jebakannya.
- Menjelaskan Green Tea GC, yang menjadi default di Go 1.26.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Semua angka berasal dari run nyata di **Apple M4 (darwin/arm64, 10 core), Go 1.26.0**.

---

## 🌱 Dasar

### Analogi: petugas kebersihan gudang

Di topik Mengurangi Alokasi, heap kita ibaratkan **gudang**. GC adalah **petugas kebersihan** yang secara berkala:

1. **Menandai (mark):** mulai dari "pintu masuk" (variabel global, variabel lokal di semua goroutine), ia mengikuti setiap barang yang dirujuk, lalu barang yang dirujuk barang itu, dan seterusnya. Semua yang bisa dijangkau diberi stiker "masih dipakai".
2. **Menyapu (sweep):** semua barang tanpa stiker dianggap sampah, dan tempatnya bisa dipakai lagi.

```
  root (global, stack goroutine)
     │
     ▼
   [User] ──► [Address]          ← terjangkau: hidup
     │
     └──────► [Order] ──► [Item]  ← terjangkau: hidup

   [Session lama] ──► [Cart]      ← tidak ada yang merujuk: SAMPAH
```

Hal yang penting: GC tidak peduli apakah kamu "masih butuh" sebuah objek. Ia hanya peduli apakah objek itu **masih bisa dijangkau**. Map global yang terus diisi tanpa pernah dihapus tidak akan pernah dibersihkan, meski isinya tidak pernah dibaca lagi. Itu memory leak di Go.

### Kapan GC berjalan? GOGC

GC berjalan ketika heap tumbuh melewati **target** (heap goal). Target dihitung dari heap yang masih hidup setelah GC sebelumnya, dengan pengaturan **GOGC** (default 100):

```
target ≈ heap hidup × (1 + GOGC/100)

GOGC=100, heap hidup 50 MB  →  GC berikutnya saat heap mencapai ~100 MB
GOGC=200, heap hidup 50 MB  →  ~150 MB
GOGC=50,  heap hidup 50 MB  →  ~75 MB
GOGC=off                    →  GC tidak pernah berjalan otomatis
```

Ini **tawar-menawar** antara CPU dan memori:

- GOGC **lebih tinggi** → GC lebih jarang → CPU lebih hemat, memori lebih besar.
- GOGC **lebih rendah** → GC lebih sering → memori lebih hemat, CPU lebih boros.

Program uji: menyimpan ~20 MB data hidup, lalu membuat 500 MB sampah dalam objek kecil 64 byte. Hasil dengan berbagai GOGC:

| GOGC | Jumlah GC | Heap goal akhir | CPU untuk GC |
|---|---|---|---|
| 50 | 52 | 39 MB | 14,9% |
| 100 (default) | 27 | 54 MB | 10,3% |
| 200 | 12 | 79 MB | 5,3% |
| 400 | 6 | 133 MB | 2,8% |
| off | 0 | tak terbatas | 0% |

Menggandakan GOGC kira-kira **memotong separuh** jumlah GC dan biaya CPU-nya, sambil menaikkan pemakaian memori.

Cara mengatur:

```bash
GOGC=200 ./server            # lewat environment variable
```

```go
debug.SetGCPercent(200)      // dari kode (package runtime/debug), mengembalikan nilai lama
```

### GOMEMLIMIT: batas memori lunak

GOGC hanya bicara **rasio**, tidak tahu berapa memori yang tersedia. Jika heap hidup tiba-tiba 1,5 GB dan GOGC=100, target menjadi 3 GB, padahal container kamu hanya punya 2 GB. Hasilnya: **OOMKilled**.

Sejak Go 1.19 ada **GOMEMLIMIT**, batas memori **lunak** untuk seluruh runtime Go:

```bash
GOMEMLIMIT=1800MiB ./server
```

```go
debug.SetMemoryLimit(1800 << 20)
```

Saat total memori mendekati batas, GC berjalan lebih sering supaya tetap di bawahnya, meskipun target GOGC belum tercapai. "Lunak" artinya runtime **berusaha**, tapi tidak menjamin. Jika data hidup memang lebih besar dari batas, program tetap memakai lebih banyak memori (dan GC menjadi sangat sibuk, lihat death spiral di Pendalaman).

### Melihat GC bekerja: `GODEBUG=gctrace=1`

```bash
GODEBUG=gctrace=1 ./server
```

Setiap siklus GC mencetak satu baris ke stderr:

```
gc 4 @0.005s 7%: 0.005+1.6+0.008 ms clock, 0.054+0.051/1.5/1.4+0.087 ms cpu, 19->22->18 MB, 22 MB goal, 0 MB stacks, 0 MB globals, 10 P
```

Bagian yang paling sering dibaca:

- `gc 4`: siklus ke-4.
- `7%`: persentase waktu yang dipakai GC sejak program mulai.
- `0.005+1.6+0.008 ms clock`: durasi tiga fase. Angka pertama dan ketiga adalah **jeda stop-the-world** (semua goroutine berhenti). Di sini 5 µs dan 8 µs, sangat kecil. Angka tengah adalah fase mark yang berjalan **bersamaan** dengan program.
- `19->22->18 MB`: heap saat GC mulai → saat selesai → yang ternyata masih hidup.
- `22 MB goal`: target heap untuk siklus ini.

### Membaca metrik dari kode

```go
import "runtime/metrics"

s := []metrics.Sample{
    {Name: "/gc/cycles/total:gc-cycles"},
    {Name: "/gc/heap/live:bytes"},
    {Name: "/gc/heap/goal:bytes"},
}
metrics.Read(s)
fmt.Println(s[0].Value.Uint64(), s[1].Value.Uint64(), s[2].Value.Uint64())
```

Output nyata setelah satu `runtime.GC()` dengan ~20 MB data hidup:

```
4 21528680 43250794
```

Metrik seperti ini yang biasanya kamu ekspor ke Prometheus (library client Prometheus untuk Go sudah mengumpulkan sebagian besarnya).

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **GC (garbage collector)** | Bagian runtime yang membebaskan memori heap yang tidak bisa dijangkau lagi. |
| **Root** | Titik awal penelusuran: variabel global, stack setiap goroutine, register. |
| **Reachable / terjangkau** | Bisa dicapai dari root lewat rantai pointer. Objek terjangkau tidak akan dibebaskan. |
| **Mark** | Fase menandai semua objek yang terjangkau. |
| **Sweep** | Fase membebaskan objek yang tidak ditandai. |
| **Stop-the-world (STW)** | Jeda singkat ketika semua goroutine dihentikan. Di Go biasanya puluhan mikrodetik. |
| **Concurrent** | Berjalan bersamaan dengan kode program. Sebagian besar kerja GC Go bersifat concurrent. |
| **Heap hidup (live heap)** | Total ukuran objek yang masih terjangkau setelah GC terakhir. |
| **Heap goal** | Ukuran heap yang menjadi pemicu GC berikutnya. |
| **GOGC** | Persentase pertumbuhan heap sebelum GC berikutnya (default 100). |
| **GOMEMLIMIT** | Batas lunak total memori runtime Go (default: tidak terbatas). |
| **OOMKilled** | Container dihentikan kernel karena memakai memori melebihi batasnya. |
| **RSS** | Memori fisik yang benar-benar dipakai proses menurut OS. |

### Cek pemahaman

**1.** Heap hidup setelah GC adalah 300 MB dan GOGC=100. Kira-kira kapan GC berikutnya terjadi?

<details><summary>Jawaban</summary>

Saat heap mencapai sekitar 600 MB (300 + 300 × 100/100). Ditambah sedikit untuk ukuran stack dan global (lihat Pendalaman bagian 4).

</details>

**2.** Service kamu memakai CPU tinggi dan profil menunjukkan banyak waktu di GC, tapi container masih punya banyak memori kosong. Tombol mana yang kamu putar, dan ke arah mana?

<details><summary>Jawaban</summary>

Naikkan GOGC (misalnya 200 atau 400) supaya GC lebih jarang, atau lebih aman: set GOMEMLIMIT dekat batas container lalu naikkan GOGC (atau GOGC=off), sehingga memori kosong dipakai untuk mengurangi frekuensi GC tanpa risiko OOM. Tentu, mengurangi alokasi (topik 02) juga menyelesaikan akar masalahnya.

</details>

**3.** Kenapa map global yang terus diisi bisa menyebabkan memory leak, padahal Go punya GC?

<details><summary>Jawaban</summary>

Karena semua entrinya tetap **terjangkau** dari variabel global. GC hanya membebaskan objek yang tidak terjangkau; ia tidak tahu bahwa kamu tidak akan membacanya lagi. Hapus entri yang tidak dipakai (`delete`), beri batas ukuran, atau pakai TTL.

</details>

**4.** Apa arti `19->22->18 MB` di baris gctrace?

<details><summary>Jawaban</summary>

Heap 19 MB saat GC mulai, 22 MB saat GC selesai (program terus mengalokasi selama fase mark yang concurrent), dan 18 MB yang ternyata masih hidup.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Desain GC Go: pilihan dan alasannya

GC Go adalah **concurrent, tri-color, mark-sweep, non-moving, non-generational**:

| Sifat | Artinya | Alasan desain |
|---|---|---|
| Concurrent | Mark dan sweep berjalan bersamaan dengan goroutine | Latensi rendah untuk server: jeda STW biasanya di bawah 1 ms |
| Mark-sweep | Tandai yang hidup, sapu sisanya | Sederhana, cocok dengan pointer interior Go |
| Non-moving | Objek tidak pernah dipindah | Pointer tetap valid, interop dengan cgo lebih mudah, tidak perlu read barrier |
| Non-generational | Tidak memisahkan objek muda dan tua | Escape analysis sudah menaruh banyak objek berumur pendek di stack, sehingga keuntungan generational lebih kecil dibanding bahasa lain |

Konsekuensinya: Go mengoptimalkan **latensi** (jeda kecil) dengan imbalan **throughput** (GC memakai CPU, kira-kira 25% selama fase mark) dan **memori** (heap boleh tumbuh sampai 2× heap hidup dengan GOGC=100).

---

## 2. Tri-color marking

Setiap objek berada di salah satu dari tiga "warna":

- **Putih:** belum ditemukan. Di akhir mark, objek putih adalah sampah.
- **Abu-abu:** sudah ditemukan, tapi pointer di dalamnya belum diperiksa.
- **Hitam:** sudah ditemukan dan semua pointer di dalamnya sudah diperiksa.

```
Mulai:      root ──► semua yang dirujuk root jadi ABU-ABU

Langkah:    ambil satu objek ABU-ABU
            ├── semua objek PUTIH yang dirujuknya → ABU-ABU
            └── objek itu sendiri → HITAM

Selesai:    tidak ada lagi ABU-ABU → semua PUTIH = sampah

   ┌───────┐        ┌───────┐        ┌───────┐
   │ HITAM │ ─────► │ ABU   │ ─────► │ PUTIH │
   └───────┘        └───────┘        └───────┘
   sudah selesai    antrian kerja     belum ditemukan
```

**Invarian penting:** objek hitam tidak boleh menunjuk langsung ke objek putih. Jika itu terjadi, objek putih tersebut akan dianggap sampah padahal masih dipakai.

---

## 3. Write barrier: kenapa mark bisa berjalan concurrent

Masalahnya: selama GC menandai, program kamu terus mengubah pointer.

```
1. GC sudah memproses A (HITAM). B masih ABU-ABU, B → C (PUTIH).
2. Program:  A.ptr = C      (objek hitam sekarang menunjuk ke putih)
3. Program:  B.ptr = nil    (satu-satunya jalur lain ke C diputus)
4. GC memproses B: tidak menemukan C.
5. C tetap PUTIH → dibebaskan → A.ptr menunjuk memori yang sudah dibebaskan. Crash.
```

Solusinya adalah **write barrier**: selama fase mark, setiap penulisan pointer ke heap melewati sedikit kode tambahan yang ikut "mewarnai" pointer terkait menjadi abu-abu. Go (sejak 1.8) memakai **hybrid write barrier** yang menandai pointer lama (yang ditimpa) dan pointer baru (jika stack goroutine belum dipindai), sehingga stack tidak perlu dipindai ulang di akhir.

Konsekuensi praktis:

- Selama fase mark, setiap penulisan pointer **sedikit lebih mahal**.
- Write barrier hanya aktif saat GC sedang mark. Di luar itu, penulisan pointer normal.
- Menulis data **tanpa pointer** (int, float, byte) tidak pernah kena write barrier.

---

## 4. Siklus GC dan pacer

```
 ┌─────────────┐  ┌───────────────────────────────┐  ┌─────────────┐  ┌──────────────┐
 │ STW: sweep  │  │  MARK (concurrent)            │  │ STW: mark   │  │ SWEEP        │
 │ termination │─►│  • worker GC ~25% GOMAXPROCS  │─►│ termination │─►│ (concurrent, │
 │ (µs)        │  │  • write barrier aktif         │  │ (µs)        │  │  lazy)       │
 └─────────────┘  │  • mark assist bila perlu      │  └─────────────┘  └──────────────┘
                  └───────────────────────────────┘
     0.005 ms               1.6 ms                       0.008 ms
                  ← tiga angka "ms clock" di gctrace →
```

### Mark assist: goroutine kamu ikut membersihkan

Jika program mengalokasi lebih cepat daripada worker GC menandai, heap bisa melewati goal sebelum mark selesai. Untuk mencegahnya, goroutine yang **mengalokasi** dipaksa **membantu** pekerjaan mark sebanding dengan alokasinya (*mark assist*). Inilah jalur di mana GC **langsung menambah latensi request**: handler yang kebetulan mengalokasi saat GC berjalan ikut bekerja untuk GC. Di gctrace, waktu assist adalah angka pertama di bagian tengah `ms cpu` (`0.054+0.051/1.5/1.4+0.087` → assist 0,051 ms, background 1,5 ms, idle 1,4 ms).

### Pacer dan rumus heap goal

**Pacer** adalah bagian runtime yang memutuskan kapan GC mulai dan seberapa keras worker dan assist bekerja, supaya mark selesai tepat saat heap mencapai goal. Sejak Go 1.18, rumus goal menyertakan root (stack dan global), karena memindai root juga pekerjaan GC. Dari `runtime/mgcpacer.go`:

```go
gcPercentHeapGoal = c.heapMarked + (c.heapMarked+c.lastStackScan.Load()+c.globalsScan.Load())*uint64(gcPercent)/100
```

Diperiksa dengan angka nyata dari `runtime/metrics`:

```
/gc/heap/live:bytes  = 21528680
/gc/heap/goal:bytes  = 43250794

goal - 2 × live      = 43250794 - 43057360 = 193434 byte  ← stack + global yang dipindai
```

Ada juga **heap minimum 4 MiB** (dikali GOGC/100): program kecil tidak akan melakukan GC sebelum heap mencapai sekitar 4 MB. Itulah kenapa baris-baris awal gctrace sering menunjukkan `4 MB goal`.

---

## 5. Membaca gctrace secara lengkap

```
gc 4 @0.005s 7%: 0.005+1.6+0.008 ms clock, 0.054+0.051/1.5/1.4+0.087 ms cpu, 19->22->18 MB, 22 MB goal, 0 MB stacks, 0 MB globals, 10 P
```

| Bagian | Nilai | Arti | Metrik terkait |
|---|---|---|---|
| `gc 4` | 4 | nomor siklus | `/gc/cycles/total:gc-cycles` |
| `@0.005s` | 5 ms | waktu sejak program mulai | |
| `7%` | 7% | porsi waktu GC sejak mulai | |
| `0.005+1.6+0.008 ms clock` | | STW sweep term. + mark concurrent + STW mark term. | `/sched/pauses/total/gc:seconds` |
| `0.054+0.051/1.5/1.4+0.087 ms cpu` | | CPU: STW1 + (assist / background / idle) + STW2 | `/cpu/classes/gc/...` |
| `19->22->18 MB` | | heap awal → akhir → hidup | `/gc/heap/live:bytes` |
| `22 MB goal` | | heap goal | `/gc/heap/goal:bytes` |
| `0 MB stacks`, `0 MB globals` | | root yang dipindai | `/gc/scan/stack:bytes`, `/gc/scan/globals:bytes` |
| `10 P` | | GOMAXPROCS | `/sched/gomaxprocs:threads` |
| `(forced)` | | dipicu `runtime.GC()` | |

Contoh baris dengan `(forced)`:

```
gc 4 @0.001s 7%: 0.033+0.084+0.002 ms clock, 0.33+0/0.086/0.022+0.024 ms cpu, 20->20->20 MB, 34 MB goal, 0 MB stacks, 0 MB globals, 10 P (forced)
```

Pola yang perlu dicurigai di production:

- **GC sangat sering** (puluhan per detik) dengan heap hidup kecil: laju alokasi tinggi. Kurangi alokasi atau naikkan GOGC.
- **Heap hidup terus naik** dari siklus ke siklus: kandidat memory leak. Ambil heap profile (topik pprof).
- **Assist tinggi** dibanding background: program mengalokasi jauh lebih cepat dari kemampuan GC; latensi request ikut naik.
- **Heap goal sama dengan memory limit** dan GC beruntun: lihat death spiral di bawah.

Ingat, format gctrace bisa berubah antar versi (dokumentasinya menyebut ini secara eksplisit). Untuk monitoring permanen, pakai `runtime/metrics`.

---

## 6. GOMEMLIMIT secara detail

### Apa yang dihitung

GOMEMLIMIT membatasi **total memori yang dikelola runtime Go**: heap, stack goroutine, metadata GC, dan memori runtime lain (setara `/memory/classes/total:bytes` dikurangi memori yang sudah dikembalikan ke OS). Yang **tidak** dihitung: memori dari cgo/C, mmap manual, dan binary itu sendiri.

### Pola GOGC=off + GOMEMLIMIT

Untuk service yang heap hidupnya kecil dibanding memori container, kombinasi ini memaksimalkan pemakaian memori untuk mengurangi GC:

Workload yang sama (20 MB hidup, 500 MB sampah):

| Pengaturan | Jumlah GC | Heap goal akhir | CPU untuk GC |
|---|---|---|---|
| GOGC=100 | 27 | 52 MB | 10,5% |
| GOGC=off, GOMEMLIMIT=100MiB | 9 | 87 MB | 4,3% |

GC hanya berjalan ketika memori mendekati 100 MiB. Bahayanya: jika heap hidup naik mendekati batas, perilakunya berubah drastis.

### Death spiral

Jika heap **hidup** mendekati atau melebihi batas, setiap GC hanya membebaskan sedikit memori, heap langsung kembali menyentuh batas, dan GC berjalan lagi. CPU habis untuk GC, program hampir tidak maju.

Workload dengan **90 MB data hidup** + 500 MB sampah, GOGC=100:

| GOMEMLIMIT | Jumlah GC | CPU untuk GC |
|---|---|---|
| tidak ada | 13 | 15,2% |
| 150 MiB | 31 | 30,5% |
| 110 MiB | 109 | 45,7% |
| 100 MiB | 122 | 47,2% |

Dan dengan 120 MB data hidup (sudah **melebihi** limit 100 MiB): 97 siklus GC, 48% CPU untuk GC, dan program tetap memakai lebih dari 100 MiB.

Kenapa CPU GC berhenti di sekitar 50%, tidak 100%? Runtime punya **GC CPU limiter** (`runtime/mgclimit.go`) yang membatasi GC ke sekitar 50% CPU dalam jendela waktu tertentu. Ketika batas itu tercapai, runtime **membiarkan memori melewati GOMEMLIMIT** daripada membekukan program. Itu sebabnya disebut batas *lunak*. Di container, akibatnya tetap bisa OOMKilled, tapi setidaknya program tidak macet total sebelumnya.

**Pelajaran:** GOMEMLIMIT bukan pengganti kapasitas. Jika data hidup memang besar, kamu butuh memori lebih atau mengurangi data hidup. Pantau `/gc/heap/live:bytes` dibanding limit, dan pasang alert bila rasio GC CPU tinggi terus-menerus.

---

## 7. GC di container (Kubernetes)

Hal yang sering disalahpahami:

- **Go tidak membaca batas memori cgroup secara otomatis.** Tanpa GOMEMLIMIT, runtime tidak tahu container kamu hanya punya 512 MiB. (Diperiksa di source Go 1.26: runtime membaca `cpu.max` milik cgroup, tapi tidak `memory.max`.)
- **GOMAXPROCS sudah sadar container sejak Go 1.25:** runtime membaca batas CPU cgroup dan memperbaruinya secara berkala. Sebelumnya, `GOMAXPROCS` = jumlah core host, sehingga service dengan limit 2 CPU di node 64 core bisa membuat GC dan scheduler sangat boros.

Pola yang disarankan: set GOMEMLIMIT sekitar **80–90% dari memory limit container**, menyisakan ruang untuk memori non-Go (cgo, buffer kernel di dalam cgroup) dan lonjakan sesaat.

```yaml
containers:
- name: api
  resources:
    limits:
      memory: 1Gi
  env:
  - name: GOMEMLIMIT
    value: "900MiB"
```

Atau ambil langsung dari limit dengan Downward API (nilainya dalam byte), lalu sesuaikan di kode:

```yaml
  env:
  - name: MEM_LIMIT_BYTES
    valueFrom:
      resourceFieldRef:
        resource: limits.memory
```

```go
if v, err := strconv.ParseInt(os.Getenv("MEM_LIMIT_BYTES"), 10, 64); err == nil && v > 0 {
    debug.SetMemoryLimit(v * 9 / 10)
}
```

Tips: GOMEMLIMIT menerima satuan `B`, `KiB`, `MiB`, `GiB`, `TiB` (biner), bukan `M` atau `Mi`.

### Trik lama yang tidak diperlukan lagi

Sebelum Go 1.19, tim di beberapa perusahaan besar memakai **ballast**: mengalokasikan `make([]byte, 10<<30)` yang tidak pernah disentuh supaya heap hidup "terlihat" besar dan GC jarang berjalan. Dengan GOMEMLIMIT + GOGC, trik ini tidak diperlukan lagi.

---

## 8. Mengamati GC: `runtime.MemStats` vs `runtime/metrics`

`runtime.ReadMemStats(&ms)` adalah API lama: satu struct besar, dan pemanggilannya melibatkan stop-the-world. `runtime/metrics` (Go 1.16+) adalah API yang disarankan: kamu memilih metrik yang dibutuhkan, dan daftar metrik bisa bertambah tanpa mengubah API.

| Pertanyaan | runtime/metrics | MemStats (lama) |
|---|---|---|
| Berapa kali GC? | `/gc/cycles/total:gc-cycles` | `NumGC` |
| Heap hidup? | `/gc/heap/live:bytes` | (tidak ada yang persis) |
| Target berikutnya? | `/gc/heap/goal:bytes` | `NextGC` |
| Objek di heap? | `/memory/classes/heap/objects:bytes` | `HeapAlloc` |
| Total memori runtime? | `/memory/classes/total:bytes` | `Sys` |
| CPU untuk GC? | `/cpu/classes/gc/total:cpu-seconds` | `GCCPUFraction` |
| Jeda GC? | `/sched/pauses/total/gc:seconds` (histogram) | `PauseNs` |
| GOGC / limit saat ini? | `/gc/gogc:percent`, `/gc/gomemlimit:bytes` | (tidak ada) |
| Jumlah goroutine? | `/sched/goroutines:goroutines` | (pakai `runtime.NumGoroutine`) |

`metrics.All()` mengembalikan deskripsi semua metrik, termasuk `Kind` (uint64, float64, histogram) dan apakah nilainya kumulatif.

Detail kecil yang ditemukan saat menulis test topik ini: ketika GOGC=off, `/gc/gogc:percent` bernilai `18446744073709551615` (yaitu `-1` sebagai uint64), bukan 0. Jika ingin mengecek GOGC=off, bandingkan dengan `math.MaxUint64` atau pakai `debug.SetGCPercent(-1)` yang mengembalikan `-1`.

### RSS vs heap

Angka yang dilihat Kubernetes adalah memori fisik (RSS / working set), bukan heap Go. Setelah GC, memori kosong tidak langsung dikembalikan ke OS; **scavenger** runtime mengembalikannya secara bertahap di latar belakang (`HeapReleased`, `/memory/classes/heap/released:bytes`). Karena itu RSS sering terlihat lebih besar dari heap hidup. `debug.FreeOSMemory()` memaksa GC dan pengembalian memori, tapi jarang diperlukan; scavenger juga bekerja lebih agresif saat mendekati GOMEMLIMIT.

---

## 9. Memori tanpa pointer tidak dipindai

GC hanya perlu **memindai** isi objek yang berisi pointer. Objek tanpa pointer (`[]byte`, `[]int64`, struct berisi angka saja) dialokasikan di span bertanda *noscan*: GC cukup menandainya hidup tanpa membaca isinya.

Eksperimen: dua slice 2 juta elemen dengan ukuran sama (64 byte per elemen), satu berisi pointer, satu tidak:

```go
type WithPtr struct { ID int64; Name *string; Pad [6]int64 }
type NoPtr   struct { ID int64; Name int64;   Pad [6]int64 }
```

```
WithPtr    live= 122MB scan/heap= 122MB runtime.GC()=1.98ms
NoPtr      live= 122MB scan/heap=   0MB runtime.GC()=110µs
```

Ukuran heap sama, tapi heap yang perlu dipindai (`/gc/scan/heap:bytes`) 122 MB vs 0, dan `runtime.GC()` sekitar 18× lebih cepat. Ingat bahwa `string`, slice, map, interface, dan `time.Time` (yang menyimpan pointer ke `Location`) semuanya mengandung pointer.

Untuk cache in-memory besar, teknik seperti menyimpan data di `[]byte` besar dan memakai index integer (bukan pointer) dipakai library cache populer justru untuk alasan ini.

---

## 10. Finalizer dan `runtime.AddCleanup` (Go 1.24)

Kadang objek Go membungkus resource di luar heap (file descriptor, memori C). Sebagai **jaring pengaman** jika pengguna lupa `Close()`, kamu bisa meminta runtime menjalankan fungsi setelah objek tidak terjangkau.

### `runtime.SetFinalizer` (lama) dan masalahnya

```go
runtime.SetFinalizer(f, func(f *File) { syscall.Close(f.fd) })
```

- Finalizer menerima objeknya sendiri, sehingga bisa **menghidupkannya kembali** (resurrection). Akibatnya objek butuh minimal dua siklus GC untuk benar-benar bebas.
- Objek dalam **siklus referensi** yang punya finalizer **tidak pernah** dikoleksi. Diuji: dua `*Node` yang saling menunjuk, masing-masing dengan `SetFinalizer`, tidak menghasilkan satu pun finalizer setelah GC berulang selama 500 ms; versi yang sama dengan `AddCleanup` menjalankan kedua cleanup.
- Hanya satu finalizer per objek, dan harus di pointer awal alokasi.

### `runtime.AddCleanup` (Go 1.24)

```go
func AddCleanup[T, S any](ptr *T, cleanup func(S), arg S) Cleanup
```

```go
type File struct {
    fd   int
    name string
}

func Open(name string) *File {
    f := &File{fd: openFD(name), name: name}
    runtime.AddCleanup(f, func(fd int) { closeFD(fd) }, f.fd) // arg = fd, BUKAN f
    return f
}
```

Perbedaan penting: cleanup menerima **argumen terpisah** (`arg`), bukan objeknya. Objek tidak bisa dihidupkan kembali, sehingga bisa dibebaskan dalam satu siklus, siklus referensi tidak lagi menjadi masalah, dan satu objek boleh punya banyak cleanup. `Cleanup.Stop()` membatalkannya (misalnya setelah `Close()` eksplisit, supaya tidak ada rilis ganda; ini Soal 4).

Jebakan yang wajib diketahui:

1. **Jangan mereferensikan objek dari cleanup atau arg.** Jika closure atau `arg` menunjuk ke objek, objek itu selalu terjangkau dan cleanup **tidak pernah** berjalan. Go 1.26 mendeteksi kasus yang langsung dan panic, diuji di mesin ini:

   ```go
   n := &Node{name: "x"}
   runtime.AddCleanup(n, func(s string) { ch <- n.name }, "x")
   // panic: runtime.AddCleanup: cleanup function closes over ptr, cleanup will never run
   ```

   Tapi referensi **tidak langsung** lolos tanpa peringatan: closure yang menangkap `w := &struct{ n *Node }{n}` lalu memakai `w.n` tidak memicu panic, dan cleanup-nya diam-diam tidak pernah berjalan (diuji: tidak ada event setelah GC berulang selama 500 ms). Jadi jangan mengandalkan pemeriksaan runtime; buat closure yang hanya menerima data yang dibutuhkan lewat `arg`.
2. **Objek kecil tanpa pointer mungkin tidak pernah dikoleksi.** Allocator menggabungkan objek ≤ 16 byte tanpa pointer ke dalam satu blok (*tiny allocator*). Blok itu baru bebas jika **semua** isinya mati. Diuji di Go 1.26:

   ```
   type File struct { fd int; name string }   → cleanup jalan, fd 42
   type Tiny struct { fd int }                → cleanup Tiny (8 byte, tanpa pointer) belum jalan
   ```

3. **Tidak ada jaminan waktu, bahkan tidak ada jaminan berjalan** (misalnya program keburu exit). Cleanup bukan pengganti `Close()`/`defer`. Ia hanya jaring pengaman plus tempat yang baik untuk log "resource bocor, lupa Close?".
4. Cleanup berjalan di goroutine terpisah dan bisa paralel satu sama lain. Lindungi state bersama dengan mutex.

---

## 11. Weak pointer: package `weak` (Go 1.24)

Pointer biasa membuat objek tetap hidup. **Weak pointer** merujuk objek **tanpa** mencegahnya dikoleksi:

```go
v := &File{fd: 7}
wp := weak.Make(v)
fmt.Println(wp.Value() == v) // true: objek masih hidup
runtime.KeepAlive(v)

runtime.GC()                 // v tidak terjangkau lagi lewat pointer kuat
fmt.Println(wp.Value())      // <nil>
```

Output nyata:

```
sebelum GC: true true
setelah GC: <nil>
```

Kegunaan:

- **Cache yang tidak menahan memori:** "kalau objek ini masih dipakai di tempat lain, kembalikan; kalau tidak, biarkan GC mengambilnya". Biasanya dipadukan dengan `AddCleanup` untuk menghapus entri map yang sudah mati (Soal 5).
- **Kanonikalisasi / interning:** package `unique` (Go 1.23) memakai mekanisme serupa untuk menyimpan satu salinan string/nilai yang sama.
- `weak.Pointer` bisa dibandingkan dengan `==`: dua weak pointer sama jika dibuat dari pointer yang sama. Ini berguna untuk memastikan cleanup nilai lama tidak menghapus entri yang sudah diisi nilai baru.

Jebakan yang sama dengan cleanup berlaku: objek tiny tanpa pointer bisa bertahan lebih lama dari yang kamu kira.

---

## 12. Green Tea GC: default di Go 1.26

**Green Tea** adalah algoritma mark baru. Di Go 1.25 ia tersedia sebagai eksperimen (`GOEXPERIMENT=greenteagc`). Di Go 1.26 ia **aktif secara default**. Ini diverifikasi langsung di source toolchain yang dipakai: `src/internal/buildcfg/exp.go` memiliki `GreenTeaGC: true` di konfigurasi baseline, dan build dengan `GOEXPERIMENT=nogreenteagc` menonaktifkannya.

Idenya (dari komentar di `runtime/mgcmark_greenteagc.go`): GC lama memproses objek satu per satu dengan urutan yang melompat-lompat di memori, sehingga sering cache miss. Green Tea **menunda** pemindaian dan mengumpulkan objek-objek kecil yang berada di **span (halaman memori) yang sama**, lalu memindai satu span sekaligus. Hasilnya locality lebih baik, metadata diakses lebih jarang, dan ada peluang prefetch/SIMD.

Eksperimen di mesin ini (workload 20 MB hidup, 500 MB sampah dalam objek 64 byte, GOGC=100, masing-masing 3 run):

| Build | Jumlah GC | CPU untuk GC |
|---|---|---|
| default Go 1.26 (Green Tea) | 27 | 10,1–10,3% |
| `GOEXPERIMENT=nogreenteagc` | 27–28 | 21,2–21,5% |

Jumlah siklus sama (pacer tidak berubah), tapi tiap siklus jauh lebih murah. Hati-hati menggeneralisasi: ini satu microbenchmark dengan banyak objek kecil berpointer, kasus yang memang diuntungkan Green Tea. Workload lain bisa melihat selisih kecil atau tidak ada. Jika menemukan regresi setelah upgrade ke Go 1.26, `GOEXPERIMENT=nogreenteagc` saat build adalah cara membandingkannya (dan laporkan ke tim Go).

---

## 13. Jebakan yang sering terjadi

1. **Memanggil `runtime.GC()` di kode production** "untuk membersihkan memori". Ini blocking dan memakan CPU; pacer sudah lebih tahu kapan GC perlu. Pengecualian wajar: test, benchmark, dan tool yang mengukur memori.
2. **GOGC tinggi tanpa GOMEMLIMIT di container.** Lonjakan data hidup langsung menjadi OOMKilled.
3. **GOMEMLIMIT terlalu dekat dengan heap hidup.** Death spiral: CPU GC 45–50%, latensi naik, throughput turun.
4. **Mengukur memori dari RSS saja.** RSS mencakup memori yang belum dikembalikan scavenger. Bandingkan dengan `/gc/heap/live:bytes`.
5. **Mengandalkan finalizer/cleanup untuk menutup resource.** Selalu `Close()` eksplisit.
6. **Leak lewat referensi yang tidak terlihat:** goroutine yang menunggu selamanya (stack-nya dan semua yang dirujuknya tetap hidup), sub-slice dari buffer besar, `time.Ticker` yang tidak di-`Stop`, map global tanpa batas.
7. **Mengabaikan alokasi dan langsung memutar GOGC.** Tuning GC mengubah tawar-menawar CPU/memori; mengurangi alokasi memperbaiki keduanya.

---

## 14. Checklist best practice

1. Biarkan default (GOGC=100, tanpa limit) sampai ada bukti masalah.
2. Di container: set **GOMEMLIMIT ≈ 80–90%** dari memory limit.
3. Butuh hemat CPU dan memori berlebih? Naikkan GOGC **bersama** GOMEMLIMIT, bukan GOGC saja.
4. Ekspor metrik: heap hidup, heap goal, siklus GC, CPU GC, jeda GC, jumlah goroutine. Alert jika CPU GC tinggi terus-menerus.
5. Investigasi dengan `GODEBUG=gctrace=1` dan heap profile sebelum mengubah pengaturan.
6. Kurangi pointer di struktur data besar (noscan).
7. `AddCleanup` dan `weak` hanya sebagai jaring pengaman / cache, dengan memperhatikan tiny allocator.
8. Setelah upgrade versi Go, ukur ulang: GC berubah (Green Tea di 1.26).

---

## Ringkasan

- GC Go: concurrent tri-color mark-sweep, non-moving, non-generational. Jeda STW biasanya mikrodetik; biayanya CPU (~25% saat mark) dan memori.
- Write barrier menjaga invarian tri-color saat program mengubah pointer selama mark. Mark assist membuat goroutine yang mengalokasi ikut membantu GC.
- Heap goal = live + (live + stack + global) × GOGC/100, dengan minimum ~4 MiB. Menggandakan GOGC ≈ memotong separuh frekuensi GC.
- GOMEMLIMIT adalah batas lunak total memori runtime. Kombinasi GOGC=off/tinggi + GOMEMLIMIT efektif, tapi limit terlalu ketat memicu death spiral (diukur: 122 siklus, 47% CPU), dibatasi GC CPU limiter ~50%.
- Go tidak membaca memory limit container; set GOMEMLIMIT sendiri (80–90%). GOMAXPROCS sudah sadar cgroup sejak Go 1.25.
- `runtime/metrics` adalah API observasi yang disarankan; `gctrace` untuk investigasi.
- Data tanpa pointer tidak dipindai GC (diukur: 122 MB vs 0 MB scan).
- `runtime.AddCleanup` dan `weak.Pointer` (Go 1.24) menggantikan finalizer untuk banyak kasus; waspadai closure yang menangkap objek dan tiny allocator.
- Green Tea GC aktif default di Go 1.26 (opt-out `GOEXPERIMENT=nogreenteagc`).

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

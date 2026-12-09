# pprof: CPU, Heap, Goroutine & Block Profile

Endpoint kamu tiba-tiba lambat, memori pod naik terus, atau jumlah goroutine di dashboard terus bertambah. Tebakan seperti "pasti karena JSON" atau "mungkin database" sering salah, dan perbaikan berdasarkan tebakan bisa membuang waktu berhari-hari. Go punya alat bawaan untuk berhenti menebak: **pprof**. Topik ini mengajarkan cara mengambil profil, membacanya, dan memakainya di production dengan aman.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menyebutkan jenis-jenis profil (CPU, heap, allocs, goroutine, block, mutex) dan pertanyaan apa yang dijawab masing-masing.
- **(Dasar)** Mengambil profil dari test/benchmark (`go test -cpuprofile`) dan dari server (`net/http/pprof`).
- **(Dasar)** Membaca output `top` dan `list` di `go tool pprof`, termasuk beda `flat` dan `cum`.
- Menjelaskan bahwa profiler bekerja dengan **sampling** dan apa konsekuensinya bagi angka yang kamu lihat.
- Membedakan `inuse_space` dan `alloc_space`, dan tahu kapan memakai masing-masing.
- Mendeteksi goroutine leak dari goroutine profile, dan contention dari block/mutex profile.
- Memasang pprof di production tanpa membuka celah keamanan.
- Memakai profiler label dan menjelaskan PGO secara singkat.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Semua angka di topik ini berasal dari run nyata di **Apple M4 (darwin/arm64), Go 1.26.0**. Di mesinmu angkanya akan berbeda, tapi polanya sama.

---

## 🌱 Dasar

### Analogi: kamera yang memotret 100 kali per detik

Bayangkan kamu ingin tahu di mana karyawan sebuah kantor menghabiskan waktunya. Kamu tidak mengikuti setiap orang sepanjang hari. Kamu memasang kamera yang **memotret seluruh kantor 100 kali per detik**, lalu di akhir hari menghitung: "di 70% foto, orang sedang di ruang rapat".

Itulah cara kerja CPU profiler Go:

- Sekitar **100 kali per detik**, runtime "memotret" goroutine yang sedang memakai CPU dan mencatat **stack**-nya (fungsi apa memanggil fungsi apa).
- Di akhir, `go tool pprof` menghitung: fungsi mana yang paling sering muncul di foto.

Karena berupa foto acak, hasilnya **perkiraan statistik**, bukan stopwatch per fungsi. Makin lama direkam, makin akurat. Overhead-nya kecil, sehingga aman dinyalakan sebentar di production.

### Jenis profil dan pertanyaan yang dijawab

| Profil | Pertanyaan yang dijawab | Default aktif? |
|---|---|---|
| **cpu** | Fungsi mana yang memakan waktu CPU? | Ya, saat diminta (direkam selama N detik) |
| **heap** | Memori apa yang **masih hidup** sekarang, dan siapa yang mengalokasikannya? | Ya |
| **allocs** | Siapa yang paling banyak **mengalokasikan** sejak program mulai (termasuk yang sudah jadi sampah)? | Ya |
| **goroutine** | Goroutine apa saja yang ada sekarang, dan sedang di baris mana? | Ya |
| **block** | Di mana goroutine **menunggu** (channel, `select`, `Mutex.Lock`, `WaitGroup.Wait`)? | **Tidak**, harus dinyalakan |
| **mutex** | Lock mana yang paling sering membuat goroutine lain menunggu? | **Tidak**, harus dinyalakan |
| **threadcreate** | Apa yang membuat thread OS baru? | Ya (jarang dipakai) |

Heap dan allocs sebenarnya data yang sama, hanya beda sudut pandang default. Kamu akan melihatnya di Pendalaman.

### Cara 1: dari benchmark (paling mudah untuk belajar)

Misalkan ada fungsi pembuat laporan CSV yang terasa lambat:

```go
func BuildReport(users []User) string {
    var lines []string
    for _, u := range users {
        h := sha256.Sum256([]byte(u.Email))
        lines = append(lines, fmt.Sprintf("%d,%s,%s", u.ID, strings.ToUpper(u.Name), hex.EncodeToString(h[:])))
    }
    sort.Strings(lines)
    out := ""
    for _, l := range lines {
        out += l + "\n"
    }
    return out
}

func BenchmarkBuildReport(b *testing.B) {
    us := MakeUsers(2000)
    for b.Loop() {
        BuildReport(us)
    }
}
```

Jalankan benchmark sambil merekam CPU dan memori:

```
go test -run='^$' -bench=. -benchmem -cpuprofile cpu.out -memprofile mem.out
```

Output (Apple M4, Go 1.26.0):

```
BenchmarkBuildReport-10    	     114	  10134103 ns/op	164273065 B/op	   15767 allocs/op
```

Sekitar 10 ms dan **164 MB** per panggilan untuk 2000 baris. Angka memori itu mencurigakan. Sekarang buka profil memorinya:

```
go tool pprof -top -sample_index=alloc_space mem.out
```

```
      flat  flat%   sum%        cum   cum%
   17.37GB 99.74% 99.74%    17.41GB   100%  demo.BuildReport
         0     0% 99.74%    17.41GB   100%  demo.BenchmarkBuildReport
```

Semua alokasi ada di `BuildReport`. Baris mana? Pakai `list`:

```
go tool pprof -list BuildReport -sample_index=alloc_space mem.out
```

```
   23.84MB    65.34MB     22:		lines = append(lines, fmt.Sprintf(...))
         .          .     23:	}
         .          .     24:	sort.Strings(lines)
         .          .     25:	out := ""
         .          .     26:	for _, l := range lines {
   17.35GB    17.35GB     27:		out += l + "\n"
```

Ketemu: `out += l + "\n"` membuat string baru **setiap iterasi** dan menyalin seluruh isi sebelumnya. Itu O(n²). Ganti dengan `strings.Builder` (plus `make` dengan kapasitas untuk `lines`), lalu ukur lagi:

```
BenchmarkBuildReport-10        	     128	   9263969 ns/op	164273438 B/op	   15772 allocs/op
BenchmarkBuildReportFast-10    	    2710	    444688 ns/op	  706889 B/op	   13746 allocs/op
```

Sekitar **20× lebih cepat** dan memori per panggilan turun dari 164 MB ke 0,7 MB, hanya dengan mengubah beberapa baris. Inilah alur kerja yang benar: **ukur → lihat profil → perbaiki satu hal → ukur lagi**.

### Membaca `top`: flat vs cum

```
      flat  flat%   sum%        cum   cum%
     0.07s  3.83% 88.52%      0.07s  3.83%  runtime.memmove
     0.02s  1.09% 92.90%      0.06s  3.28%  runtime.scanObject
```

- **flat**: waktu (atau byte) yang dihabiskan **di dalam fungsi itu sendiri**, tidak termasuk fungsi yang dipanggilnya.
- **cum** (cumulative): waktu fungsi itu **plus semua yang dipanggilnya**.
- **sum%**: jumlah berjalan `flat%` dari baris paling atas sampai baris ini.

Analogi: manajer yang `flat`-nya kecil tapi `cum`-nya besar berarti ia sendiri tidak banyak bekerja, tapi timnya yang ia suruh sangat sibuk. Mulailah dari `top` (urut flat) untuk mencari "siapa yang benar-benar bekerja", dan `top -cum` untuk mencari "jalur mana yang mahal".

### Cara 2: dari server yang sedang berjalan (`net/http/pprof`)

Untuk aplikasi web, profil paling berharga diambil **dari server sungguhan** dengan traffic sungguhan. Package `net/http/pprof` menyediakan endpoint HTTP-nya:

```go
import (
    "net/http"
    "net/http/pprof"
)

func startAdmin() {
    mux := http.NewServeMux()
    mux.HandleFunc("/debug/pprof/", pprof.Index)
    mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
    mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
    mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
    mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
    // Port ADMIN, hanya localhost. JANGAN port publik.
    go http.ListenAndServe("127.0.0.1:6060", mux)
}
```

Lalu dari terminal di mesin yang sama (atau lewat `kubectl port-forward`):

```
go tool pprof http://127.0.0.1:6060/debug/pprof/profile?seconds=30   # CPU 30 detik
go tool pprof http://127.0.0.1:6060/debug/pprof/heap                 # memori hidup
curl 'http://127.0.0.1:6060/debug/pprof/goroutine?debug=1'          # teks, bisa dibaca langsung
```

Membuka `http://127.0.0.1:6060/debug/pprof/` di browser menampilkan daftar profil beserta jumlahnya (`allocs`, `block`, `goroutine`, `heap`, `mutex`, `threadcreate`, plus `cmdline`, `profile`, `symbol`, `trace`).

> **Penting:** endpoint ini membocorkan banyak informasi internal dan bisa dipakai untuk membebani server. **Jangan pernah** memasangnya di port publik. Detailnya di Pendalaman bagian 7.

### Cara 3: dari kode (`runtime/pprof`)

Untuk CLI, job batch, atau test, rekam langsung ke file:

```go
f, _ := os.Create("cpu.out")
if err := pprof.StartCPUProfile(f); err != nil {
    log.Fatal(err)
}
defer pprof.StopCPUProfile()

runBatchJob()
```

Untuk heap: `pprof.Lookup("heap").WriteTo(f, 0)`. Angka `0` artinya format biner (untuk `go tool pprof`), sedangkan `1` adalah format teks yang bisa dibaca manusia.

### Goroutine profile: "foto" semua goroutine

Program ini sengaja membuat 3 goroutine yang menunggu channel selamanya, lalu mencetak goroutine profile dalam format teks (`debug=1`):

```go
func leakyWorker(ch chan int) { <-ch }

func main() {
    for i := 0; i < 3; i++ {
        go leakyWorker(make(chan int)) // tidak ada yang pernah mengirim
    }
    time.Sleep(50 * time.Millisecond)
    pprof.Lookup("goroutine").WriteTo(os.Stdout, 1)
}
```

Output (path file dipersingkat):

```
goroutine profile: total 4
3 @ 0x10040fa7c 0x1003ab200 0x1003aad84 0x10045ebb4 0x100416184
#	0x10045ebb3	main.leakyWorker+0x23	/demo/main.go:9

1 @ 0x1003d6a1c 0x10040ee34 0x100450e84 0x100450cb0 0x10044e4b4 0x10045eb70 0x1003dfde4 0x100416184
#	0x100450e83	runtime/pprof.writeRuntimeProfile+0xb3	/usr/local/go/src/runtime/pprof/pprof.go:851
#	0x100450caf	runtime/pprof.writeGoroutine+0x4f	/usr/local/go/src/runtime/pprof/pprof.go:784
#	0x10044e4b3	runtime/pprof.(*Profile).WriteTo+0x143	/usr/local/go/src/runtime/pprof/pprof.go:408
#	0x10045eb6f	main.main+0xbf				/demo/main.go:16
#	0x1003dfde3	runtime.main+0x2b3			/usr/local/go/src/runtime/proc.go:290
```

Baca seperti ini: "**3** goroutine punya stack yang sama persis, berhenti di `main.leakyWorker` baris 9". Grup kedua adalah goroutine `main` yang sedang menulis profil itu sendiri. Di server sungguhan, kalau angka seperti ini terus naik dari 3 ke 300 ke 30.000, kamu menemukan **goroutine leak**.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Profil** | Kumpulan stack trace beserta angka (waktu, byte, jumlah) yang menjelaskan "di mana sesuatu terjadi". |
| **Stack trace** | Urutan pemanggilan fungsi: `main` → `handler` → `BuildReport` → ... |
| **Sampling** | Mengambil contoh berkala, bukan mencatat semua kejadian. Murah, tapi hasilnya perkiraan. |
| **flat** | Biaya di dalam fungsi itu sendiri. |
| **cum** | Biaya fungsi itu ditambah semua fungsi yang dipanggilnya. |
| **inuse** | Memori yang masih hidup (belum dibebaskan GC) saat profil diambil. |
| **alloc** | Total memori yang pernah dialokasikan, termasuk yang sudah dibebaskan. |
| **Hot path** | Kode yang sangat sering dijalankan, sehingga perbaikan kecil di sana berdampak besar. |
| **Contention** | Perebutan: banyak goroutine ingin memakai lock/channel yang sama sehingga harus antre. |
| **Goroutine leak** | Goroutine yang tidak pernah selesai (biasanya menunggu selamanya), menumpuk dan memakan memori. |
| **Flame graph** | Visualisasi profil berupa tumpukan kotak: lebar kotak = porsi biaya. |
| **PGO** | Profile-Guided Optimization: compiler memakai CPU profile production untuk mengoptimasi build. |

### Cek pemahaman

**1.** Fungsi `handler` punya `flat` 0,01s dan `cum` 2s. Apa artinya?

<details><summary>Jawaban</summary>

`handler` sendiri hampir tidak memakai CPU, tapi fungsi-fungsi yang dipanggilnya memakai total sekitar 2 detik. Cari "anak" yang mahal dengan `list handler` atau `peek handler`.

</details>

**2.** Server kamu memorinya naik terus. Profil apa yang pertama kamu ambil, `heap` (inuse) atau `allocs`?

<details><summary>Jawaban</summary>

`heap` dengan sudut pandang `inuse_space`: kamu ingin tahu siapa yang **menahan** memori sekarang. `allocs` (alloc_space) menjawab pertanyaan lain: siapa yang membuat banyak sampah sehingga GC sibuk dan CPU naik.

</details>

**3.** Kamu membuka `/debug/pprof/block` tapi isinya kosong, padahal kamu yakin ada banyak goroutine menunggu channel. Kenapa?

<details><summary>Jawaban</summary>

Block profile **tidak aktif secara default**. Nyalakan dulu dengan `runtime.SetBlockProfileRate(rate)`. Hal yang sama berlaku untuk mutex profile (`runtime.SetMutexProfileFraction`).

</details>

**4.** Kenapa `go tool pprof` bisa menunjukkan angka yang sedikit berbeda setiap kali kamu merekam workload yang sama?

<details><summary>Jawaban</summary>

Karena profiler memakai **sampling**. CPU profile memotret sekitar 100 kali per detik, heap profile mencatat sebagian alokasi secara acak. Hasilnya perkiraan statistik; angkanya stabil secara proporsi, bukan persis.

</details>

**5.** Bolehkah `import _ "net/http/pprof"` di aplikasi yang memakai `http.ListenAndServe(":8080", nil)`?

<details><summary>Jawaban</summary>

Berbahaya. Import itu mendaftarkan handler di `http.DefaultServeMux`, dan `ListenAndServe(":8080", nil)` melayani `DefaultServeMux` di port publik. Hasilnya, siapa pun di internet bisa membuka `/debug/pprof/`. Pakai mux terpisah di port admin.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Cara kerja profiler: semuanya sampling

### CPU profile

```
  thread OS menjalankan goroutine
  ───────────────────────────────────────────────────────────► waktu
      │10ms     │10ms     │10ms     │10ms
      ▼         ▼         ▼         ▼
   SIGPROF   SIGPROF   SIGPROF   SIGPROF       (timer OS, default 100 Hz)
      │
      └─► signal handler runtime: catat stack goroutine yang sedang jalan
          ke buffer → goroutine profiler menulis ke io.Writer (protobuf ter-gzip)
```

- Default **100 sampel per detik per thread yang sedang memakai CPU**. Setiap sampel bernilai sekitar 10 ms.
- Hanya waktu **on-CPU** yang terlihat. Goroutine yang menunggu database, channel, atau lock **tidak memakan CPU**, jadi tidak muncul. Untuk waktu menunggu, pakai block profile atau execution tracer (topik 04).
- Header `go tool pprof` menunjukkan `Duration: 1.30s, Total samples = 1.83s (140.46%)`. Lebih dari 100% itu normal: beberapa thread berjalan paralel (goroutine kamu dan worker GC), sehingga total waktu CPU melebihi waktu dinding.

### Heap profile

Runtime tidak mencatat **setiap** alokasi (terlalu mahal). Variabel `runtime.MemProfileRate` (default **512 KiB**) mengatur sampling: rata-rata satu sampel per 512 KiB yang dialokasikan. Alokasi besar hampir pasti tercatat, alokasi kecil hanya sebagian.

Contoh nyata: program yang mengalokasikan 100 × 64 KiB (6,4 MB) di `loadCache`. Format teks `debug=1` menampilkan **sampel mentah**, sementara `go tool pprof` **menskalakan** sampel kembali ke perkiraan total:

```
debug=1 (mentah):   11: 720896 [11: 720896] @ ...  main.loadCache     ← 11 dari 100 objek tersampel
go tool pprof:      4.79MB 76.12% 76.12%  4.79MB 76.12%  main.loadCache   ← perkiraan setelah diskalakan
```

Angka 4,79 MB bukan 6,4 MB, dan di run lain bisa berbeda lagi. Itu sifat sampling. Jika butuh angka persis (misalnya di test), set `runtime.MemProfileRate = 1` di awal program, atau `go test -memprofilerate=1`. Ini mahal; jangan lakukan di production.

### Goroutine, block, mutex

- **goroutine**: bukan sampling. Saat diminta, runtime mengambil stack **semua** goroutine (dengan jeda stop-the-world singkat; format `debug=2` bahkan menahan stop-the-world selama seluruh dump). Dengan ratusan ribu goroutine, biayanya signifikan.
- **block**: dicatat saat goroutine selesai menunggu, dengan sampling berdasarkan durasi (lihat bagian 6).
- **mutex**: dicatat saat lock yang diperebutkan dilepas, dengan sampling 1/N (lihat bagian 6).

---

## 2. Alur kerja: jangan langsung mengoptimasi

```
  1. Gejala        "p99 /report naik dari 80ms ke 900ms"
       │
  2. Reproduksi    benchmark / load test yang bisa diulang
       │
  3. Profil        cpu? heap? block? (pilih sesuai gejala)
       │
  4. Hipotesis     "string concatenation O(n²) di BuildReport"
       │
  5. Ubah SATU hal
       │
  6. Ukur ulang    benchmark -count=10 + benchstat, profil lagi
       └─────────► kembali ke 3 bila belum cukup
```

Contoh `BuildReport` di bagian Dasar menyimpan satu pelajaran penting. Lihat **CPU** profile-nya:

```
go tool pprof -top -nodecount=8 cpu.out
```

```
      flat  flat%   sum%        cum   cum%
     0.45s 24.59% 24.59%      0.45s 24.59%  runtime.madvise
     0.42s 22.95% 47.54%      0.42s 22.95%  runtime.pthread_cond_wait
     0.25s 13.66% 61.20%      0.25s 13.66%  runtime.pthread_cond_signal
     0.17s  9.29% 70.49%      0.17s  9.29%  runtime.kevent
     0.16s  8.74% 79.23%      0.16s  8.74%  runtime.pthread_kill
     0.10s  5.46% 84.70%      0.10s  5.46%  runtime.usleep
     0.07s  3.83% 88.52%      0.07s  3.83%  runtime.memmove
     0.04s  2.19% 90.71%      0.04s  2.19%  runtime.pthread_cond_timedwait_relative_np
```

Tidak ada satu pun fungsi milik kita di daftar teratas. Semuanya runtime: `madvise` (mengembalikan memori ke OS), `pthread_cond_*` (membangunkan/menidurkan thread GC), `memmove` (menyalin string). Ini pola yang sering membingungkan pemula. **Jika CPU profile didominasi runtime (malloc, GC, madvise, memmove), masalahmu kemungkinan besar alokasi**, dan jawabannya ada di memory profile, bukan di CPU profile. Itulah kenapa di bagian Dasar kita langsung lompat ke `-memprofile`.

`list BuildReport` di CPU profile juga menunjuk baris yang sama (`90ms` di `out += l + "\n"`), tapi jauh lebih jelas di memory profile (`17.35GB`).

---

## 3. `go tool pprof`: perintah yang paling sering dipakai

```
go tool pprof [binary] profil              # mode interaktif
go tool pprof -top profil                  # langsung cetak top
go tool pprof -http=:8080 profil           # web UI di browser
```

Binary (misalnya `demo.test` hasil `go test -cpuprofile`) opsional di Go modern karena profil sudah menyimpan nama simbol, tapi tetap berguna untuk `disasm`.

| Perintah (mode interaktif) | Fungsi |
|---|---|
| `top`, `top 20` | Fungsi teratas berdasarkan flat |
| `top -cum` | Berdasarkan cum: jalur mana yang mahal |
| `list <regex>` | Source code beranotasi per baris |
| `peek <regex>` | Siapa memanggil fungsi ini dan apa yang dipanggilnya |
| `web` | Graf panggilan (butuh Graphviz `dot`) |
| `disasm <regex>` | Assembly beranotasi |
| `sample_index=alloc_space` | Ganti sudut pandang (heap) |
| `focus=<regex>`, `ignore=<regex>` | Saring stack |
| `tagfocus=endpoint=/report` | Saring berdasarkan profiler label |

Opsi baris perintah yang berguna:

- `-diff_base=lama.out baru.out`: tampilkan **selisih** dua profil. Bagus untuk "apa yang berubah setelah deploy?".
- `-nodecount=N`: batasi jumlah baris.
- `-http=:8080`: web UI dengan tampilan **Top**, **Graph**, **Flame Graph**, **Source**, **Peek**. Tampilan Graph butuh Graphviz; Flame Graph tidak.

### Membaca flame graph

```
 ┌──────────────────────────────────────────────────────────────────────┐
 │ testing.(*B).runN                                                    │
 ├──────────────────────────────────────────────────────────────────────┤
 │ demo.BuildReport                                                     │
 ├──────────────────────────────────────────────────┬──────────┬────────┤
 │ runtime.concatstring3 (out += ...)               │ fmt.Spr..│ sort...│
 ├──────────────────────────────────────────────────┤          │        │
 │ runtime.mallocgc                                 │          │        │
 └──────────────────────────────────────────────────┴──────────┴────────┘
   ◄────────────── lebar = porsi biaya ──────────────►
```

- Sumbu Y: kedalaman stack (pemanggil di atas, yang dipanggil di bawah, pada tampilan pprof).
- Sumbu X: **bukan waktu**, melainkan porsi sampel. Urutan kiri-kanan tidak berarti apa pun.
- Cari "dataran lebar" di bagian bawah: itu tempat waktu benar-benar dihabiskan.

---

## 4. Heap: inuse vs alloc

Satu heap profile berisi empat angka per stack:

| sample_index | Arti | Pertanyaan |
|---|---|---|
| `inuse_space` | byte yang **masih hidup** | "Siapa menahan memori?" (memory leak, RSS tinggi) |
| `inuse_objects` | jumlah objek hidup | "Siapa membuat banyak objek kecil yang hidup?" |
| `alloc_space` | total byte **pernah dialokasikan** | "Siapa membuat GC sibuk?" (CPU tinggi karena GC) |
| `alloc_objects` | total objek pernah dialokasikan | "Siapa paling sering memanggil malloc?" |

`/debug/pprof/heap` default ke `inuse_space`, sedangkan `/debug/pprof/allocs` dan `go test -memprofile` default ke `alloc_space`. Datanya sama; yang berbeda hanya sudut pandang default. Kamu bisa ganti dengan `-sample_index=...`.

Format teks `debug=1` memperlihatkan keempatnya:

```
heap profile: 12: 593504 [12: 593505] @ heap/1048576
11: 720896 [11: 720896] @ 0x10255e4bc 0x102561580 0x1025b125c ...
#	0x1025b125b	main.alloc+0x1db	/demo/main.go:17
```

Baca: `inuse_objects: inuse_bytes [alloc_objects: alloc_bytes]`. Baris pertama adalah total; `heap/1048576` menunjukkan sampling rate (dalam format lama dikali 2). Di soal Latihan kamu akan mem-parse format ini.

### Jebakan: heap profile adalah data GC terakhir

Dokumentasi `runtime/pprof` menyebut heap profile melaporkan keadaan **per GC terakhir yang selesai**, bukan detik ini. Alokasi yang terjadi setelah GC terakhir belum terlihat sebagai inuse. Di test atau program kecil, panggil `runtime.GC()` sebelum mengambil profil. Lewat HTTP, pakai `/debug/pprof/heap?gc=1`.

### Memory leak vs memori yang "wajar besar"

`inuse_space` yang besar belum tentu leak. Ambil dua profil dengan jeda (misalnya 10 menit), lalu:

```
go tool pprof -diff_base=heap1.out heap2.out
```

Stack yang terus tumbuh di diff adalah kandidat leak. Penyebab umum di aplikasi web: cache tanpa batas, map global yang tidak pernah dihapus, sub-slice yang menahan buffer besar (lihat topik Slice), dan **goroutine leak** (setiap goroutine menahan stack minimal 2 KiB plus semua yang direferensikannya).

---

## 5. Goroutine profile dan goroutine leak

### Tiga format

| Query | Isi |
|---|---|
| `?debug=0` (default) | Protobuf untuk `go tool pprof` |
| `?debug=1` | Teks, goroutine dengan stack identik **digabung** dan dihitung |
| `?debug=2` | Teks, **setiap** goroutine ditampilkan seperti panic: ID, status, berapa lama menunggu, siapa yang membuatnya |

Potongan `debug=2` dari program leakyWorker:

```
goroutine 4 [chan receive]:
main.leakyWorker(...)
	/demo/main.go:13
created by main.main in goroutine 1
	/demo/main.go:23 +0x2c
```

Baris `created by` adalah informasi paling berharga saat memburu leak: ia memberi tahu **siapa yang membuat** goroutine itu. Status dalam kurung (`[chan receive]`, `[select]`, `[IO wait]`, `[semacquire]`) memberi tahu apa yang ditunggu. Goroutine yang sudah lama menunggu menampilkan durasi, misalnya `[chan receive, 15 minutes]`.

### Teknik praktis memburu leak

1. Ambil `goroutine?debug=1` dua kali dengan jeda.
2. Cari grup yang angkanya naik terus (`3 @` → `300 @` → `3000 @`).
3. Lihat frame paling atas milik kodemu, lalu `debug=2` untuk `created by`.

Pola leak yang paling sering di aplikasi web: goroutine yang mengirim ke channel tanpa penerima setelah request dibatalkan, `time.Ticker` tanpa `Stop`, dan `http.Response.Body` yang tidak ditutup (goroutine transport tertahan).

Di test, cara deterministik mendeteksi leak adalah menghitung goroutine dengan stack tertentu, persis yang kamu kerjakan di Soal 1.

### Eksperimen Go 1.26: profil `goroutineleak`

Go 1.26 menambahkan profil **eksperimental** `goroutineleak` yang memakai GC untuk mendeteksi goroutine yang terblokir pada primitif konkurensi (misalnya channel) yang **tidak bisa dijangkau lagi** oleh goroutine lain, sehingga pasti tidak akan pernah bangun. Profil ini hanya ada bila program di-build dengan `GOEXPERIMENT=goroutineleakprofile`. Diuji di mesin ini:

```
$ go run .
profil goroutineleak tidak tersedia            ← pprof.Lookup("goroutineleak") == nil

$ GOEXPERIMENT=goroutineleakprofile go run .
goroutineleak profile: total 3
3 @ 0x104c701fc 0x104c0b200 0x104c0ad84 0x104cbf824 0x104c76914
#	0x104cbf823	main.leakyWorker+0x23	/demo/main.go:10
```

Karena masih eksperimen, jangan mengandalkannya di production; pantau rilis Go berikutnya.

---

## 6. Block dan mutex profile

Keduanya **mati secara default** karena ada overhead pencatatan.

```go
runtime.SetBlockProfileRate(rate)        // rate dalam nanodetik
prev := runtime.SetMutexProfileFraction(n) // 1/n event dicatat; mengembalikan nilai sebelumnya
```

- `SetBlockProfileRate(1)`: catat **setiap** event blocking. `SetBlockProfileRate(10_000)`: rata-rata satu sampel per 10 µs waktu blocking (event yang lebih lama hampir pasti tercatat). `0` mematikan. Tidak ada getter untuk nilai saat ini.
- `SetMutexProfileFraction(5)`: catat rata-rata 1 dari 5 event contention. `0` mematikan. Argumen negatif hanya membaca nilai saat ini tanpa mengubah.

### Bedanya

```
  goroutine A: mu.Lock() ──── memegang lock ─────────── mu.Unlock()
  goroutine B:        mu.Lock() ...menunggu.............► dapat lock
                      ▲                                 ▲
                      │                                 │
       block profile: stack B (si penunggu)             │
       mutex profile: stack A saat Unlock (si penahan) ─┘
```

- **block** menjawab "di mana goroutine-ku menunggu?" Termasuk channel, `select`, `sync.Cond`, `WaitGroup.Wait`, dan `Mutex.Lock`.
- **mutex** menjawab "lock siapa yang membuat orang lain menunggu?" Berguna untuk menemukan critical section yang terlalu panjang.

Output nyata block profile (`debug=1`) dari program dengan 4 goroutine berebut satu mutex dan satu receive channel:

```
--- contention:
cycles/second=999998520
194105098 3978 @ 0x10466b80d 0x10466b811 0x1044a5184
#	0x10466b80c	sync.(*Mutex).Lock+0x5c	/usr/local/go/src/sync/mutex.go:46
#	0x10466b810	main.main.func2+0x60	/demo/main.go:31

89101208 1 @ 0x1044ae158 0x10466b4e8 0x104469474 0x1044a5184
#	0x1044ae157	sync.(*WaitGroup).Wait+0xa7	/usr/local/go/src/sync/waitgroup.go:206
#	0x10466b4e7	main.main+0x1f7			/demo/main.go:37

21035666 1 @ 0x104432564 0x10466b450 0x104469474 0x1044a5184
#	0x104432563	runtime.chanrecv1+0x13	/usr/local/go/src/runtime/chan.go:509
#	0x10466b44f	main.main+0x15f		/demo/main.go:23
```

Format: `<total cycles menunggu> <jumlah event> @ stack`. Baris pertama: 3978 kali menunggu `Mutex.Lock`, total ~194 juta cycle (~194 ms pada 1 GHz "cycles/second"). Untuk analisis, buka dengan `go tool pprof` dan gunakan `top`/`list` seperti CPU profile.

### Dari test

```
go test -run TestX -blockprofile block.out -mutexprofile mutex.out
```

Flag ini otomatis menyalakan rate-nya selama test. Di server, nyalakan dengan nilai sedang (misalnya block rate 10 µs, mutex fraction 100) dan pastikan overhead-nya terukur sebelum dibiarkan menyala permanen.

---

## 7. `net/http/pprof` di production: aman atau bencana

### Jebakan import blank

```go
import _ "net/http/pprof"
```

Fungsi `init()` package ini mendaftarkan handler ke **`http.DefaultServeMux`**. Jika di tempat lain kamu menulis:

```go
http.ListenAndServe(":8080", nil) // nil = DefaultServeMux
```

maka `/debug/pprof/` ikut terbuka di port publik. Ini kejadian nyata yang berulang: scanner internet mencari `/debug/pprof/` secara otomatis.

### Apa yang bocor dan apa risikonya

| Endpoint | Risiko |
|---|---|
| `/debug/pprof/cmdline` | Argumen command line, kadang berisi secret (`--db-password=...`) |
| `/debug/pprof/goroutine?debug=2` | Seluruh stack, path source, struktur internal |
| `/debug/pprof/heap`, `allocs` | Nama fungsi dan pola penggunaan memori |
| `/debug/pprof/profile?seconds=N` | Membebani CPU selama N detik; banyak request = DoS |
| `/debug/pprof/trace?seconds=N` | Overhead tracing dan file besar |
| `/debug/pprof/symbol` | Pemetaan alamat ke nama fungsi |

### Pola yang aman

```go
func main() {
    // Port publik: hanya handler aplikasi, mux sendiri.
    app := http.NewServeMux()
    app.HandleFunc("/api/users", usersHandler)
    go http.ListenAndServe(":8080", app)

    // Port admin: pprof, bind ke localhost (atau interface internal).
    admin := http.NewServeMux()
    admin.HandleFunc("/debug/pprof/", pprof.Index)
    admin.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
    admin.HandleFunc("/debug/pprof/profile", pprof.Profile)
    admin.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
    admin.HandleFunc("/debug/pprof/trace", pprof.Trace)
    http.ListenAndServe("127.0.0.1:6060", admin)
}
```

Lapisan pertahanan, dari yang paling penting:

1. **Jangan pakai `DefaultServeMux`** untuk port publik. Selalu `http.NewServeMux()`.
2. **Port terpisah** yang tidak diekspos load balancer atau Service publik. Di Kubernetes, akses lewat `kubectl port-forward pod/x 6060`.
3. **Bind ke `127.0.0.1`** atau network internal, plus aturan firewall/NetworkPolicy.
4. Bila harus lewat jaringan: **autentikasi** (token, mTLS). Bandingkan token dengan `subtle.ConstantTimeCompare` dan **fail closed** bila token belum dikonfigurasi. Ini Soal 5.

`pprof.Index` melayani `/debug/pprof/<nama>` untuk semua profil yang terdaftar di `runtime/pprof` (heap, goroutine, block, dst.), jadi lima handler di atas sudah cukup.

---

## 8. Profiler labels: memisahkan biaya per endpoint

CPU profile menjawab "fungsi mana yang mahal", tapi di server yang sama, `json.Marshal` dipanggil oleh puluhan endpoint. Label menjawab "**endpoint mana** yang mahal":

```go
func withProfileLabel(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        pprof.Do(r.Context(), pprof.Labels("endpoint", r.URL.Path), func(ctx context.Context) {
            next.ServeHTTP(w, r.WithContext(ctx))
        })
    })
}
```

- `pprof.Do` memasang label ke goroutine saat ini selama `fn` berjalan, lalu memulihkan label lama.
- Goroutine yang **dibuat di dalam** `fn` mewarisi label.
- Di CPU profile: `go tool pprof -tagfocus=endpoint=/report cpu.out`, atau `-tags` untuk melihat semua label.
- Di goroutine profile `debug=1`, label terlihat sebagai baris `# labels: {"endpoint":"/report"}`:

```
1 @ 0x10255fddc 0x1024fb200 0x1024fad84 0x1025b1484 0x102566544
# labels: {"endpoint":"/report"}
#	0x1025b1483	main.leakyWorker+0x23	/demo/main.go:13
```

**Jebakan kardinalitas:** jangan pakai nilai unik per request (user ID, URL dengan ID `/users/123`). Pakai pola route (`/users/{id}`), atau profil akan terpecah menjadi ribuan label dan sulit dibaca.

---

## 9. PGO (Profile-Guided Optimization), singkat

Sejak Go 1.21, compiler bisa memakai CPU profile untuk mengambil keputusan optimasi yang lebih baik, terutama **inlining** fungsi yang panas dan **devirtualisasi** panggilan interface yang hampir selalu menuju tipe yang sama.

Cara pakai:

1. Ambil CPU profile dari **production** (misalnya `/debug/pprof/profile?seconds=30` dari beberapa instance).
2. Gabungkan bila perlu: `go tool pprof -proto a.pprof b.pprof > merged.pprof`.
3. Simpan sebagai `default.pgo` di **direktori package main**.
4. `go build` otomatis memakainya (`-pgo=auto` adalah default). Atau eksplisit: `go build -pgo=path/to/profile`.

Dokumentasi resmi Go menyebut peningkatan tipikal sekitar 2–14% CPU untuk program yang representatif. Itu klaim dokumentasi, bukan angka yang diukur di topik ini. Hal penting yang perlu diingat:

- Profil yang sedikit basi tetap berguna; Go dirancang agar PGO tahan terhadap perubahan kode.
- Commit `default.pgo` ke repo supaya build reproducible.
- Profil dari benchmark sintetis kurang berguna dibanding profil production yang representatif.

---

## 10. Jebakan yang sering terjadi

1. **Profil benchmark yang hasilnya dibuang compiler.** Jika hasil fungsi tidak dipakai, compiler bisa menghapus sebagian kerja. `b.Loop()` (Go 1.24+) mencegah optimasi ini untuk pemanggilan di dalam loop-nya; dengan `for i := 0; i < b.N; i++` lama, simpan hasil ke variabel global (sink).
2. **Profil terlalu pendek.** CPU profile 1 detik hanya berisi ~100 sampel per core. Untuk server, 30 detik adalah default yang baik.
3. **Mencari waktu tunggu di CPU profile.** Endpoint lambat karena query database tidak akan terlihat di CPU profile. Pakai block profile, tracing (OpenTelemetry), atau execution tracer.
4. **Profil dengan `-race`.** Race detector memperlambat program 2–20× dan mengubah profil. Profil tanpa `-race`.
5. **Mengoptimasi baris dengan flat 0,5%.** Fokus pada yang besar. Hukum Amdahl: mempercepat bagian 5% menjadi nol hanya menghemat 5%.
6. **Lupa `runtime.GC()` sebelum heap profile** di test, sehingga inuse terlihat kosong atau basi.
7. **Mengambil goroutine profile `debug=2` setiap detik** pada server dengan 100.000 goroutine. Ini stop-the-world dan menghasilkan teks megabyte.
8. **Membandingkan profil dari mesin berbeda.** Laptop M-series dan VM x86 di cloud punya karakteristik berbeda. Profil production lebih jujur.

---

## 11. Checklist best practice

1. Pasang pprof di **mux dan port admin terpisah**, bind ke localhost/internal, jangan pernah `DefaultServeMux` di port publik.
2. Gunakan **benchmark yang bisa diulang** sebelum dan sesudah perubahan; jangan percaya satu run.
3. Mulai dari **gejala**: lambat & CPU tinggi → cpu; memori naik → heap (inuse); GC sibuk → allocs (alloc_space); lambat tapi CPU rendah → block/mutex/trace; goroutine naik → goroutine.
4. CPU profile didominasi runtime (malloc, GC, madvise, memmove)? Lihat **memory profile**.
5. Ambil dua profil dan pakai **`-diff_base`** untuk melihat perubahan.
6. Nyalakan block/mutex profile dengan rate yang **terukur overhead-nya**.
7. Pakai **profiler label** dengan kardinalitas rendah (pola route).
8. Pertimbangkan **PGO** dengan `default.pgo` dari profil production.

---

## Ringkasan

- pprof bekerja dengan **sampling**: CPU ~100 Hz, heap rata-rata satu sampel per 512 KiB. Angkanya perkiraan statistik.
- Jenis profil: **cpu** (waktu on-CPU), **heap** (inuse) / **allocs** (alloc), **goroutine** (snapshot semua goroutine), **block** dan **mutex** (harus dinyalakan), threadcreate.
- Tiga cara mengambil profil: `go test -cpuprofile/-memprofile/-blockprofile/-mutexprofile`, `runtime/pprof` di kode, `net/http/pprof` di server.
- `flat` = biaya fungsi itu sendiri, `cum` = termasuk yang dipanggil. `list` menunjuk baris.
- `inuse_space` untuk "siapa menahan memori", `alloc_space` untuk "siapa membuat GC sibuk".
- Goroutine profile `debug=1` menggabungkan stack identik (bagus untuk melihat angka naik), `debug=2` menunjukkan `created by`. Go 1.26 punya profil `goroutineleak` eksperimental.
- `net/http/pprof` membocorkan informasi dan bisa dipakai DoS: port admin, mux sendiri, localhost, autentikasi.
- Profiler label memisahkan biaya per endpoint; PGO memakai CPU profile untuk build yang lebih cepat.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

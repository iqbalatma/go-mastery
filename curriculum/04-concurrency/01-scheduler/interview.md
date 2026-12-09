# Interview: Goroutine & Scheduler G-M-P

Pertanyaan scheduler hampir selalu muncul di interview Go level menengah ke atas. Junior cukup bisa menjelaskan goroutine vs thread. Senior diharapkan bisa menggambar G-M-P, menjelaskan apa yang terjadi saat syscall, dan mengaitkannya ke masalah production seperti CFS throttling di Kubernetes. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda goroutine dan thread OS?

<details><summary>Lihat jawaban</summary>

- **Dikelola oleh siapa**: thread dikelola kernel, goroutine oleh runtime Go di user space (M:N scheduling: banyak goroutine di atas sedikit thread).
- **Ukuran stack**: thread biasanya memesan 1–8 MB. Goroutine mulai dari ~2 KB dan tumbuh dengan disalin (maks 1 GB).
- **Biaya context switch**: thread masuk kernel (orde mikrodetik). Goroutine hanya menyimpan beberapa register di user space (orde ratusan nanodetik).
- **Jumlah realistis**: ribuan thread vs ratusan ribu sampai jutaan goroutine.
- **Identitas**: goroutine tidak punya ID publik dan tidak bisa dibunuh dari luar. Penghentian harus kooperatif lewat `context`/channel.

Poin plus: runtime tahu goroutine sedang menunggu channel/mutex/socket, sehingga bisa memarkirnya tanpa melibatkan kernel. Kernel tidak punya informasi itu tentang thread.

</details>

### Jelaskan model G-M-P.

<details><summary>Lihat jawaban</summary>

- **G**: goroutine (stack, PC, status).
- **M**: thread OS yang benar-benar mengeksekusi kode.
- **P**: konteks eksekusi berisi run queue lokal dan cache alokasi (`mcache`). Jumlahnya = `GOMAXPROCS`.

M harus memegang P untuk menjalankan G. Jumlah M bisa lebih banyak dari P (misalnya M yang terblok di syscall), tapi hanya `GOMAXPROCS` M yang menjalankan kode Go pada saat yang sama.

P diperkenalkan di Go 1.1 (desain Dmitry Vyukov). Sebelumnya ada satu run queue global ber-lock yang menjadi bottleneck. Dengan P, setiap P punya antrian lokal, dan sumber daya per-P tidak perlu dimiliki setiap thread.

</details>

### Bagaimana scheduler memilih goroutine berikutnya?

<details><summary>Lihat jawaban</summary>

Versi sederhana `findRunnable`:

1. Setiap 61 penjadwalan, cek antrian global dulu (mencegah global kelaparan).
2. `runnext` P ini (goroutine yang baru dibuat/dibangunkan).
3. Antrian lokal (ring buffer 256).
4. Antrian global (ambil batch).
5. Netpoller (koneksi yang siap).
6. Work stealing: curi setengah antrian lokal P lain yang dipilih acak.
7. Tidak ada: lepas P, M tidur.

Goroutine baru masuk `runnext`. Isi `runnext` sebelumnya ditendang ke antrian lokal. Jika lokal penuh, setengahnya dipindah ke global.

</details>

### Apa itu work stealing dan kenapa penting?

<details><summary>Lihat jawaban</summary>

P yang kehabisan pekerjaan mencuri **setengah** antrian lokal P lain (dari kepala antrian, memakai operasi atomic tanpa lock global). Korbannya dipilih secara acak.

Pentingnya: beban otomatis tersebar ke semua P tanpa koordinasi pusat. Kalau satu goroutine membuat 1.000 goroutine anak, semuanya awalnya masuk antrian P pembuatnya. Tanpa stealing, P lain hanya menganggur.

Detail plus: jumlah thread yang sedang "spinning" mencari pekerjaan dibatasi (kurang lebih setengah dari P yang sibuk) supaya pencarian tidak membakar CPU.

</details>

### Apa yang berubah di Go 1.14 terkait preemption?

<details><summary>Lihat jawaban</summary>

Sebelum 1.14 preemption **kooperatif**: goroutine hanya bisa dihentikan di titik aman, terutama prolog fungsi. Loop ketat tanpa pemanggilan fungsi (`for {}`, atau loop hitung murni) tidak bisa di-preempt, sehingga bisa memonopoli P dan menahan stop-the-world GC, kadang membuat seluruh program hang.

Sejak 1.14 ada **asynchronous preemption**: sysmon mendeteksi goroutine yang jalan > 10ms dan mengirim sinyal `SIGURG` ke thread-nya. Signal handler memeriksa apakah posisinya aman, lalu menyuntikkan pemanggilan ke scheduler.

Yang sering salah dipahami: preemption **bukan pembatalan**. Goroutine akan dilanjutkan. Untuk menghentikan pekerjaan, kode harus memeriksa `ctx.Done()`.

</details>

### Apa yang terjadi saat goroutine melakukan syscall blocking, misalnya membaca file?

<details><summary>Lihat jawaban</summary>

Thread (M) ikut terblok di kernel. Runtime menyelamatkan **P**-nya:

1. `entersyscall` menandai P sedang di syscall.
2. Jika syscall tidak selesai cepat (sysmon memeriksa, mulai sekitar 20µs), sysmon merebut P (`retake`) dan menyerahkannya ke M lain (`handoffp`), membuat M baru bila perlu.
3. Saat syscall selesai, goroutine mencoba mendapatkan P lagi. Jika tidak ada, ia masuk antrian global dan M-nya tidur.

Konsekuensinya: jumlah thread bisa jauh lebih banyak dari `GOMAXPROCS`. Ribuan syscall blocking bersamaan (disk lambat, cgo) bisa menembus batas 10.000 thread dan membuat program crash.

</details>

### Kenapa server Go bisa menangani 10.000 koneksi dengan sedikit thread?

<details><summary>Lihat jawaban</summary>

Karena socket jaringan tidak memakai syscall blocking. Socket dibuat **non-blocking** dan didaftarkan ke **netpoller** (epoll/kqueue/IOCP). Saat `Read` mendapat `EAGAIN`, goroutine di-**park** dan thread langsung menjalankan goroutine lain. Ketika netpoller melaporkan fd siap, goroutine dibuat runnable lagi.

`net/http` membuat satu goroutine per koneksi. Kode handler terlihat sinkron, tapi di bawahnya bekerja seperti event loop. 10.000 koneksi idle hanya butuh 10.000 goroutine yang di-park (puluhan MB) dan beberapa thread.

Pengecualian: file reguler di Linux (epoll tidak mendukungnya), cgo, dan DNS resolver cgo tetap memakai jalur syscall blocking.

</details>

### Apa itu GOMAXPROCS, dan apa masalahnya di container sebelum Go 1.25?

<details><summary>Lihat jawaban</summary>

`GOMAXPROCS` = jumlah P = jumlah maksimum thread yang menjalankan kode Go bersamaan.

Sebelum 1.25, defaultnya `NumCPU()` dari **host**. Pod dengan CPU limit 2 di node 64 core mendapat 64 P. 64 thread menghabiskan kuota CFS di awal periode 100ms, lalu seluruh proses di-throttle sampai periode berikutnya. Gejalanya: latensi p99 melonjak walau CPU tampak tidak penuh. Solusi lama: `go.uber.org/automaxprocs` atau env `GOMAXPROCS`.

Sejak **Go 1.25** (jika `go.mod` ≥ 1.25), runtime di Linux membaca CPU limit cgroup: memakai minimum dari CPU logis, affinity, dan limit (dibulatkan ke atas, minimum 2), serta memperbaruinya secara periodik. Menyetel env atau memanggil `runtime.GOMAXPROCS` mematikan pembaruan otomatis. `runtime.SetDefaultGOMAXPROCS()` mengembalikannya. Yang dipakai adalah CPU **limit**, bukan request.

</details>

### Berapa biaya sebuah goroutine? Bagaimana stack-nya tumbuh?

<details><summary>Lihat jawaban</summary>

Stack awal minimum 2 KB (sejak Go 1.19 bisa lebih besar, berdasarkan rata-rata pemakaian stack yang diamati saat GC). Ditambah struct `g` di runtime. Pengukuran 100.000 goroutine yang menunggu di Go 1.26: ~2.049 byte stack per goroutine.

Stack tumbuh secara **contiguous**: prolog fungsi memeriksa batas stack, dan jika kurang, runtime mengalokasikan stack 2x lebih besar lalu menyalin seluruh isinya sambil menyesuaikan pointer. Stack juga bisa menyusut saat GC. Maksimum 1 GB di 64-bit, setelah itu `fatal error: stack overflow`.

Desain lama (sebelum Go 1.3) memakai *segmented stack*, yang menimbulkan masalah "hot split": fungsi yang dipanggil di batas segmen terus-menerus mengalokasi dan membebaskan segmen.

</details>

### Kapan kamu memakai `runtime.Gosched()` atau `runtime.LockOSThread()`?

<details><summary>Lihat jawaban</summary>

- `Gosched`: hampir tidak pernah sejak async preemption. Ia menaruh goroutine saat ini ke antrian global dan menjalankan yang lain. Kalau muncul di kode baru, biasanya menandakan busy-wait yang seharusnya memakai channel atau sync primitive.
- `LockOSThread`: ketika kode harus selalu jalan di thread yang sama. Contoh: library C dengan thread-local state, OpenGL/GUI di main thread, atau mengubah namespace Linux (`setns`) per thread. Pasangkan dengan `UnlockOSThread`. Goroutine yang keluar dalam keadaan terkunci akan ikut menghentikan thread-nya.

</details>

### Bagaimana kamu mendiagnosis masalah scheduler di production?

<details><summary>Lihat jawaban</summary>

- `GODEBUG=schedtrace=1000`: ringkasan per detik (gomaxprocs, idleprocs, threads, panjang antrian global dan lokal). `idleprocs=0` dan antrian panjang terus-menerus = CPU jenuh. `threads` yang terus naik = banyak syscall/cgo blocking.
- `go tool trace`: timeline per P, kapan goroutine jalan, terblok, di-preempt. Alat terbaik untuk masalah latensi.
- pprof `goroutine`: stack semua goroutine, untuk mencari leak atau goroutine yang macet di tempat yang sama.
- `runtime/metrics`: `/sched/latencies:seconds` (waktu tunggu di run queue) dan `/sched/goroutines:goroutines` untuk dashboard.
- Di Kubernetes: cek metrik CFS throttling container (`container_cpu_cfs_throttled_periods_total`) dan nilai GOMAXPROCS.

</details>

### "Goroutine itu murah, jadi spawn saja sebanyak yang dibutuhkan." Setuju?

<details><summary>Lihat jawaban</summary>

Setengah setuju. Murah **per buah**, tapi:

1. Jumlah yang **tidak dibatasi** dan dipicu input luar (satu goroutine per item di request) bisa membuat jutaan goroutine dan OOM.
2. Setiap goroutine biasanya memakai sumber daya downstream (koneksi DB, request HTTP keluar). Database tidak murah. 10.000 query paralel akan menumbangkannya.
3. Untuk pekerjaan CPU-bound, goroutine di atas `GOMAXPROCS` tidak menambah kecepatan.
4. Goroutine yang tidak punya jalan keluar adalah leak.

Jawaban senior: "Spawn bebas untuk pekerjaan yang jumlahnya dibatasi oleh desain (satu per koneksi). Untuk fan-out dari input, batasi dengan worker pool, semaphore, atau `errgroup.SetLimit`."

</details>

---

## Tebak Output

### Soal 1

```go
func main() {
    runtime.GOMAXPROCS(1)
    var wg sync.WaitGroup
    for i := range 3 {
        wg.Go(func() { fmt.Print(i, " ") })
    }
    wg.Wait()
    fmt.Println()
}
```

<details><summary>Lihat jawaban</summary>

Di Go 1.26 output-nya konsisten:

```
2 0 1
```

Dengan satu P: goroutine 0 masuk `runnext`, goroutine 1 menendang 0 ke antrian lokal, goroutine 2 menendang 1 ke antrian lokal. Saat `main` blok di `Wait`, scheduler mengambil `runnext` (2), lalu antrian lokal (0, 1).

Jawaban yang lebih penting: **jangan bergantung pada urutan ini**. Dengan GOMAXPROCS > 1, urutannya acak. Spesifikasi bahasa tidak menjanjikan apa pun. Poin plus kalau kamu juga menyebut bahwa sejak Go 1.22 setiap iterasi punya variabel `i` sendiri, jadi tidak tercetak `3 3 3`.

</details>

### Soal 2

```go
func main() {
    fmt.Println(runtime.NumGoroutine())
    ch := make(chan int)
    for range 3 {
        go func() { <-ch }()
    }
    go func() {}()
    time.Sleep(10 * time.Millisecond)
    fmt.Println(runtime.NumGoroutine())
}
```

<details><summary>Lihat jawaban</summary>

```
1
4
```

Awalnya hanya `main`. Tiga goroutine terblok selamanya di `<-ch` (ini goroutine leak), dan satu goroutine kosong sudah selesai. Jadi 1 + 3 = 4.

</details>

### Soal 3

```go
func main() {
    runtime.GOMAXPROCS(1)
    go func() {
        for {
        }
    }()
    time.Sleep(10 * time.Millisecond)
    fmt.Println("selesai")
}
```

<details><summary>Lihat jawaban</summary>

Go 1.14+: mencetak `selesai`. Async preemption menghentikan loop ketat setelah ~10ms sehingga `main` bisa bangun dari `Sleep`.

Go ≤ 1.13 (atau `GODEBUG=asyncpreemptoff=1`): **hang selamanya**. Satu-satunya P dimonopoli loop yang tidak pernah mencapai titik preemption kooperatif.

</details>

### Soal 4

```go
func main() {
    go fmt.Println("dari goroutine")
}
```

<details><summary>Lihat jawaban</summary>

Biasanya tidak mencetak apa pun, tapi **kadang** mencetak `dari goroutine`. Program selesai saat `main` return, tanpa menunggu goroutine lain. Apakah goroutine itu sempat jalan bergantung pada timing. Jawaban yang benar adalah "tidak terdefinisi, jangan bergantung padanya".

</details>

---

## Live Coding

### Jalankan N pekerjaan CPU-bound memakai jumlah worker yang optimal, dan kumpulkan hasilnya sesuai urutan input.

<details><summary>Lihat jawaban</summary>

```go
func ProsesSemua[T, R any](items []T, f func(T) R) []R {
    out := make([]R, len(items))
    workers := min(runtime.GOMAXPROCS(0), len(items))
    next := atomic.Int64{}
    var wg sync.WaitGroup
    for range workers {
        wg.Go(func() {
            for {
                i := int(next.Add(1) - 1)
                if i >= len(items) {
                    return
                }
                out[i] = f(items[i])
            }
        })
    }
    wg.Wait()
    return out
}
```

Yang dicari interviewer:

- Jumlah worker dari `runtime.GOMAXPROCS(0)` (bukan `NumCPU`, karena container), dan tidak lebih dari jumlah item.
- Pembagian kerja dinamis lewat counter atomic, sehingga item yang lambat tidak membuat satu worker tertinggal (berbeda dengan membagi potongan statis).
- Hasil ditulis ke index berbeda: tanpa mutex, urutan terjaga.
- `wg.Wait()` sebelum return, tidak ada goroutine bocor.
- Bonus: menyebut versi dengan `context` untuk pembatalan, dan `errgroup` jika `f` bisa error.

</details>

### Tulis loop CPU-bound yang bisa dibatalkan dengan context, tanpa membuat overhead pemeriksaan terlalu besar.

<details><summary>Lihat jawaban</summary>

```go
func HitungPrima(ctx context.Context, batas int) (int, error) {
    n := 0
    for i := 2; i < batas; i++ {
        if i%1024 == 0 { // periksa sesekali, bukan setiap iterasi
            if err := ctx.Err(); err != nil {
                return n, err
            }
        }
        if isPrime(i) {
            n++
        }
    }
    return n, nil
}
```

Poin yang dicari: preemption tidak menghentikan loop, jadi pembatalan harus kooperatif. `ctx.Err()` lebih murah daripada `select` pada `ctx.Done()`, dan memeriksa setiap N iterasi menjaga overhead tetap kecil. Kembalikan hasil parsial beserta error supaya pemanggil bisa memutuskan.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Bisa menggambar.** Gambar 2–3 kotak P dengan antrian lokal, M di bawahnya, satu antrian global di atas. Lalu jelaskan satu skenario (`go f()`, syscall, atau stealing) dengan menggerakkan G di gambar itu.
- **Kaitan ke production.** "GOMAXPROCS" harus langsung memicu cerita CFS throttling di Kubernetes. "Syscall" harus memicu cerita batas 10.000 thread. "Murah" harus memicu cerita goroutine leak dan spawn tak terbatas.
- **Membedakan versi.** Menyebut "sejak 1.14 async preemption", "sejak 1.25 container-aware GOMAXPROCS", dan "sejak 1.25 `wg.Go`" menunjukkan kamu mengikuti perkembangan bahasa.

**Red flag yang harus dihindari:**

- "Goroutine adalah thread ringan dari OS." Bukan: goroutine dikelola runtime Go, bukan OS.
- "GOMAXPROCS membatasi jumlah thread." Tidak tepat: ia membatasi thread yang *menjalankan kode Go*. Thread di syscall tidak dihitung.
- "Pakai `runtime.Gosched()` supaya goroutine lain jalan." Ini tanda tidak memahami sinkronisasi.
- Menjawab urutan output goroutine seolah-olah deterministik tanpa catatan.
- "Goroutine bisa di-kill." Tidak bisa. Harus lewat context/channel.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari masalah: "Thread OS mahal dan kernel tidak tahu apa yang ditunggu goroutine."
2. Jelaskan struktur: "Go memakai M:N dengan G, M, P. M harus memegang P."
3. Jelaskan aliran: runnext → lokal → global → netpoll → steal.
4. Jelaskan kasus blocking: syscall (P di-handoff) vs jaringan (netpoller, thread tidak terblok).
5. Tutup dengan dampak praktis: GOMAXPROCS di container, batasi goroutine dari input luar, pembatalan kooperatif.

**Pertanyaan balik yang bagus:** "Service kalian jalan di Kubernetes dengan CPU limit? Sudah Go 1.25 atau masih pakai automaxprocs?" Ini menunjukkan kamu memikirkan perilaku runtime di lingkungan production yang sebenarnya.

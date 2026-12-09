# Interview: pprof: CPU, Heap, Goroutine & Block Profile

Pertanyaan profiling sering dipakai interviewer untuk membedakan orang yang "pernah membaca tentang optimasi" dari orang yang **pernah memperbaiki masalah performa sungguhan**. Junior cukup tahu cara mengambil profil; senior diharapkan bisa bercerita alur investigasi, membaca `flat` vs `cum`, membedakan inuse dan alloc, dan tahu risiko pprof di production. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Bagaimana CPU profiler Go bekerja, dan apa keterbatasannya?

<details><summary>Lihat jawaban</summary>

Profiler memakai sampling berbasis timer OS (SIGPROF), default 100 Hz. Setiap sinyal, runtime mencatat stack goroutine yang sedang berjalan di thread itu. `go tool pprof` lalu menghitung seberapa sering setiap fungsi muncul.

Keterbatasan:

- Hanya waktu **on-CPU**. Menunggu I/O, lock, atau channel tidak terlihat; pakai block profile atau execution tracer.
- Statistik: profil pendek berisi sedikit sampel dan bisa menyesatkan.
- Total sampel bisa melebihi 100% durasi karena beberapa thread berjalan paralel.

</details>

### Apa beda `flat` dan `cum`?

<details><summary>Lihat jawaban</summary>

`flat` adalah biaya di dalam fungsi itu sendiri. `cum` termasuk semua fungsi yang dipanggilnya. Fungsi dengan flat kecil dan cum besar adalah "koordinator"; cari anak yang mahal dengan `list` atau `peek`. Fungsi dengan flat besar adalah tempat kerja sebenarnya terjadi.

</details>

### Apa beda `inuse_space` dan `alloc_space`? Kapan memakai yang mana?

<details><summary>Lihat jawaban</summary>

`inuse_space` adalah byte yang masih hidup (per GC terakhir): dipakai untuk memory leak atau RSS tinggi. `alloc_space` adalah total byte yang pernah dialokasikan sejak program mulai: dipakai saat CPU tinggi karena GC, karena GC bekerja sebanding dengan laju alokasi.

Poin plus: sebutkan bahwa keduanya berasal dari data yang sama (endpoint `heap` dan `allocs` hanya beda default `sample_index`), dan bahwa heap profile memakai sampling `MemProfileRate` (default 512 KiB), jadi angkanya perkiraan.

</details>

### CPU profile service kamu didominasi `runtime.mallocgc`, `runtime.scanobject`, `runtime.madvise`, dan `runtime.memmove`. Apa kesimpulanmu?

<details><summary>Lihat jawaban</summary>

Masalahnya kemungkinan besar **alokasi**, bukan logika bisnis. GC dan allocator memakan CPU karena kode membuat banyak sampah. Langkah berikutnya: ambil `allocs` profile (`alloc_space` / `alloc_objects`), cari site alokasi terbesar dengan `top` dan `list`, lalu kurangi (pre-alloc, `strings.Builder`, hindari konversi berulang, `sync.Pool` bila tepat). Setelah itu ukur ulang.

</details>

### Bagaimana kamu mendeteksi goroutine leak di production?

<details><summary>Lihat jawaban</summary>

1. Pantau metrik jumlah goroutine (`runtime.NumGoroutine` atau metrik `/sched/goroutines:goroutines`). Grafik yang naik terus tanpa turun adalah gejala.
2. Ambil `/debug/pprof/goroutine?debug=1` dua kali dengan jeda. Grup yang angkanya naik adalah tersangka.
3. Pakai `?debug=2` untuk melihat status (`[chan receive, 42 minutes]`) dan baris `created by` yang menunjukkan siapa pembuatnya.

Di test, hitung goroutine dengan stack tertentu sebelum dan sesudah, atau pakai library seperti `go.uber.org/goleak`. Go 1.26 juga punya profil eksperimental `goroutineleak` (perlu `GOEXPERIMENT=goroutineleakprofile`) yang memakai GC untuk menemukan goroutine yang terblokir pada channel yang tidak bisa dijangkau lagi.

</details>

### Apa beda block profile dan mutex profile?

<details><summary>Lihat jawaban</summary>

Block profile mencatat stack **penunggu**: di mana goroutine terblokir (channel, select, `Mutex.Lock`, `WaitGroup.Wait`, `Cond.Wait`) dan berapa lama. Mutex profile mencatat stack **penahan** lock saat ia melepas lock yang sedang ditunggu orang lain, yaitu siapa yang menyebabkan contention.

Keduanya mati secara default: `runtime.SetBlockProfileRate` dan `runtime.SetMutexProfileFraction`, atau `go test -blockprofile/-mutexprofile`.

</details>

### Apa risiko `import _ "net/http/pprof"`?

<details><summary>Lihat jawaban</summary>

`init()`-nya mendaftarkan handler ke `http.DefaultServeMux`. Jika server publik memakai `DefaultServeMux` (`ListenAndServe(":8080", nil)`), endpoint pprof ikut terbuka ke internet. Yang bocor: command line (bisa berisi secret), stack dan path source, nama fungsi. Endpoint `profile?seconds=N` dan `trace?seconds=N` juga bisa dipakai membebani server.

Mitigasi: mux sendiri di port admin, bind ke localhost/network internal, akses lewat port-forward, autentikasi bila perlu, dan jangan pakai `DefaultServeMux` untuk traffic publik.

</details>

### Apa itu profiler label dan kapan berguna?

<details><summary>Lihat jawaban</summary>

Label key-value yang ditempelkan ke goroutine lewat `pprof.Do(ctx, pprof.Labels(...), fn)`. Sampel CPU (dan goroutine profile) membawa label itu, sehingga kamu bisa menyaring dengan `-tagfocus=endpoint=/report`. Berguna untuk menjawab "endpoint atau tenant mana yang memakan CPU", karena fungsi seperti `json.Marshal` dipakai di banyak tempat. Goroutine yang dibuat di dalam `fn` mewarisi label. Jaga kardinalitas tetap rendah (pola route, bukan ID).

</details>

### Apa itu PGO dan bagaimana cara memakainya?

<details><summary>Lihat jawaban</summary>

Profile-Guided Optimization (Go 1.21+): compiler memakai CPU profile untuk inlining yang lebih agresif di jalur panas dan devirtualisasi panggilan interface. Simpan profil production sebagai `default.pgo` di direktori package main; `go build` memakainya otomatis (`-pgo=auto`). Dokumentasi Go menyebut peningkatan tipikal 2–14%. Profil perlu representatif, dan profil yang agak basi masih berguna.

</details>

---

## Tebak Output

Semua output di bawah dijalankan di Go 1.26.0, darwin/arm64.

### Soal 1

```go
ch := make(chan int)
go func() { time.Sleep(10 * time.Millisecond); ch <- 1 }()
<-ch
fmt.Println(pprof.Lookup("block").Count())
```

<details><summary>Lihat jawaban</summary>

`0`

Goroutine main memang terblokir 10 ms di `<-ch`, tapi block profile **mati secara default** (rate 0), jadi tidak ada yang dicatat. Perlu `runtime.SetBlockProfileRate(...)` lebih dulu.

</details>

### Soal 2

```go
runtime.SetMutexProfileFraction(5)
fmt.Println(
    runtime.SetMutexProfileFraction(-1),
    runtime.SetMutexProfileFraction(0),
    runtime.SetMutexProfileFraction(-1),
)
```

<details><summary>Lihat jawaban</summary>

`5 5 0`

`SetMutexProfileFraction` selalu mengembalikan nilai **sebelumnya**. Argumen negatif hanya membaca tanpa mengubah. Panggilan kedua mengembalikan 5 lalu men-set 0; panggilan ketiga membaca 0.

</details>

### Soal 3

```go
err1 := pprof.StartCPUProfile(io.Discard)
err2 := pprof.StartCPUProfile(io.Discard)
pprof.StopCPUProfile()
fmt.Println(err1, "|", err2)
```

<details><summary>Lihat jawaban</summary>

`<nil> | cpu profiling already in use`

Hanya satu CPU profile boleh aktif per proses. Ini juga alasan dua request `/debug/pprof/profile` bersamaan akan gagal salah satunya.

</details>

### Soal 4

```go
ctx := context.Background()
pprof.Do(ctx, pprof.Labels("endpoint", "/a"), func(c1 context.Context) {
    pprof.Do(c1, pprof.Labels("endpoint", "/b", "tenant", "x"), func(c2 context.Context) {
        v, _ := pprof.Label(c2, "endpoint")
        tn, _ := pprof.Label(c2, "tenant")
        fmt.Println("dalam:", v, tn)
    })
    v, _ := pprof.Label(c1, "endpoint")
    _, ok := pprof.Label(c1, "tenant")
    fmt.Println("luar:", v, ok)
})
_, ok := pprof.Label(ctx, "endpoint")
fmt.Println("ctx asli:", ok)
```

<details><summary>Lihat jawaban</summary>

```
dalam: /b x
luar: /a false
ctx asli: false
```

Label bersifat seperti `context`: `Do` bersarang menimpa key yang sama dan menambah key baru, tapi hanya di context turunan. Context luar tidak berubah.

</details>

### Soal 5

```go
fmt.Println(pprof.Lookup("goroutineleak") == nil, pprof.Lookup("cpu") == nil)
for _, p := range pprof.Profiles() {
    fmt.Print(p.Name(), " ")
}
```

(build biasa, tanpa `GOEXPERIMENT`)

<details><summary>Lihat jawaban</summary>

```
true true
allocs block goroutine heap mutex threadcreate
```

CPU profile **bukan** `*pprof.Profile`; ia punya API khusus (`StartCPUProfile`/`StopCPUProfile`) karena di-stream selama perekaman. `goroutineleak` hanya terdaftar bila program di-build dengan `GOEXPERIMENT=goroutineleakprofile`.

</details>

---

## Live Coding

### Tulis helper test yang gagal bila sebuah fungsi meninggalkan goroutine yang masih hidup.

<details><summary>Lihat jawaban</summary>

```go
func countStack(name string) int {
    var buf bytes.Buffer
    pprof.Lookup("goroutine").WriteTo(&buf, 1)
    total := 0
    for _, grp := range strings.Split(buf.String(), "\n\n") {
        if !strings.Contains(grp, "."+name+"+") {
            continue
        }
        if strings.HasPrefix(grp, "goroutine profile:") {
            grp = grp[strings.Index(grp, "\n")+1:] // buang header di grup pertama
        }
        var n int
        if _, err := fmt.Sscanf(grp, "%d @", &n); err == nil { // "<count> @ ..."
            total += n
        }
    }
    return total
}

func assertNoLeak(t *testing.T, name string) {
    t.Helper()
    t.Cleanup(func() {
        deadline := time.Now().Add(2 * time.Second)
        for countStack(name) > 0 {
            if time.Now().After(deadline) {
                t.Errorf("goroutine %s masih hidup setelah test", name)
                return
            }
            time.Sleep(10 * time.Millisecond)
        }
    })
}
```

Yang dicari interviewer:

- **Polling dengan deadline**, bukan `time.Sleep` sekali. Goroutine butuh waktu untuk benar-benar keluar setelah channel ditutup atau context dibatalkan.
- Mencocokkan stack secara spesifik, bukan sekadar `runtime.NumGoroutine()` (yang ikut terpengaruh goroutine milik test lain, runtime, atau `net/http`).
- Menyebut alternatif matang seperti `goleak`, dan versi produksinya (pantau metrik goroutine).

</details>

### Kamu diberi akses ke server yang p99-nya naik setelah deploy. Ceritakan langkah investigasinya dengan pprof.

<details><summary>Lihat jawaban</summary>

1. Konfirmasi gejala dari metrik: latency naik, CPU naik atau tidak? Memori? Jumlah goroutine?
2. Jika **CPU naik**: ambil CPU profile 30 detik dari versi baru dan (jika ada) versi lama, lalu `go tool pprof -diff_base=lama.pprof baru.pprof`. Lihat `top` dan flame graph.
3. Jika CPU didominasi GC/malloc: ambil `allocs` dan bandingkan `alloc_space`.
4. Jika **CPU tidak naik** tapi latency naik: ini menunggu. Nyalakan block/mutex profile sementara, atau ambil execution trace 5 detik, dan cek tracing ke dependency (DB, HTTP).
5. Jika goroutine naik: `goroutine?debug=1` dua kali.
6. Perbaiki satu hal, deploy ke canary, ukur ulang dengan metrik yang sama.

Yang dicari: kemampuan memilih profil sesuai gejala, membandingkan sebelum/sesudah, dan tidak menebak.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Cerita nyata.** "Kami pernah punya endpoint export yang 10 detik; CPU profile didominasi GC, allocs profile menunjuk string concatenation di loop, kami ganti ke `strings.Builder` dan turun ke 400 ms." Satu cerita konkret mengalahkan sepuluh definisi.
- **Memilih profil berdasarkan gejala.** CPU vs heap vs block vs goroutine vs trace. Interviewer ingin melihat kamu tahu CPU profile tidak melihat waktu menunggu.
- **Kesadaran keamanan.** Menyebut risiko `net/http/pprof` di port publik tanpa ditanya adalah sinyal senior.

**Red flag yang harus dihindari:**

- "Saya akan mengoptimasi dulu bagian yang menurut saya lambat." Tanpa ukuran, itu tebakan.
- Menyamakan `alloc_space` dengan memory leak.
- Mengira angka heap profile itu persis (padahal sampling) atau CPU profile mengukur waktu dinding.
- Menyarankan `import _ "net/http/pprof"` di server publik tanpa menyebut mux/port terpisah.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari gejala dan metrik, lalu pilih profil.
2. Jelaskan cara membaca: `top` (flat), `top -cum`, `list`, flame graph.
3. Sebutkan hipotesis dan cara memverifikasinya (benchmark sebelum/sesudah, `-diff_base`).
4. Tutup dengan pencegahan: benchmark di CI untuk hot path, metrik goroutine/heap di dashboard, PGO.

**Pertanyaan balik yang bagus:** "Apakah tim kalian mengumpulkan profil secara kontinu (continuous profiling) dari production, atau diambil manual saat insiden?" Ini menunjukkan kamu memikirkan observability, bukan hanya debugging sesaat.

# Latihan: pprof: CPU, Heap, Goroutine & Block Profile

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/10-performance/01-pprof/`.

**Aturan main:** hanya stdlib (`net/http/pprof`, `runtime/pprof`, `runtime`, `strings`, `bufio`, `fmt`, `crypto/subtle`, dst.). Test **tidak mengukur kecepatan**. Yang diperiksa: profil yang dihasilkan valid, angka yang kamu hitung dari profil benar, dan handler berperilaku aman.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (memasang endpoint pprof, merekam CPU profile). Soal 1–5 memakai konsep di 🔬 Pendalaman.

---

## Pemanasan 1 — AdminMux ⭐

**Test:** `TestPemanasan01AdminMux`

Buat `*http.ServeMux` **baru** yang melayani endpoint pprof. Jangan pakai `http.DefaultServeMux`.

| Path | Handler |
|---|---|
| `/debug/pprof/` | `pprof.Index` |
| `/debug/pprof/cmdline` | `pprof.Cmdline` |
| `/debug/pprof/profile` | `pprof.Profile` |
| `/debug/pprof/symbol` | `pprof.Symbol` |
| `/debug/pprof/trace` | `pprof.Trace` |

```go
mux := AdminMux()
// GET /debug/pprof/                  → 200, halaman daftar profil
// GET /debug/pprof/goroutine?debug=1 → 200, "goroutine profile: total ..."
// GET /debug/pprof/heap?debug=1      → 200, "heap profile: ..."
// GET /                              → 404
```

Perhatikan nama package: `net/http/pprof` dan `runtime/pprof` sama-sama bernama `pprof`. Di soal ini kamu hanya butuh yang `net/http/pprof`.

<details><summary>Petunjuk</summary>

`mux := http.NewServeMux()` lalu `mux.HandleFunc("/debug/pprof/", pprof.Index)` dan seterusnya. `pprof.Index` sudah menangani `/debug/pprof/heap`, `/debug/pprof/goroutine`, dll., karena pola `/debug/pprof/` (berakhiran slash) cocok untuk semua sub-path.

</details>

---

## Pemanasan 2 — CaptureCPUProfile ⭐

**Test:** `TestPemanasan02CaptureCPUProfile`

Rekam CPU profile selama `work()` berjalan, tulis ke `w`.

```go
var buf bytes.Buffer
err := CaptureCPUProfile(&buf, func() { hitungBerat() })
// err == nil, buf berisi profil pprof (diawali byte gzip 0x1f 0x8b)
```

Edge case:

- Jika CPU profiling **sudah aktif** (hanya boleh ada satu per proses), kembalikan error dari `StartCPUProfile` dan **jangan** jalankan `work`.
- Setelah fungsi kembali, profiler harus sudah berhenti (test mencoba `StartCPUProfile` lagi).

<details><summary>Petunjuk</summary>

Import `runtime/pprof`. `if err := pprof.StartCPUProfile(w); err != nil { return err }`, lalu `defer pprof.StopCPUProfile()`, lalu `work()`. Dengan `defer`, profiler tetap berhenti walau `work` panic.

</details>

---

## Soal 1 — CountGoroutines ⭐⭐

**Test:** `TestSoal01CountGoroutines`

Dua fungsi:

1. `CountInProfile(profile, name string) int`: parse goroutine profile **teks `debug=1`** dan hitung goroutine yang stack-nya memuat fungsi `name`.
2. `CountGoroutines(name string) (int, error)`: ambil goroutine profile proses ini (`debug=1`) lalu panggil `CountInProfile`.

Format yang di-parse:

```
goroutine profile: total 9
4 @ 0x1 0x2 0x3
#	0x1	example.com/app.parkedWorker+0x23	/app/w.go:13

2 @ 0x1 0x2 0x4 0x5
# labels: {"endpoint":"/report"}
#	0x4	example.com/app.helper+0x10	/app/w.go:20
#	0x5	example.com/app.parkedWorker+0x40	/app/w.go:14
#	0x6	example.com/app.parkedWorker+0x44	/app/w.go:15
```

Aturan pencocokan: nama fungsi adalah kolom ketiga baris `#\t...` tanpa akhiran `+0x...`. Frame cocok jika namanya **sama persis** dengan `name` atau **berakhiran `"." + name`**.

```go
CountInProfile(fixture, "parkedWorker")                 // 6  (4 + 2; grup kedua dihitung sekali)
CountInProfile(fixture, "example.com/app.parkedWorker") // 6
CountInProfile(fixture, "helper")                       // 2
CountInProfile(fixture, "xparkedWorker")                // hanya frame bernama ...xparkedWorker
CountInProfile(fixture, "tidakAda")                     // 0
```

Test juga menjalankan 4 goroutine sungguhan yang menunggu channel, memeriksa `CountGoroutines` = 4, menutup channel, lalu menunggu sampai hasilnya 0. Inilah dasar **pendeteksi goroutine leak** di test.

<details><summary>Petunjuk</summary>

- Baris header grup mengandung `" @ "` dan tidak diawali `#`. Angka sebelum `" @ "` adalah jumlah goroutine (`strconv.Atoi`).
- Baris frame diawali `"#\t"`. `strings.Fields(line)[2]` adalah `nama+0x23`; potong di `strings.LastIndex(fn, "+0x")`.
- Simpan `count` dan `matched` untuk grup saat ini; saat grup baru dimulai (dan di akhir), tambahkan `count` ke total bila `matched`.
- Baris `# labels:` diawali `"# "` (spasi), bukan tab, jadi otomatis tidak dianggap frame.

</details>

---

## Soal 2 — RunLabeled ⭐

**Test:** `TestSoal02RunLabeled`

Jalankan `fn` dengan profiler label `endpoint=<endpoint>`.

```go
RunLabeled(ctx, "/report", func(ctx context.Context) {
    v, _ := pprof.Label(ctx, "endpoint") // "/report"
    go worker()                          // goroutine ini mewarisi label
})
```

Test memeriksa `pprof.Label` di dalam `fn` **dan** bahwa goroutine yang dibuat di dalam `fn` muncul di goroutine profile dengan baris `# labels: {"endpoint":"/report"}`. Memasang label ke `context` saja (`pprof.WithLabels`) tidak cukup, karena label belum dipasang ke goroutine.

<details><summary>Petunjuk</summary>

Satu baris: `pprof.Do(ctx, pprof.Labels("endpoint", endpoint), fn)`. `Do` memasang label ke context **dan** ke goroutine (`SetGoroutineLabels`), lalu memulihkannya saat selesai.

</details>

---

## Soal 3 — EnableContentionProfiling ⭐⭐

**Test:** `TestSoal03EnableContentionProfiling`

Nyalakan block profile (`blockRate`) dan mutex profile (`mutexFraction`), lalu kembalikan fungsi `restore`.

```go
restore := EnableContentionProfiling(1, 5)
// runtime.SetMutexProfileFraction(-1) == 5
// blocking di channel sekarang tercatat di pprof.Lookup("block")
restore()
// block profile mati (rate 0), mutex fraction kembali ke nilai SEBELUM Enable...
```

Kenapa perlu `restore`? Di test dan di endpoint admin ("nyalakan contention profiling 60 detik"), kamu tidak ingin meninggalkan profiler menyala, karena ada overhead. Pola "ubah setting global, kembalikan fungsi pemulih" juga dipakai `t.Cleanup` dan `t.Setenv`.

Edge case: jangan kembalikan `nil`.

<details><summary>Petunjuk</summary>

`runtime.SetMutexProfileFraction(n)` **mengembalikan nilai sebelumnya**, simpan itu. `runtime.SetBlockProfileRate` tidak punya getter, jadi restore cukup mematikannya dengan `SetBlockProfileRate(0)`.

</details>

---

## Soal 4 — TopSites ⭐⭐⭐

**Test:** `TestSoal04TopSites`

Parse heap profile **teks `debug=1`** dan kembalikan site alokasi teratas, persis seperti `go tool pprof -top` versi mini.

```
heap profile: 14: 723168 [120: 9000000] @ heap/1048576
11: 720896 [100: 6553600] @ 0x4 0x5
#	0x4	main.loadCache+0x1db	/app/main.go:17
#	0x5	main.main+0x30	/app/main.go:40

2: 2048 [18: 1397664] @ 0x6
#	0x6	main.buildReport+0x10	/app/report.go:9

# runtime.MemStats
# Alloc = 1234
```

Setiap record: `inuse_objects: inuse_bytes [alloc_objects: alloc_bytes] @ alamat...`, diikuti frame. **Frame pertama** adalah pemilik record (ini "flat" versi sederhana).

Spesifikasi:

- Baris pertama harus diawali `heap profile:`, kalau tidak → error.
- Jumlahkan record per nama fungsi frame pertama (tanpa `+0x...`).
- `sampleIndex`: `"inuse_space"` → urut `InuseBytes` menurun; `"alloc_space"` → urut `AllocBytes` menurun; lainnya → error. Nilai sama → urut `Func` menaik.
- `n > 0` → `n` teratas; `n <= 0` → semua.
- Abaikan baris lain, termasuk bagian `# runtime.MemStats`.

```go
TopSites(fixture, "alloc_space", 0)
// [{main.loadCache 11 720896 100 6553600} {main.buildReport 2 2048 18 1397664} ...]
TopSites(fixture, "inuse_space", 2)  // loadCache, buildReport
TopSites(fixture, "cpu", 1)          // error
```

Perhatikan bedanya: di `alloc_space`, site yang inuse-nya 0 (sudah dibebaskan) tetap bisa berada di atas. Itulah beda "siapa menahan memori" dan "siapa membuat sampah".

<details><summary>Petunjuk</summary>

- `fmt.Sscanf(line, "%d: %d [%d: %d] @", &a, &b, &c, &d)` mem-parse baris record.
- Simpan record saat ini; saat bertemu baris `#\t` **pertama** setelahnya, tambahkan ke map `nama → *Site`, lalu tandai record sudah dipakai (frame berikutnya diabaikan).
- Urutkan dengan `slices.SortFunc` dan fungsi `key` yang dipilih dari `sampleIndex`.

</details>

---

## Soal 5 — ProtectedAdmin ⭐⭐

**Test:** `TestSoal05ProtectedAdmin`

Bungkus `AdminMux` dengan autentikasi token untuk kasus pprof harus diakses lewat jaringan internal.

```go
h := ProtectedAdmin("rahasia")
// Authorization: Bearer rahasia   → 200 (diteruskan ke AdminMux)
// tanpa header                    → 401
// Authorization: Bearer salah     → 401
// Authorization: rahasia          → 401 (tanpa skema Bearer)
// Authorization: Basic rahasia    → 401

ProtectedAdmin("") // token belum dikonfigurasi → SEMUA request 401 (fail closed)
```

Syarat keamanan:

- Bandingkan token dengan `crypto/subtle.ConstantTimeCompare`, bukan `==`, supaya waktu respons tidak membocorkan berapa karakter yang benar.
- Request yang ditolak tidak boleh menerima isi profil sedikit pun.
- **Fail closed:** konfigurasi kosong berarti tolak, bukan izinkan. Bug "env var lupa di-set → auth mati" adalah kejadian production yang sering terjadi.

<details><summary>Petunjuk</summary>

```go
got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
if token == "" || !ok || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
    http.Error(w, "unauthorized", http.StatusUnauthorized)
    return
}
mux.ServeHTTP(w, r)
```

Buat `mux := AdminMux()` sekali di luar closure.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis benchmark untuk sebuah handler di proyekmu, rekam dengan `-cpuprofile` dan `-memprofile`, lalu buka `go tool pprof -http=:8080 cpu.out` dan cari flame graph-nya.
2. Buat helper test `assertNoLeak(t, name)` memakai `CountGoroutines` yang dipanggil lewat `t.Cleanup`, dengan polling sampai timeout.
3. Ubah `TopSites` agar mendukung `inuse_objects` dan `alloc_objects`, lalu bandingkan hasilnya dengan `go tool pprof -top -sample_index=alloc_objects` pada profil yang sama.

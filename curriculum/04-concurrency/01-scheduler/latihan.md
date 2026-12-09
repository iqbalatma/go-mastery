# Latihan: Goroutine & Scheduler G-M-P

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/04-concurrency/01-scheduler/`.

**Aturan main:** semua test dijalankan dengan **race detector** (`-race`). Setiap fungsi yang membuat goroutine **wajib menunggu** semua goroutine-nya selesai sebelum return. Test punya timeout, jadi implementasi yang deadlock akan gagal dengan pesan jelas, bukan hang. Soal 3 memakai `testing/synctest` (jam palsu), jadi `time.Sleep` di dalamnya tidak benar-benar menunggu.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (`go`, `sync.WaitGroup`, menulis ke index berbeda). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — JalankanSemua ⭐

**Test:** `TestPemanasan01JalankanSemua`

Jalankan setiap fungsi di `fns` pada **goroutine-nya sendiri**, lalu tunggu sampai semuanya selesai sebelum return.

```go
JalankanSemua([]func(){
    func() { fmt.Println("a") },
    func() { fmt.Println("b") },
})
// "a" dan "b" tercetak (urutan bebas), lalu baru JalankanSemua return
JalankanSemua(nil) // langsung return
```

Test sengaja membuat setiap fungsi **menunggu sampai semua fungsi lain sudah mulai**. Kalau kamu memanggilnya satu per satu (tanpa `go`), fungsi pertama menunggu selamanya dan test gagal karena timeout. Test juga memeriksa bahwa semua fungsi sudah selesai saat `JalankanSemua` return.

<details><summary>Petunjuk</summary>

`var wg sync.WaitGroup`, lalu untuk setiap `f`: `wg.Go(f)` (Go 1.25+), atau pola klasik `wg.Add(1); go func() { defer wg.Done(); f() }()`. Akhiri dengan `wg.Wait()`. Ingat aturan dari materi Dasar: `Add` dipanggil sebelum `go`.

</details>

---

## Pemanasan 2 — KuadratParalel ⭐

**Test:** `TestPemanasan02KuadratParalel`

Kembalikan slice **baru** berisi kuadrat setiap elemen, urutan sama dengan input. Hitung setiap elemen di goroutine terpisah.

```go
KuadratParalel([]int{1, 2, 3})  // [1 4 9]
KuadratParalel([]int{-4, 0, 5}) // [16 0 25]
KuadratParalel(nil)             // [] (len 0)
```

Kenapa tidak perlu mutex? Lihat kembali topik Slice bagian "Slice dan concurrency": menulis ke **index yang berbeda** dari slice yang sudah dialokasikan itu aman.

<details><summary>Petunjuk</summary>

Alokasikan hasilnya dulu dengan `make([]int, len(nums))`, lalu setiap goroutine menulis `out[i] = v * v`. Jangan pakai `append` dari banyak goroutine: itu data race. Tunggu semuanya dengan `WaitGroup` sebelum `return out`.

</details>

---

## Soal 1 — SumParalel ⭐

**Test:** `TestSoal01SumParalel`

Jumlahkan `nums` dengan membaginya menjadi `workers` potongan. Setiap potongan dijumlahkan oleh satu goroutine, lalu hasil parsial digabung.

- `workers <= 0` → pakai `runtime.GOMAXPROCS(0)` (jumlah P, bukan `NumCPU`).
- `workers > len(nums)` → cukup `len(nums)` goroutine.
- `nums` kosong → `0`.

```go
SumParalel([]int{1, 2, 3, 4, 5}, 2)  // 15  (potongan [1 2 3] dan [4 5])
SumParalel([]int{1, 2, 3, 4, 5}, 10) // 15
SumParalel(nil, 0)                   // 0
```

Test menjalankan 1 juta angka dengan berbagai nilai `workers`, termasuk `2_000_000`, dan memastikan tidak ada goroutine yang bocor setelah fungsi return.

<details><summary>Petunjuk</summary>

Ukuran potongan `size := (len(nums) + workers - 1) / workers` (pembagian dibulatkan ke atas). Potongan ke-`w` adalah `nums[w*size : min((w+1)*size, len(nums))]`. Simpan hasil parsial di `partial[w]` (index berbeda per goroutine), lalu jumlahkan setelah `wg.Wait()`. Jangan menambah ke satu variabel `total` dari banyak goroutine tanpa sinkronisasi.

</details>

---

## Soal 2 — HitungSampaiBerhenti ⭐⭐

**Test:** `TestSoal02HitungSampaiBerhenti`

Jalankan loop CPU-bound yang terus menambah penghitung, dan berhenti **segera** setelah channel `stop` ditutup. Kembalikan nilai penghitung.

```go
stop := make(chan struct{})
time.AfterFunc(30*time.Millisecond, func() { close(stop) })
n := HitungSampaiBerhenti(stop) // return setelah ~30ms, n > 0 (biasanya jutaan)
```

Pelajaran dari materi bagian 5: async preemption membuat loop-mu **tidak memonopoli** P, sehingga goroutine timer yang menutup `stop` tetap bisa jalan bahkan dengan `GOMAXPROCS=1` (test menjalankan kasus ini). Tapi preemption **tidak menghentikan** loop-mu. Loop itu sendiri harus memeriksa `stop`.

Syarat penting: pemeriksaan `stop` **tidak boleh blocking**. Kalau kamu menulis `<-stop` begitu saja, loop berhenti menghitung dan hanya menunggu.

<details><summary>Petunjuk</summary>

`select` dengan `default` adalah pemeriksaan non-blocking:

```go
select {
case <-stop:
    return n
default:
    n++
}
```

Membaca dari channel yang sudah ditutup langsung berhasil (detailnya di topik Channel). Di kode production, bentuk yang sama dipakai dengan `ctx.Done()`.

</details>

---

## Soal 3 — AmbilSemua ⭐⭐

**Test:** `TestSoal03AmbilSemua`

Panggil `fetch(id)` untuk setiap id **secara bersamaan** (satu goroutine per id), dan kembalikan hasilnya dengan urutan sesuai `ids`.

```go
AmbilSemua([]int{1, 2, 3}, func(id int) string {
    time.Sleep(100 * time.Millisecond) // anggap HTTP call
    return fmt.Sprintf("user-%d", id)
})
// ["user-1" "user-2" "user-3"], selesai dalam ~100ms, bukan 300ms
```

Test memanggil 1.000 `fetch` yang masing-masing "tidur" 50–110ms, di dalam `testing/synctest`. Jam di dalam bubble synctest adalah jam palsu yang maju persis sesuai durasi tidur, sehingga test bisa memeriksa bahwa total waktunya **tepat 110ms** (fetch terlama). Versi sequential akan butuh ~80 detik di jam palsu itu dan gagal.

Ini model mental yang sama dengan materi bagian 7: goroutine yang menunggu I/O tidak memakan P, jadi 1.000 goroutine yang menunggu bersamaan itu murah.

<details><summary>Petunjuk</summary>

Polanya sama dengan Pemanasan 2: `out := make([]string, len(ids))`, setiap goroutine menulis `out[i] = fetch(id)`, lalu `wg.Wait()`. Di production, jangan lupa **membatasi** jumlah goroutine bila `ids` berasal dari input user (topik Pola: Semaphore).

</details>

---

## Soal 4 — ParseSchedTrace ⭐⭐

**Test:** `TestSoal04ParseSchedTrace`

Parse satu baris output `GODEBUG=schedtrace` (materi bagian 11) menjadi `SchedStat`:

```go
ParseSchedTrace("SCHED 1001ms: gomaxprocs=4 idleprocs=0 threads=6 spinningthreads=0 needspinning=1 idlethreads=1 runqueue=2 [ 0 1 0 1 ] schedticks=[ 44 43 45 46 ]")
// SchedStat{WaktuMs: 1001, GOMAXPROCS: 4, IdleProcs: 0, Threads: 6,
//           GlobalQueue: 2, LocalQueues: []int{0, 1, 0, 1}}, nil
```

- Field yang tidak ada di `SchedStat` (`spinningthreads`, `needspinning`, `schedticks`, ...) diabaikan. Versi Go lama tidak punya `needspinning`, dan itu harus tetap bisa di-parse.
- `LocalQueues` diambil dari kurung siku **pertama** (bukan `schedticks=[...]`).
- Error jika: baris tidak diawali `SCHED `, field wajib (`gomaxprocs`, `idleprocs`, `threads`, `runqueue`) hilang atau bukan angka, angka di kurung siku tidak valid, atau jumlah angka di kurung siku ≠ `gomaxprocs`.

<details><summary>Petunjuk</summary>

`strings.CutPrefix(line, "SCHED ")`, lalu `strings.Cut(rest, "ms:")` untuk waktu. Sisanya `strings.Fields`: token `"["` membuka daftar lokal, `"]"` menutupnya, dan token berbentuk `k=v` dipecah dengan `strings.Cut(f, "=")` ke sebuah `map[string]string`. Perhatikan bahwa `schedticks=[` adalah satu token, jadi kurung siku kedua tidak terbaca sebagai `"["`. Setelah loop, ambil field wajib dari map dengan `strconv.Atoi`.

</details>

---

## Soal 5 — Simulasi Scheduler ⭐⭐⭐

**Test:** `TestSoal05Scheduler`

Implementasikan simulasi kecil dari aturan run queue di materi bagian 3 dan 4. Goroutine diwakili angka > 0. Baca doc comment `Spawn` dan `FindRunnable` di `soal.go` dengan teliti: urutannya penting.

**Spawn(p, g)**: `go f()` di P ke-p.

```go
s.Spawn(0, 1); s.Spawn(0, 2); s.Spawn(0, 3)
// P0: RunNext=3, Local=[1 2]
```

Jika `Local` sudah berisi 256 (`KapasitasLokal`) saat goroutine yang ditendang dari `RunNext` mau masuk, 128 elemen kepala `Local` **plus** goroutine yang ditendang itu pindah ke ekor `Global`.

**FindRunnable(p)**: urutan pencarian:

1. `Tick++`. Jika `Tick % 61 == 0` dan `Global` tidak kosong → kepala `Global`.
2. `RunNext`.
3. Kepala `Local`.
4. Kepala `Global`.
5. Curi dari P lain, mulai dari `p+1` dan memutar. Korban pertama yang `Local`-nya tidak kosong kehilangan `ceil(n/2)` elemen dari **kepala**. Elemen curian pertama dijalankan, sisanya masuk ekor `Local` pencuri. `RunNext` korban tidak dicuri.
6. `(0, false)`.

```go
// P0 kosong, P1.Local = [1 2 3 4 5]
s.FindRunnable(0) // 1, true
// P0.Local = [2 3], P1.Local = [4 5]
```

Penyederhanaan dibanding runtime asli: urutan korban tidak diacak, antrian global diambil satu per satu (bukan per batch), dan tidak ada netpoller. Polanya tetap sama.

<details><summary>Petunjuk</summary>

- Tulis helper kecil `pop(q *[]int) int` untuk mengambil kepala antrian.
- Di `Spawn`, simpan dulu `old := pp.RunNext`, ganti dengan `g`, lalu tangani `old` jika tidak nol.
- Saat memindahkan setengah ke global, hati-hati dengan aliasing (topik Slice): `pp.Local = pp.Local[half:]` masih berbagi backing array, dan itu tidak masalah selama kamu tidak menulis ke bagian depan lagi.
- Untuk stealing: `for i := 1; i < len(s.P); i++ { v := s.P[(p+i)%len(s.P)]; ... }`. `ceil(n/2)` = `n - n/2`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Jalankan program kecil yang membuat 8 goroutine CPU-bound dengan `GODEBUG=schedtrace=1000 GOMAXPROCS=2`, lalu cocokkan output-nya dengan parser dari Soal 4.
2. Rekam `go test -run TestSoal01 -trace trace.out ./curriculum/04-concurrency/01-scheduler/`, lalu buka `go tool trace trace.out`. Bisakah kamu melihat goroutine SumParalel tersebar di beberapa P?
3. Tambahkan langkah "curi RunNext korban sebagai upaya terakhir" ke simulasi Soal 5, lalu tulis test-nya sendiri.

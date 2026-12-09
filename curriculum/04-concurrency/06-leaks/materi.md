# Race Condition, Deadlock & Goroutine Leak

Tiga jenis bug ini punya sifat yang sama: **jarang muncul di laptop, sering muncul di production.** Test lolos, code review lolos, lalu setelah deploy grafik memori naik pelan-pelan selama seminggu (leak), atau satu dari sepuluh ribu order punya saldo minus (race condition), atau server tiba-tiba berhenti menjawab tanpa error apa pun (deadlock). Topik ini membahas cara mengenali, mendeteksi, dan mencegah ketiganya, dari yang paling dasar.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan apa itu data race dan menemukannya dengan `go test -race`.
- **(Dasar)** Mengenali deadlock paling umum dan membaca pesan `all goroutines are asleep`.
- **(Dasar)** Menjelaskan goroutine leak dan memastikan setiap goroutine punya jalan keluar.
- Membedakan data race (memori) dan race condition (logika), termasuk bug check-then-act.
- Memahami cara kerja race detector dan batasannya.
- Mencegah deadlock dengan lock ordering.
- Mendeteksi leak dengan `runtime.NumGoroutine`, profil goroutine pprof, dan pola goleak tanpa library.
- Menulis kode dengan timeout dan pembatalan yang benar agar goroutine tidak macet.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Tiga bug, tiga analogi

| Bug | Analogi | Gejala |
|---|---|---|
| **Race** | Dua kasir mencatat penjualan di **satu buku yang sama** tanpa bergantian. Kadang tulisan satu kasir menimpa tulisan yang lain. | Angka salah, kadang-kadang, tidak bisa direproduksi. |
| **Deadlock** | Dua mobil di jalan sempit, saling menunggu yang lain mundur. Tidak ada yang mau mundur. | Program (atau sebagian) diam selamanya. |
| **Goroutine leak** | Pegawai yang disuruh menunggu paket, tapi paketnya tidak pernah dikirim dan tidak ada yang memberi tahu dia untuk pulang. | Memori dan jumlah goroutine naik terus sampai server di-restart. |

### Data race: counter yang "hilang"

```go
counter := 0
var wg sync.WaitGroup
for range 1000 {
    wg.Add(1)
    go func() {
        defer wg.Done()
        counter++
    }()
}
wg.Wait()
fmt.Println("counter:", counter)
```

Output (contoh satu kali jalan, angkanya **berubah-ubah**):

```
counter: 974
```

Seharusnya 1000. `counter++` terlihat seperti satu langkah, padahal sebenarnya tiga: **baca** nilai, **tambah** 1, **tulis** kembali. Kalau dua goroutine sama-sama membaca 41, keduanya menulis 42, dan satu penambahan hilang.

```
goroutine A: baca 41 ──► tambah ──► tulis 42
goroutine B:     baca 41 ──► tambah ──► tulis 42     ← seharusnya 43
```

Ini **data race**: dua goroutine mengakses memori yang sama, minimal satu menulis, tanpa sinkronisasi.

### Race detector: alarm yang wajib dinyalakan

Jalankan program atau test dengan flag `-race`:

```
go run -race main.go
go test -race ./...
```

Untuk program di atas, Go mencetak laporan seperti ini (dipotong):

```
==================
WARNING: DATA RACE
Read at 0x00c000012158 by goroutine 7:
  main.main.func1()
      .../main.go:15 +0x68

Previous write at 0x00c000012158 by goroutine 8:
  main.main.func1()
      .../main.go:15 +0x78
...
Found 2 data race(s)
exit status 66
```

Laporan ini memberi tahu **baris mana** yang membaca dan **baris mana** yang menulis. Test yang memicu race dianggap gagal.

Perbaikannya: lindungi akses dengan `sync.Mutex`, atau pakai `atomic`:

```go
var mu sync.Mutex
mu.Lock()
counter++
mu.Unlock()

// atau
var counter atomic.Int64
counter.Add(1)
```

### Deadlock: semua menunggu, tidak ada yang bergerak

Deadlock paling sederhana: mengirim ke channel tanpa buffer, padahal tidak ada yang menerima.

```go
ch := make(chan int)
ch <- 1          // menunggu penerima... yang tidak pernah ada
fmt.Println(<-ch)
```

Output:

```
fatal error: all goroutines are asleep - deadlock!

goroutine 1 [chan send]:
main.main()
	.../main.go:7 +0x38
exit status 2
```

Runtime Go cukup pintar: kalau **semua** goroutine sedang menunggu sesuatu yang tidak mungkin terjadi, ia menghentikan program dan memberi tahu goroutine mana menunggu apa (`[chan send]`). Tapi hati-hati: di server, ada goroutine lain yang selalu hidup (misalnya yang menunggu koneksi baru), jadi **pesan ini tidak akan muncul**. Bagian program yang deadlock hanya diam selamanya.

### Goroutine leak: goroutine yang tidak pernah pulang

```go
func cariPertama(urls []string) string {
    ch := make(chan string) // tanpa buffer
    for _, u := range urls {
        go func() {
            time.Sleep(10 * time.Millisecond)
            ch <- u // hanya SATU yang diterima, sisanya macet selamanya
        }()
    }
    return <-ch
}

fmt.Println("awal:", runtime.NumGoroutine())
for range 100 {
    cariPertama([]string{"a", "b", "c"})
}
time.Sleep(100 * time.Millisecond)
fmt.Println("akhir:", runtime.NumGoroutine())
```

Output:

```
awal: 1
akhir: 201
```

Setiap pemanggilan meninggalkan 2 goroutine yang macet di `ch <- u` selamanya. Bayangkan fungsi ini dipanggil di setiap request HTTP: setelah sejuta request, ada dua juta goroutine yang tidak berguna, masing-masing memakan minimal beberapa KB memori.

Perbaikannya di sini cukup satu kata: beri buffer, `make(chan string, len(urls))`. Pengirim yang kalah bisa menaruh hasilnya di buffer lalu selesai.

**Aturan emas:** setiap kali menulis `go`, tanyakan **"bagaimana goroutine ini akan berhenti?"** Kalau jawabannya tidak jelas, itu calon leak.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Data race** | Akses memori bersamaan dari dua goroutine, minimal satu menulis, tanpa sinkronisasi. Bug level memori. |
| **Race condition** | Hasil program bergantung pada urutan/waktu eksekusi goroutine. Bisa terjadi walau tanpa data race. Bug level logika. |
| **Race detector** | Alat bawaan Go (`-race`) yang mendeteksi data race saat program berjalan. |
| **Critical section** | Bagian kode yang hanya boleh dijalankan satu goroutine pada satu waktu (antara `Lock` dan `Unlock`). |
| **Atomik** | Operasi yang terlihat terjadi sekaligus, tidak bisa disela di tengah. |
| **Check-then-act** | Pola "periksa kondisi, lalu bertindak" yang salah jika keduanya tidak dalam satu critical section. |
| **Deadlock** | Sekelompok goroutine saling menunggu sehingga tidak ada yang bisa maju. |
| **Lock ordering** | Aturan bahwa semua kode mengambil beberapa lock dengan urutan yang sama, untuk mencegah deadlock. |
| **Goroutine leak** | Goroutine yang terblokir atau berputar selamanya dan tidak pernah selesai. |
| **pprof** | Alat profiling Go. Profil `goroutine` menampilkan stack trace semua goroutine yang hidup. |
| **Timeout** | Batas waktu, biasanya lewat `context.WithTimeout`, supaya operasi tidak menunggu selamanya. |

### Cek pemahaman

**1.** Apakah `counter++` dari dua goroutine aman jika program "selalu" mencetak hasil yang benar di laptopmu?

<details><summary>Jawaban</summary>

Tidak. Data race adalah bug walau hasilnya kebetulan benar. Hasil bergantung pada jadwal goroutine, jumlah CPU, dan optimasi compiler. Di server dengan banyak core dan beban tinggi, kesalahan akan muncul. Jalankan dengan `-race` untuk membuktikannya.

</details>

**2.** Kenapa server HTTP yang deadlock tidak mencetak `all goroutines are asleep`?

<details><summary>Jawaban</summary>

Pesan itu hanya muncul jika **semua** goroutine terblokir. Di server, goroutine yang menunggu koneksi baru (dan goroutine runtime lain seperti yang mengurus network poller) membuat program dianggap masih "hidup". Bagian yang deadlock hanya diam. Untuk melihatnya, ambil profil goroutine (`/debug/pprof/goroutine?debug=2`).

</details>

**3.** Goroutine leak di contoh `cariPertama` terjadi di baris mana, dan kenapa buffer memperbaikinya?

<details><summary>Jawaban</summary>

Di `ch <- u`. Channel tanpa buffer membuat pengirim menunggu penerima, dan hanya ada satu `<-ch`. Dengan buffer sebesar jumlah pengirim, setiap pengirim bisa menaruh nilainya di buffer lalu selesai, walau tidak ada yang membaca. Channel yang tidak direferensikan lagi akan dibersihkan GC.

</details>

**4.** Apa yang dicetak race detector, dan apakah ia menemukan race yang tidak pernah terjadi saat test berjalan?

<details><summary>Jawaban</summary>

Ia mencetak `WARNING: DATA RACE`, lokasi baca dan tulis yang bentrok, dan di mana goroutine-goroutine itu dibuat. Ia **hanya** menemukan race pada kode yang benar-benar dijalankan dengan pola akses bersamaan saat itu. Kode yang tidak tersentuh test tidak diperiksa. Karena itu test concurrency harus benar-benar menjalankan banyak goroutine bersamaan.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Data race vs race condition

Dua istilah ini sering tertukar, padahal berbeda:

| | Data race | Race condition |
|---|---|---|
| Level | Memori | Logika |
| Definisi | Akses bersamaan ke lokasi memori yang sama, minimal satu tulis, tanpa happens-before | Kebenaran program bergantung pada urutan eksekusi |
| Dideteksi `-race`? | Ya (jika terjadi saat dijalankan) | **Tidak** |
| Perbaikan | Sinkronisasi (mutex, channel, atomic) | Desain ulang: operasi gabungan harus atomik |

Kamu bisa punya race condition **tanpa** data race. Itu jenis yang paling berbahaya, karena race detector diam saja.

### Check-then-act: bug oversell klasik

```go
type Stok struct {
    mu   sync.Mutex
    sisa int
}

func (s *Stok) Sisa() int     { s.mu.Lock(); defer s.mu.Unlock(); return s.sisa }
func (s *Stok) Kurangi(n int) { s.mu.Lock(); defer s.mu.Unlock(); s.sisa -= n }

// di 100 goroutine:
if s.Sisa() > 0 {     // CHECK  (terkunci)
    s.Kurangi(1)      // ACT    (terkunci)
    terjual++         // (dilindungi mutex lain)
}
```

Setiap method sudah memakai mutex, sehingga **race detector tidak melaporkan apa pun**. Tapi dijalankan dengan `go run -race` dua kali (dengan `runtime.Gosched()` di antara check dan act untuk memperlebar celah):

```
terjual: 20 sisa: -10
terjual: 10 sisa: 0
```

Jalan pertama menjual 20 barang dari stok 10. Jalan kedua kebetulan benar. Itulah kenapa bug ini lolos test.

```
G1: Sisa() → 1 ─────────────────────► Kurangi(1) → sisa 0
G2:       Sisa() → 1 ───────────────────────────► Kurangi(1) → sisa -1   ❌
          (keduanya melihat stok masih ada)
```

Masalahnya bukan mutex-nya kurang, tapi **batas critical section-nya salah**. Pemeriksaan dan tindakan harus berada dalam satu lock:

```go
func (s *Stok) Ambil(n int) bool {
    s.mu.Lock()
    defer s.mu.Unlock()
    if s.sisa < n {
        return false
    }
    s.sisa -= n
    return true
}
```

Pola check-then-act ada di mana-mana di backend:

- `if !exists(email) { insert(email) }` → dua user mendaftar dengan email sama. Solusi: **unique constraint** di database, lalu tangani error duplikat.
- `saldo := get(); if saldo >= n { set(saldo - n) }` di database → solusi: `UPDATE akun SET saldo = saldo - $1 WHERE id = $2 AND saldo >= $1` lalu cek rows affected, atau `SELECT ... FOR UPDATE` dalam transaksi.
- `if _, ok := cache[k]; !ok { cache[k] = load(k) }` → load ganda (lihat singleflight di topik errgroup).
- `if f, err := os.Stat(p); err != nil { os.Create(p) }` → pakai `os.OpenFile` dengan `O_CREATE|O_EXCL`.

> Mutex di aplikasi hanya melindungi satu proses. Kalau aplikasimu berjalan di 3 pod, check-then-act harus diselesaikan di tempat yang dibagi bersama, biasanya database.

### Contoh lain race condition tanpa data race

```go
var hits atomic.Int64
if hits.Load() < limit {   // check
    hits.Add(1)            // act
    lanjutkan()
}
```

Semua akses atomik, tapi rate limiter ini bisa melebihi `limit`. Perbaikan: `if hits.Add(1) > limit { hits.Add(-1); tolak() }`, atau loop `CompareAndSwap`.

---

## 2. Cara kerja race detector

Race detector Go memakai **ThreadSanitizer (TSan)** dari LLVM. Saat dikompilasi dengan `-race`:

1. Compiler menyisipkan panggilan instrumentasi di setiap baca/tulis memori (`runtime.raceread`, `runtime.racewrite`).
2. Setiap goroutine punya **vector clock**: catatan "sejauh mana aku sudah melihat kejadian dari goroutine lain".
3. Operasi sinkronisasi (unlock/lock mutex, kirim/terima channel, `wg.Wait`, atomic) memperbarui vector clock, yaitu mencatat relasi **happens-before**.
4. Untuk setiap lokasi memori, TSan menyimpan beberapa akses terakhir (shadow memory). Saat ada akses baru, ia memeriksa: apakah akses lama itu *happens-before* akses ini? Jika tidak, dan salah satunya tulis, itu **race**.

```
G1: tulis x (clock G1=5)     unlock(mu) ─────┐
                                              │ happens-before
G2:                          lock(mu) ◄──────┘  baca x  ✅ aman (G2 tahu G1≥5)

G1: tulis x (clock G1=5)
G2:                          baca x  ❌ G2 tidak punya info G1≥5 → RACE
```

### Batasan yang harus kamu tahu

- **Hanya menemukan race yang terjadi saat itu.** Race detector bekerja saat runtime, bukan analisis statis. Kode di cabang yang tidak dijalankan test tidak diperiksa. Race yang membutuhkan timing langka mungkin tidak muncul di satu kali jalan.
- **Tidak ada false positive** (secara praktis): kalau ia melapor, itu bug sungguhan. Jangan pernah "mengabaikan" laporan race.
- **Tidak mendeteksi race condition logika** seperti check-then-act di atas.
- **Mahal.** Dokumentasi Go menyebut memori bisa naik 5–10× dan waktu eksekusi 2–20×. Biasanya dipakai di test dan CI, kadang di satu instance canary, jarang di seluruh production.
- **Butuh cgo** di beberapa platform dan hanya tersedia untuk arsitektur tertentu (linux/darwin/windows amd64 dan arm64, dan beberapa lainnya).

### Tips agar race detector efektif

- `go test -race ./...` **di CI**, wajib.
- Buat test yang benar-benar menjalankan akses bersamaan: banyak goroutine, banyak iterasi, campuran baca dan tulis.
- `-count=N` untuk mengulang test, memperbesar peluang menemukan race yang bergantung timing.
- Jalankan load test atau integration test dengan binary `-race`.

---

## 3. Deadlock

Deadlock terjadi saat empat syarat (Coffman) terpenuhi bersamaan: **mutual exclusion** (sumber daya eksklusif), **hold and wait** (memegang satu sambil menunggu yang lain), **no preemption** (tidak bisa direbut), dan **circular wait** (menunggu melingkar). Mencegah salah satu cukup. Yang paling praktis dihilangkan adalah **circular wait**.

### Deadlock lock ordering

```go
type Akun struct {
    mu    sync.Mutex
    saldo int
}

func transfer(dari, ke *Akun, n int) {
    dari.mu.Lock()
    defer dari.mu.Unlock()
    time.Sleep(10 * time.Millisecond) // memperlebar jendela
    ke.mu.Lock()
    defer ke.mu.Unlock()
    dari.saldo -= n
    ke.saldo += n
}

go transfer(a, b, 10)
go transfer(b, a, 20)
```

Output:

```
fatal error: all goroutines are asleep - deadlock!

goroutine 1 [sync.WaitGroup.Wait]:
...
goroutine 19 [sync.Mutex.Lock]:
...
main.transfer(...)
	.../main.go:18 +0xfc
goroutine 20 [sync.Mutex.Lock]:
...
```

```
G19: pegang a.mu ──► minta b.mu ──┐
                                  │ saling menunggu (circular wait)
G20: pegang b.mu ──► minta a.mu ──┘
```

**Perbaikan: urutan lock global.** Semua kode mengunci akun dengan urutan yang sama, misalnya ID terkecil dulu:

```go
func transfer(dari, ke *Akun, n int) error {
    if dari == ke {
        return errors.New("akun sama") // Lock dua kali pada mutex yang sama = deadlock
    }
    pertama, kedua := dari, ke
    if ke.ID < dari.ID {
        pertama, kedua = ke, dari
    }
    pertama.mu.Lock()
    defer pertama.mu.Unlock()
    kedua.mu.Lock()
    defer kedua.mu.Unlock()
    // ... cek saldo, pindahkan ...
    return nil
}
```

Database punya masalah yang sama. Dua transaksi yang `UPDATE` baris A lalu B, dan B lalu A, akan deadlock. PostgreSQL mendeteksinya dan membatalkan salah satu dengan error `deadlock detected`. Solusinya sama: update baris dengan urutan ID yang konsisten.

### Deadlock lain yang sering ditemui

| Pola | Kenapa macet | Perbaikan |
|---|---|---|
| `mu.Lock()` dua kali di goroutine yang sama (misalnya method terkunci memanggil method terkunci lain) | `sync.Mutex` **tidak reentrant** | Pisahkan method internal tanpa lock (`saldoLocked()`) |
| `RLock` lalu `RLock` lagi saat ada writer menunggu | Writer yang menunggu memblokir RLock baru, termasuk RLock kedua milik goroutine yang sama | Jangan RLock bersarang |
| Kirim ke channel tanpa buffer tanpa penerima | Pengirim menunggu selamanya | Buffer, atau pastikan ada penerima, atau `select` dengan ctx |
| `range ch` tapi pengirim tidak pernah `close(ch)` | Penerima menunggu nilai berikutnya selamanya | Pengirim (pemilik channel) wajib `close` |
| `wg.Wait()` padahal `wg.Done()` tidak terpanggil (lupa `defer`, atau `return` lebih awal) | Counter tidak pernah 0 | Selalu `defer wg.Done()` di baris pertama, atau `wg.Go` |
| Memegang lock sambil mengirim ke channel / memanggil callback | Penerima/callback butuh lock yang sama | Lepas lock sebelum I/O atau callback |
| Goroutine memanggil `g.Go` pada errgroup terbatas yang sama | Semua slot dipegang yang menunggu slot | Grup terpisah per level |

### Mendeteksi deadlock di production

Karena `all goroutines are asleep` tidak muncul di server, cara mendiagnosisnya adalah melihat **apa yang sedang ditunggu setiap goroutine**:

```go
import _ "net/http/pprof" // daftarkan /debug/pprof/* di DefaultServeMux

go http.ListenAndServe("127.0.0.1:6060", nil) // port admin, JANGAN dibuka ke publik
```

```
curl -s 'http://127.0.0.1:6060/debug/pprof/goroutine?debug=2' > goroutines.txt
```

Cari goroutine dengan status `[sync.Mutex.Lock, 15 minutes]` atau `[chan send, 120 minutes]`. Durasi menunggu yang panjang adalah petunjuk kuat. `kill -QUIT <pid>` (SIGQUIT) juga membuat proses Go mencetak semua stack goroutine ke stderr lalu keluar.

---

## 4. Goroutine leak

Goroutine murah (stack awal 2 KB), tapi tidak gratis. Goroutine yang bocor menahan stack-nya, **dan semua yang direferensikan dari stack itu**: buffer, koneksi, request besar. GC tidak bisa membersihkan goroutine yang terblokir karena ia masih dianggap hidup.

Penyebabnya hampir selalu salah satu dari ini: goroutine menunggu sesuatu yang tidak akan pernah datang.

### a. Pengirim tanpa penerima

```go
func cari(ctx context.Context, q string) (Hasil, error) {
    ch := make(chan Hasil)
    go func() { ch <- mesinPencari(q) }()   // ❌
    select {
    case h := <-ch:
        return h, nil
    case <-ctx.Done():
        return Hasil{}, ctx.Err()   // kita pergi, goroutine di atas macet di send selamanya
    }
}
```

Perbaikan: `ch := make(chan Hasil, 1)`. Pengirim selalu bisa menaruh hasilnya, lalu selesai.

### b. Penerima tanpa pengirim (atau tanpa close)

```go
func worker(jobs <-chan Job) {
    for j := range jobs { // menunggu selamanya jika jobs tidak pernah ditutup
        proses(j)
    }
}
```

Perbaikan: pemilik channel (yang mengirim) harus `close(jobs)` saat selesai, atau worker juga mendengarkan `ctx.Done()`.

### c. Generator yang ditinggalkan

```go
func angka() <-chan int {
    ch := make(chan int)
    go func() {
        for i := 0; ; i++ {
            ch <- i // ❌ macet begitu konsumen berhenti membaca
        }
    }()
    return ch
}

for n := range angka() {
    if n == 5 {
        break // goroutine generator bocor
    }
}
```

Perbaikan: generator menerima `ctx`, dan setiap send berada di dalam `select` dengan `ctx.Done()`. Konsumen membatalkan ctx saat berhenti. Soal 3 di Latihan melatih ini. (Iterator `iter.Seq` di Go 1.23+ menghindari masalah ini karena tidak memakai goroutine.)

### d. Loop dengan ticker tanpa jalan keluar

```go
func mulaiPembersih() {
    t := time.NewTicker(time.Minute)
    go func() {
        for range t.C { // ❌ tidak pernah berhenti
            bersihkanCache()
        }
    }()
}
```

Di server, ini dipanggil sekali dan "baik-baik saja". Tapi di test yang membuat 1000 instance service, atau di kode yang memanggil `mulaiPembersih` per tenant, goroutine terus bertambah.

Perbaikan:

```go
func pembersih(ctx context.Context) {
    t := time.NewTicker(time.Minute)
    defer t.Stop()
    for {
        select {
        case <-ctx.Done():
            return
        case <-t.C:
            bersihkanCache()
        }
    }
}
```

> **Catatan versi:** sebelum Go 1.23, `Ticker` yang tidak di-`Stop` dan `time.After` di dalam loop juga membocorkan **timer** di runtime sampai timer itu berbunyi. Sejak Go 1.23, timer dan ticker yang tidak lagi direferensikan bisa langsung di-GC walau `Stop` tidak dipanggil. Tetap panggil `defer t.Stop()`: itu jelas, gratis, dan kode-mu mungkin dikompilasi dengan versi lama. Tapi ingat bahwa yang bocor di contoh di atas adalah **goroutine**-nya, dan itu tidak diperbaiki oleh versi Go mana pun.

### e. Request tanpa timeout

```go
resp, err := http.Get(url) // ❌ http.DefaultClient tidak punya timeout
```

`http.DefaultClient` punya `Timeout: 0`, artinya **menunggu selamanya**. Kalau server tujuan menerima koneksi tapi tidak pernah menjawab (atau mengirim body sangat lambat), goroutine handler-mu macet selamanya, bersama koneksi TCP-nya. Di bawah beban, ini menghabiskan file descriptor dan memori.

Perbaikan, dua lapis:

```go
// 1. Client dengan timeout keseluruhan (sebagai jaring pengaman)
var client = &http.Client{Timeout: 10 * time.Second}

// 2. Context per request, turunan dari ctx request masuk
func ambil(ctx context.Context, url string) ([]byte, error) {
    ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
    defer cancel()
    req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
    if err != nil {
        return nil, err
    }
    resp, err := client.Do(req)
    if err != nil {
        return nil, err
    }
    defer resp.Body.Close() // ❗ tanpa ini koneksi (dan goroutine transport) bocor
    if resp.StatusCode/100 != 2 {
        return nil, fmt.Errorf("status %d", resp.StatusCode)
    }
    return io.ReadAll(resp.Body)
}
```

Hal yang sama berlaku untuk database (`QueryContext`, bukan `Query`), gRPC (selalu set deadline), dan `net.Conn` (`SetDeadline`).

Catatan penting: context dengan timeout membatasi **seluruh** request termasuk pembacaan body, jadi `cancel()` hanya boleh dipanggil **setelah** body selesai dibaca. Kalau fungsi mengembalikan `resp` ke pemanggil lalu `defer cancel()` jalan, pemanggil akan gagal membaca body dengan `context canceled`.

### f. Mutex atau WaitGroup yang tidak pernah dilepas

Goroutine yang macet di `mu.Lock()` karena goroutine lain lupa `Unlock` (biasanya `return` lebih awal tanpa `defer`) juga leak, dan biasanya berantai: semua request yang butuh lock itu ikut macet.

---

## 5. Mendeteksi leak

### runtime.NumGoroutine

Cara paling sederhana: pantau jumlah goroutine. Ekspor sebagai metrik (Prometheus `go_goroutines` sudah otomatis jika memakai client library-nya) dan pasang alert jika terus naik tanpa turun.

```
goroutine
   ▲         leak: naik terus, tidak kembali
   │                                    ╱
   │                          ╱╲  ╱╲  ╱
   │              ╱╲  ╱╲  ╱╲╱  ╲╱  ╲╱
   │   ╱╲  ╱╲  ╱╲╱  ╲╱  ╲╱
   │──╱──╲╱──╲╱──────────────────────────  normal: naik-turun mengikuti traffic
   └────────────────────────────────────────► waktu
```

### Profil goroutine (pprof)

```go
pprof.Lookup("goroutine").WriteTo(os.Stdout, 1)
```

Untuk program dengan 3 goroutine yang macet di `ch <- 1` pada fungsi `macet`, outputnya:

```
goroutine profile: total 4
3 @ 0x102497a7c 0x102432298 0x102431ea8 0x1024e6bc8 0x10249e184
#	0x1024e6bc7	main.macet+0x27	.../main.go:9

1 @ 0x10245ea1c 0x102496e34 ...
#	0x1024d8e83	runtime/pprof.writeRuntimeProfile+0xb3	...
...
```

`debug=1` mengelompokkan goroutine dengan stack yang sama dan memberi jumlahnya (`3 @ ...`). Di production, leak terlihat sebagai satu stack dengan angka yang sangat besar, misalnya `48213 @ ... main.cari.func1`. Bandingkan dua snapshot berselang beberapa menit untuk melihat yang terus naik. `debug=2` mencetak setiap goroutine lengkap dengan status dan durasi menunggu.

### Profil goroutineleak (eksperimental, Go 1.26)

Go 1.26 menambahkan profil eksperimental `goroutineleak` yang memakai GC untuk menemukan goroutine yang terblokir pada channel/mutex yang **tidak bisa dijangkau** lagi oleh goroutine lain (artinya pasti tidak akan pernah bangun). Aktifkan dengan `GOEXPERIMENT=goroutineleakprofile` saat build:

```go
pprof.Lookup("goroutineleak").WriteTo(os.Stdout, 1)
```

Untuk program yang sama, dijalankan dengan `GOEXPERIMENT=goroutineleakprofile go run main.go`:

```
goroutineleak profile: total 3
3 @ 0x1046a81fc 0x104642298 0x104641ea8 0x1046f7838 0x1046ae914
#	0x1046f7837	main.macet+0x27	.../main.go:10
```

Hanya tiga goroutine yang benar-benar bocor yang dilaporkan, goroutine utama tidak. Karena masih eksperimental, API dan cara mengaktifkannya bisa berubah di versi berikutnya.

### Pola goleak tanpa library

Library `go.uber.org/goleak` populer untuk memeriksa leak di test. Ide intinya bisa ditulis sendiri:

```go
func cekTidakBocor(t *testing.T) {
    t.Helper()
    awal := runtime.NumGoroutine()
    t.Cleanup(func() {
        batas := time.Now().Add(time.Second)
        for runtime.NumGoroutine() > awal {
            if time.Now().After(batas) {
                buf := make([]byte, 1<<20)
                n := runtime.Stack(buf, true) // semua goroutine
                t.Errorf("goroutine bocor: %d → %d\n%s", awal, runtime.NumGoroutine(), buf[:n])
                return
            }
            time.Sleep(5 * time.Millisecond)
        }
    })
}
```

Dua detail penting:

1. **Periksa berulang, jangan sekali.** Goroutine yang sedang dalam proses keluar butuh waktu sebentar. Pengecekan sekali akan flaky.
2. **Hitungan bisa terganggu** oleh goroutine milik runtime atau test lain yang berjalan paralel. goleak yang asli membandingkan **stack** (dan punya daftar abaikan), bukan sekadar angka. Untuk test yang memakai `t.Parallel()`, pengecekan angka tidak bisa diandalkan.

Soal 5 di Latihan membangun versi sederhana dari fungsi ini.

### testing/synctest: leak dan waktu di dalam gelembung

Sejak Go 1.25, `testing/synctest` stabil. `synctest.Test` menjalankan test di dalam "gelembung" dengan **jam palsu**: `time.Sleep(time.Hour)` selesai seketika jika semua goroutine di gelembung sedang menunggu. Ini membuat test ticker dan timeout cepat dan deterministik:

```go
func TestPembersih(t *testing.T) {
    synctest.Test(t, func(t *testing.T) {
        ctx, cancel := context.WithCancel(context.Background())
        go pembersih(ctx)
        time.Sleep(5 * time.Minute) // instan, jam palsu
        synctest.Wait()             // tunggu semua goroutine gelembung terblokir
        // ... periksa bersihkanCache dipanggil 5 kali ...
        cancel()
    })
}
```

Bonusnya: jika fungsi test selesai sementara masih ada goroutine gelembung yang terblokir, synctest **gagal** dengan pesan:

```
panic: deadlock: main bubble goroutine has exited but blocked goroutines remain
```

Artinya synctest sekaligus berfungsi sebagai detektor leak untuk kode di dalam gelembung. Soal 4 di Latihan memakai synctest.

---

## 6. Map dan race yang fatal

Map adalah kasus khusus. Runtime Go punya pemeriksaan murah untuk penulisan map bersamaan, bahkan tanpa `-race`:

```go
m := map[int]int{}
// 100 goroutine menulis m[j] = i bersamaan
```

Output:

```
fatal error: concurrent map writes
```

Ini **fatal error**, bukan panic: tidak bisa di-`recover`, seluruh proses mati. Pemeriksaan ini hanya "best effort" (tidak semua race map tertangkap), jadi tetap jalankan `-race`. Lindungi map bersama dengan `sync.Mutex`/`sync.RWMutex`, atau pakai `sync.Map` untuk pola khusus (key ditulis sekali dibaca banyak kali, atau goroutine berbeda menyentuh key berbeda).

---

## 7. Checklist best practice

**Race:**

1. `go test -race ./...` di CI. Laporan race adalah bug, tidak pernah false positive.
2. Satu pemilik untuk setiap data bersama, atau lindungi dengan satu mutex yang jelas.
3. **Cek dan tindak dalam satu critical section.** Untuk data di database, gunakan constraint, `UPDATE ... WHERE`, atau transaksi.
4. Jangan mengembalikan pointer/slice/map internal dari struct yang dilindungi mutex. Kembalikan salinan.

**Deadlock:**

5. Tetapkan urutan lock global (misalnya berdasarkan ID) bila perlu memegang lebih dari satu lock.
6. Selalu `defer mu.Unlock()` tepat setelah `Lock()`.
7. Jangan memegang lock saat melakukan I/O, mengirim ke channel, atau memanggil callback.
8. Mutex Go tidak reentrant: jangan memanggil method yang mengunci dari method yang sudah mengunci.

**Leak:**

9. Untuk setiap `go`, jawab: **"bagaimana goroutine ini berhenti?"** (ctx, close channel, atau pekerjaannya pasti selesai).
10. Channel hasil untuk goroutine yang mungkin ditinggalkan diberi buffer.
11. Semua I/O pakai context dengan timeout. Jangan pakai `http.DefaultClient` untuk panggilan keluar. Selalu `resp.Body.Close()`.
12. `defer ticker.Stop()` dan loop ticker selalu punya `case <-ctx.Done()`.
13. Pantau `go_goroutines`, sediakan endpoint pprof di port admin, dan tambahkan pengecekan leak di test (pola goleak atau synctest).

---

## Ringkasan

- **Data race** = akses memori bersamaan tanpa sinkronisasi, minimal satu tulis. Ditemukan oleh `-race` (TSan, vector clock) hanya jika terjadi saat dijalankan. Mahal, wajib di CI.
- **Race condition** = kebenaran bergantung pada urutan. Check-then-act adalah contoh paling umum dan **tidak** terdeteksi `-race`. Solusinya memperlebar critical section atau memindahkan atomisitas ke database.
- **Deadlock** = saling menunggu. `all goroutines are asleep` hanya muncul jika semua goroutine terblokir, jadi di server deadlock biasanya diam. Cegah dengan lock ordering, `defer Unlock`, dan tidak memegang lock saat I/O.
- **Goroutine leak** = goroutine menunggu selamanya: send tanpa receiver, receive tanpa close, generator yang ditinggalkan, ticker tanpa jalan keluar, I/O tanpa timeout.
- Deteksi leak: `runtime.NumGoroutine`, profil `goroutine` pprof (bandingkan snapshot), profil eksperimental `goroutineleak` di Go 1.26, pola goleak di test, dan `testing/synctest`.
- `concurrent map writes` adalah fatal error yang tidak bisa di-recover.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

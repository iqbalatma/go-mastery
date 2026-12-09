# panic, recover & Batas Aplikasi

Dua topik sebelumnya membahas error sebagai nilai, jalur kegagalan yang **diharapkan**. Topik ini membahas jalur yang **tidak diharapkan**: nil pointer, index di luar rentang, invariant yang rusak. Di Go, jalur ini bernama `panic`. Kamu jarang menulis `panic` sendiri, tapi kamu pasti akan menghadapinya: handler yang crash karena map nil, worker goroutine yang mematikan seluruh service jam 3 pagi, atau `recover` yang "tidak bekerja". Topik ini membahas kapan panic sah, bagaimana `defer` dan `recover` bekerja, dan di mana kamu harus memasang "jaring pengaman" di batas aplikasi.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Membedakan kapan memakai `error` dan kapan `panic`.
- **(Dasar)** Memprediksi urutan eksekusi `defer`.
- **(Dasar)** Memakai `recover` di fungsi deferred untuk mengubah panic menjadi error.
- **(Dasar)** Menjelaskan kenapa panic di goroutine bisa mematikan seluruh program.
- Menulis middleware recover HTTP yang benar, termasuk kasus `http.ErrAbortHandler`.
- Membuat pembungkus goroutine/worker yang mengubah panic menjadi error.
- Menjelaskan `runtime.Goexit`, `panic(nil)` sejak Go 1.21, dan re-panic.
- Membedakan panic dari *fatal error* yang tidak bisa di-recover (misalnya `concurrent map writes`).

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: rem darurat kereta

Error biasa itu seperti **pengumuman di stasiun**: "kereta terlambat, silakan tunggu atau pilih rute lain." Penumpang (pemanggil) memutuskan sendiri. Itu alur normal operasional.

`panic` adalah **rem darurat**. Ditarik ketika ada sesuatu yang *tidak seharusnya mungkin terjadi*: rel putus, pintu terbuka saat melaju. Kereta berhenti mendadak, dan sebelum benar-benar berhenti, petugas di setiap gerbong menjalankan prosedur darurat (itulah `defer`). Jika tidak ada yang menangani, perjalanan berakhir: **program mati**.

`recover` adalah petugas yang, saat prosedur darurat berjalan, berkata "situasi terkendali, lanjutkan dari stasiun berikutnya." Ia hanya bisa melakukannya **dari dalam prosedur darurat** (fungsi `defer`), dan hanya untuk gerbongnya sendiri (goroutine yang sama).

### Panic yang paling sering kamu temui

Kebanyakan panic tidak ditulis dengan sengaja, tapi dipicu runtime:

```go
s := []int{1, 2, 3}
i := 5
fmt.Println(s[i])
```

Output (program berhenti dengan exit code 2):

```
panic: runtime error: index out of range [5] with length 3

goroutine 1 [running]:
main.main()
	/path/ke/main.go:19 +0x684
```

Penyebab umum lain: `nil pointer dereference`, `assignment to entry in nil map`, type assertion yang gagal tanpa `, ok`, dan pembagian integer dengan nol. Semuanya adalah **bug**, bukan kondisi bisnis.

### error vs panic

| | `error` | `panic` |
|---|---|---|
| Untuk | kegagalan yang **diharapkan**: input salah, file tidak ada, DB timeout | kondisi yang **tidak seharusnya terjadi**: bug, invariant rusak |
| Siapa yang memutuskan | pemanggil | tidak ada; program mati kecuali di-`recover` |
| Contoh | `strconv.Atoi("abc")` | `s[5]` pada slice 3 elemen |

Aturan praktis: **kalau pemanggil yang wajar bisa memicu kondisi itu, kembalikan `error`.** User yang mengirim JSON rusak adalah hal wajar. Kode yang memanggil `s[-1]` adalah bug.

### defer: "jalankan ini nanti, saat fungsi selesai"

`defer` menunda pemanggilan fungsi sampai fungsi di sekitarnya selesai, baik karena `return` normal maupun karena panic. Urutannya **terbalik** (LIFO, seperti tumpukan piring):

```go
for i := range 3 {
    defer fmt.Println("defer", i)
}
fmt.Println("badan fungsi selesai")
```

Output:

```
badan fungsi selesai
defer 2
defer 1
defer 0
```

Satu detail penting: **argumen** fungsi yang di-defer dievaluasi saat baris `defer` dijalankan, bukan saat eksekusinya.

```go
x := 1
defer fmt.Println("argumen dievaluasi saat defer:", x)
defer func() { fmt.Println("closure membaca nilai akhir:", x) }()
x = 2
```

Output:

```
closure membaca nilai akhir: 2
argumen dievaluasi saat defer: 1
```

Pemakaian `defer` paling umum adalah membersihkan sumber daya tepat setelah mendapatkannya:

```go
mu.Lock()
defer mu.Unlock()

f, err := os.Open(path)
if err != nil { return err }
defer f.Close()
```

### recover: menangkap panic dari dalam defer

`recover()` mengembalikan nilai panic dan menghentikan proses panic, **asalkan dipanggil langsung di dalam fungsi deferred**. Dengan named return value, panic bisa diubah menjadi error:

```go
func bagi(a, b int) (hasil int, err error) {
    defer func() {
        if r := recover(); r != nil {
            err = fmt.Errorf("bagi %d/%d: %v", a, b, r)
        }
    }()
    return a / b, nil
}

fmt.Println(bagi(10, 0))
```

Output:

```
0 bagi 10/0: runtime error: integer divide by zero
```

Alurnya: `a / b` panic → fungsi deferred berjalan → `recover()` mengembalikan nilai panic → kita isi `err` → fungsi `bagi` selesai **secara normal** dengan `hasil = 0` dan `err` terisi.

Di luar situasi panic, `recover()` mengembalikan `nil` dan tidak melakukan apa-apa.

### Panic yang sah: pola Must

Stdlib punya fungsi `Must...` yang panic jika gagal, misalnya `regexp.MustCompile` dan `template.Must`. Dipakai untuk nilai yang ditulis programmer di kode, di inisialisasi package:

```go
var emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)
```

Jika regex itu salah tulis, program langsung crash saat start, dan itu bagus: bug ketahuan saat deploy, bukan saat request ke-10.000. Jangan pakai `MustCompile` untuk regex dari input user.

### Panic di goroutine lain tidak bisa ditangkap

```go
func main() {
    defer func() { fmt.Println("recover di main:", recover()) }()
    go func() { panic("panic di goroutine lain") }()
    time.Sleep(100 * time.Millisecond)
    fmt.Println("tidak pernah dicetak")
}
```

Output (exit code 2):

```
panic: panic di goroutine lain

goroutine 7 [running]:
main.main.func5()
	...
```

`recover` di `main` **tidak** menangkapnya. Setiap goroutine punya "prosedur darurat"-nya sendiri. Panic yang tidak di-recover **di goroutine tempat ia terjadi** mematikan seluruh proses, termasuk semua request lain yang sedang dilayani server-mu. Ini bagian terpenting dari topik ini.

### Istilah yang perlu dikenal

Istilah-istilah ini muncul di bagian Pendalaman. Cukup pahami artinya dulu.

| Istilah | Arti singkat |
|---|---|
| **panic** | Menghentikan alur normal fungsi, menjalankan semua `defer`, lalu naik ke pemanggil. Tanpa `recover`, program mati. |
| **recover** | Built-in untuk menghentikan panic. Hanya bekerja jika dipanggil langsung oleh fungsi deferred. |
| **defer** | Menunda pemanggilan fungsi sampai fungsi sekitarnya selesai (normal maupun panic). LIFO. |
| **Stack unwinding** | Proses "membongkar" tumpukan pemanggilan fungsi dari yang terdalam ke atas saat panic, sambil menjalankan `defer`. |
| **Invariant** | Kondisi yang menurut desain program **selalu** benar. Jika rusak, berarti ada bug. |
| **Named return value** | Nilai kembalian yang diberi nama (`(hasil int, err error)`), bisa diubah oleh fungsi deferred. |
| **Middleware** | Pembungkus `http.Handler` yang menjalankan logika sebelum/sesudah handler, misalnya recover, logging. |
| **Goroutine** | Unit eksekusi ringan di Go. Panic hanya bisa di-recover di goroutine tempat ia terjadi. |
| **Goexit** | `runtime.Goexit()`: menghentikan goroutine saat ini dengan menjalankan semua `defer`, tanpa panic. |
| **Fatal error** | Kegagalan runtime yang langsung mematikan proses dan **tidak bisa** di-recover, misalnya `concurrent map writes`. |
| **Exit code** | Angka yang dikembalikan proses ke OS. Panic yang tidak tertangkap menghasilkan 2. |

### Cek pemahaman

**1.** Fungsi `ParseConfig` membaca file YAML dari path yang diberikan user. Jika formatnya salah, sebaiknya `panic` atau `return error`?

<details><summary>Jawaban</summary>

`return error`. File konfigurasi yang salah format adalah kondisi yang wajar terjadi dan pemanggil bisa menanganinya (menampilkan pesan, memakai default, berhenti dengan rapi). Panic untuk bug di kode, bukan untuk input dari luar.

</details>

**2.** Apa output kode ini?

```go
defer fmt.Println("A")
defer fmt.Println("B")
fmt.Println("C")
```

<details><summary>Jawaban</summary>

```
C
B
A
```

`defer` dijalankan setelah badan fungsi selesai, dengan urutan terbalik dari pendaftarannya.

</details>

**3.** Kenapa contoh `bagi(10, 0)` di atas bisa mengembalikan error padahal baris `return a / b, nil` tidak pernah selesai?

<details><summary>Jawaban</summary>

Karena `err` adalah named return value. Fungsi deferred berjalan setelah panic, memanggil `recover()` yang menghentikan panic, lalu menulis ke `err`. Setelah itu fungsi `bagi` kembali secara normal dengan nilai named return saat itu: `hasil` masih 0 dan `err` sudah terisi.

</details>

**4.** Server HTTP-mu menjalankan `go kirimEmail(user)` di handler, dan `kirimEmail` panic karena nil pointer. Apa yang terjadi pada server?

<details><summary>Jawaban</summary>

Seluruh proses server mati, termasuk semua request lain yang sedang berjalan. Recover di middleware tidak membantu karena ia berjalan di goroutine handler, bukan di goroutine `kirimEmail`. Goroutine yang kamu buat sendiri harus punya `defer`/`recover` sendiri.

</details>

**5.** Kapan `regexp.MustCompile` boleh dipakai?

<details><summary>Jawaban</summary>

Untuk pola yang ditulis programmer di kode, biasanya di variabel level package. Jika polanya salah, program crash saat start, sehingga bug cepat ketahuan. Untuk pola dari input user atau konfigurasi runtime, pakai `regexp.Compile` yang mengembalikan error.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kapan panic sah

Go Code Review Comments merumuskannya singkat: **"Don't use panic for normal error handling."** Daftar situasi yang diterima komunitas:

1. **Invariant rusak, artinya bug.** Contoh: `switch` atas enum yang seharusnya lengkap jatuh ke `default`, atau state machine menerima transisi yang mustahil. Panic dengan pesan jelas lebih baik daripada melanjutkan dengan data korup.

   ```go
   switch s.status {
   case Draft, Published, Archived:
       ...
   default:
       panic(fmt.Sprintf("order: status tidak dikenal %d", s.status))
   }
   ```

2. **Inisialisasi yang tidak boleh gagal.** `regexp.MustCompile`, `template.Must`, `init()` yang mendaftarkan driver. Kegagalan di sini berarti kode atau build-nya salah.
3. **Startup aplikasi yang tidak bisa dilanjutkan.** Di `main`, gagal membaca config wajib atau gagal bind port. Di sini `log.Fatal`/`os.Exit(1)` dengan pesan rapi lebih umum daripada `panic`, dan keduanya sah karena belum ada request yang dilayani.
4. **Penyalahgunaan API oleh programmer**, mirip runtime: `strings.Repeat` dengan count negatif, `sync.WaitGroup` dengan counter negatif, `errors.As` dengan target bukan pointer. Pemanggil yang benar tidak akan pernah memicunya.

Yang **tidak** sah: data tidak ditemukan, validasi input, timeout jaringan, file tidak ada. Semuanya kondisi operasional yang harus jadi `error`.

### Panic internal yang tidak keluar dari package

Beberapa package stdlib memakai panic **di dalam** untuk menyederhanakan kode rekursif, lalu mengubahnya kembali menjadi error di batas API publik. `encoding/json` dan `text/template` melakukannya. Aturannya: **panic tidak boleh melintasi batas package** sebagai bagian dari kontrak. Pemanggil package-mu harus bisa mengandalkan `error`.

---

## 2. Apa yang terjadi saat panic

```
 main() ──► handler() ──► service() ──► repo()  ← panic("x") di sini
                                          │
   runtime: catat _panic{arg: "x"}        │
                                          ▼
   jalankan defer repo()     (LIFO)   ── tidak ada recover
   kembali ke service(): jalankan defer-nya ── tidak ada recover
   kembali ke handler(): jalankan defer-nya ── recover() != nil  ✔
                                          │
   panic berhenti. handler() selesai NORMAL dengan named result saat ini.
   service() dan repo() TIDAK dilanjutkan; sisa badan mereka dilewati.
```

Jika tidak ada yang memanggil `recover` sampai puncak stack goroutine, runtime mencetak nilai panic dan stack trace (default `GOTRACEBACK=single`: hanya goroutine yang panic; `GOTRACEBACK=all` untuk semua goroutine), lalu keluar dengan **exit code 2**.

Konsekuensi penting: setelah `recover`, eksekusi **tidak** kembali ke titik panic. Ia melanjutkan dari pemanggil fungsi yang berisi defer tersebut. State di antara keduanya (lock yang belum dilepas, transaksi setengah jalan) hanya aman jika setiap lapisan memakai `defer` untuk membersihkan.

### Nilai panic bisa apa saja

```go
defer func() {
    r := recover()
    err, ok := r.(runtime.Error)
    fmt.Println(ok, err)
}()
var p *struct{ X int }
fmt.Println(p.X)
```

Output:

```
true runtime error: invalid memory address or nil pointer dereference
```

Panic dari runtime adalah nilai bertipe `runtime.Error` (sebuah interface yang juga `error`). Panic dari kode biasa bisa berupa string, error, atau apa pun. Kode recover yang baik menangani semuanya:

```go
switch v := r.(type) {
case error:
    err = fmt.Errorf("panic: %w", v)
default:
    err = fmt.Errorf("panic: %v", v)
}
```

---

## 3. Aturan `recover`

### Hanya langsung di fungsi deferred

`recover` hanya menghentikan panic jika dipanggil **langsung** oleh fungsi yang di-defer, bukan oleh fungsi yang dipanggil dari sana:

```go
func helperRecover() any { return recover() }

defer func() {
    r := helperRecover()
    fmt.Println("helper recover:", r)
}()
panic("boom")
```

Output:

```
helper recover: <nil>
panic: boom

goroutine 1 [running]:
...
```

Helper mengembalikan `nil`, dan panic tetap membunuh program. Ini jebakan umum saat orang membuat utilitas `safeRecover()`. Yang benar:

```go
defer func() {
    if r := recover(); r != nil { handle(r) } // recover langsung di sini
}()
```

Atau defer fungsi helper-nya **secara langsung**, karena dengan begitu helper itu sendiri adalah fungsi deferred:

```go
func tangkap(errp *error) {
    if r := recover(); r != nil {
        *errp = fmt.Errorf("panic: %v", r)
    }
}

func kerja() (err error) {
    defer tangkap(&err) // tangkap adalah fungsi deferred, recover di dalamnya bekerja
    ...
}
```

### recover hanya untuk goroutine yang sama

Tidak ada mekanisme untuk menangkap panic goroutine lain. Ini disengaja: goroutine tidak punya "induk" di Go, jadi tidak ada stack lain yang bisa dinaiki. Setiap `go f()` yang menjalankan kode yang bisa panic, terutama kode pihak ketiga atau callback dari user, butuh `defer`/`recover` **di dalam** goroutine itu.

---

## 4. `defer` secara mendalam

### Urutan dan evaluasi

- Didaftarkan saat baris `defer` **dieksekusi** (bukan saat dideklarasikan), jadi `defer` di dalam `if` hanya terdaftar jika cabangnya dijalankan.
- Argumen dan receiver dievaluasi saat pendaftaran. Closure membaca variabel saat eksekusi.
- Eksekusi LIFO, setelah `return` mengisi named results, sehingga deferred function bisa **mengubah** nilai kembalian.

```go
func hitung() (n int) {
    defer func() { n *= 2 }()
    return 5 // n = 5, lalu defer membuatnya 10
}
```

### Biaya

Sejak Go 1.14, kebanyakan `defer` dikompilasi sebagai **open-coded defer**: compiler menyisipkan pemanggilan langsung di setiap titik keluar, tanpa alokasi. Benchmark di Go 1.26 (darwin/arm64, Apple Silicon), lock/increment/unlock:

```
BenchmarkTanpaDefer-10     2.23 ns/op
BenchmarkDenganDefer-10    3.79 ns/op
BenchmarkDeferDiLoop-10   11.98 ns/op   (satu defer di dalam loop for)
```

Selisih sekitar 1,5 ns per pemanggilan. Untuk hampir semua kode, **selalu pakai defer untuk cleanup**: kebenaran jauh lebih penting daripada 1,5 ns. Open-coding tidak berlaku jika `defer` ada di dalam loop atau fungsi punya lebih dari 8 defer. Defer seperti itu memakai jalur yang lebih lambat (baris ketiga), tapi masalah utamanya bukan kecepatan.

### Jebakan: defer di dalam loop

```go
for _, path := range paths {
    f, err := os.Open(path)
    if err != nil { return err }
    defer f.Close() // baru ditutup saat FUNGSI selesai, bukan per iterasi
    ...
}
```

Dengan 10.000 file, kamu memegang 10.000 file descriptor sekaligus dan bisa terkena `too many open files`. Perbaikannya: pindahkan isi loop ke fungsi sendiri, sehingga `defer` berjalan per iterasi.

### `os.Exit` dan `log.Fatal` melewati defer

`os.Exit(3)` langsung mengakhiri proses: **tidak ada defer yang berjalan** (sudah dicoba, `defer fmt.Println(...)` tidak mencetak apa pun, exit code 3). `log.Fatal` memanggil `os.Exit(1)`. Karena itu, panggil keduanya hanya di `main`, setelah semua cleanup penting selesai, dan jangan di dalam library.

---

## 5. Re-panic dan panic bertumpuk

Kadang kamu ingin membersihkan sesuatu saat panic, tapi **tidak** ingin menelan panic-nya. Contoh klasik: rollback transaksi.

```go
func WithTx(db *sql.DB, fn func(*sql.Tx) error) (err error) {
    tx, err := db.Begin()
    if err != nil {
        return err
    }
    defer func() {
        if p := recover(); p != nil {
            tx.Rollback()
            panic(p) // re-panic: biarkan lapisan atas (middleware) yang memutuskan
        }
        if err != nil {
            err = errors.Join(err, tx.Rollback())
            return
        }
        err = tx.Commit()
    }()
    return fn(tx)
}
```

Bagaimana tampilannya jika re-panic sampai ke puncak? Di Go 1.26:

```go
defer func() {
    r := recover()
    fmt.Println("cleanup, lalu lempar lagi")
    panic(r)
}()
panic("gagal total")
```

Output:

```
cleanup, lalu lempar lagi
panic: gagal total [recovered, repanicked]

goroutine 1 [running]:
main.main.func10()
	...
```

Penanda `[recovered, repanicked]` (Go 1.25+) memberi tahu bahwa nilai yang sama dilempar ulang, bukan panic baru. Stack trace menunjuk ke titik re-panic, jadi informasi lokasi aslinya sebagian hilang. Jika lokasi asli penting, ambil `debug.Stack()` sebelum re-panic dan log.

Jika panic **baru** terjadi saat defer berjalan (tanpa recover), keduanya dilaporkan:

```go
defer func() { panic("kedua") }()
panic("pertama")
```

Output:

```
panic: pertama
	panic: kedua
```

Alternatif tanpa recover untuk kasus transaksi: pakai flag `committed` dan `defer tx.Rollback()` tanpa syarat (`Rollback` setelah `Commit` hanya mengembalikan `sql.ErrTxDone`). Lebih sederhana dan tidak mengubah stack trace. Pola recover + re-panic tetap berguna ketika cleanup-nya harus tahu bahwa yang terjadi adalah panic.

---

## 6. `panic(nil)` sejak Go 1.21

Sebelum Go 1.21, `panic(nil)` membuat `recover()` mengembalikan `nil`, sehingga kode `if r := recover(); r != nil` mengira tidak ada panic, padahal goroutine sudah berhenti di tengah jalan. Sejak Go 1.21 (dengan `go 1.21` atau lebih baru di `go.mod`), runtime mengubahnya menjadi `*runtime.PanicNilError`:

```go
defer func() {
    r := recover()
    fmt.Printf("%v | %T\n", r, r)
    var pe *runtime.PanicNilError
    fmt.Println(errors.As(r.(error), &pe))
}()
panic(nil)
```

Output:

```
panic called with nil argument | *runtime.PanicNilError
true
```

Jika tidak di-recover, programnya mati dengan `panic: panic called with nil argument`. Perilaku lama bisa dikembalikan dengan `GODEBUG=panicnil=1`, tapi itu hanya untuk migrasi. Pelajaran untuk kode recover: `r != nil` sekarang selalu benar ketika ada panic, jadi pola standar aman.

---

## 7. Panic di goroutine, errgroup, dan worker

### Satu goroutine, seluruh proses

Dari bagian Dasar: panic yang tidak di-recover di goroutine **mana pun** mematikan proses. Di server, artinya semua koneksi putus, semua transaksi in-flight batal, dan orchestrator (Kubernetes, systemd) me-restart proses. Jika panic dipicu oleh request tertentu, penyerang bisa mengulanginya dan membuat layanan terus-menerus restart.

### errgroup tidak me-recover panic

`golang.org/x/sync/errgroup` (v0.25.0 yang dipakai kurikulum ini) **tidak** menangkap panic di `g.Go`:

```go
defer func() { fmt.Println("recover di main:", recover()) }()
var g errgroup.Group
g.Go(func() error { panic("task 2 rusak") })
fmt.Println(g.Wait())
```

Output:

```
panic: task 2 rusak

goroutine 7 [running]:
main.main.func2()
	...
golang.org/x/sync/errgroup.(*Group).Go.func1()
	...
```

Komentar di source errgroup menjelaskan alasannya: menyalurkan panic ke `Wait` menunda crash, mengubah stack trace menjadi sekadar nilai (sehingga tool crash monitoring kehilangan informasi), dan bisa menyebabkan deadlock yang menyembunyikan panic sama sekali. Keputusan yang masuk akal untuk library umum. Di aplikasi, kamu yang memutuskan apakah task tertentu boleh "gagal sebagai error".

### Mengubah panic menjadi error di worker

```go
type PanicError struct {
    Value any
    Stack []byte
}

func (e *PanicError) Error() string { return fmt.Sprintf("panic: %v", e.Value) }

func safeGo(g *errgroup.Group, f func() error) {
    g.Go(func() (err error) {
        defer func() {
            if r := recover(); r != nil {
                err = &PanicError{Value: r, Stack: debug.Stack()}
            }
        }()
        return f()
    })
}
```

Poin penting:

- `recover` berada **di dalam** goroutine yang menjalankan `f`.
- `debug.Stack()` diambil **di dalam** fungsi deferred, saat stack goroutine yang panic masih utuh. Simpan bersama error supaya log tetap punya lokasi aslinya.
- Simpan nilai aslinya (`Value`) agar bisa diperiksa. Jika nilainya `error`, sediakan `Unwrap` supaya `errors.Is` tetap bekerja.

Kapan **tidak** me-recover? Jika panic berarti state bersama (cache, map global) mungkin korup, melanjutkan bisa lebih berbahaya daripada crash. Untuk task yang terisolasi (memproses satu pesan antrean, satu request), mengubah panic menjadi error dan melanjutkan biasanya pilihan yang tepat.

---

## 8. `runtime.Goexit`

`runtime.Goexit()` menghentikan goroutine saat ini **tanpa panic**: semua `defer` tetap berjalan, tapi `recover()` di dalamnya mengembalikan `nil`.

```go
go func() {
    defer wg.Done()
    defer func() { fmt.Println("defer jalan, recover =", recover()) }()
    runtime.Goexit()
    fmt.Println("tidak dicetak")
}()
wg.Wait()
fmt.Println("main lanjut")
```

Output:

```
defer jalan, recover = <nil>
main lanjut
```

Di mana kamu bertemu Goexit? **`t.FailNow()`**, `t.Fatal`, dan `t.Skip` di package `testing` memakainya. Itu sebabnya `t.Fatal` harus dipanggil dari goroutine test, bukan dari goroutine yang kamu buat sendiri: di goroutine lain, ia hanya menghentikan goroutine itu.

Memanggil `Goexit` di goroutine `main` menjalankan defer `main`, lalu program crash karena tidak ada goroutine lain:

```
defer main
fatal error: no goroutines (main called runtime.Goexit) - deadlock!
```

### Membedakan return normal, panic, dan Goexit

Kode yang menjalankan callback (misalnya `singleflight` di `x/sync`) perlu tahu bagaimana callback berakhir. Triknya memakai dua flag:

```go
normalReturn, recovered := false, false
defer func() {
    if !normalReturn && !recovered {
        // bukan return normal dan tidak ada panic → Goexit
    }
}()
func() {
    defer func() {
        if !normalReturn {
            if r := recover(); r != nil { recovered = true; ... }
        }
    }()
    f()
    normalReturn = true
}()
```

Jika `f` return normal, `normalReturn` true. Jika panic, `recover` menangkapnya. Jika Goexit, keduanya false, dan goroutine terus berhenti setelah defer luar selesai. Soal 5 melatih pola ini.

---

## 9. Fatal error: bukan panic, tidak bisa di-recover

Beberapa kegagalan runtime terlalu berbahaya untuk dilanjutkan, sehingga runtime memanggil `fatal` alih-alih `panic`:

```go
defer func() { fmt.Println("recover:", recover()) }()
m := map[int]int{}
// 8 goroutine menulis ke m bersamaan
```

Output (exit code 2, `recover` tidak pernah tercetak):

```
fatal error: concurrent map writes

goroutine 26 [running]:
internal/runtime/maps.fatal(...)
	...
```

| Kegagalan | Jenis | Bisa di-recover? |
|---|---|---|
| index out of range, nil deref, nil map write | panic (`runtime.Error`) | ya |
| `panic(...)` dari kode | panic | ya |
| concurrent map read/write | fatal error | **tidak** |
| stack overflow (`goroutine stack exceeds 1000000000-byte limit`) | fatal error | **tidak** |
| out of memory | fatal error | **tidak** |
| semua goroutine tertidur (`all goroutines are asleep - deadlock!`) | fatal error | **tidak** |
| `os.Exit`, `log.Fatal` | keluar langsung, defer dilewati | **tidak** |

Pelajaran: middleware recover **bukan** pengganti kode yang benar. Race pada map tetap mematikan server walaupun ada recover di mana-mana. Jalankan test dengan `-race`.

---

## 10. Batas aplikasi: middleware recover HTTP

### Perilaku bawaan `net/http`

`http.Server` sudah me-recover panic di setiap koneksi. Tapi hasilnya tidak ramah:

```
2026/12/09 15:42:01 http: panic serving 127.0.0.1:57813: assignment to entry in nil map
goroutine 33 [running]:
...
client error: Get "http://127.0.0.1:57812/boom": EOF
```

Server tetap hidup, tapi klien tidak mendapat 500. Koneksinya diputus (`EOF`), dan log ditulis ke `log` standar tanpa atribut request. Load balancer dan klien melihatnya sebagai error jaringan.

`http.ErrAbortHandler` adalah nilai panic khusus: `panic(http.ErrAbortHandler)` memutus respons **tanpa** log stack trace. `httputil.ReverseProxy` memakainya saat klien atau backend memutus koneksi di tengah streaming.

### Middleware yang benar

```go
func Recover(next http.Handler, log *slog.Logger) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        defer func() {
            p := recover()
            if p == nil {
                return
            }
            if p == http.ErrAbortHandler {
                panic(p) // biarkan net/http memutus koneksi seperti seharusnya
            }
            log.ErrorContext(r.Context(), "panic di handler",
                "panic", fmt.Sprint(p),
                "method", r.Method, "path", r.URL.Path,
                "stack", string(debug.Stack()))
            http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
        }()
        next.ServeHTTP(w, r)
    })
}
```

Catatan:

- **Posisi:** pasang sebagai middleware **terluar** (setelah request ID/logging), supaya panic di middleware lain juga tertangkap.
- **Header sudah terkirim:** jika handler sudah memanggil `WriteHeader(200)` lalu panic, `http.Error` tidak bisa mengubah status (net/http mencatat "superfluous WriteHeader"). Klien menerima respons terpotong. Ini batasan protokol. Lognya tetap berguna.
- **Tidak menangkap goroutine lain:** `go kirimEmail()` di handler tetap bisa mematikan proses. Goroutine itu butuh recover sendiri.
- **Metrik:** hitung panic sebagai metrik tersendiri. Panic adalah bug, dan setiap kejadiannya layak diselidiki.

---

## 11. Checklist best practice

1. **`error` untuk kegagalan yang diharapkan, `panic` untuk bug/invariant.** Panic tidak melintasi batas API package.
2. **`Must...` hanya untuk nilai dari kode**, dipakai saat init.
3. **Cleanup selalu dengan `defer`** tepat setelah akuisisi. Biayanya ~1,5 ns.
4. **Jangan `defer` di dalam loop panjang**. Pindahkan isi loop ke fungsi.
5. **`recover` langsung di fungsi deferred**, bukan di helper yang dipanggil dari sana.
6. **Setiap goroutine yang kamu buat** dan menjalankan kode tidak tepercaya/kompleks butuh recover sendiri. errgroup tidak melakukannya.
7. **Simpan `debug.Stack()` saat recover**, sebelum stack hilang.
8. **Re-panic** jika cleanup tidak bisa memutuskan nasib panic, dan teruskan `http.ErrAbortHandler`.
9. **Middleware recover terluar** yang menulis 500, log terstruktur dengan stack, dan metrik.
10. **Recover bukan pengganti `-race`**: fatal error tidak bisa ditangkap.
11. **`os.Exit`/`log.Fatal` hanya di `main`**, karena defer dilewati.

---

## Ringkasan

- `panic` menghentikan alur normal, menjalankan `defer` secara LIFO sambil naik ke atas stack, lalu mematikan program (exit code 2) jika tidak di-recover.
- `recover` hanya bekerja jika dipanggil langsung oleh fungsi deferred, di goroutine yang sama. Dengan named results, panic bisa diubah menjadi error.
- Panic di goroutine mana pun yang tidak di-recover di goroutine itu mematikan seluruh proses. errgroup tidak me-recover. Bungkus sendiri dengan `PanicError` + `debug.Stack()`.
- `defer`: argumen dievaluasi saat pendaftaran, eksekusi LIFO, bisa mengubah named results, biayanya ~1,5 ns (open-coded) dan lebih mahal di dalam loop.
- Re-panic menampilkan `[recovered, repanicked]`. `panic(nil)` menjadi `*runtime.PanicNilError` sejak Go 1.21. `runtime.Goexit` menjalankan defer tanpa panic dan dipakai `t.FailNow`.
- Fatal error (`concurrent map writes`, stack overflow, OOM, deadlock) dan `os.Exit` tidak bisa di-recover.
- `net/http` me-recover panic tapi memutus koneksi tanpa 500. Middleware recover sendiri menulis 500, log terstruktur, dan meneruskan `http.ErrAbortHandler`.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

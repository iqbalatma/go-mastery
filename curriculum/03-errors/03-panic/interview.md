# Interview: panic, recover & Batas Aplikasi

Pertanyaan tentang panic menguji dua hal: pemahaman mekanisme (`defer`, `recover`, goroutine) dan penilaian (kapan panic sah, di mana jaring pengaman dipasang). Soal tebak output `defer` adalah favorit di interview junior–mid. Pertanyaan "service kalian pernah crash karena panic di goroutine?" adalah favorit di interview senior. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Kapan sebaiknya memakai panic, dan kapan error?

<details><summary>Lihat jawaban</summary>

`error` untuk kegagalan yang **diharapkan** dan bisa ditangani pemanggil: input salah, data tidak ada, timeout. `panic` untuk kondisi yang menandakan **bug**: invariant rusak, state mustahil, penyalahgunaan API oleh programmer (`strings.Repeat` dengan count negatif), dan inisialisasi yang tidak boleh gagal (`regexp.MustCompile` untuk pola literal).

Poin senior: panic tidak boleh melintasi batas API package. Jika package memakai panic secara internal (seperti `encoding/json`), ia harus mengubahnya kembali menjadi error sebelum keluar.

</details>

### Jelaskan apa yang terjadi saat panic, langkah demi langkah.

<details><summary>Lihat jawaban</summary>

1. Eksekusi fungsi saat ini berhenti di titik panic.
2. Fungsi-fungsi deferred milik fungsi itu dijalankan, LIFO.
3. Fungsi itu kembali ke pemanggilnya, yang juga langsung menjalankan defer-nya, dan seterusnya ke atas stack goroutine.
4. Jika salah satu fungsi deferred memanggil `recover()` secara langsung, panic berhenti, dan fungsi yang memiliki defer tersebut kembali **normal** ke pemanggilnya dengan named results saat itu.
5. Jika sampai puncak stack goroutine tidak ada recover, runtime mencetak nilai panic dan stack trace lalu keluar dengan exit code 2. Seluruh proses mati, bukan hanya goroutine itu.

</details>

### Kenapa `recover()` di fungsi helper tidak bekerja?

<details><summary>Lihat jawaban</summary>

Spesifikasi Go: `recover` hanya menghentikan panic jika dipanggil **langsung** oleh fungsi deferred. Jika fungsi deferred memanggil `helper()` dan `helper` yang memanggil `recover()`, hasilnya `nil` dan panic terus berjalan. Solusinya: panggil `recover()` langsung di closure deferred, atau defer helper-nya secara langsung (`defer tangkap(&err)`), karena dengan begitu helper itulah fungsi deferred-nya.

</details>

### Bisakah panic di satu goroutine di-recover dari goroutine lain?

<details><summary>Lihat jawaban</summary>

Tidak. `recover` hanya bekerja untuk panic di goroutine yang sama. Goroutine tidak punya hubungan induk-anak di Go, jadi tidak ada stack lain yang bisa "dinaiki". Panic yang tidak di-recover di goroutine mana pun mematikan seluruh proses.

Implikasinya: setiap `go func()` yang menjalankan kode berisiko (callback user, library pihak ketiga, pemrosesan pesan) butuh `defer`/`recover` di dalam goroutine itu sendiri. Middleware recover HTTP tidak melindungi goroutine yang dibuat handler. `errgroup` juga tidak me-recover, dengan alasan yang dijelaskan di source-nya: menunda crash, kehilangan stack trace, dan risiko deadlock.

</details>

### Apa yang dilakukan `net/http` jika handler panic? Kenapa tetap perlu middleware recover?

<details><summary>Lihat jawaban</summary>

`http.Server` me-recover panic per koneksi, mencetak `http: panic serving <addr>: ...` beserta stack ke logger server, lalu **memutus koneksi**. Klien tidak menerima 500, melainkan error jaringan (EOF). Proses tetap hidup.

Middleware sendiri tetap diperlukan untuk: (1) mengirim 500 yang proper, (2) log terstruktur dengan request ID, path, user, (3) metrik panic. Middleware harus meneruskan `http.ErrAbortHandler` (panic ulang) karena itu sinyal sengaja untuk membatalkan respons, misalnya dari `httputil.ReverseProxy`.

</details>

### Apa yang berubah dengan `panic(nil)` di Go 1.21?

<details><summary>Lihat jawaban</summary>

Sebelumnya, `recover()` mengembalikan `nil` untuk `panic(nil)`, sehingga kode `if r := recover(); r != nil` tidak bisa membedakan "tidak panic" dari "panic dengan nil". Goroutine diam-diam berhenti di tengah jalan. Sejak Go 1.21 (untuk modul dengan `go 1.21`+), runtime mengubahnya menjadi `*runtime.PanicNilError` dengan pesan `panic called with nil argument`. Perilaku lama bisa dikembalikan sementara dengan `GODEBUG=panicnil=1`.

</details>

### Apa itu `runtime.Goexit` dan di mana kamu menemuinya?

<details><summary>Lihat jawaban</summary>

`Goexit` menghentikan goroutine saat ini setelah menjalankan semua defer-nya, tanpa panic. `recover()` di dalam defer mengembalikan `nil`. Di kode sehari-hari kamu menemuinya lewat `t.FailNow()`, `t.Fatal`, dan `t.Skip`. Karena itu `t.Fatal` dari goroutine selain goroutine test hanya menghentikan goroutine tersebut, bukan test-nya.

Kode yang menjalankan callback dan perlu membedakan return normal, panic, dan Goexit (misalnya `singleflight`) memakai dua flag: `normalReturn` yang diset setelah callback kembali, dan `recovered` yang diset di defer. Jika keduanya false saat defer terluar berjalan, itu Goexit.

</details>

### Apa beda panic dengan fatal error? Beri contoh.

<details><summary>Lihat jawaban</summary>

Panic bisa di-recover. Fatal error langsung mematikan proses tanpa menjalankan defer atau recover apa pun, karena runtime menilai state sudah tidak bisa dipercaya. Contoh: `concurrent map writes` / `concurrent map read and map write`, stack overflow (`goroutine stack exceeds 1000000000-byte limit`), out of memory, dan `all goroutines are asleep - deadlock!`. `os.Exit` dan `log.Fatal` juga melewati semua defer.

Pelajaran: recover middleware bukan pengganti kode yang benar. Race pada map tetap mematikan server, jadi jalankan test dengan `-race`.

</details>

### Berapa biaya `defer`? Apakah masih perlu dihindari di hot path?

<details><summary>Lihat jawaban</summary>

Sejak Go 1.14, kebanyakan `defer` di-*open-code*: compiler menyisipkan pemanggilan langsung di setiap titik return, tanpa alokasi. Biayanya sekitar 1–2 ns. Pengukuran Go 1.26 di Apple Silicon: lock/unlock tanpa defer 2,2 ns, dengan defer 3,8 ns. Defer di dalam loop atau fungsi dengan lebih dari 8 defer tidak di-open-code dan lebih mahal (~12 ns pada pengukuran yang sama).

Jawaban senior: pakai `defer` untuk cleanup secara default. Kebenaran saat panic atau early return jauh lebih berharga daripada 1–2 ns. Optimasi hanya jika profiler menunjukkannya. Masalah nyata `defer` di loop biasanya bukan kecepatan, melainkan sumber daya yang baru dilepas saat fungsi selesai.

</details>

---

## Tebak Output

### Soal 1

```go
x := 1
defer fmt.Println("A:", x)
defer func() { fmt.Println("B:", x) }()
x = 2
```

<details><summary>Lihat jawaban</summary>

```
B: 2
A: 1
```

LIFO, jadi B dulu. Argumen `fmt.Println("A:", x)` dievaluasi saat baris `defer` dijalankan (x masih 1), sedangkan closure B membaca `x` saat dieksekusi (sudah 2).

</details>

### Soal 2

```go
func hitung() (n int) {
    defer func() { n *= 2 }()
    return 5
}
fmt.Println(hitung())
```

<details><summary>Lihat jawaban</summary>

```
10
```

`return 5` mengisi named result `n = 5`, lalu defer berjalan dan mengubahnya menjadi 10 sebelum fungsi benar-benar kembali.

</details>

### Soal 3

```go
func g() error {
    var err error
    defer func() {
        if r := recover(); r != nil {
            err = fmt.Errorf("panic: %v", r)
        }
    }()
    panic("y")
    return err
}
fmt.Println(g())
```

<details><summary>Lihat jawaban</summary>

```
<nil>
```

Panic berhasil di-recover, tapi `err` adalah variabel lokal, **bukan** named result. Saat `g` kembali setelah recover, nilai kembaliannya adalah zero value tipe hasil, yaitu `nil`. Perubahan ke `err` tidak pernah sampai ke pemanggil. Perbaikan: `func g() (err error)`. Ini bug yang sering lolos code review karena kodenya "terlihat benar".

</details>

### Soal 4

```go
for i := 0; i < 3; i++ {
    defer func() { fmt.Print(i) }()
}
```

<details><summary>Lihat jawaban</summary>

```
210
```

Sejak Go 1.22 setiap iterasi `for` punya variabel `i` sendiri, sehingga setiap closure menangkap nilai berbeda. Eksekusi LIFO menghasilkan 2, 1, 0. Di Go sebelum 1.22 (atau modul dengan `go` < 1.22), semua closure berbagi satu `i` dan outputnya `333`.

</details>

### Soal 5

```go
func helperRecover() any { return recover() }

func main() {
    defer func() {
        fmt.Println("helper recover:", helperRecover())
    }()
    panic("boom")
}
```

<details><summary>Lihat jawaban</summary>

```
helper recover: <nil>
panic: boom

goroutine 1 [running]:
...
```

Exit code 2. `recover` dipanggil oleh `helperRecover`, bukan langsung oleh fungsi deferred, jadi tidak menghentikan panic.

</details>

### Soal 6

```go
func main() {
    defer func() { fmt.Println("recover di main:", recover()) }()
    go func() { panic("panic di goroutine lain") }()
    time.Sleep(100 * time.Millisecond)
}
```

<details><summary>Lihat jawaban</summary>

```
panic: panic di goroutine lain

goroutine 7 [running]:
...
```

Baris "recover di main" tidak pernah tercetak. Proses mati dengan exit code 2 karena panic tidak di-recover di goroutine tempat ia terjadi. Defer di `main` bahkan tidak dijalankan.

</details>

---

## Live Coding

### Tulis `SafeGo` untuk worker pool: jalankan fungsi di goroutine, ubah panic menjadi error yang dikirim ke channel, sertakan stack trace

<details><summary>Lihat jawaban</summary>

```go
type PanicError struct {
    Value any
    Stack []byte
}

func (e *PanicError) Error() string { return fmt.Sprintf("panic: %v", e.Value) }
func (e *PanicError) Unwrap() error {
    err, _ := e.Value.(error)
    return err
}

func SafeGo(errc chan<- error, f func() error) {
    go func() {
        var err error
        defer func() {
            if r := recover(); r != nil {
                err = &PanicError{Value: r, Stack: debug.Stack()}
            }
            errc <- err
        }()
        err = f()
    }()
}
```

Yang dicari interviewer:

- `recover` **di dalam** goroutine baru, langsung di fungsi deferred.
- `debug.Stack()` diambil saat recover, sebelum stack hilang.
- Pengiriman ke channel ada di defer, sehingga terjadi baik saat sukses, error, maupun panic. Penerima tidak menunggu selamanya.
- Nilai asli disimpan dan `Unwrap` disediakan, sehingga `errors.Is` tetap bekerja untuk panic berisi error.
- Bonus: menyebut bahwa ini tidak menangkap fatal error (race map) dan tidak cocok jika panic berarti state global korup.

</details>

### Tulis middleware recover HTTP dan jelaskan keterbatasannya

<details><summary>Lihat jawaban</summary>

```go
func Recover(log *slog.Logger) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            defer func() {
                p := recover()
                if p == nil {
                    return
                }
                if p == http.ErrAbortHandler {
                    panic(p)
                }
                log.ErrorContext(r.Context(), "panic",
                    "panic", fmt.Sprint(p), "path", r.URL.Path,
                    "stack", string(debug.Stack()))
                http.Error(w, http.StatusText(500), 500)
            }()
            next.ServeHTTP(w, r)
        })
    }
}
```

Keterbatasan yang harus disebut:

1. Tidak menangkap panic di goroutine yang dibuat handler.
2. Tidak menangkap fatal error (`concurrent map writes`).
3. Jika handler sudah menulis header/body sebelum panic, status 500 tidak bisa dikirim. Klien menerima respons terpotong.
4. Harus dipasang sebagai middleware terluar agar menangkap panic dari middleware lain.
5. Me-recover tidak memperbaiki state: jika panic terjadi saat memegang lock tanpa `defer Unlock()`, lock tetap terkunci dan request berikutnya deadlock.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Penilaian yang matang.** "Panic untuk bug, error untuk kondisi operasional" diucapkan dengan contoh konkret, bukan hafalan.
- **Paham batas goroutine.** Ini pembeda terbesar antara kandidat yang pernah mengoperasikan service Go di production dan yang belum. Ceritakan pengalaman (atau skenario) goroutine background yang mematikan server.
- **Detail mekanisme yang tepat:** named results dan recover, evaluasi argumen defer, recover harus langsung di fungsi deferred.

**Red flag yang harus dihindari:**

- "Saya pakai panic/recover seperti try/catch untuk validasi."
- "Middleware recover sudah melindungi semuanya."
- Tidak tahu bahwa `log.Fatal`/`os.Exit` melewati defer.
- Menelan panic tanpa log dan tanpa stack trace (`defer func() { recover() }()`). Bug jadi tidak terlihat.
- Mengira `defer` mahal dan menghindarinya di semua tempat.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari prinsip: "Panic untuk bug, dan di production bug itu harus terlihat (log + stack + metrik) tanpa mematikan semua request lain."
2. Jelaskan mekanisme: unwinding, defer LIFO, recover langsung di defer, named results.
3. Tunjukkan batasnya: per goroutine, fatal error, header sudah terkirim.
4. Tutup dengan praktik: middleware terluar, `SafeGo` untuk worker, `-race` di CI.

**Pertanyaan balik yang bagus:** "Bagaimana tim kalian memantau panic di production, apakah dihitung sebagai metrik terpisah dan memicu alert?" Ini menunjukkan kamu melihat panic sebagai sinyal bug yang harus ditindaklanjuti, bukan sekadar sesuatu yang di-recover lalu dilupakan.

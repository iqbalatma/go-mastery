# Interview: Race Condition, Deadlock & Goroutine Leak

Topik ini adalah tempat interviewer memisahkan "bisa menulis goroutine" dari "pernah memelihara layanan concurrent di production". Pertanyaan biasanya dimulai dari definisi, lalu masuk ke debugging: *"Memori service naik terus setiap hari, bagaimana kamu mencarinya?"* Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda data race dan race condition?

<details><summary>Lihat jawaban</summary>

**Data race**: dua goroutine mengakses lokasi memori yang sama, minimal satu menulis, tanpa relasi happens-before (tanpa sinkronisasi). Ini bug level memori dan perilakunya tidak terdefinisi.

**Race condition**: kebenaran program bergantung pada urutan eksekusi. Bisa terjadi tanpa data race, misalnya check-then-act di mana cek dan tindakan masing-masing dikunci tapi tidak dalam satu critical section. Race detector menemukan data race, **tidak** menemukan race condition logika.

Poin plus: beri contoh nyata, misalnya oversell stok atau registrasi email ganda, dan sebutkan bahwa solusinya sering di database (unique constraint, `UPDATE ... WHERE saldo >= n`).

</details>

### Bagaimana race detector Go bekerja, dan apa batasannya?

<details><summary>Lihat jawaban</summary>

Berbasis ThreadSanitizer. Compiler menyisipkan instrumentasi di setiap akses memori. Setiap goroutine punya vector clock yang diperbarui oleh operasi sinkronisasi (mutex, channel, WaitGroup, atomic). Untuk setiap lokasi memori, shadow memory menyimpan akses terakhir. Jika dua akses tidak terurut oleh happens-before dan salah satunya tulis, itu race.

Batasan: hanya mendeteksi race pada kode yang **dijalankan** dan pada interleaving yang benar-benar terjadi. Tidak mendeteksi race condition logika. Overhead memori 5–10× dan CPU 2–20×. Praktis tidak ada false positive.

</details>

### Kenapa check-then-act dengan method yang masing-masing memakai mutex tetap salah?

<details><summary>Lihat jawaban</summary>

Karena lock dilepas di antara cek dan tindakan. Goroutine lain bisa masuk di celah itu dan mengubah kondisi yang baru saja dicek. Setiap akses memori tersinkronisasi (tidak ada data race), tapi operasi gabungannya tidak atomik. Perbaikan: buat satu method yang mengunci sekali untuk cek + tindakan (`Ambil(n) bool`), atau pindahkan ke operasi atomik seperti `CompareAndSwap` atau query SQL kondisional.

</details>

### Sebutkan empat syarat deadlock dan cara paling praktis mencegahnya.

<details><summary>Lihat jawaban</summary>

Syarat Coffman: mutual exclusion, hold and wait, no preemption, circular wait. Cara paling praktis: hilangkan **circular wait** dengan urutan lock global (misalnya selalu kunci akun dengan ID lebih kecil dulu). Alternatif: hindari hold-and-wait dengan tidak memegang lebih dari satu lock, atau memakai `TryLock` dengan backoff (jarang idiomatik di Go). Di database: update baris dengan urutan konsisten.

</details>

### Kapan runtime mencetak "all goroutines are asleep - deadlock!", dan kenapa jarang terlihat di server?

<details><summary>Lihat jawaban</summary>

Saat **semua** goroutine terblokir pada operasi yang tidak bisa dibangunkan tanpa goroutine lain (channel, mutex, WaitGroup, select tanpa case siap). Di server, selalu ada goroutine yang hidup (accept loop, network poller, timer), sehingga runtime tidak bisa menyimpulkan deadlock. Bagian yang deadlock hanya diam. Untuk mendiagnosisnya: profil goroutine (`/debug/pprof/goroutine?debug=2`) atau SIGQUIT untuk dump stack, lalu cari goroutine yang lama menunggu `sync.Mutex.Lock` atau `chan send`.

</details>

### Apa itu goroutine leak, dan apa penyebab paling umum?

<details><summary>Lihat jawaban</summary>

Goroutine yang tidak pernah selesai, biasanya terblokir selamanya. Ia menahan stack-nya dan semua objek yang direferensikan. Penyebab umum:

1. Kirim ke channel tanpa buffer setelah penerima pergi (misalnya penerima kembali karena timeout).
2. `range` pada channel yang tidak pernah ditutup.
3. Generator yang ditinggalkan konsumen tanpa ctx.
4. Loop ticker/`for {}` tanpa kondisi keluar.
5. I/O tanpa timeout (`http.DefaultClient`, `Query` tanpa ctx), atau `resp.Body` tidak ditutup.
6. Lock yang tidak dilepas sehingga goroutine lain antre selamanya.

</details>

### Memori service naik terus selama beberapa hari. Bagaimana kamu menginvestigasinya?

<details><summary>Lihat jawaban</summary>

1. Lihat metrik `go_goroutines`. Jika ikut naik terus, kemungkinan besar goroutine leak.
2. Ambil profil goroutine dua kali berselang beberapa menit (`/debug/pprof/goroutine?debug=1`) dan bandingkan. Stack yang jumlahnya terus naik adalah tersangka. `debug=2` menunjukkan apa yang ditunggu dan berapa lama.
3. Jika goroutine stabil, ambil profil heap (`/debug/pprof/heap`, `inuse_space`) dan bandingkan dengan `-base` untuk melihat alokasi yang tumbuh: cache tanpa batas, sub-slice yang menahan buffer besar, map yang tidak pernah dihapus.
4. Setelah ketemu, tambahkan test regresi dengan pengecekan leak (pola goleak atau synctest).

Poin plus: menyebut profil eksperimental `goroutineleak` di Go 1.26 yang memakai GC untuk menemukan goroutine terblokir pada objek sinkronisasi yang tidak terjangkau.

</details>

### Bagaimana mendeteksi goroutine leak di test?

<details><summary>Lihat jawaban</summary>

- Bandingkan `runtime.NumGoroutine()` sebelum dan sesudah, dengan **polling** sampai batas waktu (goroutine butuh waktu untuk keluar). Ini rapuh jika test berjalan paralel.
- `go.uber.org/goleak`: membandingkan stack goroutine, bukan sekadar jumlah, dan punya daftar abaikan. `goleak.VerifyTestMain(m)` memeriksa seluruh paket.
- `testing/synctest` (Go 1.25+): jika fungsi test selesai sementara goroutine di gelembung masih terblokir, test gagal dengan `blocked goroutines remain`. Bonus jam palsu untuk kode berbasis waktu.

</details>

### Kenapa `http.Get` di handler bisa membuat server kehabisan sumber daya?

<details><summary>Lihat jawaban</summary>

`http.Get` memakai `http.DefaultClient` yang `Timeout`-nya 0 (tanpa batas), dan tidak memakai ctx request masuk. Jika server tujuan lambat atau menggantung, goroutine handler dan koneksinya tertahan selamanya, dan pembatalan dari client asli tidak diteruskan. Di bawah beban, ini menghabiskan goroutine, memori, dan file descriptor. Perbaikan: client dengan `Timeout`, `http.NewRequestWithContext` dengan ctx turunan request + `WithTimeout`, dan selalu `defer resp.Body.Close()` (body yang tidak ditutup juga menahan koneksi dan goroutine transport).

</details>

### Apakah ticker yang tidak di-Stop masih leak di Go modern?

<details><summary>Lihat jawaban</summary>

Sejak Go 1.23, timer dan ticker yang tidak direferensikan lagi bisa di-GC walau `Stop` tidak dipanggil, dan `time.After` di dalam loop tidak lagi menumpuk timer sampai berbunyi. Tapi masalah yang lebih sering adalah **goroutine** yang melakukan `for range ticker.C` tanpa jalan keluar: goroutine itu tetap bocor dan menahan ticker-nya tetap terjangkau. Jawaban yang baik: "tetap `defer t.Stop()` dan selalu sediakan `case <-ctx.Done()`."

</details>

---

## Tebak Output

### Soal 1

```go
var mu sync.Mutex
mu.Lock()
fmt.Println("lock pertama")
mu.Lock()
fmt.Println("lock kedua")
```

<details><summary>Lihat jawaban</summary>

```
lock pertama
fatal error: all goroutines are asleep - deadlock!

goroutine 1 [sync.Mutex.Lock]:
...
```

`sync.Mutex` tidak reentrant. Goroutine yang sama mengunci dua kali akan menunggu dirinya sendiri. Di kode nyata bentuknya: method `A()` yang mengunci memanggil method `B()` yang juga mengunci mutex yang sama.

</details>

### Soal 2

```go
ch := make(chan int, 2)
ch <- 1
ch <- 2
for v := range ch {
    fmt.Println(v)
}
fmt.Println("selesai")
```

<details><summary>Lihat jawaban</summary>

```
1
2
fatal error: all goroutines are asleep - deadlock!
```

`range` pada channel berhenti hanya saat channel **ditutup**. Setelah dua nilai habis, ia menunggu nilai ketiga selamanya. "selesai" tidak pernah tercetak. Perbaikan: `close(ch)` setelah mengirim. Di dalam server, kode yang sama tidak crash: ia menjadi goroutine leak.

</details>

### Soal 3

```go
func tanya(buf int) {
    ch := make(chan int, buf)
    for i := range 3 {
        go func() { ch <- i }()
    }
    <-ch
}

func main() {
    for range 10 {
        tanya(0)
    }
    time.Sleep(50 * time.Millisecond)
    fmt.Println(runtime.NumGoroutine())
    for range 10 {
        tanya(3)
    }
    time.Sleep(50 * time.Millisecond)
    fmt.Println(runtime.NumGoroutine())
}
```

<details><summary>Lihat jawaban</summary>

```
21
21
```

Dengan `buf = 0`, setiap pemanggilan meninggalkan 2 goroutine yang macet di send: 10 × 2 + main = 21. Dengan `buf = 3`, semua pengirim bisa menaruh nilainya di buffer lalu selesai, jadi tidak ada tambahan. Angkanya tetap 21 karena 20 goroutine dari tahap pertama **tidak pernah** sembuh: leak bersifat permanen.

</details>

### Soal 4

```go
var wg sync.WaitGroup
for i := range 3 {
    go func() {
        wg.Add(1)
        defer wg.Done()
        time.Sleep(10 * time.Millisecond)
        fmt.Println("kerja", i)
    }()
}
wg.Wait()
fmt.Println("selesai")
```

<details><summary>Lihat jawaban</summary>

Hampir selalu hanya:

```
selesai
```

`wg.Add(1)` dipanggil **di dalam** goroutine, sehingga `wg.Wait()` di main bisa berjalan saat counter masih 0 dan langsung kembali. Program keluar sebelum goroutine bekerja. Ini race antara `Add` dan `Wait`. `go vet` di Go 1.25+ menangkapnya: `WaitGroup.Add called from inside new goroutine`. Perbaikan: `wg.Add(1)` sebelum `go`, atau `wg.Go(func() { ... })`.

</details>

### Soal 5

```go
counter := 0
var wg sync.WaitGroup
for range 1000 {
    wg.Add(1)
    go func() { defer wg.Done(); counter++ }()
}
wg.Wait()
fmt.Println(counter)
```

Apa outputnya, dan apa yang terjadi jika dijalankan dengan `-race`?

<details><summary>Lihat jawaban</summary>

Angka **≤ 1000** yang berubah-ubah (dalam percobaan: 974, lalu 890). `counter++` adalah baca-ubah-tulis yang tidak atomik. Dengan `-race`, program mencetak `WARNING: DATA RACE` beserta lokasi baca dan tulis, lalu di akhir `Found N data race(s)` dan keluar dengan `exit status 66`.

</details>

---

## Live Coding

### Perbaiki fungsi ini agar tidak bocor dan menghormati timeout.

```go
func Cari(q string) Hasil {
    ch := make(chan Hasil)
    go func() { ch <- mesinA(q) }()
    go func() { ch <- mesinB(q) }()
    return <-ch
}
```

<details><summary>Lihat jawaban</summary>

```go
func Cari(ctx context.Context, q string) (Hasil, error) {
    ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
    defer cancel() // membatalkan mesin yang kalah

    ch := make(chan Hasil, 2) // pengirim yang kalah tidak macet
    go func() { ch <- mesinA(ctx, q) }()
    go func() { ch <- mesinB(ctx, q) }()

    select {
    case h := <-ch:
        return h, nil
    case <-ctx.Done():
        return Hasil{}, ctx.Err()
    }
}
```

Yang dicari interviewer:

- Menemukan leak: pengirim kedua macet di channel tanpa buffer.
- Buffer sebanyak pengirim.
- Menambahkan ctx + timeout, dan meneruskan ctx ke mesin pencari supaya yang kalah berhenti bekerja (bukan hanya berhenti dibaca).
- Menyebut trade-off: mesin yang kalah masih bisa berjalan sebentar setelah fungsi kembali. Kalau itu tidak boleh, tunggu dengan WaitGroup sebelum kembali (structured concurrency).

</details>

### Tulis Transfer antar akun yang aman dari race dan deadlock.

<details><summary>Lihat jawaban</summary>

```go
func Transfer(dari, ke *Akun, n int) error {
    if n <= 0 || dari == ke {
        return ErrTransferTidakValid
    }
    a, b := dari, ke
    if b.ID < a.ID {
        a, b = b, a
    }
    a.mu.Lock()
    defer a.mu.Unlock()
    b.mu.Lock()
    defer b.mu.Unlock()
    if dari.saldo < n {
        return ErrSaldoKurang
    }
    dari.saldo -= n
    ke.saldo += n
    return nil
}
```

Diskusi lanjutan yang bagus:

- Kenapa `dari == ke` harus ditolak: mutex tidak reentrant, jadi `Lock` kedua deadlock.
- Kenapa cek saldo di **dalam** lock: check-then-act.
- Di sistem nyata, saldo ada di database. Versi SQL: `UPDATE akun SET saldo = saldo - $1 WHERE id = $2 AND saldo >= $1`, cek rows affected, dalam transaksi yang meng-update baris dengan urutan ID konsisten.
- Bagaimana mengujinya: ratusan transfer dua arah bersamaan dengan `-race` dan timeout, lalu periksa total saldo tetap.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Pengalaman debugging, bukan definisi.** Ceritakan alat yang kamu pakai: `-race` di CI, profil goroutine pprof, metrik `go_goroutines`, SIGQUIT dump. Kalimat seperti "saya bandingkan dua snapshot goroutine profile dan menemukan 40 ribu goroutine macet di `chan send` pada fungsi X" sangat meyakinkan.
- **Membedakan memori dan logika.** Kandidat senior tahu bahwa `-race` yang bersih tidak berarti bebas race condition.
- **Berpikir tentang jalan keluar.** Setiap goroutine yang kamu tulis di live coding sebaiknya langsung disertai penjelasan bagaimana ia berhenti.

**Red flag yang harus dihindari:**

- "Saya tambahkan `time.Sleep` supaya goroutine sempat selesai."
- "Race-nya benign, hasilnya tetap benar kok." (Di Go, tidak ada data race yang benign. Lihat topik Memory Model.)
- Menganggap `sync.Mutex` reentrant.
- Memakai `http.Get` atau `db.Query` tanpa context di kode server.
- Menjawab leak dengan "restart saja service-nya secara berkala".

**Cara menjelaskan dengan meyakinkan:**

1. Klasifikasikan dulu: "Ini data race / race condition / deadlock / leak."
2. Jelaskan mekanismenya dengan diagram dua goroutine dan urutan langkahnya.
3. Sebutkan cara membuktikannya: test dengan `-race`, profil goroutine, synctest.
4. Beri perbaikan, lalu cara mencegah regresi (test leak, lint `go vet`, alert metrik).

**Pertanyaan balik yang bagus:** "Apakah test kalian dijalankan dengan `-race` di CI, dan apakah ada alert untuk jumlah goroutine?" Ini menunjukkan kamu memikirkan pencegahan di level tim, bukan hanya perbaikan satu bug.

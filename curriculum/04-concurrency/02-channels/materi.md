# Channel: Semantik, Buffer & select

"Don't communicate by sharing memory; share memory by communicating." Kalimat ini sering dikutip, tapi channel juga sumber bug concurrency paling umum di Go: goroutine yang terblok selamanya, `panic: send on closed channel` di production, timeout yang tidak pernah terpicu, dan memori yang membengkak karena `time.After` di dalam loop. Topik ini membahas apa yang *sebenarnya* dijanjikan oleh channel, dan aturan yang harus kamu pegang supaya kode channel-mu benar.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Mengirim dan menerima lewat channel, dan tahu kapan operasi itu memblok.
- **(Dasar)** Memakai `close` dan `for range` untuk memberi tahu "data sudah habis".
- **(Dasar)** Memakai `select` untuk timeout dan operasi non-blocking.
- Menjelaskan beda unbuffered (sinkronisasi) dan buffered (antrian), dan memilih ukuran buffer dengan alasan.
- Menjelaskan struktur `hchan` dan apa yang terjadi saat goroutine terblok di channel.
- Menghafal tabel perilaku channel nil, terbuka, dan tertutup, termasuk operasi mana yang panic.
- Memakai channel nil di `select` untuk menonaktifkan case, dan memahami fairness `select`.
- Menerapkan aturan "siapa yang menutup channel" pada pola dengan banyak pengirim.
- Menghindari jebakan timer: `time.After` di loop, dan perubahan timer di Go 1.23.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: pipa dan loket

Channel adalah **pipa** yang menghubungkan goroutine. Satu goroutine memasukkan barang di satu ujung, goroutine lain mengambilnya di ujung lain. Barangnya bertipe tetap: `chan int` hanya mengalirkan `int`.

Ada dua jenis pipa:

- **Unbuffered** (tanpa buffer): seperti **serah terima tangan ke tangan**. Pengirim harus menunggu sampai penerima benar-benar mengulurkan tangan, dan sebaliknya. Keduanya "bertemu" di titik yang sama.
- **Buffered** (dengan buffer): seperti **loket dengan rak** berkapasitas N. Pengirim cukup menaruh barang di rak dan pergi, selama rak belum penuh. Penerima mengambil dari rak kapan saja selama rak tidak kosong.

### Membuat, mengirim, menerima

```go
ch := make(chan string) // unbuffered

go func() {
    time.Sleep(50 * time.Millisecond)
    ch <- "data siap" // kirim: tanda panah MASUK ke ch
}()

fmt.Println("menunggu...")
fmt.Println(<-ch) // terima: panah KELUAR dari ch, memblok sampai ada data
```

Output:

```
menunggu...
data siap
```

`<-ch` memblok `main` sampai goroutine lain mengirim. Inilah cara paling sederhana untuk **menunggu hasil** dari goroutine, tanpa `time.Sleep` dan tanpa `WaitGroup`.

### Deadlock: semua menunggu, tidak ada yang bergerak

```go
func main() {
    ch := make(chan int)
    ch <- 1 // menunggu penerima... yang tidak pernah ada
}
```

Output:

```
fatal error: all goroutines are asleep - deadlock!

goroutine 1 [chan send]:
```

Pengiriman ke channel unbuffered menunggu penerima. Karena tidak ada goroutine lain sama sekali, runtime mendeteksi bahwa program tidak mungkin maju dan menghentikannya. Deteksi ini hanya bekerja jika **semua** goroutine terblok. Di server sungguhan yang punya goroutine lain (HTTP listener, dll.), goroutine yang macet tidak terdeteksi. Ia hanya diam di sana selamanya: itulah **goroutine leak**.

### Buffered channel: antrian

```go
ch := make(chan string, 3) // kapasitas 3
ch <- "a"
ch <- "b"
fmt.Println(len(ch), cap(ch)) // isi saat ini, kapasitas
```

Output:

```
2 3
```

Dua pengiriman tadi tidak memblok karena masih ada ruang. Pengiriman keempat (saat buffer berisi 3) akan memblok sampai ada yang mengambil. Penerimaan dari buffer kosong juga memblok.

### close: "tidak ada data lagi"

Pengirim bisa **menutup** channel untuk memberi tahu penerima bahwa tidak akan ada data lagi:

```go
ch := make(chan string, 3)
ch <- "a"
ch <- "b"
close(ch)

v, ok := <-ch
fmt.Println(v, ok)
v, ok = <-ch
fmt.Println(v, ok)
v, ok = <-ch
fmt.Printf("%q %v\n", v, ok)
```

Output:

```
a true
b true
"" false
```

Perhatikan:

- Data yang **sudah ada di buffer tetap bisa dibaca** setelah `close`.
- Setelah buffer habis, membaca dari channel tertutup **langsung berhasil** dengan zero value dan `ok == false`. Tidak memblok, tidak panic.
- Bentuk `v, ok := <-ch` (comma ok) adalah cara membedakan "nilai 0 yang dikirim" dengan "channel sudah tertutup".

### for range: baca sampai tertutup

```go
for v := range ch {
    fmt.Println(v)
}
fmt.Println("selesai") // dicapai setelah ch ditutup DAN kosong
```

`for range` pada channel terus membaca sampai channel ditutup. Kalau channel **tidak pernah ditutup**, loop ini menunggu selamanya. Itu sebabnya pengirim yang selesai mengirim harus `close`.

### Dua aturan close yang wajib dihafal

```go
ch := make(chan int, 1)
close(ch)
ch <- 1       // panic: send on closed channel
close(ch)     // panic: close of closed channel
```

Jadi: **yang menutup channel adalah pengirim**, bukan penerima, dan **hanya sekali**. Penerima tidak pernah perlu menutup channel.

### select: menunggu beberapa channel sekaligus

`select` mirip `switch`, tapi setiap `case` adalah operasi channel. `select` menunggu sampai **salah satu** case bisa jalan:

```go
hasil := make(chan string, 1)
go func() {
    time.Sleep(200 * time.Millisecond) // layanan lambat
    hasil <- "balasan"
}()

select {
case v := <-hasil:
    fmt.Println(v)
case <-time.After(100 * time.Millisecond):
    fmt.Println("timeout, pakai data cache")
}
```

Output:

```
timeout, pakai data cache
```

`time.After(d)` mengembalikan channel yang menerima satu nilai setelah `d`. Ini pola timeout paling dasar. (Di kode production, biasanya kamu memakai `context.WithTimeout`. Mekanismenya sama.)

Perhatikan `make(chan string, 1)`. Kalau channel `hasil` unbuffered, goroutine layanan akan terblok selamanya di `hasil <- "balasan"` karena tidak ada lagi yang membaca. Buffer 1 memberinya tempat untuk menaruh hasil lalu selesai.

### select dengan default: jangan menunggu

Jika `select` punya `default`, ia **tidak pernah memblok**: kalau tidak ada case yang siap, `default` langsung jalan.

```go
antrian := make(chan string, 2)
antrian <- "job-1"
antrian <- "job-2"
select {
case antrian <- "job-3":
    fmt.Println("masuk")
default:
    fmt.Println("antrian penuh, tolak job-3")
}
```

Output:

```
antrian penuh, tolak job-3
```

Pola ini dipakai untuk *load shedding*: daripada membuat request menunggu lama, tolak segera (misalnya HTTP 503) saat antrian penuh.

### Arah channel di tipe parameter

```go
func produksi(out chan<- int) { out <- 1 }      // hanya boleh KIRIM
func konsumsi(in <-chan int)  { fmt.Println(<-in) } // hanya boleh TERIMA
```

`chan<- T` (send-only) dan `<-chan T` (receive-only) membuat compiler menolak penyalahgunaan, misalnya penerima yang mencoba `close`. Pakai di setiap parameter dan nilai kembalian fungsi: ini dokumentasi yang diperiksa compiler.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Unbuffered channel** | Channel kapasitas 0. Kirim dan terima harus terjadi bersamaan (*rendezvous*). |
| **Buffered channel** | Channel dengan antrian internal berkapasitas N. |
| **Blocking** | Goroutine berhenti menunggu sampai operasi bisa dilakukan. |
| **Deadlock** | Semua goroutine saling menunggu sehingga tidak ada yang bisa maju. |
| **Goroutine leak** | Goroutine yang terblok selamanya dan tidak pernah selesai, memakan memori. |
| **close** | Menandai channel tidak akan menerima data lagi. Penerima tetap bisa menguras sisa buffer. |
| **Comma ok** | `v, ok := <-ch`; `ok == false` berarti channel tertutup dan kosong. |
| **select** | Menunggu beberapa operasi channel sekaligus dan menjalankan yang pertama siap. |
| **nil channel** | Variabel channel yang belum di-`make`. Operasi kirim/terima padanya memblok selamanya. |
| **Directional channel** | `chan<- T` (hanya kirim) atau `<-chan T` (hanya terima). |
| **Backpressure** | Pengirim otomatis melambat karena penerima belum siap (buffer penuh). |
| **Happens-before** | Jaminan urutan antar goroutine: apa yang ditulis sebelum kirim pasti terlihat setelah terima. |

### Cek pemahaman

**1.** `ch := make(chan int, 2)`. Berapa kali kamu bisa `ch <- x` berturut-turut di goroutine yang sama tanpa ada penerima, sebelum memblok?

<details><summary>Jawaban</summary>

Dua kali. Pengiriman ketiga memblok sampai ada yang menerima. Kalau tidak ada goroutine lain, program mati dengan `all goroutines are asleep - deadlock!`.

</details>

**2.** Apa output-nya?

```go
ch := make(chan int, 1)
ch <- 0
close(ch)
a, ok1 := <-ch
b, ok2 := <-ch
fmt.Println(a, ok1, b, ok2)
```

<details><summary>Jawaban</summary>

`0 true 0 false`. Nilai 0 pertama benar-benar dikirim (ok true). Penerimaan kedua terjadi pada channel tertutup yang sudah kosong (ok false). Tanpa `ok`, keduanya tidak bisa dibedakan.

</details>

**3.** Siapa yang seharusnya memanggil `close(ch)`: pengirim atau penerima? Kenapa?

<details><summary>Jawaban</summary>

Pengirim. Hanya pengirim yang tahu kapan data habis. Kalau penerima menutup sementara pengirim masih mengirim, pengirim akan panic `send on closed channel`.

</details>

**4.** Kenapa loop `for v := range ch { ... }` bisa tidak pernah selesai?

<details><summary>Jawaban</summary>

Karena `ch` tidak pernah ditutup. `range` hanya berhenti setelah channel ditutup dan kosong. Pastikan pengirim memanggil `close` setelah selesai.

</details>

**5.** Apa beda `select` dengan dan tanpa `default`?

<details><summary>Jawaban</summary>

Tanpa `default`, `select` memblok sampai salah satu case siap. Dengan `default`, jika tidak ada case yang siap saat itu juga, `default` langsung dijalankan, sehingga `select` tidak pernah memblok.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Unbuffered = sinkronisasi, buffered = antrian

Ini perbedaan **semantik**, bukan sekadar performa.

**Unbuffered** memberi jaminan: ketika `ch <- v` selesai, **penerima sudah menerima `v`**. Kedua goroutine bertemu di satu titik waktu. Memory model Go menyatakan: *penerimaan dari channel unbuffered terjadi sebelum (happens before) pengiriman itu selesai*. Artinya pengirim tahu pasti bahwa penerima sudah mengambil alih.

**Buffered** dengan kapasitas N hanya memberi jaminan: ketika `ch <- v` selesai, `v` **ada di antrian**. Pengirim tidak tahu kapan, atau apakah, penerima akan memprosesnya.

Konsekuensi untuk desain:

| Kebutuhan | Pilihan |
|---|---|
| "Pastikan worker sudah menerima tugas ini sebelum saya lanjut" | Unbuffered |
| Sinyal selesai / handshake | Unbuffered atau `close` |
| Meratakan lonjakan (*burst*) antara producer dan consumer yang kecepatannya rata-rata sama | Buffered, ukuran sesuai lonjakan yang diharapkan |
| Goroutine harus bisa menaruh satu hasil lalu pergi, walaupun tidak ada yang menunggu (timeout) | Buffered kapasitas 1 |
| Membatasi concurrency (semaphore) | Buffered kapasitas N (topik Pola) |

**Jebakan:** menambah buffer untuk "memperbaiki" deadlock. Kalau consumer lebih lambat dari producer secara rata-rata, buffer berapa pun akan penuh, dan masalahnya hanya tertunda. Buffer besar juga menyembunyikan backpressure: producer terus menerima pekerjaan yang tidak sanggup diselesaikan, dan saat proses crash, isi buffer hilang. Ukuran buffer sebaiknya punya alasan yang bisa kamu jelaskan, biasanya 0, 1, atau N yang terkait jumlah worker.

---

## 2. Di dalam channel: `hchan`

`make(chan T, n)` mengalokasikan struct `runtime.hchan` di heap. Variabel channel hanyalah **pointer** ke struct itu (`unsafe.Sizeof(ch)` = 8 di 64-bit). Karena itu channel bisa dioper ke fungsi tanpa `*`.

Dari `runtime/chan.go` (Go 1.26):

```go
type hchan struct {
    qcount   uint           // jumlah elemen di buffer saat ini   → len(ch)
    dataqsiz uint           // ukuran ring buffer                 → cap(ch)
    buf      unsafe.Pointer // array ring buffer
    elemsize uint16
    closed   uint32
    timer    *timer         // untuk channel milik time.Timer (Go 1.23+)
    elemtype *_type
    sendx    uint           // index tulis berikutnya
    recvx    uint           // index baca berikutnya
    recvq    waitq          // antrian goroutine yang menunggu TERIMA
    sendq    waitq          // antrian goroutine yang menunggu KIRIM
    bubble   *synctestBubble
    lock     mutex
}
```

```
make(chan int, 4) berisi 2 elemen (7 dan 9), tidak ada goroutine yang menunggu

   hchan
  ┌───────────────┐        buf (ring buffer, dataqsiz = 4)
  │ qcount   = 2  │       ┌─────┬─────┬─────┬─────┐
  │ dataqsiz = 4  │       │     │  7  │  9  │     │
  │ buf ──────────┼──────►└─────┴─────┴─────┴─────┘
  │ recvx    = 1  │  ──► baca berikutnya dari [1]
  │ sendx    = 3  │  ──► tulis berikutnya ke [3]
  │ recvq: (kosong)│
  │ sendq: (kosong)│
  │ closed   = 0  │
  │ lock          │
  └───────────────┘
```

Setiap goroutine yang terblok di channel diwakili **`sudog`** (pseudo-G) yang berisi pointer ke G dan pointer ke lokasi data (variabel tujuan penerima atau nilai yang mau dikirim).

### Algoritme kirim `ch <- v` (`chansend`), disederhanakan

```
lock(ch)
1. Channel tertutup?                         → unlock, panic("send on closed channel")
2. Ada penerima menunggu di recvq?            → DIRECT SEND: salin v langsung ke variabel
                                               penerima (di stack-nya), bangunkan penerima.
                                               Buffer dilewati sama sekali.
3. Buffer masih ada ruang?                    → salin v ke buf[sendx], sendx++, qcount++
4. Tidak bisa (unbuffered/penuh)?             → buat sudog, masuk sendq, park goroutine
                                               (gopark). Saat dibangunkan: selesai, atau
                                               panic jika dibangunkan karena close.
unlock(ch)
```

Penerimaan (`chanrecv`) simetris: jika ada pengirim menunggu di `sendq`, ambil langsung darinya (untuk buffered yang penuh: ambil dari kepala buffer, lalu pindahkan nilai pengirim yang menunggu ke ekor buffer). Jika buffer berisi, ambil dari `buf[recvx]`. Jika tertutup dan kosong, kembalikan zero value dan `ok=false`. Selain itu, park di `recvq`.

Beberapa hal yang menarik:

- **Direct send** (dan pasangannya, direct receive) adalah satu-satunya operasi di runtime Go di mana satu goroutine menulis langsung ke stack goroutine lain (komentar di `runtime/chan.go`). Ini menghemat satu salinan lewat buffer.
- Goroutine yang terblok tidak memakan CPU. Ia di-park dan bukan bagian dari run queue mana pun (topik Scheduler). Pengirim/penerima pasangannya yang membuatnya runnable lagi.
- Ada lock di setiap channel. Channel bukan "lock-free". Operasi channel kira-kira sepuluh kali lebih mahal daripada `Mutex` yang tidak diperebutkan. Pengukuran kasar di laptop (Go 1.26, arm64): `Lock+Unlock` ≈ 4 ns, kirim+terima pada buffered channel di goroutine yang sama ≈ 34 ns, ping-pong unbuffered antar goroutine ≈ 100 ns per pesan. Cukup cepat untuk hampir semua aplikasi web, tapi bukan pilihan untuk menghitung counter di hot loop.

---

## 3. Tabel perilaku: nil, terbuka, tertutup

Ini tabel yang paling sering ditanyakan di interview. Hafalkan.

| Operasi | `nil` channel | Terbuka | Tertutup |
|---|---|---|---|
| `ch <- v` | **blok selamanya** | blok sampai ada ruang/penerima | **panic**: send on closed channel |
| `<-ch` | **blok selamanya** | blok sampai ada data | langsung: sisa buffer, lalu zero value + `ok=false` |
| `close(ch)` | **panic**: close of nil channel | sukses | **panic**: close of closed channel |
| `len(ch)`, `cap(ch)` | 0 | jumlah elemen, kapasitas | sisa elemen, kapasitas |

Pesan panic sungguhan di Go 1.26:

```
send on closed channel
close of closed channel
close of nil channel
```

Ketiganya adalah panic biasa (bisa di-`recover`), berbeda dengan `concurrent map writes` yang fatal. Tapi **jangan** memakai `recover` untuk "mengakali" send ke channel tertutup. Itu tanda desain kepemilikan channel yang salah (bagian 6).

---

## 4. `select`: acak demi fairness

Jika **lebih dari satu case siap**, `select` memilih **secara acak** (pseudo-random, distribusi seragam). Program ini membuat kedua case selalu siap, lalu menghitung yang terpilih:

```go
a := make(chan int, 1)
b := make(chan int, 1)
hitung := map[string]int{}
for range 10_000 {
    a <- 1
    b <- 1
    select {
    case <-a:
        hitung["a"]++
        <-b
    case <-b:
        hitung["b"]++
        <-a
    }
}
fmt.Println(hitung)
```

Tiga kali dijalankan:

```
map[a:4970 b:5030]
map[a:4944 b:5056]
map[a:4919 b:5081]
```

Kira-kira 50:50. Kenapa acak, bukan berurutan dari atas? Kalau `select` selalu memilih case pertama yang siap, case di bawahnya bisa **kelaparan** (*starvation*) selamanya ketika case pertama selalu punya data.

Konsekuensinya: **urutan case tidak memberi prioritas.** Jebakan klasik:

```go
for {
    select {
    case <-ctx.Done():
        return
    case job := <-jobs:
        proses(job) // tetap bisa jalan BERKALI-KALI setelah ctx dibatalkan
    }
}
```

Kalau `jobs` selalu berisi, setiap iterasi punya peluang 50% memilih `jobs` walaupun `ctx` sudah dibatalkan. Kalau pembatalan harus diprioritaskan, periksa dulu secara terpisah:

```go
for {
    if ctx.Err() != nil {
        return
    }
    select {
    case <-ctx.Done():
        return
    case job := <-jobs:
        proses(job)
    }
}
```

### Cara kerja `selectgo`, singkat

1. Acak urutan pemeriksaan case (`pollorder`).
2. Kunci semua channel yang terlibat, **diurutkan berdasarkan alamat** (`lockorder`), supaya dua `select` yang melibatkan channel yang sama tidak saling deadlock.
3. Periksa case sesuai `pollorder`. Yang pertama siap dijalankan.
4. Jika tidak ada yang siap: jalankan `default` jika ada. Jika tidak ada `default`, daftarkan sudog di **semua** channel, lalu park.
5. Saat dibangunkan oleh salah satu channel, hapus sudog dari channel lainnya.

Bentuk khusus dioptimasi compiler: `select` dengan satu case menjadi operasi channel biasa, dan `select` dengan satu case + `default` menjadi versi non-blocking (`selectnbsend`/`selectnbrecv`).

`select {}` tanpa case memblok selamanya. Kadang dipakai di `main` program yang hanya menjalankan goroutine background, tapi lebih baik menunggu sinyal (`signal.NotifyContext`) supaya bisa shutdown dengan rapi.

---

## 5. Channel nil di `select`: menonaktifkan case

Dari tabel bagian 3: operasi pada channel nil memblok selamanya. Di dalam `select`, case yang memblok selamanya **tidak akan pernah dipilih**. Jadi meng-assign `nil` ke variabel channel adalah cara **mematikan case** secara dinamis.

Contoh: menggabungkan dua channel sampai **keduanya** tertutup.

```go
func gabung(a, b <-chan int, out chan<- int) {
    defer close(out)
    for a != nil || b != nil {
        select {
        case v, ok := <-a:
            if !ok {
                a = nil // a habis: case ini tidak akan pernah dipilih lagi
                continue
            }
            out <- v
        case v, ok := <-b:
            if !ok {
                b = nil
                continue
            }
            out <- v
        }
    }
}
```

Tanpa `a = nil`, channel `a` yang tertutup **selalu siap** (membaca dari channel tertutup langsung berhasil). `select` akan terus memilihnya, menghasilkan zero value tanpa henti dan membakar CPU (*busy loop*).

Penerapan lain:

- **Timer opsional**: `var timeout <-chan time.Time` bernilai nil saat tidak ada batch berjalan, dan diisi `timer.C` saat batch dimulai. Soal 5 (Batch) memakai pola ini.
- **Kirim bersyarat**: `var out chan<- T` di-set ke channel sungguhan hanya saat ada item yang siap dikirim, dan nil saat antrian kosong.

---

## 6. Siapa yang menutup channel?

Aturan dari tabel bagian 3 menghasilkan prinsip kepemilikan:

> **Channel ditutup oleh pengirimnya, sekali, dan hanya ketika tidak ada lagi yang akan mengirim.** Penerima tidak pernah menutup channel.

Kasus-kasusnya:

**Satu pengirim**: pengirim menutup dengan `defer close(out)` di goroutine-nya. Ini yang paling umum, dan cara termudah adalah membuat fungsi yang **memiliki** channel: ia membuatnya, menulis ke sana, menutupnya, dan mengembalikan `<-chan T` ke pemanggil.

```go
func angka(n int) <-chan int {
    out := make(chan int)
    go func() {
        defer close(out)
        for i := range n {
            out <- i
        }
    }()
    return out
}
```

**Banyak pengirim**: tidak ada satu pengirim pun yang tahu kapan semua selesai. Tambahkan **goroutine penutup** yang menunggu semuanya:

```go
hasil := make(chan int)
var wg sync.WaitGroup
for i := 1; i <= 3; i++ {
    wg.Go(func() { hasil <- i * 10 })
}
go func() {
    wg.Wait()
    close(hasil) // satu-satunya yang menutup: setelah SEMUA pengirim selesai
}()
total := 0
for v := range hasil {
    total += v
}
fmt.Println("total:", total)
```

Output:

```
total: 60
```

**Penerima ingin berhenti lebih awal**: penerima tidak boleh menutup channel data. Sebagai gantinya, penerima menutup **channel sinyal terpisah** (atau membatalkan `context`) yang dipantau pengirim:

```go
select {
case out <- v:
case <-ctx.Done():
    return // pengirim berhenti, lalu menutup out lewat defer
}
```

**Broadcast "berhenti" ke banyak goroutine**: `close` adalah satu-satunya operasi channel yang membangunkan **semua** penerima sekaligus. Inilah cara kerja `ctx.Done()`. Untuk mencegah close dua kali dari beberapa pemanggil, bungkus dengan `sync.Once` (Soal 4).

**Kapan tidak perlu menutup?** Channel bukan file. Channel yang tidak ditutup tetap di-GC saat tidak ada lagi yang mereferensikannya. Tutup hanya jika penerima perlu tahu bahwa data sudah habis (`range`, atau `ok == false`).

---

## 7. `for range` dan iterasi channel

```go
for v := range ch { ... }
```

setara dengan:

```go
for {
    v, ok := <-ch
    if !ok {
        break
    }
    ...
}
```

Beberapa catatan:

- `range` pada channel **nil** memblok selamanya.
- Sejak Go 1.23 ada iterator (`iter.Seq`). Iterator dan channel bisa terlihat mirip, tapi iterator berjalan di goroutine yang sama, tanpa lock, dan jauh lebih murah. **Jangan memakai channel hanya untuk "mengembalikan deretan nilai"** dari fungsi biasa. Itu pola lama sebelum iterator, dan berisiko goroutine leak jika pemanggil berhenti membaca di tengah jalan. Pakai channel jika memang ada concurrency (producer dan consumer berjalan bersamaan).

---

## 8. Timer, `time.After`, dan perubahan di Go 1.23

### `time.After` di dalam loop

```go
for {
    select {
    case msg := <-ch:
        handle(msg)
    case <-time.After(time.Hour): // timer BARU setiap iterasi
        log.Println("idle 1 jam")
    }
}
```

Setiap iterasi membuat timer baru yang baru berakhir satu jam lagi. **Sebelum Go 1.23**, timer yang belum berakhir dan belum di-`Stop` **tidak bisa di-GC** sampai waktunya tiba. Loop yang memproses banyak pesan menumpuk jutaan timer di memori.

Pengukuran: 1 juta iterasi dengan pola di atas, lalu `runtime.GC()`, Go 1.26:

```
HeapAlloc setelah GC: 0.2 MB                      # perilaku Go 1.23+
HeapAlloc setelah GC: 266.9 MB                    # GODEBUG=asynctimerchan=1 (perilaku lama)
```

**Sejak Go 1.23**, timer dan ticker yang tidak lagi direferensikan bisa di-GC walaupun belum di-`Stop`. Jadi kebocoran memori ini sudah diperbaiki, *jika* `go.mod` modulmu menyatakan `go 1.23` atau lebih baru (jika lebih lama, GODEBUG default-nya `asynctimerchan=1`).

Tapi pola di atas tetap **boros**: satu alokasi timer per pesan, dan maksudnya pun keliru (timeout "idle 1 jam" ter-reset setiap ada pesan, yang mungkin memang diinginkan, mungkin juga tidak). Untuk loop panjang, buat satu timer dan pakai ulang:

```go
idle := time.NewTimer(time.Hour)
defer idle.Stop()
for {
    select {
    case msg := <-ch:
        handle(msg)
        idle.Reset(time.Hour) // Go 1.23+: aman tanpa menguras idle.C dulu
    case <-idle.C:
        log.Println("idle 1 jam")
        idle.Reset(time.Hour)
    }
}
```

### Channel timer menjadi sinkron (Go 1.23)

Perubahan kedua di Go 1.23: channel `timer.C` sekarang **unbuffered** (sinkron). Sebelumnya channel itu berkapasitas 1, sehingga timer yang sudah berakhir tapi belum dibaca meninggalkan **nilai basi** di channel. Setelah `Reset` atau `Stop`, nilai basi itu masih bisa terbaca. Kode lama harus menguras channel dulu (`if !t.Stop() { <-t.C }`), dan pola itu sendiri rawan deadlock.

```go
t := time.NewTimer(10 * time.Millisecond)
time.Sleep(20 * time.Millisecond) // timer sudah berakhir, tapi C tidak dibaca
t.Reset(time.Hour)
select {
case <-t.C:
    fmt.Println("nilai basi dari timer lama!")
default:
    fmt.Println("C kosong setelah Reset")
}
```

Output Go 1.26 (default), lalu dengan `GODEBUG=asynctimerchan=1`:

```
C kosong setelah Reset
```

```
nilai basi dari timer lama!
```

Pelajaran praktis: di modul Go 1.23+, `t.Stop()` dan `t.Reset(d)` cukup dipanggil langsung. Pola "kuras dulu" sudah tidak perlu. Satu efek samping: `len(t.C)` dan `cap(t.C)` sekarang selalu 0, jadi jangan memakainya untuk memeriksa apakah timer sudah berakhir.

### `time.Tick`

`time.Tick(d)` dulu dilarang di loop panjang karena ticker-nya tidak bisa di-GC. Sejak Go 1.23 itu sudah tidak masalah, tapi `time.NewTicker` + `defer ticker.Stop()` tetap lebih jelas maksudnya.

---

## 9. Pola-pola kecil yang sering dipakai

### Sinyal selesai dengan `chan struct{}`

```go
done := make(chan struct{})
go func() {
    defer close(done)
    kerja()
}()
<-done
```

`struct{}` berukuran 0 byte: channel ini hanya membawa *kejadian*, bukan data. `close` lebih baik daripada `done <- struct{}{}` karena bisa membangunkan banyak penunggu dan tidak memblok pengirim.

### Request-response: channel di dalam pesan

```go
type permintaan struct {
    key   string
    balas chan string // buffered 1, dibuat oleh peminta
}

func server(reqs <-chan permintaan) {
    data := map[string]string{} // hanya goroutine ini yang menyentuh map: tanpa mutex
    for r := range reqs {
        r.balas <- data[r.key]
    }
}
```

Ini model "satu goroutine memiliki state". State dilindungi oleh kepemilikan, bukan oleh lock. Cocok untuk state dengan logika kompleks. Untuk map sederhana, mutex biasanya lebih cepat dan lebih sederhana.

### Hasil + error dalam satu channel

```go
type hasil struct {
    user User
    err  error
}
ch := make(chan hasil, 1)
```

Channel hanya punya satu tipe elemen. Bungkus nilai dan error dalam struct.

### Membatasi waktu operasi blocking pihak ketiga

```go
func denganTimeout(ctx context.Context, f func() (string, error)) (string, error) {
    ch := make(chan hasil, 1) // WAJIB buffered: goroutine f tetap bisa selesai
    go func() {
        v, err := f()
        ch <- hasil{v, err}
    }()
    select {
    case r := <-ch:
        return r.v, r.err
    case <-ctx.Done():
        return "", ctx.Err() // f tetap jalan di background sampai selesai!
    }
}
```

Perhatikan komentarnya: timeout hanya menghentikan **penantian**, bukan pekerjaan `f`. Kalau `f` tidak menerima `context`, ia tetap jalan. Ini sebabnya API yang baik selalu menerima `ctx`.

---

## 10. Channel atau mutex?

Pepatah Go memang "share memory by communicating", tapi Go Wiki sendiri menyarankan memakai yang paling sederhana untuk masalahnya.

| Pakai channel jika... | Pakai mutex jika... |
|---|---|
| Memindahkan **kepemilikan** data dari satu goroutine ke goroutine lain | Melindungi **state bersama** (cache, counter, map) |
| Mengoordinasikan tahapan (pipeline, worker pool) | Critical section pendek (baca/tulis beberapa field) |
| Sinyal/broadcast kejadian (selesai, batal) | Butuh performa tinggi pada operasi sangat sering |
| Perlu `select` dengan timeout/pembatalan | Logikanya "kunci, ubah, lepas" |

Tanda kamu salah memilih channel: membuat goroutine "penjaga" hanya untuk sebuah counter, atau mengirim `chan chan` berlapis-lapis untuk sesuatu yang cukup dengan `mu.Lock()`.

---

## 11. Jebakan production

| Gejala | Penyebab | Solusi |
|---|---|---|
| `panic: send on closed channel` | Penerima atau pihak ketiga menutup channel, atau ada beberapa pengirim | Hanya pengirim (atau goroutine penutup setelah `wg.Wait`) yang menutup |
| `panic: close of closed channel` | Dua jalur kode memanggil `close` (misalnya `Stop()` dipanggil dua kali) | `sync.Once`, atau satu pemilik yang jelas |
| Goroutine bertambah terus, memori naik | Pengirim terblok di channel unbuffered setelah penerima pergi (timeout) | Buffer 1 untuk hasil tunggal, atau `select` dengan `ctx.Done()` di sisi pengirim |
| `for range ch` tidak pernah selesai | Channel tidak pernah ditutup | Pengirim `defer close(ch)` |
| CPU 100% di satu goroutine | `select` terus memilih channel yang sudah tertutup | Set channel tersebut ke `nil` setelah `ok == false` |
| Pekerjaan tetap diproses setelah shutdown | `select` acak antara `ctx.Done()` dan channel kerja | Periksa `ctx.Err()` sebelum `select` |
| Memori membengkak di service Go lama | `time.After` di loop sebelum Go 1.23 (atau `go.mod` < 1.23) | Upgrade `go` directive, atau pakai satu `time.Timer` + `Reset` |
| Keputusan berdasarkan `len(ch)` salah | `len(ch)` bisa berubah sesaat setelah dibaca | Pakai `select` + `default` untuk percobaan non-blocking |

---

## 12. Checklist best practice

1. **Tulis arah channel** di parameter dan nilai kembalian (`<-chan T`, `chan<- T`).
2. **Pemilik channel** = yang membuat, menulis, dan menutupnya. Kembalikan `<-chan T` ke pemakai.
3. **Banyak pengirim** → satu goroutine penutup setelah `wg.Wait()`.
4. **Setiap operasi kirim/terima yang bisa lama** ada di `select` bersama `ctx.Done()`.
5. **Hasil tunggal dari goroutine yang bisa ditinggal** → channel buffered 1.
6. **Ukuran buffer punya alasan** (0, 1, atau terkait jumlah worker). Jangan menambah buffer untuk menutupi deadlock.
7. **Channel tertutup di `select`** → set ke `nil`.
8. **Jangan andalkan urutan case `select`** untuk prioritas.
9. **Satu timer yang di-`Reset`** untuk loop panjang, bukan `time.After` per iterasi.
10. **Mutex untuk state, channel untuk koordinasi.**

---

## Ringkasan

- Unbuffered = **sinkronisasi** (kirim selesai ⇒ penerima sudah menerima). Buffered = **antrian** berkapasitas N.
- Channel adalah pointer ke `hchan`: ring buffer, `sendx`/`recvx`, antrian `sendq`/`recvq` berisi `sudog`, dan sebuah lock. Ada *direct send* ke penerima yang menunggu.
- Nil channel: kirim/terima blok selamanya, close panic. Channel tertutup: terima mengembalikan sisa buffer lalu zero value + `ok=false`, kirim panic, close lagi panic.
- `select` memilih **acak** di antara case yang siap. Urutan case bukan prioritas. `default` membuatnya non-blocking.
- Channel nil di `select` menonaktifkan case: kunci untuk merge, timer opsional, dan kirim bersyarat.
- **Pengirim yang menutup**, sekali. Banyak pengirim → goroutine penutup setelah `WaitGroup`. Penerima memberi sinyal berhenti lewat `context`, bukan `close`.
- Go 1.23: timer yang tidak direferensikan bisa di-GC tanpa `Stop`, dan `timer.C` menjadi sinkron (tidak ada nilai basi setelah `Reset`/`Stop`). Berlaku jika `go.mod` ≥ 1.23.
- Channel untuk koordinasi dan perpindahan kepemilikan. Mutex untuk melindungi state.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

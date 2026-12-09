# Interview: Channel: Semantik, Buffer & select

Channel adalah topik wajib interview Go. Pertanyaannya terlihat sederhana ("apa beda buffered dan unbuffered?"), tapi jawaban kandidat cepat menunjukkan apakah ia pernah menangani goroutine leak, panic `send on closed channel`, atau shutdown yang tidak rapi di production. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda channel buffered dan unbuffered, selain "yang satu punya buffer"?

<details><summary>Lihat jawaban</summary>

Bedanya ada di **jaminan sinkronisasi**:

- **Unbuffered**: kirim dan terima harus bertemu (*rendezvous*). Saat `ch <- v` selesai, penerima **pasti sudah** menerima `v`. Memory model: penerimaan terjadi sebelum pengiriman selesai. Cocok untuk handshake dan sinyal.
- **Buffered (N)**: kirim selesai begitu `v` masuk antrian. Pengirim tidak tahu kapan, atau apakah, penerima memprosesnya. Cocok untuk meratakan lonjakan, atau sebagai semaphore.

Poin plus: buffer tidak memperbaiki ketidakseimbangan kecepatan. Kalau consumer lebih lambat rata-rata, buffer berapa pun akan penuh. Buffer besar juga menyembunyikan backpressure dan menambah data yang hilang saat crash. Ukuran buffer harus punya alasan: 0, 1, atau terkait jumlah worker.

</details>

### Jelaskan apa yang terjadi saat membaca, menulis, dan menutup channel nil dan channel tertutup.

<details><summary>Lihat jawaban</summary>

| Operasi | nil | tertutup |
|---|---|---|
| kirim | blok selamanya | panic: send on closed channel |
| terima | blok selamanya | sisa buffer, lalu zero value + `ok=false` (tidak memblok) |
| close | panic: close of nil channel | panic: close of closed channel |

Semua panic di atas adalah panic biasa (bisa di-recover), tapi memakai `recover` untuk mengakalinya adalah tanda desain kepemilikan yang salah.

</details>

### Bagaimana channel diimplementasikan di runtime?

<details><summary>Lihat jawaban</summary>

`make(chan T, n)` mengalokasikan `runtime.hchan` di heap, dan variabel channel adalah pointer ke sana. Isinya: ring buffer (`buf`, `dataqsiz`, `qcount`, `sendx`, `recvx`), flag `closed`, dua antrian goroutine yang menunggu (`sendq`, `recvq`) berisi `sudog`, dan sebuah **mutex**.

Kirim: lock → jika tertutup, panic → jika ada penerima menunggu, **direct send** (salin langsung ke stack penerima, bangunkan) → jika buffer ada ruang, salin ke buffer → selain itu, masuk `sendq` dan park. Terima simetris.

Poin plus: channel bukan lock-free. Operasinya kira-kira sepuluh kali lebih mahal daripada mutex yang tidak diperebutkan. Itu sebabnya channel cocok untuk koordinasi, bukan untuk melindungi counter di hot path.

</details>

### Bagaimana `select` memilih case jika beberapa siap sekaligus? Kenapa didesain begitu?

<details><summary>Lihat jawaban</summary>

**Acak**, dengan distribusi seragam. Runtime mengacak urutan pemeriksaan (`pollorder`). Tujuannya mencegah starvation: kalau selalu memilih case teratas, case lain bisa tidak pernah terpilih ketika case teratas selalu punya data.

Akibatnya, urutan case **bukan prioritas**. Jika `ctx.Done()` dan channel kerja sama-sama siap, kerja bisa tetap diproses. Untuk memprioritaskan pembatalan, periksa `ctx.Err()` sebelum `select`.

Detail tambahan: channel dikunci dalam urutan alamat (`lockorder`) untuk menghindari deadlock antar `select`, dan jika tidak ada yang siap, goroutine didaftarkan di semua channel sekaligus.

</details>

### Apa gunanya channel nil?

<details><summary>Lihat jawaban</summary>

Di `select`, case pada channel nil tidak pernah siap, sehingga efektif **dinonaktifkan**. Ini dipakai untuk:

- **Merge**: setelah channel input tertutup, set ke nil supaya `select` tidak terus memilihnya (channel tertutup selalu siap dan menghasilkan zero value, sehingga terjadi busy loop).
- **Timer opsional**: `var timeout <-chan time.Time` nil saat tidak ada batch, diisi `timer.C` saat batch dimulai.
- **Kirim bersyarat**: channel output di-set nil saat tidak ada item untuk dikirim.

</details>

### Siapa yang seharusnya menutup channel? Bagaimana jika ada banyak pengirim?

<details><summary>Lihat jawaban</summary>

**Pengirim**, sekali, dan hanya ketika tidak ada lagi yang akan mengirim. Penerima tidak pernah menutup channel data.

- Satu pengirim: `defer close(out)` di goroutine pengirim.
- Banyak pengirim: tidak ada yang tahu kapan semua selesai. Pakai goroutine penutup: `go func() { wg.Wait(); close(out) }()`.
- Penerima ingin berhenti lebih awal: beri sinyal lewat `context` atau channel `done` terpisah yang dipantau pengirim dalam `select`.
- Beberapa jalur kode bisa memanggil `Stop()`: lindungi `close` dengan `sync.Once`.

Channel tidak wajib ditutup. Ia di-GC seperti objek lain. Tutup hanya jika penerima perlu tahu bahwa data habis.

</details>

### Apa masalah `time.After` di dalam loop `select`? Apakah masih relevan sekarang?

<details><summary>Lihat jawaban</summary>

Setiap iterasi membuat timer baru. **Sebelum Go 1.23**, timer yang belum berakhir dan belum di-`Stop` tidak bisa di-GC sampai waktunya tiba. Loop dengan banyak pesan dan `time.After(time.Hour)` menumpuk jutaan timer. Pengukuran 1 juta iterasi: ~267 MB tertahan dengan perilaku lama, ~0.2 MB dengan perilaku baru.

**Sejak Go 1.23** (jika `go.mod` ≥ 1.23), timer yang tidak direferensikan bisa di-GC tanpa `Stop`. Kebocorannya hilang, tapi pola itu tetap mengalokasi satu timer per iterasi. Untuk loop panjang, lebih baik satu `time.NewTimer` + `Reset`.

Perubahan kedua di 1.23: `timer.C` menjadi sinkron (kapasitas 0). Tidak ada lagi nilai basi setelah `Stop`/`Reset`, sehingga pola `if !t.Stop() { <-t.C }` tidak diperlukan lagi.

</details>

### Kapan memilih channel dan kapan mutex?

<details><summary>Lihat jawaban</summary>

- **Channel**: memindahkan kepemilikan data antar goroutine, mengoordinasikan tahapan (pipeline, worker pool), sinyal/broadcast (selesai, batal), dan ketika butuh `select` dengan timeout.
- **Mutex**: melindungi state bersama (cache, counter, map), critical section pendek, operasi sangat sering.

Jawaban senior menyebut bahwa "share memory by communicating" bukan dogma. Go Wiki sendiri menyarankan memakai yang paling sederhana untuk masalahnya. Membuat goroutine penjaga hanya untuk sebuah counter adalah over-engineering.

</details>

### Bagaimana channel bisa menyebabkan goroutine leak? Beri contoh nyata.

<details><summary>Lihat jawaban</summary>

Goroutine terblok selamanya di operasi channel yang tidak akan pernah selesai. Contoh klasik, timeout dengan channel unbuffered:

```go
ch := make(chan Result) // unbuffered
go func() { ch <- callSlowService() }()
select {
case r := <-ch:
    return r
case <-time.After(time.Second):
    return errTimeout // goroutine di atas terblok selamanya di ch <- ...
}
```

Setiap request yang timeout meninggalkan satu goroutine. Perbaikannya: `make(chan Result, 1)`, supaya pengirim bisa menaruh hasil lalu selesai. Contoh lain: `for range ch` pada channel yang tidak pernah ditutup, atau producer yang terus mengirim padahal consumer sudah berhenti (tanpa `ctx.Done()` di sisi producer).

Deteksi: `runtime.NumGoroutine()` yang terus naik, pprof goroutine, atau `go.uber.org/goleak` di test.

</details>

### Apa beda `close(ch)` dan mengirim nilai sebagai sinyal?

<details><summary>Lihat jawaban</summary>

- `ch <- struct{}{}` membangunkan **satu** penerima, dan pengirim memblok jika tidak ada penerima (unbuffered).
- `close(ch)` membangunkan **semua** penerima, sekarang dan di masa depan (penerimaan berikutnya langsung berhasil), dan tidak pernah memblok.

Karena itu `ctx.Done()` dan pola "berhenti" memakai `close`: satu pemanggilan memberi tahu jumlah goroutine berapa pun. Konsekuensinya hanya bisa sekali, jadi perlu `sync.Once` jika ada beberapa pemanggil.

</details>

---

## Tebak Output

### Soal 1

```go
ch := make(chan int, 3)
ch <- 1
ch <- 2
close(ch)
fmt.Println(len(ch), cap(ch))
<-ch
fmt.Println(len(ch), cap(ch))
var n chan int
fmt.Println(len(n), cap(n))
```

<details><summary>Lihat jawaban</summary>

```
2 3
1 3
0 0
```

`close` tidak membuang isi buffer. `len` adalah jumlah elemen yang belum dibaca. Channel nil punya len dan cap 0.

</details>

### Soal 2

```go
func main() {
    ch := make(chan int)
    go func() {
        for i := range 3 {
            ch <- i
        }
    }()
    for v := range ch {
        fmt.Println(v)
    }
    fmt.Println("selesai")
}
```

<details><summary>Lihat jawaban</summary>

```
0
1
2
fatal error: all goroutines are asleep - deadlock!
```

Pengirim tidak pernah menutup `ch`. Setelah tiga nilai, `range` menunggu nilai keempat yang tidak akan datang. Karena pengirim sudah selesai dan `main` satu-satunya goroutine yang tersisa, runtime mendeteksi deadlock. `selesai` tidak pernah tercetak. Perbaikan: `defer close(ch)` di goroutine pengirim.

Catatan: di server sungguhan (ada goroutine lain yang hidup), deadlock ini **tidak** terdeteksi. `main` hanya menggantung diam-diam.

</details>

### Soal 3

```go
var ch chan int
select {
case v := <-ch:
    fmt.Println("dapat", v)
default:
    fmt.Println("default")
}
```

<details><summary>Lihat jawaban</summary>

`default`. Penerimaan dari channel nil tidak pernah siap, jadi `select` dengan `default` langsung jatuh ke `default`. Tanpa `default`, `select` ini memblok selamanya.

</details>

### Soal 4

```go
ch := make(chan int, 1)
close(ch)
for i := 0; i < 3; i++ {
    select {
    case v, ok := <-ch:
        fmt.Println(v, ok)
    default:
        fmt.Println("kosong")
    }
}
```

<details><summary>Lihat jawaban</summary>

```
0 false
0 false
0 false
```

Channel tertutup **selalu siap** untuk diterima, jadi `default` tidak pernah dipilih. Inilah kenapa `select` yang tidak menonaktifkan channel tertutup (dengan nil) berubah menjadi busy loop.

</details>

### Soal 5

```go
func main() {
    defer func() { fmt.Println("recover:", recover()) }()
    ch := make(chan int, 1)
    close(ch)
    ch <- 1
}
```

<details><summary>Lihat jawaban</summary>

```
recover: send on closed channel
```

Kirim ke channel tertutup adalah panic biasa yang bisa di-recover, bahkan untuk channel buffered yang masih punya ruang.

</details>

---

## Live Coding

### Implementasikan fungsi yang memanggil layanan lambat dengan timeout, tanpa goroutine leak.

<details><summary>Lihat jawaban</summary>

```go
type hasil struct {
    v   string
    err error
}

func PanggilDenganTimeout(ctx context.Context, d time.Duration, f func(context.Context) (string, error)) (string, error) {
    ctx, cancel := context.WithTimeout(ctx, d)
    defer cancel()

    ch := make(chan hasil, 1) // buffered: goroutine bisa selesai walau kita sudah pergi
    go func() {
        v, err := f(ctx)
        ch <- hasil{v, err}
    }()

    select {
    case r := <-ch:
        return r.v, r.err
    case <-ctx.Done():
        return "", ctx.Err()
    }
}
```

Yang dicari interviewer:

- Channel **buffered 1**. Ini poin paling penting. Tanpa itu, setiap timeout meninggalkan goroutine yang terblok.
- `f` menerima `ctx`, sehingga pekerjaan di dalamnya juga bisa berhenti, bukan hanya penantiannya.
- `defer cancel()` untuk melepas timer context.
- Hasil dan error dibungkus dalam satu struct.

</details>

### Implementasikan pub/sub sederhana: `Subscribe() <-chan string`, `Publish(msg)`, dan `Close()`. Subscriber yang lambat tidak boleh memblok publisher.

<details><summary>Lihat jawaban</summary>

```go
type Broker struct {
    mu     sync.Mutex
    subs   []chan string
    closed bool
}

func (b *Broker) Subscribe() <-chan string {
    b.mu.Lock()
    defer b.mu.Unlock()
    ch := make(chan string, 16)
    if b.closed {
        close(ch)
        return ch
    }
    b.subs = append(b.subs, ch)
    return ch
}

func (b *Broker) Publish(msg string) {
    b.mu.Lock()
    defer b.mu.Unlock()
    if b.closed {
        return
    }
    for _, ch := range b.subs {
        select {
        case ch <- msg:
        default: // subscriber lambat: buang pesan (atau hitung sebagai metrik)
        }
    }
}

func (b *Broker) Close() {
    b.mu.Lock()
    defer b.mu.Unlock()
    if b.closed {
        return
    }
    b.closed = true
    for _, ch := range b.subs {
        close(ch)
    }
}
```

Poin yang dicari:

- Broker adalah **pengirim tunggal** untuk semua channel subscriber, jadi broker yang menutupnya, dan hanya sekali (flag `closed` di bawah lock).
- Mutex melindungi daftar subscriber dan mencegah `Publish` mengirim ke channel yang sedang ditutup `Close`.
- `select` + `default` membuat publisher tidak pernah terblok oleh subscriber lambat. Kandidat sebaiknya menyebut trade-off-nya: pesan bisa hilang. Alternatifnya buffer lebih besar, memutus subscriber lambat, atau memblok dengan timeout.
- Bonus: `Unsubscribe`, dan menyebut bahwa mengirim di bawah lock aman di sini karena kirimnya non-blocking.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Tabel nil/terbuka/tertutup di luar kepala.** Ini pertanyaan saringan. Jawab cepat dan tepat.
- **Berpikir dalam kepemilikan.** Setiap kali menulis channel, sebutkan siapa yang membuat, siapa yang menulis, siapa yang menutup, dan bagaimana setiap goroutine berhenti.
- **Sadar leak.** Setiap `go func()` yang kamu tulis di papan tulis, tunjukkan jalan keluarnya. Interviewer sering bertanya, "apa yang terjadi pada goroutine ini kalau timeout terjadi?"
- **Tahu perubahan versi.** Timer Go 1.23 dan `wg.Go` Go 1.25 menunjukkan kamu mengikuti perkembangan.

**Red flag yang harus dihindari:**

- "Penerima menutup channel setelah selesai membaca."
- Menambah buffer untuk "memperbaiki" deadlock tanpa bisa menjelaskan kenapa angkanya segitu.
- Menganggap urutan case `select` sebagai prioritas.
- Memakai `len(ch)` untuk keputusan logika ("kalau kosong, baru kirim").
- Memakai channel untuk segalanya, termasuk counter yang cukup dengan `atomic.Int64`.
- `recover()` untuk menangani `send on closed channel`.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari semantik: "Unbuffered itu sinkronisasi, buffered itu antrian."
2. Tunjukkan tabel perilaku nil/tertutup, lalu turunkan aturan "pengirim yang menutup".
3. Jelaskan `select`: acak, `default` non-blocking, nil untuk menonaktifkan case.
4. Tutup dengan pengalaman production: leak karena channel unbuffered di timeout, panic karena close ganda, CPU 100% karena channel tertutup di `select`.

**Pertanyaan balik yang bagus:** "Bagaimana tim kalian mendeteksi goroutine leak, apakah memakai goleak di test atau memantau jumlah goroutine di production?"

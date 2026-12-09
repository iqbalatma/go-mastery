# Interview: Go Memory Model & happens-before

Pertanyaan memory model jarang ditanyakan ke junior, tapi hampir pasti muncul di interview senior/staff atau tim infrastruktur. Bentuknya biasanya "apakah kode ini aman?" diikuti "buktikan". Jawaban yang kuat selalu menyebut **rantai happens-before** secara eksplisit, bukan "seharusnya sudah selesai". Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa itu happens-before?

<details><summary>Lihat jawaban</summary>

Relasi urutan parsial antar operasi memori yang menentukan visibilitas: jika tulisan W happens-before baca R (dan tidak ada tulisan lain di antaranya), R dijamin melihat W. Di Go, relasi ini dibangun dari **sequenced-before** (urutan program di dalam satu goroutine) dan **synchronized-before** (operasi sinkronisasi antar goroutine: kirim/terima channel, close, Unlock→Lock, Once, atomic, `go`, WaitGroup), lalu diambil penutupan transitifnya.

Poin kunci: waktu tidak berperan. "Satu detik kemudian" tidak menciptakan happens-before.

</details>

### Apa yang dijamin Go untuk program yang bebas data race?

<details><summary>Lihat jawaban</summary>

**DRF-SC**: program bebas data race berperilaku sequentially consistent, seolah-olah operasi semua goroutine dijalankan bergantian dalam satu urutan global yang konsisten dengan urutan program masing-masing. Untuk program dengan race, Go memberi jaminan yang lebih lemah: baca sebuah word mengembalikan nilai yang pernah ditulis ke word itu (tidak dari langit), tapi nilai multi-word bisa robek dan program bisa korup.

</details>

### Kenapa "benign data race" tidak ada di Go?

<details><summary>Lihat jawaban</summary>

1. **Compiler boleh berasumsi tidak ada race**: menghapus tulisan, menaikkan baca keluar loop, menggabungkan tulisan. Contoh nyata: goroutine yang menulis variabel global di loop tak berujung tanpa sinkronisasi dikompilasi menjadi loop kosong.
2. **Nilai multi-word** (interface, string, slice, struct) bisa robek: pembaca mendapat itab dari satu tulisan dan pointer data dari tulisan lain, atau pointer slice pendek dengan len slice panjang. Itu bisa menjadi korupsi memori, dan Go kehilangan memory safety-nya.
3. Race detector dan CI menganggapnya bug.

Solusi untuk flag/counter tanpa lock: `atomic.Bool`, `atomic.Int64`. Biayanya kecil.

</details>

### Apakah goroutine yang sudah selesai otomatis "menerbitkan" tulisannya?

<details><summary>Lihat jawaban</summary>

Tidak. Memory model tidak memberi happens-before dari akhir goroutine ke apa pun. `go func() { a = "x" }(); print(a)` adalah race, dan compiler bahkan boleh membuang tulisannya. Untuk melihat hasil goroutine, harus ada sinkronisasi: `wg.Wait()`, menerima dari channel, lock, atau atomic.

</details>

### Jelaskan aturan happens-before untuk channel tanpa buffer dan dengan buffer.

<details><summary>Lihat jawaban</summary>

- Kirim happens-before terima yang selesai untuk nilai itu (semua channel).
- `close` happens-before terima yang melihat channel tertutup.
- **Tanpa buffer**: terima happens-before kirim yang bersesuaian *selesai*. Jadi pengirim tahu penerima sudah sampai di titik itu (handshake dua arah).
- **Buffer C**: terima ke-k happens-before kirim ke-(k+C) selesai. Inilah yang membuat channel ber-buffer bisa dipakai sebagai semaphore untuk membatasi konkurensi.

</details>

### Apa salahnya double-checked locking ini?

```go
if inst == nil {
    mu.Lock()
    if inst == nil { inst = newThing() }
    mu.Unlock()
}
return inst
```

<details><summary>Lihat jawaban</summary>

Baca `inst` pertama tidak dilindungi apa pun, sehingga tidak ada happens-before dengan tulisan di dalam lock. Itu data race (race detector melaporkannya), dan pembaca bisa melihat pointer non-nil sebelum field-field objeknya terlihat: objek setengah jadi. Perbaikan: `sync.OnceValue`/`sync.Once`, atau jalur cepat dengan `atomic.Pointer.Load` dan penerbitan dengan `Store`. `sync.Once` sendiri memakai double-checked locking yang benar: flag `done` dibaca dengan atomic Load dan ditulis dengan atomic Store setelah `f` selesai.

</details>

### Bagaimana menerbitkan objek dengan aman ke goroutine lain?

<details><summary>Lihat jawaban</summary>

Selesaikan inisialisasi, lalu terbitkan lewat titik sinkronisasi: kirim lewat channel, simpan di bawah mutex yang juga dipakai pembaca, `atomic.Pointer.Store`, `sync.Once`, atau siapkan sebelum `go` statement. Setelah diterbitkan, perlakukan sebagai immutable. Untuk data yang sering dibaca dan jarang diubah, pola copy-on-write: buat salinan baru, ubah salinannya, `Store` pointer baru. Pembaca tanpa lock selalu melihat versi yang konsisten. Jangan pernah mengubah map/slice yang sudah diterbitkan.

</details>

### Ordering apa yang diberikan atomic di Go? Bandingkan dengan C++.

<details><summary>Lihat jawaban</summary>

Semua operasi `sync/atomic` di Go sequentially consistent: ada satu urutan global untuk semua operasi atomic, dan operasi atomic A yang diamati B membuat A synchronized-before B. Go tidak menyediakan `relaxed`/`acquire`/`release` seperti C++ (`std::memory_order`). Lebih sederhana dan sulit disalahgunakan, sedikit lebih mahal di beberapa arsitektur. Konsekuensinya, atomic bisa dipakai untuk menerbitkan data non-atomic: tulis data, lalu `Store` indeks/flag, dan pembaca `Load` dulu baru membaca data.

</details>

### Kenapa `if x > m.Load() { m.Store(x) }` salah untuk melacak maksimum?

<details><summary>Lihat jawaban</summary>

Dua operasi atomic berurutan bukan satu operasi atomic: check-then-act. G1 memuat 5, G2 menyimpan 10, G1 menyimpan 7, dan maksimum turun dari 10 ke 7. Tidak ada data race (semua akses atomic), jadi race detector diam. Perbaikan: loop `CompareAndSwap`. Muat nilai sekarang, jika x tidak lebih besar selesai, jika CAS gagal karena ada yang mengubah, ulangi.

</details>

### Apakah menulis ke field struct yang berbeda dari goroutine berbeda aman?

<details><summary>Lihat jawaban</summary>

Ya dari sisi memory model: field berbeda adalah lokasi memori berbeda, jadi tidak ada data race (Go tidak punya bit field yang berbagi word). Tapi bisa lambat karena **false sharing**: field-field itu kemungkinan berada di cache line 64 byte yang sama, sehingga cache line berpindah-pindah antar core di setiap tulisan. Untuk counter per-worker yang sangat panas, beri padding atau pisahkan.

</details>

---

## Tebak Output

### Soal 1

```go
var pesan string
selesai := make(chan struct{})
go func() {
    pesan = "halo dari goroutine"
    close(selesai)
}()
<-selesai
fmt.Println(pesan)
```

Apa outputnya, dan apakah bersih dari race?

<details><summary>Lihat jawaban</summary>

```
halo dari goroutine
```

Bersih dari race. Tulisan `pesan` sequenced-before `close`, `close` synchronized-before `<-selesai` yang kembali karena channel tertutup, dan `<-selesai` sequenced-before `Println`.

</details>

### Soal 2

Dua goroutine, dimulai dari `x = y = 0`, dijalankan bersamaan 50.000 kali dengan `int` biasa:

```
G1:  x = 1;  r1 = y
G2:  y = 1;  r2 = x
```

Berapa kali kira-kira `r1 == 0 && r2 == 0` terjadi? Bagaimana jika keempat variabel `atomic.Int32`?

<details><summary>Lihat jawaban</summary>

Pada percobaan di Go 1.26 darwin/arm64 (Apple Silicon):

```
r1==0 && r2==0 terjadi 49963 dari 50000 kali
```

dan dengan atomic:

```
r1==0 && r2==0 terjadi 0 dari 50000 kali
```

Hasil "mustahil" di bawah sequential consistency muncul karena store buffer: setiap core menunda tulisannya dan langsung membaca nilai lama variabel yang lain. Atomic Go sequentially consistent, sehingga hasil itu dilarang. Angka persis bergantung pada mesin.

</details>

### Soal 3

```go
var muatConfig = sync.OnceValue(func() *Config {
    fmt.Println("membaca file config...")
    return &Config{DSN: "postgres://localhost/app", Pool: 10}
})

var wg sync.WaitGroup
for range 3 {
    wg.Go(func() { _ = muatConfig().Pool })
}
wg.Wait()
fmt.Println(muatConfig().DSN)
```

<details><summary>Lihat jawaban</summary>

```
membaca file config...
postgres://localhost/app
```

Fungsi dijalankan sekali saja walau dipanggil empat kali (tiga di antaranya bersamaan). Semua pemanggil melihat `Config` yang terisi penuh karena eksekusi `f` happens-before semua pemanggilan kembali.

</details>

### Soal 4

```go
var once sync.Once
func() {
    defer func() { fmt.Println("recover:", recover()) }()
    once.Do(func() { panic("gagal") })
}()
once.Do(func() { fmt.Println("dijalankan lagi?") })
fmt.Println("selesai")

n := 0
get := sync.OnceValue(func() int { n++; panic("rusak") })
for range 2 {
    func() {
        defer func() { fmt.Println("recover:", recover(), "n =", n) }()
        get()
    }()
}
```

<details><summary>Lihat jawaban</summary>

```
recover: gagal
selesai
recover: rusak n = 1
recover: rusak n = 1
```

`sync.Once` menganggap `f` sudah "selesai" walaupun ia panic, sehingga `Do` berikutnya tidak menjalankan apa pun. Inisialisasi yang gagal karena panic meninggalkan nilai kosong selamanya. `sync.OnceValue` juga hanya menjalankan `f` sekali (`n` tetap 1), tetapi **mengulang panic yang sama** di setiap pemanggilan, sehingga kegagalan tidak tersembunyi.

</details>

### Soal 5

```go
var done bool
go func() {
    time.Sleep(10 * time.Millisecond)
    done = true
}()
for !done {
}
fmt.Println("selesai")
```

Apakah program ini dijamin berhenti?

<details><summary>Lihat jawaban</summary>

**Tidak dijamin.** Saat dicoba di Go 1.26, program ini kebetulan mencetak `selesai`, tapi `go run -race` melaporkan `WARNING: DATA RACE` dan keluar dengan `exit status 66`. Tanpa sinkronisasi, compiler berhak membaca `done` sekali di luar loop atau tidak pernah menerbitkan tulisannya, sehingga loop bisa berjalan selamanya pada versi compiler atau arsitektur lain. Perbaikan: `atomic.Bool`, atau lebih baik channel/WaitGroup agar tidak busy-wait.

</details>

---

## Live Coding

### Implementasikan Future[T] yang bisa ditunggu banyak goroutine, tanpa mutex.

<details><summary>Lihat jawaban</summary>

```go
type Future[T any] struct {
    done chan struct{}
    v    T
    err  error
}

func NewFuture[T any](f func() (T, error)) *Future[T] {
    fu := &Future[T]{done: make(chan struct{})}
    go func() {
        defer close(fu.done)
        fu.v, fu.err = f()
    }()
    return fu
}

func (f *Future[T]) Get() (T, error) {
    <-f.done
    return f.v, f.err
}

func (f *Future[T]) Tunggu(ctx context.Context) (T, error) {
    select {
    case <-f.done:
        return f.v, f.err
    case <-ctx.Done():
        var zero T
        return zero, ctx.Err()
    }
}
```

Yang dicari interviewer:

- Penjelasan rantai happens-before: tulisan `v`/`err` → `close(done)` → `<-done` di setiap pembaca → baca `v`/`err`.
- `close` (bukan kirim satu nilai) agar semua penunggu dibangunkan.
- `defer close` supaya channel tetap ditutup di semua jalur keluar. Diskusi lanjutan: panic di dalam `f` tetap mematikan proses, jadi jika `f` berasal dari kode yang tidak dipercaya, bungkus dengan `recover` yang mengubah panic menjadi `err`.
- Tidak ada yang membaca `v` sebelum `<-done`.

</details>

### Buat counter statistik request yang dibaca endpoint /metrics, tanpa lock di hot path.

<details><summary>Lihat jawaban</summary>

```go
type Stats struct {
    total  atomic.Int64
    gagal  atomic.Int64
    latMax atomic.Int64 // nanodetik
}

func (s *Stats) Catat(lat time.Duration, err error) {
    s.total.Add(1)
    if err != nil {
        s.gagal.Add(1)
    }
    n := int64(lat)
    for {
        cur := s.latMax.Load()
        if n <= cur || s.latMax.CompareAndSwap(cur, n) {
            break
        }
    }
}

func (s *Stats) Snapshot() (total, gagal int64, latMax time.Duration) {
    return s.total.Load(), s.gagal.Load(), time.Duration(s.latMax.Load())
}
```

Diskusi yang diharapkan:

- Kenapa bukan `int64` biasa: race = bug, compiler boleh mengoptimasi, dan counter bisa kehilangan update.
- `Snapshot` **tidak** konsisten sebagai satu kesatuan: `gagal` bisa sedikit lebih baru dari `total`. Untuk metrik itu wajar. Jika harus konsisten (misalnya rasio yang tidak boleh > 1), pakai mutex atau snapshot immutable di balik `atomic.Pointer`.
- Contention di banyak core: sharding counter per-P/per-CPU atau library metrik yang sudah melakukannya.
- CAS loop untuk maksimum, bukan Load lalu Store.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Penalaran dengan rantai, bukan intuisi.** Untuk setiap "aman", tunjuk operasinya: "tulisan ini sequenced-before Unlock, Unlock synchronized-before Lock berikutnya, jadi pembaca melihatnya."
- **Tahu bahwa compiler dan CPU sama-sama mengatur ulang.** Menyebut store buffer dan optimasi compiler menunjukkan pemahaman, bukan hafalan.
- **Pragmatis.** Senior yang baik tahu teori, tapi di kode sehari-hari memilih alat yang paling sederhana: channel atau mutex dulu, atomic untuk counter/flag/pointer, lock-free yang rumit hanya jika profil membuktikan perlu.

**Red flag yang harus dihindari:**

- "Variabel `bool` itu atomik di CPU modern, jadi aman tanpa sync."
- "Saya beri `time.Sleep` supaya goroutine sempat menulis."
- "Race-nya benign, cuma statistik."
- Double-checked locking dengan baca tanpa lock.
- Menganggap `volatile` (dari Java/C) punya padanan di Go. Tidak ada; padanannya adalah atomic.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari kontrak: "Go menjamin sequential consistency untuk program bebas data race."
2. Identifikasi data bersama dan semua penulis/pembacanya.
3. Gambar rantai happens-before dengan panah antar goroutine.
4. Jika rantai putus, sebutkan konsekuensinya (nilai basi, objek setengah jadi, tulisan hilang, torn read) dan perbaikannya.
5. Tutup dengan verifikasi: "dan ini saya buktikan dengan test yang menjalankan banyak goroutine di bawah `-race`."

**Pertanyaan balik yang bagus:** "Untuk konfigurasi yang di-reload saat runtime, apakah tim kalian memakai copy-on-write dengan `atomic.Pointer` atau RWMutex?" Ini membuka diskusi trade-off yang menunjukkan kamu memahami pola publikasi aman.

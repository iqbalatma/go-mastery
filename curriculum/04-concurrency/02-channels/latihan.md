# Latihan: Channel: Semantik, Buffer & select

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/04-concurrency/02-channels/`.

**Aturan main:** semua test dijalankan dengan `-race` dan punya timeout, jadi implementasi yang terblok selamanya akan gagal dengan pesan jelas. Soal 2 dan Soal 5 memakai `testing/synctest`: di dalamnya, `time.Sleep`, `time.After`, dan `time.NewTimer` memakai **jam palsu** yang maju seketika saat semua goroutine sedang menunggu. Karena itu test bisa memeriksa durasi dengan tepat ("tepat 100ms") tanpa benar-benar menunggu.

Satu hal yang perlu diketahui tentang synctest: kalau saat test selesai masih ada goroutine milikmu yang terblok selamanya (misalnya menunggu channel yang tidak pernah ditutup), synctest akan panic dengan pesan `deadlock: main bubble goroutine has exited but blocked goroutines remain`. Itu tanda goroutine leak di implementasimu.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (`range`, `close`, comma ok, `select` + `default`). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — Kumpulkan ⭐

**Test:** `TestPemanasan01Kumpulkan`

Baca **semua** nilai dari `ch` sampai channel ditutup, lalu kembalikan sesuai urutan diterima.

```go
ch := make(chan int, 3)
ch <- 10
ch <- 20
close(ch)
Kumpulkan(ch) // [10 20] — isi buffer tetap terbaca setelah close
```

Channel yang langsung ditutup tanpa isi menghasilkan slice kosong (len 0).

<details><summary>Petunjuk</summary>

`for v := range ch { out = append(out, v) }`. Loop berhenti sendiri saat channel tertutup dan kosong. Untuk hasil kosong non-nil, mulai dengan `out := []int{}`. Test sebenarnya cukup memeriksa `len == 0`.

</details>

---

## Pemanasan 2 — CobaTerima ⭐

**Test:** `TestPemanasan02CobaTerima`

Coba baca satu nilai dari `ch` **tanpa menunggu**, dan laporkan statusnya:

| Keadaan `ch` | Hasil |
|---|---|
| Ada nilai (termasuk nilai `0`) | `(nilai, Ada)` |
| Terbuka tapi kosong, atau `nil` | `(0, Kosong)` |
| Tertutup dan buffer sudah habis | `(0, Tertutup)` |

```go
ch := make(chan int, 1)
CobaTerima(ch) // (0, Kosong)
ch <- 9
close(ch)
CobaTerima(ch) // (9, Ada)      — sisa buffer tetap terbaca
CobaTerima(ch) // (0, Tertutup)
```

<details><summary>Petunjuk</summary>

Gabungkan `select` + `default` (non-blocking) dengan comma ok:

```go
select {
case v, ok := <-ch:
    // ok == false → tertutup
default:
    // tidak ada yang siap
}
```

Channel nil di `select` tidak pernah siap, jadi otomatis jatuh ke `default`.

</details>

---

## Soal 1 — PingPong ⭐

**Test:** `TestSoal01PingPong`

Jalankan dua goroutine, `ping` dan `pong`, yang **bergantian** menambahkan namanya ke sebuah slice log, masing-masing `n` kali, dimulai dari ping:

```go
PingPong(2) // [ping pong ping pong]
PingPong(0) // [] (len 0)
```

Kedua goroutine menulis ke slice yang **sama** tanpa mutex. Apakah itu data race? Tidak, *jika* giliran diatur dengan channel unbuffered: kirim pada channel unbuffered memberi relasi *happens-before*, sehingga tulisan goroutine sebelumnya pasti terlihat oleh goroutine berikutnya. Race detector akan memeriksanya.

Fungsi harus menunggu kedua goroutine selesai, dan tidak boleh ada goroutine yang tersisa (test memeriksa jumlah goroutine).

<details><summary>Petunjuk</summary>

Pakai dua channel unbuffered `ping` dan `pong` sebagai "bola". Goroutine ping: tunggu bola di `ping`, tulis log, oper ke `pong`. Goroutine pong: tunggu di `pong`, tulis log, oper ke `ping`. `main` memulai dengan `ping <- struct{}{}`.

Hati-hati dengan oper terakhir: setelah pong yang ke-n, tidak ada lagi ping yang menunggu. Kalau pong tetap mengirim ke `ping`, ia terblok selamanya (leak). Lewati kiriman terakhir itu.

</details>

---

## Soal 2 — TerimaDenganTimeout ⭐⭐

**Test:** `TestSoal02TerimaDenganTimeout`

Tunggu satu nilai dari `ch`, paling lama `d`:

| Kejadian | Hasil |
|---|---|
| Nilai datang sebelum `d` | `(nilai, nil)` |
| `ch` ditutup sebelum ada nilai | `(0, ErrTertutup)` |
| `d` habis | `(0, ErrTimeout)` |

```go
TerimaDenganTimeout(ch, 100*time.Millisecond)
// nilai datang di 30ms  → (7, nil), return di 30ms
// tidak ada apa-apa     → (0, ErrTimeout), return tepat di 100ms
// ch ditutup di 10ms    → (0, ErrTertutup), return di 10ms
```

Test memeriksa waktu return dengan jam synctest, dan memeriksa error dengan `errors.Is`.

<details><summary>Petunjuk</summary>

`select` dengan dua case: `v, ok := <-ch` dan `<-timer.C`. Pakai `t := time.NewTimer(d)` + `defer t.Stop()` daripada `time.After(d)`. Test tidak memeriksa `Stop`, tapi ini kebiasaan yang baik (materi bagian 8): timer dilepas segera begitu fungsi return.

</details>

---

## Soal 3 — Gabung ⭐⭐

**Test:** `TestSoal03Gabung`

Teruskan semua nilai dari `a` dan `b` ke satu channel output. Output ditutup setelah **keduanya** ditutup dan semua nilai diteruskan.

```go
out := Gabung(a, b) // a mengirim 1,3,5 lalu close; b mengirim 2,4 lalu close
// out menghasilkan 1,2,3,4,5 dalam urutan apa pun, lalu ditutup
```

Syarat: **satu goroutine, satu `select`**. Ini pola channel nil dari materi bagian 5.

Test sengaja memakai nilai bukan nol. Kalau implementasimu terus membaca dari channel yang sudah tertutup, ia akan mengirim angka `0` tanpa henti, dan test mendeteksinya.

<details><summary>Petunjuk</summary>

```go
for a != nil || b != nil {
    select {
    case v, ok := <-a:
        if !ok { a = nil; continue }
        out <- v
    case ...
    }
}
```

Jangan lupa `defer close(out)` di awal goroutine.

</details>

---

## Soal 4 — Sinyal ⭐⭐

**Test:** `TestSoal04Sinyal`

Buat "pengumuman sekali jalan" yang bisa ditunggu banyak goroutine, seperti `ctx.Done()`:

- `BuatSinyal()` membuat sinyal baru.
- `Tunggu()` mengembalikan channel yang **sama** untuk semua pemanggil, dan ditutup saat `Kirim` dipanggil.
- `Kirim()` membangunkan **semua** penunggu. Boleh dipanggil berkali-kali dari banyak goroutine sekaligus tanpa panic. Hanya pemanggilan pertama yang mengembalikan `true`.

```go
s := BuatSinyal()
go func() { <-s.Tunggu(); fmt.Println("bangun A") }()
go func() { <-s.Tunggu(); fmt.Println("bangun B") }()
s.Kirim() // true, A dan B bangun
s.Kirim() // false, tidak panic
```

Test menjalankan 100 penunggu dan 50 pengirim bersamaan.

<details><summary>Petunjuk</summary>

`close` adalah satu-satunya operasi yang membangunkan semua penerima sekaligus. Masalahnya, `close` dua kali panic. Lindungi dengan `sync.Once`:

```go
type Sinyal struct {
    once sync.Once
    ch   chan struct{}
}
```

Untuk mengetahui apakah pemanggilan ini yang benar-benar menutup, set variabel lokal di dalam fungsi yang dijalankan `once.Do`. Alternatifnya `sync.Mutex` + flag `bool`. Jangan memakai `recover` untuk menelan panic close.

</details>

---

## Soal 5 — Batch ⭐⭐⭐

**Test:** `TestSoal05Batch`

Kelompokkan nilai dari `in` menjadi batch (slice) berukuran maksimal `size`. Batch dikirim saat:

1. isinya mencapai `size`, **atau**
2. sudah lewat `tunggu` sejak **nilai pertama** di batch itu diterima, **atau**
3. `in` ditutup (sisa batch dikirim, lalu output ditutup).

```go
out := Batch(in, 3, 100*time.Millisecond)
// kirim 1,2,3          → [1 2 3] segera
// kirim 4, tunggu 90ms, kirim 5 → [4 5] tepat 100ms setelah 4 datang
// idle lama            → tidak ada batch kosong
// kirim 7,8, close(in) → [7 8] segera, lalu out ditutup
```

Ini pola nyata untuk *bulk insert* ke database atau mengirim log/metrik: jangan kirim satu per satu, tapi juga jangan menahan data terlalu lama.

Aturan tambahan:

- Batch kosong tidak pernah dikirim.
- Setiap batch adalah slice baru. Test memeriksa bahwa batch yang sudah diterima tidak berubah saat batch berikutnya dibangun (ingat aliasing di topik Slice).
- `size <= 0` dianggap 1.

<details><summary>Petunjuk</summary>

Satu goroutine dengan `select` atas dua channel: `in` dan `timeout`. Kuncinya, `timeout` bertipe `<-chan time.Time` yang bernilai **nil** saat tidak ada batch berjalan (case-nya mati), lalu diisi `timer.C` saat nilai pertama masuk ke batch kosong.

Buat fungsi kecil `flush()` yang: menghentikan timer, men-set `timeout = nil`, mengirim `buf`, lalu `buf = nil` (supaya `append` berikutnya membuat backing array baru).

Saat `v, ok := <-in` mengembalikan `ok == false`: flush jika `len(buf) > 0`, lalu return (dengan `defer close(out)`).

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Ubah `Batch` supaya menerima `context.Context` dan berhenti (tanpa mengirim sisa) saat context dibatalkan. Bagaimana kamu menulis test-nya dengan synctest?
2. Tulis benchmark yang membandingkan `chan int` unbuffered, buffered 1, dan buffered 1024 untuk producer-consumer sederhana. Jelaskan hasilnya dengan algoritme `chansend` di materi bagian 2.
3. Implementasikan `Gabung` untuk N channel (`GabungBanyak(chs ...<-chan int)`). Bandingkan pendekatan satu goroutine per input + `WaitGroup` dengan `reflect.Select`.

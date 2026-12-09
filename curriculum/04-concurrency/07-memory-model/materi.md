# Go Memory Model & happens-before

Di topik sebelumnya kamu belajar bahwa data race itu bug dan race detector bisa menemukannya. Topik ini menjawab pertanyaan di baliknya: **kenapa** data race begitu berbahaya, padahal kodenya "terlihat benar"? Jawabannya ada di *Go Memory Model*, dokumen resmi yang menjelaskan kapan tulisan di satu goroutine **dijamin** terlihat oleh goroutine lain. Setelah memahaminya, kamu tidak lagi menebak-nebak "aman atau tidak", tapi bisa membuktikannya.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan kenapa goroutine lain belum tentu melihat tulisanmu, walaupun tulisan itu "sudah terjadi".
- **(Dasar)** Memakai channel, mutex, WaitGroup, Once, dan atomic sebagai "titik sinkronisasi" yang menjamin visibilitas.
- **(Dasar)** Mengenali busy-wait pada variabel biasa sebagai bug.
- Mendefinisikan happens-before dan menurunkannya untuk setiap primitif sinkronisasi.
- Menjelaskan kenapa di Go tidak ada "benign race", termasuk korupsi memori pada interface dan slice.
- Mengenali double-checked locking yang salah dan memperbaikinya.
- Menerbitkan (publish) objek dengan aman, termasuk pola copy-on-write dengan `atomic.Pointer`.
- Menjelaskan jaminan atomic di Go (sequentially consistent) dan reordering oleh compiler/CPU.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: buku catatan masing-masing

Bayangkan setiap goroutine bekerja di mejanya sendiri dengan **buku catatan pribadi**. Saat kamu menulis `x = 1`, kamu mungkin hanya menulisnya di buku catatanmu dulu. Kapan tulisan itu disalin ke **papan bersama** yang bisa dilihat orang lain? Tidak pasti. Bisa sekarang, bisa nanti, bisa urutannya tertukar dengan tulisan lain.

Ada satu cara untuk **memaksa** semuanya rapi: titik sinkronisasi. Misalnya kamu menyerahkan sebuah amplop (mengirim lewat channel) ke temanmu. Aturan kantornya: *sebelum menyerahkan amplop, semua catatanmu wajib disalin ke papan; dan setelah menerima amplop, temanmu wajib membaca papan terbaru.* Maka semua yang kamu tulis **sebelum** menyerahkan amplop pasti terlihat oleh temanmu **setelah** ia menerimanya.

Itulah inti memory model: **tanpa titik sinkronisasi, tidak ada jaminan apa pun soal apa yang dilihat goroutine lain.**

Kenapa dunia nyata seperti itu? Karena dua pihak boleh "mengatur ulang" kodemu demi kecepatan:

- **Compiler** boleh mengubah urutan, menggabungkan, atau bahkan menghapus baca/tulis, selama hasilnya sama **bagi satu goroutine**.
- **CPU** punya cache per core dan *store buffer*. Tulisan satu core bisa terlambat terlihat oleh core lain, dan urutannya bisa tampak berbeda.

### Contoh benar: sinkronisasi lewat channel

```go
var pesan string
selesai := make(chan struct{})
go func() {
    pesan = "halo dari goroutine" // (1) tulis
    close(selesai)                // (2) titik sinkronisasi
}()
<-selesai                         // (3) titik sinkronisasi
fmt.Println(pesan)                // (4) baca
```

Output (juga bersih dengan `-race`):

```
halo dari goroutine
```

Rantainya: (1) terjadi sebelum (2) karena berurutan di goroutine yang sama. (2) `close` terjadi sebelum (3) penerimaan yang selesai karena channel ditutup. (3) terjadi sebelum (4). Jadi (1) **happens-before** (4), dan `pesan` dijamin terlihat.

### Contoh salah: menunggu dengan variabel biasa

```go
var done bool

go func() {
    time.Sleep(10 * time.Millisecond)
    done = true
}()
for !done { // busy-wait pada bool biasa
}
fmt.Println("selesai")
```

Saat dicoba di laptop, program ini **kebetulan** berhenti dan mencetak `selesai`. Tapi dengan `go run -race`:

```
WARNING: DATA RACE
...
selesai
Found 1 data race(s)
exit status 66
```

Ini bukan sekadar "race detector cerewet". Compiler berhak menganggap `done` tidak berubah di dalam loop (karena tidak ada sinkronisasi) dan mengubahnya menjadi loop tanpa akhir. Di bagian Pendalaman kamu akan melihat compiler Go **benar-benar menghapus** tulisan seperti ini.

Perbaikan: pakai `atomic.Bool`, channel, atau `sync.WaitGroup`.

```go
var done atomic.Bool
go func() { done.Store(true) }()
for !done.Load() {
    runtime.Gosched()
}
```

(Untuk sekadar menunggu, channel atau WaitGroup lebih baik daripada busy-wait: tidak membakar CPU.)

### Titik sinkronisasi yang tersedia

| Alat | "A happens-before B" jika ... |
|---|---|
| Channel | A sebelum **kirim**, B setelah **terima** nilai itu. Atau A sebelum `close`, B setelah terima yang melihat channel tertutup. |
| `sync.Mutex` | A sebelum `Unlock`, B setelah `Lock` berikutnya. |
| `sync.WaitGroup` | A sebelum `Done`, B setelah `Wait` kembali. |
| `sync.Once` | A di dalam fungsi `Do`, B setelah `Do` mana pun kembali. |
| `sync/atomic` | A sebelum `Store`, B setelah `Load` yang membaca nilai dari `Store` itu. |
| Statement `go` | A sebelum `go f()`, B di dalam `f`. |

Sisanya, misalnya dua goroutine yang sama-sama membaca dan menulis variabel biasa tanpa alat di atas, **tidak punya jaminan apa pun**.

### Inisialisasi sekali dengan sync.OnceValue

Pola "muat konfigurasi sekali, pakai di mana-mana" sangat umum. Go 1.21 menyediakan `sync.OnceValue`:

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

Output:

```
membaca file config...
postgres://localhost/app
```

Fungsi hanya dijalankan sekali walau dipanggil dari tiga goroutine bersamaan, dan semua pemanggil melihat `Config` yang sudah terisi penuh.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Memory model** | Aturan resmi tentang kapan tulisan di satu goroutine dijamin terlihat oleh goroutine lain. |
| **Happens-before** | Relasi urutan yang dijamin: jika A happens-before B, efek A terlihat oleh B. |
| **Sinkronisasi** | Operasi (channel, lock, atomic, ...) yang menciptakan relasi happens-before antar goroutine. |
| **Visibilitas** | Apakah sebuah tulisan bisa dilihat oleh goroutine lain. |
| **Reordering** | Perubahan urutan baca/tulis oleh compiler atau CPU demi kecepatan. |
| **Store buffer** | Antrean tulisan di dalam CPU core sebelum masuk cache bersama. Penyebab tulisan "terlambat" terlihat. |
| **Atomic** | Operasi tak terbagi yang juga berfungsi sebagai titik sinkronisasi. |
| **Busy-wait** | Loop yang terus memeriksa kondisi sampai berubah. |
| **Publikasi (publish)** | Membuat objek yang baru dibuat bisa dilihat goroutine lain. |
| **Sequential consistency (SC)** | Semua goroutine melihat semua operasi dalam satu urutan global yang sama, konsisten dengan urutan di tiap goroutine. |
| **Torn read** | Membaca nilai multi-word yang "setengah lama setengah baru" karena race. |

### Cek pemahaman

**1.** Goroutine A menulis `x = 5`, lalu `time.Sleep(time.Second)`, lalu goroutine B membaca `x`. Apakah B dijamin melihat 5?

<details><summary>Jawaban</summary>

**Tidak.** `time.Sleep` bukan titik sinkronisasi. Memory model tidak berbicara soal waktu, hanya soal relasi happens-before. Kode ini tetap data race. Dalam praktiknya mungkin "berhasil", tapi tidak ada jaminan dan race detector akan melaporkannya.

</details>

**2.** Kenapa `<-selesai` setelah `close(selesai)` menjamin `pesan` terlihat?

<details><summary>Jawaban</summary>

Karena memory model menjamin `close` pada channel happens-before penerimaan yang melihat channel tertutup. Tulisan `pesan` terjadi sebelum `close` di goroutine yang sama, dan pembacaan terjadi setelah `<-selesai` di main. Rantai ini membuat tulisan happens-before pembacaan.

</details>

**3.** Apa salahnya busy-wait `for !done {}` pada `bool` biasa, selain membakar CPU?

<details><summary>Jawaban</summary>

Itu data race. Compiler boleh membaca `done` sekali saja di luar loop (karena tanpa sinkronisasi ia boleh berasumsi tidak ada goroutine lain yang mengubahnya), sehingga loop bisa berjalan selamanya. Bahkan jika berhenti, tidak ada jaminan data lain yang ditulis sebelum `done = true` sudah terlihat. Pakai `atomic.Bool`, channel, atau WaitGroup.

</details>

**4.** Setelah `wg.Wait()` kembali, apakah aman membaca slice hasil yang diisi oleh goroutine-goroutine (`hasil[i] = ...`) tanpa mutex?

<details><summary>Jawaban</summary>

Ya. Setiap goroutine menulis sebelum `wg.Done()`, dan `Done` happens-before `Wait` kembali. Jadi semua tulisan terlihat setelah `Wait`. Yang **tidak** aman adalah membaca `hasil` sebelum `Wait` selesai.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa memory model dibutuhkan

Tanpa aturan, setiap compiler dan setiap CPU bebas menentukan sendiri apa yang terlihat. Memory model adalah **kontrak** antara kamu, compiler, dan runtime:

> *Jika programmu bebas data race, ia akan berperilaku seolah-olah semua goroutine berjalan bergantian satu per satu (sequentially consistent). Jika tidak, hasilnya bisa apa saja dalam batas tertentu.*

Ini disebut jaminan **DRF-SC** (data-race-free → sequentially consistent). Kontrak ini memberi compiler dan CPU kebebasan mengoptimasi kode di dalam satu goroutine, selama titik sinkronisasi dihormati.

### Di mana reordering terjadi

```
   kode Go               compiler                CPU (core 1)            memori bersama
 ┌──────────┐        ┌──────────────┐        ┌────────────────────┐     ┌─────────────┐
 │ x = 1    │  ───►  │ boleh tukar  │  ───►  │ x=1 → store buffer │ ──► │  x = ?      │
 │ r1 = y   │        │ urutan baca/ │        │ baca y dari cache  │     │  y = ?      │
 └──────────┘        │ tulis, hapus │        │ (sebelum x=1 keluar│     └─────────────┘
                     │ tulis "mati" │        │  dari buffer!)     │            ▲
                     └──────────────┘        └────────────────────┘            │
                                              core 2 melakukan hal yang sama ──┘
```

Keduanya hanya menjaga satu hal: **satu goroutine** tidak bisa membedakan kode yang diatur ulang dari kode aslinya. Goroutine lain bisa.

### Bukti 1: hasil yang "mustahil" (store buffer litmus test)

Dua goroutine dijalankan bersamaan berkali-kali, dimulai dari `x = y = 0`:

```
goroutine 1:  x = 1;  r1 = y
goroutine 2:  y = 1;  r2 = x
```

Kalau eksekusi selalu bergantian (sequentially consistent), minimal salah satu dari `r1`, `r2` pasti bernilai 1, karena salah satu tulisan pasti terjadi lebih dulu. Hasil `r1 == 0 && r2 == 0` "mustahil".

Program pengujinya menjalankan kedua goroutine secara bersamaan 50.000 kali (memakai penghalang atomic agar keduanya mulai berbarengan). Dengan `x, y, r1, r2` sebagai `int` biasa, di Go 1.26 darwin/arm64 (Apple Silicon, GOMAXPROCS 4):

```
r1==0 && r2==0 terjadi 49963 dari 50000 kali
```

Hampir **selalu** "mustahil"! Setiap core menaruh tulisannya di store buffer lalu langsung membaca nilai lama variabel yang lain. Program yang sama dengan `atomic.Int32` untuk keempat variabel:

```
r1==0 && r2==0 terjadi 0 dari 50000 kali
```

Angka persisnya bergantung pada mesin (di x86 hasil ini lebih jarang muncul tapi tetap mungkin), dan program pertama tentu saja dilaporkan sebagai data race oleh `-race`. Pelajarannya: **urutan di source code tidak menjamin urutan yang dilihat goroutine lain**.

### Bukti 2: compiler menghapus tulisan

```go
var b Bentuk

func main() {
    kotak := &Kotak{sisi: 3}  // Luas() = 9
    nama := &Nama{s: "halo"}  // Luas() = 4
    b = kotak
    go func() {
        for i := 0; ; i++ {
            if i%2 == 0 {
                b = kotak
            } else {
                b = nama
            }
        }
    }()
    hitung := map[int]int{}
    // ... selama 3 detik: hitung[b.Luas()]++ ...
    fmt.Println(hitung)
}
```

Kamu mungkin berharap melihat campuran 9 dan 4. Output-nya:

```
map[9:713000001]
```

Goroutine penulis tidak pernah terlihat menulis apa pun. Kenapa? Lihat assembly-nya (`go build -gcflags=-S`):

```
main.main.func1 STEXT size=16 ...
	0x0000 00000 (main.go:25)	HINT	$0
	0x0004 00004 (main.go:1)	JMP	0
```

Seluruh isi goroutine penulis dikompilasi menjadi **loop kosong**. Loop itu tidak punya titik sinkronisasi dan tidak pernah berakhir, sehingga tidak ada goroutine yang secara sah bisa mengamati tulisannya. Compiler boleh membuangnya. Ini legal menurut memory model, karena programnya punya data race.

> Detail optimasi seperti ini berubah antar versi compiler. Jangan pernah mengandalkan "di versi ini kebetulan jalan".

---

## 2. Definisi formal happens-before

Memory model Go (versi revisi 2022, go.dev/ref/mem) membangun relasi dari dua bagian:

1. **Sequenced-before**: di dalam satu goroutine, urutan program. `a := 1; b := a` → tulis `a` sequenced-before baca `a`.
2. **Synchronized-before**: antar goroutine, dibuat oleh operasi sinkronisasi. Contoh: sebuah `Unlock` synchronized-before `Lock` berikutnya.

**Happens-before** adalah gabungan transitif keduanya:

```
G1:  w = tulis x ──sequenced-before──► Unlock(mu)
                                          │
                                synchronized-before
                                          ▼
G2:                                    Lock(mu) ──sequenced-before──► r = baca x

        ⇒  w happens-before r  ⇒  r dijamin melihat w (atau tulisan yang lebih baru)
```

**Data race** didefinisikan sebagai: tulis ke sebuah lokasi memori yang terjadi bersamaan dengan baca atau tulis lain ke lokasi yang sama, di mana keduanya tidak terurut oleh happens-before (dan tidak keduanya atomic).

Perhatikan apa yang **tidak** ada di definisi: waktu. "Terjadi 1 detik sebelumnya" tidak berarti apa-apa. Yang ada hanya rantai sinkronisasi.

---

## 3. Aturan setiap primitif

Ringkasan dari memory model, dengan contoh pemakaiannya:

### Statement go dan akhir goroutine

- `go f()` happens-before `f` mulai berjalan. Jadi argumen dan variabel yang disiapkan sebelum `go` terlihat oleh `f`.
- **Akhir goroutine tidak menjamin apa pun.** Goroutine yang selesai tidak otomatis "menerbitkan" tulisannya:

```go
var a string
go func() { a = "halo" }()
print(a) // bisa "" selamanya; compiler bahkan boleh membuang tulisan a
```

Harus ada sinkronisasi eksplisit (channel, WaitGroup, ...) untuk menunggu dan melihat hasil goroutine.

### Channel

1. Pengiriman ke channel happens-before penerimaan yang **selesai** untuk nilai itu.
2. `close(ch)` happens-before penerimaan yang mengembalikan nilai nol karena channel tertutup.
3. Untuk channel **tanpa buffer**: penerimaan happens-before pengiriman yang bersesuaian **selesai**. (Pengirim tahu penerima sudah mengambil.)
4. Untuk channel dengan kapasitas C: penerimaan ke-k happens-before pengiriman ke-(k+C) selesai.

Aturan 4 adalah dasar semaphore dengan channel ber-buffer:

```go
sem := make(chan struct{}, 3) // maksimal 3 pekerjaan bersamaan
for _, j := range jobs {
    go func() {
        sem <- struct{}{} // pengiriman ke-(k+3) menunggu penerimaan ke-k
        kerja(j)
        <-sem
    }()
}
```

### sync.Mutex dan sync.RWMutex

- Untuk `Mutex`: pemanggilan `Unlock` ke-n happens-before `Lock` ke-m kembali, untuk n < m.
- Untuk `RWMutex`: `Unlock` (tulis) happens-before `RLock` berikutnya kembali, dan `RUnlock` happens-before `Lock` berikutnya kembali.

Semua yang ditulis di dalam critical section terlihat oleh siapa pun yang mengunci berikutnya.

### sync.Once

- Satu-satunya pemanggilan `f` di `once.Do(f)` happens-before `once.Do(f)` mana pun **kembali**.

Ini yang membuat `sync.Once`, `sync.OnceFunc`, `sync.OnceValue`, dan `sync.OnceValues` aman untuk inisialisasi malas.

### sync/atomic

- Jika efek operasi atomic A diamati oleh operasi atomic B, maka A synchronized-before B.
- **Semua operasi atomic dalam program berperilaku seolah-olah dieksekusi dalam satu urutan global yang sequentially consistent.**

### sync.WaitGroup, sync.Cond, context, dan lainnya

- `wg.Done()` happens-before `wg.Wait()` yang dibangunkannya kembali (didokumentasikan di paket `sync`).
- `cond.Signal/Broadcast` + mutex-nya memberi jaminan lewat mutex.
- `context`: pembatalan menutup channel `Done()`, jadi aturan `close` berlaku. Tulisan sebelum `cancel()` terlihat oleh yang menerima dari `ctx.Done()`.
- `sync.Map`, `sync.Pool`: didokumentasikan sebagai titik sinkronisasi (misalnya `Store` synchronized-before `Load` yang melihat nilainya).

---

## 4. Tidak ada "benign race" di Go

Di beberapa bahasa, programmer kadang berargumen: "race pada flag `bool` atau counter statistik itu tidak berbahaya, paling-paling nilainya sedikit basi." Di Go, argumen ini **salah** karena tiga alasan.

### a. Compiler boleh berasumsi tidak ada race

Seperti Bukti 2 di atas, compiler boleh menghapus tulisan, membaca sekali di luar loop, atau menggabungkan tulisan. Program dengan race tidak hanya "melihat nilai basi", tapi bisa berperilaku dengan cara yang tidak masuk akal secara source code.

### b. Nilai multi-word bisa robek (torn) dan merusak memori

Memory model Go secara eksplisit menyebut: race pada nilai yang lebih besar dari satu word mesin, seperti **interface** (2 word: tipe + data), **string** (2 word: pointer + panjang), **slice** (3 word: pointer + len + cap), dan **map/struct**, bisa menghasilkan nilai yang tidak berasal dari satu tulisan mana pun.

```
interface Bentuk = [ itab* | data* ]

penulis:   b = kotak  →  [ itab(*Kotak) | &kotak ]
           b = nama   →  [ itab(*Nama)  | &nama  ]

pembaca bisa melihat:     [ itab(*Kotak) | &nama ]   ← robek!
                                  │           │
               memanggil (*Kotak).Luas   pada memori milik Nama
               → membaca pointer string sebagai "sisi" → angka sampah / crash
```

Untuk slice, pembaca bisa mendapat pointer ke array pendek dengan `len` milik array panjang. Bounds check memakai `len` yang salah itu, sehingga program membaca atau **menulis** memori di luar array. Ini bukan lagi "nilai basi", ini **korupsi memori**: Go yang biasanya memory-safe kehilangan jaminan itu ketika ada data race.

Apakah tearing benar-benar muncul bergantung pada arsitektur dan kode mesin yang dihasilkan. Pada percobaan di Apple Silicon (arm64), compiler memuat interface dengan satu instruksi `LDP` (load pair) dan tearing tidak teramati dalam beberapa detik, sedangkan versi lain dari programnya justru kehilangan seluruh tulisan (Bukti 2). Karena kamu tidak bisa memilih perilaku mana yang kamu dapat, satu-satunya sikap yang aman: **semua data race adalah bug**.

### c. Race detector menganggapnya bug

Test dengan `-race` akan gagal, CI merah. Dan itu benar.

> Satu-satunya pengecualian yang disetujui adalah **atomic**. Kalau kamu memang ingin flag atau counter tanpa lock, pakai `atomic.Bool` / `atomic.Int64`. Biayanya sangat kecil.

---

## 5. Double-checked locking yang salah

Pola ini terlihat cerdas: hindari lock di jalur cepat, kunci hanya saat inisialisasi.

```go
var (
    mu   sync.Mutex
    inst *Config
)

func Get() *Config {
    if inst == nil { // ❌ baca TANPA lock
        mu.Lock()
        if inst == nil {
            inst = &Config{DSN: "postgres://..."}
        }
        mu.Unlock()
    }
    return inst
}
```

Dijalankan dengan dua goroutine dan `-race`:

```
WARNING: DATA RACE
Read at 0x0001048849c0 by goroutine 7:
      .../main.go:16 +0x28
Previous write at 0x0001048849c0 by goroutine 8:
      .../main.go:19 +0xa8
...
```

Baris 16 adalah `if inst == nil` (tanpa lock), baris 19 adalah `inst = &Config{...}`.

Masalah sebenarnya lebih dari sekadar laporan: pembaca di jalur cepat **tidak punya happens-before** dengan penulis. Ia bisa melihat pointer `inst` yang sudah non-nil, tapi **field di dalamnya belum terlihat** (karena tulisan field dan tulisan pointer bisa diatur ulang). Hasilnya `Config` dengan `DSN == ""`, kadang-kadang, di mesin tertentu.

```
penulis:  [1] alokasi Config   [2] tulis DSN   [3] tulis inst = ptr
          (CPU/compiler boleh membuat [3] terlihat sebelum [2])
pembaca:                            lihat inst != nil ──► baca DSN = ""  ❌
```

Perbaikan, dari yang paling disarankan:

```go
// 1. sync.OnceValue (Go 1.21+)
var getConfig = sync.OnceValue(func() *Config {
    return &Config{DSN: "postgres://..."}
})

// 2. sync.Once
var once sync.Once
func Get() *Config {
    once.Do(func() { inst = &Config{DSN: "postgres://..."} })
    return inst
}

// 3. atomic.Pointer, jika memang butuh jalur cepat tanpa Once
var p atomic.Pointer[Config]
func Get() *Config {
    if c := p.Load(); c != nil {
        return c
    }
    mu.Lock()
    defer mu.Unlock()
    if c := p.Load(); c != nil {
        return c
    }
    c := &Config{DSN: "postgres://..."}
    p.Store(c) // Store menerbitkan c beserta semua field-nya
    return c
}
```

`sync.Once` sendiri diimplementasikan dengan double-checked locking yang **benar**: jalur cepatnya memakai `atomic.Load` pada flag `done`, dan jalur lambatnya memakai mutex lalu `atomic.Store` setelah `f` selesai.

---

## 6. Publikasi objek yang aman

"Publikasi" adalah momen ketika objek yang baru dibuat menjadi terjangkau oleh goroutine lain. Aturannya sederhana:

> **Selesaikan inisialisasi dulu, baru terbitkan lewat titik sinkronisasi. Setelah diterbitkan, jangan diubah lagi (atau ubah hanya di bawah lock yang sama).**

Cara menerbitkan yang aman:

- Kirim pointer lewat channel.
- Simpan di bawah mutex yang juga dipakai pembaca.
- `atomic.Pointer[T].Store`.
- Inisialisasi di `init()` atau variabel package sebelum goroutine lain dimulai (`go` statement memberi happens-before).
- `sync.Once` / `OnceValue`.

### Pola copy-on-write untuk konfigurasi

Sering dipakai untuk konfigurasi, feature flag, atau tabel routing yang **sering dibaca dan jarang diganti**:

```go
type Flags struct {
    p atomic.Pointer[map[string]bool]
}

func (f *Flags) Aktif(nama string) bool {
    m := f.p.Load()
    return m != nil && (*m)[nama]
}

func (f *Flags) Ganti(baru map[string]bool) {
    salinan := maps.Clone(baru) // jangan simpan map milik pemanggil
    f.p.Store(&salinan)         // terbitkan versi baru; versi lama tidak pernah diubah
}
```

```
pembaca ─► Load() ─► map v1 (beku) ─► baca dengan bebas, tanpa lock
                      ▲
penulis: buat map v2 ─┴─ Store(&v2) ─► pembaca berikutnya melihat v2
                         v1 di-GC setelah tidak ada pembaca yang memegangnya
```

Kelebihannya: pembacaan sama sekali tanpa lock dan selalu melihat versi yang **konsisten** (semua kunci dari versi yang sama). Kekurangannya: setiap perubahan menyalin seluruh map, dan jika ada dua penulis bersamaan, salah satu perubahan bisa hilang (pakai mutex di sisi penulis, atau loop `CompareAndSwap`).

Jebakan yang membatalkan semua jaminan ini: **mengubah map yang sudah diterbitkan.**

```go
m := *f.p.Load()
m["fitur-baru"] = true // ❌ data race dengan semua pembaca; fatal error: concurrent map read and map write
```

Soal 2 di Latihan menguji pola ini.

---

## 7. Atomic di Go

### Jaminannya: sequentially consistent

Berbeda dengan C++ yang punya `memory_order_relaxed`, `acquire`, `release`, dan seterusnya, **semua operasi atomic Go bersifat sequentially consistent**. Kamu tidak memilih ordering. Ini lebih sederhana dan cukup cepat untuk hampir semua kebutuhan, dan itulah yang membuat litmus test di bagian 1 memberi 0 kejadian dengan atomic.

Konsekuensinya, atomic bisa dipakai untuk **menerbitkan data non-atomic**, asalkan urutannya benar:

```go
// produsen                          // konsumen
buf[i] = v          // data biasa    if tail.Load() > i {      // atomic
tail.Store(i + 1)   // atomic            v := buf[i]           // data biasa: aman
                                     }
```

Tulisan `buf[i]` sequenced-before `Store`, `Store` synchronized-before `Load` yang melihatnya, dan `Load` sequenced-before baca `buf[i]`. Ini dasar antrean lock-free SPSC di Soal 5.

### Tipe atomic (Go 1.19+)

```go
var n atomic.Int64
n.Add(1)
n.Load()
n.CompareAndSwap(old, new)

var p atomic.Pointer[Config]
var ok atomic.Bool
```

Lebih disarankan daripada fungsi lama `atomic.AddInt64(&x, 1)` karena:

- Tidak bisa diakses secara non-atomic secara tidak sengaja (fieldnya tersembunyi).
- `atomic.Int64` dan `atomic.Uint64` otomatis ter-align 8 byte, bahkan di arsitektur 32-bit. Dengan fungsi lama, `int64` di struct yang tidak ter-align akan panic di 386/ARM 32-bit.
- `go vet` (copylocks) memperingatkan jika struct berisi tipe atomic disalin.

### Jebakan atomic

1. **Mencampur akses atomic dan biasa** pada variabel yang sama adalah data race.
2. **Dua operasi atomic bukan satu operasi atomic.** Check-then-act dengan `Load` lalu `Store` tetap salah:

```go
// ❌ maksimum bisa TURUN: G1 Load 5, G2 Store 10, G1 Store 7
if x > m.Load() {
    m.Store(x)
}

// ✅ loop CAS
for {
    cur := m.Load()
    if x <= cur || m.CompareAndSwap(cur, x) {
        return
    }
}
```

3. **Atomic pada beberapa variabel tidak atomik sebagai kelompok.** Jika `count` dan `sum` harus konsisten satu sama lain, pakai mutex, atau simpan keduanya dalam satu struct immutable di balik `atomic.Pointer`.
4. **Contention.** Satu `atomic.Int64` yang di-`Add` oleh puluhan core sekaligus bisa lebih lambat dari yang dikira karena cache line berpindah-pindah antar core. Untuk counter metrik yang sangat panas, sharding per-CPU (seperti yang dilakukan library metrik) mengurangi ini.

---

## 8. Reordering yang tidak bisa diandalkan

Kode-kode berikut **terlihat** benar dan sering "berhasil" di laptop, tapi tidak dijamin:

```go
// 1. Flag biasa sebagai sinyal "data siap"
data = muat()
siap = true            // ❌ pembaca bisa melihat siap==true sebelum data

// 2. Sleep sebagai sinkronisasi
go isi(&hasil)
time.Sleep(100 * time.Millisecond) // ❌ waktu bukan happens-before
pakai(hasil)

// 3. Membaca len slice yang sedang di-append goroutine lain
for len(antrian) == 0 { } // ❌ race pada header slice; bisa loop selamanya

// 4. "Saya hanya membaca, jadi aman"
// Membaca tanpa sinkronisasi saat ada SATU penulis tetap data race.
```

Dan beberapa hal yang sering diduga salah padahal **aman**:

```go
// A. Goroutine menulis index berbeda, dibaca setelah wg.Wait()  ✅
// B. Data diinisialisasi sebelum `go f()`, dibaca di f            ✅
// C. Banyak goroutine hanya MEMBACA data yang tidak pernah ditulis lagi
//    setelah diterbitkan dengan aman                               ✅
// D. Menulis ke field struct BERBEDA dari goroutine berbeda       ✅ (lokasi memori berbeda)
//    (tapi bukan bit field, dan perhatikan false sharing untuk performa)
```

---

## 9. Checklist best practice

1. **Jangan pernah berargumen dengan waktu.** "Pasti sudah selesai karena sudah 1 detik" bukan sinkronisasi.
2. **Setiap data bersama harus punya cerita happens-before** yang bisa kamu tunjukkan: channel apa, lock apa, atomic apa.
3. **Tidak ada benign race.** Flag dan counter pakai `atomic.Bool` / `atomic.Int64`.
4. **Inisialisasi malas pakai `sync.OnceValue` / `sync.Once`**, bukan double-checked locking buatan sendiri.
5. **Terbitkan objek setelah selesai diinisialisasi**, dan perlakukan sebagai immutable setelahnya. Copy-on-write + `atomic.Pointer` untuk data yang sering dibaca.
6. **Pakai tipe atomic (`atomic.Int64`, `atomic.Pointer[T]`)**, bukan fungsi lama, dan jangan campur dengan akses biasa.
7. **Operasi gabungan butuh CAS loop atau mutex.** Dua atomic berurutan tidak atomik.
8. **Busy-wait hampir selalu salah alat.** Pakai channel, WaitGroup, atau `sync.Cond`.
9. **`go test -race` di CI** adalah alat verifikasi memory model yang paling praktis.

---

## Ringkasan

- Compiler dan CPU mengatur ulang baca/tulis demi kecepatan. Satu goroutine tidak bisa melihat perbedaannya, goroutine lain bisa.
- **Happens-before** = urutan program di dalam goroutine + sinkronisasi antar goroutine (channel, mutex, Once, WaitGroup, atomic, `go`). Waktu tidak termasuk.
- Kontrak DRF-SC: program bebas data race berperilaku sequentially consistent. Program dengan race tidak punya jaminan itu.
- Tidak ada benign race di Go: compiler boleh menghapus tulisan (terbukti di loop penulis yang dikompilasi menjadi `JMP 0`), dan race pada interface/string/slice bisa merobek nilai dan merusak memori.
- Double-checked locking dengan baca tanpa lock itu salah. Pakai `sync.OnceValue`, `sync.Once`, atau `atomic.Pointer`.
- Publikasi aman: inisialisasi penuh, terbitkan lewat sinkronisasi, lalu jangan diubah. Copy-on-write dengan `atomic.Pointer` untuk data yang sering dibaca.
- Semua atomic Go sequentially consistent. Atomic bisa menerbitkan data biasa, tapi dua operasi atomic berurutan tidak atomik: pakai CAS loop.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

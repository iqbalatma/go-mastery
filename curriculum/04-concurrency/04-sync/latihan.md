# Latihan: sync: Mutex, RWMutex, Once, Cond, Pool & atomic

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/04-concurrency/04-sync/`.

**Aturan main:**

- Semua test dijalankan dengan `-race`. Kode yang hasilnya "kebetulan benar" tapi punya data race akan gagal.
- Semua method memakai **receiver pointer**. Jalankan juga `go vet ./curriculum/04-concurrency/04-sync/` untuk memastikan tidak ada lock yang tersalin.
- Soal 4 dan Soal 5 memakai `testing/synctest`. Di dalamnya, `synctest.Wait()` menunggu sampai semua goroutine sedang menunggu (misalnya di `sync.Cond.Wait` atau channel), sehingga test bisa memeriksa "goroutine ini **masih** terblok" secara deterministik. Jam palsu juga membuat durasi bisa diperiksa dengan tepat.

**Mulai dari sini:** dua soal **Pemanasan** melatih `Mutex` dan `Once` dari bagian 🌱 Dasar. Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — Saldo ⭐

**Test:** `TestPemanasan01Saldo`

Rekening yang aman dipakai banyak goroutine. Zero value siap pakai.

```go
var s Saldo
s.Setor(100)
s.Tarik(30) // true, saldo 70
s.Tarik(71) // false, saldo tetap 70
s.Nilai()   // 70
```

Test menjalankan 100 `Setor(10)` dan 100 `Tarik(15)` secara bersamaan, lalu memeriksa: saldo akhir = 1000 − 15 × (jumlah `Tarik` yang berhasil), dan **tidak pernah negatif**.

<details><summary>Petunjuk</summary>

Struct berisi `mu sync.Mutex` dan `n int64`. Di `Tarik`, **pemeriksaan saldo dan pengurangannya harus berada di dalam satu lock** (check-then-act, materi bagian 1). Kalau kamu menulis `if s.Nilai() >= n { s.kurangi(n) }` dengan dua lock terpisah, dua goroutine bisa lolos pemeriksaan bersamaan dan saldo menjadi negatif.

</details>

---

## Pemanasan 2 — MuatSekali ⭐

**Test:** `TestPemanasan02MuatSekali`

Bungkus fungsi `load` supaya hanya dijalankan **sekali**, saat pertama kali dibutuhkan.

```go
get := MuatSekali(func() (string, error) {
    fmt.Println("membaca config...")
    return "dsn=postgres://db", nil
})
// belum ada yang tercetak (lazy)
get() // "membaca config..." tercetak, lalu ("dsn=postgres://db", nil)
get() // ("dsn=postgres://db", nil), tanpa membaca ulang
```

- 50 goroutine memanggil `get()` bersamaan: `load` tetap hanya dipanggil sekali, dan semuanya mendapat hasil yang sama.
- Jika `load` mengembalikan error, error itu juga disimpan dan dikembalikan ke setiap pemanggil.

<details><summary>Petunjuk</summary>

Ada fungsi di paket `sync` (Go 1.21+) yang persis melakukan ini dalam satu baris. Lihat materi Dasar bagian `sync.Once` dan Pendalaman bagian 4. Sebagai latihan, coba juga tulis versi manual dengan `sync.Once` dan dua variabel yang ditangkap closure.

</details>

---

## Soal 1 — Statistik dengan atomic ⭐⭐

**Test:** `TestSoal01Statistik`

Kumpulkan metrik request dari banyak goroutine **tanpa mutex**, hanya dengan tipe `sync/atomic`.

```go
var s Statistik
s.Catat(120*time.Millisecond, nil)
s.Catat(300*time.Millisecond, errors.New("timeout"))
s.Catat(80*time.Millisecond, nil)
s.Snapshot() // {Request: 3, Error: 1, MaksLatensi: 300ms}
```

Test menjalankan 50 goroutine × 200 `Catat` dan memeriksa hasilnya tepat.

Pertanyaan untuk dipikirkan: `Snapshot` membaca tiga nilai atomic secara terpisah. Apakah hasilnya selalu konsisten satu sama lain jika dipanggil **sambil** `Catat` berjalan? Kapan itu masalah, dan kapan tidak?

<details><summary>Petunjuk</summary>

Tiga field `atomic.Int64`. `Request` dan `Error` cukup `Add(1)`. Untuk maksimum, pakai **CAS loop** dari materi bagian 9: baca nilai sekarang, jika latensi baru tidak lebih besar selesai, jika lebih besar coba `CompareAndSwap`, dan ulangi jika gagal. `time.Duration` adalah `int64`, jadi bisa dikonversi bolak-balik.

</details>

---

## Soal 2 — ConfigStore: copy-on-write ⭐⭐

**Test:** `TestSoal02ConfigStore`

Konfigurasi yang dibaca di **setiap request** tapi diperbarui sesekali (hot reload).

```go
s := NewConfigStore(Config{Versi: 1, Fitur: map[string]bool{"dark": true}})
cfg := s.Load() // lock-free

s.Update(func(lama Config) Config {
    fitur := maps.Clone(lama.Fitur)
    fitur["beta"] = true
    return Config{Versi: lama.Versi + 1, Fitur: fitur}
})
```

- `Load` tidak boleh memakai mutex: pakai `atomic.Pointer[Config]`.
- 100 `Update` bersamaan **tidak boleh saling menimpa**: versi akhir harus tepat 100 dan ke-100 fitur ada.
- Config yang sudah pernah di-`Load` tidak boleh berubah (test menyimpan pointer awal dan memeriksanya di akhir, sementara pembaca lain membaca map-nya terus-menerus di bawah race detector).

<details><summary>Petunjuk</summary>

`Update` adalah CAS loop atas pointer: `lama := s.p.Load()`, `baru := f(*lama)`, lalu `s.p.CompareAndSwap(lama, &baru)`. Jika gagal (ada update lain yang masuk duluan), ulangi dengan config terbaru. Itulah sebabnya `f` boleh dipanggil lebih dari sekali dan harus bebas efek samping.

Kenapa tidak cukup `s.p.Store(&baru)`? Dua goroutine bisa membaca config yang sama, masing-masing menambah satu fitur, lalu yang menyimpan belakangan menghapus hasil yang pertama.

</details>

---

## Soal 3 — BufPool ⭐⭐

**Test:** `TestSoal03BufPool`

Bungkus `sync.Pool` untuk `*bytes.Buffer` dengan aturan materi bagian 7:

- `Ambil()` selalu mengembalikan buffer **kosong** (`Len() == 0`), tidak pernah nil. Zero value `BufPool` siap pakai.
- `Kembalikan(b)` membuang buffer dengan `Cap() > MaksKapasitas` (64 KB). `nil` diabaikan.
- `Gabung(p, parts, sep)` menyambung string memakai buffer dari pool, seperti `strings.Join`.

```go
var p BufPool
b := p.Ambil()
b.WriteString("data request sebelumnya")
p.Kembalikan(b)
p.Ambil().Len() // 0, bukan sisa data request sebelumnya

Gabung(&p, []string{"a", "b", "c"}, ", ") // "a, b, c"
```

<details><summary>Petunjuk</summary>

Field `pool sync.Pool` tanpa `New`: zero value-nya tetap bisa dipakai, dan `Get()` mengembalikan `nil` saat kosong. Di `Ambil`, lakukan type assertion dengan comma ok: `b, ok := p.pool.Get().(*bytes.Buffer)`. Jika tidak ok, buat `new(bytes.Buffer)`. Di `Kembalikan`, `Reset()` sebelum `Put`. Di `Gabung`, `defer p.Kembalikan(b)` aman karena `b.String()` menyalin isi buffer menjadi string baru sebelum buffer dikembalikan.

</details>

---

## Soal 4 — Memo: hitung sekali per key ⭐⭐⭐

**Test:** `TestSoal04Memo`

Cache generik yang menghitung nilai dengan `compute` saat key belum ada.

```go
var m Memo[string, User]
u, err := m.Get("user:42", func(k string) (User, error) {
    return db.LoadUser(ctx, 42) // lambat
})
```

Syaratnya (semua diuji dengan synctest):

| Skenario | Harapan |
|---|---|
| 50 goroutine `Get` key yang sama bersamaan, compute 10ms | compute dipanggil **sekali**, semua mendapat hasil sama, selesai tepat 10ms |
| `Get` berikutnya untuk key yang sama | tidak menghitung ulang |
| 10 key **berbeda** bersamaan, compute 10ms | selesai tepat **10ms** (paralel), bukan 100ms |
| compute mengembalikan error | semua yang sedang menunggu mendapat error itu, tapi `Get` berikutnya menghitung ulang |

Ini mekanisme yang sama dengan `singleflight` + cache, dan mencegah *cache stampede*: 1.000 request untuk key yang sama saat cache kosong hanya memicu satu query database.

<details><summary>Petunjuk</summary>

Kuncinya: **jangan pegang lock selama compute**. Simpan entry per key:

```go
type entri[V any] struct {
    done chan struct{} // ditutup saat compute selesai
    v    V
    err  error
}
```

`Get`: lock → jika entry ada, unlock lalu tunggu `<-e.done` dan kembalikan `e.v, e.err` → jika tidak ada, buat entry, simpan di map, unlock, jalankan compute, isi `v`/`err`, lalu `close(done)`. Jika error, hapus entry dari map (di bawah lock) **sebelum** `close(done)`, supaya pemanggil berikutnya menghitung ulang. Penulisan `e.v`/`e.err` sebelum `close(done)` aman dibaca setelah `<-e.done`, karena close memberi relasi happens-before.

Zero value: buat map secara lazy di dalam lock.

</details>

---

## Soal 5 — Antrian Berbatas dengan sync.Cond ⭐⭐⭐

**Test:** `TestSoal05Antrian`

Antrian FIFO berkapasitas tetap yang **memblok**: `Put` menunggu saat penuh, `Get` menunggu saat kosong, dan `Close` membangunkan semua.

```go
q := NewAntrian(2)
q.Put(1)
q.Put(2)
selesai := make(chan bool)
go func() { selesai <- q.Put(3) }() // menunggu: antrian penuh
q.Get()       // 1, true
<-selesai     // true: Put(3) yang menunggu sekarang berhasil
q.Close()
q.Put(9)      // false: sudah ditutup
q.Get()       // 2, true   — sisa isi tetap bisa diambil
q.Get()       // 3, true
q.Get()       // 0, false  — habis
```

Aturan:

- `Put` yang sedang menunggu saat `Close` dipanggil → bangun dan return `false`.
- `Get` yang sedang menunggu saat `Close` dipanggil dan antrian kosong → bangun dan return `(0, false)`.
- `Close` aman dipanggil berkali-kali.
- Kapasitas `<= 0` dianggap 1.

Soal ini sengaja meminta `sync.Cond` supaya kamu merasakan sendiri kenapa ia jarang dipakai. Setelah selesai, bandingkan dengan versi buffered channel: bagian mana yang lebih mudah, dan bagian mana (`Close` saat `Put` menunggu) yang justru lebih rumit dengan channel?

<details><summary>Petunjuk</summary>

Satu `sync.Mutex` dan dua `sync.Cond` yang berbagi mutex itu (`notEmpty.L = &mu`, `notFull.L = &mu`), slice `buf`, kapasitas, dan flag `closed`.

- `Put`: `for len(buf) >= cap && !closed { notFull.Wait() }`. Jika `closed`, return false. Tambahkan, lalu `notEmpty.Signal()`.
- `Get`: `for len(buf) == 0 && !closed { notEmpty.Wait() }`. Jika masih kosong, return `(0, false)`. Ambil kepala, lalu `notFull.Signal()`.
- `Close`: set `closed = true`, lalu `Broadcast()` **kedua** Cond.

Ingat: `Wait` selalu di dalam `for`, bukan `if`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis benchmark untuk `Saldo` dengan `Mutex` vs `RWMutex` (dengan `Nilai` memakai `RLock`) pada rasio baca:tulis 9:1 dan 1:1, dengan `-cpu 1,4,8`. Cocokkan hasilnya dengan tabel di materi bagian 3.
2. Tambahkan `context.Context` ke `Memo.Get`: pemanggil yang menunggu boleh berhenti saat ctx-nya dibatalkan, tanpa membatalkan compute untuk pemanggil lain. Bagaimana dengan compute itu sendiri: ctx siapa yang dipakai?
3. Tulis ulang `Antrian` dengan buffered channel dan bandingkan jumlah baris serta kemudahan menambahkan `GetCtx(ctx)` yang bisa dibatalkan.

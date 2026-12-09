# Latihan: Race Condition, Deadlock & Goroutine Leak

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/04-concurrency/06-leaks/`.

**Aturan main:** semua test dijalankan dengan `-race`. Data race membuat test gagal walau hasilnya kebetulan benar. Beberapa test menghitung goroutine sebelum dan sesudah (`runtime.NumGoroutine`) untuk mendeteksi leak, dan satu test memakai `testing/synctest` (jam palsu). Semua test punya batas waktu, jadi deadlock akan muncul sebagai kegagalan "tidak selesai dalam ...", bukan test yang menggantung.

File `pendukung.go` berisi tipe `Akun`, konstruktor `NewAkun`, method `Saldo`, dan error `ErrSaldoKurang` / `ErrTransferTidakValid`. Kamu tidak perlu mengubahnya, tapi boleh membaca field-nya (`ID`, `mu`, `saldo`) dari `soal.go` karena satu package.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (memperbaiki data race, mencegah leak dengan buffer). Soal 1–6 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — Counter ⭐

**Test:** `TestPemanasan01Counter`

Buat penghitung yang aman dipakai dari banyak goroutine. Zero value harus langsung bisa dipakai.

```go
var c Counter
// 50 goroutine × 100 kali c.Inc() (sambil sesekali c.Value())
c.Value() // 5000
```

<details><summary>Petunjuk</summary>

Tambahkan field `mu sync.Mutex` dan `n int`, lalu kunci di kedua method. Alternatif: satu field `atomic.Int64`. Keduanya zero value-nya siap pakai.

</details>

---

## Pemanasan 2 — Pertama ⭐

**Test:** `TestPemanasan02Pertama`

Jalankan setiap fungsi di goroutine-nya sendiri, kembalikan hasil yang **pertama** tersedia. Goroutine yang kalah tidak boleh bocor.

```go
Pertama([]func() int{
    func() int { time.Sleep(60 * time.Millisecond); return 1 },
    func() int { time.Sleep(5 * time.Millisecond); return 2 },
}) // 2
Pertama(nil) // 0
```

Test menghitung goroutine sebelum dan sesudah. Ini persis contoh `cariPertama` di materi Dasar.

<details><summary>Petunjuk</summary>

`make(chan int, len(fns))`. Dengan buffer sebanyak pengirim, setiap goroutine bisa mengirim lalu selesai, walau hanya satu nilai yang dibaca.

</details>

---

## Soal 1 — Inventori (check-then-act) ⭐

**Test:** `TestSoal01Inventori`

`Ambil(item, n)` mengurangi stok **hanya jika cukup**, dan pemeriksaan + pengurangan harus atomik.

```go
inv := NewInventori(map[string]int{"kopi": 10, "teh": 2})
// 100 goroutine memanggil inv.Ambil("kopi", 1) bersamaan
// → tepat 10 yang true, Sisa("kopi") == 0

inv.Ambil("teh", 3)  // false, stok tetap 2
inv.Ambil("teh", 2)  // true, stok 0
inv.Ambil("teh", 0)  // false (n <= 0)
inv.Ambil("gula", 1) // false (tidak dikenal)
```

Jebakan yang diuji: membuat `Sisa()` dan `kurangi()` yang masing-masing terkunci, lalu memanggilnya berurutan. Race detector tidak akan protes, tapi barang terjual lebih dari stok.

<details><summary>Petunjuk</summary>

Satu `sync.Mutex` + `map[string]int`. Di `Ambil`: `Lock`, baca stok, bandingkan, kurangi, `Unlock` (pakai `defer`). Semua dalam satu critical section. Salin map input di `NewInventori` supaya pemanggil tidak bisa mengubahnya dari luar tanpa lock.

</details>

---

## Soal 2 — Transfer tanpa deadlock ⭐⭐

**Test:** `TestSoal02Transfer`

Pindahkan saldo antar `Akun` dengan mengunci **kedua** akun selama transfer.

- 300 transfer bersamaan ke berbagai arah (a→b, b→a, b→c, c→a, ...) tidak boleh deadlock, dan total saldo harus tetap.
- `n <= 0` atau `dari == ke` → `ErrTransferTidakValid`. (Kenapa `dari == ke` berbahaya? Apa yang terjadi jika mutex yang sama di-`Lock` dua kali?)
- Saldo kurang → `ErrSaldoKurang`, tanpa mengubah apa pun.

```go
a, b := NewAkun(1, 100), NewAkun(2, 50)
Transfer(a, b, 30)   // nil; a=70, b=80
Transfer(a, b, 1000) // ErrSaldoKurang
```

<details><summary>Petunjuk</summary>

Lock ordering: kunci akun dengan `ID` lebih kecil lebih dulu, apa pun arah transfernya. Tentukan `pertama, kedua` dulu, lalu `pertama.mu.Lock(); defer pertama.mu.Unlock(); kedua.mu.Lock(); defer kedua.mu.Unlock()`. Validasi `dari == ke` **sebelum** mengunci.

</details>

---

## Soal 3 — Generator Angka tanpa bocor ⭐⭐

**Test:** `TestSoal03Angka`

`Angka(ctx)` mengembalikan channel yang mengirim `0, 1, 2, ...` tanpa henti. Saat ctx dibatalkan, goroutine pengirim harus berhenti dan **menutup** channel.

```go
ctx, cancel := context.WithCancel(context.Background())
ch := Angka(ctx)
<-ch, <-ch, <-ch // 0, 1, 2
cancel()
// ch akan tertutup tak lama kemudian
```

Test juga menguji kasus bocor klasik: konsumen membaca satu nilai, membatalkan ctx, lalu **pergi tanpa menguras channel**. Goroutine generator tetap harus selesai.

<details><summary>Petunjuk</summary>

Di dalam goroutine: `defer close(ch)`, lalu loop dengan `select { case ch <- i: case <-ctx.Done(): return }`. Kirim yang tidak berada di dalam `select` adalah titik bocor.

</details>

---

## Soal 4 — Heartbeat dengan Ticker ⭐⭐

**Test:** `TestSoal04Heartbeat`

`Heartbeat(ctx, interval, beat)` memanggil `beat(waktuTick)` setiap `interval`, sampai ctx dibatalkan, lalu **kembali**. Ticker harus dihentikan. `interval <= 0` → langsung kembali (`time.NewTicker` akan panic untuk nilai ini).

Test ini memakai `testing/synctest`: waktunya palsu, jadi "5,5 detik" selesai seketika. Test mengharapkan:

- Tepat 5 kali `beat` dalam 5,5 detik, yang pertama tepat pada +1 detik.
- Setelah `cancel()`, `Heartbeat` kembali, dan tidak ada `beat` lagi.
- Kalau goroutine Heartbeat masih terblokir saat test selesai, synctest melaporkan `blocked goroutines remain`: itu tanda leak.

<details><summary>Petunjuk</summary>

```go
t := time.NewTicker(interval)
defer t.Stop()
for {
    select {
    case <-ctx.Done():
        return
    case tm := <-t.C:
        beat(tm)
    }
}
```

</details>

---

## Soal 5 — HitungBocor (pola goleak) ⭐⭐⭐

**Test:** `TestSoal05HitungBocor`

Bangun detektor leak sederhana. `HitungBocor(fn, batas)`:

1. Catat `runtime.NumGoroutine()` sebelum `fn`.
2. Jalankan `fn` (secara sinkron).
3. Periksa jumlah goroutine **berulang kali** (misalnya tiap 1ms). Jika sudah kembali ke angka awal (atau kurang), langsung kembalikan `0`. Jika `batas` habis, kembalikan selisihnya.

```go
HitungBocor(func() {
    for range 3 { go func() { <-tahan }() } // macet
}, 100*time.Millisecond) // 3

HitungBocor(func() {
    for range 4 { go func() { time.Sleep(50 * time.Millisecond) }() }
}, time.Second) // 0: goroutine selesai dalam 50ms, jadi tunggu dulu

HitungBocor(func() {}, 2*time.Second) // 0, dan harus kembali CEPAT (< 500ms)
```

<details><summary>Petunjuk</summary>

Loop: baca `n := runtime.NumGoroutine()`; jika `n <= awal` kembalikan 0; jika `time.Now()` sudah lewat `mulai + batas` kembalikan `n - awal`; selain itu `time.Sleep(time.Millisecond)`. Pengecekan sekali tanpa menunggu akan gagal di kasus kedua, menunggu sampai batas akan gagal di kasus ketiga.

</details>

---

## Soal 6 — AmbilDenganTimeout ⭐⭐

**Test:** `TestSoal06AmbilDenganTimeout`

Lakukan GET dengan batas waktu untuk **seluruh** request (termasuk membaca body), memakai context turunan dari `ctx`.

- Sukses → body.
- Status non-2xx → error.
- Server yang tidak pernah menjawab, atau mengirim header lalu body-nya macet → error yang memenuhi `errors.Is(err, context.DeadlineExceeded)`, dalam waktu dekat dengan `timeout`.
- `ctx` induk dibatalkan → `errors.Is(err, context.Canceled)`.
- Body selalu ditutup.

Test memakai `httptest.Server` lokal, tanpa jaringan eksternal.

<details><summary>Petunjuk</summary>

`ctx, cancel := context.WithTimeout(ctx, timeout)` + `defer cancel()`, `http.NewRequestWithContext`, `client.Do`, `defer resp.Body.Close()`, cek status, lalu `io.ReadAll`. Kenapa `http.Client{Timeout: ...}` saja tidak cukup untuk test "ctx induk dibatalkan"? Dan kenapa `cancel()` tidak boleh dipanggil sebelum body selesai dibaca?

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Jalankan test `TestSoal02Transfer` dengan implementasi yang **sengaja** salah (tanpa lock ordering) dan lihat pesan kegagalannya. Lalu tulis program kecil dengan bug yang sama dan baca output `fatal error: all goroutines are asleep`.
2. Tambahkan endpoint `net/http/pprof` ke server latihanmu, buat leak dengan sengaja, lalu temukan stack-nya lewat `/debug/pprof/goroutine?debug=1`.
3. Jalankan contoh leak dari materi dengan `GOEXPERIMENT=goroutineleakprofile` dan bandingkan profil `goroutine` dengan `goroutineleak`.

# Latihan: Go Memory Model & happens-before

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/04-concurrency/07-memory-model/`.

**Aturan main:** di topik ini **race detector adalah juri**. Semua test dijalankan dengan `-race`, dan banyak test dirancang sehingga solusi yang hasilnya "kebetulan benar" tapi tidak punya relasi happens-before akan gagal dengan `race detected during execution of test`. Yang boleh dipakai: channel, `sync`, `sync/atomic`, `context`, `maps`. **Jangan** memakai `time.Sleep` atau busy-wait pada variabel biasa sebagai sinkronisasi.

Untuk setiap soal, sebelum menulis kode, coba jawab: **"tulisan mana yang harus terlihat oleh pembaca mana, dan operasi sinkronisasi apa yang menghubungkan keduanya?"**

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (channel dan atomic sebagai titik sinkronisasi). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — Tugas ⭐

**Test:** `TestPemanasan01Tugas`

`MulaiTugas(f)` menjalankan `f` di goroutine baru dan **langsung kembali**. `Tunggu()` memblokir sampai `f` selesai, dan setelahnya semua tulisan `f` harus terlihat. `Selesai()` memeriksa tanpa memblokir.

```go
var data []int
tg := MulaiTugas(func() { data = []int{1, 2, 3} })
tg.Selesai() // mungkin false
tg.Tunggu()
tg.Selesai() // true
fmt.Println(data) // [1 2 3], dijamin terlihat
```

`Tunggu` boleh dipanggil berkali-kali dan dari beberapa goroutine sekaligus.

<details><summary>Petunjuk</summary>

Simpan `done chan struct{}`. Goroutine menjalankan `f` lalu `close(done)` (pakai `defer`). `Tunggu` = `<-done`. `Selesai` = `select` dengan `case <-done: return true` dan `default: return false`. Kenapa `close` dan bukan `done <- struct{}{}`? Karena `close` membangunkan **semua** penerima, berapa pun jumlahnya.

</details>

---

## Pemanasan 2 — Bendera ⭐

**Test:** `TestPemanasan02Bendera`

Flag sekali-naik. Goroutine penulis mengisi data, lalu `Naikkan()`. Goroutine pembaca menunggu sampai `Naik()` bernilai true, lalu membaca data.

```go
var b Bendera
go func() { data.nama = "siap"; b.Naikkan() }()
for !b.Naik() { runtime.Gosched() }
fmt.Println(data.nama) // "siap", dijamin terlihat
```

Coba dulu dengan field `bool` biasa dan jalankan test: lihat race detector menolaknya. Lalu perbaiki.

<details><summary>Petunjuk</summary>

Satu field `atomic.Bool`. `Store(true)` menerbitkan semua tulisan sebelumnya ke goroutine yang `Load()` melihat `true`.

</details>

---

## Soal 1 — Lazy[T] ⭐

**Test:** `TestSoal01Lazy`

Inisialisasi malas generik: `Get(init)` menjalankan `init` **tepat sekali**, walaupun dipanggil bersamaan dari 50 goroutine. Semua pemanggil menerima nilai yang sama dan **sudah terisi penuh** (test membaca field-fieldnya dari banyak goroutine).

```go
var l Lazy[*Config]
c := l.Get(func() *Config { return &Config{DSN: "postgres://db", Pool: 10} })

var li Lazy[int]
li.Get(func() int { return 7 }) // 7
li.Get(func() int { return 8 }) // 7: init tidak dijalankan lagi
```

Jangan menulis double-checked locking sendiri dengan `if l.v == nil` tanpa lock: itu persis bug di materi bagian 5.

<details><summary>Petunjuk</summary>

Field `once sync.Once` dan `v T`. `Get`: `l.once.Do(func() { l.v = init() })`, lalu `return l.v`. Aturan memory model untuk `Once` menjamin tulisan `l.v` terlihat oleh semua `Do` yang sudah kembali.

</details>

---

## Soal 2 — Konfig copy-on-write ⭐⭐

**Test:** `TestSoal02Konfig`

Konfigurasi yang sering dibaca dan jarang diganti, dengan pembacaan tanpa lock:

- `Simpan(m)` menyimpan **salinan** `m` (mengubah `m` setelahnya tidak berpengaruh) lalu menerbitkannya.
- `Ambil(key)` dan `Snapshot()` membaca versi terbaru. `Snapshot()` harus **konsisten**: semua kunci berasal dari `Simpan` yang sama.
- Map yang sudah diterbitkan tidak boleh diubah lagi.
- Zero value = konfigurasi kosong.

Test menjalankan 1 penulis (300 kali `Simpan`) dan 6 pembaca yang mengiterasi seluruh snapshot. Setiap versi punya kunci `versi` dan `salinan` dengan nilai sama, jadi snapshot yang tercampur akan ketahuan. Versi yang dilihat pembaca juga tidak boleh mundur.

<details><summary>Petunjuk</summary>

Field `p atomic.Pointer[map[string]string]`. `Simpan`: `c := maps.Clone(m); k.p.Store(&c)`. `Snapshot`: `Load()`, kembalikan `*p` atau `nil`. `Ambil`: ambil snapshot lalu baca kuncinya (membaca dari nil map aman). Kalau kamu tergoda untuk `clear` dan mengisi ulang map lama demi menghemat alokasi, jalankan test dan lihat apa kata race detector.

</details>

---

## Soal 3 — Maks dengan CAS ⭐⭐

**Test:** `TestSoal03Maks`

Lacak nilai maksimum dari banyak goroutine **tanpa mutex**.

- `NewMaks().Nilai()` → `math.MinInt64`.
- `Amati(x)` memperbarui maksimum. **Maksimum tidak boleh pernah turun**, bahkan sesaat.

```go
m := NewMaks()
m.Amati(5); m.Amati(-3); m.Amati(12); m.Amati(7)
m.Nilai() // 12
```

Test menjalankan 8 goroutine × 20.000 `Amati` sambil satu goroutine lain terus memeriksa bahwa `Nilai()` tidak pernah turun. Versi `if x > m.Load() { m.Store(x) }` akan tertangkap.

<details><summary>Petunjuk</summary>

`atomic.Int64`, diinisialisasi ke `math.MinInt64` di `NewMaks`. Di `Amati`, loop: `cur := m.v.Load()`; jika `x <= cur` selesai; jika `CompareAndSwap(cur, x)` berhasil selesai; jika gagal (ada yang mengubah di antara Load dan CAS), ulangi.

</details>

---

## Soal 4 — Future[T] ⭐⭐

**Test:** `TestSoal04Future`

Hasil komputasi background yang bisa ditunggu banyak goroutine:

- `NewFuture(f)` menjalankan `f` **tepat sekali** di goroutine baru dan langsung kembali.
- `Done()` mengembalikan channel yang **ditutup** saat `f` selesai.
- `Get()` menunggu lalu mengembalikan `(nilai, error)` dari `f`. 20 goroutine memanggil `Get` bersamaan dan semuanya harus melihat hasil yang terisi penuh.
- `Tunggu(ctx)` seperti `Get`, tetapi mengembalikan `(zero, ctx.Err())` jika ctx selesai lebih dulu.

```go
f := NewFuture(func() (*Laporan, error) { return buatLaporan() })
// ... kerja lain ...
lap, err := f.Get()
```

<details><summary>Petunjuk</summary>

Struct berisi `done chan struct{}`, `v T`, `err error`. Goroutine: `defer close(f.done)`, lalu `f.v, f.err = fn()`. Semua pembaca baru menyentuh `v` dan `err` **setelah** `<-f.done`, jadi tidak perlu mutex: `close` happens-before penerimaan dari channel yang tertutup. `Tunggu`: `select` antara `f.done` dan `ctx.Done()`.

</details>

---

## Soal 5 — Antrean SPSC lock-free ⭐⭐⭐

**Test:** `TestSoal05Antrean`

Antrean FIFO berkapasitas tetap untuk **satu produsen dan satu konsumen**, tanpa mutex dan tanpa channel. Data disimpan di slice biasa, dan hanya indeksnya yang atomic.

- `NewAntrean(kapasitas)` menampung **tepat** `kapasitas` elemen.
- `Masukkan(v)` → `false` jika penuh. `Keluarkan()` → `(0, false)` jika kosong.
- Harus benar setelah berputar melewati ujung buffer berkali-kali.

```go
q := NewAntrean(3)
q.Masukkan(1); q.Masukkan(2); q.Masukkan(3) // true, true, true
q.Masukkan(4)  // false: penuh
q.Keluarkan()  // 1, true
q.Masukkan(4)  // true
```

Test kedua menjalankan produsen dan konsumen di goroutine berbeda untuk 20.000 elemen dengan `-race`. Inilah inti soal: race detector hanya diam jika **setiap** baca `buf[i]` oleh konsumen terhubung dengan tulisan `buf[i]` oleh produsen lewat operasi atomic, dan sebaliknya untuk slot yang dipakai ulang.

<details><summary>Petunjuk</summary>

Field `buf []int`, `head, tail atomic.Uint64` (penghitung yang terus naik, tidak pernah dibungkus). Elemen yang ada = `tail - head`, posisi slot = `indeks % len(buf)`.

- `Masukkan`: `t := tail.Load()`; jika `t - head.Load() == len(buf)` penuh; tulis `buf[t%n] = v`; **baru** `tail.Store(t+1)`.
- `Keluarkan`: `h := head.Load()`; jika `h == tail.Load()` kosong; baca `v := buf[h%n]`; **baru** `head.Store(h+1)`.

Urutan "tulis data dulu, baru terbitkan indeks" adalah seluruh rahasianya. `tail.Store` menerbitkan `buf[t%n]` ke konsumen, dan `head.Store` memberi tahu produsen bahwa slot itu sudah selesai dibaca dan boleh ditimpa.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tukar urutan di `Masukkan` (Store indeks dulu, baru tulis data) dan jalankan test. Apa kata race detector? Gambar rantai happens-before yang putus.
2. Ubah `Konfig` agar mendukung banyak penulis tanpa kehilangan update (petunjuk: loop `CompareAndSwap` pada `atomic.Pointer`, atau mutex hanya di sisi penulis).
3. Baca `$(go env GOROOT)/src/sync/once.go` dan temukan double-checked locking yang benar di dalamnya. Bandingkan dengan versi salah di materi bagian 5.

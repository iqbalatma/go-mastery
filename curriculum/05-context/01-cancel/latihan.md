# Latihan: Cancel Propagation & Context Tree

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/05-context/01-cancel/`.

**Aturan main:** jangan pakai `golang.org/x/sync/errgroup`. Tujuannya membangun mekanismenya sendiri dengan `context`, goroutine, `sync.WaitGroup`, dan channel. Semua test dijalankan dengan race detector dan punya batas waktu. Kalau implementasimu macet, test akan gagal dengan pesan "tidak selesai dalam ...", bukan hang selamanya.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (`Done()`, `Err()`, dan `select`). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — SudahBatal ⭐

**Test:** `TestPemanasan01SudahBatal`

Kembalikan `true` jika `ctx` sudah dibatalkan, `false` jika belum. Fungsi ini **tidak boleh menunggu**.

```go
SudahBatal(context.Background()) // false

ctx, cancel := context.WithCancel(context.Background())
SudahBatal(ctx)                  // false
cancel()
SudahBatal(ctx)                  // true
```

Test juga memeriksa bahwa turunan dari context yang batal ikut dianggap batal, dan bahwa fungsimu langsung kembali pada context yang masih hidup.

<details><summary>Petunjuk</summary>

`<-ctx.Done()` saja akan menunggu selamanya pada context yang hidup. Pakai `select` dengan `default`, atau cukup periksa `ctx.Err() != nil`.

</details>

---

## Pemanasan 2 — Jumlahkan ⭐

**Test:** `TestPemanasan02Jumlahkan`

Jumlahkan semua angka dari channel `angka` sampai channel ditutup, lalu kembalikan `(total, nil)`. Kalau `ctx` dibatalkan lebih dulu, berhenti dan kembalikan `(total sejauh ini, ctx.Err())`.

```go
ch := make(chan int, 3)
ch <- 1; ch <- 2; ch <- 3
close(ch)
Jumlahkan(context.Background(), ch) // 6, nil

// channel tidak pernah ditutup, ctx dibatalkan setelah 10 dan 5 terkirim
Jumlahkan(ctx, macet)               // 15, context.Canceled
```

<details><summary>Petunjuk</summary>

Loop tanpa akhir berisi `select` dengan dua case: `<-ctx.Done()` dan `v, ok := <-angka`. Saat `ok == false`, channel sudah ditutup. `for v := range angka` saja tidak cukup, karena ia tidak pernah melihat `ctx`.

</details>

---

## Soal 1 — Hitung (generator) ⭐

**Test:** `TestSoal01Hitung`

Kembalikan channel yang mengirim `mulai, mulai+1, mulai+2, ...` tanpa henti dari satu goroutine. Saat `ctx` dibatalkan, goroutine itu harus berhenti dan **menutup** channel, walaupun tidak ada lagi yang membaca.

```go
ctx, cancel := context.WithCancel(context.Background())
ch := Hitung(ctx, 7)
<-ch, <-ch, <-ch  // 7 8 9
cancel()
for range ch {}   // loop ini harus selesai: channel tertutup
```

Edge case: kalau `ctx` sudah batal sejak awal, channel harus segera tertutup (boleh sempat mengirim beberapa angka).

<details><summary>Petunjuk</summary>

Ini pola 1 di bagian 6 materi. Setiap `ch <- i` harus berada di dalam `select` bersama `<-ctx.Done()`, dan `defer close(ch)` di awal goroutine. Hitung sendiri langsung `return ch`.

</details>

---

## Soal 2 — NewHandler ⭐⭐

**Test:** `TestSoal02NewHandler`

Bungkus fungsi `kerja` menjadi `http.Handler`:

| Situasi | Yang harus terjadi |
|---|---|
| `kerja` sukses | status 200, body persis string hasilnya |
| `kerja` gagal, dan `r.Context()` sudah batal | jangan menulis apa pun, langsung return |
| `kerja` gagal karena hal lain | `http.Error` 500 dengan pesan `internal error`, tanpa isi error |

`kerja` harus dipanggil dengan `r.Context()`. Test menjalankan server sungguhan dengan `httptest`, mengirim request dengan timeout 100 ms, lalu memeriksa bahwa context yang diterima `kerja` dibatalkan saat client memutus koneksi.

<details><summary>Petunjuk</summary>

`http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ... })` mengubah fungsi menjadi `http.Handler`. Lihat bagian 8 materi untuk contoh lengkapnya.

</details>

---

## Soal 3 — JalankanSemua ⭐⭐

**Test:** `TestSoal03JalankanSemua`

Versi mini `errgroup.WithContext`. Jalankan semua tugas bersamaan dengan context turunan yang dibuat lewat `context.WithCancelCause`.

- Tugas pertama yang gagal membatalkan context turunan **dengan error-nya sebagai cause**, sehingga tugas lain yang membaca `context.Cause(ctx)` melihat error asli, bukan sekadar `context canceled`.
- Tunggu **semua** tugas selesai sebelum return.
- Kembalikan error pertama, atau `nil` jika semua sukses.
- Setelah return, context yang diberikan ke tugas harus sudah dibatalkan.

```go
errA := errors.New("tugas A gagal")
err := JalankanSemua(ctx,
    func(ctx context.Context) error { time.Sleep(20 * time.Millisecond); return errA },
    func(ctx context.Context) error { <-ctx.Done(); log.Println(context.Cause(ctx)); return ctx.Err() },
)
// log: tugas A gagal
// err == errA
```

<details><summary>Petunjuk</summary>

Pola 2 di bagian 6 materi. Simpan error pertama dengan `sync.Once` (atau mutex), panggil `cancel(err)` untuk setiap error (pemanggilan kedua dan seterusnya tidak berpengaruh), dan `defer cancel(nil)` supaya context tetap dibatalkan walaupun semua sukses. `wg.Go(func(){...})` tersedia sejak Go 1.25.

</details>

---

## Soal 4 — JalankanDiBelakang ⭐⭐

**Test:** `TestSoal04JalankanDiBelakang`

Jalankan `job` di goroutine baru, misalnya menulis audit log setelah response terkirim. Context untuk `job` harus:

1. membawa semua **value** dari `ctx`,
2. **tidak** ikut batal saat `ctx` dibatalkan,
3. punya batas waktu sendiri selama `batas`,
4. dibatalkan setelah `job` selesai.

Kembalikan fungsi `tunggu` yang memblokir sampai `job` selesai.

```go
tunggu := JalankanDiBelakang(r.Context(), 5*time.Second, func(ctx context.Context) {
    audit.Tulis(ctx, ...) // request ID masih ada di ctx, walaupun request sudah selesai
})
// handler return → r.Context() batal, tapi job tetap jalan
tunggu()
```

<details><summary>Petunjuk</summary>

`context.WithTimeout(context.WithoutCancel(ctx), batas)`. Di dalam goroutine, `defer cancel()` dan `defer close(done)`. Fungsi `tunggu` cukup `func() { <-done }`. Lihat bagian 9 materi.

</details>

---

## Soal 5 — Tercepat ⭐⭐⭐

**Test:** `TestSoal05Tercepat`

Jalankan semua `sumber` bersamaan dan kembalikan hasil **sukses pertama**. Contoh nyata: membaca data yang sama dari tiga replica, ambil yang paling cepat.

- Setelah ada yang sukses, batalkan sumber lain **dan tunggu sampai semuanya berhenti** (test menghitung goroutine yang sudah selesai saat fungsimu return).
- Semua gagal: kembalikan `errors.Join` dari semua error.
- `ctx` dibatalkan sebelum ada yang sukses: error yang dikembalikan harus `errors.Is(err, context.Canceled)`.
- Tanpa sumber: `ErrTanpaSumber`.

```go
v, err := Tercepat(ctx, replicaA, replicaB, replicaC)
```

<details><summary>Petunjuk</summary>

Pola 3 di bagian 6 materi. Buat context turunan dengan `WithCancel`, channel hasil **ber-buffer** `len(sumber)`, lalu baca maksimal `len(sumber)` kali. Begitu ada yang sukses: `cancel()`, `wg.Wait()`, return. Kalau semua sumber menghormati ctx, kasus "ctx induk batal" otomatis tertangani: semua sumber gagal dengan `context.Canceled`, dan `errors.Join` membungkusnya.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Ganti `JalankanSemua` dengan `errgroup.WithContext` dan bandingkan perilakunya. Apakah `context.Cause(gctx)` di errgroup juga berisi error pertama?
2. Tambahkan batas konkurensi ke `JalankanSemua` (maksimal `n` tugas berjalan bersamaan) memakai channel semaphore. Pastikan tugas yang belum mulai tidak dijalankan sama sekali setelah context batal.
3. Tulis test yang membuktikan generator versi tanpa `select` di bagian 6 materi benar-benar bocor, memakai `runtime.NumGoroutine()` atau `testing/synctest`.

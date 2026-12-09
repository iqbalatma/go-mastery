# errgroup & Structured Concurrency

Di handler web, kamu sering perlu memanggil beberapa hal sekaligus: ambil profil user, ambil daftar order, ambil saldo, lalu gabungkan jadi satu response. Menjalankannya satu per satu itu lambat. Menjalankannya dengan `go` di mana-mana itu cepat, tapi sebentar kemudian muncul pertanyaan sulit: *siapa yang menunggu goroutine itu? Kalau salah satu gagal, siapa yang menghentikan yang lain? Error-nya dikembalikan ke mana?* Topik ini menjawab semua pertanyaan itu dengan satu paket kecil, `golang.org/x/sync/errgroup`, dan satu prinsip besar, **structured concurrency**.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjalankan beberapa pekerjaan bersamaan dengan `errgroup.Group`, menunggu semuanya, dan mendapatkan error pertama.
- **(Dasar)** Membatalkan pekerjaan lain begitu satu pekerjaan gagal dengan `errgroup.WithContext`.
- **(Dasar)** Mengumpulkan hasil dari banyak goroutine ke slice tanpa mutex dan tanpa merusak urutan.
- Menjelaskan structured concurrency dan kenapa goroutine "tanpa pemilik" adalah sumber bug.
- Membatasi jumlah goroutine dengan `SetLimit`, dan menolak pekerjaan dengan `TryGo`.
- Menjelaskan cara kerja errgroup di dalam (WaitGroup + Once + cancel) dan jebakan-jebakannya.
- Mencegah cache stampede dengan `singleflight`.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: ketua kelompok tugas

Bayangkan kamu ketua kelompok tugas kuliah. Kamu membagi pekerjaan: Andi menulis bab 1, Budi bab 2, Citra bab 3. Sebagai ketua, kamu punya tiga tanggung jawab:

1. **Menunggu semua anggota selesai** sebelum menyerahkan tugas. Kamu tidak boleh menyerahkan saat Citra masih menulis.
2. **Mendengar kabar buruk.** Kalau Budi bilang "bab 2 tidak bisa dikerjakan, datanya hilang", kamu yang harus tahu.
3. **Menghentikan yang lain kalau sudah percuma.** Kalau tugas pasti gagal, tidak ada gunanya Andi dan Citra lembur.

`errgroup.Group` adalah ketua kelompok itu. Goroutine adalah anggotanya. Prinsip "ketua tidak boleh pulang sebelum semua anggota selesai" itulah **structured concurrency**.

### Masalahnya: `go` saja tidak cukup

Kamu sudah tahu `go f()` menjalankan `f` di goroutine baru. Tapi `go` tidak mengembalikan apa pun: tidak ada nilai, tidak ada error, tidak ada cara menunggu. Kalau pakai `sync.WaitGroup`, kamu bisa menunggu, tapi error masih harus dikumpulkan sendiri:

```go
var wg sync.WaitGroup
var mu sync.Mutex
var firstErr error

for _, id := range ids {
    wg.Add(1)
    go func() {
        defer wg.Done()
        if err := proses(id); err != nil {
            mu.Lock()
            if firstErr == nil {
                firstErr = err
            }
            mu.Unlock()
        }
    }()
}
wg.Wait()
return firstErr
```

Lima belas baris untuk hal yang sangat umum. errgroup memadatkannya.

### errgroup.Group: tunggu semua, ambil error pertama

```go
import "golang.org/x/sync/errgroup"

var g errgroup.Group
g.Go(func() error {
    time.Sleep(30 * time.Millisecond)
    fmt.Println("profil selesai")
    return nil
})
g.Go(func() error {
    time.Sleep(10 * time.Millisecond)
    return errors.New("order service down")
})
g.Go(func() error {
    time.Sleep(20 * time.Millisecond)
    fmt.Println("notifikasi selesai")
    return nil
})
err := g.Wait()
fmt.Println("Wait kembali, err =", err)
```

Output:

```
notifikasi selesai
profil selesai
Wait kembali, err = order service down
```

Perhatikan tiga hal:

- `g.Go` menerima fungsi yang **mengembalikan error**, lalu menjalankannya di goroutine baru.
- `g.Wait()` menunggu **semua** fungsi selesai, termasuk yang sukses setelah ada error. "profil selesai" tetap tercetak walau error sudah terjadi lebih dulu.
- `Wait` mengembalikan **error pertama** (yang terjadi paling awal secara waktu). Error lain dibuang.

Zero value `errgroup.Group` langsung siap dipakai, sama seperti `sync.WaitGroup`.

### WithContext: batalkan yang lain saat ada yang gagal

Pada contoh di atas, yang lain tetap jalan sampai selesai walau hasilnya sudah percuma. Untuk menghentikannya, pakai `errgroup.WithContext`. Ia mengembalikan grup dan sebuah `ctx` yang **dibatalkan begitu ada fungsi yang mengembalikan error**:

```go
g, ctx := errgroup.WithContext(context.Background())
g.Go(func() error {
    time.Sleep(10 * time.Millisecond)
    return errors.New("gagal ambil stok")
})
g.Go(func() error {
    select {
    case <-time.After(time.Second): // pekerjaan lama
        fmt.Println("harga selesai")
        return nil
    case <-ctx.Done(): // berhenti kalau dibatalkan
        fmt.Println("harga dibatalkan:", ctx.Err())
        return ctx.Err()
    }
})
start := time.Now()
err := g.Wait()
fmt.Println("err:", err)
fmt.Println("cepat:", time.Since(start) < 100*time.Millisecond)
```

Output:

```
harga dibatalkan: context canceled
err: gagal ambil stok
cepat: true
```

Dua hal penting:

1. Pembatalan **hanya sinyal**. Goroutine kedua berhenti karena ia *memeriksa* `ctx.Done()`. Kalau ia `time.Sleep(time.Second)` begitu saja, ia tetap tidur satu detik dan `Wait` ikut menunggu. Di kode nyata, cukup teruskan `ctx` ke `db.QueryContext`, `http.NewRequestWithContext`, dan sebagainya: mereka sudah memeriksa `ctx` untukmu.
2. `err` tetap **error asli** ("gagal ambil stok"), bukan `context canceled`, karena error asli terjadi lebih dulu.

### Mengumpulkan hasil: tulis ke index masing-masing

`g.Go` hanya mengembalikan error. Untuk hasil, siapkan slice berukuran pas, lalu setiap goroutine menulis ke **index miliknya sendiri**:

```go
words := []string{"satu", "dua", "tiga"}
hasil := make([]string, len(words))
var g errgroup.Group
for i, w := range words {
    g.Go(func() error {
        hasil[i] = strings.ToUpper(w)
        return nil
    })
}
if err := g.Wait(); err != nil {
    fmt.Println(err)
}
fmt.Println(hasil)
```

Output (juga lolos `go run -race`):

```
[SATU DUA TIGA]
```

Ini aman tanpa mutex karena setiap goroutine menyentuh lokasi memori yang berbeda, dan main goroutine baru membaca `hasil` **setelah** `Wait`. Urutan hasil juga otomatis sesuai input, tidak peduli goroutine mana yang selesai duluan.

Sejak Go 1.22, variabel loop `i` dan `w` adalah variabel baru di setiap iterasi, jadi aman dipakai langsung di closure.

### SetLimit: jangan buka 10.000 goroutine sekaligus

Kalau ada 10.000 ID dan setiap goroutine membuka koneksi database, kamu akan menghabiskan pool koneksi (atau kena rate limit API). `SetLimit(n)` membatasi berapa goroutine yang boleh aktif bersamaan. `g.Go` akan **menunggu** sampai ada slot kosong:

```go
var g errgroup.Group
g.SetLimit(3)
for _, id := range ids { // misalnya 10 id, masing-masing butuh 10ms
    g.Go(func() error { return proses(id) })
}
g.Wait()
```

Dalam percobaan dengan 10 pekerjaan yang masing-masing tidur 10ms dan penghitung goroutine aktif, hasilnya:

```
puncak goroutine aktif: 3
```

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Goroutine** | Fungsi yang berjalan bersamaan dengan kode lain, dibuat dengan `go`. Sangat murah, tapi tetap perlu "dirawat". |
| **errgroup** | Paket `golang.org/x/sync/errgroup`: WaitGroup + error pertama + (opsional) pembatalan context + batas jumlah goroutine. |
| **Structured concurrency** | Aturan bahwa setiap goroutine punya pemilik, dan pemilik itu menunggu goroutine-nya selesai sebelum ia sendiri selesai. |
| **Context** | Objek `context.Context` yang membawa sinyal pembatalan dan deadline ke seluruh rantai pemanggilan. |
| **Cancel / pembatalan** | Mengirim sinyal "berhenti" lewat context. Goroutine harus memeriksanya sendiri (`ctx.Done()`). |
| **Fan-out** | Membagi satu pekerjaan menjadi banyak pekerjaan paralel. |
| **Semaphore** | Penghitung slot untuk membatasi berapa pekerjaan yang berjalan bersamaan. `SetLimit` adalah semaphore. |
| **Load shedding** | Menolak pekerjaan baru saat sistem penuh, daripada menumpuknya. `TryGo` dipakai untuk ini. |
| **Goroutine leak** | Goroutine yang tidak pernah selesai, terus memakan memori. |
| **Cache stampede** | Banyak request bersamaan untuk data yang belum ada di cache, sehingga semuanya menghantam database sekaligus. |
| **singleflight** | Paket `golang.org/x/sync/singleflight` yang menggabungkan pemanggilan bersamaan dengan key yang sama menjadi satu. |
| **Data race** | Dua goroutine mengakses memori yang sama bersamaan, minimal satu menulis, tanpa sinkronisasi. Deteksi dengan `-race`. |

### Cek pemahaman

**1.** Tiga fungsi di `errgroup.Group` (tanpa context): A gagal setelah 10ms, B sukses setelah 1 detik, C sukses setelah 2 detik. Kapan `Wait` kembali, dan apa error-nya?

<details><summary>Jawaban</summary>

Setelah sekitar **2 detik** (menunggu semua, termasuk C), dengan error dari A. Group tanpa context tidak membatalkan apa pun. Kalau ingin `Wait` kembali lebih cepat, pakai `WithContext` dan pastikan B dan C menghormati `ctx`.

</details>

**2.** Dengan `WithContext`, kenapa pekerjaan lain bisa tetap jalan sampai selesai walau context sudah dibatalkan?

<details><summary>Jawaban</summary>

Pembatalan context hanya menutup channel `ctx.Done()`. Goroutine tidak dihentikan paksa (Go tidak punya cara untuk "membunuh" goroutine dari luar). Pekerjaan itu harus memeriksa `ctx.Done()` atau meneruskan `ctx` ke fungsi yang memeriksanya, misalnya `db.QueryContext(ctx, ...)`.

</details>

**3.** Kenapa `hasil[i] = ...` dari banyak goroutine aman, padahal `hasil = append(hasil, ...)` dari banyak goroutine tidak aman?

<details><summary>Jawaban</summary>

`hasil[i]` dengan `i` berbeda menulis ke lokasi memori berbeda, dan header slice tidak berubah. `append` membaca dan menulis header slice yang sama (len, mungkin pointer baru) dari banyak goroutine sekaligus. Itu data race dan elemen bisa hilang.

</details>

**4.** Apa yang terjadi pada `g.Go(...)` ke-4 jika `g.SetLimit(3)` dan tiga goroutine sebelumnya masih berjalan?

<details><summary>Jawaban</summary>

Ia **memblokir** (menunggu) sampai salah satu dari tiga goroutine selesai, baru memulai goroutine ke-4. Kalau ingin "coba saja, kalau penuh jangan tunggu", pakai `g.TryGo(...)` yang mengembalikan `false` saat penuh.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Structured concurrency: setiap goroutine punya pemilik

Istilah ini dipopulerkan oleh esai Nathaniel J. Smith, *"Notes on structured concurrency, or: Go statement considered harmful"* (2018). Klaimnya: `go f()` mirip `goto`. Ia melompat keluar dari alur kode, dan setelah itu tidak ada struktur yang menjamin kapan (atau apakah) `f` selesai.

Bandingkan dua bentuk kode:

```
Tidak terstruktur                      Terstruktur

func Handle() {                        func Handle() error {
    go kirimEmail()   ───┐                 g, ctx := errgroup.WithContext(ctx)
    go catatAudit()   ───┼──► ???          g.Go(kirimEmail)  ─┐
    return               │                 g.Go(catatAudit)  ─┤
}                        │                 return g.Wait() ◄──┘  semua kembali ke sini
                         ▼             }
          goroutine hidup entah sampai
          kapan, error tidak terlihat
```

Aturan structured concurrency:

1. **Setiap goroutine punya pemilik**, yaitu fungsi (atau objek) yang memulainya.
2. **Pemilik menunggu semua goroutine-nya selesai sebelum ia sendiri kembali.** Masa hidup goroutine bersarang di dalam masa hidup pemiliknya, seperti blok `{ }`.
3. **Error mengalir ke pemilik**, bukan hilang ke log.
4. **Pembatalan mengalir ke bawah**: kalau pemilik dibatalkan, semua anak ikut dibatalkan (lewat context).

Kenapa ini penting di backend:

- **Tidak ada leak yang tersembunyi.** Kalau fungsi sudah kembali, kamu tahu pasti tidak ada goroutine miliknya yang masih jalan.
- **Panic dan error punya alamat.** Error goroutine anak dikembalikan lewat `Wait`.
- **Test jadi deterministik.** Test tidak perlu `time.Sleep` untuk "menunggu goroutine background".
- **Graceful shutdown jadi mungkin.** Server bisa menunggu semua pekerjaan selesai karena semuanya tercatat.

### Bug nyata: goroutine tanpa pemilik di handler

```go
func (h *Handler) Checkout(w http.ResponseWriter, r *http.Request) {
    order := h.buatOrder(r)
    go h.kirimEmail(r.Context(), order) // ❌
    writeJSON(w, order)
}
```

Ada tiga bug di satu baris:

1. `r.Context()` **dibatalkan begitu handler kembali**. Email hampir selalu gagal dengan `context canceled`, dan tidak ada yang tahu karena error-nya tidak dikembalikan ke mana pun.
2. Saat server shutdown (`srv.Shutdown`), server hanya menunggu handler, bukan goroutine ini. Email yang sedang dikirim terputus di tengah.
3. Kalau `kirimEmail` panic, **seluruh proses mati**, karena panic di goroutine tidak bisa di-recover oleh middleware recovery milik handler.

Perbaikannya bergantung pada kebutuhan: kerjakan secara sinkron, atau serahkan ke komponen yang *memiliki* goroutine-nya (worker pool/queue dengan lifecycle sendiri, yang ditunggu saat shutdown), dengan context yang dilepas dari request (`context.WithoutCancel(r.Context())`, Go 1.21+) bila memang harus tetap jalan setelah response terkirim.

---

## 2. Cara kerja errgroup di dalam

Source `errgroup` sangat pendek (kurang dari 200 baris). Versi di `golang.org/x/sync` v0.25:

```go
type Group struct {
    cancel  func(error)    // dari context.WithCancelCause, nil jika tanpa context
    wg      sync.WaitGroup
    sem     chan token     // semaphore untuk SetLimit, nil jika tanpa batas
    errOnce sync.Once
    err     error
}

func (g *Group) Go(f func() error) {
    if g.sem != nil {
        g.sem <- token{}          // ambil slot (blokir jika penuh)
    }
    g.wg.Add(1)
    go func() {
        defer g.done()            // kembalikan slot + wg.Done()
        if err := f(); err != nil {
            g.errOnce.Do(func() { // hanya error PERTAMA yang dicatat
                g.err = err
                if g.cancel != nil {
                    g.cancel(g.err)
                }
            })
        }
    }()
}

func (g *Group) Wait() error {
    g.wg.Wait()
    if g.cancel != nil {
        g.cancel(g.err)           // context SELALU dibatalkan saat Wait kembali
    }
    return g.err
}
```

Diagram alurnya:

```
           g.Go(f1)   g.Go(f2)   g.Go(f3)
              │          │          │
   sem ◄──────┴── ambil slot ───────┘    (jika SetLimit)
              │          │          │
         goroutine   goroutine  goroutine
              │          │          │
              │       err!──► errOnce.Do ──► g.err = err
              │          │                  cancel(err) ──► ctx.Done() ditutup
              ▼          ▼          ▼            │
          wg.Done()  wg.Done()  wg.Done()        │  f1, f3 melihat ctx.Done()
              └──────────┼──────────┘            │  lalu kembali lebih cepat
                         ▼
                     g.Wait() kembali dengan g.err
```

Yang bisa kamu simpulkan dari source ini:

- **Error pertama menang** karena `sync.Once`. Error lain dibuang tanpa jejak. Kalau butuh semua error, kumpulkan sendiri (lihat bagian 6).
- **Pembatalan terjadi sebelum slot dikembalikan.** `cancel` dipanggil di dalam goroutine, sebelum `defer g.done()` jalan. Jadi goroutine berikutnya yang mendapat slot setelah error pasti melihat `ctx.Err() != nil`. Soal 2 di Latihan memanfaatkan ini.
- **`wg.Wait()` memberi jaminan happens-before.** Semua tulisan yang dilakukan goroutine sebelum kembali terlihat oleh kode setelah `Wait`. Itu sebabnya pola `hasil[i] = ...` aman dibaca setelah `Wait` (lihat topik Memory Model).
- **Tidak ada yang ajaib.** errgroup tidak menghentikan goroutine. Ia hanya membatalkan context dan menunggu.

---

## 3. WithContext dan jebakannya

```go
func WithContext(ctx context.Context) (*Group, context.Context) {
    ctx, cancel := context.WithCancelCause(ctx)
    return &Group{cancel: cancel}, ctx
}
```

### Jebakan 1: memakai ctx grup setelah Wait

Context turunan **selalu** dibatalkan saat `Wait` kembali, bahkan jika semua sukses:

```go
g, ctx := errgroup.WithContext(context.Background())
g.Go(func() error { return nil })
fmt.Println(g.Wait())
fmt.Println("ctx setelah Wait:", ctx.Err())
```

Output:

```
<nil>
ctx setelah Wait: context canceled
```

Bug klasiknya terjadi karena variabel `ctx` di-shadow:

```go
func (s *Service) Dashboard(ctx context.Context, id int) (*Dash, error) {
    g, ctx := errgroup.WithContext(ctx)   // ctx asli tertimpa!
    // ... g.Go(...) ...
    if err := g.Wait(); err != nil {
        return nil, err
    }
    return s.repo.Simpan(ctx, d)          // ❌ selalu gagal: context canceled
}
```

Perbaikan: beri nama lain, misalnya `g, gctx := errgroup.WithContext(ctx)`, dan pakai `gctx` **hanya** di dalam `g.Go`.

### Jebakan 2: error yang dikembalikan bisa context.Canceled

Kalau goroutine A gagal dengan `errA`, goroutine B yang melihat pembatalan biasanya mengembalikan `ctx.Err()` (yaitu `context.Canceled`). Karena `errA` dicatat lebih dulu, `Wait` mengembalikan `errA`. Tapi jika parent context yang dibatalkan (misalnya client memutus request), semua goroutine mengembalikan `context.Canceled` dan itulah yang kamu dapat. Saat logging, bedakan keduanya dengan `errors.Is(err, context.Canceled)`.

### context.Cause

Karena errgroup memakai `WithCancelCause`, kamu bisa tahu *kenapa* ctx dibatalkan:

```go
err := g.Wait()
fmt.Println("err:", err)
fmt.Println("cause:", context.Cause(ctx))
```

Output (dari contoh "gagal ambil stok" di bagian Dasar):

```
err: gagal ambil stok
cause: gagal ambil stok
```

`ctx.Err()` tetap `context.Canceled`, tapi `context.Cause(ctx)` memberi error aslinya. Berguna di kode yang hanya memegang ctx, misalnya untuk logging di lapisan bawah.

### Jebakan 3: pekerjaan yang tidak menghormati ctx

```go
g.Go(func() error {
    time.Sleep(5 * time.Second) // ❌ tidak bisa dibatalkan
    return kirim(data)          // ❌ tidak menerima ctx
})
```

`WithContext` tidak berguna di sini: `Wait` tetap menunggu 5 detik. Aturannya: **setiap fungsi yang bisa lama harus menerima ctx**, dan sleep diganti `select` dengan `ctx.Done()`.

---

## 4. Mengumpulkan hasil

Tiga pola, dari yang paling disarankan:

### a. Slice dengan index (jumlah hasil diketahui)

```go
func AmbilUser(ctx context.Context, ids []int) ([]User, error) {
    out := make([]User, len(ids))
    g, ctx := errgroup.WithContext(ctx)
    for i, id := range ids {
        g.Go(func() error {
            u, err := repo.Get(ctx, id)
            if err != nil {
                return fmt.Errorf("user %d: %w", id, err)
            }
            out[i] = u
            return nil
        })
    }
    if err := g.Wait(); err != nil {
        return nil, err
    }
    return out, nil
}
```

Tanpa lock, urutan terjaga, satu alokasi.

### b. Variabel terpisah per pekerjaan (pekerjaan berbeda jenis)

```go
var (
    profil Profil
    orders []Order
    saldo  int64
)
g, ctx := errgroup.WithContext(ctx)
g.Go(func() (err error) { profil, err = svc.Profil(ctx, uid); return })
g.Go(func() (err error) { orders, err = svc.Orders(ctx, uid); return })
g.Go(func() (err error) { saldo, err = svc.Saldo(ctx, uid); return })
if err := g.Wait(); err != nil {
    return nil, err
}
return &Dashboard{profil, orders, saldo}, nil
```

Ini pola paling umum di handler agregasi (BFF / API gateway). Setiap goroutine menulis variabel berbeda, dan semua dibaca setelah `Wait`.

### c. Map atau jumlah hasil tak diketahui: lindungi dengan mutex

```go
var mu sync.Mutex
byID := map[int]User{}
g.Go(func() error {
    u, err := repo.Get(ctx, id)
    if err != nil {
        return err
    }
    mu.Lock()
    byID[id] = u
    mu.Unlock()
    return nil
})
```

Map **tidak boleh** ditulis bersamaan tanpa lock: runtime akan crash dengan `fatal error: concurrent map writes`.

> Pola channel (goroutine mengirim hasil ke channel, pengumpul membaca) juga bisa, tapi lebih mudah salah: channel harus ditutup setelah `Wait` di goroutine terpisah, dan jika pengumpul berhenti membaca saat error, pengirim bisa bocor. Untuk kasus "N pekerjaan, N hasil", slice dengan index hampir selalu lebih sederhana.

---

## 5. SetLimit dan TryGo

### Kenapa butuh batas

Fan-out tanpa batas terlihat cepat di laptop dengan 10 data, lalu meledak di production dengan 50.000 data:

- Pool koneksi database habis, request lain ikut menunggu.
- API pihak ketiga membalas 429 (rate limit).
- Memori naik karena setiap goroutine menahan buffer.

`SetLimit(n)` membuat channel ber-buffer `n` sebagai semaphore. `Go` mengirim token sebelum memulai goroutine (blokir jika penuh), dan goroutine mengambil token kembali saat selesai.

```
SetLimit(3):  sem = [ ■ ■ ■ ]  penuh
g.Go(f4) ───► sem <- token   ... menunggu ...
f1 selesai ─► <-sem          sem = [ ■ ■ □ ]
g.Go(f4) ───► berhasil, f4 mulai
```

### Aturan SetLimit

- Panggil **sebelum** `Go` pertama. Mengubah limit saat ada goroutine aktif akan **panic**.
- `SetLimit(-1)` (atau angka negatif) berarti tanpa batas.
- `SetLimit(0)` berarti **tidak ada goroutine yang boleh jalan**: `Go` akan memblokir selamanya. Kalau limit berasal dari konfigurasi, validasi dulu: `if n > 0 { g.SetLimit(n) }`.

### Jebakan: Go dari dalam grup yang terbatas

```go
var g errgroup.Group
g.SetLimit(1)
g.Go(func() error {
    g.Go(func() error { return nil }) // anak di grup yang sama
    return nil
})
fmt.Println(g.Wait())
```

Output:

```
fatal error: all goroutines are asleep - deadlock!
```

Goroutine pertama memegang satu-satunya slot dan menunggu slot untuk anaknya, yang tidak akan pernah kosong karena ia sendiri yang memegangnya. Di production gejalanya tidak selalu fatal error (jika ada goroutine lain yang hidup, misalnya HTTP server), melainkan request yang menggantung selamanya. Solusinya: pakai grup terpisah untuk level berbeda (grup "per user" dan grup "per order"), atau jangan memanggil `Go` dari dalam pekerjaan grup terbatas.

### TryGo: tolak, jangan antre

```go
var h errgroup.Group
h.SetLimit(1)
block := make(chan struct{})
fmt.Println(h.TryGo(func() error { <-block; return nil }))
fmt.Println(h.TryGo(func() error { return nil }))
close(block)
h.Wait()
fmt.Println(h.TryGo(func() error { return nil }))
h.Wait()
```

Output:

```
true
false
true
```

`TryGo` mencoba mengambil slot dengan `select { case sem <- token{}: default: return false }`. Pemakaian nyata: **load shedding**. Daripada menumpuk 10.000 pekerjaan di antrean saat traffic melonjak (dan semuanya timeout), tolak pekerjaan baru dengan cepat dan kembalikan `503 Service Unavailable` atau `429`, supaya pekerjaan yang sudah diterima bisa selesai.

---

## 6. Hal yang tidak dilakukan errgroup

### a. Tidak menangkap panic

Panic di dalam fungsi `g.Go` **mematikan seluruh proses**, sama seperti panic di goroutine biasa. Source errgroup menjelaskan alasannya: me-repanic di `Wait` akan menunda panic, menyembunyikan stack trace asli, dan berisiko deadlock. Kalau kamu memanggil kode pihak ketiga yang mungkin panic dan ingin mengubahnya jadi error:

```go
func aman(f func() error) func() error {
    return func() (err error) {
        defer func() {
            if r := recover(); r != nil {
                err = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
            }
        }()
        return f()
    }
}

g.Go(aman(func() error { return parse(data) }))
```

Gunakan dengan hemat: panic biasanya bug, dan menyembunyikannya membuat bug hidup lebih lama.

### b. Tidak mengumpulkan semua error

Untuk validasi atau batch job yang ingin melaporkan *semua* kegagalan, simpan error per index lalu gabungkan:

```go
errs := make([]error, len(items))
var g errgroup.Group
for i, it := range items {
    g.Go(func() error {
        errs[i] = proses(it)
        return nil // jangan kembalikan error supaya tidak ada yang "menang"
    })
}
g.Wait()
return errors.Join(errs...) // nil jika semua nil
```

### c. Tidak bisa dipakai ulang

Dokumentasinya: *"A Group should not be reused for different tasks."* Dengan `WithContext`, ctx sudah dibatalkan setelah `Wait`, jadi pekerjaan berikutnya langsung melihat pembatalan. Buat grup baru untuk setiap pekerjaan logis.

### d. Tidak membatalkan saat ada yang sukses

errgroup membatalkan saat ada **error**. Pola "ambil hasil tercepat dari beberapa replika, batalkan sisanya" (hedged request) butuh logika sendiri: `context.WithCancel` + `sync.Once` + `sync.WaitGroup`. Soal 5 di Latihan melatih ini. Sejak Go 1.25, `sync.WaitGroup` punya method `Go(func())` yang membuat pola ini lebih ringkas:

```go
var wg sync.WaitGroup
wg.Go(func() { kerja() }) // = wg.Add(1); go func() { defer wg.Done(); kerja() }()
wg.Wait()
```

---

## 7. singleflight: satu pemanggilan untuk banyak peminta

### Cache stampede

```
          cache "user:42" kedaluwarsa pada 10:00:00
10:00:00.001  req A ─► cache miss ─► query DB ─┐
10:00:00.002  req B ─► cache miss ─► query DB ─┤
10:00:00.002  req C ─► cache miss ─► query DB ─┼─► DB menerima 500 query identik
   ...                                         │   CPU DB 100%, semua lambat
10:00:00.010  req Z ─► cache miss ─► query DB ─┘
```

Ini **cache stampede** (atau *thundering herd*). Semakin populer key-nya, semakin parah, dan justru key populer yang paling sering kedaluwarsa bersamaan.

### Cara kerja singleflight

```go
var g singleflight.Group
v, err, shared := g.Do("user:42", func() (any, error) {
    return db.GetUser(ctx, 42)
})
```

Di dalam, `Group` menyimpan `map[string]*call` yang dilindungi mutex:

```
Do("user:42")  ─► map kosong untuk key ini ─► buat call{wg}, wg.Add(1)
                                              jalankan fn ──────────┐
Do("user:42")  ─► call sudah ada ─► dups++ ─► call.wg.Wait() ...    │
Do("user:42")  ─► call sudah ada ─► dups++ ─► call.wg.Wait() ...    │
                                                                    ▼
                                    fn selesai: simpan val/err, wg.Done(),
                                    HAPUS key dari map
                       semua penunggu menerima val/err yang SAMA
```

Percobaan: 10 goroutine memanggil `Do` dengan key sama, fungsi tidur 50ms dan menghitung berapa kali dipanggil.

```go
var g singleflight.Group
var calls, sharedCount atomic.Int32
var wg sync.WaitGroup
for range 10 {
    wg.Add(1)
    go func() {
        defer wg.Done()
        _, _, shared := g.Do("user:42", func() (any, error) {
            calls.Add(1)
            time.Sleep(50 * time.Millisecond)
            return "Budi", nil
        })
        if shared {
            sharedCount.Add(1)
        }
    }()
}
wg.Wait()
fmt.Println("query ke DB:", calls.Load())
fmt.Println("shared:", sharedCount.Load())
```

Output:

```
query ke DB: 1
shared: 10
```

Perhatikan `shared` bernilai `true` untuk **kesepuluh** pemanggil, termasuk yang benar-benar menjalankan fungsi. `shared` berarti "hasil ini diberikan ke lebih dari satu pemanggil", bukan "saya bukan yang menjalankan".

### Penting: singleflight bukan cache

Begitu fungsi selesai, key dihapus dari map. Pemanggil yang datang **setelahnya** akan menjalankan fungsi lagi. Jadi singleflight dipasang **di depan** cache:

```go
func (s *Store) GetUser(ctx context.Context, id int) (*User, error) {
    key := "user:" + strconv.Itoa(id)
    if u, ok := s.cache.Get(key); ok {
        return u, nil
    }
    v, err, _ := s.sf.Do(key, func() (any, error) {
        u, err := s.db.GetUser(ctx, id)
        if err != nil {
            return nil, err // jangan cache error
        }
        s.cache.Set(key, u)
        return u, nil
    })
    if err != nil {
        return nil, err
    }
    return v.(*User), nil
}
```

### Jebakan singleflight

1. **Context pemanggil pertama dipakai untuk semua.** Pada kode di atas, `ctx` yang masuk ke `db.GetUser` adalah milik pemanggil pertama. Kalau client pertama memutus koneksi, query dibatalkan dan **semua** penunggu mendapat `context canceled`, padahal mereka masih menunggu. Solusi umum: jalankan dengan context yang dilepas dari request plus timeout sendiri, misalnya `context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)`, atau pakai `DoChan` agar setiap pemanggil bisa berhenti menunggu dengan `select` pada ctx miliknya.
2. **Hasil dibagi bersama.** Semua penunggu menerima pointer/slice/map yang **sama**. Jika satu handler memodifikasinya (misalnya menghapus field password sebelum dikirim), handler lain ikut terpengaruh, dan itu data race. Perlakukan hasilnya sebagai read-only, atau salin.
3. **Error juga dibagi.** Satu kegagalan sementara dirasakan oleh semua penunggu sekaligus. Ini biasanya justru diinginkan (melindungi DB), tapi jangan simpan error di cache.
4. **Key harus mencakup semua parameter.** `Do("users", ...)` untuk query dengan filter berbeda akan memberi hasil filter yang salah ke peminta lain. Bentuk key dari semua parameter yang memengaruhi hasil.
5. **Fungsi yang macet membuat semua menunggu.** Selalu beri timeout di dalam fungsi. `g.Forget(key)` membuat pemanggil berikutnya memulai pemanggilan baru, alih-alih ikut menunggu yang macet.

### DoChan

`DoChan` mengembalikan `<-chan singleflight.Result`, sehingga pemanggil bisa menunggu sambil menghormati context-nya sendiri:

```go
ch := s.sf.DoChan(key, func() (any, error) { ... })
select {
case r := <-ch:
    return r.Val.(*User), r.Err
case <-ctx.Done():
    return nil, ctx.Err() // pemanggil ini berhenti, pemanggilan bersama tetap jalan
}
```

---

## 8. Pola production

### Handler agregasi dengan timeout per request

```go
func (h *Handler) Dashboard(w http.ResponseWriter, r *http.Request) {
    ctx, cancel := context.WithTimeout(r.Context(), 800*time.Millisecond)
    defer cancel()

    var (
        prof   Profil
        orders []Order
    )
    g, gctx := errgroup.WithContext(ctx)
    g.Go(func() (err error) { prof, err = h.users.Profil(gctx, uid(r)); return })
    g.Go(func() (err error) { orders, err = h.orders.Terbaru(gctx, uid(r), 10); return })
    if err := g.Wait(); err != nil {
        httpError(w, err)
        return
    }
    writeJSON(w, Dashboard{prof, orders})
}
```

Latensi total ≈ pemanggilan **terlama**, bukan jumlah semuanya. Timeout mengikat seluruh grup.

### Batch dengan batas konkurensi

```go
g, ctx := errgroup.WithContext(ctx)
g.SetLimit(8) // sesuaikan dengan ukuran pool DB / rate limit API
for _, batch := range batches {
    g.Go(func() error {
        if err := ctx.Err(); err != nil {
            return err // jangan mulai batch baru setelah ada yang gagal
        }
        return repo.InsertBatch(ctx, batch)
    })
}
return g.Wait()
```

Catatan: dengan `SetLimit`, loop `for` di atas tetap memblokir di `g.Go` walaupun ctx sudah dibatalkan. Setiap goroutine yang dimulai setelah error langsung kembali berkat pengecekan `ctx.Err()`, jadi loop tetap selesai cepat.

### Menjalankan beberapa server dalam satu proses

```go
g, ctx := errgroup.WithContext(ctx) // ctx dari signal.NotifyContext
g.Go(func() error { return httpSrv.ListenAndServe() })
g.Go(func() error { return grpcSrv.Serve(lis) })
g.Go(func() error {
    <-ctx.Done() // sinyal OS atau salah satu server mati
    sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
    defer cancel()
    grpcSrv.GracefulStop()
    return httpSrv.Shutdown(sctx)
})
if err := g.Wait(); err != nil && !errors.Is(err, http.ErrServerClosed) {
    log.Fatal(err)
}
```

Kalau satu server gagal start (port terpakai), ctx dibatalkan, goroutine ketiga mematikan server lainnya, dan proses keluar dengan rapi. Ini structured concurrency di level aplikasi.

---

## 9. Checklist best practice

1. **Setiap `go` harus punya pemilik yang menunggunya.** Kalau kamu tidak bisa menjawab "siapa yang menunggu goroutine ini?", itu calon leak.
2. **Pakai `errgroup.WithContext` jika ada yang bisa dibatalkan**, dan teruskan `ctx` ke semua I/O.
3. **Beri nama berbeda untuk ctx grup** (`gctx`) dan jangan pakai setelah `Wait`.
4. **Kumpulkan hasil ke index slice atau variabel terpisah.** Pakai mutex hanya untuk map atau struktur bersama.
5. **Selalu pertimbangkan `SetLimit`** untuk fan-out yang jumlahnya berasal dari input user/data. Validasi agar tidak 0.
6. **Jangan memanggil `Go` dari dalam grup terbatas yang sama.**
7. **Cek `ctx.Err()` di awal pekerjaan** agar pekerjaan setelah error tidak dimulai.
8. **Satu grup untuk satu pekerjaan logis**, jangan dipakai ulang.
9. **Ingat errgroup tidak menangkap panic.** Bungkus hanya jika memang perlu.
10. **Pasang singleflight di depan cache** untuk key panas, perlakukan hasilnya read-only, dan jangan biarkan context satu pemanggil membatalkan semua.

---

## Ringkasan

- `errgroup.Group` = `sync.WaitGroup` + error pertama (`sync.Once`) + opsional pembatalan context + opsional semaphore. Zero value siap pakai.
- `WithContext` membatalkan ctx turunan saat error pertama **atau** saat `Wait` kembali. Pembatalan hanya sinyal: pekerjaan harus menghormati ctx.
- Structured concurrency: setiap goroutine punya pemilik yang menunggunya, error mengalir ke atas, pembatalan mengalir ke bawah.
- Hasil dikumpulkan ke index slice (tanpa lock, urutan terjaga) atau variabel terpisah, lalu dibaca setelah `Wait`.
- `SetLimit` membatasi konkurensi (Go memblokir), `TryGo` menolak saat penuh (load shedding). Jangan `Go` dari dalam grup terbatas yang sama: deadlock.
- errgroup tidak menangkap panic, tidak mengumpulkan semua error, dan tidak boleh dipakai ulang.
- `singleflight` menggabungkan pemanggilan bersamaan dengan key yang sama. Ia bukan cache, hasil dan error dibagi ke semua penunggu, dan context pemanggil pertama memengaruhi semuanya.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

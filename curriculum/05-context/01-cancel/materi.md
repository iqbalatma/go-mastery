# Cancel Propagation & Context Tree

Kamu sudah sering menulis `ctx context.Context` sebagai parameter pertama, meneruskan `r.Context()` ke query database, dan mungkin pernah menulis `ctx, cancel := context.WithTimeout(...)` karena "begitu contohnya". Topik ini menjawab pertanyaan yang sering dilewati: **untuk apa sebenarnya context ada, dan apa yang terjadi saat `cancel()` dipanggil?** Hampir semua bug context di production (goroutine bocor, query tetap jalan setelah client pergi, audit log yang hilang, `context canceled` yang misterius di log) berasal dari model mental yang kabur tentang satu hal: **context adalah pohon, dan pembatalan mengalir dari atas ke bawah, tidak pernah ke atas.**

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan untuk apa context dipakai dan kenapa ia dioper ke hampir setiap fungsi.
- **(Dasar)** Membuat context yang bisa dibatalkan, membatalkannya, dan mendeteksi pembatalan lewat `Done()` dan `Err()`.
- **(Dasar)** Menulis goroutine yang berhenti dengan rapi saat context dibatalkan.
- Menggambar pohon context dari kode apa pun dan memprediksi siapa yang ikut batal.
- Memakai `WithCancelCause` dan `context.Cause` untuk tahu *kenapa* sesuatu dibatalkan.
- Menjelaskan kenapa `cancel` wajib dipanggil, dan membaca peringatan `go vet` lostcancel.
- Memakai `r.Context()` dengan benar di handler HTTP, dan `context.WithoutCancel` untuk kerja yang harus tetap jalan.
- Menjelaskan cara kerja propagasi di dalam package `context`, termasuk kapan ia diam-diam membuat goroutine.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Masalah yang diselesaikan context

Bayangkan handler `GET /laporan` yang melakukan tiga hal: query database (2 detik), memanggil service lain (1 detik), lalu merender hasil. Di detik pertama, user menutup tab browser.

Tanpa mekanisme pembatalan, server tetap menyelesaikan semua kerja itu: query tetap jalan, service lain tetap dipanggil, hasilnya dirender lalu dibuang karena tidak ada yang menerima. Kalau ada 1.000 user yang melakukan hal sama saat server sedang lambat, server sibuk mengerjakan 1.000 permintaan yang **sudah tidak diinginkan siapa pun**, dan permintaan baru ikut antre. Inilah cara sebuah server "tenggelam".

Context menyelesaikan ini dengan memberi setiap request sebuah **sinyal batal** yang bisa dibawa ke semua fungsi dan goroutine yang mengerjakan request itu. Saat request selesai atau client pergi, sinyal dinyalakan, dan semua pekerja yang memperhatikan sinyal itu berhenti.

Istilah yang sering dipakai: context membawa **lifetime yang terikat request** (*request-scoped lifetime*). Selain sinyal batal, context juga bisa membawa batas waktu (topik berikutnya) dan sedikit data per request (topik ketiga).

### Analogi: rombongan wisata dan peluit

Bayangkan sebuah tur wisata. Ketua rombongan membagi peserta menjadi beberapa kelompok, dan tiap kelompok punya pemandu yang membagi lagi menjadi grup kecil. Setiap orang membawa **radio** yang tersambung ke pemandunya.

- Kalau **ketua** meniup peluit "tur selesai", semua kelompok dan grup kecil di bawahnya mendengar dan kembali ke bus.
- Kalau **satu pemandu** meniup peluit, hanya kelompoknya (dan grup kecil di bawahnya) yang kembali. Kelompok lain tetap jalan, dan ketua tidak terpengaruh.
- Peluit hanya bisa ditiup **sekali**. Meniup lagi tidak berpengaruh apa-apa.
- Peserta yang tidak pernah mendengarkan radionya tetap berkeliaran. Peluit tidak menyeret orang secara paksa; orang itu harus **memperhatikan** sinyalnya.

Itulah context:

```
                 Background (ketua, tidak pernah batal)
                       │
                 ctx request (pemandu)
                 ┌─────┴─────┐
              ctx query    ctx panggil-service
                             │
                          ctx retry
```

Poin terakhir analogi itu sangat penting: **context tidak membunuh goroutine.** Ia hanya menyalakan sinyal. Kode kamu yang harus memeriksa sinyal itu dan berhenti sendiri.

### Membuat context yang bisa dibatalkan

Setiap pohon context berawal dari akar, biasanya `context.Background()`. Dari akar itu kamu membuat turunan:

```go
ctx, cancel := context.WithCancel(context.Background())
fmt.Println("sebelum:", ctx.Err())
cancel()
<-ctx.Done()
fmt.Println("sesudah:", ctx.Err())
cancel() // aman dipanggil berkali-kali
fmt.Println(ctx)
```

Output:

```
sebelum: <nil>
sesudah: context canceled
context.Background.WithCancel
```

Tiga hal yang perlu diingat:

- `WithCancel` mengembalikan **dua** hal: context baru dan fungsi `cancel` untuk membatalkannya.
- `ctx.Done()` adalah channel yang **ditutup** saat context dibatalkan. Membaca dari channel tertutup langsung berhasil, jadi `<-ctx.Done()` berarti "tunggu sampai batal".
- `ctx.Err()` bernilai `nil` selama context masih hidup, dan berisi alasan setelah batal: `context.Canceled` (teksnya `context canceled`) atau `context.DeadlineExceeded` (dibahas di topik berikutnya).

### Fungsi yang menghormati context

Fungsi yang bisa lama harus memilih: hasil datang duluan, atau context batal duluan. Alatnya adalah `select`:

```go
func lambat(ctx context.Context) (string, error) {
    select {
    case <-time.After(2 * time.Second): // pura-pura kerja 2 detik
        return "data", nil
    case <-ctx.Done():
        return "", ctx.Err()
    }
}

ctx, cancel := context.WithCancel(context.Background())
go func() { time.Sleep(100 * time.Millisecond); cancel() }()
start := time.Now()
s, err := lambat(ctx)
fmt.Printf("%q %v %v\n", s, err, time.Since(start).Round(100*time.Millisecond))
```

Output:

```
"" context canceled 100ms
```

Fungsi berhenti setelah 100 ms, bukan 2 detik. Dalam kode nyata, kamu jarang menulis `select` seperti ini sendiri, karena `db.QueryContext`, `http.NewRequestWithContext`, dan library lain sudah melakukannya di dalam. Tugasmu adalah **meneruskan ctx yang benar** ke mereka.

### Pohon: pembatalan mengalir ke bawah

```go
root, cancelRoot := context.WithCancel(context.Background())
a, cancelA := context.WithCancel(root)
b, cancelB := context.WithCancel(root)
a1, cancelA1 := context.WithCancel(a)
defer cancelRoot(); defer cancelB(); defer cancelA1()

cancelA()
fmt.Println("root:", root.Err(), "a:", a.Err(), "a1:", a1.Err(), "b:", b.Err())
cancelRoot()
fmt.Println("b:", b.Err())
```

Output:

```
root: <nil> a: context canceled a1: context canceled b: <nil>
b: context canceled
```

```
        root            cancelA() → a dan a1 batal
       ┌─┴─┐            root dan b TIDAK terpengaruh
       a   b
       │                cancelRoot() → semua di bawah root batal
       a1
```

Aturannya sederhana dan tidak ada pengecualian: **membatalkan sebuah context membatalkan semua turunannya, tidak pernah induknya atau saudaranya.**

### Goroutine pekerja yang patuh

Pola paling umum: goroutine yang bekerja dalam loop, dan berhenti saat context batal.

```go
ctx, cancel := context.WithCancel(context.Background())
done := make(chan struct{})
go func() {
    defer close(done)
    for {
        select {
        case <-ctx.Done():
            fmt.Println("worker berhenti:", ctx.Err())
            return
        case <-time.After(10 * time.Millisecond):
            // kerjakan satu unit
        }
    }
}()
time.Sleep(35 * time.Millisecond)
cancel()
<-done
```

Output:

```
worker berhenti: context canceled
```

Perhatikan `done`: pemanggil **menunggu** worker benar-benar berhenti. `cancel()` hanya mengirim sinyal; ia tidak menunggu siapa pun. Kalau kamu butuh jaminan "semua sudah berhenti", kamu perlu `sync.WaitGroup` atau channel seperti di atas.

### Selalu panggil cancel

```go
ctx, cancel := context.WithCancel(parent)
defer cancel()
```

Dua baris ini hampir selalu berpasangan. Context turunan **mendaftarkan diri ke induknya**, dan baru dilepas saat dibatalkan. Kalau `cancel` tidak pernah dipanggil, turunan itu (dan apa pun yang ia pegang, misalnya timer) tetap tersimpan selama induknya hidup. Untuk context yang induknya hidup selama proses (misalnya context server), itu memory leak.

`go vet` membantu menangkap kesalahan ini:

```go
ctx, _ := context.WithTimeout(context.Background(), time.Second)
```

```
the cancel function returned by context.WithTimeout should be called, not discarded, to avoid a context leak
```

### Handler HTTP: pakai r.Context()

Server `net/http` membuat context untuk setiap request. Context itu **dibatalkan saat client memutus koneksi** atau saat `ServeHTTP` selesai. Jadi di handler, selalu mulai dari `r.Context()`:

```go
func laporan(w http.ResponseWriter, r *http.Request) {
    rows, err := db.QueryContext(r.Context(), "SELECT ...") // ikut batal kalau client pergi
    ...
}
```

Kesalahan yang sering terjadi adalah menulis `context.Background()` di handler. Kode tetap jalan, tapi koneksi ke client sudah putus dan query tetap berjalan sampai selesai.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Context** | Nilai yang membawa sinyal batal, batas waktu, dan data per request melintasi fungsi dan goroutine. |
| **Root context** | Akar pohon: `context.Background()` (umum) atau `context.TODO()` (penanda "belum tahu ctx mana yang benar"). Tidak pernah batal. |
| **Derived context** (turunan) | Context yang dibuat dari context lain lewat `WithCancel`, `WithTimeout`, `WithValue`, dsb. |
| **CancelFunc** | Fungsi `cancel` yang dikembalikan `WithCancel`. Aman dipanggil berkali-kali dan dari banyak goroutine. |
| **Done channel** | Channel dari `ctx.Done()` yang ditutup saat context batal. Bisa dipakai di `select`. |
| **Err** | `ctx.Err()`: `nil` selama hidup, `context.Canceled` atau `context.DeadlineExceeded` setelah batal. |
| **Cause** | Alasan pembatalan yang lebih spesifik, diisi lewat `WithCancelCause` dan dibaca dengan `context.Cause(ctx)`. |
| **Propagasi** | Pembatalan induk menjalar ke semua turunannya secara otomatis. |
| **Goroutine leak** | Goroutine yang tidak pernah berhenti karena menunggu sesuatu yang tidak akan datang. Memakan memori selamanya. |
| **Request-scoped** | Sesuatu yang hidupnya terikat satu request: dibuat saat request masuk, selesai saat request selesai. |
| **Cooperative cancellation** | Pembatalan yang bergantung pada kerja sama: kode harus memeriksa sinyal dan berhenti sendiri. Go tidak bisa "membunuh" goroutine dari luar. |

### Cek pemahaman

**1.** Apakah `cancel()` menghentikan goroutine yang sedang berjalan?

<details><summary>Jawaban</summary>

Tidak secara langsung. `cancel()` hanya menutup channel `Done()` dan mengisi `Err()`. Goroutine yang memeriksa `ctx.Done()` (lewat `select`) atau memanggil fungsi yang menghormati ctx akan berhenti sendiri. Goroutine yang mengabaikan ctx tetap berjalan.

</details>

**2.** Pohon: `root → a → a1` dan `root → b`. Kamu memanggil cancel milik `a`. Context mana saja yang batal?

<details><summary>Jawaban</summary>

`a` dan `a1`. `root` dan `b` tetap hidup. Pembatalan mengalir ke bawah, tidak ke atas atau ke samping.

</details>

**3.** Apa nilai `ctx.Err()` sebelum dan sesudah `cancel()`?

<details><summary>Jawaban</summary>

Sebelum: `nil`. Sesudah: `context.Canceled`, yang dicetak sebagai `context canceled`. Kalau batalnya karena batas waktu, nilainya `context.DeadlineExceeded`.

</details>

**4.** Kenapa `ctx, _ := context.WithCancel(parent)` dianggap salah, padahal programnya jalan?

<details><summary>Jawaban</summary>

Context turunan terdaftar di induknya dan baru dilepas saat dibatalkan. Kalau cancel dibuang, turunan itu tertahan selama induknya hidup (leak). `go vet` melaporkannya: "the cancel function ... should be called, not discarded, to avoid a context leak". Pola yang benar: `defer cancel()`.

</details>

**5.** Di handler HTTP, kenapa query database harus memakai `r.Context()` dan bukan `context.Background()`?

<details><summary>Jawaban</summary>

`r.Context()` dibatalkan saat client memutus koneksi atau handler selesai. Dengan meneruskannya ke `QueryContext`, query ikut dihentikan saat hasilnya sudah tidak dibutuhkan. Dengan `Background()`, query tetap jalan sampai selesai dan membuang resource server.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa context dirancang seperti ini

Sebelum package `context` (masuk stdlib di Go 1.7), setiap library punya cara sendiri untuk pembatalan: channel `quit`, field `Cancel` di `http.Request`, timeout per koneksi. Menyambungkan semuanya dalam satu request itu sulit. Context menyatukannya menjadi satu interface kecil:

```go
type Context interface {
    Deadline() (deadline time.Time, ok bool)
    Done() <-chan struct{}
    Err() error
    Value(key any) any
}
```

Beberapa keputusan desain yang penting:

- **Immutable.** Tidak ada method `Cancel()` di interface. Context hanya bisa *dibaca*. Kemampuan membatalkan (`CancelFunc`) diberikan terpisah kepada pembuatnya. Fungsi yang menerima `ctx` bisa mengamati pembatalan, tapi tidak bisa membatalkan induknya. Ini alasan pembatalan tidak pernah mengalir ke atas.
- **Turunan, bukan modifikasi.** Untuk menambah batas waktu atau value, kamu membuat context baru yang membungkus yang lama. Hasilnya adalah pohon, dan satu context bisa dibagikan ke banyak goroutine dengan aman.
- **Kooperatif.** Go sengaja tidak punya cara membunuh goroutine dari luar, karena goroutine yang dihentikan paksa bisa meninggalkan lock terkunci atau data setengah ditulis. Context hanya memberi sinyal; kode yang memutuskan kapan aman berhenti.
- **Channel untuk sinyal.** `Done()` mengembalikan channel, sehingga sinyal batal bisa digabung dengan channel lain di `select`. Menutup channel adalah broadcast: semua pembaca menerimanya sekaligus.

---

## 2. Anatomi pohon context

Setiap fungsi `With*` membungkus induknya. Contoh pohon dari handler sungguhan:

```go
func (s *Server) handleOrder(w http.ResponseWriter, r *http.Request) {
    ctx := r.Context()                                   // (1) dari net/http
    ctx, cancel := context.WithTimeout(ctx, 3*time.Second) // (2)
    defer cancel()

    g, gctx := errgroup.WithContext(ctx)                 // (3) cancelCtx di dalam errgroup
    g.Go(func() error { return s.stock.Reserve(gctx, ...) })
    g.Go(func() error { return s.pay.Charge(gctx, ...) })
    ...
}
```

```
Background
  └─ cancelCtx (milik net/http per koneksi)
       └─ cancelCtx (milik request, r.Context())          ← batal saat client pergi / handler selesai
            └─ timerCtx 3s (2)                            ← batal saat 3 detik habis atau cancel()
                 └─ cancelCtx errgroup (3)                ← batal saat salah satu g.Go error
                      ├─ dipakai Reserve
                      └─ dipakai Charge
```

Siapa pun di level mana pun yang batal, semua yang di bawahnya ikut batal. `Charge` bisa batal karena: client pergi, 3 detik habis, atau `Reserve` gagal. Dari dalam `Charge`, ketiga sebab itu terlihat sama: `ctx.Err()` bernilai `context.Canceled` atau `DeadlineExceeded`. Untuk membedakan *kenapa*, pakai `Cause` (bagian 4).

### Cara mencetak pohon

`fmt.Println(ctx)` memanggil method `String()` setiap lapisan, sehingga kamu bisa melihat rantainya saat debugging. Contoh dengan `WithValue`, `WithTimeout`, lalu `WithoutCancel`:

```
context.Background.WithValue(main.k, req-42).WithDeadline(2026-12-09 15:28:27.097283 +0700 WIB m=+1.035456543 [999.892375ms]).WithoutCancel
```

Jangan bergantung pada format string ini di kode. Ia hanya untuk manusia.

---

## 3. Done, Err, dan urutan yang dijamin

Kontrak resmi interface:

- `Done()` boleh mengembalikan `nil` jika context **tidak pernah bisa batal**. `context.Background().Done() == nil` bernilai `true`. Membaca dari channel nil memblokir selamanya, jadi `select` dengan `case <-ctx.Done()` pada Background tidak pernah terpilih. Itu perilaku yang benar.
- Pemanggilan `Done()` berturut-turut mengembalikan channel yang **sama** (`ctx.Done() == ctx.Done()` bernilai `true`). Kamu boleh menyimpannya di variabel sebelum loop.
- Setelah `Done()` tertutup, `Err()` dijamin **non-nil**, dan nilainya tidak berubah lagi.
- Sebelum `Done()` tertutup, `Err()` bernilai `nil`.

### Cek non-blocking

Untuk sekadar bertanya "sudah batal belum?" tanpa menunggu:

```go
select {
case <-ctx.Done():
    return ctx.Err()
default:
}
```

Atau cukup `if ctx.Err() != nil`. Keduanya setara. Pola ini berguna di awal setiap iterasi loop CPU-bound yang tidak punya titik tunggu.

### Membandingkan error

Selalu pakai `errors.Is`, karena library sering membungkus error context:

```go
err := fmt.Errorf("query: %w", context.Canceled)
fmt.Println(errors.Is(err, context.Canceled)) // true
```

Beberapa driver database dan library HTTP mengembalikan error *mereka sendiri* saat context batal (misalnya `net/http` mengembalikan `*url.Error` yang membungkus `context.Canceled`). `errors.Is` bekerja selama mereka membungkus dengan benar.

---

## 4. WithCancelCause dan context.Cause (Go 1.20+)

`ctx.Err()` hanya punya dua nilai. Saat debugging production, "context canceled" di log nyaris tidak berguna: dibatalkan oleh siapa? Karena apa? `WithCancelCause` membiarkan pembatal menyertakan alasan:

```go
c, cancel := context.WithCancelCause(context.Background())
errDB := errors.New("db mati")
cancel(errDB)
fmt.Println(c.Err(), "|", context.Cause(c))

child, cch := context.WithCancel(c)
defer cch()
fmt.Println(child.Err(), "|", context.Cause(child))
```

Output:

```
context canceled | db mati
context canceled | db mati
```

Hal penting:

- `Err()` **tetap** `context.Canceled`. Kode lama yang mengecek `errors.Is(err, context.Canceled)` tidak rusak.
- Cause ikut menjalar ke turunan.
- `cancel(nil)` membuat cause sama dengan `context.Canceled`.
- `context.Cause` pada context yang belum batal (atau Background) mengembalikan `nil`.
- **Cause pertama yang menang.** Kalau induk sudah membatalkan anak dengan cause A, memanggil cancel anak dengan cause B tidak mengubah apa pun:

```go
parent, pc := context.WithCancelCause(context.Background())
child, cc := context.WithCancelCause(parent)
pc(errors.New("A"))
cc(errors.New("B"))
fmt.Println(context.Cause(child)) // A
```

Varian untuk batas waktu juga ada: `WithTimeoutCause` dan `WithDeadlineCause` (Go 1.21). Detailnya di topik berikutnya.

Pola praktis: saat sebuah goroutine pekerja gagal dan membatalkan saudara-saudaranya, sertakan error-nya sebagai cause. Saudara yang batal bisa me-log `context.Cause(ctx)`, sehingga log menunjukkan akar masalah, bukan sekadar "canceled". `errgroup.WithContext` versi sekarang memakai `WithCancelCause` di dalamnya, sehingga `context.Cause(gctx)` berisi error pertama dari grup.

---

## 5. Cara kerja di dalam: propagateCancel

Mari lihat apa yang terjadi saat `WithCancel(parent)` dipanggil. Struktur utamanya (disederhanakan dari `context/context.go`, Go 1.26):

```go
type cancelCtx struct {
    Context                         // induk

    mu       sync.Mutex
    done     atomic.Value           // chan struct{}, dibuat malas (lazy)
    children map[canceler]struct{}  // turunan yang harus ikut dibatalkan
    err      atomic.Value           // diisi saat batal
    cause    error
}
```

Saat dibuat, anak memanggil `propagateCancel(parent, child)`:

```go
func (c *cancelCtx) propagateCancel(parent Context, child canceler) {
    c.Context = parent

    done := parent.Done()
    if done == nil {
        return // induk tidak pernah batal (Background, WithoutCancel)
    }

    select {
    case <-done:
        child.cancel(false, parent.Err(), Cause(parent)) // induk sudah batal
        return
    default:
    }

    if p, ok := parentCancelCtx(parent); ok {
        // induk adalah *cancelCtx bawaan (atau membungkusnya)
        p.mu.Lock()
        p.children[child] = struct{}{}   // cukup daftar di map
        p.mu.Unlock()
        return
    }

    if a, ok := parent.(afterFuncer); ok {
        // induk punya method AfterFunc: minta dipanggil balik
        stop := a.AfterFunc(func() { child.cancel(false, parent.Err(), Cause(parent)) })
        ...
        return
    }

    // induk adalah implementasi Context kustom yang tidak dikenal
    go func() {
        select {
        case <-parent.Done():
            child.cancel(false, parent.Err(), Cause(parent))
        case <-child.Done():
        }
    }()
}
```

Ada empat jalur:

```
induk.Done() == nil ──────────────► tidak perlu apa-apa (tidak bisa batal)
induk sudah batal ────────────────► anak langsung batal
induk *cancelCtx bawaan ──────────► daftar di map children (murah, tanpa goroutine)
induk punya AfterFunc ────────────► daftarkan callback
induk kustom tak dikenal ─────────► 1 goroutine per anak yang menunggu induk
```

### Saat cancel dipanggil

```go
func (c *cancelCtx) cancel(removeFromParent bool, err, cause error) {
    c.mu.Lock()
    if c.err.Load() != nil {
        c.mu.Unlock()
        return              // sudah batal: no-op (ini sebabnya cancel idempoten)
    }
    c.err.Store(err)
    c.cause = cause
    close(done)             // semua <-ctx.Done() terbangun sekaligus
    for child := range c.children {
        child.cancel(false, err, cause)   // rekursif ke bawah
    }
    c.children = nil
    c.mu.Unlock()

    if removeFromParent {
        removeChild(c.Context, c)          // lepas dari map milik induk
    }
}
```

```
cancel(root)
   │ close(root.done)
   ├──► cancel(a)  ── close(a.done) ──► cancel(a1) ── close(a1.done)
   └──► cancel(b)  ── close(b.done)
```

Dari sini beberapa fakta yang sering ditanyakan menjadi jelas:

- **Kenapa cancel idempoten?** Pengecekan `c.err != nil` di awal.
- **Kenapa wajib memanggil cancel?** Selama anak belum batal, ia ada di map `children` milik induk. `removeFromParent` hanya terjadi saat kamu memanggil `cancel()` sendiri (atau timer-nya habis). Untuk induk yang berumur panjang, map ini terus membesar.
- **Kenapa membatalkan anak tidak memengaruhi induk?** Tidak ada kode yang berjalan ke atas, selain menghapus diri dari map induk.
- **Kenapa `Done()` murah?** Channel dibuat malas saat pertama kali diminta. Context yang tidak pernah ditanya `Done()`-nya dan dibatalkan cukup menyimpan `closedchan` (channel global yang sudah tertutup).

### Goroutine tersembunyi pada context kustom

Jalur terakhir punya biaya yang sering tidak disadari. Program ini sudah dijalankan di Go 1.26:

```go
type wrapped struct{ ctx context.Context } // menyembunyikan *cancelCtx

func (w wrapped) Deadline() (time.Time, bool) { return w.ctx.Deadline() }
func (w wrapped) Done() <-chan struct{}       { return w.ctx.Done() }
func (w wrapped) Err() error                  { return w.ctx.Err() }
func (w wrapped) Value(k any) any             { return nil } // tidak meneruskan lookup

parent, cancel := context.WithCancel(context.Background())
defer cancel()
fmt.Println("awal:", runtime.NumGoroutine())
for range 3 {
    _, c := context.WithCancel(parent)
    defer c()
}
fmt.Println("3 anak dari *cancelCtx:", runtime.NumGoroutine())
w := wrapped{parent}
for range 3 {
    _, c := context.WithCancel(w)
    defer c()
}
fmt.Println("3 anak dari ctx kustom:", runtime.NumGoroutine())
```

Output:

```
awal: 1
3 anak dari *cancelCtx: 1
3 anak dari ctx kustom: 4
```

`parentCancelCtx` mengenali induk bawaan dengan bertanya `parent.Value(&cancelCtxKey)`. Karena `wrapped.Value` tidak meneruskan pertanyaan itu, package context tidak bisa menemukan `*cancelCtx` di dalamnya, sehingga ia jatuh ke jalur goroutine. Di server dengan ribuan request per detik, satu goroutine ekstra per turunan berarti tekanan scheduler dan memori yang tidak perlu.

Pelajaran: kalau kamu terpaksa menulis tipe Context sendiri, **embed** `context.Context` induknya (sehingga `Value` diteruskan), atau implementasikan method `AfterFunc` (bagian topik berikutnya). Lebih baik lagi: hampir tidak pernah ada alasan menulis Context sendiri.

---

## 6. Propagasi ke goroutine anak: pola yang benar

### Pola 1: generator yang bisa berhenti

Bug klasik goroutine leak:

```go
func angka() <-chan int {
    ch := make(chan int)
    go func() {
        for i := 0; ; i++ {
            ch <- i // macet selamanya saat pembaca berhenti membaca
        }
    }()
    return ch
}
```

Pembaca yang mengambil 5 angka lalu pergi meninggalkan goroutine yang terblokir di `ch <- i` selamanya. Perbaikannya, setiap send dijaga oleh `ctx.Done()`:

```go
func angka(ctx context.Context) <-chan int {
    ch := make(chan int)
    go func() {
        defer close(ch)
        for i := 0; ; i++ {
            select {
            case ch <- i:
            case <-ctx.Done():
                return
            }
        }
    }()
    return ch
}
```

Aturannya: **setiap operasi channel yang bisa memblokir di goroutine pekerja harus punya jalan keluar lewat `ctx.Done()`.**

### Pola 2: fan-out dengan pembatalan saudara

Saat beberapa goroutine bekerja untuk satu tujuan, kegagalan satu biasanya membuat kerja yang lain sia-sia:

```go
ctx, cancel := context.WithCancelCause(ctx)
defer cancel(nil)

var wg sync.WaitGroup
for _, t := range tugas {
    wg.Go(func() {
        if err := t(ctx); err != nil {
            cancel(err) // saudara-saudara ikut batal, cause = err
        }
    })
}
wg.Wait()
```

Ini inti dari `errgroup.WithContext`. Tiga hal yang harus selalu ada: context turunan khusus untuk grup, pembatalan dengan cause saat ada yang gagal, dan **menunggu semua goroutine** sebelum return. Tanpa langkah terakhir, goroutine yang masih berjalan bisa menulis ke variabel yang sudah dianggap selesai oleh pemanggil.

`sync.WaitGroup.Go` tersedia sejak Go 1.25. Di versi lama, tulis `wg.Add(1)` dan `defer wg.Done()` sendiri.

### Pola 3: yang tercepat menang

Saat mengirim permintaan yang sama ke beberapa replica dan mengambil hasil pertama, sisanya harus dibatalkan dan ditunggu:

```go
ch := make(chan result, len(sources)) // buffer: pengirim tidak pernah macet
for _, src := range sources {
    wg.Go(func() { v, err := src(ctx); ch <- result{v, err} })
}
r := <-ch
cancel()   // hentikan yang lain
wg.Wait()  // pastikan mereka benar-benar berhenti
```

Buffer sebesar jumlah goroutine penting: tanpa buffer, goroutine yang selesai setelah pemenang ditentukan akan macet di send karena tidak ada lagi yang membaca.

---

## 7. Selalu panggil cancel: lostcancel

Analyzer `lostcancel` di `go vet` memeriksa dua kesalahan:

**Cancel dibuang:**

```go
ctx, _ := context.WithTimeout(context.Background(), time.Second)
```

```
the cancel function returned by context.WithTimeout should be called, not discarded, to avoid a context leak
```

**Cancel tidak dipanggil di semua jalur:**

```go
func cari(parent context.Context, id int) error {
    ctx, cancel := context.WithCancel(parent)
    if id < 0 {
        return errors.New("id tidak valid") // cancel terlewat di jalur ini
    }
    defer cancel()
    ...
}
```

```
main.go:9:2: the cancel function is not used on all paths (possible context leak)
main.go:11:3: this return statement may be reached without using the cancel var defined on line 9
```

Perbaikannya selalu sama: `defer cancel()` **tepat di baris berikutnya** setelah context dibuat.

Kapan *tidak* memakai `defer cancel()`? Saat context harus hidup lebih lama dari fungsi yang membuatnya, misalnya dikembalikan ke pemanggil bersama cancel-nya (seperti `WithCancel` itu sendiri), atau dipegang goroutine background yang memanggil cancel saat selesai. Di kasus itu, tanggung jawab memanggil cancel harus jelas berpindah tangan.

### Jebakan: cancel di dalam loop

```go
for _, id := range ids {
    ctx, cancel := context.WithTimeout(parent, time.Second)
    defer cancel() // baru dipanggil saat FUNGSI selesai, bukan per iterasi
    fetch(ctx, id)
}
```

Untuk 10.000 id, 10.000 timer dan context tertahan sampai loop selesai. Bungkus badan loop dalam fungsi, atau panggil `cancel()` langsung setelah `fetch`.

---

## 8. r.Context() di server HTTP

Context request di `net/http` dibatalkan dalam tiga situasi:

1. **Client memutus koneksi** (menutup tab, timeout di sisi client, load balancer memutus). Untuk HTTP/1.x, server mendeteksinya lewat goroutine pembaca background pada koneksi. Untuk HTTP/2, lewat frame `RST_STREAM` atau koneksi tertutup.
2. **`ServeHTTP` selesai** (handler return).
3. **Server shutdown** jika kamu memasang `BaseContext` yang dibatalkan saat shutdown.

Konsekuensi untuk handler:

```go
func handler(w http.ResponseWriter, r *http.Request) {
    data, err := svc.Ambil(r.Context())
    if err != nil {
        if r.Context().Err() != nil {
            // client sudah pergi; tidak ada yang membaca response.
            // Jangan log sebagai error 500: ini bukan kegagalan server.
            return
        }
        http.Error(w, "internal error", http.StatusInternalServerError)
        return
    }
    w.Write(data)
}
```

Dua kebiasaan bagus di sini:

- **Bedakan "client pergi" dari "server gagal" di log dan metrik.** Banyak dashboard error rate rusak karena setiap request yang dibatalkan client dihitung sebagai 500. Nginx memakai kode 499 untuk kasus ini. Di Go, kamu bisa mencatatnya sebagai metrik terpisah.
- **Jangan bocorkan isi error ke client.** `http.Error(w, err.Error(), 500)` bisa mengirim detail koneksi database ke publik.

### Jebakan: goroutine yang memakai r.Context() setelah handler return

```go
func handler(w http.ResponseWriter, r *http.Request) {
    go kirimEmail(r.Context(), ...) // context ini batal begitu handler return!
    w.WriteHeader(http.StatusAccepted)
}
```

Begitu handler return, `r.Context()` dibatalkan, dan `kirimEmail` gagal dengan `context canceled` sebelum sempat mengirim. Bug ini sering lolos di lokal (koneksi cepat) dan muncul di production. Solusinya di bagian berikut.

---

## 9. WithoutCancel (Go 1.21): kerja yang harus tetap jalan

Beberapa kerja harus selesai walaupun request sudah selesai: audit log, invalidasi cache, mengirim event ke message broker, cleanup. Tapi kamu masih ingin membawa **value** dari request (request ID, trace span) supaya log-nya bisa dikorelasikan.

Sebelum Go 1.21, orang menulis `context.Background()` dan kehilangan semua value, atau menulis tipe context kustom. Sekarang:

```go
type k struct{}
req, cancelReq := context.WithTimeout(context.WithValue(context.Background(), k{}, "req-42"), time.Second)
bg := context.WithoutCancel(req)
cancelReq()
_, hasDL := bg.Deadline()
fmt.Println(req.Err(), bg.Err(), bg.Value(k{}), hasDL, bg.Done() == nil, context.Cause(bg))
```

Output:

```
context canceled <nil> req-42 false true <nil>
```

`WithoutCancel(parent)`:

- **Mewarisi** semua value dari parent.
- **Tidak** mewarisi pembatalan: `Done()` bernilai `nil`, `Err()` selalu `nil`.
- **Tidak** mewarisi deadline: `Deadline()` mengembalikan `ok == false`.
- `Cause` mengembalikan `nil`.

Bahaya `WithoutCancel` adalah kerja tanpa batas. Context yang tidak pernah batal berarti goroutine bisa hidup selamanya kalau service yang dipanggil hang. Karena itu **selalu pasang batas waktu baru**:

```go
func handler(w http.ResponseWriter, r *http.Request) {
    ...
    ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
    go func() {
        defer cancel()
        audit.Tulis(ctx, ...)
    }()
}
```

Untuk aplikasi yang serius, kerja background seperti ini juga harus ikut **graceful shutdown**: daftarkan ke `sync.WaitGroup` milik server, supaya proses tidak keluar sebelum audit log selesai ditulis.

---

## 10. Bug production yang nyata

**1. Query tetap jalan setelah client pergi.** Handler memakai `context.Background()` atau `context.TODO()` "sementara" yang tidak pernah diganti. Saat database lambat, request yang sudah ditinggal client terus menumpuk dan connection pool habis. Gejala: latency naik terus walaupun traffic turun.

**2. Kerja background mati tiba-tiba.** Goroutine yang dibuat di handler memakai `r.Context()`. Di lokal berhasil, di production 30% email tidak terkirim dengan log `context canceled`. Solusi: `WithoutCancel` + timeout baru.

**3. Goroutine leak dari generator.** Pipeline `<-chan T` yang pengirimnya tidak memeriksa `ctx.Done()`. `runtime.NumGoroutine()` naik perlahan selama berhari-hari sampai OOM. Deteksi dengan `/debug/pprof/goroutine?debug=1`, cari ribuan goroutine dengan stack yang sama di `chan send`.

**4. "context canceled" di log tanpa penjelasan.** Satu goroutine di grup gagal, membatalkan yang lain, dan semua me-log error mereka masing-masing. Log penuh `context canceled` dan error aslinya tenggelam. Solusi: `WithCancelCause`, dan saat me-log, cetak `context.Cause(ctx)`. Atau hanya log error pertama dari grup.

**5. Context disimpan lalu dipakai ulang.** Struct service menyimpan `ctx` dari request pertama di field. Setelah request pertama selesai, semua operasi berikutnya gagal dengan `context canceled`. Context harus dioper per pemanggilan (dibahas di topik ketiga).

**6. Cancel yang terlalu awal.**

```go
func query(ctx context.Context) (*sql.Rows, error) {
    ctx, cancel := context.WithTimeout(ctx, time.Second)
    defer cancel()
    return db.QueryContext(ctx, "...") // rows dikembalikan, tapi ctx sudah dibatalkan saat return
}
```

Pemanggil membaca `rows.Next()` setelah context dibatalkan dan mendapat error. Saat kamu mengembalikan sesuatu yang masih terikat ke context (rows, stream, response body), pemanggil harus memegang cancel-nya, atau baca semuanya sebelum return.

---

## 11. Checklist best practice

1. **`ctx context.Context` adalah parameter pertama** setiap fungsi yang melakukan I/O atau bisa lama.
2. **Di handler, mulai dari `r.Context()`.** `context.Background()` hanya di `main`, init, test, dan akar kerja background.
3. **`defer cancel()` tepat setelah membuat context**, kecuali tanggung jawabnya berpindah dengan jelas.
4. **Setiap operasi yang bisa memblokir di goroutine pekerja punya jalan keluar `ctx.Done()`.**
5. **Tunggu goroutine anak selesai** (`WaitGroup`, channel) sebelum menganggap kerja selesai. `cancel()` tidak menunggu.
6. **Pakai `errors.Is(err, context.Canceled)`**, bukan `==` atau mencocokkan string.
7. **Bedakan client-pergi dari server-gagal** di log dan metrik.
8. **Pakai `WithCancelCause`** saat membatalkan karena sebuah error, dan log `context.Cause`.
9. **Kerja yang harus melewati umur request: `WithoutCancel` + timeout baru + ikut graceful shutdown.**
10. **Jangan menulis tipe Context sendiri.** Kalau terpaksa, embed induknya supaya tidak memicu goroutine tambahan.

---

## Ringkasan

- Context membawa sinyal batal (dan deadline, dan value) untuk satu unit kerja, biasanya satu request, melintasi fungsi dan goroutine.
- Context membentuk pohon. Pembatalan mengalir ke semua turunan, tidak pernah ke induk atau saudara.
- `Done()` adalah channel yang ditutup saat batal. `Err()` nil selama hidup, lalu `Canceled` atau `DeadlineExceeded`. `Cause()` memberi alasan spesifik.
- Pembatalan bersifat kooperatif: kode harus memeriksa `ctx.Done()` dan berhenti sendiri, dan pemanggil harus menunggu kalau butuh jaminan berhenti.
- `cancel` wajib dipanggil karena turunan terdaftar di map `children` induknya. `go vet` lostcancel menangkap kelalaian ini.
- Di dalam, turunan dari context bawaan cukup didaftarkan di map. Turunan dari context kustom yang tidak dikenal memakai satu goroutine per anak.
- `r.Context()` batal saat client pergi atau handler selesai. Kerja yang harus lanjut memakai `WithoutCancel` dengan timeout baru.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

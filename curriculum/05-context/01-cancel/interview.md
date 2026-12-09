# Interview: Cancel Propagation & Context Tree

Context muncul di hampir setiap interview backend Go, biasanya diselipkan di soal concurrency atau desain HTTP service. Junior cukup tahu "teruskan ctx dan panggil cancel". Senior diharapkan bisa menjelaskan pohon, propagasi, goroutine leak, dan kapan pembatalan *tidak* diinginkan. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Untuk apa context ada? Apa yang terjadi tanpa context?

<details><summary>Lihat jawaban</summary>

Context membawa lifetime satu unit kerja (biasanya satu request) melintasi batas fungsi, goroutine, dan library: sinyal batal, deadline, dan sedikit value request-scoped.

Tanpa context, server tidak punya cara standar untuk berhenti mengerjakan request yang sudah ditinggal client. Saat sistem lambat, kerja sia-sia menumpuk (query, panggilan service lain) dan menghabiskan connection pool, sehingga request baru ikut lambat. Context membuat "berhenti saat tidak dibutuhkan lagi" bisa disambungkan dari handler sampai driver database dengan satu parameter.

</details>

### Kenapa interface Context tidak punya method Cancel()?

<details><summary>Lihat jawaban</summary>

Supaya kemampuan *mengamati* pembatalan terpisah dari kemampuan *memicu* pembatalan. Fungsi yang menerima `ctx` hanya bisa membaca `Done()`/`Err()`. `CancelFunc` dipegang oleh pembuat context. Akibatnya fungsi yang dipanggil tidak bisa membatalkan pekerjaan pemanggilnya atau saudara-saudaranya. Pembatalan hanya mengalir ke bawah, sehingga pohon context mudah dinalar. Untuk membatalkan sesuatu, fungsi membuat turunan sendiri.

</details>

### Apa yang terjadi saat cancel() dipanggil? Apakah goroutine langsung berhenti?

<details><summary>Lihat jawaban</summary>

`cancel()` mengunci mutex context, mengisi `err` (dan `cause`), menutup channel `done`, lalu memanggil cancel pada semua anak di map `children` secara rekursif, dan terakhir melepas dirinya dari map induk.

Goroutine **tidak** dihentikan paksa. Go tidak punya mekanisme membunuh goroutine dari luar. Goroutine yang menunggu di `select` dengan `<-ctx.Done()` terbangun, dan kode di dalamnya memutuskan untuk berhenti. Goroutine yang sedang menjalankan loop CPU tanpa memeriksa ctx tetap jalan. `cancel()` juga tidak menunggu siapa pun. Kalau butuh jaminan berhenti, pakai WaitGroup.

</details>

### Kenapa cancel wajib dipanggil walaupun context-nya sudah tidak dipakai?

<details><summary>Lihat jawaban</summary>

Saat dibuat dari induk yang bisa batal, turunan mendaftarkan diri di map `children` milik induk (dan `WithTimeout` juga membuat timer). Turunan baru dilepas saat ia dibatalkan. Kalau cancel tidak dipanggil dan induknya berumur panjang (misalnya context server atau context worker yang hidup selamanya), map itu terus bertambah: memory leak. `go vet` (analyzer `lostcancel`) melaporkan cancel yang dibuang atau tidak dipanggil di semua jalur. Pola standar: `defer cancel()` di baris berikutnya.

</details>

### Kapan context request di net/http dibatalkan?

<details><summary>Lihat jawaban</summary>

Saat client memutus koneksi (untuk HTTP/1.x dideteksi oleh goroutine pembaca background pada koneksi, untuk HTTP/2 lewat reset stream), dan saat `ServeHTTP` return. Kalau server memakai `BaseContext` yang dibatalkan saat shutdown, juga saat shutdown.

Implikasinya: semua I/O di handler harus memakai `r.Context()`, dan goroutine yang dibuat di handler lalu masih berjalan setelah handler return tidak boleh memakai `r.Context()` mentah-mentah.

</details>

### Bagaimana menjalankan kerja background dari handler yang tetap jalan setelah response terkirim?

<details><summary>Lihat jawaban</summary>

`ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)`, lalu goroutine yang `defer cancel()`.

- `WithoutCancel` (Go 1.21) mempertahankan value (request ID, trace span) tapi memutus pembatalan dan deadline dari induk.
- Timeout baru wajib, karena context tanpa batas bisa membuat goroutine hidup selamanya kalau dependency hang.
- Untuk production, goroutine itu juga harus didaftarkan ke mekanisme graceful shutdown (WaitGroup milik server) supaya proses tidak keluar di tengah jalan. Untuk kerja yang tidak boleh hilang sama sekali, pakai queue yang persisten, bukan goroutine.

</details>

### Apa beda Err() dan context.Cause()?

<details><summary>Lihat jawaban</summary>

`Err()` hanya punya dua nilai non-nil: `context.Canceled` dan `context.DeadlineExceeded`. `Cause()` (Go 1.20) mengembalikan alasan yang diberikan lewat `WithCancelCause`, `WithTimeoutCause`, atau `WithDeadlineCause`, dan ikut menjalar ke turunan. Jika tidak ada cause khusus, `Cause` sama dengan `Err()`. Untuk context yang belum batal, `nil`.

Desain ini menjaga kompatibilitas: kode lama tetap mengecek `errors.Is(err, context.Canceled)`, sementara log bisa mencetak penyebab sebenarnya. Cause pertama yang menang; membatalkan ulang dengan cause lain tidak berpengaruh.

</details>

### Bagaimana propagasi pembatalan diimplementasikan di dalam package context?

<details><summary>Lihat jawaban</summary>

Di `propagateCancel`, saat turunan dibuat:

1. Jika `parent.Done() == nil` (Background, WithoutCancel), tidak ada yang perlu dilakukan.
2. Jika induk sudah batal, anak langsung dibatalkan.
3. Jika induk adalah `*cancelCtx` bawaan (dideteksi lewat `parent.Value(&cancelCtxKey)`), anak didaftarkan di map `children` induk. Tanpa goroutine.
4. Jika induk mengimplementasikan method `AfterFunc`, anak mendaftarkan callback lewat method itu.
5. Selain itu, dibuat **satu goroutine** yang menunggu `parent.Done()` atau `child.Done()`.

Jalur 5 adalah biaya tersembunyi context kustom yang tidak meneruskan `Value` ke induknya: setiap turunan memakai satu goroutine.

</details>

### Kapan boleh memakai context.TODO()?

<details><summary>Lihat jawaban</summary>

Secara perilaku `TODO()` identik dengan `Background()`. Bedanya hanya niat: `TODO` adalah penanda "di sini seharusnya ada ctx yang benar, tapi belum tersedia", misalnya saat refactor bertahap menambah parameter ctx ke codebase lama. Ia mudah dicari dengan grep. `Background()` dipakai untuk akar yang memang disengaja: `main`, inisialisasi, test, dan akar kerja background. Di handler HTTP, keduanya hampir selalu salah.

</details>

---

## Tebak Output

### Soal 1

```go
root, cancelRoot := context.WithCancel(context.Background())
a, cancelA := context.WithCancel(root)
b, cancelB := context.WithCancel(root)
a1, cancelA1 := context.WithCancel(a)
defer cancelRoot(); defer cancelB(); defer cancelA1()

cancelA()
fmt.Println("root:", root.Err(), "a:", a.Err(), "a1:", a1.Err(), "b:", b.Err())
```

<details><summary>Lihat jawaban</summary>

```
root: <nil> a: context canceled a1: context canceled b: <nil>
```

Pembatalan `a` menjalar ke `a1` (turunannya), tidak ke `root` (induk) atau `b` (saudara).

</details>

### Soal 2

```go
parent, pc := context.WithCancelCause(context.Background())
child, cc := context.WithCancelCause(parent)
pc(errors.New("A"))
cc(errors.New("B"))
fmt.Println(context.Cause(child))
```

<details><summary>Lihat jawaban</summary>

`A`

Saat `pc` dipanggil, anak ikut dibatalkan dengan cause A. Pemanggilan `cc` berikutnya menemukan anak sudah batal dan tidak melakukan apa-apa. Cause pertama yang menang.

</details>

### Soal 3

```go
p, cancelP := context.WithCancel(context.Background())
c, cancelC := context.WithCancel(p)
cancelC()
fmt.Println(p.Err(), c.Err())
cancelP()

p3, c3 := context.WithCancel(context.Background())
c3()
anak, cancelAnak := context.WithCancel(p3)
defer cancelAnak()
fmt.Println(anak.Err())
```

<details><summary>Lihat jawaban</summary>

```
<nil> context canceled
context canceled
```

Membatalkan anak tidak memengaruhi induk. Turunan yang dibuat dari induk yang sudah batal langsung batal saat itu juga (jalur "induk sudah batal" di `propagateCancel`).

</details>

### Soal 4

```go
type k struct{}
req, cancelReq := context.WithTimeout(context.WithValue(context.Background(), k{}, "req-42"), time.Second)
bg := context.WithoutCancel(req)
cancelReq()
_, hasDL := bg.Deadline()
fmt.Println(req.Err(), bg.Err(), bg.Value(k{}), hasDL, bg.Done() == nil)
```

<details><summary>Lihat jawaban</summary>

```
context canceled <nil> req-42 false true
```

`WithoutCancel` mempertahankan value tapi tidak mewarisi pembatalan maupun deadline. `Done()`-nya `nil`, sama seperti Background.

</details>

### Soal 5

```go
defer func() { fmt.Println("panic:", recover()) }()
var ctx context.Context
c, cancel := context.WithCancel(ctx)
defer cancel()
fmt.Println(c.Err())
```

<details><summary>Lihat jawaban</summary>

```
panic: cannot create context from nil parent
```

Semua fungsi `With*` menolak induk `nil`. Kalau tidak punya context, pakai `context.Background()` atau `context.TODO()`, jangan `nil`. Staticcheck juga memperingatkan pemanggilan fungsi dengan argumen context `nil`.

</details>

---

## Live Coding

### Tulis fungsi yang menjalankan beberapa tugas paralel dan berhenti di error pertama (tanpa errgroup).

<details><summary>Lihat jawaban</summary>

```go
func RunAll(ctx context.Context, tasks ...func(context.Context) error) error {
    ctx, cancel := context.WithCancelCause(ctx)
    defer cancel(nil)

    var (
        wg    sync.WaitGroup
        once  sync.Once
        first error
    )
    for _, t := range tasks {
        wg.Go(func() {
            if err := t(ctx); err != nil {
                once.Do(func() { first = err })
                cancel(err)
            }
        })
    }
    wg.Wait()
    return first
}
```

Yang dicari interviewer:

- Context turunan khusus grup, dan `defer cancel` supaya tidak bocor walaupun semua sukses.
- Error pertama dicatat dengan aman (`sync.Once` atau mutex), tanpa data race.
- `wg.Wait()` sebelum return: tidak ada goroutine yang masih berjalan setelah fungsi selesai.
- Bonus: menyebut `WithCancelCause` agar tugas lain bisa me-log penyebab aslinya, dan bahwa ini yang dilakukan `errgroup.WithContext`.

</details>

### Generator berikut bocor. Perbaiki.

```go
func ids(db *sql.DB) <-chan int64 {
    ch := make(chan int64)
    go func() {
        rows, _ := db.Query("SELECT id FROM users")
        for rows.Next() {
            var id int64
            rows.Scan(&id)
            ch <- id
        }
        close(ch)
    }()
    return ch
}
```

<details><summary>Lihat jawaban</summary>

```go
func ids(ctx context.Context, db *sql.DB) (<-chan int64, <-chan error) {
    ch := make(chan int64)
    errc := make(chan error, 1)
    go func() {
        defer close(ch)
        defer close(errc)
        rows, err := db.QueryContext(ctx, "SELECT id FROM users")
        if err != nil {
            errc <- err
            return
        }
        defer rows.Close()
        for rows.Next() {
            var id int64
            if err := rows.Scan(&id); err != nil {
                errc <- err
                return
            }
            select {
            case ch <- id:
            case <-ctx.Done():
                errc <- ctx.Err()
                return
            }
        }
        errc <- rows.Err()
    }()
    return ch, errc
}
```

Masalah di versi asli:

1. Jika pembaca berhenti di tengah jalan, goroutine macet di `ch <- id` **selamanya**, dan koneksi database yang dipegang `rows` tidak pernah dikembalikan ke pool. Dua leak sekaligus.
2. Query tidak memakai ctx, jadi tidak bisa dibatalkan.
3. `rows.Close()` tidak pernah dipanggil, dan error diabaikan.

Poin plus: sebutkan bahwa kebocoran koneksi ini akhirnya membuat `db.Query` lain macet menunggu koneksi kosong (`SetMaxOpenConns`), sehingga gejalanya muncul jauh dari penyebabnya.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Model pohon.** Saat ditanya soal context, gambar pohonnya. "Ini Background, ini r.Context(), ini timeout 3 detik, ini grup..." langsung menunjukkan kamu paham arah propagasi.
- **Kooperatif, bukan paksa.** Kandidat kuat selalu menyebut bahwa cancel hanya sinyal, dan pemanggil harus menunggu goroutine selesai kalau butuh jaminan.
- **Kesadaran leak.** Setiap kali menulis goroutine, sebutkan "goroutine ini berhenti saat ...". Kalau kamu tidak bisa menyelesaikan kalimat itu, ada leak.
- **Kaitan ke production.** Query yang tetap jalan setelah client pergi, error rate yang tercemar oleh client disconnect, background job yang mati karena memakai `r.Context()`.

**Red flag yang harus dihindari:**

- Mengatakan "cancel menghentikan goroutine".
- Menulis `ctx, _ := context.WithTimeout(...)` atau lupa `defer cancel()`.
- Memakai `context.Background()` di dalam handler atau di dalam fungsi library yang sudah menerima ctx.
- Mencocokkan error dengan `err.Error() == "context canceled"` atau `err == context.Canceled` pada error yang mungkin dibungkus.
- Meneruskan `r.Context()` ke goroutine yang hidup lebih lama dari handler.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari tujuan: "Context membawa lifetime request, supaya kerja berhenti saat hasilnya tidak dibutuhkan."
2. Jelaskan struktur: "Ia pohon yang immutable. Pembatalan mengalir ke bawah lewat channel Done yang ditutup."
3. Tunjukkan disiplinnya: "`defer cancel()`, select pada `ctx.Done()` di setiap titik tunggu, dan tunggu goroutine anak."
4. Tutup dengan pengecualian: "Untuk kerja yang harus melewati umur request, `WithoutCancel` dengan timeout baru."

**Pertanyaan balik yang bagus:** "Bagaimana kalian membedakan request yang dibatalkan client dari error server di metrik dan alerting?" Pertanyaan ini menunjukkan kamu pernah melihat dashboard yang tercemar `context canceled`.

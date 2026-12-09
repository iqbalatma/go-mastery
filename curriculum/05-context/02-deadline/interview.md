# Interview: Deadline, Timeout & AfterFunc

Pertanyaan timeout adalah cara interviewer menguji apakah kamu pernah mengoperasikan service di production. Hampir semua insiden "service lambat merembet ke semua service lain" bermuara pada timeout yang hilang, terlalu panjang, atau tidak dipropagasi. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda WithTimeout dan WithDeadline?

<details><summary>Lihat jawaban</summary>

Secara implementasi, `WithTimeout(parent, d)` persis `WithDeadline(parent, time.Now().Add(d))`. Bedanya di niat: timeout adalah durasi relatif ("query ini maksimal 2 detik"), deadline adalah titik waktu absolut ("semua harus selesai sebelum jam X", misalnya deadline yang diterima dari upstream). Keduanya membuat `timerCtx` dengan satu timer, dan keduanya mengembalikan cancel yang wajib dipanggil.

</details>

### Apa yang terjadi kalau timeout anak lebih panjang dari induk?

<details><summary>Lihat jawaban</summary>

Deadline induk yang berlaku. Di dalam `WithDeadlineCause`, jika `parent.Deadline()` lebih awal dari yang diminta, fungsi itu langsung mengembalikan `WithCancel(parent)`: tidak ada timer baru. `child.Deadline()` mengembalikan deadline induk.

Ini sengaja: setiap lapisan bisa menulis batas "lokal"-nya sendiri tanpa tahu sisa waktu global, dan yang paling ketat otomatis menang. Konsekuensinya, kamu tidak bisa "memperpanjang" waktu untuk sub-pekerjaan. Kalau memang perlu (misalnya cleanup setelah request selesai), gunakan `WithoutCancel` lalu `WithTimeout` baru.

</details>

### Kenapa cancel harus dipanggil pada WithTimeout, padahal context-nya akan batal sendiri saat waktu habis?

<details><summary>Lihat jawaban</summary>

Karena sampai waktu habis, context itu tetap terdaftar di map `children` induknya dan timer-nya tetap aktif. Untuk timeout 30 detik di endpoint 5.000 rps yang biasanya selesai dalam 20 ms, kamu menahan sekitar 150.000 context dan timer yang tidak berguna. `cancel()` menghentikan timer (`timer.Stop()`) dan melepas context dari induk segera. `go vet` lostcancel memperingatkan jika cancel dibuang.

</details>

### Bagaimana membedakan DeadlineExceeded dan Canceled, dan kenapa itu penting?

<details><summary>Lihat jawaban</summary>

`errors.Is(err, context.DeadlineExceeded)` vs `errors.Is(err, context.Canceled)`. Maknanya berbeda untuk operasional:

- `DeadlineExceeded`: sesuatu terlalu lambat. Ini sinyal untuk alert dan investigasi latency.
- `Canceled`: client pergi, atau saudara di grup gagal. Biasanya bukan kesalahan server.

Menyamakan keduanya mencemari error rate. Bonus: `context.DeadlineExceeded` memenuhi `interface{ Timeout() bool }` (mengembalikan `true`), tapi `errors.Is(context.DeadlineExceeded, os.ErrDeadlineExceeded)` bernilai `false`. Yang kedua berasal dari deadline I/O di `net.Conn`.

</details>

### Bagaimana kamu membagi budget waktu sebuah request ke beberapa dependency?

<details><summary>Lihat jawaban</summary>

1. Request punya deadline total, dari SLA endpoint atau dari header upstream.
2. Setiap hop memakai `WithTimeout(ctx, batasHop)`. Kalau sisa waktu request lebih kecil, aturan "anak tidak melebihi induk" otomatis memotongnya.
3. Sisakan cadangan untuk langkah terakhir (render, tulis cache) dengan `WithDeadline(ctx, dl.Add(-cadangan))`.
4. Sebelum hop mahal, cek `ctx.Deadline()`. Kalau sisa waktu tidak cukup, gagal cepat daripada memulai kerja yang pasti terpotong.
5. Propagasi deadline lintas service: gRPC otomatis lewat `grpc-timeout`. Untuk HTTP, kirim durasi sisa di header dan batasi nilainya di server.

</details>

### Bagaimana membuat net.Conn.Read bisa dibatalkan dengan context?

<details><summary>Lihat jawaban</summary>

Dengan `context.AfterFunc(ctx, func(){ conn.SetReadDeadline(time.Now()) })`. Saat ctx batal, deadline yang sudah lewat membuat `Read` yang sedang menunggu langsung kembali dengan `os.ErrDeadlineExceeded`. Setelah `Read`, panggil `stop()`. Jika hasilnya `false`, callback sudah jalan: **tunggu callback selesai**, reset deadline dengan `SetReadDeadline(time.Time{})`, lalu kembalikan `ctx.Err()`.

Sebelum Go 1.21, polanya memakai goroutine yang `select` pada `ctx.Done()` dan channel selesai. `AfterFunc` menghilangkan goroutine itu: callback hanya didaftarkan di context dan baru dijalankan di goroutine baru saat benar-benar batal.

</details>

### Kamu harus memanggil fungsi library yang tidak menerima context dan kadang hang. Apa pilihanmu?

<details><summary>Lihat jawaban</summary>

Pilihan berurutan dari yang terbaik:

1. Cari versi yang menerima context, atau API tingkat rendah yang mendukung deadline (lalu jembatani dengan `AfterFunc`).
2. Jalankan di goroutine dengan channel hasil **ber-buffer 1**, dan `select` pada hasil vs `ctx.Done()`. Pemanggil bebas saat timeout, dan goroutine tidak bocor setelah fungsi akhirnya selesai.
3. Sadari batasnya: fungsi itu tetap jalan dan memakai resource. Batasi jumlah goroutine "yatim" dengan semaphore, pantau dengan metrik, dan pertimbangkan circuit breaker.
4. Untuk kasus paling parah (CGo yang benar-benar hang), isolasi di proses terpisah yang bisa di-kill.

</details>

### Apa beda http.Client.Timeout, timeout di Transport, dan ctx di request?

<details><summary>Lihat jawaban</summary>

- `Client.Timeout`: batas total satu request termasuk redirect dan membaca body. Default `0` = tanpa batas, sehingga `http.DefaultClient` berbahaya untuk dependency eksternal.
- `Transport` (`DialContext` dengan `net.Dialer.Timeout`, `TLSHandshakeTimeout`, `ResponseHeaderTimeout`): batas per fase, berguna untuk gagal cepat saat koneksi bermasalah.
- `NewRequestWithContext`: batas per pemanggilan, mengikuti budget request yang sedang diproses. Ini yang menghubungkan pemanggilan keluar dengan pembatalan request masuk.

Yang paling ketat yang menang. Di production, pasang ketiganya. Dan context berlaku sampai body selesai dibaca, jadi jangan `defer cancel()` di fungsi yang mengembalikan `resp.Body` mentah.

</details>

### Apakah http.Server.WriteTimeout membatalkan context handler?

<details><summary>Lihat jawaban</summary>

Tidak. `WriteTimeout` hanya membuat penulisan ke koneksi gagal setelah batas waktu. Handler tetap berjalan dan `r.Context()` tidak dibatalkan olehnya, sehingga query di dalam handler tetap jalan. Untuk membatasi kerja handler, gunakan `http.TimeoutHandler` (yang membungkus `r.Context()` dengan `WithTimeout` dan membalas 503) atau middleware `WithTimeout` sendiri. Lengkapi dengan `ReadHeaderTimeout` untuk melindungi dari Slowloris.

</details>

---

## Tebak Output

### Soal 1

```go
parent, pc := context.WithTimeout(context.Background(), 100*time.Millisecond)
defer pc()
child, cc := context.WithTimeout(parent, 5*time.Second)
defer cc()
pd, _ := parent.Deadline()
cd, _ := child.Deadline()
fmt.Println(pd.Equal(cd), time.Until(cd).Round(100*time.Millisecond))
```

<details><summary>Lihat jawaban</summary>

`true 100ms`

Anak meminta 5 detik, tapi deadline induk lebih awal, jadi `WithDeadline` hanya mengembalikan `WithCancel(parent)`. Deadline-nya sama persis dengan induk.

</details>

### Soal 2

```go
c3, cancel3 := context.WithTimeout(context.Background(), time.Hour)
cancel3()
fmt.Println(c3.Err())

c4, cancel4 := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
defer cancel4()
fmt.Println(c4.Err())
```

<details><summary>Lihat jawaban</summary>

```
context canceled
context deadline exceeded
```

Yang pertama dibatalkan manual sebelum satu jam. Yang kedua dibuat dengan deadline yang sudah lewat, sehingga langsung batal dengan `DeadlineExceeded` tanpa pernah memasang timer.

</details>

### Soal 3

```go
c6, cancel6 := context.WithCancel(context.Background())
stop6 := context.AfterFunc(c6, func() { fmt.Println("tidak boleh tercetak") })
fmt.Println("stop sebelum batal:", stop6(), stop6())
cancel6()
time.Sleep(10 * time.Millisecond)
```

<details><summary>Lihat jawaban</summary>

```
stop sebelum batal: true false
```

`stop()` pertama berhasil menghentikan penjadwalan (`true`). Yang kedua mengembalikan `false` karena sudah di-stop. Callback tidak pernah jalan walaupun ctx kemudian dibatalkan.

</details>

### Soal 4

```go
var te interface{ Timeout() bool }
fmt.Println(errors.As(context.DeadlineExceeded, &te), te.Timeout())
fmt.Println(errors.Is(context.DeadlineExceeded, os.ErrDeadlineExceeded))
```

<details><summary>Lihat jawaban</summary>

```
true true
false
```

`DeadlineExceeded` mengimplementasikan `Timeout() bool`, tapi ia nilai yang berbeda dari `os.ErrDeadlineExceeded` (`i/o timeout`) dan tidak saling membungkus.

</details>

### Soal 5

```go
ctx, cancel := context.WithTimeoutCause(context.Background(), time.Millisecond, errors.New("budget habis"))
defer cancel()
<-ctx.Done()
fmt.Println(ctx.Err(), "|", context.Cause(ctx))
```

<details><summary>Lihat jawaban</summary>

```
context deadline exceeded | budget habis
```

`Err()` tetap `DeadlineExceeded` demi kompatibilitas. Cause yang diberikan dipakai karena timer yang membatalkan. Kalau `cancel()` dipanggil sebelum timer berbunyi, cause-nya `context canceled`.

</details>

---

## Live Coding

### Tulis fungsi retry dengan exponential backoff yang menghormati context.

<details><summary>Lihat jawaban</summary>

```go
func Retry(ctx context.Context, max int, fn func(context.Context) error) error {
    var err error
    for attempt := 0; attempt < max; attempt++ {
        if err = fn(ctx); err == nil {
            return nil
        }
        if ctx.Err() != nil {
            return errors.Join(err, context.Cause(ctx))
        }
        backoff := time.Duration(1<<attempt) * 100 * time.Millisecond
        backoff += time.Duration(rand.Int64N(int64(backoff / 2))) // jitter
        if dl, ok := ctx.Deadline(); ok && time.Until(dl) < backoff {
            return err // tidak cukup waktu untuk percobaan berikutnya
        }
        t := time.NewTimer(backoff)
        select {
        case <-ctx.Done():
            t.Stop()
            return errors.Join(err, context.Cause(ctx))
        case <-t.C:
        }
    }
    return err
}
```

Yang dicari interviewer:

- Menunggu dengan `select` pada timer dan `ctx.Done()`, bukan `time.Sleep`.
- Satu ctx untuk **semua** percobaan, sehingga total waktu dibatasi budget pemanggil.
- Jitter untuk menghindari *thundering herd*.
- Tidak memulai percobaan yang pasti melewati deadline.
- Bonus: menyebut bahwa hanya error yang *retryable* yang boleh di-retry, dan operasi tulis butuh idempotency key.

</details>

### Implementasikan `WithTimeoutFunc(ctx, d, fn)` yang menjalankan fn tanpa context dan menyerah setelah d. Pastikan tidak ada goroutine leak.

<details><summary>Lihat jawaban</summary>

```go
func WithTimeoutFunc[T any](ctx context.Context, d time.Duration, fn func() (T, error)) (T, error) {
    ctx, cancel := context.WithTimeout(ctx, d)
    defer cancel()

    type hasil struct {
        v   T
        err error
    }
    ch := make(chan hasil, 1) // buffer: goroutine bisa keluar walau tidak ada yang membaca
    go func() {
        v, err := fn()
        ch <- hasil{v, err}
    }()

    select {
    case h := <-ch:
        return h.v, h.err
    case <-ctx.Done():
        var zero T
        return zero, ctx.Err()
    }
}
```

Interviewer biasanya menunggu dua hal: kamu menyadari bahwa tanpa buffer goroutine akan bocor, dan kamu **jujur** bahwa `fn` tetap berjalan sampai selesai. Pola ini membebaskan pemanggil, bukan menghentikan pekerjaan. Kandidat senior menyebutkan perlunya membatasi jumlah pekerjaan yatim ini.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Pemikiran sistem.** Timeout bukan angka acak per panggilan. Jelaskan hubungan antar lapisan: timeout dalam lebih pendek dari luar, budget dipropagasi, retry dihitung dalam budget yang sama.
- **Pengalaman operasional.** Sebutkan gejala nyata: connection pool habis, goroutine menumpuk, error rate tercemar `context canceled`, retry storm.
- **Kejujuran tentang batas.** "Context tidak bisa menghentikan kode yang tidak memeriksanya" dan "timeout pada operasi tulis berarti hasilnya tidak diketahui" adalah dua kalimat yang langsung terdengar senior.

**Red flag yang harus dihindari:**

- Memakai `http.DefaultClient` atau `http.Get` untuk memanggil dependency eksternal.
- `time.Sleep` di dalam loop retry di handler.
- Menganggap `WriteTimeout` atau `Client.Timeout` menghentikan kerja di sisi server.
- Mengembalikan `resp.Body` atau `*sql.Rows` dari fungsi yang sudah `defer cancel()`.
- Me-retry operasi non-idempoten setelah timeout tanpa idempotency key.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari alasan: "Tanpa timeout, latency dependency menjadi latency kita, dan concurrency naik sampai resource habis."
2. Jelaskan mekanismenya: "`WithTimeout` membuat timerCtx. Deadline anak tidak bisa melebihi induk, jadi yang paling ketat menang."
3. Tunjukkan disiplinnya: "defer cancel, select di setiap titik tunggu, `errors.Is` untuk membedakan timeout dan pembatalan."
4. Tutup dengan arsitektur: "Budget per hop, propagasi deadline lintas service, dan timeout di sisi server sebagai pertahanan kedua."

**Pertanyaan balik yang bagus:** "Apakah deadline dipropagasi antar service di sistem kalian, atau setiap service punya timeout sendiri-sendiri?" Jawabannya memberi tahu banyak tentang kematangan operasional tim tersebut.

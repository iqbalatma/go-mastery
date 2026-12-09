# Interview: errgroup & Structured Concurrency

Pertanyaan tentang "menjalankan beberapa hal paralel lalu menggabungkan hasilnya" hampir pasti muncul di interview backend Go, biasanya dalam bentuk live coding handler agregasi. Junior cukup bisa memakai `WaitGroup`. Senior diharapkan bicara tentang pembatalan, batas konkurensi, leak, dan apa yang terjadi saat sebagian gagal. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa bedanya errgroup.Group dengan sync.WaitGroup?

<details><summary>Lihat jawaban</summary>

`WaitGroup` hanya menghitung dan menunggu. errgroup menambahkan:

1. **Propagasi error:** fungsi mengembalikan `error`, dan `Wait` mengembalikan error pertama (dicatat dengan `sync.Once`).
2. **Pembatalan:** dengan `WithContext`, ctx turunan dibatalkan saat error pertama (dan saat `Wait` kembali).
3. **Batas konkurensi:** `SetLimit(n)` dan `TryGo`, diimplementasikan dengan channel ber-buffer sebagai semaphore.

Di dalamnya errgroup tetap memakai `sync.WaitGroup`. Poin plus: sebutkan bahwa errgroup ada di `golang.org/x/sync`, bukan stdlib, dan bahwa Go 1.25 menambahkan `WaitGroup.Go` untuk kasus tanpa error.

</details>

### Apa itu structured concurrency, dan kenapa penting di server?

<details><summary>Lihat jawaban</summary>

Prinsip bahwa setiap goroutine punya pemilik, dan pemilik menunggu goroutine-nya selesai sebelum ia sendiri kembali. Masa hidup goroutine bersarang seperti blok kode. Error mengalir ke atas ke pemilik, pembatalan mengalir ke bawah lewat context.

Di server: mencegah goroutine leak, membuat graceful shutdown mungkin (semua pekerjaan tercatat dan bisa ditunggu), membuat error tidak hilang, dan membuat test deterministik tanpa `time.Sleep`. Contoh pelanggaran: `go kirimEmail(r.Context())` di handler: ctx dibatalkan saat handler kembali, error hilang, dan panic membunuh proses.

</details>

### Kalau satu goroutine di errgroup.WithContext gagal, apakah goroutine lain langsung berhenti?

<details><summary>Lihat jawaban</summary>

**Tidak.** Go tidak bisa menghentikan goroutine dari luar. errgroup hanya membatalkan ctx (menutup `ctx.Done()`). Goroutine lain berhenti hanya jika memeriksa ctx, langsung (`select` pada `ctx.Done()`) atau tidak langsung (meneruskan ctx ke `QueryContext`, `NewRequestWithContext`). `Wait` tetap menunggu semuanya. Jadi kode yang memakai `time.Sleep` atau API tanpa ctx membuat pembatalan tidak berguna.

</details>

### Error apa yang dikembalikan Wait jika beberapa goroutine gagal?

<details><summary>Lihat jawaban</summary>

Error yang **pertama dicatat** (secara waktu), karena `errOnce.Do`. Error lain dibuang. Akibat sampingnya: goroutine yang gagal karena pembatalan mengembalikan `context.Canceled`, tapi itu tidak menimpa error asli. Jika semua error penting (misalnya validasi), kumpulkan sendiri ke `errs[i]` lalu `errors.Join`.

</details>

### Kenapa ctx dari WithContext tidak boleh dipakai setelah Wait?

<details><summary>Lihat jawaban</summary>

Karena `Wait` selalu memanggil `cancel` setelah semua goroutine selesai, bahkan saat semuanya sukses. Bug umum: `g, ctx := errgroup.WithContext(ctx)` men-shadow ctx asli, lalu setelah `Wait` kode memanggil `repo.Save(ctx, ...)` dan selalu gagal dengan `context canceled`. Solusi: beri nama `gctx` dan batasi pemakaiannya di dalam `g.Go`.

</details>

### Bagaimana SetLimit bekerja, dan kapan ia bisa deadlock?

<details><summary>Lihat jawaban</summary>

`SetLimit(n)` membuat `chan token` dengan buffer n. `Go` mengirim token sebelum memulai goroutine (memblokir bila penuh), dan goroutine mengambil token saat selesai. Deadlock terjadi jika goroutine di dalam grup memanggil `g.Go` pada grup yang sama sementara semua slot terisi oleh goroutine yang sedang menunggu slot: tidak ada yang akan melepas slot. `SetLimit(0)` juga membuat `Go` memblokir selamanya. Mengubah limit saat ada goroutine aktif memicu panic.

</details>

### Kapan memakai TryGo?

<details><summary>Lihat jawaban</summary>

Saat lebih baik menolak daripada mengantre: load shedding. Contoh: worker yang menerima event, dan saat kapasitas penuh event dikembalikan ke queue (nack) atau request dijawab `503`, supaya latensi pekerjaan yang sudah diterima tetap terjaga. `Go` dengan limit akan memblokir pemanggil, yang di handler HTTP berarti request menumpuk dan akhirnya timeout semua.

</details>

### Apa yang terjadi jika fungsi di g.Go panic?

<details><summary>Lihat jawaban</summary>

Proses crash, sama seperti panic di goroutine biasa. errgroup sengaja tidak me-recover (komentar di source-nya menyebut issue #53757 dan lain-lain): repanic di `Wait` akan menunda crash, menyembunyikan stack trace asli dari crash reporter, dan bisa deadlock bila `Wait` tidak pernah tercapai. Middleware recovery HTTP juga tidak menolong karena ia hanya menangkap panic di goroutine handler. Jika memang perlu, bungkus fungsi dengan `defer recover()` yang mengubah panic menjadi error beserta stack-nya.

</details>

### Apa itu cache stampede dan bagaimana singleflight mencegahnya?

<details><summary>Lihat jawaban</summary>

Saat key populer kosong atau kedaluwarsa, ratusan request bersamaan mengalami cache miss dan semuanya menghantam database dengan query identik. singleflight menyimpan `map[key]*call`: pemanggil pertama menjalankan fungsi, pemanggil berikutnya dengan key sama menunggu `call.wg` dan menerima hasil yang sama. Setelah selesai, key dihapus. Jadi singleflight bukan cache, ia dipasang di depan cache.

</details>

### Apa jebakan singleflight di aplikasi web?

<details><summary>Lihat jawaban</summary>

1. **Context pemanggil pertama** dipakai untuk pemanggilan bersama. Kalau client itu memutus koneksi, semua penunggu ikut gagal. Solusi: context terlepas (`context.WithoutCancel`) + timeout sendiri, atau `DoChan` dengan `select` pada ctx masing-masing.
2. **Hasil dibagi:** pointer/slice/map yang sama diterima semua pemanggil. Mutasi = data race.
3. **Error dibagi:** jangan cache error.
4. **Key harus mencakup semua parameter** yang memengaruhi hasil.
5. **Pemanggilan macet** membuat semua menunggu: beri timeout, atau `Forget(key)`.

</details>

---

## Tebak Output

### Soal 1

```go
var g errgroup.Group
g.Go(func() error { time.Sleep(20 * time.Millisecond); return errors.New("A") })
g.Go(func() error { time.Sleep(10 * time.Millisecond); return errors.New("B") })
start := time.Now()
err := g.Wait()
fmt.Println(err, time.Since(start) >= 20*time.Millisecond)
```

<details><summary>Lihat jawaban</summary>

`B true`

B gagal lebih dulu (10ms), jadi B yang dicatat. Tapi `Wait` tetap menunggu A selesai (20ms), sehingga durasinya ≥ 20ms. Urutan `g.Go` tidak menentukan error mana yang menang, waktu yang menentukan.

</details>

### Soal 2

```go
g, ctx := errgroup.WithContext(context.Background())
g.Go(func() error { return nil })
fmt.Println(g.Wait())
fmt.Println(ctx.Err())
```

<details><summary>Lihat jawaban</summary>

```
<nil>
context canceled
```

ctx grup selalu dibatalkan saat `Wait` kembali, walaupun tidak ada error.

</details>

### Soal 3

```go
var g errgroup.Group
g.SetLimit(1)
g.Go(func() error {
    g.Go(func() error { return nil })
    return nil
})
fmt.Println(g.Wait())
```

<details><summary>Lihat jawaban</summary>

```
fatal error: all goroutines are asleep - deadlock!
```

Goroutine luar memegang satu-satunya slot dan memblokir di `g.Go` menunggu slot. Main goroutine memblokir di `Wait`. Tidak ada yang bisa maju. Runtime mendeteksinya karena semua goroutine tertidur. Di server (ada goroutine lain yang hidup), gejalanya request menggantung tanpa pesan.

</details>

### Soal 4

```go
var g singleflight.Group
n := 0
for range 3 {
    v, _, shared := g.Do("k", func() (any, error) { n++; return n, nil })
    fmt.Println(v, shared)
}
fmt.Println("n =", n)
```

<details><summary>Lihat jawaban</summary>

```
1 false
2 false
3 false
n = 3
```

Pemanggilan **berurutan** tidak digabung: setelah `Do` selesai, key dihapus. singleflight hanya menggabungkan pemanggilan yang **tumpang tindih waktunya**. Ini alasan singleflight harus dipasangkan dengan cache.

</details>

### Soal 5

Sepuluh goroutine memanggil `g.Do("user:42", fn)` bersamaan, `fn` tidur 50ms dan menghitung pemanggilan. Berapa kali `fn` dipanggil, dan berapa pemanggil yang menerima `shared == true`?

<details><summary>Lihat jawaban</summary>

```
query ke DB: 1
shared: 10
```

Semua sepuluh mendapat `shared == true`, termasuk pemanggil yang menjalankan `fn`. `shared` berarti "hasil ini dibagikan ke lebih dari satu pemanggil" (`dups > 0`), bukan "saya hanya menumpang".

</details>

---

## Live Coding

### Tulis fungsi yang mengambil N user secara paralel, maksimal 10 bersamaan, berhenti saat ada yang gagal, dengan hasil sesuai urutan ID.

<details><summary>Lihat jawaban</summary>

```go
func AmbilUsers(ctx context.Context, repo Repo, ids []int64) ([]User, error) {
    out := make([]User, len(ids))
    g, gctx := errgroup.WithContext(ctx)
    g.SetLimit(10)
    for i, id := range ids {
        g.Go(func() error {
            if err := gctx.Err(); err != nil {
                return err
            }
            u, err := repo.Get(gctx, id)
            if err != nil {
                return fmt.Errorf("ambil user %d: %w", id, err)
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

Yang dicari interviewer:

- Hasil ke `out[i]`, bukan `append` dengan mutex (dan bukan channel yang merusak urutan).
- ctx grup diberi nama berbeda dan diteruskan ke I/O.
- `SetLimit` disebut beserta alasannya (pool koneksi, rate limit).
- Cek `gctx.Err()` sebelum kerja, supaya pekerjaan setelah error tidak dimulai.
- Error dibungkus dengan konteks (`%w`).
- Bonus: menyebut bahwa untuk ID sangat banyak, query `WHERE id IN (...)` per batch jauh lebih efisien daripada N query paralel.

</details>

### Implementasikan "hedged request": kirim ke dua replika, pakai jawaban yang datang pertama.

<details><summary>Lihat jawaban</summary>

```go
func Hedged(ctx context.Context, replicas []string, call func(context.Context, string) (Resp, error)) (Resp, error) {
    ctx, cancel := context.WithCancel(ctx)
    defer cancel()

    type hasil struct {
        r   Resp
        err error
    }
    ch := make(chan hasil, len(replicas)) // buffer penuh: pengirim tidak pernah bocor
    for _, addr := range replicas {
        go func() {
            r, err := call(ctx, addr)
            ch <- hasil{r, err}
        }()
    }
    var errs []error
    for range replicas {
        h := <-ch
        if h.err == nil {
            return h.r, nil // cancel() lewat defer menghentikan sisanya
        }
        errs = append(errs, h.err)
    }
    return Resp{}, errors.Join(errs...)
}
```

Diskusi yang diharapkan:

- Kenapa channel harus ber-buffer `len(replicas)`: tanpa buffer, goroutine yang kalah akan memblokir selamanya saat mengirim (goroutine leak).
- Versi ini **tidak** menunggu goroutine yang kalah sebelum kembali (mereka selesai sendiri setelah ctx dibatalkan). Kalau ingin structured concurrency penuh, tambahkan `WaitGroup` dan tunggu sebelum kembali, seperti Soal 5 di Latihan. Trade-off: latensi vs jaminan tidak ada pekerjaan yang tertinggal.
- Hedging yang realistis mengirim request kedua hanya setelah jeda (misalnya p95 latensi), bukan langsung, agar beban tidak berlipat dua.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Kamu memikirkan jalur gagal, bukan hanya jalur sukses.** Setelah menulis fan-out, langsung jelaskan: "kalau satu gagal, yang lain dibatalkan lewat ctx, dan fungsi baru kembali setelah semua goroutine selesai."
- **Kamu tahu batas alat.** Pembatalan hanya sinyal, errgroup tidak menangkap panic, singleflight bukan cache. Menyebut batasan menunjukkan kamu pernah memakainya di production.
- **Kamu membatasi sumber daya.** Fan-out tanpa `SetLimit` pada input dari user adalah red flag yang langsung terlihat.

**Red flag yang harus dihindari:**

- `go func() { ... }()` di handler tanpa ada yang menunggu, apalagi memakai `r.Context()`.
- `append` ke slice bersama dari banyak goroutine (dengan atau tanpa "nanti saya tambah mutex").
- Mengatakan "cancel menghentikan goroutine".
- Memakai ctx grup setelah `Wait`.
- Mengirim hasil ke channel tanpa buffer lalu berhenti membaca saat error pertama (leak).

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari kontrak: "Fungsi ini memulai N goroutine dan tidak kembali sebelum semuanya selesai."
2. Jelaskan jalur error: "Error pertama membatalkan ctx; semua I/O menerima ctx itu, jadi yang lain berhenti cepat."
3. Jelaskan sumber daya: "Konkurensi dibatasi 10 karena pool DB kita 20 dan ada endpoint lain."
4. Tutup dengan observabilitas: "Error dibungkus dengan ID, dan pembatalan dibedakan dari kegagalan asli dengan `errors.Is(err, context.Canceled)`."

**Pertanyaan balik yang bagus:** "Bagaimana tim kalian menangani pekerjaan background yang dipicu request, misalnya kirim email? Di-queue, atau goroutine dengan lifecycle yang dikelola?" Ini menunjukkan kamu peduli pada kepemilikan goroutine dan graceful shutdown.

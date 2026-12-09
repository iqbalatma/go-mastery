# Latihan: Menguji Kode Concurrent & Waktu (testing/synctest)

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/09-testing/05-synctest/`.

**Yang perlu diketahui:**

- Tulis kodemu dengan package `time` **biasa**: `time.Now`, `time.NewTimer`, `time.NewTicker`, `time.AfterFunc`. Jangan membuat interface `Clock`. Test menjalankan semuanya di dalam bubble `synctest`, sehingga jeda berjam-jam selesai seketika.
- Test memeriksa waktu secara **eksak** (`time.Since(mulai) == 3*time.Second`), bukan kira-kira. Jika test berkata "kembali setelah 3.0000001s", berarti ada timer tambahan atau perhitungan yang meleset.
- Jika kodemu meninggalkan goroutine yang tidak pernah berhenti, bubble melaporkan `deadlock: main bubble goroutine has exited but blocked goroutines remain`. Helper `gelembung` di `soal_test.go` mengubahnya menjadi kegagalan biasa. Pesan ini berarti: **ada goroutine bocor**, cari jalan keluarnya (biasanya `ctx.Done()` atau channel yang ditutup).

Tidak ada `pendukung.go` di topik ini.

---

## Pemanasan 1 — TungguHasil ⭐

**Test:** `TestPemanasan01TungguHasil`

Tunggu satu nilai dari channel dengan batas waktu dan context.

```go
TungguHasil(ctx, ch, 5*time.Second)
// nilai datang di t=3s  → (42, nil), kembali tepat di t=3s
// tidak ada nilai       → (0, ErrTimeout), tepat di t=5s
// ch ditutup            → (0, ErrTutup)
// ctx habis di t=2s     → (0, context.DeadlineExceeded), tepat di t=2s
```

<details><summary>Petunjuk</summary>

`tm := time.NewTimer(timeout); defer tm.Stop()`, lalu satu `select` dengan tiga case: `v, ok := <-ch`, `<-tm.C`, `<-ctx.Done()`. `ok == false` berarti channel ditutup. `time.After` juga bekerja, tapi `NewTimer` + `Stop` membersihkan timer saat hasil datang lebih dulu.

</details>

---

## Pemanasan 2 — Heartbeat ⭐

**Test:** `TestPemanasan02Heartbeat`

Panggil `kirim(waktu)` setiap `interval` sampai ctx selesai. Detak pertama setelah satu interval.

```go
go Heartbeat(ctx, 10*time.Second, catat)
time.Sleep(35 * time.Second) // detak pada 10s, 20s, 30s
cancel()                     // Heartbeat harus kembali, ticker dihentikan
```

Test memeriksa waktu setiap detak, bahwa `Heartbeat` kembali setelah `cancel()`, dan tidak ada detak lagi setelahnya.

<details><summary>Petunjuk</summary>

`tk := time.NewTicker(interval); defer tk.Stop()`, lalu `for { select { case w := <-tk.C: kirim(w); case <-ctx.Done(): return } }`. Nilai dari `tk.C` adalah waktu detak, kirim apa adanya.

</details>

---

## Soal 1 — Retry dengan exponential backoff ⭐⭐

**Test:** `TestSoal01Retry`

```go
Retry(ctx, 5, time.Second, f)
// f dipanggil pada t = 0s, 1s, 3s, 7s, ...   (jeda 1s, 2s, 4s, ...)
```

- Tidak menunggu setelah percobaan terakhir: `Retry(ctx, 3, 100ms, selaluGagal)` selesai tepat di 300ms (100 + 200).
- ctx habis saat menunggu → kembalikan `ctx.Err()` saat itu juga.
- Semua gagal → error yang membungkus error terakhir (`%w`).
- `maks <= 0` → dianggap 1.

<details><summary>Petunjuk</summary>

Jeda ke-i: `jeda << i` (sama dengan `jeda * 2^i`). Gunakan `select` antara timer dan `ctx.Done()`. Hentikan timer jika keluar lewat ctx.

</details>

---

## Soal 2 — Cache dengan TTL dan pembersih ⭐⭐

**Test:** `TestSoal02Cache`

```go
c := NewCache(time.Minute)
c.Set("a", "1")
time.Sleep(59 * time.Second); c.Get("a") // "1", true
time.Sleep(time.Second);      c.Get("a") // "", false   (tepat 60s: kedaluwarsa)
```

- Entri kedaluwarsa jika `time.Now() >= waktuSet + ttl`. Set ulang memperbarui masa berlaku.
- `Len()` menghitung entri yang **tersimpan**, termasuk yang kedaluwarsa tapi belum dibersihkan.
- `Bersihkan(ctx, interval)` menghapus entri kedaluwarsa setiap `interval` sampai ctx selesai.
- Aman concurrent.

Test `Bersihkan`: `a` di-set di t=0 dan `b` di t=3 (TTL 10s, pembersih setiap 5s). Di t=10, `Len()` harus 1; di t=15, harus 0.

<details><summary>Petunjuk</summary>

Simpan `map[string]entri{v string; exp time.Time}` di bawah mutex. Kondisi "masih berlaku" adalah `time.Now().Before(exp)`. Perhatikan batasnya: `now.After(exp)` salah di tepat t=60s. Di `Bersihkan`, pakai ticker seperti `Heartbeat` dan hapus entri saat iterasi map (menghapus selama `range` aman di Go).

</details>

---

## Soal 3 — Debouncer ⭐⭐

**Test:** `TestSoal03Debouncer`

Panggil `f` sekali setelah tidak ada `Trigger` selama `d`.

```go
db := NewDebouncer(100*time.Millisecond, f)
db.Trigger() // t=0
db.Trigger() // t=50ms
db.Trigger() // t=90ms
// f dipanggil SEKALI di t=190ms
```

`Stop()` membatalkan panggilan yang tertunda (dan aman dipanggil dua kali). Sepuluh `Trigger` bersamaan dari goroutine berbeda menghasilkan satu panggilan.

<details><summary>Petunjuk</summary>

Simpan `*time.Timer` di bawah mutex. `Trigger`: hentikan timer lama (jika ada), lalu `db.tm = time.AfterFunc(db.d, db.f)`. `Stop`: hentikan timer jika ada. Di bubble, fungsi dari `AfterFunc` berjalan di goroutine anggota bubble, jadi waktunya terukur eksak.

</details>

---

## Soal 4 — Batcher ⭐⭐⭐

**Test:** `TestSoal04Batcher`

Kumpulkan item; panggil `flush(batch)` saat batch berisi `maks` item, saat `tunggu` sudah lewat sejak item **pertama** batch itu, atau saat `Tutup()`.

```go
b := NewBatcher(100, time.Second, flush)
b.Tambah(1)               // t=0     → timer batch mulai
time.Sleep(600 * ms)
b.Tambah(2)               // t=0.6s  → timer TIDAK di-reset
time.Sleep(600 * ms)      // t=1.0s  → flush([1 2])
b.Tambah(3)               // t=1.2s  → batch baru, timer baru
time.Sleep(5 * time.Second) // t=2.2s → flush([3])
b.Tutup()                 // tidak ada sisa → tidak ada flush
```

Aturan lain: `flush` dipanggil dari satu goroutine milik Batcher, berurutan; urutan item dipertahankan; batch kosong tidak di-flush; `Tutup` menunggu flush terakhir dan goroutine Batcher keluar.

Materi bagian 7 membahas timeline skenario ini langkah demi langkah.

<details><summary>Petunjuk</summary>

Satu goroutine dengan `select` atas channel input `in` dan channel timer. Saat item pertama batch masuk, buat `time.NewTimer(tunggu)`. Saat timer berbunyi atau batch penuh: hentikan timer, flush, kosongkan batch, set channel timer ke `nil` (receive dari channel nil memblokir selamanya, jadi case itu "mati"). `Tutup`: `close(in)`, lalu tunggu channel `done` yang ditutup goroutine saat keluar. Di goroutine, `x, ok := <-in` dengan `ok == false` berarti saatnya flush sisa lalu `return`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Hapus `synctest` dari salinan satu test (pakai waktu nyata) dan ukur berapa lama test berjalan. Lalu coba kecilkan durasinya sampai test mulai flaky dengan `-race -count=50`.
2. Ubah `Batcher` agar timer di-reset setiap item masuk. Test mana yang gagal, dan apa angka waktunya?
3. Tulis test synctest untuk `Retry` dari topik 04 (`pendukung.go` di `04-doubles`) memakai `JamAsli` dan bandingkan dengan versi fake clock yang butuh `Menunggu()` dan polling.

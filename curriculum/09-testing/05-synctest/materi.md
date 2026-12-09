# Menguji Kode Concurrent & Waktu (testing/synctest)

Timeout, retry dengan backoff, cache TTL, rate limiter, heartbeat, debounce, batching: kode backend penuh dengan logika yang bergantung pada **waktu** dan berjalan di **banyak goroutine**. Kode seperti ini terkenal sulit diuji. Test-nya biasanya berisi `time.Sleep(100 * time.Millisecond)` dan harapan, sehingga lambat dan kadang gagal di CI tanpa alasan jelas. Sejak Go 1.25, package `testing/synctest` menyelesaikan masalah ini: waktu palsu untuk kode yang memakai package `time` biasa, dan cara pasti untuk menunggu sampai semua goroutine diam.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan kenapa `time.Sleep` di test menyebabkan test lambat dan flaky.
- **(Dasar)** Menulis test dengan `synctest.Test` dan memakai `time.Sleep` di dalam bubble untuk "memajukan waktu" secara instan.
- **(Dasar)** Memakai `synctest.Wait` untuk menunggu goroutine lain selesai bekerja.
- Menjelaskan konsep bubble, jam palsu, dan "durably blocked" sesuai dokumentasi.
- Menguji timeout, retry, ticker, cache TTL, debounce, dan batcher sampai ketepatan nanodetik.
- Mengenali apa yang **tidak** bisa dilakukan di bubble (jaringan nyata, mutex sebagai penghalang, goroutine dari luar) dan alternatifnya.
- Memilih antara `synctest` dan fake clock yang diinjeksi.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Masalahnya: menunggu "cukup lama"

Misalkan fungsi ini menunggu hasil, tapi menyerah jika context habis:

```go
func ambil(ctx context.Context, lambat time.Duration) error {
	select {
	case <-time.After(lambat): // pura-pura pekerjaan yang lambat
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
```

Test biasa:

```go
func TestTimeoutAsli(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	mulai := time.Now()
	err := ambil(ctx, 5*time.Second)
	fmt.Println("asli:", err, time.Since(mulai).Round(100*time.Millisecond))
}
```

Output asli:

```
asli: context deadline exceeded 2s
--- PASS: TestTimeoutAsli (2.00s)
```

Test ini benar, tapi **makan 2 detik**. Kalikan dengan ratusan test seperti ini, dan test suite butuh menit. Godaannya adalah memperkecil angka (`20 * time.Millisecond`), dan di situ masalah kedua muncul: di mesin CI yang sibuk, goroutine bisa terlambat dijadwalkan beberapa milidetik, sehingga test kadang gagal. Itulah **flaky test**.

### Solusinya: bubble dengan jam palsu

```go
func TestTimeoutSynctest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		mulai := time.Now()
		err := ambil(ctx, 5*time.Second)
		fmt.Println("synctest:", err, time.Since(mulai))
	})
}
```

Output asli:

```
synctest: context deadline exceeded 2s
waktu nyata synctest < 50ms: true
--- PASS: TestTimeoutSynctest (0.00s)
```

Kode `ambil` **tidak diubah sama sekali**. Ia tetap memakai `time.After` dan `context.WithTimeout` biasa. Bedanya, di dalam `synctest.Test`, package `time` memakai **jam palsu** yang hanya bergerak ketika semua goroutine di dalam bubble sedang menunggu. Saat `ambil` menunggu di `select`, tidak ada lagi yang bisa berjalan, jadi jam palsu langsung "melompat" ke kejadian berikutnya (deadline 2 detik). Hasilnya:

- **Cepat**: 0,00 detik waktu nyata.
- **Tepat**: `time.Since(mulai)` persis `2s`, bukan `2.003s`. Test bisa memeriksa nilai eksak.
- **Deterministik**: tidak bergantung pada kecepatan mesin.

### Analogi: film yang bisa di-fast-forward

Bayangkan kamu menonton rekaman CCTV gudang semalaman untuk mengecek apakah petugas patroli lewat setiap jam. Menonton real-time butuh 12 jam. Tapi saat **tidak ada yang bergerak** di layar, kamu bisa fast-forward sampai kejadian berikutnya. Kamu tidak melewatkan apa pun, karena memang tidak ada yang terjadi di antaranya.

Bubble synctest melakukan itu: selama ada goroutine yang masih bekerja, waktu diam. Begitu **semua** goroutine sedang menunggu (tidur, menunggu channel, menunggu timer), waktu melompat ke saat timer terdekat berbunyi.

### Waktu di dalam bubble

```go
synctest.Test(t, func(t *testing.T) {
	mulai := time.Now()
	fmt.Println("awal bubble:", mulai.UTC())
	time.Sleep(2 * time.Hour)
	fmt.Println("setelah Sleep 2 jam:", time.Since(mulai))
})
```

Output asli:

```
awal bubble: 2000-01-01 00:00:00 +0000 UTC
setelah Sleep 2 jam: 2h0m0s
waktu nyata < 100ms: true
```

Setiap bubble mulai pada **tengah malam UTC, 1 Januari 2000**, dan punya jamnya sendiri. Di dalam bubble, `time.Sleep` adalah cara normal untuk "memajukan waktu" dalam test.

### `synctest.Wait`: tunggu sampai semua diam

```go
synctest.Test(t, func(t *testing.T) {
	selesai := false
	go func() {
		time.Sleep(time.Second)
		selesai = true
	}()
	synctest.Wait()
	fmt.Println("setelah Wait:", selesai)
	time.Sleep(time.Second)
	synctest.Wait()
	fmt.Println("setelah Sleep 1s + Wait:", selesai)
})
```

Output asli:

```
setelah Wait: false
setelah Sleep 1s + Wait: true
```

`synctest.Wait()` memblokir sampai semua goroutine **lain** di bubble sedang menunggu sesuatu yang hanya bisa dipicu dari dalam bubble. Ia **tidak** memajukan waktu. Pada `Wait` pertama, goroutine sedang tidur 1 detik, jadi `selesai` masih `false`. Setelah test sendiri tidur 1 detik (jam maju ke t=1s, goroutine bangun dan mengubah `selesai`), `Wait` kedua menjamin goroutine itu sudah selesai menulis sebelum kita membacanya. Tanpa `Wait`, membaca `selesai` adalah data race.

Polanya: **ubah sesuatu (Sleep, kirim ke channel, cancel), lalu `synctest.Wait()`, lalu periksa.**

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Bubble** | Lingkungan terisolasi yang dibuat `synctest.Test`. Goroutine yang dibuat di dalamnya ikut menjadi anggota. |
| **Jam palsu** | Jam milik bubble. Mulai 2000-01-01 00:00 UTC, hanya maju saat semua goroutine bubble terblokir. |
| **Durably blocked** | Goroutine terblokir pada sesuatu yang hanya bisa dilepas oleh goroutine lain di bubble yang sama (channel bubble, `time.Sleep`, `sync.WaitGroup.Wait`, `sync.Cond.Wait`). |
| **`synctest.Test`** | Menjalankan fungsi test di bubble baru dan menunggu semua goroutine bubble selesai. |
| **`synctest.Wait`** | Menunggu sampai semua goroutine lain di bubble durably blocked. |
| **Flaky test** | Test yang kadang lulus kadang gagal tanpa perubahan kode. |
| **Goroutine bocor** | Goroutine yang tidak pernah selesai setelah pekerjaannya tidak dibutuhkan lagi. |
| **Fake clock** | Alternatif lama: interface `Clock` yang diinjeksi dan dimajukan manual (topik 04). |

### Cek pemahaman

**1.** Di dalam `synctest.Test`, kode memanggil `time.Sleep(24 * time.Hour)`. Berapa lama test berjalan dalam waktu nyata?

<details><summary>Jawaban</summary>

Hampir nol. Jam palsu langsung melompat 24 jam karena tidak ada goroutine lain yang bisa berjalan. `time.Since` setelahnya bernilai tepat `24h0m0s`.

</details>

**2.** Apa beda `time.Sleep(d)` dan `synctest.Wait()` di dalam bubble?

<details><summary>Jawaban</summary>

`time.Sleep(d)` memajukan jam palsu sebesar `d` (dengan menunggu sampai semua goroutine lain terblokir, lalu melompat). `synctest.Wait()` tidak memajukan jam sama sekali; ia hanya menunggu sampai goroutine lain selesai mengerjakan apa pun yang bisa mereka kerjakan **pada waktu sekarang**.

</details>

**3.** Kenapa test dengan `time.Sleep(10 * time.Millisecond)` (tanpa synctest) untuk "menunggu goroutine selesai" bisa flaky?

<details><summary>Jawaban</summary>

Tidak ada jaminan goroutine sudah dijadwalkan dan selesai dalam 10 ms. Di mesin CI yang sibuk atau dengan `-race` (yang memperlambat eksekusi), goroutine bisa terlambat, sehingga test kadang gagal. Sinkronisasi yang benar adalah channel, WaitGroup, atau `synctest.Wait`.

</details>

**4.** Apakah kode produksi harus diubah supaya bisa diuji dengan synctest?

<details><summary>Jawaban</summary>

Umumnya tidak. synctest bekerja dengan package `time` biasa (`Now`, `Sleep`, `After`, `NewTimer`, `NewTicker`, `AfterFunc`) dan `context.WithTimeout`. Yang perlu diperhatikan hanya hal-hal yang tidak bisa berjalan di bubble, seperti I/O jaringan sungguhan (Pendalaman bagian 4).

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. API dan sejarah singkat

`testing/synctest` di Go 1.26 hanya punya dua fungsi (`go doc testing/synctest`):

```go
func Test(t *testing.T, f func(*testing.T))
func Wait()
```

Sejarahnya: Go 1.24 memperkenalkan versi eksperimen di balik `GOEXPERIMENT=synctest` dengan fungsi `Run`. Go 1.25 menstabilkannya dengan `synctest.Test`, yang terintegrasi dengan `*testing.T`. Jika kamu menemukan artikel lama dengan `synctest.Run`, terjemahkan ke `synctest.Test`.

Kontrak `synctest.Test` menurut dokumentasinya:

- `f` dijalankan di **bubble baru**. Goroutine yang dibuat di dalamnya ikut menjadi anggota bubble.
- `Test` **menunggu semua goroutine bubble selesai** sebelum kembali. Jika goroutine-goroutine itu deadlock, test gagal.
- `Test` tidak boleh dipanggil dari dalam bubble (tidak bisa bersarang).
- `*testing.T` yang diberikan ke `f` punya sifat khusus:
  - `T.Cleanup` dijalankan **di dalam** bubble, tepat sebelum `Test` kembali.
  - `T.Context()` mengembalikan context yang channel `Done`-nya milik bubble.
  - `T.Run`, `T.Parallel`, dan `T.Deadline` **tidak boleh** dipanggil.

Karena `T.Run` dilarang di dalam bubble, untuk table test buat subtest di luar, lalu panggil `synctest.Test` di setiap subtest:

```go
for _, tc := range tests {
	t.Run(tc.nama, func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			...
		})
	})
}
```

---

## 2. Cara kerja: kapan jam maju

Inti dari synctest adalah satu aturan dari dokumentasi. Ketika **setiap** goroutine di bubble durably blocked:

1. Jika ada yang sedang memanggil `Wait`, `Wait` kembali.
2. Jika tidak, jam maju ke waktu berikutnya yang akan membangunkan minimal satu goroutine (timer terdekat), selama goroutine utama bubble belum keluar.
3. Jika tidak ada waktu seperti itu, berarti **deadlock**, dan `Test` panic.

```
    goroutine utama          goroutine A                 jam palsu
    ───────────────          ───────────                 ─────────
    go A()                                                   0s
    ambil(ctx 2s) ─► select  time.Sleep(5s) ─► tidur
       │ (blocked)              │ (blocked)
       └──────── semua blocked ─┘ ───► lompat ke timer terdekat: 2s
    ctx.Done() siap ◄──────────────────────────────────────  2s
    return DeadlineExceeded
    ...
```

### Durably blocked

Dokumentasi mendaftar operasi yang **durably blocking**:

- kirim/terima yang memblokir pada **channel yang dibuat di dalam bubble**
- `select` yang memblokir di mana **semua** case adalah channel bubble
- `sync.Cond.Wait`
- `sync.WaitGroup.Wait`, jika `Add` dipanggil di dalam bubble
- `time.Sleep`

Dan yang **tidak** durably blocking, karena bisa dilepas oleh kejadian dari luar bubble:

- mengunci `sync.Mutex` / `sync.RWMutex`
- I/O yang memblokir, misalnya membaca dari socket jaringan
- system call

Konsekuensinya: selama ada goroutine bubble yang terblokir pada hal yang tidak durable, jam **tidak akan maju** dan `Wait` tidak akan kembali.

### Isolasi

Channel, `time.Timer`, dan `time.Ticker` yang dibuat di bubble terikat pada bubble itu. Memakainya dari luar bubble menyebabkan panic. `sync.WaitGroup` terikat pada bubble saat `Add`/`Go` pertama. Catatan dari dokumentasi: `var wg sync.WaitGroup` sebagai variabel package-level tidak bisa diikat ke bubble (tapi `var wg = new(sync.WaitGroup)` bisa).

---

## 3. Pola test untuk kode waktu

### Timeout

```go
gelembung(t, func(t *testing.T) {
	ch := make(chan int)
	mulai := time.Now()
	_, err := TungguHasil(t.Context(), ch, 5*time.Second)
	if !errors.Is(err, ErrTimeout) || time.Since(mulai) != 5*time.Second {
		t.Errorf("err=%v setelah %v; mau ErrTimeout tepat 5s", err, time.Since(mulai))
	}
})
```

Perhatikan pengecekan `!= 5*time.Second` dengan `!=`, bukan "kira-kira". Di bubble, waktu itu eksak. Ini menangkap bug seperti timeout yang dihitung dua kali atau timer yang tidak di-reset.

### Retry dengan backoff

```go
mulai := time.Now()
var kapan []time.Duration
Retry(t.Context(), 5, time.Second, func() error {
	kapan = append(kapan, time.Since(mulai))
	if len(kapan) < 4 {
		return errSementara
	}
	return nil
})
// kapan == [0s 1s 3s 7s]: jeda 1s, 2s, 4s
```

Tanpa synctest, test ini butuh 7 detik nyata dan hanya bisa memeriksa "kira-kira". Dengan synctest, kurang dari satu milidetik dan eksak.

### Ticker dan goroutine latar belakang

```go
ctx, cancel := context.WithCancel(t.Context())
selesai := make(chan struct{})
go func() { defer close(selesai); Heartbeat(ctx, 10*time.Second, catat) }()

time.Sleep(35 * time.Second)
synctest.Wait()          // pastikan detak ke-3 (t=30s) sudah tercatat
// periksa: detak pada 10s, 20s, 30s

cancel()
synctest.Wait()          // pastikan goroutine sudah bereaksi terhadap cancel
select {
case <-selesai:          // Heartbeat sudah kembali
default:
	t.Fatal("Heartbeat tidak berhenti")
}
```

Langkah terakhir penting: test tidak hanya memeriksa hasil, tapi juga memeriksa bahwa goroutine **berhenti**. Dan karena `synctest.Test` menunggu semua goroutine bubble selesai, goroutine yang bocor membuat test gagal dengan pesan deadlock:

```
panic: deadlock: main bubble goroutine has exited but blocked goroutines remain
```

Ini sebenarnya fitur: **synctest menangkap goroutine bocor secara otomatis.** Di Latihan, helper `gelembung` mengubah panic itu menjadi kegagalan test biasa (dengan `recover` di sekitar `synctest.Test`) supaya test lain tetap berjalan.

### Cache TTL

```go
c := NewCache(time.Minute)
c.Set("a", "1")
time.Sleep(59 * time.Second)
// Get("a") masih ada
time.Sleep(time.Second)
// tepat 60s: Get("a") harus kedaluwarsa
```

Batas tepat (59s ada, 60s tidak) bisa diuji tanpa toleransi. Bug off-by-one seperti `now.After(exp)` versus `!now.Before(exp)` langsung ketahuan.

### `time.AfterFunc` dan debounce

`time.AfterFunc(d, f)` di dalam bubble menjalankan `f` di goroutine yang juga anggota bubble, sehingga debounce bisa diuji eksak: trigger di t=0, 50ms, 90ms dengan jeda 100ms harus memanggil `f` tepat sekali di t=190ms.

---

## 4. Yang tidak bisa (atau tidak boleh) dilakukan di bubble

### Jaringan sungguhan

Membaca dari socket bukan durably blocking. Percobaan asli: `httptest.NewServer` di dalam bubble, handler `time.Sleep(10 * time.Second)`, klien dengan timeout 1 detik. Hasilnya:

```
jaringan: masih menggantung setelah 5 detik nyata
```

Klien menunggu respons lewat socket (tidak durable), jadi jam palsu tidak pernah maju ke deadline 1 detik, dan test menggantung. Dokumentasi menyarankan: **hindari jaringan, pakai implementasi jaringan palsu**. `net.Pipe()` membuat sepasang `net.Conn` in-memory yang bekerja di bubble. Output asli:

```go
a, b := net.Pipe()
go func() {
	time.Sleep(3 * time.Second)
	a.Write([]byte("halo"))
	a.Close()
}()
n, _ := b.Read(buf)
fmt.Println("pipe:", string(buf[:n]), time.Since(mulai))
```

```
pipe: halo 3s
```

Untuk klien HTTP, `http.Transport{DialContext: ...}` bisa diarahkan ke `net.Pipe` (contoh lengkap ada di `go doc testing/synctest`, bagian "HTTP 100 Continue"). Untuk menguji handler, panggil langsung dengan `httptest.NewRecorder`, tanpa jaringan.

### Mutex sebagai penghalang waktu

```go
synctest.Test(t, func(t *testing.T) {
	var mu sync.Mutex
	mu.Lock()
	go func() {
		mu.Lock() // terblokir: TIDAK durable
		...
	}()
	time.Sleep(time.Minute) // menunggu jam maju... selamanya
	mu.Unlock()
})
```

Percobaan asli dengan batas 30 detik: test ini **menggantung** sampai dihentikan. Goroutine yang menunggu mutex tidak dianggap durably blocked, sehingga jam tidak pernah maju dan `Sleep` di goroutine utama tidak pernah kembali. Mutex yang dipegang sebentar (critical section pendek) tidak masalah. Yang bermasalah adalah desain di mana goroutine menunggu **lama** di mutex. Itu juga biasanya tanda desain yang kurang baik di kode produksi.

### Hal lain

- Goroutine yang **tidak** dibuat di dalam bubble (misalnya worker pool global yang dimulai di `init` atau `TestMain`) tidak ikut jam palsu. Buat dependency di dalam bubble.
- Proses eksternal dan system call tidak durable.
- Kode yang memakai `runtime.Gosched` dalam busy loop, atau polling dengan `for { if cond { break } }` tanpa sleep, tidak pernah terblokir. Waktu tidak maju dan CPU berputar.
- `T.Run` dan `T.Parallel` dilarang di dalam bubble.

---

## 5. synctest vs fake clock yang diinjeksi

| | `testing/synctest` | Fake clock (interface `Clock`) |
|---|---|---|
| Ubah kode produksi | Tidak perlu | Perlu injeksi `Clock` di mana-mana |
| Cakupan | Semua `time.*` dan `context.WithTimeout`, termasuk di library pihak ketiga | Hanya kode yang memakai `Clock` |
| Sinkronisasi | `synctest.Wait` (pasti) | Manual (polling jumlah timer, channel) |
| Deteksi goroutine bocor | Otomatis | Tidak |
| Jaringan nyata | Tidak bisa | Bisa (jam dan jaringan terpisah) |
| Versi Go | 1.25+ | Semua |
| Kontrol eksplisit | Waktu maju saat semua idle | Test menentukan kapan waktu maju |

Panduan praktis:

- **Kode baru, Go 1.25+**: utamakan synctest. Kode produksi tetap memakai `time` biasa, lebih sederhana.
- **Kode yang sudah memakai interface `Clock`**: tidak perlu dibongkar. Fake clock tetap valid.
- **Kode yang menyentuh jaringan nyata** atau goroutine di luar kendali test: fake clock, atau pisahkan logika waktu dari I/O lalu uji logika waktunya dengan synctest.
- **Kombinasi**: synctest bisa dipakai bersama fake lain (fake repository, `net.Pipe`), asalkan semuanya dibuat di dalam bubble.

---

## 6. Jebakan saat menulis test synctest

1. **Lupa `synctest.Wait()` sebelum memeriksa.** Setelah `cancel()` atau setelah mengirim ke channel, goroutine lain belum tentu sudah bereaksi. `Wait` dulu, baru periksa.
2. **Membaca state tanpa sinkronisasi.** `synctest.Wait` membuat urutan kejadian jelas, tapi variabel yang ditulis goroutine lain sebaiknya tetap dilindungi mutex atau dibaca setelah `Wait`. Jalankan dengan `-race`.
3. **Channel atau timer dibuat di luar bubble** lalu dipakai di dalam: panic atau tidak durable. Buat semuanya di dalam fungsi `f`.
4. **Context dari luar.** Pakai `t.Context()` dari `*testing.T` bubble, bukan context dari test luar, supaya `Done` miliknya terikat ke bubble.
5. **Goroutine yang tidak pernah berhenti.** Ticker tanpa jalan keluar, worker tanpa `ctx.Done()`. synctest akan melaporkannya sebagai deadlock. Pastikan setiap goroutine punya jalan pulang.
6. **Mengharapkan waktu maju saat ada kerja CPU.** Jam palsu tidak memperhitungkan lama komputasi. Fungsi yang menghitung 10 detik penuh di CPU tetap terlihat mengambil 0 detik waktu palsu.

---

## 7. Contoh lengkap: membaca timeline Batcher

Batcher (Soal 4 Latihan) mengumpulkan item dan mem-flush saat batch penuh, saat `tunggu` sudah lewat sejak item **pertama** batch, atau saat ditutup. Test-nya ditulis sebagai skenario waktu:

```go
gelembung(t, func(t *testing.T) {
	mulai := time.Now()
	b := NewBatcher(100, time.Second, func(xs []int) {
		catat(time.Since(mulai), xs)
	})
	b.Tambah(1)
	time.Sleep(600 * time.Millisecond)
	b.Tambah(2)
	time.Sleep(600 * time.Millisecond)
	b.Tambah(3)
	time.Sleep(5 * time.Second)
	b.Tutup()
})
// mau: flush [1 2] di 1s, flush [3] di 2.2s
```

Timeline di jam palsu:

```
waktu   goroutine test            goroutine Batcher                 flush
─────   ──────────────            ─────────────────                 ─────
0.0s    Tambah(1)  ─────────────► batch=[1], timer 1s (jatuh tempo 1.0s)
0.0s    Sleep(600ms) ...          menunggu (select: in, timer)
        semua blocked → jam lompat ke 0.6s
0.6s    Tambah(2)  ─────────────► batch=[1 2] (timer TIDAK di-reset)
0.6s    Sleep(600ms) ...
        semua blocked → jam lompat ke timer terdekat: 1.0s
1.0s                              timer berbunyi → flush           [1 2] @1s
        semua blocked → jam lompat ke 1.2s
1.2s    Tambah(3)  ─────────────► batch=[3], timer baru (jatuh tempo 2.2s)
1.2s    Sleep(5s) ...
2.2s                              timer berbunyi → flush           [3] @2.2s
6.2s    Tutup() ────────────────► channel ditutup, batch kosong, keluar
```

Beberapa bug yang tertangkap persis oleh angka-angka itu:

- Timer di-reset setiap item masuk (perilaku debounce, bukan batch): flush pertama akan di 1,6s, bukan 1s.
- Timer tidak dihentikan setelah flush karena batch penuh: flush kosong atau flush ganda muncul di timeline.
- `Tutup` tidak menunggu goroutine Batcher: flush terakhir terjadi setelah test membaca hasil, atau goroutine bocor dan synctest melaporkan deadlock.

Tanpa synctest, test yang sama butuh lebih dari 6 detik nyata dan hanya bisa memeriksa "sekitar 1 detik, toleransi 100 ms", yang tidak bisa membedakan 1,0s dan 1,05s, dan tetap flaky di CI yang lambat.

---

## 8. Checklist best practice

1. **Tidak ada `time.Sleep` untuk sinkronisasi di test tanpa synctest.** Pakai channel, WaitGroup, atau synctest.
2. **Bungkus test kode waktu/concurrent dengan `synctest.Test`**, buat semua goroutine, channel, timer, dan context di dalamnya.
3. **Ubah → `synctest.Wait()` → periksa.**
4. **Periksa waktu secara eksak** (`time.Since(mulai) == 5*time.Second`) dan batas tepat (59s vs 60s).
5. **Periksa goroutine berhenti** setelah cancel/Close. Biarkan synctest menangkap kebocoran.
6. **Tanpa jaringan nyata di bubble.** `net.Pipe`, `httptest.NewRecorder`, atau `Transport.DialContext` palsu.
7. **Hindari menunggu lama di mutex**; pakai channel atau `sync.Cond` jika memang harus menunggu.
8. **Tetap jalankan dengan `-race`.**

---

## Ringkasan

- `synctest.Test(t, f)` menjalankan `f` di bubble dengan jam palsu (mulai 2000-01-01 UTC) dan menunggu semua goroutine bubble selesai. Goroutine bocor → test gagal (deadlock).
- Jam hanya maju saat semua goroutine bubble durably blocked: channel bubble, `select` atas channel bubble, `time.Sleep`, `WaitGroup.Wait`, `Cond.Wait`. Mutex, I/O jaringan, dan syscall tidak durable.
- `synctest.Wait()` menunggu goroutine lain diam tanpa memajukan waktu. Pola: ubah, `Wait`, periksa.
- Kode produksi tetap memakai `time` biasa. Timeout, retry, ticker, TTL, debounce, batcher bisa diuji eksak dan instan.
- Di bubble: `T.Cleanup` jalan di dalam bubble, `T.Context` terikat bubble, `T.Run`/`T.Parallel` dilarang.
- Jaringan nyata membuat test menggantung; pakai `net.Pipe` atau panggil handler langsung. Fake clock tetap pilihan untuk kode yang sudah memakainya atau yang butuh jaringan nyata.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

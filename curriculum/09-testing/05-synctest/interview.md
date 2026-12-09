# Interview: Menguji Kode Concurrent & Waktu (testing/synctest)

"Bagaimana kamu menguji retry dengan backoff atau cache TTL tanpa membuat test lambat?" adalah pertanyaan yang sering memisahkan kandidat yang pernah merawat test suite besar dari yang belum. `testing/synctest` masih relatif baru (stabil di Go 1.25), jadi menjelaskannya dengan tepat, termasuk batasannya, memberi kesan kuat. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Kenapa `time.Sleep` di test dianggap buruk?

<details><summary>Lihat jawaban</summary>

Dua masalah: **lambat** (setiap sleep adalah waktu nyata yang terbuang, dan menumpuk di ratusan test) dan **flaky** (sleep tidak menjamin goroutine lain sudah berjalan; di CI yang sibuk atau dengan `-race`, penjadwalan bisa terlambat). Memperkecil durasi memperburuk flakiness, memperbesar memperburuk kecepatan. Solusinya adalah sinkronisasi eksplisit (channel, WaitGroup), waktu yang dikendalikan (fake clock), atau `testing/synctest`.

</details>

### Apa itu `testing/synctest` dan apa saja API-nya?

<details><summary>Lihat jawaban</summary>

Package untuk menguji kode concurrent dan kode yang bergantung waktu. Di Go 1.25+ API-nya hanya dua: `synctest.Test(t, f)` menjalankan `f` di "bubble" terisolasi dengan jam palsu dan menunggu semua goroutine bubble selesai; `synctest.Wait()` memblokir sampai semua goroutine lain di bubble durably blocked. (Go 1.24 punya versi eksperimen `synctest.Run` di balik `GOEXPERIMENT=synctest`.)

</details>

### Kapan jam palsu di bubble maju?

<details><summary>Lihat jawaban</summary>

Hanya saat **semua** goroutine di bubble durably blocked. Saat itu: jika ada yang memanggil `Wait`, `Wait` kembali; jika tidak, jam melompat ke waktu terdekat yang akan membangunkan minimal satu goroutine (timer/sleep terdekat); jika tidak ada, terjadi deadlock dan `Test` panic. Jam mulai di 2000-01-01 00:00 UTC, dan komputasi CPU tidak memajukan jam.

</details>

### Apa arti "durably blocked"? Beri contoh yang termasuk dan tidak.

<details><summary>Lihat jawaban</summary>

Terblokir pada sesuatu yang hanya bisa dilepas oleh goroutine lain di bubble yang sama. Termasuk: send/receive pada channel yang dibuat di bubble, `select` yang semua case-nya channel bubble, `time.Sleep`, `sync.WaitGroup.Wait` (jika `Add` di bubble), `sync.Cond.Wait`. Tidak termasuk: mengunci `sync.Mutex`/`RWMutex`, I/O jaringan atau file, system call, karena bisa dilepas oleh kejadian dari luar bubble.

</details>

### Apa beda `time.Sleep` dan `synctest.Wait` di dalam bubble?

<details><summary>Lihat jawaban</summary>

`time.Sleep(d)` memajukan jam palsu sebesar `d` (goroutine pemanggil terblokir; begitu semua terblokir, jam melompat). `synctest.Wait()` tidak memajukan jam; ia menunggu sampai goroutine lain selesai mengerjakan semua yang bisa dikerjakan pada waktu sekarang. Pola umum: lakukan aksi (sleep, cancel, kirim), lalu `Wait`, lalu periksa state.

</details>

### Apa yang tidak bisa diuji di dalam bubble?

<details><summary>Lihat jawaban</summary>

- Jaringan sungguhan (socket loopback, `httptest.NewServer`): I/O tidak durable, jam tidak maju, test bisa menggantung. Pakai `net.Pipe` atau `Transport.DialContext` palsu, atau panggil handler langsung dengan `httptest.NewRecorder`.
- Proses eksternal dan syscall yang memblokir.
- Goroutine yang dibuat di luar bubble (pool global dari `init`/`TestMain`).
- Desain yang menunggu lama di mutex.
- `T.Run`, `T.Parallel`, `T.Deadline` di dalam bubble.

</details>

### Bagaimana synctest membantu menemukan goroutine bocor?

<details><summary>Lihat jawaban</summary>

`synctest.Test` menunggu semua goroutine bubble selesai sebelum kembali. Jika goroutine utama sudah selesai tapi ada goroutine lain yang terblokir selamanya (misalnya worker tanpa `ctx.Done()`), bubble panic dengan `deadlock: main bubble goroutine has exited but blocked goroutines remain`. Jadi setiap test synctest otomatis juga test kebocoran goroutine.

</details>

### Kapan kamu tetap memakai fake clock yang diinjeksi?

<details><summary>Lihat jawaban</summary>

Saat kode sudah memakai interface `Clock` (tidak perlu dibongkar), saat target Go < 1.25, saat test harus melibatkan jaringan nyata atau goroutine di luar kendali test, atau saat kamu ingin mengendalikan secara eksplisit kapan waktu maju. Untuk kode baru di Go 1.25+, synctest biasanya lebih sederhana karena kode produksi tetap memakai `time` biasa.

</details>

### Bagaimana menggabungkan table-driven test dengan synctest?

<details><summary>Lihat jawaban</summary>

`T.Run` dilarang di dalam bubble, jadi buat subtest di luar dan bubble di dalam setiap subtest:

```go
for _, tc := range tests {
	t.Run(tc.nama, func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) { ... })
	})
}
```

Setiap subtest punya bubble dan jam sendiri.

</details>

---

## Tebak Output

### Soal 1

```go
synctest.Test(t, func(t *testing.T) {
	mulai := time.Now()
	fmt.Println(mulai.UTC())
	time.Sleep(2 * time.Hour)
	fmt.Println(time.Since(mulai))
})
```

<details><summary>Lihat jawaban</summary>

```
2000-01-01 00:00:00 +0000 UTC
2h0m0s
```

Dalam waktu nyata hampir nol. Bubble mulai di tengah malam UTC 1 Januari 2000, dan durasinya eksak.

</details>

### Soal 2

```go
synctest.Test(t, func(t *testing.T) {
	selesai := false
	go func() {
		time.Sleep(time.Second)
		selesai = true
	}()
	synctest.Wait()
	fmt.Println(selesai)
	time.Sleep(time.Second)
	synctest.Wait()
	fmt.Println(selesai)
})
```

<details><summary>Lihat jawaban</summary>

`false` lalu `true`. `Wait` pertama kembali saat goroutine sedang tidur (durably blocked), tanpa memajukan jam. `time.Sleep(time.Second)` memajukan jam ke t=1s, goroutine bangun, dan `Wait` kedua menjamin penulisan `selesai` sudah terjadi sebelum dibaca.

</details>

### Soal 3

```go
synctest.Test(t, func(t *testing.T) {
	var mu sync.Mutex
	mu.Lock()
	go func() {
		mu.Lock()
		mu.Unlock()
	}()
	time.Sleep(time.Minute)
	mu.Unlock()
})
```

<details><summary>Lihat jawaban</summary>

Test **menggantung** (dalam percobaan asli, masih menggantung saat dihentikan setelah 30 detik). Goroutine yang menunggu `mu.Lock()` tidak durably blocked, sehingga tidak pernah terjadi kondisi "semua goroutine terblokir", jam tidak maju, dan `time.Sleep(time.Minute)` tidak pernah kembali.

</details>

### Soal 4

```go
synctest.Test(t, func(t *testing.T) {
	ch := make(chan int)
	go func() { ch <- 1 }()
	synctest.Wait()
})
```

<details><summary>Lihat jawaban</summary>

`panic: deadlock: main bubble goroutine has exited but blocked goroutines remain`. Goroutine terblokir selamanya mengirim ke channel tanpa penerima. Setelah fungsi utama bubble kembali, `Test` menunggu goroutine itu, mendeteksi tidak ada yang bisa membangunkannya, dan panic. Ini goroutine bocor yang tertangkap.

</details>

### Soal 5

`httptest.NewServer` dibuat di dalam bubble, handler-nya `time.Sleep(10 * time.Second)`, klien memakai `context.WithTimeout(t.Context(), time.Second)`. Apa yang terjadi?

<details><summary>Lihat jawaban</summary>

Test menggantung (percobaan asli: masih menggantung setelah 5 detik nyata). Klien menunggu respons di socket, yang bukan durably blocking, jadi jam palsu tidak pernah maju ke deadline 1 detik. Gunakan `net.Pipe` sebagai koneksi palsu atau uji handler langsung dengan `httptest.NewRecorder`.

</details>

---

## Live Coding

### Uji fungsi `RateLimiter.Allow()` yang mengizinkan 3 request per detik (fixed window), tanpa menunggu waktu nyata.

<details><summary>Lihat jawaban</summary>

```go
type RateLimiter struct {
	mu     sync.Mutex
	batas  int
	window time.Duration
	mulai  time.Time
	n      int
}

func (r *RateLimiter) Allow() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if now.Sub(r.mulai) >= r.window {
		r.mulai, r.n = now, 0
	}
	if r.n >= r.batas {
		return false
	}
	r.n++
	return true
}

func TestRateLimiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &RateLimiter{batas: 3, window: time.Second}
		var got []bool
		for range 4 {
			got = append(got, r.Allow())
		}
		if !slices.Equal(got, []bool{true, true, true, false}) {
			t.Fatalf("window pertama: %v", got)
		}
		time.Sleep(999 * time.Millisecond)
		if r.Allow() {
			t.Fatal("t=999ms masih window yang sama, harus ditolak")
		}
		time.Sleep(time.Millisecond)
		if !r.Allow() {
			t.Fatal("t=1s window baru, harus diizinkan")
		}
	})
}
```

Yang dicari: kode memakai `time.Now()` biasa, test memeriksa batas tepat (999ms vs 1s) yang mustahil diuji andal dengan waktu nyata, dan tidak ada sleep "kira-kira". Bonus: menyebut bahwa `golang.org/x/time/rate` sudah menyediakan token bucket yang teruji untuk production.

</details>

### Test ini kadang gagal di CI. Perbaiki.

```go
func TestWorker(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var diproses atomic.Int32
	go Worker(ctx, func() { diproses.Add(1) }, 100*time.Millisecond) // proses setiap 100ms
	time.Sleep(350 * time.Millisecond)
	cancel()
	if diproses.Load() != 3 {
		t.Fatalf("diproses %d, mau 3", diproses.Load())
	}
}
```

<details><summary>Lihat jawaban</summary>

Masalahnya: 350 ms waktu nyata tidak menjamin tepat 3 tick (scheduler bisa terlambat), dan test tidak menunggu Worker berhenti (goroutine bocor ke test lain).

```go
func TestWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var diproses atomic.Int32
		selesai := make(chan struct{})
		go func() {
			defer close(selesai)
			Worker(ctx, func() { diproses.Add(1) }, 100*time.Millisecond)
		}()
		time.Sleep(350 * time.Millisecond)
		synctest.Wait()
		if n := diproses.Load(); n != 3 {
			t.Fatalf("diproses %d, mau 3", n)
		}
		cancel()
		<-selesai // jika Worker tidak berhenti, synctest melaporkan deadlock
	})
}
```

Jam palsu membuat tick terjadi tepat di 100, 200, 300 ms; `Wait` memastikan tick ke-3 sudah diproses; `<-selesai` memastikan Worker benar-benar berhenti.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Mengenali akar flakiness**: sleep sebagai sinkronisasi, waktu nyata, goroutine bocor.
- **Pemahaman mekanisme, bukan sekadar API**: kapan jam maju, apa itu durably blocked, kenapa mutex dan jaringan bermasalah.
- **Penilaian trade-off**: synctest vs fake clock vs refactor desain.

**Red flag yang harus dihindari:**

- "Saya tambahkan `time.Sleep` lebih lama supaya stabil."
- Mengklaim synctest bisa dipakai dengan server HTTP sungguhan di loopback.
- Tidak memeriksa bahwa goroutine berhenti setelah cancel.
- Membaca state yang ditulis goroutine lain tanpa `synctest.Wait` atau sinkronisasi.
- Menyebut `synctest.Run` sebagai API stabil.

**Cara menjelaskan dengan meyakinkan:**

1. "Kode produksi memakai `time` biasa; di test saya bungkus dengan `synctest.Test`."
2. "Di bubble, jam hanya maju saat semua goroutine durably blocked, jadi `time.Sleep` di test memajukan waktu secara instan dan eksak."
3. "Setelah setiap aksi saya panggil `synctest.Wait()` sebelum memeriksa."
4. "Bonusnya, goroutine bocor otomatis terdeteksi sebagai deadlock. Untuk I/O, saya pakai `net.Pipe` atau recorder, bukan jaringan nyata."

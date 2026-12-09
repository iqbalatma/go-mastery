# Interview: Test Double Tanpa Library Mock

Pertanyaan tentang mocking muncul di hampir semua interview backend Go, biasanya dalam bentuk "bagaimana kamu menguji service yang memanggil database dan API pihak ketiga?" Interviewer ingin melihat desain yang bisa diuji (interface kecil, injeksi), pilihan double yang tepat, dan kesadaran akan risiko test yang terikat implementasi. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda stub, spy, fake, dan mock?

<details><summary>Lihat jawaban</summary>

- **Stub**: mengembalikan jawaban yang sudah ditentukan.
- **Spy**: stub yang merekam panggilan untuk diperiksa setelahnya.
- **Fake**: implementasi sungguhan yang disederhanakan (repository berbasis map).
- **Mock**: diprogram dengan ekspektasi interaksi sebelum dijalankan dan memverifikasinya sendiri.
- (**Dummy**: pengisi parameter yang tidak dipakai.)

Poin plus: sebutkan bahwa stub/spy memeriksa **hasil**, mock memeriksa **interaksi**, dan bahwa memeriksa hasil biasanya lebih tahan refactor.

</details>

### Kenapa di Go interface sebaiknya didefinisikan di sisi pemakai?

<details><summary>Lihat jawaban</summary>

Karena interface Go dipenuhi secara implisit. Pemakai mendefinisikan interface berisi method yang benar-benar ia panggil, sehingga interface kecil, double murah, dan paket implementasi tidak perlu tahu pemakainya. Interface besar di sisi implementasi (menyalin semua method tipe konkret) memaksa setiap double mengimplementasikan semua method dan menghubungkan paket-paket yang seharusnya tidak saling tahu.

</details>

### Apa arti "accept interfaces, return structs"?

<details><summary>Lihat jawaban</summary>

Fungsi dan constructor menerima parameter bertipe interface (fleksibel: pemanggil dan test bisa memberikan implementasi apa pun) tapi mengembalikan tipe konkret (pemanggil mendapat semua method dan dokumentasi, dan kamu bisa menambah method tanpa memecah implementasi interface lain). Pengecualian: saat memang ada beberapa implementasi yang dipilih saat runtime, atau untuk menyembunyikan tipe (mis. `error`).

</details>

### Kapan sebaiknya memakai dependency asli, bukan double?

<details><summary>Lihat jawaban</summary>

Saat dependency itu murah, cepat, dan deterministik: SQLite in-memory atau file di `t.TempDir()`, filesystem sementara, `httptest.Server`, `bytes.Buffer`, `net.Pipe`. Juga untuk test integrasi yang memang ingin membuktikan kode bekerja dengan sistem nyata (Postgres di container). Double adalah kode tambahan yang bisa menyimpang dari aslinya; jangan menulisnya jika yang asli sudah cukup.

</details>

### Apa itu contract test dan kenapa penting untuk fake?

<details><summary>Lihat jawaban</summary>

Satu kumpulan test perilaku yang ditulis terhadap interface, lalu dijalankan untuk setiap implementasi (asli dan fake), misalnya `kontrakRepo(t, buatSQL)` dan `kontrakRepo(t, buatFake)`. Fake ditulis berdasarkan asumsi tentang sistem asli; tanpa contract test, asumsi yang salah (urutan, error duplikat, zona waktu, pembatalan context) membuat test lulus sementara production gagal. Contract test memaksa fake tetap setara dan mendokumentasikan kontrak interface sebagai kode.

</details>

### Kenapa mock dengan ekspektasi ketat sering dianggap anti-pattern?

<details><summary>Lihat jawaban</summary>

Karena ia menguji urutan langkah implementasi, bukan perilaku. Refactor yang tidak mengubah perilaku (menghapus query yang tidak perlu, mengganti urutan panggilan) merusak test. Mock juga mengembalikan apa pun yang diprogram, sehingga kesalahpahaman tentang dependency asli ikut "dikonfirmasi". Setup ekspektasi yang panjang diulang di banyak test dan sulit dibaca. Mock tetap berguna jika interaksinya adalah perilaku yang penting (tidak menagih dua kali, tidak query DB saat cache hit), tapi spy yang dihitung eksplisit biasanya cukup.

</details>

### Bagaimana menguji kode yang bergantung pada waktu?

<details><summary>Lihat jawaban</summary>

Jangan memanggil `time.Now`/`time.Sleep` langsung di logika. Pilihan:

1. Injeksikan `Clock` (atau `now func() time.Time`), lalu pakai fake clock di test dengan `Advance` dan sinkronisasi eksplisit (tunggu sampai timer terdaftar).
2. Sejak Go 1.25, jalankan test di dalam `testing/synctest` bubble: `time` biasa memakai jam palsu yang maju otomatis saat semua goroutine di bubble terblokir.

Yang tidak boleh: `time.Sleep(100 * time.Millisecond)` di test untuk "menunggu cukup lama". Itu lambat dan flaky.

</details>

### Bagaimana menguji klien HTTP ke API pihak ketiga?

<details><summary>Lihat jawaban</summary>

`httptest.NewServer` dengan handler yang meniru API (dan memeriksa request: method, path, query, header, body). Klien diarahkan ke `srv.URL` dan memakai `srv.Client()`. Dengan begitu kode klien asli ikut teruji: pembuatan URL, encoding, decoding, status code, penutupan body, timeout. Skenario yang sulit dengan API asli (503, JSON rusak, lambat) mudah dibuat. Untuk memeriksa kecocokan dengan API asli, tambahkan test integrasi terpisah (build tag/flag) atau gunakan rekaman respons nyata sebagai fixture.

</details>

### Double harus aman concurrent? Kapan?

<details><summary>Lihat jawaban</summary>

Selalu, jika kode yang diuji mungkin memanggilnya dari beberapa goroutine (fan-out, worker pool, handler HTTP paralel). Spy tanpa mutex menyebabkan data race (`-race` gagal) atau rekaman yang hilang secara acak (flaky). Spy juga sebaiknya mengembalikan salinan rekaman, bukan slice internal.

</details>

---

## Tebak Output

### Soal 1

```go
type UserRepo interface {
	Simpan(context.Context, User) error
	Hapus(context.Context, string) error
}

type repoFunc struct {
	simpan func(context.Context, User) error
	UserRepo
}

func (r repoFunc) Simpan(ctx context.Context, u User) error { return r.simpan(ctx, u) }

r := repoFunc{simpan: func(context.Context, User) error { return nil }}
fmt.Println(r.Simpan(ctx, User{}))
r.Hapus(ctx, "a")
```

<details><summary>Lihat jawaban</summary>

`<nil>` lalu panic: `runtime error: invalid memory address or nil pointer dereference`. `Hapus` dipromosikan dari field `UserRepo` yang bernilai nil interface. Ini disengaja: double hanya mendukung method yang di-override, dan pemanggilan tak terduga langsung ketahuan.

</details>

### Soal 2

```go
type spy struct{ n int }

func (s spy) Kirim(context.Context, Email) error { s.n++; return nil }

s := spy{}
var m Mailer = s
m.Kirim(ctx, Email{})
m.Kirim(ctx, Email{})
fmt.Println(s.n)
```

<details><summary>Lihat jawaban</summary>

`0`. Receiver value: setiap `Kirim` menaikkan salinan. Selain itu `m` menyimpan salinan `s` sendiri. Spy yang menyimpan state harus memakai receiver pointer dan disimpan sebagai pointer (`var m Mailer = &s`, dengan `func (s *spy) Kirim`).

</details>

### Soal 3

Fake repository menyimpan user di `map[string]User`, dan `Daftar` mengembalikan `for _, u := range m { out = append(out, u) }`. Test membandingkan `Daftar()` dengan `[a, b, c]`. Apa yang terjadi?

<details><summary>Lihat jawaban</summary>

Kadang lulus, kadang gagal: urutan iterasi map Go diacak. Test menjadi flaky, dan lebih buruk lagi, perilaku fake berbeda dari database yang memakai `ORDER BY`. Contract test dengan kasus "terurut" menangkap ini.

</details>

### Soal 4

```go
c := NewFakeClock(t0)
go func() {
	<-c.After(time.Minute)
	fmt.Println("bangun")
}()
c.Advance(time.Minute)
time.Sleep(100 * time.Millisecond)
```

Apakah "bangun" selalu tercetak?

<details><summary>Lihat jawaban</summary>

Tidak. Jika `Advance` dijalankan sebelum goroutine sempat memanggil `After`, timer didaftarkan dengan jatuh tempo `t0+2m` (karena `Now()` sudah `t0+1m`), dan tidak pernah menembak. Ini race klasik fake clock. Perbaikannya: tunggu sampai timer terdaftar (`for c.Menunggu() < 1 { ... }`) sebelum `Advance`, atau pakai `testing/synctest` yang menyelesaikan sinkronisasi ini dengan `synctest.Wait`.

</details>

---

## Live Coding

### Service `Ringkasan` memanggil `Cuaca(ctx, kota)` dari API eksternal dan meng-cache hasil 10 menit. Desain dan uji tanpa jaringan dan tanpa menunggu 10 menit.

<details><summary>Lihat jawaban</summary>

```go
type PenyediaCuaca interface {
	Cuaca(ctx context.Context, kota string) (float64, error)
}

type Clock interface{ Now() time.Time }

type Ringkasan struct {
	Sumber PenyediaCuaca
	Jam    Clock
	mu     sync.Mutex
	cache  map[string]entri
}

type entri struct {
	suhu float64
	kapan time.Time
}

func (r *Ringkasan) Suhu(ctx context.Context, kota string) (float64, error) {
	r.mu.Lock()
	e, ok := r.cache[kota]
	r.mu.Unlock()
	if ok && r.Jam.Now().Sub(e.kapan) < 10*time.Minute {
		return e.suhu, nil
	}
	s, err := r.Sumber.Cuaca(ctx, kota)
	if err != nil {
		return 0, err
	}
	r.mu.Lock()
	if r.cache == nil {
		r.cache = map[string]entri{}
	}
	r.cache[kota] = entri{s, r.Jam.Now()}
	r.mu.Unlock()
	return s, nil
}

// --- test ---
type CuacaFunc func(ctx context.Context, kota string) (float64, error)

func (f CuacaFunc) Cuaca(ctx context.Context, kota string) (float64, error) { return f(ctx, kota) }

type jamManual struct{ t time.Time }

func (j *jamManual) Now() time.Time { return j.t }

func TestSuhuCache(t *testing.T) {
	var panggil int
	sumber := CuacaFunc(func(context.Context, string) (float64, error) { panggil++; return 30, nil })
	jam := &jamManual{t: time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)}
	r := &Ringkasan{Sumber: sumber, Jam: jam}

	r.Suhu(ctx, "bdg")
	r.Suhu(ctx, "bdg")
	if panggil != 1 {
		t.Fatalf("API dipanggil %d kali, mau 1 (cache)", panggil)
	}
	jam.t = jam.t.Add(10 * time.Minute)
	r.Suhu(ctx, "bdg")
	if panggil != 2 {
		t.Fatalf("setelah 10 menit API harus dipanggil lagi, panggil=%d", panggil)
	}
}
```

Yang dicari: interface kecil di sisi pemakai, waktu diinjeksi, spy yang menghitung panggilan (di sini "jumlah panggilan API" memang perilaku yang penting), dan kasus batas tepat 10 menit. Bonus: menyebut contract/integration test terpisah untuk klien cuaca asli dengan `httptest`.

</details>

### Rekan menulis test berikut. Apa masalahnya dan bagaimana kamu memperbaikinya?

```go
repo.EXPECT().Cari(gomock.Any(), "a@x.id").Return(User{}, ErrTidakAda)
repo.EXPECT().Simpan(gomock.Any(), User{Email: "a@x.id", DibuatPada: time.Now()}).Return(nil)
mail.EXPECT().Kirim(gomock.Any(), gomock.Any()).Return(nil)
err := svc.Daftar(ctx, "a@x.id")
```

<details><summary>Lihat jawaban</summary>

1. `time.Now()` di ekspektasi tidak akan sama dengan `time.Now()` di dalam `Daftar`: test flaky atau selalu gagal. Waktu harus diinjeksi.
2. Ekspektasi `Cari` mengikat test pada detail implementasi. Jika `Daftar` diubah untuk langsung `Simpan` dan mengandalkan `ErrDuplikat`, test gagal walau perilaku sama.
3. Test tidak memeriksa apa pun tentang email yang dikirim (`gomock.Any()`), padahal itu perilaku bisnis yang penting.

Perbaikan: pakai fake repo (yang lolos contract test), spy mailer, dan jam palsu. Setelah `Daftar`, periksa keadaan: `repo.Cari` mengembalikan user dengan `DibuatPada == jam.Now()`, dan spy berisi satu email ke alamat yang benar.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Desain dulu, double kemudian.** Jawaban terbaik dimulai dari seam: "Service ini menerima interface kecil lewat struct field."
- **Pilihan yang beralasan.** Asli jika murah, fake untuk dependency yang sering dipakai (dengan contract test), spy/stub untuk kasus spesifik.
- **Memeriksa hasil, bukan langkah.** Tunjukkan kamu tahu bahaya test yang terikat implementasi.

**Red flag yang harus dihindari:**

- Interface 20 method "supaya bisa di-mock".
- Langsung menyebut library mock sebagai jawaban pertama untuk semua dependency.
- `time.Sleep` di test untuk menunggu goroutine atau timer.
- Fake tanpa mutex, fake yang mengembalikan pointer ke data internal, atau fake tanpa contract test.
- Memalsukan `http.Client` padahal `httptest.Server` tersedia.

**Cara menjelaskan dengan meyakinkan:**

1. "Dependency eksternal saya bungkus di interface kecil yang didefinisikan oleh service."
2. "Untuk repository saya punya fake in-memory yang lolos contract test yang sama dengan implementasi Postgres."
3. "Untuk API pihak ketiga, klien diuji dengan `httptest.Server`; service diuji dengan stub."
4. "Waktu diinjeksi atau memakai `synctest`, jadi test deterministik dan cepat."

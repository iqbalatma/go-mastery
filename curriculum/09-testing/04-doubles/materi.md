# Test Double Tanpa Library Mock

Service backend jarang berdiri sendiri: ia memanggil database, payment gateway, layanan email, API pihak ketiga, dan jam sistem. Menguji service seperti itu dengan dependency sungguhan lambat, mahal, dan tidak deterministik. Solusinya adalah **test double**: pengganti dependency yang kamu kendalikan penuh. Di Go, double hampir selalu bisa ditulis dengan tangan dalam beberapa baris, tanpa library mock, asalkan desain interface-nya benar.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Membedakan stub, spy, fake, dan mock, dan memilih yang tepat.
- **(Dasar)** Mendesain interface kecil di sisi pemakai supaya kode mudah diganti double.
- **(Dasar)** Menulis stub dan spy sederhana, termasuk adapter fungsi seperti `http.HandlerFunc`.
- Menulis fake in-memory yang perilakunya setara dengan implementasi asli, dibuktikan dengan **contract test**.
- Mengendalikan waktu dengan fake clock, dan memakai `httptest.Server` sebagai fake API.
- Memakai double dengan field fungsi untuk kasus satu kali.
- Menjelaskan kapan library mock merugikan (test yang terikat implementasi) dan kapan dependency asli lebih baik.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: pemeran pengganti di film

Saat syuting adegan berbahaya, aktor utama diganti **stuntman**. Penonton (kode yang diuji) tidak tahu bedanya, karena stuntman memakai kostum yang sama dan melakukan gerakan yang diminta. Tapi ada jenis-jenis pengganti:

- **Stand-in** hanya berdiri di posisi untuk mengatur lampu. Ia tidak melakukan apa-apa, hanya "ada".
- **Stuntman** benar-benar melakukan adegan, versi yang lebih aman.
- **Pengamat kontinuitas** mencatat semua yang terjadi supaya bisa dicek nanti.

Test double juga begitu. Syaratnya satu: double harus memakai "kostum" yang sama, yaitu **memenuhi interface yang sama** dengan dependency asli.

### Empat jenis test double

| Jenis | Apa yang dilakukan | Contoh |
|---|---|---|
| **Stub** | Mengembalikan jawaban kalengan, tidak peduli input. | `Kurs()` selalu `15000, nil`, atau selalu error. |
| **Spy** | Seperti stub, tapi **merekam** panggilan untuk dicek setelahnya. | Mailer yang menyimpan semua email yang "dikirim". |
| **Fake** | Implementasi **sungguhan** yang lebih sederhana. | Repository berbasis map, bukan database. |
| **Mock** | Diprogram dengan **ekspektasi** sebelum dipakai ("harus dipanggil sekali dengan argumen X"), dan gagal sendiri jika tidak dipenuhi. | Hasil generator seperti gomock/mockery. |

Ada juga **dummy**: nilai yang hanya mengisi parameter dan tidak pernah dipakai.

Dalam percakapan sehari-hari semua ini sering disebut "mock". Bedanya penting saat memilih: stub dan spy murah dan cukup untuk kebanyakan unit test, fake berharga untuk dependency yang dipakai di banyak test, mock dengan ekspektasi ketat sering membuat test rapuh (Pendalaman bagian 6).

### Interface kecil di sisi pemakai

Kunci agar kode mudah diuji: kode bergantung pada **interface**, bukan tipe konkret, dan interface itu **didefinisikan oleh pemakainya**, berisi hanya method yang benar-benar dipakai.

```go
// Paket order mendefinisikan apa yang ia BUTUHKAN.
type Pembayaran interface {
	Tagih(ctx context.Context, userID string, jumlah int) (string, error)
}

type Notifikasi interface {
	Kirim(ctx context.Context, userID, pesan string) error
}

type Layanan struct {
	Bayar Pembayaran
	Notif Notifikasi
}

var ErrSaldo = errors.New("saldo tidak cukup")

func (l *Layanan) Checkout(ctx context.Context, userID string, total int) error {
	id, err := l.Bayar.Tagih(ctx, userID, total)
	if err != nil {
		return fmt.Errorf("checkout: %w", err)
	}
	return l.Notif.Kirim(ctx, userID, "Pembayaran "+id+" berhasil")
}
```

Client SDK payment gateway mungkin punya 40 method. Paket `order` tidak peduli; ia hanya butuh `Tagih`. Karena interface Go dipenuhi secara implisit, client SDK yang asli otomatis memenuhi `Pembayaran` tanpa perlu tahu interface itu ada. Double-nya pun cukup mengimplementasikan satu method.

### Stub dan spy dengan tangan

```go
// STUB: jawaban kalengan.
type stubBayar struct {
	id  string
	err error
}

func (s stubBayar) Tagih(context.Context, string, int) (string, error) { return s.id, s.err }

// SPY: merekam panggilan.
type spyNotif struct{ pesan []string }

func (s *spyNotif) Kirim(_ context.Context, userID, pesan string) error {
	s.pesan = append(s.pesan, userID+": "+pesan)
	return nil
}

func TestCheckout(t *testing.T) {
	t.Run("sukses", func(t *testing.T) {
		notif := &spyNotif{}
		l := &Layanan{Bayar: stubBayar{id: "PAY-1"}, Notif: notif}
		if err := l.Checkout(context.Background(), "u1", 50000); err != nil {
			t.Fatal(err)
		}
		t.Log(notif.pesan)
	})
	t.Run("saldo kurang", func(t *testing.T) {
		notif := &spyNotif{}
		l := &Layanan{Bayar: stubBayar{err: ErrSaldo}, Notif: notif}
		err := l.Checkout(context.Background(), "u1", 50000)
		t.Log(err, errors.Is(err, ErrSaldo), len(notif.pesan))
	})
}
```

Output `go test -v`:

```
    order_test.go:32: [u1: Pembayaran PAY-1 berhasil]
    order_test.go:38: checkout: saldo tidak cukup true 0
--- PASS: TestCheckout (0.00s)
    --- PASS: TestCheckout/sukses (0.00s)
    --- PASS: TestCheckout/saldo_kurang (0.00s)
```

Dengan dua double sekecil ini kita menguji jalur sukses dan jalur gagal (tanpa notifikasi terkirim), tanpa jaringan, tanpa payment gateway, dalam milidetik. Di test sungguhan, ganti `t.Log` dengan pengecekan (`if len(notif.pesan) != 0 { t.Error(...) }`).

### Adapter fungsi

Untuk interface satu method, pola `http.HandlerFunc` membuat double bisa ditulis inline:

```go
type BayarFunc func(ctx context.Context, userID string, jumlah int) (string, error)

func (f BayarFunc) Tagih(ctx context.Context, userID string, jumlah int) (string, error) {
	return f(ctx, userID, jumlah)
}

l := &Layanan{
	Bayar: BayarFunc(func(_ context.Context, _ string, jumlah int) (string, error) {
		if jumlah > 1_000_000 {
			return "", ErrSaldo
		}
		return "PAY-9", nil
	}),
	Notif: &spyNotif{},
}
```

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Test double** | Pengganti dependency di test. Istilah payung untuk dummy, stub, spy, fake, mock. |
| **Dependency injection** | Dependency diberikan dari luar (field struct, parameter constructor), bukan dibuat di dalam fungsi. |
| **Interface sisi pemakai** | Interface didefinisikan di paket yang memakainya, berisi method yang dibutuhkan saja. |
| **Contract test** | Satu kumpulan test yang dijalankan terhadap beberapa implementasi interface (asli dan fake) untuk memastikan perilakunya sama. |
| **Fake clock** | Jam palsu yang waktunya hanya maju saat test memintanya. |
| **httptest** | Paket stdlib untuk server HTTP lokal (`httptest.NewServer`) dan recorder response. |
| **Test yang terikat implementasi** | Test yang gagal saat kode di-refactor walaupun perilakunya tidak berubah. |

### Cek pemahaman

**1.** Repository berbasis `map` dengan mutex dipakai di 30 test. Itu stub, spy, fake, atau mock?

<details><summary>Jawaban</summary>

Fake. Ia mengimplementasikan perilaku sungguhan (simpan, cari, duplikat), hanya dengan penyimpanan yang lebih sederhana.

</details>

**2.** Kenapa interface `Pembayaran` didefinisikan di paket `order`, bukan di paket client payment gateway?

<details><summary>Jawaban</summary>

Karena `order` yang tahu method apa yang ia butuhkan. Interface menjadi kecil (satu method), double mudah ditulis, dan paket client tidak perlu tahu siapa pemakainya. Di Go, tipe memenuhi interface secara implisit, jadi tidak ada `implements` yang perlu ditulis di sisi client.

</details>

**3.** Kamu ingin memastikan email selamat datang **tidak** dikirim saat registrasi gagal. Double jenis apa yang kamu pakai untuk mailer?

<details><summary>Jawaban</summary>

Spy. Ia merekam panggilan, sehingga setelah memanggil kode yang diuji kamu bisa memeriksa `len(spy.terkirim) == 0`.

</details>

**4.** Apa risiko fake repository yang ditulis sendiri?

<details><summary>Jawaban</summary>

Perilakunya bisa menyimpang dari database asli (misalnya urutan hasil, error duplikat, penanganan zona waktu, pembatalan context), sehingga test lulus dengan fake tapi kode gagal di production. Mitigasinya adalah contract test yang dijalankan terhadap fake dan implementasi asli.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Desain yang bisa diuji: seam dan injeksi

Double hanya bisa dipakai jika kode punya **seam**: titik di mana dependency bisa ditukar tanpa mengubah kode yang diuji. Bentuk yang umum di Go:

```go
// 1. Field struct berisi interface (paling umum untuk service)
type Layanan struct {
	Repo UserRepo
	Mail Mailer
	Jam  Clock
}

// 2. Parameter fungsi
func Konversi(ctx context.Context, p PenyediaKurs, jumlah float64, dari, ke string) (float64, error)

// 3. Field fungsi (untuk satu titik kecil)
type Server struct {
	now func() time.Time // default time.Now, diganti di test
}
```

Anti-pattern yang membuat kode sulit diuji:

```go
func Daftar(email string) error {
	db, _ := sql.Open("postgres", os.Getenv("DB_URL")) // dependency dibuat di dalam
	...
	if time.Now().Hour() >= 22 { ... }                 // jam global
	http.Post("https://api.mail.com/send", ...)        // klien global, URL hardcoded
}
```

Tidak ada seam. Satu-satunya cara mengujinya adalah dengan database, jam, dan internet sungguhan.

### "Accept interfaces, return structs"

Konstruktor menerima interface (fleksibel untuk pemanggil dan test), tapi mengembalikan tipe konkret (pemanggil dapat semua method, dan kamu bebas menambah method tanpa memecah interface orang lain). Jangan membuat interface "untuk jaga-jaga" di sisi implementasi dengan 20 method yang menyalin tipe konkretnya. Itu memaksa setiap double mengimplementasikan 20 method.

### Ukuran interface

Semakin kecil interface, semakin murah double-nya. `io.Reader` (satu method) bisa diganti `strings.NewReader`, `bytes.Buffer`, atau `iotest.ErrReader` di test. Interface repository 15 method memaksa setiap test menyediakan 15 method. Jika sebuah service hanya memanggil `Cari` dan `Simpan`, interface-nya cukup dua method itu, walaupun implementasi aslinya punya lebih banyak.

---

## 2. Stub dan spy yang baik

### Stub

Stub paling sederhana adalah struct berisi nilai kembalian:

```go
type StubKurs struct {
	Rate float64
	Err  error
}

func (s StubKurs) Kurs(context.Context, string, string) (float64, error) { return s.Rate, s.Err }
```

Variasi yang berguna: stub yang mengembalikan nilai berbeda per panggilan (untuk menguji retry), atau per input (map dari input ke output).

### Spy dan concurrency

Spy menyimpan state. Jika kode yang diuji memanggil dependency dari beberapa goroutine (fan-out kirim email, worker pool), spy **wajib** aman concurrent:

```go
type SpyMailer struct {
	mu    sync.Mutex
	email []Email
}

func (s *SpyMailer) Kirim(_ context.Context, e Email) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.email = append(s.email, e)
	return nil
}

func (s *SpyMailer) Terkirim() []Email {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.email) // salinan: pemanggil tidak bisa merusak rekaman
}
```

Tanpa mutex, `go test -race` melaporkan data race, dan tanpa `-race` rekaman bisa kehilangan email secara acak, sehingga test menjadi flaky. Mengembalikan salinan mencegah test membaca slice yang sedang di-append goroutine lain.

### Memeriksa hasil, bukan langkah

Spy menggoda untuk memeriksa **setiap** panggilan dengan urutan persis. Lebih tahan lama: periksa **efek yang penting bagi bisnis**. "Email selamat datang terkirim ke alamat yang dinormalisasi" lebih penting daripada "Kirim dipanggil tepat setelah Simpan dengan context yang sama".

---

## 3. Double dengan field fungsi

Untuk interface besar yang hanya sebagian kecil dipakai di satu test, embed interface-nya dan override method yang dibutuhkan:

```go
type repoFunc struct {
	simpan   func(ctx context.Context, u User) error
	UserRepo // nil: method lain panic jika (tidak sengaja) dipanggil
}

func (r repoFunc) Simpan(ctx context.Context, u User) error { return r.simpan(ctx, u) }
```

Panic pada method yang tidak di-override justru fitur: jika kode yang diuji memanggil `Hapus` tanpa disangka, test langsung memberitahumu. Ini pola yang sama dengan `rekamTB` di topik 01 (embed `testing.TB`). Test Soal 4 Latihan memakai pola ini.

Variasi lain: struct dengan field `XxxFunc` untuk setiap method, dengan default yang wajar jika field nil. Ini pada dasarnya yang dihasilkan generator mock seperti `moq`, tapi ditulis sendiri.

---

## 4. Fake dan contract test

Fake menyimpan state seperti implementasi asli. Ia paling berharga untuk dependency yang dipakai di banyak test: repository, cache, antrian, object storage.

```go
type FakeUserRepo struct {
	mu    sync.Mutex
	users map[string]User
}

func (r *FakeUserRepo) Simpan(ctx context.Context, u User) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ada := r.users[u.Email]; ada {
		return ErrDuplikat
	}
	r.users[u.Email] = u
	return nil
}
```

### Masalah: fake yang berbohong

Fake ditulis oleh manusia yang membayangkan perilaku database. Perbedaan kecil yang sering terjadi:

| Perilaku | Database asli | Fake yang naif |
|---|---|---|
| Duplikat | error unique constraint | menimpa data lama diam-diam |
| Urutan `Daftar` | `ORDER BY email` | urutan iterasi map (acak) |
| Waktu | disimpan sebagai unix nano/UTC, zona hilang | `time.Time` apa adanya |
| Hasil | salinan baru setiap query | pointer ke data internal |
| `ctx` dibatalkan | error `context.Canceled` | diabaikan |
| Concurrency | transaksi/lock DB | race tanpa mutex |

Jika fake tidak sama dengan asli, test lulus dan production gagal. Itu lebih buruk daripada tidak punya test, karena memberi rasa aman palsu.

### Solusi: contract test

Tulis **satu** fungsi test yang menerima constructor, lalu jalankan untuk setiap implementasi:

```go
func kontrakUserRepo(t *testing.T, buat func(t *testing.T) UserRepo) {
	t.Run("duplikat", func(t *testing.T) {
		r := buat(t)
		r.Simpan(ctx, User{Email: "a@x.id", Nama: "A"})
		if err := r.Simpan(ctx, User{Email: "a@x.id"}); !errors.Is(err, ErrDuplikat) {
			t.Errorf("err = %v, mau ErrDuplikat", err)
		}
	})
	// ... kasus lain: tidak ada, urutan, salinan, ctx, concurrency
}

func TestUserRepo(t *testing.T) {
	t.Run("sql (implementasi asli)", func(t *testing.T) {
		kontrakUserRepo(t, func(t *testing.T) UserRepo {
			r, err := BukaSQLUserRepo(filepath.Join(t.TempDir(), "users.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { r.Close() })
			return r
		})
	})
	t.Run("fake", func(t *testing.T) {
		kontrakUserRepo(t, func(t *testing.T) UserRepo { return NewFakeUserRepo() })
	})
}
```

Output `-v` (nama subtest asli dari Latihan):

```
    --- PASS: TestSoal01FakeUserRepo/sql_(implementasi_asli) (0.03s)
        --- PASS: TestSoal01FakeUserRepo/sql_(implementasi_asli)/simpan_lalu_cari (0.01s)
        --- PASS: TestSoal01FakeUserRepo/sql_(implementasi_asli)/duplikat (0.00s)
        ...
        --- PASS: TestSoal01FakeUserRepo/sql_(implementasi_asli)/simpan_bersamaan (0.01s)
```

Kontrak menjadi **dokumentasi yang dieksekusi**. Saat seseorang menambah perilaku di implementasi asli (misalnya validasi email), kontrak diperbarui, fake gagal, dan fake ikut diperbaiki. Di proyek nyata, implementasi asli sering butuh Postgres atau Redis sungguhan, sehingga subtest asli dijalankan dengan build tag atau `testing.Short()`, misalnya hanya di CI yang punya container database. Di Latihan kita memakai SQLite (driver murni Go) sehingga keduanya bisa jalan di mana saja.

### Kapan tidak memakai fake

Jika dependency murah dan deterministik, pakai yang asli. SQLite in-memory, `t.TempDir()` untuk filesystem, `httptest.Server`, `net.Pipe`, `bytes.Buffer`, `strings.Reader` semuanya "asli" dan cepat. Fake adalah kode yang harus dirawat. Jangan menulisnya jika tidak perlu.

---

## 5. Waktu dan HTTP

### Fake clock

Kode yang memanggil `time.Now()` dan `time.Sleep()` langsung sulit diuji: test harus benar-benar menunggu, atau hasilnya bergantung pada jam berapa test dijalankan. Solusinya, injeksikan sumber waktu:

```go
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}
```

Produksi memakai implementasi yang meneruskan ke `time.Now`/`time.After`. Test memakai fake yang waktunya hanya maju lewat `Advance`:

```
Retry(clock, maks=3, jeda=1 jam)

  test goroutine                       goroutine Retry
  ─────────────                        ───────────────
                                       percobaan 1 gagal
                                       clock.After(1h)  → timer terdaftar
  tunggu Menunggu() == 1
  clock.Advance(1h)  ──── menembak ──►  bangun
                                       percobaan 2 gagal
                                       clock.After(1h)
  tunggu Menunggu() == 1
  clock.Advance(1h)  ──── menembak ──►  percobaan 3 sukses → return nil
```

Jeda "1 jam" selesai dalam milidetik. Bagian tersulit adalah **sinkronisasi**: test harus tahu bahwa goroutine sudah mendaftarkan timer sebelum memanggil `Advance`, kalau tidak `Advance` terjadi lebih dulu dan timer yang didaftarkan kemudian tidak pernah menembak. Method seperti `Menunggu()` (jumlah timer tertunda) menyelesaikan ini, dengan polling singkat.

Sejak Go 1.25, `testing/synctest` menyediakan cara lain: waktu palsu untuk **semua** kode di dalam "bubble", termasuk `time.Sleep` dan `time.After` biasa, tanpa interface `Clock`. Topik berikutnya membahasnya. Fake clock tetap berguna untuk kode yang tidak bisa dijalankan di bubble, atau saat kamu ingin kontrol eksplisit.

### `httptest.Server` sebagai fake API

Untuk klien HTTP, jangan memalsukan `http.Client` atau membuat interface `HTTPDoer`. Jalankan server HTTP sungguhan di 127.0.0.1 dengan port acak:

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /kurs", func(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("dari") {
	case "USD":
		json.NewEncoder(w).Encode(map[string]float64{"kurs": 15500.5})
	case "ERR":
		http.Error(w, "pemeliharaan", http.StatusServiceUnavailable)
	case "LAMBAT":
		<-r.Context().Done() // tunggu sampai klien menyerah
	}
})
srv := httptest.NewServer(mux)
t.Cleanup(srv.Close)

k := &KlienKurs{BaseURL: srv.URL, HTTP: srv.Client()}
```

Keuntungannya: kode klien yang diuji adalah kode **asli**, termasuk pembuatan URL dan encoding query, header, decoding JSON, penanganan status, penutupan body, dan timeout via context. Yang dipalsukan hanya server di seberang. Handler fake bisa memeriksa request (method, path, header auth, body) dan mengembalikan skenario yang sulit direproduksi dengan API asli: 503, JSON rusak, respons lambat.

Catatan: handler yang memblokir harus berhenti saat `r.Context().Done()`, karena `srv.Close()` menunggu semua handler selesai. Handler yang tidur 30 detik tanpa melihat context membuat test ikut menunggu.

---

## 6. Kapan library mock justru merugikan

Library seperti gomock atau testify/mock membuat **mock dengan ekspektasi**:

```go
// gaya mock library (ilustrasi)
repo.EXPECT().Cari(gomock.Any(), "a@x.id").Return(User{}, ErrTidakAda).Times(1)
repo.EXPECT().Simpan(gomock.Any(), gomock.Any()).Return(nil).Times(1)
mail.EXPECT().Kirim(gomock.Any(), gomock.Any()).Return(nil).Times(1)
```

Test ini mendeskripsikan **langkah-langkah implementasi**, bukan perilaku. Akibatnya:

- **Refactor merusak test.** Jika `Daftar` diubah untuk tidak memanggil `Cari` dulu (cukup andalkan `ErrDuplikat` dari `Simpan`), perilaku sama, tapi test gagal karena `Cari` tidak dipanggil.
- **Test lulus untuk kode yang salah.** Mock mengembalikan apa pun yang kamu program. Jika kamu salah memahami perilaku dependency asli (misalnya `Simpan` sebenarnya mengembalikan error khusus driver, bukan `ErrDuplikat`), mock dengan senang hati membenarkan kesalahpahamanmu.
- **Pengulangan.** Setiap test mengulang ekspektasi yang sama, sehingga satu perubahan interface menyentuh puluhan file.
- **Sulit dibaca.** Setup ekspektasi lebih panjang dari skenario yang diuji.

Alternatif yang biasanya lebih baik: **fake yang lolos contract test**, lalu periksa **keadaan akhir** (user ada di repo, email ada di spy), bukan urutan panggilan.

Mock dengan ekspektasi tetap masuk akal saat **interaksinya adalah perilaku itu sendiri**: "jangan menagih kartu dua kali", "tidak ada query ke database jika cache hit", "commit tidak dipanggil jika ada error". Bahkan di sana, spy yang dihitung secara eksplisit biasanya cukup.

---

## 7. Checklist best practice

1. **Interface kecil, di sisi pemakai.** Hanya method yang dipakai.
2. **Injeksi lewat field/parameter**, bukan global. Sediakan default produksi di constructor.
3. **Pilih double termurah yang cukup**: dependency asli yang murah > fake > spy/stub > mock dengan ekspektasi.
4. **Spy dan fake aman concurrent** (mutex) dan mengembalikan salinan.
5. **Contract test** untuk setiap fake, dijalankan juga terhadap implementasi asli.
6. **Periksa keadaan dan efek**, bukan urutan panggilan.
7. **Waktu diinjeksi** (Clock atau `synctest`), jangan `time.Sleep` di test.
8. **`httptest.Server`** untuk klien HTTP; handler fake menghormati `r.Context()`.
9. **Assertion compile-time**: `var _ UserRepo = (*FakeUserRepo)(nil)` supaya double yang tidak lagi memenuhi interface ketahuan saat build.

---

## Ringkasan

- Test double: dummy, stub (jawaban kalengan), spy (merekam), fake (implementasi sederhana), mock (ekspektasi).
- Interface kecil di sisi pemakai membuat double bisa ditulis tangan dalam beberapa baris. Adapter fungsi (`KursFunc`) dan embed interface dengan override membuatnya lebih ringkas lagi.
- Spy dan fake harus aman concurrent dan mengembalikan salinan.
- Fake bisa berbohong. Contract test yang sama untuk fake dan implementasi asli menjaga keduanya setara.
- Waktu: injeksikan `Clock` dan pakai fake clock dengan sinkronisasi eksplisit, atau `testing/synctest` (topik berikutnya).
- HTTP: `httptest.Server` sebagai fake API menguji kode klien asli.
- Mock dengan ekspektasi mengikat test ke implementasi. Utamakan memeriksa keadaan akhir.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

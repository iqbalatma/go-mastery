# Table-Driven Test & Subtest Paralel

Kamu sudah pernah menulis `func TestXxx(t *testing.T)` dan menjalankan `go test`. Topik ini membahas bagaimana test Go ditulis di codebase yang serius: **satu tabel kasus, satu loop, banyak subtest**. Polanya sederhana, tapi detailnya (nama subtest, `t.Parallel`, `t.Helper`, `t.Cleanup`, `t.Context`, cara membandingkan nilai) menentukan apakah test suite-mu enak dirawat atau malah jadi sumber flaky test dan pesan error yang membingungkan.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menulis table-driven test dengan `t.Run` dan memberi nama subtest yang bisa dipanggil lewat `-run`.
- **(Dasar)** Memilih `t.Error` atau `t.Fatal` dengan alasan yang jelas, dan menulis helper dengan `t.Helper`.
- **(Dasar)** Membersihkan resource test dengan `t.Cleanup` dan `t.TempDir`.
- Menjalankan subtest paralel dengan benar, termasuk jebakan `defer` di parent dan perubahan loop variable Go 1.22.
- Memakai `t.Context()` (Go 1.24) untuk goroutine yang hidup selama test.
- Membandingkan struct tanpa library dan tahu kapan `reflect.DeepEqual` berbohong.
- Merancang tabel kasus yang benar-benar menangkap bug, bukan sekadar "hijau".
- Memahami `-run`, `-skip`, `-shuffle`, `-count`, test black-box (`package x_test`), dan folder `testdata/`.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: lembar uji dan petugas QA

Bayangkan kamu petugas QA di pabrik kalkulator. Kamu tidak menulis prosedur baru untuk setiap tombol. Kamu membuat **satu lembar uji**: kolom input, kolom hasil yang diharapkan, dan kolom catatan. Lalu kamu menjalankan prosedur yang sama untuk setiap baris.

Table-driven test persis seperti itu:

- **Tabel** = slice berisi struct, satu elemen per kasus.
- **Prosedur** = isi loop: panggil fungsi, bandingkan hasil.
- **Catatan per baris** = nama subtest, supaya saat gagal kamu tahu baris mana yang bermasalah.

Menambah kasus baru cukup menambah satu baris di tabel, tanpa menyalin-tempel logika test.

### Bentuk dasar

Misalkan ada fungsi ini:

```go
// Diskon menghitung harga setelah diskon persen (0-100).
func Diskon(harga, persen int) int {
	if persen > 100 {
		persen = 100
	}
	return harga - harga*persen/100
}
```

Table-driven test-nya:

```go
func TestDiskon(t *testing.T) {
	tests := []struct {
		nama   string
		harga  int
		persen int
		want   int
	}{
		{"tanpa diskon", 10000, 0, 10000},
		{"setengah", 10000, 50, 5000},
		{"lebih dari 100", 10000, 150, 0},
		{"negatif", 10000, -10, 10000},
	}
	for _, tt := range tests {
		t.Run(tt.nama, func(t *testing.T) {
			got := Diskon(tt.harga, tt.persen)
			if got != tt.want {
				t.Errorf("Diskon(%d, %d) = %d, want %d", tt.harga, tt.persen, got, tt.want)
			}
		})
	}
}
```

Output `go test -v` (bagian yang relevan):

```
    diskon_test.go:21: Diskon(10000, -10) = 11000, want 10000
--- FAIL: TestDiskon (0.00s)
    --- PASS: TestDiskon/tanpa_diskon (0.00s)
    --- PASS: TestDiskon/setengah (0.00s)
    --- PASS: TestDiskon/lebih_dari_100 (0.00s)
    --- FAIL: TestDiskon/negatif (0.00s)
```

Tabel kita menemukan bug: diskon negatif malah menaikkan harga. Perhatikan tiga hal:

1. **Pesan error memuat input, hasil, dan harapan.** Dari satu baris itu kamu sudah tahu apa yang salah tanpa membuka debugger. Format `Fungsi(input) = got, want want` adalah konvensi umum di Go.
2. **Spasi di nama subtest diganti `_`.** `"tanpa diskon"` menjadi `tanpa_diskon`.
3. **Satu kasus gagal tidak menghentikan kasus lain.** Ketiga kasus lain tetap dijalankan dan dilaporkan.

### Menjalankan satu kasus saja: `-run`

Nama subtest adalah `NamaTest/nama_subtest`. Flag `-run` menerima regexp per level, dipisah `/`:

```bash
go test -run 'TestDiskon/setengah' -v .
```

```
=== RUN   TestDiskon
=== RUN   TestDiskon/setengah
--- PASS: TestDiskon (0.00s)
    --- PASS: TestDiskon/setengah (0.00s)
PASS
```

Ini sangat berguna saat debugging satu kasus yang gagal. Itu sebabnya nama subtest sebaiknya **pendek, unik, dan tanpa karakter aneh**.

### t.Error vs t.Fatal

```go
func TestErrorVsFatal(t *testing.T) {
	t.Error("satu")
	t.Error("dua")
	t.Fatal("tiga")
	t.Error("empat")
}
```

Output:

```
    diskon_test.go:46: satu
    diskon_test.go:47: dua
    diskon_test.go:48: tiga
--- FAIL: TestErrorVsFatal (0.00s)
```

- `t.Error` / `t.Errorf`: tandai gagal, **lanjutkan** test.
- `t.Fatal` / `t.Fatalf`: tandai gagal, **hentikan** test (atau subtest) saat itu juga. `"empat"` tidak pernah tercetak.

Aturan praktis: pakai **`Fatal` jika langkah berikutnya tidak masuk akal** tanpa langkah ini (misalnya `err != nil` saat membuka file, atau hasil `nil` yang akan di-dereference). Pakai **`Error`** untuk pengecekan nilai, supaya satu kali run memberi tahu semua yang salah.

### t.Helper: nomor baris yang jujur

Test helper adalah fungsi kecil yang dipakai berulang. Masalahnya, tanpa `t.Helper()` laporan error menunjuk ke baris **di dalam helper**, bukan baris yang memanggilnya:

```go
func cekTanpaHelper(t *testing.T, got, want int) {
	if got != want {
		t.Errorf("got %d, want %d", got, want) // baris 29
	}
}

func cekDenganHelper(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Errorf("got %d, want %d", got, want)
	}
}

func TestHelper(t *testing.T) {
	cekTanpaHelper(t, Diskon(100, 10), 80)  // baris 41
	cekDenganHelper(t, Diskon(100, 10), 80) // baris 42
}
```

Output:

```
    diskon_test.go:29: got 90, want 80
    diskon_test.go:42: got 90, want 80
```

Baris 29 tidak berguna: semua pemanggil helper akan menunjuk ke sana. Baris 42 langsung membawamu ke kasus yang gagal. **Setiap fungsi yang menerima `t` dan bisa melaporkan kegagalan sebaiknya memanggil `t.Helper()` di baris pertamanya.**

### t.Cleanup dan t.TempDir

`t.Cleanup(f)` mendaftarkan fungsi yang dijalankan **setelah test (dan semua subtest-nya) selesai**, dengan urutan terbalik (LIFO), mirip `defer`:

```go
func TestCleanup(t *testing.T) {
	t.Cleanup(func() { t.Log("cleanup 1") })
	t.Cleanup(func() { t.Log("cleanup 2") })
	t.Log("isi test")
}
```

Output `-v`:

```
    diskon_test.go:55: isi test
    diskon_test.go:54: cleanup 2
    diskon_test.go:53: cleanup 1
```

Kelebihannya dibanding `defer`: cleanup bisa didaftarkan **dari dalam helper**. Helper `bukaDBTest(t)` bisa membuka koneksi dan langsung mendaftarkan penutupnya, sehingga pemanggil tidak perlu ingat.

`t.TempDir()` memberi folder sementara yang unik per test dan **otomatis dihapus** di akhir test. Jangan pernah menulis file test ke folder tetap seperti `/tmp/test.db`: dua test (atau dua `go test` paralel di CI) akan saling menimpa.

### Subtest paralel (sekilas)

```go
for _, tt := range tests {
	t.Run(tt.nama, func(t *testing.T) {
		t.Parallel() // subtest ini boleh jalan bersamaan dengan subtest paralel lain
		...
	})
}
```

`t.Parallel()` membuat test berjalan bersamaan. Ini mempercepat test yang lambat (misalnya ada I/O), tapi syaratnya kasus-kasus **tidak berbagi state yang diubah**. Detail dan jebakannya ada di Pendalaman bagian 4.

Sejak **Go 1.22**, setiap iterasi `for` punya variabel `tt` sendiri, jadi menangkap `tt` di closure subtest paralel sudah aman. Di kode lama kamu akan melihat baris `tt := tt` di dalam loop. Baris itu sekarang tidak diperlukan lagi.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Table-driven test** | Test yang kasusnya disimpan di slice struct, lalu dijalankan dalam satu loop. |
| **Subtest** | Test di dalam test, dibuat dengan `t.Run(nama, func)`. Punya nama, status, dan `t` sendiri. |
| **Test helper** | Fungsi bantu yang menerima `t` dan memanggil `t.Helper()`. |
| **`testing.TB`** | Interface yang dipenuhi `*testing.T`, `*testing.B`, dan `*testing.F`. Helper sebaiknya menerima `testing.TB` supaya bisa dipakai di test dan benchmark. |
| **Cleanup** | Fungsi yang dijalankan otomatis setelah test selesai (`t.Cleanup`). |
| **Flaky test** | Test yang kadang lulus, kadang gagal, tanpa perubahan kode. Biasanya karena waktu, urutan, atau state bersama. |
| **Black-box test** | Test di `package foo_test` yang hanya bisa memakai API publik `foo`. |
| **White-box test** | Test di `package foo` yang bisa mengakses identifier privat. |
| **Golden file** | File berisi output yang diharapkan, disimpan di `testdata/`, dibandingkan dengan output nyata. |
| **Mutan** | Versi kode yang sengaja dibuat salah sedikit. Test yang baik harus "membunuh" (menggagalkan) mutan. |

### Cek pemahaman

**1.** Nama subtest `t.Run("user tidak ditemukan", ...)` di dalam `TestGetUser` menjadi apa? Bagaimana memanggilnya dengan `-run`?

<details><summary>Jawaban</summary>

`TestGetUser/user_tidak_ditemukan`. Panggil dengan `go test -run 'TestGetUser/user_tidak_ditemukan'` (atau cukup `-run 'GetUser/tidak_ditemukan'`, karena regexp tidak di-anchor). Spasi di pola `-run` juga ditulis ulang menjadi `_`, jadi `-run 'TestGetUser/user tidak'` juga cocok.

</details>

**2.** Kapan memakai `t.Fatalf` dibanding `t.Errorf`?

<details><summary>Jawaban</summary>

`Fatalf` jika kelanjutan test tidak bermakna atau akan panic tanpa langkah itu (setup gagal, `err != nil` sebelum memakai hasil, slice kosong sebelum `got[0]`). `Errorf` untuk membandingkan nilai, supaya semua perbedaan terlaporkan dalam satu run.

</details>

**3.** Helper `cekStatus(t, resp, 200)` dipanggil dari 15 tempat. Saat gagal, laporan selalu menunjuk ke `helper_test.go:12`. Apa yang kurang?

<details><summary>Jawaban</summary>

`t.Helper()` di baris pertama `cekStatus`. Dengan itu, laporan menunjuk ke baris pemanggil.

</details>

**4.** Kenapa `t.Cleanup` lebih cocok daripada `defer` untuk helper yang membuka resource?

<details><summary>Jawaban</summary>

`defer` di dalam helper berjalan saat **helper** selesai, terlalu cepat: resource sudah tertutup sebelum test memakainya. `t.Cleanup` berjalan saat **test** selesai. Jadi helper bisa membuka resource, mendaftarkan penutupnya, lalu mengembalikan resource ke pemanggil.

</details>

**5.** Di Go 1.26, apakah `tt := tt` di dalam loop table test masih diperlukan?

<details><summary>Jawaban</summary>

Tidak, selama `go.mod` menyatakan `go 1.22` atau lebih baru. Setiap iterasi sudah punya variabel sendiri. Baris itu tidak berbahaya, hanya sisa sejarah. Di Go 1.26, `go fix ./...` (analyzer `forvar`) bisa menghapusnya otomatis.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Anatomi tabel yang baik

Bentuk tabel yang paling umum di codebase Go:

```go
tests := []struct {
	name    string
	input   Request
	want    Response
	wantErr error // atau bool, atau string yang harus ada di pesan error
}{ ... }
```

Beberapa keputusan desain yang sering diperdebatkan:

**Slice atau map?** Map `map[string]struct{...}` memberi nama gratis dan urutan acak (bagus untuk menemukan ketergantungan urutan yang tidak disengaja). Slice memberi urutan yang stabil di output. Keduanya valid. Kebanyakan codebase memakai slice dengan field `name`.

**Satu tabel atau beberapa?** Jika kasus sukses dan kasus error butuh pengecekan yang sangat berbeda, pisahkan jadi dua tabel. Tabel dengan banyak `if tt.wantErr { ... } else if tt.checkX { ... }` di loop adalah tanda tabel terlalu dipaksa. Logika di dalam loop sebaiknya lurus, tanpa cabang yang bergantung pada kasus.

**Field fungsi.** Kadang setiap kasus butuh setup berbeda. Field `setup func(*Store)` atau `ubah func(*Config)` sah dipakai (soal Latihan memakai pola ini), tapi jika setiap baris berisi 20 baris closure, mungkin test biasa lebih jelas.

**Kasus apa yang ditulis?** Tabel yang hanya berisi "happy path" memberi rasa aman palsu. Untuk setiap fungsi, pikirkan:

| Kategori | Contoh |
|---|---|
| Nilai kosong / zero value | `""`, `nil`, `0`, slice kosong |
| Batas (boundary) | `-1`, `0`, `1`, `len-1`, `len`, `MaxInt` |
| Representatif | satu kasus "normal" per kelas input |
| Error path | input tidak valid, dependency gagal |
| Unicode / encoding | `"é"`, emoji, spasi non-ASCII |
| Bug yang pernah terjadi | regression test, beri nama yang menunjuk ke issue |

### Mengukur ketajaman tabel: berpikir seperti mutation testing

Coverage 100% tidak berarti test-mu bagus. Baris yang "tereksekusi" belum tentu "diperiksa". Ide **mutation testing**: buat versi kode yang sedikit salah (mutan), misalnya `<` jadi `<=`, `-x` jadi `x`, lalu lihat apakah test gagal. Mutan yang lolos menunjukkan kasus yang hilang.

```go
func Abs(x int) int {
	if x < 0 { // mutan: x < -1  → hanya tertangkap jika ada kasus x == -1
		return -x
	}
	return x
}
```

Tabel `{5, 5}, {-7, 7}` mencapai coverage 100% untuk `Abs`, tapi mutan `x < -1` lolos. Kasus batas `{-1, 1}` membunuhnya. Soal-soal "tulis tabel" di Latihan memakai ide ini: test memeriksa bahwa tabelmu membunuh setiap mutan di `pendukung.go`.

Go tidak punya mutation testing bawaan, tapi kebiasaan bertanya "kalau operator ini salah satu, apakah ada kasus yang gagal?" sudah memberi 80% manfaatnya.

---

## 2. Cara kerja `t.Run` dan penamaan subtest

`t.Run(name, f)` membuat `*testing.T` baru, menjalankan `f` di **goroutine baru**, dan menunggu sampai `f` selesai (atau sampai `f` memanggil `t.Parallel()`). Hasilnya `bool`: apakah subtest lulus.

```
TestDiskon (goroutine G1)
   │  t.Run("setengah", f) ──► goroutine G2 menjalankan f(t2)
   │  (G1 menunggu)            │
   │  ◄────────── selesai ─────┘
   │  t.Run("negatif", f) ──► goroutine G3 ...
```

Nama akhir subtest dibentuk oleh package testing (lihat `rewrite` dan `unique` di `$(go env GOROOT)/src/testing/match.go`):

1. **Spasi** (termasuk `\t`, `\n`, dan spasi Unicode) diganti `_`.
2. **Karakter tidak printable** diganti bentuk escape-nya, misalnya byte nol menjadi `\x00`.
3. **Nama duplikat** di bawah parent yang sama diberi akhiran `#01`, `#02`, dan seterusnya. Nama kosong menjadi `#00`, `#01`, ...
4. Karakter `/` **tidak** ditulis ulang, sehingga `t.Run("a/b", ...)` terlihat seperti dua level.

Output asli di Go 1.26 untuk nama `"a b"`, `"x"`, `"x"`, `"x"`, `""`, `""`, `"tab\there"`, `"é ok"`, `"a/b"`, `"nl\n"`:

```
"TestNames/a_b"
"TestNames/x"
"TestNames/x#01"
"TestNames/x#02"
"TestNames/#00"
"TestNames/#01"
"TestNames/tab_here"
"TestNames/é_ok"
"TestNames/a/b"
"TestNames/nl_"
```

Konsekuensi praktis:

- Nama duplikat **tidak error**, hanya diberi nomor. Kalau kamu menyalin baris tabel dan lupa mengganti namanya, `-run 'TestX/kasus'` akan menjalankan dua subtest dan kamu bingung mana yang gagal. Soal Latihan memeriksa nama unik.
- Hindari `/` di nama subtest. Hindari juga memakai input mentah (misalnya JSON panjang) sebagai nama. Beri nama yang mendeskripsikan **kasusnya**, bukan datanya.

---

## 3. `-run`, `-skip`, `-count`, `-shuffle`

### Semantik `-run`

Pola dipecah oleh `/` menjadi elemen per level. Level ke-i nama test dicocokkan dengan elemen ke-i memakai regexp **tanpa anchor**:

```
-run 'Diskon/negatif'

TestDiskon            ← level 0: "Diskon" cocok?  ya → jalankan (sebagian)
TestDiskon/negatif    ← level 1: "negatif" cocok? ya → jalankan
TestDiskon/setengah   ← level 1: "negatif" cocok? tidak → lewati
```

Detail yang sering mengejutkan:

- **Tanpa anchor**: `-run Slug` menjalankan `TestSlug`, `TestSlugify`, dan `TestUnslug`. Pakai `-run '^TestSlug$'` untuk satu test persis.
- **Parent tetap jalan.** `-run 'TestA/x'` tetap mengeksekusi badan `TestA` (termasuk setup-nya), hanya subtest yang tidak cocok yang dilewati.
- **`|` di level teratas memisahkan alternatif lengkap**: `-run 'TestA/x|TestB/y'` berarti "(TestA lalu x) atau (TestB lalu y)". `|` di dalam kurung tidak memecah: `-run 'Test(A|B)/x'`.
- **Elemen kosong cocok dengan apa saja**: `-run '/kosong'` menjalankan subtest bernama `kosong` di semua test.
- `-run 'TestA\/x'` **tidak** sama dengan `-run 'TestA/x'`. Backslash mencegah pemecahan, lalu regexp `TestA\/x` dicocokkan dengan level `TestA` saja, yang tentu tidak cocok. Tidak ada test yang jalan.

Output asli `go test -run 'TestA/x|TestB/y' -v` untuk `TestA` (subtest `x`, `y`, masing-masing punya `c`, `d`) dan `TestB` (subtest `x`, `y`):

```
--- PASS: TestA (0.00s)
    --- PASS: TestA/x (0.00s)
        --- PASS: TestA/x/c (0.00s)
        --- PASS: TestA/x/d (0.00s)
--- PASS: TestB (0.00s)
    --- PASS: TestB/y (0.00s)
```

`-skip` (Go 1.20+) memakai sintaks yang sama tapi kebalikannya: `go test -skip 'Integrasi'`.

### `-count` dan cache

`go test` menyimpan hasil test yang lulus di cache. Jika kode dan input tidak berubah, run berikutnya menampilkan `(cached)`. `-count=1` adalah cara idiomatik mematikan cache. `-count=100` menjalankan setiap test 100 kali, berguna untuk memburu flaky test (gabungkan dengan `-race` dan `-run` supaya fokus).

### `-shuffle`

```bash
go test -shuffle=on -v .
```

```
-test.shuffle 1796806639214007000
=== RUN   TestDeep
...
```

`-shuffle=on` mengacak urutan **test top-level dan benchmark** (bukan subtest) dan mencetak seed. Jika ada test yang gagal hanya pada urutan tertentu, ulangi dengan seed yang sama: `go test -shuffle=1796806639214007000`. Test yang gagal saat diacak hampir selalu berbagi state global (variabel package, env, file tetap, database yang tidak dibersihkan).

---

## 4. `t.Parallel`: cara kerja dan jebakan

### Siklus hidup

Saat subtest memanggil `t.Parallel()`:

1. Subtest **dijeda** (`=== PAUSE`), dan `t.Run` di parent langsung kembali.
2. Parent melanjutkan loop, membuat subtest lain (yang juga dijeda).
3. Setelah **fungsi parent selesai**, semua subtest paralel dilanjutkan (`=== CONT`) bersamaan, dibatasi oleh flag `-parallel` (default `GOMAXPROCS`).
4. Parent baru dianggap selesai (dan `t.Cleanup` parent baru dijalankan) setelah semua subtest-nya selesai.

```
parent:   [loop: Run a (pause) → Run b (pause) → Run c (pause)] return
                                                                  │
subtest:                                         a ──┐            ▼
                                                 b ──┼── jalan bersamaan
                                                 c ──┘
                                                       ▼
parent Cleanup ──────────────────────────────────────── jalan terakhir
```

Output asli (urutan `subtest` bisa berbeda di setiap run):

```go
for _, n := range []string{"a", "b", "c"} {
	t.Run(n, func(t *testing.T) {
		t.Parallel()
		fmt.Println("subtest", n)
	})
}
fmt.Println("loop selesai")
```

```
loop selesai
subtest a
subtest c
subtest b
```

### Jebakan 1: `defer` di parent berjalan TERLALU CEPAT

Karena subtest paralel baru jalan setelah fungsi parent kembali, `defer` di parent sudah dieksekusi sebelum mereka mulai:

```go
func TestDeferJebakan(t *testing.T) {
	db := "TERBUKA"
	defer func() { db = "TERTUTUP"; fmt.Println("defer: db ditutup") }()
	t.Cleanup(func() { fmt.Println("cleanup parent") })
	for _, n := range []string{"a", "b"} {
		t.Run(n, func(t *testing.T) {
			t.Parallel()
			fmt.Println("subtest", n, "melihat db", db)
		})
	}
}
```

Output asli:

```
defer: db ditutup
subtest a melihat db TERTUTUP
subtest b melihat db TERTUTUP
cleanup parent
```

Di dunia nyata, `db` adalah koneksi database atau server httptest, dan subtest-nya gagal dengan `sql: database is closed`. **Aturan: di test yang punya subtest paralel, tutup resource dengan `t.Cleanup`, bukan `defer`.** Alternatif lain: bungkus subtest paralel di dalam satu `t.Run("group", ...)`, karena `t.Run` group itu baru kembali setelah semua subtest paralel di dalamnya selesai.

### Jebakan 2: loop variable (sebelum Go 1.22)

Dengan `go 1.21` di `go.mod`, kode di atas menghasilkan (output asli):

```
loop selesai
subtest c
subtest c
subtest c
```

Semua closure menangkap **variabel yang sama**, dan saat subtest paralel akhirnya jalan, loop sudah selesai dengan `n == "c"`. Bug ini membuat test yang "lulus" sebenarnya menguji kasus terakhir tiga kali. `go vet` di modul lama memperingatkan `loop variable n captured by func literal`. Sejak Go 1.22 (berdasarkan versi `go` di `go.mod`), setiap iterasi punya variabel baru, jadi bug ini hilang.

### Jebakan 3: state bersama

```go
var hitungan int // package-level
func TestA(t *testing.T) { t.Parallel(); hitungan++ ... }
func TestB(t *testing.T) { t.Parallel(); hitungan = 0 ... }
```

Paralel berarti race. Selalu jalankan test dengan `-race` di CI. Hal yang tidak boleh dipakai bersama oleh test paralel: variabel global, `os.Setenv`, `os.Chdir`, `http.DefaultClient` yang dimodifikasi, port tetap, file tetap.

`t.Setenv` dan `t.Chdir` (Go 1.24) aman karena **menolak** test paralel:

```
panic: testing: test using t.Setenv, t.Chdir, or cryptotest.SetGlobalRandom can not use t.Parallel
```

### Kapan memakai `t.Parallel`

- Ya: test yang menunggu I/O (httptest, database di container, file), test yang lambat dan independen.
- Tidak perlu: table test murni CPU yang selesai dalam mikrodetik. Overhead goroutine dan sinkronisasi lebih besar daripada manfaatnya, dan output jadi tidak berurutan.
- Paket berbeda **sudah** dijalankan paralel oleh `go test ./...` (flag `-p`), terlepas dari `t.Parallel`.

---

## 5. Helper yang baik: `testing.TB`, `t.Helper`, `t.Cleanup`

Helper ideal punya tiga ciri:

```go
func bukaStoreTest(t testing.TB) *Store {
	t.Helper()                          // 1. laporan menunjuk ke pemanggil
	s, err := Open(filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatalf("buka store: %v", err) // 2. gagal setup = Fatal, pemanggil tidak perlu cek err
	}
	t.Cleanup(func() { s.Close() })    // 3. pembersihan terdaftar otomatis
	return s
}
```

Pemanggil cukup menulis `s := bukaStoreTest(t)`. Tidak ada `err`, tidak ada `defer`.

Menerima `testing.TB` (bukan `*testing.T`) membuat helper bisa dipakai di benchmark dan fuzz test juga.

### `t.Fatal` hanya boleh dari goroutine test

`t.FailNow` (dan `Fatal`, `Fatalf`, `SkipNow`) memanggil `runtime.Goexit` untuk menghentikan goroutine **yang sedang menjalankan test**. Jika dipanggil dari goroutine lain, yang berhenti adalah goroutine lain itu, sementara test-nya tetap jalan. `go vet` (analyzer `testinggoroutine`) menangkap pola ini. Dari goroutine lain, pakai `t.Error` lalu `return`, atau kirim error lewat channel ke goroutine test.

### Menguji helper itu sendiri

`testing.TB` punya method privat, jadi kamu tidak bisa mengimplementasikannya dari nol. Triknya: **embed** `testing.TB` di struct, lalu override method yang kamu butuhkan:

```go
type rekamTB struct {
	testing.TB          // nil; method lain akan panic jika dipanggil
	errors []string
}

func (r *rekamTB) Helper()                      {}
func (r *rekamTB) Errorf(f string, a ...any)    { r.errors = append(r.errors, fmt.Sprintf(f, a...)) }
```

Ini contoh **test double** (topik 04 membahasnya panjang). Soal Pemanasan 2 dan Soal 3 di Latihan diuji dengan cara ini.

---

## 6. `t.Context()` (Go 1.24)

Banyak kode server menerima `context.Context`. Sebelum Go 1.24, test biasanya menulis:

```go
ctx, cancel := context.WithCancel(context.Background())
t.Cleanup(cancel)
```

Sekarang cukup `t.Context()`. Kontraknya: context ini **dibatalkan tepat sebelum fungsi-fungsi Cleanup dijalankan**. Output asli:

```go
func TestCtx(t *testing.T) {
	ctx := t.Context()
	t.Cleanup(func() { fmt.Println("cleanup: ctx.Err() =", ctx.Err()) })
	fmt.Println("selama test: ctx.Err() =", ctx.Err())
}
```

```
selama test: ctx.Err() = <nil>
cleanup: ctx.Err() = context canceled
```

Urutan ini disengaja dan sangat berguna untuk goroutine latar belakang:

```go
func mulaiServer(t testing.TB, srv *Server) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- srv.Run(t.Context()) }() // berhenti saat ctx dibatalkan
	t.Cleanup(func() {
		if err := <-done; err != nil {               // tunggu sampai benar-benar berhenti
			t.Errorf("server: %v", err)
		}
	})
}
```

1. Test selesai → context dibatalkan → `srv.Run` mulai shutdown.
2. Cleanup **menunggu** `done`, sehingga goroutine tidak bocor ke test berikutnya. Goroutine yang bocor adalah sumber klasik flaky test: ia masih menulis log atau memegang port saat test lain berjalan.

Catatan: `b.Context()` dan `f.Context()` juga ada dengan semantik sama. Jangan memakai `t.Context()` di dalam fungsi Cleanup untuk pekerjaan baru, karena ia sudah dibatalkan. Gunakan `context.Background()` di sana jika perlu.

---

## 7. Membandingkan nilai tanpa library

Untuk tipe comparable (angka, string, struct berisi field comparable), `==` sudah cukup. Untuk slice, map, dan struct yang berisinya, pilihan stdlib:

| Alat | Untuk |
|---|---|
| `slices.Equal`, `maps.Equal` | slice/map berisi elemen comparable |
| `slices.EqualFunc`, `maps.EqualFunc` | dengan fungsi pembanding kustom |
| `bytes.Equal` | `[]byte` (nil == kosong) |
| `reflect.DeepEqual` | apa saja, tapi dengan jebakan |
| `time.Time.Equal` | waktu, abaikan zona dan monotonic clock |
| `errors.Is` | error, bukan `==` pada error yang di-wrap |

### Jebakan `reflect.DeepEqual`

Output asli di Go 1.26:

```go
var a []int
b := []int{}
fmt.Println(reflect.DeepEqual(a, b))                          // false

t1 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
t2 := t1.In(time.FixedZone("WIB", 7*3600))
fmt.Println(t1 == t2, reflect.DeepEqual(t1, t2), t1.Equal(t2)) // false false true

n := time.Now()
var n2 time.Time
j, _ := json.Marshal(n)
json.Unmarshal(j, &n2)
fmt.Println(reflect.DeepEqual(n, n2), n.Equal(n2))            // false true

var m1 map[string]int
fmt.Println(reflect.DeepEqual(m1, map[string]int{}))          // false

type S struct{ F float64 }
nan := S{F: math.NaN()}
fmt.Println(reflect.DeepEqual(nan, nan))                      // false

fmt.Println(reflect.DeepEqual(int32(1), int64(1)))            // false
```

Penjelasan:

- **nil vs kosong** dianggap berbeda. Padahal bagi kode kamu (dan bagi `len`, `range`) keduanya sama. Test yang membandingkan hasil query kosong (`nil`) dengan `[]User{}` akan gagal.
- **`time.Time`** menyimpan lokasi (zona) dan **monotonic clock reading** (dari `time.Now()`). Dua waktu yang menunjuk instant yang sama bisa berbeda secara struct. Setelah lewat JSON atau database, monotonic clock hilang, jadi `DeepEqual` gagal. Selalu pakai `Equal`.
- **NaN** tidak sama dengan dirinya sendiri.
- **Tipe berbeda** selalu tidak sama, walaupun nilainya sama.
- **Field privat** ikut dibandingkan, termasuk cache internal, mutex, atau pointer yang tidak relevan.

Library seperti `go-cmp` ada untuk mengatasi ini (dengan opsi seperti `cmpopts.EquateEmpty`), tapi untuk kebanyakan kasus fungsi pembanding kecil yang eksplisit sudah cukup dan lebih jelas aturannya. Soal 2 Latihan memintamu menulis satu.

### Pesan diff yang berguna

Saat struct besar berbeda, `%+v` untuk keduanya sering cukup. Untuk teks panjang (HTML, JSON), bandingkan per baris dan laporkan baris pertama yang berbeda. Jangan cetak 5 KB JSON dua kali dan berharap pembaca menemukan perbedaannya.

---

## 8. Black-box vs white-box, `export_test.go`, dan `testdata/`

### `package foo` vs `package foo_test`

File `_test.go` di folder yang sama boleh memakai salah satu:

```go
package diskon        // white-box: akses ke identifier privat
package diskon_test   // black-box: package terpisah, import "modul/diskon"
```

Black-box test memaksamu menguji lewat API publik, persis seperti pemakai package. Ini menjaga test tidak rapuh terhadap refactor internal, dan memungkinkan menghindari import cycle (misalnya test `foo` yang butuh package `bar` yang mengimport `foo`). Contoh `Example` untuk dokumentasi juga biasanya ditulis di `_test` package.

Jika black-box test butuh sedikit akses ke internal, pola standar library adalah `export_test.go`:

```go
// export_test.go — package diskon (white-box), hanya dikompilasi saat test
package diskon

var HitungInternal = hitungInternal
```

Package `diskon_test` sekarang bisa memanggil `diskon.HitungInternal`, tanpa mengekspor apa pun ke pemakai sungguhan.

### `testdata/`

Folder bernama `testdata` **diabaikan oleh go tool** saat build, jadi aman untuk menyimpan fixture: file input, golden file, corpus fuzz (topik 02). `go test` menjalankan test dengan working directory = folder package, jadi path relatif `testdata/input.json` selalu benar.

Pola golden file:

```go
var update = flag.Bool("update", false, "tulis ulang golden file")

func TestRender(t *testing.T) {
	got := Render(input)
	golden := filepath.Join("testdata", t.Name()+".golden")
	if *update {
		os.WriteFile(golden, got, 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("output berbeda dari %s; jalankan dengan -update jika perubahan disengaja", golden)
	}
}
```

`go test -run TestRender -update` memperbarui file, lalu kamu **review diff-nya di git** sebelum commit. Catatan: jika `t.Name()` berisi `/` (subtest), golden file akan berada di subfolder.

---

## 9. Sekilas `b.Loop` dan test yang lambat

Benchmark akan dibahas di topik 03, tapi bentuk modernnya (Go 1.24) sering muncul di samping table test:

```go
func BenchmarkSlugify(b *testing.B) {
	for b.Loop() {
		Slugify("Halo, Dunia! Ini Judul Artikel")
	}
}
```

Untuk test yang lambat (integrasi, jaringan), konvensinya:

```go
if testing.Short() {
	t.Skip("lewati test integrasi di mode -short")
}
```

Lalu jalankan `go test -short ./...` untuk umpan balik cepat saat development.

---

## 10. Checklist best practice

1. **Satu tabel, logika loop lurus.** Jika loop penuh `if`, pecah tabelnya.
2. **Nama subtest pendek, unik, deskriptif**, tanpa `/`. Nama mendeskripsikan kasus, bukan data mentah.
3. **Pesan error `F(input) = got, want want`.** Pembaca harus tahu apa yang salah tanpa membuka kode test.
4. **`Errorf` untuk nilai, `Fatalf` untuk setup** dan kondisi yang membuat langkah berikutnya tidak bermakna.
5. **`t.Helper()` di setiap helper**, dan helper menerima `testing.TB`.
6. **`t.Cleanup` bukan `defer`** di helper dan di test dengan subtest paralel.
7. **`t.TempDir()`, `t.Setenv()`, `t.Context()`** daripada versi manual.
8. **Jangan `t.Fatal` dari goroutine lain.**
9. **Jangan percaya `reflect.DeepEqual` buta-buta** untuk nil/kosong, waktu, dan float.
10. **Kasus batas dan mutan.** Tanyakan "operator mana yang bisa salah satu tanpa test gagal?"
11. **`-race` di CI, `-shuffle=on` sesekali**, `-count=N` untuk memburu flaky test.

---

## Ringkasan

- Table-driven test = slice kasus + `t.Run` per kasus. Subtest diberi nama yang bisa dipanggil dengan `-run 'Test/kasus'`.
- Nama subtest ditulis ulang: spasi jadi `_`, duplikat diberi `#01`. Pola `-run` dipecah per `/`, setiap level regexp tanpa anchor, `|` di level teratas memisahkan alternatif.
- `t.Error` lanjut, `t.Fatal` berhenti (hanya dari goroutine test). `t.Helper` membuat laporan menunjuk ke pemanggil.
- `t.Cleanup` berjalan setelah test dan subtest-nya selesai, LIFO. `t.Context()` dibatalkan tepat sebelum Cleanup.
- Subtest paralel jalan setelah fungsi parent kembali, jadi `defer` di parent terlalu cepat. Loop variable aman sejak Go 1.22.
- `reflect.DeepEqual` membedakan nil/kosong, zona waktu, monotonic clock, dan NaN. Tulis pembanding eksplisit.
- Black-box test (`_test` package) menguji API publik. `testdata/` untuk fixture dan golden file.
- Tabel yang baik membunuh mutan, bukan sekadar mencapai coverage.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

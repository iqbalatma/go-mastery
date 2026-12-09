# Interview: Table-Driven Test & Subtest Paralel

Pertanyaan testing jarang berdiri sendiri di interview Go. Biasanya muncul sebagai "bagaimana kamu menguji kode ini?" setelah live coding, atau saat review PR di tahap take-home. Interviewer menilai apakah test-mu mudah dibaca, menemukan bug sungguhan, dan tidak flaky. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa itu table-driven test dan kenapa populer di Go?

<details><summary>Lihat jawaban</summary>

Kasus uji disimpan sebagai data (slice struct berisi input dan hasil yang diharapkan), lalu satu loop menjalankan prosedur yang sama untuk setiap kasus, biasanya sebagai subtest `t.Run`. Populer karena:

- Menambah kasus = menambah satu baris, tanpa duplikasi logika.
- Kasus-kasus terlihat berdampingan, sehingga celah (kasus batas yang belum ada) mudah dilihat saat review.
- Setiap kasus punya nama dan bisa dijalankan sendiri dengan `-run`.
- Go tidak punya framework assertion bawaan. Tabel + `if got != want` adalah cara idiomatik yang tetap ringkas.

Poin plus: sebutkan kapan **tidak** cocok, yaitu saat setiap kasus butuh setup dan pengecekan yang sangat berbeda. Memaksakan tabel di sana menghasilkan loop penuh cabang.

</details>

### Kapan memakai `t.Fatal` dan kapan `t.Error`?

<details><summary>Lihat jawaban</summary>

`t.Error` menandai gagal dan melanjutkan; `t.Fatal` menandai gagal dan menghentikan test/subtest lewat `runtime.Goexit`. Pakai `Fatal` saat langkah selanjutnya tidak bermakna atau akan panic (setup gagal, error tak terduga sebelum memakai hasil). Pakai `Error` untuk pengecekan nilai supaya satu run melaporkan semua perbedaan.

Detail senior: `Fatal` hanya boleh dipanggil dari goroutine yang menjalankan test. Dari goroutine lain, ia hanya menghentikan goroutine itu (vet: `testinggoroutine`). Di dalam subtest, `Fatal` hanya menghentikan subtest tersebut, bukan seluruh test.

</details>

### Apa fungsi `t.Helper()`?

<details><summary>Lihat jawaban</summary>

Menandai fungsi pemanggil sebagai helper, sehingga saat helper itu (atau helper yang dipanggilnya) melaporkan kegagalan, file:baris yang dicetak adalah lokasi **pemanggil helper**, bukan baris di dalam helper. Tanpa itu, semua kegagalan menunjuk ke satu baris yang sama di helper dan tidak berguna.

</details>

### Apa beda `t.Cleanup` dan `defer`?

<details><summary>Lihat jawaban</summary>

- `defer` berjalan saat **fungsi** tempat ia ditulis kembali. `t.Cleanup` berjalan saat **test** (termasuk semua subtest-nya, termasuk yang paralel) selesai.
- `t.Cleanup` bisa didaftarkan dari helper dan tetap berjalan di akhir test pemanggil.
- Keduanya LIFO.

Kasus penting: di test dengan subtest paralel, `defer` di parent berjalan **sebelum** subtest paralel mulai, karena subtest paralel baru dilanjutkan setelah fungsi parent kembali. Resource yang ditutup dengan `defer` sudah tertutup saat dipakai.

</details>

### Bagaimana cara kerja `t.Parallel()` pada subtest?

<details><summary>Lihat jawaban</summary>

Subtest yang memanggil `t.Parallel()` dijeda dan `t.Run` di parent langsung kembali. Setelah fungsi parent selesai, semua subtest paralel di parent itu dilanjutkan bersamaan (dibatasi `-parallel`, default `GOMAXPROCS`). Parent baru selesai, dan Cleanup-nya baru jalan, setelah semua subtest selesai.

Konsekuensi: `defer` di parent terlalu cepat; `t.Run` untuk subtest paralel mengembalikan `true` karena subtest belum jalan; state bersama harus aman terhadap race; `t.Setenv`/`t.Chdir` panic jika dipakai bersama `t.Parallel`.

</details>

### Kenapa dulu ada `tt := tt` di table test, dan apakah masih perlu?

<details><summary>Lihat jawaban</summary>

Sebelum Go 1.22, variabel loop `for _, tt := range tests` adalah **satu variabel** yang di-update setiap iterasi. Closure subtest paralel yang menangkap `tt` baru berjalan setelah loop selesai, sehingga semuanya melihat kasus terakhir. `tt := tt` membuat salinan per iterasi.

Sejak Go 1.22 (ditentukan oleh baris `go` di `go.mod` modul tersebut), setiap iterasi punya variabel baru, jadi baris itu tidak perlu. `go fix` di Go 1.26 (analyzer `forvar`) menghapusnya otomatis.

</details>

### Apa yang salah dengan `reflect.DeepEqual` di test?

<details><summary>Lihat jawaban</summary>

Ia membandingkan struktur, bukan makna:

- Slice/map `nil` ≠ kosong.
- `time.Time` dengan zona berbeda atau dengan monotonic clock ≠ walaupun instant sama (gunakan `Equal`).
- `NaN` ≠ dirinya sendiri.
- Tipe berbeda selalu ≠ (`int32(1)` vs `int64(1)`).
- Field privat (cache, mutex, pointer internal) ikut dibandingkan.
- Pesan gagalnya hanya `false`, tanpa diff.

Alternatif: pembanding eksplisit, `slices.Equal`/`maps.Equal`, `time.Time.Equal`, `errors.Is`, atau `go-cmp` dengan opsi yang tepat.

</details>

### Apa beda test di `package foo` dan `package foo_test`?

<details><summary>Lihat jawaban</summary>

`package foo` (white-box) bisa mengakses identifier privat. `package foo_test` (black-box) dikompilasi sebagai package terpisah di folder yang sama dan hanya bisa memakai API publik. Black-box test lebih tahan refactor, mendokumentasikan pemakaian, dan bisa memecah import cycle. Jika butuh sedikit akses internal, pakai `export_test.go` (white-box, hanya ikut saat test) yang mengekspor alias untuk dipakai test black-box.

</details>

### Untuk apa folder `testdata/`?

<details><summary>Lihat jawaban</summary>

Menyimpan fixture test: file input, golden file, corpus fuzz. Go tool mengabaikan folder bernama `testdata` saat mencari package, jadi isinya tidak ikut di-build. `go test` berjalan dengan working directory = folder package, sehingga path relatif `testdata/x.json` selalu benar.

</details>

### Bagaimana kamu memburu flaky test?

<details><summary>Lihat jawaban</summary>

1. Reproduksi: `go test -run '^TestX$' -count=200 -race`. Tambahkan `-cpu 1,4` untuk variasi scheduling.
2. Cek ketergantungan urutan: `-shuffle=on`, catat seed, ulangi dengan seed yang sama.
3. Cari penyebab umum: `time.Sleep` sebagai sinkronisasi, state global, port/file tetap, goroutine yang bocor dari test sebelumnya, urutan iterasi map, waktu nyata (tengah malam, zona waktu).
4. Perbaiki akar masalahnya (sinkronisasi eksplisit, `t.TempDir`, `t.Cleanup` yang menunggu goroutine, fake clock/`synctest`), bukan menambah sleep atau retry.

</details>

---

## Tebak Output

### Soal 1

```go
func TestUrutan(t *testing.T) {
	t.Cleanup(func() { fmt.Println("parent cleanup") })
	defer fmt.Println("parent defer")
	t.Run("a", func(t *testing.T) {
		t.Cleanup(func() { fmt.Println("a cleanup") })
		fmt.Println("a body")
	})
	fmt.Println("parent body end")
}
```

<details><summary>Lihat jawaban</summary>

```
a body
a cleanup
parent body end
parent defer
parent cleanup
```

Subtest serial selesai penuh (termasuk Cleanup-nya) sebelum `t.Run` kembali. `defer` parent berjalan saat fungsi parent kembali, lalu Cleanup parent setelahnya.

</details>

### Soal 2

```go
func TestDeferJebakan(t *testing.T) {
	db := "TERBUKA"
	defer func() { db = "TERTUTUP"; fmt.Println("defer: db ditutup") }()
	for _, n := range []string{"a", "b"} {
		t.Run(n, func(t *testing.T) {
			t.Parallel()
			fmt.Println("subtest", n, "melihat db", db)
		})
	}
}
```

<details><summary>Lihat jawaban</summary>

```
defer: db ditutup
subtest a melihat db TERTUTUP
subtest b melihat db TERTUTUP
```

(Urutan `a` dan `b` bisa tertukar.) Subtest paralel baru jalan setelah fungsi parent kembali, dan `defer` sudah dieksekusi. Ganti `defer` dengan `t.Cleanup`.

</details>

### Soal 3

```go
func TestRunReturn(t *testing.T) {
	ok1 := t.Run("serial", func(t *testing.T) { t.Error("gagal") })
	ok2 := t.Run("paralel", func(t *testing.T) { t.Parallel(); t.Error("gagal") })
	fmt.Println(ok1, ok2)
}
```

<details><summary>Lihat jawaban</summary>

`false true`

Subtest paralel dijeda saat memanggil `t.Parallel()`, jadi `t.Run` kembali sebelum `t.Error` sempat dipanggil, dan melaporkan `true`. Kedua subtest tetap tercatat FAIL di akhir. Jangan memakai nilai kembali `t.Run` untuk subtest paralel.

</details>

### Soal 4

```go
func TestErr(t *testing.T) {
	t.Error("satu")
	t.Error("dua")
	t.Fatal("tiga")
	t.Error("empat")
}
```

<details><summary>Lihat jawaban</summary>

Tercetak `satu`, `dua`, `tiga`, lalu `--- FAIL: TestErr`. `"empat"` tidak pernah tercetak karena `Fatal` menghentikan goroutine test.

</details>

### Soal 5

```go
var a []int
b := []int{}
t1 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
t2 := t1.In(time.FixedZone("WIB", 7*3600))
fmt.Println(reflect.DeepEqual(a, b), slices.Equal(a, b))
fmt.Println(t1 == t2, reflect.DeepEqual(t1, t2), t1.Equal(t2))
```

<details><summary>Lihat jawaban</summary>

```
false true
false false true
```

`slices.Equal` membandingkan panjang dan elemen, jadi nil dan kosong sama. `time.Time` dengan lokasi berbeda tidak `==` dan tidak `DeepEqual`, walaupun instant-nya sama.

</details>

### Soal 6

Di bawah `TestX`, subtest dibuat berurutan dengan nama `"a b"`, `"x"`, `"x"`, `""`. Apa nama lengkapnya?

<details><summary>Lihat jawaban</summary>

```
TestX/a_b
TestX/x
TestX/x#01
TestX/#00
```

Spasi jadi `_`, duplikat diberi nomor, nama kosong jadi `#00`.

</details>

---

## Live Coding

### Tulis table-driven test untuk `ParseDuration(s string) (time.Duration, error)` versi sederhana (`"10s"`, `"5m"`, `"2h"`).

<details><summary>Lihat jawaban</summary>

```go
func TestParseDuration(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    time.Duration
		wantErr bool
	}{
		{"detik", "10s", 10 * time.Second, false},
		{"menit", "5m", 5 * time.Minute, false},
		{"jam", "2h", 2 * time.Hour, false},
		{"nol", "0s", 0, false},
		{"kosong", "", 0, true},
		{"tanpa satuan", "10", 0, true},
		{"satuan asing", "10x", 0, true},
		{"negatif", "-5s", 0, true},
		{"overflow", "99999999999999h", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseDuration(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseDuration(%q) err = %v, wantErr %v", tt.in, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("ParseDuration(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
```

Yang dicari interviewer: kasus error dan batas (kosong, tanpa satuan, overflow), nama subtest yang jelas, pesan error lengkap, dan `Fatalf` pada error tak terduga sebelum memeriksa nilai. Bonus: sebutkan bahwa parser seperti ini kandidat bagus untuk fuzzing (topik 02).

</details>

### Tulis helper `newTestServer(t, handler)` yang aman dipakai di subtest paralel.

<details><summary>Lihat jawaban</summary>

```go
func newTestServer(t testing.TB, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func TestAPI(t *testing.T) {
	srv := newTestServer(t, NewRouter())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resp, err := srv.Client().Get(srv.URL + tt.path)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tt.wantStatus {
				t.Errorf("GET %s = %d, want %d", tt.path, resp.StatusCode, tt.wantStatus)
			}
		})
	}
}
```

Kunci: `t.Cleanup(srv.Close)`, bukan `defer srv.Close()` di `TestAPI`. Dengan `defer`, server tertutup sebelum subtest paralel berjalan. `httptest.NewServer` memakai port acak di 127.0.0.1, jadi aman untuk paralel.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Kasus yang tepat, bukan kasus yang banyak.** Sebutkan kategori: zero value, batas, error path, Unicode, regression. Lebih meyakinkan daripada 30 baris happy path.
- **Pesan gagal yang bisa dibaca tanpa membuka kode.** Format `F(input) = got, want want` menunjukkan kamu pernah men-debug CI jam 2 pagi.
- **Kesadaran soal flakiness.** Menyebut `-race`, `-count`, `-shuffle`, dan bahaya `time.Sleep` di test adalah sinyal senior.

**Red flag yang harus dihindari:**

- Test tanpa pesan (`t.Fail()` saja) atau dengan pesan `"failed"`.
- `t.Fatal` dari goroutine selain goroutine test.
- `defer` untuk menutup resource di test dengan subtest paralel.
- Menyalin output fungsi menjadi `want` tanpa memeriksanya (golden file tanpa review).
- Mengandalkan `reflect.DeepEqual` untuk struct berisi `time.Time`.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari kontrak fungsi: "Input apa yang valid, apa yang tidak, apa batasnya?"
2. Turunkan kasus dari kontrak itu, beri nama per kasus.
3. Sebutkan bagaimana kamu memastikan tabelnya tajam: "Kalau `<` diganti `<=`, kasus mana yang gagal?"
4. Tutup dengan cara menjalankannya: `-run` untuk satu kasus, `-race` di CI.

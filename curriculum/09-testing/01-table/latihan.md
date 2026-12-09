# Latihan: Table-Driven Test & Subtest Paralel

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/09-testing/01-table/`.

**Yang berbeda di topik ini:** sebagian soal memintamu menulis **test**, bukan kode produksi. Supaya tetap bisa dicek otomatis:

- Soal "tulis tabel" (`TabelAbs`, `TabelSlug`) memintamu mengembalikan tabel kasus uji. Test memeriksa bahwa setiap `Want` benar, lalu menjalankan tabelmu terhadap **implementasi buggy (mutan)** di `pendukung.go`. Setiap mutan harus gagal di minimal satu kasus. Baca `pendukung.go`: tujuannya bukan menebak, tapi berlatih memilih kasus batas.
- Soal "tulis helper" (`SamaDengan`, `TanpaError`, `MulaiWorker`) diuji dengan `testing.TB` palsu yang merekam panggilan `Helper`, `Errorf`, `Fatalf`, `Cleanup`, dan `Context`. Helper-mu hanya boleh memakai method tersebut.

File `pendukung.go` berisi `Abs`, `Slugify`, varian-varian buggy-nya, dan tipe `Worker`. Kamu tidak perlu mengubahnya.

---

## Pemanasan 1 — TabelAbs ⭐

**Test:** `TestPemanasan01TabelAbs`

Kembalikan tabel `[]KasusAbs` untuk menguji `Abs`. Syaratnya:

- Setiap `Want` harus sama dengan `Abs(Input)`.
- Setiap fungsi di `VarianAbs` (`lupa-negatif`, `selalu-negasi`, `batas-minus-satu`, `hanya-angka-kecil`) harus menghasilkan nilai berbeda dari `Want` di minimal satu kasus.

```go
func TabelAbs() []KasusAbs {
	return []KasusAbs{
		{"positif", 5, 5},
		// ... kasus apa lagi yang dibutuhkan?
	}
}
```

Dengan satu kasus `{"positif", 5, 5}` saja, mutan `lupa-negatif` lolos (ia mengembalikan 5 juga).

<details><summary>Petunjuk</summary>

Lihat bagian "Mengukur ketajaman tabel" di materi. Butuh: satu positif, satu negatif biasa, **tepat** `-1` (batas), dan satu negatif besar (di bawah -1000). Nol juga kasus batas yang baik.

</details>

---

## Pemanasan 2 — SamaDengan & TanpaError ⭐

**Test:** `TestPemanasan02Helper`

Tulis dua test helper:

- `SamaDengan[T comparable](t testing.TB, got, want T)`: jika berbeda, panggil `t.Errorf` (test tetap lanjut) dengan pesan yang memuat `got` dan `want`.
- `TanpaError(t testing.TB, err error)`: jika `err != nil`, panggil `t.Fatalf` dengan pesan yang memuat error-nya.

Keduanya wajib memanggil `t.Helper()`.

```go
SamaDengan(t, Diskon(100, 10), 90)  // lulus
SamaDengan(t, 41, 42)               // Errorf: "got 41, want 42"
TanpaError(t, os.Remove("x"))       // Fatalf jika error
```

<details><summary>Petunjuk</summary>

`t.Helper()` di baris pertama, lalu satu `if`. Kenapa `SamaDengan` memakai `Errorf` sedangkan `TanpaError` memakai `Fatalf`? Lihat "t.Error vs t.Fatal" di bagian Dasar.

</details>

---

## Soal 1 — TabelSlug ⭐⭐

**Test:** `TestSoal01TabelSlug`

Kembalikan tabel `[]KasusSlug` untuk `Slugify` (lihat aturannya di `pendukung.go`):

```go
Slugify("Halo, Dunia!") == "halo-dunia"
Slugify("  Go 1.26  ")  == "go-1-26"
Slugify("Café")         == "caf"
```

Syarat:

- `Nama` tidak kosong, tanpa spasi, dan unik (test memakainya sebagai nama subtest).
- `Want` harus sama dengan `Slugify(Input)`. Test menjalankan tabelmu dengan `t.Run` + `t.Parallel` terhadap `Slugify` yang benar.
- Setiap mutan di `VarianSlug` harus tertangkap: `tanpa-lowercase`, `dash-ganda`, `tanpa-trim`, `angka-hilang`, `unicode-lolos`.

Coba buat tabel sekecil mungkin. Satu kasus yang dipilih dengan cerdas bisa membunuh beberapa mutan sekaligus.

<details><summary>Petunjuk</summary>

- Huruf besar → menangkap `tanpa-lowercase`.
- Dua karakter pemisah berurutan (`", "`) → `dash-ganda`.
- Spasi di awal/akhir → `tanpa-trim`.
- Angka → `angka-hilang`.
- Huruf seperti `é` → `unicode-lolos`.

Kalau ragu nilai `Want`-nya, jalankan `Slugify` dulu, lalu periksa apakah hasilnya masuk akal menurut aturan. (Di dunia nyata, jangan menyalin output fungsi menjadi `want` tanpa berpikir: itu hanya membekukan bug.)

</details>

---

## Soal 2 — SamaConfig ⭐⭐

**Test:** `TestSoal02SamaConfig`

Tulis pembanding `SamaConfig(a, b Config) bool` yang menganggap dua `Config` sama **secara makna**:

| Field | Aturan |
|---|---|
| `Nama`, `Port`, `Timeout` | sama persis |
| `Tags []string` | isi dan urutan sama; `nil` == `[]string{}` |
| `Labels map[string]string` | isi sama; `nil` == map kosong |
| `DibuatPada time.Time` | instant sama (`Equal`), walau zona berbeda atau ada monotonic clock |

```go
a := Config{Nama: "api", DibuatPada: t0}
b := Config{Nama: "api", Tags: []string{}, DibuatPada: t0.In(wib)}
reflect.DeepEqual(a, b) // false
SamaConfig(a, b)        // true
```

Test juga memeriksa simetri: `SamaConfig(a, b) == SamaConfig(b, a)`.

<details><summary>Petunjuk</summary>

Bandingkan `len` dulu untuk `Tags` dan `Labels`: `len` dari nil dan kosong sama-sama 0. Lalu loop. Untuk map, pakai comma-ok (`v, ok := b.Labels[k]`) supaya key yang hilang tidak tertukar dengan nilai `""`. `slices.Equal` dan `maps.Equal` juga sudah memperlakukan nil dan kosong sebagai sama, jadi boleh dipakai.

</details>

---

## Soal 3 — MulaiWorker ⭐⭐

**Test:** `TestSoal03MulaiWorker`

Tulis helper `MulaiWorker(t testing.TB, w *Worker)` yang:

1. Memanggil `t.Helper()`.
2. Menjalankan `w.Run(t.Context())` di goroutine baru.
3. Mendaftarkan `t.Cleanup` yang **menunggu** `Run` selesai, lalu memanggil `t.Errorf` jika `Run` mengembalikan error.

Test memalsukan siklus hidup package testing: context dibatalkan, lalu fungsi Cleanup dijalankan. Setelah Cleanup kembali, `w.Running()` harus `false`.

```go
func TestSesuatu(t *testing.T) {
	w := &Worker{}
	MulaiWorker(t, w)
	// ... pakai w ...
} // ctx dibatalkan → Run berhenti → Cleanup menunggu → selesai, tanpa goroutine bocor
```

<details><summary>Petunjuk</summary>

Pola di materi bagian 6: channel `done := make(chan error, 1)`, goroutine `done <- w.Run(t.Context())`, Cleanup `if err := <-done; err != nil { t.Errorf(...) }`. Kenapa buffer 1? Supaya goroutine tidak macet jika tidak ada yang membaca.

</details>

---

## Soal 4 — NamaSubtest ⭐⭐

**Test:** `TestSoal04NamaSubtest`

Tiru cara `t.Run` menamai subtest. Untuk daftar nama yang dipanggil berurutan di bawah parent yang sama, kembalikan nama akhirnya (tanpa prefix parent):

```go
NamaSubtest([]string{"a b", "x", "x", ""})
// ["a_b", "x", "x#01", "#00"]

NamaSubtest([]string{"tab\there", "nul\x00", "a/b"})
// ["tab_here", `nul\x00`, "a/b"]
```

Test mengambil jawaban dari `t.Run` sungguhan dan membandingkannya dengan hasilmu.

<details><summary>Petunjuk</summary>

- Per rune: `unicode.IsSpace(r)` → `_`; `!strconv.IsPrint(r)` → `strconv.QuoteRune(r)` tanpa kutip di kedua ujung; selain itu tulis apa adanya.
- Simpan `map[string]int` hitungan per nama hasil tulis ulang. Kemunculan pertama dari nama tidak kosong dipakai apa adanya; selain itu tambahkan `fmt.Sprintf("#%02d", n)`.

</details>

---

## Soal 5 — CocokRun ⭐⭐⭐

**Test:** `TestSoal05CocokRun`

Tiru keputusan `go test -run pola`: apakah test dengan nama lengkap `nama` akan dijalankan?

```go
CocokRun("Slug", "TestSlugify/kosong")        // true  (tanpa anchor)
CocokRun("^TestSlug$", "TestSlugify")         // false
CocokRun("TestSlug/kosong", "TestSlug")       // true  (parent tetap jalan)
CocokRun("TestSlug/kosong", "TestSlug/spasi") // false
CocokRun("TestA/x|TestB/y", "TestB/x")        // false
CocokRun("Test(A|B)/x", "TestB/x")            // true  (| di dalam kurung)
CocokRun("TestSlug/dua kata", "TestSlug/dua_kata") // true
CocokRun("Test(", "Test(")                    // false (regexp tidak valid)
```

Aturan lengkapnya ada di doc comment `CocokRun`. Ini versi kecil dari `splitRegexp` dan `simpleMatch.matches` di `$(go env GOROOT)/src/testing/match.go`.

<details><summary>Petunjuk</summary>

1. Pecah pola dengan satu kali scan karakter: hitung kedalaman `[` `]` (bracket) dan `(` `)` (paren, hanya jika tidak di dalam bracket), loncati karakter setelah `\`. Saat bertemu `/` atau `|` di kedalaman nol, potong elemen. `|` juga menutup satu alternatif.
2. Ganti spasi di setiap elemen dengan `_`, dan validasi dengan `regexp.Compile`.
3. Untuk setiap alternatif, cocokkan level nama `i` dengan elemen `i` selama keduanya ada.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Jalankan `go test -run 'TestSoal01TabelSlug/' -v ./curriculum/09-testing/01-table/` dan perhatikan `=== PAUSE` / `=== CONT`. Hapus `t.Parallel()` di salinan test-mu dan bandingkan urutannya.
2. Tambahkan mutan keenam di salinan `pendukung.go`, misalnya slug yang hanya membuang `-` di awal tapi tidak di akhir. Apakah tabelmu masih membunuhnya tanpa kasus baru?
3. Ubah `SamaConfig` agar mengembalikan **daftar perbedaan** (`[]string`) alih-alih `bool`, seperti `cmp.Diff` versi mini.

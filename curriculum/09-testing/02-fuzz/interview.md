# Interview: Fuzzing

Fuzzing jarang ditanyakan sebagai topik tersendiri, tapi sering muncul di interview untuk posisi yang menyentuh parser, protokol, keamanan, atau library. Pertanyaan favoritnya: "Bagaimana kamu memastikan parser ini aman untuk input dari internet?" Jawaban yang menyebut fuzzing dengan properti yang tepat langsung membedakanmu. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa itu fuzzing dan apa bedanya dengan table-driven test?

<details><summary>Lihat jawaban</summary>

Fuzzing menguji kode dengan input yang dibangkitkan dan dimutasi otomatis, dipandu coverage, untuk mencari input yang membuat test gagal atau panic. Table test memeriksa kasus yang kamu tulis dengan hasil yang kamu tentukan. Fuzzing menjelajah kasus yang tidak terpikir, tapi karena tidak ada `want`, pengecekannya harus berupa properti.

Keduanya saling melengkapi: table test untuk perilaku spesifik yang diketahui, fuzzing untuk ketahanan terhadap ruang input yang luas.

</details>

### Bagaimana fuzzing di Go bekerja di balik layar?

<details><summary>Lihat jawaban</summary>

`go test -fuzz` membangun package dengan instrumentasi coverage, menjalankan seed corpus sebagai baseline, lalu beberapa proses worker memutasi input dari corpus dan menjalankan fuzz function. Input yang membuka coverage baru disimpan ke generated corpus (`$GOCACHE/fuzz`) dan menjadi bahan mutasi berikutnya. Input yang gagal diminimisasi lalu ditulis ke `testdata/fuzz/FuzzXxx/`, sehingga ikut dijalankan di setiap `go test` biasa.

</details>

### Apa yang terjadi pada fuzz target saat menjalankan `go test` tanpa `-fuzz`?

<details><summary>Lihat jawaban</summary>

Hanya seed corpus yang dijalankan: nilai dari `f.Add` dan file di `testdata/fuzz/FuzzXxx/`. Setiap seed menjadi subtest (`FuzzX/seed#0`, `FuzzX/<nama file>`). Tidak ada mutasi, jadi cepat dan deterministik, cocok untuk CI.

</details>

### Sebutkan jenis-jenis properti untuk fuzz test, dengan contoh.

<details><summary>Lihat jawaban</summary>

- **Roundtrip**: `Decode(Encode(x)) == x` (serializer, compression).
- **Invariant**: hasil selalu memenuhi syarat (sort terurut dan permutasi, slug hanya `[a-z0-9-]`).
- **Differential**: dua implementasi harus setuju (parser cepat vs `strconv`, versi lama vs refactor).
- **Idempoten**: `f(f(x)) == f(x)` (normalisasi, sanitasi).
- **Tidak panic / tidak hang**: untuk parser input tak terpercaya.

Jawaban kuat menyebut bahwa properti sebaiknya digabung, karena satu properti saja sering lemah (contoh: codec yang menghasilkan huruf besar lolos roundtrip tapi melanggar invariant alfabet).

</details>

### Kenapa `Format(Parse(s)) == s` sering bukan properti yang benar?

<details><summary>Lihat jawaban</summary>

Satu nilai bisa punya banyak representasi teks: spasi berbeda, urutan key, leading zero (`"007"`), escape opsional, atau varint tidak minimal (`binary.Uvarint([]byte{0x80, 0x00})` mengembalikan `0 2`, sama dengan `{0x00}`). Properti yang benar adalah bentuk kanonik: jika `Parse(s)` sukses dengan `x`, maka `Parse(Format(x)) == x`.

</details>

### Tipe apa saja yang bisa jadi argumen fuzz? Bagaimana mem-fuzz struct?

<details><summary>Lihat jawaban</summary>

`[]byte`, `string`, `bool`, `byte`, `rune`, `float32`, `float64`, `int`, `int8`–`int64`, `uint`, `uint8`–`uint64`. Untuk struct atau urutan operasi: bangun dari beberapa argumen primitif, atau baca `[]byte` sebagai stream (byte pertama = jumlah operasi, byte berikutnya = jenis operasi, dst.). Bisa juga decode `[]byte` sebagai JSON/biner, tapi itu membuat banyak input terbuang karena tidak valid.

</details>

### Apa syarat fuzz function yang baik?

<details><summary>Lihat jawaban</summary>

Cepat, deterministik, dan tanpa state bersama. Tidak menyimpan atau mengubah slice input (memorinya dipakai ulang fuzzer). Tidak bergantung pada waktu nyata, jaringan, atau urutan iterasi map. Hanya memakai method `*testing.T` di dalam `f.Fuzz`, bukan `*testing.F`. Crash yang tidak bisa direproduksi tidak berguna.

</details>

### Apa yang harus dilakukan setelah fuzzer menemukan crash?

<details><summary>Lihat jawaban</summary>

1. Reproduksi dengan `go test -run=FuzzX/<hash>` (perintahnya dicetak di output).
2. Pahami input minimalnya, debug, perbaiki akar masalahnya.
3. Commit file di `testdata/fuzz/FuzzX/` bersama perbaikannya. File itu menjadi test regresi permanen.
4. Lanjutkan fuzzing, karena bug pertama sering menutupi bug berikutnya.

</details>

### Kode apa yang paling layak di-fuzz?

<details><summary>Lihat jawaban</summary>

Kode yang menerima input dari luar batas kepercayaan dan punya banyak cabang: parser format (JSON kustom, CSV, protokol biner, header HTTP), decoder, validator, sanitizer HTML, template engine, dan pasangan encode/decode. Juga implementasi yang punya pembanding (optimasi vs versi naif). Kurang cocok untuk kode yang bergantung pada I/O nyata atau logika bisnis tanpa properti yang jelas.

</details>

### Bagaimana menulis decoder biner yang aman terhadap input jahat?

<details><summary>Lihat jawaban</summary>

- Validasi setiap angka dari input **sebelum** dipakai untuk alokasi atau slicing: panjang ≤ batas maksimum dan ≤ sisa byte.
- Periksa hasil `binary.Uvarint` (`k == 0` terpotong, `k < 0` overflow).
- Bandingkan di tipe yang tidak overflow (`uint64`), jangan konversi ke `int` dulu.
- Tetapkan batas global (jumlah record, kedalaman nesting, total ukuran).
- Fuzz dengan properti "tidak panic" dan seed yang berisi panjang raksasa.

Tanpa ini, satu paket kecil yang mengklaim panjang 2^62 bisa membuat server panic atau kehabisan memori (denial of service).

</details>

---

## Tebak Output

### Soal 1

```go
func FuzzX(f *testing.F) {
	f.Add("a")
	f.Add("b")
	f.Fuzz(func(t *testing.T, s string) {})
}
```

Apa nama subtest yang muncul di `go test -v` (tanpa `-fuzz`, tanpa folder `testdata`)?

<details><summary>Lihat jawaban</summary>

```
--- PASS: FuzzX (0.00s)
    --- PASS: FuzzX/seed#0 (0.00s)
    --- PASS: FuzzX/seed#1 (0.00s)
```

Seed dari `f.Add` diberi nama `seed#N`. Seed dari file memakai nama file-nya.

</details>

### Soal 2

```go
func FuzzSalahTipe(f *testing.F) {
	f.Add(42)
	f.Fuzz(func(t *testing.T, s string) {})
}
```

<details><summary>Lihat jawaban</summary>

Build gagal saat `go test`, karena `go test` menjalankan sebagian analyzer vet:

```
./m_test.go:4:8: mismatched type in call to (*testing.F).Add: int, fuzz target expects string
```

Tipe di `f.Add` harus persis sama (bukan sekadar bisa dikonversi) dengan parameter fuzz function.

</details>

### Soal 3

Package punya `FuzzParseUint8` dan `FuzzReverse`. Apa yang terjadi dengan `go test -fuzz Fuzz -fuzztime 1s .`?

<details><summary>Lihat jawaban</summary>

```
testing: will not fuzz, -fuzz matches more than one fuzz test: [FuzzParseUint8 FuzzReverse]
FAIL
```

`-fuzz` harus cocok dengan tepat satu target. Pakai `-fuzz '^FuzzReverse$'`.

</details>

### Soal 4

```go
s := "\xc3"
r := []rune(s)
fmt.Println(r, len(string(r)), Reverse(Reverse(s)) == s)
```

(`Reverse` membalik `[]rune`.)

<details><summary>Lihat jawaban</summary>

`[65533] 3 false`

Byte `0xc3` sendirian bukan UTF-8 valid. Konversi ke `[]rune` menggantinya dengan `U+FFFD` (3 byte saat di-encode kembali), sehingga informasi asli hilang dan roundtrip gagal. Ini bug yang ditemukan fuzzer dalam kurang dari satu detik pada contoh di materi.

</details>

### Soal 5

```go
fmt.Println(binary.Uvarint([]byte{0x80}))
fmt.Println(binary.Uvarint([]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}))
```

<details><summary>Lihat jawaban</summary>

```
0 0
0 -11
```

`k == 0`: buffer terlalu pendek (byte terakhir masih punya bit lanjutan). `k < 0`: overflow, dan `-k` adalah jumlah byte yang dibaca. Decoder yang hanya mengecek `n` dan mengabaikan `k` akan salah membaca, atau panic jika memakai `b[1+k:]` dengan `k` negatif.

</details>

---

## Live Coding

### Tulis fuzz target untuk `func ParseQuery(s string) (map[string][]string, error)` buatanmu yang meniru `url.ParseQuery`.

<details><summary>Lihat jawaban</summary>

```go
func FuzzParseQuery(f *testing.F) {
	for _, s := range []string{"", "a=1", "a=1&a=2&b=", "x=%20y", "%zz", "a=1;b=2", "&&="} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got, err := ParseQuery(s)
		want, werr := url.ParseQuery(s)
		if (err != nil) != (werr != nil) {
			t.Fatalf("ParseQuery(%q) err=%v, url err=%v", s, err, werr)
		}
		if err != nil {
			return
		}
		if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
			t.Fatalf("ParseQuery(%q) = %v, url.ParseQuery = %v", s, got, want)
		}
	})
}
```

Yang dicari interviewer: differential terhadap stdlib (oracle gratis), seed yang memuat percent-encoding rusak, `;` (yang ditolak `url.ParseQuery` sejak Go 1.17), dan key berulang. Membandingkan error-ness, bukan pesan. Catatan kejujuran: `url.ParseQuery` mengembalikan hasil parsial bersama error, jadi nilai hanya dibandingkan saat tidak error.

</details>

### Fuzzer melaporkan `slice bounds out of range [50:4]` di decoder ini. Perbaiki.

```go
func decode(b []byte) []Record {
	var out []Record
	for len(b) > 0 {
		n, k := binary.Uvarint(b[1:])
		v := make([]byte, n)
		copy(v, b[1+k:])
		out = append(out, Record{b[0], v})
		b = b[1+k+int(n):]
	}
	return out
}
```

<details><summary>Lihat jawaban</summary>

```go
const maxValue = 1 << 16

func decode(b []byte) ([]Record, error) {
	var out []Record
	for len(b) > 0 {
		n, k := binary.Uvarint(b[1:])
		if k <= 0 {
			return nil, errors.New("panjang rusak")
		}
		rest := b[1+k:]
		if n > maxValue || n > uint64(len(rest)) {
			return nil, fmt.Errorf("panjang %d tidak valid", n)
		}
		out = append(out, Record{b[0], bytes.Clone(rest[:n])})
		b = rest[n:]
	}
	return out, nil
}
```

Tiga perbaikan: cek `k` (varint rusak/overflow), cek panjang terhadap batas dan sisa input **sebelum** alokasi, kembalikan error alih-alih diam-diam salah. Menambal hanya error yang dilaporkan (`n > len`) tanpa memikirkan `k < 0` dan `make` raksasa adalah jawaban yang kurang lengkap. Fuzzer akan menemukannya di run berikutnya.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Kemampuan merumuskan properti.** Sintaks `f.Fuzz` bisa dicari di dokumentasi. Memilih properti yang kuat dan benar adalah keterampilannya.
- **Pola pikir keamanan.** Setiap angka dari input adalah klaim yang harus divalidasi sebelum dipakai. Sebutkan DoS dari alokasi besar.
- **Alur kerja nyata.** Seed di repo, crash di-commit sebagai regresi, fuzzing panjang di job terpisah.

**Red flag yang harus dihindari:**

- "Fuzzing itu random testing." Kurang tepat: fuzzing Go dipandu coverage, bukan acak murni.
- Fuzz function yang memakai `time.Now()`, map order, atau state global.
- Properti yang terlalu lemah (hanya "tidak error") atau salah (`Format(Parse(s)) == s` untuk format yang tidak kanonik).
- Membandingkan pesan error di differential test.
- Menjalankan `-fuzz` tanpa batas di CI untuk setiap PR.

**Cara menjelaskan dengan meyakinkan:**

1. Identifikasi batas kepercayaan: "Fungsi ini menerima byte dari jaringan."
2. Tentukan properti: "Minimal tidak panic. Lalu roundtrip dengan encoder, dan differential dengan implementasi referensi jika ada."
3. Tentukan seed: "Contoh valid, kasus batas, dan input jahat yang sudah dikenal."
4. Tutup dengan proses: "Seed jalan di setiap CI, fuzzing panjang nightly, crash di-commit sebagai regresi."

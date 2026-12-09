# Fuzzing

Table test hanya menguji kasus yang **terpikir olehmu**. Bug yang paling mahal justru ada di kasus yang tidak terpikir: byte UTF-8 yang terpotong, angka dengan 20 digit, panjang field yang diklaim 2^62 byte oleh paket jahat. Fuzzing adalah cara menyuruh komputer mencari kasus-kasus itu untukmu, jutaan input per menit, dan sejak Go 1.18 alatnya sudah ada di `go test`.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menulis fuzz target `FuzzXxx` dengan seed corpus `f.Add`, dan menjalankannya dengan `go test -fuzz`.
- **(Dasar)** Membaca laporan crash, menemukan file di `testdata/fuzz/`, dan menjalankan ulang kasus itu.
- **(Dasar)** Menjelaskan kenapa fuzz test butuh **properti**, bukan "want" yang ditulis tangan.
- Merumuskan properti roundtrip, invariant, differential, dan "tidak boleh panic".
- Memahami cara kerja coverage-guided fuzzing, corpus, cache, dan minimisasi.
- Memilih kode yang layak di-fuzz (parser, decoder, validator) dan menulis decoder yang tahan input jahat.
- Mengetahui batasan fuzzing di Go: tipe argumen, determinisme, satu target per run.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: penguji yang tidak kenal lelah dan tidak sopan

Bayangkan kamu membuat form pendaftaran. Kamu mengujinya dengan nama "Budi", "Siti", dan string kosong. Lalu kamu menyewa penguji yang **tidak kenal lelah dan tidak sopan**: ia mengetik emoji, menempel 10.000 karakter, memasukkan byte acak, mengganti satu huruf dari input yang tadi berhasil. Setiap kali ada input yang membuat aplikasi menjelajah **jalur kode baru**, ia mencatatnya dan mengutak-atik input itu lebih lanjut.

Itulah fuzzer. Ia tidak tahu apa jawaban yang benar. Ia hanya tahu dua hal:

1. Input mana yang membuka jalur kode baru (dari instrumentasi coverage).
2. Apakah test **gagal** atau **panic** untuk input itu.

Karena fuzzer tidak tahu jawaban yang benar, **tugasmu menulis aturan yang selalu benar untuk input apa pun**. Aturan itu disebut **properti**.

### Fuzz target pertama

Fungsi yang akan diuji:

```go
func Reverse(s string) string {
	r := []rune(s)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return string(r)
}
```

Kita tidak bisa menulis `want` untuk input acak. Tapi kita tahu dua properti:

- Membalik dua kali harus kembali ke semula: `Reverse(Reverse(s)) == s`.
- Jika input UTF-8 valid, hasilnya juga UTF-8 valid.

```go
func FuzzReverse(f *testing.F) {
	f.Add("halo")   // seed corpus: contoh awal
	f.Add("héllo")
	f.Fuzz(func(t *testing.T, s string) {
		r := Reverse(s)
		if Reverse(r) != s {
			t.Errorf("Reverse(Reverse(%q)) = %q", s, Reverse(r))
		}
		if utf8.ValidString(s) && !utf8.ValidString(r) {
			t.Errorf("Reverse(%q) = %q bukan UTF-8 valid", s, r)
		}
	})
}
```

Aturan bentuknya:

- Nama diawali `Fuzz`, menerima `*testing.F`, ada di file `_test.go`.
- `f.Add(...)` menambah **seed**, yaitu input awal. Tipe argumennya harus sama dengan parameter fungsi fuzz.
- `f.Fuzz(func(t *testing.T, ...))` dipanggil **sekali**. Parameter setelah `t` adalah input yang akan diacak.

### Dua mode: `go test` biasa dan `go test -fuzz`

**Tanpa `-fuzz`**, fuzz target hanya menjalankan seed corpus, seperti table test biasa:

```
=== RUN   FuzzReverse/seed#1
--- PASS: FuzzReverse (0.00s)
    --- PASS: FuzzReverse/seed#0 (0.00s)
    --- PASS: FuzzReverse/seed#1 (0.00s)
PASS
```

Ini yang terjadi di CI dan saat kamu klik "Jalankan Test". Cepat dan deterministik.

**Dengan `-fuzz`**, mesin fuzzing mulai mengacak input:

```bash
go test -run '^$' -fuzz FuzzReverse -fuzztime 30s .
```

`-run '^$'` mencegah test biasa ikut jalan, dan `-fuzztime` membatasi durasi (tanpa itu, fuzzing berjalan sampai menemukan bug atau dihentikan dengan Ctrl+C). Output asli di Go 1.26:

```
fuzz: elapsed: 0s, gathering baseline coverage: 0/2 completed
fuzz: elapsed: 0s, gathering baseline coverage: 2/2 completed, now fuzzing with 10 workers
fuzz: minimizing 65-byte failing input file
fuzz: elapsed: 0s, minimizing
--- FAIL: FuzzReverse (0.01s)
    --- FAIL: FuzzReverse (0.00s)
        rev_test.go:14: Reverse(Reverse("\xc3")) = "�"

    Failing input written to testdata/fuzz/FuzzReverse/feea388fada3a73e
    To re-run:
    go test -run=FuzzReverse/feea388fada3a73e
FAIL
```

Dalam waktu kurang dari satu detik fuzzer menemukan bug: string `"\xc3"` (satu byte, awal karakter UTF-8 yang terpotong). `[]rune("\xc3")` mengubah byte rusak itu menjadi `U+FFFD` (�), sehingga informasi aslinya hilang dan roundtrip gagal.

Perhatikan juga baris **"minimizing 65-byte failing input"**: fuzzer awalnya menemukan input 65 byte, lalu mengecilkannya menjadi 1 byte supaya mudah dipahami.

### File crash adalah test regresi

Fuzzer menulis input gagal ke folder package:

```
testdata/fuzz/FuzzReverse/feea388fada3a73e
```

Isinya teks biasa:

```
go test fuzz v1
string("\xc3")
```

Mulai sekarang, setiap `go test` biasa **ikut menjalankan file ini** sebagai seed. Setelah bug diperbaiki, **commit file ini** ke git. Ia menjadi test regresi yang menjamin bug yang sama tidak kembali.

Cara memperbaikinya tergantung kontrak yang kamu pilih: tolak input tidak valid (`if !utf8.ValidString(s) { return s, errInvalid }`), atau dokumentasikan bahwa `Reverse` hanya untuk UTF-8 valid dan sesuaikan propertinya. Fuzzer memaksamu **memutuskan** kontrak untuk input aneh, bukan membiarkannya tidak terdefinisi.

### Properti yang paling sering dipakai

| Properti | Bentuk | Contoh |
|---|---|---|
| **Roundtrip** | `Decode(Encode(x)) == x` | JSON, base64, kompresi, serializer buatan sendiri |
| **Tidak panic** | panggil saja, tanpa cek hasil | parser apa pun yang menerima input dari luar |
| **Invariant** | hasil selalu memenuhi syarat | hasil sort terurut, slug hanya `[a-z0-9-]` |
| **Differential** | dua implementasi harus setuju | parser cepat buatanmu vs `strconv` |
| **Idempoten** | `f(f(x)) == f(x)` | normalisasi, sanitasi, format ulang |

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Fuzzing** | Menguji dengan input yang dibangkitkan dan dimutasi otomatis. |
| **Fuzz target** | Fungsi `FuzzXxx(f *testing.F)`. Disebut juga fuzz test. |
| **Fuzz function** | Fungsi yang dioper ke `f.Fuzz`, dijalankan untuk setiap input. |
| **Seed corpus** | Input awal dari `f.Add` dan file di `testdata/fuzz/FuzzXxx/`. Dijalankan di setiap `go test`. |
| **Generated corpus** | Input "menarik" hasil fuzzing, disimpan di cache (`$GOCACHE/fuzz`), tidak di repo. |
| **Mutasi** | Mengubah input sedikit: membalik bit, menyisipkan byte, mengganti angka, dsb. |
| **Coverage-guided** | Fuzzer memilih input yang membuka jalur kode baru untuk dimutasi lebih lanjut. |
| **Properti** | Aturan yang harus benar untuk semua input. |
| **Minimisasi** | Mengecilkan input gagal sampai sesederhana mungkin, tetap gagal. |
| **Oracle** | Sumber "jawaban benar". Di fuzzing, biasanya properti atau implementasi pembanding. |

### Cek pemahaman

**1.** Kamu menjalankan `go test ./...` di CI. Apakah fuzz target ikut mengacak input?

<details><summary>Jawaban</summary>

Tidak. Tanpa flag `-fuzz`, fuzz target hanya menjalankan seed corpus (`f.Add` dan file di `testdata/fuzz/FuzzXxx/`). Mengacak input hanya terjadi dengan `go test -fuzz=...`.

</details>

**2.** Kenapa fuzz function tidak bisa memakai pola `if got != tt.want` seperti table test?

<details><summary>Jawaban</summary>

Karena input dibangkitkan otomatis, tidak ada `want` yang ditulis tangan. Pengecekan harus berupa properti yang benar untuk input apa pun: roundtrip, invariant, perbandingan dengan implementasi lain, atau sekadar "tidak panic".

</details>

**3.** Fuzzer menulis `testdata/fuzz/FuzzParse/9bf8a2cda79b9604`. Apa yang sebaiknya kamu lakukan dengan file itu?

<details><summary>Jawaban</summary>

Jalankan ulang dengan `go test -run=FuzzParse/9bf8a2cda79b9604` untuk reproduksi dan debugging, perbaiki bug-nya, lalu **commit** file itu. Ia menjadi seed permanen yang mencegah regresi.

</details>

**4.** Sebutkan properti yang cocok untuk `func Slugify(s string) string`.

<details><summary>Jawaban</summary>

Invariant: hasil hanya berisi `[a-z0-9-]`, tidak diawali/diakhiri `-`, tidak ada `--`. Idempoten: `Slugify(Slugify(s)) == Slugify(s)`. Tidak panic untuk input apa pun.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Cara kerja coverage-guided fuzzing

Saat kamu menjalankan `go test -fuzz`, toolchain membangun ulang package dengan **instrumentasi coverage** (counter di setiap cabang kode). Lalu:

```
            ┌──────────────────────────────────────────────┐
            │                coordinator                   │
            │  corpus: seed + generated (input "menarik")  │
            └──────┬───────────────────────────▲───────────┘
                   │ kirim input + mutasi       │ laporkan: coverage baru? gagal?
      ┌────────────┼────────────┬───────────────┼──────┐
      ▼            ▼            ▼               │      │
  worker 1     worker 2     worker N  (proses terpisah, default GOMAXPROCS)
  mutasi → panggil fuzz function → baca counter coverage
```

1. **Baseline**: semua seed dijalankan untuk mencatat coverage awal (`gathering baseline coverage: 2/2 completed`).
2. **Loop**: worker mengambil input dari corpus, memutasinya (flip bit, sisip/hapus byte, ganti angka dengan nilai batas, gabung dua input), lalu menjalankan fuzz function.
3. Jika input membuka **counter coverage baru**, ia disimpan ke generated corpus (`new interesting: 17`) dan menjadi bahan mutasi berikutnya.
4. Jika fuzz function **gagal** (`t.Error`, `t.Fatal`, panic, atau proses mati), input diminimisasi lalu ditulis ke `testdata/fuzz/`.

Karena dipandu coverage, fuzzer bisa "menebak" format terstruktur sedikit demi sedikit. Contoh: parser yang punya `if s[0] == '{'` akan cepat menemukan input berawalan `{`, karena cabang baru itu memberi "hadiah" coverage.

Output progres yang perlu dipahami (asli, 15 detik pada soal Latihan):

```
fuzz: elapsed: 15s, execs: 5701360 (375434/sec), new interesting: 79 (total: 85)
```

`execs` adalah jumlah eksekusi, `new interesting` jumlah input baru yang menambah coverage pada sesi ini, `total` ukuran corpus (seed + generated). Jika `new interesting` berhenti naik dalam waktu lama, fuzzer sudah "jenuh" untuk kode itu.

---

## 2. Seed corpus, `testdata/fuzz`, dan cache

Ada tiga sumber input:

| Sumber | Lokasi | Ikut `go test` biasa? | Commit ke git? |
|---|---|---|---|
| `f.Add(...)` | kode test | ya | ya (bagian kode) |
| File seed | `testdata/fuzz/FuzzXxx/<nama>` | ya | **ya** |
| Generated corpus | `$(go env GOCACHE)/fuzz/<import path>/FuzzXxx/` | tidak | tidak |

Format file corpus (`go test fuzz v1`), satu baris per argumen, memakai sintaks literal Go:

```
go test fuzz v1
string("1=;0=;01=;00=;2=;=")
string("0")
string("0")
string("0")
```

Contoh di atas diambil dari cache asli saat mem-fuzz `FuzzSoal04KV` di Latihan (empat argumen string). Kamu boleh menulis file seed sendiri dengan nama bebas, misalnya `testdata/fuzz/FuzzSoal03ParseUint8/overflow-int64`. Nama deskriptif lebih berguna daripada hash.

`go clean -fuzzcache` menghapus generated corpus jika kamu ingin mulai dari nol.

### Seed yang baik

Seed menentukan titik awal. Fuzzer **bisa** menemukan `{"a":1}` dari string kosong, tapi butuh waktu. Berikan:

- Contoh valid yang representatif (termasuk yang panjang dan bersarang).
- Kasus batas yang sudah kamu tahu: kosong, satu byte, nilai maksimum.
- Input dari bug lama.
- Untuk format biner: contoh hasil `Encode` dari struktur nyata.

Seed adalah juga test yang jalan di setiap CI. Seed yang tajam (seperti tabel yang membunuh mutan di topik 01) memberi nilai bahkan tanpa `-fuzz`.

---

## 3. Merumuskan properti

Bagian tersulit fuzzing bukan sintaksnya, tapi menemukan properti yang **kuat** (menangkap banyak bug) dan **benar** (tidak gagal untuk kode yang benar).

### Roundtrip

```go
f.Fuzz(func(t *testing.T, k1, v1, k2, v2 string) {
	m := map[string]string{k1: v1, k2: v2}
	s := FormatKV(m)
	got, err := ParseKV(s)
	if err != nil || !maps.Equal(got, m) {
		t.Fatalf("map %q → %q → %q, err %v", m, s, got, err)
	}
})
```

Fuzz argumen tidak bisa berupa map atau struct, jadi kita **membangun** nilai terstruktur dari argumen primitif.

Roundtrip ada dua arah, dan keduanya berguna:

- **Dari nilai**: `Parse(Format(x)) == x`. Menguji bahwa encoder menghasilkan sesuatu yang bisa dibaca decoder (misalnya escaping lengkap).
- **Dari teks**: jika `Parse(s)` sukses dengan `x`, maka `Parse(Format(x)) == x`. Menguji decoder dengan input sembarang. Perhatikan bahwa **`Format(Parse(s)) == s` sering salah**, karena satu nilai bisa punya beberapa representasi teks (spasi, urutan key, leading zero, varint tidak minimal). Pakai bentuk kanonik.

### Differential

```go
f.Fuzz(func(t *testing.T, s string) {
	got, err := ParseUint8(s)
	want, werr := strconv.ParseUint(s, 10, 8)
	if (err != nil) != (werr != nil) {
		t.Fatalf("ParseUint8(%q) err=%v, strconv err=%v", s, err, werr)
	}
	if err == nil && uint64(got) != want {
		t.Fatalf("ParseUint8(%q) = %d, strconv = %d", s, got, want)
	}
})
```

Pola ini sangat kuat saat kamu menulis versi "cepat" dari fungsi yang sudah ada, atau saat migrasi (implementasi lama vs baru). Contoh nyata: parser naif yang menampung digit di `int` lalu baru mengecek `n > 255` di akhir. Output asli fuzzing dengan 4 seed (`"0"`, `"255"`, `"256"`, `"abc"`):

```
--- FAIL: FuzzParseUint8 (0.20s)
    --- FAIL: FuzzParseUint8 (0.00s)
        p_test.go:16: ParseUint8("9227000000000000000") err=<nil>, strconv err=strconv.ParseUint: parsing "9227000000000000000": value out of range

    Failing input written to testdata/fuzz/FuzzParseUint8/9bf8a2cda79b9604
```

0,2 detik. Angka itu melebihi `MaxInt64`, perkalian `n*10` overflow menjadi negatif, `n > 255` bernilai false, dan input diterima. Table test yang ditulis tangan jarang memuat angka 19 digit.

Bandingkan **error-ness** (`err != nil`), bukan pesan error. Pesan antar implementasi hampir selalu berbeda.

### Invariant

```go
out := Sort(slices.Clone(in))
if err := CekSort(in, out); err != nil { t.Fatal(err) }
```

Invariant tidak butuh implementasi pembanding. Untuk sort: terurut **dan** permutasi dari input. Hanya mengecek "terurut" itu lemah: `func Sort(x []int) []int { return nil }` lolos. Properti yang kuat biasanya gabungan beberapa syarat.

### Tidak panic

Properti paling murah, dan untuk kode yang menerima input dari jaringan sering yang paling penting:

```go
f.Fuzz(func(t *testing.T, b []byte) {
	DecodeTLV(b) // cukup tidak panic, tidak hang, tidak makan memori tak terbatas
})
```

---

## 4. Apa yang layak di-fuzz

Fuzzing paling bernilai untuk kode yang:

- **Menerima input dari luar batas kepercayaan**: request body, header, file upload, pesan antrian, protokol biner.
- **Punya banyak cabang** yang bergantung pada isi input: parser, decoder, lexer, validator, template.
- **Punya pasangan kebalikan**: encode/decode, marshal/unmarshal, compress/decompress.
- **Punya implementasi pembanding**: versi optimasi vs versi sederhana.

Kurang cocok untuk: kode yang bergantung pada jaringan/database (lambat, tidak deterministik), kode yang hampir tidak bercabang, dan logika bisnis yang hasil benarnya tidak bisa dirumuskan sebagai properti.

### Contoh nyata: decoder TLV yang tahan input jahat

Format type-length-value dipakai di banyak protokol. Decoder naif:

```go
func decodeNaif(b []byte) []Record {
	var out []Record
	for len(b) > 0 {
		n, k := binary.Uvarint(b[1:])
		v := make([]byte, n)    // (1) klaim panjang 2^62 → panic / OOM
		copy(v, b[1+k:])        // (2) k <= 0 (varint rusak) → index salah
		out = append(out, Record{b[0], v})
		b = b[1+k+int(n):]      // (3) n > sisa → panic slice bounds out of range
	}
	return out
}
```

Dengan satu seed (`{1, 3, 'a', 'b', 'c'}`) dan properti "tidak panic" saja, fuzzer menemukan bug (3) dalam kurang dari satu detik: `panic: runtime error: slice bounds out of range [50:4]`, dengan input yang sudah diminimisasi menjadi `[]byte("0000")`. Setelah bug itu ditambal, run berikutnya langsung menemukan bug (2): `slice bounds out of range [-10:]` dari varint yang overflow (`k` negatif). Bug (1) paling baik ditutup dengan seed eksplisit (panjang 2^62), seperti yang dilakukan test Soal 5. Ketiganya adalah **denial-of-service** jika decoder ini menerima paket dari internet. Aturan decoder yang aman:

1. Validasi hasil `binary.Uvarint` (`k <= 0` berarti rusak atau overflow).
2. Validasi panjang terhadap **batas maksimum** dan **sisa input** sebelum alokasi apa pun.
3. Jangan percaya angka dari input untuk `make`.

Soal 5 Latihan memintamu menulis decoder ini, diuji oleh fuzz target.

---

## 5. Menjalankan fuzzing: flag dan alur kerja

```bash
go test -run '^$' -fuzz '^FuzzParseKV$' -fuzztime 60s ./internal/kv/
```

| Flag | Arti |
|---|---|
| `-fuzz regexp` | Target yang di-fuzz. Harus cocok dengan **tepat satu** fuzz target di **tepat satu** package. |
| `-fuzztime 30s` / `-fuzztime 100000x` | Batas durasi atau jumlah eksekusi. Default: selamanya. |
| `-fuzzminimizetime t` | Batas waktu setiap upaya minimisasi. Default 60s. |
| `-parallel n` | Jumlah worker saat fuzzing. Default `GOMAXPROCS`. |
| `-run '^$'` | Lewati test biasa supaya langsung fuzzing. |

Jika regexp cocok dengan lebih dari satu target (output asli):

```
testing: will not fuzz, -fuzz matches more than one fuzz test: [FuzzParseUint8 FuzzReverse]
```

### Alur kerja yang sehat

1. Tulis fuzz target dengan seed yang baik. Pastikan `go test` biasa lulus.
2. Jalankan `-fuzz` beberapa menit secara lokal sebelum merge kode parser baru.
3. Saat crash: jalankan ulang dengan `-run=FuzzX/<hash>`, debug, perbaiki, **commit file corpus-nya**.
4. Di CI: `go test ./...` sudah menjalankan semua seed. Untuk fuzzing berkelanjutan, jalankan job terpisah (misalnya nightly) dengan `-fuzztime` terbatas per target, atau pakai layanan seperti OSS-Fuzz untuk proyek open source.

---

## 6. Minimisasi

Input gagal pertama yang ditemukan fuzzer biasanya panjang dan berisik (65 byte di contoh Reverse). Fuzzer lalu mencoba **menghapus dan menyederhanakan** bagian input selama input itu masih gagal, sampai tidak bisa dikecilkan lagi.

Ide dasarnya (versi sederhana dari *delta debugging*):

```
input: "..x..x..y.."     gagal jika ada 'x' yang diikuti 'y'

hapus byte 0 → ".x..x..y.."  masih gagal → terima
hapus byte 0 → "x..x..y.."   masih gagal → terima
hapus byte 0 → "..x..y.."    masih gagal → terima
...
akhirnya     → "xy"          hapus byte mana pun → lolos → berhenti
```

Hasilnya **1-minimal**: menghapus satu byte mana pun membuat kegagalan hilang. Implementasi Go (`$(go env GOROOT)/src/internal/fuzz/minimize.go`) melakukan beberapa tahap untuk argumen `string` dan `[]byte`: memotong ekor, menghapus byte satu per satu, menghapus beberapa byte sekaligus, lalu mencoba mengganti setiap byte dengan karakter printable supaya lebih mudah dibaca. Argumen numerik dan `bool` tidak diminimisasi.

Minimisasi bisa lama. Pada percobaan decoder TLV di atas, bug (2) ditemukan dalam 0 detik, tapi tahap `minimizing` berjalan sekitar 60 detik (batas default `-fuzzminimizetime`) sebelum laporan muncul. Jika perlu, batasi dengan `-fuzzminimizetime 10s`. Soal 2 Latihan memintamu menulis minimizer greedy sendiri.

---

## 7. Input terstruktur dan fuzzing handler HTTP

### Membangun struktur dari `[]byte`

Karena argumen fuzz hanya tipe primitif, pola umum untuk input yang lebih kaya (daftar operasi, beberapa field) adalah **membaca `[]byte` seperti stream**:

```go
type pembaca struct{ b []byte }

func (r *pembaca) byte1() byte {
	if len(r.b) == 0 {
		return 0
	}
	v := r.b[0]
	r.b = r.b[1:]
	return v
}

func (r *pembaca) bytes(n int) []byte {
	n = min(n, len(r.b))
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func FuzzCache(f *testing.F) {
	f.Add([]byte{3, 'a', 'b', 'c', 5})
	f.Fuzz(func(t *testing.T, data []byte) {
		r := &pembaca{data}
		c := NewCache(4)
		ref := map[string]string{} // model sederhana sebagai pembanding
		for range int(r.byte1() % 32) {
			key := string(r.bytes(int(r.byte1() % 4)))
			switch r.byte1() % 3 {
			case 0: // set
				val := string(r.bytes(2))
				c.Set(key, val)
				ref[key] = val
			case 1: // get
				...
			case 2: // delete
				...
			}
		}
	})
}
```

Byte yang habis dibaca sebagai nol, jadi input sependek apa pun tetap valid. Mutasi kecil pada `data` menghasilkan urutan operasi yang sedikit berbeda, dan coverage-guidance membantu menemukan urutan yang memicu cabang langka (eviction, key kosong, set dua kali). Pola **model vs implementasi** ini adalah bentuk differential testing untuk struktur data stateful.

### Fuzzing handler HTTP tanpa jaringan

`httptest.NewRecorder` membuat handler bisa dipanggil langsung, cukup cepat untuk fuzzing:

```go
func FuzzCreateOrder(f *testing.F) {
	f.Add(`{"item":"kopi","qty":2}`)
	f.Add(`{"item":"","qty":0}`)
	f.Add(`not json`)
	f.Fuzz(func(t *testing.T, body string) {
		req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(body))
		rec := httptest.NewRecorder()
		CreateOrder(rec, req)
		switch rec.Code {
		case http.StatusCreated, http.StatusBadRequest, http.StatusUnprocessableEntity:
		default:
			t.Fatalf("body %q → status tak terduga %d", body, rec.Code)
		}
	})
}
```

Properti yang berguna untuk handler: **tidak ada 5xx untuk input klien** (input buruk harus 4xx, bukan panic atau 500), status selalu salah satu dari daftar yang didokumentasikan, dan response selalu JSON valid. Pada percobaan asli selama 10 detik, target ini berjalan sekitar 6.600 eksekusi/detik. Jauh lebih lambat dari fungsi murni (ratusan ribu/detik) karena ada alokasi request/recorder dan JSON, tapi masih cukup untuk menemukan panic di jalur validasi.

---

## 8. Batasan dan jebakan

### Tipe argumen terbatas

Hanya `[]byte`, `string`, `bool`, `byte`, `rune`, `float32`, `float64`, `int`, `int8`, `int16`, `int32`, `int64`, `uint`, `uint8`, `uint16`, `uint32`, `uint64`. Tidak ada struct, slice lain, atau map. Bangun nilai kompleks dari argumen primitif, atau decode dari `[]byte`.

Tipe `f.Add` harus persis sama dengan parameter. `go vet` (yang dijalankan otomatis oleh `go test`) menolaknya saat build:

```
./m_test.go:4:8: mismatched type in call to (*testing.F).Add: int, fuzz target expects string
```

### Fuzz function harus deterministik dan tanpa state bersama

Dari dokumentasi `testing.F.Fuzz`: fungsi harus cepat dan deterministik, tidak bergantung pada state bersama, dan **tidak boleh menyimpan atau mengubah** slice input. Konsekuensinya:

- Jangan iterasi map lalu membandingkan urutan, jangan pakai `time.Now()` atau random tanpa seed tetap. Crash yang tidak bisa direproduksi tidak berguna.
- Jangan menyimpan `b []byte` ke variabel global atau cache. Memori itu dipakai ulang oleh fuzzer untuk input berikutnya.
- Jika fungsi yang diuji memodifikasi input in-place, oper salinannya (`bytes.Clone(b)`).
- Di dalam `f.Fuzz`, pakai method `t`, bukan `f` (`f.Log`, `f.Error` dilarang; hanya `f.Failed` dan `f.Name` yang boleh).

### Satu package, satu target per run

`-fuzz` hanya untuk satu target di satu package di modul utama. Untuk mem-fuzz banyak target, jalankan berurutan (misalnya skrip loop di CI).

### Bukan pengganti table test

Fuzzing menemukan input yang melanggar properti, tapi tidak memeriksa nilai spesifik (`Diskon(10000, 50) == 5000`). Pakai keduanya: table test untuk perilaku yang diketahui, fuzzing untuk ruang input yang tidak diketahui.

### Panic di fuzz target saat `go test` biasa

Saat menjalankan seed corpus tanpa `-fuzz`, panic di fuzz function **menghentikan seluruh binary test** (`panic: ... [recovered, repanicked]`), sehingga test lain di package yang sama tidak sempat dilaporkan. Saat `-fuzz`, panic justru yang dicari: ia dilaporkan sebagai kegagalan dan inputnya disimpan. Test di Latihan membungkus pemanggilan dengan `recover` hanya supaya panic di satu soal tidak menyembunyikan hasil soal lain.

---

## 9. Checklist best practice

1. **Fuzz semua yang mem-parse input dari luar.** Mulai dari properti "tidak panic".
2. **Gabungkan properti**: roundtrip + invariant + differential jika ada pembanding.
3. **Seed yang representatif**, termasuk contoh valid yang kompleks dan bug lama.
4. **Commit file di `testdata/fuzz/`** setelah memperbaiki crash.
5. **Deterministik**: tanpa waktu nyata, tanpa map order, tanpa state global.
6. **Validasi panjang sebelum alokasi** di decoder. Tetapkan batas maksimum.
7. **Bandingkan error-ness, bukan pesan error** di differential test.
8. **`-run '^$' -fuzz '^FuzzX$' -fuzztime`** untuk sesi lokal; seed jalan otomatis di CI.

---

## Ringkasan

- Fuzz target `FuzzXxx(f *testing.F)`: `f.Add` untuk seed, `f.Fuzz(func(t *testing.T, args...))` sekali.
- `go test` biasa hanya menjalankan seed corpus. `go test -fuzz` mengacak input dengan panduan coverage, memakai banyak worker.
- Input gagal diminimisasi dan ditulis ke `testdata/fuzz/FuzzXxx/`, lalu menjadi seed permanen. Generated corpus ada di `$GOCACHE/fuzz`.
- Tanpa `want`, fuzz test butuh properti: roundtrip, invariant, differential, idempoten, tidak panic.
- Target terbaik: parser dan decoder untuk input tak terpercaya. Validasi panjang sebelum alokasi.
- Batasan: tipe argumen primitif saja, harus deterministik, jangan simpan/ubah input, satu target per run.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

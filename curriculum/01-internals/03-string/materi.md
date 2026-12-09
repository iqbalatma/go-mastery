# String, Byte & Rune: UTF-8 dari Dalam

Kamu sudah sering memakai `string` di handler, query, dan JSON. Tapi banyak bug production yang berasal dari asumsi keliru tentang string. Contohnya:

- `len(nama) > 50` menolak nama Jepang yang sebenarnya pendek
- `s[:100]` memotong emoji di tengah, lalu JSON jadi berisi karakter rusak
- cache yang menyimpan substring kecil dari body request 10 MB, sehingga memori tidak pernah turun
- loop `s += x` yang membuat endpoint export lambat secara kuadratik

Topik ini membongkar string sampai ke byte-nya: bagaimana Go merepresentasikannya, kenapa desainnya begitu, dan apa konsekuensinya untuk kode yang kamu tulis sehari-hari.

---

## 🌱 Dasar

Bagian ini membangun model mental yang dibutuhkan sebelum masuk ke cara kerja di dalam. Semua contoh bisa langsung kamu jalankan, dan output yang ditulis di sini adalah output asli dari Go 1.26.

Setelah bagian Dasar, kamu harus bisa:

- Menjelaskan kenapa `len("日本")` hasilnya 6, bukan 2.
- Membedakan **byte** dan **rune**, dan tahu kapan memakai yang mana.
- Melakukan loop per karakter dengan benar.
- Tahu bahwa string tidak bisa diubah, dan cara membuat string baru.

### Analogi: string adalah rangkaian gerbong kereta

Bayangkan string sebagai kereta. Setiap **gerbong** adalah satu **byte** (angka 0–255). Huruf yang kamu lihat di layar adalah **penumpang**.

- Huruf biasa seperti `a`, `Z`, `7` cukup **1 gerbong**.
- Huruf beraksen seperti `é` butuh **2 gerbong**.
- Huruf Jepang/Cina seperti `日` butuh **3 gerbong**.
- Emoji seperti `👍` butuh **4 gerbong**.

`len(s)` menghitung **jumlah gerbong**, bukan jumlah penumpang. Itulah sumber kebingungan nomor satu.

```go
package main

import (
	"fmt"
	"unicode/utf8"
)

func main() {
	for _, s := range []string{"hello", "héllo", "日本", "👍"} {
		fmt.Println(s, len(s), utf8.RuneCountInString(s))
	}
}
```

Output:

```
hello 5 5
héllo 6 5
日本 6 2
👍 4 1
```

Kolom kedua adalah jumlah byte (`len`), kolom ketiga jumlah karakter (`utf8.RuneCountInString`). Untuk teks bahasa Inggris keduanya sama, jadi bug ini sering tidak terlihat sampai ada pengguna yang menulis nama dengan aksen atau emoji.

> **Aturan praktis:** kalau aturan bisnisnya "maksimal 50 karakter" (nama, judul, bio), hitung dengan `utf8.RuneCountInString`. Kalau batasannya ukuran penyimpanan atau jaringan ("maksimal 1 MB"), pakai `len`.

### byte dan rune: dua cara melihat string yang sama

Go punya dua tipe untuk "potongan" string:

| Tipe | Sebenarnya | Mewakili |
|---|---|---|
| `byte` | alias `uint8` | satu gerbong (0–255) |
| `rune` | alias `int32` | satu karakter Unicode (satu penumpang) |

**Mengakses dengan index `s[i]` memberi byte, bukan karakter:**

```go
s := "héllo"
fmt.Println(s[0], s[1], s[2])
fmt.Printf("%c %c\n", s[0], s[1])
fmt.Printf("%T\n", s[0])
```

Output:

```
104 195 169
h Ã
uint8
```

`s[0]` adalah 104, yaitu kode huruf `h`. Tapi `é` disimpan sebagai **dua** byte (195 dan 169), jadi `s[1]` hanya separuh huruf `é`. Saat dicetak sebagai karakter, hasilnya `Ã`, huruf yang salah.

### Loop per karakter: pakai `range`

`for range` pada string otomatis membaca **per rune**, bukan per byte:

```go
for i, r := range "héllo" {
	fmt.Printf("%d:%c ", i, r)
}
```

Output:

```
0:h 1:é 3:l 4:l 5:o
```

Perhatikan index-nya **melompat dari 1 ke 3**. `i` adalah posisi **byte** tempat karakter itu dimulai, dan `r` adalah karakternya (tipe `rune`). Karena `é` memakai 2 byte, karakter berikutnya dimulai di byte ke-3.

Bandingkan dua cara loop:

```go
for i := 0; i < len(s); i++ { /* s[i] → byte, bisa memotong huruf */ }
for i, r := range s         { /* r    → rune, selalu satu huruf utuh */ }
```

Loop pertama hanya tepat untuk data yang kamu tahu pasti ASCII (misalnya format ID `"INV-0042"`) atau memang ingin memproses byte mentah.

### Butuh akses karakter ke-n? Konversi ke `[]rune`

```go
rs := []rune("日本語")
fmt.Println(len(rs), string(rs[1]))
```

Output:

```
3 本
```

`[]rune(s)` memecah string menjadi slice berisi karakter, sehingga `rs[1]` benar-benar karakter kedua. Harganya: konversi ini membuat salinan baru (alokasi memori). Untuk teks pendek tidak masalah; di bagian Pendalaman kamu akan belajar cara yang lebih hemat.

### String tidak bisa diubah (immutable)

```go
s := "hello"
s[0] = 'H' // compile error: cannot assign to s[0] (neither addressable nor a map index expression)
```

Untuk "mengubah" string, kamu selalu **membuat string baru**:

```go
b := []byte("hello") // salin ke slice byte yang bisa diubah
b[0] = 'H'
fmt.Println(string(b), strings.ToUpper("hello"))
// Output: Hello HELLO
```

Konsekuensi yang menyenangkan: meng-assign string tidak pernah membuat dua variabel saling memengaruhi.

```go
x := "abc"
y := x
x += "d" // membuat string BARU "abcd", lalu x menunjuk ke situ
fmt.Println(x, y)
// Output: abcd abc
```

### Menggabungkan string

Untuk beberapa potong, `+` sudah cukup dan mudah dibaca. Untuk menggabungkan **di dalam loop**, pakai `strings.Builder`:

```go
var sb strings.Builder
for i := range 3 {
	sb.WriteString("item")
	sb.WriteString(strconv.Itoa(i))
	sb.WriteByte(',')
}
fmt.Println(sb.String())
// Output: item0,item1,item2,
```

Kenapa tidak pakai `s += ...` di loop? Karena setiap `+=` membuat string baru dan menyalin semua isi sebelumnya. Bagian Pendalaman (no. 8) membahas kenapa ini bisa membuat endpoint jadi lambat sekali.

### Angka ke string: jangan pakai `string(n)`

```go
fmt.Println(string(rune(65)), strconv.Itoa(65))
// Output: A 65
```

`string(65)` **tidak** menghasilkan `"65"`. Ia menghasilkan karakter dengan kode 65, yaitu `"A"`. (`go vet` akan memperingatkan jika kamu menulis `string(n)` dengan `n` bertipe int.) Untuk angka ke teks, gunakan `strconv.Itoa` atau `fmt.Sprint`.

### Istilah yang perlu dikenal

Istilah-istilah ini dipakai terus di bagian Pendalaman.

- **Byte**: satuan data 8 bit, nilainya 0–255. Di Go, `byte` = `uint8`.
- **Unicode**: "kamus" global yang memberi setiap karakter di dunia (huruf, aksara, emoji) sebuah nomor unik.
- **Code point**: nomor unik itu. Ditulis `U+XXXX`, misalnya `é` = `U+00E9` (desimal 233), `👍` = `U+1F44D`.
- **Rune**: istilah Go untuk code point. `rune` = `int32`. Literal rune memakai kutip tunggal: `'é'`.
- **Encoding**: aturan untuk mengubah code point menjadi deretan byte agar bisa disimpan atau dikirim.
- **UTF-8**: encoding yang dipakai Go (dan hampir seluruh web). Memakai 1–4 byte per code point. Karakter ASCII tetap 1 byte, sehingga teks bahasa Inggris "lama" otomatis valid UTF-8. Contoh: `[]byte("é")` = `[195 169]`.
- **ASCII**: 128 karakter pertama (huruf Latin dasar, angka, tanda baca). Di UTF-8 semuanya 1 byte.
- **Invalid UTF-8**: deretan byte yang bukan encoding UTF-8 yang sah, misalnya hasil memotong `é` di tengah. Saat dibaca per rune, Go menggantinya dengan `U+FFFD` (�).
- **Immutable**: tidak bisa diubah setelah dibuat. String di Go immutable.
- **Alokasi**: meminta memori baru untuk menyimpan data. Alokasi tidak gratis: makan waktu, dan memori itu nanti harus dibersihkan oleh **GC**.
- **GC (garbage collector)**: bagian runtime Go yang otomatis membebaskan memori yang sudah tidak dipakai.
- **Substring**: potongan string, misalnya `s[2:5]`. Di Go, substring **tidak menyalin** data; ia menunjuk ke byte yang sama (efeknya dibahas di Pendalaman no. 7).
- **Grapheme cluster**: satu "karakter" yang dilihat manusia di layar, yang bisa terdiri dari beberapa rune. Contohnya emoji keluarga 👨‍👩‍👧, atau huruf dengan tanda aksen terpisah.

### Cek pemahaman

**1. Berapa hasil `len("café")` dan `utf8.RuneCountInString("café")`?**

<details><summary>Jawaban</summary>

`5` dan `4`. Huruf `é` butuh 2 byte, jadi totalnya 3 + 2 = 5 byte untuk 4 karakter.

</details>

**2. Apa tipe `s[0]` jika `s` bertipe `string`? Dan tipe `r` di `for _, r := range s`?**

<details><summary>Jawaban</summary>

`s[0]` bertipe `byte` (`uint8`). `r` bertipe `rune` (`int32`).

</details>

**3. Validasi "username maksimal 10 karakter" ditulis `if len(username) > 10 { tolak }`. Apa masalahnya?**

<details><summary>Jawaban</summary>

`len` menghitung byte. Username `"Zoë_日本人"` hanya 7 karakter, tapi 14 byte, sehingga ditolak padahal sah. Gunakan `utf8.RuneCountInString(username) > 10`.

</details>

**4. Apa output `fmt.Println(string(rune(97)), strconv.Itoa(97))`?**

<details><summary>Jawaban</summary>

`a 97`. `string(rune(97))` adalah karakter dengan kode 97 (`a`), sedangkan `strconv.Itoa` mengubah angka menjadi teks digit.

</details>

**5. Kenapa `s[0] = 'X'` tidak bisa dikompilasi, dan bagaimana cara membuat versi `s` dengan huruf pertama diganti?**

<details><summary>Jawaban</summary>

String immutable, jadi byte-nya tidak bisa diubah. Buat string baru, misalnya `"X" + s[1:]` (aman jika karakter pertama 1 byte), atau untuk huruf apa pun: `rs := []rune(s); rs[0] = 'X'; s2 := string(rs)`.

</details>

Sekarang kerjakan soal **Pemanasan 1 dan 2** di tab Latihan. Setelah itu, lanjutkan ke Pendalaman di bawah.

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

## 1. String itu apa sebenarnya?

Di runtime, `string` hanyalah struct dua word:

```go
// runtime/string.go (disederhanakan)
type stringStruct struct {
	str unsafe.Pointer // pointer ke byte pertama
	len int            // jumlah BYTE, bukan karakter
}
```

```
 variabel s (16 byte di arm64/amd64)
 ┌───────────────┬──────────┐
 │ ptr ──────────┼──┐  len=5│
 └───────────────┴──┼───────┘
                    ▼
        ┌────┬────┬────┬────┬────┐
        │ 'h'│ 'e'│ 'l'│ 'l'│ 'o'│   (backing bytes, read-only)
        └────┴────┴────┴────┴────┘
```

Tiga konsekuensi penting:

1. **Menyalin string itu murah.** `t := s` hanya menyalin 16 byte header, bukan isi string. Begitu juga saat string dioper ke fungsi.
2. **String immutable.** Tidak ada sintaks untuk mengubah `s[0]`. Karena tidak ada yang bisa mengubah isinya, banyak header boleh menunjuk ke byte yang sama dengan aman, termasuk dari banyak goroutine tanpa lock.
3. **`len(s)` itu O(1) dan menghitung byte.** Nilainya dibaca langsung dari header.

Bandingkan dengan slice `[]byte` yang punya tiga word (ptr, len, cap) dan isinya **mutable**:

```
 string : { ptr, len }        → immutable, bisa dibagi bebas
 []byte : { ptr, len, cap }   → mutable, berbagi = berbagi perubahan
```

### Kenapa immutable?

- **Aman dibagi.** Map key, konstanta, dan argumen fungsi bisa memakai memori yang sama tanpa defensive copy.
- **Aman dipakai konkuren.** Membaca string dari banyak goroutine tidak pernah race.
- **Substring gratis.** `s[2:5]` cukup membuat header baru yang menunjuk ke tengah backing array. Tidak ada alokasi. (Ini juga punya sisi gelap, lihat bagian 7.)
- **String literal** tinggal di segmen read-only binary. Mencoba menulis ke sana lewat `unsafe` akan menyebabkan segfault.

```go
s := "hello"
// s[0] = 'H'           // compile error: cannot assign to s[0]
b := []byte(s)          // salinan, mutable
b[0] = 'H'
fmt.Println(s, string(b)) // hello Hello
```

---

## 2. Source code Go adalah UTF-8, string adalah byte apa saja

Dua fakta yang sering tertukar:

- **Source code Go selalu UTF-8.** Jadi literal `"日本"` di file `.go` akan berisi byte UTF-8.
- **Tipe `string` tidak menjamin UTF-8.** String boleh berisi byte apa pun, termasuk `"\xff\xfe"`. Go tidak memvalidasi saat kamu membuat string dari `[]byte`, membaca file, atau menerima body HTTP.

Validasi baru terjadi kalau kamu memintanya (`utf8.ValidString`), atau secara implisit saat kamu melakukan `range` atau konversi ke `[]rune` (byte invalid berubah jadi U+FFFD).

### Encoding UTF-8 dalam bit

UTF-8 adalah encoding *variable-length*. Satu code point butuh 1 sampai 4 byte:

```
 Rentang code point     Byte  Pola bit
 U+0000   – U+007F       1    0xxxxxxx
 U+0080   – U+07FF       2    110xxxxx 10xxxxxx
 U+0800   – U+FFFF       3    1110xxxx 10xxxxxx 10xxxxxx
 U+10000  – U+10FFFF     4    11110xxx 10xxxxxx 10xxxxxx 10xxxxxx
```

Contoh `é` (U+00E9 = 1110 1001):

```
 U+00E9 = 00011 101001          (11 bit → kelas 2 byte)
          ─────  ──────
            │       └──────────────┐
            ▼                      ▼
 byte 1: 110 00011 = 0xC3   byte 2: 10 101001 = 0xA9

 "é" di string Go = []byte{0xC3, 0xA9}
```

Desain ini punya beberapa sifat yang sangat berguna:

- **Kompatibel ASCII.** Teks ASCII murni identik byte-per-byte, sehingga semua protokol lama (HTTP header, JSON key) tetap jalan.
- **Self-synchronizing.** Byte lanjutan selalu `10xxxxxx`. Dari posisi acak, kamu cukup mundur maksimal 3 byte untuk menemukan awal rune.
- **Tidak ada byte ASCII palsu.** Byte `<0x80` tidak pernah muncul di dalam rune multibyte. Jadi `strings.Index(s, "/")` atau split di `','` aman untuk teks UTF-8, tidak akan memotong rune.
- **Urutan byte = urutan code point.** Mengurutkan string UTF-8 per byte sama dengan mengurutkan per code point. Karena itu `<` pada string Go konsisten.

---

## 3. byte, rune, dan "karakter"

```go
type byte = uint8  // alias
type rune = int32  // alias, satu Unicode code point
```

Ada tiga ukuran panjang string yang berbeda:

```go
s := "héllo 👍"
fmt.Println(len(s))                    // 11  → byte
fmt.Println(utf8.RuneCountInString(s)) // 7   → code point
// "karakter yang dilihat user" (grapheme) → 7 juga di sini, tapi tidak selalu!
```

| Ukuran | Cara | Biaya | Kapan dipakai |
|---|---|---|---|
| Byte | `len(s)` | O(1) | Batas ukuran storage/protokol (VARCHAR byte, payload limit) |
| Rune | `utf8.RuneCountInString(s)` | O(n) | Batas "panjang teks" sederhana |
| Grapheme | library (mis. `github.com/rivo/uniseg`) | O(n), mahal | UI: kursor, potong teks untuk display |

### Grapheme cluster: rune ≠ karakter

Satu "karakter" yang dilihat manusia bisa terdiri dari beberapa rune:

```go
fmt.Println(utf8.RuneCountInString("é"))        // 1 (U+00E9, precomposed)
fmt.Println(utf8.RuneCountInString("é"))  // 2 (e + combining acute) — tampil sama!
fmt.Println(utf8.RuneCountInString("👨‍👩‍👧"))       // 5 (👨 ZWJ 👩 ZWJ 👧)
fmt.Println(utf8.RuneCountInString("🇮🇩"))       // 2 (dua regional indicator)
```

Akibatnya, membalik string per rune (`ReverseRunes`) akan merusak emoji keluarga dan bendera, dan "maksimal 10 karakter" pada form bisa berbeda antara frontend (JS menghitung UTF-16 code unit!) dan backend.

Yang perlu kamu tahu cukup ini: **rune adalah unit encoding, bukan unit visual.** Kalau requirement bicara soal "karakter yang dilihat user", kamu butuh segmentasi grapheme (UAX #29).

### Normalisasi Unicode

`"é"` (U+00E9) dan `"é"` tampil identik, tapi `==` menganggapnya berbeda:

```go
a, b := "café", "café"
fmt.Println(a == b)           // false
fmt.Println(len(a), len(b))   // 5 6
```

Ini bisa memicu bug nyata. Username "café" bisa terdaftar dua kali, dan pencarian gagal menemukan data yang jelas ada. Solusinya adalah normalisasi sebelum menyimpan atau membandingkan, menggunakan `golang.org/x/text/unicode/norm`:

```go
import "golang.org/x/text/unicode/norm"

norm.NFC.String(b) == a // true
```

- **NFC**: bentuk tergabung (paling umum, dipakai web & macOS input).
- **NFD**: bentuk terurai.
- **NFKC/NFKD**: juga menyamakan "compatibility" seperti `ﬁ` → `fi`, `①` → `1`. Bentuk ini berguna untuk identifier dan pencarian, tapi lossy.

Untuk username dan identifier keamanan, standarnya adalah PRECIS (`golang.org/x/text/secure/precis`). Standar ini juga menangani *confusables*, misalnya huruf Cyrillic `а` yang terlihat seperti Latin `a`.

---

## 4. Indexing vs range

Ini sumber kebingungan nomor satu:

```go
s := "héllo"
fmt.Println(s[1])          // 195  → BYTE (0xC3), bukan 'é'
fmt.Printf("%c\n", s[1])   // Ã    → byte ditafsirkan sebagai code point Latin-1

for i, r := range s {
	fmt.Printf("%d:%c ", i, r)
}
// 0:h 1:é 3:l 4:l 5:o   ← i adalah OFFSET BYTE, r adalah rune
```

- `s[i]` → `byte`, O(1), tanpa decoding.
- `for i, r := range s` → decode UTF-8. `i` adalah offset byte awal rune, **bukan** nomor urut rune. Perhatikan lompatan 1 → 3.
- `for i := 0; i < len(s); i++` → iterasi byte.

Ingin rune ke-n? Tidak ada akses O(1). Pilihannya:

```go
// Sekali pakai: walk.
func runeAt(s string, n int) (rune, bool) {
	for _, r := range s {
		if n == 0 {
			return r, true
		}
		n--
	}
	return 0, false
}

// Akses acak berkali-kali: konversi sekali ke []rune (alokasi 4 byte/rune).
rs := []rune(s)
_ = rs[n]
```

### Byte invalid → U+FFFD

`range` dan `utf8.DecodeRuneInString` tidak pernah panic pada data rusak. Setiap byte invalid menghasilkan `utf8.RuneError` (U+FFFD, `�`) dengan **lebar 1 byte**:

```go
s := "a\xffb\xe6\x97"   // \xe6\x97 = "日" yang terpotong (aslinya 3 byte)
for i, r := range s {
	fmt.Printf("%d:%U ", i, r)
}
// 0:U+0061 1:U+FFFD 2:U+0062 3:U+FFFD 4:U+FFFD

fmt.Println(utf8.ValidString(s))           // false
fmt.Println(utf8.RuneCountInString(s))     // 5 (tiap byte rusak = 1)
fmt.Println(strings.ToValidUTF8(s, "?"))   // a?b?  (run invalid berurutan digabung)
```

Untuk membedakan U+FFFD asli dari error, cek ukurannya:

```go
r, size := utf8.DecodeRuneInString(s)
if r == utf8.RuneError && size == 1 {
	// benar-benar byte invalid
}
```

> **Production tip:** validasi UTF-8 di boundary (input HTTP, file upload, data dari sistem legacy). `encoding/json` sudah otomatis mengganti byte invalid dengan U+FFFD saat Marshal. Tapi PostgreSQL akan **menolak** byte invalid di kolom `text` (`invalid byte sequence for encoding "UTF8"`), sehingga insert tiba-tiba gagal untuk satu user dengan data aneh.

---

## 5. Konversi dan alokasi

Karena string immutable dan `[]byte` mutable, konversi di antara keduanya **secara semantik harus menyalin**. Tanpa salinan, mengubah slice akan ikut mengubah string yang seharusnya tidak bisa berubah.

```go
b := []byte(s)   // alokasi + copy len(s) byte
s2 := string(b)  // alokasi + copy len(b) byte
rs := []rune(s)  // alokasi 4*runeCount byte + decode
s3 := string(rs) // alokasi + encode
```

Di hot path (parser, middleware yang jalan per request), konversi bolak-balik ini bisa mendominasi profil CPU dan alokasi.

### Optimasi compiler: kapan konversi GRATIS

Compiler mengenali pola di mana hasil konversi tidak mungkin "bocor", lalu menghilangkan salinannya:

```go
// 1. Map lookup dengan key string(b) — tidak alokasi
v, ok := m[string(b)]

// 2. Perbandingan & concat sementara
if string(b) == "GET" { ... }
switch string(b) { case "GET", "POST": ... }

// 3. range atas []byte(s) — tidak alokasi
for i, c := range []byte(s) { ... }

// 4. Konversi kecil yang tidak escape (≤32 byte) memakai buffer di stack
```

Yang **tetap** alokasi: `m[string(b)] = v` (key harus disimpan permanen), dan menyimpan `string(b)` ke variabel yang escape.

Kalau sedang performance tuning, cek dengan:

```bash
go build -gcflags='-m' ./...   # lihat "([]byte)(s) does not escape" dsb.
go test -bench . -benchmem     # lihat allocs/op
```

### Banyak fungsi stdlib punya versi kembar

Supaya tidak perlu konversi, stdlib menyediakan pasangan fungsi yang hampir identik:

| `strings` | `bytes` |
|---|---|
| `strings.Index(s, sep)` | `bytes.Index(b, sep)` |
| `strings.Builder` | `bytes.Buffer` |
| `strings.EqualFold` | `bytes.EqualFold` |
| `strconv.Itoa` → string | `strconv.AppendInt(dst, ...)` → []byte |

Kalau data datang sebagai `[]byte` (dari `io.Reader`, `json.RawMessage`), olah dengan package `bytes` sampai akhir. Konversi ke string cukup sekali, di tempat yang memang perlu.

### unsafe.String & unsafe.StringData: zero-copy yang berbahaya

Sejak Go 1.20:

```go
func bytesToString(b []byte) string {
	return unsafe.String(unsafe.SliceData(b), len(b)) // tanpa copy
}
func stringToBytes(s string) []byte {
	return unsafe.Slice(unsafe.StringData(s), len(s)) // tanpa copy
}
```

Fungsi ini sah dan dipakai di library performa tinggi. Tapi kamu yang menanggung invariannya:

- **`bytesToString`:** setelahnya, `b` **tidak boleh** diubah lagi. Kalau `b` adalah buffer yang dipakai ulang (dari `sync.Pool` atau `bufio`), string yang sudah kamu simpan di map atau cache akan diam-diam berubah isinya. Bug seperti ini sangat sulit dilacak: map key berubah setelah di-hash, sehingga lookup acak gagal.
- **`stringToBytes`:** menulis ke slice hasilnya adalah undefined behavior. Untuk literal, hasilnya segfault (memori read-only).

Aturan praktis: jangan pakai kecuali benchmark membuktikan konversi biasa adalah bottleneck, lifetime buffer jelas, dan ada komentar yang menjelaskan invariannya.

---

## 6. Jebakan `string(int)`

```go
n := 65
s := string(n)        // "A"  — BUKAN "65"!
s = string(rune(n))   // "A"  — eksplisit, maksudnya memang code point
s = strconv.Itoa(n)   // "65" — yang hampir selalu kamu mau
```

`string(integer)` menafsirkan angka sebagai code point. Sejak Go 1.15, `go vet` memberi peringatan *"conversion from int to string yields a string of one rune"*. Pastikan `go vet` jalan di CI. `go test` menjalankan subset vet secara otomatis, termasuk cek ini.

### strconv vs fmt

```go
strconv.Itoa(n)               // cepat, tanpa reflection
fmt.Sprintf("%d", n)          // ~3-5x lebih lambat, alokasi interface boxing
strconv.FormatFloat(f, 'f', 2, 64)
strconv.Quote(s)              // "\"hello\\n\"" — aman untuk log
strconv.AppendInt(buf, n, 10) // tulis ke []byte yang sudah ada, nol alokasi
```

`fmt` praktis untuk format kompleks, tapi di hot path (serializer, logger, key builder) pakai `strconv`. Untuk parsing, `strconv.Atoi` mengembalikan error yang jelas. `fmt.Sscanf` lebih lambat dan lebih longgar.

---

## 7. Substring berbagi memori → memory leak

Substring hanya membuat header baru yang menunjuk ke backing array yang **sama**:

```
 body (10 MB)
 ┌──────────────────────────────────────────────── ... ─┐
 │ {"session":"abc123", "payload": "....... 10 MB ....." │
 └──────────────────────────────────────────────── ... ─┘
              ▲
 id := body[12:18]  → { ptr ─┘, len=6 }
```

Selama `id` masih hidup, GC tidak bisa membebaskan **seluruh** 10 MB tersebut, karena GC hanya tahu ada pointer ke dalam objek itu.

Skenario nyata:

```go
var cache = map[string]bool{}

func handle(body string) {
	id := body[12:18]
	cache[id] = true // ← setiap request mengunci seluruh body di memori!
}
```

Gejalanya: heap terus naik, padahal isi cache "cuma" string 6 byte. Di `pprof`, alokasi terlihat berasal dari pembacaan body, bukan dari cache.

Solusinya, salin hanya bagian yang dibutuhkan:

```go
id := strings.Clone(body[12:18]) // Go 1.20+, alokasi tepat 6 byte
```

Sebelum Go 1.20 orang menulis `string([]byte(sub))` atau `(" " + sub)[1:]`. Sekarang pakai `strings.Clone`, karena niatnya jelas.

Kapan perlu `Clone`: saat substring kecil akan **hidup lebih lama** dari string induknya yang besar (disimpan di cache, map global, struct berumur panjang, atau channel ke goroutine lain). Untuk pemakaian lokal yang pendek, substring justru optimal.

> Hal yang sama berlaku untuk `[]byte` (`b[a:b]` menahan seluruh backing array) dan hasil `strings.Split`, `strings.Fields`, serta `regexp.FindString`: semuanya mengembalikan substring dari input.

---

## 8. Konkatenasi: O(n²) yang tersembunyi

```go
// BURUK: tiap += mengalokasi string baru dan menyalin semua isi sebelumnya
s := ""
for _, row := range rows {    // 10.000 baris
	s += row + "\n"
}
```

Iterasi ke-k menyalin sekitar k×panjang_baris byte. Totalnya sekitar n²/2 salinan. Untuk 10.000 baris × 100 byte, hasilnya ~5 GB memcpy dan ~10.000 alokasi.

```go
// BAIK: strings.Builder
var b strings.Builder
b.Grow(len(rows) * 101) // opsional tapi penting: alokasi sekali
for _, row := range rows {
	b.WriteString(row)
	b.WriteByte('\n')
}
s := b.String() // TANPA copy
```

### Cara kerja `strings.Builder`

```go
type Builder struct {
	addr *Builder // deteksi copy
	buf  []byte
}

func (b *Builder) String() string {
	return unsafe.String(unsafe.SliceData(b.buf), len(b.buf))
}
```

- Builder menumpuk byte di `[]byte` yang tumbuh seperti `append` (amortized O(1)).
- `String()` **tidak menyalin**. Builder memakai trik `unsafe` dari bagian 5 secara aman karena ia sendiri yang menjamin `buf` lama tidak pernah ditimpa: append berikutnya hanya menulis di luar `len` lama, atau mengalokasi array baru.
- **Jangan copy Builder yang sudah dipakai.** Field `addr` mendeteksi ini dan memicu panic `"strings: illegal use of non-zero Builder copied by value"`. Oper sebagai `*strings.Builder`.
- `Grow(n)` dengan ukuran yang tepat menghasilkan **tepat 1 alokasi** untuk seluruh hasil.

`bytes.Buffer` vs `strings.Builder`: Buffer bisa dibaca (implement `io.Reader`), tapi `buf.String()` **menyalin**. Kalau tujuan akhirnya string, pakai Builder.

Kapan `+` boleh: konkatenasi beberapa operand dalam satu ekspresi (`a + ":" + b`). Compiler mengubahnya jadi satu panggilan `concatstrings` yang mengalokasi sekali. Masalahnya hanya muncul di **loop**.

---

## 9. Perbandingan & case-insensitive

```go
strings.ToLower(a) == strings.ToLower(b) // 2 alokasi, dan SALAH untuk beberapa bahasa
strings.EqualFold(a, b)                  // 0 alokasi, Unicode simple folding
```

`EqualFold` membandingkan per rune memakai *Unicode simple case folding*, berhenti di perbedaan pertama, dan tanpa alokasi. Versi `ToLower` harus membangun dua string baru penuh dulu sebelum bisa membandingkan.

Perlu diingat, keduanya sama-sama *simple folding*: `EqualFold("straße", "STRASSE")` bernilai `false` karena `ß` → `SS` adalah *full folding*. Untuk kasus seperti itu (dan aturan locale seperti huruf `İ/ı` Turki), pakai `golang.org/x/text/cases`.

Catatan:
- Perbandingan `==` pada string: pertama membandingkan len (O(1)), lalu `memequal`. Murah.
- **Untuk secret (token, HMAC, password hash)**, jangan pakai `==` karena ia berhenti di byte pertama yang beda, sehingga timing-nya membocorkan informasi. Pakai `subtle.ConstantTimeCompare([]byte(a), []byte(b))` atau `hmac.Equal`.
- Untuk sorting yang "benar menurut bahasa" (collation: `ä` di Jerman vs Swedia), gunakan `golang.org/x/text/collate`. `sort.Strings` hanya urutan byte.

---

## 10. Pola-pola yang benar

### Memotong teks dengan aman

```go
// SALAH: bisa memotong rune di tengah → UTF-8 invalid → Postgres menolak, JSON berisi �
preview := body[:100]

// BENAR: potong di batas rune, tetap substring (nol alokasi)
func truncate(s string, n int) string {
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}
```

Kalau yang dibatasi adalah **byte** (misal kolom `VARCHAR(255)` di MySQL dengan byte limit), mundurlah ke batas rune terdekat:

```go
func truncateBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}
```

### Iterasi dua arah

```go
r, size := utf8.DecodeRuneInString(s)        // dari depan
r, size = utf8.DecodeLastRuneInString(s)     // dari belakang
```

Iterasi dari belakang tanpa `[]rune` (tanpa alokasi) sangat berguna untuk algoritma dua pointer seperti pengecekan palindrom.

### Membangun string dari angka tanpa fmt

```go
buf := make([]byte, 0, 64)
buf = append(buf, "user:"...)
buf = strconv.AppendInt(buf, id, 10)
buf = append(buf, ':')
buf = strconv.AppendQuote(buf, name)
key := string(buf)
```

---

## 11. Checklist bug production

| Gejala | Penyebab | Perbaikan |
|---|---|---|
| Validasi "max 50 karakter" menolak input pendek berbahasa Asia | `len(s)` menghitung byte | `utf8.RuneCountInString` (atau grapheme) |
| `pq: invalid byte sequence for encoding "UTF8"` | Potong byte di tengah rune / input invalid | Potong di batas rune, `strings.ToValidUTF8` di boundary |
| Heap naik terus, cache kecil | Substring menahan buffer besar | `strings.Clone` sebelum disimpan |
| Export CSV/laporan makin lambat secara kuadratik | `s +=` di loop | `strings.Builder` + `Grow` |
| `string(id)` menghasilkan karakter aneh | `string(int)` = code point | `strconv.Itoa` |
| Data di map/cache tiba-tiba berubah | `unsafe.String` atas buffer yang dipakai ulang | Konversi biasa, atau pastikan buffer tidak dipakai ulang |
| User "café" terdaftar dua kali | Tidak dinormalisasi | `norm.NFC` / PRECIS |
| Timing attack pada token | `==` untuk secret | `subtle.ConstantTimeCompare` |
| Emoji/bendera rusak saat dibalik/dipotong | Rune ≠ grapheme | Segmentasi grapheme (`uniseg`) |

---

## Ringkasan

- `string` = `{ptr, len}`, immutable, murah disalin. `len` menghitung **byte**.
- Tipe `string` boleh berisi byte apa pun. UTF-8 hanyalah konvensi yang dihormati `range`, `utf8`, dan sebagian besar stdlib.
- UTF-8: 1–4 byte per code point, kompatibel ASCII, self-synchronizing, byte ASCII tidak pernah muncul di dalam rune multibyte.
- `s[i]` → byte. `range s` → (offset byte, rune). Byte invalid → U+FFFD dengan lebar 1.
- Rune ≠ karakter visual: combining mark, ZWJ emoji, bendera. Normalisasi (NFC) sebelum membandingkan identitas.
- Konversi `string ↔ []byte` menyalin, kecuali pola yang dioptimasi compiler (map lookup, perbandingan, range). `unsafe.String` hanya kalau invariannya terjamin.
- `string(int)` adalah code point. Pakai `strconv`. Utamakan `strconv` atas `fmt` di hot path.
- Substring berbagi backing array. `strings.Clone` kalau substring hidup lebih lama dari induknya.
- Konkatenasi di loop itu O(n²). `strings.Builder` + `Grow` menghasilkan satu alokasi, dan `String()` tanpa copy.
- `strings.EqualFold` untuk case-insensitive. `subtle.ConstantTimeCompare` untuk secret.

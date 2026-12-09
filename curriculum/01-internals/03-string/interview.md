# Interview: String, Byte & Rune

Topik ini sering muncul di interview Go level menengah ke senior, karena satu pertanyaan sederhana ("kenapa `len("日本")` 6?") cepat membedakan orang yang hafal API dari orang yang paham representasi data.

---

## Pertanyaan Konseptual

### Bagaimana string direpresentasikan di Go, dan apa bedanya dengan []byte?

<details><summary>Lihat jawaban</summary>

String adalah header dua word: pointer ke byte pertama dan panjang dalam **byte**. Isinya immutable. `[]byte` adalah header tiga word (pointer, len, cap) dan isinya mutable.

Konsekuensinya:
- Menyalin atau mengoper string hanya menyalin 16 byte header. Isi string tidak disalin.
- Karena immutable, banyak string bisa berbagi backing array dengan aman (substring gratis, aman diakses banyak goroutine tanpa lock).
- Konversi `string ↔ []byte` secara semantik harus menyalin. Tanpa salinan, mengubah slice akan ikut mengubah string.

Poin bonus: sebutkan bahwa `len(s)` itu O(1) karena dibaca dari header, dan string literal tinggal di memori read-only binary.

</details>

### Apa bedanya byte, rune, dan "karakter"?

<details><summary>Lihat jawaban</summary>

- `byte` = alias `uint8`, satu unit encoding UTF-8.
- `rune` = alias `int32`, satu Unicode **code point**.
- "Karakter" yang dilihat user = **grapheme cluster**, yang bisa terdiri dari beberapa rune: `e` + combining accent, emoji keluarga dengan ZWJ (`👨‍👩‍👧` = 5 rune), bendera (`🇮🇩` = 2 regional indicator).

Jadi ada tiga panjang: `len(s)` (byte, O(1)), `utf8.RuneCountInString(s)` (rune, O(n)), dan jumlah grapheme (butuh library seperti `rivo/uniseg`). Pilih sesuai requirement: batas storage memakai byte, batas teks sederhana memakai rune, UI memakai grapheme.

</details>

### Jelaskan encoding UTF-8. Kenapa Go memilihnya?

<details><summary>Lihat jawaban</summary>

UTF-8 memakai 1–4 byte per code point. Byte pertama menandai panjangnya (`0xxxxxxx`, `110xxxxx`, `1110xxxx`, `11110xxx`), dan byte lanjutan selalu `10xxxxxx`.

Kenapa dipilih (Rob Pike dan Ken Thompson, desainer Go, juga yang menciptakan UTF-8):
- **Kompatibel ASCII**: teks ASCII identik byte-per-byte.
- **Self-synchronizing**: dari posisi acak, cukup mundur maksimal 3 byte untuk menemukan awal rune.
- **Tidak ada byte ASCII palsu** di dalam rune multibyte, jadi split di `,` atau `/` aman tanpa decoding.
- **Urutan byte = urutan code point**, jadi perbandingan string per byte konsisten.
- Hemat untuk teks yang dominan ASCII (kode, JSON, HTTP).

</details>

### Apakah string Go dijamin berisi UTF-8 valid? Apa yang terjadi pada byte invalid?

<details><summary>Lihat jawaban</summary>

**Tidak.** String boleh berisi byte arbitrer: hasil `string(b)`, isi file, body HTTP. Hanya *source code* Go yang dijamin UTF-8.

Saat di-decode (`range`, `[]rune(s)`, `utf8.DecodeRuneInString`), setiap byte invalid menjadi `utf8.RuneError` (U+FFFD) dengan **lebar 1 byte**, tanpa panic. Untuk membedakannya dari U+FFFD asli, cek `r == utf8.RuneError && size == 1`.

Di production: validasi di boundary dengan `utf8.ValidString`, atau bersihkan dengan `strings.ToValidUTF8`. PostgreSQL menolak byte invalid di kolom text, sehingga insert gagal hanya untuk data tertentu.

</details>

### Kapan konversi []byte ↔ string tidak mengalokasi?

<details><summary>Lihat jawaban</summary>

Compiler mengoptimasi pola di mana hasil konversi tidak bisa bocor:
- `m[string(b)]` untuk **lookup** (bukan assignment `m[string(b)] = v`)
- perbandingan `string(b) == "x"` dan `switch string(b)`
- `for i, c := range []byte(s)`
- konversi sementara kecil (≤32 byte) yang tidak escape memakai buffer di stack

Di luar itu, konversi selalu alokasi plus copy. Cara memastikannya: `go build -gcflags=-m` atau `go test -bench -benchmem`.

Zero-copy manual memakai `unsafe.String(unsafe.SliceData(b), len(b))`, tapi syaratnya `b` tidak boleh diubah selamanya. Pelanggaran syarat ini (misalnya buffer dari `sync.Pool`) membuat string yang tersimpan di map berubah diam-diam.

</details>

### Bagaimana substring bisa menyebabkan memory leak?

<details><summary>Lihat jawaban</summary>

Substring `s[a:b]` hanya membuat header baru yang menunjuk ke backing array yang **sama**. Selama substring kecil itu hidup (misal disimpan di cache global), GC tidak bisa membebaskan **seluruh** string induknya, padahal yang dibutuhkan cuma beberapa byte.

Contoh klasik: mengambil ID 16 byte dari body request 5 MB lalu menyimpannya di map. Setiap entri menahan 5 MB.

Solusi: `strings.Clone(sub)` (Go 1.20+) saat substring akan hidup lebih lama dari induknya. Untuk pemakaian lokal yang pendek, substring justru optimal. Berlaku juga untuk `[]byte`, `strings.Split`, `strings.Fields`, dan hasil regexp.

</details>

### Kenapa `s += x` di dalam loop lambat? Bagaimana strings.Builder menyelesaikannya?

<details><summary>Lihat jawaban</summary>

String immutable, jadi setiap `+=` mengalokasi string baru dan menyalin **seluruh** isi lama. Untuk n iterasi totalnya O(n²) byte disalin, plus n alokasi dan tekanan GC.

`strings.Builder` menumpuk byte di `[]byte` internal yang tumbuh secara amortized (seperti `append`). `String()` tidak menyalin: ia memakai `unsafe.String` atas buffernya. Ini aman karena Builder menjamin byte yang sudah ditulis tidak pernah ditimpa. Dengan `Grow(n)` yang tepat, total alokasinya hanya 1.

Detail yang menunjukkan pemahaman: Builder tidak boleh di-copy setelah dipakai (ada deteksi via field `addr`, hasilnya panic). `bytes.Buffer.String()` justru menyalin. `a + b + c` dalam satu ekspresi tetap OK karena compiler menggabungnya jadi satu alokasi.

</details>

---

## Tebak Output

### Kode 1

```go
s := "héllo"
fmt.Println(len(s), s[1], string(s[1]))
```

<details><summary>Lihat jawaban</summary>

```
6 195 Ã
```

`é` = `C3 A9` (2 byte), jadi `len` = 6. `s[1]` adalah **byte** `0xC3` = 195. `string(byte)` menafsirkan 195 sebagai code point U+00C3, yaitu `Ã`. Jadi string baru itu berisi dua byte `C3 83`, bukan byte `C3` saja.

</details>

### Kode 2

```go
for i, r := range "日本" {
	fmt.Print(i, ":", string(r), " ")
}
```

<details><summary>Lihat jawaban</summary>

```
0:日 3:本
```

`i` adalah **offset byte**, bukan indeks rune. Setiap karakter CJK di range ini butuh 3 byte di UTF-8.

</details>

### Kode 3

```go
s := "hello"
b := []byte(s)
b[0] = 'J'
fmt.Println(s, string(b))
```

<details><summary>Lihat jawaban</summary>

```
hello Jello
```

`[]byte(s)` membuat salinan, jadi string asli tidak berubah. Itu jaminan immutability.

</details>

### Kode 4

```go
fmt.Println(string(rune(65)), strconv.Itoa(65), fmt.Sprint('A'))
```

<details><summary>Lihat jawaban</summary>

```
A 65 65
```

`string(rune(65))` adalah code point A. `'A'` adalah literal **rune** (int32), jadi `fmt.Sprint` mencetak angkanya. Untuk mencetak karakternya pakai `%c` atau `string('A')`. Tanpa `rune(...)`, `string(65)` akan memicu peringatan `go vet` (stringintconv).

</details>

### Kode 5

```go
s := "👍"
fmt.Println(len(s), len([]rune(s)), utf8.ValidString(s[:1]))
```

<details><summary>Lihat jawaban</summary>

```
4 1 false
```

Emoji ini butuh 4 byte. `s[:1]` memotong di tengah rune, sehingga hasilnya hanya byte `F0` yang bukan UTF-8 valid. Inilah bug klasik `preview := body[:100]`.

</details>

### Kode 6

```go
a, b := "café", "café"
fmt.Println(a == b, len(a), len(b), strings.EqualFold(a, b))
```

<details><summary>Lihat jawaban</summary>

```
false 5 6 false
```

Tampil identik, tapi `a` memakai `é` precomposed (U+00E9, 2 byte), sedangkan `b` memakai `e` + combining acute (U+0301, 2 byte). `EqualFold` hanya melakukan case folding, bukan normalisasi. Solusinya `norm.NFC.String()` dari `golang.org/x/text/unicode/norm` sebelum membandingkan.

</details>

### Kode 7

```go
fmt.Println(strings.Count("cheese", "e"), strings.Count("five", ""))
```

<details><summary>Lihat jawaban</summary>

```
3 5
```

Kasus khusus: `Count(s, "")` mengembalikan **jumlah rune + 1** (string kosong "cocok" di setiap batas rune). Pertanyaan trivia, tapi menunjukkan apakah kandidat membaca dokumentasi.

</details>

---

## Live Coding

### Tulis fungsi yang memotong teks menjadi maksimal N karakter untuk preview, tanpa merusak UTF-8.

<details><summary>Lihat jawaban</summary>

```go
func preview(s string, n int) string {
	if n <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i] + "…"
		}
		count++
	}
	return s
}
```

Yang dinilai:
- Memakai `range` (offset byte) dan memotong di batas rune, bukan `s[:n]`.
- Tidak memakai `[]rune(s)` untuk string yang mungkin panjang. Kalau memakainya, sebutkan trade-off-nya (alokasi 4×).
- Menangani `n <= 0` dan string yang lebih pendek dari n.
- Menyebut sendiri batasan rune vs grapheme. Emoji keluarga bisa terpotong di tengah ZWJ. Kalau ini untuk UI, gunakan segmentasi grapheme.

</details>

### Implementasikan `firstUniqueRune(s string) (rune, bool)`: rune pertama yang muncul tepat sekali.

<details><summary>Lihat jawaban</summary>

```go
func firstUniqueRune(s string) (rune, bool) {
	counts := make(map[rune]int)
	for _, r := range s {
		counts[r]++
	}
	for _, r := range s {
		if counts[r] == 1 {
			return r, true
		}
	}
	return 0, false
}
```

Dua pass, O(n) waktu dan O(k) memori (k = jumlah rune unik). Diskusi lanjutan:
- Kalau input dijamin ASCII, `[128]int` (array, tanpa map, tanpa alokasi) jauh lebih cepat.
- Byte invalid semuanya menjadi U+FFFD, sehingga dihitung sebagai rune yang sama. Tanyakan ke interviewer apakah itu acceptable.
- Kalau ingin case-insensitive, fold dulu dengan `unicode.ToLower` atau `unicode.SimpleFold`.

</details>

### Bangun query string `key=value&...` dari map dengan efisien dan deterministik.

<details><summary>Lihat jawaban</summary>

```go
func buildQuery(params map[string]string) string {
	keys := make([]string, 0, len(params))
	size := 0
	for k, v := range params {
		keys = append(keys, k)
		size += len(k) + len(v) + 2
	}
	sort.Strings(keys) // iterasi map acak → hasil harus deterministik (cache key, signature)

	var b strings.Builder
	b.Grow(size)
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(k))
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(params[k]))
	}
	return b.String()
}
```

Poin yang dicari: memakai `strings.Builder` (bukan `+=`), `Grow` dengan estimasi ukuran, **sorting key** karena urutan map acak, dan **escaping**. Jawaban paling pragmatis tentu `url.Values{...}.Encode()`, yang sudah melakukan semua ini (termasuk sorting). Menyebutkan itu di awal adalah nilai plus. Ini menunjukkan kamu kenal stdlib, lalu implementasi manual sebagai latihan.

</details>

---

## Tips Interview

**Apa yang sebenarnya dicari interviewer:**
- **Model mental yang benar**: string = header `{ptr, len}` atas byte immutable, dan `len` = byte. Hampir semua pertanyaan lanjutan diturunkan dari sini.
- **Kesadaran biaya**: kamu tahu mana yang O(1) dan mana yang O(n), mana yang mengalokasi, dan bisa membuktikannya (`-benchmem`, `-gcflags=-m`).
- **Pengalaman production**: menyebut bug nyata (Postgres menolak UTF-8 invalid, substring leak di cache, validasi panjang yang menolak teks Asia) membuat jawaban jauh lebih meyakinkan daripada definisi.
- **Tahu batas**: menyebut sendiri grapheme cluster dan normalisasi, tanpa ditanya, adalah sinyal senior.

**Red flag yang harus dihindari:**
- Bilang "rune itu karakter" tanpa kualifikasi.
- Memakai `s[i]` atau `s[:n]` untuk teks user tanpa menyadari risikonya.
- Mengatakan "string Go selalu UTF-8".
- Menyarankan `unsafe.String` sebagai optimasi default, tanpa menyebut syarat buffer tidak boleh berubah.
- Membandingkan token/secret dengan `==` (sebutkan `subtle.ConstantTimeCompare`).
- `fmt.Sprintf("%d", n)` di hot path saat `strconv.Itoa` sudah ada.

**Cara menjelaskan dengan meyakinkan:**
1. **Mulai dari representasi.** "String itu pointer plus panjang byte, immutable. Karena itu…" lalu turunkan konsekuensinya. Interviewer melihat kamu bernalar, bukan menghafal.
2. **Gambar diagram.** Di whiteboard atau shared doc, gambar header yang menunjuk ke backing array. Substring leak langsung jelas dengan satu gambar.
3. **Beri angka.** "`é` itu dua byte, `C3 A9`" atau "emoji umumnya empat byte" terdengar jauh lebih kredibel daripada "karakter non-ASCII lebih panjang".
4. **Tawarkan trade-off.** "`[]rune` paling sederhana tapi alokasi 4 byte per rune. Kalau ini hot path, saya iterasi dengan `range` atau `DecodeRuneInString`." Senior engineer selalu menyebut kapan pilihan sederhana sudah cukup.
5. **Sebut cara verifikasi.** "Saya akan cek dengan benchmark `-benchmem`" menunjukkan kamu tidak mengoptimasi berdasarkan tebakan.

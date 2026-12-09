# Latihan: String, Byte & Rune

Mulai dari dua soal **Pemanasan**: keduanya hanya butuh bagian 🌱 Dasar di Materi. Soal 1–6 memakai konsep dari bagian 🔬 Pendalaman.

Kerjakan dengan mengedit `soal.go` di folder ini. Setiap fungsi masih berupa stub yang mengembalikan zero value, jadi semua test awalnya merah. Klik **Jalankan Test** di aplikasi, atau jalankan dari root proyek:

```bash
go test -race ./curriculum/01-internals/03-string/
# satu soal saja:
go test -race -run TestSoal03 ./curriculum/01-internals/03-string/
```

Beberapa test juga memeriksa **jumlah alokasi** (`testing.AllocsPerRun`) dan **apakah hasil berbagi memori** dengan input. Jadi jawaban yang "benar outputnya" belum tentu lulus. Itu memang disengaja.

---

## Pemanasan 1 — HurufPertama ⭐

**Test:** `TestPemanasan01HurufPertama`

Kembalikan karakter **pertama** dari `s` sebagai string. Jika `s` kosong, kembalikan `""`.

| Input | Output |
|---|---|
| `"apel"` | `"a"` |
| `"émail"` | `"é"` |
| `"日本"` | `"日"` |
| `"👍ok"` | `"👍"` |
| `""` | `""` |

Jebakannya: `s[:1]` atau `string(s[0])` hanya benar untuk huruf 1 byte. Untuk `"日本"`, keduanya menghasilkan potongan byte yang rusak, bukan `"日"`.

<details><summary>Petunjuk</summary>

`for _, r := range s` memberi rune utuh di iterasi pertama. Kembalikan `string(r)` langsung dari dalam loop. Kalau loop tidak pernah jalan, artinya `s` kosong.

</details>

---

## Pemanasan 2 — HitungHuruf ⭐

**Test:** `TestPemanasan02HitungHuruf`

Hitung berapa kali karakter `target` (bertipe `rune`) muncul di `s`.

| Input | Output |
|---|---|
| `("banana", 'a')` | `3` |
| `("héhé", 'é')` | `2` |
| `("héhé", 'e')` | `0` (`é` bukan `e`) |
| `("日本日本日", '日')` | `3` |
| `("", 'a')` | `0` |

<details><summary>Petunjuk</summary>

Loop `range` atas string, bandingkan setiap rune dengan `target`. Membandingkan `s[i]` (byte) dengan `target` (rune) tidak akan berhasil untuk `é` atau `日`, karena satu karakter itu tersebar di beberapa byte.

</details>

---

## Soal 1 — Stats ⭐

**Test:** `TestSoal01Stats`

Implementasikan `Stats(s string) (bytes, runes int, valid bool)`:

- `bytes`: jumlah byte
- `runes`: jumlah rune. Byte invalid dihitung satu rune per byte (semantik yang sama dengan `range`)
- `valid`: apakah `s` UTF-8 valid. String kosong itu valid

| Input | Output |
|---|---|
| `""` | `0, 0, true` |
| `"héllo"` | `6, 5, true` |
| `"👍"` | `4, 1, true` |
| `"a\xffb"` | `3, 3, false` |
| `"\xe6\x97"` (日 terpotong) | `2, 2, false` |

<details><summary>Petunjuk</summary>

Semuanya ada di package `unicode/utf8`. Ini pemanasan, cukup satu baris. Yang penting: pahami **kenapa** `"\xe6\x97"` dihitung 2 rune, bukan 1 atau 0.

</details>

---

## Soal 2 — ReverseRunes ⭐

**Test:** `TestSoal02ReverseRunes`

Balik urutan **rune**, bukan byte. Hasil harus selalu UTF-8 valid. Byte invalid di input menjadi `U+FFFD` di output.

| Input | Output |
|---|---|
| `"héllo"` | `"olléh"` |
| `"a👍b"` | `"b👍a"` |
| `"a\xffb"` | `"b�a"` |

<details><summary>Petunjuk</summary>

Membalik byte akan menghancurkan rune multibyte: `"é"` = `C3 A9` menjadi `A9 C3`, yang tidak valid. Konversi `[]rune(s)` men-decode sekaligus mengganti byte invalid dengan U+FFFD. Setelah itu, swap dua pointer.

Renungkan juga: apa yang terjadi pada `"👨‍👩‍👧"` atau `"🇮🇩"`? (Test tidak memeriksanya, tapi interviewer mungkin bertanya.)

</details>

---

## Soal 3 — Truncate (nol alokasi) ⭐⭐

**Test:** `TestSoal03Truncate`

`Truncate(s, n)` mengembalikan prefix `s` berisi paling banyak `n` rune, tanpa pernah memotong di tengah rune. `n <= 0` menghasilkan `""`.

| Input | Output |
|---|---|
| `"hello", 3` | `"hel"` |
| `"hello", 10` | `"hello"` |
| `"日本語", 2` | `"日本"` |
| `"a\xffb", 2` | `"a\xff"` |
| `"hello", -1` | `""` |

**Syarat:** **0 alokasi**. Test memanggilnya pada string panjang dan memeriksa `testing.AllocsPerRun == 0`.

<details><summary>Petunjuk</summary>

`string([]rune(s)[:n])` memang benar outputnya, tapi melakukan 2 alokasi. Hasilnya harus berupa **substring** `s[:i]` dari input, dan substring tidak pernah mengalokasi. Pertanyaannya tinggal mencari `i`. Ingat bahwa `for i := range s` memberikan **offset byte** awal setiap rune.

</details>

---

## Soal 4 — IsPalindrome (Unicode) ⭐⭐

**Test:** `TestSoal04IsPalindrome`

`s` adalah palindrom jika urutan **huruf dan angka** (Unicode, `unicode.IsLetter`/`IsDigit`) sama dari depan maupun belakang, dengan mengabaikan huruf besar/kecil. Karakter lain (spasi, tanda baca) diabaikan. String tanpa huruf/angka dianggap palindrom.

| Input | Output |
|---|---|
| `"A man, a plan, a canal: Panama"` | `true` |
| `"Kasur ini rusak"` | `true` |
| `"été"`, `"日本日"`, `"Æbæ"` | `true` |
| `"0P"`, `"日本"` | `false` |
| `""`, `"!!!"` | `true` |

<details><summary>Petunjuk</summary>

Versi gampang: kumpulkan rune yang relevan (lowercase) ke `[]rune`, lalu bandingkan dua ujungnya.

Versi tantangan (tanpa alokasi): dua pointer berupa **offset byte**. Dari kiri pakai `utf8.DecodeRuneInString(s[i:])`, dari kanan pakai `utf8.DecodeLastRuneInString(s[:j])`. Lewati rune yang bukan huruf/angka, lalu bandingkan dengan `unicode.ToLower`.

Jebakan: menulis `s[i] == s[j]` (byte) hanya benar untuk ASCII. `"été"` akan gagal.

</details>

---

## Soal 5 — ExtractToken (tanpa berbagi memori) ⭐⭐

**Test:** `TestSoal05ExtractToken`

Ambil token dari header `Authorization: Bearer <token>`.

- Prefix `"Bearer "` (termasuk satu spasi) **case-insensitive**: `"bearer "`, `"BEARER "` juga valid.
- Whitespace di sekitar token dibuang.
- Prefix salah, header terlalu pendek, atau token kosong menghasilkan `""`. **Jangan panic** pada input pendek seperti `"Bea"`.

| Input | Output |
|---|---|
| `"Bearer abc123"` | `"abc123"` |
| `"BEARER   xyz  "` | `"xyz"` |
| `"Basic abc"`, `"Bearerabc"`, `"Bearer "`, `"Bea"` | `""` |

**Syarat:** hasil **tidak boleh menunjuk ke memori header**. Bayangkan token ini disimpan di cache sesi, sementara header-nya adalah bagian dari buffer request besar. Test memeriksa pointer data hasil dengan `unsafe.StringData`.

<details><summary>Petunjuk</summary>

- Cek panjang dulu sebelum slicing `header[:7]`, kalau tidak hasilnya panic `slice bounds out of range`.
- `strings.EqualFold` untuk perbandingan case-insensitive tanpa alokasi.
- `strings.TrimSpace` mengembalikan **substring**, jadi masih berbagi memori. Bagian 7 di materi punya jawabannya.

</details>

---

## Soal 6 — CSVLine (maks. 1 alokasi) ⭐⭐⭐

**Test:** `TestSoal06CSVLine`

Gabungkan `fields` menjadi satu baris CSV, dipisah koma, tanpa newline di akhir.

- Field yang mengandung `,` `"` `\n` atau `\r` dibungkus tanda kutip ganda.
- Setiap `"` di dalam field yang dikutip digandakan menjadi `""`.
- `nil` atau slice kosong menghasilkan `""`.

| Input | Output |
|---|---|
| `{"a","b","c"}` | `a,b,c` |
| `{"", ""}` | `,` |
| `{"a,b","c"}` | `"a,b",c` |
| `{say "hi"}` | `"say ""hi"""` |
| `{"日本","👍,ok"}` | `日本,"👍,ok"` |

**Syarat:** **maksimal 1 alokasi** per panggilan, termasuk untuk field panjang dan field yang mengandung kutip.

<details><summary>Petunjuk</summary>

Dua tahap:

1. **Hitung ukuran akhir secara persis.** Jumlah panjang semua field, ditambah koma (`len-1`), ditambah 2 untuk setiap field yang dikutip, ditambah jumlah `"` di field tersebut (karena tiap kutip jadi dua).
2. `strings.Builder` + `Grow(ukuran)`, lalu tulis semuanya. `b.String()` tidak menyalin, jadi total cuma 1 alokasi.

Jebakan yang membuatmu gagal di syarat alokasi: `strings.ReplaceAll(f, "\"", "\"\"")` mengalokasi string baru per field. Tulis byte demi byte dengan `WriteByte`. Ini aman untuk UTF-8 karena byte `"` (0x22) tidak pernah muncul di dalam rune multibyte (lihat materi bagian 2).

</details>

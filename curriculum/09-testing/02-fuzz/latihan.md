# Latihan: Fuzzing

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/09-testing/02-fuzz/`.

**Struktur soal:**

- **Pemanasan 1–2 dan Soal 1–2** diuji oleh test biasa (`TestXxx`). Kamu menulis **properti**, **seed corpus**, dan **minimizer**, yaitu bagian-bagian yang biasanya kamu tulis sendiri saat membuat fuzz test.
- **Soal 3–5** diuji oleh fuzz target sungguhan (`FuzzSoal03..05` di `soal_test.go`). Saat kamu klik "Jalankan Test", fuzz target hanya menjalankan seed corpus: `f.Add` di kode, ditambah file di `testdata/fuzz/FuzzSoalXX/`. Setelah lulus, coba fuzzing sungguhan:

```bash
go test -run '^$' -fuzz '^FuzzSoal04KV$' -fuzztime 30s ./curriculum/09-testing/02-fuzz/
```

Jika fuzzer menemukan bug di solusimu, ia menulis file baru ke `testdata/fuzz/`. Itu bagian dari latihan: perbaiki kodenya, dan file itu otomatis menjadi seed berikutnya.

File `pendukung.go` berisi `Reverse`, `HexCodec`, varian-varian buggy-nya, tipe `Record`, dan `EncodeTLV`. Kamu tidak perlu mengubahnya. Test membungkus pemanggilan fungsimu dengan `recover`, jadi panic di satu soal tidak mematikan soal lain.

---

## Pemanasan 1 — CekSort ⭐

**Test:** `TestPemanasan01CekSort`

Tulis properti untuk hasil sorting **tanpa** tahu algoritmanya. `CekSort(in, out)` mengembalikan `nil` jika `out` adalah hasil sort yang benar dari `in`, dan error jika tidak.

```go
CekSort([]int{3, 1, 2}, []int{1, 2, 3}) // nil
CekSort([]int{3, 1, 2}, []int{1, 3, 2}) // error: tidak terurut
CekSort([]int{3, 1, 2}, []int{1, 2})    // error: elemen hilang
CekSort([]int{1, 2, 3}, []int{1, 1, 3}) // error: terurut, tapi bukan permutasi
```

Jangan mengubah `in` atau `out`.

<details><summary>Petunjuk</summary>

Dua syarat: (1) `out[i-1] <= out[i]` untuk semua i; (2) permutasi, yaitu panjang sama dan setiap nilai muncul dengan jumlah yang sama. Untuk (2), hitung kemunculan dengan `map[int]int`: tambah untuk `in`, kurangi untuk `out`, pastikan tidak pernah negatif. Mengurutkan salinan `in` lalu membandingkan juga boleh, tapi itu memakai sort untuk menguji sort.

</details>

---

## Pemanasan 2 — SeedReverse ⭐

**Test:** `TestPemanasan02SeedReverse`

Kembalikan seed corpus (`[]string`) untuk menguji `Reverse`. Setiap seed harus UTF-8 valid, dan setiap varian di `VarianReverse` harus memberi hasil berbeda dari `Reverse` yang benar di minimal satu seed:

| Varian | Bug |
|---|---|
| `per-byte` | membalik byte, merusak karakter multi-byte |
| `tukar-ujung-saja` | hanya menukar rune pertama dan terakhir |
| `buang-spasi-tepi` | memanggil `TrimSpace` dulu |
| `kosong-jadi-spasi` | `""` menjadi `" "` |

Coba dengan seed sesedikit mungkin.

<details><summary>Petunjuk</summary>

`tukar-ujung-saja` benar untuk string dengan 3 rune atau kurang. Satu string seperti `" héllo "` menangkap tiga varian sekaligus (multi-byte, panjang, spasi tepi). Jangan lupa string kosong.

</details>

---

## Soal 1 — CekCodec ⭐⭐

**Test:** `TestSoal01CekCodec`

Tulis properti yang akan dijalankan fuzz target untuk setiap input. `CekCodec(c, data)` mengecek bahwa codec `c` memenuhi kontrak `HexCodec`:

- `Decode(Encode(data))` sukses dan sama dengan `data` (untuk data kosong, nil dan `[]byte{}` dianggap sama).
- `len(Encode(data)) == 2*len(data)`.
- `Encode` hanya menghasilkan `0-9` dan `a-f`.
- Jika `Encode` atau `Decode` panic, kembalikan sebagai **error**, jangan biarkan menjalar.

Test menjalankan `CekCodec` dengan `HexCodec` (harus selalu `nil`) dan dengan setiap varian di `VarianCodec` (harus ada error di minimal satu data): `huruf-besar`, `buang-nol-di-akhir`, `tambah-newline`, `kosong-error`, `panic-di-ff`.

Perhatikan varian `huruf-besar`: roundtrip-nya **lolos**, karena `hex.DecodeString` menerima huruf besar. Hanya properti invariant (alfabet) yang menangkapnya. Inilah alasan menggabungkan beberapa properti.

<details><summary>Petunjuk</summary>

- Named return `(err error)` + `defer func() { if r := recover(); r != nil { err = fmt.Errorf("panic: %v", r) } }()`.
- `bytes.Equal` memperlakukan nil dan kosong sebagai sama.
- Jangan abaikan error dari `Decode`.

</details>

---

## Soal 2 — Minimize ⭐⭐

**Test:** `TestSoal02Minimize`

Tulis minimizer greedy, seperti tahap "minimizing" fuzzer. Diberikan `input` yang gagal (`gagal(input) == true`), kembalikan subsequence dari `input` yang:

- masih gagal, dan
- **1-minimal**: menghapus satu byte mana pun membuatnya tidak gagal lagi.

```go
gagal := func(b []byte) bool { return bytes.IndexByte(b, 'X') >= 0 }
Minimize([]byte("aaaaXbbbb"), gagal) // "X"

// gagal jika ada 'x' yang diikuti 'y' di posisi mana pun setelahnya
Minimize([]byte("..x..x..y.."), gagalXY) // "xy"

gagalBUG := func(b []byte) bool { return bytes.Contains(b, []byte("BUG")) }
Minimize([]byte("zzBUGzz"), gagalBUG) // "BUG"
```

Jangan mengubah isi slice `input`.

<details><summary>Petunjuk</summary>

Ulangi sampai tidak ada perubahan: untuk setiap posisi `i`, buat kandidat tanpa byte `i`. Jika kandidat masih gagal, terima kandidat itu dan coba lagi posisi `i` yang sama (byte berikutnya sudah bergeser ke sana). Jika tidak, lanjut ke `i+1`. Mulai dari `bytes.Clone(input)`. Hati-hati dengan `append(cur[:i], cur[i+1:]...)`: ia menimpa `cur`. Pakai `cur[:i:i]` supaya `append` membuat slice baru (lihat topik Slice).

</details>

---

## Soal 3 — ParseUint8 (differential) ⭐⭐

**Test:** `FuzzSoal03ParseUint8`

Tulis `ParseUint8(s string) (uint8, error)` tanpa `strconv`. Fuzz target membandingkannya dengan `strconv.ParseUint(s, 10, 8)`: error-ness harus sama, dan nilainya sama jika tidak error.

```go
ParseUint8("0")    // 0, nil
ParseUint8("007")  // 7, nil
ParseUint8("255")  // 255, nil
ParseUint8("256")  // error
ParseUint8("+1")   // error (strconv.ParseUint menolak tanda)
ParseUint8("1_0")  // error (underscore hanya diterima untuk base 0)
ParseUint8("")     // error
```

Seed di `testdata/fuzz/FuzzSoal03ParseUint8/overflow-int64` berisi angka 20 digit yang nilainya, setelah overflow `uint64`, tampak seperti angka kecil. Parser yang menampung digit lalu baru mengecek di akhir akan tertipu.

<details><summary>Petunjuk</summary>

Loop per byte: tolak selain `'0'..'9'`, hitung `n = n*10 + d` di `int`, dan **langsung** kembalikan error begitu `n > 255`. Karena dicek setiap langkah, `n` tidak pernah lebih dari 2559, jadi tidak mungkin overflow berapa pun panjang input.

</details>

---

## Soal 4 — FormatKV & ParseKV (roundtrip) ⭐⭐⭐

**Test:** `FuzzSoal04KV`

Tulis encoder dan decoder untuk format `k1=v1;k2=v2`:

- `FormatKV`: key terurut, escape `\` → `\\`, `;` → `\;`, `=` → `\=` di key dan value.
- `ParseKV`: kebalikannya, dengan aturan error lengkap di doc comment (escape tidak valid, backslash di akhir, pasangan tanpa `=`, `=` kedua tanpa escape, key duplikat).

```go
FormatKV(map[string]string{"b": "2", "a": "x=y"}) // `a=x\=y;b=2`
ParseKV(`a=x\=y;b=2`)  // map[a:x=y b:2], nil
ParseKV("")            // map[], nil
ParseKV("=")           // map[:], nil  (key dan value kosong)
ParseKV("a")           // error: tanpa '='
ParseKV("a=1;a=2")     // error: key duplikat
ParseKV(`a=\n`)        // error: escape tidak valid
ParseKV(`a=1\`)        // error: backslash di akhir
```

Fuzz target memeriksa dua properti:

1. `ParseKV(FormatKV(m)) == m` untuk map yang dibangun dari dua pasang string acak.
2. Untuk teks sembarang `s`: jika `ParseKV(s)` sukses, hasilnya non-nil dan `ParseKV(FormatKV(hasil)) == hasil`.

Seed `testdata/fuzz/FuzzSoal04KV/escape-backslash` sengaja berisi key dengan backslash ganda.

<details><summary>Petunjuk</summary>

- `FormatKV`: `strings.NewReplacer` dengan tiga pasangan, dan `slices.Sorted(maps.Keys(m))`. Escape backslash **harus** ikut, kalau tidak key `\` akan terbaca sebagai awal escape.
- `ParseKV`: scan byte per byte dengan `strings.Builder` untuk bagian saat ini. Saat bertemu `\`, lihat byte berikutnya. Saat bertemu `=` pertama, pindahkan builder ke "key". Saat bertemu `;` atau akhir string, simpan pasangan. Jangan memakai `strings.Split`: ia tidak tahu soal escape.

</details>

---

## Soal 5 — DecodeTLV (tidak panic, tidak OOM) ⭐⭐⭐

**Test:** `FuzzSoal05TLV`

Tulis decoder untuk format di `EncodeTLV`: `[type 1 byte][panjang uvarint][value]` diulang.

```go
b := EncodeTLV([]Record{{1, []byte("halo")}, {2, nil}})
// b = 01 04 68 61 6c 6f 02 00
DecodeTLV(b)           // [{1 "halo"} {2 []}], nil
DecodeTLV(nil)         // nil, nil
DecodeTLV([]byte{1})   // error: panjang hilang
DecodeTLV([]byte{1, 5, 'a'}) // error: value terpotong
```

Fuzz target memeriksa:

1. Input sembarang **tidak boleh panic**. Jika sukses, total isi record masuk akal dan decode → encode → decode stabil.
2. `DecodeTLV(EncodeTLV(records))` mengembalikan records yang sama.
3. `Value` adalah salinan: mengubah input setelah decode tidak mengubah record.

Seed-nya sudah memuat input jahat: panjang `2^62`, panjang `MaxValue+1`, dan varint 11 byte `0xff` (overflow).

<details><summary>Petunjuk</summary>

Per iterasi: `typ := b[0]`; `n, k := binary.Uvarint(b[1:])`; jika `k <= 0` → error (0 = terpotong, negatif = overflow). Lalu, **sebelum** `make` atau slicing: `n > MaxValue` → error, `n > uint64(len(sisa))` → error. Bandingkan sebagai `uint64` supaya `int(n)` tidak overflow. Salin dengan `bytes.Clone(sisa[:n])`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Fuzz ketiga target masing-masing 1 menit. Apakah ada file baru di `testdata/fuzz/`? Jika ada, pelajari inputnya sebelum memperbaiki.
2. Sengaja rusak solusimu, misalnya hapus pengecekan `n > 255` di setiap langkah dan pindahkan ke akhir. Lalu hapus file `overflow-int64` dan ukur berapa lama fuzzer menemukan bug-nya.
3. Tulis fuzz target untuk `Slugify` dari topik 01 dengan properti invariant dan idempoten, tanpa melihat implementasinya.

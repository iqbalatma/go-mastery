// Package fuzzlab berisi latihan untuk topik "Fuzzing".
//
// Soal 3-5 diuji oleh fuzz target (FuzzSoal03..05) di soal_test.go. Saat
// menjalankan `go test` biasa, fuzz target hanya menjalankan seed corpus
// (f.Add dan file di testdata/fuzz/). Untuk benar-benar mem-fuzz, jalankan
// mis. `go test -run '^$' -fuzz '^FuzzSoal04KV$' -fuzztime 20s ./curriculum/09-testing/02-fuzz/`.
package fuzzlab

// CekSort mengecek PROPERTI hasil sorting tanpa tahu algoritmanya:
//
//   - out terurut naik (out[i-1] <= out[i]), dan
//   - out adalah permutasi dari in (elemen dan jumlah kemunculannya sama persis).
//
// Kembalikan nil jika kedua properti terpenuhi, error (pesan bebas) jika tidak.
// in dan out tidak boleh diubah.
func CekSort(in, out []int) error {
	// TODO: implementasikan
	return nil
}

// SeedReverse mengembalikan seed corpus untuk menguji Reverse.
//
//   - Setiap seed harus UTF-8 valid.
//   - Untuk setiap fungsi di VarianReverse, minimal satu seed harus membuat
//     hasilnya berbeda dari Reverse yang benar.
func SeedReverse() []string {
	// TODO: implementasikan
	return nil
}

// CekCodec adalah PROPERTI yang akan dijalankan fuzz target untuk setiap data.
// Kembalikan error jika c melanggar kontrak HexCodec untuk data ini:
//
//   - Decode(Encode(data)) harus sukses dan sama persis dengan data
//     (data kosong: hasil decode boleh nil atau slice kosong).
//   - len(Encode(data)) == 2*len(data).
//   - Encode hanya menghasilkan '0'-'9' dan 'a'-'f'.
//   - Jika Encode atau Decode panic, JANGAN biarkan panic menjalar:
//     kembalikan sebagai error.
//
// Untuk codec yang benar, kembalikan nil.
func CekCodec(c Codec, data []byte) (err error) {
	// TODO: implementasikan
	return nil
}

// Minimize mengecilkan input yang memicu kegagalan, seperti yang dilakukan
// fuzzer setelah menemukan crash. gagal(b) == true berarti b masih memicu bug.
//
// Syarat (anggap gagal(input) == true):
//   - Hasil tetap memicu kegagalan: gagal(hasil) == true.
//   - Hasil 1-minimal: menghapus SATU byte mana pun dari hasil membuat gagal == false.
//   - Hasil adalah subsequence dari input (urutan byte dipertahankan).
//   - Jangan mengubah isi slice input.
func Minimize(input []byte, gagal func([]byte) bool) []byte {
	// TODO: implementasikan
	return nil
}

// ParseUint8 mem-parse bilangan desimal 0-255 TANPA memakai package strconv.
// Perilakunya harus identik dengan strconv.ParseUint(s, 10, 8):
//
//   - Hanya digit ASCII '0'-'9'; tanpa tanda +/-, spasi, atau underscore.
//   - Leading zero boleh ("007" → 7), berapa pun panjangnya.
//   - String kosong, karakter lain, atau nilai > 255 → error.
//
// Nilai kembali saat error tidak diperiksa.
func ParseUint8(s string) (uint8, error) {
	// TODO: implementasikan
	return 0, nil
}

// FormatKV menyandikan m menjadi "k1=v1;k2=v2" dengan key terurut naik.
// Di dalam key dan value, karakter '\\', ';', dan '=' di-escape dengan
// backslash: '\\' → `\\`, ';' → `\;`, '=' → `\=`. Map kosong (atau nil) → "".
func FormatKV(m map[string]string) string {
	// TODO: implementasikan
	return ""
}

// ParseKV adalah kebalikan FormatKV. Aturan:
//
//   - "" → map kosong non-nil, tanpa error.
//   - Pasangan dipisah ';' yang tidak di-escape; key dan value dipisah '='
//     PERTAMA yang tidak di-escape. '=' berikutnya yang tidak di-escape → error.
//   - Escape yang valid hanya `\\`, `\;`, `\=`. Backslash diikuti karakter lain,
//     atau backslash di akhir string → error.
//   - Pasangan tanpa '=' (termasuk pasangan kosong, mis. "a=1;;b=2") → error.
//   - Key duplikat → error.
//   - Key dan value boleh kosong ("=" → map{"": ""}).
//
// Properti yang diuji fuzz target: ParseKV(FormatKV(m)) == m untuk map apa pun,
// dan jika ParseKV(s) sukses dengan m2 maka ParseKV(FormatKV(m2)) == m2.
func ParseKV(s string) (map[string]string, error) {
	// TODO: implementasikan
	return nil, nil
}

// DecodeTLV adalah kebalikan EncodeTLV (lihat pendukung.go). Aturan:
//
//   - Input kosong → (nil, nil).
//   - Panjang dibaca dengan binary.Uvarint. Varint rusak/terpotong → error.
//   - Panjang > MaxValue → error. Panjang > sisa byte → error.
//   - TIDAK BOLEH panic dan TIDAK BOLEH mengalokasi berdasarkan panjang sebelum
//     panjang itu divalidasi (input jahat bisa mengklaim panjang 2^62).
//   - Value hasil decode harus SALINAN, bukan sub-slice dari b
//     (mengubah b setelah decode tidak boleh mengubah record).
func DecodeTLV(b []byte) ([]Record, error) {
	// TODO: implementasikan
	return nil, nil
}

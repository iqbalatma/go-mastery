// Package readerwriterlab berisi latihan untuk topik "io.Reader & io.Writer: Komposisi".
//
// Semua fungsi memakai stdlib saja. Package io, bufio, bytes, strings, compress/gzip,
// crypto/sha256, encoding/hex, dan errors boleh dipakai.
package readerwriterlab

import (
	"errors"
	"io"
)

// CountBytes membaca r sampai habis dan mengembalikan jumlah byte yang terbaca.
//
// Tulis loop Read sendiri (jangan pakai io.Copy atau io.ReadAll) supaya terbiasa
// dengan kontraknya:
//   - Read boleh mengembalikan data BERSAMA io.EOF: byte itu tetap dihitung.
//   - io.EOF berarti selesai dengan sukses → kembalikan (jumlah, nil).
//   - Error lain → kembalikan (jumlah byte yang sempat terbaca, err).
func CountBytes(r io.Reader) (int64, error) {
	// TODO: implementasikan
	return 0, nil
}

// ReadHeader membaca TEPAT n byte pertama dari r.
//
//   - Berhasil → (n byte, nil).
//   - r kosong sama sekali → (nil atau slice kosong, io.EOF).
//   - r habis setelah sebagian byte → (byte yang sempat terbaca, io.ErrUnexpectedEOF).
//
// Ingat: satu Read belum tentu mengisi buffer penuh.
func ReadHeader(r io.Reader, n int) ([]byte, error) {
	// TODO: implementasikan
	return nil, nil
}

// CountingReader membungkus R dan menghitung jumlah byte yang berhasil dibaca di N.
//
// Read harus mematuhi kontrak io.Reader: n dihitung apa pun err-nya, dan err
// (termasuk io.EOF) diteruskan apa adanya tanpa dibungkus.
type CountingReader struct {
	R io.Reader
	N int64
}

// Read membaca dari R dan menambah N.
func (c *CountingReader) Read(p []byte) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// WriteAndClose menulis data ke w lalu menutup w. Close SELALU dipanggil tepat sekali.
//
//   - Write gagal → kembalikan error Write (error Close diabaikan).
//   - Write berhasil tapi Close gagal → kembalikan error Close.
//   - Keduanya berhasil → nil.
func WriteAndClose(w io.WriteCloser, data []byte) error {
	// TODO: implementasikan
	return nil
}

// UploadWithChecksum menyalin seluruh src ke dst sambil menghitung SHA-256 dari
// byte yang disalin, dalam SATU kali baca (src tidak bisa dibaca ulang) dan secara
// streaming (jangan menampung seluruh src di memori).
//
// Kembalikan jumlah byte yang tersalin, checksum dalam hex huruf kecil (64 karakter),
// dan error. Jika terjadi error, checksum boleh string kosong.
func UploadWithChecksum(dst io.Writer, src io.Reader) (int64, string, error) {
	// TODO: implementasikan
	return 0, "", nil
}

// ErrTooLarge dikembalikan reader dari LimitStrict saat data melebihi batas.
var ErrTooLarge = errors.New("data melebihi batas")

// LimitStrict mengembalikan reader yang meneruskan paling banyak max byte dari r.
//
// Bedanya dengan io.LimitReader: jika r ternyata punya LEBIH dari max byte, reader
// mengembalikan ErrTooLarge (bukan io.EOF diam-diam). Jika r punya tepat max byte
// atau kurang, reader berakhir dengan io.EOF biasa.
//
//   - Tidak boleh meneruskan lebih dari max byte ke pemanggil.
//   - Setelah ErrTooLarge, Read berikutnya juga mengembalikan (0, ErrTooLarge).
func LimitStrict(r io.Reader, max int64) io.Reader {
	// TODO: implementasikan
	return nil
}

// PrefixWriter menambahkan prefix di awal SETIAP baris yang ditulis ke w.
//
//   - Satu baris boleh terbelah ke beberapa panggilan Write; hasilnya harus sama
//     dengan menulis semuanya sekaligus.
//   - Prefix ditulis saat byte pertama sebuah baris datang (bukan saat '\n' datang),
//     jadi Write("a") menghasilkan "<prefix>a" walaupun belum ada '\n'.
//   - Write yang sukses mengembalikan (len(p), nil), BUKAN jumlah byte yang ditulis ke w.
//   - Jangan mengubah isi p.
//
// Boleh menambah field baru di struct ini.
type PrefixWriter struct {
	w      io.Writer
	prefix string
}

// NewPrefixWriter membuat PrefixWriter yang menulis ke w.
func NewPrefixWriter(w io.Writer, prefix string) *PrefixWriter {
	// TODO: implementasikan
	return &PrefixWriter{}
}

// Write menulis p ke w dengan prefix di setiap awal baris.
func (pw *PrefixWriter) Write(p []byte) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// GzipStream mengembalikan reader yang menghasilkan versi gzip dari src, secara
// streaming dengan io.Pipe dan goroutine (jangan menampung hasil di bytes.Buffer).
//
//   - Jika membaca src gagal, pembaca hasil harus menerima error itu (bukan io.EOF).
//   - Jika pemanggil Close sebelum selesai membaca, goroutine di belakang harus berhenti
//     (tidak boleh bocor).
func GzipStream(src io.Reader) io.ReadCloser {
	// TODO: implementasikan
	return nil
}

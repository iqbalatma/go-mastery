// Package tablelab berisi latihan untuk topik "Table-Driven Test & Subtest Paralel".
//
// Beberapa soal memintamu menulis TABEL KASUS UJI (bukan implementasi).
// Test memeriksa bahwa tabelmu benar dan cukup tajam untuk menangkap
// implementasi buggy di pendukung.go. Soal lain memintamu menulis test helper
// atau meniru cara kerja package testing.
package tablelab

import (
	"testing"
	"time"
)

// TabelAbs mengembalikan tabel kasus uji untuk Abs.
//
//   - Setiap Want harus benar (sama dengan Abs(Input)).
//   - Tabel harus membuat SETIAP fungsi di VarianAbs gagal minimal di satu kasus.
func TabelAbs() []KasusAbs {
	// TODO: implementasikan
	return nil
}

// SamaDengan adalah test helper: jika got != want, laporkan kegagalan dengan
// t.Errorf (test TETAP lanjut) dan pesan yang memuat nilai got dan want.
// Panggil t.Helper() supaya nomor baris di laporan menunjuk ke pemanggil.
func SamaDengan[T comparable](t testing.TB, got, want T) {
	// TODO: implementasikan
}

// TanpaError adalah test helper: jika err != nil, hentikan test dengan
// t.Fatalf (pesan memuat err). Panggil t.Helper().
func TanpaError(t testing.TB, err error) {
	// TODO: implementasikan
}

// TabelSlug mengembalikan tabel kasus uji untuk Slugify.
//
//   - Setiap Nama tidak boleh kosong, tidak boleh mengandung spasi, dan harus unik
//     (supaya nama subtest mudah dipanggil dengan -run dan tidak diberi akhiran #01).
//   - Setiap Want harus sama dengan Slugify(Input).
//   - Tabel harus membuat SETIAP fungsi di VarianSlug gagal minimal di satu kasus.
func TabelSlug() []KasusSlug {
	// TODO: implementasikan
	return nil
}

// Config adalah konfigurasi yang dibandingkan di Soal 2.
type Config struct {
	Nama       string
	Port       int
	Tags       []string          // urutan penting
	Labels     map[string]string // urutan tidak relevan (map)
	DibuatPada time.Time
	Timeout    time.Duration
}

// SamaConfig melaporkan apakah a dan b "sama secara makna":
//
//   - Nama, Port, Timeout sama persis.
//   - Tags: isi dan urutan sama. Slice nil dianggap sama dengan slice kosong.
//   - Labels: isi sama. Map nil dianggap sama dengan map kosong.
//   - DibuatPada: menunjuk INSTANT yang sama (time.Time.Equal), meskipun
//     zona waktunya berbeda atau salah satunya membawa monotonic clock.
//
// JANGAN pakai reflect.DeepEqual untuk keseluruhan struct (ia salah untuk aturan di atas).
func SamaConfig(a, b Config) bool {
	// TODO: implementasikan
	return false
}

// MulaiWorker adalah test helper yang menjalankan w.Run di goroutine baru
// memakai t.Context(), lalu mendaftarkan t.Cleanup yang:
//
//   - MENUNGGU sampai Run benar-benar selesai (jangan biarkan goroutine bocor
//     melewati umur test), lalu
//   - memanggil t.Errorf jika Run mengembalikan error non-nil.
//
// Panggil t.Helper(). Ingat: t.Context() dibatalkan tepat SEBELUM fungsi Cleanup dijalankan.
func MulaiWorker(t testing.TB, w *Worker) {
	// TODO: implementasikan
}

// NamaSubtest meniru cara t.Run menamai subtest. Untuk setiap nama di names
// (dipanggil berurutan di bawah parent yang sama), kembalikan nama akhir
// subtest TANPA prefix parent. Aturan:
//
//   - Karakter spasi (unicode, mis. ' ', '\t', '\n') diganti '_'.
//   - Karakter yang tidak printable (strconv.IsPrint false) diganti bentuk escape
//     Go-nya tanpa tanda kutip, mis. "\x00" menjadi `\x00`.
//   - Nama yang sudah pernah dipakai diberi akhiran "#01", "#02", dst.
//     Nama kosong menjadi "#00", lalu "#01", dst.
//
// Contoh: ["a b", "x", "x", ""] → ["a_b", "x", "x#01", "#00"].
// (Kasus tepi seperti nama yang sudah berakhiran "#01" tidak diuji.)
func NamaSubtest(names []string) []string {
	// TODO: implementasikan
	return nil
}

// CocokRun melaporkan apakah test dengan nama lengkap nama (mis. "TestX/kasus_a")
// akan DIJALANKAN oleh `go test -run pola`. Aturan (meniru package testing):
//
//   - pola dipecah oleh '/' menjadi elemen per level; '|' di level teratas memisahkan
//     alternatif. '/' dan '|' di dalam [...] atau (...) tidak memecah, dan karakter
//     setelah '\' tidak pernah dianggap pemisah.
//   - Spasi di setiap elemen pola diganti '_' (sama seperti nama subtest).
//   - nama dipecah oleh '/'. Level ke-i nama dicocokkan dengan elemen ke-i pola
//     memakai regexp TANPA anchor (regexp.MatchString). Level yang tidak punya
//     elemen pola selalu cocok; elemen pola yang tidak punya level juga diabaikan.
//   - Dengan alternatif, cukup satu alternatif yang cocok.
//   - Pola kosong cocok dengan semua nama. Regexp tidak valid → false.
func CocokRun(pola, nama string) bool {
	// TODO: implementasikan
	return false
}

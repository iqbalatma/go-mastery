// Package wraplab berisi latihan untuk topik "Wrapping, errors.Is/As & errors.Join".
//
// Aturan main: di Soal 1, Soal 4, dan Soal 5 JANGAN memanggil errors.Is, errors.As,
// errors.AsType, atau errors.Unwrap. Tujuannya memahami cara kerja penelusurannya.
// Di soal lain, semua isi package errors dan fmt boleh dipakai.
package wraplab

// CekUmur memvalidasi umur.
//
//   - 0 <= umur <= 150 → kembalikan nil.
//   - Selain itu → kembalikan error dengan pesan PERSIS "umur tidak valid: <umur>",
//     misalnya "umur tidak valid: -3".
func CekUmur(umur int) error {
	// TODO: implementasikan
	return nil
}

// Bungkus menambahkan konteks op ke err.
//
//   - err == nil → kembalikan nil (JANGAN membungkus nil).
//   - Selain itu → error baru dengan pesan "<op>: <pesan err>" yang tetap membungkus err,
//     sehingga errors.Is(hasil, err) bernilai true dan errors.Unwrap(hasil) == err.
func Bungkus(op string, err error) error {
	// TODO: implementasikan
	return nil
}

// Rantai mengembalikan pesan (Error()) setiap error di sepanjang rantai Unwrap() error,
// dimulai dari err itu sendiri, dari luar ke dalam.
//
//   - err == nil → nil.
//   - Berhenti ketika sebuah error tidak punya method Unwrap() error, atau Unwrap()-nya
//     mengembalikan nil. Error dengan Unwrap() []error (misalnya hasil errors.Join)
//     dianggap ujung rantai: pesannya dicatat, tapi tidak ditelusuri lebih dalam.
//   - Jangan memanggil errors.Unwrap. Pakai type assertion.
func Rantai(err error) []string {
	// TODO: implementasikan
	return nil
}

// NotFoundError menandakan resource dengan ID tertentu tidak ditemukan.
//
// Error() mengembalikan "<Resource> <ID> tidak ditemukan", misalnya "user 42 tidak ditemukan".
// Is(target) mengembalikan true jika target adalah ErrNotFound, sehingga
// errors.Is(err, ErrNotFound) bekerja untuk *NotFoundError (meskipun dibungkus).
type NotFoundError struct {
	Resource string
	ID       string
}

// Error mengimplementasikan interface error.
func (e *NotFoundError) Error() string {
	// TODO: implementasikan
	return ""
}

// Is menyatakan bahwa *NotFoundError setara dengan ErrNotFound.
func (e *NotFoundError) Is(target error) bool {
	// TODO: implementasikan
	return false
}

// ValidasiPendaftaran memeriksa semua field r dan mengembalikan SEMUA kesalahan sekaligus,
// digabung dengan errors.Join. Setiap kesalahan berupa *FieldError (lihat pendukung.go),
// dengan urutan pemeriksaan: nama, email, umur.
//
//   - Nama kosong          → &FieldError{"nama", "wajib diisi"}
//   - Email kosong         → &FieldError{"email", "wajib diisi"}
//   - Email tanpa "@"      → &FieldError{"email", "format tidak valid"}
//   - Umur < 17            → &FieldError{"umur", "minimal 17"}
//
// Jika semua valid, kembalikan nil.
func ValidasiPendaftaran(r Pendaftaran) error {
	// TODO: implementasikan
	return nil
}

// Walk menelusuri pohon error dengan urutan yang SAMA dengan errors.Is:
// depth-first, pre-order (simpul dulu, lalu anak-anaknya dari kiri ke kanan).
//
//   - fn dipanggil untuk setiap simpul. Jika fn mengembalikan false, penelusuran
//     BERHENTI total (tidak ada simpul lain yang dikunjungi).
//   - err == nil → fn tidak dipanggil sama sekali.
//   - Anak nil (dari Unwrap() error atau di dalam Unwrap() []error) dilewati.
//   - Jangan memanggil errors.Unwrap/Is/As.
func Walk(err error, fn func(error) bool) {
	// TODO: implementasikan
}

// Is adalah implementasi ulang errors.Is milikmu sendiri, dengan perilaku yang sama:
//
//   - err == nil atau target == nil → kembalikan err == target.
//   - Sebuah simpul cocok jika (a) tipe target comparable DAN simpul == target, atau
//     (b) simpul punya method Is(error) bool yang mengembalikan true untuk target.
//   - Telusuri Unwrap() error dan Unwrap() []error secara depth-first.
//   - Tidak boleh panic untuk target yang tidak comparable (misalnya tipe berbasis slice).
//     Petunjuk: reflect.TypeOf(target).Comparable().
//
// Jangan memanggil errors.Is di dalamnya.
func Is(err, target error) bool {
	// TODO: implementasikan
	return false
}

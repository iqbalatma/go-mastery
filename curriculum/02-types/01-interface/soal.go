// Package ifacelab berisi latihan untuk topik
// "Interface dari Dalam: itab, Dynamic Dispatch & nil Interface".
//
// Tipe pendukung (Status, User, ValidationError, Akun, ...) ada di pendukung.go.
package ifacelab

import "errors"

// ===== Pemanasan 1 =====

// Describe mendeskripsikan isi v dengan type switch:
//
//   - nil (interface kosong)    → "nil"
//   - int                       → "int 42"
//   - string                    → `string "halo"` (pakai %q)
//   - bool                      → "bool true"
//   - []int                     → "[]int len=3"
//   - tipe lain yang memenuhi fmt.Stringer → "stringer " + hasil String()
//   - selain itu                → "lain " + nama tipe (%T), misalnya "lain float64"
func Describe(v any) string {
	// TODO: implementasikan
	return ""
}

// ===== Pemanasan 2 =====

// Bangun adalah bentuk dua dimensi yang bisa dihitung luasnya.
type Bangun interface {
	Luas() float64
}

// Persegi dengan panjang sisi Sisi.
type Persegi struct{ Sisi float64 }

// Lingkaran dengan jari-jari R.
type Lingkaran struct{ R float64 }

// Compile-time assertion: build gagal jika Persegi/Lingkaran tidak memenuhi Bangun.
var (
	_ Bangun = Persegi{}
	_ Bangun = Lingkaran{}
)

// Luas persegi = Sisi * Sisi.
func (p Persegi) Luas() float64 {
	// TODO: implementasikan
	return 0
}

// Luas lingkaran = math.Pi * R * R.
func (l Lingkaran) Luas() float64 {
	// TODO: implementasikan
	return 0
}

// TotalLuas menjumlahkan luas semua bangun. Slice kosong → 0.
func TotalLuas(bs []Bangun) float64 {
	// TODO: implementasikan
	return 0
}

// ===== Soal 1 =====

// Validate memeriksa u dengan cekNama, cekEmail, lalu cekUmur (urutan ini),
// dan mengembalikan kegagalan PERTAMA sebagai error.
// Jika semua lolos, hasilnya harus benar-benar nil (err == nil bernilai true).
func Validate(u User) error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// Kemampuan mengembalikan nama interface yang dipenuhi v, dengan urutan:
// "fmt.Stringer", "error", "Penamaan", "PengubahNama".
// Jika tidak ada (atau v nil), kembalikan slice kosong non-nil.
func Kemampuan(v any) []string {
	// TODO: implementasikan
	return nil
}

// ===== Soal 3 =====

// IsNil melaporkan apakah v "kosong": interface nil, ATAU interface yang berisi
// pointer/map/slice/chan/func/interface bernilai nil.
// Untuk tipe yang tidak bisa nil (int, string, struct, array, ...), hasilnya false.
func IsNil(v any) bool {
	// TODO: implementasikan
	return false
}

// ===== Soal 4 =====

// ErrNotComparable dikembalikan SafeEqual jika perbandingan a == b akan panic.
var ErrNotComparable = errors.New("ifacelab: tipe tidak comparable")

// SafeEqual membandingkan a dan b dengan semantik == pada interface, tetapi
// TIDAK PERNAH panic. Jika a == b akan panic (tipe dinamis tidak comparable),
// kembalikan (false, ErrNotComparable). Selain itu kembalikan (a == b, nil).
func SafeEqual(a, b any) (bool, error) {
	// TODO: implementasikan
	return false, nil
}

// ===== Soal 5 =====

// Dispatcher memilih handler berdasarkan tipe dinamis sebuah nilai.
// Zero value harus langsung bisa dipakai.
//
// Aturan Dispatch(v):
//  1. Jika ada handler yang didaftarkan untuk tipe dinamis v PERSIS, pakai itu.
//  2. Jika tidak, periksa handler yang didaftarkan untuk tipe INTERFACE, sesuai
//     urutan pendaftaran; pakai yang pertama yang dipenuhi tipe dinamis v.
//  3. Jika tidak ada yang cocok, atau v nil, kembalikan ("", false).
//
// Mendaftarkan tipe yang sama dua kali mengganti handler lama (posisinya tetap).
type Dispatcher struct {
	// TODO: tambahkan field yang dibutuhkan
}

// Register mendaftarkan fn sebagai handler untuk tipe T.
func Register[T any](d *Dispatcher, fn func(T) string) {
	// TODO: implementasikan
}

// Dispatch menjalankan handler yang cocok untuk v.
func (d *Dispatcher) Dispatch(v any) (string, bool) {
	// TODO: implementasikan
	return "", false
}

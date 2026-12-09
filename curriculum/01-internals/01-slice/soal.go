// Package slicelab berisi latihan untuk topik "Slice: Header, Backing Array & append".
//
// Aturan main: JANGAN pakai package "slices" (atau "golang.org/x/exp/slices").
// Tujuannya memahami mekanismenya. Built-in append, copy, clear, make boleh dipakai.
package slicelab

// Duplicate mengembalikan salinan s yang benar-benar terpisah:
// mengubah hasilnya tidak boleh mengubah s, dan sebaliknya.
// Input kosong (atau nil) → kembalikan slice dengan len 0.
func Duplicate(s []int) []int {
	// TODO: implementasikan
	return nil
}

// AddToAll menambahkan n ke SETIAP elemen s, langsung di slice milik pemanggil.
// Fungsi ini tidak mengembalikan apa pun: perubahan harus terlihat oleh pemanggil.
func AddToAll(s []int, n int) {
	// TODO: implementasikan
}

// RemoveAt menghapus elemen di index i dengan urutan tetap terjaga.
//
//   - Kerjakan in-place: boleh mengubah backing array milik s, tapi tidak boleh alokasi.
//   - Jika i di luar rentang [0, len(s)), kembalikan s apa adanya.
func RemoveAt(s []int, i int) []int {
	// TODO: implementasikan
	return nil
}

// Insert menyisipkan v di posisi i (0 <= i <= len(s)), sehingga hasil[i] == v.
//
//   - Jika cap(s) masih cukup, JANGAN alokasi: pakai backing array yang ada.
//   - Jika i di luar rentang [0, len(s)], kembalikan s apa adanya.
func Insert(s []int, i int, v int) []int {
	// TODO: implementasikan
	return nil
}

// SafeAppend mengembalikan slice berisi s diikuti vs.
//
// Syarat: backing array milik pemanggil TIDAK BOLEH tertulis sama sekali, meskipun
// cap(s) > len(s). Dua panggilan SafeAppend dengan s yang sama tidak boleh saling menimpa.
func SafeAppend(s []int, vs ...int) []int {
	// TODO: implementasikan
	return nil
}

// Chunk membagi s menjadi potongan berukuran size (potongan terakhir boleh lebih pendek).
//
//   - Zero-copy: setiap potongan HARUS berbagi backing array dengan s (jangan salin elemen).
//   - Aman: append ke sebuah potongan TIDAK BOLEH menimpa elemen potongan berikutnya.
//   - size <= 0 atau s kosong → kembalikan nil.
func Chunk(s []int, size int) [][]int {
	// TODO: implementasikan
	return nil
}

// Compact menghapus elemen duplikat yang BERURUTAN, in-place, tanpa alokasi.
// Contoh: [1 1 2 2 2 1 3 3] → [1 2 1 3].
//
// Syarat tambahan: elemen di backing array setelah panjang baru (s[len(hasil):len(s)])
// harus di-set ke zero value, supaya pointer yang dibuang bisa di-GC.
func Compact[T comparable](s []T) []T {
	// TODO: implementasikan
	return nil
}

// Stack adalah stack LIFO generik yang zero value-nya siap dipakai.
//
// Simpan elemen di field items (test memeriksanya langsung). Syarat:
//   - Pop mengembalikan (zero, false) bila kosong.
//   - Slot yang di-Pop harus di-set ke zero value (hindari memory leak).
//   - Shrink: setelah Pop, jika cap(items) > 64 dan len(items) <= cap(items)/4,
//     pindahkan isi ke backing array baru dengan cap = cap(items)/2.
type Stack[T any] struct {
	items []T
}

// Push menambahkan v ke puncak stack.
func (s *Stack[T]) Push(v T) {
	// TODO: implementasikan
}

// Pop mengambil elemen teratas.
func (s *Stack[T]) Pop() (T, bool) {
	// TODO: implementasikan
	var zero T
	return zero, false
}

// Len mengembalikan jumlah elemen.
func (s *Stack[T]) Len() int {
	// TODO: implementasikan
	return 0
}

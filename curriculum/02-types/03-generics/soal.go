// Package genericlab berisi latihan untuk topik
// "Generics: Constraint, Type Set & Kapan Tidak Memakainya".
//
// Aturan main: jangan pakai package "slices" dan "maps" untuk fungsi yang
// diminta (kecuali disebut boleh). "sort"/"slices.Sort" boleh untuk Sorted.
package genericlab

import (
	"cmp"
	"time"
)

// ===== Pemanasan 1 =====

// Filter mengembalikan slice BARU berisi elemen xs yang membuat keep bernilai true,
// dengan urutan tetap. xs tidak boleh diubah sama sekali.
func Filter[T any](xs []T, keep func(T) bool) []T {
	// TODO: implementasikan
	return nil
}

// ===== Pemanasan 2 =====

// MaxOf mengembalikan elemen terbesar di xs dan true.
// Jika xs kosong, kembalikan zero value T dan false.
func MaxOf[T cmp.Ordered](xs []T) (T, bool) {
	// TODO: implementasikan
	var zero T
	return zero, false
}

// ===== Soal 1 =====

// GroupBy mengelompokkan xs berdasarkan key(x). Urutan elemen di dalam setiap
// grup sama dengan urutan di xs. Selalu kembalikan map non-nil.
func GroupBy[T any, K comparable](xs []T, key func(T) K) map[K][]T {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// Dedup mengembalikan slice BARU bertipe S (bukan []E!) berisi elemen unik s,
// mempertahankan kemunculan PERTAMA dan urutannya. s tidak boleh diubah.
// Contoh: IDs{3, 1, 3, 2, 1} → IDs{3, 1, 2}.
func Dedup[S ~[]E, E comparable](s S) S {
	// TODO: implementasikan
	var zero S
	return zero
}

// ===== Soal 3 =====

// Set adalah himpunan generik. Zero value harus langsung bisa dipakai.
type Set[T comparable] struct {
	// TODO: tambahkan field
}

// Add menambahkan satu atau lebih elemen.
func (s *Set[T]) Add(vs ...T) {
	// TODO: implementasikan
}

// Has melaporkan apakah v ada di himpunan.
func (s *Set[T]) Has(v T) bool {
	// TODO: implementasikan
	return false
}

// Remove menghapus v (tidak apa-apa jika v tidak ada).
func (s *Set[T]) Remove(v T) {
	// TODO: implementasikan
}

// Len mengembalikan jumlah elemen.
func (s *Set[T]) Len() int {
	// TODO: implementasikan
	return 0
}

// Intersect mengembalikan Set BARU berisi elemen yang ada di a DAN b.
// a dan b tidak boleh berubah.
func Intersect[T comparable](a, b *Set[T]) *Set[T] {
	// TODO: implementasikan
	return nil
}

// Sorted mengembalikan semua elemen s terurut menaik, sebagai slice non-nil.
// Kenapa ini fungsi dan bukan method? Karena method Set[T] tidak bisa memperketat
// constraint T menjadi cmp.Ordered (dan tidak boleh punya type parameter sendiri).
func Sorted[T cmp.Ordered](s *Set[T]) []T {
	// TODO: implementasikan
	return nil
}

// ===== Soal 4 =====

// TextUnmarshaler adalah constraint "pointer ke T yang punya UnmarshalText".
// Contoh tipe stdlib yang cocok: netip.Addr (*netip.Addr punya UnmarshalText),
// time.Time (*time.Time punya UnmarshalText).
type TextUnmarshaler[T any] interface {
	*T
	UnmarshalText(text []byte) error
}

// DecodeAll mengubah setiap string di raw menjadi T memakai UnmarshalText.
// Jika elemen ke-i gagal, kembalikan nil dan error
// fmt.Errorf("elemen %d: %w", i, err).
// Pemanggil cukup menulis DecodeAll[netip.Addr](raw); PT disimpulkan.
func DecodeAll[T any, PT TextUnmarshaler[T]](raw []string) ([]T, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 5 =====

// Cache adalah cache key-value generik dengan TTL yang aman untuk banyak goroutine.
type Cache[K comparable, V any] struct {
	// TODO: tambahkan field
}

// NewCache membuat cache. Entri kadaluarsa jika now() - waktuSet >= ttl.
// Jika now nil, pakai time.Now.
func NewCache[K comparable, V any](ttl time.Duration, now func() time.Time) *Cache[K, V] {
	// TODO: implementasikan
	return nil
}

// Set menyimpan v untuk k (menimpa nilai lama dan mereset waktunya).
func (c *Cache[K, V]) Set(k K, v V) {
	// TODO: implementasikan
}

// Get mengembalikan nilai untuk k jika ada dan belum kadaluarsa.
// Entri kadaluarsa dihapus dan dianggap tidak ada (zero value, false).
func (c *Cache[K, V]) Get(k K) (V, bool) {
	// TODO: implementasikan
	var zero V
	return zero, false
}

// GetOrLoad mengembalikan nilai k jika ada. Jika tidak, panggil load(k):
// sukses → simpan dan kembalikan; error → JANGAN simpan, kembalikan error.
// Untuk key yang belum ada, banyak goroutine yang memanggil GetOrLoad bersamaan
// hanya boleh memicu SATU pemanggilan load.
func (c *Cache[K, V]) GetOrLoad(k K, load func(K) (V, error)) (V, error) {
	// TODO: implementasikan
	var zero V
	return zero, nil
}

// Len mengembalikan jumlah entri yang belum kadaluarsa.
func (c *Cache[K, V]) Len() int {
	// TODO: implementasikan
	return 0
}

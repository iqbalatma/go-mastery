package maplab

import "errors"

// ===== Pemanasan 1 =====

// HitungKata menghitung berapa kali setiap kata muncul di words.
// Contoh: ["go", "rust", "go"] → map[go:2 rust:1].
// Selalu kembalikan map non-nil, termasuk untuk input kosong/nil.
func HitungKata(words []string) map[string]int {
	// TODO: implementasikan
	return nil
}

// ===== Pemanasan 2 =====

// HargaBarang mengembalikan harga item dan apakah item terdaftar di prices.
// Barang dengan harga 0 tetap terdaftar (contoh: barang promo gratis).
// prices boleh nil; jangan panic.
func HargaBarang(prices map[string]int, item string) (int, bool) {
	// TODO: implementasikan
	return 0, false
}

// ===== Soal 1 =====

// GroupByLength mengelompokkan kata berdasarkan panjangnya (dalam byte).
// Urutan kata di dalam tiap grup harus sama dengan urutan di input.
// Selalu kembalikan map non-nil, termasuk untuk input kosong/nil.
func GroupByLength(words []string) map[int][]string {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// Account adalah saldo sebuah akun.
type Account struct {
	Owner   string
	Balance int
}

// Deposit menambahkan amount ke saldo akun id di dalam map accounts.
// Kembalikan false (tanpa panic, tanpa membuat entry baru) jika akun tidak ada
// atau accounts nil. Kembalikan true jika berhasil.
func Deposit(accounts map[string]Account, id string, amount int) bool {
	// TODO: implementasikan
	return false
}

// ===== Soal 3 =====

// WordCount adalah pasangan kata dan jumlah kemunculannya.
type WordCount struct {
	Word  string
	Count int
}

// TopWords mengembalikan k kata paling sering di text.
// Kata dipisah dengan strings.Fields dan dibandingkan secara lowercase.
// Urutan: Count menurun, lalu Word menaik (alfabetis) jika Count sama.
// Jika k <= 0 kembalikan slice kosong; jika k > jumlah kata unik, kembalikan semua.
func TopWords(text string, k int) []WordCount {
	// TODO: implementasikan
	return nil
}

// ===== Soal 4 =====

// ErrDuplicateValue dikembalikan Invert jika dua key memiliki value yang sama.
var ErrDuplicateValue = errors.New("maplab: duplicate value")

// Invert menukar key dan value: map[k]v menjadi map[v]k.
// Jika ada value duplikat, kembalikan nil dan error yang membungkus
// ErrDuplicateValue (bisa dicek dengan errors.Is). Input nil/kosong
// menghasilkan map kosong non-nil.
func Invert(m map[string]string) (map[string]string, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 5 =====

// Union mengembalikan gabungan unik dari a dan b, terurut menaik.
// Selalu non-nil.
func Union(a, b []int) []int {
	// TODO: implementasikan
	return nil
}

// Intersection mengembalikan elemen unik yang ada di a DAN b, terurut menaik.
// Selalu non-nil.
func Intersection(a, b []int) []int {
	// TODO: implementasikan
	return nil
}

// ===== Soal 6 =====

// Counter adalah penghitung per-key yang aman dipakai banyak goroutine.
// Zero value Counter harus langsung bisa dipakai (tanpa constructor).
type Counter struct {
	// TODO: tambahkan field yang dibutuhkan
}

// Inc menambah hitungan key sebesar 1.
func (c *Counter) Inc(key string) {
	// TODO: implementasikan
}

// Get mengembalikan hitungan key (0 jika belum ada).
func (c *Counter) Get(key string) int {
	// TODO: implementasikan
	return 0
}

// Snapshot mengembalikan salinan isi counter. Mengubah map hasil Snapshot
// tidak boleh mempengaruhi Counter.
func (c *Counter) Snapshot() map[string]int {
	// TODO: implementasikan
	return nil
}

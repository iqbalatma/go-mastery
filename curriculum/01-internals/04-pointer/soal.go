// Package pointerlab berisi latihan untuk topik
// "Value vs Pointer, Stack vs Heap & Escape Analysis".
//
// Baca latihan.md untuk spesifikasi lengkap tiap soal.
package pointerlab

// ============================================================
// Pemanasan 1 — Tukar nilai
// ============================================================

// Swap menukar nilai yang ditunjuk a dan b. a dan b tidak pernah nil.
// Contoh: x, y := 1, 2; Swap(&x, &y) → x == 2, y == 1.
func Swap(a, b *int) {
	// TODO: implementasikan
}

// ============================================================
// Pemanasan 2 — Ubah asli vs ubah salinan
// ============================================================

// Profile adalah data sederhana seorang pengguna.
type Profile struct {
	Name string
	Age  int
}

// Birthday menaikkan Age sebanyak 1 pada profile milik caller. p tidak pernah nil.
func Birthday(p *Profile) {
	// TODO: implementasikan
}

// WithName mengembalikan profile baru dengan Name diganti name.
// Profile milik caller TIDAK BOLEH berubah.
func WithName(p Profile, name string) Profile {
	// TODO: implementasikan
	return Profile{}
}

// ============================================================
// Soal 1 — Counter yang lupa ingatan
// ============================================================

// Counter menghitung sesuatu. Zero value-nya (Counter{}) harus langsung bisa dipakai.
//
// BUG: kode di bawah sudah "jalan" tapi hitungannya selalu 0.
// Perbaiki receiver-nya. Jangan ubah nama/signature method selain receiver.
type Counter struct {
	n int
}

// Inc menambah hitungan sebanyak 1.
// TODO: perbaiki — mutasi ini hilang.
func (c Counter) Inc() {
	c.n++
}

// Add menambah hitungan sebanyak delta.
// TODO: perbaiki — mutasi ini hilang.
func (c Counter) Add(delta int) {
	c.n += delta
}

// Value mengembalikan hitungan saat ini.
func (c Counter) Value() int {
	return c.n
}

// Incrementer dipenuhi oleh tipe yang bisa di-increment.
type Incrementer interface {
	Inc()
	Value() int
}

// ============================================================
// Soal 2 — Diskon yang tidak pernah diterapkan
// ============================================================

// Item adalah barang dengan harga dalam rupiah.
type Item struct {
	Name  string
	Price int
}

// ApplyDiscount mengurangi Price setiap item sebesar percent persen
// (dibulatkan ke bawah, pakai aritmetika integer: Price - Price*percent/100),
// langsung pada slice milik caller (in-place).
//
// BUG: loop di bawah tidak mengubah apa pun.
// TODO: perbaiki.
func ApplyDiscount(items []Item, percent int) {
	for _, it := range items {
		it.Price = it.Price - it.Price*percent/100
	}
}

// ============================================================
// Soal 3 — Pointer ke elemen slice
// ============================================================

// FindByName mengembalikan pointer ke elemen DI DALAM slice items yang Name-nya
// sama dengan name (kemunculan pertama), atau nil jika tidak ada.
// Mengubah item lewat pointer hasil harus mengubah items[i] milik caller.
// Tidak boleh ada alokasi heap.
func FindByName(items []Item, name string) *Item {
	// TODO: implementasikan
	return nil
}

// ============================================================
// Soal 4 — Tree yang aman untuk nil receiver
// ============================================================

// Tree adalah binary search tree berisi int.
// Pointer nil (*Tree)(nil) adalah tree kosong yang VALID:
// semua method harus bekerja pada receiver nil tanpa panic.
type Tree struct {
	Left, Right *Tree
	Val         int
}

// Insert menyisipkan v dan mengembalikan root tree (yang mungkin baru).
// Nilai duplikat diabaikan (tree tidak berubah).
// Contoh pemakaian: var t *Tree; t = t.Insert(5)
func (t *Tree) Insert(v int) *Tree {
	// TODO: implementasikan
	return t
}

// Contains melaporkan apakah v ada di tree.
func (t *Tree) Contains(v int) bool {
	// TODO: implementasikan
	return false
}

// Sum mengembalikan jumlah semua nilai di tree. Tree kosong → 0.
func (t *Tree) Sum() int {
	// TODO: implementasikan
	return 0
}

// Height mengembalikan tinggi tree: nil → 0, satu node → 1.
func (t *Tree) Height() int {
	// TODO: implementasikan
	return 0
}

// InOrder mengembalikan semua nilai terurut naik. Tree kosong → slice kosong (boleh nil).
func (t *Tree) InOrder() []int {
	// TODO: implementasikan
	return nil
}

// ============================================================
// Soal 5 — Roster dengan defensive copy
// ============================================================

// Roster menyimpan daftar nama dan metadata. State internalnya tidak boleh
// bisa diubah oleh caller kecuali lewat method Roster sendiri.
type Roster struct {
	names []string
	meta  map[string]string
}

// NewRoster membuat Roster dari names dan meta.
// Caller boleh mengubah names/meta setelah pemanggilan ini; Roster tidak boleh ikut berubah.
// meta boleh nil.
func NewRoster(names []string, meta map[string]string) *Roster {
	// TODO: implementasikan
	return &Roster{}
}

// Add menambah satu nama di akhir.
func (r *Roster) Add(name string) {
	// TODO: implementasikan
}

// Names mengembalikan daftar nama (urutan sesuai penambahan).
// Mengubah atau meng-append slice hasil tidak boleh memengaruhi Roster.
func (r *Roster) Names() []string {
	// TODO: implementasikan
	return nil
}

// Meta mengembalikan salinan metadata. Tidak pernah nil.
// Mengubah map hasil tidak boleh memengaruhi Roster.
func (r *Roster) Meta() map[string]string {
	// TODO: implementasikan
	return nil
}

// ============================================================
// Soal 6 — Serializer tanpa alokasi
// ============================================================

// AppendUser menambahkan representasi teks user ke akhir dst lalu mengembalikan
// slice hasil (seperti gaya strconv.AppendInt). Format persis:
//
//	id=<id> name=<name dalam quote Go> active=<true|false>
//
// Contoh: AppendUser(nil, 42, "budi", true) → `id=42 name="budi" active=true`
//
// Jika cap(dst) cukup, fungsi ini TIDAK BOLEH melakukan alokasi heap sama sekali.
func AppendUser(dst []byte, id int, name string, active bool) []byte {
	// TODO: implementasikan
	return dst
}

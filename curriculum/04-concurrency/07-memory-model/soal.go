// Package memmodellab berisi latihan untuk topik "Go Memory Model & happens-before".
//
// Semua test dijalankan dengan -race. Di topik ini race detector adalah "juri":
// kode yang hasilnya kebetulan benar tapi tidak punya relasi happens-before akan gagal.
// Yang boleh dipakai: channel, sync, sync/atomic, context. JANGAN memakai
// time.Sleep atau busy-wait pada variabel biasa sebagai "sinkronisasi".
package memmodellab

import "context"

// Tugas menjalankan sebuah fungsi di goroutine lain.
type Tugas struct {
	// TODO: tambahkan field yang kamu perlukan
}

// MulaiTugas menjalankan f di goroutine BARU dan langsung kembali (tidak menunggu f).
func MulaiTugas(f func()) *Tugas {
	// TODO: implementasikan
	return &Tugas{}
}

// Tunggu memblokir sampai f selesai. Semua tulisan yang dilakukan f harus
// terlihat oleh pemanggil setelah Tunggu kembali. Boleh dipanggil berkali-kali
// dan dari banyak goroutine.
func (t *Tugas) Tunggu() {
	// TODO: implementasikan
}

// Selesai melaporkan (tanpa memblokir) apakah f sudah selesai.
func (t *Tugas) Selesai() bool {
	// TODO: implementasikan
	return false
}

// Bendera adalah flag sekali-naik yang aman dibaca dari goroutine lain.
// Zero value = turun. Semua tulisan sebelum Naikkan() harus terlihat oleh
// goroutine yang melihat Naik() == true.
type Bendera struct {
	// TODO: tambahkan field yang kamu perlukan
}

// Naikkan menaikkan bendera.
func (b *Bendera) Naikkan() {
	// TODO: implementasikan
}

// Naik melaporkan apakah bendera sudah dinaikkan.
func (b *Bendera) Naik() bool {
	// TODO: implementasikan
	return false
}

// Lazy menyimpan nilai yang diinisialisasi malas (lazy), tepat sekali,
// walaupun Get dipanggil bersamaan dari banyak goroutine. Zero value siap pakai.
type Lazy[T any] struct {
	// TODO: tambahkan field yang kamu perlukan
}

// Get mengembalikan nilai. Pemanggilan pertama menjalankan init; pemanggilan
// berikutnya (termasuk yang bersamaan) TIDAK menjalankan init lagi dan
// menerima nilai yang sama, sudah terinisialisasi penuh.
func (l *Lazy[T]) Get(init func() T) T {
	// TODO: implementasikan
	var zero T
	return zero
}

// Konfig menyimpan konfigurasi yang sering dibaca dan jarang diganti.
// Zero value siap pakai (konfigurasi kosong).
//
// Pola yang diharapkan: map yang sudah diterbitkan TIDAK PERNAH diubah lagi.
// Simpan membuat salinan baru lalu menerbitkannya secara atomik.
type Konfig struct {
	// TODO: tambahkan field yang kamu perlukan
}

// Simpan mengganti seluruh konfigurasi dengan salinan m. Mengubah m setelah
// Simpan tidak boleh memengaruhi Konfig.
func (k *Konfig) Simpan(m map[string]string) {
	// TODO: implementasikan
}

// Ambil membaca satu kunci dari konfigurasi saat ini.
func (k *Konfig) Ambil(key string) (string, bool) {
	// TODO: implementasikan
	return "", false
}

// Snapshot mengembalikan konfigurasi saat ini sebagai satu kesatuan yang konsisten
// (semua kunci berasal dari Simpan yang sama). Pemanggil hanya boleh MEMBACA map ini.
// Konfig kosong → map dengan len 0 (boleh nil).
func (k *Konfig) Snapshot() map[string]string {
	// TODO: implementasikan
	return nil
}

// Maks melacak nilai maksimum yang pernah diamati, aman dipakai bersamaan,
// TANPA mutex (gunakan sync/atomic).
type Maks struct {
	// TODO: tambahkan field yang kamu perlukan
}

// NewMaks membuat Maks yang belum mengamati apa pun.
func NewMaks() *Maks {
	// TODO: implementasikan
	return &Maks{}
}

// Amati mencatat x. Nilai maksimum tidak boleh pernah turun.
func (m *Maks) Amati(x int64) {
	// TODO: implementasikan
}

// Nilai mengembalikan maksimum saat ini, atau math.MinInt64 jika belum ada yang diamati.
func (m *Maks) Nilai() int64 {
	// TODO: implementasikan
	return 0
}

// Future adalah hasil dari komputasi yang berjalan di background.
type Future[T any] struct {
	// TODO: tambahkan field yang kamu perlukan
}

// NewFuture menjalankan f (tepat sekali) di goroutine baru dan langsung kembali.
func NewFuture[T any](f func() (T, error)) *Future[T] {
	// TODO: implementasikan
	return &Future[T]{}
}

// Done mengembalikan channel yang ditutup saat f selesai.
func (f *Future[T]) Done() <-chan struct{} {
	// TODO: implementasikan
	return nil
}

// Get menunggu f selesai lalu mengembalikan hasilnya. Aman dipanggil
// berkali-kali dari banyak goroutine; semuanya menerima hasil yang sama.
func (f *Future[T]) Get() (T, error) {
	// TODO: implementasikan
	var zero T
	return zero, nil
}

// Tunggu seperti Get, tetapi berhenti menunggu jika ctx selesai lebih dulu
// dan mengembalikan (zero, ctx.Err()).
func (f *Future[T]) Tunggu(ctx context.Context) (T, error) {
	// TODO: implementasikan
	var zero T
	return zero, nil
}

// Antrean adalah antrean FIFO berkapasitas tetap untuk SATU produsen dan SATU
// konsumen (SPSC), tanpa mutex dan tanpa channel: gunakan sync/atomic untuk
// indeks dan slice biasa untuk data.
//
// Kontrak: Masukkan hanya dipanggil dari satu goroutine (produsen), dan
// Keluarkan hanya dari satu goroutine lain (konsumen).
type Antrean struct {
	// TODO: tambahkan field yang kamu perlukan
}

// NewAntrean membuat antrean yang menampung tepat kapasitas elemen (kapasitas >= 1).
func NewAntrean(kapasitas int) *Antrean {
	// TODO: implementasikan
	return &Antrean{}
}

// Masukkan menambahkan v di belakang. Kembalikan false jika penuh.
func (q *Antrean) Masukkan(v int) bool {
	// TODO: implementasikan
	return false
}

// Keluarkan mengambil elemen terdepan. Kembalikan (0, false) jika kosong.
func (q *Antrean) Keluarkan() (int, bool) {
	// TODO: implementasikan
	return 0, false
}

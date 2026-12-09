// Package synctestlab berisi latihan untuk topik
// "Menguji Kode Concurrent & Waktu (testing/synctest)".
//
// Semua kode di sini memakai package time BIASA (time.Now, time.After,
// time.NewTicker, time.AfterFunc). Test menjalankannya di dalam bubble
// synctest, sehingga "1 jam" selesai dalam mikrodetik dan hasilnya
// deterministik sampai ke nanodetik.
package synctestlab

import (
	"context"
	"errors"
	"time"
)

var (
	ErrTimeout = errors.New("timeout")
	ErrTutup   = errors.New("channel ditutup")
)

// TungguHasil menunggu satu nilai dari ch, maksimal selama timeout.
//
//   - Nilai diterima → (nilai, nil).
//   - ch ditutup → (0, ErrTutup).
//   - timeout lewat lebih dulu → (0, ErrTimeout).
//   - ctx selesai lebih dulu → (0, ctx.Err()).
//
// Pakai time.NewTimer dan hentikan timer-nya sebelum kembali.
func TungguHasil(ctx context.Context, ch <-chan int, timeout time.Duration) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// Heartbeat memanggil kirim(waktu) setiap interval (pakai time.NewTicker)
// sampai ctx selesai, lalu menghentikan ticker dan kembali. Panggilan pertama
// terjadi SETELAH satu interval (bukan langsung). Fungsi ini memblokir;
// pemanggil menjalankannya di goroutine sendiri.
func Heartbeat(ctx context.Context, interval time.Duration, kirim func(time.Time)) {
	// TODO: implementasikan
}

// Retry memanggil f sampai sukses atau sudah maks kali. Di antara percobaan
// ia menunggu dengan EXPONENTIAL BACKOFF: jeda, 2*jeda, 4*jeda, ...
// (percobaan pertama langsung). Jika ctx selesai saat menunggu, kembalikan
// ctx.Err(). Jika semua gagal, kembalikan error yang membungkus error terakhir
// (errors.Is harus bekerja). maks <= 0 diperlakukan sebagai 1.
func Retry(ctx context.Context, maks int, jeda time.Duration, f func() error) error {
	// TODO: implementasikan
	return nil
}

// Cache adalah cache string→string dengan TTL per entri. Aman concurrent.
type Cache struct {
	// tambahkan field yang kamu butuhkan
}

// NewCache membuat cache dengan TTL yang sama untuk semua entri.
func NewCache(ttl time.Duration) *Cache {
	// TODO: implementasikan
	return &Cache{}
}

// Set menyimpan (atau menimpa) k dengan masa berlaku ttl sejak time.Now().
func (c *Cache) Set(k, v string) {
	// TODO: implementasikan
}

// Get mengembalikan nilai k jika ada dan BELUM kedaluwarsa. Entri dianggap
// kedaluwarsa jika time.Now() >= waktu Set + ttl.
func (c *Cache) Get(k string) (string, bool) {
	// TODO: implementasikan
	return "", false
}

// Len mengembalikan jumlah entri yang TERSIMPAN (termasuk yang sudah
// kedaluwarsa tapi belum dibersihkan).
func (c *Cache) Len() int {
	// TODO: implementasikan
	return 0
}

// Bersihkan menghapus entri kedaluwarsa setiap interval (pakai ticker) sampai
// ctx selesai. Fungsi ini memblokir; pemanggil menjalankannya di goroutine.
func (c *Cache) Bersihkan(ctx context.Context, interval time.Duration) {
	// TODO: implementasikan
}

// Debouncer memanggil f SEKALI setelah tidak ada Trigger selama d.
// Contoh d=100ms: Trigger di t=0, 50ms, 90ms → f dipanggil sekali di t=190ms.
// Aman concurrent. Pakai time.AfterFunc atau goroutine + timer.
type Debouncer struct {
	// tambahkan field yang kamu butuhkan
}

// NewDebouncer membuat Debouncer.
func NewDebouncer(d time.Duration, f func()) *Debouncer {
	// TODO: implementasikan
	return &Debouncer{}
}

// Trigger (me-reset) hitung mundur d.
func (db *Debouncer) Trigger() {
	// TODO: implementasikan
}

// Stop membatalkan panggilan f yang masih tertunda (jika ada).
func (db *Debouncer) Stop() {
	// TODO: implementasikan
}

// Batcher mengumpulkan item dan memanggil flush dengan satu batch ketika:
//
//   - batch mencapai maks item, ATAU
//   - sudah lewat `tunggu` sejak item PERTAMA batch itu masuk, ATAU
//   - Tutup dipanggil (sisa item di-flush; batch kosong tidak di-flush).
//
// flush dipanggil dari SATU goroutine milik Batcher, berurutan. Urutan item
// dipertahankan. Tutup memblokir sampai flush terakhir selesai dan goroutine
// Batcher keluar. Tambah setelah Tutup tidak boleh dipanggil.
type Batcher struct {
	// tambahkan field yang kamu butuhkan
}

// NewBatcher membuat dan menjalankan Batcher.
func NewBatcher(maks int, tunggu time.Duration, flush func([]int)) *Batcher {
	// TODO: implementasikan
	return &Batcher{}
}

// Tambah memasukkan x ke batch (boleh memblokir sebentar).
func (b *Batcher) Tambah(x int) {
	// TODO: implementasikan
}

// Tutup mem-flush sisa item dan menunggu goroutine Batcher selesai.
func (b *Batcher) Tutup() {
	// TODO: implementasikan
}

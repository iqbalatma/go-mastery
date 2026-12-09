// Package doublelab berisi latihan untuk topik "Test Double Tanpa Library Mock".
//
// Di topik ini kamu MENULIS test double (stub, spy, fake) yang dipakai oleh
// test, plus satu klien HTTP dan satu service yang diuji dengan double.
package doublelab

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// ---------- Pemanasan 1: Stub ----------

// StubKurs adalah STUB untuk PenyediaKurs: selalu mengembalikan Rate dan Err
// apa adanya, apa pun argumennya.
type StubKurs struct {
	Rate float64
	Err  error
}

// Kurs mengembalikan s.Rate dan s.Err.
func (s StubKurs) Kurs(ctx context.Context, dari, ke string) (float64, error) {
	// TODO: implementasikan
	return 0, nil
}

// KursFunc adalah adapter fungsi → PenyediaKurs (pola seperti http.HandlerFunc):
// KursFunc(f).Kurs(ctx, a, b) memanggil f(ctx, a, b).
type KursFunc func(ctx context.Context, dari, ke string) (float64, error)

// Kurs memanggil f.
func (f KursFunc) Kurs(ctx context.Context, dari, ke string) (float64, error) {
	// TODO: implementasikan
	return 0, nil
}

// ---------- Pemanasan 2: Spy ----------

// SpyMailer adalah SPY untuk Mailer: ia merekam setiap email yang dikirim.
// Harus aman dipakai banyak goroutine (KirimMassal mengirim bersamaan).
//
// Jika Gagal[e.Ke] berisi error, Kirim mengembalikan error itu (email tetap
// direkam sebagai percobaan). Gagal boleh nil. Zero value siap pakai.
type SpyMailer struct {
	Gagal map[string]error
	// tambahkan field yang kamu butuhkan
}

// Kirim merekam e lalu mengembalikan Gagal[e.Ke] (nil jika tidak ada).
func (s *SpyMailer) Kirim(ctx context.Context, e Email) error {
	// TODO: implementasikan
	return nil
}

// Terkirim mengembalikan SALINAN semua email yang direkam, sesuai urutan panggilan.
func (s *SpyMailer) Terkirim() []Email {
	// TODO: implementasikan
	return nil
}

// ---------- Soal 1: Fake repository ----------

// FakeUserRepo adalah FAKE in-memory untuk UserRepo. Ia harus lolos contract
// test yang SAMA dengan SQLUserRepo (lihat kontrak di interface UserRepo).
type FakeUserRepo struct {
	// tambahkan field yang kamu butuhkan
}

// NewFakeUserRepo membuat FakeUserRepo kosong.
func NewFakeUserRepo() *FakeUserRepo {
	// TODO: implementasikan
	return &FakeUserRepo{}
}

func (r *FakeUserRepo) Simpan(ctx context.Context, u User) error {
	// TODO: implementasikan
	return nil
}

func (r *FakeUserRepo) Cari(ctx context.Context, email string) (User, error) {
	// TODO: implementasikan
	return User{}, nil
}

func (r *FakeUserRepo) Daftar(ctx context.Context) ([]User, error) {
	// TODO: implementasikan
	return nil, nil
}

func (r *FakeUserRepo) Hapus(ctx context.Context, email string) error {
	// TODO: implementasikan
	return nil
}

// ---------- Soal 2: Fake clock ----------

// FakeClock adalah Clock palsu yang waktunya hanya bergerak lewat Advance.
// Aman dipakai banyak goroutine.
type FakeClock struct {
	// tambahkan field yang kamu butuhkan
}

// NewFakeClock membuat FakeClock dengan waktu awal mulai.
func NewFakeClock(mulai time.Time) *FakeClock {
	// TODO: implementasikan
	return &FakeClock{}
}

// Now mengembalikan waktu palsu saat ini.
func (c *FakeClock) Now() time.Time {
	// TODO: implementasikan
	return time.Time{}
}

// After mengembalikan channel (buffer 1) yang menerima satu nilai saat waktu
// palsu mencapai Now()+d. Jika d <= 0, channel langsung terisi.
// Nilai yang dikirim adalah waktu jatuh temponya (Now() saat After dipanggil + d).
func (c *FakeClock) After(d time.Duration) <-chan time.Time {
	// TODO: implementasikan
	return nil
}

// Advance memajukan waktu sebesar d, lalu "menembakkan" semua timer yang jatuh
// temponya <= waktu baru, urut dari jatuh tempo paling awal.
func (c *FakeClock) Advance(d time.Duration) {
	// TODO: implementasikan
}

// Menunggu mengembalikan jumlah timer (dari After) yang belum ditembakkan.
// Test memakainya untuk menunggu sampai kode yang diuji sudah memanggil After.
func (c *FakeClock) Menunggu() int {
	// TODO: implementasikan
	return 0
}

// ---------- Soal 3: Klien HTTP (diuji dengan httptest sebagai fake API) ----------

// KlienKurs adalah implementasi PenyediaKurs yang memanggil API HTTP:
//
//	GET {BaseURL}/kurs?dari=USD&ke=IDR   →   200 {"kurs": 15500.5}
//
// Aturan:
//   - Query di-encode dengan benar (pakai url.Values).
//   - Request memakai ctx (pembatalan/timeout harus menghentikan request).
//   - Status selain 200 → error yang memuat kode status (mis. "503").
//   - Body bukan JSON valid, atau kurs <= 0 → error.
//   - HTTP nil → pakai http.DefaultClient. Body response selalu ditutup.
type KlienKurs struct {
	BaseURL string
	HTTP    *http.Client
}

// Kurs memanggil API kurs.
func (k *KlienKurs) Kurs(ctx context.Context, dari, ke string) (float64, error) {
	// TODO: implementasikan
	return 0, nil
}

// ---------- Soal 4: Service yang diuji dengan double ----------

// ErrEmailTidakValid dikembalikan Daftar untuk email tanpa '@'.
var ErrEmailTidakValid = errors.New("email tidak valid")

// Layanan pendaftaran user. Dependensinya interface kecil, jadi bisa diganti double.
type Layanan struct {
	Repo UserRepo
	Mail Mailer
	Jam  Clock
}

// Daftar mendaftarkan user baru. Aturan:
//
//  1. Normalisasi email: strings.TrimSpace lalu strings.ToLower.
//  2. Email tanpa '@' → ErrEmailTidakValid, TANPA menyentuh Repo atau Mail.
//  3. Simpan User{Email, Nama, DibuatPada: Jam.Now()}. Error dari Repo
//     dikembalikan (dibungkus boleh, errors.Is harus tetap bekerja), dan
//     dalam kasus itu email TIDAK dikirim.
//  4. Kirim Email{Ke: email, Subjek: "Selamat datang", Isi: "Halo <Nama>!"}.
//     Jika gagal, kembalikan error (errors.Is ke error Mailer harus bekerja).
//     User yang sudah tersimpan TIDAK dihapus.
func (l *Layanan) Daftar(ctx context.Context, email, nama string) error {
	// TODO: implementasikan
	return nil
}

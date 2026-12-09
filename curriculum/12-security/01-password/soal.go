// Package passwordlab berisi latihan untuk topik "Password Hashing & Constant-Time Compare".
//
// Paket yang boleh dipakai: stdlib (crypto/sha256, crypto/hmac, crypto/subtle,
// crypto/rand, encoding/base64, encoding/hex, ...) dan golang.org/x/crypto
// (bcrypt, argon2). JANGAN pakai math/rand untuk apa pun yang berhubungan dengan keamanan.
package passwordlab

import (
	"errors"
	"sync"
	"time"
)

// ===== Pemanasan 1 =====

// ErrPasswordTerlaluPanjang dikembalikan HashPassword bila password lebih dari 72 byte.
var ErrPasswordTerlaluPanjang = errors.New("password lebih dari 72 byte")

// HashPassword meng-hash password dengan bcrypt pada cost yang diberikan dan
// mengembalikan hash dalam bentuk string (contoh: "$2a$10$...").
//
//   - Password lebih dari 72 BYTE (bukan karakter) → ErrPasswordTerlaluPanjang
//     (cek errors.Is). Jangan diam-diam memotongnya.
//   - Error lain dari bcrypt (mis. cost di luar 4..31) diteruskan apa adanya.
func HashPassword(password string, cost int) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// CekPassword mengembalikan true jika password cocok dengan hash bcrypt.
// Hash yang rusak/bukan bcrypt → false (jangan panic).
func CekPassword(hash, password string) bool {
	// TODO: implementasikan
	return false
}

// ===== Pemanasan 2 =====

// SamaKonstan membandingkan dua rahasia (mis. API key) dalam waktu yang tidak
// bergantung pada posisi byte pertama yang berbeda. Jangan pakai == atau bytes.Equal.
func SamaKonstan(a, b string) bool {
	// TODO: implementasikan
	return false
}

// ===== Soal 1 =====

// ErrFormatHash dikembalikan bila string hash tidak bisa di-parse atau tidak didukung.
var ErrFormatHash = errors.New("format hash tidak valid")

// Argon2Params adalah parameter Argon2id.
type Argon2Params struct {
	Time      uint32 // jumlah iterasi (t)
	MemoryKiB uint32 // memori dalam KiB (m)
	Threads   uint8  // paralelisme (p)
	SaltLen   uint32 // panjang salt dalam byte
	KeyLen    uint32 // panjang hash keluaran dalam byte
}

// HashArgon2id meng-hash password dengan Argon2id memakai salt acak dari crypto/rand,
// lalu mengembalikan string berformat PHC:
//
//	$argon2id$v=19$m=<MemoryKiB>,t=<Time>,p=<Threads>$<salt>$<hash>
//
// salt dan hash di-encode dengan base64.RawStdEncoding (tanpa padding '=').
func HashArgon2id(password string, p Argon2Params) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// VerifikasiArgon2id mem-parse string hasil HashArgon2id, menghitung ulang hash
// dengan parameter & salt yang tersimpan di string itu, lalu membandingkan
// secara constant-time.
//
//   - Cocok → (true, nil). Tidak cocok → (false, nil).
//   - Format rusak, varian bukan "argon2id", atau versi bukan 19 → (false, error yang
//     membungkus ErrFormatHash).
func VerifikasiArgon2id(encoded, password string) (bool, error) {
	// TODO: implementasikan
	return false, nil
}

// ===== Soal 2 =====

// VerifikasiDanUpgrade dipakai saat login. Ia memeriksa password terhadap hash bcrypt.
//
//   - Hash rusak → (false, "", err).
//   - Password salah → (false, "", nil).
//   - Password benar dan cost hash < targetCost → (true, hashBaru, nil), dengan
//     hashBaru = bcrypt(password, targetCost). Pemanggil lalu menyimpan hashBaru.
//   - Password benar dan cost sudah >= targetCost → (true, "", nil).
func VerifikasiDanUpgrade(hash, password string, targetCost int) (ok bool, hashBaru string, err error) {
	// TODO: implementasikan
	return false, "", nil
}

// ===== Soal 3 =====

// HashDenganPepper meng-hash password dengan "pepper" (secret milik server yang
// TIDAK disimpan di database):
//
//	pre  := base64.StdEncoding(HMAC-SHA256(key=pepper, msg=password))  // 44 karakter
//	hash := bcrypt(pre, cost)
//
// Efek samping yang diinginkan: password lebih dari 72 byte tetap dibedakan penuh.
func HashDenganPepper(password string, pepper []byte, cost int) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// CekDenganPepper adalah pasangan HashDenganPepper.
func CekDenganPepper(hash, password string, pepper []byte) bool {
	// TODO: implementasikan
	return false
}

// ===== Soal 4 =====

// ErrLoginGagal adalah SATU-SATUNYA error yang boleh dikembalikan Login, baik
// untuk email tidak terdaftar maupun password salah.
var ErrLoginGagal = errors.New("email atau password salah")

// Autentikator memeriksa login terhadap Users (email → hash bcrypt).
//
// Compare dipakai untuk membandingkan hash dan password. Jika nil, pakai
// bcrypt.CompareHashAndPassword. (Test mengganti Compare untuk menghitung pemanggilan.)
//
// Autentikator harus aman dipakai dari banyak goroutine sekaligus.
type Autentikator struct {
	Users   map[string]string
	Compare func(hash, password []byte) error
}

// Login mengembalikan nil jika email terdaftar dan password cocok, selain itu ErrLoginGagal.
//
// Supaya penyerang tidak bisa menebak email mana yang terdaftar dari WAKTU respons,
// Compare harus dipanggil TEPAT SATU KALI di setiap Login, termasuk saat email tidak
// terdaftar. Pada kasus itu, bandingkan dengan sebuah hash bcrypt "dummy" yang valid.
func (a *Autentikator) Login(email, password string) error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 5 =====

// ErrTokenTidakValid: token tidak dikenal atau sudah pernah dipakai.
var ErrTokenTidakValid = errors.New("token reset tidak valid")

// ErrTokenKadaluarsa: token dikenal tapi waktunya sudah lewat.
var ErrTokenKadaluarsa = errors.New("token reset kadaluarsa")

type resetEntry struct {
	UserID     string
	Kadaluarsa time.Time
}

// ResetStore menyimpan token reset password. Anggap map data adalah tabel database:
// isinya bisa bocor lewat backup atau SQL injection, jadi token MENTAH tidak boleh
// disimpan di sana.
type ResetStore struct {
	mu   sync.Mutex
	ttl  time.Duration
	now  func() time.Time
	data map[string]resetEntry // key: hex(SHA-256(token)), BUKAN token mentah
}

// NewResetStore sudah jadi; kamu tidak perlu mengubahnya.
func NewResetStore(ttl time.Duration, now func() time.Time) *ResetStore {
	if now == nil {
		now = time.Now
	}
	return &ResetStore{ttl: ttl, now: now, data: make(map[string]resetEntry)}
}

// Buat membuat token reset untuk userID dan mengembalikan token mentah (untuk dikirim
// lewat email).
//
//   - Token minimal 128 bit acak dari crypto/rand (rand.Text() sudah cukup).
//   - Simpan di data dengan key hex(SHA-256(token)), kadaluarsa now()+ttl.
//   - Token lama milik userID yang sama dibatalkan (dihapus).
func (s *ResetStore) Buat(userID string) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// Pakai menukar token dengan userID. Token hanya bisa dipakai SEKALI.
//
//   - Tidak dikenal / sudah dipakai → ErrTokenTidakValid.
//   - now() >= Kadaluarsa → ErrTokenKadaluarsa (dan entry dihapus).
//   - Berhasil → (userID, nil) dan entry dihapus.
func (s *ResetStore) Pakai(token string) (string, error) {
	// TODO: implementasikan
	return "", nil
}

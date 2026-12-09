// Package sessionlab berisi latihan untuk topik "Session vs JWT: Trade-off & Implementasi".
//
// Semua soal cukup memakai stdlib: crypto/hmac, crypto/sha256, crypto/rand,
// encoding/base64, encoding/json, net/http. JWT ditulis manual supaya formatnya
// benar-benar dipahami. Di production, pakai library JWT yang terawat.
package sessionlab

import (
	"errors"
	"net/http"
	"sync"
	"time"
)

// ===== Pemanasan 1 =====

// BuatCookieSesi membuat cookie session yang aman:
//
//	Name "sid", Value id, Path "/", MaxAge = umur dalam detik (dibulatkan ke bawah),
//	HttpOnly true, Secure true, SameSite Lax.
//
// Domain TIDAK diisi (cookie hanya untuk host yang mengirimnya).
func BuatCookieSesi(id string, umur time.Duration) *http.Cookie {
	// TODO: implementasikan
	return nil
}

// ===== Pemanasan 2 =====

// BacaPayload men-decode bagian tengah (payload) sebuah JWT menjadi map, TANPA
// memverifikasi signature. Berguna untuk debugging, TIDAK untuk otorisasi.
//
// Token harus terdiri dari tepat 3 bagian dipisah '.', dan payload di-encode dengan
// base64url tanpa padding. Selain itu → error.
func BacaPayload(token string) (map[string]any, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 1 =====

type sesi struct {
	UserID     string
	Dibuat     time.Time
	TerakhirDi time.Time
}

// SessionStore menyimpan session opaque di server (seperti tabel sessions atau Redis).
//
//   - Idle timeout: session tidak dipakai selama >= idle → kadaluarsa.
//   - Absolute timeout: umur session >= absolut sejak Dibuat → kadaluarsa,
//     walaupun terus dipakai.
type SessionStore struct {
	mu      sync.Mutex
	idle    time.Duration
	absolut time.Duration
	now     func() time.Time
	data    map[string]*sesi
}

// NewSessionStore sudah jadi; kamu tidak perlu mengubahnya.
func NewSessionStore(idle, absolut time.Duration, now func() time.Time) *SessionStore {
	if now == nil {
		now = time.Now
	}
	return &SessionStore{idle: idle, absolut: absolut, now: now, data: make(map[string]*sesi)}
}

// Buat membuat session baru untuk userID dan mengembalikan ID-nya.
// ID minimal 128 bit acak dari crypto/rand.
func (s *SessionStore) Buat(userID string) string {
	// TODO: implementasikan
	return ""
}

// Ambil mengembalikan userID untuk session id.
//
//   - Tidak ada, idle timeout, atau absolute timeout → ("", false), dan session
//     yang kadaluarsa dihapus.
//   - Berhasil → perbarui TerakhirDi = now() (sliding expiration).
func (s *SessionStore) Ambil(id string) (string, bool) {
	// TODO: implementasikan
	return "", false
}

// Regenerasi mengganti ID session (dipakai setelah login atau naik hak akses,
// untuk mencegah session fixation). Data dan waktu Dibuat dipertahankan,
// ID lama tidak berlaku lagi. Session tidak ada/kadaluarsa → ("", false).
func (s *SessionStore) Regenerasi(id string) (string, bool) {
	// TODO: implementasikan
	return "", false
}

// HapusSemuaMilik menghapus semua session milik userID (logout dari semua perangkat)
// dan mengembalikan jumlah session yang dihapus.
func (s *SessionStore) HapusSemuaMilik(userID string) int {
	// TODO: implementasikan
	return 0
}

// ===== Soal 2 =====

// Claims adalah isi payload JWT. Waktu dalam detik Unix (NumericDate).
type Claims struct {
	Sub string `json:"sub,omitempty"`
	Iss string `json:"iss,omitempty"`
	Aud string `json:"aud,omitempty"`
	Exp int64  `json:"exp,omitempty"`
	Nbf int64  `json:"nbf,omitempty"`
	Iat int64  `json:"iat,omitempty"`
}

// SignHS256 membuat JWT HS256:
//
//	header    = base64url(`{"alg":"HS256","typ":"JWT"}`)
//	payload   = base64url(json.Marshal(claims))
//	signature = base64url(HMAC-SHA256(key, header + "." + payload))
//	token     = header + "." + payload + "." + signature
//
// base64url = base64.RawURLEncoding (tanpa padding '=').
func SignHS256(claims Claims, key []byte) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// ===== Soal 3 =====

var (
	ErrTokenRusak       = errors.New("jwt: format rusak")
	ErrAlgTidakDidukung = errors.New("jwt: alg tidak didukung")
	ErrSignature        = errors.New("jwt: signature tidak valid")
	ErrKadaluarsa       = errors.New("jwt: kadaluarsa")
	ErrBelumBerlaku     = errors.New("jwt: belum berlaku")
	ErrIssuer           = errors.New("jwt: issuer salah")
	ErrAudience         = errors.New("jwt: audience salah")
)

// Validasi berisi aturan verifikasi.
type Validasi struct {
	Sekarang time.Time     // waktu sekarang (disuntikkan supaya bisa dites)
	Leeway   time.Duration // toleransi clock skew untuk exp dan nbf
	Issuer   string        // jika tidak kosong, iss harus sama persis
	Audience string        // jika tidak kosong, aud harus sama persis
}

// VerifyHS256 memverifikasi token buatan SignHS256. Urutan pemeriksaan:
//
//  1. Tepat 3 bagian dan header bisa di-decode sebagai JSON → selain itu ErrTokenRusak.
//  2. header.alg harus PERSIS "HS256" → selain itu ErrAlgTidakDidukung
//     (termasuk "none", "HS512", "RS256", "hs256"). Kunci TIDAK pernah dipilih dari header.
//  3. Signature dibandingkan constant-time (hmac.Equal) → ErrSignature.
//  4. Payload di-decode ke Claims → gagal: ErrTokenRusak.
//  5. exp wajib ada (≠ 0) → jika 0: ErrTokenRusak.
//     Kadaluarsa jika Sekarang >= exp + Leeway → ErrKadaluarsa.
//  6. Jika nbf ≠ 0 dan Sekarang < nbf - Leeway → ErrBelumBerlaku.
//  7. Issuer dan Audience (jika diisi di Validasi) → ErrIssuer / ErrAudience.
//
// Error dikembalikan sebagai (atau membungkus) variabel di atas; test memakai errors.Is.
func VerifyHS256(token string, key []byte, v Validasi) (Claims, error) {
	// TODO: implementasikan
	return Claims{}, nil
}

// ===== Soal 4 =====

// ErrCookieTidakValid dikembalikan bila cookie bertanda tangan rusak atau dipalsukan.
var ErrCookieTidakValid = errors.New("cookie tidak valid")

// TandatanganiCookie menghasilkan nilai cookie bertanda tangan:
//
//	base64url(value) + "." + base64url(HMAC-SHA256(key, name + "=" + value))
//
// Nama cookie ikut ditandatangani supaya nilai dari cookie lain tidak bisa dipindah ke sini.
func TandatanganiCookie(name, value string, key []byte) string {
	// TODO: implementasikan
	return ""
}

// VerifikasiCookie adalah pasangan TandatanganiCookie. Mengembalikan value asli,
// atau ErrCookieTidakValid jika format/signature salah.
func VerifikasiCookie(name, signed string, key []byte) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// ===== Soal 5 =====

var (
	ErrRefreshTidakValid = errors.New("refresh token tidak valid")
	ErrReuseTerdeteksi   = errors.New("refresh token dipakai ulang: semua token keluarga ini dicabut")
)

type refreshEntry struct {
	UserID   string
	Keluarga string // semua token hasil rotasi dari satu login berbagi Keluarga yang sama
	Dipakai  bool
}

// RefreshStore mengelola refresh token dengan rotasi dan deteksi pemakaian ulang.
type RefreshStore struct {
	mu      sync.Mutex
	token   map[string]*refreshEntry // key: hex(SHA-256(token))
	dicabut map[string]bool          // keluarga yang sudah dicabut
}

// NewRefreshStore sudah jadi; kamu tidak perlu mengubahnya.
func NewRefreshStore() *RefreshStore {
	return &RefreshStore{token: make(map[string]*refreshEntry), dicabut: make(map[string]bool)}
}

// Terbitkan dipanggil saat login: membuat keluarga baru dan token pertamanya.
// Token minimal 128 bit dari crypto/rand. Simpan di map token dengan key hex(SHA-256(token)).
func (s *RefreshStore) Terbitkan(userID string) string {
	// TODO: implementasikan
	return ""
}

// Rotasi menukar refresh token dengan token baru di keluarga yang sama.
//
//   - Token tidak dikenal, atau keluarganya sudah dicabut → ErrRefreshTidakValid.
//   - Token sudah pernah dirotasi (Dipakai) → cabut SELURUH keluarga, kembalikan
//     ErrReuseTerdeteksi. Setelah itu token terbaru keluarga itu pun ditolak.
//   - Berhasil → tandai token lama Dipakai, terbitkan token baru, kembalikan
//     (tokenBaru, userID, nil).
//
// Harus aman dipanggil paralel: token yang sama dirotasi bersamaan → hanya satu yang berhasil.
func (s *RefreshStore) Rotasi(token string) (string, string, error) {
	// TODO: implementasikan
	return "", "", nil
}

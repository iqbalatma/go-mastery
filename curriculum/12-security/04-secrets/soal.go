// Package secretlab berisi latihan untuk topik "Secret, TLS & Konfigurasi Aman".
//
// Helper pembuat sertifikat (CA, BuatCA, Terbitkan) ada di pendukung.go.
package secretlab

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"net/http"
	"sync"
)

// ===== Pemanasan 1 =====

// Secret membungkus nilai rahasia supaya tidak bocor lewat log, fmt, atau JSON.
// Nilai aslinya hanya bisa diambil dengan Reveal().
type Secret struct {
	v string
}

// NewSecret membungkus s.
func NewSecret(s string) Secret { return Secret{v: s} }

// Reveal mengembalikan nilai asli. Panggil hanya tepat di tempat nilai itu dipakai.
func (s Secret) Reveal() string {
	// TODO: implementasikan
	return ""
}

// String dipakai fmt untuk %v dan %s: kembalikan "[REDACTED]".
func (s Secret) String() string {
	// TODO: implementasikan
	return ""
}

// GoString dipakai fmt untuk %#v: kembalikan "secretlab.Secret([REDACTED])".
func (s Secret) GoString() string {
	// TODO: implementasikan
	return ""
}

// LogValue membuat slog menulis "[REDACTED]" (implementasi slog.LogValuer).
func (s Secret) LogValue() slog.Value {
	// TODO: implementasikan
	return slog.Value{}
}

// MarshalJSON membuat encoding/json menulis "[REDACTED]" (string JSON).
func (s Secret) MarshalJSON() ([]byte, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Pemanasan 2 =====

// ErrSecretKosong dikembalikan bila secret tidak diset atau kosong.
var ErrSecretKosong = errors.New("secret kosong")

// BacaSecret membaca secret bernama nama (mis. "JWT_KEY") dari environment, lewat lookup
// (di production: os.LookupEnv).
//
//   - Jika <nama>_FILE diset dan tidak kosong (konvensi Docker/Kubernetes secret),
//     baca isi file itu dengan os.ReadFile dan buang "\n" / "\r\n" di akhir.
//     Gagal membaca → error (pesan menyebut <nama>_FILE). _FILE didahulukan.
//   - Jika tidak, pakai nilai <nama>.
//   - Hasil akhir kosong → error yang membungkus ErrSecretKosong dan menyebut nama.
func BacaSecret(nama string, lookup func(string) (string, bool)) (Secret, error) {
	// TODO: implementasikan
	return Secret{}, nil
}

// ===== Soal 1 =====

// Config adalah konfigurasi aplikasi yang sudah divalidasi.
type Config struct {
	Port        int
	Env         string // "dev", "staging", atau "prod"
	DatabaseURL Secret
	JWTKey      Secret
	TLSCertFile string
	TLSKeyFile  string
}

// MuatConfig membaca dan memvalidasi konfigurasi SEKALI saat startup (fail fast).
//
// Variabel:
//
//	PORT          opsional, default 8080, harus bilangan bulat 1..65535
//	ENV           opsional, default "dev", harus "dev" | "staging" | "prod"
//	DATABASE_URL  wajib (boleh lewat DATABASE_URL_FILE), skema "postgres" atau "postgresql", host tidak kosong
//	JWT_KEY       wajib (boleh lewat JWT_KEY_FILE), minimal 32 byte
//	TLS_CERT_FILE, TLS_KEY_FILE  wajib (tidak kosong) bila ENV=prod
//
// Aturan error:
//   - Kumpulkan SEMUA masalah, satu error per variabel yang bermasalah, gabungkan dengan
//     errors.Join (bukan berhenti di masalah pertama). Setiap pesan menyebut nama variabelnya.
//   - Pesan error TIDAK BOLEH memuat nilai secret (DATABASE_URL, JWT_KEY).
//   - Ada error → kembalikan Config{} dan error gabungan.
func MuatConfig(lookup func(string) (string, bool)) (Config, error) {
	// TODO: implementasikan
	return Config{}, nil
}

// ===== Soal 2 =====

// TLSConfigServer membuat *tls.Config untuk HTTPS server:
//
//	Certificates = [cert], MinVersion = TLS 1.2.
//
// Jangan mengisi CipherSuites (default Go sudah aman) dan jangan mengubah opsi lain.
func TLSConfigServer(cert tls.Certificate) *tls.Config {
	// TODO: implementasikan
	return nil
}

// ===== Soal 3 =====

// TLSConfigMTLS membuat *tls.Config untuk server yang mewajibkan sertifikat klien:
//
//	Certificates = [cert], MinVersion = TLS 1.3,
//	ClientAuth = tls.RequireAndVerifyClientCert, ClientCAs = clientCAs.
func TLSConfigMTLS(cert tls.Certificate, clientCAs *x509.CertPool) *tls.Config {
	// TODO: implementasikan
	return nil
}

// TLSConfigKlien membuat *tls.Config untuk klien antar service:
//
//	RootCAs = rootCAs (CA internal, bukan system pool), MinVersion = TLS 1.2,
//	Certificates = [*cert] jika cert tidak nil. InsecureSkipVerify TIDAK BOLEH true.
func TLSConfigKlien(cert *tls.Certificate, rootCAs *x509.CertPool) *tls.Config {
	// TODO: implementasikan
	return nil
}

// ===== Soal 4 =====

// SecurityHeaders membungkus next dan menambahkan header ini di SETIAP respons
// (sebelum next menulis apa pun):
//
//	X-Content-Type-Options: nosniff
//	Content-Security-Policy: default-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'
//	Referrer-Policy: strict-origin-when-cross-origin
//
// Tambahan, HANYA jika request datang lewat TLS (r.TLS != nil):
//
//	Strict-Transport-Security: max-age=63072000; includeSubDomains
func SecurityHeaders(next http.Handler) http.Handler {
	// TODO: implementasikan
	return next
}

// RedirectKeHTTPS adalah handler untuk server HTTP (port 80) yang mengarahkan semua
// request ke HTTPS dengan status 308 dan
//
//	Location: "https://" + hostKanonik + r.URL.RequestURI()
//
// Host dari request (header Host) TIDAK dipakai, supaya tidak bisa dipakai untuk open redirect.
func RedirectKeHTTPS(hostKanonik string) http.Handler {
	// TODO: implementasikan
	return http.NotFoundHandler()
}

// ===== Soal 5 =====

// KeyRing menyimpan beberapa key HMAC untuk rotasi tanpa downtime: token baru
// ditandatangani key AKTIF, token lama tetap bisa diverifikasi dengan key lain yang
// masih ada di ring. Aman dipakai dari banyak goroutine.
type KeyRing struct {
	mu    sync.RWMutex
	keys  map[string][]byte
	aktif string
}

// NewKeyRing sudah jadi; kamu tidak perlu mengubahnya.
func NewKeyRing() *KeyRing { return &KeyRing{keys: make(map[string][]byte)} }

// Tambah menambahkan key dengan id. Error jika id kosong, id mengandung ".",
// id sudah ada, atau key kurang dari 32 byte. Simpan SALINAN key.
// Key pertama yang ditambahkan otomatis menjadi aktif.
func (k *KeyRing) Tambah(id string, key []byte) error {
	// TODO: implementasikan
	return nil
}

// Aktifkan menjadikan id sebagai key untuk menandatangani. Error jika id tidak ada.
func (k *KeyRing) Aktifkan(id string) error {
	// TODO: implementasikan
	return nil
}

// Hapus membuang key id. Error jika id tidak ada atau id sedang aktif.
func (k *KeyRing) Hapus(id string) error {
	// TODO: implementasikan
	return nil
}

// Tandatangani mengembalikan "<idAktif>.<base64url(HMAC-SHA256(keyAktif, msg))>".
// Error jika belum ada key aktif.
func (k *KeyRing) Tandatangani(msg []byte) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// Verifikasi memeriksa tag buatan Tandatangani dengan key sesuai id di tag (key apa
// pun yang masih ada di ring, aktif atau tidak). Bandingkan constant-time.
func (k *KeyRing) Verifikasi(msg []byte, tag string) bool {
	// TODO: implementasikan
	return false
}

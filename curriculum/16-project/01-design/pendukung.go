package linkdesignlab

// File ini berisi tipe & konstanta pendukung yang SUDAH JADI. Kamu tidak perlu mengubahnya.
// Tahap 2–4 memakai salinan dari tipe-tipe ini di pendukung.go masing-masing.

import (
	"errors"
	"strings"
	"time"
)

// Alphabet adalah karakter base62 untuk kode pendek hasil generator.
const Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// MaxURLLength adalah panjang maksimal URL tujuan (byte).
const MaxURLLength = 2048

// Version diisi saat build lewat -ldflags "-X ...Version=v1.2.3" (lihat tahap 4).
var Version = "dev"

// Error domain. Lapisan HTTP memetakan error ini ke status code (lihat ToHTTPError).
var (
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("conflict")
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
	ErrInvalidURL   = errors.New("url tidak valid")
)

// ValidationError mengumpulkan pesan error per field input (field → pesan).
type ValidationError struct {
	Fields map[string]string
}

// User adalah pemilik akun. PasswordHash diisi bcrypt di tahap 3.
type User struct {
	ID           int64
	Email        string
	PasswordHash []byte
	CreatedAt    time.Time
}

// Link adalah satu URL pendek.
type Link struct {
	ID        int64
	Code      string
	TargetURL string
	OwnerID   int64
	Clicks    int64
	CreatedAt time.Time
}

// CreateLinkInput adalah body JSON untuk POST /api/links.
type CreateLinkInput struct {
	URL  string `json:"url"`
	Code string `json:"code,omitempty"`
}

// ErrorBody dan ErrorResponse adalah bentuk body JSON untuk SEMUA respons error:
//
//	{"error":{"code":"validation_failed","message":"input tidak valid","fields":{"url":"..."}}}
type ErrorBody struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

// Config adalah konfigurasi aplikasi hasil LoadConfig.
type Config struct {
	Addr            string
	BaseURL         string
	DBPath          string
	Secret          string
	CodeLength      int
	RatePerMin      int
	ShutdownTimeout time.Duration
	AdminAddr       string
}

var reserved = map[string]bool{
	"api": true, "healthz": true, "readyz": true, "login": true, "logout": true,
	"register": true, "admin": true, "static": true, "metrics": true, "debug": true,
}

// IsReserved melaporkan apakah code bentrok dengan path milik aplikasi (case-insensitive).
func IsReserved(code string) bool {
	return reserved[strings.ToLower(code)]
}

package linkcorelab

// File ini berisi kode JADI dari Tahap 1 (Desain & Struktur Proyek) yang dibutuhkan
// tahap ini: tipe domain, error domain, validasi, generator kode, pemetaan error ke
// HTTP, dan daftar migrasi skema. Kamu TIDAK perlu mengubah file ini. Kalau kamu
// belum menyelesaikan Tahap 1, cukup baca file ini sebagai "jawaban" tahap itu.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// ===== Domain =====

// Alphabet adalah 62 karakter yang dipakai generator kode pendek (base62).
const Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// User adalah pemilik link. Di tahap ini belum dipakai (auth masuk di Tahap 3),
// tapi tabelnya sudah dibuat oleh migrasi.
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

// OwnedBy melaporkan apakah link ini milik userID.
func (l Link) OwnedBy(userID int64) bool { return l.OwnerID == userID }

// CreateLinkInput adalah body JSON POST /api/links.
type CreateLinkInput struct {
	URL  string `json:"url"`
	Code string `json:"code,omitempty"`
}

// ===== Error domain =====

var (
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("conflict")
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
)

// ValidationError membawa pesan per field. Dipetakan ke 400 validation_failed.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + ": " + e.Fields[k]
	}
	return "validasi gagal: " + strings.Join(parts, ", ")
}

// invalid adalah jalan pintas untuk ValidationError satu field.
func invalid(field, msg string) *ValidationError {
	return &ValidationError{Fields: map[string]string{field: msg}}
}

// ===== Validasi =====

var reserved = map[string]bool{
	"api": true, "healthz": true, "readyz": true, "login": true, "logout": true,
	"register": true, "admin": true, "static": true, "metrics": true, "debug": true,
}

// IsReserved melaporkan apakah code adalah kata tercadang (case-insensitive).
func IsReserved(code string) bool { return reserved[strings.ToLower(code)] }

// ValidCode melaporkan apakah s boleh dipakai sebagai alias kustom:
// panjang 3..32, karakter [A-Za-z0-9_-]. Tidak mengecek kata tercadang.
func ValidCode(s string) bool {
	if len(s) < 3 || len(s) > 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

// ValidateTargetURL memvalidasi dan menormalisasi URL tujuan.
func ValidateTargetURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	switch {
	case raw == "":
		return "", errors.New("url wajib diisi")
	case len(raw) > 2048:
		return "", errors.New("url maksimal 2048 karakter")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("url tidak bisa di-parse")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("scheme harus http atau https")
	}
	if u.Host == "" {
		return "", errors.New("host wajib ada")
	}
	if u.User != nil {
		return "", errors.New("url tidak boleh memuat userinfo")
	}
	u.Host = strings.ToLower(u.Host)
	return u.String(), nil
}

// GenerateCode membuat kode base62 sepanjang n dari sumber acak r (biasanya
// crypto/rand.Reader). Byte >= 248 dibuang (rejection sampling) supaya tidak
// ada bias modulo: 248 = 62*4.
func GenerateCode(r io.Reader, n int) (string, error) {
	out := make([]byte, 0, n)
	buf := make([]byte, n*2)
	for len(out) < n {
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", fmt.Errorf("generate code: %w", err)
		}
		for _, b := range buf {
			if b >= 248 {
				continue
			}
			out = append(out, Alphabet[b%62])
			if len(out) == n {
				break
			}
		}
	}
	return string(out), nil
}

// ===== Pemetaan error → HTTP =====

// ErrorBody dan ErrorResponse adalah bentuk JSON error yang SELALU dipakai API:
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

// ToAPIError memetakan error domain ke status HTTP dan body JSON. Error yang tidak
// dikenal menjadi 500 dengan pesan generik: detail internal tidak boleh bocor.
func ToAPIError(err error) (int, ErrorResponse) {
	var ve *ValidationError
	switch {
	case errors.As(err, &ve):
		return http.StatusBadRequest, ErrorResponse{ErrorBody{"validation_failed", "input tidak valid", ve.Fields}}
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound, ErrorResponse{ErrorBody{Code: "not_found", Message: "data tidak ditemukan"}}
	case errors.Is(err, ErrConflict):
		return http.StatusConflict, ErrorResponse{ErrorBody{Code: "conflict", Message: "data sudah ada"}}
	case errors.Is(err, ErrUnauthorized):
		return http.StatusUnauthorized, ErrorResponse{ErrorBody{Code: "unauthorized", Message: "perlu login"}}
	case errors.Is(err, ErrForbidden):
		return http.StatusForbidden, ErrorResponse{ErrorBody{Code: "forbidden", Message: "akses ditolak"}}
	default:
		return http.StatusInternalServerError, ErrorResponse{ErrorBody{Code: "internal", Message: "terjadi kesalahan internal"}}
	}
}

// WriteError menulis error sebagai JSON sesuai ToAPIError.
func WriteError(w http.ResponseWriter, err error) {
	status, body := ToAPIError(err)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

// ===== Bentuk response link =====

// LinkResponse adalah representasi JSON sebuah Link di API.
type LinkResponse struct {
	Code      string    `json:"code"`
	ShortURL  string    `json:"short_url"`
	URL       string    `json:"url"`
	Clicks    int64     `json:"clicks"`
	CreatedAt time.Time `json:"created_at"`
}

// ToResponse mengubah Link menjadi LinkResponse. baseURL tanpa slash di akhir,
// mis. "https://lnk.example".
func ToResponse(l Link, baseURL string) LinkResponse {
	return LinkResponse{
		Code:      l.Code,
		ShortURL:  strings.TrimRight(baseURL, "/") + "/" + l.Code,
		URL:       l.TargetURL,
		Clicks:    l.Clicks,
		CreatedAt: l.CreatedAt,
	}
}

// ===== Skema database =====

// Migrations adalah daftar migrasi skema, berurutan. Versi = index + 1.
// JANGAN pernah mengubah migrasi yang sudah dirilis; tambahkan migrasi baru.
// created_at disimpan sebagai unix nanodetik (INTEGER) supaya presisi dan urutan aman.
var Migrations = []string{
	`CREATE TABLE users (
		id            INTEGER PRIMARY KEY,
		email         TEXT    NOT NULL UNIQUE,
		password_hash BLOB    NOT NULL,
		created_at    INTEGER NOT NULL
	)`,
	`CREATE TABLE links (
		id         INTEGER PRIMARY KEY,
		code       TEXT    NOT NULL UNIQUE,
		target_url TEXT    NOT NULL,
		owner_id   INTEGER NOT NULL,
		clicks     INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	)`,
	`CREATE INDEX links_owner_id ON links (owner_id, id)`,
}

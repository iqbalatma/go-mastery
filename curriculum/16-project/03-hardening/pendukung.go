package linkhardenlab

// File ini berisi kode JADI dari tahap 1 (01-design) dan tahap 2 (02-core) yang
// dibutuhkan tahap ini, supaya package ini bisa dites sendiri walaupun kamu belum
// menyelesaikan tahap sebelumnya. Kamu tidak perlu mengubah file ini.
//
// Bedanya dengan tahap 2: storage di sini adalah MemStore (map + mutex), bukan
// SQLite, supaya fokus tahap ini tetap di auth, rate limit, dan observability.
// Method-nya sengaja meniru repository SQLite di tahap 2 (error ErrNotFound /
// ErrConflict yang sama), jadi kode handler-mu bisa dipindah ke sana tanpa diubah.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// ===== Domain (tahap 1) =====

// User adalah akun pengguna Linkpendek.
type User struct {
	ID           int64
	Email        string
	PasswordHash []byte
	CreatedAt    time.Time
}

// Link adalah satu tautan pendek.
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

// Error domain. Handler memetakan error ini ke status HTTP lewat WriteError.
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

// ===== HTTP helper (tahap 2) =====

// ErrorBody adalah isi field "error" di setiap response error.
type ErrorBody struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

// ErrorResponse adalah bentuk JSON error: {"error":{"code":..,"message":..,"fields":..}}.
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

// LinkResponse adalah representasi JSON sebuah Link.
type LinkResponse struct {
	Code      string    `json:"code"`
	ShortURL  string    `json:"short_url"`
	URL       string    `json:"url"`
	Clicks    int64     `json:"clicks"`
	CreatedAt time.Time `json:"created_at"`
}

// ToLinkResponse mengubah Link menjadi LinkResponse. baseURL tanpa slash akhir.
func ToLinkResponse(l Link, baseURL string) LinkResponse {
	return LinkResponse{
		Code:      l.Code,
		ShortURL:  strings.TrimRight(baseURL, "/") + "/" + l.Code,
		URL:       l.TargetURL,
		Clicks:    l.Clicks,
		CreatedAt: l.CreatedAt.UTC(),
	}
}

// WriteJSON menulis v sebagai JSON dengan status yang diberikan.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteErrorCode menulis response error dengan status, kode, dan pesan eksplisit.
// Dipakai untuk kasus yang bukan error domain, mis. 429 rate_limited dan 413 payload_too_large.
func WriteErrorCode(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, ErrorResponse{Error: ErrorBody{Code: code, Message: message}})
}

// WriteError memetakan error domain ke status HTTP dan bentuk JSON error.
// Error yang tidak dikenal menjadi 500 dengan pesan generik (detail TIDAK dibocorkan).
func WriteError(w http.ResponseWriter, err error) {
	var ve *ValidationError
	switch {
	case errors.As(err, &ve):
		WriteJSON(w, http.StatusBadRequest, ErrorResponse{Error: ErrorBody{
			Code: "validation_failed", Message: "input tidak valid", Fields: ve.Fields}})
	case errors.Is(err, ErrNotFound):
		WriteErrorCode(w, http.StatusNotFound, "not_found", "tidak ditemukan")
	case errors.Is(err, ErrConflict):
		WriteErrorCode(w, http.StatusConflict, "conflict", "sudah ada")
	case errors.Is(err, ErrUnauthorized):
		WriteErrorCode(w, http.StatusUnauthorized, "unauthorized", "perlu login")
	case errors.Is(err, ErrForbidden):
		WriteErrorCode(w, http.StatusForbidden, "forbidden", "akses ditolak")
	default:
		WriteErrorCode(w, http.StatusInternalServerError, "internal", "terjadi kesalahan internal")
	}
}

// ===== Context helper =====
//
// Key context memakai tipe unexported supaya tidak bisa bertabrakan dengan package
// lain (lihat Modul 5 › context.Value). Hanya dua nilai request-scoped yang masuk
// context di proyek ini: user ID hasil autentikasi dan request ID.

type ctxKeyUserID struct{}
type ctxKeyRequestID struct{}

// WithUserID mengembalikan context turunan yang membawa user ID terautentikasi.
func WithUserID(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, ctxKeyUserID{}, id)
}

// UserIDFrom mengambil user ID dari context. ok=false jika request belum diautentikasi.
func UserIDFrom(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(ctxKeyUserID{}).(int64)
	return id, ok
}

// WithRequestID mengembalikan context turunan yang membawa request ID.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKeyRequestID{}, id)
}

// RequestIDFrom mengambil request ID dari context ("" jika tidak ada).
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(ctxKeyRequestID{}).(string)
	return id
}

// ===== Storage in-memory (pengganti repository SQLite tahap 2) =====

// MemStore menyimpan user dan link di memori. Aman dipakai banyak goroutine.
type MemStore struct {
	mu     sync.Mutex
	users  map[string]User // key: email (lowercase)
	links  map[string]Link // key: code
	nextID int64
}

// NewMemStore membuat store kosong.
func NewMemStore() *MemStore {
	return &MemStore{users: map[string]User{}, links: map[string]Link{}}
}

// CreateUser menyimpan user baru. Email dibandingkan case-insensitive.
// Email yang sudah terdaftar → ErrConflict (setara UNIQUE constraint di SQL).
func (s *MemStore) CreateUser(_ context.Context, email string, hash []byte) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strings.ToLower(email)
	if _, ok := s.users[key]; ok {
		return User{}, ErrConflict
	}
	s.nextID++
	u := User{ID: s.nextID, Email: key, PasswordHash: hash, CreatedAt: time.Now()}
	s.users[key] = u
	return u, nil
}

// UserByEmail mencari user berdasarkan email (case-insensitive). Tidak ada → ErrNotFound.
func (s *MemStore) UserByEmail(_ context.Context, email string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[strings.ToLower(email)]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

// CreateLink menyimpan link. Kode yang sudah dipakai → ErrConflict.
func (s *MemStore) CreateLink(_ context.Context, l Link) (Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.links[l.Code]; ok {
		return Link{}, ErrConflict
	}
	s.nextID++
	l.ID = s.nextID
	if l.CreatedAt.IsZero() {
		l.CreatedAt = time.Now()
	}
	s.links[l.Code] = l
	return l, nil
}

// LinkByCode mencari link berdasarkan kode. Tidak ada → ErrNotFound.
// Perhatikan: method ini TIDAK memeriksa pemilik. Itu tugas handler/service.
func (s *MemStore) LinkByCode(_ context.Context, code string) (Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.links[code]
	if !ok {
		return Link{}, ErrNotFound
	}
	return l, nil
}

// DeleteLink menghapus link berdasarkan kode. Tidak ada → ErrNotFound.
func (s *MemStore) DeleteLink(_ context.Context, code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.links[code]; !ok {
		return ErrNotFound
	}
	delete(s.links, code)
	return nil
}

// ===== Fake clock =====

// FakeClock adalah jam palsu untuk test: waktunya hanya maju saat Advance dipanggil.
// Pakai method Now sebagai dependency `now func() time.Time`.
type FakeClock struct {
	mu sync.Mutex
	t  time.Time
}

// NewFakeClock membuat jam palsu yang menunjuk ke t.
func NewFakeClock(t time.Time) *FakeClock { return &FakeClock{t: t} }

// Now mengembalikan waktu jam palsu.
func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// Advance memajukan jam palsu sebesar d.
func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

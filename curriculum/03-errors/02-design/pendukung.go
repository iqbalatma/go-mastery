package designlab

import (
	"context"
	"errors"
)

// File ini berisi tipe dan error domain untuk latihan. Kamu TIDAK perlu mengubahnya.

// Error domain. Handler menerjemahkannya ke status HTTP.
var (
	ErrNotFound     = errors.New("not found")
	ErrUnauthorized = errors.New("unauthorized")
	ErrConflict     = errors.New("conflict")
)

// ErrProdukTidakAda dipakai di Pemanasan 1.
var ErrProdukTidakAda = errors.New("produk tidak ada")

// FieldViolation adalah satu pelanggaran validasi pada sebuah field.
type FieldViolation struct {
	Field string `json:"field"`
	Pesan string `json:"pesan"`
}

// User adalah entitas yang dikembalikan repository.
type User struct {
	ID   int    `json:"id"`
	Nama string `json:"nama"`
}

// UserStore mensimulasikan akses database (misalnya *sql.DB).
// Implementasinya bisa mengembalikan sql.ErrNoRows, error context, atau error driver.
type UserStore interface {
	FindUser(ctx context.Context, id int) (User, error)
}

// StoreFunc mengubah fungsi biasa menjadi UserStore (dipakai di test).
type StoreFunc func(ctx context.Context, id int) (User, error)

// FindUser memanggil f.
func (f StoreFunc) FindUser(ctx context.Context, id int) (User, error) { return f(ctx, id) }

// ErrorResponse adalah bentuk body JSON untuk respons error di Soal 5.
type ErrorResponse struct {
	Error  string           `json:"error"`
	Fields []FieldViolation `json:"fields,omitempty"`
}

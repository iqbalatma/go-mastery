package owasplab

import (
	"context"
	"database/sql"
	"net/http"
)

// File ini berisi fixture untuk test. Kamu tidak perlu mengubahnya.

// User adalah baris tabel users.
type User struct {
	ID    int64
	Email string
	Nama  string
	Bio   string
	Role  string
}

// Produk adalah baris tabel produk.
type Produk struct {
	ID    int64
	Nama  string
	Harga int64
}

// Catatan adalah baris tabel catatan. Pemilik = users.id.
type Catatan struct {
	ID      int64  `json:"id"`
	Pemilik int64  `json:"pemilik"`
	Isi     string `json:"isi"`
}

// SiapkanDB membuat tabel dan mengisi data contoh.
//
//	users:   1 ani@contoh.id (user), 2 budi@contoh.id (user), 3 admin@contoh.id (admin)
//	produk:  Apel 15000, Jeruk 12000, Mangga 25000, Pisang 8000
//	catatan: 1 milik ani, 2 milik budi
func SiapkanDB(db *sql.DB) error {
	_, err := db.Exec(`
CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT UNIQUE NOT NULL, nama TEXT NOT NULL,
                    bio TEXT NOT NULL DEFAULT '', role TEXT NOT NULL DEFAULT 'user');
CREATE TABLE produk (id INTEGER PRIMARY KEY, nama TEXT NOT NULL, harga INTEGER NOT NULL);
CREATE TABLE catatan (id INTEGER PRIMARY KEY, pemilik INTEGER NOT NULL, isi TEXT NOT NULL);
INSERT INTO users (id, email, nama, role) VALUES
  (1, 'ani@contoh.id', 'Ani', 'user'),
  (2, 'budi@contoh.id', 'Budi', 'user'),
  (3, 'admin@contoh.id', 'Admin', 'admin');
INSERT INTO produk (id, nama, harga) VALUES
  (1, 'Apel', 15000), (2, 'Jeruk', 12000), (3, 'Mangga', 25000), (4, 'Pisang', 8000);
INSERT INTO catatan (id, pemilik, isi) VALUES
  (1, 1, 'catatan pribadi Ani'), (2, 2, 'catatan pribadi Budi');
`)
	return err
}

type ctxKeyUser struct{}

// UserIDDariRequest mensimulasikan middleware autentikasi: di aplikasi sungguhan,
// user ID diambil dari session yang sudah diverifikasi (topik 02). Di sini, test
// menaruhnya di context lewat DenganUserID. Mengembalikan (0, false) jika tidak login.
func UserIDDariRequest(r *http.Request) (int64, bool) {
	id, ok := r.Context().Value(ctxKeyUser{}).(int64)
	return id, ok
}

// DenganUserID mengembalikan salinan r yang "sudah login" sebagai user id.
func DenganUserID(r *http.Request, id int64) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), ctxKeyUser{}, id))
}

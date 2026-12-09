// Package nullscanlab berisi latihan untuk topik "NULL, Scanner/Valuer & Tipe Kustom".
//
// Semua soal memakai SQLite (modernc.org/sqlite, driver "sqlite", placeholder ?).
// Skema yang dipakai test:
//
//	CREATE TABLE users(
//	    id       INTEGER PRIMARY KEY,
//	    name     TEXT NOT NULL,
//	    email    TEXT,     -- boleh NULL
//	    age      INTEGER,  -- boleh NULL
//	    nickname TEXT,     -- boleh NULL
//	    status   TEXT,
//	    balance  INTEGER,
//	    prefs    TEXT      -- JSON
//	);
//	CREATE TABLE events(id INTEGER PRIMARY KEY, name TEXT NOT NULL, at TEXT NOT NULL);
package nullscanlab

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"time"

	_ "modernc.org/sqlite" // mendaftarkan driver "sqlite"
)

// ErrNotFound dikembalikan GetUser jika user tidak ada.
var ErrNotFound = errors.New("nullscanlab: tidak ditemukan")

// User adalah satu baris tabel users. Email dan Age boleh NULL di database.
type User struct {
	ID    int64
	Name  string
	Email sql.Null[string] // NULL → Valid false
	Age   *int64           // NULL → nil
}

// GetUser membaca kolom id, name, email, age dari users berdasarkan id.
// Baris tidak ada → error yang membungkus ErrNotFound.
func GetUser(ctx context.Context, db *sql.DB, id int64) (User, error) {
	// TODO: implementasikan
	return User{}, nil
}

// SetNickname mengubah kolom nickname user id. String kosong atau hanya berisi spasi
// disimpan sebagai NULL (bukan ""). Selain itu simpan apa adanya.
func SetNickname(ctx context.Context, db *sql.DB, id int64, nick string) error {
	// TODO: implementasikan
	return nil
}

// Status adalah enum status akun. Di database disimpan sebagai TEXT.
type Status uint8

const (
	StatusInvalid   Status = iota // zero value, tidak boleh disimpan
	StatusActive                  // "active"
	StatusSuspended               // "suspended"
	StatusDeleted                 // "deleted"
)

// ErrInvalidStatus dikembalikan saat nilai status tidak dikenal.
var ErrInvalidStatus = errors.New("nullscanlab: status tidak valid")

// statusNames memetakan Status ke teks di database. Boleh dipakai di solusi.
var statusNames = map[Status]string{
	StatusActive:    "active",
	StatusSuspended: "suspended",
	StatusDeleted:   "deleted",
}

// Scan mengimplementasikan sql.Scanner.
//
//   - src string atau []byte berisi "active"/"suspended"/"deleted" → status terkait.
//   - Teks lain, NULL (src == nil), atau tipe lain → error yang membungkus ErrInvalidStatus.
func (s *Status) Scan(src any) error {
	// TODO: implementasikan
	return nil
}

// Value mengimplementasikan driver.Valuer: status valid → teksnya (string),
// selain itu → error yang membungkus ErrInvalidStatus.
func (s Status) Value() (driver.Value, error) {
	// TODO: implementasikan
	return nil, nil
}

// Money adalah jumlah uang dalam satuan terkecil (mis. rupiah, atau sen untuk USD).
// Disimpan sebagai INTEGER, TIDAK PERNAH sebagai float.
type Money int64

// ErrMoneyFloat dikembalikan saat Money di-scan dari nilai float.
var ErrMoneyFloat = errors.New("nullscanlab: money tidak boleh dari float")

// Scan mengimplementasikan sql.Scanner.
//
//   - int64 → langsung.
//   - string atau []byte berisi bilangan bulat desimal (boleh negatif) → di-parse;
//     teks yang bukan bilangan bulat → error.
//   - float64 → error yang membungkus ErrMoneyFloat (jangan dibulatkan diam-diam).
//   - NULL atau tipe lain → error. (Kolom yang boleh NULL dibaca dengan sql.Null[Money].)
func (m *Money) Scan(src any) error {
	// TODO: implementasikan
	return nil
}

// Value mengimplementasikan driver.Valuer: kembalikan int64.
func (m Money) Value() (driver.Value, error) {
	// TODO: implementasikan
	return nil, nil
}

// JSON membungkus nilai bertipe T yang disimpan sebagai teks JSON di database.
type JSON[T any] struct {
	V T
}

// Scan mengimplementasikan sql.Scanner.
//
//   - NULL → V menjadi zero value T, tanpa error.
//   - string atau []byte → json.Unmarshal ke T. Hasilnya HANYA dari data baru:
//     nilai V sebelumnya tidak boleh tercampur (variabel yang sama sering dipakai
//     ulang untuk banyak baris).
//   - tipe lain → error.
func (j *JSON[T]) Scan(src any) error {
	// TODO: implementasikan
	return nil
}

// Value mengimplementasikan driver.Valuer: json.Marshal(V) dikembalikan sebagai string.
func (j JSON[T]) Value() (driver.Value, error) {
	// TODO: implementasikan
	return nil, nil
}

// TimeLayout adalah format kolom events.at: selalu UTC, lebar tetap, sehingga urutan
// teks sama dengan urutan waktu dan perbandingan string di SQL benar.
const TimeLayout = "2006-01-02 15:04:05.000000000"

// Event adalah satu baris tabel events.
type Event struct {
	ID   int64
	Name string
	At   time.Time // selalu dalam time.UTC
}

// SaveEvent menyimpan event dengan kolom at = at dikonversi ke UTC lalu diformat
// dengan TimeLayout. Kembalikan id baris baru.
func SaveEvent(ctx context.Context, db *sql.DB, name string, at time.Time) (int64, error) {
	// TODO: implementasikan
	return 0, nil
}

// EventsBetween mengembalikan event dengan from <= at < to, urut berdasarkan at lalu id.
// from dan to boleh berada di zona waktu apa pun. Kolom at di-parse dengan TimeLayout
// sebagai UTC, sehingga Event.At.Location() == time.UTC.
func EventsBetween(ctx context.Context, db *sql.DB, from, to time.Time) ([]Event, error) {
	// TODO: implementasikan
	return nil, nil
}

// ErrUnknownColumn dikembalikan ScanAll jika ada kolom hasil query yang tidak punya
// field dengan tag `db` yang cocok.
var ErrUnknownColumn = errors.New("nullscanlab: kolom tanpa field tujuan")

// ScanAll membaca SEMUA baris rows ke []T, lalu menutup rows (di semua jalur).
//
//   - T harus struct; selain itu → error.
//   - Setiap kolom dipetakan ke field exported yang tag-nya `db:"<nama kolom>"`.
//     Field tanpa tag diabaikan. Kolom tanpa field → error yang membungkus ErrUnknownColumn.
//   - Field boleh bertipe apa pun yang bisa di-Scan: int64, string, *string,
//     sql.Null[T], tipe kustom dengan sql.Scanner, dst.
//   - Error Scan dan rows.Err() dikembalikan.
func ScanAll[T any](rows *sql.Rows) ([]T, error) {
	// TODO: implementasikan
	return nil, nil
}

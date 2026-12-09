// Package jsonlab berisi latihan untuk topik "JSON: Streaming, Custom Marshal & Jebakan".
//
// Hanya stdlib (encoding/json v1). Tipe Shape, Circle, Rect, dan Item ada di pendukung.go.
package jsonlab

import (
	"encoding/json"
	"io"
	"time"
)

// Product adalah response produk. Lengkapi STRUCT TAG (bukan kode) sehingga JSON-nya:
//
//   - ID        → key "id"
//   - Name      → key "name"
//   - Price     → key "price"
//   - Tags      → key "tags", HILANG jika nil atau kosong
//   - Secret    → TIDAK PERNAH muncul
//   - UpdatedAt → key "updated_at", HILANG jika zero value (time.Time{})
//
// Contoh: {"id":1,"name":"Kopi","price":25000}
type Product struct {
	ID        int64
	Name      string
	Price     int64
	Tags      []string
	Secret    string
	UpdatedAt time.Time
}

// DecodeProduct membaca TEPAT SATU objek Product dari r secara ketat.
//
//   - Field yang tidak dikenal (misalnya "role" atau typo "nmae") → error.
//   - Body kosong atau JSON rusak → error.
//   - Ada data lain setelah objek pertama (misalnya `{...} {...}` atau `{...} sampah`) → error.
//     Spasi/newline di akhir tetap boleh.
func DecodeProduct(r io.Reader) (Product, error) {
	// TODO: implementasikan
	return Product{}, nil
}

// Status adalah status akun. Di JSON ditulis sebagai string:
// Active → "active", Suspended → "suspended". Nilai lain → error saat marshal maupun unmarshal.
type Status int

const (
	Active Status = iota + 1
	Suspended
)

// MarshalJSON menulis Status sebagai string JSON.
// Pilih receiver dengan benar: Status harus ter-marshal benar walaupun berada di dalam
// struct yang dioper sebagai nilai (bukan pointer).
func (s Status) MarshalJSON() ([]byte, error) {
	// TODO: implementasikan
	return nil, nil
}

// UnmarshalJSON membaca Status dari string JSON ("active" / "suspended").
// String lain, atau bukan string sama sekali (misalnya angka 1) → error.
func (s *Status) UnmarshalJSON(b []byte) error {
	// TODO: implementasikan
	return nil
}

// Event dikirim dengan CreatedAt sebagai Unix timestamp DETIK (angka), bukan string RFC 3339:
//
//	{"name":"deploy","tags":["prod"],"created_at":1700000000}
//
// Field lain (Name, Tags) tetap memakai aturan default dari tag-nya.
type Event struct {
	Name      string    `json:"name"`
	Tags      []string  `json:"tags,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// MarshalJSON menulis Event dengan created_at sebagai Unix detik.
// Hati-hati: memanggil json.Marshal(e) di sini menyebabkan rekursi tak hingga.
func (e Event) MarshalJSON() ([]byte, error) {
	// TODO: implementasikan
	return nil, nil
}

// UnmarshalJSON membaca Event dengan created_at berupa Unix detik. CreatedAt hasilnya
// dalam UTC (time.Unix(sec, 0).UTC()).
func (e *Event) UnmarshalJSON(b []byte) error {
	// TODO: implementasikan
	return nil
}

// DecodeShapes membaca array JSON berbentuk:
//
//	[{"type":"circle","data":{"r":2}}, {"type":"rect","data":{"w":3,"h":4}}]
//
// dan mengembalikan []Shape berisi nilai Circle / Rect (BUKAN pointer), urut sesuai input.
//
//   - type tidak dikenal → error yang menyebut nama type-nya.
//   - data tidak cocok dengan type (misalnya "r":"besar") → error.
func DecodeShapes(data []byte) ([]Shape, error) {
	// TODO: implementasikan
	return nil, nil
}

// Account dikirim ke frontend JavaScript. Lengkapi STRUCT TAG sehingga:
//
//   - ID      → key "id", ditulis sebagai STRING JSON ("9007199254740993"), dan dibaca dari string
//   - Balance → key "balance", angka biasa
type Account struct {
	ID      int64
	Balance int64
}

// DecodeGeneric men-decode objek JSON ke map[string]any TANPA kehilangan presisi angka:
// setiap angka menjadi json.Number (bukan float64), termasuk di dalam objek/array bersarang.
// Data sisa setelah objek pertama → error.
func DecodeGeneric(data []byte) (map[string]any, error) {
	// TODO: implementasikan
	return nil, nil
}

// StreamItems membaca array JSON top-level berisi Item dari r SATU PER SATU (streaming,
// jangan memuat seluruh array ke memori) dan memanggil fn untuk setiap item.
//
//   - Kembalikan jumlah item yang fn-nya sukses (mengembalikan nil).
//   - Jika fn mengembalikan error, BERHENTI membaca dan kembalikan error itu.
//   - Input bukan array (misalnya objek) atau JSON rusak/terpotong → error.
//   - Array kosong → (0, nil).
func StreamItems(r io.Reader, fn func(Item) error) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

// Pastikan import json terpakai di stub (hapus jika sudah dipakai di solusimu).
var _ = json.Valid

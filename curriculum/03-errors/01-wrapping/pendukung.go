package wraplab

import "errors"

// File ini berisi tipe pendukung untuk latihan. Kamu TIDAK perlu mengubahnya.

// ErrNotFound adalah sentinel error yang dipakai di Soal 2.
var ErrNotFound = errors.New("not found")

// Pendaftaran adalah data form pendaftaran untuk Soal 3.
type Pendaftaran struct {
	Nama  string
	Email string
	Umur  int
}

// FieldError menjelaskan kesalahan pada satu field form (Soal 3).
type FieldError struct {
	Field string
	Pesan string
}

func (e *FieldError) Error() string { return e.Field + ": " + e.Pesan }

package ifacelab

import (
	"fmt"
	"strings"
)

// File ini berisi tipe pendukung untuk soal. Kamu TIDAK perlu mengubahnya.

// Status adalah tipe berbasis int yang memenuhi fmt.Stringer (receiver value).
type Status int

func (s Status) String() string {
	switch s {
	case 1:
		return "aktif"
	case 2:
		return "nonaktif"
	}
	return fmt.Sprintf("Status(%d)", int(s))
}

// User adalah data yang divalidasi di Soal 1.
type User struct {
	Nama  string
	Email string
	Umur  int
}

// ValidationError adalah error validasi. Perhatikan: Error() memakai receiver POINTER.
type ValidationError struct {
	Field string
	Pesan string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Pesan }

// cekNama, cekEmail, dan cekUmur mengembalikan *ValidationError (bukan error!).
// Hasil nil berarti lolos.
func cekNama(u User) *ValidationError {
	if strings.TrimSpace(u.Nama) == "" {
		return &ValidationError{Field: "nama", Pesan: "wajib diisi"}
	}
	return nil
}

func cekEmail(u User) *ValidationError {
	if !strings.Contains(u.Email, "@") {
		return &ValidationError{Field: "email", Pesan: "format tidak valid"}
	}
	return nil
}

func cekUmur(u User) *ValidationError {
	if u.Umur < 17 {
		return &ValidationError{Field: "umur", Pesan: "minimal 17 tahun"}
	}
	return nil
}

// Akun dipakai di Soal 2. Nama memakai receiver value, GantiNama memakai receiver pointer.
type Akun struct{ nama string }

func (a Akun) Nama() string           { return a.nama }
func (a *Akun) GantiNama(baru string) { a.nama = baru }

// Penamaan dan PengubahNama adalah interface yang diperiksa di Soal 2.
type Penamaan interface{ Nama() string }
type PengubahNama interface{ GantiNama(baru string) }

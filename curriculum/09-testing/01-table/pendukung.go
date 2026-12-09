package tablelab

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"unicode"
)

// File ini berisi kode pendukung untuk soal. Kamu TIDAK perlu mengubahnya.
// Kamu boleh (dan disarankan) membacanya: varian buggy di bawah adalah
// "mutan" yang harus ditangkap oleh tabel test buatanmu.

// ---------- Pemanasan 1: Abs ----------

// Abs mengembalikan nilai mutlak x. Ini implementasi yang BENAR.
func Abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// VarianAbs berisi implementasi Abs yang SALAH. Tabel di TabelAbs harus
// membuat setiap varian ini gagal minimal di satu kasus.
var VarianAbs = map[string]func(int) int{
	"lupa-negatif":  func(x int) int { return x },
	"selalu-negasi": func(x int) int { return -x },
	"batas-minus-satu": func(x int) int { // salah di x == -1
		if x < -1 {
			return -x
		}
		return x
	},
	"hanya-angka-kecil": func(x int) int { // salah untuk negatif besar
		if x < 0 && x > -1000 {
			return -x
		}
		return x
	},
}

// KasusAbs adalah satu baris tabel test untuk Abs.
type KasusAbs struct {
	Nama  string
	Input int
	Want  int
}

// ---------- Soal 1: Slugify ----------

// Slugify mengubah judul menjadi slug URL. Ini implementasi yang BENAR.
//
// Aturan: huruf diubah ke huruf kecil; hanya huruf ASCII a-z dan angka 0-9
// yang dipertahankan; setiap deretan karakter lain (spasi, tanda baca,
// huruf non-ASCII seperti "é") diganti SATU tanda "-"; tanda "-" di awal
// dan akhir dibuang.
//
//	Slugify("Halo, Dunia!")   == "halo-dunia"
//	Slugify("  Go 1.26  ")    == "go-1-26"
//	Slugify("Café")           == "caf"
func Slugify(s string) string {
	return slugify(s, true, true, true, true)
}

// slugify adalah implementasi bersama dengan "saklar" untuk membuat varian buggy.
func slugify(s string, lower, collapse, trim, digits bool) string {
	var b strings.Builder
	dash := false
	for _, r := range s {
		if lower {
			r = unicode.ToLower(r)
		}
		keep := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z' && !lower) || (digits && r >= '0' && r <= '9')
		if keep {
			if dash && (b.Len() > 0 || !trim) {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			continue
		}
		if !collapse {
			if b.Len() > 0 || !trim {
				b.WriteByte('-')
			}
			continue
		}
		dash = true
	}
	out := b.String()
	if !trim && dash {
		out += "-"
	}
	if trim {
		out = strings.TrimRight(out, "-")
	}
	return out
}

// VarianSlug berisi implementasi Slugify yang SALAH.
var VarianSlug = map[string]func(string) string{
	"tanpa-lowercase": func(s string) string { return slugify(s, false, true, true, true) },
	"dash-ganda":      func(s string) string { return slugify(s, true, false, true, true) },
	"tanpa-trim":      func(s string) string { return slugify(s, true, true, false, true) },
	"angka-hilang":    func(s string) string { return slugify(s, true, true, true, false) },
	"unicode-lolos": func(s string) string { // huruf non-ASCII ikut dipertahankan
		var b strings.Builder
		dash := false
		for _, r := range strings.ToLower(s) {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				if dash && b.Len() > 0 {
					b.WriteByte('-')
				}
				dash = false
				b.WriteRune(r)
				continue
			}
			dash = true
		}
		return b.String()
	},
}

// KasusSlug adalah satu baris tabel test untuk Slugify.
type KasusSlug struct {
	Nama  string // nama subtest
	Input string
	Want  string
}

// ---------- Soal 3: Worker ----------

// Worker adalah komponen latar belakang yang berjalan sampai ctx dibatalkan.
type Worker struct {
	// ErrSaatBerhenti, jika diisi, dikembalikan Run saat ctx dibatalkan
	// (mensimulasikan worker yang gagal shutdown dengan bersih).
	ErrSaatBerhenti error

	running atomic.Bool
	started chan struct{}
}

// Running melaporkan apakah Run sedang berjalan.
func (w *Worker) Running() bool { return w.running.Load() }

// Run memblokir sampai ctx dibatalkan. Hasilnya nil jika shutdown bersih.
func (w *Worker) Run(ctx context.Context) error {
	w.running.Store(true)
	defer w.running.Store(false)
	<-ctx.Done()
	if w.ErrSaatBerhenti != nil {
		return w.ErrSaatBerhenti
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil
	}
	return ctx.Err()
}

package wraplab

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"reflect"
	"syscall"
	"testing"
)

// jaga mengubah panic di solusi menjadi kegagalan test, supaya test lain tetap berjalan.
func jaga(t *testing.T) {
	t.Helper()
	if r := recover(); r != nil {
		t.Fatalf("panic: %v", r)
	}
}

// --- tipe bantu untuk test ---

// simpul adalah error dengan banyak anak (Unwrap() []error).
type simpul struct {
	nama string
	anak []error
}

func (s simpul) Error() string   { return s.nama }
func (s simpul) Unwrap() []error { return s.anak }

// pembungkus membungkus satu error (bisa nil).
type pembungkus struct {
	nama  string
	dalam error
}

func (p *pembungkus) Error() string { return p.nama }
func (p *pembungkus) Unwrap() error { return p.dalam }

// errSlice tidak comparable.
type errSlice []string

func (e errSlice) Error() string { return fmt.Sprint([]string(e)) }

// samaDengan punya method Is yang setara dengan target tertentu.
type samaDengan struct{ target error }

func (s samaDengan) Error() string        { return "samaDengan" }
func (s samaDengan) Is(target error) bool { return target == s.target }

func TestPemanasan01CekUmur(t *testing.T) {
	defer jaga(t)
	for _, u := range []int{0, 1, 17, 99, 150} {
		if err := CekUmur(u); err != nil {
			t.Errorf("CekUmur(%d) = %v, mau nil", u, err)
		}
	}
	for _, u := range []int{-1, -3, 151, 1000} {
		err := CekUmur(u)
		want := fmt.Sprintf("umur tidak valid: %d", u)
		if err == nil {
			t.Errorf("CekUmur(%d) = nil, mau error %q", u, want)
			continue
		}
		if err.Error() != want {
			t.Errorf("CekUmur(%d).Error() = %q, mau %q", u, err.Error(), want)
		}
	}
}

func TestPemanasan02Bungkus(t *testing.T) {
	defer jaga(t)
	if err := Bungkus("simpan", nil); err != nil {
		t.Errorf("Bungkus(op, nil) = %v, mau nil (jangan membungkus nil)", err)
	}
	dasar := errors.New("disk penuh")
	w := Bungkus("simpan order", dasar)
	if w == nil {
		t.Fatal("Bungkus mengembalikan nil untuk err non-nil")
	}
	if w.Error() != "simpan order: disk penuh" {
		t.Errorf("pesan = %q, mau %q", w.Error(), "simpan order: disk penuh")
	}
	if !errors.Is(w, dasar) {
		t.Error("errors.Is(hasil, err) = false; pakai verb w, bukan v")
	}
	if errors.Unwrap(w) != dasar {
		t.Error("errors.Unwrap(hasil) harus mengembalikan err asli")
	}
	w2 := Bungkus("checkout", w)
	if w2 == nil || w2.Error() != "checkout: simpan order: disk penuh" || !errors.Is(w2, dasar) {
		t.Errorf("bungkus dua lapis = %v", w2)
	}
}

func TestSoal01Rantai(t *testing.T) {
	defer jaga(t)
	if got := Rantai(nil); got != nil {
		t.Errorf("Rantai(nil) = %q, mau nil", got)
	}
	a := errors.New("a")
	cases := []struct {
		nama string
		err  error
		want []string
	}{
		{"satu", a, []string{"a"}},
		{"tiga lapis", fmt.Errorf("c: %w", fmt.Errorf("b: %w", a)), []string{"c: b: a", "b: a", "a"}},
		{"Unwrap nil", &pembungkus{"w", nil}, []string{"w"}},
		{"tipe kustom", &pembungkus{"luar", &pembungkus{"tengah", a}}, []string{"luar", "tengah", "a"}},
		{"%v memutus rantai", fmt.Errorf("x: %w", fmt.Errorf("y: %v", a)), []string{"x: y: a", "y: a"}},
		{"Join = ujung", fmt.Errorf("x: %w", errors.Join(a, errors.New("b"))), []string{"x: a\nb", "a\nb"}},
		{"PathError", &fs.PathError{Op: "open", Path: "/x", Err: fs.ErrNotExist},
			[]string{"open /x: file does not exist", "file does not exist"}},
	}
	for _, c := range cases {
		if got := Rantai(c.err); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Rantai = %q, mau %q", c.nama, got, c.want)
		}
	}
}

func TestSoal02NotFoundError(t *testing.T) {
	defer jaga(t)
	e := &NotFoundError{Resource: "user", ID: "42"}
	if e.Error() != "user 42 tidak ditemukan" {
		t.Errorf("Error() = %q, mau %q", e.Error(), "user 42 tidak ditemukan")
	}
	if !errors.Is(e, ErrNotFound) {
		t.Error("errors.Is(*NotFoundError, ErrNotFound) = false, mau true")
	}
	w := fmt.Errorf("handler: %w", fmt.Errorf("service: %w", e))
	if !errors.Is(w, ErrNotFound) {
		t.Error("errors.Is harus tetap true walau *NotFoundError dibungkus dua lapis")
	}
	if errors.Is(e, io.EOF) || errors.Is(e, errors.New("not found")) {
		t.Error("Is hanya boleh true untuk ErrNotFound (identitas, bukan pesan)")
	}
	if e.Is(nil) {
		t.Error("Is(nil) harus false")
	}
	if errors.Is(errors.New("lain"), ErrNotFound) {
		t.Error("error lain tidak boleh dianggap ErrNotFound")
	}
	var nf *NotFoundError
	if !errors.As(w, &nf) || nf.ID != "42" || nf.Resource != "user" {
		t.Errorf("errors.As ke *NotFoundError gagal atau datanya salah: %+v", nf)
	}
	p := &NotFoundError{Resource: "produk", ID: "KOPI-01"}
	if p.Error() != "produk KOPI-01 tidak ditemukan" {
		t.Errorf("Error() = %q", p.Error())
	}
}

func TestSoal03ValidasiPendaftaran(t *testing.T) {
	defer jaga(t)
	valid := Pendaftaran{Nama: "Budi", Email: "budi@contoh.id", Umur: 17}
	if err := ValidasiPendaftaran(valid); err != nil {
		t.Errorf("data valid menghasilkan error: %v", err)
	}

	cases := []struct {
		in   Pendaftaran
		want []FieldError
	}{
		{Pendaftaran{}, []FieldError{{"nama", "wajib diisi"}, {"email", "wajib diisi"}, {"umur", "minimal 17"}}},
		{Pendaftaran{Nama: "Budi", Email: "budi", Umur: 30}, []FieldError{{"email", "format tidak valid"}}},
		{Pendaftaran{Nama: "Budi", Email: "b@x", Umur: 16}, []FieldError{{"umur", "minimal 17"}}},
		{Pendaftaran{Email: "salah", Umur: 20}, []FieldError{{"nama", "wajib diisi"}, {"email", "format tidak valid"}}},
	}
	for _, c := range cases {
		err := ValidasiPendaftaran(c.in)
		if err == nil {
			t.Errorf("%+v: error nil, mau %d kesalahan", c.in, len(c.want))
			continue
		}
		var pesan []string
		for _, w := range c.want {
			pesan = append(pesan, w.Field+": "+w.Pesan)
		}
		wantMsg := ""
		for i, p := range pesan {
			if i > 0 {
				wantMsg += "\n"
			}
			wantMsg += p
		}
		if err.Error() != wantMsg {
			t.Errorf("%+v: pesan = %q, mau %q", c.in, err.Error(), wantMsg)
		}
		multi, ok := err.(interface{ Unwrap() []error })
		if !ok {
			t.Errorf("%+v: hasil harus dari errors.Join (punya Unwrap() []error)", c.in)
			continue
		}
		anak := multi.Unwrap()
		if len(anak) != len(c.want) {
			t.Errorf("%+v: jumlah error = %d, mau %d", c.in, len(anak), len(c.want))
			continue
		}
		for i, a := range anak {
			fe, ok := a.(*FieldError)
			if !ok || *fe != c.want[i] {
				t.Errorf("%+v: error ke-%d = %#v, mau &%#v", c.in, i, a, c.want[i])
			}
		}
		var first *FieldError
		if !errors.As(err, &first) || *first != c.want[0] {
			t.Errorf("%+v: errors.As harus menemukan *FieldError pertama", c.in)
		}
	}
}

func TestSoal04Walk(t *testing.T) {
	defer jaga(t)
	kumpul := func(err error, berhentiDi string) []string {
		var got []string
		Walk(err, func(e error) bool {
			got = append(got, e.Error())
			return e.Error() != berhentiDi
		})
		return got
	}

	called := false
	Walk(nil, func(error) bool { called = true; return true })
	if called {
		t.Error("Walk(nil, fn) tidak boleh memanggil fn")
	}

	d := errors.New("D")
	pohon := simpul{"A", []error{simpul{"B", []error{d}}, errors.New("C")}}
	cases := []struct {
		nama     string
		err      error
		berhenti string
		want     []string
	}{
		{"pre-order", pohon, "", []string{"A", "B", "D", "C"}},
		{"stop di B", pohon, "B", []string{"A", "B"}},
		{"stop di D (jangan lanjut ke C)", pohon, "D", []string{"A", "B", "D"}},
		{"rantai tunggal", &pembungkus{"x", &pembungkus{"y", d}}, "", []string{"x", "y", "D"}},
		{"Unwrap nil dilewati", &pembungkus{"x", nil}, "", []string{"x"}},
		{"anak nil dilewati", simpul{"R", []error{nil, d, nil}}, "", []string{"R", "D"}},
		{"campuran", &pembungkus{"top", simpul{"M", []error{&pembungkus{"k1", d}, simpul{"k2", nil}}}}, "",
			[]string{"top", "M", "k1", "D", "k2"}},
	}
	for _, c := range cases {
		if got := kumpul(c.err, c.berhenti); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: kunjungan = %q, mau %q", c.nama, got, c.want)
		}
	}

	// urutan harus sama dengan errors.As: yang pertama ditemukan menang
	fe1, fe2 := &FieldError{"a", "1"}, &FieldError{"b", "2"}
	j := fmt.Errorf("x: %w", errors.Join(fmt.Errorf("y: %w", fe1), fe2))
	var first error
	Walk(j, func(e error) bool {
		if _, ok := e.(*FieldError); ok {
			first = e
			return false
		}
		return true
	})
	var viaAs *FieldError
	errors.As(j, &viaAs)
	if first != error(viaAs) {
		t.Errorf("FieldError pertama dari Walk = %v, errors.As = %v", first, viaAs)
	}
}

func TestSoal05Is(t *testing.T) {
	defer jaga(t)
	a, b := errors.New("a"), errors.New("b")
	sentinel := errors.New("sentinel")
	cases := []struct {
		nama        string
		err, target error
	}{
		{"nil nil", nil, nil},
		{"nil vs a", nil, a},
		{"a vs nil", a, nil},
		{"sama", a, a},
		{"beda", a, b},
		{"pesan sama, identitas beda", errors.New("a"), a},
		{"dibungkus", fmt.Errorf("x: %w", fmt.Errorf("y: %w", a)), a},
		{"diputus %v", fmt.Errorf("x: %v", a), a},
		{"multi %w kanan", fmt.Errorf("%w + %w", b, a), a},
		{"join dalam", fmt.Errorf("z: %w", errors.Join(b, fmt.Errorf("q: %w", a))), a},
		{"join tidak ada", errors.Join(b, sentinel), a},
		{"method Is", fmt.Errorf("w: %w", samaDengan{sentinel}), sentinel},
		{"method Is salah target", samaDengan{sentinel}, a},
		{"syscall Errno", fmt.Errorf("open: %w", syscall.ENOENT), fs.ErrNotExist},
		{"PathError", &fs.PathError{Op: "open", Path: "/x", Err: syscall.ENOENT}, fs.ErrNotExist},
		{"target tidak comparable", errSlice{"x"}, errSlice{"x"}},
		{"err tidak comparable", fmt.Errorf("w: %w", errSlice{"x"}), a},
		{"Unwrap nil", &pembungkus{"p", nil}, a},
		{"anak nil di multi", simpul{"s", []error{nil, a}}, a},
		{"Is di tengah pohon", simpul{"s", []error{b, &pembungkus{"p", samaDengan{a}}}}, a},
	}
	for _, c := range cases {
		want := errors.Is(c.err, c.target)
		var got bool
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s: Is panic: %v", c.nama, r)
				}
			}()
			got = Is(c.err, c.target)
		}()
		if got != want {
			t.Errorf("%s: Is = %v, mau %v", c.nama, got, want)
		}
	}
}

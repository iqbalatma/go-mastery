package ifacelab

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
)

// aman menjalankan f dan mengubah panic menjadi kegagalan test.
func aman(t *testing.T, nama string, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s panic: %v", nama, r)
		}
	}()
	f()
}

func TestPemanasan01Describe(t *testing.T) {
	type kotak struct{ X int }
	cases := []struct {
		in   any
		want string
	}{
		{nil, "nil"},
		{42, "int 42"},
		{-7, "int -7"},
		{"halo", `string "halo"`},
		{"", `string ""`},
		{true, "bool true"},
		{[]int{1, 2, 3}, "[]int len=3"},
		{[]int(nil), "[]int len=0"},
		{Status(1), "stringer aktif"},
		{Status(9), "stringer Status(9)"},
		{3.5, "lain float64"},
		{int64(42), "lain int64"},
		{&kotak{1}, "lain *ifacelab.kotak"},
	}
	for _, c := range cases {
		aman(t, fmt.Sprintf("Describe(%#v)", c.in), func() {
			if got := Describe(c.in); got != c.want {
				t.Errorf("Describe(%#v) = %q, mau %q", c.in, got, c.want)
			}
		})
	}
}

func TestPemanasan02TotalLuas(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if got := (Persegi{3}).Luas(); !near(got, 9) {
		t.Errorf("Persegi{3}.Luas() = %v, mau 9", got)
	}
	if got := (Lingkaran{2}).Luas(); !near(got, 4*math.Pi) {
		t.Errorf("Lingkaran{2}.Luas() = %v, mau %v", got, 4*math.Pi)
	}
	bs := []Bangun{Persegi{2}, Lingkaran{1}, Persegi{0.5}}
	if got, want := TotalLuas(bs), 4+math.Pi+0.25; !near(got, want) {
		t.Errorf("TotalLuas = %v, mau %v", got, want)
	}
	if got := TotalLuas(nil); got != 0 {
		t.Errorf("TotalLuas(nil) = %v, mau 0", got)
	}
}

func TestSoal01Validate(t *testing.T) {
	valid := User{Nama: "Budi", Email: "budi@x.id", Umur: 20}
	cases := []struct {
		u     User
		field string // "" berarti harus lolos
	}{
		{valid, ""},
		{User{Nama: "Ani", Email: "ani@x.id", Umur: 17}, ""},
		{User{Nama: " ", Email: "x@y", Umur: 30}, "nama"},
		{User{Nama: "Ani", Email: "ani.x.id", Umur: 30}, "email"},
		{User{Nama: "Ani", Email: "ani@x.id", Umur: 16}, "umur"},
		{User{}, "nama"}, // semua gagal → yang pertama: nama
		{User{Nama: "Ani", Umur: 1}, "email"},
	}
	for _, c := range cases {
		err := Validate(c.u)
		if c.field == "" {
			if err != nil {
				t.Errorf("Validate(%+v): err != nil (%T, %v), mau nil. "+
					"Ingat jebakan pointer nil di dalam interface error!", c.u, err, err)
			}
			continue
		}
		var ve *ValidationError
		if !errors.As(err, &ve) || ve == nil {
			t.Errorf("Validate(%+v) = %v, mau *ValidationError dengan Field %q", c.u, err, c.field)
			continue
		}
		if ve.Field != c.field {
			t.Errorf("Validate(%+v): Field = %q, mau %q", c.u, ve.Field, c.field)
		}
	}
}

func TestSoal02Kemampuan(t *testing.T) {
	cases := []struct {
		nama string
		in   any
		want []string
	}{
		{"Akun value", Akun{"a"}, []string{"Penamaan"}},
		{"*Akun", &Akun{"a"}, []string{"Penamaan", "PengubahNama"}},
		{"Status", Status(1), []string{"fmt.Stringer"}},
		{"*Status", new(Status), []string{"fmt.Stringer"}},
		{"*ValidationError", &ValidationError{}, []string{"error"}},
		{"ValidationError value", ValidationError{}, []string{}},
		{"errors.New", errors.New("x"), []string{"error"}},
		{"int", 42, []string{}},
		{"nil", nil, []string{}},
	}
	for _, c := range cases {
		aman(t, "Kemampuan("+c.nama+")", func() {
			got := Kemampuan(c.in)
			if got == nil || !reflect.DeepEqual(got, c.want) {
				t.Errorf("Kemampuan(%s) = %#v, mau %#v", c.nama, got, c.want)
			}
		})
	}
}

func TestSoal03IsNil(t *testing.T) {
	var (
		pInt  *int
		ve    *ValidationError
		m     map[string]int
		s     []int
		ch    chan int
		fn    func()
		errIf error = ve // interface error berisi pointer nil
		x           = 5
	)
	cases := []struct {
		nama string
		in   any
		want bool
	}{
		{"nil", nil, true},
		{"*int nil", pInt, true},
		{"*ValidationError nil", ve, true},
		{"error berisi nil", errIf, true},
		{"map nil", m, true},
		{"slice nil", s, true},
		{"chan nil", ch, true},
		{"func nil", fn, true},
		{"0", 0, false},
		{"string kosong", "", false},
		{"struct kosong", struct{}{}, false},
		{"array", [2]int{}, false},
		{"pointer non-nil", &x, false},
		{"slice kosong non-nil", []int{}, false},
		{"map non-nil", map[string]int{}, false},
		{"func non-nil", func() {}, false},
	}
	for _, c := range cases {
		aman(t, "IsNil("+c.nama+")", func() {
			if got := IsNil(c.in); got != c.want {
				t.Errorf("IsNil(%s) = %v, mau %v", c.nama, got, c.want)
			}
		})
	}
}

func TestSoal04SafeEqual(t *testing.T) {
	type wadah struct{ X any }
	e1, e2 := errors.New("a"), errors.New("a")
	cases := []struct {
		nama    string
		a, b    any
		want    bool
		wantErr bool
	}{
		{"int sama", 1, 1, true, false},
		{"int beda", 1, 2, false, false},
		{"int vs int64", 1, int64(1), false, false},
		{"string", "go", "go", true, false},
		{"nil nil", nil, nil, true, false},
		{"nil vs 0", nil, 0, false, false},
		{"error sama pointer", e1, e1, true, false},
		{"error beda pointer", e1, e2, false, false},
		{"slice vs slice", []int{1}, []int{1}, false, true},
		{"map vs map", map[string]int{}, map[string]int{}, false, true},
		{"func vs func", func() {}, func() {}, false, true},
		{"slice vs string (tipe beda)", []int{1}, "x", false, false},
		{"struct berisi slice", wadah{[]int{1}}, wadah{[]int{1}}, false, true},
		{"struct berisi int", wadah{1}, wadah{1}, true, false},
		{"array", [2]int{1, 2}, [2]int{1, 2}, true, false},
	}
	for _, c := range cases {
		aman(t, "SafeEqual("+c.nama+")", func() {
			got, err := SafeEqual(c.a, c.b)
			if got != c.want {
				t.Errorf("SafeEqual(%s) = %v, mau %v", c.nama, got, c.want)
			}
			if c.wantErr && !errors.Is(err, ErrNotComparable) {
				t.Errorf("SafeEqual(%s): err = %v, mau ErrNotComparable", c.nama, err)
			}
			if !c.wantErr && err != nil {
				t.Errorf("SafeEqual(%s): err = %v, mau nil", c.nama, err)
			}
		})
	}
}

// ganda memenuhi fmt.Stringer DAN error.
type ganda struct{}

func (ganda) String() string { return "ganda" }
func (ganda) Error() string  { return "ganda" }

func TestSoal05Dispatcher(t *testing.T) {
	t.Run("zero value dan nil", func(t *testing.T) {
		var d Dispatcher
		aman(t, "Dispatch kosong", func() {
			if got, ok := d.Dispatch(1); ok || got != "" {
				t.Errorf("Dispatcher kosong: Dispatch(1) = %q,%v, mau \"\",false", got, ok)
			}
			Register(&d, func(n int) string { return "int" })
			if _, ok := d.Dispatch(nil); ok {
				t.Error("Dispatch(nil) harus ok=false")
			}
		})
	})

	t.Run("tipe persis dan interface", func(t *testing.T) {
		var d Dispatcher
		aman(t, "Dispatcher", func() {
			Register(&d, func(n int) string { return fmt.Sprintf("int %d", n) })
			Register(&d, func(s string) string { return "string " + s })
			Register(&d, func(s fmt.Stringer) string { return "stringer " + s.String() })
			Register(&d, func(e error) string { return "error " + e.Error() })
			Register(&d, func(ve *ValidationError) string { return "validasi " + ve.Field })

			cases := []struct {
				in     any
				want   string
				wantOK bool
			}{
				{5, "int 5", true},
				{"go", "string go", true},
				{&ValidationError{Field: "email"}, "validasi email", true}, // persis menang atas error
				{errors.New("boom"), "error boom", true},
				{Status(2), "stringer nonaktif", true},
				{ganda{}, "stringer ganda", true}, // Stringer didaftarkan lebih dulu dari error
				{3.5, "", false},
				{int64(5), "", false},
				{ValidationError{}, "", false}, // value: tidak punya Error()
			}
			for _, c := range cases {
				got, ok := d.Dispatch(c.in)
				if got != c.want || ok != c.wantOK {
					t.Errorf("Dispatch(%#v) = %q,%v, mau %q,%v", c.in, got, ok, c.want, c.wantOK)
				}
			}
		})
	})

	t.Run("daftar ulang mengganti handler", func(t *testing.T) {
		var d Dispatcher
		aman(t, "Dispatcher", func() {
			Register(&d, func(e error) string { return "error-1" })
			Register(&d, func(s fmt.Stringer) string { return "stringer" })
			Register(&d, func(e error) string { return "error-2" }) // ganti, posisi tetap pertama
			Register(&d, func(n int) string { return "lama" })
			Register(&d, func(n int) string { return "baru" })
			if got, _ := d.Dispatch(1); got != "baru" {
				t.Errorf("Dispatch(1) = %q, mau \"baru\"", got)
			}
			if got, _ := d.Dispatch(ganda{}); got != "error-2" {
				t.Errorf("Dispatch(ganda{}) = %q, mau \"error-2\" (error didaftarkan pertama)", got)
			}
		})
	})
}

package stringlab

import (
	"strings"
	"testing"
	"unicode/utf8"
	"unsafe"
)

var sink string

func TestPemanasan01HurufPertama(t *testing.T) {
	cases := []struct{ in, want string }{
		{"apel", "a"},
		{"Zebra", "Z"},
		{"émail", "é"},
		{"日本", "日"},
		{"👍ok", "👍"},
		{"", ""},
	}
	for _, c := range cases {
		if got := HurufPertama(c.in); got != c.want {
			t.Errorf("HurufPertama(%q) = %q, mau %q", c.in, got, c.want)
		}
	}
}

func TestPemanasan02HitungHuruf(t *testing.T) {
	cases := []struct {
		in     string
		target rune
		want   int
	}{
		{"banana", 'a', 3},
		{"banana", 'z', 0},
		{"héhé", 'é', 2},
		{"héhé", 'e', 0},
		{"日本日本日", '日', 3},
		{"👍👍x", '👍', 2},
		{"", 'a', 0},
	}
	for _, c := range cases {
		if got := HitungHuruf(c.in, c.target); got != c.want {
			t.Errorf("HitungHuruf(%q, %q) = %d, mau %d", c.in, c.target, got, c.want)
		}
	}
}

func TestSoal01Stats(t *testing.T) {
	cases := []struct {
		in           string
		bytes, runes int
		valid        bool
	}{
		{"", 0, 0, true},
		{"hello", 5, 5, true},
		{"héllo", 6, 5, true},
		{"日本", 6, 2, true},
		{"👍", 4, 1, true},
		{"a\xffb", 3, 3, false},
		{"\xe6\x97", 2, 2, false}, // "日" yang terpotong
	}
	for _, c := range cases {
		b, r, v := Stats(c.in)
		if b != c.bytes || r != c.runes || v != c.valid {
			t.Errorf("Stats(%q) = (%d, %d, %v), mau (%d, %d, %v)", c.in, b, r, v, c.bytes, c.runes, c.valid)
		}
	}
}

func TestSoal02ReverseRunes(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"abc", "cba"},
		{"héllo", "olléh"},
		{"日本語", "語本日"},
		{"a👍b", "b👍a"},
		{"a\xffb", "b�a"},
	}
	for _, c := range cases {
		got := ReverseRunes(c.in)
		if got != c.want {
			t.Errorf("ReverseRunes(%q) = %q, mau %q", c.in, got, c.want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("ReverseRunes(%q) menghasilkan UTF-8 tidak valid: %q", c.in, got)
		}
	}
}

func TestSoal03Truncate(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"hello", 3, "hel"},
		{"hello", 5, "hello"},
		{"hello", 10, "hello"},
		{"hello", 0, ""},
		{"hello", -1, ""},
		{"", 5, ""},
		{"日本語", 2, "日本"},
		{"👍👍", 1, "👍"},
		{"a\xffb", 2, "a\xff"},
	}
	for _, c := range cases {
		if got := Truncate(c.in, c.n); got != c.want {
			t.Errorf("Truncate(%q, %d) = %q, mau %q", c.in, c.n, got, c.want)
		}
	}

	long := strings.Repeat("héllo 日本 ", 100)
	if got := Truncate(long, 7); got != "héllo 日" {
		t.Fatalf("Truncate(long, 7) = %q, mau %q", got, "héllo 日")
	}
	allocs := testing.AllocsPerRun(100, func() { sink = Truncate(long, 50) })
	if allocs != 0 {
		t.Errorf("Truncate melakukan %.0f alokasi, mau 0 (kembalikan substring)", allocs)
	}
}

func TestSoal04IsPalindrome(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"", true},
		{"!!!", true},
		{"A man, a plan, a canal: Panama", true},
		{"Kasur ini rusak", true},
		{"été", true},
		{"日本日", true},
		{"Æbæ", true},
		{"12321", true},
		{"abc", false},
		{"0P", false},
		{"ab", false},
		{"日本", false},
	}
	for _, c := range cases {
		if got := IsPalindrome(c.in); got != c.want {
			t.Errorf("IsPalindrome(%q) = %v, mau %v", c.in, got, c.want)
		}
	}
}

func TestSoal05ExtractToken(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Bearer abc123", "abc123"},
		{"bearer abc", "abc"},
		{"BEARER   xyz  ", "xyz"},
		{"Bearer eyJhbGciOi.payload.sig", "eyJhbGciOi.payload.sig"},
		{"Basic abc", ""},
		{"Bearer", ""},
		{"Bearer ", ""},
		{"Bearer    ", ""},
		{"Bearerabc", ""},
		{"Bea", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := ExtractToken(c.in); got != c.want {
			t.Errorf("ExtractToken(%q) = %q, mau %q", c.in, got, c.want)
		}
	}

	// Header besar di heap: token tidak boleh menunjuk ke dalam memori header.
	header := "Bearer " + strings.Repeat("t", 64) + strings.Repeat(" ", 1<<16)
	tok := ExtractToken(header)
	if tok != strings.Repeat("t", 64) {
		t.Fatalf("ExtractToken(header besar) = %q", tok)
	}
	start := uintptr(unsafe.Pointer(unsafe.StringData(header)))
	p := uintptr(unsafe.Pointer(unsafe.StringData(tok)))
	if p >= start && p < start+uintptr(len(header)) {
		t.Errorf("token masih berbagi memori dengan header (substring). Gunakan strings.Clone")
	}
}

func TestSoal06CSVLine(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		{nil, ""},
		{[]string{}, ""},
		{[]string{"a"}, "a"},
		{[]string{"a", "b", "c"}, "a,b,c"},
		{[]string{"", ""}, ","},
		{[]string{"a,b", "c"}, `"a,b",c`},
		{[]string{`say "hi"`}, `"say ""hi"""`},
		{[]string{"line\nbreak"}, "\"line\nbreak\""},
		{[]string{"x\ry", "z"}, "\"x\ry\",z"},
		{[]string{"日本", "👍,ok"}, `日本,"👍,ok"`},
	}
	for _, c := range cases {
		if got := CSVLine(c.in); got != c.want {
			t.Errorf("CSVLine(%q) = %q, mau %q", c.in, got, c.want)
		}
	}

	fields := []string{"id", "name, full", `q"uote`, "plain", strings.Repeat("x", 500)}
	allocs := testing.AllocsPerRun(100, func() { sink = CSVLine(fields) })
	if allocs > 1 {
		t.Errorf("CSVLine melakukan %.0f alokasi, maksimal 1 (hitung ukuran lalu Grow)", allocs)
	}
}

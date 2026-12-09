package slicelab

import (
	"fmt"
	"reflect"
	"testing"
)

func eq(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPemanasan01Duplicate(t *testing.T) {
	for _, in := range [][]int{{1, 2, 3}, {42}, {}, nil} {
		orig := append([]int(nil), in...)
		got := Duplicate(in)
		if !eq(got, orig) {
			t.Errorf("Duplicate(%v) = %v, mau %v", orig, got, orig)
			continue
		}
		if len(got) > 0 {
			if &got[0] == &in[0] {
				t.Errorf("Duplicate(%v): hasil masih berbagi backing array dengan input", orig)
			}
			got[0] = -999
			if in[0] != orig[0] {
				t.Errorf("mengubah hasil Duplicate ikut mengubah input: %v", in)
			}
		}
	}
}

func TestPemanasan02AddToAll(t *testing.T) {
	cases := []struct {
		in   []int
		n    int
		want []int
	}{
		{[]int{1, 2, 3}, 10, []int{11, 12, 13}},
		{[]int{5, 5}, -5, []int{0, 0}},
		{[]int{7}, 0, []int{7}},
		{[]int{}, 3, []int{}},
	}
	for _, c := range cases {
		s := append([]int{}, c.in...)
		AddToAll(s, c.n)
		if !eq(s, c.want) {
			t.Errorf("setelah AddToAll(%v, %d), slice = %v, mau %v", c.in, c.n, s, c.want)
		}
	}
	AddToAll(nil, 1) // tidak boleh panic

	// Sub-slice: hanya bagian yang terlihat yang berubah, dan perubahan terlihat di slice induk.
	parent := []int{1, 2, 3, 4}
	AddToAll(parent[1:3], 100)
	if !eq(parent, []int{1, 102, 103, 4}) {
		t.Errorf("AddToAll(parent[1:3], 100) → parent = %v, mau [1 102 103 4]", parent)
	}
}

func TestSoal01RemoveAt(t *testing.T) {
	cases := []struct {
		in   []int
		i    int
		want []int
	}{
		{[]int{1, 2, 3, 4}, 0, []int{2, 3, 4}},
		{[]int{1, 2, 3, 4}, 2, []int{1, 2, 4}},
		{[]int{1, 2, 3, 4}, 3, []int{1, 2, 3}},
		{[]int{7}, 0, []int{}},
		{[]int{1, 2}, -1, []int{1, 2}},
		{[]int{1, 2}, 2, []int{1, 2}},
	}
	for _, c := range cases {
		in := append([]int(nil), c.in...)
		got := RemoveAt(in, c.i)
		if !eq(got, c.want) || got == nil {
			t.Errorf("RemoveAt(%v, %d) = %v, mau %v", c.in, c.i, got, c.want)
		}
	}

	t.Run("in-place tanpa alokasi", func(t *testing.T) {
		buf := make([]int, 100)
		allocs := testing.AllocsPerRun(100, func() {
			s := buf[:10]
			_ = RemoveAt(s, 3)
		})
		if allocs != 0 {
			t.Errorf("RemoveAt melakukan %.0f alokasi, mau 0", allocs)
		}
		s := []int{1, 2, 3}
		got := RemoveAt(s, 0)
		if len(got) > 0 && &got[0] != &s[0] {
			t.Error("hasil harus memakai backing array yang sama dengan input")
		}
	})
}

func TestSoal02Insert(t *testing.T) {
	cases := []struct {
		in   []int
		i, v int
		want []int
	}{
		{[]int{1, 2, 3}, 0, 9, []int{9, 1, 2, 3}},
		{[]int{1, 2, 3}, 1, 9, []int{1, 9, 2, 3}},
		{[]int{1, 2, 3}, 3, 9, []int{1, 2, 3, 9}},
		{nil, 0, 9, []int{9}},
		{[]int{1, 2}, 5, 9, []int{1, 2}},
		{[]int{1, 2}, -1, 9, []int{1, 2}},
	}
	for _, c := range cases {
		in := append([]int(nil), c.in...)
		if got := Insert(in, c.i, c.v); !eq(got, c.want) {
			t.Errorf("Insert(%v, %d, %d) = %v, mau %v", c.in, c.i, c.v, got, c.want)
		}
	}

	t.Run("pakai cap yang ada", func(t *testing.T) {
		s := make([]int, 3, 10)
		s[0], s[1], s[2] = 1, 2, 3
		got := Insert(s, 1, 9)
		if !eq(got, []int{1, 9, 2, 3}) {
			t.Fatalf("got %v", got)
		}
		if &got[0] != &s[0] {
			t.Error("cap masih cukup, tapi hasil pindah ke backing array baru")
		}
		buf := make([]int, 0, 64)
		allocs := testing.AllocsPerRun(100, func() {
			x := buf[:5]
			_ = Insert(x, 2, 1)
		})
		if allocs != 0 {
			t.Errorf("Insert melakukan %.0f alokasi padahal cap cukup", allocs)
		}
	})
}

func TestSoal03SafeAppend(t *testing.T) {
	backing := []int{1, 2, 3, -1, -1, -1}
	base := backing[:3] // len 3, cap 6

	x := SafeAppend(base, 10)
	y := SafeAppend(base, 20, 21)

	if !eq(x, []int{1, 2, 3, 10}) {
		t.Errorf("x = %v, mau [1 2 3 10]", x)
	}
	if !eq(y, []int{1, 2, 3, 20, 21}) {
		t.Errorf("y = %v, mau [1 2 3 20 21]", y)
	}
	if !eq(backing, []int{1, 2, 3, -1, -1, -1}) {
		t.Errorf("backing array pemanggil tertulis: %v", backing)
	}
	if len(x) > 0 {
		x[0] = 100
		if base[0] != 1 {
			t.Error("mengubah hasil SafeAppend ikut mengubah input")
		}
	}
	if got := SafeAppend(nil); got == nil || len(got) != 0 {
		// hasil nil untuk input kosong juga wajar, tapi test ini memastikan tidak panic
		_ = got
	}
	if got := SafeAppend(nil, 1); !eq(got, []int{1}) {
		t.Errorf("SafeAppend(nil, 1) = %v", got)
	}
}

func TestSoal04Chunk(t *testing.T) {
	cases := []struct {
		in   []int
		size int
		want [][]int
	}{
		{[]int{1, 2, 3, 4, 5}, 2, [][]int{{1, 2}, {3, 4}, {5}}},
		{[]int{1, 2, 3, 4}, 2, [][]int{{1, 2}, {3, 4}}},
		{[]int{1, 2, 3}, 5, [][]int{{1, 2, 3}}},
		{[]int{1, 2, 3}, 0, nil},
		{[]int{1, 2, 3}, -1, nil},
		{nil, 3, nil},
	}
	for _, c := range cases {
		got := Chunk(c.in, c.size)
		if fmt.Sprint(got) != fmt.Sprint(c.want) || (c.want == nil) != (got == nil) {
			t.Errorf("Chunk(%v, %d) = %v, mau %v", c.in, c.size, got, c.want)
		}
	}

	s := []int{1, 2, 3, 4, 5, 6}
	ch := Chunk(s, 2)
	if len(ch) != 3 {
		t.Fatalf("butuh 3 potongan, dapat %d", len(ch))
	}
	if &ch[1][0] != &s[2] {
		t.Error("potongan harus berbagi backing array dengan input (zero-copy)")
	}
	_ = append(ch[0], 99)
	if s[2] != 3 || ch[1][0] != 3 {
		t.Errorf("append ke potongan pertama menimpa potongan kedua: s=%v", s)
	}
}

func TestSoal05Compact(t *testing.T) {
	cases := []struct{ in, want []int }{
		{[]int{1, 1, 2, 2, 2, 1, 3, 3}, []int{1, 2, 1, 3}},
		{[]int{1, 2, 3}, []int{1, 2, 3}},
		{[]int{5, 5, 5}, []int{5}},
		{[]int{}, []int{}},
	}
	for _, c := range cases {
		in := append([]int{}, c.in...)
		if got := Compact(in); !eq(got, c.want) {
			t.Errorf("Compact(%v) = %v, mau %v", c.in, got, c.want)
		}
	}

	t.Run("string", func(t *testing.T) {
		got := Compact([]string{"a", "a", "b", "a"})
		if !reflect.DeepEqual(got, []string{"a", "b", "a"}) {
			t.Errorf("got %q", got)
		}
	})

	t.Run("ekor di-nol-kan", func(t *testing.T) {
		a, b := new(int), new(int)
		s := []*int{a, a, a, b, b}
		got := Compact(s)
		if len(got) != 2 || got[0] != a || got[1] != b {
			t.Fatalf("got len %d", len(got))
		}
		for i, p := range s[len(got):] {
			if p != nil {
				t.Errorf("s[%d] masih menahan pointer; harus nil", len(got)+i)
			}
		}
	})

	t.Run("tanpa alokasi", func(t *testing.T) {
		src := []int{1, 1, 2, 3, 3, 3, 4}
		buf := make([]int, len(src))
		allocs := testing.AllocsPerRun(100, func() {
			copy(buf, src)
			_ = Compact(buf)
		})
		if allocs != 0 {
			t.Errorf("Compact melakukan %.0f alokasi, mau 0", allocs)
		}
	})
}

func TestSoal06Stack(t *testing.T) {
	var s Stack[string] // zero value harus langsung bisa dipakai
	if _, ok := s.Pop(); ok {
		t.Error("Pop pada stack kosong harus ok=false")
	}
	s.Push("a")
	s.Push("b")
	s.Push("c")
	if s.Len() != 3 {
		t.Fatalf("Len = %d, mau 3", s.Len())
	}
	for _, want := range []string{"c", "b", "a"} {
		got, ok := s.Pop()
		if !ok || got != want {
			t.Fatalf("Pop = %q,%v, mau %q,true", got, ok, want)
		}
	}
	if s.Len() != 0 {
		t.Errorf("Len = %d setelah semua di-Pop", s.Len())
	}

	t.Run("slot di-nol-kan", func(t *testing.T) {
		var p Stack[*int]
		x, y := new(int), new(int)
		p.Push(x)
		p.Push(y)
		p.Pop()
		full := p.items[:cap(p.items)]
		if len(full) < 2 || full[1] != nil {
			t.Error("slot yang di-Pop masih menahan pointer")
		}
	})

	t.Run("shrink", func(t *testing.T) {
		var p Stack[int]
		for i := range 1000 {
			p.Push(i)
		}
		peak := cap(p.items)
		if peak < 1000 {
			t.Fatalf("cap %d < 1000", peak)
		}
		for p.Len() > 10 {
			p.Pop()
		}
		if c := cap(p.items); c > 64 && p.Len() <= c/4 {
			t.Errorf("cap masih %d untuk %d elemen; harus menyusut", c, p.Len())
		}
		if cap(p.items) >= peak {
			t.Error("cap tidak pernah menyusut")
		}
		for want := 9; want >= 0; want-- {
			if got, ok := p.Pop(); !ok || got != want {
				t.Fatalf("setelah shrink, Pop = %d,%v, mau %d", got, ok, want)
			}
		}
	})
}

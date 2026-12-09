package structlab

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"
	"unsafe"
)

// ---------------------------------------------------------------------
// Pemanasan
// ---------------------------------------------------------------------

func TestPemanasan01ConfigAddr(t *testing.T) {
	cases := []struct {
		c    Config
		want string
	}{
		{Config{}, "localhost:8080"},
		{Config{Host: "api.local"}, "api.local:8080"},
		{Config{Port: 3000}, "localhost:3000"},
		{Config{Host: "10.0.0.1", Port: 9000}, "10.0.0.1:9000"},
	}
	for _, c := range cases {
		if got := c.c.Addr(); got != c.want {
			t.Errorf("%+v.Addr() = %q, mau %q", c.c, got, c.want)
		}
	}

	var zero Config // zero value harus langsung bisa dipakai
	if got := zero.Addr(); got != "localhost:8080" {
		t.Errorf("zero value Config.Addr() = %q, mau %q", got, "localhost:8080")
	}
}

func TestPemanasan02CountUnique(t *testing.T) {
	cases := []struct {
		in   []Point
		want int
	}{
		{[]Point{{1, 2}, {3, 4}, {1, 2}}, 2},
		{[]Point{{0, 0}, {0, 0}, {0, 0}}, 1},
		{[]Point{{1, 2}, {2, 1}}, 2},
		{[]Point{{5, 5}}, 1},
		{[]Point{}, 0},
		{nil, 0},
	}
	for _, c := range cases {
		if got := CountUnique(c.in); got != c.want {
			t.Errorf("CountUnique(%v) = %d, mau %d", c.in, got, c.want)
		}
	}
}

// ---------------------------------------------------------------------
// Soal 1
// ---------------------------------------------------------------------

func TestSoal01SusunUlangField(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("test ukuran hanya berlaku untuk arsitektur 64-bit")
	}

	want := map[string]reflect.Type{
		"Active": reflect.TypeFor[bool](),
		"ID":     reflect.TypeFor[int64](),
		"Flag":   reflect.TypeFor[bool](),
		"Count":  reflect.TypeFor[int32](),
		"Name":   reflect.TypeFor[string](),
		"Level":  reflect.TypeFor[uint8](),
		"Score":  reflect.TypeFor[float64](),
		"Kind":   reflect.TypeFor[uint16](),
	}

	typ := reflect.TypeFor[Event]()
	if typ.NumField() != len(want) {
		t.Fatalf("Event punya %d field, harus tepat %d (jangan tambah/hapus field)", typ.NumField(), len(want))
	}
	for i := range typ.NumField() {
		f := typ.Field(i)
		wt, ok := want[f.Name]
		if !ok {
			t.Fatalf("field tidak dikenal: %s", f.Name)
		}
		if f.Type != wt {
			t.Fatalf("field %s bertipe %v, harus %v", f.Name, f.Type, wt)
		}
	}

	const optimal = 48
	if got := unsafe.Sizeof(Event{}); got != optimal {
		t.Fatalf("unsafe.Sizeof(Event{}) = %d byte, target %d byte", got, optimal)
	}
}

// ---------------------------------------------------------------------
// Soal 2
// ---------------------------------------------------------------------

func TestSoal02StackZeroValue(t *testing.T) {
	t.Run("zero value kosong", func(t *testing.T) {
		var s Stack[int]
		if s.Len() != 0 {
			t.Fatalf("Len() zero value = %d, want 0", s.Len())
		}
		if v, ok := s.Pop(); ok || v != 0 {
			t.Fatalf("Pop() pada stack kosong = (%v,%v), want (0,false)", v, ok)
		}
		if v, ok := s.Peek(); ok || v != 0 {
			t.Fatalf("Peek() pada stack kosong = (%v,%v), want (0,false)", v, ok)
		}
	})

	t.Run("LIFO", func(t *testing.T) {
		var s Stack[string]
		for _, v := range []string{"a", "b", "c"} {
			s.Push(v)
		}
		if s.Len() != 3 {
			t.Fatalf("Len() = %d, want 3", s.Len())
		}
		if v, ok := s.Peek(); !ok || v != "c" {
			t.Fatalf("Peek() = (%q,%v), want (\"c\",true)", v, ok)
		}
		if s.Len() != 3 {
			t.Fatalf("Peek tidak boleh mengubah Len, dapat %d", s.Len())
		}
		for _, want := range []string{"c", "b", "a"} {
			v, ok := s.Pop()
			if !ok || v != want {
				t.Fatalf("Pop() = (%q,%v), want (%q,true)", v, ok, want)
			}
		}
		if _, ok := s.Pop(); ok {
			t.Fatal("Pop() setelah kosong harus ok=false")
		}
	})

	t.Run("bisa dipakai lagi setelah kosong", func(t *testing.T) {
		var s Stack[int]
		s.Push(1)
		s.Pop()
		s.Push(2)
		if v, ok := s.Pop(); !ok || v != 2 {
			t.Fatalf("Pop() = (%v,%v), want (2,true)", v, ok)
		}
	})

	t.Run("sebagai field struct lain", func(t *testing.T) {
		var holder struct{ S Stack[int] }
		holder.S.Push(42)
		if v, _ := holder.S.Peek(); v != 42 {
			t.Fatalf("Peek() = %v, want 42", v)
		}
	})
}

// ---------------------------------------------------------------------
// Soal 3
// ---------------------------------------------------------------------

func TestSoal03SafeSet(t *testing.T) {
	t.Run("tidak membocorkan Lock/Unlock", func(t *testing.T) {
		pt := reflect.TypeFor[*SafeSet]()
		for _, m := range []string{"Lock", "Unlock", "RLock", "RUnlock", "TryLock"} {
			if _, ok := pt.MethodByName(m); ok {
				t.Fatalf("*SafeSet punya method publik %s: jangan embed mutex, jadikan field unexported", m)
			}
		}
	})

	t.Run("operasi dasar zero value", func(t *testing.T) {
		var s SafeSet
		if s.Has("x") || s.Len() != 0 {
			t.Fatal("zero value harus kosong")
		}
		if !s.Add("x") {
			t.Fatal("Add pertama harus true")
		}
		if s.Add("x") {
			t.Fatal("Add duplikat harus false")
		}
		if !s.Has("x") || s.Len() != 1 {
			t.Fatalf("Has/Len salah: has=%v len=%d", s.Has("x"), s.Len())
		}
		if !s.Remove("x") {
			t.Fatal("Remove elemen yang ada harus true")
		}
		if s.Remove("x") {
			t.Fatal("Remove elemen yang tidak ada harus false")
		}
		if s.Len() != 0 {
			t.Fatalf("Len = %d, want 0", s.Len())
		}
	})

	t.Run("concurrent", func(t *testing.T) {
		var s SafeSet
		var wg sync.WaitGroup
		var mu sync.Mutex
		newCount := 0
		for g := range 50 {
			wg.Go(func() {
				for i := range 100 {
					if s.Add(fmt.Sprint(i)) {
						mu.Lock()
						newCount++
						mu.Unlock()
					}
					s.Has(fmt.Sprint(g))
					s.Len()
				}
			})
		}
		wg.Wait()
		if s.Len() != 100 {
			t.Fatalf("Len = %d, want 100", s.Len())
		}
		if newCount != 100 {
			t.Fatalf("Add mengembalikan true sebanyak %d kali, want tepat 100", newCount)
		}
	})
}

// ---------------------------------------------------------------------
// Soal 4
// ---------------------------------------------------------------------

func TestSoal04FunctionalOptions(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		s, err := NewServer(":8080")
		if err != nil {
			t.Fatalf("error tak terduga: %v", err)
		}
		want := Server{addr: ":8080", timeout: 30 * time.Second, maxConn: 100}
		if s == nil || *s != want {
			t.Fatalf("got %+v, want %+v", s, want)
		}
	})

	t.Run("semua option", func(t *testing.T) {
		s, err := NewServer(":443", WithTimeout(5*time.Second), WithMaxConn(10), WithTLS())
		if err != nil {
			t.Fatalf("error tak terduga: %v", err)
		}
		want := Server{addr: ":443", timeout: 5 * time.Second, maxConn: 10, tls: true}
		if s == nil || *s != want {
			t.Fatalf("got %+v, want %+v", s, want)
		}
	})

	t.Run("option terakhir menang", func(t *testing.T) {
		s, err := NewServer(":1", WithMaxConn(1), WithMaxConn(7))
		if err != nil || s == nil || s.maxConn != 7 {
			t.Fatalf("got %+v err=%v, want maxConn 7", s, err)
		}
	})

	invalid := []struct {
		name string
		addr string
		opts []Option
	}{
		{"addr kosong", "", nil},
		{"timeout nol", ":1", []Option{WithTimeout(0)}},
		{"timeout negatif", ":1", []Option{WithTimeout(-time.Second)}},
		{"maxConn nol", ":1", []Option{WithMaxConn(0)}},
	}
	for _, tc := range invalid {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			s, err := NewServer(tc.addr, tc.opts...)
			if err == nil {
				t.Fatal("harus error")
			}
			if s != nil {
				t.Fatal("saat error, Server harus nil")
			}
		})
	}
}

// ---------------------------------------------------------------------
// Soal 5
// ---------------------------------------------------------------------

func TestSoal05DedupeVisits(t *testing.T) {
	in := []Visit{
		{1, "/a", []string{"x"}},
		{2, "/a", nil},
		{1, "/a", []string{"dupe"}},
		{1, "/b", nil},
		{2, "/a", []string{"dupe"}},
		{3, "/c", []string{"y", "z"}},
	}
	orig := slices.Clone(in)

	got := DedupeVisits(in)
	want := []Visit{
		{1, "/a", []string{"x"}},
		{2, "/a", nil},
		{1, "/b", nil},
		{3, "/c", []string{"y", "z"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if !reflect.DeepEqual(in, orig) {
		t.Fatal("input tidak boleh dimodifikasi")
	}

	for _, empty := range [][]Visit{nil, {}} {
		if got := DedupeVisits(empty); len(got) != 0 {
			t.Fatalf("input kosong harus menghasilkan len 0, dapat %v", got)
		}
	}

	single := []Visit{{9, "/z", nil}}
	if got := DedupeVisits(single); !reflect.DeepEqual(got, single) {
		t.Fatalf("satu elemen: got %+v", got)
	}
}

// ---------------------------------------------------------------------
// Soal 6
// ---------------------------------------------------------------------

func TestSoal06EmbeddingOverride(t *testing.T) {
	var _ Notifier = (*RateLimitedNotifier)(nil)

	t.Run("batas per penerima", func(t *testing.T) {
		base := &BaseNotifier{}
		r := &RateLimitedNotifier{BaseNotifier: base, Limit: 2}

		for i := range 2 {
			if err := r.Notify("ani", fmt.Sprint("m", i)); err != nil {
				t.Fatalf("kirim ke-%d harus sukses, dapat %v", i+1, err)
			}
		}
		if err := r.Notify("ani", "m2"); !errors.Is(err, ErrRateLimited) {
			t.Fatalf("kirim ke-3 harus ErrRateLimited, dapat %v", err)
		}
		if err := r.Notify("budi", "hai"); err != nil {
			t.Fatalf("penerima lain punya kuota sendiri, dapat %v", err)
		}
		want := []string{"ani:m0", "ani:m1", "budi:hai"}
		if !slices.Equal(base.Sent, want) {
			t.Fatalf("Sent = %v, want %v", base.Sent, want)
		}
		// Field embedded tetap bisa diakses lewat promosi.
		if !slices.Equal(r.Sent, want) {
			t.Fatalf("r.Sent (promoted) = %v, want %v", r.Sent, want)
		}
	})

	t.Run("limit <= 0 tanpa batas", func(t *testing.T) {
		r := &RateLimitedNotifier{BaseNotifier: &BaseNotifier{}}
		for i := range 20 {
			if err := r.Notify("x", fmt.Sprint(i)); err != nil {
				t.Fatalf("kirim ke-%d: %v", i+1, err)
			}
		}
		if len(r.Sent) != 20 {
			t.Fatalf("len(Sent) = %d, want 20", len(r.Sent))
		}
	})

	t.Run("Name override memanggil embedded", func(t *testing.T) {
		var n Notifier = &RateLimitedNotifier{BaseNotifier: &BaseNotifier{}}
		if got := n.Name(); got != "ratelimited(base)" {
			t.Fatalf("Name() = %q, want %q", got, "ratelimited(base)")
		}
	})
}

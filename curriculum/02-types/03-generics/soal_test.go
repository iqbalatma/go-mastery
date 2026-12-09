package genericlab

import (
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPemanasan01Filter(t *testing.T) {
	in := []int{1, 2, 3, 4, 5, 6}
	got := Filter(in, func(x int) bool { return x%2 == 0 })
	if !reflect.DeepEqual(got, []int{2, 4, 6}) {
		t.Errorf("Filter genap = %v, mau [2 4 6]", got)
	}
	if !reflect.DeepEqual(in, []int{1, 2, 3, 4, 5, 6}) {
		t.Errorf("input berubah menjadi %v; Filter harus membuat slice baru", in)
	}

	words := []string{"go", "", "rust", ""}
	gotS := Filter(words, func(s string) bool { return s != "" })
	if !reflect.DeepEqual(gotS, []string{"go", "rust"}) {
		t.Errorf("Filter string = %q, mau [go rust]", gotS)
	}
	if got := Filter([]int{1, 3}, func(x int) bool { return x%2 == 0 }); len(got) != 0 {
		t.Errorf("Filter tanpa hasil = %v, mau kosong", got)
	}
	if got := Filter[int](nil, func(int) bool { return true }); len(got) != 0 {
		t.Errorf("Filter(nil) = %v, mau kosong", got)
	}
}

func TestPemanasan02MaxOf(t *testing.T) {
	if got, ok := MaxOf([]int{3, 9, -2, 9, 1}); got != 9 || !ok {
		t.Errorf("MaxOf int = %v,%v, mau 9,true", got, ok)
	}
	if got, ok := MaxOf([]int{-5, -3, -8}); got != -3 || !ok {
		t.Errorf("MaxOf negatif = %v,%v, mau -3,true (jangan mulai dari 0!)", got, ok)
	}
	if got, ok := MaxOf([]string{"apel", "zebra", "mangga"}); got != "zebra" || !ok {
		t.Errorf("MaxOf string = %q,%v, mau zebra,true", got, ok)
	}
	if got, ok := MaxOf([]float64{1.5}); got != 1.5 || !ok {
		t.Errorf("MaxOf satu elemen = %v,%v", got, ok)
	}
	type skor int
	if got, ok := MaxOf([]skor{7, 70, 17}); got != 70 || !ok {
		t.Errorf("MaxOf tipe bernama = %v,%v, mau 70,true", got, ok)
	}
	if got, ok := MaxOf([]int{}); got != 0 || ok {
		t.Errorf("MaxOf kosong = %v,%v, mau 0,false", got, ok)
	}
}

func TestSoal01GroupBy(t *testing.T) {
	type user struct {
		Nama string
		Kota string
	}
	us := []user{{"ani", "bdg"}, {"budi", "jkt"}, {"citra", "bdg"}, {"dodi", "sby"}, {"eka", "bdg"}}
	got := GroupBy(us, func(u user) string { return u.Kota })
	want := map[string][]user{
		"bdg": {{"ani", "bdg"}, {"citra", "bdg"}, {"eka", "bdg"}},
		"jkt": {{"budi", "jkt"}},
		"sby": {{"dodi", "sby"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GroupBy kota = %v\nmau %v", got, want)
	}

	byLen := GroupBy([]string{"go", "c", "js", "rust"}, func(s string) int { return len(s) })
	if !reflect.DeepEqual(byLen, map[int][]string{1: {"c"}, 2: {"go", "js"}, 4: {"rust"}}) {
		t.Errorf("GroupBy panjang = %v", byLen)
	}

	empty := GroupBy([]int(nil), func(int) bool { return true })
	if empty == nil || len(empty) != 0 {
		t.Errorf("GroupBy(nil) = %#v, mau map kosong non-nil", empty)
	}
}

type IDs []int64

func (ids IDs) Total() int64 {
	var t int64
	for _, id := range ids {
		t += id
	}
	return t
}

func TestSoal02Dedup(t *testing.T) {
	in := IDs{3, 1, 3, 2, 1, 3}
	got := Dedup(in) // bertipe IDs, sehingga method Total tersedia
	if !reflect.DeepEqual(got, IDs{3, 1, 2}) {
		t.Fatalf("Dedup = %v, mau [3 1 2]", got)
	}
	if got.Total() != 6 {
		t.Errorf("Total = %d", got.Total())
	}
	if !reflect.DeepEqual(in, IDs{3, 1, 3, 2, 1, 3}) {
		t.Errorf("input berubah menjadi %v", in)
	}
	got[0] = 100
	if in[0] != 3 {
		t.Error("hasil Dedup berbagi backing array dengan input")
	}

	if got := Dedup([]string{"a", "b", "a", "c", "b"}); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Errorf("Dedup string = %q", got)
	}
	if got := Dedup([]int{}); len(got) != 0 {
		t.Errorf("Dedup kosong = %v", got)
	}
	type tag string
	type tags []tag
	if got := Dedup(tags{"x", "x"}); !reflect.DeepEqual(got, tags{"x"}) {
		t.Errorf("Dedup tags = %v", got)
	}
}

func TestSoal03Set(t *testing.T) {
	var s Set[string] // zero value siap pakai
	if s.Has("x") || s.Len() != 0 {
		t.Fatal("Set kosong: Has harus false dan Len 0")
	}
	s.Remove("x") // tidak boleh panic
	s.Add("go", "rust", "go")
	s.Add("zig")
	if s.Len() != 3 || !s.Has("go") || !s.Has("zig") || s.Has("java") {
		t.Fatalf("setelah Add: Len=%d Has(go)=%v Has(zig)=%v Has(java)=%v", s.Len(), s.Has("go"), s.Has("zig"), s.Has("java"))
	}
	s.Remove("rust")
	if s.Len() != 2 || s.Has("rust") {
		t.Errorf("setelah Remove: Len=%d Has(rust)=%v", s.Len(), s.Has("rust"))
	}
	if got := Sorted(&s); !reflect.DeepEqual(got, []string{"go", "zig"}) {
		t.Errorf("Sorted = %q, mau [go zig]", got)
	}

	var a, b Set[int]
	a.Add(5, 1, 3, 9)
	b.Add(3, 4, 5, 6)
	in := Intersect(&a, &b)
	if in == nil {
		t.Fatal("Intersect mengembalikan nil")
	}
	if got := Sorted(in); !reflect.DeepEqual(got, []int{3, 5}) {
		t.Errorf("Intersect = %v, mau [3 5]", got)
	}
	in.Add(100)
	if a.Has(100) || b.Has(100) || a.Len() != 4 || b.Len() != 4 {
		t.Error("Intersect harus membuat Set baru; a/b tidak boleh berubah")
	}

	var kosong Set[int]
	if got := Sorted(&kosong); got == nil || len(got) != 0 {
		t.Errorf("Sorted(kosong) = %#v, mau slice kosong non-nil", got)
	}
	if got := Intersect(&a, &kosong); got == nil || got.Len() != 0 {
		t.Error("Intersect dengan set kosong harus Set kosong non-nil")
	}
}

// level adalah tipe buatan sendiri yang memenuhi TextUnmarshaler[level].
type level int

func (l *level) UnmarshalText(b []byte) error {
	switch strings.ToLower(string(b)) {
	case "debug":
		*l = 0
	case "info":
		*l = 1
	case "error":
		*l = 2
	default:
		return fmt.Errorf("level tidak dikenal: %q", b)
	}
	return nil
}

func TestSoal04DecodeAll(t *testing.T) {
	addrs, err := DecodeAll[netip.Addr]([]string{"10.0.0.1", "::1"})
	if err != nil || len(addrs) != 2 {
		t.Fatalf("DecodeAll[netip.Addr] = %v, %v", addrs, err)
	}
	if addrs[0] != netip.MustParseAddr("10.0.0.1") || !addrs[1].IsLoopback() {
		t.Errorf("hasil salah: %v", addrs)
	}

	times, err := DecodeAll[time.Time]([]string{"2024-01-02T03:04:05Z"})
	if err != nil || len(times) != 1 || times[0].Year() != 2024 || times[0].Hour() != 3 {
		t.Errorf("DecodeAll[time.Time] = %v, %v", times, err)
	}

	lv, err := DecodeAll[level]([]string{"INFO", "error", "debug"})
	if err != nil || !reflect.DeepEqual(lv, []level{1, 2, 0}) {
		t.Errorf("DecodeAll[level] = %v, %v; mau [1 2 0]", lv, err)
	}

	got, err := DecodeAll[netip.Addr]([]string{"1.1.1.1", "bukan-ip", "8.8.8.8"})
	if err == nil || got != nil {
		t.Fatalf("input salah: hasil %v, err %v; mau nil dan error", got, err)
	}
	if !strings.HasPrefix(err.Error(), "elemen 1: ") {
		t.Errorf("error %q harus diawali \"elemen 1: \"", err)
	}
	_, err = DecodeAll[level]([]string{"info", "trace"})
	if err == nil || errors.Unwrap(err) == nil {
		t.Errorf("error harus membungkus error asli dengan %%w: %v", err)
	}

	if got, err := DecodeAll[level](nil); err != nil || len(got) != 0 {
		t.Errorf("DecodeAll(nil) = %v, %v", got, err)
	}
}

// jam palsu yang bisa dimajukan secara manual.
type jam struct {
	mu sync.Mutex
	t  time.Time
}

func (j *jam) Now() time.Time       { j.mu.Lock(); defer j.mu.Unlock(); return j.t }
func (j *jam) Maju(d time.Duration) { j.mu.Lock(); j.t = j.t.Add(d); j.mu.Unlock() }
func baruJam() *jam                 { return &jam{t: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)} }
func mustCache[K comparable, V any](t *testing.T, ttl time.Duration, now func() time.Time) *Cache[K, V] {
	t.Helper()
	c := NewCache[K, V](ttl, now)
	if c == nil {
		t.Fatal("NewCache mengembalikan nil")
	}
	return c
}

func TestSoal05Cache(t *testing.T) {
	t.Run("set get ttl", func(t *testing.T) {
		j := baruJam()
		c := mustCache[string, int](t, time.Minute, j.Now)
		c.Set("a", 1)
		c.Set("b", 2)
		if v, ok := c.Get("a"); v != 1 || !ok {
			t.Fatalf("Get(a) = %v,%v", v, ok)
		}
		if _, ok := c.Get("x"); ok {
			t.Error("Get key yang tidak ada harus false")
		}
		j.Maju(30 * time.Second)
		c.Set("b", 20)           // reset waktu b
		j.Maju(30 * time.Second) // a tepat 60 detik → kadaluarsa
		if v, ok := c.Get("a"); ok || v != 0 {
			t.Errorf("a seharusnya kadaluarsa: %v,%v", v, ok)
		}
		if v, ok := c.Get("b"); v != 20 || !ok {
			t.Errorf("b = %v,%v, mau 20,true", v, ok)
		}
		if c.Len() != 1 {
			t.Errorf("Len = %d, mau 1", c.Len())
		}
		j.Maju(time.Hour)
		if c.Len() != 0 {
			t.Errorf("Len setelah semua kadaluarsa = %d, mau 0", c.Len())
		}
	})

	t.Run("now nil memakai time.Now", func(t *testing.T) {
		c := mustCache[int, string](t, time.Hour, nil)
		c.Set(1, "satu")
		if v, ok := c.Get(1); v != "satu" || !ok {
			t.Errorf("Get(1) = %q,%v", v, ok)
		}
	})

	t.Run("GetOrLoad", func(t *testing.T) {
		j := baruJam()
		c := mustCache[int, string](t, time.Minute, j.Now)
		var calls atomic.Int32
		load := func(k int) (string, error) {
			calls.Add(1)
			if k < 0 {
				return "", errors.New("id negatif")
			}
			return fmt.Sprint("user-", k), nil
		}
		v, err := c.GetOrLoad(7, load)
		if v != "user-7" || err != nil {
			t.Fatalf("GetOrLoad(7) = %q,%v", v, err)
		}
		v, _ = c.GetOrLoad(7, load)
		if v != "user-7" || calls.Load() != 1 {
			t.Errorf("hit kedua harus dari cache: v=%q calls=%d", v, calls.Load())
		}
		if _, err := c.GetOrLoad(-1, load); err == nil {
			t.Error("error dari load harus dikembalikan")
		}
		if _, ok := c.Get(-1); ok {
			t.Error("hasil load yang error tidak boleh disimpan")
		}
		j.Maju(time.Minute)
		c.GetOrLoad(7, load)
		if calls.Load() != 3 {
			t.Errorf("setelah kadaluarsa load harus dipanggil lagi; calls=%d, mau 3", calls.Load())
		}
	})

	t.Run("concurrent", func(t *testing.T) {
		c := mustCache[string, int](t, time.Hour, nil)
		var calls atomic.Int32
		var wg sync.WaitGroup
		for i := range 50 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := c.GetOrLoad("cfg", func(string) (int, error) {
					calls.Add(1)
					time.Sleep(20 * time.Millisecond)
					return 42, nil
				})
				if v != 42 || err != nil {
					t.Errorf("GetOrLoad = %v,%v", v, err)
				}
				c.Set(fmt.Sprint("k", i), i)
				c.Get(fmt.Sprint("k", i/2))
				_ = c.Len()
			}()
		}
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("timeout: kemungkinan deadlock")
		}
		if calls.Load() != 1 {
			t.Errorf("load dipanggil %d kali untuk key yang sama, mau 1", calls.Load())
		}
		if c.Len() != 51 {
			t.Errorf("Len = %d, mau 51", c.Len())
		}
	})
}

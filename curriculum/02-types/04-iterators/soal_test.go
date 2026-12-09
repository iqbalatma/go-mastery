package iterlab

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"reflect"
	"slices"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// ambil me-range seq paling banyak max elemen. Panic (misalnya yield dipanggil
// setelah false) diubah menjadi kegagalan test.
func ambil[T any](t *testing.T, seq iter.Seq[T], max int) (out []T) {
	t.Helper()
	if seq == nil {
		t.Fatal("iterator nil (belum diimplementasikan?)")
	}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic saat iterasi: %v", r)
		}
	}()
	for v := range seq {
		if len(out) == max {
			break
		}
		out = append(out, v)
	}
	return out
}

type pasangan[K, V any] struct {
	K K
	V V
}

func ambil2[K, V any](t *testing.T, seq iter.Seq2[K, V], max int) (out []pasangan[K, V]) {
	t.Helper()
	if seq == nil {
		t.Fatal("iterator nil (belum diimplementasikan?)")
	}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic saat iterasi: %v", r)
		}
	}()
	for k, v := range seq {
		if len(out) == max {
			break
		}
		out = append(out, pasangan[K, V]{k, v})
	}
	return out
}

// sumber menghasilkan xs, menghitung berapa elemen yang diminta, dan mencatat
// apakah ia selesai dengan benar (defer berjalan).
type sumber[T any] struct {
	xs      []T
	diminta int
	selesai bool
}

func (s *sumber[T]) Seq() iter.Seq[T] {
	return func(yield func(T) bool) {
		s.selesai = false
		defer func() { s.selesai = true }()
		for _, x := range s.xs {
			s.diminta++
			if !yield(x) {
				return
			}
		}
	}
}

// naturals menghasilkan 0, 1, 2, ... tanpa henti.
func naturals(diminta *int) iter.Seq[int] {
	return func(yield func(int) bool) {
		for i := 0; ; i++ {
			*diminta++
			if !yield(i) {
				return
			}
		}
	}
}

func TestPemanasan01Range(t *testing.T) {
	cases := []struct {
		start, end, step int
		want             []int
	}{
		{0, 10, 3, []int{0, 3, 6, 9}},
		{1, 4, 1, []int{1, 2, 3}},
		{5, 5, 1, nil},
		{5, 1, 1, nil},
		{-3, 2, 2, []int{-3, -1, 1}},
		{0, 10, 0, nil},
		{0, 10, -1, nil},
	}
	for _, c := range cases {
		got := ambil(t, Range(c.start, c.end, c.step), 100)
		if !slices.Equal(got, c.want) {
			t.Errorf("Range(%d, %d, %d) = %v, mau %v", c.start, c.end, c.step, got, c.want)
		}
	}
	// break di tengah tidak boleh panic
	if got := ambil(t, Range(0, 1000, 1), 3); !slices.Equal(got, []int{0, 1, 2}) {
		t.Errorf("break setelah 3: %v", got)
	}
	// bisa di-range dua kali
	r := Range(0, 3, 1)
	if a, b := ambil(t, r, 10), ambil(t, r, 10); !slices.Equal(a, b) {
		t.Errorf("range kedua berbeda: %v vs %v", a, b)
	}
}

func TestPemanasan02SortedPairs(t *testing.T) {
	m := map[string]int{"jeruk": 3, "apel": 1, "mangga": 2, "durian": 9}
	for range 20 { // urutan map acak: harus tetap terurut setiap kali
		got := ambil2(t, SortedPairs(m), 100)
		want := []pasangan[string, int]{{"apel", 1}, {"durian", 9}, {"jeruk", 3}, {"mangga", 2}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("SortedPairs = %v, mau %v", got, want)
		}
	}
	if got := ambil2(t, SortedPairs(m), 1); len(got) != 1 || got[0].K != "apel" {
		t.Errorf("break setelah 1: %v", got)
	}
	if got := ambil2(t, SortedPairs(nil), 10); len(got) != 0 {
		t.Errorf("SortedPairs(nil) = %v", got)
	}
}

func TestSoal01FilterMapTake(t *testing.T) {
	t.Run("dasar", func(t *testing.T) {
		src := &sumber[int]{xs: []int{1, 2, 3, 4, 5, 6}}
		genap := Filter(src.Seq(), func(x int) bool { return x%2 == 0 })
		if got := ambil(t, genap, 100); !slices.Equal(got, []int{2, 4, 6}) {
			t.Errorf("Filter = %v", got)
		}
		teks := Map(src.Seq(), func(x int) string { return fmt.Sprint("#", x) })
		if got := ambil(t, teks, 100); !slices.Equal(got, []string{"#1", "#2", "#3", "#4", "#5", "#6"}) {
			t.Errorf("Map = %q", got)
		}
		if got := ambil(t, Take(src.Seq(), 2), 100); !slices.Equal(got, []int{1, 2}) {
			t.Errorf("Take 2 = %v", got)
		}
		if got := ambil(t, Take(src.Seq(), 100), 100); len(got) != 6 {
			t.Errorf("Take 100 dari 6 elemen = %v", got)
		}
		if got := ambil(t, Take(src.Seq(), 0), 100); len(got) != 0 {
			t.Errorf("Take 0 = %v", got)
		}
	})

	t.Run("Take tidak menarik elemen ekstra", func(t *testing.T) {
		n := 0
		got := ambil(t, Take(naturals(&n), 3), 100)
		if !slices.Equal(got, []int{0, 1, 2}) {
			t.Fatalf("Take = %v", got)
		}
		if n != 3 {
			t.Errorf("sumber diminta %d elemen, mau tepat 3", n)
		}
		n = 0
		ambil(t, Take(naturals(&n), 0), 100)
		if n != 0 {
			t.Errorf("Take 0 meminta %d elemen dari sumber, mau 0", n)
		}
	})

	t.Run("pipeline lazy di atas sumber tak hingga", func(t *testing.T) {
		n := 0
		p := Take(Map(Filter(naturals(&n), func(x int) bool { return x%3 == 0 }),
			func(x int) int { return x * x }), 4)
		if got := ambil(t, p, 100); !slices.Equal(got, []int{0, 9, 36, 81}) {
			t.Fatalf("pipeline = %v", got)
		}
		if n != 10 {
			t.Errorf("sumber diminta %d elemen, mau 10 (0..9)", n)
		}
	})

	t.Run("break pemakai diteruskan ke sumber", func(t *testing.T) {
		src := &sumber[int]{xs: []int{1, 2, 3, 4, 5, 6, 7, 8}}
		p := Map(Filter(src.Seq(), func(int) bool { return true }), func(x int) int { return x })
		ambil(t, p, 2)
		if !src.selesai || src.diminta != 3 {
			// ambil berhenti saat menerima elemen ke-3 (len(out)==2), jadi sumber diminta 3
			t.Errorf("sumber selesai=%v diminta=%d, mau true dan 3", src.selesai, src.diminta)
		}
	})
}

func TestSoal02Batch(t *testing.T) {
	src := &sumber[int]{xs: []int{1, 2, 3, 4, 5}}
	got := ambil(t, Batch(src.Seq(), 2), 100)
	if !reflect.DeepEqual(got, [][]int{{1, 2}, {3, 4}, {5}}) {
		t.Fatalf("Batch(1..5, 2) = %v", got)
	}
	got[0][0] = 100
	if got[1][0] != 3 || got[2][0] != 5 {
		t.Error("batch berbagi backing array; setiap batch harus slice baru")
	}

	if got := ambil(t, Batch(src.Seq(), 5), 100); !reflect.DeepEqual(got, [][]int{{1, 2, 3, 4, 5}}) {
		t.Errorf("Batch size 5 = %v", got)
	}
	if got := ambil(t, Batch(src.Seq(), 0), 100); len(got) != 0 {
		t.Errorf("Batch size 0 = %v", got)
	}
	empty := &sumber[int]{}
	if got := ambil(t, Batch(empty.Seq(), 3), 100); len(got) != 0 {
		t.Errorf("Batch sumber kosong = %v (tidak boleh ada batch kosong)", got)
	}

	// Lazy: batch pertama dikirim begitu penuh, tanpa menunggu sumber habis.
	n := 0
	seq := Batch(naturals(&n), 3)
	if seq == nil {
		t.Fatal("iterator nil")
	}
	var first []int
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic: %v", r)
			}
		}()
		for b := range seq {
			first = b
			break
		}
	}()
	if !slices.Equal(first, []int{0, 1, 2}) {
		t.Fatalf("batch pertama dari sumber tak hingga = %v", first)
	}
	if n != 3 {
		t.Errorf("sumber diminta %d elemen untuk satu batch berukuran 3, mau tepat 3", n)
	}
}

type halaman struct {
	items []string
	next  string
}

func fakeAPI(pages map[string]halaman, gagalDi string, log *[]string) func(context.Context, string) (Page[string], error) {
	return func(ctx context.Context, cursor string) (Page[string], error) {
		*log = append(*log, cursor)
		if cursor == gagalDi {
			return Page[string]{}, errors.New("503 dari API")
		}
		p := pages[cursor]
		return Page[string]{Items: p.items, Next: p.next}, nil
	}
}

func TestSoal03Paginate(t *testing.T) {
	pages := map[string]halaman{
		"":   {[]string{"u1", "u2"}, "c2"},
		"c2": {[]string{"u3", "u4"}, "c3"},
		"c3": {nil, "c4"}, // halaman kosong di tengah
		"c4": {[]string{"u5"}, ""},
	}
	ctx := context.Background()

	t.Run("semua halaman", func(t *testing.T) {
		var log []string
		got := ambil2(t, Paginate(ctx, fakeAPI(pages, "-", &log)), 100)
		var items []string
		for _, p := range got {
			if p.V != nil {
				t.Fatalf("error tak terduga: %v", p.V)
			}
			items = append(items, p.K)
		}
		if !slices.Equal(items, []string{"u1", "u2", "u3", "u4", "u5"}) {
			t.Errorf("items = %v", items)
		}
		if !slices.Equal(log, []string{"", "c2", "c3", "c4"}) {
			t.Errorf("cursor yang di-fetch = %q", log)
		}
	})

	t.Run("lazy: berhenti di u3", func(t *testing.T) {
		var log []string
		got := ambil2(t, Paginate(ctx, fakeAPI(pages, "-", &log)), 3)
		if len(got) != 3 || got[2].K != "u3" {
			t.Fatalf("got %v", got)
		}
		if !slices.Equal(log, []string{"", "c2"}) {
			t.Errorf("cursor yang di-fetch = %q, mau [\"\" \"c2\"] saja", log)
		}
	})

	t.Run("error fetch", func(t *testing.T) {
		var log []string
		got := ambil2(t, Paginate(ctx, fakeAPI(pages, "c2", &log)), 100)
		if len(got) != 3 || got[0].K != "u1" || got[1].K != "u2" {
			t.Fatalf("mau u1, u2, lalu satu error; dapat %v", got)
		}
		if got[2].V == nil || got[2].K != "" {
			t.Errorf("entri terakhir harus (\"\", error), dapat %#v", got[2])
		}
	})

	t.Run("context dibatalkan", func(t *testing.T) {
		var log []string
		c, cancel := context.WithCancel(ctx)
		cancel()
		got := ambil2(t, Paginate(c, fakeAPI(pages, "-", &log)), 100)
		if len(got) != 1 || !errors.Is(got[0].V, context.Canceled) {
			t.Fatalf("mau satu entri context.Canceled, dapat %v", got)
		}
		if len(log) != 0 {
			t.Errorf("fetch tidak boleh dipanggil setelah ctx batal; log = %q", log)
		}

		log = nil
		c, cancel = context.WithCancel(ctx)
		defer cancel()
		var items []string
		var lastErr error
		seq := Paginate(c, fakeAPI(pages, "-", &log))
		if seq == nil {
			t.Fatal("iterator nil")
		}
		for it, err := range seq {
			if err != nil {
				lastErr = err
				break
			}
			items = append(items, it)
			if it == "u2" {
				cancel() // batal setelah halaman pertama habis
			}
		}
		if !slices.Equal(items, []string{"u1", "u2"}) || !errors.Is(lastErr, context.Canceled) {
			t.Errorf("items=%v err=%v", items, lastErr)
		}
		if !slices.Equal(log, []string{""}) {
			t.Errorf("halaman kedua tidak boleh di-fetch; log = %q", log)
		}
	})
}

func bukaDB(t *testing.T, nama string, isi bool) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+nama+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if isi {
		_, err = db.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
			INSERT INTO users (id, name) VALUES (1,'ani'),(2,'budi'),(3,'citra'),(4,'dodi'),(5,'eka');`)
		if err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestSoal04QueryUsers(t *testing.T) {
	db := bukaDB(t, t.Name(), true)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	t.Run("semua dari minID", func(t *testing.T) {
		got := ambil2(t, QueryUsers(ctx, db, 2), 100)
		want := []pasangan[User, error]{
			{User{2, "budi"}, nil}, {User{3, "citra"}, nil}, {User{4, "dodi"}, nil}, {User{5, "eka"}, nil},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("QueryUsers(2) = %v", got)
		}
	})

	t.Run("break menutup rows", func(t *testing.T) {
		got := ambil2(t, QueryUsers(ctx, db, 1), 1)
		if len(got) != 1 || got[0].K.Name != "ani" {
			t.Fatalf("got %v", got)
		}
		if inUse := db.Stats().InUse; inUse != 0 {
			t.Fatalf("setelah break, %d koneksi masih dipakai: rows tidak ditutup", inUse)
		}
		// Dengan MaxOpenConns(1), koneksi yang bocor akan membuat query ini macet.
		qctx, qcancel := context.WithTimeout(ctx, 2*time.Second)
		defer qcancel()
		var n int
		if err := db.QueryRowContext(qctx, "SELECT COUNT(*) FROM users").Scan(&n); err != nil || n != 5 {
			t.Fatalf("query berikutnya gagal (%v), kemungkinan koneksi bocor", err)
		}
	})

	t.Run("lazy dan bisa dipakai ulang", func(t *testing.T) {
		seq := QueryUsers(ctx, db, 5)
		if inUse := db.Stats().InUse; inUse != 0 {
			t.Fatalf("query tidak boleh berjalan sebelum di-range (InUse=%d)", inUse)
		}
		a := ambil2(t, seq, 100)
		b := ambil2(t, seq, 100)
		if len(a) != 1 || !reflect.DeepEqual(a, b) {
			t.Errorf("range pertama %v, kedua %v; mau sama, satu user", a, b)
		}
	})

	t.Run("error query", func(t *testing.T) {
		kosong := bukaDB(t, t.Name()+"_kosong", false) // tanpa tabel users
		got := ambil2(t, QueryUsers(ctx, kosong, 1), 100)
		if len(got) != 1 || got[0].V == nil || got[0].K != (User{}) {
			t.Fatalf("mau tepat satu (User{}, error), dapat %v", got)
		}
	})
}

func TestSoal05Merge(t *testing.T) {
	cases := []struct {
		a, b, want []int
	}{
		{[]int{1, 4, 6}, []int{2, 3, 7, 8}, []int{1, 2, 3, 4, 6, 7, 8}},
		{[]int{1, 2, 2}, []int{2, 3}, []int{1, 2, 2, 2, 3}},
		{nil, []int{5, 6}, []int{5, 6}},
		{[]int{5, 6}, nil, []int{5, 6}},
		{nil, nil, nil},
	}
	for _, c := range cases {
		sa, sb := &sumber[int]{xs: c.a}, &sumber[int]{xs: c.b}
		got := ambil(t, Merge(sa.Seq(), sb.Seq()), 100)
		if !slices.Equal(got, c.want) {
			t.Errorf("Merge(%v, %v) = %v, mau %v", c.a, c.b, got, c.want)
		}
		if !sa.selesai || !sb.selesai {
			t.Errorf("Merge(%v, %v): sumber tidak dihentikan dengan benar (a=%v b=%v)", c.a, c.b, sa.selesai, sb.selesai)
		}
	}

	t.Run("string dan break", func(t *testing.T) {
		sa := &sumber[string]{xs: []string{"apel", "kiwi", "pir"}}
		sb := &sumber[string]{xs: []string{"durian", "jeruk", "zaitun"}}
		got := ambil(t, Merge(sa.Seq(), sb.Seq()), 3)
		if !slices.Equal(got, []string{"apel", "durian", "jeruk"}) {
			t.Errorf("Merge string (3 pertama) = %q", got)
		}
		if !sa.selesai || !sb.selesai {
			t.Errorf("setelah break, kedua sumber harus selesai (stop dipanggil): a=%v b=%v", sa.selesai, sb.selesai)
		}
	})

}

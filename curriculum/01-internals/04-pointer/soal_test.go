package pointerlab

import (
	"reflect"
	"slices"
	"testing"
)

// noPanic mengubah panic menjadi kegagalan test biasa supaya test lain tetap jalan.
func noPanic(t *testing.T) {
	t.Helper()
	if r := recover(); r != nil {
		t.Fatalf("panic: %v", r)
	}
}

func TestPemanasan01Swap(t *testing.T) {
	defer noPanic(t)
	x, y := 1, 2
	Swap(&x, &y)
	if x != 2 || y != 1 {
		t.Errorf("setelah Swap(&x, &y) dengan x=1, y=2: x=%d y=%d, mau x=2 y=1", x, y)
	}
	a, b := -7, 42
	Swap(&a, &b)
	Swap(&a, &b)
	if a != -7 || b != 42 {
		t.Errorf("Swap dua kali harus kembali ke semula: a=%d b=%d", a, b)
	}
	z := 9
	Swap(&z, &z)
	if z != 9 {
		t.Errorf("Swap(&z, &z) mengubah z menjadi %d, mau tetap 9", z)
	}
}

func TestPemanasan02Profile(t *testing.T) {
	defer noPanic(t)

	t.Run("Birthday mengubah milik caller", func(t *testing.T) {
		defer noPanic(t)
		budi := Profile{Name: "Budi", Age: 30}
		Birthday(&budi)
		Birthday(&budi)
		if budi.Age != 32 {
			t.Errorf("setelah 2x Birthday: Age = %d, mau 32", budi.Age)
		}
		if budi.Name != "Budi" {
			t.Errorf("Birthday tidak boleh mengubah Name, dapat %q", budi.Name)
		}
	})

	t.Run("WithName tidak mengubah milik caller", func(t *testing.T) {
		defer noPanic(t)
		budi := Profile{Name: "Budi", Age: 31}
		baru := WithName(budi, "Budi S.")
		if baru != (Profile{Name: "Budi S.", Age: 31}) {
			t.Errorf("WithName = %+v, mau {Name:Budi S. Age:31}", baru)
		}
		if budi != (Profile{Name: "Budi", Age: 31}) {
			t.Errorf("profile asli berubah menjadi %+v", budi)
		}
	})
}

func TestSoal01Counter(t *testing.T) {
	defer noPanic(t)

	t.Run("mutasi lewat variabel", func(t *testing.T) {
		defer noPanic(t)
		var c Counter
		c.Inc()
		c.Inc()
		c.Add(5)
		if got := c.Value(); got != 7 {
			t.Errorf("setelah Inc, Inc, Add(5): Value() = %d, mau 7", got)
		}
	})

	t.Run("mutasi elemen slice", func(t *testing.T) {
		defer noPanic(t)
		cs := make([]Counter, 3)
		cs[1].Inc()
		cs[1].Add(2)
		if got := cs[1].Value(); got != 3 {
			t.Errorf("cs[1].Value() = %d, mau 3", got)
		}
		if cs[0].Value() != 0 || cs[2].Value() != 0 {
			t.Errorf("elemen lain ikut berubah: %v", cs)
		}
	})

	t.Run("lewat interface", func(t *testing.T) {
		defer noPanic(t)
		var i Incrementer = &Counter{}
		i.Inc()
		i.Inc()
		if got := i.Value(); got != 2 {
			t.Errorf("Incrementer.Value() = %d, mau 2", got)
		}
	})

	t.Run("method set", func(t *testing.T) {
		iface := reflect.TypeFor[Incrementer]()
		if !reflect.TypeFor[*Counter]().Implements(iface) {
			t.Errorf("*Counter harus mengimplementasikan Incrementer")
		}
		if reflect.TypeFor[Counter]().Implements(iface) {
			t.Errorf("Counter (value) masih mengimplementasikan Incrementer → Inc masih value receiver, mutasinya pasti hilang")
		}
	})
}

func TestSoal02ApplyDiscount(t *testing.T) {
	defer noPanic(t)

	items := []Item{{"kopi", 10000}, {"teh", 15000}, {"permen", 999}}
	ApplyDiscount(items, 10)
	want := []Item{{"kopi", 9000}, {"teh", 13500}, {"permen", 900}}
	if !slices.Equal(items, want) {
		t.Errorf("ApplyDiscount(10%%) = %v, mau %v", items, want)
	}

	items2 := []Item{{"a", 500}}
	ApplyDiscount(items2, 0)
	if items2[0].Price != 500 {
		t.Errorf("diskon 0%% mengubah harga jadi %d", items2[0].Price)
	}

	ApplyDiscount(nil, 50) // tidak boleh panic

	// subslice: hanya bagian yang dioper yang berubah
	all := []Item{{"x", 100}, {"y", 100}, {"z", 100}}
	ApplyDiscount(all[1:2], 50)
	if all[0].Price != 100 || all[1].Price != 50 || all[2].Price != 100 {
		t.Errorf("ApplyDiscount(all[1:2], 50) → %v, mau hanya y = 50", all)
	}
}

func TestSoal03FindByName(t *testing.T) {
	defer noPanic(t)

	items := []Item{{"a", 1}, {"b", 2}, {"b", 3}}

	p := FindByName(items, "b")
	if p == nil {
		t.Fatalf(`FindByName(items, "b") = nil, mau pointer ke items[1]`)
	}
	if p != &items[1] {
		t.Fatalf("pointer hasil bukan &items[1] (kemunculan pertama, di dalam slice caller); dapat pointer ke %+v", *p)
	}
	p.Price = 99
	if items[1].Price != 99 {
		t.Errorf("mengubah lewat pointer hasil tidak mengubah items[1]")
	}

	if got := FindByName(items, "zzz"); got != nil {
		t.Errorf("nama tidak ada: dapat %+v, mau nil", *got)
	}
	if got := FindByName(nil, "a"); got != nil {
		t.Errorf("slice nil: mau nil")
	}

	allocs := testing.AllocsPerRun(100, func() {
		_ = FindByName(items, "b")
	})
	if allocs != 0 {
		t.Errorf("FindByName melakukan %.0f alokasi per panggilan, mau 0", allocs)
	}
}

func TestSoal04NilSafeTree(t *testing.T) {
	defer noPanic(t)

	t.Run("tree kosong", func(t *testing.T) {
		defer noPanic(t)
		var tr *Tree
		if tr.Sum() != 0 || tr.Height() != 0 || tr.Contains(1) || len(tr.InOrder()) != 0 {
			t.Errorf("tree nil harus: Sum 0, Height 0, Contains false, InOrder kosong")
		}
	})

	t.Run("insert dari nil", func(t *testing.T) {
		defer noPanic(t)
		var tr *Tree
		tr = tr.Insert(5)
		if tr == nil {
			t.Fatalf("Insert pada tree nil harus mengembalikan root baru, dapat nil")
		}
		root := tr
		for _, v := range []int{3, 8, 1, 4, 9, 3, 5} { // 3 dan 5 duplikat
			tr = tr.Insert(v)
		}
		if tr != root {
			t.Errorf("Insert pada tree tidak kosong harus mengembalikan root yang sama")
		}
		if got, want := tr.InOrder(), []int{1, 3, 4, 5, 8, 9}; !slices.Equal(got, want) {
			t.Errorf("InOrder = %v, mau %v", got, want)
		}
		if got := tr.Sum(); got != 30 {
			t.Errorf("Sum = %d, mau 30", got)
		}
		if got := tr.Height(); got != 3 {
			t.Errorf("Height = %d, mau 3", got)
		}
		for _, v := range []int{1, 3, 4, 5, 8, 9} {
			if !tr.Contains(v) {
				t.Errorf("Contains(%d) = false, mau true", v)
			}
		}
		for _, v := range []int{0, 2, 6, 7, 10} {
			if tr.Contains(v) {
				t.Errorf("Contains(%d) = true, mau false", v)
			}
		}
	})

	t.Run("tinggi tree miring", func(t *testing.T) {
		defer noPanic(t)
		var tr *Tree
		for v := range 10 {
			tr = tr.Insert(v)
		}
		if got := tr.Height(); got != 10 {
			t.Errorf("Height setelah insert 0..9 berurutan = %d, mau 10", got)
		}
	})
}

func TestSoal05DefensiveCopy(t *testing.T) {
	defer noPanic(t)

	t.Run("input diubah setelah NewRoster", func(t *testing.T) {
		defer noPanic(t)
		names := []string{"ani", "budi"}
		meta := map[string]string{"tim": "backend"}
		r := NewRoster(names, meta)
		names[0] = "HACKED"
		meta["tim"] = "HACKED"
		meta["baru"] = "x"
		if got := r.Names(); !slices.Equal(got, []string{"ani", "budi"}) {
			t.Errorf("Names() = %v, mau [ani budi]", got)
		}
		if got := r.Meta(); len(got) != 1 || got["tim"] != "backend" {
			t.Errorf("Meta() = %v, mau map[tim:backend]", got)
		}
	})

	t.Run("hasil getter diubah", func(t *testing.T) {
		defer noPanic(t)
		r := NewRoster([]string{"ani"}, map[string]string{"k": "v"})
		ns := r.Names()
		if len(ns) > 0 {
			ns[0] = "HACKED"
		}
		m := r.Meta()
		if m != nil {
			m["k"] = "HACKED"
		}
		if got := r.Names(); !slices.Equal(got, []string{"ani"}) {
			t.Errorf("Names() setelah hasilnya dimutasi = %v, mau [ani]", got)
		}
		if got := r.Meta(); got["k"] != "v" {
			t.Errorf("Meta() setelah hasilnya dimutasi = %v, mau map[k:v]", got)
		}
	})

	t.Run("aliasing backing array dengan kapasitas sisa", func(t *testing.T) {
		defer noPanic(t)
		in := make([]string, 2, 10)
		in[0], in[1] = "a", "b"
		r := NewRoster(in, nil)
		r.Add("c")
		_ = append(in, "EXT") // menulis ke in[2] milik caller
		if got := r.Names(); !slices.Equal(got, []string{"a", "b", "c"}) {
			t.Errorf("Names() = %v, mau [a b c] (Roster berbagi backing array dengan input caller?)", got)
		}

		ns := r.Names()
		ext := append(ns, "MILIK-CALLER")
		r.Add("d")
		if ext[len(ext)-1] != "MILIK-CALLER" {
			t.Errorf("Add menimpa data slice milik caller (Names() mengembalikan slice yang berbagi backing array)")
		}
		if got := r.Names(); !slices.Equal(got, []string{"a", "b", "c", "d"}) {
			t.Errorf("Names() = %v, mau [a b c d]", got)
		}
	})

	t.Run("meta nil", func(t *testing.T) {
		defer noPanic(t)
		r := NewRoster(nil, nil)
		m := r.Meta()
		if m == nil {
			t.Fatalf("Meta() tidak boleh nil")
		}
		m["x"] = "y" // tidak boleh panic dan tidak boleh bocor
		if len(r.Meta()) != 0 {
			t.Errorf("Meta() bocor: %v", r.Meta())
		}
		r.Add("solo")
		if got := r.Names(); !slices.Equal(got, []string{"solo"}) {
			t.Errorf("Names() = %v, mau [solo]", got)
		}
	})
}

func TestSoal06AppendUser(t *testing.T) {
	defer noPanic(t)

	cases := []struct {
		dst    string
		id     int
		name   string
		active bool
		want   string
	}{
		{"", 42, "budi", true, `id=42 name="budi" active=true`},
		{"", -7, "he said \"hi\"\n", false, `id=-7 name="he said \"hi\"\n" active=false`},
		{"user: ", 1, "", false, `user: id=1 name="" active=false`},
		{"", 0, "Siti 🙂", true, `id=0 name="Siti 🙂" active=true`},
	}
	for _, c := range cases {
		var dst []byte
		if c.dst != "" {
			dst = []byte(c.dst)
		}
		if got := string(AppendUser(dst, c.id, c.name, c.active)); got != c.want {
			t.Errorf("AppendUser(%q, %d, %q, %v) = %q, mau %q", c.dst, c.id, c.name, c.active, got, c.want)
		}
	}

	buf := make([]byte, 0, 128)
	allocs := testing.AllocsPerRun(200, func() {
		buf = AppendUser(buf[:0], 123456, "siti", true)
	})
	if allocs != 0 {
		t.Errorf("AppendUser dengan buffer cukup melakukan %.1f alokasi per panggilan, mau 0", allocs)
	}
}

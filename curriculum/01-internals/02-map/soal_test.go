package maplab

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestPemanasan01HitungKata(t *testing.T) {
	cases := []struct {
		in   []string
		want map[string]int
	}{
		{[]string{"go", "rust", "go"}, map[string]int{"go": 2, "rust": 1}},
		{[]string{"a", "a", "a"}, map[string]int{"a": 3}},
		{[]string{"Go", "go"}, map[string]int{"Go": 1, "go": 1}},
		{[]string{}, map[string]int{}},
		{nil, map[string]int{}},
	}
	for _, c := range cases {
		got := HitungKata(c.in)
		if got == nil {
			t.Errorf("HitungKata(%q) = nil, mau map non-nil", c.in)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("HitungKata(%q) = %v, mau %v", c.in, got, c.want)
		}
	}
}

func TestPemanasan02HargaBarang(t *testing.T) {
	prices := map[string]int{"kopi": 15000, "stiker": 0}
	cases := []struct {
		prices map[string]int
		item   string
		want   int
		wantOK bool
	}{
		{prices, "kopi", 15000, true},
		{prices, "stiker", 0, true}, // harga 0 tetap terdaftar
		{prices, "teh", 0, false},
		{nil, "kopi", 0, false},
	}
	for _, c := range cases {
		got, ok := HargaBarang(c.prices, c.item)
		if got != c.want || ok != c.wantOK {
			t.Errorf("HargaBarang(%v, %q) = (%d, %v), mau (%d, %v)", c.prices, c.item, got, ok, c.want, c.wantOK)
		}
	}
}

func TestSoal01GroupByLength(t *testing.T) {
	t.Run("nil input -> map kosong non-nil", func(t *testing.T) {
		got := GroupByLength(nil)
		if got == nil || len(got) != 0 {
			t.Fatalf("GroupByLength(nil) = %#v, mau map kosong non-nil", got)
		}
	})
	t.Run("urutan dalam grup terjaga", func(t *testing.T) {
		got := GroupByLength([]string{"go", "rust", "c", "java", "js", "", "zig"})
		want := map[int][]string{
			0: {""},
			1: {"c"},
			2: {"go", "js"},
			3: {"zig"},
			4: {"rust", "java"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, mau %v", got, want)
		}
	})
	t.Run("panjang dalam byte, bukan rune", func(t *testing.T) {
		got := GroupByLength([]string{"é"}) // 2 byte
		if !reflect.DeepEqual(got, map[int][]string{2: {"é"}}) {
			t.Fatalf("got %v, mau map[2:[é]]", got)
		}
	})
}

func TestSoal02Deposit(t *testing.T) {
	accounts := map[string]Account{
		"a1": {Owner: "Budi", Balance: 100},
		"a2": {Owner: "Siti", Balance: 0},
	}
	if !Deposit(accounts, "a1", 50) {
		t.Fatal("Deposit ke akun yang ada harus true")
	}
	if got := accounts["a1"]; got.Balance != 150 || got.Owner != "Budi" {
		t.Fatalf("accounts[a1] = %+v, mau {Budi 150}", got)
	}
	if !Deposit(accounts, "a1", 25) || accounts["a1"].Balance != 175 {
		t.Fatalf("deposit kedua: Balance = %d, mau 175", accounts["a1"].Balance)
	}
	if Deposit(accounts, "nope", 10) {
		t.Fatal("Deposit ke akun yang tidak ada harus false")
	}
	if _, ok := accounts["nope"]; ok {
		t.Fatal("Deposit tidak boleh membuat entry baru")
	}
	if len(accounts) != 2 || accounts["a2"].Balance != 0 {
		t.Fatalf("akun lain berubah: %+v", accounts)
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("Deposit ke map nil panic: %v", r)
			}
		}()
		if Deposit(nil, "a1", 10) {
			t.Fatal("Deposit ke map nil harus false")
		}
	}()
}

func TestSoal03TopWords(t *testing.T) {
	text := "Go go GO rust Rust zig c c zig java"
	tests := []struct {
		name string
		k    int
		want []WordCount
	}{
		{"top 1", 1, []WordCount{{"go", 3}}},
		{"tie diurutkan alfabetis", 4, []WordCount{{"go", 3}, {"c", 2}, {"rust", 2}, {"zig", 2}}},
		{"k lebih besar dari kata unik", 100, []WordCount{{"go", 3}, {"c", 2}, {"rust", 2}, {"zig", 2}, {"java", 1}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Jalankan berkali-kali: urutan iterasi map acak, hasil harus tetap sama.
			for i := 0; i < 50; i++ {
				got := TopWords(text, tt.k)
				if !reflect.DeepEqual(got, tt.want) {
					t.Fatalf("percobaan %d: got %v, mau %v", i, got, tt.want)
				}
			}
		})
	}
	t.Run("k <= 0 dan teks kosong", func(t *testing.T) {
		if got := TopWords(text, 0); got == nil || len(got) != 0 {
			t.Fatalf("k=0: got %#v, mau slice kosong non-nil", got)
		}
		if got := TopWords("   \n\t ", 3); got == nil || len(got) != 0 {
			t.Fatalf("teks kosong: got %#v, mau slice kosong non-nil", got)
		}
	})
}

func TestSoal04Invert(t *testing.T) {
	t.Run("normal", func(t *testing.T) {
		got, err := Invert(map[string]string{"id": "Indonesia", "jp": "Japan"})
		if err != nil {
			t.Fatalf("error tak terduga: %v", err)
		}
		want := map[string]string{"Indonesia": "id", "Japan": "jp"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, mau %v", got, want)
		}
	})
	t.Run("nil -> map kosong non-nil", func(t *testing.T) {
		got, err := Invert(nil)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("Invert(nil) = %#v, %v; mau map kosong, nil", got, err)
		}
	})
	t.Run("value duplikat", func(t *testing.T) {
		got, err := Invert(map[string]string{"a": "x", "b": "y", "c": "x"})
		if !errors.Is(err, ErrDuplicateValue) {
			t.Fatalf("err = %v, mau membungkus ErrDuplicateValue", err)
		}
		if got != nil {
			t.Fatalf("saat error, map harus nil; got %v", got)
		}
	})
}

func TestSoal05SetOps(t *testing.T) {
	tests := []struct {
		name       string
		a, b       []int
		union, int []int
	}{
		{"biasa", []int{5, 1, 3, 3}, []int{3, 4, 5, 5}, []int{1, 3, 4, 5}, []int{3, 5}},
		{"tidak beririsan", []int{1, 2}, []int{3}, []int{1, 2, 3}, []int{}},
		{"keduanya nil", nil, nil, []int{}, []int{}},
		{"satu nil", []int{2, 2, -1}, nil, []int{-1, 2}, []int{}},
		{"negatif", []int{-5, 0, 7}, []int{7, -5, -5}, []int{-5, 0, 7}, []int{-5, 7}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for i := 0; i < 20; i++ {
				u := Union(tt.a, tt.b)
				if u == nil || !reflect.DeepEqual(u, tt.union) {
					t.Fatalf("Union(%v, %v) = %#v, mau %v", tt.a, tt.b, u, tt.union)
				}
				in := Intersection(tt.a, tt.b)
				if in == nil || !reflect.DeepEqual(in, tt.int) {
					t.Fatalf("Intersection(%v, %v) = %#v, mau %v", tt.a, tt.b, in, tt.int)
				}
			}
		})
	}
}

func TestSoal06Counter(t *testing.T) {
	t.Run("zero value bisa dipakai", func(t *testing.T) {
		var c Counter
		c.Inc("a")
		c.Inc("a")
		if got := c.Get("a"); got != 2 {
			t.Fatalf("Get(a) = %d, mau 2", got)
		}
		if got := c.Get("missing"); got != 0 {
			t.Fatalf("Get(missing) = %d, mau 0", got)
		}
	})

	t.Run("aman untuk banyak goroutine", func(t *testing.T) {
		var c Counter
		const workers, perWorker = 50, 500
		keys := []string{"x", "y", "z"}
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				for i := 0; i < perWorker; i++ {
					c.Inc(keys[(w+i)%len(keys)])
					_ = c.Get("x")
					if i%100 == 0 {
						_ = c.Snapshot()
					}
				}
			}(w)
		}
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("timeout: kemungkinan deadlock")
		}
		total := 0
		for _, k := range keys {
			total += c.Get(k)
		}
		if total != workers*perWorker {
			t.Fatalf("total = %d, mau %d", total, workers*perWorker)
		}
	})

	t.Run("Snapshot adalah salinan", func(t *testing.T) {
		var c Counter
		c.Inc("a")
		snap := c.Snapshot()
		if !reflect.DeepEqual(snap, map[string]int{"a": 1}) {
			t.Fatalf("Snapshot = %v, mau map[a:1]", snap)
		}
		snap["a"] = 999
		snap["b"] = 1
		if c.Get("a") != 1 || c.Get("b") != 0 {
			t.Fatal("mengubah hasil Snapshot tidak boleh mempengaruhi Counter")
		}
	})
}

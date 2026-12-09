package alloclab

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// sink* mencegah compiler membuang hasil (dead code) atau menaruhnya di stack,
// sehingga AllocsPerRun mengukur perilaku yang realistis.
var (
	sinkInts []int
	sinkStr  string
	sinkMap  map[int]*User
	sinkS    string
	sinkOK   bool
)

func TestPemanasan01Squares(t *testing.T) {
	got := Squares(5)
	if fmt.Sprint(got) != "[0 1 4 9 16]" {
		t.Errorf("Squares(5) = %v, mau [0 1 4 9 16]", got)
	}
	for _, n := range []int{0, -3} {
		if got := Squares(n); len(got) != 0 {
			t.Errorf("Squares(%d) = %v, mau kosong", n, got)
		}
	}
	big := Squares(1000)
	if len(big) != 1000 || big[999] != 999*999 {
		t.Fatalf("Squares(1000) salah: len %d", len(big))
	}
	if cap(big) != 1000 {
		t.Errorf("cap(Squares(1000)) = %d, mau 1000 (alokasi tepat sekali dengan ukuran pas)", cap(big))
	}
	allocs := testing.AllocsPerRun(50, func() { sinkInts = Squares(1000) })
	if allocs != 1 {
		t.Errorf("Squares(1000) melakukan %.0f alokasi, mau tepat 1 (pre-alloc)", allocs)
	}
}

func TestPemanasan02JoinIDs(t *testing.T) {
	cases := []struct {
		in   []int
		want string
	}{
		{[]int{1, 2, 3}, "1,2,3"},
		{[]int{42}, "42"},
		{[]int{-7, 0, 9223372036854775807}, "-7,0,9223372036854775807"},
		{nil, ""},
	}
	for _, c := range cases {
		if got := JoinIDs(c.in); got != c.want {
			t.Errorf("JoinIDs(%v) = %q, mau %q", c.in, got, c.want)
		}
	}
	ids := make([]int, 100)
	for i := range ids {
		ids[i] = i * 1000003
	}
	want := make([]string, len(ids))
	for i, id := range ids {
		want[i] = strconv.Itoa(id)
	}
	if got := JoinIDs(ids); got != strings.Join(want, ",") {
		t.Fatalf("JoinIDs(100 id) salah")
	}
	allocs := testing.AllocsPerRun(50, func() { sinkStr = JoinIDs(ids) })
	if allocs > 1 {
		t.Errorf("JoinIDs(100 id) melakukan %.0f alokasi, mau maksimal 1", allocs)
	}
}

func TestSoal01AppendUser(t *testing.T) {
	users := []User{
		{42, "Andi", true},
		{-1, `Budi "B" \ Santoso`, false},
		{0, "", false},
		{7, "Çağrı 🚀", true},
	}
	for _, u := range users {
		want := fmt.Sprintf("id=%d name=%q active=%t", u.ID, u.Name, u.Active)
		if got := string(AppendUser(nil, u)); got != want {
			t.Errorf("AppendUser(nil, %+v) = %s, mau %s", u, got, want)
		}
	}
	prefix := []byte("user: ")
	if got := string(AppendUser(prefix, users[0])); got != `user: id=42 name="Andi" active=true` {
		t.Errorf("isi dst harus dipertahankan: %s", got)
	}

	buf := make([]byte, 0, 256)
	allocs := testing.AllocsPerRun(100, func() { buf = AppendUser(buf[:0], users[1]) })
	if allocs != 0 {
		t.Errorf("AppendUser dengan dst cukup besar melakukan %.0f alokasi, mau 0", allocs)
	}
	if len(buf) > 0 && &AppendUser(buf[:0], users[0])[0] != &buf[:1][0] {
		t.Error("AppendUser harus menulis ke backing array dst bila cap cukup")
	}
}

func TestSoal02GetField(t *testing.T) {
	line := "method=GET;path=/users/7;status=200;xstatus=1;flag;empty="
	cases := []struct {
		key  string
		want string
		ok   bool
	}{
		{"method", "GET", true},
		{"path", "/users/7", true},
		{"status", "200", true},
		{"xstatus", "1", true},
		{"empty", "", true},
		{"flag", "", false},
		{"stat", "", false},
		{"tidakada", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := GetField(line, c.key)
		if got != c.want || ok != c.ok {
			t.Errorf("GetField(line, %q) = %q,%v, mau %q,%v", c.key, got, ok, c.want, c.ok)
		}
	}
	if v, ok := GetField("", "a"); v != "" || ok {
		t.Errorf("line kosong: %q,%v", v, ok)
	}
	if v, ok := GetField("a=1;a=2", "a"); v != "1" || !ok {
		t.Errorf("key ganda harus ambil yang pertama: %q", v)
	}
	if v, ok := GetField("a=b=c", "a"); v != "b=c" || !ok {
		t.Errorf("hanya '=' pertama yang memisahkan key: %q", v)
	}
	allocs := testing.AllocsPerRun(100, func() { sinkS, sinkOK = GetField(line, "status") })
	if allocs != 0 {
		t.Errorf("GetField melakukan %.0f alokasi, mau 0 (jangan strings.Split)", allocs)
	}
}

func TestSoal03BufPool(t *testing.T) {
	bp := NewBufPool(1024)
	if bp == nil {
		t.Fatal("NewBufPool mengembalikan nil")
	}
	b := bp.Get()
	if b == nil {
		t.Fatal("Get mengembalikan nil")
	}
	b.WriteString("data request sebelumnya")
	bp.Put(b)
	if b.Len() != 0 {
		t.Error("Put harus me-Reset buffer sebelum dikembalikan ke pool")
	}
	for range 5 {
		g := bp.Get()
		if g == nil || g.Len() != 0 {
			t.Fatal("Get harus mengembalikan buffer kosong yang tidak nil")
		}
		bp.Put(g)
	}
	bp.Put(nil) // tidak boleh panic

	big := new(bytes.Buffer)
	big.Grow(1 << 20)
	bp.Put(big)
	for range 20 {
		if g := bp.Get(); g == big {
			t.Fatal("buffer yang cap-nya > maxCap tidak boleh masuk pool")
		}
	}

	t.Run("concurrent", func(t *testing.T) {
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range 200 {
					b := bp.Get()
					if b.Len() != 0 {
						t.Error("buffer kotor dari pool")
						return
					}
					fmt.Fprintf(b, "g%d-%d", i, j)
					bp.Put(b)
				}
			}()
		}
		wg.Wait()
	})
}

func TestSoal04IndexByID(t *testing.T) {
	users := make([]User, 1000)
	for i := range users {
		users[i] = User{ID: 10_000 + i*3, Name: "u" + strconv.Itoa(i)}
	}
	m := IndexByID(users)
	if len(m) != len(users) {
		t.Fatalf("len(map) = %d, mau %d", len(m), len(users))
	}
	for i := range users {
		p := m[users[i].ID]
		if p != &users[i] {
			t.Fatalf("m[%d] harus menunjuk ke &users[%d] (tanpa menyalin User)", users[i].ID, i)
		}
	}
	if got := IndexByID(nil); got == nil || len(got) != 0 {
		t.Errorf("IndexByID(nil) = %v, mau map kosong non-nil", got)
	}

	ref := testing.AllocsPerRun(20, func() {
		r := make(map[int]*User, len(users))
		for i := range users {
			r[users[i].ID] = &users[i]
		}
		sinkMap = r
	})
	got := testing.AllocsPerRun(20, func() { sinkMap = IndexByID(users) })
	if got > ref {
		t.Errorf("IndexByID melakukan %.0f alokasi; versi map pre-size hanya %.0f", got, ref)
	}
}

func TestSoal05AppendAttrs(t *testing.T) {
	if a := Int("status", 200); a.Key != "status" || a.Kind != KindInt || a.Num != 200 {
		t.Errorf("Int = %+v", a)
	}
	if a := String("path", "/x"); a.Key != "path" || a.Kind != KindString || a.Str != "/x" {
		t.Errorf("String = %+v", a)
	}
	if a := Bool("ok", true); a.Key != "ok" || a.Kind != KindBool {
		t.Errorf("Bool = %+v", a)
	}

	got := string(AppendAttrs(nil, Int("status", 200), String("path", `/u/"7"`), Bool("ok", true), Bool("cached", false), Int("lat", -3)))
	want := `status=200 path="/u/\"7\"" ok=true cached=false lat=-3`
	if got != want {
		t.Errorf("AppendAttrs = %s\nmau             %s", got, want)
	}
	if got := AppendAttrs([]byte("x ")); string(got) != "x " {
		t.Errorf("tanpa attr: %q", got)
	}

	buf := make([]byte, 0, 256)
	st, path, ok := 503, "/api/orders", false
	allocs := testing.AllocsPerRun(100, func() {
		buf = AppendAttrs(buf[:0], Int("status", st), String("path", path), Bool("ok", ok))
	})
	if allocs != 0 {
		t.Errorf("AppendAttrs melakukan %.0f alokasi, mau 0 (hindari any/fmt)", allocs)
	}
}

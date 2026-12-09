package jsonlab

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// call menjalankan f dan mengubah panic menjadi kegagalan test.
func call(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic: %v", r)
		}
	}()
	f()
}

func marshal(t *testing.T, v any) (string, error) {
	t.Helper()
	var b []byte
	var err error
	call(t, func() { b, err = json.Marshal(v) })
	return string(b), err
}

func TestPemanasan01ProductTags(t *testing.T) {
	cases := []struct {
		p    Product
		want string
	}{
		{
			Product{ID: 1, Name: "Kopi", Price: 25000, Secret: "harga-modal"},
			`{"id":1,"name":"Kopi","price":25000}`,
		},
		{
			Product{ID: 2, Name: "Teh", Price: 0, Tags: []string{}, Secret: "x"},
			`{"id":2,"name":"Teh","price":0}`,
		},
		{
			Product{ID: 3, Name: "Susu", Price: 18000, Tags: []string{"dingin", "manis"},
				UpdatedAt: time.Date(2024, 5, 1, 8, 0, 0, 0, time.UTC)},
			`{"id":3,"name":"Susu","price":18000,"tags":["dingin","manis"],"updated_at":"2024-05-01T08:00:00Z"}`,
		},
	}
	for _, c := range cases {
		got, err := marshal(t, c.p)
		if err != nil || got != c.want {
			t.Errorf("json.Marshal(%+v)\n dapat: %s (err %v)\n mau:   %s", c.p, got, err, c.want)
		}
	}

	var p Product
	err := json.Unmarshal([]byte(`{"id":9,"name":"Air","price":5000,"secret":"bocor"}`), &p)
	if err != nil || p.ID != 9 || p.Name != "Air" || p.Price != 5000 {
		t.Errorf("Unmarshal ke Product = %+v, %v", p, err)
	}
	if p.Secret != "" {
		t.Errorf("Secret terisi dari JSON (%q); field ini harus diabaikan sepenuhnya", p.Secret)
	}
}

func TestPemanasan02DecodeProduct(t *testing.T) {
	decode := func(in string) (Product, error) {
		t.Helper()
		var p Product
		var err error
		call(t, func() { p, err = DecodeProduct(strings.NewReader(in)) })
		return p, err
	}

	p, err := decode(`{"id":7,"name":"Kopi","price":25000}` + "\n")
	if err != nil || p.ID != 7 || p.Name != "Kopi" || p.Price != 25000 {
		t.Errorf("input valid: (%+v, %v)", p, err)
	}

	bad := []string{
		``,
		`{"id":7,"name":"Kopi"`,
		`{"id":7,"role":"admin"}`,
		`{"id":7,"nmae":"typo"}`,
		`{"id":7} {"id":8}`,
		`{"id":7} sampah`,
		`[1,2]`,
		`{"id":"tujuh"}`,
	}
	for _, in := range bad {
		if _, err := decode(in); err == nil {
			t.Errorf("DecodeProduct(%q) harus error", in)
		}
	}
}

type order struct {
	ID     int    `json:"id"`
	Status Status `json:"status"`
}

func TestSoal01Status(t *testing.T) {
	// Di dalam struct yang dioper sebagai NILAI.
	got, err := marshal(t, order{ID: 1, Status: Suspended})
	if err != nil || got != `{"id":1,"status":"suspended"}` {
		t.Errorf("Marshal(order{Status: Suspended}) = %s, %v; mau {\"id\":1,\"status\":\"suspended\"}", got, err)
	}
	got, err = marshal(t, []Status{Active, Suspended})
	if err != nil || got != `["active","suspended"]` {
		t.Errorf("Marshal([]Status) = %s, %v", got, err)
	}
	got, err = marshal(t, map[string]Status{"a": Active})
	if err != nil || got != `{"a":"active"}` {
		t.Errorf("Marshal(map[string]Status) = %s, %v", got, err)
	}
	for _, s := range []Status{0, 3, -1} {
		if _, err := marshal(t, s); err == nil {
			t.Errorf("Marshal(Status(%d)) harus error", int(s))
		}
	}

	var o order
	var uerr error
	call(t, func() { uerr = json.Unmarshal([]byte(`{"id":2,"status":"active"}`), &o) })
	if uerr != nil || o.Status != Active || o.ID != 2 {
		t.Errorf("Unmarshal status active = %+v, %v", o, uerr)
	}
	call(t, func() { uerr = json.Unmarshal([]byte(`{"status":"suspended"}`), &o) })
	if uerr != nil || o.Status != Suspended {
		t.Errorf("Unmarshal dengan escape \\u0070 = %+v, %v (pakai json.Unmarshal ke string, jangan potong kutip manual)", o, uerr)
	}
	for _, in := range []string{`{"status":"deleted"}`, `{"status":1}`, `{"status":""}`, `{"status":true}`} {
		var o order
		call(t, func() { uerr = json.Unmarshal([]byte(in), &o) })
		if uerr == nil {
			t.Errorf("Unmarshal(%s) harus error", in)
		}
	}
}

func TestSoal02EventUnix(t *testing.T) {
	e := Event{Name: "deploy", Tags: []string{"prod"}, CreatedAt: time.Unix(1700000000, 0).In(time.FixedZone("WIB", 7*3600))}
	got, err := marshal(t, e)
	if err != nil || got != `{"name":"deploy","tags":["prod"],"created_at":1700000000}` {
		t.Errorf("Marshal(Event)\n dapat: %s (err %v)\n mau:   {\"name\":\"deploy\",\"tags\":[\"prod\"],\"created_at\":1700000000}", got, err)
	}
	got, err = marshal(t, &Event{Name: "x", CreatedAt: time.Unix(5, 0)})
	if err != nil || got != `{"name":"x","created_at":5}` {
		t.Errorf("Marshal(&Event) = %s, %v; mau {\"name\":\"x\",\"created_at\":5} (tags omitempty tetap berlaku)", got, err)
	}
	got, err = marshal(t, []Event{{Name: "a", CreatedAt: time.Unix(1, 0)}})
	if err != nil || got != `[{"name":"a","created_at":1}]` {
		t.Errorf("Marshal([]Event) = %s, %v", got, err)
	}

	var out Event
	var uerr error
	call(t, func() {
		uerr = json.Unmarshal([]byte(`{"name":"rollback","tags":["a","b"],"created_at":1700000123}`), &out)
	})
	want := Event{Name: "rollback", Tags: []string{"a", "b"}, CreatedAt: time.Unix(1700000123, 0).UTC()}
	if uerr != nil || !reflect.DeepEqual(out, want) {
		t.Errorf("Unmarshal = %+v, %v\n mau %+v", out, uerr, want)
	}
	call(t, func() { uerr = json.Unmarshal([]byte(`{"name":"x","created_at":"2024-01-01T00:00:00Z"}`), &out) })
	if uerr == nil {
		t.Error("created_at berupa string RFC 3339 harus error (formatnya Unix detik)")
	}

	// Round trip di dalam struct lain.
	type wrapper struct {
		E Event `json:"e"`
	}
	in := wrapper{E: Event{Name: "r", CreatedAt: time.Unix(42, 0).UTC()}}
	s, err := marshal(t, in)
	var back wrapper
	if err == nil {
		call(t, func() { err = json.Unmarshal([]byte(s), &back) })
	}
	if err != nil || !reflect.DeepEqual(back, in) {
		t.Errorf("round trip = %+v (json %s, err %v), mau %+v", back, s, err, in)
	}
}

func TestSoal03DecodeShapes(t *testing.T) {
	in := `[{"type":"circle","data":{"r":2}},{"type":"rect","data":{"w":3,"h":4}},{"type":"circle","data":{"r":0.5}}]`
	var got []Shape
	var err error
	call(t, func() { got, err = DecodeShapes([]byte(in)) })
	want := []Shape{Circle{R: 2}, Rect{W: 3, H: 4}, Circle{R: 0.5}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("DecodeShapes = %#v, %v\n mau %#v", got, err, want)
	}
	if err == nil && len(got) == 3 && math.Abs(got[1].Area()-12) > 1e-9 {
		t.Errorf("Area rect = %v, mau 12", got[1].Area())
	}

	call(t, func() { got, err = DecodeShapes([]byte(`[]`)) })
	if err != nil || len(got) != 0 {
		t.Errorf("DecodeShapes([]) = %v, %v; mau kosong, nil", got, err)
	}

	call(t, func() {
		_, err = DecodeShapes([]byte(`[{"type":"circle","data":{"r":1}},{"type":"hexagon","data":{}}]`))
	})
	if err == nil || !strings.Contains(err.Error(), "hexagon") {
		t.Errorf("type tidak dikenal: err = %v, mau error yang menyebut \"hexagon\"", err)
	}

	for _, bad := range []string{
		`[{"type":"circle","data":{"r":"besar"}}]`,
		`[{"type":"rect","data":[1,2]}]`,
		`{"type":"circle"}`,
		`[{"type":"circle","data":{"r":1}}`,
	} {
		call(t, func() { _, err = DecodeShapes([]byte(bad)) })
		if err == nil {
			t.Errorf("DecodeShapes(%s) harus error", bad)
		}
	}
}

func TestSoal04BigNumbers(t *testing.T) {
	got, err := marshal(t, Account{ID: 9007199254740993, Balance: 1500})
	if err != nil || got != `{"id":"9007199254740993","balance":1500}` {
		t.Errorf("Marshal(Account) = %s, %v; mau {\"id\":\"9007199254740993\",\"balance\":1500}", got, err)
	}
	var a Account
	err = json.Unmarshal([]byte(`{"id":"9007199254740993","balance":-20}`), &a)
	if err != nil || a.ID != 9007199254740993 || a.Balance != -20 {
		t.Errorf("Unmarshal(Account) = %+v, %v", a, err)
	}

	var m map[string]any
	call(t, func() {
		m, err = DecodeGeneric([]byte(`{"id": 9007199254740993, "price": 1.50, "nested": {"n": 12345678901234567890}, "list": [1, 2.5e3], "s": "teks", "ok": true}`))
	})
	if err != nil || m == nil {
		t.Fatalf("DecodeGeneric error: %v", err)
	}
	checkNum := func(v any, want string) {
		t.Helper()
		n, ok := v.(json.Number)
		if !ok {
			t.Errorf("nilai %v bertipe %T, mau json.Number", v, v)
			return
		}
		if n.String() != want {
			t.Errorf("json.Number = %s, mau %s", n, want)
		}
	}
	checkNum(m["id"], "9007199254740993")
	checkNum(m["price"], "1.50")
	if nested, ok := m["nested"].(map[string]any); ok {
		checkNum(nested["n"], "12345678901234567890")
	} else {
		t.Errorf("nested bertipe %T, mau map[string]any", m["nested"])
	}
	if list, ok := m["list"].([]any); ok && len(list) == 2 {
		checkNum(list[0], "1")
		checkNum(list[1], "2.5e3")
	} else {
		t.Errorf("list = %#v", m["list"])
	}
	if m["s"] != "teks" || m["ok"] != true {
		t.Errorf("s/ok = %#v / %#v", m["s"], m["ok"])
	}

	for _, bad := range []string{`{"a":1} {"b":2}`, `{"a":1} x`, `{"a":`, `[1,2]`} {
		call(t, func() { _, err = DecodeGeneric([]byte(bad)) })
		if err == nil {
			t.Errorf("DecodeGeneric(%s) harus error", bad)
		}
	}
	call(t, func() { _, err = DecodeGeneric([]byte("{\"a\":1}\n  ")) })
	if err != nil {
		t.Errorf("spasi di akhir harus boleh: %v", err)
	}
}

var errNotStreaming = errors.New("pembaca menunggu sisa data sebelum memproses item pertama: tidak streaming")

// gatedReader memberikan data sampai gate, lalu menahan sisanya sampai open ditutup.
// Implementasi yang membaca seluruh input dulu (io.ReadAll, Decode ke slice) akan tertahan
// dan mendapat errNotStreaming setelah 2 detik.
type gatedReader struct {
	data []byte
	pos  int
	gate int
	open chan struct{}
	read int
}

func (g *gatedReader) Read(p []byte) (int, error) {
	if g.pos >= len(g.data) {
		return 0, io.EOF
	}
	if g.pos >= g.gate {
		select {
		case <-g.open:
		case <-time.After(2 * time.Second):
			return 0, errNotStreaming
		}
	}
	end := len(g.data)
	if g.pos < g.gate {
		end = g.gate
	}
	n := copy(p, g.data[g.pos:end])
	g.pos += n
	g.read += n
	return n, nil
}

// itemsJSON membuat array n item dan mengembalikan posisi tepat setelah item pertama.
func itemsJSON(n int) (string, int) {
	var sb strings.Builder
	sb.WriteString("[\n")
	first := 0
	for i := range n {
		if i > 0 {
			sb.WriteString(",\n")
		}
		fmt.Fprintf(&sb, `  {"id":%d,"name":"item-%d"}`, i+1, i+1)
		if i == 0 {
			first = sb.Len()
		}
	}
	sb.WriteString("\n]")
	return sb.String(), first
}

func TestSoal05StreamItems(t *testing.T) {
	stream := func(r io.Reader, fn func(Item) error) (int, error) {
		t.Helper()
		var n int
		var err error
		call(t, func() { n, err = StreamItems(r, fn) })
		return n, err
	}

	var got []Item
	n, err := stream(strings.NewReader(`[{"id":1,"name":"a"}, {"id":2}, {"id":3,"name":"c"}]`), func(it Item) error {
		got = append(got, it)
		return nil
	})
	want := []Item{{1, "a"}, {2, ""}, {3, "c"}}
	if err != nil || n != 3 || !reflect.DeepEqual(got, want) {
		t.Errorf("StreamItems = (%d, %v), item %+v; mau (3, nil), %+v", n, err, got, want)
	}

	n, err = stream(strings.NewReader(" [ ] "), func(Item) error { return nil })
	if err != nil || n != 0 {
		t.Errorf("array kosong = (%d, %v), mau (0, nil)", n, err)
	}

	for _, bad := range []string{`{"id":1}`, `[{"id":1},`, `[{"id":"satu"}]`, ``, `[{"id":1} {"id":2}]`} {
		if _, err := stream(strings.NewReader(bad), func(Item) error { return nil }); err == nil {
			t.Errorf("StreamItems(%q) harus error", bad)
		}
	}

	t.Run("streaming", func(t *testing.T) {
		data, gate := itemsJSON(2000)
		g := &gatedReader{data: []byte(data), gate: gate, open: make(chan struct{})}
		var once sync.Once
		count := 0
		n, err := stream(g, func(Item) error {
			once.Do(func() { close(g.open) })
			count++
			return nil
		})
		if errors.Is(err, errNotStreaming) {
			t.Fatal(err)
		}
		if err != nil || n != 2000 || count != 2000 {
			t.Errorf("2000 item = (%d, %v), fn dipanggil %d kali", n, err, count)
		}
	})

	t.Run("berhenti saat fn error", func(t *testing.T) {
		data, _ := itemsJSON(100_000)
		g := &gatedReader{data: []byte(data), gate: len(data), open: make(chan struct{})}
		stop := errors.New("cukup")
		calls := 0
		n, err := stream(g, func(it Item) error {
			calls++
			if it.ID == 3 {
				return stop
			}
			return nil
		})
		if !errors.Is(err, stop) || n != 2 || calls != 3 {
			t.Errorf("fn error di item 3: (%d, %v), fn dipanggil %d kali; mau (2, %v), 3 kali", n, err, calls, stop)
		}
		if g.read > len(data)/10 {
			t.Errorf("membaca %d dari %d byte padahal berhenti di item ke-3; harus streaming", g.read, len(data))
		}
	})
}

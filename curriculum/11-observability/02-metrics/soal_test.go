package metricslab

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"
)

// aman menjalankan f dan mengubah panic menjadi kegagalan test.
func aman(t *testing.T, f func()) (ok bool) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v (fungsi belum diimplementasikan?)", r)
			ok = false
		}
	}()
	f()
	return true
}

func dekat(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestPemanasan01Counter(t *testing.T) {
	var c Counter // zero value siap pakai
	c.Inc()
	c.Add(4)
	if c.Value() != 5 {
		t.Fatalf("Value = %d, mau 5", c.Value())
	}
	const G, N = 50, 1000
	var wg sync.WaitGroup
	for range G {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range N {
				c.Inc()
			}
		}()
	}
	wg.Wait()
	if got := c.Value(); got != 5+G*N {
		t.Errorf("setelah %d Inc bersamaan, Value = %d, mau %d", G*N, got, 5+G*N)
	}
}

func TestPemanasan02Gauge(t *testing.T) {
	var g Gauge
	g.Inc()
	g.Inc()
	g.Dec()
	if g.Value() != 1 {
		t.Errorf("Value = %d, mau 1", g.Value())
	}
	g.Set(-7)
	if g.Value() != -7 {
		t.Errorf("setelah Set(-7), Value = %d", g.Value())
	}
	g.Set(0)
	var wg sync.WaitGroup
	for range 40 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 500 {
				g.Inc()
			}
		}()
		go func() {
			defer wg.Done()
			for range 500 {
				g.Dec()
			}
		}()
	}
	wg.Wait()
	if g.Value() != 0 {
		t.Errorf("Inc dan Dec sama banyak, Value = %d, mau 0", g.Value())
	}
}

func TestSoal01Histogram(t *testing.T) {
	t.Run("validasi bucket", func(t *testing.T) {
		for _, b := range [][]float64{{1, 1}, {2, 1}, {0.1, math.NaN()}, {1, math.Inf(1)}} {
			var err error
			aman(t, func() { _, err = NewHistogram(b) })
			if !errors.Is(err, ErrBuckets) {
				t.Errorf("NewHistogram(%v) err = %v, mau ErrBuckets", b, err)
			}
		}
	})

	bounds := []float64{0.1, 0.5, 1}
	var h *Histogram
	aman(t, func() { h, _ = NewHistogram(bounds) })
	if h == nil {
		t.Fatal("NewHistogram mengembalikan nil")
	}
	bounds[0] = 99 // tidak boleh memengaruhi histogram

	var s HistogramSnapshot
	aman(t, func() {
		for _, v := range []float64{0.05, 0.1, 0.3, 0.5, 0.8, 1, 5} {
			h.Observe(v)
		}
		s = h.Snapshot()
	})
	want := HistogramSnapshot{
		Bounds:     []float64{0.1, 0.5, 1},
		Cumulative: []uint64{2, 4, 6, 7}, // le inklusif: 0.1, 0.5, 1 masuk bucket-nya masing-masing
		Sum:        7.75,
		Count:      7,
	}
	if !reflect.DeepEqual(s.Bounds, want.Bounds) || !reflect.DeepEqual(s.Cumulative, want.Cumulative) ||
		s.Count != want.Count || !dekat(s.Sum, want.Sum) {
		t.Errorf("Snapshot = %+v\n          mau %+v", s, want)
	}

	t.Run("tanpa bucket berhingga", func(t *testing.T) {
		var h0 *Histogram
		aman(t, func() {
			h0, _ = NewHistogram(nil)
			h0.Observe(3)
			s := h0.Snapshot()
			if len(s.Bounds) != 0 || !reflect.DeepEqual(s.Cumulative, []uint64{1}) || s.Count != 1 {
				t.Errorf("snapshot = %+v", s)
			}
		})
	})

	t.Run("concurrent", func(t *testing.T) {
		var hc *Histogram
		aman(t, func() { hc, _ = NewHistogram([]float64{1, 2}) })
		if hc == nil {
			t.Fatal("nil")
		}
		const G, N = 20, 500
		var wg sync.WaitGroup
		for g := range G {
			wg.Add(1)
			go func() {
				defer wg.Done()
				aman(t, func() {
					for range N {
						hc.Observe(float64(g%3) + 0.5) // 0.5, 1.5, 2.5
					}
				})
			}()
		}
		wg.Wait()
		var s HistogramSnapshot
		aman(t, func() { s = hc.Snapshot() })
		// g%3==0: 7 goroutine, ==1: 7, ==2: 6
		wantCum := []uint64{7 * N, 14 * N, 20 * N}
		wantSum := float64(7*N)*0.5 + float64(7*N)*1.5 + float64(6*N)*2.5
		if !reflect.DeepEqual(s.Cumulative, wantCum) || s.Count != G*N || !dekat(s.Sum, wantSum) {
			t.Errorf("snapshot = %+v, mau Cumulative %v Sum %v", s, wantCum, wantSum)
		}
	})
}

func TestSoal02Quantile(t *testing.T) {
	s := HistogramSnapshot{
		Bounds:     []float64{0.1, 0.5, 1},
		Cumulative: []uint64{2, 4, 5, 5},
		Count:      5,
	}
	cases := []struct{ q, want float64 }{
		{0.2, 0.05}, // rank 1 di bucket (0, 0.1]
		{0.5, 0.2},  // rank 2.5 di bucket (0.1, 0.5]: 0.1 + 0.4*(0.5/2)
		{0.8, 0.5},  // rank 4 tepat di batas atas bucket kedua
		{1, 1},
		{0, 0},
	}
	for _, c := range cases {
		var got float64
		aman(t, func() { got = s.Quantile(c.q) })
		if !dekat(got, c.want) {
			t.Errorf("Quantile(%v) = %v, mau %v", c.q, got, c.want)
		}
	}

	inf := HistogramSnapshot{Bounds: []float64{0.1, 0.5, 1}, Cumulative: []uint64{2, 4, 5, 7}, Count: 7}
	var got float64
	aman(t, func() { got = inf.Quantile(0.99) })
	if got != 1 {
		t.Errorf("kuantil yang jatuh di bucket +Inf = %v, mau batas tertinggi 1", got)
	}

	gap := HistogramSnapshot{Bounds: []float64{1, 2, 4}, Cumulative: []uint64{0, 0, 4, 4}, Count: 4}
	aman(t, func() { got = gap.Quantile(0.25) })
	if !dekat(got, 2.5) {
		t.Errorf("bucket kosong di depan: Quantile(0.25) = %v, mau 2.5", got)
	}
	aman(t, func() { got = gap.Quantile(0) })
	if !dekat(got, 2) {
		t.Errorf("Quantile(0) = %v, mau 2 (batas bawah bucket pertama yang berisi)", got)
	}

	neg := HistogramSnapshot{Bounds: []float64{-1, 0, 1}, Cumulative: []uint64{3, 3, 4, 4}, Count: 4}
	aman(t, func() { got = neg.Quantile(0.5) })
	if got != -1 {
		t.Errorf("bucket pertama dengan batas <= 0: Quantile = %v, mau -1", got)
	}

	for _, c := range []struct {
		s HistogramSnapshot
		q float64
	}{
		{HistogramSnapshot{Bounds: []float64{1}, Cumulative: []uint64{0, 0}}, 0.5},
		{s, -0.1},
		{s, 1.1},
		{s, math.NaN()},
		{HistogramSnapshot{Cumulative: []uint64{3}, Count: 3}, 0.5},
	} {
		got = 0
		aman(t, func() { got = c.s.Quantile(c.q) })
		if !math.IsNaN(got) {
			t.Errorf("Quantile(%v) pada %+v = %v, mau NaN", c.q, c.s, got)
		}
	}
}

func TestSoal03CounterVec(t *testing.T) {
	var v *CounterVec
	aman(t, func() { v = NewCounterVec("jobs_total", []string{"queue", "status"}, 3) })
	if v == nil {
		t.Fatal("NewCounterVec mengembalikan nil")
	}
	with := func(vals ...string) (c *Counter, err error) {
		aman(t, func() { c, err = v.With(vals...) })
		return
	}

	a, err := with("email", "ok")
	if err != nil || a == nil {
		t.Fatalf("With = %v, %v", a, err)
	}
	a.Inc()
	a2, _ := with("email", "ok")
	if a2 != a {
		t.Error("With dengan label yang sama harus mengembalikan *Counter yang sama")
	}
	a2.Inc()
	if _, err := with("email"); !errors.Is(err, ErrLabelCount) {
		t.Errorf("label kurang: err = %v, mau ErrLabelCount", err)
	}
	if _, err := with("a", "b", "c"); !errors.Is(err, ErrLabelCount) {
		t.Errorf("label lebih: err = %v, mau ErrLabelCount", err)
	}

	x, _ := with("a,b", "c")
	y, _ := with("a", "b,c")
	if x == nil || x == y {
		t.Error(`("a,b","c") dan ("a","b,c") harus series berbeda`)
	}
	if _, err := with("sms", "fail"); !errors.Is(err, ErrTooManySeries) {
		t.Errorf("series ke-4 dengan max 3: err = %v, mau ErrTooManySeries", err)
	}
	if c, err := with("email", "ok"); err != nil || c != a {
		t.Errorf("series lama harus tetap bisa diambil saat batas tercapai: %v", err)
	}
	x.Add(5)

	var got []Series
	aman(t, func() { got = v.Series() })
	want := []Series{
		{[]string{"a", "b,c"}, 0},
		{[]string{"a,b", "c"}, 5},
		{[]string{"email", "ok"}, 2},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Series = %v\n      mau %v", got, want)
	}

	t.Run("concurrent", func(t *testing.T) {
		var cv *CounterVec
		aman(t, func() { cv = NewCounterVec("x", []string{"k"}, 0) })
		if cv == nil {
			t.Fatal("nil")
		}
		var wg sync.WaitGroup
		for g := range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				aman(t, func() {
					for i := range 200 {
						c, err := cv.With(fmt.Sprint((g + i) % 10))
						if err != nil {
							t.Error(err)
							return
						}
						c.Inc()
					}
				})
			}()
		}
		wg.Wait()
		var total uint64
		var ss []Series
		aman(t, func() { ss = cv.Series() })
		for _, s := range ss {
			total += s.Value
		}
		if len(ss) != 10 || total != 4000 {
			t.Errorf("series = %d total = %d, mau 10 dan 4000", len(ss), total)
		}
	})
}

func TestSoal04Exposition(t *testing.T) {
	var v *CounterVec
	aman(t, func() {
		v = NewCounterVec("http_requests_total", []string{"method", "route"}, 0)
		c, _ := v.With("GET", "/orders/{id}")
		c.Add(3)
		c, _ = v.With("POST", "/orders")
		c.Inc()
		c, _ = v.With("GET", `/a"b\c`+"\n")
		c.Inc()
	})
	if v == nil {
		t.Fatal("nil")
	}
	var got string
	aman(t, func() { got = FormatCounterVec(v, "Total request HTTP.\nper route") })
	want := `# HELP http_requests_total Total request HTTP.\nper route
# TYPE http_requests_total counter
http_requests_total{method="GET",route="/a\"b\\c\n"} 1
http_requests_total{method="GET",route="/orders/{id}"} 3
http_requests_total{method="POST",route="/orders"} 1
`
	if got != want {
		t.Errorf("FormatCounterVec:\n--- dapat ---\n%s--- mau ---\n%s", got, want)
	}

	aman(t, func() {
		nolabel := NewCounterVec("up_total", nil, 0)
		c, _ := nolabel.With()
		c.Add(2)
		got = FormatCounterVec(nolabel, "x")
	})
	if want := "# HELP up_total x\n# TYPE up_total counter\nup_total 2\n"; got != want {
		t.Errorf("tanpa label:\n dapat %q\n  mau %q", got, want)
	}
	aman(t, func() { got = FormatCounterVec(NewCounterVec("kosong_total", []string{"a"}, 0), "h") })
	if want := "# HELP kosong_total h\n# TYPE kosong_total counter\n"; got != want {
		t.Errorf("tanpa series:\n dapat %q\n  mau %q", got, want)
	}

	s := HistogramSnapshot{
		Bounds:     []float64{0.005, 0.1, 2.5, 10},
		Cumulative: []uint64{1, 3, 4, 4, 6},
		Sum:        31.255,
		Count:      6,
	}
	aman(t, func() { got = FormatHistogram("http_request_duration_seconds", "Durasi request.", s) })
	want = `# HELP http_request_duration_seconds Durasi request.
# TYPE http_request_duration_seconds histogram
http_request_duration_seconds_bucket{le="0.005"} 1
http_request_duration_seconds_bucket{le="0.1"} 3
http_request_duration_seconds_bucket{le="2.5"} 4
http_request_duration_seconds_bucket{le="10"} 4
http_request_duration_seconds_bucket{le="+Inf"} 6
http_request_duration_seconds_sum 31.255
http_request_duration_seconds_count 6
`
	if got != want {
		t.Errorf("FormatHistogram:\n--- dapat ---\n%s--- mau ---\n%s", got, want)
	}
}

// fakeClock adalah jam palsu yang hanya maju saat Advance dipanggil.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func TestSoal05Middleware(t *testing.T) {
	var m *HTTPMetrics
	aman(t, func() { m = NewHTTPMetrics([]float64{0.1, 0.5, 1}) })
	if m == nil || m.Requests == nil {
		t.Fatal("NewHTTPMetrics mengembalikan nil / Requests nil")
	}
	clk := &fakeClock{now: time.Unix(1_700_000_000, 0)}
	m.Now = clk.Now

	var inFlightSaatProses int64
	mux := http.NewServeMux()
	mux.HandleFunc("GET /orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		inFlightSaatProses = m.InFlight.Value()
		clk.Advance(300 * time.Millisecond)
		io.WriteString(w, "ok") // tanpa WriteHeader → 200
	})
	mux.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
		clk.Advance(2 * time.Second)
		w.WriteHeader(http.StatusCreated)
		w.WriteHeader(http.StatusInternalServerError) // superfluous, harus diabaikan
	})
	mux.HandleFunc("GET /fail", func(w http.ResponseWriter, r *http.Request) {
		clk.Advance(50 * time.Millisecond)
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	var h http.Handler
	aman(t, func() { h = m.Middleware(mux) })
	if h == nil {
		t.Fatal("Middleware mengembalikan nil")
	}

	do := func(method, path string) int {
		rec := httptest.NewRecorder()
		aman(t, func() { h.ServeHTTP(rec, httptest.NewRequest(method, path, nil)) })
		return rec.Code
	}
	for _, id := range []string{"1", "2", "999"} {
		if code := do("GET", "/orders/"+id); code != 200 {
			t.Errorf("GET /orders/%s = %d", id, code)
		}
	}
	do("POST", "/orders")
	do("GET", "/fail")
	do("GET", "/tidak-ada")
	do("BREW", "/orders") // method aneh dari klien

	if inFlightSaatProses != 1 {
		t.Errorf("InFlight saat handler berjalan = %d, mau 1", inFlightSaatProses)
	}
	if v := m.InFlight.Value(); v != 0 {
		t.Errorf("InFlight setelah semua selesai = %d, mau 0", v)
	}

	var got []Series
	aman(t, func() { got = m.Requests.Series() })
	want := []Series{
		{[]string{"GET", "GET /fail", "500"}, 1},
		{[]string{"GET", "GET /orders/{id}", "200"}, 3},
		{[]string{"GET", "unmatched", "404"}, 1},
		{[]string{"OTHER", "unmatched", "405"}, 1},
		{[]string{"POST", "POST /orders", "201"}, 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Requests.Series() =\n  %v\nmau\n  %v\n(route harus r.Pattern, bukan URL path; method aneh → OTHER)", got, want)
	}

	var s HistogramSnapshot
	var ok bool
	aman(t, func() { s, ok = m.Duration("GET /orders/{id}") })
	if !ok || !reflect.DeepEqual(s.Cumulative, []uint64{0, 3, 3, 3}) || !dekat(s.Sum, 0.9) {
		t.Errorf("Duration(GET /orders/{id}) = %+v, %v; mau Cumulative [0 3 3 3], Sum 0.9", s, ok)
	}
	aman(t, func() { s, ok = m.Duration("POST /orders") })
	if !ok || !reflect.DeepEqual(s.Cumulative, []uint64{0, 0, 0, 1}) || !dekat(s.Sum, 2) {
		t.Errorf("Duration(POST /orders) = %+v, %v", s, ok)
	}
	aman(t, func() { _, ok = m.Duration("GET /belum-pernah") })
	if ok {
		t.Error("Duration untuk route yang belum pernah diakses harus false")
	}

	t.Run("concurrent", func(t *testing.T) {
		var m2 *HTTPMetrics
		aman(t, func() { m2 = NewHTTPMetrics([]float64{1}) })
		if m2 == nil {
			t.Fatal("nil")
		}
		mux := http.NewServeMux()
		mux.HandleFunc("GET /a/{x}", func(w http.ResponseWriter, r *http.Request) {})
		var h2 http.Handler
		aman(t, func() { h2 = m2.Middleware(mux) })
		if h2 == nil {
			t.Fatal("nil")
		}
		var wg sync.WaitGroup
		for g := range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				aman(t, func() {
					for i := range 50 {
						h2.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", fmt.Sprintf("/a/%d-%d", g, i), nil))
					}
				})
			}()
		}
		wg.Wait()
		var ss []Series
		aman(t, func() { ss = m2.Requests.Series() })
		if len(ss) != 1 || ss[0].Value != 1000 {
			t.Errorf("Series = %v, mau satu series bernilai 1000", ss)
		}
		var s HistogramSnapshot
		aman(t, func() { s, _ = m2.Duration("GET /a/{x}") })
		if s.Count != 1000 {
			t.Errorf("Duration count = %d, mau 1000", s.Count)
		}
	})
}

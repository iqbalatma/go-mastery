package retrylab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	errSementara = errors.New("sementara")
	errPermanen  = errors.New("permanen")
)

// sleeper mencatat setiap jeda tanpa benar-benar tidur.
type sleeper struct {
	mu sync.Mutex
	ds []time.Duration
}

func (s *sleeper) Sleep(ctx context.Context, d time.Duration) error {
	s.mu.Lock()
	s.ds = append(s.ds, d)
	s.mu.Unlock()
	return ctx.Err()
}

func (s *sleeper) got() []time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Duration(nil), s.ds...)
}

// selesaiDalam menjalankan fn di goroutine dan gagal jika tidak selesai dalam d.
func selesaiDalam(t *testing.T, d time.Duration, fn func()) {
	t.Helper()
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		fn()
	}()
	select {
	case p := <-done:
		if p != nil {
			t.Fatalf("panic: %v", p)
		}
	case <-time.After(d):
		t.Fatalf("tidak selesai dalam %v (Sleep tidak menghormati ctx?)", d)
	}
}

func TestPemanasan01IsRetryableStatus(t *testing.T) {
	yes := []int{408, 429, 500, 502, 503, 504}
	no := []int{200, 201, 204, 301, 400, 401, 403, 404, 409, 422, 501, 505}
	for _, c := range yes {
		if !IsRetryableStatus(c) {
			t.Errorf("IsRetryableStatus(%d) = false, mau true", c)
		}
	}
	for _, c := range no {
		if IsRetryableStatus(c) {
			t.Errorf("IsRetryableStatus(%d) = true, mau false", c)
		}
	}
}

func TestPemanasan02Backoff(t *testing.T) {
	ms := time.Millisecond
	cases := []struct {
		base, max time.Duration
		attempt   int
		want      time.Duration
	}{
		{100 * ms, 10 * time.Second, 0, 100 * ms},
		{100 * ms, 10 * time.Second, 1, 200 * ms},
		{100 * ms, 10 * time.Second, 3, 800 * ms},
		{100 * ms, time.Second, 4, time.Second}, // 1.6s dibatasi 1s
		{100 * ms, time.Second, 100, time.Second},
		{time.Second, time.Hour, 62, time.Hour}, // overflow kalau tidak hati-hati
		{100 * ms, time.Second, -1, 100 * ms},
		{0, time.Second, 3, 0},
	}
	for _, c := range cases {
		if got := Backoff(c.base, c.max, c.attempt); got != c.want {
			t.Errorf("Backoff(%v, %v, %d) = %v, mau %v", c.base, c.max, c.attempt, got, c.want)
		}
	}
}

func TestSoal01Jitter(t *testing.T) {
	const n = 2000
	d := time.Second
	cek := func(nama string, f func(r *rand.Rand) time.Duration, lo, hi time.Duration) {
		t.Helper()
		r := rand.New(rand.NewPCG(1, 2))
		distinct := map[time.Duration]bool{}
		var sum time.Duration
		for range n {
			v := f(r)
			if v < lo || v > hi {
				t.Errorf("%s = %v, di luar rentang [%v, %v]", nama, v, lo, hi)
				return
			}
			distinct[v] = true
			sum += v
		}
		if len(distinct) < n/2 {
			t.Errorf("%s hanya menghasilkan %d nilai berbeda dari %d; apakah benar-benar acak?", nama, len(distinct), n)
		}
		mean, mid := sum/n, lo+(hi-lo)/2
		if diff := mean - mid; diff < -(hi-lo)/10 || diff > (hi-lo)/10 {
			t.Errorf("%s: rata-rata %v jauh dari tengah rentang %v; distribusi tidak merata?", nama, mean, mid)
		}
	}
	cek("FullJitter", func(r *rand.Rand) time.Duration { return FullJitter(d, r) }, 0, d)
	cek("EqualJitter", func(r *rand.Rand) time.Duration { return EqualJitter(d, r) }, d/2, d)
	cek("DecorrelatedJitter", func(r *rand.Rand) time.Duration {
		return DecorrelatedJitter(100*time.Millisecond, time.Hour, time.Second, r)
	}, 100*time.Millisecond, 3*time.Second)

	r := rand.New(rand.NewPCG(3, 4))
	if FullJitter(0, r) != 0 || EqualJitter(-time.Second, r) != 0 {
		t.Error("d <= 0 harus menghasilkan 0")
	}
	// Decorrelated: dibatasi max, dan prev < base dianggap base.
	for range 500 {
		if v := DecorrelatedJitter(100*time.Millisecond, 500*time.Millisecond, 10*time.Second, r); v < 100*time.Millisecond || v > 500*time.Millisecond {
			t.Fatalf("DecorrelatedJitter dengan max 500ms = %v", v)
		}
		if v := DecorrelatedJitter(100*time.Millisecond, time.Hour, 0, r); v < 100*time.Millisecond || v > 300*time.Millisecond {
			t.Fatalf("DecorrelatedJitter(prev=0) = %v, mau dalam [100ms, 300ms]", v)
		}
	}
	// Rantai decorrelated jitter harus tumbuh dari base dan tetap <= max.
	prev, maxSeen := 100*time.Millisecond, time.Duration(0)
	for range 50 {
		prev = DecorrelatedJitter(100*time.Millisecond, 20*time.Second, prev, r)
		maxSeen = max(maxSeen, prev)
	}
	if maxSeen < time.Second {
		t.Errorf("50 langkah decorrelated jitter tidak pernah melewati 1s (maks %v); prev*3 dipakai?", maxSeen)
	}
}

func TestSoal02ParseRetryAfter(t *testing.T) {
	now := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		v      string
		want   time.Duration
		wantOK bool
	}{
		{"120", 2 * time.Minute, true},
		{"0", 0, true},
		{"Wed, 01 Jan 2025 10:00:30 GMT", 30 * time.Second, true},
		{"Wed, 01 Jan 2025 09:59:00 GMT", 0, true},               // sudah lewat
		{"Wednesday, 01-Jan-25 10:01:00 GMT", time.Minute, true}, // format RFC 850 juga sah
		{"", 0, false},
		{"-5", 0, false},
		{"1.5", 0, false},
		{"besok", 0, false},
		{"99999999999999999999", 0, false},
	}
	for _, c := range cases {
		got, ok := ParseRetryAfter(c.v, now)
		if got != c.want || ok != c.wantOK {
			t.Errorf("ParseRetryAfter(%q) = (%v, %v), mau (%v, %v)", c.v, got, ok, c.want, c.wantOK)
		}
	}
}

func TestSoal03Retry(t *testing.T) {
	ms := time.Millisecond
	ctx := context.Background()

	t.Run("sukses setelah dua kegagalan", func(t *testing.T) {
		var s sleeper
		calls := 0
		v, err := Retry(ctx, Policy{MaxAttempts: 5, Base: 100 * ms, Max: time.Second, Sleep: s.Sleep},
			func(context.Context) (string, error) {
				calls++
				if calls < 3 {
					return "", errSementara
				}
				return "ok", nil
			})
		if err != nil || v != "ok" || calls != 3 {
			t.Fatalf("Retry = (%q, %v) setelah %d panggilan, mau (\"ok\", nil) setelah 3", v, err, calls)
		}
		if got, want := s.got(), []time.Duration{100 * ms, 200 * ms}; !reflect.DeepEqual(got, want) {
			t.Errorf("jeda = %v, mau %v", got, want)
		}
	})

	t.Run("percobaan habis", func(t *testing.T) {
		var s sleeper
		calls := 0
		v, err := Retry(ctx, Policy{MaxAttempts: 5, Base: 300 * ms, Max: time.Second, Sleep: s.Sleep},
			func(context.Context) (int, error) { calls++; return 42, errSementara })
		if calls != 5 {
			t.Errorf("op dipanggil %d kali, mau 5", calls)
		}
		if v != 0 {
			t.Errorf("nilai saat gagal = %d, mau zero value", v)
		}
		if !errors.Is(err, errSementara) {
			t.Errorf("err = %v, harus membungkus error terakhir", err)
		}
		if got, want := s.got(), []time.Duration{300 * ms, 600 * ms, time.Second, time.Second}; !reflect.DeepEqual(got, want) {
			t.Errorf("jeda = %v, mau %v (tidak boleh tidur setelah percobaan terakhir)", got, want)
		}
	})

	t.Run("MaxAttempts <= 0 berarti 1", func(t *testing.T) {
		var s sleeper
		calls := 0
		_, err := Retry(ctx, Policy{Sleep: s.Sleep}, func(context.Context) (int, error) { calls++; return 0, errSementara })
		if calls != 1 || !errors.Is(err, errSementara) || len(s.got()) != 0 {
			t.Errorf("calls=%d err=%v jeda=%v, mau 1 panggilan tanpa jeda", calls, err, s.got())
		}
	})

	t.Run("error permanen", func(t *testing.T) {
		if Permanent(nil) != nil {
			t.Error("Permanent(nil) harus nil")
		}
		var s sleeper
		calls := 0
		_, err := Retry(ctx, Policy{MaxAttempts: 5, Base: ms, Max: ms, Sleep: s.Sleep}, func(context.Context) (int, error) {
			calls++
			if calls == 2 {
				return 0, Permanent(errPermanen)
			}
			return 0, errSementara
		})
		if calls != 2 {
			t.Errorf("op dipanggil %d kali, mau 2 (berhenti di error permanen)", calls)
		}
		if err != errPermanen {
			t.Errorf("err = %v, mau error asli errPermanen (tanpa pembungkus)", err)
		}
	})

	t.Run("Retry-After dan jitter", func(t *testing.T) {
		var s sleeper
		calls := 0
		half := func(d time.Duration) time.Duration { return d / 2 }
		_, err := Retry(ctx, Policy{MaxAttempts: 3, Base: 100 * ms, Max: time.Second, Jitter: half, Sleep: s.Sleep},
			func(context.Context) (int, error) {
				calls++
				switch calls {
				case 1:
					return 0, fmt.Errorf("panggil API: %w", &RetryAfterError{Err: errSementara, After: 5 * time.Second})
				case 2:
					return 0, errSementara
				}
				return 7, nil
			})
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		// Jeda 1: dari server (tanpa jitter). Jeda 2: Backoff(n=1)=200ms, di-jitter jadi 100ms.
		if got, want := s.got(), []time.Duration{5 * time.Second, 100 * ms}; !reflect.DeepEqual(got, want) {
			t.Errorf("jeda = %v, mau %v", got, want)
		}
	})

	t.Run("ctx dibatalkan saat menunggu", func(t *testing.T) {
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		calls := 0
		sleep := func(c context.Context, d time.Duration) error { cancel(); return c.Err() }
		_, err := Retry(cctx, Policy{MaxAttempts: 5, Base: ms, Max: ms, Sleep: sleep},
			func(context.Context) (int, error) { calls++; return 0, errSementara })
		if calls != 1 {
			t.Errorf("op dipanggil %d kali, mau 1", calls)
		}
		if !errors.Is(err, context.Canceled) || !errors.Is(err, errSementara) {
			t.Errorf("err = %v, harus membungkus context.Canceled DAN error terakhir", err)
		}
	})

	t.Run("ctx sudah selesai sebelum mulai", func(t *testing.T) {
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		calls := 0
		_, err := Retry(cctx, Policy{MaxAttempts: 3}, func(context.Context) (int, error) { calls++; return 1, nil })
		if calls != 0 || !errors.Is(err, context.Canceled) {
			t.Errorf("calls=%d err=%v, mau 0 panggilan dan context.Canceled", calls, err)
		}
	})

	t.Run("Sleep bawaan menghormati deadline", func(t *testing.T) {
		cctx, cancel := context.WithTimeout(ctx, 30*ms)
		defer cancel()
		var err error
		calls := 0
		selesaiDalam(t, 3*time.Second, func() {
			_, err = Retry(cctx, Policy{MaxAttempts: 3, Base: time.Hour, Max: time.Hour},
				func(context.Context) (int, error) { calls++; return 0, errSementara })
		})
		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, errSementara) {
			t.Errorf("err = %v, harus membungkus DeadlineExceeded dan error terakhir", err)
		}
	})

	t.Run("Sleep bawaan benar-benar menunggu", func(t *testing.T) {
		calls := 0
		start := time.Now()
		v, err := Retry(ctx, Policy{MaxAttempts: 3, Base: 20 * ms, Max: time.Second},
			func(context.Context) (int, error) {
				calls++
				if calls < 3 {
					return 0, errSementara
				}
				return 9, nil
			})
		if v != 9 || err != nil {
			t.Fatalf("Retry = (%d, %v), mau (9, nil)", v, err)
		}
		if el := time.Since(start); el < 55*ms {
			t.Errorf("selesai dalam %v, padahal jeda 20ms + 40ms; Sleep bawaan tidak menunggu?", el)
		}
	})
}

func TestSoal04RetryBudget(t *testing.T) {
	b := NewRetryBudget(10, 0.1)
	if b == nil {
		t.Fatal("NewRetryBudget mengembalikan nil")
	}
	if !b.CanRetry() {
		t.Fatal("budget baru harus mengizinkan retry")
	}
	for range 4 {
		b.OnFailure()
	}
	if !b.CanRetry() {
		t.Error("token 6 > 5: retry harus masih diizinkan")
	}
	b.OnFailure()
	if b.CanRetry() {
		t.Error("token 5, tidak > 5: retry harus ditolak")
	}
	for range 100 {
		b.OnFailure() // tidak boleh di bawah 0
	}
	for range 11 {
		b.OnSuccess() // 0 → 1.1
	}
	if b.CanRetry() {
		t.Error("token ~1.1: retry harus ditolak (token tidak boleh negatif sebelumnya)")
	}
	for range 50 {
		b.OnSuccess()
	}
	if !b.CanRetry() {
		t.Error("token ~6.1: retry harus diizinkan lagi")
	}
	for range 1000 {
		b.OnSuccess() // dibatasi 10
	}
	for range 4 {
		b.OnFailure()
	}
	if !b.CanRetry() {
		t.Error("token 10-4 = 6: harus diizinkan")
	}
	b.OnFailure()
	b.OnFailure()
	if b.CanRetry() {
		t.Error("token 4: harus ditolak (token tidak boleh melebihi maxTokens)")
	}

	t.Run("konkuren", func(t *testing.T) {
		b := NewRetryBudget(100, 1)
		var wg sync.WaitGroup
		for i := range 50 {
			wg.Go(func() {
				for range 100 {
					if i%2 == 0 {
						b.OnFailure()
					} else {
						b.OnSuccess()
					}
					_ = b.CanRetry()
				}
			})
		}
		wg.Wait()
	})
}

// trackRT membungkus RoundTripper dan mencatat body response yang ditutup.
type trackRT struct {
	base           http.RoundTripper
	failFirst      int // jumlah percobaan pertama yang mengembalikan error jaringan
	calls          atomic.Int64
	opened, closed atomic.Int64
}

type trackBody struct {
	io.ReadCloser
	rt   *trackRT
	once sync.Once
}

func (b *trackBody) Close() error {
	b.once.Do(func() { b.rt.closed.Add(1) })
	return b.ReadCloser.Close()
}

func (rt *trackRT) RoundTrip(req *http.Request) (*http.Response, error) {
	n := rt.calls.Add(1)
	if int(n) <= rt.failFirst {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, errors.New("connection reset by peer")
	}
	resp, err := rt.base.RoundTrip(req)
	if err == nil {
		rt.opened.Add(1)
		resp.Body = &trackBody{ReadCloser: resp.Body, rt: rt}
	}
	return resp, err
}

func TestSoal05RetryTransport(t *testing.T) {
	var hits atomic.Int64
	var failUntil atomic.Int64 // request ke-n <= failUntil dijawab 503
	var bodies sync.Map
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		b, _ := io.ReadAll(r.Body)
		bodies.Store(n, string(b))
		switch r.URL.Path {
		case "/404":
			w.WriteHeader(404)
			return
		case "/sibuk":
			if n <= failUntil.Load() {
				w.Header().Set("Retry-After", "3")
				w.WriteHeader(503)
				fmt.Fprint(w, "sibuk")
				return
			}
		}
		if n <= failUntil.Load() {
			w.WriteHeader(503)
			fmt.Fprint(w, "gagal")
			return
		}
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()

	setup := func(fail int64, max int) (*RetryTransport, *trackRT, *sleeper) {
		hits.Store(0)
		failUntil.Store(fail)
		tr := &trackRT{base: srv.Client().Transport}
		s := &sleeper{}
		rt := &RetryTransport{
			Base:        tr,
			MaxAttempts: max,
			Backoff:     func(n int) time.Duration { return time.Duration(n+1) * time.Millisecond },
			Sleep:       s.Sleep,
		}
		return rt, tr, s
	}
	read := func(resp *http.Response) string {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return string(b)
	}

	t.Run("GET di-retry sampai sukses", func(t *testing.T) {
		rt, tr, s := setup(2, 5)
		req, _ := http.NewRequest("GET", srv.URL+"/", nil)
		resp, err := rt.RoundTrip(req)
		if err != nil || resp == nil {
			t.Fatalf("RoundTrip = (%v, %v)", resp, err)
		}
		if resp.StatusCode != 200 || read(resp) != "ok" {
			t.Errorf("status %d, mau 200 ok", resp.StatusCode)
		}
		if hits.Load() != 3 {
			t.Errorf("server menerima %d request, mau 3", hits.Load())
		}
		if got, want := s.got(), []time.Duration{time.Millisecond, 2 * time.Millisecond}; !reflect.DeepEqual(got, want) {
			t.Errorf("jeda = %v, mau %v", got, want)
		}
		if tr.closed.Load() != tr.opened.Load() {
			t.Errorf("body response dibuka %d, ditutup %d: body yang dibuang harus ditutup (connection leak!)", tr.opened.Load(), tr.closed.Load())
		}
	})

	t.Run("percobaan habis: kembalikan response terakhir", func(t *testing.T) {
		rt, tr, _ := setup(100, 3)
		req, _ := http.NewRequest("GET", srv.URL+"/", nil)
		resp, err := rt.RoundTrip(req)
		if err != nil || resp == nil {
			t.Fatalf("RoundTrip = (%v, %v)", resp, err)
		}
		if resp.StatusCode != 503 || read(resp) != "gagal" {
			t.Errorf("response terakhir harus 503 dengan body utuh")
		}
		if hits.Load() != 3 {
			t.Errorf("server menerima %d request, mau 3", hits.Load())
		}
		if tr.closed.Load() != 3 {
			t.Errorf("body ditutup %d kali, mau 3 (2 oleh transport + 1 oleh test)", tr.closed.Load())
		}
	})

	t.Run("4xx tidak di-retry", func(t *testing.T) {
		rt, _, _ := setup(0, 5)
		req, _ := http.NewRequest("GET", srv.URL+"/404", nil)
		resp, err := rt.RoundTrip(req)
		if err != nil || resp == nil || resp.StatusCode != 404 {
			t.Fatalf("RoundTrip = (%v, %v), mau 404", resp, err)
		}
		read(resp)
		if hits.Load() != 1 {
			t.Errorf("server menerima %d request, mau 1", hits.Load())
		}
	})

	t.Run("POST tanpa Idempotency-Key tidak di-retry", func(t *testing.T) {
		rt, _, _ := setup(2, 5)
		req, _ := http.NewRequest("POST", srv.URL+"/", strings.NewReader("bayar 100"))
		resp, err := rt.RoundTrip(req)
		if err != nil || resp == nil {
			t.Fatalf("RoundTrip = (%v, %v)", resp, err)
		}
		read(resp)
		if hits.Load() != 1 || resp.StatusCode != 503 {
			t.Errorf("POST: %d request, status %d; mau 1 request dan 503 diteruskan apa adanya", hits.Load(), resp.StatusCode)
		}
	})

	t.Run("POST dengan Idempotency-Key di-retry dengan body yang sama", func(t *testing.T) {
		rt, _, _ := setup(2, 5)
		bodies.Clear()
		req, _ := http.NewRequest("POST", srv.URL+"/", strings.NewReader("bayar 100"))
		req.Header.Set("Idempotency-Key", "abc-123")
		resp, err := rt.RoundTrip(req)
		if err != nil || resp == nil {
			t.Fatalf("RoundTrip = (%v, %v)", resp, err)
		}
		if resp.StatusCode != 200 || read(resp) != "ok" {
			t.Errorf("status %d, mau 200", resp.StatusCode)
		}
		for i := int64(1); i <= 3; i++ {
			if b, _ := bodies.Load(i); b != "bayar 100" {
				t.Errorf("percobaan %d mengirim body %q, mau \"bayar 100\" (pakai GetBody)", i, b)
			}
		}
	})

	t.Run("body tanpa GetBody hanya dikirim sekali", func(t *testing.T) {
		rt, _, _ := setup(2, 5)
		req, _ := http.NewRequest("PUT", srv.URL+"/", io.NopCloser(strings.NewReader("data")))
		req.GetBody = nil
		resp, err := rt.RoundTrip(req)
		if err != nil || resp == nil {
			t.Fatalf("RoundTrip = (%v, %v)", resp, err)
		}
		read(resp)
		if hits.Load() != 1 {
			t.Errorf("server menerima %d request, mau 1 (body tidak bisa diputar ulang)", hits.Load())
		}
	})

	t.Run("Retry-After dari server dipakai", func(t *testing.T) {
		rt, _, s := setup(1, 3)
		req, _ := http.NewRequest("GET", srv.URL+"/sibuk", nil)
		resp, err := rt.RoundTrip(req)
		if err != nil || resp == nil {
			t.Fatalf("RoundTrip = (%v, %v)", resp, err)
		}
		read(resp)
		if got, want := s.got(), []time.Duration{3 * time.Second}; !reflect.DeepEqual(got, want) {
			t.Errorf("jeda = %v, mau %v (dari Retry-After: 3)", got, want)
		}
	})

	t.Run("error jaringan di-retry", func(t *testing.T) {
		rt, tr, _ := setup(0, 4)
		tr.failFirst = 2
		req, _ := http.NewRequest("GET", srv.URL+"/", nil)
		resp, err := rt.RoundTrip(req)
		if err != nil || resp == nil {
			t.Fatalf("RoundTrip = (%v, %v), mau sukses setelah 2 error jaringan", resp, err)
		}
		read(resp)
		if tr.calls.Load() != 3 {
			t.Errorf("Base dipanggil %d kali, mau 3", tr.calls.Load())
		}
	})

	t.Run("ctx selesai saat menunggu", func(t *testing.T) {
		rt, tr, _ := setup(100, 5)
		rt.Sleep = nil // pakai sleep sungguhan
		rt.Backoff = func(int) time.Duration { return time.Hour }
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/", nil)
		var resp *http.Response
		var err error
		selesaiDalam(t, 3*time.Second, func() { resp, err = rt.RoundTrip(req) })
		if resp != nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("RoundTrip = (%v, %v), mau (nil, DeadlineExceeded)", resp, err)
		}
		if tr.closed.Load() != tr.opened.Load() {
			t.Errorf("body dibuka %d, ditutup %d", tr.opened.Load(), tr.closed.Load())
		}
	})
}

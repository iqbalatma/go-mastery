package breakerlab

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	errDown     = errors.New("dependency mati")
	errNotFound = errors.New("tidak ditemukan")
)

var t0 = time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)

// fakeClock adalah jam palsu yang aman dipakai dari banyak goroutine.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *fakeClock) Set(d time.Duration) {
	c.mu.Lock()
	c.now = t0.Add(d)
	c.mu.Unlock()
}

// tunggu menunggu sinyal dari ch atau gagal setelah batas waktu (tidak pernah hang).
func tunggu(t *testing.T, ch <-chan struct{}, apa string) bool {
	t.Helper()
	select {
	case <-ch:
		return true
	case <-time.After(2 * time.Second):
		t.Errorf("timeout menunggu: %s", apa)
		return false
	}
}

// probe menjalankan b.Do di goroutine dengan fn yang menunggu release.
// started ditutup saat fn mulai; hasil Do dikirim ke done.
func probe(b *Breaker, release <-chan error) (started chan struct{}, done chan error) {
	started, done = make(chan struct{}), make(chan error, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- fmt.Errorf("panic: %v", p)
			}
		}()
		done <- b.Do(func() error {
			close(started)
			return <-release
		})
	}()
	return started, done
}

func TestPemanasan01FailureCounter(t *testing.T) {
	c := &FailureCounter{Threshold: 3}
	seq := []bool{false, false, true, false, false, false, false, true, false}
	want := []bool{false, false, false, false, false, true, true, false, false}
	for i, s := range seq {
		if got := c.Record(s); got != want[i] {
			t.Errorf("langkah %d Record(%v) = %v, mau %v", i, s, got, want[i])
		}
	}
}

func TestPemanasan02CountsAsFailure(t *testing.T) {
	cases := []struct {
		status int
		err    error
		want   bool
	}{
		{200, nil, false},
		{404, nil, false},
		{400, nil, false},
		{429, nil, false},
		{500, nil, true},
		{503, nil, true},
		{0, errDown, true},
		{0, context.DeadlineExceeded, true},
		{0, fmt.Errorf("get: %w", context.Canceled), false},
	}
	for _, c := range cases {
		if got := CountsAsFailure(c.status, c.err); got != c.want {
			t.Errorf("CountsAsFailure(%d, %v) = %v, mau %v", c.status, c.err, got, c.want)
		}
	}
}

func TestSoal01BreakerOpen(t *testing.T) {
	clk := &fakeClock{now: t0}
	b := NewBreaker(Settings{FailureThreshold: 3, OpenTimeout: 10 * time.Second, Now: clk.Now})
	if b == nil {
		t.Fatal("NewBreaker mengembalikan nil")
	}
	calls := 0
	fail := func() error { calls++; return errDown }
	ok := func() error { calls++; return nil }

	for _, f := range []func() error{fail, fail, ok, fail, fail} {
		b.Do(f)
	}
	if b.State() != Closed {
		t.Fatalf("2 gagal, sukses, 2 gagal: state %v, mau closed (sukses me-reset hitungan)", b.State())
	}
	if err := b.Do(fail); err != errDown {
		t.Errorf("Do mengembalikan %v, mau error dari fn apa adanya", err)
	}
	if b.State() != Open {
		t.Fatalf("3 gagal berturut-turut: state %v, mau open", b.State())
	}
	before := calls
	for range 5 {
		if err := b.Do(ok); !errors.Is(err, ErrOpen) {
			t.Errorf("saat open, Do = %v, mau ErrOpen", err)
		}
	}
	if calls != before {
		t.Errorf("saat open, fn tetap dipanggil %d kali; harus fail-fast tanpa memanggil dependency", calls-before)
	}

	t.Run("error yang tidak dihitung", func(t *testing.T) {
		b := NewBreaker(Settings{
			FailureThreshold: 2,
			OpenTimeout:      time.Second,
			IsFailure:        func(err error) bool { return err != nil && !errors.Is(err, errNotFound) },
			Now:              clk.Now,
		})
		for range 10 {
			if err := b.Do(func() error { return errNotFound }); err != errNotFound {
				t.Fatalf("Do = %v, mau errNotFound dikembalikan apa adanya", err)
			}
		}
		if b.State() != Closed {
			t.Errorf("10× errNotFound: state %v, mau closed (4xx bukan kegagalan dependency)", b.State())
		}
		b.Do(func() error { return errDown })
		b.Do(func() error { return errNotFound }) // dianggap sukses → reset
		b.Do(func() error { return errDown })
		if b.State() != Closed {
			t.Errorf("error tak dihitung harus me-reset hitungan berturut-turut")
		}
	})

	t.Run("default threshold 5", func(t *testing.T) {
		b := NewBreaker(Settings{OpenTimeout: time.Second, Now: clk.Now})
		for range 4 {
			b.Do(fail)
		}
		if b.State() != Closed {
			t.Fatalf("4 gagal dengan threshold default: state %v, mau closed", b.State())
		}
		b.Do(fail)
		if b.State() != Open {
			t.Errorf("5 gagal dengan threshold default: state %v, mau open", b.State())
		}
	})
}

func TestSoal02BreakerHalfOpen(t *testing.T) {
	clk := &fakeClock{now: t0}
	newB := func(t *testing.T, max int) *Breaker {
		t.Helper()
		clk.Set(0)
		b := NewBreaker(Settings{FailureThreshold: 1, OpenTimeout: 10 * time.Second, HalfOpenMax: max, Now: clk.Now})
		if b == nil {
			t.Fatal("NewBreaker mengembalikan nil")
		}
		b.Do(func() error { return errDown }) // buka di t0
		return b
	}
	ok := func() error { return nil }
	fail := func() error { return errDown }

	t.Run("timeout lalu tutup setelah HalfOpenMax sukses", func(t *testing.T) {
		b := newB(t, 2)
		clk.Set(9999 * time.Millisecond)
		if b.State() != Open {
			t.Fatalf("t0+9.999s: state %v, mau open", b.State())
		}
		clk.Set(10 * time.Second)
		if b.State() != HalfOpen {
			t.Fatalf("t0+10s: state %v, mau half-open", b.State())
		}
		if err := b.Do(ok); err != nil {
			t.Fatalf("probe 1: %v", err)
		}
		if b.State() != HalfOpen {
			t.Errorf("1 dari 2 probe sukses: state %v, mau tetap half-open", b.State())
		}
		b.Do(ok)
		if b.State() != Closed {
			t.Errorf("2 probe sukses: state %v, mau closed", b.State())
		}
	})

	t.Run("probe gagal membuka lagi dengan timer baru", func(t *testing.T) {
		b := newB(t, 1)
		clk.Set(10 * time.Second)
		if err := b.Do(fail); err != errDown {
			t.Errorf("probe gagal: Do = %v, mau errDown", err)
		}
		if b.State() != Open {
			t.Fatalf("probe gagal: state %v, mau open", b.State())
		}
		clk.Set(15 * time.Second)
		if err := b.Do(ok); !errors.Is(err, ErrOpen) {
			t.Errorf("t0+15s: Do = %v, mau ErrOpen (timer dihitung ulang dari t0+10s)", err)
		}
		clk.Set(20 * time.Second)
		if b.State() != HalfOpen {
			t.Errorf("t0+20s: state %v, mau half-open", b.State())
		}
	})

	t.Run("kuota probe bersamaan", func(t *testing.T) {
		b := newB(t, 1)
		clk.Set(10 * time.Second)
		release := make(chan error)
		started, done := probe(b, release)
		if !tunggu(t, started, "probe pertama mulai") {
			return
		}
		called := false
		if err := b.Do(func() error { called = true; return nil }); !errors.Is(err, ErrTooManyProbes) {
			t.Errorf("probe kedua saat kuota penuh: %v, mau ErrTooManyProbes", err)
		}
		if called {
			t.Error("probe kedua tidak boleh menjalankan fn")
		}
		release <- nil
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("probe pertama: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("probe pertama tidak selesai")
		}
		if b.State() != Closed {
			t.Errorf("probe sukses: state %v, mau closed", b.State())
		}
	})

	t.Run("hasil generasi lama diabaikan", func(t *testing.T) {
		b := newB(t, 2)
		clk.Set(10 * time.Second)
		relA, relB := make(chan error), make(chan error)
		startA, doneA := probe(b, relA)
		startB, doneB := probe(b, relB)
		if !tunggu(t, startA, "probe A mulai") || !tunggu(t, startB, "probe B mulai") {
			return
		}
		relA <- errDown // A gagal → open lagi
		<-doneA
		if b.State() != Open {
			t.Fatalf("probe A gagal: state %v, mau open", b.State())
		}
		relB <- nil // B sukses, tapi dimulai di generasi half-open yang sudah lewat
		<-doneB
		if b.State() != Open {
			t.Errorf("sukses dari generasi lama mengubah state menjadi %v; harus diabaikan", b.State())
		}
	})

	t.Run("konkuren", func(t *testing.T) {
		b := NewBreaker(Settings{FailureThreshold: 3, OpenTimeout: time.Second, HalfOpenMax: 2, Now: clk.Now})
		var wg sync.WaitGroup
		for i := range 50 {
			wg.Go(func() {
				for j := range 50 {
					if (i+j)%3 == 0 {
						b.Do(fail)
					} else {
						b.Do(ok)
					}
					_ = b.State()
				}
			})
		}
		wg.Wait()
	})
}

func TestSoal03RollingWindow(t *testing.T) {
	w := NewRollingWindow(10*time.Second, 10)
	if w == nil {
		t.Fatal("NewRollingWindow mengembalikan nil")
	}
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	for _, s := range []bool{true, true, true, false, false} {
		w.Record(at(0), s)
	}
	cek := func(d time.Duration, wantTotal, wantFail int) {
		t.Helper()
		if total, fail := w.Counts(at(d)); total != wantTotal || fail != wantFail {
			t.Errorf("Counts(t0+%v) = (%d, %d), mau (%d, %d)", d, total, fail, wantTotal, wantFail)
		}
	}
	cek(0, 5, 2)
	w.Record(at(5*time.Second), false)
	cek(5*time.Second, 6, 3)
	cek(9999*time.Millisecond, 6, 3)
	cek(10*time.Second, 1, 1) // bucket t0 keluar jendela
	cek(15*time.Second, 0, 0)

	if !w.ShouldTrip(at(9*time.Second), 5, 0.5) {
		t.Error("6 request, 3 gagal (50%) dengan min 5 & ratio 0.5: harus trip")
	}
	if w.ShouldTrip(at(9*time.Second), 7, 0.5) {
		t.Error("6 request < minRequests 7: tidak boleh trip")
	}
	if w.ShouldTrip(at(9*time.Second), 5, 0.6) {
		t.Error("50% < 60%: tidak boleh trip")
	}
	if w.ShouldTrip(at(time.Hour), 0, 0.5) {
		t.Error("jendela kosong tidak boleh trip")
	}

	t.Run("bucket dipakai ulang setelah berputar", func(t *testing.T) {
		w := NewRollingWindow(time.Second, 4) // bucket 250ms
		w.Record(at(0), false)
		w.Record(at(time.Second), true) // slot yang sama dengan t0, satu putaran kemudian
		if total, fail := w.Counts(at(time.Second)); total != 1 || fail != 0 {
			t.Errorf("Counts = (%d, %d), mau (1, 0): isi bucket lama harus dibuang saat dipakai ulang", total, fail)
		}
	})

	t.Run("konkuren", func(t *testing.T) {
		w := NewRollingWindow(time.Second, 10)
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Go(func() {
				for j := range 100 {
					w.Record(at(time.Duration(j)*time.Millisecond), i%2 == 0)
					w.Counts(at(time.Duration(j) * time.Millisecond))
				}
			})
		}
		wg.Wait()
		if total, _ := w.Counts(at(99 * time.Millisecond)); total != 2000 {
			t.Errorf("total = %d, mau 2000", total)
		}
	})
}

func TestSoal04Bulkhead(t *testing.T) {
	b := NewBulkhead(2)
	if b == nil {
		t.Fatal("NewBulkhead mengembalikan nil")
	}
	release := make(chan struct{})
	var started sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		started.Add(1)
		go func() {
			results <- b.TryDo(func() error { started.Done(); <-release; return nil })
		}()
	}
	ch := make(chan struct{})
	go func() { started.Wait(); close(ch) }()
	if !tunggu(t, ch, "dua pekerjaan pertama mulai") {
		close(release)
		return
	}
	if b.InFlight() != 2 {
		t.Errorf("InFlight = %d, mau 2", b.InFlight())
	}
	called := false
	if err := b.TryDo(func() error { called = true; return nil }); !errors.Is(err, ErrBulkheadFull) || called {
		t.Errorf("TryDo saat penuh = %v (fn dipanggil: %v), mau ErrBulkheadFull tanpa memanggil fn", err, called)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	err := b.Do(ctx, func() error { called = true; return nil })
	cancel()
	if !errors.Is(err, ErrBulkheadFull) || !errors.Is(err, context.DeadlineExceeded) || called {
		t.Errorf("Do saat penuh sampai deadline = %v, mau membungkus ErrBulkheadFull dan DeadlineExceeded", err)
	}

	// Do yang menunggu harus mendapat slot begitu ada yang selesai.
	got := make(chan error, 1)
	go func() {
		got <- b.Do(context.Background(), func() error { return errNotFound })
	}()
	close(release)
	select {
	case err := <-got:
		if err != errNotFound {
			t.Errorf("Do = %v, mau error dari fn apa adanya", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Do tidak pernah mendapat slot setelah slot dilepas")
	}
	<-results
	<-results
	if b.InFlight() != 0 {
		t.Errorf("InFlight = %d setelah semua selesai, mau 0", b.InFlight())
	}

	t.Run("panic tetap melepas slot", func(t *testing.T) {
		b := NewBulkhead(1)
		func() {
			defer func() { recover() }()
			b.TryDo(func() error { panic("boom") })
		}()
		if b.InFlight() != 0 {
			t.Fatalf("InFlight = %d setelah fn panic; slot bocor", b.InFlight())
		}
		if err := b.TryDo(func() error { return nil }); err != nil {
			t.Errorf("TryDo setelah panic = %v, mau nil", err)
		}
	})
}

func TestSoal05Shed(t *testing.T) {
	release := make(chan struct{})
	var entered atomic.Int64
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered.Add(1)
		if r.URL.Path == "/panic" {
			panic(http.ErrAbortHandler)
		}
		if r.URL.Path == "/slow" {
			<-release
		}
		w.WriteHeader(200)
	})
	h := Shed(2, next)
	serve := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		func() {
			defer func() { recover() }()
			h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		}()
		return rec
	}

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { serve("/slow") })
	}
	deadline := time.Now().Add(2 * time.Second)
	for entered.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	rec := serve("/fast")
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("request ke-3 saat 2 sedang diproses: status %d, mau 503", rec.Code)
	}
	if rec.Header().Get("Retry-After") != "1" {
		t.Errorf("Retry-After = %q, mau \"1\"", rec.Header().Get("Retry-After"))
	}
	if entered.Load() != 2 {
		t.Errorf("next dipanggil %d kali, mau 2 (request yang di-shed tidak boleh masuk)", entered.Load())
	}
	close(release)
	wg.Wait()
	if rec := serve("/fast"); rec.Code != 200 {
		t.Errorf("setelah beban turun: status %d, mau 200", rec.Code)
	}
	// Panic di handler tidak boleh membuat slot bocor.
	for range 3 {
		serve("/panic")
	}
	if rec := serve("/fast"); rec.Code != 200 {
		t.Errorf("setelah 3 panic: status %d, mau 200 (slot harus dilepas walau next panic)", rec.Code)
	}
}

func TestSoal06Fallback(t *testing.T) {
	clk := &fakeClock{now: t0}
	f := &Fallback[string]{MaxAge: time.Minute, Now: clk.Now}

	if v, stale, err := f.Get(func() (string, error) { return "", errDown }); err != errDown || stale || v != "" {
		t.Errorf("gagal tanpa nilai lama = (%q, %v, %v), mau (\"\", false, errDown)", v, stale, err)
	}
	if v, stale, err := f.Get(func() (string, error) { return "kurs: 15000", nil }); err != nil || stale || v != "kurs: 15000" {
		t.Errorf("sukses = (%q, %v, %v)", v, stale, err)
	}
	clk.Set(30 * time.Second)
	if v, stale, err := f.Get(func() (string, error) { return "", ErrOpen }); err != nil || !stale || v != "kurs: 15000" {
		t.Errorf("gagal dengan nilai lama 30s = (%q, %v, %v), mau (\"kurs: 15000\", true, nil)", v, stale, err)
	}
	clk.Set(60 * time.Second)
	if _, stale, err := f.Get(func() (string, error) { return "", errDown }); err != nil || !stale {
		t.Errorf("nilai lama tepat 60s (= MaxAge) masih boleh dipakai: stale=%v err=%v", stale, err)
	}
	clk.Set(61 * time.Second)
	if v, stale, err := f.Get(func() (string, error) { return "", errDown }); err != errDown || stale || v != "" {
		t.Errorf("nilai lama 61s (> MaxAge) = (%q, %v, %v), mau (\"\", false, errDown)", v, stale, err)
	}

	t.Run("MaxAge 0 tanpa batas", func(t *testing.T) {
		f := &Fallback[int]{Now: clk.Now}
		clk.Set(0)
		f.Get(func() (int, error) { return 7, nil })
		clk.Set(1000 * time.Hour)
		if v, stale, err := f.Get(func() (int, error) { return 0, errDown }); v != 7 || !stale || err != nil {
			t.Errorf("= (%d, %v, %v), mau (7, true, nil)", v, stale, err)
		}
	})

	t.Run("konkuren", func(t *testing.T) {
		f := &Fallback[int]{}
		var wg sync.WaitGroup
		for i := range 50 {
			wg.Go(func() {
				f.Get(func() (int, error) {
					if i%2 == 0 {
						return 0, errDown
					}
					return i, nil
				})
			})
		}
		wg.Wait()
	})
}

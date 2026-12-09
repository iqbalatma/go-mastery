package ratelimitlab

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// t0 sengaja disejajarkan ke awal menit, supaya Truncate(time.Minute) mudah ditebak.
var t0 = time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)

func at(d time.Duration) time.Time { return t0.Add(d) }

// pola menjalankan Allow di serangkaian waktu dan mengembalikan string "1"/"0".
func pola(allow func(time.Time) bool, times ...time.Duration) string {
	b := make([]byte, len(times))
	for i, d := range times {
		if allow(at(d)) {
			b[i] = '1'
		} else {
			b[i] = '0'
		}
	}
	return string(b)
}

func TestPemanasan01FixedWindow(t *testing.T) {
	f := &FixedWindow{Limit: 3, Window: time.Minute}
	// 3 lolos, ke-4 ditolak, lalu jendela baru di 10:01:00.
	got := pola(f.Allow, 0, 10*time.Second, 20*time.Second, 59*time.Second, 60*time.Second, 61*time.Second)
	if got != "111011" {
		t.Errorf("pola = %s, mau 111011", got)
	}

	t.Run("masalah batas jendela", func(t *testing.T) {
		// 3 request di 10:00:59 dan 3 di 10:01:00: semua lolos (6 dalam 2 detik!).
		// Inilah kelemahan fixed window yang dibahas di materi.
		f := &FixedWindow{Limit: 3, Window: time.Minute}
		s := 59 * time.Second
		got := pola(f.Allow, s, s, s, 60*time.Second, 60*time.Second, 60*time.Second, 60*time.Second)
		if got != "1111110" {
			t.Errorf("pola = %s, mau 1111110", got)
		}
	})

	t.Run("lompat beberapa jendela", func(t *testing.T) {
		f := &FixedWindow{Limit: 1, Window: time.Second}
		got := pola(f.Allow, 0, 0, 5*time.Second, 5*time.Second+500*time.Millisecond, 6*time.Second)
		if got != "10101" {
			t.Errorf("pola = %s, mau 10101", got)
		}
	})
}

func TestPemanasan02HitungLolos(t *testing.T) {
	cases := []struct {
		nama  string
		r     rate.Limit
		burst int
		times []time.Duration
		want  int
	}{
		{"burst habis di waktu yang sama", 1, 3, []time.Duration{0, 0, 0, 0, 0}, 3},
		{"1 token per detik", 1, 1, []time.Duration{0, 500 * time.Millisecond, time.Second, 1500 * time.Millisecond, 2 * time.Second}, 3},
		{"rate 10/detik", 10, 1, []time.Duration{0, 50 * time.Millisecond, 100 * time.Millisecond, 150 * time.Millisecond, 200 * time.Millisecond}, 3},
		{"burst 0 selalu menolak", 100, 0, []time.Duration{0, time.Second}, 0},
		{"rate.Inf selalu lolos", rate.Inf, 0, []time.Duration{0, 0, 0}, 3},
	}
	for _, c := range cases {
		ts := make([]time.Time, len(c.times))
		for i, d := range c.times {
			ts[i] = at(d)
		}
		if got := HitungLolos(c.r, c.burst, ts); got != c.want {
			t.Errorf("%s: HitungLolos = %d, mau %d", c.nama, got, c.want)
		}
	}
}

func TestSoal01TokenBucket(t *testing.T) {
	b := NewTokenBucket(2, 3, t0) // 2 token/detik, burst 3
	if b == nil {
		t.Fatal("NewTokenBucket mengembalikan nil")
	}
	// Burst 3 di awal, lalu habis.
	if got := pola(b.Allow, 0, 0, 0, 0); got != "1110" {
		t.Errorf("awal: pola = %s, mau 1110", got)
	}
	// 250ms kemudian baru ada 0.5 token: tolak. 500ms: 1 token.
	if got := pola(b.Allow, 250*time.Millisecond, 500*time.Millisecond, 500*time.Millisecond); got != "010" {
		t.Errorf("refill: pola = %s, mau 010", got)
	}
	// Diam 1 jam: token tidak boleh melebihi burst.
	h := time.Hour
	if got := pola(b.Allow, h, h, h, h); got != "1110" {
		t.Errorf("setelah diam lama: pola = %s, mau 1110 (token dibatasi burst)", got)
	}

	t.Run("waktu mundur tidak menambah token", func(t *testing.T) {
		b := NewTokenBucket(1, 1, at(10*time.Second))
		if !b.Allow(at(10 * time.Second)) {
			t.Fatal("request pertama harus lolos")
		}
		if b.Allow(at(5 * time.Second)) {
			t.Error("waktu mundur: tidak boleh ada token baru")
		}
		// Waktu mundur tidak boleh membuat bucket "berhutang" atau me-reset waktu terakhir.
		if !b.Allow(at(11 * time.Second)) {
			t.Error("1 detik setelah 10s harus ada 1 token lagi")
		}
	})

	t.Run("rate pecahan", func(t *testing.T) {
		b := NewTokenBucket(0.5, 1, t0) // 1 token per 2 detik
		if got := pola(b.Allow, 0, time.Second, 2*time.Second, 3*time.Second, 4*time.Second); got != "10101" {
			t.Errorf("pola = %s, mau 10101", got)
		}
	})

	t.Run("konkuren", func(t *testing.T) {
		b := NewTokenBucket(1, 100, t0)
		var lolos atomic.Int64
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() {
				for range 10 {
					if b.Allow(t0) {
						lolos.Add(1)
					}
				}
			})
		}
		wg.Wait()
		if lolos.Load() != 100 {
			t.Errorf("200 request bersamaan dengan burst 100: lolos %d, mau tepat 100", lolos.Load())
		}
	})
}

func TestSoal02SlidingLog(t *testing.T) {
	s := NewSlidingLog(2, 10*time.Second)
	if s == nil {
		t.Fatal("NewSlidingLog mengembalikan nil")
	}
	ms := time.Millisecond
	got := pola(s.Allow,
		0,                     // 1: lolos
		1*time.Second,         // 2: lolos
		5*time.Second,         // ditolak (2 dalam jendela)
		10*time.Second,        // t=0 keluar jendela (0 <= 10-10): lolos
		10*time.Second+500*ms, // jendela (0.5s, 10.5s]: 1s & 10s → penuh
		11*time.Second,        // 1s keluar: lolos
	)
	if got != "110101" {
		t.Errorf("pola = %s, mau 110101", got)
	}
	if s.Len() != 2 {
		t.Errorf("Len = %d, mau 2 (yang ditolak tidak dicatat)", s.Len())
	}

	t.Run("tidak ada lonjakan di batas jendela", func(t *testing.T) {
		s := NewSlidingLog(3, time.Minute)
		// Bandingkan dengan FixedWindow: 3 di 59s dan 3 di 60s semuanya lolos di sana.
		got := pola(s.Allow, 59*time.Second, 59*time.Second, 59*time.Second, 60*time.Second, 90*time.Second, 118*time.Second, 119*time.Second)
		if got != "1110001" {
			t.Errorf("pola = %s, mau 1110001", got)
		}
	})

	t.Run("memori dibatasi", func(t *testing.T) {
		s := NewSlidingLog(5, time.Second)
		for i := range 10_000 {
			s.Allow(at(time.Duration(i) * 10 * time.Millisecond))
		}
		if s.Len() > 5 {
			t.Errorf("Len = %d setelah 10.000 request; timestamp lama harus dibuang", s.Len())
		}
	})
}

func TestSoal03SlidingCounter(t *testing.T) {
	s := NewSlidingCounter(10, time.Minute)
	if s == nil {
		t.Fatal("NewSlidingCounter mengembalikan nil")
	}
	count := func(d time.Duration, n int) int {
		ok := 0
		for range n {
			if s.Allow(at(d)) {
				ok++
			}
		}
		return ok
	}
	// Jendela 10:00: 10 lolos dari 12.
	if got := count(time.Second, 12); got != 10 {
		t.Errorf("jendela pertama: lolos %d, mau 10", got)
	}
	// 10:01:30 → bobot prev = 0.5 → estimasi awal 5 → 5 lolos.
	if got := count(90*time.Second, 8); got != 5 {
		t.Errorf("10:01:30: lolos %d, mau 5 (estimasi = 10*0.5 + curr)", got)
	}
	// 10:01:45 → bobot 0.25 → 2.5 + 5 = 7.5 → 2 lagi (8.5, 9.5), yang ke-3 jadi 10.5.
	if got := count(105*time.Second, 5); got != 2 {
		t.Errorf("10:01:45: lolos %d, mau 2", got)
	}
	// 10:02:00 → prev = 7, bobot 1 → 7 + 1 ... → 3 lolos.
	if got := count(120*time.Second, 5); got != 3 {
		t.Errorf("10:02:00: lolos %d, mau 3", got)
	}
	// Lompat ke 10:05:00: jendela 10:04 kosong → prev = 0 → 10 lolos.
	if got := count(300*time.Second, 11); got != 10 {
		t.Errorf("10:05:00 (setelah jendela kosong): lolos %d, mau 10", got)
	}
}

func TestSoal04KeyedLimiter(t *testing.T) {
	k := NewKeyedLimiter(1, 2, time.Minute) // 1/detik, burst 2
	if k == nil {
		t.Fatal("NewKeyedLimiter mengembalikan nil")
	}
	if k.Burst() != 2 {
		t.Errorf("Burst = %d, mau 2", k.Burst())
	}

	d := k.Allow("a", t0)
	if !d.Allowed || d.Remaining != 1 || d.RetryAfter != 0 {
		t.Errorf("a#1 = %+v, mau {Allowed:true Remaining:1 RetryAfter:0}", d)
	}
	d = k.Allow("a", t0)
	if !d.Allowed || d.Remaining != 0 {
		t.Errorf("a#2 = %+v, mau {Allowed:true Remaining:0}", d)
	}
	d = k.Allow("a", at(250*time.Millisecond))
	if d.Allowed || d.Remaining != 0 {
		t.Errorf("a#3 = %+v, mau ditolak dengan Remaining 0", d)
	}
	if diff := d.RetryAfter - 750*time.Millisecond; diff < -time.Millisecond || diff > time.Millisecond {
		t.Errorf("a#3 RetryAfter = %v, mau ~750ms (0.25 token sudah terisi)", d.RetryAfter)
	}
	// Key lain punya bucket sendiri.
	if d := k.Allow("b", at(250*time.Millisecond)); !d.Allowed {
		t.Errorf("key b harus punya bucket sendiri: %+v", d)
	}
	// Penolakan tidak boleh "memakan" token: 1 detik setelah t0 harus ada 1 token.
	if d := k.Allow("a", at(time.Second)); !d.Allowed {
		t.Errorf("a pada t0+1s = %+v, mau lolos (request yang ditolak tidak boleh menghabiskan token)", d)
	}
	if k.Len() != 2 {
		t.Errorf("Len = %d, mau 2", k.Len())
	}

	t.Run("Cleanup", func(t *testing.T) {
		k := NewKeyedLimiter(1, 1, time.Minute)
		k.Allow("lama", t0)
		k.Allow("baru", t0)
		k.Allow("baru", at(50*time.Second))
		if n := k.Cleanup(at(60 * time.Second)); n != 0 {
			t.Errorf("Cleanup(+60s) menghapus %d, mau 0 (tepat idleTTL belum lewat)", n)
		}
		if n := k.Cleanup(at(90 * time.Second)); n != 1 {
			t.Errorf("Cleanup(+90s) menghapus %d, mau 1", n)
		}
		if k.Len() != 1 {
			t.Errorf("Len = %d setelah Cleanup, mau 1", k.Len())
		}
		// Key yang dihapus mulai lagi dengan bucket penuh.
		if d := k.Allow("lama", at(90*time.Second)); !d.Allowed {
			t.Errorf("key yang sudah dibersihkan harus mulai dari bucket penuh: %+v", d)
		}
	})

	t.Run("konkuren", func(t *testing.T) {
		k := NewKeyedLimiter(1, 5, time.Minute)
		var lolos atomic.Int64
		var wg sync.WaitGroup
		for i := range 40 {
			wg.Go(func() {
				key := []string{"x", "y", "z", "w"}[i%4]
				if k.Allow(key, t0).Allowed {
					lolos.Add(1)
				}
				k.Cleanup(t0)
				_ = k.Len()
			})
		}
		wg.Wait()
		if lolos.Load() != 20 {
			t.Errorf("4 key × burst 5 = 20 lolos, dapat %d", lolos.Load())
		}
	})
}

func TestSoal05Middleware(t *testing.T) {
	var mu sync.Mutex
	clock := t0
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	setClock := func(d time.Duration) { mu.Lock(); clock = at(d); mu.Unlock() }

	var called atomic.Int64
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Add(1)
		w.WriteHeader(http.StatusOK)
	})
	kl := NewKeyedLimiter(0.5, 2, time.Minute) // 1 token per 2 detik, burst 2
	h := Middleware(kl, now, next)
	if h == nil {
		t.Fatal("Middleware mengembalikan nil")
	}

	do := func(remote, apiKey string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = remote
		if apiKey != "" {
			req.Header.Set("X-API-Key", apiKey)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	r1 := do("10.0.0.1:1111", "")
	r2 := do("10.0.0.1:2222", "") // port beda, IP sama → key sama
	r3 := do("10.0.0.1:3333", "")
	if r1.Code != 200 || r2.Code != 200 {
		t.Fatalf("dua request pertama harus 200, dapat %d %d", r1.Code, r2.Code)
	}
	if got := r1.Header().Get("RateLimit-Limit"); got != "2" {
		t.Errorf("RateLimit-Limit = %q, mau \"2\"", got)
	}
	if got := r1.Header().Get("RateLimit-Remaining"); got != "1" {
		t.Errorf("RateLimit-Remaining request 1 = %q, mau \"1\"", got)
	}
	if got := r2.Header().Get("RateLimit-Remaining"); got != "0" {
		t.Errorf("RateLimit-Remaining request 2 = %q, mau \"0\"", got)
	}
	if r3.Code != http.StatusTooManyRequests {
		t.Fatalf("request ke-3 dari IP sama: status %d, mau 429", r3.Code)
	}
	if got := r3.Header().Get("Retry-After"); got != "2" {
		t.Errorf("Retry-After = %q, mau \"2\"", got)
	}
	if got := r3.Header().Get("RateLimit-Remaining"); got != "0" {
		t.Errorf("RateLimit-Remaining pada 429 = %q, mau \"0\"", got)
	}
	if called.Load() != 2 {
		t.Errorf("next dipanggil %d kali, mau 2 (tidak boleh dipanggil saat 429)", called.Load())
	}

	// Retry-After dibulatkan ke atas: 0.5s kemudian, butuh 1.5s → "2".
	setClock(500 * time.Millisecond)
	if r := do("10.0.0.1:1", ""); r.Code != 429 || r.Header().Get("Retry-After") != "2" {
		t.Errorf("t0+0.5s: status %d Retry-After %q, mau 429 \"2\"", r.Code, r.Header().Get("Retry-After"))
	}
	setClock(1900 * time.Millisecond) // butuh 0.1s → dibulatkan ke 1
	if r := do("10.0.0.1:1", ""); r.Code != 429 || r.Header().Get("Retry-After") != "1" {
		t.Errorf("t0+1.9s: status %d Retry-After %q, mau 429 \"1\"", r.Code, r.Header().Get("Retry-After"))
	}

	// IP lain dan API key punya kuota sendiri.
	if r := do("10.0.0.2:1", ""); r.Code != 200 {
		t.Errorf("IP lain: status %d, mau 200", r.Code)
	}
	if r := do("10.0.0.1:1", "kunci-rahasia"); r.Code != 200 {
		t.Errorf("X-API-Key: status %d, mau 200 (key = API key, bukan IP)", r.Code)
	}
	if r := do("bukan-hostport", ""); r.Code != 200 {
		t.Errorf("RemoteAddr tanpa port: status %d, mau 200", r.Code)
	}

	setClock(2 * time.Second)
	if r := do("10.0.0.1:1", ""); r.Code != 200 {
		t.Errorf("t0+2s: status %d, mau 200 (token sudah terisi)", r.Code)
	}
}

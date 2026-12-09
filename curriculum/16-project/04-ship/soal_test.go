package linkshiplab

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ===== helper =====

func buildInfo(mainVersion string, settings ...string) *debug.BuildInfo {
	bi := &debug.BuildInfo{GoVersion: "go1.26.0"}
	bi.Main.Path = "example.com/linkpendek"
	bi.Main.Version = mainVersion
	for i := 0; i+1 < len(settings); i += 2 {
		bi.Settings = append(bi.Settings, debug.BuildSetting{Key: settings[i], Value: settings[i+1]})
	}
	return bi
}

type fakePinger struct {
	err         error
	calls       atomic.Int32
	hadDeadline atomic.Bool
}

func (p *fakePinger) PingContext(ctx context.Context) error {
	p.calls.Add(1)
	if d, ok := ctx.Deadline(); ok && time.Until(d) <= 2*time.Second {
		p.hadDeadline.Store(true)
	}
	return p.err
}

func statusOf(t *testing.T, h http.HandlerFunc, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("handler %s panic: %v", path, r)
			}
		}()
		h(rec, httptest.NewRequest(http.MethodGet, path, nil))
	}()
	var body struct {
		Status string `json:"status"`
	}
	json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body.Status
}

var client = &http.Client{Timeout: 3 * time.Second}

func get(addr, path string) (int, string, error) {
	resp, err := client.Get("http://" + addr + path)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), nil
}

// slowApp adalah handler aplikasi palsu: /slow menunggu sampai release ditutup.
type slowApp struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	done    atomic.Bool
}

func newSlowApp() *slowApp {
	return &slowApp{started: make(chan struct{}), release: make(chan struct{})}
}

func (a *slowApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/slow":
		a.once.Do(func() { close(a.started) })
		<-a.release
		io.WriteString(w, "selesai")
		a.done.Store(true)
	case "/hello":
		io.WriteString(w, "halo")
	default:
		http.NotFound(w, r)
	}
}

type runResult struct{ err error }

// startRun menjalankan Run di goroutine dan menunggu alamat listen.
func startRun(t *testing.T, ctx context.Context, cfg Config, deps Deps) (string, <-chan runResult) {
	t.Helper()
	addrCh := make(chan string, 1)
	done := make(chan runResult, 1)
	go func() {
		var err error
		defer func() {
			if r := recover(); r != nil {
				err = errors.New("Run panic")
			}
			done <- runResult{err}
		}()
		err = Run(ctx, cfg, deps, func(a string) { addrCh <- a })
	}()
	select {
	case a := <-addrCh:
		return a, done
	case r := <-done:
		t.Fatalf("Run kembali sebelum memanggil onListen (err=%v)", r.err)
	case <-time.After(2 * time.Second):
		t.Fatal("onListen tidak dipanggil dalam 2 detik")
	}
	return "", nil
}

func waitRun(t *testing.T, done <-chan runResult, within time.Duration) error {
	t.Helper()
	select {
	case r := <-done:
		return r.err
	case <-time.After(within):
		t.Fatalf("Run tidak kembali dalam %v", within)
	}
	return nil
}

func baseCfg() Config {
	return Config{Addr: "127.0.0.1:0", ShutdownTimeout: 2 * time.Second}
}

// ===== Pemanasan 1 =====

func TestPemanasan01BuildVersion(t *testing.T) {
	rev := "f570872188ca66a1403a150aca471645b5568c5e"
	cases := []struct {
		name    string
		version string
		bi      *debug.BuildInfo
		ok      bool
		want    Info
		str     string
	}{
		{
			"ldflags menang", "v1.4.0",
			buildInfo("v0.0.0-20261209120954-f570872188ca", "vcs.revision", rev, "vcs.modified", "false"), true,
			Info{Version: "v1.4.0", Commit: "f570872188ca", Dirty: false, GoVersion: "go1.26.0"},
			"v1.4.0 (f570872188ca, go1.26.0)",
		},
		{
			"fallback ke Main.Version + dirty", "",
			buildInfo("v0.0.0-20261209120954-f570872188ca+dirty", "vcs.revision", rev, "vcs.modified", "true"), true,
			Info{Version: "v0.0.0-20261209120954-f570872188ca+dirty", Commit: "f570872188ca", Dirty: true, GoVersion: "go1.26.0"},
			"v0.0.0-20261209120954-f570872188ca+dirty (f570872188ca-dirty, go1.26.0)",
		},
		{
			"go run: (devel) tanpa vcs", "",
			buildInfo("(devel)"), true,
			Info{Version: "dev", Commit: "unknown", GoVersion: "go1.26.0"},
			"dev (unknown, go1.26.0)",
		},
		{
			"revision pendek tidak panic", "v2",
			buildInfo("", "vcs.revision", "abc"), true,
			Info{Version: "v2", Commit: "abc", GoVersion: "go1.26.0"},
			"v2 (abc, go1.26.0)",
		},
		{
			"tanpa build info", "", nil, false,
			Info{Version: "dev", Commit: "unknown", GoVersion: runtime.Version()},
			"dev (unknown, " + runtime.Version() + ")",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := BuildVersion(c.version, c.bi, c.ok)
			if got != c.want {
				t.Errorf("BuildVersion = %+v\nmau             %+v", got, c.want)
			}
			if s := c.want.String(); s != c.str {
				t.Errorf("Info.String() = %q, mau %q", s, c.str)
			}
		})
	}
}

// ===== Pemanasan 2 =====

func TestPemanasan02NewHTTPServer(t *testing.T) {
	h := http.NewServeMux()
	srv := NewHTTPServer(Config{Addr: ":9999"}, h)
	if srv == nil {
		t.Fatal("NewHTTPServer mengembalikan nil")
	}
	if srv.Addr != ":9999" {
		t.Errorf("Addr = %q, mau %q", srv.Addr, ":9999")
	}
	if srv.Handler != h {
		t.Error("Handler harus handler yang diberikan (bukan nil / DefaultServeMux)")
	}
	checks := []struct {
		name      string
		got, want time.Duration
	}{
		{"ReadHeaderTimeout", srv.ReadHeaderTimeout, 5 * time.Second},
		{"ReadTimeout", srv.ReadTimeout, 10 * time.Second},
		{"WriteTimeout", srv.WriteTimeout, 30 * time.Second},
		{"IdleTimeout", srv.IdleTimeout, 120 * time.Second},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, mau %v", c.name, c.got, c.want)
		}
	}
	if srv.MaxHeaderBytes != 1<<20 {
		t.Errorf("MaxHeaderBytes = %d, mau %d", srv.MaxHeaderBytes, 1<<20)
	}
}

// ===== Soal 1 =====

func TestSoal01Health(t *testing.T) {
	t.Run("healthz selalu 200", func(t *testing.T) {
		h := NewHealth(&fakePinger{err: errors.New("db mati")})
		if h == nil {
			t.Fatal("NewHealth mengembalikan nil")
		}
		for _, step := range []func(){func() {}, func() { h.SetReady(true) }, h.StartShutdown} {
			step()
			if code, st := statusOf(t, h.Live, "/healthz"); code != 200 || st != "ok" {
				t.Errorf("/healthz = %d %q, mau 200 \"ok\" (liveness tidak bergantung pada DB/shutdown)", code, st)
			}
		}
	})

	t.Run("readyz mengikuti siklus hidup", func(t *testing.T) {
		p := &fakePinger{}
		h := NewHealth(p)
		if h == nil {
			t.Fatal("NewHealth mengembalikan nil")
		}
		if code, st := statusOf(t, h.Ready, "/readyz"); code != 503 || st != "starting" {
			t.Errorf("sebelum SetReady: %d %q, mau 503 \"starting\"", code, st)
		}
		h.SetReady(true)
		if code, st := statusOf(t, h.Ready, "/readyz"); code != 200 || st != "ok" {
			t.Errorf("setelah SetReady: %d %q, mau 200 \"ok\"", code, st)
		}
		if p.calls.Load() == 0 {
			t.Error("readyz harus memanggil PingContext saat ready")
		}
		if !p.hadDeadline.Load() {
			t.Error("PingContext harus diberi context dengan deadline (<= 2 detik)")
		}
		h.StartShutdown()
		before := p.calls.Load()
		if code, st := statusOf(t, h.Ready, "/readyz"); code != 503 || st != "shutting_down" {
			t.Errorf("setelah StartShutdown: %d %q, mau 503 \"shutting_down\"", code, st)
		}
		if p.calls.Load() != before {
			t.Error("saat shutting_down tidak perlu ping DB")
		}
		h.SetReady(true)
		if code, _ := statusOf(t, h.Ready, "/readyz"); code != 503 {
			t.Error("StartShutdown tidak boleh bisa dibatalkan oleh SetReady(true)")
		}
	})

	t.Run("db gagal: 503 tanpa bocor error", func(t *testing.T) {
		h := NewHealth(&fakePinger{err: errors.New("dial tcp 10.0.0.5:5432: password salah")})
		if h == nil {
			t.Fatal("NewHealth mengembalikan nil")
		}
		h.SetReady(true)
		rec := httptest.NewRecorder()
		h.Ready(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if rec.Code != 503 {
			t.Errorf("status = %d, mau 503", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `"db_unavailable"`) {
			t.Errorf("body = %q, mau status db_unavailable", rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "10.0.0.5") || strings.Contains(rec.Body.String(), "password") {
			t.Error("detail error internal bocor ke response readyz")
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("Content-Type = %q, mau application/json", ct)
		}
	})

	t.Run("db nil: tidak di-ping", func(t *testing.T) {
		h := NewHealth(nil)
		if h == nil {
			t.Fatal("NewHealth mengembalikan nil")
		}
		h.SetReady(true)
		if code, _ := statusOf(t, h.Ready, "/readyz"); code != 200 {
			t.Errorf("readyz dengan db nil = %d, mau 200", code)
		}
	})
}

// ===== Soal 2 =====

func TestSoal02RunGraceful(t *testing.T) {
	t.Run("in-flight selesai, lalu resource ditutup", func(t *testing.T) {
		app := newSlowApp()
		defer func() {
			select {
			case <-app.release:
			default:
				close(app.release)
			}
		}()
		var order []string
		var mu sync.Mutex
		var closers Closers
		closers.Add("db", func() error {
			mu.Lock()
			defer mu.Unlock()
			if !app.done.Load() {
				order = append(order, "db-sebelum-request-selesai")
			}
			order = append(order, "db")
			return nil
		})
		closers.Add("cache", func() error {
			mu.Lock()
			defer mu.Unlock()
			order = append(order, "cache")
			return nil
		})
		health := NewHealth(&fakePinger{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		addr, done := startRun(t, ctx, baseCfg(), Deps{Handler: app, Health: health, Closers: &closers})

		if code, body, err := get(addr, "/hello"); err != nil || code != 200 || body != "halo" {
			t.Fatalf("GET /hello = %d %q %v, mau 200 \"halo\"", code, body, err)
		}
		if code, _, err := get(addr, "/healthz"); err != nil || code != 200 {
			t.Errorf("GET /healthz = %d %v, mau 200", code, err)
		}
		if code, _, err := get(addr, "/readyz"); err != nil || code != 200 {
			t.Errorf("GET /readyz = %d %v, mau 200 (Run harus SetReady(true) setelah listen)", code, err)
		}
		if code, _, err := get(addr, "/debug/pprof/"); err == nil && code == 200 {
			t.Error("port publik mengekspos /debug/pprof/ (jangan pakai http.DefaultServeMux)")
		}

		type resp struct {
			code int
			body string
			err  error
		}
		slow := make(chan resp, 1)
		go func() {
			c, b, err := get(addr, "/slow")
			slow <- resp{c, b, err}
		}()
		select {
		case <-app.started:
		case <-time.After(2 * time.Second):
			t.Fatal("request /slow tidak sampai ke handler")
		}

		cancel() // simulasi SIGTERM

		deadline := time.Now().Add(2 * time.Second)
		for {
			if code, _ := statusOf(t, health.Ready, "/readyz"); code == 503 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("readyz tidak berubah ke 503 setelah ctx dibatalkan")
			}
			time.Sleep(5 * time.Millisecond)
		}
		select {
		case r := <-done:
			t.Fatalf("Run kembali (err=%v) padahal request /slow masih berjalan", r.err)
		case <-time.After(100 * time.Millisecond):
		}

		close(app.release)
		select {
		case r := <-slow:
			if r.err != nil || r.code != 200 || r.body != "selesai" {
				t.Errorf("request in-flight = %d %q %v, mau 200 \"selesai\"", r.code, r.body, r.err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("request in-flight tidak selesai")
		}
		if err := waitRun(t, done, 3*time.Second); err != nil {
			t.Errorf("Run = %v, mau nil untuk shutdown yang bersih", err)
		}
		mu.Lock()
		got := slices.Clone(order)
		mu.Unlock()
		if !slices.Equal(got, []string{"cache", "db"}) {
			t.Errorf("urutan penutupan = %v, mau [cache db] (LIFO, setelah request selesai)", got)
		}
		if _, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			t.Error("listener masih menerima koneksi setelah Run kembali")
		}
	})

	t.Run("drain delay: masih melayani, tapi readyz 503", func(t *testing.T) {
		app := newSlowApp()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		addr, done := startRun(t, ctx, baseCfg(), Deps{
			Handler: app, Health: NewHealth(nil), DrainDelay: 700 * time.Millisecond,
		})
		cancel()
		deadline := time.Now().Add(600 * time.Millisecond)
		saw503 := false
		for time.Now().Before(deadline) {
			code, _, err := get(addr, "/readyz")
			if err != nil {
				break
			}
			if code == 503 {
				saw503 = true
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if !saw503 {
			t.Fatal("selama DrainDelay, GET /readyz lewat jaringan harus 503 (server masih hidup, tapi tidak ready)")
		}
		if code, body, err := get(addr, "/hello"); err != nil || code != 200 || body != "halo" {
			t.Errorf("selama DrainDelay request baru = %d %q %v, mau tetap dilayani 200", code, body, err)
		}
		if err := waitRun(t, done, 3*time.Second); err != nil {
			t.Errorf("Run = %v, mau nil", err)
		}
	})

	t.Run("listen gagal: error, tetap menutup resource", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		var closed atomic.Bool
		var closers Closers
		closers.Add("db", func() error { closed.Store(true); return nil })
		cfg := baseCfg()
		cfg.Addr = ln.Addr().String() // port sudah dipakai
		called := false
		done := make(chan error, 1)
		go func() {
			defer func() {
				if r := recover(); r != nil {
					done <- errors.New("Run panic")
				}
			}()
			done <- Run(context.Background(), cfg, Deps{Handler: newSlowApp(), Health: NewHealth(nil), Closers: &closers},
				func(string) { called = true })
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Error("Run harus mengembalikan error bila port sudah dipakai")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Run menggantung padahal listen gagal")
		}
		if called {
			t.Error("onListen tidak boleh dipanggil bila listen gagal")
		}
		if !closed.Load() {
			t.Error("Closers harus tetap ditutup walaupun listen gagal")
		}
	})
}

// ===== Soal 3 =====

func TestSoal03ShutdownTimeout(t *testing.T) {
	app := newSlowApp()
	defer close(app.release) // lepaskan handler yang "nyangkut" di akhir test
	var closed atomic.Bool
	var closers Closers
	closers.Add("db", func() error { closed.Store(true); return nil })
	cfg := baseCfg()
	cfg.ShutdownTimeout = 200 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addr, done := startRun(t, ctx, cfg, Deps{Handler: app, Health: NewHealth(nil), Closers: &closers})

	slowErr := make(chan error, 1)
	go func() {
		_, _, err := get(addr, "/slow")
		slowErr <- err
	}()
	select {
	case <-app.started:
	case <-time.After(2 * time.Second):
		t.Fatal("request /slow tidak sampai ke handler")
	}

	start := time.Now()
	cancel()
	err := waitRun(t, done, 2*time.Second)
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Run = %v, mau error yang membungkus context.DeadlineExceeded", err)
	}
	if elapsed < 150*time.Millisecond {
		t.Errorf("Run kembali setelah %v; harus menunggu ShutdownTimeout (200ms) dulu", elapsed)
	}
	if !closed.Load() {
		t.Error("Closers harus tetap ditutup walaupun shutdown timeout")
	}
	select {
	case err := <-slowErr:
		if err == nil {
			t.Error("koneksi in-flight seharusnya diputus paksa (srv.Close) setelah timeout")
		}
	case <-time.After(1 * time.Second):
		t.Error("koneksi in-flight tidak diputus: panggil srv.Close() saat Shutdown timeout")
	}
}

// ===== Soal 4 =====

func TestSoal04Closers(t *testing.T) {
	t.Run("LIFO dan semua dipanggil walau ada error", func(t *testing.T) {
		var c Closers // zero value siap pakai
		var order []string
		c.Add("db", func() error { order = append(order, "db"); return errors.New("db sibuk") })
		c.Add("cache", func() error { order = append(order, "cache"); return nil })
		c.Add("tracer", func() error { order = append(order, "tracer"); return io.ErrClosedPipe })
		err := c.Close()
		if !slices.Equal(order, []string{"tracer", "cache", "db"}) {
			t.Errorf("urutan = %v, mau [tracer cache db]", order)
		}
		if err == nil {
			t.Fatal("Close harus mengembalikan gabungan error")
		}
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Error("error harus dibungkus dengan %w supaya errors.Is bekerja")
		}
		msg := err.Error()
		if !strings.Contains(msg, "db: db sibuk") || !strings.Contains(msg, "tracer: io: read/write on closed pipe") {
			t.Errorf("pesan error = %q, mau memuat \"db: db sibuk\" dan \"tracer: ...\"", msg)
		}
		if i, j := strings.Index(msg, "tracer:"), strings.Index(msg, "db:"); i < 0 || j < 0 || i > j {
			t.Errorf("urutan error di pesan harus mengikuti urutan penutupan: %q", msg)
		}
		order = nil
		if err := c.Close(); err != nil || len(order) != 0 {
			t.Errorf("Close kedua harus no-op (nil, tidak memanggil ulang), dapat err=%v order=%v", err, order)
		}
	})

	t.Run("kosong dan nil", func(t *testing.T) {
		var c Closers
		if err := c.Close(); err != nil {
			t.Errorf("Close tanpa isi = %v, mau nil", err)
		}
		var p *Closers
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("(*Closers)(nil).Close() panic: %v", r)
				}
			}()
			if err := p.Close(); err != nil {
				t.Errorf("nil Closers.Close() = %v, mau nil", err)
			}
		}()
	})

	t.Run("Add konkuren aman", func(t *testing.T) {
		var c Closers
		var n atomic.Int32
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() { c.Add("x", func() error { n.Add(1); return nil }) })
		}
		wg.Wait()
		c.Close()
		if n.Load() != 50 {
			t.Errorf("dipanggil %d kali, mau 50", n.Load())
		}
	})
}

// ===== Soal 5 =====

func TestSoal05AdminHandler(t *testing.T) {
	metrics := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "linkpendek_requests_total 3\n")
	})
	h := AdminHandler(metrics)
	if h == nil {
		t.Fatal("AdminHandler mengembalikan nil")
	}
	if h == http.DefaultServeMux {
		t.Fatal("jangan pakai http.DefaultServeMux; buat mux sendiri")
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	if code, body, err := get(addr, "/debug/pprof/"); err != nil || code != 200 || !strings.Contains(body, "goroutine") {
		t.Errorf("GET /debug/pprof/ = %d %v, mau 200 berisi daftar profile", code, err)
	}
	if code, body, err := get(addr, "/debug/pprof/goroutine?debug=1"); err != nil || code != 200 || !strings.Contains(body, "goroutine profile") {
		t.Errorf("GET /debug/pprof/goroutine?debug=1 = %d %v, mau 200", code, err)
	}
	if code, _, err := get(addr, "/debug/pprof/cmdline"); err != nil || code != 200 {
		t.Errorf("GET /debug/pprof/cmdline = %d %v, mau 200", code, err)
	}
	if code, body, err := get(addr, "/metrics"); err != nil || code != 200 || !strings.Contains(body, "linkpendek_requests_total 3") {
		t.Errorf("GET /metrics = %d %q %v, mau diteruskan ke handler metrics", code, body, err)
	}
	if code, _, err := get(addr, "/api/links"); err != nil || code != 404 {
		t.Errorf("GET /api/links di port admin = %d %v, mau 404 (admin hanya untuk operator)", code, err)
	}

	noMetrics := httptest.NewRecorder()
	AdminHandler(nil).ServeHTTP(noMetrics, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if noMetrics.Code != 404 {
		t.Errorf("AdminHandler(nil) GET /metrics = %d, mau 404", noMetrics.Code)
	}
}

// ===== Soal 6 =====

func TestSoal06CheckProduction(t *testing.T) {
	good := Config{
		Addr:            ":8080",
		BaseURL:         "https://lnk.example",
		DBPath:          "/data/linkpendek.db",
		Secret:          strings.Repeat("k", 32),
		CodeLength:      7,
		RatePerMin:      10,
		ShutdownTimeout: 20 * time.Second,
		AdminAddr:       "127.0.0.1:6060",
	}
	if w := CheckProduction(good); len(w) != 0 {
		t.Errorf("config production yang baik menghasilkan peringatan: %q", w)
	}
	for _, admin := range []string{"localhost:6060", "[::1]:6060"} {
		c := good
		c.AdminAddr = admin
		if w := CheckProduction(c); len(w) != 0 {
			t.Errorf("AdminAddr %q adalah loopback, tapi ada peringatan: %q", admin, w)
		}
	}

	prefixes := func(ws []string) []string {
		var out []string
		for _, w := range ws {
			p, _, _ := strings.Cut(w, ":")
			out = append(out, p)
		}
		return out
	}
	cases := []struct {
		name string
		mod  func(*Config)
		want []string
	}{
		{"base url http", func(c *Config) { c.BaseURL = "http://lnk.example" }, []string{"LINKPENDEK_BASE_URL"}},
		{"secret pendek", func(c *Config) { c.Secret = "rahasia" }, []string{"LINKPENDEK_SECRET"}},
		{"secret placeholder", func(c *Config) { c.Secret = "CHANGEME-" + strings.Repeat("x", 30) }, []string{"LINKPENDEK_SECRET"}},
		{"admin di semua interface", func(c *Config) { c.AdminAddr = ":6060" }, []string{"LINKPENDEK_ADMIN_ADDR"}},
		{"admin 0.0.0.0", func(c *Config) { c.AdminAddr = "0.0.0.0:6060" }, []string{"LINKPENDEK_ADMIN_ADDR"}},
		{"admin port sama dengan publik", func(c *Config) { c.AdminAddr = "127.0.0.1:8080" }, []string{"LINKPENDEK_ADMIN_ADDR"}},
		{"shutdown terlalu lama", func(c *Config) { c.ShutdownTimeout = 40 * time.Second }, []string{"LINKPENDEK_SHUTDOWN_TIMEOUT"}},
		{"shutdown nol", func(c *Config) { c.ShutdownTimeout = 0 }, []string{"LINKPENDEK_SHUTDOWN_TIMEOUT"}},
		{"db relatif", func(c *Config) { c.DBPath = "linkpendek.db" }, []string{"LINKPENDEK_DB_PATH"}},
		{"config laptop", func(c *Config) {
			*c = Config{Addr: ":8080", BaseURL: "http://localhost:8080", DBPath: "linkpendek.db",
				Secret: "dev", ShutdownTimeout: 10 * time.Second, AdminAddr: ":6060"}
		}, []string{"LINKPENDEK_BASE_URL", "LINKPENDEK_SECRET", "LINKPENDEK_ADMIN_ADDR", "LINKPENDEK_DB_PATH"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := good
			c.mod(&cfg)
			got := prefixes(CheckProduction(cfg))
			if !slices.Equal(got, c.want) {
				t.Errorf("peringatan untuk %q = %q, mau prefix %q (urutan sesuai spesifikasi)", c.name, got, c.want)
			}
		})
	}
}

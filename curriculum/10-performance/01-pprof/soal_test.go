package pproflab

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
	"testing"
	"time"
)

func get(t *testing.T, h http.Handler, path, auth string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestPemanasan01AdminMux(t *testing.T) {
	mux := AdminMux()
	if mux == nil {
		t.Fatal("AdminMux mengembalikan nil")
	}
	if mux == http.DefaultServeMux {
		t.Fatal("jangan pakai http.DefaultServeMux; buat mux baru")
	}
	cases := []struct{ path, want string }{
		{"/debug/pprof/", "Types of profiles available"},
		{"/debug/pprof/goroutine?debug=1", "goroutine profile: total"},
		{"/debug/pprof/heap?debug=1", "heap profile:"},
		{"/debug/pprof/cmdline", ""},
	}
	for _, c := range cases {
		code, body := get(t, mux, c.path, "")
		if code != http.StatusOK {
			t.Errorf("GET %s = %d, mau 200", c.path, code)
			continue
		}
		if !strings.Contains(body, c.want) {
			t.Errorf("GET %s: body tidak memuat %q", c.path, c.want)
		}
	}
	if code, _ := get(t, mux, "/debug/pprof/symbol", ""); code != http.StatusOK {
		t.Errorf("GET /debug/pprof/symbol = %d, mau 200 (daftarkan pprof.Symbol)", code)
	}
	if code, _ := get(t, mux, "/", ""); code != http.StatusNotFound {
		t.Errorf("GET / = %d, mau 404: mux admin hanya melayani /debug/pprof/", code)
	}
}

func spin(n int) int {
	x := 0
	for i := range n {
		x += i * i % 7
	}
	return x
}

func TestPemanasan02CaptureCPUProfile(t *testing.T) {
	var buf bytes.Buffer
	ran := false
	err := CaptureCPUProfile(&buf, func() { ran = true; _ = spin(1_000_000) })
	if err != nil {
		t.Fatalf("error tidak diharapkan: %v", err)
	}
	if !ran {
		t.Fatal("work tidak dijalankan")
	}
	b := buf.Bytes()
	// Profil pprof adalah protobuf yang di-gzip: dua byte pertama 0x1f 0x8b.
	if len(b) < 2 || b[0] != 0x1f || b[1] != 0x8b {
		t.Fatalf("output bukan profil pprof (gzip); %d byte", len(b))
	}
	// Setelah selesai, profiler harus sudah berhenti: kita bisa memulai lagi.
	if err := pprof.StartCPUProfile(io.Discard); err != nil {
		t.Fatalf("CPU profiler masih aktif setelah CaptureCPUProfile: %v", err)
	}
	pprof.StopCPUProfile()

	t.Run("profiler sudah aktif", func(t *testing.T) {
		if err := pprof.StartCPUProfile(io.Discard); err != nil {
			t.Fatal(err)
		}
		defer pprof.StopCPUProfile()
		ran := false
		err := CaptureCPUProfile(io.Discard, func() { ran = true })
		if err == nil {
			t.Error("mau error karena CPU profiling sudah aktif")
		}
		if ran {
			t.Error("work tidak boleh dijalankan bila profiling gagal dimulai")
		}
	})
}

const goroutineFixture = `goroutine profile: total 9
4 @ 0x1 0x2 0x3
#	0x1	example.com/app.parkedWorker+0x23	/app/w.go:13

2 @ 0x1 0x2 0x4 0x5
# labels: {"endpoint":"/report"}
#	0x4	example.com/app.helper+0x10	/app/w.go:20
#	0x5	example.com/app.parkedWorker+0x40	/app/w.go:14
#	0x6	example.com/app.parkedWorker+0x44	/app/w.go:15

1 @ 0x1 0x7
#	0x7	example.com/app.xparkedWorker+0x8	/app/w.go:30

1 @ 0x1 0x8
#	0x8	example.com/app.parkedWorker.func1+0x8	/app/w.go:31

1 @ 0x9
#	0x9	main.main+0x14b	/app/main.go:30
`

func parkedWorker(ch chan struct{}, started *sync.WaitGroup) {
	started.Done()
	<-ch
}

func TestSoal01CountGoroutines(t *testing.T) {
	t.Run("parse fixture", func(t *testing.T) {
		cases := []struct {
			name string
			want int
		}{
			{"parkedWorker", 6}, // 4 + 2 (grup kedua dihitung sekali walau 2 frame)
			{"example.com/app.parkedWorker", 6},
			{"helper", 2},
			{"xparkedWorker", 1},
			{"parkedWorker.func1", 1},
			{"main", 1},
			{"tidakAda", 0},
		}
		for _, c := range cases {
			if got := CountInProfile(goroutineFixture, c.name); got != c.want {
				t.Errorf("CountInProfile(fixture, %q) = %d, mau %d", c.name, got, c.want)
			}
		}
		if got := CountInProfile("", "x"); got != 0 {
			t.Errorf("profil kosong: %d", got)
		}
	})

	t.Run("goroutine hidup", func(t *testing.T) {
		ch := make(chan struct{})
		var started sync.WaitGroup
		started.Add(4)
		for range 4 {
			go parkedWorker(ch, &started)
		}
		started.Wait()
		got, err := CountGoroutines("parkedWorker")
		if err != nil || got != 4 {
			t.Errorf("CountGoroutines(parkedWorker) = %d, %v; mau 4, nil", got, err)
		}
		close(ch)
		deadline := time.Now().Add(2 * time.Second)
		for {
			got, _ = CountGoroutines("parkedWorker")
			if got == 0 || time.Now().After(deadline) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if got != 0 {
			t.Errorf("setelah channel ditutup, CountGoroutines = %d, mau 0", got)
		}
	})
}

func labeledWorker(ch chan struct{}) { <-ch }

func TestSoal02RunLabeled(t *testing.T) {
	ch := make(chan struct{})
	defer close(ch)
	var seen string
	called := false
	RunLabeled(context.Background(), "/report", func(ctx context.Context) {
		called = true
		seen, _ = pprof.Label(ctx, "endpoint")
		go labeledWorker(ch) // goroutine baru mewarisi label
	})
	if !called {
		t.Fatal("fn tidak dipanggil")
	}
	if seen != "/report" {
		t.Errorf(`pprof.Label(ctx, "endpoint") = %q, mau "/report"`, seen)
	}
	var found bool
	deadline := time.Now().Add(2 * time.Second)
	for !found && time.Now().Before(deadline) {
		var buf bytes.Buffer
		pprof.Lookup("goroutine").WriteTo(&buf, 1)
		for _, grp := range strings.Split(buf.String(), "\n\n") {
			if strings.Contains(grp, ".labeledWorker+") && strings.Contains(grp, `"endpoint":"/report"`) {
				found = true
			}
		}
		if !found {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if !found {
		t.Error(`goroutine labeledWorker tidak berlabel {"endpoint":"/report"} di goroutine profile; pakai pprof.Do`)
	}
}

// blockEvents menjumlahkan jumlah event blocking (kolom kedua) di block profile
// untuk stack yang memuat fungsi name.
func blockEvents(name string) int64 {
	var buf bytes.Buffer
	pprof.Lookup("block").WriteTo(&buf, 1)
	var total int64
	for _, grp := range strings.Split(buf.String(), "\n\n") {
		if !strings.Contains(grp, "."+name+"+") {
			continue
		}
		for _, line := range strings.Split(grp, "\n") {
			var cycles, n int64
			if _, err := fmt.Sscanf(line, "%d %d @", &cycles, &n); err == nil {
				total += n
			}
		}
	}
	return total
}

func TestSoal03EnableContentionProfiling(t *testing.T) {
	orig := runtime.SetMutexProfileFraction(-1)
	defer runtime.SetMutexProfileFraction(orig)
	defer runtime.SetBlockProfileRate(0)
	runtime.SetMutexProfileFraction(3) // nilai "sebelumnya" yang harus dipulihkan

	restore := EnableContentionProfiling(1, 5)
	if restore == nil {
		t.Fatal("restore nil")
	}
	if got := runtime.SetMutexProfileFraction(-1); got != 5 {
		t.Errorf("mutex profile fraction = %d, mau 5", got)
	}
	before := blockEvents("TestSoal03EnableContentionProfiling")
	ch := make(chan int)
	go func() { time.Sleep(2 * time.Millisecond); ch <- 1 }()
	<-ch // blocking yang harus tercatat di block profile
	if after := blockEvents("TestSoal03EnableContentionProfiling"); after <= before {
		t.Errorf("block profile tidak mencatat event baru (%d → %d); SetBlockProfileRate belum aktif?", before, after)
	}
	restore()
	if got := runtime.SetMutexProfileFraction(-1); got != 3 {
		t.Errorf("setelah restore, mutex profile fraction = %d, mau 3 (nilai sebelumnya)", got)
	}
}

const heapFixture = `heap profile: 14: 723168 [120: 9000000] @ heap/1048576
0: 0 [1: 1048576] @ 0x1 0x2
#	0x1	runtime/pprof.writeGoroutineStacks+0x33	/go/src/runtime/pprof/pprof.go:817
#	0x2	main.main+0x1a3				/app/main.go:32

1: 112 [1: 112] @ 0x3
#	0x3	main.leakyWorker+0x23	/app/main.go:13

11: 720896 [100: 6553600] @ 0x4 0x5
#	0x4	main.loadCache+0x1db	/app/main.go:17
#	0x5	main.main+0x30	/app/main.go:40

2: 2048 [18: 1397664] @ 0x6
#	0x6	main.buildReport+0x10	/app/report.go:9

0: 0 [0: 0] @ 0x7
#	0x7	main.leakyWorker+0x40	/app/main.go:14


# runtime.MemStats
# Alloc = 1234
# TotalAlloc = 5678
`

func TestSoal04TopSites(t *testing.T) {
	got, err := TopSites(heapFixture, "alloc_space", 0)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	want := []Site{
		{"main.loadCache", 11, 720896, 100, 6553600},
		{"main.buildReport", 2, 2048, 18, 1397664},
		{"runtime/pprof.writeGoroutineStacks", 0, 0, 1, 1048576},
		{"main.leakyWorker", 1, 112, 1, 112},
	}
	if len(got) != len(want) {
		t.Fatalf("alloc_space: dapat %d site %+v, mau %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("alloc_space[%d] = %+v, mau %+v", i, got[i], want[i])
		}
	}

	got, err = TopSites(heapFixture, "inuse_space", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Func != "main.loadCache" || got[1].Func != "main.buildReport" {
		t.Errorf("inuse_space top 2 = %+v", got)
	}

	// Tie-break: nilai sama → urut nama.
	tie := "heap profile: 2: 20 [2: 20] @ heap/1\n1: 10 [1: 10] @ 0x1\n#\t0x1\tb.f+0x1\tx.go:1\n\n1: 10 [1: 10] @ 0x2\n#\t0x2\ta.f+0x1\tx.go:2\n"
	got, _ = TopSites(tie, "inuse_space", 0)
	if len(got) != 2 || got[0].Func != "a.f" {
		t.Errorf("tie-break by nama: %+v", got)
	}

	if _, err := TopSites(heapFixture, "cpu", 1); err == nil {
		t.Error("sampleIndex tidak dikenal harus error")
	}
	if _, err := TopSites("goroutine profile: total 1\n", "inuse_space", 1); err == nil {
		t.Error("bukan heap profile harus error")
	}

	t.Run("profil asli", func(t *testing.T) {
		runtime.GC()
		var buf bytes.Buffer
		if err := pprof.Lookup("heap").WriteTo(&buf, 1); err != nil {
			t.Fatal(err)
		}
		sites, err := TopSites(buf.String(), "alloc_space", 3)
		if err != nil || len(sites) == 0 {
			t.Errorf("profil heap asli: %d site, err %v", len(sites), err)
		}
	})
}

func TestSoal05ProtectedAdmin(t *testing.T) {
	h := ProtectedAdmin("rahasia")
	if h == nil {
		t.Fatal("handler nil")
	}
	cases := []struct {
		auth string
		want int
	}{
		{"", http.StatusUnauthorized},
		{"Bearer salah", http.StatusUnauthorized},
		{"rahasia", http.StatusUnauthorized},
		{"Bearer rahasia2", http.StatusUnauthorized},
		{"Basic rahasia", http.StatusUnauthorized},
		{"Bearer rahasia", http.StatusOK},
	}
	for _, c := range cases {
		code, body := get(t, h, "/debug/pprof/goroutine?debug=1", c.auth)
		if code != c.want {
			t.Errorf("Authorization %q → %d, mau %d", c.auth, code, c.want)
		}
		if c.want != http.StatusOK && strings.Contains(body, "goroutine profile") {
			t.Errorf("Authorization %q: profil bocor ke klien tanpa izin", c.auth)
		}
	}
	if code, _ := get(t, h, "/debug/pprof/heap?debug=1", "Bearer rahasia"); code != http.StatusOK {
		t.Errorf("heap dengan token benar = %d", code)
	}

	t.Run("token kosong = tutup semua", func(t *testing.T) {
		h := ProtectedAdmin("")
		if h == nil {
			t.Fatal("handler nil")
		}
		for _, auth := range []string{"", "Bearer ", "Bearer x"} {
			if code, _ := get(t, h, "/debug/pprof/", auth); code != http.StatusUnauthorized {
				t.Errorf("token kosong, Authorization %q → %d, mau 401", auth, code)
			}
		}
	})
}

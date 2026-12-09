package gclab

import (
	"math"
	"runtime"
	"runtime/debug"
	"testing"
	"time"
)

func TestPemanasan01NextGCTarget(t *testing.T) {
	const MB = 1 << 20
	cases := []struct {
		live, roots uint64
		gogc        int
		want        uint64
	}{
		{100 * MB, 0, 100, 200 * MB},
		{100 * MB, 0, 50, 150 * MB},
		{100 * MB, 0, 200, 300 * MB},
		{100 * MB, 10 * MB, 100, 210 * MB}, // stack + global ikut dihitung (Go 1.18+)
		{21528680, 193434, 100, 43250794},  // angka nyata dari runtime/metrics
		{100 * MB, 0, 0, 100 * MB},
		{0, 0, 100, 0},
		{100 * MB, 0, -1, math.MaxUint64}, // GOGC=off
	}
	for _, c := range cases {
		if got := NextGCTarget(c.live, c.roots, c.gogc); got != c.want {
			t.Errorf("NextGCTarget(%d, %d, %d) = %d, mau %d", c.live, c.roots, c.gogc, got, c.want)
		}
	}
}

func TestPemanasan02ReadGCStats(t *testing.T) {
	prev := debug.SetGCPercent(150)
	defer debug.SetGCPercent(prev)
	limit := debug.SetMemoryLimit(-1)

	before := ReadGCStats()
	runtime.GC()
	runtime.GC()
	after := ReadGCStats()

	if after.NumGC < before.NumGC+2 {
		t.Errorf("NumGC %d → %d setelah 2× runtime.GC(), mau naik minimal 2", before.NumGC, after.NumGC)
	}
	if after.GOGC != 150 {
		t.Errorf("GOGC = %d, mau 150", after.GOGC)
	}
	if after.MemLimit != uint64(limit) {
		t.Errorf("MemLimit = %d, mau %d", after.MemLimit, limit)
	}
	if after.HeapLive == 0 || after.HeapGoal <= after.HeapLive {
		t.Errorf("HeapLive=%d HeapGoal=%d: goal harus > live", after.HeapLive, after.HeapGoal)
	}
}

func TestSoal01SimulateGC(t *testing.T) {
	const MB = 1 << 20
	allocs := make([]uint64, 100) // 100 × 1 MB sampah
	for i := range allocs {
		allocs[i] = MB
	}
	cases := []struct {
		name  string
		live  uint64
		gogc  int
		limit uint64
		want  int
	}{
		{"GOGC=100", 20 * MB, 100, 0, 5},               // goal 40 MB: GC tiap 20 MB sampah
		{"GOGC=50", 20 * MB, 50, 0, 10},                // goal 30 MB: GC tiap 10 MB
		{"GOGC=400", 20 * MB, 400, 0, 1},               // goal 100 MB: GC tiap 80 MB
		{"GOGC=off", 20 * MB, -1, 0, 0},                // tidak pernah
		{"off + limit 30MB", 20 * MB, -1, 30 * MB, 10}, // limit yang menentukan
		{"limit longgar", 20 * MB, 100, 1000 * MB, 5},  // limit tidak berpengaruh
		{"death spiral", 30 * MB, 100, 30 * MB, 100},   // live == limit: GC setiap alokasi
		{"live > limit", 40 * MB, 100, 30 * MB, 100},
	}
	for _, c := range cases {
		if got := SimulateGC(allocs, c.live, 0, c.gogc, c.limit); got != c.want {
			t.Errorf("%s: SimulateGC = %d, mau %d", c.name, got, c.want)
		}
	}
	if got := SimulateGC(nil, MB, 0, 100, 0); got != 0 {
		t.Errorf("tanpa alokasi: %d", got)
	}
	// roots ikut menaikkan goal: live 20, roots 20 → goal 60 → GC tiap 40 MB.
	if got := SimulateGC(allocs, 20*MB, 20*MB, 100, 0); got != 2 {
		t.Errorf("dengan roots: SimulateGC = %d, mau 2", got)
	}
}

func TestSoal02WithGCSettings(t *testing.T) {
	origGC := debug.SetGCPercent(100)
	defer debug.SetGCPercent(origGC)
	origLimit := debug.SetMemoryLimit(math.MaxInt64)
	defer debug.SetMemoryLimit(origLimit)

	called := false
	WithGCSettings(-1, 512<<20, func() {
		called = true
		if g := debug.SetGCPercent(-1); g != -1 { // membaca nilai saat ini (set -1 lagi = tidak berubah)
			t.Errorf("di dalam fn, GOGC = %d, mau -1 (off)", g)
		}
		if l := debug.SetMemoryLimit(-1); l != 512<<20 {
			t.Errorf("di dalam fn, memory limit = %d, mau %d", l, 512<<20)
		}
	})
	if !called {
		t.Fatal("fn tidak dipanggil")
	}
	if g := debug.SetGCPercent(100); g != 100 {
		t.Errorf("setelah selesai, GOGC = %d, mau 100 (dipulihkan)", g)
	}
	if l := debug.SetMemoryLimit(-1); l != math.MaxInt64 {
		t.Errorf("setelah selesai, memory limit = %d, mau dipulihkan", l)
	}

	t.Run("limit negatif = jangan ubah", func(t *testing.T) {
		debug.SetMemoryLimit(1 << 40)
		WithGCSettings(80, -1, func() {
			if l := debug.SetMemoryLimit(-1); l != 1<<40 {
				t.Errorf("limit berubah menjadi %d padahal limit=-1", l)
			}
		})
		debug.SetMemoryLimit(math.MaxInt64)
	})

	t.Run("dipulihkan walau panic", func(t *testing.T) {
		func() {
			defer func() { _ = recover() }()
			WithGCSettings(30, 256<<20, func() { panic("boom") })
		}()
		if g := debug.SetGCPercent(100); g != 100 {
			t.Errorf("setelah panic, GOGC = %d, mau 100", g)
		}
		if l := debug.SetMemoryLimit(-1); l != math.MaxInt64 {
			t.Errorf("setelah panic, memory limit = %d, mau dipulihkan", l)
		}
	})
}

// Baris asli dari GODEBUG=gctrace=1 (Go 1.26, Apple M4).
const (
	traceAuto   = "gc 4 @0.005s 7%: 0.005+1.6+0.008 ms clock, 0.054+0.051/1.5/1.4+0.087 ms cpu, 19->22->18 MB, 22 MB goal, 0 MB stacks, 0 MB globals, 10 P"
	traceForced = "gc 4 @0.001s 7%: 0.033+0.084+0.002 ms clock, 0.33+0/0.086/0.022+0.024 ms cpu, 20->20->20 MB, 34 MB goal, 0 MB stacks, 0 MB globals, 10 P (forced)"
	traceBig    = "gc 117 @12.250s 3%: 0.12+35+0.050 ms clock, 1.4+2.1/70/0+0.60 ms cpu, 1210->1260->640 MB, 1290 MB goal, 2 MB stacks, 1 MB globals, 12 P"
)

func TestSoal03ParseGCTrace(t *testing.T) {
	cases := []struct {
		line string
		want GCTrace
	}{
		{traceAuto, GCTrace{Num: 4, At: 5 * time.Millisecond, CPUPercent: 7, STW1: 5 * time.Microsecond, Mark: 1600 * time.Microsecond, STW2: 8 * time.Microsecond, HeapStart: 19, HeapEnd: 22, HeapLive: 18, Goal: 22, Procs: 10}},
		{traceForced, GCTrace{Num: 4, At: time.Millisecond, CPUPercent: 7, STW1: 33 * time.Microsecond, Mark: 84 * time.Microsecond, STW2: 2 * time.Microsecond, HeapStart: 20, HeapEnd: 20, HeapLive: 20, Goal: 34, Procs: 10, Forced: true}},
		{traceBig, GCTrace{Num: 117, At: 12250 * time.Millisecond, CPUPercent: 3, STW1: 120 * time.Microsecond, Mark: 35 * time.Millisecond, STW2: 50 * time.Microsecond, HeapStart: 1210, HeapEnd: 1260, HeapLive: 640, Goal: 1290, Procs: 12}},
	}
	for _, c := range cases {
		got, err := ParseGCTrace(c.line)
		if err != nil {
			t.Errorf("ParseGCTrace(%q) error: %v", c.line, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseGCTrace(%q)\n dapat %+v\n mau   %+v", c.line, got, c.want)
		}
	}
	for _, bad := range []string{"", "scvg: 0 MB released", "gc x @1s 2%: ...", "gc 1 @0.1s 2%: 1+2 ms clock"} {
		if _, err := ParseGCTrace(bad); err == nil {
			t.Errorf("ParseGCTrace(%q) harus error", bad)
		}
	}
}

// noPanic menjalankan f dan mengubah panic menjadi kegagalan test (bukan crash
// yang mematikan test lain). Contoh: runtime.AddCleanup panic bila closure
// cleanup menangkap pointer objeknya sendiri.
func noPanic(t *testing.T, what string, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("%s panic: %v", what, r)
		}
	}()
	f()
}

// waitFor menjalankan GC berulang sampai cond terpenuhi atau timeout.
func waitFor(cond func() bool) bool {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if cond() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cond()
}

func TestSoal04HandleCleanup(t *testing.T) {
	released := make(chan int, 16)
	got := map[int]int{}
	drain := func() {
		for {
			select {
			case id := <-released:
				got[id]++
			default:
				return
			}
		}
	}

	noPanic(t, "Open(1)", func() {
		h := Open(1, released)
		if h == nil || h.ID != 1 {
			t.Fatalf("Open(1) = %+v", h)
		}
	}) // h tidak lagi dijangkau siapa pun

	if !waitFor(func() bool { drain(); return got[1] == 1 }) {
		t.Fatal("cleanup untuk handle 1 tidak pernah berjalan setelah handle tidak terjangkau (jangan tangkap h di closure cleanup)")
	}

	var h2 *Handle
	noPanic(t, "Open(2)/Close", func() {
		h2 = Open(2, released)
		h2.Close()
		h2.Close() // idempoten
	})
	drain()
	if got[2] != 1 {
		t.Fatalf("setelah Close, released menerima id 2 sebanyak %d kali, mau 1", got[2])
	}
	h2 = nil
	_ = h2
	for range 5 {
		runtime.GC()
		time.Sleep(5 * time.Millisecond)
	}
	drain()
	if got[2] != 1 {
		t.Errorf("handle yang sudah Close dirilis lagi oleh cleanup (%d kali); panggil Cleanup.Stop()", got[2])
	}
	if got[1] != 1 {
		t.Errorf("handle 1 dirilis %d kali", got[1])
	}
}

func TestSoal05WeakCache(t *testing.T) {
	c := NewWeakCache()
	if c == nil {
		t.Fatal("NewWeakCache mengembalikan nil")
	}
	keep := &Blob{Name: "dipakai", Data: make([]byte, 1024)}
	noPanic(t, "Put", func() {
		c.Put("keep", keep)
		c.Put("tmp", &Blob{Name: "sementara", Data: make([]byte, 1024)})
	})
	if got := c.Get("keep"); got != keep {
		t.Fatalf("Get(keep) = %p, mau %p", got, keep)
	}
	if c.Get("tidakada") != nil {
		t.Error("Get key yang tidak ada harus nil")
	}

	ok := waitFor(func() bool { return c.Get("tmp") == nil && c.Len() == 1 })
	if !ok {
		t.Fatalf("setelah GC: Get(tmp)=%v, Len=%d; mau nil dan 1 (entri mati harus dihapus)", c.Get("tmp"), c.Len())
	}
	if got := c.Get("keep"); got != keep {
		t.Error("objek yang masih dipakai tidak boleh hilang dari cache")
	}
	runtime.KeepAlive(keep)

	t.Run("ganti nilai", func(t *testing.T) {
		v2 := &Blob{Name: "v2", Data: make([]byte, 1024)}
		noPanic(t, "Put", func() {
			c.Put("k", &Blob{Name: "v1", Data: make([]byte, 1024)})
			c.Put("k", v2) // v1 sekarang sampah; cleanup v1 tidak boleh menghapus entri v2
		})
		for range 5 {
			runtime.GC()
			time.Sleep(5 * time.Millisecond)
		}
		if got := c.Get("k"); got != v2 {
			t.Errorf("Get(k) = %v, mau v2; cleanup nilai lama menghapus entri baru?", got)
		}
		runtime.KeepAlive(v2)
	})

	t.Run("put nil menghapus", func(t *testing.T) {
		noPanic(t, "Put(nil)", func() { c.Put("keep", nil) })
		if c.Get("keep") != nil {
			t.Error("Put(key, nil) harus menghapus entri")
		}
		runtime.KeepAlive(keep)
	})
}

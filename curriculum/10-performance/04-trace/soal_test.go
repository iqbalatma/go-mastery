package tracelab

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime/trace"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// traceHeader: setiap execution trace diawali "go 1.xx trace".
func isTrace(b []byte) bool {
	return bytes.HasPrefix(b, []byte("go 1.")) && bytes.Contains(b[:min(16, len(b))], []byte(" trace"))
}

// record merekam execution trace selama f berjalan (helper test, terpisah dari CaptureTrace).
func record(t *testing.T, f func()) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := trace.Start(&buf); err != nil {
		t.Fatalf("trace.Start: %v", err)
	}
	func() {
		defer func() {
			trace.Stop() // juga berjalan bila f memanggil t.Fatal (runtime.Goexit)
			if r := recover(); r != nil {
				t.Fatalf("panic: %v", r)
			}
		}()
		f()
	}()
	return buf.Bytes()
}

func mustContain(t *testing.T, tr []byte, strs ...string) {
	t.Helper()
	for _, s := range strs {
		if !bytes.Contains(tr, []byte(s)) {
			t.Errorf("trace tidak memuat %q (anotasi belum dipasang?)", s)
		}
	}
}

func TestPemanasan01CaptureTrace(t *testing.T) {
	var buf bytes.Buffer
	ran := false
	err := CaptureTrace(&buf, func() {
		ran = true
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() { defer wg.Done(); time.Sleep(time.Millisecond) }()
		}
		wg.Wait()
	})
	if err != nil || !ran {
		t.Fatalf("err=%v ran=%v", err, ran)
	}
	if !isTrace(buf.Bytes()) {
		t.Fatalf("output bukan execution trace (%d byte)", buf.Len())
	}
	if trace.IsEnabled() {
		trace.Stop()
		t.Fatal("tracer masih aktif setelah CaptureTrace selesai")
	}

	t.Run("tracer sudah aktif", func(t *testing.T) {
		if err := trace.Start(io.Discard); err != nil {
			t.Fatal(err)
		}
		defer trace.Stop()
		ran := false
		if err := CaptureTrace(io.Discard, func() { ran = true }); err == nil {
			t.Error("mau error: hanya satu trace.Start boleh aktif")
		}
		if ran {
			t.Error("work tidak boleh dijalankan bila tracing gagal dimulai")
		}
	})
}

func TestPemanasan02ProcessOrder(t *testing.T) {
	var calls []string
	var inner context.Context
	id := fmt.Sprintf("ord-%d", time.Now().UnixNano())
	tr := record(t, func() {
		ProcessOrder(context.Background(), id,
			func(ctx context.Context) { calls = append(calls, "validate"); inner = ctx },
			func(ctx context.Context) { calls = append(calls, "save") })
	})
	if fmt.Sprint(calls) != "[validate save]" {
		t.Fatalf("urutan panggilan = %v, mau [validate save]", calls)
	}
	if inner == nil {
		t.Fatal("validate harus menerima ctx")
	}
	mustContain(t, tr, "order", "orderID", id, "validate", "save")
}

func TestSoal01TraceMiddleware(t *testing.T) {
	path := fmt.Sprintf("/orders/unik-%d", time.Now().UnixNano())
	var gotCtx context.Context
	h := TraceMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCtx = r.Context()
		w.WriteHeader(http.StatusTeapot)
		io.WriteString(w, "ok")
	}))
	if h == nil {
		t.Fatal("handler nil")
	}
	var rec *httptest.ResponseRecorder
	tr := record(t, func() {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, path, nil))
	})
	if rec.Code != http.StatusTeapot || rec.Body.String() != "ok" {
		t.Errorf("response harus diteruskan apa adanya: %d %q", rec.Code, rec.Body.String())
	}
	if gotCtx == nil || gotCtx == context.Background() {
		t.Error("handler berikutnya harus menerima request dengan ctx yang membawa task")
	}
	mustContain(t, tr, "http.request", "method", "PATCH", "path", path)
}

func TestSoal02ChooseTool(t *testing.T) {
	cases := []struct {
		s    Symptom
		want Tool
		why  string
	}{
		{HighCPU, CPUProfile, "CPU tinggi terus-menerus"},
		{MemoryGrowing, HeapProfile, "memori naik terus"},
		{GoroutineCountGrowing, GoroutineProfile, "jumlah goroutine naik terus"},
		{LockContention, MutexProfile, "siapa yang menahan lock terlalu lama"},
		{ChannelWaiting, BlockProfile, "di mana goroutine menunggu channel/select"},
		{PoorParallelism, ExecutionTrace, "8 worker tapi hanya 1 core sibuk"},
		{SchedulerLatency, ExecutionTrace, "goroutine runnable lama tidak dijalankan"},
		{RareLatencySpikes, FlightRecorder, "p99 melonjak sesekali, tak bisa direproduksi"},
	}
	for _, c := range cases {
		if got := ChooseTool(c.s); got != c.want {
			t.Errorf("ChooseTool(%s) = %d, mau %d", c.why, got, c.want)
		}
	}
}

func TestSoal03RunBatch(t *testing.T) {
	jobs := make([]string, 40)
	for i := range jobs {
		jobs[i] = fmt.Sprintf("job-%03d-%d", i, time.Now().UnixNano()%1000)
	}
	var mu sync.Mutex
	seen := map[string]int{}
	var cur, peak atomic.Int32
	var nilCtx atomic.Bool
	tr := record(t, func() {
		done := make(chan struct{})
		go func() {
			defer close(done)
			RunBatch(context.Background(), jobs, 4, func(ctx context.Context, job string) {
				if ctx == nil {
					nilCtx.Store(true)
				}
				n := cur.Add(1)
				for {
					p := peak.Load()
					if n <= p || peak.CompareAndSwap(p, n) {
						break
					}
				}
				time.Sleep(time.Millisecond)
				mu.Lock()
				seen[job]++
				mu.Unlock()
				cur.Add(-1)
			})
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("RunBatch tidak selesai (deadlock?)")
		}
	})
	for _, j := range jobs {
		if seen[j] != 1 {
			t.Errorf("job %s diproses %d kali, mau 1", j, seen[j])
		}
	}
	if p := peak.Load(); p > 4 {
		t.Errorf("maksimal %d job berjalan bersamaan, mau <= 4", p)
	} else if p < 2 {
		t.Errorf("hanya %d job berjalan bersamaan; pakai beberapa worker goroutine", p)
	}
	if nilCtx.Load() {
		t.Error("fn menerima ctx nil")
	}
	mustContain(t, tr, "batch", jobs[0], jobs[39])
	if !bytes.Contains(tr, []byte("job")) {
		t.Error("region \"job\" tidak ada di trace")
	}

	t.Run("tanpa job & workers 0", func(t *testing.T) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			RunBatch(context.Background(), nil, 0, func(context.Context, string) {})
			n := 0
			RunBatch(context.Background(), []string{"a", "b"}, 0, func(context.Context, string) { n++ })
			if n != 2 {
				t.Errorf("workers <= 0 harus diperlakukan sebagai 1; diproses %d", n)
			}
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("RunBatch hang")
		}
	})
}

func TestSoal04SlowDumper(t *testing.T) {
	d, err := NewSlowDumper(100*time.Millisecond, 2)
	if err != nil || d == nil {
		t.Fatalf("NewSlowDumper: %v, %v", d, err)
	}
	closed := false
	defer func() {
		if !closed {
			d.Close()
		}
	}()

	var fast bytes.Buffer
	if ok, err := d.Observe(5*time.Millisecond, &fast); ok || err != nil || fast.Len() != 0 {
		t.Errorf("request cepat: ok=%v err=%v tulis %d byte; mau false, nil, 0", ok, err, fast.Len())
	}

	// 10 request lambat bersamaan: hanya 2 dump.
	var wg sync.WaitGroup
	var dumps atomic.Int32
	bufs := make([]bytes.Buffer, 10)
	for i := range bufs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := d.Observe(time.Second, &bufs[i])
			if err != nil {
				t.Errorf("Observe error: %v", err)
			}
			if ok {
				dumps.Add(1)
				if !isTrace(bufs[i].Bytes()) {
					t.Error("dump bukan execution trace")
				}
			} else if bufs[i].Len() != 0 {
				t.Error("Observe=false tapi menulis ke w")
			}
		}()
	}
	wg.Wait()
	if n := dumps.Load(); n != 2 {
		t.Errorf("jumlah dump = %d, mau 2 (maxDumps)", n)
	}
	if ok, _ := d.Observe(100*time.Millisecond, io.Discard); ok {
		t.Error("setelah maxDumps habis, Observe harus false")
	}

	d.Close()
	closed = true
	d2, err := NewSlowDumper(time.Millisecond, 1)
	if err != nil {
		t.Fatalf("setelah Close, flight recorder baru harus bisa dimulai: %v", err)
	}
	d2.Close()
}

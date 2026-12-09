package schedlab

import (
	"fmt"
	"reflect"
	"runtime"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// selesaiDalam menjalankan fn di goroutine lain dan menggagalkan test jika fn
// tidak selesai dalam d (supaya implementasi yang salah tidak membuat test hang).
func selesaiDalam(t *testing.T, d time.Duration, nama string, fn func()) bool {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
		return true
	case <-time.After(d):
		t.Errorf("%s tidak selesai dalam %v (deadlock? menunggu sesuatu yang tidak pernah datang?)", nama, d)
		return false
	}
}

// tungguGoroutineKembali menunggu sampai jumlah goroutine kembali <= base.
func tungguGoroutineKembali(t *testing.T, base int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for runtime.NumGoroutine() > base {
		if time.Now().After(deadline) {
			t.Errorf("goroutine bocor: sebelum %d, sesudah %d", base, runtime.NumGoroutine())
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPemanasan01JalankanSemua(t *testing.T) {
	const n = 5
	var mulai, selesai atomic.Int32
	semuaMulai := make(chan struct{})
	batal := make(chan struct{})
	defer close(batal)

	fns := make([]func(), n)
	for i := range fns {
		fns[i] = func() {
			if mulai.Add(1) == n {
				close(semuaMulai)
			}
			// Setiap fungsi menunggu sampai SEMUA fungsi sudah mulai.
			// Kalau dijalankan satu per satu, fungsi pertama menunggu selamanya.
			select {
			case <-semuaMulai:
			case <-batal:
				return
			}
			time.Sleep(10 * time.Millisecond)
			selesai.Add(1)
		}
	}
	ok := selesaiDalam(t, 3*time.Second, "JalankanSemua", func() {
		JalankanSemua(fns)
		if got := selesai.Load(); got != n {
			t.Errorf("JalankanSemua return saat baru %d dari %d fungsi selesai (harus menunggu semuanya)", got, n)
		}
	})
	if !ok {
		t.Log("petunjuk: fungsi harus berjalan BERSAMAAN, masing-masing di goroutine sendiri")
	}
	selesaiDalam(t, time.Second, "JalankanSemua(nil)", func() { JalankanSemua(nil) })
}

func TestPemanasan02KuadratParalel(t *testing.T) {
	cases := []struct{ in, want []int }{
		{[]int{1, 2, 3}, []int{1, 4, 9}},
		{[]int{-4, 0, 5}, []int{16, 0, 25}},
		{[]int{7}, []int{49}},
		{[]int{}, []int{}},
		{nil, []int{}},
	}
	for _, c := range cases {
		var got []int
		selesaiDalam(t, 2*time.Second, "KuadratParalel", func() { got = KuadratParalel(c.in) })
		if len(got) != len(c.want) || (len(c.want) > 0 && !reflect.DeepEqual(got, c.want)) {
			t.Errorf("KuadratParalel(%v) = %v, mau %v", c.in, got, c.want)
		}
	}
	big := make([]int, 1000)
	for i := range big {
		big[i] = i
	}
	got := KuadratParalel(big)
	if len(got) != len(big) {
		t.Fatalf("len hasil = %d, mau %d", len(got), len(big))
	}
	for i, v := range got {
		if v != i*i {
			t.Fatalf("hasil[%d] = %d, mau %d (urutan harus sama dengan input)", i, v, i*i)
		}
	}
	if big[3] != 3 {
		t.Error("input tidak boleh diubah")
	}
}

func TestSoal01SumParalel(t *testing.T) {
	base := runtime.NumGoroutine()
	nums := make([]int, 1_000_003)
	want := 0
	for i := range nums {
		nums[i] = i%1000 - 400
		want += nums[i]
	}
	for _, w := range []int{-1, 0, 1, 2, 3, 7, 64, 2_000_000} {
		var got int
		selesaiDalam(t, 5*time.Second, fmt.Sprintf("SumParalel(workers=%d)", w), func() { got = SumParalel(nums, w) })
		if got != want {
			t.Errorf("SumParalel(1jt angka, workers=%d) = %d, mau %d", w, got, want)
		}
	}
	small := []struct {
		in      []int
		workers int
		want    int
	}{
		{[]int{1, 2, 3, 4, 5}, 2, 15},
		{[]int{1, 2, 3, 4, 5}, 10, 15},
		{[]int{42}, 0, 42},
		{[]int{}, 4, 0},
		{nil, 0, 0},
	}
	for _, c := range small {
		var got int
		selesaiDalam(t, 2*time.Second, "SumParalel", func() { got = SumParalel(c.in, c.workers) })
		if got != c.want {
			t.Errorf("SumParalel(%v, %d) = %d, mau %d", c.in, c.workers, got, c.want)
		}
	}
	tungguGoroutineKembali(t, base)
}

func TestSoal02HitungSampaiBerhenti(t *testing.T) {
	jalankan := func(t *testing.T) {
		stop := make(chan struct{})
		time.AfterFunc(30*time.Millisecond, func() { close(stop) })
		var got int
		start := time.Now()
		if !selesaiDalam(t, 3*time.Second, "HitungSampaiBerhenti", func() { got = HitungSampaiBerhenti(stop) }) {
			return
		}
		if el := time.Since(start); el < 25*time.Millisecond {
			t.Errorf("return setelah %v, padahal stop baru ditutup setelah 30ms", el)
		}
		if got <= 0 {
			t.Errorf("penghitung = %d; loop harus terus menghitung selama stop belum ditutup", got)
		}
	}
	t.Run("GOMAXPROCS normal", jalankan)
	t.Run("GOMAXPROCS=1", func(t *testing.T) {
		// Dengan satu P, goroutine timer yang menutup stop hanya bisa jalan
		// karena loop-mu di-preempt (async preemption, Go 1.14+).
		old := runtime.GOMAXPROCS(1)
		defer runtime.GOMAXPROCS(old)
		jalankan(t)
	})
	t.Run("stop sudah ditutup", func(t *testing.T) {
		stop := make(chan struct{})
		close(stop)
		selesaiDalam(t, time.Second, "HitungSampaiBerhenti(stop tertutup)", func() { HitungSampaiBerhenti(stop) })
	})
}

func TestSoal03AmbilSemua(t *testing.T) {
	// synctest memakai jam palsu: time.Sleep di dalam bubble tidak benar-benar
	// menunggu, tapi time.Now() maju persis sesuai durasi tidur.
	synctest.Test(t, func(t *testing.T) {
		const n = 1000
		ids := make([]int, n)
		for i := range ids {
			ids[i] = i * 3
		}
		var aktif, puncak atomic.Int32
		fetch := func(id int) string {
			cur := aktif.Add(1)
			for {
				p := puncak.Load()
				if cur <= p || puncak.CompareAndSwap(p, cur) {
					break
				}
			}
			time.Sleep(time.Duration(50+id%7*10) * time.Millisecond) // 50..110ms
			aktif.Add(-1)
			return fmt.Sprintf("user-%d", id)
		}
		start := time.Now()
		got := AmbilSemua(ids, fetch)
		elapsed := time.Since(start)
		// beri waktu (jam palsu) bagi fetch yang belum selesai bila AmbilSemua tidak menunggu
		defer time.Sleep(time.Second)

		if len(got) != n {
			t.Fatalf("len hasil = %d, mau %d", len(got), n)
		}
		for i, id := range ids {
			if want := fmt.Sprintf("user-%d", id); got[i] != want {
				t.Fatalf("hasil[%d] = %q, mau %q (urutan harus sama dengan ids)", i, got[i], want)
			}
		}
		if elapsed != 110*time.Millisecond {
			t.Errorf("waktu total (jam synctest) = %v, mau 110ms (fetch terlama). Sequential akan butuh ~%v",
				elapsed, time.Duration(n)*80*time.Millisecond)
		}
		if p := puncak.Load(); p != n {
			t.Errorf("puncak fetch bersamaan = %d, mau %d (satu goroutine per id)", p, n)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		if got := AmbilSemua(nil, func(int) string { return "x" }); len(got) != 0 {
			t.Errorf("AmbilSemua(nil) = %v, mau kosong", got)
		}
	})
}

func TestSoal04ParseSchedTrace(t *testing.T) {
	ok := []struct {
		line string
		want SchedStat
	}{
		{
			"SCHED 1001ms: gomaxprocs=4 idleprocs=0 threads=6 spinningthreads=0 needspinning=1 idlethreads=1 runqueue=2 [ 0 1 0 1 ] schedticks=[ 44 43 45 46 ]",
			SchedStat{1001, 4, 0, 6, 2, []int{0, 1, 0, 1}},
		},
		{
			"SCHED 0ms: gomaxprocs=2 idleprocs=1 threads=3 spinningthreads=1 idlethreads=0 runqueue=0 [ 0 0 ]",
			SchedStat{0, 2, 1, 3, 0, []int{0, 0}},
		},
		{
			"SCHED 25013ms: gomaxprocs=1 idleprocs=0 threads=12 spinningthreads=0 needspinning=0 idlethreads=4 runqueue=130 [ 256 ] schedticks=[ 9001 ]",
			SchedStat{25013, 1, 0, 12, 130, []int{256}},
		},
	}
	for _, c := range ok {
		got, err := ParseSchedTrace(c.line)
		if err != nil {
			t.Errorf("ParseSchedTrace(%q) error: %v", c.line, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParseSchedTrace(%q)\n got  %+v\n mau  %+v", c.line, got, c.want)
		}
	}
	bad := []string{
		"",
		"GC 1 @0.010s: bukan baris schedtrace",
		"SCHED 10ms: gomaxprocs=x idleprocs=0 threads=3 runqueue=0 [ 0 ]",
		"SCHED 10ms: gomaxprocs=2 idleprocs=0 threads=3 [ 0 0 ]",
		"SCHED 10ms: gomaxprocs=2 idleprocs=0 runqueue=1 threads=3 [ 0 ]",
		"SCHED 10ms: gomaxprocs=2 threads=3 runqueue=1 [ 0 0 ]",
		"SCHED 10ms: gomaxprocs=2 idleprocs=0 threads=3 runqueue=1 [ 0 x ]",
	}
	for _, line := range bad {
		if _, err := ParseSchedTrace(line); err == nil {
			t.Errorf("ParseSchedTrace(%q) harus error", line)
		}
	}
}

func newSched(nP int) *Sched {
	s := &Sched{}
	for range nP {
		s.P = append(s.P, &Proc{})
	}
	return s
}

func ambil(t *testing.T, s *Sched, p int, want int) {
	t.Helper()
	got, ok := s.FindRunnable(p)
	if want == 0 {
		if ok {
			t.Errorf("FindRunnable(%d) = %d,true; mau tidak ada goroutine", p, got)
		}
		return
	}
	if !ok || got != want {
		t.Errorf("FindRunnable(%d) = %d,%v; mau %d,true", p, got, ok, want)
	}
}

func seq(a, b int) []int {
	var out []int
	for i := a; i <= b; i++ {
		out = append(out, i)
	}
	return out
}

func TestSoal05Scheduler(t *testing.T) {
	t.Run("Spawn & runnext", func(t *testing.T) {
		s := newSched(1)
		s.Spawn(0, 1)
		s.Spawn(0, 2)
		s.Spawn(0, 3)
		if p := s.P[0]; p.RunNext != 3 || !reflect.DeepEqual(p.Local, []int{1, 2}) {
			t.Fatalf("setelah Spawn 1,2,3: RunNext=%d Local=%v; mau RunNext=3 Local=[1 2]", p.RunNext, p.Local)
		}
		ambil(t, s, 0, 3) // runnext duluan: goroutine terbaru
		ambil(t, s, 0, 1)
		ambil(t, s, 0, 2)
		ambil(t, s, 0, 0)
	})
	t.Run("local penuh → setengah ke global", func(t *testing.T) {
		s := newSched(1)
		for g := 1; g <= KapasitasLokal+2; g++ {
			s.Spawn(0, g)
		}
		p := s.P[0]
		wantGlobal := append(seq(1, KapasitasLokal/2), KapasitasLokal+1)
		if p.RunNext != KapasitasLokal+2 {
			t.Errorf("RunNext = %d, mau %d", p.RunNext, KapasitasLokal+2)
		}
		if !reflect.DeepEqual(p.Local, seq(KapasitasLokal/2+1, KapasitasLokal)) {
			t.Errorf("Local (len %d) salah; mau %d..%d", len(p.Local), KapasitasLokal/2+1, KapasitasLokal)
		}
		if !reflect.DeepEqual(s.Global, wantGlobal) {
			t.Errorf("Global (len %d) salah; mau 1..%d lalu %d", len(s.Global), KapasitasLokal/2, KapasitasLokal+1)
		}
	})
	t.Run("cek global setiap 61 tick", func(t *testing.T) {
		s := newSched(1)
		s.P[0].Local = []int{1, 2}
		s.P[0].Tick = 59
		s.Global = []int{100}
		ambil(t, s, 0, 1)   // tick 60: local
		ambil(t, s, 0, 100) // tick 61: global walau local masih ada
		ambil(t, s, 0, 2)
		if s.P[0].Tick != 62 {
			t.Errorf("Tick = %d, mau 62", s.P[0].Tick)
		}
	})
	t.Run("local kosong → global", func(t *testing.T) {
		s := newSched(2)
		s.Global = []int{5, 6}
		s.P[1].Local = []int{9}
		ambil(t, s, 0, 5) // global sebelum mencuri
		ambil(t, s, 0, 6)
		ambil(t, s, 0, 9) // baru mencuri
	})
	t.Run("work stealing setengah dari kepala", func(t *testing.T) {
		s := newSched(3)
		s.P[1].Local = []int{1, 2, 3, 4, 5}
		s.P[2].Local = []int{9}
		ambil(t, s, 0, 1)
		if !reflect.DeepEqual(s.P[0].Local, []int{2, 3}) {
			t.Errorf("Local pencuri = %v, mau [2 3]", s.P[0].Local)
		}
		if !reflect.DeepEqual(s.P[1].Local, []int{4, 5}) {
			t.Errorf("Local korban = %v, mau [4 5]", s.P[1].Local)
		}
		if !reflect.DeepEqual(s.P[2].Local, []int{9}) {
			t.Errorf("P2 tidak boleh disentuh: %v", s.P[2].Local)
		}
	})
	t.Run("stealing memutar & melewati RunNext", func(t *testing.T) {
		s := newSched(3)
		s.P[0].Local = []int{7, 8}
		s.P[1].RunNext = 4
		ambil(t, s, 2, 7) // P2 cek P0 dulu (memutar), P1 tidak punya Local
		if !reflect.DeepEqual(s.P[0].Local, []int{8}) || len(s.P[2].Local) != 0 {
			t.Errorf("P0.Local=%v P2.Local=%v; mau [8] dan []", s.P[0].Local, s.P[2].Local)
		}
		s.P[0].Local = nil
		ambil(t, s, 2, 0) // RunNext P1 tidak dicuri
		if s.P[1].RunNext != 4 {
			t.Error("RunNext korban tidak boleh dicuri")
		}
	})
}

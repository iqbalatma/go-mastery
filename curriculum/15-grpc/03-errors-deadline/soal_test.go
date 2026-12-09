package grpcerrlab

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

// ===== helper =====

func startServer(t *testing.T, register func(*grpc.Server)) *grpc.ClientConn {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	s := grpc.NewServer()
	register(s)
	go s.Serve(lis)
	t.Cleanup(s.Stop)
	cc, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.CallContentSubtype(CodecName)),
	)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() { cc.Close() })
	return cc
}

func within(t *testing.T, d time.Duration, name string, f func()) {
	t.Helper()
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		f()
	}()
	select {
	case p := <-done:
		if p != nil {
			t.Fatalf("%s panic: %v", name, p)
		}
	case <-time.After(d):
		t.Fatalf("%s tidak selesai dalam %v (macet?)", name, d)
	}
}

func codeMsg(err error) string {
	s, _ := status.FromError(err)
	return fmt.Sprintf("%s %q", s.Code(), s.Message())
}

// ===== Pemanasan =====

func TestPemanasan01HTTPStatus(t *testing.T) {
	want := map[codes.Code]int{
		codes.OK: 200, codes.Canceled: 499, codes.Unknown: 500, codes.InvalidArgument: 400,
		codes.DeadlineExceeded: 504, codes.NotFound: 404, codes.AlreadyExists: 409,
		codes.PermissionDenied: 403, codes.ResourceExhausted: 429, codes.FailedPrecondition: 400,
		codes.Aborted: 409, codes.OutOfRange: 400, codes.Unimplemented: 501, codes.Internal: 500,
		codes.Unavailable: 503, codes.DataLoss: 500, codes.Unauthenticated: 401,
		codes.Code(99): 500,
	}
	for c, w := range want {
		if got := HTTPStatus(c); got != w {
			t.Errorf("HTTPStatus(%v) = %d, mau %d", c, got, w)
		}
	}
}

func TestPemanasan02CodeOf(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want codes.Code
	}{
		{"nil", nil, codes.OK},
		{"status", status.Error(codes.NotFound, "x"), codes.NotFound},
		{"status dibungkus", fmt.Errorf("repo: %w", status.Error(codes.Unavailable, "x")), codes.Unavailable},
		{"deadline", context.DeadlineExceeded, codes.DeadlineExceeded},
		{"canceled dibungkus", fmt.Errorf("query: %w", context.Canceled), codes.Canceled},
		{"error biasa", errors.New("boom"), codes.Unknown},
	}
	for _, c := range cases {
		if got := CodeOf(c.err); got != c.want {
			t.Errorf("%s: CodeOf(%v) = %v, mau %v", c.name, c.err, got, c.want)
		}
	}
}

// ===== Soal 1 =====

func TestSoal01ToStatus(t *testing.T) {
	if err := ToStatus(nil); err != nil {
		t.Errorf("ToStatus(nil) = %v, mau nil", err)
	}
	orig := status.Error(codes.FailedPrecondition, "stok habis")
	if got := ToStatus(orig); got != orig {
		t.Errorf("error status harus dikembalikan apa adanya, dapat %v", got)
	}
	wrapped := fmt.Errorf("checkout: %w", status.Error(codes.Aborted, "konflik"))
	if got := ToStatus(wrapped); got != wrapped {
		t.Errorf("error status yang dibungkus harus dikembalikan apa adanya, dapat %v", got)
	}

	cases := []struct {
		err  error
		want string
	}{
		{ErrNotFound, `NotFound "tidak ditemukan"`},
		{fmt.Errorf("user 42: %w", ErrNotFound), `NotFound "user 42: tidak ditemukan"`},
		{fmt.Errorf("email: %w", ErrInvalidInput), `InvalidArgument "email: input tidak valid"`},
		{ErrConflict, `AlreadyExists "sudah ada"`},
		{fmt.Errorf("hapus order: %w", ErrForbidden), `PermissionDenied "hapus order: tidak diizinkan"`},
		{fmt.Errorf("db: %w", context.DeadlineExceeded), `DeadlineExceeded "db: context deadline exceeded"`},
		{context.Canceled, `Canceled "context canceled"`},
		{errors.New("pq: password authentication failed for user admin"), `Internal "internal error"`},
	}
	for _, c := range cases {
		got := ToStatus(c.err)
		if _, ok := status.FromError(got); !ok || got == nil || codeMsg(got) != c.want {
			t.Errorf("ToStatus(%v) = %v, mau status %s", c.err, got, c.want)
		}
	}
}

// ===== Soal 2 =====

func TestSoal02Budget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, cancelP := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancelP()
		start := time.Now()

		ctx, cancel, err := Budget(parent, 500*time.Millisecond, 10*time.Second)
		if err != nil || ctx == nil || cancel == nil {
			t.Fatalf("Budget(sisa 2s, reserve 500ms) = %v, %v; mau context baru", ctx, err)
		}
		defer cancel()
		if dl, ok := ctx.Deadline(); !ok || dl.Sub(start) != 1500*time.Millisecond {
			t.Errorf("deadline baru = now+%v, mau now+1.5s", dl.Sub(start))
		}

		time.Sleep(1800 * time.Millisecond) // sisa parent 200ms
		ctx2, cancel2, err := Budget(parent, 200*time.Millisecond, time.Second)
		if ctx2 != nil || cancel2 != nil || status.Code(err) != codes.DeadlineExceeded {
			t.Errorf("sisa 200ms, reserve 200ms: dapat (%v, %v); mau (nil, nil, DeadlineExceeded)", ctx2, err)
		}
		if cancel2 != nil {
			cancel2()
		}

		ctx3, cancel3, err := Budget(context.Background(), time.Second, 3*time.Second)
		if err != nil || ctx3 == nil || cancel3 == nil {
			t.Fatalf("tanpa deadline: %v", err)
		}
		if dl, ok := ctx3.Deadline(); !ok || dl.Sub(time.Now()) != 3*time.Second {
			t.Errorf("tanpa deadline: harus memakai fallback 3s, dapat %v (ok=%v)", dl.Sub(time.Now()), ok)
		}

		// pembatalan parent harus menjalar ke context hasil Budget
		p4, c4 := context.WithCancel(context.Background())
		ctx4, cancel4, err := Budget(p4, 0, time.Minute)
		if err != nil || ctx4 == nil {
			t.Fatalf("Budget: %v", err)
		}
		c4()
		synctest.Wait()
		if ctx4.Err() == nil {
			t.Error("cancel parent tidak menjalar: context hasil Budget harus turunan ctx")
		}
		cancel4()
		cancel3()
	})
}

// ===== Soal 3 =====

type fakeBackend struct {
	calls  atomic.Int32
	mu     sync.Mutex
	rid    []string
	hasDL  bool
	remain time.Duration
	slowOK chan struct{}
	once   sync.Once
}

func (b *fakeBackend) Lookup(ctx context.Context, req *LookupRequest) (*LookupReply, error) {
	b.calls.Add(1)
	md, _ := metadata.FromIncomingContext(ctx)
	dl, ok := ctx.Deadline()
	b.mu.Lock()
	b.rid = md.Get("x-request-id")
	b.hasDL = ok
	b.remain = time.Until(dl)
	b.mu.Unlock()
	switch req.Key {
	case "missing":
		return nil, status.Error(codes.NotFound, "key missing tidak ada")
	case "bad":
		return nil, status.Error(codes.InvalidArgument, "format key salah")
	case "down":
		return nil, status.Error(codes.Unavailable, "maintenance")
	case "slow":
		select {
		case <-ctx.Done():
			b.once.Do(func() { close(b.slowOK) })
			return nil, status.FromContextError(ctx.Err()).Err()
		case <-time.After(3 * time.Second):
			return &LookupReply{Value: "terlambat"}, nil
		}
	}
	return &LookupReply{Value: "nilai-" + req.Key}, nil
}

func TestSoal03DeadlinePropagation(t *testing.T) {
	be := &fakeBackend{slowOK: make(chan struct{})}
	beConn := startServer(t, func(s *grpc.Server) { s.RegisterService(&BackendServiceDesc, be) })
	feConn := startServer(t, func(s *grpc.Server) {
		s.RegisterService(&FrontendServiceDesc, &Frontend{Backend: NewBackendClient(beConn)})
	})
	fe := NewFrontendClient(feConn)

	call := func(timeout time.Duration, rid, key string) (*GetReply, error) {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if rid != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, "x-request-id", rid)
		}
		return fe.Get(ctx, &GetRequest{Key: key})
	}

	r, err := call(2*time.Second, "req-42", "a")
	if err != nil || r == nil || r.Value != "nilai-a" {
		t.Fatalf("Get(a) = %+v, %v; mau nilai-a", r, err)
	}
	be.mu.Lock()
	if len(be.rid) != 1 || be.rid[0] != "req-42" {
		t.Errorf("backend menerima x-request-id %q, mau [req-42]", be.rid)
	}
	if !be.hasDL || be.remain <= 0 || be.remain > 2*time.Second {
		t.Errorf("backend harus menerima deadline dari klien (≤2s), dapat ada=%v sisa=%v", be.hasDL, be.remain)
	}
	be.mu.Unlock()

	if _, err := call(2*time.Second, "", "a"); err != nil {
		t.Fatal(err)
	}
	be.mu.Lock()
	if len(be.rid) != 0 {
		t.Errorf("tanpa x-request-id dari klien, backend tidak boleh menerima apa pun, dapat %q", be.rid)
	}
	be.mu.Unlock()

	n := be.calls.Load()
	if _, err := call(time.Second, "", ""); status.Code(err) != codes.InvalidArgument {
		t.Errorf("key kosong: %v, mau InvalidArgument", err)
	}
	if be.calls.Load() != n {
		t.Error("key kosong tidak boleh memanggil backend")
	}

	for key, want := range map[string]string{
		"missing": `NotFound "key missing tidak ada"`,
		"down":    `Unavailable "maintenance"`,
		"bad":     `Internal "backend gagal"`,
	} {
		_, err := call(2*time.Second, "", key)
		if codeMsg(err) != want {
			t.Errorf("Get(%s): %s, mau %s", key, codeMsg(err), want)
		}
	}

	start := time.Now()
	_, err = call(200*time.Millisecond, "", "slow")
	if status.Code(err) != codes.DeadlineExceeded {
		t.Errorf("Get(slow) dengan timeout 200ms: %v, mau DeadlineExceeded", err)
	}
	select {
	case <-be.slowOK:
	case <-time.After(2 * time.Second):
		t.Fatal("backend tidak pernah melihat ctx selesai: deadline klien tidak diteruskan ke backend")
	}
	if el := time.Since(start); el > 1500*time.Millisecond {
		t.Errorf("Get(slow) butuh %v; deadline 200ms harus menghentikan seluruh rantai", el)
	}
}

// ===== Soal 4 =====

type fakeMeta struct{}

func (fakeMeta) Ping(ctx context.Context, req *PingRequest) (*PingReply, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	grpc.SetHeader(ctx, metadata.Pairs("x-server", "fake"))
	grpc.SetTrailer(ctx, metadata.Pairs("x-echo-client", "fake:"+fmt.Sprint(md.Get("x-client"))))
	if req.Fail {
		return nil, status.Error(codes.Aborted, "gagal")
	}
	return &PingReply{Message: "pong"}, nil
}

func TestSoal04HeaderTrailer(t *testing.T) {
	t.Run("server Meta.Ping", func(t *testing.T) {
		cc := startServer(t, func(s *grpc.Server) { s.RegisterService(&MetaServiceDesc, Meta{}) })
		for _, c := range []struct {
			client   string
			fail     bool
			wantEcho string
		}{
			{"budi", false, "budi"},
			{"", false, "anon"},
			{"ani", true, "ani"},
		} {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			if c.client != "" {
				ctx = metadata.AppendToOutgoingContext(ctx, "x-client", c.client)
			}
			var hdr, trl metadata.MD
			out := new(PingReply)
			err := cc.Invoke(ctx, "/lab.Meta/Ping", &PingRequest{Fail: c.fail}, out, grpc.Header(&hdr), grpc.Trailer(&trl))
			cancel()
			if c.fail {
				if codeMsg(err) != `FailedPrecondition "diminta gagal"` {
					t.Errorf("Fail=true: %s, mau FailedPrecondition \"diminta gagal\"", codeMsg(err))
				}
			} else {
				if err != nil || out.Message != "pong" {
					t.Errorf("Ping = %+v, %v; mau pong", out, err)
				}
				if v := hdr.Get("x-server"); len(v) != 1 || v[0] != "lab" {
					t.Errorf("header x-server = %q, mau [lab]", v)
				}
			}
			if v := trl.Get("x-echo-client"); len(v) != 1 || v[0] != c.wantEcho {
				t.Errorf("client=%q fail=%v: trailer x-echo-client = %q, mau [%s]", c.client, c.fail, v, c.wantEcho)
			}
		}
	})

	t.Run("client PingWithMeta", func(t *testing.T) {
		cc := startServer(t, func(s *grpc.Server) { s.RegisterService(&MetaServiceDesc, fakeMeta{}) })
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var server, echo string
		var err error
		within(t, 3*time.Second, "PingWithMeta", func() { server, echo, err = PingWithMeta(ctx, cc, "dodi", false) })
		if err != nil || server != "fake" || echo != "fake:[dodi]" {
			t.Errorf("PingWithMeta = (%q, %q, %v); mau (fake, fake:[dodi], nil)", server, echo, err)
		}
		within(t, 3*time.Second, "PingWithMeta", func() { server, echo, err = PingWithMeta(ctx, cc, "eka", true) })
		if status.Code(err) != codes.Aborted || echo != "fake:[eka]" {
			t.Errorf("PingWithMeta(fail) = (%q, %q, %v); mau error Aborted dan trailer tetap terbaca (fake:[eka])", server, echo, err)
		}
	})
}

// ===== Soal 5 =====

func TestSoal05Retry(t *testing.T) {
	pol := RetryPolicy{MaxAttempts: 4, InitialBackoff: 10 * time.Millisecond, MaxBackoff: 50 * time.Millisecond, Multiplier: 3}

	run := func(t *testing.T, ctx context.Context, p RetryPolicy, idem bool, results []error) ([]time.Duration, error) {
		start := time.Now()
		var at []time.Duration
		err := Retry(ctx, p, idem, func(context.Context) error {
			at = append(at, time.Since(start))
			if len(at) <= len(results) {
				return results[len(at)-1]
			}
			return status.Error(codes.Internal, "tak terduga")
		})
		return at, err
	}
	unav := status.Error(codes.Unavailable, "down")

	synctest.Test(t, func(t *testing.T) {
		at, err := run(t, context.Background(), pol, true, []error{unav, unav, unav, unav})
		want := []time.Duration{0, 10 * time.Millisecond, 40 * time.Millisecond, 90 * time.Millisecond}
		if fmt.Sprint(at) != fmt.Sprint(want) || err != unav {
			t.Errorf("selalu Unavailable: percobaan pada %v, err %v; mau %v dan error percobaan terakhir", at, err, want)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		at, err := run(t, context.Background(), pol, true, []error{unav, status.Error(codes.ResourceExhausted, "x"), nil})
		if len(at) != 3 || err != nil {
			t.Errorf("sukses di percobaan ke-3: %d percobaan, err %v", len(at), err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		at, err := run(t, context.Background(), pol, true, []error{fmt.Errorf("wrap: %w", status.Error(codes.Aborted, "x")), nil})
		if len(at) != 2 || err != nil {
			t.Errorf("Aborted yang dibungkus harus di-retry: %d percobaan, err %v", len(at), err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		nf := status.Error(codes.NotFound, "x")
		at, err := run(t, context.Background(), pol, true, []error{nf})
		if len(at) != 1 || err != nf {
			t.Errorf("NotFound tidak boleh di-retry: %d percobaan, err %v", len(at), err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		at, err := run(t, context.Background(), pol, false, []error{unav, nil})
		if len(at) != 1 || err != unav {
			t.Errorf("non-idempotent tidak boleh di-retry: %d percobaan, err %v", len(at), err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		at, err := run(t, context.Background(), RetryPolicy{}, true, []error{unav, nil})
		if len(at) != 1 || err != unav {
			t.Errorf("MaxAttempts 0 = 1 percobaan: dapat %d, err %v", len(at), err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer cancel()
		start := time.Now()
		at, err := run(t, ctx, pol, true, []error{unav, unav, unav, unav})
		if len(at) != 2 || status.Code(err) != codes.DeadlineExceeded || time.Since(start) != 25*time.Millisecond {
			t.Errorf("deadline 25ms: %d percobaan, err %v, selesai %v; mau 2 percobaan, DeadlineExceeded tepat saat deadline", len(at), err, time.Since(start))
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		at, err := run(t, ctx, pol, true, []error{unav})
		if len(at) != 0 || status.Code(err) != codes.Canceled {
			t.Errorf("ctx sudah dibatalkan: %d percobaan, err %v; mau 0 percobaan, Canceled", len(at), err)
		}
	})
}

// ===== Soal 6 =====

type fakeTickStream struct {
	grpc.ServerStream
	ctx  context.Context
	mu   sync.Mutex
	got  []int64
	when []time.Duration
	t0   time.Time
}

func (s *fakeTickStream) Context() context.Context { return s.ctx }
func (s *fakeTickStream) Send(t *Tick) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, t.N)
	s.when = append(s.when, time.Since(s.t0))
	return nil
}

type watchSpy struct {
	Ticker
	done chan error
}

func (w watchSpy) Watch(req *WatchRequest, s grpc.ServerStreamingServer[Tick]) error {
	err := w.Ticker.Watch(req, s)
	w.done <- err
	return err
}

func TestSoal06Cancellation(t *testing.T) {
	t.Run("deadline (jam palsu)", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
			defer cancel()
			st := &fakeTickStream{ctx: ctx, t0: time.Now()}
			err := Ticker{}.Watch(&WatchRequest{IntervalMs: 100}, st)
			if fmt.Sprint(st.got) != "[1 2 3]" || fmt.Sprint(st.when) != "[100ms 200ms 300ms]" {
				t.Errorf("tick = %v pada %v; mau [1 2 3] pada [100ms 200ms 300ms]", st.got, st.when)
			}
			if status.Code(err) != codes.DeadlineExceeded || time.Since(st.t0) != 350*time.Millisecond {
				t.Errorf("Watch selesai pada %v dengan %v; mau tepat 350ms dengan DeadlineExceeded", time.Since(st.t0), err)
			}
		})
	})
	t.Run("cancel (jam palsu)", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			st := &fakeTickStream{ctx: ctx, t0: time.Now()}
			tm := time.AfterFunc(250*time.Millisecond, cancel)
			defer tm.Stop()
			err := Ticker{}.Watch(&WatchRequest{IntervalMs: 100}, st)
			if len(st.got) != 2 || status.Code(err) != codes.Canceled || time.Since(st.t0) != 250*time.Millisecond {
				t.Errorf("cancel di 250ms: tick %v, err %v, selesai %v; mau 2 tick, Canceled, tepat 250ms", st.got, err, time.Since(st.t0))
			}
		})
	})
	t.Run("interval tidak valid", func(t *testing.T) {
		var err error
		within(t, time.Second, "Watch", func() {
			err = Ticker{}.Watch(&WatchRequest{IntervalMs: 0}, &fakeTickStream{ctx: context.Background()})
		})
		if status.Code(err) != codes.InvalidArgument {
			t.Errorf("IntervalMs 0: %v, mau InvalidArgument", err)
		}
	})
	t.Run("integrasi: klien cancel lewat gRPC", func(t *testing.T) {
		spy := watchSpy{done: make(chan error, 1)}
		cc := startServer(t, func(s *grpc.Server) { s.RegisterService(&TickerServiceDesc, spy) })
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		st, err := NewTickerClient(cc).Watch(ctx, &WatchRequest{IntervalMs: 10})
		if err != nil {
			t.Fatal(err)
		}
		for i := int64(1); i <= 2; i++ {
			tk, err := st.Recv()
			if err != nil || tk.N != i {
				t.Fatalf("tick ke-%d = %v, %v", i, tk, err)
			}
		}
		cancel()
		if _, err := st.Recv(); status.Code(err) != codes.Canceled {
			t.Errorf("klien setelah cancel: %v, mau Canceled", err)
		}
		select {
		case err := <-spy.done:
			if status.Code(err) != codes.Canceled {
				t.Errorf("handler server mengembalikan %v, mau Canceled", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("handler server masih berjalan 2 detik setelah klien cancel")
		}
	})
}

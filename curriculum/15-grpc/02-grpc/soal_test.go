package grpclab

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"reflect"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

// ===== helper =====

func startServer(t *testing.T, opts []grpc.ServerOption, register func(*grpc.Server)) *bufconn.Listener {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	s := grpc.NewServer(opts...)
	register(s)
	go s.Serve(lis)
	t.Cleanup(s.Stop)
	return lis
}

func testConn(t *testing.T, lis *bufconn.Listener, opts ...grpc.DialOption) *grpc.ClientConn {
	t.Helper()
	base := []grpc.DialOption{
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.CallContentSubtype(CodecName)),
	}
	cc, err := grpc.NewClient("passthrough:///bufnet", append(base, opts...)...)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() { cc.Close() })
	return cc
}

func tctx(t *testing.T, d time.Duration) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

// within menjalankan f dengan batas waktu supaya kode yang macet tidak membuat test hang.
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

// echoDesc: service uji "lab.Echo" yang mengembalikan nama + metadata yang diterima.
type echoServer interface{}

func echoHandler(_ any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error) {
	in := new(HelloRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	h := func(ctx context.Context, req any) (any, error) {
		r := req.(*HelloRequest)
		if r.Name == "panic" {
			panic("boom")
		}
		md, _ := metadata.FromIncomingContext(ctx)
		return &HelloReply{Message: fmt.Sprintf("%s|ct=%v|auth=%v|rid=%v", r.Name, md.Get("content-type"), md.Get("authorization"), md.Get("x-request-id"))}, nil
	}
	if ic == nil {
		return h(ctx, in)
	}
	return ic(ctx, in, &grpc.UnaryServerInfo{FullMethod: "/lab.Echo/Echo"}, h)
}

var echoDesc = grpc.ServiceDesc{
	ServiceName: "lab.Echo",
	HandlerType: (*echoServer)(nil),
	Methods:     []grpc.MethodDesc{{MethodName: "Echo", Handler: echoHandler}},
}

func callEcho(ctx context.Context, cc grpc.ClientConnInterface, name string, opts ...grpc.CallOption) (string, error) {
	out := new(HelloReply)
	err := cc.Invoke(ctx, "/lab.Echo/Echo", &HelloRequest{Name: name}, out, opts...)
	return out.Message, err
}

// fakeCalc adalah implementasi CalculatorServer milik test, untuk menguji kode client-mu.
type fakeCalc struct{}

func (fakeCalc) Range(req *RangeRequest, s grpc.ServerStreamingServer[Number]) error {
	if req.From < 0 {
		return status.Error(codes.InvalidArgument, "from negatif")
	}
	for v := req.From; v <= req.To; v++ {
		if err := s.Send(&Number{Value: v}); err != nil {
			return err
		}
	}
	return nil
}

func (fakeCalc) Sum(s grpc.ClientStreamingServer[Number, SumReply]) error {
	var r SumReply
	for {
		n, err := s.Recv()
		if err == io.EOF {
			return s.SendAndClose(&r)
		}
		if err != nil {
			return err
		}
		r.Total += n.Value
		r.Count++
	}
}

func (fakeCalc) RunningTotal(s grpc.BidiStreamingServer[Number, Number]) error {
	var total int64
	for {
		n, err := s.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		total += n.Value
		if err := s.Send(&Number{Value: total}); err != nil {
			return err
		}
	}
}

func calcConn(t *testing.T, impl CalculatorServer, opts ...grpc.ServerOption) *CalculatorClient {
	lis := startServer(t, opts, func(s *grpc.Server) { s.RegisterService(&CalculatorServiceDesc, impl) })
	return NewCalculatorClient(testConn(t, lis))
}

// ===== Pemanasan =====

func TestPemanasan01EncodeFrame(t *testing.T) {
	cases := []struct {
		in   []byte
		want []byte
	}{
		{[]byte("hi"), []byte{0, 0, 0, 0, 2, 'h', 'i'}},
		{nil, []byte{0, 0, 0, 0, 0}},
		{bytes.Repeat([]byte{'x'}, 300), append([]byte{0, 0, 0, 1, 44}, bytes.Repeat([]byte{'x'}, 300)...)},
		{bytes.Repeat([]byte{'y'}, 70000), append([]byte{0, 0, 1, 0x11, 0x70}, bytes.Repeat([]byte{'y'}, 70000)...)},
	}
	for _, c := range cases {
		got := EncodeFrame(c.in)
		if !bytes.Equal(got, c.want) {
			n := min(len(got), 8)
			t.Errorf("EncodeFrame(%d byte): dapat %d byte, awal % x; mau %d byte, awal % x", len(c.in), len(got), got[:n], len(c.want), c.want[:min(len(c.want), 8)])
		}
	}
}

func TestPemanasan02DecodeFrames(t *testing.T) {
	stream := []byte{0, 0, 0, 0, 2, 'h', 'i', 0, 0, 0, 0, 0, 1, 0, 0, 0, 3, 'a', 'b', 'c'}
	got, err := DecodeFrames(stream)
	want := [][]byte{[]byte("hi"), {}, []byte("abc")}
	if err != nil || len(got) != len(want) {
		t.Fatalf("DecodeFrames = %q, %v; mau %q, nil", got, err, want)
	}
	for i := range want {
		if !bytes.Equal(got[i], want[i]) || got[i] == nil {
			t.Errorf("pesan[%d] = %q, mau %q (non-nil)", i, got[i], want[i])
		}
	}
	if got, err := DecodeFrames(nil); got != nil || err != nil {
		t.Errorf("DecodeFrames(nil) = %q, %v; mau nil, nil", got, err)
	}
	bad := map[string][]byte{
		"header terpotong":      {0, 0, 0},
		"panjang > data":        {0, 0, 0, 0, 5, 'a', 'b'},
		"frame kedua terpotong": {0, 0, 0, 0, 1, 'a', 0, 0},
		"flag tidak sah":        {2, 0, 0, 0, 1, 'a'},
	}
	for name, b := range bad {
		got, err := DecodeFrames(b)
		if !errors.Is(err, ErrBadFrame) || got != nil {
			t.Errorf("%s: DecodeFrames(% x) = %q, %v; mau nil, ErrBadFrame", name, b, got, err)
		}
	}
	// round-trip dengan EncodeFrame
	var buf []byte
	msgs := []string{"satu", "", "tiga"}
	for _, m := range msgs {
		buf = append(buf, EncodeFrame([]byte(m))...)
	}
	if got, err := DecodeFrames(buf); err != nil || len(got) != 3 || string(got[0]) != "satu" || string(got[2]) != "tiga" {
		t.Errorf("round-trip EncodeFrame→DecodeFrames gagal: %q, %v", got, err)
	}
}

// ===== Soal 1 =====

func TestSoal01Dial(t *testing.T) {
	lis := startServer(t, nil, func(s *grpc.Server) { s.RegisterService(&echoDesc, nil) })
	var called sync.WaitGroup
	called.Add(1)
	var once sync.Once
	ic := grpc.WithUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		once.Do(called.Done)
		return invoker(ctx, method, req, reply, cc, opts...)
	})
	var cc *grpc.ClientConn
	var err error
	within(t, 3*time.Second, "Dial", func() { cc, err = Dial(lis, ic) })
	if err != nil || cc == nil {
		t.Fatalf("Dial = %v, %v; mau *ClientConn, nil", cc, err)
	}
	defer cc.Close()
	if cc.Target() != "passthrough:///bufnet" {
		t.Errorf("Target() = %q, mau passthrough:///bufnet", cc.Target())
	}
	msg, err := callEcho(tctx(t, 3*time.Second), cc, "budi")
	if err != nil {
		t.Fatalf("panggilan lewat koneksi Dial gagal: %v", err)
	}
	if want := "budi|ct=[application/grpc+" + CodecName + "]|auth=[]|rid=[]"; msg != want {
		t.Errorf("server menerima %q, mau %q (codec JSON harus jadi default)", msg, want)
	}
	done := make(chan struct{})
	go func() { called.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Error("DialOption tambahan dari pemanggil (interceptor) tidak dipasang")
	}
}

// ===== Soal 2 =====

func TestSoal02Greeter(t *testing.T) {
	ctx := tctx(t, 5*time.Second)
	if r, err := (Greeter{}).SayHello(ctx, &HelloRequest{Name: "Ani"}); err != nil || r == nil || r.Message != "Halo, Ani!" {
		t.Errorf("Greeter.SayHello(Ani) = %+v, %v; mau Halo, Ani!", r, err)
	}
	if r, err := (Greeter{}).SayHello(ctx, &HelloRequest{}); err != nil || r == nil || r.Message != "Halo, teman!" {
		t.Errorf("Greeter.SayHello(\"\") = %+v, %v; mau Halo, teman!", r, err)
	}

	sd := GreeterServiceDesc()
	if sd.ServiceName != "lab.Greeter" {
		t.Fatalf("ServiceName = %q, mau lab.Greeter", sd.ServiceName)
	}
	if sd.HandlerType == nil || reflect.TypeOf(sd.HandlerType).Kind() != reflect.Pointer ||
		reflect.TypeOf(sd.HandlerType).Elem() != reflect.TypeOf((*GreeterServer)(nil)).Elem() {
		t.Fatalf("HandlerType harus (*GreeterServer)(nil), dapat %T", sd.HandlerType)
	}
	if len(sd.Methods) != 1 || sd.Methods[0].MethodName != "SayHello" || sd.Methods[0].Handler == nil || len(sd.Streams) != 0 {
		t.Fatalf("butuh tepat satu MethodDesc SayHello dengan Handler, dapat %+v", sd.Methods)
	}

	// handler dipanggil langsung tanpa interceptor
	dec := func(v any) error { v.(*HelloRequest).Name = "Dodi"; return nil }
	var out any
	var herr error
	within(t, 2*time.Second, "Handler", func() { out, herr = sd.Methods[0].Handler(Greeter{}, ctx, dec, nil) })
	if r, ok := out.(*HelloReply); herr != nil || !ok || r.Message != "Halo, Dodi!" {
		t.Errorf("Handler(tanpa interceptor) = %#v, %v", out, herr)
	}

	var mu sync.Mutex
	var seen []string
	rec := func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		mu.Lock()
		seen = append(seen, info.FullMethod)
		mu.Unlock()
		return h(ctx, req)
	}
	lis := startServer(t, []grpc.ServerOption{grpc.UnaryInterceptor(rec)}, func(s *grpc.Server) { s.RegisterService(&sd, Greeter{}) })
	cc := testConn(t, lis)

	raw := new(HelloReply)
	if err := cc.Invoke(ctx, "/lab.Greeter/SayHello", &HelloRequest{Name: "Eka"}, raw); err != nil || raw.Message != "Halo, Eka!" {
		t.Errorf("Invoke lewat ServiceDesc-mu = %+v, %v", raw, err)
	}
	var got string
	var err error
	within(t, 3*time.Second, "SayHello (client)", func() { got, err = SayHello(ctx, cc, "Fajar") })
	if err != nil || got != "Halo, Fajar!" {
		t.Errorf("SayHello(client, Fajar) = %q, %v", got, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 || seen[0] != "/lab.Greeter/SayHello" {
		t.Errorf("interceptor server melihat %q; handler harus memanggil SayHello lewat interceptor dengan FullMethod /lab.Greeter/SayHello", seen)
	}
}

// ===== Soal 3 =====

type rangeSpy struct {
	Calculator
	done chan error
}

func (r rangeSpy) Range(req *RangeRequest, s grpc.ServerStreamingServer[Number]) error {
	err := r.Calculator.Range(req, s)
	r.done <- err
	return err
}

func TestSoal03Range(t *testing.T) {
	spy := rangeSpy{done: make(chan error, 10)}
	c := calcConn(t, spy)

	collect := func(from, to int64) ([]int64, error) {
		ctx := tctx(t, 3*time.Second)
		st, err := c.Range(ctx, &RangeRequest{From: from, To: to})
		if err != nil {
			return nil, err
		}
		var out []int64
		for {
			n, err := st.Recv()
			if err == io.EOF {
				return out, nil
			}
			if err != nil {
				return out, err
			}
			out = append(out, n.Value)
		}
	}
	if got, err := collect(3, 7); err != nil || !reflect.DeepEqual(got, []int64{3, 4, 5, 6, 7}) {
		t.Errorf("Range(3..7) = %v, %v; mau [3 4 5 6 7]", got, err)
	}
	if got, err := collect(-2, -2); err != nil || !reflect.DeepEqual(got, []int64{-2}) {
		t.Errorf("Range(-2..-2) = %v, %v; mau [-2]", got, err)
	}
	if got, err := collect(5, 1); err != nil || len(got) != 0 {
		t.Errorf("Range(5..1) = %v, %v; mau kosong", got, err)
	}
	for len(spy.done) > 0 {
		<-spy.done
	}

	t.Run("berhenti saat klien membatalkan", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		st, err := c.Range(ctx, &RangeRequest{From: 1, To: 1 << 40})
		if err != nil {
			t.Fatal(err)
		}
		for range 3 {
			if _, err := st.Recv(); err != nil {
				t.Fatalf("Recv: %v", err)
			}
		}
		cancel()
		select {
		case err := <-spy.done:
			if err == nil {
				t.Error("Range harus mengembalikan error setelah klien membatalkan, dapat nil")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("handler Range masih berjalan 3 detik setelah klien membatalkan")
		}
	})

	t.Run("CollectRange (client)", func(t *testing.T) {
		fc := calcConn(t, fakeCalc{})
		ctx := tctx(t, 3*time.Second)
		var got []int64
		var err error
		within(t, 3*time.Second, "CollectRange", func() { got, err = CollectRange(ctx, fc, 1, 4) })
		if err != nil || !reflect.DeepEqual(got, []int64{1, 2, 3, 4}) {
			t.Errorf("CollectRange(1,4) = %v, %v", got, err)
		}
		within(t, 3*time.Second, "CollectRange", func() { got, err = CollectRange(ctx, fc, -1, 4) })
		if status.Code(err) != codes.InvalidArgument {
			t.Errorf("CollectRange(-1,4): error = %v, mau status InvalidArgument dari server", err)
		}
	})
}

// ===== Soal 4 =====

func TestSoal04ClientAndBidiStreaming(t *testing.T) {
	c := calcConn(t, Calculator{})

	t.Run("Sum (server)", func(t *testing.T) {
		for _, n := range []int64{0, 1, 100} {
			ctx := tctx(t, 3*time.Second)
			st, err := c.Sum(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for i := int64(1); i <= n; i++ {
				if err := st.Send(&Number{Value: i}); err != nil {
					t.Fatalf("Send: %v", err)
				}
			}
			r, err := st.CloseAndRecv()
			if err != nil || r == nil || r.Total != n*(n+1)/2 || r.Count != n {
				t.Errorf("Sum(1..%d) = %+v, %v; mau Total=%d Count=%d", n, r, err, n*(n+1)/2, n)
			}
		}
	})

	t.Run("RunningTotal (server) membalas setiap pesan", func(t *testing.T) {
		ctx := tctx(t, 3*time.Second)
		st, err := c.RunningTotal(ctx)
		if err != nil {
			t.Fatal(err)
		}
		// lockstep: kirim satu, tunggu balasan satu. Server yang menunggu semua input dulu akan timeout.
		want := []int64{1, 3, 6, 10, 5}
		for i, v := range []int64{1, 2, 3, 4, -5} {
			if err := st.Send(&Number{Value: v}); err != nil {
				t.Fatalf("Send: %v", err)
			}
			n, err := st.Recv()
			if err != nil || n.Value != want[i] {
				t.Fatalf("balasan ke-%d = %v, %v; mau %d", i, n, err, want[i])
			}
		}
		if err := st.CloseSend(); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Recv(); err != io.EOF {
			t.Errorf("setelah CloseSend, Recv harus io.EOF (handler return nil), dapat %v", err)
		}
	})

	fc := calcConn(t, fakeCalc{})
	t.Run("SumAll (client)", func(t *testing.T) {
		ctx := tctx(t, 3*time.Second)
		var r *SumReply
		var err error
		within(t, 3*time.Second, "SumAll", func() { r, err = SumAll(ctx, fc, []int64{4, 5, 6}) })
		if err != nil || r == nil || r.Total != 15 || r.Count != 3 {
			t.Errorf("SumAll([4 5 6]) = %+v, %v", r, err)
		}
		within(t, 3*time.Second, "SumAll", func() { r, err = SumAll(ctx, fc, nil) })
		if err != nil || r == nil || r.Total != 0 || r.Count != 0 {
			t.Errorf("SumAll(nil) = %+v, %v", r, err)
		}
	})
	t.Run("RunningTotals (client)", func(t *testing.T) {
		ctx := tctx(t, 5*time.Second)
		nums := make([]int64, 500)
		want := make([]int64, 500)
		var tot int64
		for i := range nums {
			nums[i] = int64(i % 7)
			tot += nums[i]
			want[i] = tot
		}
		var got []int64
		var err error
		within(t, 5*time.Second, "RunningTotals", func() { got, err = RunningTotals(ctx, fc, nums) })
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("RunningTotals(500 angka): err=%v, len=%d, mau len 500 dengan total kumulatif", err, len(got))
		}
		within(t, 3*time.Second, "RunningTotals", func() { got, err = RunningTotals(ctx, fc, nil) })
		if err != nil || len(got) != 0 {
			t.Errorf("RunningTotals(nil) = %v, %v; mau kosong", got, err)
		}
	})
}

// ===== Soal 5 =====

func TestSoal05UnaryInterceptor(t *testing.T) {
	rec, auth, bearer := RecoveryUnary(), AuthUnary("s3cret"), BearerToken("s3cret")
	if rec == nil || auth == nil || bearer == nil {
		t.Fatal("RecoveryUnary/AuthUnary/BearerToken masih mengembalikan nil")
	}
	info := &grpc.UnaryServerInfo{FullMethod: "/lab.Echo/Echo"}

	t.Run("recovery", func(t *testing.T) {
		var resp any
		var err error
		within(t, 2*time.Second, "RecoveryUnary", func() {
			resp, err = rec(context.Background(), "req", info, func(context.Context, any) (any, error) { panic("boom") })
		})
		if s, _ := status.FromError(err); resp != nil || s.Code() != codes.Internal || s.Message() != "panic: boom" {
			t.Errorf("panic → (%v, %v); mau (nil, Internal \"panic: boom\")", resp, err)
		}
		within(t, 2*time.Second, "RecoveryUnary", func() {
			resp, err = rec(context.Background(), "req", info, func(_ context.Context, r any) (any, error) {
				return r.(string) + "!", status.Error(codes.NotFound, "x")
			})
		})
		if resp != "req!" || status.Code(err) != codes.NotFound {
			t.Errorf("tanpa panic, hasil handler harus diteruskan apa adanya, dapat (%v, %v)", resp, err)
		}
	})

	t.Run("auth", func(t *testing.T) {
		cases := []struct {
			name   string
			md     metadata.MD
			method string
			ok     bool
		}{
			{"tanpa metadata", nil, "/lab.Echo/Echo", false},
			{"token salah", metadata.Pairs("authorization", "Bearer salah"), "/lab.Echo/Echo", false},
			{"tanpa Bearer", metadata.Pairs("authorization", "s3cret"), "/lab.Echo/Echo", false},
			{"huruf kecil", metadata.Pairs("authorization", "bearer s3cret"), "/lab.Echo/Echo", false},
			{"benar", metadata.Pairs("authorization", "Bearer s3cret"), "/lab.Echo/Echo", true},
			{"health tanpa token", nil, "/grpc.health.v1.Health/Check", true},
		}
		for _, c := range cases {
			ctx := context.Background()
			if c.md != nil {
				ctx = metadata.NewIncomingContext(ctx, c.md)
			}
			called := false
			var err error
			within(t, 2*time.Second, "AuthUnary", func() {
				_, err = auth(ctx, nil, &grpc.UnaryServerInfo{FullMethod: c.method}, func(context.Context, any) (any, error) {
					called = true
					return "ok", nil
				})
			})
			if c.ok && (err != nil || !called) {
				t.Errorf("%s: harus lolos, dapat err=%v called=%v", c.name, err, called)
			}
			if !c.ok && (status.Code(err) != codes.Unauthenticated || called) {
				t.Errorf("%s: harus Unauthenticated tanpa memanggil handler, dapat err=%v called=%v", c.name, err, called)
			}
		}
	})

	t.Run("integrasi: chain + client interceptor", func(t *testing.T) {
		lis := startServer(t, []grpc.ServerOption{grpc.ChainUnaryInterceptor(rec, auth)}, func(s *grpc.Server) { s.RegisterService(&echoDesc, nil) })
		withTok := testConn(t, lis, grpc.WithUnaryInterceptor(bearer))
		noTok := testConn(t, lis)
		ctx := tctx(t, 3*time.Second)

		if _, err := callEcho(ctx, noTok, "a"); status.Code(err) != codes.Unauthenticated {
			t.Errorf("tanpa token: %v, mau Unauthenticated", err)
		}
		octx := metadata.AppendToOutgoingContext(ctx, "x-request-id", "r-1")
		msg, err := callEcho(octx, withTok, "b")
		if want := "b|ct=[application/grpc+" + CodecName + "]|auth=[Bearer s3cret]|rid=[r-1]"; err != nil || msg != want {
			t.Errorf("dengan BearerToken: %q, %v; mau %q (metadata lain harus tetap terkirim)", msg, err, want)
		}
		if _, err := callEcho(ctx, withTok, "panic"); status.Code(err) != codes.Internal {
			t.Errorf("handler panic: %v, mau Internal", err)
		}
		if _, err := callEcho(ctx, withTok, "c"); err != nil {
			t.Errorf("server harus tetap hidup setelah panic: %v", err)
		}
	})
}

// ===== Soal 6 =====

type ctxStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s ctxStream) Context() context.Context { return s.ctx }

func TestSoal06StreamInterceptor(t *testing.T) {
	type rep struct {
		method     string
		recv, sent int
	}
	reports := make(chan rep, 10)
	authS := AuthStream("tok")
	count := CountingStream(func(m string, r, s int) { reports <- rep{m, r, s} })
	if authS == nil || count == nil {
		t.Fatal("AuthStream/CountingStream masih mengembalikan nil")
	}

	t.Run("auth langsung", func(t *testing.T) {
		for _, c := range []struct {
			md     metadata.MD
			method string
			ok     bool
		}{
			{nil, "/lab.Calculator/Range", false},
			{metadata.Pairs("authorization", "Bearer x"), "/lab.Calculator/Range", false},
			{metadata.Pairs("authorization", "Bearer tok"), "/lab.Calculator/Range", true},
			{nil, "/grpc.health.v1.Health/Watch", true},
		} {
			ctx := context.Background()
			if c.md != nil {
				ctx = metadata.NewIncomingContext(ctx, c.md)
			}
			called := false
			var err error
			within(t, 2*time.Second, "AuthStream", func() {
				err = authS(nil, ctxStream{ctx: ctx}, &grpc.StreamServerInfo{FullMethod: c.method}, func(any, grpc.ServerStream) error {
					called = true
					return nil
				})
			})
			if c.ok != (err == nil && called) || (!c.ok && status.Code(err) != codes.Unauthenticated) {
				t.Errorf("md=%v method=%s: err=%v called=%v, mau lolos=%v", c.md, c.method, err, called, c.ok)
			}
		}
	})

	c := calcConn(t, fakeCalc{}, grpc.ChainStreamInterceptor(authS, count))
	wait := func() rep {
		select {
		case r := <-reports:
			return r
		case <-time.After(3 * time.Second):
			t.Fatal("report tidak dipanggil")
			return rep{}
		}
	}

	t.Run("tanpa token ditolak", func(t *testing.T) {
		st, err := c.Range(tctx(t, 3*time.Second), &RangeRequest{From: 1, To: 3})
		if err == nil {
			_, err = st.Recv()
		}
		if status.Code(err) != codes.Unauthenticated {
			t.Errorf("tanpa token: %v, mau Unauthenticated", err)
		}
	})

	ctx := metadata.AppendToOutgoingContext(tctx(t, 3*time.Second), "authorization", "Bearer tok")

	t.Run("hitung server streaming", func(t *testing.T) {
		st, err := c.Range(ctx, &RangeRequest{From: 1, To: 4})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for {
			if _, err := st.Recv(); err != nil {
				if err != io.EOF {
					t.Fatalf("Recv: %v", err)
				}
				break
			}
			n++
		}
		if r := wait(); n != 4 || r != (rep{"/lab.Calculator/Range", 1, 4}) {
			t.Errorf("Range 1..4: klien terima %d, report %+v; mau 4 dan {/lab.Calculator/Range 1 4}", n, r)
		}
	})

	t.Run("hitung bidi", func(t *testing.T) {
		st, err := c.RunningTotal(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for i := range 3 {
			if err := st.Send(&Number{Value: int64(i)}); err != nil {
				t.Fatal(err)
			}
			if _, err := st.Recv(); err != nil {
				t.Fatal(err)
			}
		}
		st.CloseSend()
		if _, err := st.Recv(); err != io.EOF {
			t.Fatalf("akhir stream: %v", err)
		}
		if r := wait(); r != (rep{"/lab.Calculator/RunningTotal", 3, 3}) {
			t.Errorf("report = %+v, mau {/lab.Calculator/RunningTotal 3 3}", r)
		}
	})
}

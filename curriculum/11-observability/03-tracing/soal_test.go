package tracinglab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// aman menjalankan f dan mengubah panic menjadi kegagalan test.
func aman(t *testing.T, f func()) (ok bool) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v (fungsi belum diimplementasikan?)", r)
			ok = false
		}
	}()
	f()
	return true
}

// setup membuat TracerProvider SDK yang merekam setiap span yang selesai.
func setup(t *testing.T) (trace.Tracer, *tracetest.SpanRecorder) {
	t.Helper()
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr), sdktrace.WithSampler(sdktrace.AlwaysSample()))
	t.Cleanup(func() { tp.Shutdown(context.Background()) })
	return tp.Tracer("tracinglab-test"), sr
}

func byName(spans []sdktrace.ReadOnlySpan) map[string]sdktrace.ReadOnlySpan {
	m := map[string]sdktrace.ReadOnlySpan{}
	for _, s := range spans {
		m[s.Name()] = s
	}
	return m
}

func attrs(s sdktrace.ReadOnlySpan) map[attribute.Key]attribute.Value {
	m := map[attribute.Key]attribute.Value{}
	for _, kv := range s.Attributes() {
		m[kv.Key] = kv.Value
	}
	return m
}

func TestPemanasan01ProcessOrder(t *testing.T) {
	tr, sr := setup(t)
	aman(t, func() { ProcessOrder(context.Background(), tr, "A-1") })
	ended := sr.Ended()
	if len(sr.Started()) != len(ended) {
		t.Errorf("ada span yang tidak di-End: started %d, ended %d", len(sr.Started()), len(ended))
	}
	if len(ended) != 3 {
		t.Fatalf("mau 3 span selesai, dapat %d", len(ended))
	}
	m := byName(ended)
	root, v, s := m["process_order"], m["validate"], m["save"]
	if root == nil || v == nil || s == nil {
		t.Fatalf("nama span harus process_order, validate, save; dapat %v", m)
	}
	if root.Parent().IsValid() {
		t.Error("process_order harus root span (ctx awal tanpa span)")
	}
	if got := attrs(root)["order.id"]; got.AsString() != "A-1" {
		t.Errorf("atribut order.id = %q, mau A-1", got.Emit())
	}
	for _, c := range []sdktrace.ReadOnlySpan{v, s} {
		if c.Parent().SpanID() != root.SpanContext().SpanID() {
			t.Errorf("%s harus anak langsung process_order", c.Name())
		}
		if c.SpanContext().TraceID() != root.SpanContext().TraceID() {
			t.Errorf("%s harus satu trace dengan process_order", c.Name())
		}
	}
	if !v.StartTime().Before(s.StartTime()) && !v.StartTime().Equal(s.StartTime()) {
		t.Error("validate harus dimulai sebelum save")
	}
}

func TestPemanasan02IDs(t *testing.T) {
	tr, _ := setup(t)
	ctx, span := tr.Start(context.Background(), "x")
	defer span.End()
	var tid, sid string
	aman(t, func() { tid, sid = IDs(ctx) })
	if tid != span.SpanContext().TraceID().String() || sid != span.SpanContext().SpanID().String() {
		t.Errorf("IDs = %q %q, mau %s %s", tid, sid, span.SpanContext().TraceID(), span.SpanContext().SpanID())
	}
	if len(tid) != 32 || len(sid) != 16 {
		t.Errorf("panjang trace/span ID = %d/%d, mau 32/16", len(tid), len(sid))
	}
	aman(t, func() { tid, sid = IDs(context.Background()) })
	if tid != "" || sid != "" {
		t.Errorf("tanpa span: IDs = %q %q, mau \"\" \"\"", tid, sid)
	}
}

func TestSoal01Traceparent(t *testing.T) {
	ok := map[string]Traceparent{
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01": {"4bf92f3577b34da6a3ce929d0e0e4736", "00f067aa0ba902b7", true},
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00": {"4bf92f3577b34da6a3ce929d0e0e4736", "00f067aa0ba902b7", false},
		"00-0000000000000000000000000000000a-000000000000000b-03": {"0000000000000000000000000000000a", "000000000000000b", true},
		"00-0000000000000000000000000000000a-000000000000000b-02": {"0000000000000000000000000000000a", "000000000000000b", false},
	}
	for in, want := range ok {
		var got Traceparent
		var err error
		aman(t, func() { got, err = ParseTraceparent(in) })
		if err != nil || got != want {
			t.Errorf("ParseTraceparent(%q) = %+v, %v; mau %+v", in, got, err, want)
		}
	}
	bad := []string{
		"",
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7",       // flags hilang
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01-xx", // terlalu panjang
		"00_4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",    // pemisah salah
		"00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01",    // huruf besar
		"00-4bf92f3577b34da6a3ce929d0e0e473g-00f067aa0ba902b7-01",    // bukan hex
		"00-00000000000000000000000000000000-00f067aa0ba902b7-01",    // trace-id nol
		"00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01",    // parent-id nol
		"01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",    // version lain
		"ff-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",    // version terlarang
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-0z",    // flags bukan hex
	}
	for _, in := range bad {
		var err error
		ran := aman(t, func() { _, err = ParseTraceparent(in) })
		if ran && !errors.Is(err, ErrTraceparent) {
			t.Errorf("ParseTraceparent(%q) err = %v, mau ErrTraceparent", in, err)
		}
	}

	var s string
	aman(t, func() { s = Traceparent{"4bf92f3577b34da6a3ce929d0e0e4736", "00f067aa0ba902b7", true}.String() })
	if s != "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" {
		t.Errorf("String() = %q", s)
	}
	aman(t, func() { s = Traceparent{"4bf92f3577b34da6a3ce929d0e0e4736", "00f067aa0ba902b7", false}.String() })
	if !strings.HasSuffix(s, "-00") {
		t.Errorf("String() tidak sampled = %q, mau akhiran -00", s)
	}

	// Konsisten dengan propagator OpenTelemetry.
	tr, _ := setup(t)
	ctx, span := tr.Start(context.Background(), "x")
	defer span.End()
	h := http.Header{}
	propagation.TraceContext{}.Inject(ctx, propagation.HeaderCarrier(h))
	var got Traceparent
	var err error
	aman(t, func() { got, err = ParseTraceparent(h.Get("traceparent")) })
	if err != nil || got.TraceID != span.SpanContext().TraceID().String() || got.ParentID != span.SpanContext().SpanID().String() || !got.Sampled {
		t.Errorf("header dari otel %q → %+v, %v", h.Get("traceparent"), got, err)
	}
}

func TestSoal02Charge(t *testing.T) {
	tr, sr := setup(t)
	ctx := context.Background()

	var called bool
	var err error
	aman(t, func() {
		err = Charge(ctx, tr, 150000, func(ctx context.Context) error {
			called = true
			_, s := tr.Start(ctx, "gateway.call")
			s.End()
			return nil
		})
	})
	if err != nil || !called {
		t.Fatalf("sukses: err = %v, gw dipanggil = %v", err, called)
	}
	m := byName(sr.Ended())
	pay, gwSpan := m["payment.charge"], m["gateway.call"]
	if pay == nil {
		t.Fatalf("span payment.charge tidak ditemukan (atau belum di-End): %v", m)
	}
	if pay.SpanKind() != trace.SpanKindClient {
		t.Errorf("kind = %v, mau client", pay.SpanKind())
	}
	if v := attrs(pay)["payment.amount"]; v.Type() != attribute.INT64 || v.AsInt64() != 150000 {
		t.Errorf("payment.amount = %v (%v), mau int 150000", v.Emit(), v.Type())
	}
	if pay.Status().Code != codes.Unset {
		t.Errorf("sukses: status = %v, mau Unset", pay.Status().Code)
	}
	if gwSpan == nil || gwSpan.Parent().SpanID() != pay.SpanContext().SpanID() {
		t.Error("gw harus menerima ctx yang membawa span payment.charge (span di dalam gw jadi anaknya)")
	}

	sr.Reset()
	boom := errors.New("gateway timeout")
	aman(t, func() { err = Charge(ctx, tr, 1000, func(context.Context) error { return boom }) })
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, mau error dari gw", err)
	}
	if spans := sr.Ended(); len(spans) != 1 {
		t.Fatalf("mau 1 span, dapat %d", len(spans))
	} else {
		s := spans[0]
		if s.Status().Code != codes.Error || s.Status().Description != "gateway timeout" {
			t.Errorf("status = %+v, mau Error \"gateway timeout\"", s.Status())
		}
		if len(s.Events()) != 1 || s.Events()[0].Name != "exception" {
			t.Errorf("mau satu event exception dari RecordError, dapat %v", s.Events())
		}
	}

	sr.Reset()
	called = false
	aman(t, func() { err = Charge(ctx, tr, 0, func(context.Context) error { called = true; return nil }) })
	if !errors.Is(err, ErrInvalidAmount) || called {
		t.Errorf("amount 0: err = %v, gw dipanggil = %v; mau ErrInvalidAmount tanpa memanggil gw", err, called)
	}
	if spans := sr.Ended(); len(spans) != 1 || spans[0].Status().Code != codes.Error {
		t.Errorf("amount 0: harus tetap ada 1 span berstatus Error, dapat %d span", len(spans))
	}
}

func TestSoal03TraceMiddleware(t *testing.T) {
	tr, sr := setup(t)
	prop := propagation.TraceContext{}

	var handlerSC trace.SpanContext
	mux := http.NewServeMux()
	mux.HandleFunc("GET /orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		handlerSC = trace.SpanContextFromContext(r.Context())
		io.WriteString(w, "ok")
	})
	mux.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	mux.HandleFunc("/static/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	var h http.Handler
	aman(t, func() { h = TraceMiddleware(tr, prop, mux) })
	if h == nil {
		t.Fatal("TraceMiddleware mengembalikan nil")
	}
	serve := func(req *http.Request) sdktrace.ReadOnlySpan {
		t.Helper()
		sr.Reset()
		aman(t, func() { h.ServeHTTP(httptest.NewRecorder(), req) })
		spans := sr.Ended()
		if len(spans) != 1 {
			t.Fatalf("%s %s: mau 1 span server, dapat %d", req.Method, req.URL.Path, len(spans))
		}
		return spans[0]
	}

	t.Run("dengan traceparent dari klien", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/orders/42", nil)
		req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
		s := serve(req)
		if s.SpanContext().TraceID().String() != "4bf92f3577b34da6a3ce929d0e0e4736" {
			t.Errorf("trace ID = %s, mau melanjutkan trace dari header", s.SpanContext().TraceID())
		}
		if s.Parent().SpanID().String() != "00f067aa0ba902b7" || !s.Parent().IsRemote() {
			t.Errorf("parent = %s remote=%v, mau 00f067aa0ba902b7 remote", s.Parent().SpanID(), s.Parent().IsRemote())
		}
		if s.SpanKind() != trace.SpanKindServer {
			t.Errorf("kind = %v, mau server", s.SpanKind())
		}
		if s.Name() != "GET /orders/{id}" {
			t.Errorf("nama span = %q, mau \"GET /orders/{id}\"", s.Name())
		}
		a := attrs(s)
		if a["http.route"].AsString() != "/orders/{id}" || a["url.path"].AsString() != "/orders/42" ||
			a["http.request.method"].AsString() != "GET" || a["http.response.status_code"].AsInt64() != 200 {
			t.Errorf("atribut = %v", s.Attributes())
		}
		if s.Status().Code != codes.Unset {
			t.Errorf("status = %v, mau Unset untuk 200", s.Status().Code)
		}
		if handlerSC.SpanID() != s.SpanContext().SpanID() {
			t.Error("handler harus menerima ctx yang membawa span server")
		}
	})

	t.Run("tanpa header → root span", func(t *testing.T) {
		s := serve(httptest.NewRequest("GET", "/orders/7", nil))
		if s.Parent().IsValid() {
			t.Errorf("tanpa traceparent, span harus root; parent = %v", s.Parent().SpanID())
		}
	})

	t.Run("500 → Error, 404 → bukan error", func(t *testing.T) {
		s := serve(httptest.NewRequest("POST", "/orders", nil))
		if s.Status().Code != codes.Error || attrs(s)["http.response.status_code"].AsInt64() != 500 {
			t.Errorf("POST /orders: status %v, code %v", s.Status().Code, attrs(s)["http.response.status_code"].Emit())
		}
		if s.Name() != "POST /orders" {
			t.Errorf("nama = %q", s.Name())
		}
		s = serve(httptest.NewRequest("GET", "/static/x.css", nil))
		if s.Status().Code == codes.Error {
			t.Error("404 dari handler bukan error untuk span server")
		}
		if s.Name() != "GET /static/" || attrs(s)["http.route"].AsString() != "/static/" {
			t.Errorf("pattern tanpa method: nama %q, route %q", s.Name(), attrs(s)["http.route"].AsString())
		}
	})

	t.Run("tidak cocok route", func(t *testing.T) {
		s := serve(httptest.NewRequest("GET", "/nope", nil))
		if s.Name() != "GET" {
			t.Errorf("nama = %q, mau \"GET\" (tanpa route)", s.Name())
		}
		if _, ada := attrs(s)["http.route"]; ada {
			t.Error("http.route tidak boleh ada bila tidak ada pattern")
		}
		if attrs(s)["http.response.status_code"].AsInt64() != 404 {
			t.Errorf("status code = %v", attrs(s)["http.response.status_code"].Emit())
		}
	})
}

func TestSoal04Transport(t *testing.T) {
	tr, sr := setup(t)
	prop := propagation.TraceContext{}

	var gotHeader string
	var serverSC trace.SpanContext
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("traceparent")
		serverSC = trace.SpanContextFromContext(prop.Extract(r.Context(), propagation.HeaderCarrier(r.Header)))
		if r.URL.Path == "/fail" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, "ok")
	}))
	defer srv.Close()

	client := &http.Client{Transport: &Transport{Tracer: tr, Propagator: prop}}
	ctx, parent := tr.Start(context.Background(), "checkout")

	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/stock?sku=1", nil)
	var resp *http.Response
	var err error
	aman(t, func() { resp, err = client.Do(req) })
	if err != nil || resp == nil {
		t.Fatalf("client.Do: %v", err)
	}
	resp.Body.Close()
	if req.Header.Get("traceparent") != "" {
		t.Error("request asli milik pemanggil tidak boleh diubah; suntikkan header ke req.Clone")
	}

	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("mau 1 span client selesai, dapat %d", len(spans))
	}
	cs := spans[0]
	if cs.SpanKind() != trace.SpanKindClient || cs.Name() != "GET" {
		t.Errorf("span client: kind %v nama %q", cs.SpanKind(), cs.Name())
	}
	if cs.Parent().SpanID() != parent.SpanContext().SpanID() {
		t.Error("span client harus anak dari span di ctx request")
	}
	if gotHeader == "" || serverSC.TraceID() != parent.SpanContext().TraceID() || serverSC.SpanID() != cs.SpanContext().SpanID() {
		t.Errorf("server menerima traceparent %q; mau trace %s parent %s (span client)", gotHeader, parent.SpanContext().TraceID(), cs.SpanContext().SpanID())
	}
	a := attrs(cs)
	if a["http.request.method"].AsString() != "GET" || a["server.address"].AsString() != "127.0.0.1" || a["http.response.status_code"].AsInt64() != 200 {
		t.Errorf("atribut = %v", cs.Attributes())
	}
	if cs.Status().Code != codes.Unset {
		t.Errorf("200: status %v, mau Unset", cs.Status().Code)
	}

	t.Run("503 → Error", func(t *testing.T) {
		sr.Reset()
		req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/fail", nil)
		aman(t, func() {
			if resp, err := client.Do(req); err == nil {
				resp.Body.Close()
			}
		})
		if spans := sr.Ended(); len(spans) != 1 || spans[0].Status().Code != codes.Error {
			t.Errorf("503 harus membuat span client berstatus Error")
		}
	})

	t.Run("error jaringan", func(t *testing.T) {
		sr.Reset()
		boom := errors.New("dial gagal")
		c := &http.Client{Transport: &Transport{
			Base:       rtFunc(func(*http.Request) (*http.Response, error) { return nil, boom }),
			Tracer:     tr,
			Propagator: prop,
		}}
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://db.internal:5432/x", nil)
		aman(t, func() { _, err = c.Do(req) })
		if !errors.Is(err, boom) {
			t.Errorf("err = %v, mau membungkus error dari Base", err)
		}
		spans := sr.Ended()
		if len(spans) != 1 {
			t.Fatalf("mau 1 span, dapat %d", len(spans))
		}
		s := spans[0]
		if s.Status().Code != codes.Error || len(s.Events()) == 0 || s.Events()[0].Name != "exception" {
			t.Errorf("error jaringan: status %+v events %v", s.Status(), s.Events())
		}
		if attrs(s)["server.address"].AsString() != "db.internal" {
			t.Errorf("server.address = %q", attrs(s)["server.address"].AsString())
		}
	})
	parent.End()
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSoal05TraceHandler(t *testing.T) {
	tr, _ := setup(t)
	ctx, span := tr.Start(context.Background(), "x")
	defer span.End()
	sc := span.SpanContext()

	var buf bytes.Buffer
	inner := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	l := slog.New(TraceHandler{Inner: inner})
	aman(t, func() {
		l.InfoContext(ctx, "dengan span")
		l.With("user", "andi").InfoContext(ctx, "setelah With")
		l.InfoContext(context.Background(), "tanpa span")
		l.DebugContext(ctx, "debug tidak muncul")
	})
	var lines []map[string]any
	for _, ln := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if ln == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("bukan JSON: %q", ln)
		}
		lines = append(lines, m)
	}
	if len(lines) != 3 {
		t.Fatalf("mau 3 baris (Enabled mengikuti Inner), dapat %d: %s", len(lines), buf.String())
	}
	for i, m := range lines[:2] {
		if m["trace_id"] != sc.TraceID().String() || m["span_id"] != sc.SpanID().String() {
			t.Errorf("baris %d: trace_id/span_id = %v/%v, mau %s/%s", i+1, m["trace_id"], m["span_id"], sc.TraceID(), sc.SpanID())
		}
	}
	if lines[1]["user"] != "andi" {
		t.Errorf("atribut With hilang: %v", lines[1])
	}
	if _, ada := lines[2]["trace_id"]; ada {
		t.Errorf("tanpa span di ctx, trace_id tidak boleh ada: %v", lines[2])
	}
}

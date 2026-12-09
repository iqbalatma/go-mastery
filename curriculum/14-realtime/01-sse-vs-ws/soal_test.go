package sselab

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"
)

// tutup menutup server tanpa membuat test hang bila handler buatanmu
// tidak pernah selesai (misalnya mengabaikan r.Context()).
func tutup(srv *httptest.Server) {
	srv.CloseClientConnections()
	ch := make(chan struct{})
	go func() { srv.Close(); close(ch) }()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
	}
}

func TestPemanasan01FormatSSE(t *testing.T) {
	cases := []struct {
		in   Event
		want string
	}{
		{Event{Data: "halo"}, "data: halo\n\n"},
		{Event{ID: "7", Event: "order", Data: "a\nb"}, "id: 7\nevent: order\ndata: a\ndata: b\n\n"},
		{Event{ID: "1", Data: "x"}, "id: 1\ndata: x\n\n"},
		{Event{Event: "ping"}, "event: ping\ndata: \n\n"},
		{Event{Data: "x\n"}, "data: x\ndata: \n\n"},
	}
	for _, c := range cases {
		if got := FormatSSE(c.in); got != c.want {
			t.Errorf("FormatSSE(%+v) = %q, mau %q", c.in, got, c.want)
		}
	}
}

func TestPemanasan02LastEventID(t *testing.T) {
	cases := []struct {
		header, query string
		want          int
	}{
		{"42", "", 42},
		{"", "7", 7},
		{"5", "9", 5}, // header menang
		{"", "", 0},
		{"abc", "", 0},
		{"-3", "", 0},
		{"", "x", 0},
		{"0", "", 0},
	}
	for _, c := range cases {
		target := "/events"
		if c.query != "" {
			target += "?lastEventId=" + c.query
		}
		r := httptest.NewRequest(http.MethodGet, target, nil)
		if c.header != "" {
			r.Header.Set("Last-Event-ID", c.header)
		}
		if got := LastEventID(r); got != c.want {
			t.Errorf("header=%q query=%q: LastEventID = %d, mau %d", c.header, c.query, got, c.want)
		}
	}
}

func parseAll(t *testing.T, r io.Reader) ([]Event, error) {
	t.Helper()
	var got []Event
	err := ParseSSE(r, func(e Event) { got = append(got, e) })
	return got, err
}

func TestSoal01ParseSSE(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []Event
	}{
		{"satu event", "data: halo\n\n", []Event{{Event: "message", Data: "halo"}}},
		{"id, event, data multi-baris", "id: 1\nevent: order\ndata: a\ndata: b\n\n",
			[]Event{{ID: "1", Event: "order", Data: "a\nb"}}},
		{"id menempel ke event berikutnya", "id: 5\ndata: x\n\ndata: y\n\n",
			[]Event{{ID: "5", Event: "message", Data: "x"}, {ID: "5", Event: "message", Data: "y"}}},
		{"komentar, tanpa spasi, CRLF", ": keepalive\r\ndata:tanpa spasi\r\ndata:  dua spasi\r\n\r\n",
			[]Event{{Event: "message", Data: "tanpa spasi\n dua spasi"}}},
		{"event tanpa data tidak dikirim & nama event di-reset", "event: a\n\ndata: z\n\n",
			[]Event{{Event: "message", Data: "z"}}},
		{"event terakhir tanpa baris kosong dibuang", "data: 1\n\ndata: 2",
			[]Event{{Event: "message", Data: "1"}}},
		{"field tak dikenal diabaikan, field tanpa titik dua", "foo: bar\ndata\n\n",
			[]Event{{Event: "message", Data: ""}}},
		{"id kosong me-reset", "id: 3\ndata: a\n\nid\ndata: b\n\n",
			[]Event{{ID: "3", Event: "message", Data: "a"}, {ID: "", Event: "message", Data: "b"}}},
		{"retry diabaikan", "retry: 3000\ndata: r\n\n", []Event{{Event: "message", Data: "r"}}},
		{"input kosong", "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseAll(t, strings.NewReader(c.in))
			if err != nil {
				t.Fatalf("error tak terduga: %v", err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v\nmau %+v", got, c.want)
			}
		})
	}

	t.Run("error baca diteruskan", func(t *testing.T) {
		boom := errors.New("boom")
		r := io.MultiReader(strings.NewReader("data: a\n\n"), iotest.ErrReader(boom))
		got, err := parseAll(t, r)
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, mau boom", err)
		}
		if len(got) != 1 || got[0].Data != "a" {
			t.Fatalf("event sebelum error harus tetap dikirim, got %+v", got)
		}
	})

	t.Run("streaming: emit dipanggil sebelum stream selesai", func(t *testing.T) {
		pr, pw := io.Pipe()
		defer pw.Close()
		first := make(chan Event, 1)
		go ParseSSE(pr, func(e Event) {
			select {
			case first <- e:
			default:
			}
		})
		go pw.Write([]byte("data: pertama\n\n"))
		select {
		case e := <-first:
			if e.Data != "pertama" {
				t.Fatalf("data = %q, mau pertama", e.Data)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("emit belum dipanggil padahal event sudah lengkap: jangan io.ReadAll, baca per baris")
		}
	})
}

// bacaEvent adalah parser mini milik test (supaya test Soal 2 tidak
// bergantung pada ParseSSE buatanmu). Hasilnya dikirim ke channel.
func bacaEvent(r io.Reader) <-chan Event {
	ch := make(chan Event, 16)
	go func() {
		defer close(ch)
		sc := bufio.NewScanner(r)
		var e Event
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				ch <- e
				e = Event{}
			case strings.HasPrefix(line, "id: "):
				e.ID = line[4:]
			case strings.HasPrefix(line, "data: "):
				e.Data = line[6:]
			}
		}
	}()
	return ch
}

func tunggu(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case e, ok := <-ch:
		if !ok {
			t.Fatal("stream berakhir sebelum event diterima")
		}
		return e
	case <-time.After(2 * time.Second):
		t.Fatal("timeout menunggu event (lupa Flush?)")
	}
	return Event{}
}

func TestSoal02SSEHandler(t *testing.T) {
	log := &EventLog{}
	log.Append("a")
	log.Append("b")
	log.Append("c")
	h := SSEHandler(log)
	if h == nil {
		t.Fatal("SSEHandler mengembalikan nil")
	}
	selesai := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h(w, r)
		selesai <- struct{}{}
	}))
	defer tutup(srv)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	req.Header.Set("Last-Event-ID", "1")

	type hasil struct {
		resp *http.Response
		err  error
	}
	rc := make(chan hasil, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		rc <- hasil{resp, err}
	}()
	var resp *http.Response
	select {
	case h := <-rc:
		if h.err != nil {
			t.Fatalf("request gagal: %v", h.err)
		}
		resp = h.resp
	case <-time.After(2 * time.Second):
		t.Fatal("timeout menunggu header response (lupa Flush?)")
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("Content-Type = %q, mau text/event-stream", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control = %q, mau no-cache", cc)
	}

	evs := bacaEvent(resp.Body)
	for _, want := range []Event{{ID: "2", Data: "b"}, {ID: "3", Data: "c"}} {
		if got := tunggu(t, evs); got != want {
			t.Fatalf("replay: got %+v, mau %+v", got, want)
		}
	}
	log.Append("d")
	if got := tunggu(t, evs); got != (Event{ID: "4", Data: "d"}) {
		t.Fatalf("event live: got %+v, mau {4 d}", got)
	}
	log.Append("e")
	if got := tunggu(t, evs); got != (Event{ID: "5", Data: "e"}) {
		t.Fatalf("event live kedua: got %+v, mau {5 e}", got)
	}

	cancel()
	select {
	case <-selesai:
	case <-time.After(2 * time.Second):
		t.Fatal("handler tidak berhenti setelah client memutus koneksi (cek r.Context().Done())")
	}
}

func TestSoal03LongPollHandler(t *testing.T) {
	log := &EventLog{}
	log.Append("a")
	log.Append("b")

	cek := func(t *testing.T, h http.HandlerFunc, target string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		done := make(chan struct{})
		go func() { h(rec, httptest.NewRequest(http.MethodGet, target, nil)); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout: handler tidak membalas")
		}
		return rec
	}
	decode := func(t *testing.T, rec *httptest.ResponseRecorder) []Event {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, mau 200", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Fatalf("Content-Type = %q, mau application/json", ct)
		}
		var evs []Event
		if err := json.Unmarshal(rec.Body.Bytes(), &evs); err != nil {
			t.Fatalf("body bukan JSON []Event: %v (%q)", err, rec.Body.String())
		}
		return evs
	}

	h := LongPollHandler(log, 100*time.Millisecond)
	if h == nil {
		t.Fatal("LongPollHandler mengembalikan nil")
	}

	t.Run("langsung balas jika sudah ada event", func(t *testing.T) {
		if got := decode(t, cek(t, h, "/poll")); !reflect.DeepEqual(got, []Event{{ID: "1", Data: "a"}, {ID: "2", Data: "b"}}) {
			t.Fatalf("after kosong: got %+v", got)
		}
		if got := decode(t, cek(t, h, "/poll?after=1")); !reflect.DeepEqual(got, []Event{{ID: "2", Data: "b"}}) {
			t.Fatalf("after=1: got %+v", got)
		}
	})

	t.Run("after tidak valid → 400", func(t *testing.T) {
		for _, q := range []string{"x", "-1", "1.5"} {
			if rec := cek(t, h, "/poll?after="+q); rec.Code != http.StatusBadRequest {
				t.Errorf("after=%s: status = %d, mau 400", q, rec.Code)
			}
		}
	})

	t.Run("timeout → 204", func(t *testing.T) {
		start := time.Now()
		rec := cek(t, h, "/poll?after=2")
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, mau 204", rec.Code)
		}
		if el := time.Since(start); el < 80*time.Millisecond {
			t.Fatalf("balas setelah %v; harus menunggu ~timeout (100ms) dulu", el)
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("204 tidak boleh punya body, got %q", rec.Body.String())
		}
	})

	t.Run("event baru membangunkan request yang menunggu", func(t *testing.T) {
		hLama := LongPollHandler(log, 10*time.Second)
		go func() {
			time.Sleep(50 * time.Millisecond)
			log.Append("c")
		}()
		start := time.Now()
		got := decode(t, cek(t, hLama, "/poll?after=2"))
		if !reflect.DeepEqual(got, []Event{{ID: "3", Data: "c"}}) {
			t.Fatalf("got %+v, mau [{3 c}]", got)
		}
		if el := time.Since(start); el > 2*time.Second {
			t.Fatalf("baru dibalas setelah %v; harus segera setelah Append", el)
		}
	})

	t.Run("client memutus koneksi", func(t *testing.T) {
		hLama := LongPollHandler(log, 10*time.Second)
		ctx, cancel := context.WithCancel(context.Background())
		req := httptest.NewRequest(http.MethodGet, "/poll?after=99", nil).WithContext(ctx)
		done := make(chan struct{})
		go func() { hLama(httptest.NewRecorder(), req); close(done) }()
		time.Sleep(30 * time.Millisecond)
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("handler masih menunggu padahal client sudah pergi")
		}
	})
}

func TestSoal04PollLoop(t *testing.T) {
	mk := func(ids ...int) []Event {
		out := []Event{}
		for _, id := range ids {
			out = append(out, Event{ID: strconv.Itoa(id), Data: fmt.Sprintf("m%d", id)})
		}
		return out
	}

	t.Run("alur normal", func(t *testing.T) {
		var mu sync.Mutex
		var afters []string
		kosongSekali := true
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			after := r.URL.Query().Get("after")
			mu.Lock()
			afters = append(afters, after)
			first := kosongSekali && after == "2"
			if first {
				kosongSekali = false
			}
			mu.Unlock()
			var evs []Event
			switch {
			case after == "0":
				evs = mk(1, 2)
			case first:
				w.WriteHeader(http.StatusNoContent)
				return
			case after == "2":
				evs = mk(3)
			case after == "3":
				evs = mk(4, 5)
			default:
				<-r.Context().Done() // menunggu terus seperti long poll sungguhan
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(evs)
		}))
		defer tutup(srv)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var got []Event
		errc := make(chan error, 1)
		go func() {
			errc <- PollLoop(ctx, srv.Client(), srv.URL+"/poll", 0, func(e Event) {
				mu.Lock()
				got = append(got, e)
				n := len(got)
				mu.Unlock()
				if n == 5 {
					cancel()
				}
			})
		}()
		select {
		case err := <-errc:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("PollLoop = %v, mau context.Canceled setelah ctx dibatalkan", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timeout: PollLoop tidak berhenti")
		}
		mu.Lock()
		defer mu.Unlock()
		if !reflect.DeepEqual(got, mk(1, 2, 3, 4, 5)) {
			t.Fatalf("event = %+v, mau 1..5 berurutan", got)
		}
		// Request ke-5 (after=5) boleh ada atau tidak: ctx dibatalkan di handle.
		if want := []string{"0", "2", "2", "3"}; len(afters) < 4 || !reflect.DeepEqual(afters[:4], want) ||
			(len(afters) > 4 && !reflect.DeepEqual(afters[4:], []string{"5"})) {
			t.Fatalf("urutan ?after= = %v, mau %v (opsional diikuti 5)", afters, want)
		}
	})

	t.Run("mulai dari after yang diberikan", func(t *testing.T) {
		got := make(chan string, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case got <- r.URL.Query().Get("after"):
			default:
			}
			<-r.Context().Done()
		}))
		defer tutup(srv)
		ctx, cancel := context.WithCancel(context.Background())
		errc := make(chan error, 1)
		go func() { errc <- PollLoop(ctx, srv.Client(), srv.URL, 7, func(Event) {}) }()
		select {
		case a := <-got:
			if a != "7" {
				t.Errorf("request pertama after=%q, mau 7", a)
			}
		case err := <-errc:
			t.Fatalf("PollLoop selesai terlalu cepat: %v", err)
		case <-time.After(2 * time.Second):
			t.Fatal("timeout menunggu request pertama")
		}
		cancel()
		select {
		case <-errc:
		case <-time.After(2 * time.Second):
			t.Fatal("PollLoop tidak berhenti setelah cancel")
		}
	})

	t.Run("status error dikembalikan", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "rusak", http.StatusInternalServerError)
		}))
		defer tutup(srv)
		errc := make(chan error, 1)
		go func() { errc <- PollLoop(context.Background(), srv.Client(), srv.URL, 0, func(Event) {}) }()
		select {
		case err := <-errc:
			if err == nil || errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "500") {
				t.Fatalf("err = %v, mau error yang menyebut status 500", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timeout: status 500 harus menghentikan PollLoop")
		}
	})
}

func TestSoal05Follow(t *testing.T) {
	all := []Event{
		{ID: "1", Event: "message", Data: "m1"},
		{ID: "2", Event: "message", Data: "m2"},
		{ID: "3", Event: "tick", Data: "m3\nbaris2"},
		{ID: "4", Event: "message", Data: "m4"},
		{ID: "5", Event: "message", Data: "m5"},
	}
	// Server mengirim maksimal 2 event per koneksi lalu memutus, seperti
	// load balancer yang memotong koneksi panjang. Setelah event habis: 204.
	newServer := func(headers *[]string, mu *sync.Mutex) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			*headers = append(*headers, r.Header.Get("Last-Event-ID"))
			mu.Unlock()
			if r.Header.Get("Accept") != "text/event-stream" {
				http.Error(w, "Accept harus text/event-stream", http.StatusNotAcceptable)
				return
			}
			start, _ := strconv.Atoi(r.Header.Get("Last-Event-ID"))
			if start >= len(all) {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, ": halo\n\n")
			for i := start; i < len(all) && i < start+2; i++ {
				e := all[i]
				fmt.Fprintf(w, "id: %s\n", e.ID)
				if e.Event != "message" {
					fmt.Fprintf(w, "event: %s\n", e.Event)
				}
				for _, l := range strings.Split(e.Data, "\n") {
					fmt.Fprintf(w, "data: %s\n", l)
				}
				fmt.Fprint(w, "\n")
				w.(http.Flusher).Flush()
			}
		}))
	}
	jalankan := func(t *testing.T, ctx context.Context, url, lastID string) ([]Event, error) {
		t.Helper()
		var mu sync.Mutex
		var got []Event
		errc := make(chan error, 1)
		go func() {
			errc <- Follow(ctx, http.DefaultClient, url, lastID, 10*time.Millisecond, func(e Event) {
				mu.Lock()
				got = append(got, e)
				mu.Unlock()
			})
		}()
		select {
		case err := <-errc:
			mu.Lock()
			defer mu.Unlock()
			return got, err
		case <-time.After(5 * time.Second):
			t.Fatal("timeout: Follow tidak selesai")
		}
		return nil, nil
	}

	t.Run("reconnect dengan Last-Event-ID sampai 204", func(t *testing.T) {
		var mu sync.Mutex
		var headers []string
		srv := newServer(&headers, &mu)
		defer tutup(srv)
		got, err := jalankan(t, context.Background(), srv.URL, "")
		if err != nil {
			t.Fatalf("Follow = %v, mau nil setelah 204", err)
		}
		if !reflect.DeepEqual(got, all) {
			t.Fatalf("event = %+v\nmau %+v", got, all)
		}
		mu.Lock()
		defer mu.Unlock()
		if want := []string{"", "2", "4", "5"}; !reflect.DeepEqual(headers, want) {
			t.Fatalf("Last-Event-ID per koneksi = %q, mau %q", headers, want)
		}
	})

	t.Run("mulai dari lastID", func(t *testing.T) {
		var mu sync.Mutex
		var headers []string
		srv := newServer(&headers, &mu)
		defer tutup(srv)
		got, err := jalankan(t, context.Background(), srv.URL, "3")
		if err != nil {
			t.Fatalf("Follow = %v", err)
		}
		if !reflect.DeepEqual(got, all[3:]) {
			t.Fatalf("event = %+v, mau %+v", got, all[3:])
		}
		mu.Lock()
		defer mu.Unlock()
		if want := []string{"3", "5"}; !reflect.DeepEqual(headers, want) {
			t.Fatalf("Last-Event-ID per koneksi = %q, mau %q", headers, want)
		}
	})

	t.Run("status error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "tidak boleh", http.StatusForbidden)
		}))
		defer tutup(srv)
		_, err := jalankan(t, context.Background(), srv.URL, "")
		if err == nil {
			t.Fatal("status 403 harus menghasilkan error")
		}
	})

	t.Run("ctx dibatalkan saat stream terbuka", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "id: 1\ndata: satu\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}))
		defer tutup(srv)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var once sync.Once
		errc := make(chan error, 1)
		go func() {
			errc <- Follow(ctx, http.DefaultClient, srv.URL, "", 10*time.Millisecond, func(Event) { once.Do(cancel) })
		}()
		select {
		case err := <-errc:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("Follow = %v, mau context.Canceled", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timeout: Follow tidak berhenti setelah ctx dibatalkan")
		}
	})
}

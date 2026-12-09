package idempotencylab

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

var t0 = time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)

func bukaDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "uji.db") + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(wal)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// aman menjalankan fn dan mengubah panic menjadi kegagalan test.
func aman(t *testing.T, nama string, fn func()) (ok bool) {
	t.Helper()
	defer func() {
		if p := recover(); p != nil {
			t.Errorf("%s panic: %v", nama, p)
			ok = false
		}
	}()
	fn()
	return true
}

func TestPemanasan01Fingerprint(t *testing.T) {
	want := func(m, p, b string) string {
		s := sha256.Sum256([]byte(m + " " + p + "\n" + b))
		return hex.EncodeToString(s[:])
	}
	cases := [][3]string{
		{"POST", "/orders", `{"amount":100}`},
		{"POST", "/orders", ``},
		{"PUT", "/orders/1", `{"amount":100}`},
	}
	seen := map[string]bool{}
	for _, c := range cases {
		got := Fingerprint(c[0], c[1], []byte(c[2]))
		if got != want(c[0], c[1], c[2]) {
			t.Errorf("Fingerprint(%q, %q, %q) = %q, mau %q", c[0], c[1], c[2], got, want(c[0], c[1], c[2]))
		}
		seen[got] = true
	}
	if len(seen) != len(cases) {
		t.Error("input berbeda harus menghasilkan fingerprint berbeda")
	}
	if Fingerprint("POST", "/a", []byte("x")) != Fingerprint("POST", "/a", []byte("x")) {
		t.Error("input sama harus menghasilkan fingerprint sama")
	}
}

func TestPemanasan02Deduper(t *testing.T) {
	var d Deduper // zero value siap pakai
	seq := []string{"evt-1", "evt-2", "evt-1", "evt-1", "evt-3", "evt-2"}
	want := []bool{false, false, true, true, false, true}
	for i, id := range seq {
		if got := d.Seen(id); got != want[i] {
			t.Errorf("Seen(%q) ke-%d = %v, mau %v", id, i, got, want[i])
		}
	}

	t.Run("konkuren", func(t *testing.T) {
		var d Deduper
		var first atomic.Int64
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() {
				if !d.Seen("sama") {
					first.Add(1)
				}
			})
		}
		wg.Wait()
		if first.Load() != 1 {
			t.Errorf("50 goroutine melihat id yang sama: %d mendapat false, mau tepat 1", first.Load())
		}
	})
}

// ujiStore menguji perilaku Store yang sama untuk MemoryStore dan SQLiteStore.
func ujiStore(t *testing.T, st Store, ttl time.Duration) {
	ctx := context.Background()
	begin := func(key, fp string, at time.Time) (BeginStatus, *Response) {
		t.Helper()
		s, r, err := st.Begin(ctx, key, fp, at)
		if err != nil {
			t.Fatalf("Begin(%q): %v", key, err)
		}
		return s, r
	}

	if s, _ := begin("k1", "fpA", t0); s != BeginNew {
		t.Fatalf("Begin pertama = %v, mau new", s)
	}
	if s, _ := begin("k1", "fpA", t0.Add(time.Second)); s != BeginInProgress {
		t.Errorf("Begin saat masih diproses = %v, mau in-progress", s)
	}
	if s, _ := begin("k1", "fpB", t0.Add(time.Second)); s != BeginMismatch {
		t.Errorf("Begin dengan fingerprint beda = %v, mau mismatch", s)
	}

	resp := Response{
		Status: 201,
		Header: http.Header{"Content-Type": {"application/json"}, "Location": {"/orders/1"}},
		Body:   []byte(`{"id":1}`),
	}
	if err := st.Complete(ctx, "k1", resp); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	s, got := begin("k1", "fpA", t0.Add(2*time.Second))
	if s != BeginReplay || got == nil {
		t.Fatalf("Begin setelah Complete = %v, %v; mau replay dengan response", s, got)
	}
	if got.Status != 201 || !reflect.DeepEqual(got.Header, resp.Header) || string(got.Body) != `{"id":1}` {
		t.Errorf("response tersimpan = %+v, mau %+v", got, resp)
	}
	// Mengubah hasil tidak boleh mengubah isi store.
	got.Body[0] = 'X'
	got.Header.Set("Location", "/hack")
	if _, again := begin("k1", "fpA", t0.Add(3*time.Second)); again == nil || string(again.Body) != `{"id":1}` || again.Header.Get("Location") != "/orders/1" {
		t.Error("response yang dikembalikan harus salinan; store ikut berubah")
	}
	if s, _ := begin("k1", "fpB", t0.Add(3*time.Second)); s != BeginMismatch {
		t.Errorf("key selesai + fingerprint beda = %v, mau mismatch", s)
	}

	if err := st.Complete(ctx, "tidak-ada", resp); !errors.Is(err, ErrNotFound) {
		t.Errorf("Complete key tak dikenal = %v, mau ErrNotFound", err)
	}

	// Abort membuat key bisa dipakai lagi.
	begin("k2", "fp", t0)
	if err := st.Abort(ctx, "k2"); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	if s, _ := begin("k2", "fp", t0.Add(time.Second)); s != BeginNew {
		t.Errorf("Begin setelah Abort = %v, mau new", s)
	}

	// TTL.
	if s, _ := begin("k1", "fpA", t0.Add(ttl-time.Second)); s != BeginReplay {
		t.Errorf("sebelum ttl habis = %v, mau replay", s)
	}
	if s, _ := begin("k1", "fpB", t0.Add(ttl)); s != BeginNew {
		t.Errorf("setelah ttl habis (key dianggap baru, fingerprint apa pun) = %v, mau new", s)
	}

	// Banyak request bersamaan dengan key sama: tepat satu yang boleh memproses.
	var nNew, nProg atomic.Int64
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			s, _, err := st.Begin(ctx, "k3", "fp", t0)
			if err != nil {
				t.Errorf("Begin konkuren: %v", err)
				return
			}
			switch s {
			case BeginNew:
				nNew.Add(1)
			case BeginInProgress:
				nProg.Add(1)
			}
		})
	}
	wg.Wait()
	if nNew.Load() != 1 || nProg.Load() != 19 {
		t.Errorf("20 Begin bersamaan: %d new, %d in-progress; mau 1 dan 19", nNew.Load(), nProg.Load())
	}
}

func TestSoal01MemoryStore(t *testing.T) {
	m := NewMemoryStore(24 * time.Hour)
	if m == nil {
		t.Fatal("NewMemoryStore mengembalikan nil")
	}
	ujiStore(t, m, 24*time.Hour)

	t.Run("Purge", func(t *testing.T) {
		m := NewMemoryStore(time.Hour)
		ctx := context.Background()
		m.Begin(ctx, "a", "fp", t0)
		m.Begin(ctx, "b", "fp", t0.Add(30*time.Minute))
		if n := m.Purge(t0.Add(59 * time.Minute)); n != 0 {
			t.Errorf("Purge(+59m) = %d, mau 0", n)
		}
		if n := m.Purge(t0.Add(time.Hour)); n != 1 {
			t.Errorf("Purge(+60m) = %d, mau 1", n)
		}
		if s, _, _ := m.Begin(ctx, "b", "fp", t0.Add(time.Hour)); s != BeginInProgress {
			t.Errorf("key b belum kedaluwarsa, Begin = %v, mau in-progress", s)
		}
	})
}

type order struct {
	ID int `json:"id"`
}

func TestSoal02Middleware(t *testing.T) {
	clock := t0
	var mu sync.Mutex
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	setClock := func(d time.Duration) { mu.Lock(); clock = t0.Add(d); mu.Unlock() }

	var created atomic.Int64
	var fail500 atomic.Bool
	block := make(chan struct{})
	entered := make(chan struct{}, 10)
	var bodies sync.Map
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/lambat" {
			entered <- struct{}{}
			<-block
		}
		if r.URL.Path == "/panic" {
			panic("handler meledak")
		}
		if fail500.Load() {
			http.Error(w, "db down", 500)
			return
		}
		id := created.Add(1)
		bodies.Store(id, string(b))
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Location", fmt.Sprintf("/orders/%d", id))
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(order{ID: int(id)})
	})
	h := Middleware(NewMemoryStore(time.Hour), now, next)
	if h == nil {
		t.Fatal("Middleware mengembalikan nil")
	}
	do := func(method, path, key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		rec := httptest.NewRecorder()
		aman(t, method+" "+path, func() { h.ServeHTTP(rec, req) })
		return rec
	}

	r1 := do("POST", "/orders", "k-1", `{"amount":100}`)
	if r1.Code != 201 || strings.TrimSpace(r1.Body.String()) != `{"id":1}` {
		t.Fatalf("request pertama: %d %q, mau 201 {\"id\":1}", r1.Code, r1.Body.String())
	}
	if b, _ := bodies.Load(int64(1)); b != `{"amount":100}` {
		t.Errorf("handler menerima body %q; body harus dikembalikan setelah dibaca middleware", b)
	}
	r2 := do("POST", "/orders", "k-1", `{"amount":100}`)
	if r2.Code != 201 || strings.TrimSpace(r2.Body.String()) != `{"id":1}` {
		t.Errorf("replay: %d %q, mau 201 {\"id\":1}", r2.Code, r2.Body.String())
	}
	if r2.Header().Get("Idempotent-Replayed") != "true" {
		t.Error("replay harus memberi header Idempotent-Replayed: true")
	}
	if r2.Header().Get("Location") != "/orders/1" || r2.Header().Get("Content-Type") != "application/json" {
		t.Errorf("replay harus memutar ulang header asli, dapat %v", r2.Header())
	}
	if r1.Header().Get("Idempotent-Replayed") != "" {
		t.Error("response pertama bukan replay")
	}
	if created.Load() != 1 {
		t.Errorf("handler dijalankan %d kali, mau 1", created.Load())
	}

	if r := do("POST", "/orders", "k-1", `{"amount":999}`); r.Code != 422 {
		t.Errorf("key sama, body beda: status %d, mau 422", r.Code)
	}
	if r := do("POST", "/orders", "", `{"amount":5}`); r.Code != 201 || created.Load() != 2 {
		t.Errorf("tanpa key: status %d, handler %d kali; harus diteruskan", r.Code, created.Load())
	}
	if r := do("PUT", "/orders", "k-1", `{"amount":5}`); r.Code != 201 || created.Load() != 3 {
		t.Errorf("method selain POST: status %d; harus diteruskan apa adanya", r.Code)
	}
	if r := do("POST", "/orders", strings.Repeat("x", 256), `{}`); r.Code != 400 {
		t.Errorf("key 256 karakter: status %d, mau 400", r.Code)
	}

	t.Run("5xx tidak disimpan", func(t *testing.T) {
		fail500.Store(true)
		if r := do("POST", "/orders", "k-500", `{}`); r.Code != 500 {
			t.Fatalf("status %d, mau 500", r.Code)
		}
		fail500.Store(false)
		before := created.Load()
		if r := do("POST", "/orders", "k-500", `{}`); r.Code != 201 || created.Load() != before+1 {
			t.Errorf("retry setelah 500: status %d; handler harus dijalankan lagi", r.Code)
		}
	})

	t.Run("panic → key dilepas", func(t *testing.T) {
		for range 2 {
			req := httptest.NewRequest("POST", "/panic", strings.NewReader("{}"))
			req.Header.Set("Idempotency-Key", "k-panic")
			rec := httptest.NewRecorder()
			var p any
			func() {
				defer func() { p = recover() }()
				h.ServeHTTP(rec, req)
			}()
			if rec.Code == 409 {
				t.Fatal("setelah handler panic, key masih terkunci (409); harus di-Abort")
			}
			if p == nil {
				t.Error("panic dari handler harus diteruskan (re-panic), bukan ditelan")
			}
		}
	})

	t.Run("request bersamaan → 409", func(t *testing.T) {
		var once sync.Once
		release := func() { once.Do(func() { close(block) }) }
		defer release()
		done := make(chan *httptest.ResponseRecorder, 2)
		go func() { done <- do("POST", "/lambat", "k-lambat", `{}`) }()
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("request pertama tidak pernah sampai ke handler")
		}
		go func() { done <- do("POST", "/lambat", "k-lambat", `{}`) }()
		select {
		case r := <-done:
			if r.Code != 409 {
				t.Errorf("request kedua saat yang pertama masih diproses: status %d, mau 409", r.Code)
			}
		case <-time.After(2 * time.Second):
			t.Error("request kedua ikut menunggu di handler; harus langsung 409")
		}
		release()
		for {
			select {
			case r := <-done:
				if r.Code != 201 && r.Code != 409 {
					t.Errorf("status %d", r.Code)
				}
				if len(done) == 0 {
					return
				}
			case <-time.After(2 * time.Second):
				return
			}
		}
	})

	t.Run("TTL", func(t *testing.T) {
		before := created.Load()
		setClock(2 * time.Hour)
		if r := do("POST", "/orders", "k-1", `{"amount":100}`); r.Code != 201 || r.Header().Get("Idempotent-Replayed") != "" || created.Load() != before+1 {
			t.Errorf("setelah TTL: key k-1 harus diproses sebagai request baru")
		}
	})

	t.Run("handler tanpa WriteHeader → 200", func(t *testing.T) {
		h := Middleware(NewMemoryStore(time.Hour), now, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, "halo")
		}))
		for i := range 2 {
			req := httptest.NewRequest("POST", "/", nil)
			req.Header.Set("Idempotency-Key", "x")
			rec := httptest.NewRecorder()
			aman(t, "ServeHTTP", func() { h.ServeHTTP(rec, req) })
			if rec.Code != 200 || rec.Body.String() != "halo" {
				t.Errorf("percobaan %d: %d %q, mau 200 \"halo\"", i+1, rec.Code, rec.Body.String())
			}
		}
	})
}

func TestSoal03SQLiteStore(t *testing.T) {
	ctx := context.Background()
	db := bukaDB(t)
	st, err := NewSQLiteStore(ctx, db, 24*time.Hour)
	if err != nil || st == nil {
		t.Fatalf("NewSQLiteStore = %v, %v", st, err)
	}
	ujiStore(t, st, 24*time.Hour)

	t.Run("tahan restart", func(t *testing.T) {
		st2, err := NewSQLiteStore(ctx, db, 24*time.Hour) // "proses baru", tabel sudah ada
		if err != nil || st2 == nil {
			t.Fatalf("NewSQLiteStore kedua kali = %v, %v", st2, err)
		}
		st2.Begin(ctx, "persist", "fp", t0)
		st2.Complete(ctx, "persist", Response{Status: 200, Header: http.Header{}, Body: []byte("ok")})
		st3, _ := NewSQLiteStore(ctx, db, 24*time.Hour)
		s, r, err := st3.Begin(ctx, "persist", "fp", t0.Add(time.Minute))
		if err != nil || s != BeginReplay || r == nil || string(r.Body) != "ok" {
			t.Errorf("Begin dari store baru = %v, %v, %v; mau replay \"ok\"", s, r, err)
		}
	})
}

func TestSoal04Outbox(t *testing.T) {
	ctx := context.Background()
	db := bukaDB(t)
	if err := SetupSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"A", "B", "C"} {
		if err := CreateOrder(ctx, db, id, (i+1)*100); err != nil {
			t.Fatalf("CreateOrder(%s): %v", id, err)
		}
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM outbox`).Scan(&n)
	if n != 3 {
		t.Fatalf("outbox berisi %d baris, mau 3", n)
	}

	t.Run("atomik", func(t *testing.T) {
		// Simulasikan kegagalan insert outbox: event_id-nya sudah dipakai.
		db.Exec(`INSERT INTO outbox(event_id, topic, payload) VALUES ('order-created:X', 'x', '{}')`)
		if err := CreateOrder(ctx, db, "X", 1); err == nil {
			t.Error("CreateOrder harus gagal saat insert outbox gagal")
		}
		var c int
		db.QueryRow(`SELECT COUNT(*) FROM orders WHERE id = 'X'`).Scan(&c)
		if c != 0 {
			t.Error("order X tersimpan padahal event outbox-nya gagal: harus satu transaksi")
		}
		db.Exec(`DELETE FROM outbox WHERE event_id = 'order-created:X'`)
	})

	var got []Event
	failOn := "order-created:B"
	publish := func(e Event) error {
		if e.EventID == failOn {
			return errors.New("broker mati")
		}
		got = append(got, e)
		return nil
	}
	sent, err := RelayOutbox(ctx, db, t0, publish)
	if err == nil || sent != 1 {
		t.Fatalf("relay pertama = (%d, %v), mau (1, error) karena B gagal", sent, err)
	}
	failOn = ""
	sent, err = RelayOutbox(ctx, db, t0.Add(time.Minute), publish)
	if err != nil || sent != 2 {
		t.Fatalf("relay kedua = (%d, %v), mau (2, nil)", sent, err)
	}
	if sent, err = RelayOutbox(ctx, db, t0.Add(2*time.Minute), publish); sent != 0 || err != nil {
		t.Errorf("relay ketiga = (%d, %v), mau (0, nil): semua sudah terkirim", sent, err)
	}
	var ids []string
	for _, e := range got {
		ids = append(ids, e.EventID)
	}
	if want := []string{"order-created:A", "order-created:B", "order-created:C"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("urutan event = %v, mau %v", ids, want)
	}
	if len(got) == 3 {
		var p struct {
			OrderID string `json:"order_id"`
			Amount  int    `json:"amount"`
		}
		if err := json.Unmarshal(got[1].Payload, &p); err != nil || p.OrderID != "B" || p.Amount != 200 || got[1].Topic != "order.created" {
			t.Errorf("event B = topic %q payload %s, mau order.created {\"order_id\":\"B\",\"amount\":200}", got[1].Topic, got[1].Payload)
		}
		if got[0].ID >= got[1].ID {
			t.Error("Event.ID harus diisi dari kolom id outbox (urut naik)")
		}
	}
	var pubAt int64
	db.QueryRow(`SELECT published_at FROM outbox WHERE event_id = 'order-created:B'`).Scan(&pubAt)
	if pubAt != t0.Add(time.Minute).Unix() {
		t.Errorf("published_at B = %d, mau %d", pubAt, t0.Add(time.Minute).Unix())
	}
}

func TestSoal05ProcessOnce(t *testing.T) {
	ctx := context.Background()
	db := bukaDB(t)
	if err := SetupSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	addPoints := func(user string, n int) func(tx *sql.Tx) error {
		return func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO points(user_id, total) VALUES (?, ?)
				ON CONFLICT(user_id) DO UPDATE SET total = total + excluded.total`, user, n)
			return err
		}
	}
	total := func(user string) int {
		var v int
		db.QueryRow(`SELECT total FROM points WHERE user_id = ?`, user).Scan(&v)
		return v
	}

	ok, err := ProcessOnce(ctx, db, "poin", "evt-1", addPoints("u1", 10))
	if !ok || err != nil {
		t.Fatalf("pertama = (%v, %v), mau (true, nil)", ok, err)
	}
	ok, err = ProcessOnce(ctx, db, "poin", "evt-1", addPoints("u1", 10))
	if ok || err != nil {
		t.Errorf("duplikat = (%v, %v), mau (false, nil)", ok, err)
	}
	if total("u1") != 10 {
		t.Errorf("poin u1 = %d, mau 10 (event duplikat tidak boleh diproses dua kali)", total("u1"))
	}
	// Consumer lain memproses event yang sama secara terpisah.
	if ok, _ := ProcessOnce(ctx, db, "email", "evt-1", func(*sql.Tx) error { return nil }); !ok {
		t.Error("consumer berbeda harus bisa memproses event yang sama")
	}

	t.Run("apply gagal tidak menandai event", func(t *testing.T) {
		boom := errors.New("gagal")
		ok, err := ProcessOnce(ctx, db, "poin", "evt-2", func(tx *sql.Tx) error {
			addPoints("u2", 5)(tx)
			return boom
		})
		if ok || !errors.Is(err, boom) {
			t.Fatalf("= (%v, %v), mau (false, boom)", ok, err)
		}
		if total("u2") != 0 {
			t.Error("perubahan dari apply yang gagal harus di-rollback")
		}
		if ok, err := ProcessOnce(ctx, db, "poin", "evt-2", addPoints("u2", 5)); !ok || err != nil {
			t.Errorf("redelivery setelah gagal = (%v, %v), mau (true, nil)", ok, err)
		}
		if total("u2") != 5 {
			t.Errorf("poin u2 = %d, mau 5", total("u2"))
		}
	})

	t.Run("pengiriman ganda bersamaan", func(t *testing.T) {
		var wg sync.WaitGroup
		var processed atomic.Int64
		for range 8 {
			wg.Go(func() {
				ok, err := ProcessOnce(ctx, db, "poin", "evt-3", addPoints("u3", 7))
				if err != nil {
					t.Errorf("ProcessOnce konkuren: %v", err)
				}
				if ok {
					processed.Add(1)
				}
			})
		}
		wg.Wait()
		if processed.Load() != 1 || total("u3") != 7 {
			t.Errorf("8 pengiriman bersamaan: diproses %d kali, poin %d; mau 1 kali dan 7", processed.Load(), total("u3"))
		}
	})
}

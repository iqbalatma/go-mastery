package httptestlab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTB mencatat pesan Errorf/Fatalf tanpa menggagalkan test sungguhan.
type fakeTB struct {
	testing.TB // method lain diteruskan ke *testing.T asli
	mu         sync.Mutex
	msgs       []string
	helper     bool
}

func (f *fakeTB) Helper() { f.mu.Lock(); f.helper = true; f.mu.Unlock() }
func (f *fakeTB) Errorf(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, fmt.Sprintf(format, args...))
}
func (f *fakeTB) Error(args ...any)                 { f.Errorf("%s", fmt.Sprint(args...)) }
func (f *fakeTB) Fatalf(format string, args ...any) { f.Errorf("FATAL "+format, args...) }
func (f *fakeTB) Fatal(args ...any)                 { f.Errorf("FATAL %s", fmt.Sprint(args...)) }
func (f *fakeTB) Fail()                             {}
func (f *fakeTB) FailNow()                          {}

func echoHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Method", r.Method)
		w.WriteHeader(http.StatusTeapot)
		fmt.Fprintf(w, "%s %s %s", r.Method, r.URL.RequestURI(), b)
	})
}

func TestPemanasan01DoRequest(t *testing.T) {
	rec := DoRequest(echoHandler(), http.MethodPost, "/x?a=1", strings.NewReader("isi"))
	if rec == nil {
		t.Fatal("DoRequest mengembalikan nil")
	}
	if rec.Code != http.StatusTeapot || rec.Body.String() != "POST /x?a=1 isi" || rec.Header().Get("X-Method") != "POST" {
		t.Errorf("code=%d body=%q header=%q", rec.Code, rec.Body.String(), rec.Header().Get("X-Method"))
	}
	rec = DoRequest(echoHandler(), "", "/kosong", nil)
	if rec == nil || rec.Body.String() != "GET /kosong " {
		t.Errorf("method kosong harus GET; body = %q", rec.Body.String())
	}
}

func jsonRec(ct, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	if ct != "" {
		rec.Header().Set("Content-Type", ct)
	}
	rec.WriteString(body)
	return rec
}

func TestPemanasan02DecodeJSON(t *testing.T) {
	type user struct {
		ID   int    `json:"id"`
		Nama string `json:"nama"`
	}
	var u user
	if err := DecodeJSON(jsonRec("application/json; charset=utf-8", `{"id":7,"nama":"Ani"}`+"\n"), &u); err != nil || u != (user{7, "Ani"}) {
		t.Errorf("kasus valid: u=%+v err=%v", u, err)
	}
	bad := []struct{ name, ct, body string }{
		{"content-type salah", "text/plain", `{"id":1}`},
		{"tanpa content-type", "", `{"id":1}`},
		{"field tak dikenal", "application/json", `{"id":1,"umur":3}`},
		{"data sisa", "application/json", `{"id":1}{"id":2}`},
		{"bukan json", "application/json", `halo`},
	}
	for _, c := range bad {
		var u user
		if err := DecodeJSON(jsonRec(c.ct, c.body), &u); err == nil {
			t.Errorf("%s: mau error, dapat nil", c.name)
		}
	}
}

func TestSoal01JSONEqual(t *testing.T) {
	cases := []struct {
		a, b    string
		want    bool
		wantErr bool
	}{
		{`{"a":1,"b":[1,2]}`, `{ "b": [1, 2], "a": 1 }`, true, false},
		{`{"a":1}`, `{"a":1.0}`, true, false},
		{`[1,2]`, `[2,1]`, false, false},
		{`{"a":null}`, `{}`, false, false},
		{`{"a":{"x":"1"}}`, `{"a":{"x":1}}`, false, false},
		{`"halo"`, "\n\"halo\"\n", true, false},
		{`{"a":1}`, `{"a":1`, false, true},
		{`{}`, `{} {}`, false, true},
		{`bukan`, `{}`, false, true},
	}
	for _, c := range cases {
		got, err := JSONEqual([]byte(c.a), []byte(c.b))
		if got != c.want || (err != nil) != c.wantErr {
			t.Errorf("JSONEqual(%s, %s) = %v, %v; mau %v, error=%v", c.a, c.b, got, err, c.want, c.wantErr)
		}
	}
}

func TestSoal02RunTable(t *testing.T) {
	mux := http.NewServeMux()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if id == "" {
			http.Error(w, "id kosong", http.StatusBadRequest)
			return
		}
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":%q,"method":%q,"body":%q}`, id, r.Method, b)
	})
	mux.Handle("/users/{id}", h)

	cases := []Case{
		{Name: "lolos-get", Target: "/users/42", PathValues: map[string]string{"id": "42"},
			WantStatus: 200, WantBody: `"id":"42"`, WantHeader: map[string]string{"Content-Type": "application/json"}},
		{Name: "lolos-post", Method: "POST", Target: "/users/7", Body: "data", PathValues: map[string]string{"id": "7"},
			WantStatus: 200, WantBody: `"body":"data"`},
		{Name: "gagal-status", Target: "/users/1", PathValues: map[string]string{"id": "1"}, WantStatus: 201},
		{Name: "gagal-body", Target: "/users/1", PathValues: map[string]string{"id": "1"}, WantBody: "tidak-ada"},
		{Name: "gagal-header", Target: "/users/1", PathValues: map[string]string{"id": "1"},
			WantHeader: map[string]string{"Content-Type": "text/plain"}},
		{Name: "lolos-tanpa-pathvalue", Target: "/users/1", WantStatus: 400},
	}
	ft := &fakeTB{TB: t}
	RunTable(ft, h, cases) // handler dipanggil langsung, BUKAN lewat mux: PathValue harus dipasang manual

	if !ft.helper {
		t.Error("RunTable harus memanggil t.Helper()")
	}
	all := strings.Join(ft.msgs, "\n")
	for _, name := range []string{"gagal-status", "gagal-body", "gagal-header"} {
		if !strings.Contains(all, name) {
			t.Errorf("kasus %q gagal tapi tidak dilaporkan (atau pesannya tidak memuat nama kasus). Pesan:\n%s", name, all)
		}
	}
	for _, name := range []string{"lolos-get", "lolos-post", "lolos-tanpa-pathvalue"} {
		if strings.Contains(all, name) {
			t.Errorf("kasus %q seharusnya lolos tapi dilaporkan gagal. Pesan:\n%s", name, all)
		}
	}
	if strings.Contains(all, "FATAL") {
		t.Error("pakai t.Errorf, bukan t.Fatal, supaya kasus lain tetap diperiksa")
	}
}

func TestSoal03CheckGolden(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "testdata", "user.golden")
	got := []byte("{\n  \"id\": 1,\n  \"nama\": \"Ani\"\n}\n")

	if err := CheckGolden(path, got, false); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("golden belum ada: err = %v, mau membungkus fs.ErrNotExist", err)
	}
	if err := CheckGolden(path, got, true); err != nil {
		t.Fatalf("update: %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != string(got) {
		t.Fatalf("file golden tidak tertulis benar: %q, %v", b, err)
	}
	if err := CheckGolden(path, got, false); err != nil {
		t.Errorf("isi sama: err = %v, mau nil", err)
	}
	changed := []byte("{\n  \"id\": 1,\n  \"nama\": \"Budi\"\n}\n")
	err := CheckGolden(path, changed, false)
	if err == nil {
		t.Fatal("isi berbeda: mau error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "baris 3") || !strings.Contains(msg, "Budi") || !strings.Contains(msg, "Ani") {
		t.Errorf("pesan error harus menyebut \"baris 3\" dan kedua isi baris; dapat: %s", msg)
	}
	if err := CheckGolden(path, got[:len(got)-1], false); err == nil {
		t.Error("beda newline di akhir tetap harus terdeteksi")
	}
}

func TestSoal04FakeUpstream(t *testing.T) {
	var url string
	t.Run("pakai", func(t *testing.T) {
		f := NewFakeUpstream(t)
		if f == nil {
			t.Fatal("NewFakeUpstream mengembalikan nil")
		}
		url = f.URL()
		if !strings.HasPrefix(url, "http://127.0.0.1:") {
			t.Fatalf("URL() = %q", url)
		}
		f.Reply("GET /users/{id}", 200, `{"ok":true}`)

		var wg sync.WaitGroup
		for i := range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				resp, err := http.Get(fmt.Sprintf("%s/users/%d", url, i))
				if err != nil {
					t.Error(err)
					return
				}
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != 200 || string(b) != `{"ok":true}` {
					t.Errorf("status=%d body=%q", resp.StatusCode, b)
				}
			}()
		}
		wg.Wait()
		if n := f.Calls("GET /users/{id}"); n != 20 {
			t.Errorf("Calls = %d, mau 20", n)
		}

		f.Reply("GET /users/{id}", 503, "sibuk") // ganti jawaban, tidak boleh panic
		resp, err := http.Get(url + "/users/1")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 503 || string(b) != "sibuk" {
			t.Errorf("setelah Reply ulang: status=%d body=%q, mau 503 \"sibuk\"", resp.StatusCode, b)
		}
		if n := f.Calls("GET /users/{id}"); n != 21 {
			t.Errorf("Calls = %d, mau 21", n)
		}

		resp, err = http.Get(url + "/tidak-terdaftar")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Errorf("path tak terdaftar: status %d, mau 404", resp.StatusCode)
		}
		if n := f.Calls("POST /lain"); n != 0 {
			t.Errorf("Calls pattern tak terdaftar = %d, mau 0", n)
		}
	})
	if url == "" {
		return
	}
	c := &http.Client{Timeout: 2 * time.Second}
	if resp, err := c.Get(url + "/users/1"); err == nil {
		resp.Body.Close()
		t.Error("server masih hidup setelah test selesai; daftarkan srv.Close ke t.Cleanup")
	}
}

func TestSoal05ChunkRecorder(t *testing.T) {
	cr := NewChunkRecorder()
	if cr == nil || cr.ResponseRecorder == nil {
		t.Fatal("NewChunkRecorder harus mengembalikan recorder yang siap pakai")
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		io.WriteString(w, "a")
		if err := rc.Flush(); err != nil {
			t.Errorf("Flush lewat ResponseController gagal: %v", err)
		}
		io.WriteString(w, "b")
		io.WriteString(w, "c")
		rc.Flush()
		rc.Flush() // tidak ada data baru: tidak dicatat
		io.WriteString(w, "d")
	})
	h.ServeHTTP(cr, httptest.NewRequest(http.MethodGet, "/", nil))

	if want := []string{"a", "bc"}; !reflect.DeepEqual(cr.Chunks, want) {
		t.Errorf("Chunks = %q, mau %q", cr.Chunks, want)
	}
	if cr.Body.String() != "abcd" {
		t.Errorf("Body = %q, mau \"abcd\"", cr.Body.String())
	}
	if !cr.Flushed || cr.Code != 200 {
		t.Errorf("Flushed=%v Code=%d; Flush harus diteruskan ke ResponseRecorder", cr.Flushed, cr.Code)
	}
}

func TestSoal06BlockingHandler(t *testing.T) {
	h, canceled := BlockingHandler()
	if h == nil || canceled == nil {
		t.Fatal("BlockingHandler harus mengembalikan handler dan channel non-nil")
	}

	t.Run("recorder + context dibatalkan", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
		done := make(chan struct{})
		go func() {
			h.ServeHTTP(httptest.NewRecorder(), req)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("handler tidak return setelah context dibatalkan")
		}
		select {
		case <-canceled:
		case <-time.After(time.Second):
			t.Fatal("channel tidak ditutup setelah pembatalan")
		}
	})

	t.Run("server + Client.Timeout", func(t *testing.T) {
		h2, canceled2 := BlockingHandler()
		if canceled2 == nil {
			t.Fatal("channel nil")
		}
		srv := httptest.NewServer(h2)
		defer srv.Close()
		c := &http.Client{Timeout: 100 * time.Millisecond}
		var wg sync.WaitGroup
		for range 3 { // beberapa request: channel hanya boleh ditutup sekali (tanpa panic)
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := c.Get(srv.URL); err == nil {
					t.Error("request ke handler yang memblokir harus timeout")
				}
			}()
		}
		wg.Wait()
		select {
		case <-canceled2:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout client tidak terlihat oleh server (context request tidak dibatalkan?)")
		}
	})

	t.Run("instance terpisah", func(t *testing.T) {
		_, c3 := BlockingHandler()
		select {
		case <-c3:
			t.Error("channel instance baru sudah tertutup; setiap panggilan harus punya channel sendiri")
		default:
		}
	})
}

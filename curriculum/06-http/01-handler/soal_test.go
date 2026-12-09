package handlerlab

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// serve menjalankan h untuk satu request dan mengembalikan response hasil rekaman.
// Panic di handler diubah menjadi kegagalan test, supaya test lain tetap jalan.
func serve(t *testing.T, h http.Handler, method, target, body string) (res *http.Response, text string) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, r)
	rec := httptest.NewRecorder()
	func() {
		defer func() {
			if p := recover(); p != nil {
				t.Errorf("%s %s: handler panic: %v", method, target, p)
			}
		}()
		h.ServeHTTP(rec, req)
	}()
	res = rec.Result()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestPemanasan01Hello(t *testing.T) {
	cases := []struct{ target, want string }{
		{"/hello?nama=Budi", "Halo, Budi!"},
		{"/hello?nama=Siti%20Aminah", "Halo, Siti Aminah!"},
		{"/hello", "Halo, dunia!"},
		{"/hello?nama=", "Halo, dunia!"},
	}
	for _, c := range cases {
		res, body := serve(t, http.HandlerFunc(Hello), "GET", c.target, "")
		if res.StatusCode != 200 || body != c.want {
			t.Errorf("GET %s → %d %q, mau 200 %q", c.target, res.StatusCode, body, c.want)
		}
		if ct := res.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
			t.Errorf("GET %s: Content-Type = %q, mau \"text/plain; charset=utf-8\"", c.target, ct)
		}
	}
}

func TestPemanasan02NewMux(t *testing.T) {
	mux := NewMux()
	if mux == nil {
		t.Fatal("NewMux mengembalikan nil")
	}
	cases := []struct {
		method, target string
		code           int
		body           string
	}{
		{"GET", "/ping", 200, "pong"},
		{"GET", "/users/42", 200, "user 42"},
		{"GET", "/users/budi", 200, "user budi"},
		{"POST", "/ping", 405, ""},
		{"GET", "/users", 404, ""},
		{"GET", "/users/1/posts", 404, ""},
	}
	for _, c := range cases {
		res, body := serve(t, mux, c.method, c.target, "")
		if res.StatusCode != c.code {
			t.Errorf("%s %s → status %d, mau %d", c.method, c.target, res.StatusCode, c.code)
			continue
		}
		if c.body != "" && body != c.body {
			t.Errorf("%s %s → body %q, mau %q", c.method, c.target, body, c.body)
		}
	}
}

func TestSoal01WriteJSON(t *testing.T) {
	t.Run("sukses", func(t *testing.T) {
		rec := httptest.NewRecorder()
		err := WriteJSON(rec, http.StatusCreated, map[string]any{"id": 7, "name": "kopi"})
		if err != nil {
			t.Fatalf("error tak terduga: %v", err)
		}
		res := rec.Result() // header yang di-snapshot saat WriteHeader
		if res.StatusCode != 201 {
			t.Errorf("status %d, mau 201", res.StatusCode)
		}
		if ct := res.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q, mau \"application/json\" (di-set SEBELUM WriteHeader?)", ct)
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("body bukan JSON valid: %q", rec.Body.String())
		}
		if got["id"] != float64(7) || got["name"] != "kopi" {
			t.Errorf("body = %v", got)
		}
	})
	t.Run("gagal encode → 500", func(t *testing.T) {
		rec := httptest.NewRecorder()
		err := WriteJSON(rec, http.StatusOK, map[string]any{"ch": make(chan int)})
		if err == nil {
			t.Error("mau error untuk value yang tidak bisa di-encode")
		}
		res := rec.Result()
		if res.StatusCode != 500 {
			t.Errorf("status %d, mau 500", res.StatusCode)
		}
		if ct := res.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q, mau application/json", ct)
		}
		if b := strings.TrimSpace(rec.Body.String()); b != `{"error":"internal server error"}` {
			t.Errorf("body = %q, mau {\"error\":\"internal server error\"}", b)
		}
	})
	t.Run("nil slice tetap valid", func(t *testing.T) {
		rec := httptest.NewRecorder()
		_ = WriteJSON(rec, 200, []int{})
		if b := strings.TrimSpace(rec.Body.String()); b != "[]" {
			t.Errorf("body = %q, mau []", b)
		}
	})
}

func TestSoal02HitCounter(t *testing.T) {
	var c HitCounter // zero value harus siap pakai
	_, body := serve(t, &c, "GET", "/a", "")
	if body != "/a: 1" {
		t.Errorf("request pertama ke /a → %q, mau \"/a: 1\"", body)
	}
	_, body = serve(t, &c, "GET", "/a", "")
	if body != "/a: 2" {
		t.Errorf("request kedua ke /a → %q, mau \"/a: 2\"", body)
	}

	// Sama seperti server sungguhan: banyak request diproses bersamaan.
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			path := "/x"
			if i%2 == 0 {
				path = "/y"
			}
			req := httptest.NewRequest("GET", path, nil)
			func() {
				defer func() { recover() }()
				c.ServeHTTP(httptest.NewRecorder(), req)
			}()
			_ = c.Hits(path)
		}()
	}
	wg.Wait()
	if c.Hits("/x") != 50 || c.Hits("/y") != 50 || c.Hits("/a") != 2 || c.Hits("/none") != 0 {
		t.Errorf("Hits: /x=%d /y=%d /a=%d /none=%d, mau 50 50 2 0", c.Hits("/x"), c.Hits("/y"), c.Hits("/a"), c.Hits("/none"))
	}

	// Lewat server HTTP sungguhan (setiap koneksi di goroutine sendiri).
	srv := httptest.NewServer(&c)
	defer srv.Close()
	for range 3 {
		res, err := http.Get(srv.URL + "/real")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	if c.Hits("/real") != 3 {
		t.Errorf("Hits(/real) = %d, mau 3", c.Hits("/real"))
	}
}

func TestSoal03ItemAPI(t *testing.T) {
	api := NewItemAPI()
	if api == nil {
		t.Fatal("NewItemAPI mengembalikan nil")
	}

	res, body := serve(t, api, "GET", "/items", "")
	if res.StatusCode != 200 || strings.TrimSpace(body) != "[]" {
		t.Fatalf("GET /items awal → %d %q, mau 200 []", res.StatusCode, body)
	}

	res, body = serve(t, api, "POST", "/items", `{"name":"kopi"}`)
	if res.StatusCode != 201 {
		t.Fatalf("POST /items → %d %q, mau 201", res.StatusCode, body)
	}
	var it Item
	if err := json.Unmarshal([]byte(body), &it); err != nil || it.ID != 1 || it.Name != "kopi" {
		t.Errorf("POST /items body = %q, mau {\"id\":1,\"name\":\"kopi\"}", body)
	}
	if loc := res.Header.Get("Location"); loc != "/items/1" {
		t.Errorf("Location = %q, mau /items/1", loc)
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, mau application/json", ct)
	}
	serve(t, api, "POST", "/items", `{"name":"teh"}`)

	for _, bad := range []string{`{"name":""}`, `bukan json`, `{}`} {
		if res, _ := serve(t, api, "POST", "/items", bad); res.StatusCode != 400 {
			t.Errorf("POST /items %s → %d, mau 400", bad, res.StatusCode)
		}
	}

	res, body = serve(t, api, "GET", "/items/2", "")
	if res.StatusCode != 200 || !strings.Contains(body, `"teh"`) {
		t.Errorf("GET /items/2 → %d %q", res.StatusCode, body)
	}
	cases := []struct {
		method, target string
		code           int
	}{
		{"GET", "/items/99", 404},
		{"GET", "/items/abc", 400},
		{"DELETE", "/items/1", 204},
		{"DELETE", "/items/1", 404},
		{"GET", "/items/1", 404},
		{"PUT", "/items/2", 405},
		{"PATCH", "/items", 405},
		{"GET", "/other", 404},
	}
	for _, c := range cases {
		if res, _ := serve(t, api, c.method, c.target, ""); res.StatusCode != c.code {
			t.Errorf("%s %s → %d, mau %d", c.method, c.target, res.StatusCode, c.code)
		}
	}
	res, _ = serve(t, api, "PUT", "/items/2", "")
	if allow := res.Header.Get("Allow"); !strings.Contains(allow, "GET") || !strings.Contains(allow, "DELETE") {
		t.Errorf("405 harus menyertakan header Allow berisi GET dan DELETE, dapat %q", allow)
	}

	res, body = serve(t, api, "GET", "/items", "")
	var list []Item
	if err := json.Unmarshal([]byte(body), &list); err != nil || len(list) != 1 || list[0].ID != 2 {
		t.Errorf("GET /items setelah delete → %d %q, mau [{2 teh}]", res.StatusCode, body)
	}

	t.Run("POST bersamaan: ID unik", func(t *testing.T) {
		api := NewItemAPI()
		var wg sync.WaitGroup
		var mu sync.Mutex
		ids := map[int]bool{}
		for i := range 50 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				req := httptest.NewRequest("POST", "/items", strings.NewReader(fmt.Sprintf(`{"name":"n%d"}`, i)))
				rec := httptest.NewRecorder()
				func() {
					defer func() { recover() }()
					api.ServeHTTP(rec, req)
				}()
				var it Item
				_ = json.Unmarshal(rec.Body.Bytes(), &it)
				mu.Lock()
				ids[it.ID] = true
				mu.Unlock()
			}()
		}
		wg.Wait()
		for id := 1; id <= 50; id++ {
			if !ids[id] {
				t.Fatalf("ID %d tidak pernah dibuat; ID harus unik 1..50, dapat %v", id, ids)
			}
		}
		_, body := serve(t, api, "GET", "/items", "")
		var list []Item
		_ = json.Unmarshal([]byte(body), &list)
		if len(list) != 50 {
			t.Fatalf("GET /items: %d item, mau 50", len(list))
		}
		for i, it := range list {
			if it.ID != i+1 {
				t.Fatalf("list harus terurut berdasarkan ID; index %d berisi ID %d", i, it.ID)
			}
		}
	})
}

func TestSoal04MatchPattern(t *testing.T) {
	cases := []struct {
		pattern, path string
		ok            bool
		want          map[string]string
	}{
		{"/ping", "/ping", true, map[string]string{}},
		{"/ping", "/pong", false, nil},
		{"/", "/", true, map[string]string{}},
		{"/", "/a", false, nil},
		{"/users/{id}", "/users/42", true, map[string]string{"id": "42"}},
		{"/users/{id}", "/users", false, nil},
		{"/users/{id}", "/users/", false, nil},
		{"/users/{id}", "/users/42/x", false, nil},
		{"/users/{uid}/posts/{pid}", "/users/7/posts/99", true, map[string]string{"uid": "7", "pid": "99"}},
		{"/users/{uid}/posts/{pid}", "/users/7/comments/99", false, nil},
		{"/files/{path...}", "/files/a/b/c.txt", true, map[string]string{"path": "a/b/c.txt"}},
		{"/files/{path...}", "/files/x", true, map[string]string{"path": "x"}},
		{"/files/{path...}", "/files/", true, map[string]string{"path": ""}},
		{"/files/{path...}", "/files", false, nil},
		{"/a/", "/a", false, nil},
		{"/a/", "/a/", true, map[string]string{}},
	}
	for _, c := range cases {
		got, ok := MatchPattern(c.pattern, c.path)
		if ok != c.ok {
			t.Errorf("MatchPattern(%q, %q) ok = %v, mau %v", c.pattern, c.path, ok, c.ok)
			continue
		}
		if !ok {
			if got != nil {
				t.Errorf("MatchPattern(%q, %q): tidak cocok harus mengembalikan map nil", c.pattern, c.path)
			}
			continue
		}
		if got == nil || !maps.Equal(got, c.want) {
			t.Errorf("MatchPattern(%q, %q) = %v, mau %v (non-nil)", c.pattern, c.path, got, c.want)
		}
	}
}

func TestSoal05Router(t *testing.T) {
	var rt Router // zero value siap pakai
	reply := func(name string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, "%s id=%s path=%s", name, r.PathValue("id"), r.PathValue("path"))
		})
	}
	rt.Handle("GET", "/users/{id}", reply("getUser"))
	rt.Handle("GET", "/users/me", reply("me"))
	rt.Handle("DELETE", "/users/{id}", reply("delUser"))
	rt.Handle("", "/health", reply("health"))
	rt.Handle("GET", "/files/{path...}", reply("files"))
	rt.Handle("GET", "/files/{id}", reply("oneFile"))
	rt.Handle("", "/any/{id}", reply("anyMethod"))
	rt.Handle("POST", "/any/{id}", reply("postAny"))

	cases := []struct {
		method, target string
		code           int
		body           string
	}{
		{"GET", "/users/42", 200, "getUser id=42 path="},
		{"GET", "/users/me", 200, "me id= path="},
		{"DELETE", "/users/me", 200, "delUser id=me path="},
		{"HEAD", "/users/42", 200, "getUser id=42 path="},
		{"POST", "/health", 200, "health id= path="},
		{"GET", "/health", 200, "health id= path="},
		{"GET", "/files/a/b.txt", 200, "files id= path=a/b.txt"},
		{"GET", "/files/b.txt", 200, "oneFile id=b.txt path="},
		{"PUT", "/any/1", 200, "anyMethod id=1 path="},
		{"POST", "/any/1", 200, "postAny id=1 path="},
		{"GET", "/nope", 404, ""},
		{"GET", "/users", 404, ""},
		{"PUT", "/users/42", 405, ""},
	}
	for _, c := range cases {
		res, body := serve(t, &rt, c.method, c.target, "")
		if res.StatusCode != c.code {
			t.Errorf("%s %s → status %d, mau %d", c.method, c.target, res.StatusCode, c.code)
			continue
		}
		if c.body != "" && body != c.body {
			t.Errorf("%s %s → %q, mau %q", c.method, c.target, body, c.body)
		}
	}
	res, _ := serve(t, &rt, "PUT", "/users/42", "")
	if allow := res.Header.Get("Allow"); allow != "DELETE, GET, HEAD" {
		t.Errorf("Allow = %q, mau \"DELETE, GET, HEAD\" (urut, HEAD ikut karena ada GET)", allow)
	}
	res, _ = serve(t, &rt, "POST", "/users/me", "")
	if allow := res.Header.Get("Allow"); res.StatusCode != 405 || allow != "DELETE, GET, HEAD" {
		t.Errorf("POST /users/me → %d Allow=%q, mau 405 \"DELETE, GET, HEAD\"", res.StatusCode, allow)
	}

	t.Run("aman dipanggil bersamaan", func(t *testing.T) {
		var wg sync.WaitGroup
		for range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				serve(t, &rt, "GET", "/users/1", "")
			}()
		}
		wg.Wait()
	})
}

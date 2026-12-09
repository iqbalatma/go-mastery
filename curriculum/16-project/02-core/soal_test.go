package linkcorelab

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// ===== helper =====

// guard mengubah panic di goroutine test menjadi kegagalan test biasa,
// supaya satu soal yang panic tidak membunuh test soal lain.
func guard(t *testing.T) {
	t.Helper()
	if r := recover(); r != nil {
		t.Fatalf("panic: %v", r)
	}
}

// openDB membuka SQLite di file sementara. busy_timeout mencegah SQLITE_BUSY
// saat beberapa koneksi menulis berdekatan.
func openDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "linkpendek.db") + "?_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// schemaDB membuka DB dan menerapkan Migrations langsung (tanpa Migrate milikmu),
// supaya soal selain Soal 1 tidak bergantung pada Migrate.
func schemaDB(t *testing.T) *sql.DB {
	t.Helper()
	db := openDB(t)
	for _, m := range Migrations {
		if _, err := db.Exec(m); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func insertRaw(t *testing.T, db *sql.DB, code string, owner int64) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO links (code, target_url, owner_id, created_at) VALUES (?, ?, ?, ?)`,
		code, "https://example.com/"+code, owner, time.Now().UnixNano())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func clicksOf(t *testing.T, db *sql.DB, code string) int64 {
	t.Helper()
	var n int64
	if err := db.QueryRow(`SELECT clicks FROM links WHERE code = ?`, code).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func fields(err error) map[string]string {
	var ve *ValidationError
	if errors.As(err, &ve) {
		return ve.Fields
	}
	return nil
}

// ===== Pemanasan =====

func TestPemanasan01WriteJSON(t *testing.T) {
	defer guard(t)
	rec := httptest.NewRecorder()
	err := WriteJSON(rec, http.StatusCreated, map[string]any{"code": "abc", "n": 1})
	if err != nil {
		t.Fatalf("WriteJSON error: %v", err)
	}
	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, mau 201", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if got := rec.Body.String(); got != `{"code":"abc","n":1}`+"\n" {
		t.Errorf("body = %q", got)
	}

	t.Run("gagal encode tidak menulis apa pun", func(t *testing.T) {
		defer guard(t)
		rec := httptest.NewRecorder()
		err := WriteJSON(rec, http.StatusOK, map[string]any{"ch": make(chan int)})
		if err == nil {
			t.Fatal("encode channel harus error")
		}
		if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" || rec.Code != 200 {
			t.Errorf("respons sudah tertulis sebagian: code=%d header=%v body=%q", rec.Code, rec.Header(), rec.Body.String())
		}
		// Pemanggil masih harus bisa menulis error setelahnya.
		WriteError(rec, errors.New("boom"))
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("setelah WriteJSON gagal, WriteError harus bisa menulis 500; dapat %d", rec.Code)
		}
	})
}

func TestPemanasan02ParseLimit(t *testing.T) {
	defer guard(t)
	cases := []struct {
		in      string
		want    int
		wantErr bool
	}{
		{"", 20, false},
		{"1", 1, false},
		{"50", 50, false},
		{"100", 100, false},
		{"101", 100, false},
		{"100000", 100, false},
		{"0", 0, true},
		{"-5", 0, true},
		{"abc", 0, true},
		{"10.5", 0, true},
	}
	for _, c := range cases {
		got, err := ParseLimit(c.in)
		if c.wantErr {
			if _, ok := fields(err)["limit"]; !ok {
				t.Errorf("ParseLimit(%q) error = %v, mau *ValidationError field \"limit\"", c.in, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("ParseLimit(%q) = %d, %v; mau %d, nil", c.in, got, err, c.want)
		}
	}
}

// ===== Soal 1 =====

func TestSoal01MigrateDanStore(t *testing.T) {
	defer guard(t)
	ctx := context.Background()

	t.Run("migrate dari kosong lalu idempotent", func(t *testing.T) {
		defer guard(t)
		db := openDB(t)
		for i := range 3 {
			if err := Migrate(ctx, db); err != nil {
				t.Fatalf("Migrate ke-%d: %v", i+1, err)
			}
		}
		var tables int
		db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('users','links','schema_migrations')`).Scan(&tables)
		if tables != 3 {
			t.Errorf("tabel users/links/schema_migrations: %d dari 3", tables)
		}
		var idx int
		db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='index' AND name='links_owner_id'`).Scan(&idx)
		if idx != 1 {
			t.Error("index links_owner_id tidak dibuat")
		}
		var n, max int
		db.QueryRow(`SELECT count(*), COALESCE(MAX(version),0) FROM schema_migrations`).Scan(&n, &max)
		if n != len(Migrations) || max != len(Migrations) {
			t.Errorf("schema_migrations: %d baris, versi max %d; mau %d dan %d", n, max, len(Migrations), len(Migrations))
		}
	})

	t.Run("hanya menjalankan migrasi yang belum", func(t *testing.T) {
		defer guard(t)
		db := openDB(t)
		db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY)`)
		db.Exec(Migrations[0])
		db.Exec(`INSERT INTO schema_migrations (version) VALUES (1)`)
		if err := Migrate(ctx, db); err != nil {
			t.Fatalf("Migrate menjalankan ulang migrasi 1? error: %v", err)
		}
		var links int
		db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='links'`).Scan(&links)
		if links != 1 {
			t.Error("migrasi 2 (links) tidak diterapkan")
		}
	})

	t.Run("store", func(t *testing.T) {
		defer guard(t)
		db := schemaDB(t)
		st := NewStore(db)
		if st == nil {
			t.Fatal("NewStore mengembalikan nil")
		}
		created := time.Date(2026, 3, 4, 5, 6, 7, 891011, time.UTC)
		in := Link{Code: "promo", TargetURL: "https://example.com/promo", OwnerID: 7, Clicks: 99, CreatedAt: created}
		l, err := st.Create(ctx, in)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if l.ID <= 0 || l.Code != "promo" || l.OwnerID != 7 || l.Clicks != 0 || !l.CreatedAt.Equal(created) {
			t.Errorf("Create mengembalikan %+v", l)
		}

		got, err := st.GetByCode(ctx, "promo")
		if err != nil {
			t.Fatalf("GetByCode: %v", err)
		}
		want := Link{ID: l.ID, Code: "promo", TargetURL: "https://example.com/promo", OwnerID: 7, CreatedAt: created}
		if got != want {
			t.Errorf("GetByCode = %+v\nmau        %+v", got, want)
		}
		if got.CreatedAt.Location() != time.UTC {
			t.Errorf("CreatedAt harus UTC, dapat %v", got.CreatedAt.Location())
		}

		_, err = st.Create(ctx, Link{Code: "promo", TargetURL: "https://x.test", OwnerID: 8, CreatedAt: created})
		if !errors.Is(err, ErrConflict) {
			t.Errorf("Create kode duplikat: error = %v, mau ErrConflict", err)
		}
		if _, err := st.GetByCode(ctx, "tidakada"); !errors.Is(err, ErrNotFound) {
			t.Errorf("GetByCode kode tidak ada: error = %v, mau ErrNotFound", err)
		}
	})
}

// ===== Soal 2 =====

func TestSoal02ListDanDelete(t *testing.T) {
	defer guard(t)
	ctx := context.Background()

	t.Run("cursor", func(t *testing.T) {
		defer guard(t)
		for _, id := range []int64{1, 42, 1 << 40} {
			c := EncodeCursor(id)
			if c == "" || c == strconv.FormatInt(id, 10) || strings.ContainsAny(c, "=+/") {
				t.Errorf("EncodeCursor(%d) = %q: harus opak dan URL-safe tanpa padding", id, c)
			}
			got, err := DecodeCursor(c)
			if err != nil || got != id {
				t.Errorf("DecodeCursor(EncodeCursor(%d)) = %d, %v", id, got, err)
			}
		}
		for _, bad := range []string{"!!!", "aWQ6YWJj" /* id:abc */, "eHl6OjE" /* xyz:1 */, "aWQ6LTE" /* id:-1 */} {
			if _, err := DecodeCursor(bad); fields(err)["cursor"] == "" {
				t.Errorf("DecodeCursor(%q) error = %v, mau *ValidationError field \"cursor\"", bad, err)
			}
		}
	})

	t.Run("list keyset", func(t *testing.T) {
		defer guard(t)
		db := schemaDB(t)
		st := NewStore(db)
		var mine []int64
		for i := range 25 {
			mine = append(mine, insertRaw(t, db, fmt.Sprintf("u1-%02d", i), 1))
			if i%5 == 0 {
				insertRaw(t, db, fmt.Sprintf("u2-%02d", i), 2)
			}
		}
		var seen []int64
		cursor := ""
		sizes := []int{}
		for page := 0; page < 10; page++ {
			items, next, err := st.List(ctx, 1, cursor, 10)
			if err != nil {
				t.Fatalf("List halaman %d: %v", page+1, err)
			}
			sizes = append(sizes, len(items))
			for _, l := range items {
				if l.OwnerID != 1 {
					t.Fatalf("List mengembalikan link milik owner %d", l.OwnerID)
				}
				seen = append(seen, l.ID)
			}
			if page == 0 {
				// Link baru yang masuk setelah halaman 1 tidak boleh menggeser halaman berikutnya.
				insertRaw(t, db, "u1-baru", 1)
			}
			if next == "" {
				break
			}
			cursor = next
		}
		if fmt.Sprint(sizes) != "[10 10 5]" {
			t.Errorf("ukuran halaman = %v, mau [10 10 5]", sizes)
		}
		if len(seen) != 25 {
			t.Fatalf("total item %d, mau 25", len(seen))
		}
		for i := range seen {
			if seen[i] != mine[24-i] {
				t.Fatalf("urutan salah di posisi %d: dapat id %d, mau %d (id menurun, tanpa duplikat)", i, seen[i], mine[24-i])
			}
		}

		items, next, err := st.List(ctx, 2, "", 5)
		if err != nil || len(items) != 5 || next != "" {
			t.Errorf("owner 2 punya tepat 5 link, limit 5: len=%d next=%q err=%v; next harus \"\"", len(items), next, err)
		}
		items, next, err = st.List(ctx, 3, "", 10)
		if err != nil || items == nil || len(items) != 0 || next != "" {
			t.Errorf("owner tanpa link: items=%#v next=%q err=%v; mau []Link{} non-nil", items, next, err)
		}
		if _, _, err := st.List(ctx, 1, "rusak!", 10); fields(err)["cursor"] == "" {
			t.Errorf("cursor rusak: error = %v, mau *ValidationError field cursor", err)
		}
	})

	t.Run("delete hanya milik sendiri", func(t *testing.T) {
		defer guard(t)
		db := schemaDB(t)
		st := NewStore(db)
		insertRaw(t, db, "punyasatu", 1)
		if err := st.Delete(ctx, "punyasatu", 2); !errors.Is(err, ErrNotFound) {
			t.Errorf("owner lain menghapus: error = %v, mau ErrNotFound", err)
		}
		var n int
		db.QueryRow(`SELECT count(*) FROM links WHERE code='punyasatu'`).Scan(&n)
		if n != 1 {
			t.Fatal("link terhapus oleh owner lain!")
		}
		if err := st.Delete(ctx, "punyasatu", 1); err != nil {
			t.Errorf("owner menghapus: %v", err)
		}
		db.QueryRow(`SELECT count(*) FROM links WHERE code='punyasatu'`).Scan(&n)
		if n != 0 {
			t.Error("link masih ada setelah Delete")
		}
		if err := st.Delete(ctx, "punyasatu", 1); !errors.Is(err, ErrNotFound) {
			t.Errorf("hapus dua kali: error = %v, mau ErrNotFound", err)
		}
	})
}

// ===== Soal 3 =====

// seqGen mengembalikan kode dari daftar secara berurutan (kode terakhir diulang).
type seqGen struct {
	codes []string
	calls int
	err   error
}

func (g *seqGen) next() (string, error) {
	g.calls++
	if g.err != nil {
		return "", g.err
	}
	return g.codes[min(g.calls-1, len(g.codes)-1)], nil
}

func TestSoal03Service(t *testing.T) {
	defer guard(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	setup := func(t *testing.T, codes ...string) (*Service, *seqGen, *sql.DB) {
		db := schemaDB(t)
		g := &seqGen{codes: codes}
		return &Service{Store: NewStore(db), NewCode: g.next, Now: func() time.Time { return now }}, g, db
	}
	count := func(db *sql.DB) (n int) {
		db.QueryRow(`SELECT count(*) FROM links`).Scan(&n)
		return
	}

	t.Run("sukses dengan normalisasi", func(t *testing.T) {
		defer guard(t)
		svc, g, _ := setup(t, "abc1234")
		l, err := svc.Create(ctx, 7, CreateLinkInput{URL: "  HTTPS://Example.COM/Path?q=1 "})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if l.ID == 0 || l.Code != "abc1234" || l.TargetURL != "https://example.com/Path?q=1" || l.OwnerID != 7 || !l.CreatedAt.Equal(now) {
			t.Errorf("Create = %+v", l)
		}
		if g.calls != 1 {
			t.Errorf("NewCode dipanggil %d kali, mau 1", g.calls)
		}
		got, err := svc.Store.GetByCode(ctx, "abc1234")
		if err != nil || got.TargetURL != "https://example.com/Path?q=1" {
			t.Errorf("tidak tersimpan dengan benar: %+v %v", got, err)
		}
	})

	t.Run("validasi mengumpulkan semua field", func(t *testing.T) {
		defer guard(t)
		svc, g, db := setup(t, "x")
		_, err := svc.Create(ctx, 1, CreateLinkInput{URL: "ftp://files.example", Code: "a!"})
		f := fields(err)
		if f["url"] == "" || f["code"] == "" {
			t.Errorf("error = %v, mau *ValidationError dengan field url DAN code", err)
		}
		_, err = svc.Create(ctx, 1, CreateLinkInput{URL: "https://ok.example", Code: "Admin"})
		if fields(err)["code"] == "" {
			t.Errorf("kode tercadang 'Admin': error = %v, mau field code", err)
		}
		if count(db) != 0 || g.calls != 0 {
			t.Errorf("input tidak valid tidak boleh menyentuh DB/generator (rows=%d, calls=%d)", count(db), g.calls)
		}
	})

	t.Run("alias kustom bentrok tanpa retry", func(t *testing.T) {
		defer guard(t)
		svc, g, _ := setup(t, "acak001")
		if _, err := svc.Create(ctx, 1, CreateLinkInput{URL: "https://a.example", Code: "promo"}); err != nil {
			t.Fatalf("alias pertama: %v", err)
		}
		_, err := svc.Create(ctx, 2, CreateLinkInput{URL: "https://b.example", Code: "promo"})
		if !errors.Is(err, ErrConflict) {
			t.Errorf("alias bentrok: error = %v, mau ErrConflict", err)
		}
		if g.calls != 0 {
			t.Errorf("alias kustom tidak boleh memanggil NewCode (calls=%d)", g.calls)
		}
	})

	t.Run("retry saat kode acak bentrok", func(t *testing.T) {
		defer guard(t)
		svc, g, db := setup(t, "taken01", "taken02", "fresh01")
		insertRaw(t, db, "taken01", 9)
		insertRaw(t, db, "taken02", 9)
		l, err := svc.Create(ctx, 1, CreateLinkInput{URL: "https://c.example"})
		if err != nil || l.Code != "fresh01" {
			t.Errorf("Create = %+v, %v; mau kode fresh01", l, err)
		}
		if g.calls != 3 {
			t.Errorf("NewCode dipanggil %d kali, mau 3", g.calls)
		}
	})

	t.Run("percobaan habis", func(t *testing.T) {
		defer guard(t)
		svc, g, db := setup(t, "taken01")
		insertRaw(t, db, "taken01", 9)
		svc.MaxAttempts = 3
		_, err := svc.Create(ctx, 1, CreateLinkInput{URL: "https://d.example"})
		if !errors.Is(err, ErrCodeSpaceExhausted) || errors.Is(err, ErrConflict) {
			t.Errorf("error = %v; mau ErrCodeSpaceExhausted dan BUKAN ErrConflict", err)
		}
		if g.calls != 3 {
			t.Errorf("MaxAttempts 3: NewCode dipanggil %d kali", g.calls)
		}
		svc.MaxAttempts = 0
		g.calls = 0
		svc.Create(ctx, 1, CreateLinkInput{URL: "https://d.example"})
		if g.calls != 5 {
			t.Errorf("MaxAttempts 0 harus default 5; NewCode dipanggil %d kali", g.calls)
		}
	})

	t.Run("error generator diteruskan", func(t *testing.T) {
		defer guard(t)
		svc, g, _ := setup(t)
		g.err = errors.New("entropy habis")
		if _, err := svc.Create(ctx, 1, CreateLinkInput{URL: "https://e.example"}); !errors.Is(err, g.err) {
			t.Errorf("error = %v, mau membungkus error generator", err)
		}
	})
}

// ===== Soal 4 =====

func TestSoal04DecodeJSON(t *testing.T) {
	defer guard(t)
	req := func(ct, body string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/links", strings.NewReader(body))
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		return r
	}
	ok := []struct{ ct, body string }{
		{"application/json", `{"url":"https://a.example","code":"promo"}`},
		{"application/json; charset=utf-8", `{"url":"https://a.example","code":"promo"}`},
		{"Application/JSON", "  {\"url\":\"https://a.example\",\"code\":\"promo\"}\n\n"},
	}
	for _, c := range ok {
		var in CreateLinkInput
		if err := DecodeJSON(req(c.ct, c.body), &in); err != nil || in.URL != "https://a.example" || in.Code != "promo" {
			t.Errorf("DecodeJSON(%q, %q) = %+v, %v", c.ct, c.body, in, err)
		}
	}
	bad := []struct{ name, ct, body string }{
		{"tanpa Content-Type", "", `{"url":"x"}`},
		{"text/plain", "text/plain", `{"url":"x"}`},
		{"body kosong", "application/json", ``},
		{"JSON rusak", "application/json", `{"url":`},
		{"tipe salah", "application/json", `{"url":123}`},
		{"field tak dikenal", "application/json", `{"url":"x","admin":true}`},
		{"dua objek", "application/json", `{"url":"x"} {"url":"y"}`},
		{"sampah di belakang", "application/json", `{"url":"x"}}`},
		{"array", "application/json", `[{"url":"x"}]`},
	}
	for _, c := range bad {
		var in CreateLinkInput
		err := DecodeJSON(req(c.ct, c.body), &in)
		if fields(err)["body"] == "" {
			t.Errorf("%s: error = %v, mau *ValidationError field \"body\"", c.name, err)
		}
	}
}

// ===== Soal 5 =====

type apiErr struct {
	Error ErrorBody `json:"error"`
}

func TestSoal05Handler(t *testing.T) {
	defer guard(t)
	db := schemaDB(t)
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	var genN int
	svc := &Service{
		Store:   NewStore(db),
		NewCode: func() (string, error) { genN++; return fmt.Sprintf("k%06d", genN), nil },
		Now:     func() time.Time { return now },
	}
	var mu sync.Mutex
	var clicked []string
	h := NewHandler(svc, "https://lnk.example", func(code string) {
		mu.Lock()
		clicked = append(clicked, code)
		mu.Unlock()
	})
	if h == nil {
		t.Fatal("NewHandler mengembalikan nil")
	}

	do := func(method, path, user, body string) (rec *httptest.ResponseRecorder) {
		t.Helper()
		var r *http.Request
		if body != "" {
			r = httptest.NewRequest(method, path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
		} else {
			r = httptest.NewRequest(method, path, nil)
		}
		if user != "" {
			r.Header.Set("X-User-ID", user)
		}
		rec = httptest.NewRecorder()
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("%s %s panic: %v", method, path, p)
				}
			}()
			h.ServeHTTP(rec, r)
		}()
		return rec
	}
	errCode := func(rec *httptest.ResponseRecorder) string {
		var e apiErr
		json.Unmarshal(rec.Body.Bytes(), &e)
		return e.Error.Code
	}

	t.Run("tanpa owner → 401", func(t *testing.T) {
		for _, u := range []string{"", "abc", "0", "-3"} {
			rec := do("POST", "/api/links", u, `{"url":"https://a.example"}`)
			if rec.Code != 401 || errCode(rec) != "unauthorized" {
				t.Errorf("X-User-ID=%q: %d %s", u, rec.Code, rec.Body)
			}
		}
		if rec := do("GET", "/api/links", "", ""); rec.Code != 401 {
			t.Errorf("GET /api/links tanpa owner: %d", rec.Code)
		}
	})

	var created LinkResponse
	t.Run("POST /api/links", func(t *testing.T) {
		rec := do("POST", "/api/links", "7", `{"url":"HTTPS://Example.com/halo"}`)
		if rec.Code != 201 {
			t.Fatalf("status %d, body %s", rec.Code, rec.Body)
		}
		if !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
			t.Errorf("Content-Type %q", rec.Header().Get("Content-Type"))
		}
		json.Unmarshal(rec.Body.Bytes(), &created)
		want := LinkResponse{Code: "k000001", ShortURL: "https://lnk.example/k000001", URL: "https://example.com/halo", CreatedAt: now}
		if !created.CreatedAt.Equal(now) || created.Code != want.Code || created.ShortURL != want.ShortURL || created.URL != want.URL {
			t.Errorf("body = %+v\nmau    %+v", created, want)
		}

		rec = do("POST", "/api/links", "7", `{"url":"javascript:alert(1)"}`)
		var e apiErr
		json.Unmarshal(rec.Body.Bytes(), &e)
		if rec.Code != 400 || e.Error.Code != "validation_failed" || e.Error.Fields["url"] == "" {
			t.Errorf("url tidak valid: %d %s", rec.Code, rec.Body)
		}
		if rec := do("POST", "/api/links", "7", `{"url":"https://a.example","admin":true}`); rec.Code != 400 {
			t.Errorf("field tak dikenal: %d", rec.Code)
		}
		do("POST", "/api/links", "7", `{"url":"https://a.example","code":"promo"}`)
		if rec := do("POST", "/api/links", "8", `{"url":"https://b.example","code":"promo"}`); rec.Code != 409 || errCode(rec) != "conflict" {
			t.Errorf("alias bentrok: %d %s", rec.Code, rec.Body)
		}
	})

	t.Run("GET /{code} redirect", func(t *testing.T) {
		rec := do("GET", "/k000001", "", "")
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://example.com/halo" {
			t.Errorf("redirect: %d Location=%q", rec.Code, rec.Header().Get("Location"))
		}
		mu.Lock()
		got := fmt.Sprint(clicked)
		mu.Unlock()
		if got != "[k000001]" {
			t.Errorf("onClick dipanggil dengan %s, mau [k000001]", got)
		}
		rec = do("GET", "/tidakada", "", "")
		if rec.Code != 404 || errCode(rec) != "not_found" {
			t.Errorf("kode tidak ada: %d %s", rec.Code, rec.Body)
		}
	})

	t.Run("GET /api/links/{code} hanya pemilik", func(t *testing.T) {
		rec := do("GET", "/api/links/k000001", "7", "")
		var lr LinkResponse
		json.Unmarshal(rec.Body.Bytes(), &lr)
		if rec.Code != 200 || lr.Code != "k000001" {
			t.Errorf("pemilik: %d %s", rec.Code, rec.Body)
		}
		if rec := do("GET", "/api/links/k000001", "8", ""); rec.Code != 404 {
			t.Errorf("bukan pemilik harus 404 (bukan 403/200): %d", rec.Code)
		}
	})

	t.Run("GET /api/links pagination", func(t *testing.T) {
		for i := range 3 {
			do("POST", "/api/links", "20", fmt.Sprintf(`{"url":"https://p.example/%d"}`, i))
		}
		type page struct {
			Items      []LinkResponse `json:"items"`
			NextCursor string         `json:"next_cursor"`
		}
		var p1, p2 page
		rec := do("GET", "/api/links?limit=2", "20", "")
		json.Unmarshal(rec.Body.Bytes(), &p1)
		if rec.Code != 200 || len(p1.Items) != 2 || p1.NextCursor == "" || p1.Items[0].URL != "https://p.example/2" {
			t.Fatalf("halaman 1: %d %s", rec.Code, rec.Body)
		}
		rec = do("GET", "/api/links?limit=2&cursor="+p1.NextCursor, "20", "")
		json.Unmarshal(rec.Body.Bytes(), &p2)
		if rec.Code != 200 || len(p2.Items) != 1 || p2.NextCursor != "" || p2.Items[0].URL != "https://p.example/0" {
			t.Errorf("halaman 2: %d %s", rec.Code, rec.Body)
		}
		if rec := do("GET", "/api/links?limit=abc", "20", ""); rec.Code != 400 {
			t.Errorf("limit=abc: %d", rec.Code)
		}
		if rec := do("GET", "/api/links?cursor=rusak!", "20", ""); rec.Code != 400 {
			t.Errorf("cursor rusak: %d", rec.Code)
		}
		rec = do("GET", "/api/links", "99", "")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"items":[]`) {
			t.Errorf("owner tanpa link harus items [] (bukan null): %s", rec.Body)
		}
	})

	t.Run("DELETE", func(t *testing.T) {
		if rec := do("DELETE", "/api/links/k000001", "8", ""); rec.Code != 404 {
			t.Errorf("hapus milik orang lain: %d", rec.Code)
		}
		rec := do("DELETE", "/api/links/k000001", "7", "")
		if rec.Code != 204 || rec.Body.Len() != 0 {
			t.Errorf("hapus: %d body=%q", rec.Code, rec.Body)
		}
		if rec := do("GET", "/k000001", "", ""); rec.Code != 404 {
			t.Errorf("setelah dihapus, redirect harus 404: %d", rec.Code)
		}
	})

	t.Run("method salah → 405", func(t *testing.T) {
		if rec := do("PUT", "/api/links", "7", ""); rec.Code != 405 {
			t.Errorf("PUT /api/links: %d", rec.Code)
		}
	})
}

// ===== Soal 6 =====

func TestSoal06ClickCounter(t *testing.T) {
	defer guard(t)
	ctx := context.Background()

	t.Run("Inc konkuren lalu Flush", func(t *testing.T) {
		defer guard(t)
		db := schemaDB(t)
		for _, c := range []string{"a", "b", "c"} {
			insertRaw(t, db, c, 1)
		}
		cc := NewClickCounter(db)
		var wg sync.WaitGroup
		for g := range 50 {
			wg.Go(func() {
				defer func() { recover() }()
				for i := range 100 {
					cc.Inc([]string{"a", "b", "c", "hilang"}[(g+i)%4])
				}
			})
		}
		wg.Wait()
		if err := cc.Flush(ctx); err != nil {
			t.Fatalf("Flush: %v", err)
		}
		for _, c := range []string{"a", "b", "c"} {
			if n := clicksOf(t, db, c); n != 1250 {
				t.Errorf("clicks %s = %d, mau 1250", c, n)
			}
		}
		if err := cc.Flush(ctx); err != nil || clicksOf(t, db, "a") != 1250 {
			t.Errorf("Flush kedua tanpa klik baru harus no-op (err=%v, a=%d)", err, clicksOf(t, db, "a"))
		}
	})

	t.Run("tanpa klik tidak menyentuh DB", func(t *testing.T) {
		defer guard(t)
		db := schemaDB(t)
		cc := NewClickCounter(db)
		db.Close()
		if err := cc.Flush(ctx); err != nil {
			t.Errorf("Flush tanpa klik harus nil walau DB tertutup: %v", err)
		}
	})

	t.Run("gagal → klik tidak hilang", func(t *testing.T) {
		defer guard(t)
		db := schemaDB(t)
		insertRaw(t, db, "a", 1)
		cc := NewClickCounter(db)
		for range 3 {
			cc.Inc("a")
		}
		db.Exec(`ALTER TABLE links RENAME TO links_x`)
		if err := cc.Flush(ctx); err == nil {
			t.Error("Flush harus error saat tabel tidak ada")
		}
		cc.Inc("a")
		cc.Inc("a")
		db.Exec(`ALTER TABLE links_x RENAME TO links`)
		if err := cc.Flush(ctx); err != nil {
			t.Fatalf("Flush ulang: %v", err)
		}
		if n := clicksOf(t, db, "a"); n != 5 {
			t.Errorf("clicks = %d, mau 5 (3 yang gagal + 2 baru)", n)
		}
	})

	runAsync := func(cc *ClickCounter, ctx context.Context, d time.Duration) chan error {
		done := make(chan error, 1)
		go func() {
			defer func() {
				if p := recover(); p != nil {
					done <- fmt.Errorf("panic: %v", p)
				}
			}()
			done <- cc.Run(ctx, d)
		}()
		return done
	}

	t.Run("Run flush berkala", func(t *testing.T) {
		defer guard(t)
		db := schemaDB(t)
		insertRaw(t, db, "c", 1)
		cc := NewClickCounter(db)
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		done := runAsync(cc, ctx, 20*time.Millisecond)
		cc.Inc("c")
		cc.Inc("c")
		deadline := time.Now().Add(2 * time.Second)
		for clicksOf(t, db, "c") != 2 {
			select {
			case err := <-done:
				t.Fatalf("Run berhenti sebelum ctx dibatalkan: %v", err)
			default:
			}
			if time.Now().After(deadline) {
				t.Fatal("dalam 2 detik klik belum ter-flush oleh Run (interval 20ms)")
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("Run tidak berhenti setelah ctx dibatalkan")
		}
	})

	t.Run("Run flush terakhir saat berhenti", func(t *testing.T) {
		defer guard(t)
		db := schemaDB(t)
		insertRaw(t, db, "b", 1)
		cc := NewClickCounter(db)
		ctx, cancel := context.WithCancel(ctx)
		done := runAsync(cc, ctx, time.Hour)
		for range 4 {
			cc.Inc("b")
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Run tidak berhenti setelah ctx dibatalkan")
		}
		if n := clicksOf(t, db, "b"); n != 4 {
			t.Errorf("clicks = %d, mau 4: flush terakhir harus memakai context yang tidak ter-cancel", n)
		}
	})
}

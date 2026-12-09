package linkdesignlab

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestPemanasan01ValidCode(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"abc", true},
		{"promo_2026-x", true},
		{"API", true}, // reserved tidak dicek di sini
		{strings.Repeat("a", 32), true},
		{"ab", false},
		{"", false},
		{strings.Repeat("a", 33), false},
		{"spasi ada", false},
		{"a/b", false},
		{"a.b", false},
		{"émoji", false},
		{"abc?x=1", false},
	}
	for _, c := range cases {
		if got := ValidCode(c.in); got != c.want {
			t.Errorf("ValidCode(%q) = %v, mau %v", c.in, got, c.want)
		}
	}
}

func TestPemanasan02ShortURL(t *testing.T) {
	cases := []struct{ base, code, want string }{
		{"https://lnk.example", "abc", "https://lnk.example/abc"},
		{"https://lnk.example/", "abc", "https://lnk.example/abc"},
		{"https://x.example/s", "Zz9", "https://x.example/s/Zz9"},
		{"https://x.example/s//", "Zz9", "https://x.example/s/Zz9"},
		{"http://localhost:8080", "q1w2e3r", "http://localhost:8080/q1w2e3r"},
	}
	for _, c := range cases {
		if got := ShortURL(c.base, c.code); got != c.want {
			t.Errorf("ShortURL(%q, %q) = %q, mau %q", c.base, c.code, got, c.want)
		}
	}
}

func TestSoal01ValidateTargetURL(t *testing.T) {
	long := "https://e.com/" + strings.Repeat("a", MaxURLLength-len("https://e.com/"))
	valid := []struct{ in, want string }{
		{"https://example.com", "https://example.com"},
		{"  http://Example.COM/Path?q=Go#Frag  ", "http://example.com/Path?q=Go#Frag"},
		{"HTTPS://EXAMPLE.com:8443/x", "https://example.com:8443/x"},
		{"https://example.com/a%20b?x=1&y=2", "https://example.com/a%20b?x=1&y=2"},
		{long, long},
	}
	for _, c := range valid {
		got, err := ValidateTargetURL(c.in)
		if err != nil || got != c.want {
			t.Errorf("ValidateTargetURL(%q) = %q, %v; mau %q, nil", c.in, got, err, c.want)
		}
	}

	invalid := []string{
		"",
		"   ",
		"example.com",
		"/relative/path",
		"ftp://example.com/file",
		"javascript:alert(1)",
		"mailto:a@b.example",
		"https://",
		"http:///tanpa-host",
		"https://user:pass@example.com",
		"https://bank.example@evil.example/login",
		"http://[::1",
		long + "a",
	}
	for _, in := range invalid {
		got, err := ValidateTargetURL(in)
		if err == nil {
			t.Errorf("ValidateTargetURL(%.60q) = %q, nil; mau error", in, got)
			continue
		}
		if !errors.Is(err, ErrInvalidURL) {
			t.Errorf("ValidateTargetURL(%.60q): error %v harus memenuhi errors.Is(err, ErrInvalidURL)", in, err)
		}
		if got != "" {
			t.Errorf("ValidateTargetURL(%.60q): saat error, hasil harus \"\", dapat %q", in, got)
		}
	}
}

// siklus mengembalikan byte 0,1,...,255,0,1,... tanpa akhir.
type siklus struct{ next byte }

func (s *siklus) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = s.next
		s.next++
	}
	return len(p), nil
}

func TestSoal02GenerateCode(t *testing.T) {
	t.Run("pemetaan & rejection sampling", func(t *testing.T) {
		// 0→'0', 61→'z', 62→'0', 247→'z', 248 & 255 dibuang, 1→'1'
		r := bytes.NewReader([]byte{0, 61, 62, 247, 248, 255, 1})
		got, err := GenerateCode(r, 5)
		if err != nil || got != "0z0z1" {
			t.Fatalf("GenerateCode = %q, %v; mau \"0z0z1\", nil", got, err)
		}
	})

	t.Run("tanpa bias modulo", func(t *testing.T) {
		// 256 byte berurutan → tepat 248 diterima → setiap karakter muncul tepat 4 kali.
		got, err := GenerateCode(&siklus{}, 248)
		if err != nil || len(got) != 248 {
			t.Fatalf("GenerateCode(siklus, 248) = len %d, %v", len(got), err)
		}
		count := map[rune]int{}
		for _, c := range got {
			count[c]++
		}
		for _, c := range Alphabet {
			if count[c] != 4 {
				t.Errorf("karakter %q muncul %d kali, mau 4 (ada bias?)", c, count[c])
			}
		}
	})

	t.Run("n tidak valid", func(t *testing.T) {
		for _, n := range []int{0, -1} {
			if got, err := GenerateCode(&siklus{}, n); err == nil {
				t.Errorf("GenerateCode(_, %d) = %q, nil; mau error", n, got)
			}
		}
	})

	t.Run("sumber acak gagal", func(t *testing.T) {
		errSumber := errors.New("entropi habis")
		r := io.MultiReader(bytes.NewReader([]byte{1, 2}), iotest.ErrReader(errSumber))
		got, err := GenerateCode(r, 5)
		if err == nil || got != "" {
			t.Fatalf("GenerateCode = %q, %v; mau \"\", error", got, err)
		}
		if !errors.Is(err, errSumber) {
			t.Errorf("error %v harus membungkus error dari reader", err)
		}
		if got, err := GenerateCode(bytes.NewReader([]byte{1, 2, 250}), 3); err == nil {
			t.Errorf("reader habis sebelum 3 karakter valid: GenerateCode = %q, nil; mau error", got)
		}
	})

	t.Run("crypto/rand", func(t *testing.T) {
		seen := map[string]bool{}
		for range 1000 {
			c, err := GenerateCode(rand.Reader, 7)
			if err != nil {
				t.Fatal(err)
			}
			if len(c) != 7 {
				t.Fatalf("panjang %d, mau 7", len(c))
			}
			for _, ch := range c {
				if !strings.ContainsRune(Alphabet, ch) {
					t.Fatalf("karakter %q di luar Alphabet", ch)
				}
			}
			if seen[c] {
				t.Fatalf("kode %q muncul dua kali dari 1000 percobaan", c)
			}
			seen[c] = true
		}
	})
}

const secretOK = "0123456789abcdef0123456789abcdef" // 32 byte

func TestSoal03LoadConfig(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		cfg, err := LoadConfig(map[string]string{
			"LINKPENDEK_BASE_URL": "https://lnk.example/",
			"LINKPENDEK_SECRET":   secretOK,
			"LINKPENDEK_ADDR":     "", // kosong = tidak diset
		})
		if err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
		want := Config{
			Addr: ":8080", BaseURL: "https://lnk.example", DBPath: "linkpendek.db",
			Secret: secretOK, CodeLength: 7, RatePerMin: 10,
			ShutdownTimeout: 10 * time.Second, AdminAddr: "127.0.0.1:6060",
		}
		if cfg != want {
			t.Errorf("LoadConfig =\n %+v\nmau\n %+v", cfg, want)
		}
	})

	t.Run("override", func(t *testing.T) {
		cfg, err := LoadConfig(map[string]string{
			"LINKPENDEK_ADDR":             "127.0.0.1:9000",
			"LINKPENDEK_BASE_URL":         "http://localhost:9000",
			"LINKPENDEK_DB_PATH":          "/data/lp.db",
			"LINKPENDEK_SECRET":           secretOK + "lebih-panjang",
			"LINKPENDEK_CODE_LENGTH":      "16",
			"LINKPENDEK_RATE_PER_MIN":     "1",
			"LINKPENDEK_SHUTDOWN_TIMEOUT": "1m30s",
			"LINKPENDEK_ADMIN_ADDR":       "127.0.0.1:7070",
		})
		if err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
		want := Config{
			Addr: "127.0.0.1:9000", BaseURL: "http://localhost:9000", DBPath: "/data/lp.db",
			Secret: secretOK + "lebih-panjang", CodeLength: 16, RatePerMin: 1,
			ShutdownTimeout: 90 * time.Second, AdminAddr: "127.0.0.1:7070",
		}
		if cfg != want {
			t.Errorf("LoadConfig =\n %+v\nmau\n %+v", cfg, want)
		}
		cfg, err = LoadConfig(map[string]string{
			"LINKPENDEK_BASE_URL": "https://a.example", "LINKPENDEK_SECRET": secretOK,
			"LINKPENDEK_CODE_LENGTH": "4",
		})
		if err != nil || cfg.CodeLength != 4 {
			t.Errorf("CODE_LENGTH=4 harus valid: %d, %v", cfg.CodeLength, err)
		}
	})

	t.Run("wajib diisi", func(t *testing.T) {
		_, err := LoadConfig(nil)
		if err == nil {
			t.Fatal("env kosong harus error")
		}
		for _, name := range []string{"LINKPENDEK_BASE_URL", "LINKPENDEK_SECRET"} {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("error harus menyebut %s, dapat: %v", name, err)
			}
		}
	})

	t.Run("semua error dikumpulkan", func(t *testing.T) {
		secretPendek := "rahasia-pendek"
		_, err := LoadConfig(map[string]string{
			"LINKPENDEK_BASE_URL":         "ftp://lnk.example",
			"LINKPENDEK_SECRET":           secretPendek,
			"LINKPENDEK_CODE_LENGTH":      "3",
			"LINKPENDEK_RATE_PER_MIN":     "abc",
			"LINKPENDEK_SHUTDOWN_TIMEOUT": "0s",
		})
		if err == nil {
			t.Fatal("mau error")
		}
		msg := err.Error()
		for _, name := range []string{"LINKPENDEK_BASE_URL", "LINKPENDEK_SECRET", "LINKPENDEK_CODE_LENGTH", "LINKPENDEK_RATE_PER_MIN", "LINKPENDEK_SHUTDOWN_TIMEOUT"} {
			if !strings.Contains(msg, name) {
				t.Errorf("error harus menyebut %s, dapat:\n%v", name, msg)
			}
		}
		if strings.Contains(msg, secretPendek) {
			t.Errorf("pesan error membocorkan nilai secret:\n%v", msg)
		}
	})

	t.Run("nilai batas tidak valid", func(t *testing.T) {
		base := func(k, v string) map[string]string {
			m := map[string]string{"LINKPENDEK_BASE_URL": "https://lnk.example", "LINKPENDEK_SECRET": secretOK}
			m[k] = v
			return m
		}
		bad := []struct{ k, v string }{
			{"LINKPENDEK_CODE_LENGTH", "17"},
			{"LINKPENDEK_CODE_LENGTH", "tujuh"},
			{"LINKPENDEK_RATE_PER_MIN", "0"},
			{"LINKPENDEK_SHUTDOWN_TIMEOUT", "-1s"},
			{"LINKPENDEK_SHUTDOWN_TIMEOUT", "10"},
			{"LINKPENDEK_BASE_URL", "lnk.example"},
			{"LINKPENDEK_BASE_URL", "https://"},
			{"LINKPENDEK_SECRET", secretOK[:31]},
		}
		for _, b := range bad {
			_, err := LoadConfig(base(b.k, b.v))
			if err == nil {
				t.Errorf("%s=%q harus error", b.k, b.v)
			} else if !strings.Contains(err.Error(), b.k) {
				t.Errorf("%s=%q: error harus menyebut nama env, dapat %v", b.k, b.v, err)
			}
		}
	})
}

func TestSoal04ErrorDomain(t *testing.T) {
	t.Run("ValidationError.Error", func(t *testing.T) {
		e := &ValidationError{Fields: map[string]string{"url": "wajib diisi", "code": "terlalu pendek"}}
		if got, want := e.Error(), "validasi gagal: code: terlalu pendek; url: wajib diisi"; got != want {
			t.Errorf("Error() = %q, mau %q", got, want)
		}
		if got := (&ValidationError{}).Error(); got != "validasi gagal" {
			t.Errorf("tanpa field: Error() = %q, mau \"validasi gagal\"", got)
		}
	})

	urlErr := fmt.Errorf("%w: scheme harus http atau https", ErrInvalidURL)
	cases := []struct {
		name   string
		err    error
		status int
		body   ErrorBody
	}{
		{"validasi terbungkus", fmt.Errorf("service: %w", &ValidationError{Fields: map[string]string{"code": "dicadangkan"}}),
			400, ErrorBody{"validation_failed", "input tidak valid", map[string]string{"code": "dicadangkan"}}},
		{"url tidak valid", fmt.Errorf("buat link: %w", urlErr),
			400, ErrorBody{"validation_failed", "input tidak valid", map[string]string{"url": fmt.Sprintf("buat link: %v", urlErr)}}},
		{"unauthorized", ErrUnauthorized, 401, ErrorBody{"unauthorized", "butuh login", nil}},
		{"forbidden", fmt.Errorf("x: %w", ErrForbidden), 403, ErrorBody{"forbidden", "akses ditolak", nil}},
		{"not found berlapis", fmt.Errorf("handler: %w", fmt.Errorf("repo: %w", ErrNotFound)), 404, ErrorBody{"not_found", "tidak ditemukan", nil}},
		{"conflict", fmt.Errorf("insert: %w", ErrConflict), 409, ErrorBody{"conflict", "sudah dipakai", nil}},
		{"tidak dikenal", errors.New("pq: password=rahasia123 host=db.internal"), 500, ErrorBody{"internal", "terjadi kesalahan internal", nil}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, resp := ToHTTPError(c.err)
			if status != c.status || !reflect.DeepEqual(resp.Error, c.body) {
				t.Errorf("ToHTTPError(%v) = %d %+v, mau %d %+v", c.err, status, resp.Error, c.status, c.body)
			}
		})
	}

	t.Run("bentuk JSON", func(t *testing.T) {
		_, resp := ToHTTPError(ErrNotFound)
		b, _ := json.Marshal(resp)
		if want := `{"error":{"code":"not_found","message":"tidak ditemukan"}}`; string(b) != want {
			t.Errorf("JSON = %s, mau %s", b, want)
		}
		_, resp = ToHTTPError(errors.New("rahasia123"))
		b, _ = json.Marshal(resp)
		if strings.Contains(string(b), "rahasia123") {
			t.Errorf("respons 500 membocorkan detail error: %s", b)
		}
	})
}

func TestSoal05NewLink(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	calls := 0
	gen := func() (string, error) { calls++; return "aZ3k9Qx", nil }

	t.Run("kode dari generator", func(t *testing.T) {
		calls = 0
		l, err := NewLink(CreateLinkInput{URL: "  HTTPS://Example.COM/A?b=1 "}, 42, gen, now)
		want := Link{Code: "aZ3k9Qx", TargetURL: "https://example.com/A?b=1", OwnerID: 42, CreatedAt: now}
		if err != nil || l != want {
			t.Fatalf("NewLink = %+v, %v\nmau %+v", l, err, want)
		}
		if calls != 1 {
			t.Errorf("gen dipanggil %d kali, mau 1", calls)
		}
	})

	t.Run("alias kustom", func(t *testing.T) {
		calls = 0
		l, err := NewLink(CreateLinkInput{URL: "https://go.dev", Code: "promo-2026"}, 7, gen, now)
		if err != nil || l.Code != "promo-2026" || l.OwnerID != 7 {
			t.Fatalf("NewLink = %+v, %v", l, err)
		}
		if calls != 0 {
			t.Error("gen tidak boleh dipanggil bila alias kustom diberikan")
		}
	})

	t.Run("semua field divalidasi sekaligus", func(t *testing.T) {
		calls = 0
		_, err := NewLink(CreateLinkInput{URL: "ftp://x.example", Code: "a!"}, 1, gen, now)
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("error %v harus *ValidationError", err)
		}
		if ve.Fields["url"] == "" || ve.Fields["code"] == "" || len(ve.Fields) != 2 {
			t.Errorf("Fields = %v, mau berisi url dan code", ve.Fields)
		}
		if calls != 0 {
			t.Error("gen tidak boleh dipanggil saat input tidak valid")
		}
	})

	t.Run("reserved", func(t *testing.T) {
		_, err := NewLink(CreateLinkInput{URL: "https://go.dev", Code: "Healthz"}, 1, gen, now)
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["code"] == "" || len(ve.Fields) != 1 {
			t.Errorf("alias tercadang harus ValidationError di field code, dapat %v", err)
		}
	})

	t.Run("tanpa owner", func(t *testing.T) {
		calls = 0
		_, err := NewLink(CreateLinkInput{URL: "https://go.dev"}, 0, gen, now)
		if !errors.Is(err, ErrUnauthorized) {
			t.Errorf("ownerID 0: error = %v, mau ErrUnauthorized", err)
		}
		if calls != 0 {
			t.Error("gen tidak boleh dipanggil tanpa owner")
		}
	})

	t.Run("generator gagal", func(t *testing.T) {
		errGen := errors.New("entropi habis")
		_, err := NewLink(CreateLinkInput{URL: "https://go.dev"}, 1, func() (string, error) { return "", errGen }, now)
		if !errors.Is(err, errGen) {
			t.Errorf("error = %v, harus membungkus error generator", err)
		}
	})

	t.Run("OwnedBy", func(t *testing.T) {
		l := Link{OwnerID: 5}
		if !l.OwnedBy(5) || l.OwnedBy(6) {
			t.Error("OwnedBy salah untuk owner 5")
		}
		if (Link{}).OwnedBy(0) {
			t.Error("userID 0 tidak boleh memiliki link apa pun")
		}
	})
}

func TestSoal06Run(t *testing.T) {
	run := func(args []string, env map[string]string) (int, string, string) {
		var out, errb bytes.Buffer
		code := Run(args, env, &out, &errb)
		return code, out.String(), errb.String()
	}

	t.Run("version", func(t *testing.T) {
		code, out, _ := run([]string{"version"}, nil)
		if code != 0 || out != "linkpendek "+Version+"\n" {
			t.Errorf("version: code=%d out=%q", code, out)
		}
	})

	t.Run("check-config valid", func(t *testing.T) {
		code, out, errOut := run([]string{"check-config"}, map[string]string{
			"LINKPENDEK_BASE_URL": "https://lnk.example",
			"LINKPENDEK_SECRET":   secretOK,
		})
		want := "addr=:8080\n" +
			"base_url=https://lnk.example\n" +
			"db_path=linkpendek.db\n" +
			"secret=[REDACTED]\n" +
			"code_length=7\n" +
			"rate_per_min=10\n" +
			"shutdown_timeout=10s\n" +
			"admin_addr=127.0.0.1:6060\n"
		if code != 0 || out != want || errOut != "" {
			t.Errorf("check-config: code=%d\nstdout:\n%s\nstderr:\n%s\nmau stdout:\n%s", code, out, errOut, want)
		}
		if strings.Contains(out+errOut, secretOK) {
			t.Error("secret bocor ke output")
		}
	})

	t.Run("check-config tidak valid", func(t *testing.T) {
		code, out, errOut := run([]string{"check-config"}, map[string]string{
			"LINKPENDEK_BASE_URL": "https://lnk.example",
			"LINKPENDEK_SECRET":   "bocor-kah",
		})
		if code != 1 || out != "" {
			t.Errorf("code=%d stdout=%q, mau 1 dan stdout kosong", code, out)
		}
		if !strings.HasPrefix(errOut, "config tidak valid:\n") || !strings.Contains(errOut, "LINKPENDEK_SECRET") {
			t.Errorf("stderr = %q", errOut)
		}
		if strings.Contains(errOut, "bocor-kah") {
			t.Error("nilai secret bocor ke stderr")
		}
	})

	t.Run("usage", func(t *testing.T) {
		for _, args := range [][]string{nil, {"hapus-semua"}} {
			code, out, errOut := run(args, nil)
			if code != 2 || out != "" || !strings.Contains(strings.ToLower(errOut), "usage") {
				t.Errorf("Run(%q): code=%d stdout=%q stderr=%q", args, code, out, errOut)
			}
		}
	})
}

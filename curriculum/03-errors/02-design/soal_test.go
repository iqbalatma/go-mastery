package designlab

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"
)

// jaga mengubah panic di solusi menjadi kegagalan test, supaya test lain tetap berjalan.
func jaga(t *testing.T) {
	t.Helper()
	if r := recover(); r != nil {
		t.Fatalf("panic: %v", r)
	}
}

// --- tipe bantu ---

type tmo bool

func (t tmo) Error() string { return fmt.Sprintf("tmo(%v)", bool(t)) }
func (t tmo) Timeout() bool { return bool(t) }

type tmp bool

func (t tmp) Error() string   { return fmt.Sprintf("tmp(%v)", bool(t)) }
func (t tmp) Temporary() bool { return bool(t) }

type driverErr struct {
	msg   string
	cause error
}

func (e *driverErr) Error() string {
	if e.cause == nil {
		return e.msg
	}
	return e.msg + ": " + e.cause.Error()
}
func (e *driverErr) Unwrap() error { return e.cause }

// potongReader mengembalikan "abc", lalu ("de", errPutus) sekaligus.
type potongReader struct{ step int }

var errPutus = errors.New("koneksi putus")

func (p *potongReader) Read(b []byte) (int, error) {
	p.step++
	switch p.step {
	case 1:
		return copy(b, "abc"), nil
	default:
		return copy(b, "de"), errPutus
	}
}

// logRekam merekam record slog.
type logRekam struct {
	mu   sync.Mutex
	recs []slog.Record
}

func (h *logRekam) Enabled(context.Context, slog.Level) bool { return true }
func (h *logRekam) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.recs = append(h.recs, r.Clone())
	return nil
}
func (h *logRekam) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *logRekam) WithGroup(string) slog.Handler      { return h }

func (h *logRekam) errorRecs() []slog.Record {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []slog.Record
	for _, r := range h.recs {
		if r.Level >= slog.LevelError {
			out = append(out, r)
		}
	}
	return out
}

func attr(r slog.Record, key string) (string, bool) {
	var v string
	var ok bool
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			v, ok = a.Value.Resolve().String(), true
			return false
		}
		return true
	})
	return v, ok
}

func TestPemanasan01CariHarga(t *testing.T) {
	defer jaga(t)
	katalog := map[string]int{"KOPI-01": 25000, "GRATIS": 0}
	if h, err := CariHarga(katalog, "KOPI-01"); h != 25000 || err != nil {
		t.Errorf("CariHarga(KOPI-01) = %d, %v; mau 25000, nil", h, err)
	}
	if h, err := CariHarga(katalog, "GRATIS"); h != 0 || err != nil {
		t.Errorf("CariHarga(GRATIS) = %d, %v; mau 0, nil (harga 0 itu ada, bukan tidak ditemukan)", h, err)
	}
	for _, sku := range []string{"TEH-99", ""} {
		h, err := CariHarga(katalog, sku)
		if err == nil {
			t.Errorf("CariHarga(%q): error nil, mau ErrProdukTidakAda", sku)
			continue
		}
		if h != 0 {
			t.Errorf("CariHarga(%q): harga = %d, mau 0 saat error", sku, h)
		}
		if !errors.Is(err, ErrProdukTidakAda) {
			t.Errorf("CariHarga(%q): errors.Is(err, ErrProdukTidakAda) = false", sku)
		}
		want := fmt.Sprintf("produk %s: produk tidak ada", sku)
		if err.Error() != want {
			t.Errorf("CariHarga(%q): pesan = %q, mau %q", sku, err.Error(), want)
		}
	}
	if _, err := CariHarga(nil, "X"); !errors.Is(err, ErrProdukTidakAda) {
		t.Error("katalog nil harus diperlakukan sebagai kosong")
	}
}

func TestPemanasan02HitungByte(t *testing.T) {
	defer jaga(t)
	panjang := strings.Repeat("go mastery ", 10000)
	cases := []struct {
		nama    string
		r       func() io.Reader
		wantN   int
		wantErr error
	}{
		{"kosong", func() io.Reader { return strings.NewReader("") }, 0, nil},
		{"pendek", func() io.Reader { return strings.NewReader("halo") }, 4, nil},
		{"panjang", func() io.Reader { return strings.NewReader(panjang) }, len(panjang), nil},
		{"satu byte per Read", func() io.Reader { return iotest.OneByteReader(strings.NewReader("halo dunia")) }, 10, nil},
		{"data bersama EOF", func() io.Reader { return iotest.DataErrReader(strings.NewReader("halo dunia")) }, 10, nil},
		{"error langsung", func() io.Reader { return iotest.ErrReader(errPutus) }, 0, errPutus},
		{"data bersama error", func() io.Reader { return &potongReader{} }, 5, errPutus},
	}
	for _, c := range cases {
		type hasil struct {
			n   int
			err error
		}
		ch := make(chan hasil, 1)
		go func() {
			defer func() {
				if r := recover(); r != nil {
					ch <- hasil{-1, fmt.Errorf("panic: %v", r)}
				}
			}()
			n, err := HitungByte(c.r())
			ch <- hasil{n, err}
		}()
		select {
		case h := <-ch:
			if h.n != c.wantN || h.err != c.wantErr {
				t.Errorf("%s: HitungByte = (%d, %v), mau (%d, %v)", c.nama, h.n, h.err, c.wantN, c.wantErr)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: HitungByte tidak selesai dalam 2 detik (loop tak berujung?)", c.nama)
		}
	}
}

func TestSoal01StatusHTTP(t *testing.T) {
	defer jaga(t)
	ve := &ValidationError{Fields: []FieldViolation{{"email", "wajib diisi"}}}
	cases := []struct {
		nama string
		err  error
		want int
	}{
		{"nil", nil, 200},
		{"validasi", ve, 400},
		{"validasi dibungkus", fmt.Errorf("register: %w", ve), 400},
		{"unauthorized", fmt.Errorf("auth: %w", ErrUnauthorized), 401},
		{"not found", ErrNotFound, 404},
		{"not found 2 lapis", fmt.Errorf("h: %w", fmt.Errorf("s: %w", ErrNotFound)), 404},
		{"conflict", fmt.Errorf("simpan: %w", ErrConflict), 409},
		{"canceled", fmt.Errorf("query: %w", context.Canceled), 499},
		{"deadline", fmt.Errorf("query: %w", context.DeadlineExceeded), 504},
		{"lain", errors.New("pq: boom"), 500},
		{"%v memutus", fmt.Errorf("x: %v", ErrNotFound), 500},
		{"pesan sama, bukan sentinel", errors.New("not found"), 500},
		{"join: validasi menang atas notfound", errors.Join(ErrNotFound, ve), 400},
		{"join: notfound menang atas canceled", errors.Join(context.Canceled, ErrNotFound), 404},
		{"join: canceled menang atas deadline", errors.Join(context.DeadlineExceeded, context.Canceled), 499},
	}
	for _, c := range cases {
		if got := StatusHTTP(c.err); got != c.want {
			t.Errorf("%s: StatusHTTP = %d, mau %d", c.nama, got, c.want)
		}
	}
}

func TestSoal02ValidationError(t *testing.T) {
	defer jaga(t)
	var v ValidationError // zero value siap pakai
	if err := v.Err(); err != nil {
		t.Errorf("Err() tanpa pelanggaran = %#v, mau nil literal (awas typed nil)", err)
	}
	if v.Error() != "validasi gagal" {
		t.Errorf("Error() kosong = %q, mau %q", v.Error(), "validasi gagal")
	}
	v.Add("nama", "wajib diisi")
	v.Add("umur", "minimal 17")
	want := []FieldViolation{{"nama", "wajib diisi"}, {"umur", "minimal 17"}}
	if !reflect.DeepEqual(v.Fields, want) {
		t.Errorf("Fields = %v, mau %v", v.Fields, want)
	}
	if got := v.Error(); got != "validasi gagal: nama: wajib diisi; umur: minimal 17" {
		t.Errorf("Error() = %q", got)
	}
	err := v.Err()
	if err == nil {
		t.Fatal("Err() = nil padahal ada pelanggaran")
	}
	var ve *ValidationError
	if !errors.As(fmt.Errorf("register: %w", err), &ve) || ve != &v {
		t.Error("Err() harus mengembalikan *ValidationError itu sendiri (e), bisa diambil dengan errors.As")
	}

	validate := func(nama string) error {
		var v ValidationError
		if nama == "" {
			v.Add("nama", "wajib diisi")
		}
		return v.Err()
	}
	if validate("Budi") != nil {
		t.Error("pola `return v.Err()` untuk input valid harus menghasilkan error nil")
	}
	if validate("") == nil {
		t.Error("pola `return v.Err()` untuk input tidak valid harus menghasilkan error")
	}
}

func TestSoal03BisaDiulang(t *testing.T) {
	defer jaga(t)
	cases := []struct {
		nama string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"biasa", errors.New("boom"), false},
		{"timeout true", tmo(true), true},
		{"timeout false", tmo(false), false},
		{"temporary true dibungkus", fmt.Errorf("x: %w", tmp(true)), true},
		{"temporary false", tmp(false), false},
		{"deadline exceeded", fmt.Errorf("query: %w", context.DeadlineExceeded), true},
		{"canceled", fmt.Errorf("query: %w", context.Canceled), false},
		{"url.Error timeout", &url.Error{Op: "Get", URL: "http://x", Err: context.DeadlineExceeded}, true},
		{"simpul pertama false, kedua true", errors.Join(tmo(false), fmt.Errorf("w: %w", tmo(true))), true},
		{"timeout false, temporary true", errors.Join(tmo(false), tmp(true)), true},
		{"semua false", errors.Join(tmo(false), tmp(false), errors.New("x")), false},
		{"dalam driverErr", &driverErr{"pgx", fmt.Errorf("dial: %w", tmo(true))}, true},
	}
	for _, c := range cases {
		if got := BisaDiulang(c.err); got != c.want {
			t.Errorf("%s: BisaDiulang = %v, mau %v", c.nama, got, c.want)
		}
	}
}

func TestSoal04UserRepoByID(t *testing.T) {
	defer jaga(t)
	ctx := context.Background()
	budi := User{ID: 7, Nama: "Budi"}

	t.Run("sukses", func(t *testing.T) {
		defer jaga(t)
		r := UserRepo{Store: StoreFunc(func(_ context.Context, id int) (User, error) {
			if id != 7 {
				return User{}, fmt.Errorf("id salah: %d", id)
			}
			return budi, nil
		})}
		u, err := r.ByID(ctx, 7)
		if err != nil || u != budi {
			t.Errorf("ByID = %v, %v; mau %v, nil", u, err, budi)
		}
	})

	t.Run("ErrNoRows diterjemahkan", func(t *testing.T) {
		defer jaga(t)
		r := UserRepo{Store: StoreFunc(func(context.Context, int) (User, error) {
			return User{}, fmt.Errorf("scan: %w", sql.ErrNoRows)
		})}
		_, err := r.ByID(ctx, 7)
		if err == nil {
			t.Fatal("error nil")
		}
		if !errors.Is(err, ErrNotFound) {
			t.Error("errors.Is(err, ErrNotFound) = false")
		}
		if errors.Is(err, sql.ErrNoRows) {
			t.Error("sql.ErrNoRows bocor ke atas: errors.Is(err, sql.ErrNoRows) = true")
		}
		if err.Error() != "user 7: not found" {
			t.Errorf("pesan = %q, mau %q", err.Error(), "user 7: not found")
		}
	})

	t.Run("error context dipertahankan", func(t *testing.T) {
		defer jaga(t)
		for _, base := range []error{context.Canceled, context.DeadlineExceeded} {
			src := &driverErr{"pgx: query dibatalkan", base}
			r := UserRepo{Store: StoreFunc(func(context.Context, int) (User, error) { return User{}, src })}
			_, err := r.ByID(ctx, 3)
			if err == nil {
				t.Fatal("error nil")
			}
			if !errors.Is(err, base) {
				t.Errorf("errors.Is(err, %v) = false; error context harus dipertahankan", base)
			}
			want := "user repo by id 3: " + src.Error()
			if err.Error() != want {
				t.Errorf("pesan = %q, mau %q", err.Error(), want)
			}
		}
	})

	t.Run("error driver dibuat opaque", func(t *testing.T) {
		defer jaga(t)
		src := &driverErr{msg: "pq: connection reset by peer"}
		r := UserRepo{Store: StoreFunc(func(context.Context, int) (User, error) { return User{}, src })}
		_, err := r.ByID(ctx, 9)
		if err == nil {
			t.Fatal("error nil")
		}
		if err.Error() != "user repo by id 9: pq: connection reset by peer" {
			t.Errorf("pesan = %q", err.Error())
		}
		if errors.Unwrap(err) != nil {
			t.Error("error driver harus opaque: errors.Unwrap(hasil) harus nil")
		}
		var de *driverErr
		if errors.As(err, &de) {
			t.Error("tipe error driver bocor: errors.As(hasil, *driverErr) = true")
		}
		if errors.Is(err, ErrNotFound) {
			t.Error("error driver tidak boleh dianggap ErrNotFound")
		}
	})
}

func TestSoal05UserHandler(t *testing.T) {
	defer jaga(t)
	type ctxKey struct{}
	budi := User{ID: 7, Nama: "Budi"}

	type hasil struct {
		code   int
		ct     string
		body   string
		errLog []slog.Record
		called bool
	}
	jalankan := func(t *testing.T, query string, findErr error) hasil {
		t.Helper()
		rek := &logRekam{}
		var called bool
		find := func(ctx context.Context, id int) (User, error) {
			called = true
			if ctx.Value(ctxKey{}) != "req" {
				return User{}, errors.New("find harus menerima r.Context()")
			}
			if findErr != nil {
				return User{}, findErr
			}
			if id != 7 {
				return User{}, fmt.Errorf("id %d: %w", id, ErrNotFound)
			}
			return budi, nil
		}
		h := UserHandler(find, slog.New(rek))
		if h == nil {
			t.Fatal("UserHandler mengembalikan nil")
		}
		req := httptest.NewRequest(http.MethodGet, "/users"+query, nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxKey{}, "req"))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return hasil{rec.Code, rec.Header().Get("Content-Type"), rec.Body.String(), rek.errorRecs(), called}
	}
	cekJSON := func(t *testing.T, h hasil) {
		t.Helper()
		if !strings.HasPrefix(h.ct, "application/json") {
			t.Errorf("Content-Type = %q, mau application/json", h.ct)
		}
	}
	decodeErr := func(t *testing.T, body string) ErrorResponse {
		t.Helper()
		var er ErrorResponse
		if err := json.Unmarshal([]byte(body), &er); err != nil {
			t.Errorf("body bukan JSON ErrorResponse: %q (%v)", body, err)
		}
		return er
	}

	t.Run("sukses", func(t *testing.T) {
		defer jaga(t)
		h := jalankan(t, "?id=7", nil)
		if h.code != 200 {
			t.Fatalf("status = %d, mau 200 (body %q)", h.code, h.body)
		}
		cekJSON(t, h)
		var u User
		if err := json.Unmarshal([]byte(h.body), &u); err != nil || u != budi {
			t.Errorf("body = %q, mau JSON %+v", h.body, budi)
		}
		if len(h.errLog) != 0 {
			t.Errorf("ada %d log error untuk request sukses", len(h.errLog))
		}
	})

	t.Run("id tidak valid", func(t *testing.T) {
		defer jaga(t)
		for _, q := range []string{"", "?id=abc", "?id=0", "?id=-4", "?id=1.5"} {
			h := jalankan(t, q, nil)
			if h.code != 400 {
				t.Errorf("query %q: status = %d, mau 400", q, h.code)
				continue
			}
			if h.called {
				t.Errorf("query %q: find tidak boleh dipanggil untuk input tidak valid", q)
			}
			cekJSON(t, h)
			er := decodeErr(t, h.body)
			want := ErrorResponse{Error: "Bad Request", Fields: []FieldViolation{{"id", "harus bilangan bulat positif"}}}
			if !reflect.DeepEqual(er, want) {
				t.Errorf("query %q: body = %+v, mau %+v", q, er, want)
			}
			if len(h.errLog) != 0 {
				t.Errorf("query %q: 4xx tidak boleh di-log sebagai error", q)
			}
		}
	})

	t.Run("error domain 4xx", func(t *testing.T) {
		defer jaga(t)
		ve := &ValidationError{Fields: []FieldViolation{{"nama", "terlarang"}}}
		cases := []struct {
			err  error
			code int
			want ErrorResponse
		}{
			{fmt.Errorf("profil: %w", ErrNotFound), 404, ErrorResponse{Error: "Not Found"}},
			{fmt.Errorf("profil: %w", ErrUnauthorized), 401, ErrorResponse{Error: "Unauthorized"}},
			{fmt.Errorf("service: %w", ve), 400, ErrorResponse{Error: "Bad Request", Fields: ve.Fields}},
		}
		for _, c := range cases {
			h := jalankan(t, "?id=7", c.err)
			if h.code != c.code {
				t.Errorf("%v: status = %d, mau %d", c.err, h.code, c.code)
				continue
			}
			cekJSON(t, h)
			if er := decodeErr(t, h.body); !reflect.DeepEqual(er, c.want) {
				t.Errorf("%v: body = %+v, mau %+v", c.err, er, c.want)
			}
			if len(h.errLog) != 0 {
				t.Errorf("%v: 4xx tidak boleh di-log sebagai error", c.err)
			}
		}
	})

	t.Run("5xx: log sekali, body generik", func(t *testing.T) {
		defer jaga(t)
		cases := []struct {
			err  error
			code int
		}{
			{errors.New("pq: rahasia di tabel users_secret"), 500},
			{fmt.Errorf("profil: rahasia: %w", context.DeadlineExceeded), 504},
		}
		for _, c := range cases {
			h := jalankan(t, "?id=7", c.err)
			if h.code != c.code {
				t.Errorf("%v: status = %d, mau %d", c.err, h.code, c.code)
				continue
			}
			cekJSON(t, h)
			if strings.Contains(h.body, "rahasia") {
				t.Errorf("body membocorkan detail internal: %q", h.body)
			}
			if er := decodeErr(t, h.body); er.Error != http.StatusText(c.code) || len(er.Fields) != 0 {
				t.Errorf("body = %+v, mau {Error:%q}", er, http.StatusText(c.code))
			}
			if len(h.errLog) != 1 {
				t.Errorf("%v: jumlah log error = %d, mau tepat 1", c.err, len(h.errLog))
				continue
			}
			if v, ok := attr(h.errLog[0], "err"); !ok || v != c.err.Error() {
				t.Errorf("atribut log \"err\" = %q (ada=%v), mau %q", v, ok, c.err.Error())
			}
		}
	})

	t.Run("klien membatalkan: 499 tanpa log error", func(t *testing.T) {
		defer jaga(t)
		h := jalankan(t, "?id=7", fmt.Errorf("query: %w", context.Canceled))
		if h.code != 499 {
			t.Errorf("status = %d, mau 499", h.code)
		}
		if len(h.errLog) != 0 {
			t.Error("context.Canceled tidak boleh di-log sebagai error")
		}
	})
}

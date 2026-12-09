package nullscanlab

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

const schema = `
CREATE TABLE users(
    id       INTEGER PRIMARY KEY,
    name     TEXT NOT NULL,
    email    TEXT,
    age      INTEGER,
    nickname TEXT,
    status   TEXT,
    balance  INTEGER,
    prefs    TEXT
);
CREATE TABLE events(id INTEGER PRIMARY KEY, name TEXT NOT NULL, at TEXT NOT NULL);
INSERT INTO users(id, name, email, age, nickname, status, balance, prefs) VALUES
    (1, 'andi', 'andi@contoh.id', 30, 'ndi', 'active', 150000, '{"theme":"dark","langs":["id","en"]}'),
    (2, 'budi', NULL, NULL, NULL, 'suspended', NULL, NULL),
    (3, 'cici', '', 0, NULL, 'deleted', -2500, '{}');
`

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	return db
}

func testCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestPemanasan01GetUser(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)

	u, err := GetUser(ctx, db, 1)
	if err != nil {
		t.Fatalf("GetUser(1) error = %v", err)
	}
	if u.ID != 1 || u.Name != "andi" || !u.Email.Valid || u.Email.V != "andi@contoh.id" || u.Age == nil || *u.Age != 30 {
		t.Errorf("GetUser(1) = %+v (Age %v); mau andi, email valid, age 30", u, u.Age)
	}

	u, err = GetUser(ctx, db, 2)
	if err != nil {
		t.Fatalf("GetUser(2) error = %v; kolom NULL harus bisa dibaca", err)
	}
	if u.Name != "budi" || u.Email.Valid || u.Age != nil {
		t.Errorf("GetUser(2) = %+v; mau Email.Valid false dan Age nil", u)
	}

	// String kosong dan 0 BUKAN NULL.
	u, err = GetUser(ctx, db, 3)
	if err != nil || !u.Email.Valid || u.Email.V != "" || u.Age == nil || *u.Age != 0 {
		t.Errorf("GetUser(3) = %+v, %v; mau Email valid \"\" dan Age menunjuk 0", u, err)
	}

	if _, err := GetUser(ctx, db, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetUser(99) error = %v; mau ErrNotFound", err)
	}
}

func TestPemanasan02SetNickname(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)

	nickIsNull := func(id int64) (bool, string) {
		var n sql.NullString
		if err := db.QueryRow("SELECT nickname FROM users WHERE id = ?", id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return !n.Valid, n.String
	}

	if err := SetNickname(ctx, db, 2, "bud"); err != nil {
		t.Fatalf("SetNickname = %v", err)
	}
	if isNull, v := nickIsNull(2); isNull || v != "bud" {
		t.Errorf("nickname = (null %v) %q, mau \"bud\"", isNull, v)
	}
	for _, empty := range []string{"", "   ", "\t\n"} {
		if err := SetNickname(ctx, db, 1, empty); err != nil {
			t.Fatalf("SetNickname(%q) = %v", empty, err)
		}
		if isNull, v := nickIsNull(1); !isNull {
			t.Errorf("SetNickname(%q): nickname = %q, mau NULL", empty, v)
		}
		db.Exec("UPDATE users SET nickname = 'x' WHERE id = 1")
	}
	if err := SetNickname(ctx, db, 1, " spasi di tepi "); err != nil {
		t.Fatal(err)
	}
	if _, v := nickIsNull(1); v != " spasi di tepi " {
		t.Errorf("nickname = %q; string tidak kosong disimpan apa adanya", v)
	}
}

func TestSoal01Status(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)

	for _, c := range []struct {
		src  any
		want Status
	}{
		{"active", StatusActive},
		{[]byte("suspended"), StatusSuspended},
		{"deleted", StatusDeleted},
	} {
		var s Status
		if err := s.Scan(c.src); err != nil || s != c.want {
			t.Errorf("Scan(%v) = %v, %v; mau %v", c.src, s, err, c.want)
		}
	}
	for _, bad := range []any{"ACTIVE", "", nil, int64(1), 1.5} {
		var s Status
		if err := s.Scan(bad); !errors.Is(err, ErrInvalidStatus) {
			t.Errorf("Scan(%#v) error = %v; mau ErrInvalidStatus", bad, err)
		}
	}

	v, err := StatusSuspended.Value()
	if err != nil || v != "suspended" {
		t.Errorf("StatusSuspended.Value() = %#v, %v; mau \"suspended\" (string)", v, err)
	}
	for _, bad := range []Status{StatusInvalid, Status(42)} {
		if _, err := bad.Value(); !errors.Is(err, ErrInvalidStatus) {
			t.Errorf("Status(%d).Value() error = %v; mau ErrInvalidStatus", bad, err)
		}
	}

	// Lewat database: Value saat menulis, Scan saat membaca.
	if _, err := db.ExecContext(ctx, "UPDATE users SET status = ? WHERE id = 1", StatusDeleted); err != nil {
		t.Fatalf("UPDATE dengan Status: %v", err)
	}
	var raw string
	db.QueryRow("SELECT status FROM users WHERE id = 1").Scan(&raw)
	if raw != "deleted" {
		t.Errorf("isi kolom = %q, mau \"deleted\"", raw)
	}
	var got Status
	if err := db.QueryRowContext(ctx, "SELECT status FROM users WHERE id = 2").Scan(&got); err != nil || got != StatusSuspended {
		t.Errorf("scan dari DB = %v, %v; mau StatusSuspended", got, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE users SET status = ? WHERE id = 1", StatusInvalid); err == nil {
		t.Error("menyimpan StatusInvalid harus gagal")
	}
}

func TestSoal02Money(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)

	for _, c := range []struct {
		src  any
		want Money
	}{
		{int64(150000), 150000},
		{int64(-2500), -2500},
		{"12345", 12345},
		{[]byte("-7"), -7},
	} {
		var m Money
		if err := m.Scan(c.src); err != nil || m != c.want {
			t.Errorf("Scan(%#v) = %d, %v; mau %d", c.src, m, err, c.want)
		}
	}
	var m Money
	if err := m.Scan(19.99); !errors.Is(err, ErrMoneyFloat) {
		t.Errorf("Scan(19.99) error = %v; mau ErrMoneyFloat", err)
	}
	if err := m.Scan(float64(20)); !errors.Is(err, ErrMoneyFloat) {
		t.Errorf("Scan(20.0) error = %v; mau ErrMoneyFloat (float tetap ditolak)", err)
	}
	for _, bad := range []any{nil, "12.5", "abc", "", true} {
		if err := m.Scan(bad); err == nil {
			t.Errorf("Scan(%#v) harus error", bad)
		}
	}
	if v, err := Money(-42).Value(); err != nil || v != int64(-42) {
		t.Errorf("Money(-42).Value() = %#v, %v; mau int64(-42)", v, err)
	}

	// Lewat database.
	if _, err := db.ExecContext(ctx, "UPDATE users SET balance = ? WHERE id = 3", Money(999)); err != nil {
		t.Fatal(err)
	}
	var typ string
	db.QueryRow("SELECT typeof(balance) FROM users WHERE id = 3").Scan(&typ)
	if typ != "integer" {
		t.Errorf("typeof(balance) = %q, mau integer", typ)
	}
	var got Money
	if err := db.QueryRowContext(ctx, "SELECT balance FROM users WHERE id = 1").Scan(&got); err != nil || got != 150000 {
		t.Errorf("scan balance = %d, %v; mau 150000", got, err)
	}
	// Kolom NULL dibaca dengan sql.Null[Money].
	var nm sql.Null[Money]
	if err := db.QueryRowContext(ctx, "SELECT balance FROM users WHERE id = 2").Scan(&nm); err != nil || nm.Valid {
		t.Errorf("sql.Null[Money] dari NULL = %+v, %v; mau Valid false", nm, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT balance FROM users WHERE id = 1").Scan(&nm); err != nil || !nm.Valid || nm.V != 150000 {
		t.Errorf("sql.Null[Money] = %+v, %v; mau {150000 true} (Null[T] memakai Scan milik Money)", nm, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT 10.5").Scan(&got); !errors.Is(err, ErrMoneyFloat) {
		t.Errorf("scan REAL ke Money error = %v; mau membungkus ErrMoneyFloat", err)
	}
}

type prefs struct {
	Theme string   `json:"theme"`
	Langs []string `json:"langs,omitempty"`
}

func TestSoal03JSON(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)

	var p JSON[prefs]
	if err := db.QueryRowContext(ctx, "SELECT prefs FROM users WHERE id = 1").Scan(&p); err != nil {
		t.Fatalf("scan prefs: %v", err)
	}
	if p.V.Theme != "dark" || !slices.Equal(p.V.Langs, []string{"id", "en"}) {
		t.Fatalf("prefs = %+v; mau {dark [id en]}", p.V)
	}
	// Variabel yang sama dipakai ulang: data lama tidak boleh tercampur.
	if err := db.QueryRowContext(ctx, "SELECT prefs FROM users WHERE id = 3").Scan(&p); err != nil {
		t.Fatal(err)
	}
	if p.V.Theme != "" || p.V.Langs != nil {
		t.Errorf("setelah scan '{}' prefs = %+v; mau zero value (data baris sebelumnya tercampur)", p.V)
	}
	p.V.Theme = "sisa"
	if err := db.QueryRowContext(ctx, "SELECT prefs FROM users WHERE id = 2").Scan(&p); err != nil {
		t.Errorf("scan NULL ke JSON error = %v; mau nil", err)
	}
	if p.V.Theme != "" {
		t.Errorf("setelah scan NULL prefs = %+v; mau zero value", p.V)
	}

	if err := p.Scan([]byte(`{"theme":"light"}`)); err != nil || p.V.Theme != "light" {
		t.Errorf("Scan([]byte) = %+v, %v", p.V, err)
	}
	if err := p.Scan(`{rusak`); err == nil {
		t.Error("Scan JSON rusak harus error")
	}
	if err := p.Scan(int64(1)); err == nil {
		t.Error("Scan dari int64 harus error")
	}

	in := JSON[prefs]{V: prefs{Theme: "solar", Langs: []string{"jv"}}}
	v, err := in.Value()
	if s, ok := v.(string); err != nil || !ok || s != `{"theme":"solar","langs":["jv"]}` {
		t.Errorf("Value() = %#v, %v; mau string JSON", v, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE users SET prefs = ? WHERE id = 2", in); err != nil {
		t.Fatal(err)
	}
	var typ string
	db.QueryRow("SELECT typeof(prefs) FROM users WHERE id = 2").Scan(&typ)
	if typ != "text" {
		t.Errorf("typeof(prefs) = %q, mau text (Value harus mengembalikan string, bukan []byte)", typ)
	}
	var back JSON[prefs]
	if err := db.QueryRowContext(ctx, "SELECT prefs FROM users WHERE id = 2").Scan(&back); err != nil || !reflect.DeepEqual(back, in) {
		t.Errorf("round trip = %+v, %v; mau %+v", back, err, in)
	}

	var m JSON[map[string]int]
	if err := m.Scan(`{"a":1}`); err != nil || m.V["a"] != 1 {
		t.Errorf("JSON[map] = %v, %v", m.V, err)
	}
	var _ driver.Valuer = JSON[int]{}
	var _ sql.Scanner = (*JSON[int])(nil)
}

func TestSoal04Events(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)
	wib := time.FixedZone("WIB", 7*3600)
	ny := time.FixedZone("EST", -5*3600)

	// Urutan waktu sebenarnya (UTC): b(01:00) < c(01:00:00.5) < a(02:30) < d(03:00)
	inputs := []struct {
		name string
		at   time.Time
	}{
		{"a", time.Date(2026, 3, 1, 9, 30, 0, 0, wib)},         // 02:30Z
		{"b", time.Date(2026, 3, 1, 8, 0, 0, 0, wib)},          // 01:00Z
		{"c", time.Date(2026, 2, 28, 20, 0, 0, 5e8, ny)},       // 01:00:00.5Z
		{"d", time.Date(2026, 3, 1, 3, 0, 0, 0, time.UTC)},     // 03:00Z
		{"e", time.Date(2026, 3, 1, 23, 0, 0, 0, time.UTC)},    // di luar rentang
		{"f", time.Date(2026, 2, 28, 23, 59, 59, 0, time.UTC)}, // di luar rentang
	}
	ids := map[string]int64{}
	for _, in := range inputs {
		id, err := SaveEvent(ctx, db, in.name, in.at)
		if err != nil || id == 0 {
			t.Fatalf("SaveEvent(%s) = %d, %v", in.name, id, err)
		}
		ids[in.name] = id
	}

	var raw string
	db.QueryRow("SELECT at FROM events WHERE id = ?", ids["a"]).Scan(&raw)
	if raw != "2026-03-01 02:30:00.000000000" {
		t.Errorf("kolom at untuk a = %q, mau \"2026-03-01 02:30:00.000000000\" (UTC + TimeLayout)", raw)
	}

	from := time.Date(2026, 3, 1, 8, 0, 0, 0, wib) // = 01:00Z, inklusif
	to := time.Date(2026, 3, 1, 3, 0, 0, 0, time.UTC)
	got, err := EventsBetween(ctx, db, from, to)
	if err != nil {
		t.Fatalf("EventsBetween error = %v", err)
	}
	var names []string
	for _, e := range got {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"b", "c", "a"}) {
		t.Fatalf("EventsBetween = %v, mau [b c a] (inklusif from, eksklusif to, urut waktu)", names)
	}
	for i, e := range got {
		want := map[string]time.Time{"b": inputs[1].at, "c": inputs[2].at, "a": inputs[0].at}[e.Name]
		if !e.At.Equal(want) || e.At.Location() != time.UTC {
			t.Errorf("event %s At = %v (loc %v); mau sama dengan %v dan lokasi UTC", e.Name, e.At, e.At.Location(), want)
		}
		if e.ID != ids[e.Name] {
			t.Errorf("event[%d] ID = %d, mau %d", i, e.ID, ids[e.Name])
		}
	}

	if got, err := EventsBetween(ctx, db, to, from); err != nil || len(got) != 0 {
		t.Errorf("rentang terbalik = %v, %v; mau kosong", got, err)
	}
}

type row struct {
	ID       int64           `db:"id"`
	Name     string          `db:"name"`
	Email    *string         `db:"email"`
	Status   Status          `db:"status"`
	Balance  sql.Null[Money] `db:"balance"`
	Prefs    JSON[prefs]     `db:"prefs"`
	Ignored  string          // tanpa tag
	internal int
}

func TestSoal05ScanAll(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)
	// Soal ini memakai Status, Money, dan JSON dari soal sebelumnya.

	rows, err := db.QueryContext(ctx, "SELECT name, id, email FROM users ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ScanAll[row](rows)
	if err != nil || len(got) != 3 {
		t.Fatalf("ScanAll = %d baris, %v; mau 3, nil", len(got), err)
	}
	if got[0].ID != 1 || got[0].Name != "andi" || got[0].Email == nil || *got[0].Email != "andi@contoh.id" {
		t.Errorf("baris 0 = %+v; urutan kolom di SELECT tidak harus sama dengan urutan field", got[0])
	}
	if got[1].Email != nil {
		t.Errorf("baris 1 Email = %v, mau nil (NULL)", *got[1].Email)
	}
	if db.Stats().InUse != 0 {
		t.Error("ScanAll harus menutup rows")
	}

	rows, _ = db.QueryContext(ctx, "SELECT id, status, balance, prefs FROM users ORDER BY id")
	got, err = ScanAll[row](rows)
	if err != nil || len(got) != 3 {
		t.Fatalf("ScanAll tipe kustom = %d, %v", len(got), err)
	}
	if got[0].Status != StatusActive || !got[0].Balance.Valid || got[0].Balance.V != 150000 || got[0].Prefs.V.Theme != "dark" {
		t.Errorf("baris 0 = %+v", got[0])
	}
	if got[1].Status != StatusSuspended || got[1].Balance.Valid {
		t.Errorf("baris 1 = %+v; mau suspended, Balance tidak valid", got[1])
	}

	rows, _ = db.QueryContext(ctx, "SELECT id, age FROM users")
	if _, err := ScanAll[row](rows); !errors.Is(err, ErrUnknownColumn) {
		t.Errorf("kolom age tanpa field: error = %v; mau ErrUnknownColumn", err)
	}
	if db.Stats().InUse != 0 {
		t.Error("rows harus ditutup juga saat error")
	}

	rows, _ = db.QueryContext(ctx, "SELECT name AS status FROM users")
	if _, err := ScanAll[row](rows); err == nil {
		t.Error("Scan 'andi' ke Status harus error")
	}
	if db.Stats().InUse != 0 {
		t.Error("rows harus ditutup saat Scan gagal")
	}

	rows, _ = db.QueryContext(ctx, "SELECT id FROM users")
	if _, err := ScanAll[int](rows); err == nil {
		t.Error("ScanAll[int] harus error: T bukan struct")
	}

	rows, _ = db.QueryContext(ctx, "SELECT id FROM users WHERE id > 100")
	if got, err := ScanAll[row](rows); err != nil || len(got) != 0 {
		t.Errorf("tanpa baris = %v, %v; mau kosong, nil", got, err)
	}
}

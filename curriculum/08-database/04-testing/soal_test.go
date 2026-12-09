package dbtestlab

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "tulis ulang file golden di testdata/")

// rawDB membuat database uji milik test ini sendiri (tidak bergantung pada
// OpenTestDB milikmu), lalu menjalankan Migrations apa adanya.
func rawDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "raw.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, m := range Migrations {
		if _, err := db.Exec(m); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func testCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func countRows(t *testing.T, ctx context.Context, q DBTX, table string) int {
	t.Helper()
	var n int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func TestPemanasan01OpenTestDB(t *testing.T) {
	ctx := testCtx(t)
	var outer *sql.DB
	t.Run("buat", func(t *testing.T) {
		db := OpenTestDB(t)
		if db == nil {
			t.Fatal("OpenTestDB mengembalikan nil")
		}
		outer = db
		for _, table := range []string{"users", "posts"} {
			countRows(t, ctx, db, table) // gagal jika tabel belum dibuat
		}
		var idx int
		db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'posts_user_id'").Scan(&idx)
		if idx != 1 {
			t.Error("index posts_user_id belum dibuat: semua Migrations harus dijalankan")
		}
	})
	if outer == nil {
		t.FailNow()
	}
	if err := outer.Ping(); err == nil {
		t.Error("db masih terbuka setelah test selesai: daftarkan db.Close lewat t.Cleanup")
	}

	t.Run("paralel, terpisah", func(t *testing.T) {
		for i := range 4 {
			t.Run(fmt.Sprint("p", i), func(t *testing.T) {
				t.Parallel()
				db := OpenTestDB(t)
				if db == nil {
					t.Fatal("OpenTestDB mengembalikan nil")
				}
				// Email yang SAMA di setiap test paralel: hanya aman jika DB-nya terpisah.
				if _, err := db.ExecContext(ctx, "INSERT INTO users(email, name) VALUES ('sama@example.test', 'X')"); err != nil {
					t.Fatalf("insert: %v (database dipakai bersama antar test?)", err)
				}
				if n := countRows(t, ctx, db, "users"); n != 1 {
					t.Errorf("users = %d baris, mau 1", n)
				}
			})
		}
	})
}

func TestPemanasan02MakeUser(t *testing.T) {
	ctx := testCtx(t)
	db := rawDB(t)
	db.SetMaxOpenConns(1) // SQLite: satu penulis; goroutine di bawah bergantian

	a := MakeUser(t, db)
	b := MakeUser(t, db)
	if a.ID == 0 || b.ID == 0 || a.ID == b.ID {
		t.Fatalf("ID = %d, %d; mau terisi dan berbeda", a.ID, b.ID)
	}
	if a.Email == "" || a.Email == b.Email || a.Name == "" {
		t.Errorf("default tidak unik/valid: %+v, %+v", a, b)
	}
	if !strings.HasSuffix(a.Email, "@example.test") || !strings.HasPrefix(a.Name, "User ") {
		t.Errorf("default = %+v; mau Name \"User <n>\" dan Email \"user<n>@example.test\"", a)
	}

	c := MakeUser(t, db, func(u *User) { u.Name = "Citra" }, func(u *User) { u.Email = "citra@example.test" })
	var name, email string
	db.QueryRowContext(ctx, "SELECT name, email FROM users WHERE id = ?", c.ID).Scan(&name, &email)
	if c.Name != "Citra" || name != "Citra" || email != "citra@example.test" {
		t.Errorf("opts tidak diterapkan sebelum disimpan: kembali %+v, tersimpan %q %q", c, name, email)
	}

	var wg sync.WaitGroup
	emails := make([]string, 20)
	for i := range emails {
		wg.Add(1)
		go func() {
			defer wg.Done()
			emails[i] = MakeUser(t, db).Email
		}()
	}
	wg.Wait()
	if n := countRows(t, ctx, db, "users"); n != 23 {
		t.Errorf("users = %d, mau 23 (default harus unik walau dipanggil bersamaan)", n)
	}
}

func TestSoal01Migrate(t *testing.T) {
	ctx := testCtx(t)
	newDB := func() *sql.DB {
		db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "m.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	versions := func(db *sql.DB) string {
		rows, err := db.QueryContext(ctx, "SELECT version FROM schema_migrations ORDER BY version")
		if err != nil {
			return "error: " + err.Error()
		}
		defer rows.Close()
		var vs []string
		for rows.Next() {
			var v int
			rows.Scan(&v)
			vs = append(vs, fmt.Sprint(v))
		}
		return strings.Join(vs, ",")
	}

	db := newDB()
	n, err := Migrate(ctx, db, Migrations)
	if err != nil || n != 3 {
		t.Fatalf("Migrate pertama = %d, %v; mau 3, nil", n, err)
	}
	if v := versions(db); v != "1,2,3" {
		t.Errorf("schema_migrations = %q, mau \"1,2,3\"", v)
	}
	n, err = Migrate(ctx, db, Migrations)
	if err != nil || n != 0 {
		t.Errorf("Migrate kedua = %d, %v; mau 0, nil (tidak boleh menjalankan ulang)", n, err)
	}
	more := append(append([]string{}, Migrations...), `ALTER TABLE users ADD COLUMN bio TEXT`)
	n, err = Migrate(ctx, db, more)
	if err != nil || n != 1 {
		t.Errorf("Migrate dengan 1 migrasi baru = %d, %v; mau 1, nil", n, err)
	}

	t.Run("migrasi gagal", func(t *testing.T) {
		db := newDB()
		broken := []string{
			`CREATE TABLE a(x INTEGER)`,
			`CREATE TABLE b(y INTEGER); CREATE TABLE rusak(`, // tabel b dibuat, lalu syntax error
			`CREATE TABLE c(z INTEGER)`,
		}
		n, err := Migrate(ctx, db, broken)
		if err == nil || n != 1 {
			t.Fatalf("Migrate = %d, %v; mau 1, error", n, err)
		}
		if v := versions(db); v != "1" {
			t.Errorf("schema_migrations = %q, mau \"1\"", v)
		}
		var b int
		db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name IN ('b', 'c')").Scan(&b)
		if b != 0 {
			t.Error("tabel b/c ada: migrasi gagal harus di-rollback seluruhnya, dan migrasi berikutnya tidak dijalankan")
		}
		broken[1] = `CREATE TABLE b(y INTEGER)`
		n, err = Migrate(ctx, db, broken)
		if err != nil || n != 2 {
			t.Errorf("setelah diperbaiki Migrate = %d, %v; mau 2, nil", n, err)
		}
	})
}

func TestSoal02UserStore(t *testing.T) {
	ctx := testCtx(t)
	db := rawDB(t)
	s := NewUserStore(db)
	if s == nil {
		t.Fatal("NewUserStore mengembalikan nil")
	}

	u, err := s.Create(ctx, "andi@example.test", "Andi")
	if err != nil || u.ID == 0 || u.Email != "andi@example.test" || u.Name != "Andi" {
		t.Fatalf("Create = %+v, %v", u, err)
	}
	got, err := s.ByEmail(ctx, "andi@example.test")
	if err != nil || got != u {
		t.Errorf("ByEmail = %+v, %v; mau %+v", got, err, u)
	}
	if _, err := s.ByEmail(ctx, "tidak@ada.test"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ByEmail tidak ada: error = %v; mau ErrNotFound", err)
	}
	if _, err := s.Create(ctx, "andi@example.test", "Andi Lagi"); !errors.Is(err, ErrDuplicateEmail) {
		t.Errorf("Create email duplikat: error = %v; mau ErrDuplicateEmail", err)
	}
	if _, err := s.Create(ctx, "x@example.test", strings.Repeat("y", 3)); err != nil {
		t.Errorf("Create kedua = %v", err)
	}
	// Error lain (bukan unique) TIDAK boleh dipetakan ke ErrDuplicateEmail.
	db.Exec("CREATE TABLE IF NOT EXISTS dummy(x)")
	db.Exec("DROP TABLE posts")
	db.Exec("DROP TABLE users")
	if _, err := s.Create(ctx, "baru@example.test", "B"); err == nil || errors.Is(err, ErrDuplicateEmail) {
		t.Errorf("Create saat tabel hilang: error = %v; mau error biasa, bukan ErrDuplicateEmail", err)
	}

	t.Run("di dalam transaksi", func(t *testing.T) {
		db := rawDB(t)
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := NewUserStore(tx).Create(ctx, "tx@example.test", "Tx"); err != nil {
			t.Fatalf("Create lewat tx: %v", err)
		}
		tx.Rollback()
		if n := countRows(t, ctx, db, "users"); n != 0 {
			t.Errorf("users = %d setelah rollback, mau 0: store harus memakai q yang diberikan", n)
		}
	})
}

func TestSoal03TxForTest(t *testing.T) {
	ctx := testCtx(t)
	db := rawDB(t)
	db.SetMaxOpenConns(1) // jika rollback tidak terjadi, koneksi tertahan dan query di bawah timeout

	t.Run("test yang menulis", func(t *testing.T) {
		tx := TxForTest(t, db)
		if tx == nil {
			t.Fatal("TxForTest mengembalikan nil")
		}
		for i := range 3 {
			if _, err := tx.ExecContext(ctx, "INSERT INTO users(email, name) VALUES (?, 'X')", fmt.Sprint(i, "@t.test")); err != nil {
				t.Fatal(err)
			}
		}
		if n := countRows(t, ctx, tx, "users"); n != 3 {
			t.Errorf("di dalam tx users = %d, mau 3", n)
		}
	})

	qctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var n int
	if err := db.QueryRowContext(qctx, "SELECT count(*) FROM users").Scan(&n); err != nil {
		t.Fatalf("query setelah subtest: %v (transaksi tidak di-rollback lewat t.Cleanup?)", err)
	}
	if n != 0 {
		t.Errorf("users = %d setelah subtest selesai, mau 0 (perubahan test harus hilang)", n)
	}

	t.Run("test berikutnya mulai bersih", func(t *testing.T) {
		tx := TxForTest(t, db)
		if tx == nil {
			t.Fatal("TxForTest mengembalikan nil")
		}
		if n := countRows(t, ctx, tx, "users"); n != 0 {
			t.Errorf("users = %d, mau 0", n)
		}
	})
}

type fakeCreator struct {
	calls []string
	err   error
}

func (f *fakeCreator) Create(ctx context.Context, email, name string) (User, error) {
	f.calls = append(f.calls, email+"|"+name)
	if f.err != nil {
		return User{}, f.err
	}
	return User{ID: 7, Email: email, Name: name}, nil
}

func TestSoal04Signup(t *testing.T) {
	ctx := testCtx(t)

	t.Run("fake", func(t *testing.T) {
		f := &fakeCreator{}
		u, err := Signup(ctx, f, "  Andi@Example.TEST ", "  Andi ")
		if err != nil || u.ID != 7 {
			t.Fatalf("Signup = %+v, %v", u, err)
		}
		if len(f.calls) != 1 || f.calls[0] != "andi@example.test|Andi" {
			t.Errorf("Create dipanggil dengan %q; mau [\"andi@example.test|Andi\"]", f.calls)
		}

		for _, in := range [][2]string{{"tanpa-at", "X"}, {"a@b.test", "   "}, {"", "X"}} {
			f := &fakeCreator{}
			if _, err := Signup(ctx, f, in[0], in[1]); !errors.Is(err, ErrInvalidInput) {
				t.Errorf("Signup(%q, %q) error = %v; mau ErrInvalidInput", in[0], in[1], err)
			}
			if len(f.calls) != 0 {
				t.Errorf("Signup(%q, %q) tetap memanggil Create", in[0], in[1])
			}
		}

		f = &fakeCreator{err: fmt.Errorf("store: %w", ErrDuplicateEmail)}
		if _, err := Signup(ctx, f, "a@b.test", "A"); !errors.Is(err, ErrEmailTaken) {
			t.Errorf("duplikat: error = %v; mau ErrEmailTaken", err)
		}
		errDB := errors.New("disk penuh")
		f = &fakeCreator{err: errDB}
		if _, err := Signup(ctx, f, "a@b.test", "A"); !errors.Is(err, errDB) || errors.Is(err, ErrEmailTaken) {
			t.Errorf("error lain: %v; mau diteruskan apa adanya", err)
		}
	})

	t.Run("database asli", func(t *testing.T) {
		var _ UserCreator = (*UserStore)(nil) // UserStore memenuhi interface konsumen
		db := rawDB(t)
		store := NewUserStore(db)
		if store == nil {
			t.Fatal("NewUserStore mengembalikan nil (kerjakan Soal 2)")
		}
		if _, err := Signup(ctx, store, "budi@example.test", "Budi"); err != nil {
			t.Fatalf("Signup pertama: %v", err)
		}
		// Normalisasi membuat email ini sama dengan yang sudah ada.
		if _, err := Signup(ctx, store, "BUDI@example.test", "Budi 2"); !errors.Is(err, ErrEmailTaken) {
			t.Errorf("Signup email sama beda huruf: error = %v; mau ErrEmailTaken", err)
		}
	})
}

func TestSoal05DumpTable(t *testing.T) {
	ctx := testCtx(t)
	db := rawDB(t)
	_, err := db.Exec(`CREATE TABLE notes(id INTEGER PRIMARY KEY, body TEXT, score INTEGER);
		INSERT INTO notes VALUES (3, '', NULL), (1, 'halo dunia', 10), (2, NULL, -3);`)
	if err != nil {
		t.Fatal(err)
	}

	got, err := DumpTable(ctx, db, "notes", "id")
	if err != nil {
		t.Fatalf("DumpTable = %v", err)
	}
	golden := filepath.Join("testdata", "notes.golden")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("DumpTable tidak sama dengan %s\n--- dapat ---\n%q\n--- mau ---\n%q", golden, got, want)
	}

	MakeUserRaw := func(email, name string) {
		db.Exec("INSERT INTO users(email, name) VALUES (?, ?)", email, name)
	}
	MakeUserRaw("b@x.test", "Budi")
	MakeUserRaw("a@x.test", "Andi")
	got, err = DumpTable(ctx, db, "users", "email")
	want2 := "id\temail\tname\n2\ta@x.test\tAndi\n1\tb@x.test\tBudi\n"
	if err != nil || got != want2 {
		t.Errorf("DumpTable(users, email) = %q, %v; mau %q", got, err, want2)
	}

	for _, bad := range [][2]string{
		{"notes; DROP TABLE notes", "id"},
		{"notes", "id; DROP TABLE notes"},
		{"Notes", "id"},
		{"1notes", "id"},
		{"", "id"},
		{"notes", ""},
	} {
		if _, err := DumpTable(ctx, db, bad[0], bad[1]); !errors.Is(err, ErrBadIdentifier) {
			t.Errorf("DumpTable(%q, %q) error = %v; mau ErrBadIdentifier", bad[0], bad[1], err)
		}
	}
	if n := countRows(t, ctx, db, "notes"); n != 3 {
		t.Errorf("tabel notes berubah (%d baris)!", n)
	}
	if _, err := DumpTable(ctx, db, "tidak_ada", "id"); err == nil || errors.Is(err, ErrBadIdentifier) {
		t.Errorf("tabel tidak ada: error = %v; mau error dari database", err)
	}
}

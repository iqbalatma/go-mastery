package poollab

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

// newTestDB membuat database SQLite baru di folder sementara berisi tabel users.
func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT, score INTEGER);
		INSERT INTO users(id, name, score) VALUES (1, 'andi', 10), (2, 'budi', 20), (3, 'cici', 30);`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// holdConn mengambil satu koneksi dari pool dan menahannya sampai test selesai
// (atau sampai fungsi release dipanggil).
func holdConn(t *testing.T, db *sql.DB) (release func()) {
	t.Helper()
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	release = func() { once.Do(func() { conn.Close() }) }
	t.Cleanup(release)
	return release
}

func waitFor(d time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return cond()
}

func TestPemanasan01OpenDB(t *testing.T) {
	ctx := context.Background()

	db, err := OpenDB(ctx, filepath.Join(t.TempDir(), "app.db"))
	if err != nil || db == nil {
		t.Fatalf("OpenDB(path valid) = %v, %v; mau db non-nil dan error nil", db, err)
	}
	defer db.Close()
	if n := db.Stats().OpenConnections; n < 1 {
		t.Errorf("OpenConnections = %d setelah OpenDB; sepertinya belum ada Ping (sql.Open itu lazy)", n)
	}

	bad, err := OpenDB(ctx, filepath.Join(t.TempDir(), "folder-tidak-ada", "app.db"))
	if err == nil {
		t.Error("OpenDB ke folder yang tidak ada harus error (dari Ping)")
	}
	if bad != nil {
		t.Error("saat gagal, OpenDB harus mengembalikan db nil (dan menutup pool-nya)")
		bad.Close()
	}
}

func TestPemanasan02ConfigurePool(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	ConfigurePool(db, PoolConfig{MaxOpen: 3, MaxIdle: 2})

	if got := db.Stats().MaxOpenConnections; got != 3 {
		t.Fatalf("MaxOpenConnections = %d, mau 3", got)
	}
	var conns []*sql.Conn
	for range 3 {
		c, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	for _, c := range conns {
		c.Close()
	}
	s := db.Stats()
	if s.Idle != 2 || s.MaxIdleClosed != 1 {
		t.Errorf("setelah 3 koneksi dilepas: Idle = %d, MaxIdleClosed = %d; mau 2 dan 1", s.Idle, s.MaxIdleClosed)
	}

	// MaxIdleTime dan MaxLifetime: koneksi dibersihkan oleh goroutine cleaner
	// yang berjalan paling cepat tiap 1 detik.
	idleDB := newTestDB(t)
	ConfigurePool(idleDB, PoolConfig{MaxOpen: 2, MaxIdle: 2, MaxIdleTime: 50 * time.Millisecond})
	lifeDB := newTestDB(t)
	ConfigurePool(lifeDB, PoolConfig{MaxOpen: 2, MaxIdle: 2, MaxLifetime: 50 * time.Millisecond})
	ok := waitFor(3*time.Second, func() bool {
		return idleDB.Stats().MaxIdleTimeClosed > 0 && lifeDB.Stats().MaxLifetimeClosed > 0
	})
	if !ok {
		t.Errorf("MaxIdleTimeClosed = %d, MaxLifetimeClosed = %d; mau keduanya > 0 (MaxIdleTime/MaxLifetime belum diterapkan?)",
			idleDB.Stats().MaxIdleTimeClosed, lifeDB.Stats().MaxLifetimeClosed)
	}
}

func TestSoal01Names(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	db.SetMaxOpenConns(1)

	got, err := Names(ctx, db, "SELECT name FROM users ORDER BY id")
	if err != nil || !slices.Equal(got, []string{"andi", "budi", "cici"}) {
		t.Fatalf("Names = %v, %v; mau [andi budi cici], nil", got, err)
	}
	got, err = Names(ctx, db, "SELECT name FROM users WHERE score > ? ORDER BY id DESC", 15)
	if err != nil || !slices.Equal(got, []string{"cici", "budi"}) {
		t.Errorf("Names dengan argumen = %v, %v; mau [cici budi], nil", got, err)
	}
	got, err = Names(ctx, db, "SELECT name FROM users WHERE id > 100")
	if err != nil || len(got) != 0 {
		t.Errorf("Names tanpa baris = %v, %v; mau kosong, nil", got, err)
	}

	t.Run("error di tengah iterasi", func(t *testing.T) {
		db := newTestDB(t)
		db.Exec("INSERT INTO users(id, name, score) VALUES (4, 'dodi', -9223372036854775808)")
		// abs() overflow di baris ke-4: SQLite baru error saat baris itu diproses.
		got, err := Names(ctx, db, "SELECT name || abs(score) FROM users ORDER BY id")
		if err == nil {
			t.Errorf("Names = %v, nil; mau error dari rows.Err (integer overflow di baris ke-4)", got)
		}
	})

	t.Run("koneksi kembali ke pool", func(t *testing.T) {
		db := newTestDB(t)
		db.SetMaxOpenConns(1)
		db.Exec("INSERT INTO users(id, name, score) VALUES (5, NULL, 0)")
		// Scan NULL ke string gagal → jalur error. Koneksi tetap harus kembali.
		// Timeout supaya implementasi yang bocor gagal, bukan hang.
		lctx, lcancel := context.WithTimeout(ctx, time.Second)
		defer lcancel()
		for range 3 {
			if _, err := Names(lctx, db, "SELECT name FROM users ORDER BY id"); err == nil {
				t.Fatal("scan NULL ke string harus error")
			}
		}
		if n := db.Stats().InUse; n != 0 {
			t.Fatalf("InUse = %d setelah Names selesai; rows tidak di-Close?", n)
		}
		tctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		var n int
		if err := db.QueryRowContext(tctx, "SELECT count(*) FROM users").Scan(&n); err != nil {
			t.Errorf("query berikutnya gagal (%v): koneksi bocor", err)
		}
	})
}

func TestSoal02GetName(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	db.SetMaxOpenConns(1)

	if name, err := GetName(ctx, db, 2); err != nil || name != "budi" {
		t.Fatalf("GetName(2) = %q, %v; mau budi, nil", name, err)
	}
	if _, err := GetName(ctx, db, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetName(99) error = %v; mau membungkus ErrNotFound", err)
	}
	if errors.Is(ErrNotFound, sql.ErrNoRows) {
		t.Error("jangan ubah ErrNotFound")
	}

	t.Run("pool penuh", func(t *testing.T) {
		release := holdConn(t, db) // satu-satunya koneksi sedang dipakai orang lain
		before := db.Stats().WaitCount

		type result struct {
			err     error
			elapsed time.Duration
		}
		done := make(chan result, 1)
		go func() {
			start := time.Now()
			_, err := GetName(ctx, db, 1)
			done <- result{err, time.Since(start)}
		}()
		select {
		case r := <-done:
			if !errors.Is(r.err, context.DeadlineExceeded) {
				t.Errorf("GetName saat pool penuh error = %v; mau membungkus context.DeadlineExceeded", r.err)
			}
			if r.err != nil && r.elapsed < QueryTimeout/2 {
				t.Errorf("GetName menyerah setelah %v; terlalu cepat (QueryTimeout %v)", r.elapsed, QueryTimeout)
			}
			if db.Stats().WaitCount <= before {
				t.Error("WaitCount tidak bertambah; GetName tidak menunggu pool?")
			}
		case <-time.After(2 * time.Second):
			release()
			t.Fatal("GetName menunggu > 2 detik saat pool penuh; batasi dengan QueryTimeout")
		}
	})
}

func TestSoal03CountDistinctViaTemp(t *testing.T) {
	// Timeout supaya implementasi yang lupa mengembalikan koneksi gagal, bukan hang.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	db := newTestDB(t)
	// MaxIdle 0: setiap koneksi yang dilepas langsung ditutup. Kalau langkah-langkah
	// berjalan di koneksi berbeda, tabel TEMP-nya hilang.
	db.SetMaxIdleConns(0)

	n, err := CountDistinctViaTemp(ctx, db, []string{"a", "b", "a", "c"})
	if err != nil || n != 3 {
		t.Fatalf("CountDistinctViaTemp = %d, %v; mau 3, nil (semua langkah harus di satu koneksi)", n, err)
	}
	if s := db.Stats(); s.InUse != 0 {
		t.Errorf("InUse = %d; koneksi tidak dikembalikan ke pool", s.InUse)
	}

	t.Run("koneksi kembali bersih", func(t *testing.T) {
		db := newTestDB(t)
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1) // koneksi yang SAMA dipakai ulang
		for i, c := range []struct {
			in   []string
			want int
		}{
			{[]string{"x", "y"}, 2},
			{[]string{"x"}, 1},
			{nil, 0},
		} {
			n, err := CountDistinctViaTemp(ctx, db, c.in)
			if err != nil || n != c.want {
				t.Fatalf("panggilan ke-%d: CountDistinctViaTemp(%v) = %d, %v; mau %d, nil (koneksi tidak dikembalikan, atau tabel TEMP tidak di-DROP?)",
					i+1, c.in, n, err, c.want)
			}
		}
		var leftover int
		db.QueryRow("SELECT count(*) FROM sqlite_temp_master WHERE name = 'scratch'").Scan(&leftover)
		if leftover != 0 {
			t.Error("tabel TEMP scratch masih ada di koneksi pool")
		}
	})
}

func TestSoal04Diagnose(t *testing.T) {
	base := sql.DBStats{MaxOpenConnections: 10, OpenConnections: 4, InUse: 2, Idle: 2,
		WaitCount: 100, WaitDuration: time.Second, MaxIdleClosed: 50}

	cases := []struct {
		name string
		cur  func(s sql.DBStats) sql.DBStats
		want []Issue
	}{
		{"sehat", func(s sql.DBStats) sql.DBStats { return s }, nil},
		{"unlimited", func(s sql.DBStats) sql.DBStats { s.MaxOpenConnections = 0; return s }, []Issue{IssueUnlimited}},
		{"saturated", func(s sql.DBStats) sql.DBStats { s.InUse, s.Idle = 10, 0; return s }, []Issue{IssueSaturated}},
		{"wait cepat tidak masalah", func(s sql.DBStats) sql.DBStats {
			s.WaitCount += 10
			s.WaitDuration += 10 * time.Millisecond // rata-rata 1ms
			return s
		}, nil},
		{"wait lambat", func(s sql.DBStats) sql.DBStats {
			s.WaitCount += 4
			s.WaitDuration += 40 * time.Millisecond // rata-rata tepat 10ms
			return s
		}, []Issue{IssueSlowWait}},
		{"nilai kumulatif besar tapi selisih nol", func(s sql.DBStats) sql.DBStats { return s }, nil},
		{"idle churn", func(s sql.DBStats) sql.DBStats { s.MaxIdleClosed += 11; return s }, []Issue{IssueIdleTooSmall}},
		{"idle churn batas", func(s sql.DBStats) sql.DBStats { s.MaxIdleClosed += 10; return s }, nil},
		{"semua", func(s sql.DBStats) sql.DBStats {
			s.MaxOpenConnections = 0
			s.WaitCount += 1
			s.WaitDuration += time.Second
			s.MaxIdleClosed += 100
			return s
		}, []Issue{IssueUnlimited, IssueSlowWait, IssueIdleTooSmall}},
		{"saturated + slow", func(s sql.DBStats) sql.DBStats {
			s.InUse = 10
			s.WaitCount += 2
			s.WaitDuration += time.Second
			return s
		}, []Issue{IssueSaturated, IssueSlowWait}},
	}
	for _, c := range cases {
		got := Diagnose(base, c.cur(base))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: Diagnose = %v, mau %v", c.name, got, c.want)
		}
	}
}

func TestSoal05StmtCache(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	c := NewStmtCache(db)
	if c == nil {
		t.Fatal("NewStmtCache mengembalikan nil")
	}

	const q = "SELECT name FROM users WHERE id = ?"
	st, err := c.Get(ctx, q)
	if err != nil || st == nil {
		t.Fatalf("Get = %v, %v; mau stmt non-nil", st, err)
	}
	var name string
	if err := st.QueryRowContext(ctx, 3).Scan(&name); err != nil || name != "cici" {
		t.Fatalf("stmt.QueryRow(3) = %q, %v", name, err)
	}

	t.Run("bersamaan, satu stmt", func(t *testing.T) {
		const q2 = "SELECT score FROM users WHERE id = ?"
		var wg sync.WaitGroup
		got := make([]*sql.Stmt, 50)
		for i := range got {
			wg.Add(1)
			go func() {
				defer wg.Done()
				got[i], _ = c.Get(ctx, q2)
			}()
		}
		wg.Wait()
		for i, s := range got {
			if s == nil || s != got[0] {
				t.Fatalf("goroutine %d mendapat stmt berbeda (%p vs %p); query yang sama harus di-Prepare sekali", i, s, got[0])
			}
		}
		if again, _ := c.Get(ctx, q); again != st {
			t.Error("Get kedua untuk query yang sama mengembalikan stmt berbeda")
		}
		if c.Len() != 2 {
			t.Errorf("Len = %d, mau 2", c.Len())
		}
	})

	t.Run("prepare gagal tidak disimpan", func(t *testing.T) {
		before := c.Len()
		if _, err := c.Get(ctx, "SELECT * FROM tabel_tidak_ada"); err == nil {
			t.Error("Get dengan query invalid harus error")
		}
		if c.Len() != before {
			t.Errorf("Len berubah %d → %d setelah Prepare gagal", before, c.Len())
		}
	})

	t.Run("close", func(t *testing.T) {
		if err := c.Close(); err != nil {
			t.Fatalf("Close = %v", err)
		}
		if err := st.QueryRowContext(ctx, 1).Scan(&name); err == nil {
			t.Error("stmt lama masih bisa dipakai setelah Close; statement belum ditutup")
		}
		if _, err := c.Get(ctx, q); !errors.Is(err, ErrCacheClosed) {
			t.Errorf("Get setelah Close error = %v; mau ErrCacheClosed", err)
		}
		if err := c.Close(); err != nil {
			t.Errorf("Close kedua = %v; harus aman", err)
		}
	})
}

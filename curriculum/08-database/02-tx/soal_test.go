package txlab

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const schema = `
CREATE TABLE accounts(id INTEGER PRIMARY KEY, balance INTEGER NOT NULL, version INTEGER NOT NULL DEFAULT 1);
CREATE TABLE orders(id INTEGER PRIMARY KEY AUTOINCREMENT, customer TEXT NOT NULL);
CREATE TABLE order_items(order_id INTEGER NOT NULL, sku TEXT NOT NULL, qty INTEGER NOT NULL);
CREATE TABLE idempotency_keys(key TEXT PRIMARY KEY, account_id INTEGER NOT NULL, amount INTEGER NOT NULL);
INSERT INTO accounts(id, balance) VALUES (1, 100), (2, 50), (3, 1000);
`

// newTestDB membuat database baru dengan pool SATU koneksi (SQLite hanya punya satu
// penulis). Memakai db di dalam tx akan deadlock, dan testCtx membuatnya gagal, bukan hang.
func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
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

func count(t *testing.T, db *sql.DB, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func balance(t *testing.T, db *sql.DB, id int64) int64 {
	t.Helper()
	return count(t, db, "SELECT balance FROM accounts WHERE id = ?", id)
}

func noLeak(t *testing.T, db *sql.DB) {
	t.Helper()
	if n := db.Stats().InUse; n != 0 {
		t.Errorf("InUse = %d; transaksi/koneksi tidak dikembalikan", n)
	}
}

// fakePgError meniru *pgconn.PgError: punya method SQLState().
type fakePgError struct{ code string }

func (e *fakePgError) Error() string    { return "ERROR: fake (SQLSTATE " + e.code + ")" }
func (e *fakePgError) SQLState() string { return e.code }

func TestPemanasan01CreateOrder(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)

	id, err := CreateOrder(ctx, db, "andi", []Item{{"KOPI", 2}, {"ROTI", 1}})
	if err != nil || id == 0 {
		t.Fatalf("CreateOrder = %d, %v; mau id > 0, nil", id, err)
	}
	if n := count(t, db, "SELECT count(*) FROM order_items WHERE order_id = ?", id); n != 2 {
		t.Errorf("order_items untuk order %d = %d baris, mau 2", id, n)
	}
	if c := count(t, db, "SELECT count(*) FROM orders WHERE id = ? AND customer = 'andi'", id); c != 1 {
		t.Error("baris orders tidak tersimpan dengan customer yang benar")
	}

	for _, items := range [][]Item{{{"KOPI", 1}, {"ROTI", 0}}, {{"TEH", -1}}, nil} {
		_, err := CreateOrder(ctx, db, "budi", items)
		if !errors.Is(err, ErrInvalidItem) {
			t.Errorf("CreateOrder(%v) error = %v; mau ErrInvalidItem", items, err)
		}
	}
	if n := count(t, db, "SELECT count(*) FROM orders"); n != 1 {
		t.Errorf("ada %d order tersimpan, mau 1: order yang gagal harus di-rollback", n)
	}
	if n := count(t, db, "SELECT count(*) FROM order_items"); n != 2 {
		t.Errorf("ada %d order_items tersimpan, mau 2: item dari order gagal harus di-rollback", n)
	}
	noLeak(t, db)
}

func TestPemanasan02WithTx(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)
	insert := func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO orders(customer) VALUES ('x')")
		return err
	}

	called := false
	err := WithTx(ctx, db, func(tx *sql.Tx) error { called = true; return insert(tx) })
	if err != nil || !called {
		t.Fatalf("WithTx sukses = %v (fn dipanggil: %v)", err, called)
	}
	if n := count(t, db, "SELECT count(*) FROM orders"); n != 1 {
		t.Fatalf("setelah fn sukses ada %d order, mau 1 (lupa Commit?)", n)
	}

	errBoom := errors.New("boom")
	err = WithTx(ctx, db, func(tx *sql.Tx) error {
		if err := insert(tx); err != nil {
			return err
		}
		return fmt.Errorf("validasi: %w", errBoom)
	})
	if !errors.Is(err, errBoom) {
		t.Errorf("WithTx error = %v; mau membungkus error dari fn", err)
	}
	if n := count(t, db, "SELECT count(*) FROM orders"); n != 1 {
		t.Errorf("setelah fn error ada %d order, mau 1 (lupa Rollback?)", n)
	}

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		WithTx(ctx, db, func(tx *sql.Tx) error {
			insert(tx)
			panic("meledak")
		})
	}()
	if recovered != "meledak" {
		t.Errorf("panic dari fn harus diteruskan dengan nilai yang sama, dapat %v", recovered)
	}
	if n := count(t, db, "SELECT count(*) FROM orders"); n != 1 {
		t.Errorf("setelah fn panic ada %d order, mau 1 (lupa Rollback saat panic?)", n)
	}
	noLeak(t, db)
}

func TestSoal01Transfer(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)

	if err := Transfer(ctx, db, 1, 2, 30); err != nil {
		t.Fatalf("Transfer(1→2, 30) = %v", err)
	}
	if b1, b2 := balance(t, db, 1), balance(t, db, 2); b1 != 70 || b2 != 80 {
		t.Fatalf("saldo = %d, %d; mau 70, 80", b1, b2)
	}

	cases := []struct {
		from, to, amount int64
		want             error
	}{
		{1, 2, 71, ErrInsufficientFunds},
		{1, 2, 0, ErrInvalidAmount},
		{1, 2, -5, ErrInvalidAmount},
		{1, 1, 10, ErrInvalidAmount},
		{1, 99, 10, ErrNotFound},
		{99, 1, 10, ErrNotFound},
	}
	for _, c := range cases {
		if err := Transfer(ctx, db, c.from, c.to, c.amount); !errors.Is(err, c.want) {
			t.Errorf("Transfer(%d→%d, %d) = %v; mau %v", c.from, c.to, c.amount, err, c.want)
		}
	}
	if b1, b2 := balance(t, db, 1), balance(t, db, 2); b1 != 70 || b2 != 80 {
		t.Errorf("setelah transfer gagal saldo = %d, %d; mau tetap 70, 80 (ada perubahan parsial)", b1, b2)
	}

	t.Run("bersamaan, total tetap", func(t *testing.T) {
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if i%2 == 0 {
					Transfer(ctx, db, 1, 2, 7)
				} else {
					Transfer(ctx, db, 2, 1, 5)
				}
			}()
		}
		wg.Wait()
		b1, b2 := balance(t, db, 1), balance(t, db, 2)
		if b1+b2 != 150 || b1 < 0 || b2 < 0 {
			t.Errorf("saldo = %d + %d = %d; mau total 150 dan tidak negatif", b1, b2, b1+b2)
		}
	})
	noLeak(t, db)
}

func TestSoal02OptimisticLocking(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)

	if err := UpdateBalanceIfVersion(ctx, db, 1, 90, 1); err != nil {
		t.Fatalf("UpdateBalanceIfVersion(versi benar) = %v", err)
	}
	if b, v := balance(t, db, 1), count(t, db, "SELECT version FROM accounts WHERE id = 1"); b != 90 || v != 2 {
		t.Fatalf("balance, version = %d, %d; mau 90, 2", b, v)
	}
	if err := UpdateBalanceIfVersion(ctx, db, 1, 10, 1); !errors.Is(err, ErrConflict) {
		t.Errorf("UpdateBalanceIfVersion(versi basi) = %v; mau ErrConflict", err)
	}
	if b := balance(t, db, 1); b != 90 {
		t.Errorf("update dengan versi basi mengubah saldo menjadi %d", b)
	}

	if err := Withdraw(ctx, db, 2, 20); err != nil {
		t.Fatalf("Withdraw(2, 20) = %v", err)
	}
	if b := balance(t, db, 2); b != 30 {
		t.Errorf("saldo akun 2 = %d, mau 30", b)
	}
	for _, c := range []struct {
		id, amount int64
		want       error
	}{{2, 31, ErrInsufficientFunds}, {2, 0, ErrInvalidAmount}, {99, 1, ErrNotFound}} {
		if err := Withdraw(ctx, db, c.id, c.amount); !errors.Is(err, c.want) {
			t.Errorf("Withdraw(%d, %d) = %v; mau %v", c.id, c.amount, err, c.want)
		}
	}

	t.Run("bersamaan tanpa lost update", func(t *testing.T) {
		const workers = 20
		var ok, conflict, other atomic.Int64
		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				switch err := Withdraw(ctx, db, 3, 10); {
				case err == nil:
					ok.Add(1)
				case errors.Is(err, ErrConflict):
					conflict.Add(1)
				default:
					other.Add(1)
					t.Errorf("Withdraw bersamaan: error tak terduga %v", err)
				}
			}()
		}
		wg.Wait()
		b := balance(t, db, 3)
		v := count(t, db, "SELECT version FROM accounts WHERE id = 3")
		if ok.Load() == 0 {
			t.Fatal("tidak ada Withdraw yang berhasil")
		}
		if b != 1000-10*ok.Load() {
			t.Errorf("saldo = %d, padahal %d withdraw berhasil (mau %d): lost update", b, ok.Load(), 1000-10*ok.Load())
		}
		if v != 1+ok.Load() {
			t.Errorf("version = %d, mau %d (1 + jumlah withdraw berhasil): version tidak dinaikkan?", v, 1+ok.Load())
		}
	})
	noLeak(t, db)
}

func TestSoal03IsRetryable(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{nil, false},
		{errors.New("serialization failure"), false},
		{&fakePgError{"40001"}, true},
		{&fakePgError{"40P01"}, true},
		{&fakePgError{"23505"}, false}, // unique_violation
		{fmt.Errorf("transfer: %w", &fakePgError{"40001"}), true},
		{fmt.Errorf("a: %w", fmt.Errorf("b: %w", &fakePgError{"40P01"})), true},
		{errors.Join(errors.New("x"), &fakePgError{"40001"}), true},
		{context.DeadlineExceeded, false},
		{sql.ErrNoRows, false},
	}
	for _, c := range cases {
		if got := IsRetryable(c.err); got != c.want {
			t.Errorf("IsRetryable(%v) = %v, mau %v", c.err, got, c.want)
		}
	}
}

func TestSoal04RunTxWithRetry(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)

	calls := 0
	err := RunTxWithRetry(ctx, db, 5, func(tx *sql.Tx) error {
		calls++
		if _, err := tx.ExecContext(ctx, "INSERT INTO orders(customer) VALUES (?)", fmt.Sprint("try", calls)); err != nil {
			return err
		}
		if calls < 3 {
			return &fakePgError{"40001"}
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("RunTxWithRetry = %v setelah %d panggilan; mau nil setelah 3", err, calls)
	}
	if n := count(t, db, "SELECT count(*) FROM orders"); n != 1 {
		t.Errorf("ada %d order; percobaan yang gagal harus di-rollback (mau 1)", n)
	}
	if n := count(t, db, "SELECT count(*) FROM orders WHERE customer = 'try3'"); n != 1 {
		t.Error("yang tersimpan harus hasil percobaan ke-3")
	}

	errPerm := errors.New("constraint")
	calls = 0
	err = RunTxWithRetry(ctx, db, 5, func(tx *sql.Tx) error { calls++; return errPerm })
	if !errors.Is(err, errPerm) || calls != 1 {
		t.Errorf("error tidak retryable: err = %v, calls = %d; mau errPerm, 1", err, calls)
	}

	calls = 0
	err = RunTxWithRetry(ctx, db, 3, func(tx *sql.Tx) error { calls++; return &fakePgError{"40P01"} })
	var pe *fakePgError
	if !errors.As(err, &pe) || calls != 3 {
		t.Errorf("percobaan habis: err = %v, calls = %d; mau error terakhir (40P01), 3", err, calls)
	}

	calls = 0
	RunTxWithRetry(ctx, db, 0, func(tx *sql.Tx) error { calls++; return &fakePgError{"40001"} })
	if calls != 1 {
		t.Errorf("maxAttempts 0: calls = %d, mau 1", calls)
	}

	t.Run("ctx dibatalkan", func(t *testing.T) {
		cctx, cancel := context.WithCancel(ctx)
		calls := 0
		err := RunTxWithRetry(cctx, db, 100, func(tx *sql.Tx) error {
			calls++
			cancel()
			return &fakePgError{"40001"}
		})
		if !errors.Is(err, context.Canceled) || calls != 1 {
			t.Errorf("ctx batal: err = %v, calls = %d; mau context.Canceled, 1", err, calls)
		}
	})
	noLeak(t, db)
}

func TestSoal05ApplyPayment(t *testing.T) {
	ctx := testCtx(t)
	db := newTestDB(t)

	applied, err := ApplyPayment(ctx, db, "pay-1", 2, 25)
	if err != nil || !applied {
		t.Fatalf("ApplyPayment pertama = %v, %v; mau true, nil", applied, err)
	}
	applied, err = ApplyPayment(ctx, db, "pay-1", 2, 25)
	if err != nil || applied {
		t.Errorf("ApplyPayment ulang = %v, %v; mau false, nil", applied, err)
	}
	if b := balance(t, db, 2); b != 75 {
		t.Errorf("saldo = %d, mau 75 (pembayaran hanya sekali)", b)
	}
	if _, err := ApplyPayment(ctx, db, "pay-1", 2, 999); !errors.Is(err, ErrIdempotencyMismatch) {
		t.Errorf("key sama, amount beda: error = %v; mau ErrIdempotencyMismatch", err)
	}
	if _, err := ApplyPayment(ctx, db, "pay-1", 1, 25); !errors.Is(err, ErrIdempotencyMismatch) {
		t.Errorf("key sama, akun beda: error = %v; mau ErrIdempotencyMismatch", err)
	}

	if _, err := ApplyPayment(ctx, db, "pay-2", 99, 10); !errors.Is(err, ErrNotFound) {
		t.Errorf("akun tidak ada: error = %v; mau ErrNotFound", err)
	}
	if n := count(t, db, "SELECT count(*) FROM idempotency_keys WHERE key = 'pay-2'"); n != 0 {
		t.Error("key dari pembayaran gagal tersimpan; harus ikut di-rollback")
	}
	if applied, err := ApplyPayment(ctx, db, "pay-2", 1, 10); err != nil || !applied {
		t.Errorf("key yang sebelumnya gagal harus bisa dipakai lagi: %v, %v", applied, err)
	}

	t.Run("bersamaan", func(t *testing.T) {
		var wg sync.WaitGroup
		var appliedCount atomic.Int64
		before := balance(t, db, 3)
		for range 10 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ok, err := ApplyPayment(ctx, db, "pay-3", 3, 7)
				if err != nil {
					t.Errorf("ApplyPayment bersamaan: %v", err)
				}
				if ok {
					appliedCount.Add(1)
				}
			}()
		}
		wg.Wait()
		if appliedCount.Load() != 1 {
			t.Errorf("%d panggilan melaporkan applied=true, mau tepat 1", appliedCount.Load())
		}
		if b := balance(t, db, 3); b != before+7 {
			t.Errorf("saldo = %d, mau %d", b, before+7)
		}
	})
	noLeak(t, db)
}

package doublelab

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite" // driver "sqlite"
)

// File ini berisi kode pendukung untuk soal. Kamu TIDAK perlu mengubahnya.
// Perhatikan: semua interface di sini KECIL dan didefinisikan di sisi
// PEMAKAI (kode yang membutuhkannya), bukan di sisi implementasi.

// ---------- Kurs ----------

// PenyediaKurs memberi kurs mata uang: 1 unit `dari` = hasil unit `ke`.
type PenyediaKurs interface {
	Kurs(ctx context.Context, dari, ke string) (float64, error)
}

// Konversi mengubah jumlah dari satu mata uang ke mata uang lain.
func Konversi(ctx context.Context, p PenyediaKurs, jumlah float64, dari, ke string) (float64, error) {
	if dari == ke {
		return jumlah, nil
	}
	k, err := p.Kurs(ctx, dari, ke)
	if err != nil {
		return 0, fmt.Errorf("konversi %s→%s: %w", dari, ke, err)
	}
	return jumlah * k, nil
}

// ---------- Email ----------

// Email adalah pesan yang dikirim Mailer.
type Email struct {
	Ke     string
	Subjek string
	Isi    string
}

// Mailer mengirim email.
type Mailer interface {
	Kirim(ctx context.Context, e Email) error
}

// KirimMassal mengirim email ke banyak penerima SECARA BERSAMAAN dan
// mengembalikan jumlah yang gagal.
func KirimMassal(ctx context.Context, m Mailer, penerima []string, subjek string) int {
	errs := make(chan error, len(penerima))
	for _, p := range penerima {
		go func() { errs <- m.Kirim(ctx, Email{Ke: p, Subjek: subjek}) }()
	}
	gagal := 0
	for range penerima {
		if <-errs != nil {
			gagal++
		}
	}
	return gagal
}

// ---------- User repository ----------

// User adalah data pengguna.
type User struct {
	Email      string
	Nama       string
	DibuatPada time.Time
}

var (
	ErrDuplikat = errors.New("email sudah terdaftar")
	ErrTidakAda = errors.New("user tidak ditemukan")
)

// UserRepo menyimpan user. Kontraknya (berlaku untuk SEMUA implementasi):
//
//   - Simpan: ErrDuplikat jika email sudah ada.
//   - Cari: ErrTidakAda jika email tidak ada.
//   - Daftar: semua user, terurut naik berdasarkan Email; kosong → slice len 0.
//   - Hapus: ErrTidakAda jika email tidak ada.
//   - DibuatPada yang dikembalikan menunjuk instant yang sama (time.Time.Equal).
//   - ctx yang sudah dibatalkan → error yang errors.Is(err, context.Canceled).
//   - Aman dipakai banyak goroutine.
type UserRepo interface {
	Simpan(ctx context.Context, u User) error
	Cari(ctx context.Context, email string) (User, error)
	Daftar(ctx context.Context) ([]User, error)
	Hapus(ctx context.Context, email string) error
}

// SQLUserRepo adalah implementasi "asli" UserRepo di atas database/sql (SQLite).
type SQLUserRepo struct{ db *sql.DB }

// BukaSQLUserRepo membuka (atau membuat) database SQLite di path.
func BukaSQLUserRepo(path string) (*SQLUserRepo, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS users (
		email TEXT PRIMARY KEY, nama TEXT NOT NULL, dibuat INTEGER NOT NULL)`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &SQLUserRepo{db: db}, nil
}

// Close menutup database.
func (r *SQLUserRepo) Close() error { return r.db.Close() }

func (r *SQLUserRepo) Simpan(ctx context.Context, u User) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO users (email, nama, dibuat) VALUES (?, ?, ?)`,
		u.Email, u.Nama, u.DibuatPada.UnixNano())
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrDuplikat
	}
	return err
}

func (r *SQLUserRepo) Cari(ctx context.Context, email string) (User, error) {
	if err := ctx.Err(); err != nil {
		return User{}, err
	}
	var u User
	var ns int64
	err := r.db.QueryRowContext(ctx, `SELECT email, nama, dibuat FROM users WHERE email = ?`, email).
		Scan(&u.Email, &u.Nama, &ns)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrTidakAda
	}
	if err != nil {
		return User{}, err
	}
	u.DibuatPada = time.Unix(0, ns).UTC()
	return u, nil
}

func (r *SQLUserRepo) Daftar(ctx context.Context) ([]User, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT email, nama, dibuat FROM users ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		var ns int64
		if err := rows.Scan(&u.Email, &u.Nama, &ns); err != nil {
			return nil, err
		}
		u.DibuatPada = time.Unix(0, ns).UTC()
		out = append(out, u)
	}
	return out, rows.Err()
}

func (r *SQLUserRepo) Hapus(ctx context.Context, email string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM users WHERE email = ?`, email)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTidakAda
	}
	return nil
}

// ---------- Clock ----------

// Clock adalah sumber waktu. Kode produksi memakai JamAsli; test memakai fake.
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

// JamAsli adalah Clock yang memakai waktu sungguhan.
type JamAsli struct{}

func (JamAsli) Now() time.Time                         { return time.Now() }
func (JamAsli) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Retry memanggil f sampai sukses, maksimal `maks` kali, menunggu `jeda`
// (lewat clock.After) di antara percobaan. ctx yang dibatalkan menghentikan
// penantian dan mengembalikan ctx.Err().
func Retry(ctx context.Context, clock Clock, maks int, jeda time.Duration, f func() error) error {
	var err error
	for i := range maks {
		if err = f(); err == nil {
			return nil
		}
		if i == maks-1 {
			break
		}
		select {
		case <-clock.After(jeda):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return fmt.Errorf("gagal setelah %d percobaan: %w", maks, err)
}

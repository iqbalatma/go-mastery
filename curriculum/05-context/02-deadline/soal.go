// Package deadlinelab berisi latihan untuk topik "Deadline, Timeout & AfterFunc".
package deadlinelab

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// ===== Pemanasan 1 =====

// SisaWaktu mengembalikan sisa waktu sampai deadline ctx.
//
//   - ctx tanpa deadline: kembalikan (0, false).
//   - deadline sudah lewat: kembalikan (0, true), jangan nilai negatif.
//   - selain itu: (waktu tersisa, true).
func SisaWaktu(ctx context.Context) (time.Duration, bool) {
	// TODO: implementasikan
	return 0, false
}

// ===== Pemanasan 2 =====

// PanggilDenganTimeout memanggil fn dengan context turunan dari ctx yang punya
// batas waktu d, lalu mengembalikan error dari fn.
// Context turunan harus dibatalkan (cancel dipanggil) sebelum fungsi ini return.
func PanggilDenganTimeout(ctx context.Context, d time.Duration, fn func(ctx context.Context) error) error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 1 =====

// Tidur menunggu selama d, atau sampai ctx selesai, mana yang lebih dulu.
//
//   - Selesai karena d habis: kembalikan nil.
//   - Selesai karena ctx: kembalikan ctx.Err().
//   - d <= 0: langsung kembalikan ctx.Err() (nil jika ctx masih hidup).
//
// Jangan meninggalkan goroutine atau timer yang masih aktif setelah return.
func Tidur(ctx context.Context, d time.Duration) error {
	// TODO: implementasikan
	return nil
}

// ===== Soal 2 =====

// Klasifikasi mengelompokkan error untuk keperluan log dan metrik:
//
//   - nil                                              → "ok"
//   - membungkus context.DeadlineExceeded              → "timeout"
//   - membungkus context.Canceled                      → "dibatalkan"
//   - (di dalam rantainya) punya method Timeout() bool
//     yang mengembalikan true, misalnya net.Error      → "timeout"
//   - selain itu                                       → "error"
func Klasifikasi(err error) string {
	// TODO: implementasikan
	return ""
}

// ===== Soal 3 =====

// ErrBudgetHabis dikembalikan BudgetHop bila sisa waktu tidak cukup.
var ErrBudgetHabis = errors.New("deadlinelab: budget waktu habis")

// BudgetHop menyiapkan context untuk memanggil service berikutnya (satu "hop"),
// dengan menyisakan waktu cadangan bagi pemanggil untuk memproses hasilnya.
//
//   - ctx punya deadline D: kembalikan turunan dengan deadline D - cadangan.
//   - Sisa waktu (D - sekarang) <= cadangan: kembalikan (nil, nil, ErrBudgetHabis)
//     tanpa membuat context apa pun.
//   - ctx tanpa deadline: kembalikan turunan yang bisa dibatalkan, tanpa deadline.
func BudgetHop(ctx context.Context, cadangan time.Duration) (context.Context, context.CancelFunc, error) {
	// TODO: implementasikan
	return nil, nil, nil
}

// ===== Soal 4 =====

// ErrStatus dibungkus oleh Ambil ketika server membalas dengan status selain 2xx.
var ErrStatus = errors.New("deadlinelab: status tidak OK")

// Ambil melakukan GET ke url memakai client, dengan batas waktu batas untuk
// SELURUH proses: koneksi, header, dan membaca body sampai habis.
//
//   - Sukses (2xx): kembalikan seluruh body.
//   - Status selain 2xx: kembalikan error yang membungkus ErrStatus.
//   - Timeout: error yang dikembalikan harus errors.Is(err, context.DeadlineExceeded).
//   - Batas waktu ctx induk yang lebih pendek tetap berlaku.
//   - Body response harus selalu ditutup.
func Ambil(ctx context.Context, client *http.Client, url string, batas time.Duration) ([]byte, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 5 =====

// Cancellable menjalankan fn (yang TIDAK menerima context dan bisa memblokir lama)
// sehingga pemanggil bisa berhenti menunggu saat ctx selesai.
//
//   - fn selesai lebih dulu: kembalikan hasilnya.
//   - ctx selesai lebih dulu: segera kembalikan (zero value, ctx.Err()).
//   - Goroutine yang menjalankan fn TIDAK BOLEH bocor: setelah fn akhirnya selesai,
//     goroutine itu harus bisa keluar walaupun tidak ada lagi yang menunggu hasilnya.
func Cancellable[T any](ctx context.Context, fn func() (T, error)) (T, error) {
	// TODO: implementasikan
	var zero T
	return zero, nil
}

// ===== Soal 6 =====

// BacaDenganContext memanggil conn.Read(buf), tetapi bisa dibatalkan lewat ctx.
// Gunakan context.AfterFunc untuk memasang read deadline saat ctx selesai.
//
//   - Read selesai normal: kembalikan hasil Read apa adanya.
//   - ctx selesai saat Read masih menunggu: kembalikan (n, ctx.Err()).
//   - Setelah return, conn harus bisa dipakai membaca lagi (read deadline
//     dikembalikan ke nol), dan callback AfterFunc tidak boleh masih tertunda.
func BacaDenganContext(ctx context.Context, conn net.Conn, buf []byte) (int, error) {
	// TODO: implementasikan
	return 0, nil
}

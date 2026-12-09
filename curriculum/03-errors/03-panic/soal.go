// Package paniclab berisi latihan untuk topik "panic, recover & Batas Aplikasi".
//
// PanicError, Tx, dan Selesai ada di pendukung.go.
package paniclab

import (
	"log/slog"
	"net/http"
)

// AmanBagi mengembalikan a / b. Jika pembagian memicu panic (b == 0), JANGAN cek b == 0
// sebelumnya: biarkan runtime panic, lalu recover di fungsi deferred dan isi err dengan
// pesan "pembagian gagal: <nilai panic>", yaitu
// "pembagian gagal: runtime error: integer divide by zero". hasil bernilai 0.
func AmanBagi(a, b int) (hasil int, err error) {
	// TODO: implementasikan
	return 0, nil
}

// MustPort mengubah s menjadi nomor port (1..65535). Ini fungsi gaya "Must" untuk nilai
// yang ditulis programmer (misalnya konstanta di main), jadi jika s tidak valid ia
// PANIC dengan nilai string "port tidak valid: <s>", misalnya "port tidak valid: abc".
func MustPort(s string) int {
	// TODO: implementasikan
	return 0
}

// Coba menjalankan f dan mengubah panic menjadi error.
//
//   - f selesai normal → nil (nil LITERAL).
//   - f panic dengan nilai apa pun (termasuk panic(nil), yang sejak Go 1.21 menjadi
//     *runtime.PanicNilError) → *PanicError dengan Value = nilai panic dan
//     Stack = debug.Stack() yang diambil DI DALAM fungsi deferred (supaya stack trace
//     masih memuat fungsi yang panic).
func Coba(f func()) error {
	// TODO: implementasikan
	return nil
}

// RecoverMiddleware membungkus next dengan jaring pengaman panic.
//
//   - Tanpa panic → perilaku next tidak berubah.
//   - Panic → respons 500 lewat http.Error(w, http.StatusText(500), 500), dan log.Error
//     TEPAT SEKALI dengan atribut:
//     "panic" = fmt.Sprint(nilai panic), "path" = r.URL.Path,
//     "stack" = string(debug.Stack()) (tidak boleh kosong).
//   - Panic dengan nilai http.ErrAbortHandler → JANGAN ditangani: panic ulang dengan nilai
//     yang sama (biarkan net/http memutus koneksi), tanpa log dan tanpa menulis respons.
func RecoverMiddleware(next http.Handler, log *slog.Logger) http.Handler {
	// TODO: implementasikan
	return nil
}

// DenganTransaksi menjalankan fn di dalam transaksi.
//
//   - begin gagal → kembalikan error yang membungkus error begin dengan pesan
//     "begin: <pesan>". fn tidak dipanggil.
//   - fn mengembalikan nil → Commit, kembalikan error dari Commit (nil jika sukses).
//     Rollback tidak dipanggil.
//   - fn mengembalikan err → Rollback, kembalikan errors.Join(err, errRollback).
//     Commit tidak dipanggil.
//   - fn panic → Rollback (tepat sekali), lalu panic ULANG dengan nilai yang SAMA.
//     Commit tidak dipanggil.
func DenganTransaksi(begin func() (Tx, error), fn func(Tx) error) (err error) {
	// TODO: implementasikan
	return nil
}

// JalankanSemua menjalankan setiap task di goroutine-nya sendiri (bersamaan), menunggu
// semuanya selesai, lalu mengembalikan errors.Join dari error setiap task SESUAI URUTAN
// INDEX task (bukan urutan selesai).
//
//   - Task yang panic TIDAK BOLEH mematikan proses: ubah menjadi *PanicError (Value dan
//     Stack terisi) di posisi task tersebut.
//   - Semua task sukses (atau tidak ada task) → nil.
func JalankanSemua(tasks ...func() error) error {
	// TODO: implementasikan
	return nil
}

// CaraSelesai menjalankan f dan melaporkan bagaimana f berakhir:
//
//   - return biasa       → (SelesaiNormal, nil)
//   - panic(v)           → (SelesaiPanik, v)  (panic(nil) → v bertipe *runtime.PanicNilError)
//   - runtime.Goexit()   → (SelesaiGoexit, nil)
//
// CaraSelesai sendiri harus kembali secara normal di ketiga kasus. Petunjuk: Goexit
// menghentikan goroutine tempat ia dipanggil, jadi jalankan f di goroutine terpisah.
func CaraSelesai(f func()) (Selesai, any) {
	// TODO: implementasikan
	return 0, nil
}

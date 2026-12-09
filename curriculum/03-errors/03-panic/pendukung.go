package paniclab

import "fmt"

// File ini berisi tipe pendukung untuk latihan. Kamu TIDAK perlu mengubahnya.

// PanicError membawa nilai panic yang sudah di-recover beserta stack trace-nya.
// Dipakai di Soal 1 dan Soal 4.
type PanicError struct {
	Value any    // nilai yang di-recover
	Stack []byte // hasil debug.Stack() yang diambil DI DALAM fungsi deferred
}

func (e *PanicError) Error() string { return fmt.Sprintf("panic: %v", e.Value) }

// Unwrap mengembalikan Value jika Value adalah error, sehingga errors.Is/As tetap bekerja.
func (e *PanicError) Unwrap() error {
	if err, ok := e.Value.(error); ok {
		return err
	}
	return nil
}

// Tx adalah transaksi database yang disederhanakan (Soal 3).
type Tx interface {
	Commit() error
	Rollback() error
}

// Selesai menjelaskan bagaimana sebuah fungsi berakhir (Soal 5).
type Selesai int

const (
	SelesaiNormal Selesai = iota + 1 // return biasa
	SelesaiPanik                     // panic (termasuk panic(nil))
	SelesaiGoexit                    // runtime.Goexit (misalnya t.FailNow)
)

func (s Selesai) String() string {
	switch s {
	case SelesaiNormal:
		return "Normal"
	case SelesaiPanik:
		return "Panik"
	case SelesaiGoexit:
		return "Goexit"
	}
	return fmt.Sprintf("Selesai(%d)", int(s))
}

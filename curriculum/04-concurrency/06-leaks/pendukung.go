package leaklab

import (
	"errors"
	"sync"
)

// File ini adalah pendukung soal. Kamu TIDAK perlu mengubahnya.

// ErrSaldoKurang dikembalikan Transfer jika saldo akun pengirim tidak cukup.
var ErrSaldoKurang = errors.New("saldo kurang")

// ErrTransferTidakValid dikembalikan Transfer untuk jumlah <= 0 atau akun yang sama.
var ErrTransferTidakValid = errors.New("transfer tidak valid")

// Akun adalah rekening sederhana. Setiap akun punya ID unik dan mutex sendiri.
type Akun struct {
	ID    int
	mu    sync.Mutex
	saldo int
}

// NewAkun membuat akun dengan saldo awal.
func NewAkun(id, saldo int) *Akun { return &Akun{ID: id, saldo: saldo} }

// Saldo membaca saldo dengan aman.
func (a *Akun) Saldo() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.saldo
}

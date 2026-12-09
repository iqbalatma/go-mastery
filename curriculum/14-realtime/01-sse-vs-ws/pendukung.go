package sselab

import (
	"strconv"
	"sync"
)

// File ini adalah fixture untuk soal. Kamu TIDAK perlu mengubahnya.

// EventLog adalah "sumber event" sederhana yang dipakai Soal 2 dan Soal 3:
// daftar event yang hanya bertambah, dengan ID berurutan "1", "2", "3", ...
// Aman dipakai dari banyak goroutine.
type EventLog struct {
	mu     sync.Mutex
	events []Event
	notify chan struct{} // ditutup (lalu diganti baru) setiap kali ada Append
}

// Append menambahkan event baru berisi data dan membangunkan semua yang
// sedang menunggu lewat channel dari Since. Mengembalikan event yang dibuat.
func (l *EventLog) Append(data string) Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := Event{ID: strconv.Itoa(len(l.events) + 1), Data: data}
	l.events = append(l.events, e)
	if l.notify != nil {
		close(l.notify)
		l.notify = nil
	}
	return e
}

// Since mengembalikan salinan semua event dengan ID > after, plus sebuah
// channel yang akan DITUTUP saat event berikutnya di-Append.
//
// Pola pemakaian: ambil event, kirim, lalu tunggu channel-nya (atau
// ctx.Done()) sebelum memanggil Since lagi. Karena channel diambil di dalam
// lock yang sama dengan snapshot event, tidak ada event yang terlewat di antara
// "baca" dan "mulai menunggu".
func (l *EventLog) Since(after int) ([]Event, <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if after < 0 {
		after = 0
	}
	var out []Event
	if after < len(l.events) {
		out = append(out, l.events[after:]...)
	}
	if l.notify == nil {
		l.notify = make(chan struct{})
	}
	return out, l.notify
}

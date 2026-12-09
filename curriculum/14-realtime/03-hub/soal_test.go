package hublab

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// dalam menjalankan f dan gagal bila f tidak selesai dalam d
// (misalnya method hub yang menunggu selamanya).
func dalam(t *testing.T, d time.Duration, apa string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("timeout: %s tidak selesai dalam %v (deadlock?)", apa, d)
	}
}

// ambil membaca satu nilai dari ch dengan timeout. ok=false jika ch ditutup.
func ambil(t *testing.T, ch <-chan []byte) (string, bool) {
	t.Helper()
	select {
	case m, ok := <-ch:
		return string(m), ok
	case <-time.After(2 * time.Second):
		t.Fatal("timeout menunggu pesan di channel Send")
	}
	return "", false
}

// isi mengembalikan semua pesan yang sedang mengantre di ch, tanpa menunggu,
// plus apakah ch sudah ditutup.
func isi(ch <-chan []byte) (msgs []string, closed bool) {
	for {
		select {
		case m, ok := <-ch:
			if !ok {
				return msgs, true
			}
			msgs = append(msgs, string(m))
		default:
			return msgs, false
		}
	}
}

func TestPemanasan01TrySend(t *testing.T) {
	ch := make(chan []byte, 2)
	got := []bool{TrySend(ch, []byte("a")), TrySend(ch, []byte("b")), TrySend(ch, []byte("c"))}
	if !reflect.DeepEqual(got, []bool{true, true, false}) {
		t.Fatalf("hasil TrySend = %v, mau [true true false]", got)
	}
	if msgs, _ := isi(ch); !reflect.DeepEqual(msgs, []string{"a", "b"}) {
		t.Fatalf("isi channel = %v, mau [a b]", msgs)
	}
	dalam(t, time.Second, "TrySend ke channel unbuffered tanpa penerima", func() {
		if TrySend(make(chan []byte), []byte("x")) {
			t.Error("channel unbuffered tanpa penerima: harus false")
		}
	})
}

func TestPemanasan02BroadcastAll(t *testing.T) {
	clients := map[string]chan []byte{
		"citra": make(chan []byte, 1),
		"andi":  make(chan []byte, 1),
		"budi":  make(chan []byte, 0), // tidak pernah bisa menerima
		"dewi":  make(chan []byte, 3),
	}
	var got1 []string
	dalam(t, time.Second, "BroadcastAll", func() { got1 = BroadcastAll(clients, []byte("1")) })
	if !reflect.DeepEqual(got1, []string{"budi"}) {
		t.Fatalf("broadcast pertama: terbuang %v, mau [budi]", got1)
	}
	for i := 0; i < 20; i++ { // urutan iterasi map acak; hasil harus tetap terurut
		got := BroadcastAll(clients, []byte("2"))
		want := []string{"andi", "budi", "citra"}
		if i >= 2 { // antrean dewi (kapasitas 3) penuh mulai percobaan ke-3
			want = append(want, "dewi")
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("percobaan %d: terbuang %v, mau %v", i, got, want)
		}
	}
	if msgs, _ := isi(clients["dewi"]); !reflect.DeepEqual(msgs, []string{"1", "2", "2"}) {
		t.Fatalf("dewi menerima %v, mau [1 2 2]", msgs)
	}
	if got := BroadcastAll(map[string]chan []byte{"x": make(chan []byte, 1)}, nil); len(got) != 0 {
		t.Fatalf("tidak ada yang terbuang: got %v", got)
	}
}

func jalankanHub(t *testing.T, p Policy) (*Hub, context.CancelFunc, <-chan struct{}) {
	t.Helper()
	h := NewHub(p)
	if h == nil {
		t.Fatal("NewHub mengembalikan nil")
	}
	ctx, cancel := context.WithCancel(context.Background())
	selesai := make(chan struct{})
	go func() { h.Run(ctx); close(selesai) }()
	t.Cleanup(cancel)
	return h, cancel, selesai
}

func TestSoal01Hub(t *testing.T) {
	h, _, _ := jalankanHub(t, DropMessage)
	a, b := NewClient("a", 2), NewClient("b", 2)
	dalam(t, 2*time.Second, "Register", func() { h.Register(a); h.Register(b) })
	if n := h.Count(); n != 2 {
		t.Fatalf("Count = %d, mau 2", n)
	}

	var n int
	dalam(t, 2*time.Second, "Broadcast", func() { n = h.Broadcast([]byte("1")) })
	if n != 2 {
		t.Fatalf("Broadcast = %d, mau 2", n)
	}
	for _, c := range []*Client{a, b} {
		if m, ok := ambil(t, c.Send); !ok || m != "1" {
			t.Fatalf("%s menerima (%q, %v), mau 1", c.ID, m, ok)
		}
	}

	t.Run("antrean penuh: pesan dibuang, client tetap", func(t *testing.T) {
		h.Broadcast([]byte("2"))
		h.Broadcast([]byte("3"))
		var n int
		dalam(t, 2*time.Second, "Broadcast ke client yang antreannya penuh", func() { n = h.Broadcast([]byte("4")) })
		if n != 0 {
			t.Fatalf("Broadcast saat semua penuh = %d, mau 0", n)
		}
		if c := h.Count(); c != 2 {
			t.Fatalf("Count = %d, mau 2 (DropMessage tidak mengeluarkan client)", c)
		}
		for _, c := range []*Client{a, b} {
			if msgs, closed := isi(c.Send); !reflect.DeepEqual(msgs, []string{"2", "3"}) || closed {
				t.Fatalf("%s: antrean %v closed=%v, mau [2 3] dan belum ditutup", c.ID, msgs, closed)
			}
		}
	})

	t.Run("Unregister menutup Send, idempoten", func(t *testing.T) {
		dalam(t, 2*time.Second, "Unregister", func() {
			h.Unregister(a)
			h.Unregister(a)                     // kedua kali: tidak boleh panic (close dua kali)
			h.Unregister(NewClient("asing", 1)) // tidak terdaftar: no-op
		})
		if _, ok := ambil(t, a.Send); ok {
			t.Fatal("Send milik client yang di-Unregister harus ditutup")
		}
		if c := h.Count(); c != 1 {
			t.Fatalf("Count = %d, mau 1", c)
		}
		if n := h.Broadcast([]byte("5")); n != 1 {
			t.Fatalf("Broadcast = %d, mau 1", n)
		}
		if m, _ := ambil(t, b.Send); m != "5" {
			t.Fatalf("b menerima %q, mau 5", m)
		}
	})

	t.Run("aman dipakai banyak goroutine", func(t *testing.T) {
		h, _, _ := jalankanHub(t, DropMessage)
		var wg sync.WaitGroup
		clients := make([]*Client, 50)
		for i := range clients {
			clients[i] = NewClient(fmt.Sprint(i), 100)
			wg.Add(1)
			go func(c *Client) {
				defer wg.Done()
				h.Register(c)
				h.Broadcast([]byte("x"))
				_ = h.Count()
			}(clients[i])
		}
		dalam(t, 5*time.Second, "50 goroutine Register+Broadcast", wg.Wait)
		if n := h.Count(); n != 50 {
			t.Fatalf("Count = %d, mau 50", n)
		}
		for _, c := range clients[:25] {
			wg.Add(1)
			go func(c *Client) { defer wg.Done(); h.Unregister(c) }(c)
		}
		dalam(t, 5*time.Second, "25 goroutine Unregister", wg.Wait)
		if n := h.Count(); n != 25 {
			t.Fatalf("Count = %d, mau 25", n)
		}
	})
}

func TestSoal02DropClient(t *testing.T) {
	h, _, _ := jalankanHub(t, DropClient)
	lambat, cepat := NewClient("lambat", 1), NewClient("cepat", 10)
	dalam(t, 2*time.Second, "Register", func() { h.Register(lambat); h.Register(cepat) })

	if n := h.Broadcast([]byte("1")); n != 2 {
		t.Fatalf("Broadcast pertama = %d, mau 2", n)
	}
	var n int
	dalam(t, 2*time.Second, "Broadcast", func() { n = h.Broadcast([]byte("2")) })
	if n != 1 {
		t.Fatalf("Broadcast kedua = %d, mau 1 (client lambat dikeluarkan)", n)
	}
	if c := h.Count(); c != 1 {
		t.Fatalf("Count = %d, mau 1", c)
	}
	msgs, closed := isi(lambat.Send)
	if !reflect.DeepEqual(msgs, []string{"1"}) || !closed {
		t.Fatalf("client lambat: antrean %v closed=%v, mau [1] lalu ditutup", msgs, closed)
	}
	if msgs, _ := isi(cepat.Send); !reflect.DeepEqual(msgs, []string{"1", "2"}) {
		t.Fatalf("client cepat menerima %v, mau [1 2]", msgs)
	}
	dalam(t, 2*time.Second, "Unregister client yang sudah dikeluarkan", func() {
		h.Unregister(lambat) // sudah dikeluarkan hub: tidak boleh close dua kali
	})
	if n := h.Broadcast([]byte("3")); n != 1 {
		t.Fatalf("Broadcast ketiga = %d, mau 1", n)
	}
}

func TestSoal03Shutdown(t *testing.T) {
	h, cancel, selesai := jalankanHub(t, DropMessage)
	a, b := NewClient("a", 4), NewClient("b", 4)
	dalam(t, 2*time.Second, "Register", func() { h.Register(a); h.Register(b) })
	h.Broadcast([]byte("terakhir"))

	cancel()
	select {
	case <-selesai:
	case <-time.After(2 * time.Second):
		t.Fatal("Run tidak berhenti setelah ctx dibatalkan")
	}
	for _, c := range []*Client{a, b} {
		msgs, closed := isi(c.Send)
		if !reflect.DeepEqual(msgs, []string{"terakhir"}) || !closed {
			t.Fatalf("%s: antrean %v closed=%v, mau [terakhir] lalu ditutup", c.ID, msgs, closed)
		}
	}

	telat := NewClient("telat", 1)
	dalam(t, time.Second, "method setelah hub berhenti", func() {
		h.Register(telat)
		if n := h.Broadcast([]byte("x")); n != 0 {
			t.Errorf("Broadcast setelah berhenti = %d, mau 0", n)
		}
		if n := h.Count(); n != 0 {
			t.Errorf("Count setelah berhenti = %d, mau 0", n)
		}
		h.Unregister(a)
		h.Unregister(telat)
	})
	if _, closed := isi(telat.Send); !closed {
		t.Fatal("Register setelah hub berhenti harus langsung menutup Send")
	}
}

func TestSoal04Rooms(t *testing.T) {
	var r Rooms // zero value harus bisa dipakai
	a, b := NewClient("a", 4), NewClient("b", 1)

	r.Join("go", a)
	r.Join("go", b)
	r.Join("go", a) // idempoten
	r.Join("rust", a)
	if r.Members("go") != 2 || r.Members("rust") != 1 || r.RoomCount() != 2 {
		t.Fatalf("Members(go)=%d Members(rust)=%d RoomCount=%d, mau 2 1 2", r.Members("go"), r.Members("rust"), r.RoomCount())
	}
	if n := r.Publish("go", []byte("halo")); n != 2 {
		t.Fatalf("Publish(go) = %d, mau 2", n)
	}
	var n int
	dalam(t, time.Second, "Publish ke anggota yang antreannya penuh", func() { n = r.Publish("go", []byte("lagi")) })
	if n != 1 {
		t.Fatalf("Publish kedua = %d, mau 1 (b penuh, pesannya dibuang)", n)
	}
	if n := r.Publish("tidak-ada", []byte("x")); n != 0 {
		t.Fatalf("Publish ke room kosong = %d, mau 0", n)
	}
	if msgs, _ := isi(a.Send); !reflect.DeepEqual(msgs, []string{"halo", "lagi"}) {
		t.Fatalf("a menerima %v, mau [halo lagi]", msgs)
	}
	if msgs, closed := isi(b.Send); !reflect.DeepEqual(msgs, []string{"halo"}) || closed {
		t.Fatalf("b: %v closed=%v, mau [halo] dan TIDAK ditutup", msgs, closed)
	}

	r.Leave("go", b)
	r.Leave("go", b) // idempoten
	if r.Members("go") != 1 {
		t.Fatalf("Members(go) = %d, mau 1", r.Members("go"))
	}
	r.Leave("rust", a)
	if r.RoomCount() != 1 {
		t.Fatalf("RoomCount = %d, mau 1 (room kosong harus dihapus)", r.RoomCount())
	}
	r.Join("rust", a)
	r.LeaveAll(a)
	if r.RoomCount() != 0 || r.Members("go") != 0 {
		t.Fatalf("setelah LeaveAll: RoomCount=%d Members(go)=%d, mau 0 0", r.RoomCount(), r.Members("go"))
	}
	if _, closed := isi(a.Send); closed {
		t.Fatal("Rooms tidak boleh menutup Send")
	}

	t.Run("aman untuk banyak goroutine", func(t *testing.T) {
		var r Rooms
		var wg sync.WaitGroup
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				c := NewClient(fmt.Sprint(i), 100)
				room := fmt.Sprint("room", i%5)
				r.Join(room, c)
				r.Publish(room, []byte("x"))
				_ = r.Members(room)
				if i%2 == 0 {
					r.LeaveAll(c)
				}
			}(i)
		}
		dalam(t, 5*time.Second, "50 goroutine", wg.Wait)
		total := 0
		for i := 0; i < 5; i++ {
			total += r.Members(fmt.Sprint("room", i))
		}
		if total != 25 {
			t.Fatalf("total anggota = %d, mau 25", total)
		}
	})
}

func TestSoal05WritePump(t *testing.T) {
	jalankan := func(t *testing.T, ctx context.Context, send <-chan []byte, write func(context.Context, []byte) error, timeout time.Duration) error {
		t.Helper()
		errc := make(chan error, 1)
		go func() { errc <- WritePump(ctx, send, write, timeout) }()
		select {
		case err := <-errc:
			return err
		case <-time.After(3 * time.Second):
			t.Fatal("timeout: WritePump tidak kembali")
		}
		return nil
	}

	t.Run("tulis berurutan sampai send ditutup", func(t *testing.T) {
		send := make(chan []byte, 3)
		send <- []byte("a")
		send <- []byte("b")
		send <- []byte("c")
		close(send)
		var got []string
		var adaDeadline bool
		err := jalankan(t, context.Background(), send, func(ctx context.Context, b []byte) error {
			_, adaDeadline = ctx.Deadline()
			got = append(got, string(b))
			return nil
		}, time.Second)
		if err != nil {
			t.Fatalf("WritePump = %v, mau nil saat send ditutup", err)
		}
		if !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
			t.Fatalf("ditulis %v, mau [a b c]", got)
		}
		if !adaDeadline {
			t.Fatal("ctx untuk write harus punya deadline (timeout)")
		}
	})

	t.Run("error write menghentikan pump", func(t *testing.T) {
		send := make(chan []byte, 3)
		send <- []byte("a")
		send <- []byte("b")
		send <- []byte("c")
		boom := errors.New("koneksi putus")
		calls := 0
		err := jalankan(t, context.Background(), send, func(ctx context.Context, b []byte) error {
			calls++
			if string(b) == "b" {
				return boom
			}
			return nil
		}, time.Second)
		if !errors.Is(err, boom) || calls != 2 {
			t.Fatalf("err=%v calls=%d, mau boom dan 2 kali write", err, calls)
		}
	})

	t.Run("ctx dibatalkan saat menunggu", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		go func() { time.Sleep(30 * time.Millisecond); cancel() }()
		err := jalankan(t, ctx, make(chan []byte), func(context.Context, []byte) error { return nil }, time.Second)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("WritePump = %v, mau context.Canceled", err)
		}
	})

	t.Run("write yang macet kena timeout", func(t *testing.T) {
		send := make(chan []byte, 1)
		send <- []byte("a")
		start := time.Now()
		err := jalankan(t, context.Background(), send, func(ctx context.Context, b []byte) error {
			<-ctx.Done() // client lambat: write baru selesai saat ctx habis
			return ctx.Err()
		}, 50*time.Millisecond)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("WritePump = %v, mau DeadlineExceeded", err)
		}
		if el := time.Since(start); el < 40*time.Millisecond {
			t.Fatalf("kembali setelah %v, sebelum timeout", el)
		}
	})
}

// tutup menutup server tanpa membuat test hang bila handler tidak pernah selesai.
func tutup(srv *httptest.Server) {
	srv.CloseClientConnections()
	ch := make(chan struct{})
	go func() { srv.Close(); close(ch) }()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
	}
}

func TestSoal06ServeWS(t *testing.T) {
	h, cancelHub, _ := jalankanHub(t, DropClient)
	hd := ServeWS(h)
	if hd == nil {
		t.Fatal("ServeWS mengembalikan nil")
	}
	srv := httptest.NewServer(hd)
	defer tutup(srv)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	tungguCount := func(want int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for h.Count() != want {
			if time.Now().After(deadline) {
				t.Fatalf("Count = %d, mau %d", h.Count(), want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	baca := func(c *websocket.Conn, want string) {
		t.Helper()
		rctx, rcancel := context.WithTimeout(ctx, 2*time.Second)
		defer rcancel()
		_, got, err := c.Read(rctx)
		if err != nil || string(got) != want {
			t.Fatalf("Read = (%q, %v), mau %q", got, err, want)
		}
	}

	conns := make([]*websocket.Conn, 3)
	for i := range conns {
		c, _, err := websocket.Dial(ctx, srv.URL, nil)
		if err != nil {
			t.Fatalf("Dial %d: %v", i, err)
		}
		defer c.CloseNow()
		conns[i] = c
	}
	tungguCount(3)

	conns[0].Write(ctx, websocket.MessageText, []byte("halo"))
	for _, c := range conns {
		baca(c, "halo") // termasuk pengirimnya sendiri
	}

	conns[2].CloseNow()
	tungguCount(2) // client yang putus harus di-Unregister

	conns[1].Write(ctx, websocket.MessageText, []byte("lagi"))
	baca(conns[0], "lagi")
	baca(conns[1], "lagi")

	cancelHub() // shutdown: hub menutup semua Send → koneksi ditutup 1001
	for i, c := range conns[:2] {
		rctx, rcancel := context.WithTimeout(ctx, 3*time.Second)
		_, _, err := c.Read(rctx)
		rcancel()
		if websocket.CloseStatus(err) != websocket.StatusGoingAway {
			t.Fatalf("client %d: Read err = %v, mau close 1001 (GoingAway)", i, err)
		}
	}
}

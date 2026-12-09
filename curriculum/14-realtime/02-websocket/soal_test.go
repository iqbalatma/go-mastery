package wslab

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// tutup menutup server tanpa membuat test hang bila handler buatanmu
// tidak pernah selesai.
func tutup(srv *httptest.Server) {
	srv.CloseClientConnections()
	ch := make(chan struct{})
	go func() { srv.Close(); close(ch) }()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
	}
}

func ctxTimeout(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

func TestPemanasan01ComputeAccept(t *testing.T) {
	cases := []struct{ key, want string }{
		{"dGhlIHNhbXBsZSBub25jZQ==", "s3pPLMBiTxaQ9kYGzzhZRbK+xOo="}, // contoh RFC 6455
		{"x3JJHMbDL1EzLkh9GBhXDw==", "HSmrc0sMlYUkAGmm5OPpG2HaGWk="},
	}
	for _, c := range cases {
		if got := ComputeAccept(c.key); got != c.want {
			t.Errorf("ComputeAccept(%q) = %q, mau %q", c.key, got, c.want)
		}
	}
}

func TestPemanasan02UpperEcho(t *testing.T) {
	selesai := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		UpperEcho(w, r)
		selesai <- struct{}{}
	}))
	defer tutup(srv)
	ctx := ctxTimeout(t, 3*time.Second)

	c, _, err := websocket.Dial(ctx, srv.URL, nil)
	if err != nil {
		t.Fatalf("Dial gagal (handshake belum diterima?): %v", err)
	}
	defer c.CloseNow()

	for _, m := range []string{"halo", "Apa Kabar 123"} {
		if err := c.Write(ctx, websocket.MessageText, []byte(m)); err != nil {
			t.Fatalf("Write: %v", err)
		}
		typ, got, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if typ != websocket.MessageText || string(got) != strings.ToUpper(m) {
			t.Fatalf("balasan untuk %q = (%v, %q), mau (MessageText, %q)", m, typ, got, strings.ToUpper(m))
		}
	}
	bin := []byte{0x00, 'a', 0xff}
	c.Write(ctx, websocket.MessageBinary, bin)
	typ, got, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || !bytes.Equal(got, bin) {
		t.Fatalf("pesan biner: (%v, %v, %v), mau dikembalikan apa adanya sebagai biner", typ, got, err)
	}

	c.Close(websocket.StatusNormalClosure, "")
	select {
	case <-selesai:
	case <-time.After(2 * time.Second):
		t.Fatal("handler tidak return setelah client menutup koneksi")
	}
}

func handshakeReq(method string, h map[string]string) *http.Request {
	r := httptest.NewRequest(method, "/ws", nil)
	base := map[string]string{
		"Upgrade":               "websocket",
		"Connection":            "Upgrade",
		"Sec-WebSocket-Version": "13",
		"Sec-WebSocket-Key":     "dGhlIHNhbXBsZSBub25jZQ==",
	}
	for k, v := range h {
		base[k] = v
	}
	for k, v := range base {
		if v != "" {
			r.Header.Set(k, v)
		}
	}
	return r
}

func TestSoal01ValidateHandshake(t *testing.T) {
	key15 := base64.StdEncoding.EncodeToString(make([]byte, 15))
	cases := []struct {
		name    string
		method  string
		h       map[string]string
		wantErr error
	}{
		{"valid", "GET", nil, nil},
		{"token case-insensitive & daftar", "GET", map[string]string{"Upgrade": "WebSocket", "Connection": "keep-alive, Upgrade"}, nil},
		{"POST", "POST", nil, ErrMethod},
		{"tanpa Upgrade", "GET", map[string]string{"Upgrade": ""}, ErrNotUpgrade},
		{"Upgrade lain", "GET", map[string]string{"Upgrade": "h2c"}, ErrNotUpgrade},
		{"Connection tanpa upgrade", "GET", map[string]string{"Connection": "keep-alive"}, ErrNotUpgrade},
		{"Connection: upgraded (bukan token upgrade)", "GET", map[string]string{"Connection": "upgraded"}, ErrNotUpgrade},
		{"versi 8", "GET", map[string]string{"Sec-WebSocket-Version": "8"}, ErrVersion},
		{"tanpa versi", "GET", map[string]string{"Sec-WebSocket-Version": ""}, ErrVersion},
		{"tanpa key", "GET", map[string]string{"Sec-WebSocket-Key": ""}, ErrKey},
		{"key bukan base64", "GET", map[string]string{"Sec-WebSocket-Key": "bukan base64!"}, ErrKey},
		{"key 15 byte", "GET", map[string]string{"Sec-WebSocket-Key": key15}, ErrKey},
		{"urutan cek: method dulu", "POST", map[string]string{"Sec-WebSocket-Version": "8"}, ErrMethod},
		{"urutan cek: upgrade sebelum versi", "GET", map[string]string{"Upgrade": "", "Sec-WebSocket-Version": "8"}, ErrNotUpgrade},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			acc, err := ValidateHandshake(handshakeReq(c.method, c.h))
			if c.wantErr == nil {
				if err != nil || acc != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
					t.Fatalf("got (%q, %v), mau (s3pPLMBiTxaQ9kYGzzhZRbK+xOo=, nil)", acc, err)
				}
				return
			}
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("err = %v, mau %v", err, c.wantErr)
			}
		})
	}

	t.Run("handshake manual diterima client sungguhan", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			acc, err := ValidateHandshake(r)
			if err != nil || acc == "" {
				http.Error(w, fmt.Sprint(err), http.StatusBadRequest)
				return
			}
			conn, brw, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			defer conn.Close()
			fmt.Fprintf(brw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", acc)
			msg := "halo dari server"
			brw.Write([]byte{0x81, byte(len(msg))}) // FIN + text, tanpa mask
			brw.WriteString(msg)
			brw.Flush()
			time.Sleep(200 * time.Millisecond)
		}))
		defer tutup(srv)
		ctx := ctxTimeout(t, 3*time.Second)
		c, _, err := websocket.Dial(ctx, srv.URL, nil)
		if err != nil {
			t.Fatalf("Dial gagal: %v", err)
		}
		defer c.CloseNow()
		_, got, err := c.Read(ctx)
		if err != nil || string(got) != "halo dari server" {
			t.Fatalf("Read = (%q, %v)", got, err)
		}
	})
}

func h(s string) []byte {
	var out []byte
	for _, f := range strings.Fields(s) {
		var b byte
		fmt.Sscanf(f, "%x", &b)
		out = append(out, b)
	}
	return out
}

var maskRFC = [4]byte{0x37, 0xfa, 0x21, 0x3d}

func TestSoal02EncodeFrame(t *testing.T) {
	cases := []struct {
		name string
		f    Frame
		want []byte
	}{
		{"teks tanpa mask (RFC 5.7)", Frame{Fin: true, Opcode: OpText, Payload: []byte("Hello")}, h("81 05 48 65 6c 6c 6f")},
		{"teks dengan mask (RFC 5.7)", Frame{Fin: true, Opcode: OpText, Masked: true, MaskKey: maskRFC, Payload: []byte("Hello")},
			h("81 85 37 fa 21 3d 7f 9f 4d 51 58")},
		{"fragmen pertama", Frame{Opcode: OpText, Payload: []byte("Hel")}, h("01 03 48 65 6c")},
		{"fragmen terakhir", Frame{Fin: true, Opcode: OpContinuation, Payload: []byte("lo")}, h("80 02 6c 6f")},
		{"ping", Frame{Fin: true, Opcode: OpPing, Payload: []byte("Hello")}, h("89 05 48 65 6c 6c 6f")},
		{"close 1000 + alasan", Frame{Fin: true, Opcode: OpClose, Payload: []byte{0x03, 0xe8, 'b', 'y', 'e'}}, h("88 05 03 e8 62 79 65")},
		{"payload kosong", Frame{Fin: true, Opcode: OpPong}, h("8a 00")},
	}
	for _, c := range cases {
		if got := EncodeFrame(c.f); !bytes.Equal(got, c.want) {
			t.Errorf("%s: got % x, mau % x", c.name, got, c.want)
		}
	}

	t.Run("panjang 7/16/64 bit", func(t *testing.T) {
		for _, n := range []int{125, 126, 65535, 65536} {
			got := EncodeFrame(Frame{Fin: true, Opcode: OpBinary, Payload: make([]byte, n)})
			var head []byte
			switch {
			case n <= 125:
				head = []byte{0x82, byte(n)}
			case n <= 65535:
				head = binary.BigEndian.AppendUint16([]byte{0x82, 126}, uint16(n))
			default:
				head = binary.BigEndian.AppendUint64([]byte{0x82, 127}, uint64(n))
			}
			if len(got) != len(head)+n || !bytes.Equal(got[:len(head)], head) {
				t.Errorf("n=%d: header % x, mau % x (len total %d, mau %d)", n, got[:min(len(got), len(head))], head, len(got), len(head)+n)
			}
		}
	})

	t.Run("tidak mengubah payload pemanggil", func(t *testing.T) {
		p := []byte("Hello")
		EncodeFrame(Frame{Fin: true, Opcode: OpText, Masked: true, MaskKey: maskRFC, Payload: p})
		if string(p) != "Hello" {
			t.Fatalf("payload pemanggil berubah menjadi %q", p)
		}
	})
}

func decodeAman(r io.Reader, max int64) (f Frame, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("PANIC: %v", p)
		}
	}()
	return DecodeFrame(r, max)
}

func TestSoal03DecodeFrame(t *testing.T) {
	t.Run("vektor RFC", func(t *testing.T) {
		f, err := decodeAman(bytes.NewReader(h("81 85 37 fa 21 3d 7f 9f 4d 51 58")), 1024)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if !f.Fin || f.Opcode != OpText || !f.Masked || f.MaskKey != maskRFC || string(f.Payload) != "Hello" {
			t.Fatalf("got %+v", f)
		}
		f, err = decodeAman(bytes.NewReader(h("01 03 48 65 6c")), 1024)
		if err != nil || f.Fin || f.Opcode != OpText || f.Masked || string(f.Payload) != "Hel" {
			t.Fatalf("fragmen: got %+v, %v", f, err)
		}
	})

	t.Run("panjang 16 dan 64 bit", func(t *testing.T) {
		for _, n := range []int{126, 300, 65536} {
			p := bytes.Repeat([]byte{'x'}, n)
			var raw []byte
			if n <= 65535 {
				raw = binary.BigEndian.AppendUint16([]byte{0x82, 126}, uint16(n))
			} else {
				raw = binary.BigEndian.AppendUint64([]byte{0x82, 127}, uint64(n))
			}
			raw = append(raw, p...)
			f, err := decodeAman(bytes.NewReader(raw), 1<<20)
			if err != nil || f.Opcode != OpBinary || !bytes.Equal(f.Payload, p) {
				t.Fatalf("n=%d: len payload %d, err %v", n, len(f.Payload), err)
			}
		}
	})

	t.Run("membaca tepat satu frame", func(t *testing.T) {
		r := bytes.NewReader(h("89 02 61 62 8a 00"))
		f1, err1 := decodeAman(r, 100)
		f2, err2 := decodeAman(r, 100)
		_, err3 := decodeAman(r, 100)
		if err1 != nil || f1.Opcode != OpPing || string(f1.Payload) != "ab" {
			t.Fatalf("frame 1: %+v %v", f1, err1)
		}
		if err2 != nil || f2.Opcode != OpPong || len(f2.Payload) != 0 {
			t.Fatalf("frame 2: %+v %v", f2, err2)
		}
		if !errors.Is(err3, io.EOF) {
			t.Fatalf("setelah habis: err = %v, mau io.EOF", err3)
		}
	})

	t.Run("round trip dengan mask", func(t *testing.T) {
		raw := []byte{0x82, 0x80 | 3, 1, 2, 3, 4, 'a' ^ 1, 'b' ^ 2, 'c' ^ 3}
		f, err := decodeAman(bytes.NewReader(raw), 100)
		if err != nil || string(f.Payload) != "abc" || f.MaskKey != [4]byte{1, 2, 3, 4} {
			t.Fatalf("got %+v %v", f, err)
		}
	})

	big64 := binary.BigEndian.AppendUint64([]byte{0x82, 127}, 1<<62)
	msb := binary.BigEndian.AppendUint64([]byte{0x82, 127}, 1<<63)
	errCases := []struct {
		name string
		raw  []byte
		max  int64
		want error
	}{
		{"kosong", nil, 100, io.EOF},
		{"header terpotong", h("81"), 100, io.ErrUnexpectedEOF},
		{"payload terpotong", h("81 05 48 65 6c"), 100, io.ErrUnexpectedEOF},
		{"mask key terpotong", h("81 85 37 fa"), 100, io.ErrUnexpectedEOF},
		{"RSV1 tanpa ekstensi", h("c1 00"), 100, ErrProtocol},
		{"opcode 0x3", h("83 00"), 100, ErrProtocol},
		{"opcode 0xB", h("8b 00"), 100, ErrProtocol},
		{"control frame tanpa FIN", h("09 00"), 100, ErrProtocol},
		{"control frame > 125 byte", h("89 7e 00 7e"), 1000, ErrProtocol},
		{"panjang 64 bit dengan MSB", msb, 100, ErrProtocol},
		{"lebih dari max", h("82 7e 07 d0"), 1000, ErrTooLarge},
		{"panjang raksasa: cek sebelum alokasi", big64, 1 << 20, ErrTooLarge},
	}
	for _, c := range errCases {
		t.Run(c.name, func(t *testing.T) {
			_, err := decodeAman(bytes.NewReader(c.raw), c.max)
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, mau %v", err, c.want)
			}
		})
	}
}

func TestSoal04Assemble(t *testing.T) {
	txt := func(fin bool, s string) Frame { return Frame{Fin: fin, Opcode: OpText, Payload: []byte(s)} }
	cont := func(fin bool, p string) Frame { return Frame{Fin: fin, Opcode: OpContinuation, Payload: []byte(p)} }
	ping := Frame{Fin: true, Opcode: OpPing, Payload: []byte("p")}

	ok := []struct {
		name   string
		frames []Frame
		want   []Message
	}{
		{"satu frame", []Frame{txt(true, "Hello")}, []Message{{OpText, []byte("Hello")}}},
		{"fragmen diselingi ping", []Frame{txt(false, "Hel"), ping, cont(true, "lo")}, []Message{{OpText, []byte("Hello")}}},
		{"tiga fragmen + pesan biner", []Frame{
			{Opcode: OpBinary, Payload: []byte{1}}, cont(false, "\x02"), cont(true, "\x03"),
			txt(true, "ok"),
		}, []Message{{OpBinary, []byte{1, 2, 3}}, {OpText, []byte("ok")}}},
		{"UTF-8 terbelah di antara fragmen tetap valid", []Frame{
			{Opcode: OpText, Payload: []byte{'c', 'a', 'f', 0xc3}}, {Fin: true, Opcode: OpContinuation, Payload: []byte{0xa9}},
		}, []Message{{OpText, []byte("café")}}},
		{"biner boleh bukan UTF-8", []Frame{{Fin: true, Opcode: OpBinary, Payload: []byte{0xff}}}, []Message{{OpBinary, []byte{0xff}}}},
		{"hanya control frame", []Frame{ping, {Fin: true, Opcode: OpPong}}, nil},
	}
	for _, c := range ok {
		t.Run(c.name, func(t *testing.T) {
			got, err := Assemble(c.frames)
			if err != nil {
				t.Fatalf("error tak terduga: %v", err)
			}
			if len(got) != len(c.want) {
				t.Fatalf("got %d pesan %+v, mau %d", len(got), got, len(c.want))
			}
			for i := range got {
				if got[i].Opcode != c.want[i].Opcode || !bytes.Equal(got[i].Data, c.want[i].Data) {
					t.Fatalf("pesan %d = {%v %q}, mau {%v %q}", i, got[i].Opcode, got[i].Data, c.want[i].Opcode, c.want[i].Data)
				}
			}
		})
	}

	bad := []struct {
		name   string
		frames []Frame
		want   error
	}{
		{"continuation tanpa awal", []Frame{cont(true, "x")}, ErrProtocol},
		{"pesan baru di tengah fragmen", []Frame{txt(false, "a"), txt(true, "b")}, ErrProtocol},
		{"frame habis di tengah pesan", []Frame{txt(false, "a"), cont(false, "b")}, io.ErrUnexpectedEOF},
		{"teks bukan UTF-8", []Frame{{Fin: true, Opcode: OpText, Payload: []byte{0xff, 0xfe}}}, ErrInvalidUTF8},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			got, err := Assemble(c.frames)
			if !errors.Is(err, c.want) || got != nil {
				t.Fatalf("got (%v, %v), mau (nil, %v)", got, err, c.want)
			}
		})
	}
}

func TestSoal05RPCHandler(t *testing.T) {
	hd := RPCHandler([]string{"app.example.com"})
	if hd == nil {
		t.Fatal("RPCHandler mengembalikan nil")
	}
	srv := httptest.NewServer(hd)
	defer tutup(srv)

	dial := func(t *testing.T, origin string) (*websocket.Conn, context.Context) {
		t.Helper()
		ctx := ctxTimeout(t, 3*time.Second)
		var opts *websocket.DialOptions
		if origin != "" {
			opts = &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {origin}}}
		}
		c, _, err := websocket.Dial(ctx, srv.URL, opts)
		if err != nil {
			t.Fatalf("Dial(origin=%q) gagal: %v", origin, err)
		}
		t.Cleanup(func() { c.CloseNow() })
		return c, ctx
	}

	t.Run("sum, max, error, berurutan", func(t *testing.T) {
		c, ctx := dial(t, "")
		reqs := []Request{
			{ID: 1, Method: "sum", Params: []int{1, 2, 3}},
			{ID: 2, Method: "max", Params: []int{4, 9, -2}},
			{ID: 3, Method: "max"},
			{ID: 4, Method: "hapusSemua", Params: []int{1}},
			{ID: 5, Method: "sum"},
		}
		for _, r := range reqs {
			if err := wsjson.Write(ctx, c, r); err != nil {
				t.Fatalf("Write: %v", err)
			}
		}
		want := []Response{{ID: 1, Result: 6}, {ID: 2, Result: 9}, {ID: 3, Error: "x"}, {ID: 4, Error: "x"}, {ID: 5, Result: 0}}
		for _, w := range want {
			var got Response
			if err := wsjson.Read(ctx, c, &got); err != nil {
				t.Fatalf("Read: %v", err)
			}
			if got.ID != w.ID || got.Result != w.Result || (got.Error != "") != (w.Error != "") {
				t.Fatalf("got %+v, mau %+v (Error cukup tidak kosong)", got, w)
			}
		}
	})

	t.Run("origin diizinkan", func(t *testing.T) {
		c, ctx := dial(t, "https://app.example.com")
		wsjson.Write(ctx, c, Request{ID: 9, Method: "sum", Params: []int{2, 2}})
		var got Response
		if err := wsjson.Read(ctx, c, &got); err != nil || got.Result != 4 {
			t.Fatalf("got %+v, %v", got, err)
		}
	})

	t.Run("origin lain ditolak 403 (CSWSH)", func(t *testing.T) {
		ctx := ctxTimeout(t, 3*time.Second)
		c, resp, err := websocket.Dial(ctx, srv.URL, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://evil.example"}}})
		if err == nil {
			c.CloseNow()
			t.Fatal("handshake dari origin asing seharusnya ditolak")
		}
		if resp == nil || resp.StatusCode != http.StatusForbidden {
			t.Fatalf("resp = %v, mau status 403", resp)
		}
	})

	t.Run("pesan > 1024 byte ditutup 1009", func(t *testing.T) {
		c, ctx := dial(t, "")
		besar := Request{ID: 1, Method: "sum", Params: make([]int, 600)} // ~1.2 KB JSON
		wsjson.Write(ctx, c, besar)
		_, _, err := c.Read(ctx)
		if websocket.CloseStatus(err) != websocket.StatusMessageTooBig {
			t.Fatalf("Read err = %v, mau close status 1009 (MessageTooBig)", err)
		}
	})

	t.Run("bukan JSON ditutup 1007", func(t *testing.T) {
		c, ctx := dial(t, "")
		c.Write(ctx, websocket.MessageText, []byte("bukan json"))
		_, _, err := c.Read(ctx)
		if websocket.CloseStatus(err) != websocket.StatusInvalidFramePayloadData {
			t.Fatalf("Read err = %v, mau close status 1007", err)
		}
	})
}

func TestSoal06Heartbeat(t *testing.T) {
	type hasil struct {
		err error
		dur time.Duration
	}
	server := func(hbCtx context.Context, interval, timeout time.Duration, pongs *atomic.Int32) (*httptest.Server, <-chan hasil) {
		out := make(chan hasil, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
				OnPongReceived: func(context.Context, []byte) { pongs.Add(1) },
			})
			if err != nil {
				return
			}
			defer c.CloseNow()
			c.CloseRead(context.Background()) // server tetap membaca → pong bisa diterima
			start := time.Now()
			err = Heartbeat(hbCtx, c, interval, timeout)
			out <- hasil{err, time.Since(start)}
		}))
		return srv, out
	}

	t.Run("peer responsif: ping terus sampai ctx dibatalkan", func(t *testing.T) {
		var pongs atomic.Int32
		hbCtx, cancel := context.WithCancel(context.Background())
		defer cancel()
		srv, out := server(hbCtx, 20*time.Millisecond, time.Second, &pongs)
		defer tutup(srv)

		ctx := ctxTimeout(t, 3*time.Second)
		c, _, err := websocket.Dial(ctx, srv.URL, nil)
		if err != nil {
			t.Fatalf("Dial: %v", err)
		}
		defer c.CloseNow()
		c.CloseRead(context.Background()) // client membaca → otomatis membalas pong

		select {
		case h := <-out:
			t.Fatalf("Heartbeat berhenti terlalu cepat (%v): %v", h.dur, h.err)
		case <-time.After(250 * time.Millisecond):
		}
		cancel()
		select {
		case h := <-out:
			if !errors.Is(h.err, context.Canceled) {
				t.Fatalf("Heartbeat = %v, mau context.Canceled", h.err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Heartbeat tidak berhenti setelah ctx dibatalkan")
		}
		if n := pongs.Load(); n < 3 {
			t.Fatalf("pong diterima %d kali dalam 250ms dengan interval 20ms, mau >= 3", n)
		}
	})

	t.Run("peer tidak menjawab: error setelah timeout", func(t *testing.T) {
		var pongs atomic.Int32
		srv, out := server(context.Background(), 20*time.Millisecond, 100*time.Millisecond, &pongs)
		defer tutup(srv)

		ctx := ctxTimeout(t, 3*time.Second)
		c, _, err := websocket.Dial(ctx, srv.URL, nil)
		if err != nil {
			t.Fatalf("Dial: %v", err)
		}
		defer c.CloseNow()
		// Client sengaja TIDAK membaca, jadi ping tidak pernah dijawab pong.

		select {
		case h := <-out:
			if h.err == nil || errors.Is(h.err, context.Canceled) {
				t.Fatalf("Heartbeat = %v, mau error ping (peer mati)", h.err)
			}
			if h.dur < 100*time.Millisecond {
				t.Fatalf("Heartbeat menyerah setelah %v, sebelum timeout 100ms", h.dur)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Heartbeat tidak mendeteksi peer yang mati")
		}
	})
}

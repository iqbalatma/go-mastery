# Latihan: Hub & Broadcast dengan Backpressure

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/14-realtime/03-hub/`.

**Aturan main:** tipe `Client` dan `NewClient` sudah jadi, jangan diubah. Soal 1–5 diuji **tanpa jaringan**: test berperan sebagai "client palsu" yang membaca langsung dari `Client.Send`. Soal 6 memakai `github.com/coder/websocket` di `httptest`. Semua test dijalankan dengan `-race`, dan setiap operasi yang bisa macet dibungkus timeout, jadi deadlock muncul sebagai test gagal, bukan test yang menggantung.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (kirim tanpa menunggu). Soal 1–6 memakai konsep di bagian 🔬 Pendalaman. Soal 1, 2, dan 3 membangun **satu tipe `Hub` yang sama** secara bertahap, dan Soal 6 memakai `Hub` serta `WritePump` (Soal 5).

---

## Pemanasan 1 — TrySend ⭐

**Test:** `TestPemanasan01TrySend`

Kirim `msg` ke `ch` **tanpa menunggu**: `true` jika terkirim, `false` jika buffer penuh (atau channel unbuffered tanpa penerima yang siap).

```go
ch := make(chan []byte, 2)
TrySend(ch, []byte("a")) // true
TrySend(ch, []byte("b")) // true
TrySend(ch, []byte("c")) // false: penuh, tidak menunggu
```

<details><summary>Petunjuk</summary>

`select` dengan satu `case ch <- msg` dan satu `default`. Lihat "Masalahnya: satu client lambat menahan semua" di bagian Dasar.

</details>

---

## Pemanasan 2 — BroadcastAll ⭐

**Test:** `TestPemanasan02BroadcastAll`

Kirim `msg` ke setiap channel di map `clients` memakai `TrySend`. Kembalikan ID client yang pesannya **terbuang**, **terurut menaik**. Tidak ada yang terbuang → slice kosong (`nil` boleh).

```go
clients := map[string]chan []byte{
	"andi":  make(chan []byte, 1),
	"budi":  make(chan []byte, 0), // tidak pernah bisa menerima
	"citra": make(chan []byte, 1),
}
BroadcastAll(clients, []byte("1")) // [budi]
BroadcastAll(clients, []byte("2")) // [andi budi citra]
```

Test memanggil fungsimu 20 kali. Karena urutan iterasi map acak, hasil yang tidak diurutkan akan gagal.

<details><summary>Petunjuk</summary>

Kumpulkan ID ke slice selama `range clients`, lalu `slices.Sort`.

</details>

---

## Soal 1 — Hub (register, unregister, broadcast) ⭐⭐⭐

**Test:** `TestSoal01Hub`

Lengkapi `Hub`: struct, `NewHub`, `Run`, `Register`, `Unregister`, `Broadcast`, `Count`. Di soal ini cukup kebijakan `DropMessage`.

Spesifikasi:

- `NewHub(policy)` membuat hub. Hub baru bekerja setelah `go h.Run(ctx)`.
- State hub (daftar client) dimiliki satu goroutine (`Run`) **atau** dilindungi mutex. Pilih salah satu, jangan campur.
- Semua method **sinkron**: kembali setelah operasinya diproses. Jadi `h.Register(c); h.Count()` pasti sudah menghitung `c`.
- `Broadcast(msg)` tidak pernah menunggu client. Antrean penuh + `DropMessage` → pesan dibuang untuk client itu saja, client tetap terdaftar. Kembalikan jumlah client yang **menerima**.
- `Unregister(c)` mengeluarkan `c` dan **menutup** `c.Send`. Memanggilnya dua kali, atau untuk client yang tidak terdaftar, tidak boleh panic.
- Aman dipanggil dari 50 goroutine sekaligus (`-race`).

```go
h := NewHub(DropMessage)
go h.Run(ctx)
a := NewClient("a", 2)
h.Register(a)
h.Broadcast([]byte("1")) // 1
h.Broadcast([]byte("2")) // 1
h.Broadcast([]byte("3")) // 0: antrean a penuh (isi: 1, 2), "3" dibuang
h.Unregister(a)          // a.Send ditutup
```

<details><summary>Petunjuk</summary>

Pola paling ringkas: satu channel `ops chan func()` (materi 2.2). `Run` menjalankan setiap fungsi yang masuk, dan helper `do(f)` mengirim fungsi lalu menunggu sinyal selesai. `Broadcast` dan `Count` mengisi variabel hasil dari dalam closure. Untuk `Unregister` idempoten: `if h.clients[c] { delete(...); close(c.Send) }`. Jangan lupa membuat map di `NewHub`.

</details>

---

## Soal 2 — Kebijakan DropClient ⭐⭐

**Test:** `TestSoal02DropClient`

Dengan `NewHub(DropClient)`, client yang antreannya penuh saat `Broadcast` dianggap **terlalu lambat**:

- keluarkan dari hub dan tutup `Send`-nya (pesan yang sudah mengantre tetap bisa dibaca sebelum channel terlihat tertutup);
- client itu tidak dihitung sebagai penerima;
- client lain tetap menerima pesan seperti biasa;
- `Unregister` untuk client yang sudah dikeluarkan hub tidak boleh menutup `Send` dua kali.

```go
h := NewHub(DropClient)
lambat, cepat := NewClient("lambat", 1), NewClient("cepat", 10)
// Register keduanya
h.Broadcast([]byte("1")) // 2
h.Broadcast([]byte("2")) // 1: lambat dikeluarkan, Send-nya ditutup
h.Count()                // 1
```

<details><summary>Petunjuk</summary>

Pakai helper `remove(c)` yang sama dengan `Unregister` (cek keanggotaan, hapus, tutup). Menghapus entry map saat sedang di-`range` itu legal di Go.

</details>

---

## Soal 3 — Shutdown ⭐⭐

**Test:** `TestSoal03Shutdown`

Saat `ctx` milik `Run` dibatalkan:

- `Run` kembali (test menunggu maksimal 2 detik).
- Semua client yang masih terdaftar dikeluarkan dan `Send`-nya ditutup. Pesan yang sudah mengantre tetap bisa dibaca.
- Setelah hub berhenti, **tidak ada method yang boleh menunggu**:
  - `Register(c)` langsung menutup `c.Send` (supaya writer client itu tidak menunggu selamanya).
  - `Broadcast` mengembalikan 0, `Count` mengembalikan 0.
  - `Unregister` tidak melakukan apa-apa (dan tidak panic).

<details><summary>Petunjuk</summary>

Tambahkan channel `done` yang ditutup oleh `Run` (`defer close(h.done)`). Di `do`, `select` antara mengirim ke `ops` dan `<-h.done`; kembalikan `false` bila hub sudah berhenti, supaya `Register` tahu harus menutup `c.Send`. Kalau memakai mutex, simpan flag `closed` di bawah lock yang sama.

</details>

---

## Soal 4 — Rooms ⭐⭐

**Test:** `TestSoal04Rooms`

Lengkapi `Rooms`: pengelompokan client per room/topic, **zero value siap pakai**, aman untuk banyak goroutine.

| Method | Perilaku |
|---|---|
| `Join(room, c)` | masukkan `c` ke room; idempoten |
| `Leave(room, c)` | keluarkan `c`; room yang kosong **dihapus**; idempoten |
| `LeaveAll(c)` | keluarkan `c` dari semua room |
| `Publish(room, msg)` | kirim tanpa menunggu ke semua anggota (pesan dibuang untuk anggota yang penuh); kembalikan jumlah penerima; room tidak ada → 0 |
| `Members(room)` | jumlah anggota |
| `RoomCount()` | jumlah room yang punya anggota |

`Rooms` **tidak pernah menutup** `Send`: ia bukan pemilik client.

<details><summary>Petunjuk</summary>

`mu sync.Mutex` + `rooms map[string]map[*Client]struct{}` dengan lazy init di `Join`. Membaca dan `delete` pada map nil itu aman, jadi `Leave` tidak perlu cek nil. Buat helper `leave` tanpa lock yang dipakai `Leave` dan `LeaveAll`.

</details>

---

## Soal 5 — WritePump ⭐⭐

**Test:** `TestSoal05WritePump`

Satu-satunya writer untuk satu koneksi. Ambil pesan dari `send` satu per satu dan panggil `write` dengan context ber-timeout `timeout` (turunan `ctx`):

| Kejadian | Hasil |
|---|---|
| `send` ditutup | kembalikan `nil` |
| `write` mengembalikan error | kembalikan error itu, jangan menulis lagi |
| `ctx` selesai | kembalikan `ctx.Err()` |
| `write` macet sampai timeout | error dari `write` (membungkus `context.DeadlineExceeded`) dikembalikan |

`write` berupa fungsi supaya test bisa memakai fake tanpa jaringan. Di Soal 6, `write` membungkus `conn.Write`.

<details><summary>Petunjuk</summary>

Loop `select` pada `ctx.Done()` dan `msg, ok := <-send`. Untuk setiap pesan: `wctx, cancel := context.WithTimeout(ctx, timeout)`, panggil `write(wctx, msg)`, lalu `cancel()` (jangan `defer` di dalam loop).

</details>

---

## Soal 6 — ServeWS ⭐⭐⭐

**Test:** `TestSoal06ServeWS`

Hubungkan WebSocket ke hub (materi 3.3):

1. `websocket.Accept(w, r, nil)`; error → return.
2. `c := NewClient(r.RemoteAddr, 16)`, `h.Register(c)`, dan pastikan `h.Unregister(c)` dipanggil saat handler selesai.
3. Jalankan `WritePump` di goroutine sendiri, dengan `write` yang memanggil `conn.Write(ctx, websocket.MessageText, b)` dan timeout 5 detik.
   - `WritePump` kembali `nil` (artinya hub menutup `Send`: shutdown atau client lambat) → `conn.Close(websocket.StatusGoingAway, "...")`.
   - Selain itu → `conn.CloseNow()`.
4. Di goroutine handler: loop `conn.Read`, dan `h.Broadcast(msg)` untuk setiap pesan. `Read` error → selesai.

Test membuka 3 koneksi, menunggu `Count() == 3`, mengirim `"halo"` dari koneksi pertama dan memastikan **ketiganya** (termasuk pengirim) menerimanya. Lalu satu koneksi ditutup (`Count` harus turun ke 2), dan terakhir hub dihentikan: dua client yang tersisa harus menerima close **1001**.

<details><summary>Petunjuk</summary>

Jangan pakai `r.Context()` setelah `Accept`; buat `ctx, cancel := context.WithCancel(context.Background())` dan `defer cancel()`. Urutan `defer` (dieksekusi terbalik): `conn.CloseNow()` paling awal ditulis, lalu `h.Unregister(c)`, lalu `cancel()`. Pikirkan apa yang terjadi di kedua arah penutupan: client yang putus duluan, dan hub yang menutup `Send` duluan.

</details>

---

## Tantangan lanjutan (opsional)

1. Tambahkan kebijakan `LatestOnly`: setiap client hanya menyimpan pesan terbaru (materi bagian 4), sehingga client lambat menerima update lebih jarang tanpa pernah diputus.
2. Buat `Rooms` dengan indeks balik `map[*Client]map[string]struct{}` supaya `LeaveAll` hanya menyentuh room milik client itu. Bandingkan dengan benchmark untuk 10.000 room.
3. Definisikan interface `Bus` (materi bagian 8) dan buat implementasi in-memory untuk test. Jalankan dua `Hub` yang terhubung lewat bus yang sama, lalu buktikan pesan dari client di hub A sampai ke client di hub B.

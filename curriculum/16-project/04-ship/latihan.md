# Latihan: Graceful Shutdown, Docker & Deploy

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/16-project/04-ship/`.

**Tahap ini berdiri sendiri.** Kamu tidak perlu menyelesaikan tahap 01–03 dulu. File `pendukung.go` berisi kode jadi dari tahap sebelumnya yang dibutuhkan di sini: struct `Config` (sama persis dengan tahap 01-design) dan interface `Pinger` (dipenuhi `*sql.DB`). Kamu tidak perlu mengubahnya. Handler aplikasi (API dan redirect dari tahap 2–3) di test diganti handler palsu kecil, karena yang diuji di sini adalah **siklus hidup** server, bukan fiturnya.

Folder ini juga berisi `Dockerfile.contoh` dan `ci.yml.contoh`. Keduanya tidak dipakai test. Baca bersama materi bagian 9 dan 11, lalu salin ke repo proyekmu sendiri bila ingin mencobanya.

Test Soal 2 dan 3 menjalankan server sungguhan di `127.0.0.1` dengan port acak. Setiap penantian di test punya batas waktu, jadi stub yang belum diisi gagal dalam hitungan milidetik, bukan menggantung. Saat semua benar, paket selesai sekitar 2 detik.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (versi build dan timeout server). Soal 1–6 memakai bagian 🔬 Pendalaman.

---

## Pemanasan 1 — BuildVersion ⭐

**Test:** `TestPemanasan01BuildVersion`

Gabungkan dua sumber versi menjadi satu `Info`:

| Field | Aturan |
|---|---|
| `Version` | Argumen `version` (dari `-ldflags -X`) bila tidak kosong. Jika kosong, `bi.Main.Version`. Jika itu kosong atau `"(devel)"`, atau build info tidak ada → `"dev"`. |
| `Commit` | 12 karakter pertama setting `vcs.revision` (atau seluruhnya bila lebih pendek). Tidak ada → `"unknown"`. |
| `Dirty` | Setting `vcs.modified` bernilai `"true"`. |
| `GoVersion` | `bi.GoVersion`. Build info tidak ada (`ok == false`) → `runtime.Version()`. |

Lalu `Info.String()`:

```go
Info{Version: "v1.4.0", Commit: "f570872188ca", GoVersion: "go1.26.0"}.String()
// "v1.4.0 (f570872188ca, go1.26.0)"

Info{Version: "dev", Commit: "f570872188ca", Dirty: true, GoVersion: "go1.26.0"}.String()
// "dev (f570872188ca-dirty, go1.26.0)"
```

Di `main`, kamu memanggilnya dengan `bi, ok := debug.ReadBuildInfo()` lalu `BuildVersion(version, bi, ok)`. (Menulis `BuildVersion(version, debug.ReadBuildInfo())` tidak compile: hasil multi-return hanya boleh dioper bila ia mengisi **seluruh** argumen.)

<details><summary>Petunjuk</summary>

`bi.Settings` adalah `[]debug.BuildSetting{Key, Value}`. Loop dan `switch s.Key`. Untuk memotong aman: `s.Value[:min(12, len(s.Value))]`. Cek `!ok || bi == nil` di awal.

</details>

---

## Pemanasan 2 — NewHTTPServer ⭐

**Test:** `TestPemanasan02NewHTTPServer`

Kembalikan `*http.Server` siap production (sama seperti Modul 6 › http.Server, Pemanasan 1, sekarang memakai `Config` Linkpendek):

| Field | Nilai |
|---|---|
| `Addr` | `cfg.Addr` |
| `Handler` | `h` |
| `ReadHeaderTimeout` | 5s |
| `ReadTimeout` | 10s |
| `WriteTimeout` | 30s |
| `IdleTimeout` | 120s |
| `MaxHeaderBytes` | `1 << 20` |

<details><summary>Petunjuk</summary>

Struct literal biasa. Fungsi ini dipakai lagi oleh `Run` di Soal 2.

</details>

---

## Soal 1 — Health ⭐⭐

**Test:** `TestSoal01Health`

Implementasikan `NewHealth`, `SetReady`, `StartShutdown`, `Live`, dan `Ready`. Semua response berupa JSON `{"status":"..."}` dengan `Content-Type: application/json`.

| Kondisi | `GET /healthz` (`Live`) | `GET /readyz` (`Ready`) |
|---|---|---|
| Baru dibuat | 200 `ok` | 503 `starting` |
| `SetReady(true)`, ping DB sukses (atau db nil) | 200 `ok` | 200 `ok` |
| `SetReady(true)`, ping DB gagal | 200 `ok` | 503 `db_unavailable` |
| Setelah `StartShutdown()` | 200 `ok` | 503 `shutting_down` |

Syarat tambahan yang diperiksa test:

- `Live` **tidak pernah** gagal karena DB atau shutdown.
- Ping memakai context dengan timeout 1 detik (test memeriksa ada deadline).
- Saat `shutting_down`, DB tidak di-ping lagi.
- `StartShutdown` tidak bisa dibatalkan: `SetReady(true)` sesudahnya tetap 503.
- Isi error DB (alamat IP, pesan password) **tidak boleh** muncul di response.

<details><summary>Petunjuk</summary>

Field `ready` dan `shuttingDown` sudah bertipe `atomic.Bool`, karena handler dan `Run` berjalan di goroutine berbeda. Urutan pengecekan di `Ready`: shutdown dulu, lalu ready, lalu ping. Buat helper kecil `writeStatus(w, code, status)` yang men-set header, `WriteHeader`, lalu `json.NewEncoder(w).Encode(map[string]string{"status": status})`.

</details>

---

## Soal 2 — Run yang graceful ⭐⭐⭐

**Test:** `TestSoal02RunGraceful`

Ini inti tahap ini: fungsi yang dipanggil `main` dan menjalankan server publik Linkpendek sampai `ctx` dibatalkan.

```go
func Run(ctx context.Context, cfg Config, deps Deps, onListen func(addr string)) error
```

Langkahnya ditulis lengkap di doc comment `Run`. Ringkasnya:

```
listen ─► mux sendiri (/healthz, /readyz, "/" → deps.Handler) ─► Serve di goroutine
      ─► SetReady(true) ─► onListen(addr)
      ─► tunggu ctx.Done()
      ─► StartShutdown() ─► tunggu DrainDelay ─► Shutdown(context baru + ShutdownTimeout)
      ─► deps.Closers.Close()  (SELALU, juga saat listen gagal)
```

Test memeriksa tiga skenario:

1. **In-flight selesai.** Request `/slow` sedang berjalan saat `ctx` dibatalkan. `/readyz` harus berubah jadi 503, `Run` **belum** boleh kembali, request tetap mendapat `200 "selesai"`, lalu `Run` kembali `nil`, dan closers dipanggil LIFO **setelah** request selesai. Port publik juga tidak boleh menyajikan `/debug/pprof/`.
2. **Drain.** Dengan `DrainDelay` 700ms, selama jeda itu `GET /readyz` lewat jaringan harus 503, tapi request baru (`/hello`) tetap dilayani 200.
3. **Listen gagal.** Port sudah dipakai → `Run` mengembalikan error, `onListen` tidak dipanggil, closers tetap ditutup.

<details><summary>Petunjuk</summary>

- `cfg.Addr` di test adalah `"127.0.0.1:0"`. Pakai `net.Listen` dulu, lalu `srv.Serve(ln)`, supaya kamu tahu alamat aslinya lewat `ln.Addr().String()`.
- Simpan hasil `Serve` di channel ber-buffer 1. Kamu perlu `select` antara `ctx.Done()` dan channel itu.
- Jangan berikan `ctx` ke `Shutdown`, karena sudah batal (materi §4, Jebakan 1).
- Untuk "SELALU menutup closers", `defer` dengan named return: `defer func() { err = errors.Join(err, deps.Closers.Close()) }()`. `Close` pada `*Closers` nil harus aman (Soal 4).
- `time.Sleep(deps.DrainDelay)` dengan nilai 0 langsung kembali.

</details>

---

## Soal 3 — Shutdown yang melewati timeout ⭐⭐

**Test:** `TestSoal03ShutdownTimeout`

Masih fungsi `Run` yang sama, skenario berbeda: handler `/slow` tidak pernah selesai, dan `cfg.ShutdownTimeout` hanya 200ms. Setelah `ctx` dibatalkan:

- `Run` menunggu **sekitar** 200ms (tidak lebih cepat dari 150ms), lalu kembali dengan error yang memenuhi `errors.Is(err, context.DeadlineExceeded)`.
- Koneksi in-flight **diputus paksa**: klien yang menunggu `/slow` harus mendapat error dalam 1 detik.
- Closers tetap ditutup.

Kalau Soal 2 sudah lulus, mungkin tinggal satu-dua baris.

<details><summary>Petunjuk</summary>

Setelah `Shutdown` gagal, panggil `srv.Close()`, tunggu goroutine `Serve` selesai, dan kembalikan `fmt.Errorf("shutdown: %w", err)`. Tanpa `Close`, koneksi tetap terbuka dan klien menunggu selamanya (test akan memberi tahu).

</details>

---

## Soal 4 — Closers ⭐

**Test:** `TestSoal04Closers`

`defer` yang bisa dioper antar fungsi: `run` mendaftarkan resource, `Run` menutupnya.

```go
var c Closers               // zero value siap pakai
c.Add("db", db.Close)
c.Add("cache", cache.Close)
c.Add("tracer", tp.Shutdown)
err := c.Close()            // urutan: tracer, cache, db
```

- **LIFO**, dan **semua** fungsi dipanggil walaupun ada yang gagal.
- Error tiap fungsi dibungkus `"<name>: %w"`, lalu digabung dengan `errors.Join` dalam urutan penutupan. Contoh pesan:

  ```
  tracer: io: read/write on closed pipe
  db: db sibuk
  ```

- `Close` kedua kali: no-op, mengembalikan `nil`, tidak memanggil ulang.
- `(*Closers)(nil).Close()` mengembalikan `nil` tanpa panic.
- `Add` aman dipanggil dari banyak goroutine.

<details><summary>Petunjuk</summary>

Field `mu`, `names`, `fns`, dan `closed` sudah disiapkan. Loop dari `len(c.fns)-1` turun ke 0. `errors.Join` dari slice kosong menghasilkan `nil`.

</details>

---

## Soal 5 — AdminHandler ⭐

**Test:** `TestSoal05AdminHandler`

Handler untuk port admin (loopback). Buat **mux baru** yang berisi:

| Path | Handler |
|---|---|
| `/debug/pprof/` | `pprof.Index` (juga melayani `/debug/pprof/goroutine`, `/heap`, dll.) |
| `/debug/pprof/cmdline`, `/profile`, `/symbol`, `/trace` | fungsi dengan nama yang sama di `net/http/pprof` |
| `GET /metrics` | argumen `metrics`, **hanya** bila tidak nil |

Test memastikan hasilnya bukan `http.DefaultServeMux`, pprof bisa diakses, `/metrics` diteruskan, dan path aplikasi seperti `/api/links` menghasilkan 404.

<details><summary>Petunjuk</summary>

Import `net/http/pprof` (bukan blank import `_`). Catatan: import itu tetap mendaftarkan pprof ke `DefaultServeMux` lewat `init()`. Justru itu alasannya port publik di Soal 2 harus memakai mux sendiri.

</details>

---

## Soal 6 — CheckProduction ⭐⭐

**Test:** `TestSoal06CheckProduction`

Config yang **valid** (lolos `LoadConfig` tahap 1) belum tentu **aman untuk production**. Kembalikan daftar peringatan. Setiap string diawali nama env lalu `:`, dalam urutan ini:

1. `LINKPENDEK_BASE_URL:` scheme bukan `https`.
2. `LINKPENDEK_SECRET:` kurang dari 32 byte, atau mengandung `changeme` (case-insensitive).
3. `LINKPENDEK_ADMIN_ADDR:` host bukan loopback. `localhost`, `127.x.x.x`, dan `::1` adalah loopback. Host kosong (`":6060"`) dan `0.0.0.0` berarti semua interface.
4. `LINKPENDEK_ADMIN_ADDR:` port admin sama dengan port `Addr`.
5. `LINKPENDEK_SHUTDOWN_TIMEOUT:` `<= 0` atau `> 25s`.
6. `LINKPENDEK_DB_PATH:` bukan path absolut.

```go
CheckProduction(Config{Addr: ":8080", BaseURL: "http://localhost:8080", DBPath: "linkpendek.db",
    Secret: "dev", ShutdownTimeout: 10 * time.Second, AdminAddr: ":6060"})
// [LINKPENDEK_BASE_URL: ...  LINKPENDEK_SECRET: ...  LINKPENDEK_ADMIN_ADDR: ...  LINKPENDEK_DB_PATH: ...]
```

Teks setelah `:` bebas, test hanya memeriksa prefix dan urutannya.

<details><summary>Petunjuk</summary>

`url.Parse` untuk scheme, `net.SplitHostPort` untuk host dan port (`"[::1]:6060"` → host `"::1"`), `net.ParseIP(host).IsLoopback()` (cek `nil` dulu), `filepath.IsAbs` untuk path.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Gabungkan semua tahap: buat repo `linkpendek` sungguhan dengan `cmd/linkpendek/main.go` seperti materi §2, salin `Dockerfile.contoh`, lalu `docker build` dan `docker stop` saat ada request lambat. Apakah log menunjukkan shutdown yang rapi?
2. Tambahkan subcommand `linkpendek healthcheck` yang memanggil `/healthz` di `127.0.0.1` dan keluar dengan 0/1, untuk `HEALTHCHECK` di image distroless.
3. Tambahkan `srv.RegisterOnShutdown` ke `Run` dan tulis test dengan handler yang di-hijack (mis. WebSocket dari Modul 14) untuk membuktikan `Shutdown` tidak menunggunya.

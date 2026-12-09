# Latihan: log/slog: Structured Logging & Handler Kustom

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/11-observability/01-slog/`.

**Aturan main:** cukup standard library. Test mem-parse output JSON per baris (bukan membandingkan string mentah), kecuali Soal 6 yang memang menguji format teks persis. Test juga dijalankan dengan `-race`, jadi handler yang tidak aman untuk banyak goroutine akan ketahuan.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (membuat logger, atribut, grup). Soal 1–6 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — NewJSONLogger ⭐

**Test:** `TestPemanasan01NewJSONLogger`

Buat `*slog.Logger` yang menulis JSON ke `w` dengan level minimum `level`.

```go
l := NewJSONLogger(os.Stdout, slog.LevelWarn)
l.Info("tidak muncul")
l.Warn("disk hampir penuh", "persen", 91)
// {"time":"...","level":"WARN","msg":"disk hampir penuh","persen":91}
```

<details><summary>Petunjuk</summary>

`slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level}))`. `slog.Level` sudah mengimplementasikan `slog.Leveler`.

</details>

---

## Pemanasan 2 — LogOrder ⭐

**Test:** `TestPemanasan02LogOrder`

Tulis **satu** log `INFO` dengan pesan `"order dibuat"`, atribut `order_id` (string), `total` (angka), dan grup `customer` berisi `id` dan `plan`.

```go
LogOrder(l, "A-1", 150000, 7, "pro")
// {"level":"INFO","msg":"order dibuat","order_id":"A-1","total":150000,"customer":{"id":7,"plan":"pro"}}
```

Test memeriksa bahwa `total` adalah **angka** JSON, bukan string. Jadi jangan `fmt.Sprint` nilainya.

<details><summary>Petunjuk</summary>

`slog.Group("customer", "id", customerID, "plan", plan)` menghasilkan objek bersarang. Bisa juga memakai Attr bertipe: `slog.Int("total", total)`.

</details>

---

## Soal 1 — RequestLogger ⭐

**Test:** `TestSoal01RequestLogger`

Kembalikan logger turunan yang selalu membawa `request_id`, `method`, dan `path` (`r.URL.Path`, tanpa query string). Logger `base` tidak boleh ikut berubah.

```go
l := RequestLogger(base, r, "r-42") // r = POST /orders/9?x=1
l.Info("selesai", "status", 201)
// {"level":"INFO","msg":"selesai","request_id":"r-42","method":"POST","path":"/orders/9","status":201}
base.Info("dari base") // tanpa request_id
```

<details><summary>Petunjuk</summary>

`base.With(...)` mengembalikan logger baru. Lihat materi Dasar bagian "With".

</details>

---

## Soal 2 — LogValuer: Secret, User & MaskEmail ⭐⭐

**Test:** `TestSoal02LogValuer`

Tiga bagian:

1. `MaskEmail`: `"andi@example.com"` → `"a***@example.com"`. Pakai `@` **terakhir**. Huruf pertama dihitung per **rune** (`"ña@x.com"` → `"ñ***@x.com"`). Tanpa `@` atau bagian lokal kosong → `"***"`.
2. `Secret.LogValue()` selalu `"[REDACTED]"`.
3. `User.LogValue()` menghasilkan grup berisi **hanya** `id` dan `email` (sudah dimasking). `Password` dan `Token` tidak boleh muncul.

```go
l.Info("login", "user", u, "token", Secret("tok-xyz"))
// {"level":"INFO","msg":"login","user":{"id":7,"email":"a***@example.com"},"token":"[REDACTED]"}
l.Info("ptr", "user", &u) // pointer juga harus teredaksi
```

<details><summary>Petunjuk</summary>

`slog.StringValue(...)` dan `slog.GroupValue(slog.Int(...), slog.String(...))`. Untuk rune pertama: `[]rune(local)[0]` atau `utf8.DecodeRuneInString`. Kenapa `&u` otomatis ikut aman? Method set `*User` mencakup method dengan receiver value.

</details>

---

## Soal 3 — NewSafeJSONHandler ⭐⭐

**Test:** `TestSoal03SafeJSONHandler`

Buat `JSONHandler` (level Info) dengan `ReplaceAttr` yang:

- membuang atribut `time` **di level teratas** saja (atribut bernama `time` di dalam grup adalah data user, jangan dibuang);
- mengganti nilai atribut yang key-nya ada di `sensitiveKeys` (tidak peka huruf besar/kecil) dengan `"[REDACTED]"`, di kedalaman grup mana pun dan juga untuk atribut dari `With`.

```go
h := NewSafeJSONHandler(w, "password", "Token", "authorization")
slog.New(h).With("Authorization", "Bearer xyz").
    Info("login", "PASSWORD", "p@ss", slog.Group("auth", "token", "abc", "scope", "read"))
// {"level":"INFO","msg":"login","Authorization":"[REDACTED]","PASSWORD":"[REDACTED]","auth":{"token":"[REDACTED]","scope":"read"}}
```

<details><summary>Petunjuk</summary>

Siapkan `map[string]bool` berisi key yang sudah di-`strings.ToLower` di luar closure (sekali saja, bukan setiap log). Di `ReplaceAttr(groups, a)`, `len(groups) == 0` berarti atribut berada di level teratas. Ingat batasannya: `ReplaceAttr` tidak dipanggil untuk atribut grup itu sendiri.

</details>

---

## Soal 4 — LevelEndpoint ⭐⭐

**Test:** `TestSoal04LevelEndpoint`

Endpoint admin untuk mengubah level log tanpa restart:

| Request | Response |
|---|---|
| `GET` | `200`, body level saat ini (`INFO`) |
| `PUT` body `debug\n` | level jadi Debug, `200`, body `DEBUG` |
| `PUT` body `WARN+2` | level jadi `WARN+2`, `200` |
| `PUT` body `verbose` | `400`, level **tidak berubah** |
| method lain | `405`, header `Allow: GET, PUT` |

Test juga memastikan logger yang memakai `lv` yang sama langsung mengikuti perubahan.

<details><summary>Petunjuk</summary>

`LevelVar.UnmarshalText` sudah bisa mem-parse `debug`, `WARN+2`, dan seterusnya. Supaya input tidak valid tidak mengubah level, parse ke `slog.LevelVar` sementara dulu, baru `lv.Set(...)` kalau berhasil. `strings.TrimSpace` untuk newline. Batasi ukuran body dengan `io.LimitReader`, karena ini input dari jaringan.

</details>

---

## Soal 5 — ContextHandler ⭐⭐

**Test:** `TestSoal05ContextHandler`

Implementasikan `WithRequestID`, `RequestIDFrom`, dan `ContextHandler` yang menambahkan `request_id` dari `ctx` ke setiap record.

```go
ctx := WithRequestID(context.Background(), "r-1")
l := slog.New(ContextHandler{Inner: slog.NewJSONHandler(w, nil)})
l.InfoContext(ctx, "langsung")                       // ... "request_id":"r-1"
l.With("user", "andi").InfoContext(ctx, "x")         // ... "user":"andi","request_id":"r-1"
l.WithGroup("http").InfoContext(ctx, "y", "status", 200) // ... "http":{"status":200,"request_id":"r-1"}
l.Info("tanpa ctx")                                  // tanpa request_id
```

Inilah bug `BadCtxHandler` dari materi bagian 8: test akan gagal kalau `WithAttrs`/`WithGroup` mengembalikan handler dalam tanpa dibungkus ulang. `Enabled` juga harus mengikuti `Inner` (log Debug tidak boleh lolos).

<details><summary>Petunjuk</summary>

Key context pakai tipe tak-ter-ekspor (`type requestIDKey struct{}`) supaya tidak bentrok. Di `Handle`: `r.AddAttrs(slog.String("request_id", id))` lalu `h.Inner.Handle(ctx, r)`. `WithAttrs` → `ContextHandler{Inner: h.Inner.WithAttrs(attrs)}`.

</details>

---

## Soal 6 — LineHandler dari nol ⭐⭐⭐

**Test:** `TestSoal06LineHandler`

Tulis handler sendiri yang menghasilkan satu baris per record: `LEVEL pesan key=value ...`. Spesifikasi lengkapnya ada di doc comment `LineHandler` di `soal.go`. Ringkasnya:

```go
l := slog.New(NewLineHandler(w, slog.LevelDebug))
l.Info("halo", "user", "andi", "n", 3)
// INFO halo user=andi n=3
l.Warn("x", "a", "b c", "e", "")
// WARN x a="b c" e=""
l.Info("m", slog.Group("user", "id", 7, slog.Group("plan", "name", "pro")))
// INFO m user.id=7 user.plan.name=pro
l.With("a", 1).WithGroup("g").With("b", 2).WithGroup("h").Info("m", "c", 3)
// INFO m a=1 g.b=2 g.h.c=3
l.Info("m", "token", Secret("rahasia"))
// INFO m token=[REDACTED]
```

Yang diuji:

- semua aturan `Handler` dari materi bagian 8 (resolve `LogValuer`, Attr kosong, grup inline, grup kosong, `WithGroup("")`);
- turunan dari handler yang sama tidak saling menimpa (`base.With("x")` dan `base.With("y")`);
- level dibaca setiap kali (bisa `*slog.LevelVar`), `nil` berarti Info;
- 20 goroutine × 50 log: **satu `Write` per record**, baris tidak tercampur, dan tidak ada dua `Write` yang berjalan bersamaan (mutex harus **dibagi** semua turunan).

<details><summary>Petunjuk</summary>

- Field: `mu *sync.Mutex`, `w io.Writer`, `level slog.Leveler`, `pre string` (atribut `WithAttrs` yang sudah diformat), `prefix string` (mis. `"g.h."`).
- Buat fungsi rekursif `appendAttr(buf []byte, prefix string, a slog.Attr) []byte` yang: resolve, cek kosong, tangani grup (prefix + key + "."), lalu tulis ` prefix+key=value`.
- `WithAttrs`: salin struct (`h2 := *h`), `h2.pre = h.pre + string(formatted)`. String immutable, jadi aman dari aliasing.
- `Handle`: susun seluruh baris di `[]byte`, lalu `Lock`, satu kali `Write`, `Unlock`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Jalankan `testing/slogtest.TestHandler` terhadap `LineHandler` (kamu perlu parser kecil yang mengubah baris teks menjadi `map[string]any`, termasuk memecah `a.b.c` menjadi map bersarang). Aturan apa yang gagal?
2. Tulis `SamplingHandler` yang hanya meneruskan 1 dari setiap N record level Debug/Info, tapi selalu meneruskan Warn/Error. Pastikan aman untuk banyak goroutine (`atomic.Uint64`).
3. Tulis benchmark `LineHandler` dengan `b.ReportAllocs()`, lalu kurangi alokasinya memakai `sync.Pool` untuk buffer.

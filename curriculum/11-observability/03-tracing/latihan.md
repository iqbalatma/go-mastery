# Latihan: Distributed Tracing dengan OpenTelemetry

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/11-observability/03-tracing/`.

**Aturan main:** pakai OpenTelemetry **API** (`go.opentelemetry.io/otel/trace`, `attribute`, `codes`, `propagation`). Jangan memakai global (`otel.Tracer`, `otel.GetTextMapPropagator`): tracer dan propagator selalu datang dari parameter. Test memasang SDK dengan `tracetest.SpanRecorder` lalu memeriksa nama, kind, parent, atribut, status, dan event setiap span. Tidak ada jaringan eksternal; server memakai `httptest`.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (membuat span, mengoper ctx, membaca ID). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — ProcessOrder ⭐

**Test:** `TestPemanasan01ProcessOrder`

Buat span `process_order` (atribut `order.id`) dengan dua anak berurutan, `validate` lalu `save`. Keduanya anak **langsung** dari `process_order`.

```
process_order  order.id=A-1
├── validate
└── save
```

Test juga memeriksa bahwa semua span yang dimulai sudah di-End.

<details><summary>Petunjuk</summary>

`ctx, span := tr.Start(ctx, "process_order", trace.WithAttributes(attribute.String("order.id", orderID)))` lalu `defer span.End()`. Untuk anak: `_, v := tr.Start(ctx, "validate")`. Jangan timpa `ctx` dengan ctx milik `validate` (lihat "Bug: anak salah induk" di materi).

</details>

---

## Pemanasan 2 — IDs ⭐

**Test:** `TestPemanasan02IDs`

Kembalikan trace ID (32 hex) dan span ID (16 hex) dari span aktif di `ctx`, atau `"", ""` bila tidak ada span yang valid.

<details><summary>Petunjuk</summary>

`trace.SpanContextFromContext(ctx)`, cek `IsValid()`, lalu `.TraceID().String()` dan `.SpanID().String()`.

</details>

---

## Soal 1 — ParseTraceparent ⭐⭐

**Test:** `TestSoal01Traceparent`

Parse header W3C `traceparent` versi `00` **tanpa** library, plus method `String()` untuk kebalikannya.

```go
ParseTraceparent("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
// {TraceID:4bf92f3577b34da6a3ce929d0e0e4736 ParentID:00f067aa0ba902b7 Sampled:true}, nil
ParseTraceparent("00-...-...-03") // Sampled true (bit 0)
ParseTraceparent("00-...-...-02") // Sampled false
```

Harus ditolak (`ErrTraceparent`): panjang bukan 55, pemisah salah, huruf besar, karakter non-hex, trace-id nol, parent-id nol, version selain `00` (termasuk `ff`), flags bukan hex. Test terakhir memastikan hasil parse-mu cocok dengan header yang dihasilkan `propagation.TraceContext{}.Inject`.

<details><summary>Petunjuk</summary>

Cek panjang dan posisi `-` (indeks 2, 35, 52), potong menjadi 4 bagian, cek setiap karakter `0-9a-f`. `strings.Trim(s, "0") == ""` untuk "semuanya nol". Flags: `strconv.ParseUint(flags, 16, 8)` lalu `&1`.

</details>

---

## Soal 2 — Charge ⭐⭐

**Test:** `TestSoal02Charge`

Bungkus panggilan payment gateway dengan span `payment.charge` (kind Client, atribut `payment.amount` bertipe **int**).

| Kasus | Yang diharapkan |
|---|---|
| sukses | `gw` dipanggil dengan ctx yang membawa span (span di dalam `gw` jadi anaknya), status `Unset` |
| `gw` error | event `exception` + status `Error` dengan deskripsi `err.Error()`, error dikembalikan |
| `amount <= 0` | `gw` **tidak** dipanggil, span tetap ada dan berstatus `Error`, kembalikan `ErrInvalidAmount` |

<details><summary>Petunjuk</summary>

Ingat `RecordError` tidak mengubah status (materi bagian 6). Satu blok `if err != nil { RecordError; SetStatus }` bisa menangani dua kasus error sekaligus kalau `err` untuk amount tidak valid diisi lebih dulu.

</details>

---

## Soal 3 — TraceMiddleware ⭐⭐⭐

**Test:** `TestSoal03TraceMiddleware`

Instrumentasi server manual. Spesifikasi lengkap di doc comment. Test memasang middleware di depan `ServeMux`:

| Request | Nama span | `http.route` | Status |
|---|---|---|---|
| `GET /orders/42` + `traceparent` | `GET /orders/{id}` | `/orders/{id}` | Unset; parent = span dari header (remote) |
| `GET /orders/7` tanpa header | `GET /orders/{id}` | `/orders/{id}` | root span |
| `POST /orders` (handler 500) | `POST /orders` | `/orders` | **Error** |
| `GET /static/x.css` (pattern `/static/`, handler 404) | `GET /static/` | `/static/` | Unset (4xx bukan error di server) |
| `GET /nope` (tidak cocok) | `GET` | (tidak ada) | Unset, status code 404 |

Handler juga harus bisa mengambil span server dari `r.Context()`.

<details><summary>Petunjuk</summary>

- Urutan: `prop.Extract` → `tr.Start(..., trace.WithSpanKind(trace.SpanKindServer))` → `r2 := r.WithContext(ctx)` → `next.ServeHTTP(sw, r2)`.
- Pattern dibaca dari **`r2`**, bukan `r`: mux mengisi request yang ia terima. Test akan gagal kalau kamu membaca `r.Pattern`.
- Buang awalan method: `strings.IndexByte(p, ' ')`.
- `statusWriter` sama seperti di topik Metrics.

</details>

---

## Soal 4 — Transport (client) ⭐⭐

**Test:** `TestSoal04Transport`

`http.RoundTripper` yang membuat span client dan menyuntikkan `traceparent`.

- Span kind Client, nama = method, parent = span di `req.Context()`.
- Atribut `http.request.method`, `server.address` (`req.URL.Hostname()`), `http.response.status_code`.
- Server `httptest` di test mengekstrak header: trace ID harus sama dengan span pemanggil, dan parent di server = **span client**.
- Request asli milik pemanggil **tidak boleh** mendapat header `traceparent`.
- 503 → status Error. Error dari `Base` → event `exception` + status Error, dan error dikembalikan.

<details><summary>Petunjuk</summary>

`req2 := req.Clone(ctx)` dengan ctx milik span client, lalu `t.Propagator.Inject(ctx, propagation.HeaderCarrier(req2.Header))`. `Base == nil` → `http.DefaultTransport`.

</details>

---

## Soal 5 — TraceHandler (slog) ⭐⭐

**Test:** `TestSoal05TraceHandler`

Handler slog wrapper yang menambahkan `trace_id` dan `span_id` ke setiap record bila ctx membawa span valid. Polanya sama dengan `ContextHandler` di topik slog: `Enabled` mengikuti `Inner`, dan `WithAttrs`/`WithGroup` membungkus ulang.

```go
l := slog.New(TraceHandler{Inner: slog.NewJSONHandler(w, nil)})
l.InfoContext(ctx, "dengan span")
// {"level":"INFO","msg":"dengan span","trace_id":"…32 hex…","span_id":"…16 hex…"}
```

<details><summary>Petunjuk</summary>

Di `Handle`: `sc := trace.SpanContextFromContext(ctx); if sc.IsValid() { r.AddAttrs(...) }`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Gabungkan Soal 3 dan Soal 4: dua `httptest.Server` (service A memanggil service B lewat `Transport`), lalu pastikan ketiga span (server A, client A, server B) berada dalam satu trace dengan parent yang benar.
2. Tulis `Sampler` kustom (implementasikan `sdktrace.Sampler`) yang selalu merekam request ke `/checkout` dan hanya 10% untuk route lain. Kenapa atribut route harus diberikan saat `Start`, bukan lewat `SetAttributes` sesudahnya?
3. Ubah `Transport` supaya span baru berakhir saat body response ditutup (bungkus `resp.Body`). Apa yang terjadi pada span kalau pemanggil lupa `Close`?

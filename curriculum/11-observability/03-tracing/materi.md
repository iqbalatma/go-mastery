# Distributed Tracing dengan OpenTelemetry

Satu klik "Bayar" di aplikasi toko bisa melewati API gateway, service order, service pembayaran, payment gateway pihak ketiga, database, dan antrean pesan. Ketika request itu butuh 4 detik, log di setiap service hanya menceritakan potongannya sendiri, dan metrik hanya bilang "p99 naik". Pertanyaan "**di mana** 4 detik itu habis?" dijawab oleh **distributed tracing**: setiap langkah dicatat sebagai *span* dengan waktu mulai dan selesai, dan semua span dari satu request diikat oleh satu *trace ID* yang ikut berpindah lewat header HTTP.

Standar industri untuk ini adalah **OpenTelemetry** (OTel). Topik ini membahas konsepnya, cara instrumentasi manual di Go (handler, client, fungsi internal), propagasi W3C `traceparent`, sampling, cara menguji span di unit test, dan cara menghubungkan log dengan trace.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan trace, span, parent/child, dan span context dengan bahasa sederhana.
- **(Dasar)** Membuat span dengan `tracer.Start`, mengoper `ctx` dengan benar, dan selalu memanggil `span.End()`.
- **(Dasar)** Membaca header `traceparent` dan tahu isinya.
- Membedakan OTel **API** dan **SDK**, dan kenapa library hanya boleh bergantung pada API.
- Menambahkan atribut, event, dan status error ke span sesuai konvensi.
- Menginstrumentasi handler HTTP (server) dan `http.RoundTripper` (client) secara manual, termasuk propagasi konteks.
- Memilih strategi sampling dan memahami konsekuensinya.
- Menguji instrumentasi dengan `tracetest.SpanRecorder` / `InMemoryExporter`.
- Menyertakan `trace_id` di setiap log `slog`.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: resi paket

Kirim paket lewat ekspedisi. Paket mendapat **nomor resi** sekali di awal. Setiap kali paket singgah (gudang Jakarta, sortir Bandung, kurir), petugas mencatat "nomor resi X, tiba 08.10, berangkat 09.30". Kamu bisa melihat seluruh perjalanan cukup dengan nomor resi, dan langsung tahu paket tertahan 2 hari di gudang mana.

- **Nomor resi** = **trace ID**. Satu untuk seluruh perjalanan request.
- **Setiap catatan singgah** = **span**: nama langkah, waktu mulai, waktu selesai.
- **"Singgah ini bagian dari singgah itu"** = hubungan **parent → child**.
- **Menempelkan resi ke paket saat diserahkan ke ekspedisi lain** = **propagasi**: trace ID dikirim lewat header HTTP ke service berikutnya.

### Seperti apa sebuah trace

```
trace 25d5…4091
│
├─ POST /checkout                (service order)        0ms ──────────────────── 820ms
│   ├─ db.insert_order           (service order)          5ms ─── 40ms
│   └─ POST /charge              (client → payment)          45ms ──────────── 810ms
│        └─ POST /charge         (service payment)              50ms ───────── 805ms
│             └─ gateway.call    (service payment)                 60ms ────── 800ms   ← di sini!
```

Tampilan seperti ini (biasanya di Jaeger, Tempo, Zipkin, atau vendor APM) disebut *waterfall*. Dalam sekali lihat: 740ms dari 820ms habis menunggu payment gateway.

### Span pertama di Go

OpenTelemetry Go dipakai lewat `Tracer`. Test dan contoh di topik ini membuat `TracerProvider` dari SDK dengan `SpanRecorder`, sebuah "perekam" yang menyimpan span di memori:

```go
import (
    sdktrace "go.opentelemetry.io/otel/sdk/trace"
    "go.opentelemetry.io/otel/sdk/trace/tracetest"
    "go.opentelemetry.io/otel/trace"
)

sr := tracetest.NewSpanRecorder()
tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
tr := tp.Tracer("toko/checkout")

ctx, parent := tr.Start(ctx, "POST /checkout", trace.WithSpanKind(trace.SpanKindServer))
_, child := tr.Start(ctx, "db.insert_order")   // ctx dari parent → child jadi anaknya
child.End()
parent.End()

for _, s := range sr.Ended() {
    fmt.Printf("%-16s trace=%s span=%s parent=%s kind=%s\n",
        s.Name(), s.SpanContext().TraceID(), s.SpanContext().SpanID(), s.Parent().SpanID(), s.SpanKind())
}
```

Output (ID acak, punyamu pasti berbeda):

```
db.insert_order  trace=25d568865f1cb126ec340d4f54ee4091 span=76da0c2a942eabe2 parent=1a03d3ec46f806b1 kind=internal
POST /checkout   trace=25d568865f1cb126ec340d4f54ee4091 span=1a03d3ec46f806b1 parent=0000000000000000 kind=server
```

Perhatikan:

- Keduanya punya **trace ID yang sama**.
- `parent` milik `db.insert_order` adalah **span ID** milik `POST /checkout`.
- `POST /checkout` tidak punya parent (semua nol): ia **root span**.
- Child selesai lebih dulu, jadi muncul lebih dulu di `Ended()`.

### Tiga aturan emas

1. **`tr.Start` mengembalikan `ctx` baru. Pakai ctx itu** untuk semua pekerjaan di dalam span. Hubungan parent-child dibawa lewat `context.Context`, bukan lewat variabel global.
2. **Selalu `End()`**, biasanya dengan `defer span.End()` tepat setelah `Start`. Span yang tidak di-End tidak pernah dikirim:

   ```go
   _, s := tr.Start(ctx, "lupa End")
   fmt.Println("started", len(sr.Started()), "ended", len(sr.Ended()))
   ```

   ```
   started 1 ended 0
   ```

3. **Teruskan ctx ke setiap fungsi** (`func (r *Repo) Insert(ctx context.Context, ...)`). Fungsi yang memakai `context.Background()` memutus trace.

### Atribut, event, dan status

```go
span.SetAttributes(attribute.String("order.id", "A-1"), attribute.Int("order.items", 3))
span.AddEvent("stok dicek")                       // titik waktu di dalam span
span.RecordError(err)                             // event "exception"
span.SetStatus(codes.Error, "gateway timeout")    // tandai span gagal
```

- **Atribut**: key-value yang menjelaskan span (mirip atribut slog).
- **Event**: kejadian bertanda waktu di dalam span ("retry ke-2", "cache miss").
- **Status**: `Unset` (default), `Error`, atau `Ok`. Span yang gagal **harus** ditandai `Error` supaya terlihat merah di UI dan bisa difilter.

### Header traceparent

Saat service A memanggil service B lewat HTTP, konteks trace dikirim dengan header standar W3C:

```
traceparent: 00-25d568865f1cb126ec340d4f54ee4091-1a03d3ec46f806b1-01
             │  │                                │                └ flags: 01 = sampled
             │  │                                └ parent-id: span ID pemanggil (16 hex)
             │  └ trace-id (32 hex)
             └ version
```

Service B membaca header ini, lalu membuat span baru dengan **trace ID yang sama** dan parent = span ID dari A. Begitulah satu trace bisa melintasi banyak service yang ditulis dengan bahasa berbeda.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Trace** | Seluruh perjalanan satu request, kumpulan span dengan trace ID yang sama. |
| **Span** | Satu operasi bernama dengan waktu mulai/selesai, atribut, event, dan status. |
| **Root span** | Span pertama tanpa parent. |
| **Trace ID / Span ID** | ID acak 16 byte (32 hex) dan 8 byte (16 hex). |
| **Span context** | Bagian span yang bisa dipropagasi: trace ID, span ID, flags, trace state. |
| **Span kind** | Peran span: `Server`, `Client`, `Internal`, `Producer`, `Consumer`. |
| **Propagasi** | Mengirim span context antar proses (biasanya lewat header). |
| **W3C Trace Context** | Standar header `traceparent` dan `tracestate`. |
| **Tracer / TracerProvider** | Pembuat span / pabrik tracer yang memegang konfigurasi. |
| **API vs SDK** | API = interface yang dipanggil kode; SDK = implementasi yang benar-benar merekam dan mengirim. |
| **Exporter** | Komponen SDK yang mengirim span (OTLP ke collector, stdout, in-memory). |
| **Sampling** | Memutuskan trace mana yang direkam, supaya biaya tidak meledak. |
| **Instrumentasi** | Kode yang membuat span (manual, atau library seperti `otelhttp`). |
| **Semantic conventions** | Nama atribut standar OTel (`http.request.method`, `http.route`, `db.system`). |

### Cek pemahaman

**1.** Dua span punya trace ID sama tapi span ID berbeda. Apa artinya?

<details><summary>Jawaban</summary>

Keduanya bagian dari request (trace) yang sama, tapi merupakan operasi berbeda. Hubungannya (siapa parent siapa) dilihat dari parent span ID.

</details>

**2.** Kode ini membuat `save` menjadi anak siapa?

```go
ctx, root := tr.Start(ctx, "process")
ctx, v := tr.Start(ctx, "validate")
v.End()
_, s := tr.Start(ctx, "save")
```

<details><summary>Jawaban</summary>

Anak `validate`, karena `ctx` ditimpa oleh ctx milik `validate`. Kalau `save` seharusnya saudara `validate`, jangan timpa ctx induk: `_, v := tr.Start(ctx, "validate")`.

</details>

**3.** Apa yang terjadi kalau lupa `span.End()`?

<details><summary>Jawaban</summary>

Span tidak pernah selesai, sehingga tidak diekspor dan tidak muncul di UI. Trace terlihat "bolong", dan span terbuka bisa menahan memori. Biasakan `defer span.End()`.

</details>

**4.** Di header `00-4bf9…4736-00f0…02b7-01`, bagian mana yang menjadi parent span untuk service penerima?

<details><summary>Jawaban</summary>

Bagian ketiga, `00f0…02b7` (parent-id). Itu span ID milik pemanggil.

</details>

**5.** Kenapa fungsi repository harus menerima `ctx context.Context`?

<details><summary>Jawaban</summary>

Span aktif disimpan di ctx. Tanpa ctx dari pemanggil, span query database tidak punya parent dan terlepas dari trace request.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Log, metrics, trace, dan posisi tracing

- **Metrics** bilang *ada masalah* (p99 /checkout naik).
- **Trace** bilang *di mana* (span `gateway.call` 740ms).
- **Log** bilang *kenapa* (`"gateway timeout setelah retry 2"`), dan lewat `trace_id` di log kamu bisa melompat dari span ke log yang tepat.

Tracing paling berharga di arsitektur dengan banyak hop (microservice, antrean, panggilan pihak ketiga). Untuk monolit pun tetap berguna untuk memecah waktu request ke query DB, cache, dan panggilan HTTP keluar.

---

## 2. Model data span

```
Span
├── Name            "GET /orders/{id}"         (kardinalitas rendah! jangan berisi ID)
├── SpanContext     { TraceID, SpanID, TraceFlags(sampled), TraceState, Remote }
├── Parent          SpanContext parent (kosong untuk root)
├── Kind            Server | Client | Internal | Producer | Consumer
├── Start / End     timestamp
├── Attributes      http.request.method=GET, http.route=/orders/{id}, ...
├── Events          [ {exception, t, attrs}, {retry, t, attrs} ]
├── Links           SpanContext lain yang berhubungan (bukan parent)
└── Status          Unset | Error(description) | Ok
```

Beberapa detail penting:

- **Nama span** harus berkardinalitas rendah, sama seperti label metrik: `GET /orders/{id}`, bukan `GET /orders/98123`. ID taruh di atribut. Backend tracing mengelompokkan span berdasarkan nama untuk statistik.
- **Kind** memberi tahu backend cara menggambar hubungan antar service. Pasangan `Client` (di pemanggil) dan `Server` (di penerima) membentuk satu "edge" di service map.
- **Links** dipakai saat sebuah span berhubungan dengan beberapa trace lain tanpa hubungan parent tunggal, misalnya consumer yang memproses batch berisi 50 pesan dari 50 trace berbeda.
- Span adalah *write-mostly*: setelah `End()`, perubahan diabaikan. Hasil asli di Go 1.26 dengan SDK v1.48:

  ```go
  s8.SetStatus(codes.Ok, "abaikan")
  s8.SetStatus(codes.Error, "gagal")
  s8.End()
  s8.SetAttributes(attribute.Int("setelah_end", 1))
  ```

  ```
  status Ok lalu Error: Ok "" attrs=[]
  ```

  Dua hal terlihat: atribut setelah `End` hilang, dan status mengikuti urutan prioritas **Ok > Error > Unset**. Setelah `Ok`, status tidak bisa turun ke `Error`. Deskripsi juga hanya disimpan untuk `Error`.

---

## 3. OpenTelemetry Go: API vs SDK

```
           kode aplikasi & library
                    │  memanggil
                    ▼
   ┌──────────────────────────────────────┐
   │ API  go.opentelemetry.io/otel/trace  │  interface: Tracer, Span, SpanContext
   │      go.opentelemetry.io/otel        │  global: otel.Tracer, otel.SetTracerProvider
   └──────────────────┬───────────────────┘
                      │ diimplementasikan oleh (dipasang SEKALI di main)
                      ▼
   ┌──────────────────────────────────────┐
   │ SDK  go.opentelemetry.io/otel/sdk/trace │ TracerProvider, Sampler, SpanProcessor
   │      ├─ BatchSpanProcessor ──► Exporter (OTLP → Collector → Jaeger/Tempo/vendor)
   │      └─ SpanRecorder / InMemoryExporter (test)
   └──────────────────────────────────────┘
```

Kenapa dipisah:

- **Library hanya bergantung pada API.** Library database atau HTTP client bisa menambahkan span tanpa memaksa aplikasimu memakai exporter tertentu, atau memakai tracing sama sekali.
- **Tanpa SDK, API adalah no-op.** Hasil asli:

  ```go
  _, s0 := otel.Tracer("demo").Start(ctx, "x") // belum ada otel.SetTracerProvider
  fmt.Println("tanpa SDK:", s0.SpanContext().IsValid(), s0.SpanContext().TraceID(), s0.IsRecording())
  ```

  ```
  tanpa SDK: false 00000000000000000000000000000000 false
  ```

  Biayanya hampir nol, jadi instrumentasi aman dibiarkan di kode.
- **Aplikasi memasang SDK sekali di `main`:**

  ```go
  // ilustrasi; exporter OTLP ada di modul terpisah (go.opentelemetry.io/otel/exporters/otlp/...)
  tp := sdktrace.NewTracerProvider(
      sdktrace.WithBatcher(exporter),
      sdktrace.WithResource(res), // service.name, service.version, deployment.environment
      sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(0.1))),
  )
  defer tp.Shutdown(ctx) // flush span yang masih di buffer sebelum exit
  otel.SetTracerProvider(tp)
  otel.SetTextMapPropagator(propagation.TraceContext{})
  ```

Detail yang sering terlupa:

- **`Shutdown` wajib** dipanggil saat proses berhenti. `BatchSpanProcessor` mengirim span per batch (default tiap 5 detik); tanpa `Shutdown`, span terakhir hilang.
- **`WithBatcher` untuk production, `WithSyncer` hanya untuk test/debug.** Syncer mengekspor setiap span secara sinkron di goroutine yang memanggil `End()`, sehingga latensi exporter masuk ke latensi request.
- **Propagator global defaultnya no-op.** Kalau lupa `otel.SetTextMapPropagator`, tidak ada header yang dikirim. Hasil asli tanpa memasangnya:

  ```go
  fmt.Println(otel.GetTextMapPropagator().Fields())
  ```

  ```
  []
  ```

  Bandingkan dengan `propagation.TraceContext{}.Fields()` → `[traceparent tracestate]`.
- **Resource** (`service.name`) adalah identitas service di backend. Tanpa itu, span muncul sebagai `unknown_service`.
- Di latihan, tracer dan propagator dioper sebagai parameter alih-alih memakai global. Ini juga praktik yang baik di kode sungguhan: dependency eksplisit lebih mudah diuji.

---

## 4. Context: bagaimana span "mengalir"

Span aktif disimpan di `context.Context`:

```go
ctx, span := tr.Start(ctx, "x")          // span disimpan di ctx baru
trace.SpanFromContext(ctx)               // ambil span aktif (no-op span bila tidak ada)
trace.SpanContextFromContext(ctx)        // ambil span context-nya saja
```

`tr.Start(ctx, ...)` melihat span di `ctx` dan menjadikannya parent. Jadi seluruh pohon span ditentukan oleh **ctx mana yang kamu oper**.

### Bug: anak salah induk

```go
ctx, root := tr.Start(ctx, "process_order")
defer root.End()

ctx, v := tr.Start(ctx, "validate") // ctx DITIMPA
v.End()
ctx, s := tr.Start(ctx, "save")     // jadi anak "validate", padahal validate sudah selesai
s.End()
```

Waterfall-nya menunjukkan `save` di bawah `validate` yang sudah berakhir, membingungkan saat analisis. Untuk langkah berurutan, gunakan `_` atau variabel ctx berbeda: `_, v := tr.Start(ctx, "validate")`.

### Bug: goroutine dengan ctx request

```go
go func() {
    _, s := tr.Start(r.Context(), "kirim_email") // anak dari span request...
    defer s.End()
    sendEmail(r.Context(), ...)                  // ...tapi ctx request dibatalkan saat handler selesai
}()
```

Span-nya sah (parent valid walau sudah selesai), tapi ctx request dibatalkan ketika handler kembali sehingga pekerjaan async ikut gagal. Gunakan `context.WithoutCancel(r.Context())` (Go 1.21+) untuk mempertahankan nilai ctx (termasuk span) tanpa pembatalan, atau buat root baru dengan `trace.WithLinks(trace.LinkFromContext(r.Context()))` untuk pekerjaan yang benar-benar terlepas.

---

## 5. Propagasi W3C Trace Context

### Format traceparent

```
traceparent: {version}-{trace-id}-{parent-id}-{trace-flags}
             00       -32 hex    -16 hex     -2 hex          total 55 karakter
```

Aturan dari spesifikasi W3C yang perlu diketahui:

- Semua hex **huruf kecil**.
- trace-id semua nol dan parent-id semua nol **tidak valid**.
- Version `ff` tidak valid. Versi saat ini `00`.
- trace-flags bit 0 (`01`) = *sampled*: pemanggil merekam trace ini.
- Header tidak valid → penerima **mengabaikannya** dan memulai trace baru (bukan menolak request).

`tracestate` adalah header pendamping berisi data spesifik vendor (`vendorA=xyz,vendorB=abc`). Propagator `TraceContext` meneruskannya apa adanya.

### Inject dan Extract dengan OTel

```go
prop := propagation.TraceContext{}

// sisi client: tulis ke header
h := http.Header{}
prop.Inject(ctx1, propagation.HeaderCarrier(h))
fmt.Println("traceparent:", h.Get("traceparent"), "fields:", prop.Fields())

// sisi server: baca dari header
in := http.Header{}
in.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
ctx3 := prop.Extract(ctx, propagation.HeaderCarrier(in))
rsc := trace.SpanContextFromContext(ctx3)
fmt.Println("extract:", rsc.TraceID(), rsc.SpanID(), rsc.IsRemote(), rsc.IsSampled())

_, srv := tr.Start(ctx3, "GET /orders/{id}", trace.WithSpanKind(trace.SpanKindServer))
srv.End()
```

Output asli (baris ketiga dicetak dari span di `sr.Ended()`):

```
traceparent: 00-25d568865f1cb126ec340d4f54ee4091-1a03d3ec46f806b1-01 fields: [traceparent tracestate]
extract: 4bf92f3577b34da6a3ce929d0e0e4736 00f067aa0ba902b7 true true
server span: 4bf92f3577b34da6a3ce929d0e0e4736 parent: 00f067aa0ba902b7 remote parent: true
```

`Extract` tidak membuat span. Ia hanya menaruh **remote span context** di ctx, dan span server yang dibuat sesudahnya memakai itu sebagai parent. Header dengan trace-id nol diabaikan:

```go
bad := http.Header{}
bad.Set("traceparent", "00-00000000000000000000000000000000-00f067aa0ba902b7-01")
fmt.Println("invalid:", trace.SpanContextFromContext(prop.Extract(ctx, propagation.HeaderCarrier(bad))).IsValid())
```

```
invalid: false
```

`HeaderCarrier` adalah adapter `http.Header` → `TextMapCarrier`. Carrier lain: `MapCarrier` (map biasa, untuk metadata pesan antrean), dan metadata gRPC (instrumentasi gRPC punya carrier sendiri).

### Propagasi ke antrean pesan

Untuk Kafka/RabbitMQ/SQS, inject ke header pesan saat publish (span `Producer`), lalu extract saat consume (span `Consumer`). Karena consumer bisa memproses jauh setelah producer selesai, banyak tim memakai **link** alih-alih parent supaya trace producer tidak "memanjang" berjam-jam.

### Keamanan

Header `traceparent` datang dari klien, berarti **input tidak tepercaya**. Penyerang bisa memaksa semua request punya trace ID sama atau flag sampled=1 (membanjiri backend tracing kalau sampler mengikuti parent). Di edge (gateway publik), banyak tim memulai trace baru dan menyimpan trace ID dari luar sebagai link/atribut saja.

---

## 6. Atribut, event, status: konvensi yang benar

### Semantic conventions

OTel mendefinisikan nama atribut standar supaya backend bisa memahami span dari bahasa/library apa pun:

| Area | Atribut |
|---|---|
| HTTP server | `http.request.method`, `url.path`, `http.route`, `http.response.status_code` |
| HTTP client | `http.request.method`, `server.address`, `server.port`, `url.full`, `http.response.status_code` |
| Database | `db.system`, `db.namespace`, `db.operation.name`, `db.query.text` (hati-hati data sensitif) |
| Error | `exception.type`, `exception.message` (diisi otomatis oleh `RecordError`) |

Konstanta untuk nama-nama ini tersedia di paket `go.opentelemetry.io/otel/semconv/vX.Y.Z`. Latihan menulis string langsung supaya jelas.

### Error: RecordError + SetStatus

`RecordError` **tidak** mengubah status. Hasil asli:

```go
_, s7 := tr.Start(ctx, "op")
s7.RecordError(errors.New("koneksi ditolak"))
s7.End()
```

```
status setelah RecordError: Unset
event: exception [{"exception.type":"*errors.errorString"} {"exception.message":"koneksi ditolak"}]
```

Jadi pola yang benar selalu dua langkah:

```go
if err != nil {
    span.RecordError(err)
    span.SetStatus(codes.Error, err.Error())
    return err
}
```

Kapan sesuatu dianggap error (konvensi HTTP):

- **Span server**: hanya **5xx**. 404 atau 400 adalah respons normal untuk input klien yang salah, bukan kegagalan service.
- **Span client**: **4xx dan 5xx**, karena dari sudut pemanggil, permintaannya gagal.
- `codes.Ok` biasanya tidak diset oleh instrumentasi; dibiarkan `Unset` berarti sukses. Aplikasi boleh memakai `Ok` untuk "mengunci" status sukses secara eksplisit.

### Atribut vs event vs span baru

- Data yang berlaku untuk seluruh operasi → **atribut** (`order.id`, `user.tier`).
- Kejadian sesaat di tengah operasi → **event** (`retry`, `cache_miss`).
- Sub-operasi yang punya durasi berarti dan ingin dilihat di waterfall → **span anak**.

Jangan membuat span untuk setiap fungsi kecil. Ratusan span per request membuat trace sulit dibaca dan mahal. Fokus pada batas I/O: HTTP keluar, query DB, panggilan cache, antrean, dan langkah bisnis utama.

### Data sensitif

Atribut span dikirim ke backend dan disimpan seperti log. Jangan menaruh token, password, nomor kartu, atau isi body. `url.full` dengan query string bisa membawa token (`?access_token=...`). `db.query.text` sebaiknya memakai query berparameter, bukan nilai yang sudah disisipkan.

---

## 7. Sampling

Merekam 100% trace di service dengan 10.000 RPS berarti puluhan ribu span per detik: biaya jaringan, penyimpanan, dan CPU exporter. Sampling memilih sebagian.

### Head sampling (di SDK, saat span root dibuat)

| Sampler | Perilaku |
|---|---|
| `AlwaysSample()` | rekam semua (dev/test) |
| `NeverSample()` | tidak merekam apa pun |
| `TraceIDRatioBased(0.1)` | rekam ±10%, keputusan dari trace ID (deterministik untuk trace ID yang sama) |
| `ParentBased(root)` | **ikuti keputusan parent** bila ada; pakai `root` untuk span tanpa parent. Default SDK = `ParentBased(AlwaysSample())` |

`ParentBased` penting untuk konsistensi: kalau service A memutuskan merekam sebuah trace, service B ikut merekam, sehingga trace tidak bolong di tengah. Hasil asli dengan `ParentBased(NeverSample())`:

```
never root: valid true recording false sampled false hdr 00-5f6ee220e6c190b3122bab980dcd587f-a45e174df847c81e-00
parentbased with sampled remote parent: recording true
```

Perhatikan: span yang **tidak di-sample tetap punya span context valid** dan tetap dipropagasi (dengan flags `00`). Service hilir tahu "trace ini tidak direkam" dan ikut tidak merekam, tapi trace ID tetap konsisten (misalnya tetap bisa muncul di log).

Kode yang mahal untuk menghitung atribut bisa dilewati bila span tidak direkam:

```go
if span.IsRecording() {
    span.SetAttributes(attribute.String("payload.summary", ringkas(payload)))
}
```

### Tail sampling (di Collector, setelah trace selesai)

Head sampling memutuskan **di awal**, sebelum tahu apakah request akan error atau lambat. Akibatnya 90% trace error bisa terbuang dengan rasio 10%. **Tail sampling** di OpenTelemetry Collector menahan span sebentar, lalu memutuskan berdasarkan isi trace lengkap: simpan semua yang error, semua yang > 1 detik, dan 5% sisanya. Konsekuensinya Collector butuh memori dan semua span satu trace harus sampai ke instance Collector yang sama.

---

## 8. Instrumentasi manual: server

```go
func TraceMiddleware(tr trace.Tracer, prop propagation.TextMapPropagator, next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        ctx := prop.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
        ctx, span := tr.Start(ctx, r.Method, trace.WithSpanKind(trace.SpanKindServer), ...)
        defer span.End()

        sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
        r2 := r.WithContext(ctx)
        next.ServeHTTP(sw, r2)

        // ServeMux mengisi Pattern pada r2 (request yang IA terima), bukan r.
        if route := r2.Pattern; route != "" { ... span.SetName(...) }
        ...
    })
}
```

Poin-poin desain:

1. **Extract dulu, baru Start.** Kalau urutannya terbalik, span server menjadi root dan trace terputus dari pemanggil.
2. **Nama span awal = method**, karena route belum diketahui sebelum mux berjalan. Setelah `next`, ganti dengan `SetName` (`GET /orders/{id}`). Atribut yang menentukan sampling sebaiknya diberikan saat `Start`; nama dan route boleh menyusul.
3. **Baca `Pattern` dari `r2`.** Ini kebalikan dari jebakan di topik Metrics: karena middleware tracing sendiri meng-clone request dengan `WithContext`, `r.Pattern` milik middleware tetap kosong. Simpan pointer ke request yang diteruskan.
4. **Status code via wrapper**, default 200, `WriteHeader` pertama yang berlaku. Error hanya untuk 5xx.
5. **Panic**: kalau handler panic, `defer span.End()` tetap jalan. Middleware recover (biasanya di luar) bisa menandai span error dengan `trace.SpanFromContext(ctx)`. SDK juga merekam panic sebagai event bila span di-End saat panic (bisa dimatikan dengan `WithoutPanicRecording`).

Di production, kebanyakan tim memakai paket contrib `go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp` (`otelhttp.NewHandler`, `otelhttp.NewTransport`), yang melakukan semua ini plus metrik HTTP. Paket itu tidak ada di `go.mod` proyek ini, jadi kita menulis versi manual. Setelah menulisnya sendiri, kamu akan paham konfigurasi `otelhttp` dan jebakannya.

---

## 9. Instrumentasi manual: client

```go
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
    ctx, span := t.Tracer.Start(req.Context(), req.Method, trace.WithSpanKind(trace.SpanKindClient), ...)
    defer span.End()

    req2 := req.Clone(ctx)                                     // JANGAN ubah req milik pemanggil
    t.Propagator.Inject(ctx, propagation.HeaderCarrier(req2.Header))
    resp, err := base.RoundTrip(req2)
    ...
}
```

1. **`http.RoundTripper` tidak boleh memodifikasi request** (tertulis di dokumentasi `net/http`). `req.Clone` menyalin header sehingga inject aman. Bug nyata: client yang me-retry request yang sama akhirnya mengirim header `traceparent` dari percobaan pertama.
2. **Inject ctx milik span client**, bukan ctx pemanggil, supaya parent di server = span client. Dengan begitu waterfall menunjukkan jeda jaringan antara span client dan span server.
3. **Kapan span selesai?** Versi sederhana mengakhiri span saat `RoundTrip` kembali, yaitu saat **header** response diterima. Waktu membaca body tidak terhitung. `otelhttp` membungkus body dan mengakhiri span saat body selesai dibaca atau ditutup. Untuk download besar, perbedaannya signifikan.
4. **Error jaringan** (DNS, connection refused, timeout) → `RecordError` + status Error; response 4xx/5xx → status Error tanpa event exception.

---

## 10. Menguji instrumentasi

Instrumentasi adalah kode, dan bisa rusak diam-diam (span tidak di-End, parent salah, header tidak dikirim). SDK menyediakan dua alat di `go.opentelemetry.io/otel/sdk/trace/tracetest`:

| Alat | Cara pasang | Isi |
|---|---|---|
| `SpanRecorder` | `sdktrace.WithSpanProcessor(sr)` | `sr.Started()`, `sr.Ended()` → `[]sdktrace.ReadOnlySpan` |
| `InMemoryExporter` | `sdktrace.WithSyncer(exp)` | `exp.GetSpans()` → `SpanStubs` (struct biasa, mudah dibandingkan) |

```go
func setup(t *testing.T) (trace.Tracer, *tracetest.SpanRecorder) {
    sr := tracetest.NewSpanRecorder()
    tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr), sdktrace.WithSampler(sdktrace.AlwaysSample()))
    t.Cleanup(func() { tp.Shutdown(context.Background()) })
    return tp.Tracer("test"), sr
}
```

Yang biasanya diperiksa:

- Jumlah `Started()` == `Ended()` (tidak ada span bocor).
- Nama, kind, dan `Parent().SpanID()` setiap span (struktur pohon).
- Atribut penting dan tipenya (`attribute.INT64` vs string).
- `Status().Code` dan event `exception`.
- Propagasi: server `httptest` mengekstrak header dan membandingkan trace ID.

Jangan mengandalkan `otel.SetTracerProvider` global di test: test paralel saling menimpa. Oper tracer secara eksplisit, seperti di latihan.

---

## 11. Korelasi log ↔ trace

Trace menunjukkan *di mana*; log menunjukkan *kenapa*. Penghubungnya: tulis `trace_id` dan `span_id` di setiap log.

```go
sc := trace.SpanContextFromContext(ctx)
l.Info("order dibuat", "trace_id", sc.TraceID().String(), "span_id", sc.SpanID().String())
```

```
{"level":"INFO","msg":"order dibuat","trace_id":"25d568865f1cb126ec340d4f54ee4091","span_id":"1a03d3ec46f806b1"}
```

Menulisnya manual di setiap log itu rapuh. Pola yang benar sama dengan `ContextHandler` di topik slog: handler wrapper yang membaca span context dari `ctx` di `Handle`, ditambah disiplin memakai `InfoContext(ctx, ...)`. Itu Soal 5.

Dengan ini:

- Dari span lambat di UI tracing → cari log dengan `trace_id` itu.
- Dari log error → buka trace lengkapnya.
- Banyak backend (Grafana Tempo + Loki, Datadog, Honeycomb) membuat lompatan ini satu klik, asalkan nama field-nya sesuai konfigurasi.

Kebalikannya juga berguna: `span.AddEvent` untuk hal-hal yang dulu kamu tulis sebagai log Debug di dalam satu request. OTel juga punya **Logs API/bridge** (`go.opentelemetry.io/contrib/bridges/otelslog`) yang mengirim log slog lewat pipeline OTel dengan trace ID otomatis, tapi itu di luar cakupan topik ini.

---

## 12. Bug dan jebakan production

1. **Lupa `End()`** di salah satu cabang `return`. Selalu `defer span.End()` tepat setelah `Start`.
2. **ctx tidak diteruskan** (`context.Background()` di repo/client), sehingga span terputus dari trace.
3. **ctx ditimpa** sehingga span berurutan menjadi bersarang.
4. **Propagator global tidak dipasang**, sehingga header tidak pernah dikirim dan setiap service punya trace sendiri-sendiri.
5. **`Shutdown` tidak dipanggil**, sehingga span terakhir sebelum exit (sering justru yang menarik: crash) hilang.
6. **`WithSyncer` di production**, sehingga latensi exporter masuk ke setiap request.
7. **Nama span berisi ID** (`GET /orders/98123`), sehingga statistik per operasi tidak bisa dihitung.
8. **Data sensitif di atribut** (token di `url.full`, SQL dengan nilai, header Authorization).
9. **RecordError tanpa SetStatus**, sehingga span gagal tetap terlihat hijau.
10. **404 ditandai error di span server**, sehingga error rate dari trace tidak masuk akal.
11. **RoundTripper memodifikasi request asli.**
12. **Terlalu banyak span** (per iterasi loop, per fungsi kecil), sehingga trace sulit dibaca dan mahal.
13. **Mempercayai `traceparent` dari internet tanpa batas**, sehingga klien bisa memaksa sampling.

---

## 13. Checklist best practice

1. Pasang SDK sekali di `main`: resource (`service.name`), sampler `ParentBased(...)`, `WithBatcher`, propagator `TraceContext`, dan `defer tp.Shutdown(ctx)`.
2. Library dan paket domain hanya memakai API (`otel/trace`); tracer diambil dari provider yang diinjeksi atau `otel.Tracer("nama/paket")`.
3. `ctx, span := tr.Start(ctx, ...)` + `defer span.End()`; teruskan ctx ke semua fungsi I/O.
4. Span di batas I/O dan langkah bisnis utama; nama berkardinalitas rendah; kind yang benar.
5. Atribut mengikuti semantic conventions; tidak ada data sensitif.
6. Error: `RecordError` + `SetStatus(codes.Error, ...)`; server error hanya 5xx, client 4xx/5xx.
7. Server: Extract → Start → handler dengan ctx baru → set route dari request yang diteruskan.
8. Client: Start → `req.Clone` → Inject → RoundTrip.
9. `trace_id` di setiap log lewat handler slog wrapper.
10. Uji instrumentasi dengan `tracetest.SpanRecorder`/`InMemoryExporter`, tracer dioper eksplisit.

---

## Ringkasan

- Trace = semua span satu request, diikat trace ID. Span = operasi bernama dengan waktu, atribut, event, status, dan parent.
- Hubungan parent-child dibawa lewat `context.Context`: pakai ctx hasil `Start`, selalu `End`.
- W3C `traceparent` = `00-traceid-parentid-flags`; Inject di client, Extract di server. Propagator global default no-op.
- OTel API (no-op tanpa SDK) dipakai library; SDK (TracerProvider, sampler, processor, exporter) dipasang di `main`.
- `RecordError` tidak mengubah status; status Ok > Error > Unset; perubahan setelah `End` diabaikan.
- Sampling: head (`ParentBased(TraceIDRatioBased)`) murah tapi buta terhadap hasil; tail sampling di Collector bisa menyimpan semua error.
- Instrumentasi manual server/client: Extract/Start/route dari request yang diteruskan; Clone/Inject di RoundTripper. `otelhttp` melakukan hal yang sama di production.
- Uji dengan `tracetest`; hubungkan log dan trace lewat `trace_id` di slog.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

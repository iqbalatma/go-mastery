# Interview: Distributed Tracing dengan OpenTelemetry

Pertanyaan tracing muncul di interview backend senior, SRE, dan platform, biasanya dalam bentuk "request ini lambat di production, bagaimana kamu mencari penyebabnya di 8 service?" atau "bagaimana trace ID bisa sampai ke service lain?". Interviewer ingin melihat apakah kamu paham mekanismenya (context, propagasi, sampling), bukan sekadar pernah memasang agent. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa itu trace, span, dan span context?

<details><summary>Lihat jawaban</summary>

- **Span**: satu operasi bernama dengan waktu mulai/selesai, atribut, event, status, kind, dan parent.
- **Trace**: kumpulan span yang berbagi satu trace ID, membentuk pohon untuk satu request end-to-end.
- **Span context**: bagian span yang bisa dipropagasi lintas proses: trace ID, span ID, trace flags (sampled), dan trace state. Penerima memakai span context pemanggil sebagai parent span barunya.

</details>

### Bagaimana trace ID berpindah dari service A ke service B?

<details><summary>Lihat jawaban</summary>

Lewat propagasi. Di A, span client aktif di `ctx`; propagator meng-*inject* span context ke header request (`traceparent: 00-<trace>-<span client>-01`). Di B, middleware meng-*extract* header menjadi remote span context di `ctx`, lalu span server dibuat dengan parent itu. Di dalam proses, span berpindah lewat `context.Context`. Untuk antrean, header pesan berperan sebagai carrier.

Poin plus: sebutkan bahwa propagator global OTel Go defaultnya no-op, jadi `otel.SetTextMapPropagator(propagation.TraceContext{})` wajib dipasang.

</details>

### Apa beda OpenTelemetry API dan SDK? Kenapa dipisah?

<details><summary>Lihat jawaban</summary>

API (`otel/trace`) berisi interface dan implementasi no-op. SDK (`sdk/trace`) adalah implementasi nyata: TracerProvider, sampler, span processor, exporter. Library cukup bergantung pada API, sehingga bisa diinstrumentasi tanpa memaksa pemakainya memilih backend. Tanpa SDK yang dipasang, semua span no-op dan biayanya hampir nol. Aplikasi memasang SDK sekali di `main` dan memanggil `Shutdown` saat exit supaya span terakhir ter-flush.

</details>

### Kapan sebuah span harus ditandai error? Apa beda RecordError dan SetStatus?

<details><summary>Lihat jawaban</summary>

`RecordError` hanya menambahkan event `exception` (tipe dan pesan); status tetap `Unset`. `SetStatus(codes.Error, desc)` yang membuat span terhitung gagal. Biasanya keduanya dipanggil bersama.

Konvensi HTTP: span server error hanya untuk 5xx (4xx adalah respons normal untuk input klien yang salah); span client error untuk 4xx dan 5xx. Status punya prioritas Ok > Error > Unset; setelah `Ok`, status tidak bisa turun ke `Error`.

</details>

### Jelaskan head sampling vs tail sampling.

<details><summary>Lihat jawaban</summary>

**Head sampling**: keputusan di awal trace (root span) oleh SDK, mis. `ParentBased(TraceIDRatioBased(0.1))`. Murah dan sederhana, tapi buta terhadap hasil: trace error ikut terbuang 90%. `ParentBased` memastikan service hilir mengikuti keputusan hulu lewat flag sampled di `traceparent`.

**Tail sampling**: keputusan di OpenTelemetry Collector setelah trace lengkap. Bisa menyimpan semua trace error/lambat dan sebagian kecil sisanya. Butuh buffer memori dan routing span satu trace ke instance Collector yang sama.

</details>

### Kenapa nama span harus berkardinalitas rendah?

<details><summary>Lihat jawaban</summary>

Backend mengelompokkan span berdasarkan nama untuk statistik (latensi per operasi, error rate) dan untuk service map. `GET /orders/98123` membuat setiap ID menjadi "operasi" sendiri, sehingga statistik tidak berguna dan indeks membengkak. Pakai template route (`GET /orders/{id}`) dan taruh ID di atribut.

</details>

### Bagaimana menghubungkan log dengan trace?

<details><summary>Lihat jawaban</summary>

Tulis `trace_id` dan `span_id` di setiap log, idealnya otomatis lewat handler slog wrapper yang membaca `trace.SpanContextFromContext(ctx)` di `Handle`, dan pakai varian `InfoContext(ctx, ...)`. Backend observability lalu bisa melompat dari span ke log dan sebaliknya. Alternatifnya bridge log OTel (`otelslog`) yang mengirim log lewat pipeline OTel.

</details>

### Kenapa http.RoundTripper yang menambahkan header traceparent harus meng-clone request?

<details><summary>Lihat jawaban</summary>

Kontrak `http.RoundTripper` melarang memodifikasi request milik pemanggil. Pemanggil bisa memakai ulang request (retry, request template), sehingga header `traceparent` lama ikut terkirim dengan parent yang salah, dan modifikasi bersamaan bisa menjadi data race. `req.Clone(ctx)` menyalin header sebelum inject.

</details>

---

## Tebak Output

### Soal 1

```go
_, s := otel.Tracer("demo").Start(ctx, "x") // tidak ada SetTracerProvider
fmt.Println(s.SpanContext().IsValid(), s.SpanContext().TraceID(), s.IsRecording())
fmt.Println(otel.GetTextMapPropagator().Fields())
```

<details><summary>Lihat jawaban</summary>

```
false 00000000000000000000000000000000 false
[]
```

Tanpa SDK, tracer global no-op: span tidak valid dan tidak merekam. Propagator global default juga no-op (tidak punya field), sehingga tidak ada header yang di-inject.

</details>

### Soal 2

```go
_, s := tr.Start(ctx, "op")
s.RecordError(errors.New("koneksi ditolak"))
s.End()
// lihat span di SpanRecorder
fmt.Println(sr.Ended()[0].Status().Code, len(sr.Ended()[0].Events()))
```

<details><summary>Lihat jawaban</summary>

`Unset 1`

`RecordError` hanya menambah event `exception`. Span tetap tidak ditandai gagal sampai `SetStatus(codes.Error, ...)` dipanggil.

</details>

### Soal 3

```go
_, s := tr.Start(ctx, "op2")
s.SetStatus(codes.Ok, "abaikan")
s.SetStatus(codes.Error, "gagal")
s.End()
s.SetAttributes(attribute.Int("setelah_end", 1))
r := sr.Ended()[0]
fmt.Printf("%v %q %v\n", r.Status().Code, r.Status().Description, r.Attributes())
```

<details><summary>Lihat jawaban</summary>

```
Ok "" []
```

Prioritas status Ok > Error > Unset, jadi `Error` setelah `Ok` diabaikan. Deskripsi hanya disimpan untuk `Error`. Atribut setelah `End` diabaikan.

</details>

### Soal 4

```go
tp := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.NeverSample())))
c, s := tp.Tracer("x").Start(ctx, "root")
h := http.Header{}
propagation.TraceContext{}.Inject(c, propagation.HeaderCarrier(h))
fmt.Println(s.SpanContext().IsValid(), s.IsRecording(), h.Get("traceparent")[53:])
```

<details><summary>Lihat jawaban</summary>

`true false 00`

Span yang tidak di-sample tetap punya span context valid (trace ID dan span ID tetap dibuat) dan tetap dipropagasi, dengan flags `00`. Service hilir dengan `ParentBased` ikut tidak merekam.

</details>

### Soal 5

```go
ctx, root := tr.Start(ctx, "process")
ctx, v := tr.Start(ctx, "validate")
v.End()
_, s := tr.Start(ctx, "save")
s.End()
root.End()
// parent dari "save"?
```

<details><summary>Lihat jawaban</summary>

`validate`. Variabel `ctx` ditimpa oleh ctx milik `validate`, jadi `save` menjadi anaknya padahal `validate` sudah selesai. Untuk langkah berurutan, gunakan `_, v := tr.Start(ctx, "validate")`.

</details>

---

## Live Coding

### Instrumentasi fungsi repository yang memanggil database.

<details><summary>Lihat jawaban</summary>

```go
func (r *OrderRepo) Insert(ctx context.Context, o Order) (err error) {
    ctx, span := r.tracer.Start(ctx, "orders.insert",
        trace.WithSpanKind(trace.SpanKindClient),
        trace.WithAttributes(
            attribute.String("db.system", "postgresql"),
            attribute.String("db.operation.name", "INSERT"),
        ))
    defer func() {
        if err != nil {
            span.RecordError(err)
            span.SetStatus(codes.Error, err.Error())
        }
        span.End()
    }()

    _, err = r.db.ExecContext(ctx, `INSERT INTO orders (id, total) VALUES ($1, $2)`, o.ID, o.Total)
    return err
}
```

Yang dicari interviewer: ctx dari pemanggil diteruskan ke `ExecContext`, named return + `defer` sehingga semua jalur error tercatat, kind Client untuk panggilan ke DB, atribut semantic conventions, **tidak** memasukkan nilai parameter (data sensitif) ke atribut, dan nama span berkardinalitas rendah.

</details>

### Tulis middleware HTTP yang melanjutkan trace dari header dan membuat span server.

<details><summary>Lihat jawaban</summary>

```go
func Trace(tr trace.Tracer, prop propagation.TextMapPropagator, next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        ctx := prop.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
        ctx, span := tr.Start(ctx, r.Method,
            trace.WithSpanKind(trace.SpanKindServer),
            trace.WithAttributes(attribute.String("http.request.method", r.Method)))
        defer span.End()

        sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
        r2 := r.WithContext(ctx)
        next.ServeHTTP(sw, r2)

        if p := r2.Pattern; p != "" {
            if i := strings.IndexByte(p, ' '); i >= 0 {
                p = p[i+1:]
            }
            span.SetName(r.Method + " " + p)
            span.SetAttributes(attribute.String("http.route", p))
        }
        span.SetAttributes(attribute.Int("http.response.status_code", sw.code))
        if sw.code >= 500 {
            span.SetStatus(codes.Error, http.StatusText(sw.code))
        }
    })
}
```

Poin yang perlu disebut: Extract sebelum Start, ctx baru diteruskan ke handler, `Pattern` dibaca dari `r2` (request yang diteruskan ke mux), hanya 5xx yang error, dan di production biasanya memakai `otelhttp.NewHandler`.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Mekanisme, bukan merek.** "Span disimpan di `context.Context`, dipropagasi lewat header `traceparent`, dan sampled flag ikut terbawa" lebih meyakinkan daripada "kami pakai Datadog".
- **Disiplin context di Go.** Setiap fungsi I/O menerima `ctx`. Interviewer sering menyelipkan kode yang memakai `context.Background()` untuk melihat apakah kamu menangkapnya.
- **Biaya dan privasi.** Sampling, jumlah span, dan data sensitif di atribut.

**Red flag yang harus dihindari:**

- Tidak tahu bahwa `span.End()` wajib, atau tidak memakai `defer`.
- Mengira `RecordError` sudah menandai span gagal.
- Menandai 404 sebagai error di span server.
- Nama span berisi ID.
- Memakai `WithSyncer` di production atau lupa `Shutdown`.
- Tidak bisa menjelaskan isi `traceparent`.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari masalah: "Request lambat melewati 5 service; metrik hanya bilang p99 naik."
2. Jelaskan modelnya: trace ID per request, span per operasi, parent lewat ctx, propagasi lewat header.
3. Jelaskan setup: API di library, SDK di `main` (sampler `ParentBased`, batcher, propagator, resource, `Shutdown`).
4. Tutup dengan korelasi: `trace_id` di log, exemplar di metrik, sehingga tiga sinyal saling terhubung.

**Pertanyaan balik yang bagus:** "Strategi sampling kalian head atau tail, dan bagaimana memastikan trace error tidak terbuang?" Pertanyaan ini menunjukkan kamu memikirkan nilai data trace, bukan sekadar memasangnya.

# Interview: log/slog: Structured Logging & Handler Kustom

Pertanyaan logging jarang berdiri sendiri. Biasanya muncul di tengah diskusi system design ("bagaimana kamu men-debug request yang lambat di production?") atau code review ("apa yang salah dengan handler ini?"). Junior cukup tahu cara memakai `slog`. Senior diharapkan paham biaya logging, redaksi data, dan kontrak `Handler`. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa itu structured logging dan kenapa lebih baik dari log.Printf?

<details><summary>Lihat jawaban</summary>

Structured logging menulis log sebagai pesan + atribut key-value bertipe (misalnya JSON), bukan string bebas. Keuntungannya:

- Log aggregator bisa mengindeks field (`user_id`, `status`), sehingga query stabil tanpa regex.
- Tipe data terjaga (angka tetap angka), sehingga bisa diagregasi (rata-rata durasi, persentil).
- Pesan konstan bisa dihitung frekuensinya.

Poin plus: sebutkan disiplin yang menyertainya, yaitu pesan konstan, nama key konsisten lintas service, dan data sensitif tidak ikut.

</details>

### Jelaskan peran Logger, Handler, dan Record di slog.

<details><summary>Lihat jawaban</summary>

`Logger` adalah frontend: API (`Info`, `With`, `LogAttrs`), mengubah `...any` menjadi `Attr`, mengisi waktu dan PC, lalu memanggil handler. `Handler` adalah backend: `Enabled` (filter level), `Handle` (format & tulis), `WithAttrs`/`WithGroup` (atribut tetap dan namespace). `Record` adalah satu kejadian log yang dikirim dari Logger ke Handler.

Desain ini membuat semua kustomisasi (redaksi, trace ID, sampling, fan-out) bisa dilakukan dengan membungkus handler, seperti middleware HTTP.

</details>

### Kenapa ada LogAttrs kalau Info("msg", "k", v) sudah cukup?

<details><summary>Lihat jawaban</summary>

`Info(msg, args ...any)` harus memasukkan setiap nilai ke `interface{}`, yang sering berarti alokasi heap, lalu slog melakukan type switch untuk membuat `Attr`. `LogAttrs` menerima `Attr` bertipe langsung. Di Go 1.26, 3 atribut dari variabel: `Info` 3 alokasi, `LogAttrs` 0 alokasi. Bonusnya, `slog.Int("k", v)` tidak mungkin menghasilkan `!BADKEY`.

Pakai `LogAttrs` di hot path; di kode biasa, `Info` dengan key-value tetap boleh demi keterbacaan.

</details>

### Apakah log Debug yang dimatikan benar-benar gratis?

<details><summary>Lihat jawaban</summary>

Tidak. `Enabled` dicek di awal sehingga record tidak dibangun, tapi **argumen sudah dievaluasi** sebelum fungsi dipanggil. `logger.Debug("x", "dump", mahal())` tetap menjalankan `mahal()`, dan boxing ke `any` tetap terjadi. Solusi: `if logger.Enabled(ctx, slog.LevelDebug) { ... }`, atau bungkus nilai dengan `LogValuer` yang hanya di-resolve kalau log benar-benar ditulis.

</details>

### Bagaimana mencegah password atau token masuk ke log?

<details><summary>Lihat jawaban</summary>

Berlapis:

1. **Di tipe**: tipe sensitif mengimplementasikan `LogValuer` (`Secret` → `"[REDACTED]"`, `User` hanya menampilkan id). Ini default yang aman karena berlaku di mana pun nilai itu dilog.
2. **Di handler**: `ReplaceAttr` meredaksi key berbahaya (`password`, `authorization`). Ini jaring kedua, karena berbasis daftar hitam dan tidak dipanggil untuk atribut grup.
3. **Di proses**: review kode, jangan dump body/header mentah, dan pertimbangkan scanner di pipeline log.

Sebutkan juga celahnya: `fmt.Sprintf("%+v", user)` di pesan melewati `LogValuer` sepenuhnya.

</details>

### Bagaimana mengubah level log di production tanpa restart?

<details><summary>Lihat jawaban</summary>

Pakai `*slog.LevelVar` sebagai `HandlerOptions.Level`. Handler bawaan memanggil `Level()` setiap log, dan `LevelVar` memakai atomic, sehingga `lv.Set(slog.LevelDebug)` langsung berlaku dan aman dari banyak goroutine. Ekspos lewat endpoint admin (`lv.UnmarshalText` untuk parsing) atau sinyal (SIGUSR1). Endpoint wajib dilindungi, dan sebaiknya level dikembalikan otomatis setelah beberapa menit.

</details>

### Apa saja aturan yang harus dipatuhi Handler kustom?

<details><summary>Lihat jawaban</summary>

Dari dokumentasi `slog.Handler`:

- Abaikan `Time` yang zero dan `PC` yang nol.
- Resolve nilai Attr (`Value.Resolve()`) supaya `LogValuer` bekerja.
- Abaikan Attr kosong (`a.Equal(slog.Attr{})`).
- Grup dengan key kosong di-inline; grup tanpa anggota diabaikan.
- `WithGroup("")` mengembalikan receiver.
- Semua method bisa dipanggil bersamaan.

Plus kebiasaan praktis: wrapper harus membungkus ulang di `WithAttrs`/`WithGroup`, `WithAttrs` tidak boleh mengubah state handler asal (aliasing), mutex dibagi lewat pointer, dan satu `Write` per record. Uji dengan `testing/slogtest`.

</details>

### Kenapa handler bawaan tidak menulis request ID dari context, dan bagaimana solusinya?

<details><summary>Lihat jawaban</summary>

`TextHandler`/`JSONHandler` sengaja mengabaikan `ctx` karena slog tidak tahu key context apa yang kamu pakai. Solusinya wrapper handler yang membaca `ctx.Value(...)` di `Handle` lalu `r.AddAttrs(...)`, dengan disiplin memanggil varian `InfoContext`/`ErrorContext`. Alternatifnya logger turunan dengan `With` yang disimpan di context atau dioper eksplisit. Trace ID OpenTelemetry memakai pola yang sama.

</details>

---

## Tebak Output

Semua contoh memakai `JSONHandler` tanpa kolom `time`.

### Soal 1

```go
js.With("a", 1).WithGroup("g").With("b", 2).Info("m", "c", 3)
```

<details><summary>Lihat jawaban</summary>

```
{"level":"INFO","msg":"m","a":1,"g":{"b":2,"c":3}}
```

Atribut sebelum `WithGroup` tetap di luar. Semua sesudahnya, termasuk atribut record, masuk ke grup `g`.

</details>

### Soal 2

```go
js.With("user", "a").Info("dup", "user", "b")
js.Info("z", 42, "v")
```

<details><summary>Lihat jawaban</summary>

```
{"level":"INFO","msg":"dup","user":"a","user":"b"}
{"level":"INFO","msg":"z","!BADKEY":42,"!BADKEY":"v"}
```

slog tidak mendeduplikasi key. `42` bukan string atau Attr, jadi dianggap value tanpa key (`!BADKEY`), begitu juga `"v"` yang tersisa. `go vet` menandai baris kedua.

</details>

### Soal 3

```go
var calls, lvCalls int
func mahal() string { calls++; return "dump" }
type Lazy struct{}
func (Lazy) LogValue() slog.Value { lvCalls++; return slog.StringValue("dump") }

l := slog.New(slog.NewJSONHandler(os.Stdout, nil)) // level Info
l.Debug("a", "x", mahal())
l.Debug("b", "x", Lazy{})
fmt.Println(calls, lvCalls)
```

<details><summary>Lihat jawaban</summary>

`1 0`

`mahal()` dievaluasi sebagai argumen sebelum `Debug` dipanggil, walau log-nya dibuang. `LogValue()` baru dipanggil saat handler menulis atribut, jadi tidak pernah dipanggil untuk log yang dimatikan.

</details>

### Soal 4

```go
fmt.Println(slog.LevelDebug, slog.LevelInfo+1, slog.LevelWarn+2, slog.Level(-8))
```

<details><summary>Lihat jawaban</summary>

`DEBUG INFO+1 WARN+2 DEBUG-4`

Level adalah int (Debug -4, Info 0, Warn 4, Error 8). Nilai di antaranya dicetak relatif terhadap level bawaan terdekat di bawahnya (atau Debug untuk yang lebih kecil).

</details>

### Soal 5

```go
// BadCtxHandler: Handle menambah request_id dari ctx,
// tapi WithAttrs mengembalikan h.inner.WithAttrs(as)
l := slog.New(BadCtxHandler{slog.NewJSONHandler(os.Stdout, opts)})
l.InfoContext(ctx, "langsung")
l.With("user", "andi").InfoContext(ctx, "setelah With")
```

<details><summary>Lihat jawaban</summary>

```
{"level":"INFO","msg":"langsung","request_id":"r-1"}
{"level":"INFO","msg":"setelah With","user":"andi"}
```

Setelah `With`, logger memegang handler dalam (`JSONHandler`) tanpa wrapper, jadi `request_id` hilang. Perbaikan: `return BadCtxHandler{h.inner.WithAttrs(as)}`, sama untuk `WithGroup`.

</details>

---

## Live Coding

### Tulis middleware HTTP yang membuat logger per request dan mencatat akses (method, path, status, durasi).

<details><summary>Lihat jawaban</summary>

```go
type statusRecorder struct {
    http.ResponseWriter
    status int
}

func (r *statusRecorder) WriteHeader(code int) {
    r.status = code
    r.ResponseWriter.WriteHeader(code)
}

func AccessLog(base *slog.Logger, next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        id := r.Header.Get("X-Request-ID")
        if id == "" || len(id) > 64 {
            id = rand.Text() // Go 1.24+, crypto/rand
        }
        ctx := WithRequestID(r.Context(), id)
        w.Header().Set("X-Request-ID", id)

        rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
        start := time.Now()
        next.ServeHTTP(rec, r.WithContext(ctx))

        level := slog.LevelInfo
        if rec.status >= 500 {
            level = slog.LevelError
        }
        base.LogAttrs(ctx, level, "http request",
            slog.String("method", r.Method),
            slog.String("path", r.URL.Path),
            slog.Int("status", rec.status),
            slog.Duration("durasi", time.Since(start)),
        )
    })
}
```

Yang dicari interviewer:

- Request ID dari header divalidasi (panjang), di-generate bila kosong, dan dikembalikan ke klien.
- Status ditangkap lewat wrapper `ResponseWriter` (default 200 kalau handler tidak memanggil `WriteHeader`).
- Level mengikuti status; `LogAttrs` dengan Attr bertipe.
- Poin plus: sebutkan bahwa wrapper ini menyembunyikan `http.Flusher`, dan solusinya `http.ResponseController` atau method `Unwrap()`.

</details>

### Tulis handler wrapper yang meneruskan record ke dua handler (fan-out), seperti sebelum ada slog.MultiHandler.

<details><summary>Lihat jawaban</summary>

```go
type fanout []slog.Handler

func (f fanout) Enabled(ctx context.Context, l slog.Level) bool {
    for _, h := range f {
        if h.Enabled(ctx, l) {
            return true
        }
    }
    return false
}

func (f fanout) Handle(ctx context.Context, r slog.Record) error {
    var errs []error
    for _, h := range f {
        if h.Enabled(ctx, r.Level) {
            errs = append(errs, h.Handle(ctx, r.Clone()))
        }
    }
    return errors.Join(errs...)
}

func (f fanout) WithAttrs(as []slog.Attr) slog.Handler {
    out := make(fanout, len(f))
    for i, h := range f {
        out[i] = h.WithAttrs(slices.Clone(as))
    }
    return out
}

func (f fanout) WithGroup(name string) slog.Handler {
    if name == "" {
        return f
    }
    out := make(fanout, len(f))
    for i, h := range f {
        out[i] = h.WithGroup(name)
    }
    return out
}
```

Poin penting: `Enabled` true bila **salah satu** handler mau; `Handle` mengecek lagi per handler; `r.Clone()` karena handler boleh memodifikasi record (mis. `AddAttrs`); `WithAttrs` membuat slice baru (handler "memiliki" slice yang diberikan); error digabung dengan `errors.Join`. Lalu sebutkan bahwa Go 1.26 sudah menyediakan `slog.NewMultiHandler`.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Logging sebagai bagian dari operasional**, bukan sekadar `Printf`. Kaitkan dengan pertanyaan nyata: "bagaimana mencari semua log satu request?" → request ID; "kenapa tagihan log naik 3×?" → log di loop, Debug menyala.
- **Kesadaran keamanan**: menyebut PII dan secret tanpa ditanya adalah sinyal senior.
- **Paham biaya**: alokasi, evaluasi argumen, I/O. Lebih baik lagi kalau bisa bilang "saya ukur dengan `AllocsPerRun`/benchmark", bukan menebak.

**Red flag yang harus dihindari:**

- Log-and-return di setiap lapisan sehingga satu error tercatat berkali-kali.
- Menaruh data di pesan (`"user 42 gagal login"`) alih-alih atribut.
- Menganggap log Debug yang dimatikan "gratis".
- Handler kustom yang `WithAttrs`-nya mengembalikan handler dalam, atau memakai mutex per salinan.
- Me-log seluruh request body atau header `Authorization` "untuk debugging".

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari tujuan: "Log harus bisa di-query dan dikorelasikan per request."
2. Jelaskan alatnya: `JSONHandler`, atribut konsisten, `With`/context handler untuk request ID.
3. Tunjukkan risiko dan mitigasi: PII → `LogValuer` + `ReplaceAttr`; biaya → `LogAttrs` + `Enabled`; volume → level dinamis dan sampling.
4. Tutup dengan hubungan ke observability lain: log untuk detail kejadian, metrics untuk tren, trace untuk alur antar service, dan trace ID di log sebagai penghubungnya.

**Pertanyaan balik yang bagus:** "Berapa lama log disimpan, dan siapa saja yang punya akses ke sana?" Jawabannya menentukan seberapa ketat redaksi yang dibutuhkan, dan pertanyaan ini menunjukkan kamu memikirkan data, bukan hanya kode.

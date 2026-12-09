# log/slog: Structured Logging & Handler Kustom

Hampir semua service Go yang kamu tulis pasti punya `log.Printf("gagal: %v", err)` di suatu tempat. Itu cukup selama log dibaca manusia di terminal. Masalahnya muncul di production: log dari puluhan instance masuk ke satu sistem (Loki, Elasticsearch, CloudWatch, Datadog), dan kamu perlu menjawab pertanyaan seperti "tampilkan semua error untuk `user_id=42` di 10 menit terakhir" atau "berapa request yang `status=500` dari endpoint `/checkout`". Dengan teks bebas, jawabannya regex yang rapuh. Dengan **structured logging**, jawabannya query biasa.

Sejak Go 1.21, standard library punya `log/slog` untuk ini. Topik ini membahasnya dari pemakaian sehari-hari sampai menulis `Handler` sendiri dengan benar, karena di situlah kebanyakan bug logging production bersembunyi.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan beda `log.Printf` dan log terstruktur, dan kapan memilih `TextHandler` atau `JSONHandler`.
- **(Dasar)** Menulis log dengan pasangan key-value, `slog.Group`, dan level yang tepat.
- **(Dasar)** Membuat logger per-request dengan `With` supaya `request_id` selalu ikut.
- Menyembunyikan data sensitif (password, token) dengan `LogValuer` dan `ReplaceAttr`.
- Mengubah level log saat program berjalan dengan `LevelVar`.
- Menulis `Handler` kustom yang benar: `Enabled`, `Handle`, `WithAttrs`, `WithGroup`, dan aman dipakai banyak goroutine.
- Mengambil data dari `context.Context` (request ID, trace ID) secara otomatis di setiap log.
- Mengukur dan menekan biaya logging di hot path.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: catatan bebas vs formulir

Bayangkan resepsionis hotel yang mencatat tamu. Resepsionis A menulis bebas di buku: *"Pak Andi datang jam 3, kamar 204, bayar tunai."* Resepsionis B mengisi **formulir** dengan kolom tetap: `nama=Andi`, `jam=15:00`, `kamar=204`, `bayar=tunai`.

Keduanya sama-sama bisa dibaca manusia. Tapi ketika manajer bertanya "berapa tamu yang bayar tunai bulan ini?", buku resepsionis A harus dibaca satu per satu, sedangkan formulir resepsionis B tinggal dihitung per kolom.

- `log.Printf` adalah catatan bebas: satu string.
- `slog` adalah formulir: **pesan** singkat + **atribut** berupa pasangan key-value.

### Log pertama dengan slog

```go
log.Printf("login gagal user=%s ip=%s", "andi", "10.0.0.1")

text := slog.New(slog.NewTextHandler(os.Stdout, nil))
text.Info("login gagal", "user", "andi", "ip", "10.0.0.1")

js := slog.New(slog.NewJSONHandler(os.Stdout, nil))
js.Info("login gagal", "user", "andi", "ip", "10.0.0.1")
```

Output (kolom `time` dihilangkan di semua contoh topik ini supaya ringkas; caranya dijelaskan di bagian ReplaceAttr):

```
login gagal user=andi ip=10.0.0.1
level=INFO msg="login gagal" user=andi ip=10.0.0.1
{"level":"INFO","msg":"login gagal","user":"andi","ip":"10.0.0.1"}
```

Polanya: `logger.Info(pesan, key1, value1, key2, value2, ...)`. Argumen setelah pesan dibaca **berpasangan**.

Tiga bagian penting:

1. **`*slog.Logger`**: yang kamu panggil (`Info`, `Error`, ...).
2. **Handler**: yang memutuskan *bagaimana* dan *ke mana* log ditulis. `TextHandler` menulis `key=value` (enak dibaca di terminal), `JSONHandler` menulis satu objek JSON per baris (enak diproses mesin).
3. **Atribut**: pasangan key-value yang menjadi "kolom formulir".

Aturan praktis: **JSON di production** (log aggregator bisa mem-parse-nya tanpa konfigurasi), **Text di development lokal**.

### Level: seberapa penting log ini

slog punya empat level bawaan:

| Level | Kapan dipakai | Contoh |
|---|---|---|
| `Debug` | Detail untuk developer, biasanya dimatikan di production | isi query, hasil cache hit/miss |
| `Info` | Kejadian normal yang perlu tercatat | server start, order dibuat |
| `Warn` | Ada yang janggal tapi masih jalan | retry ke-2, disk 90% |
| `Error` | Operasi gagal dan butuh perhatian | query gagal, panic di-recover |

Handler hanya menulis log dengan level **sama atau lebih tinggi** dari level minimumnya. Defaultnya `Info`, jadi `Debug` tidak muncul:

```go
js.Debug("tidak muncul")
js.Warn("disk", "pakai_persen", 91.5, "ok", false, "durasi", 1500*time.Millisecond)
```

Output:

```
{"level":"WARN","msg":"disk","pakai_persen":91.5,"ok":false,"durasi":1500000000}
```

Perhatikan tipe datanya ikut terjaga: angka tetap angka, bool tetap bool. `time.Duration` di JSON ditulis sebagai nanodetik (di `TextHandler` ditulis `1.5s`).

Untuk mengatur level minimum, pakai `HandlerOptions`:

```go
h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
```

### With: logger yang "ingat" atribut

Di handler HTTP, kamu ingin setiap log membawa `request_id` dan `method`. Daripada menulisnya berulang kali, buat logger turunan dengan `With`:

```go
reqLog := js.With("request_id", "r-42", "method", "GET")
reqLog.Info("mulai")
reqLog.Info("selesai", "status", 200)
```

Output:

```
{"level":"INFO","msg":"mulai","request_id":"r-42","method":"GET"}
{"level":"INFO","msg":"selesai","request_id":"r-42","method":"GET","status":200}
```

`With` **tidak mengubah** `js`. Ia mengembalikan logger baru. Jadi aman membuat satu logger turunan per request.

### Group: atribut bersarang

```go
js.Info("order", slog.Group("user", "id", 7, "plan", "pro"), slog.Int("total", 150000))
text.Info("order", slog.Group("user", "id", 7, "plan", "pro"), slog.Int("total", 150000))
```

Output:

```
{"level":"INFO","msg":"order","user":{"id":7,"plan":"pro"},"total":150000}
level=INFO msg=order user.id=7 user.plan=pro total=150000
```

JSON membuatnya objek bersarang. Text membuatnya `user.id`. Di sini juga terlihat bentuk kedua menulis atribut: `slog.Int("total", 150000)`. Ini disebut **Attr** bertipe; kita bahas kenapa ia lebih baik di Pendalaman.

### Jangan lupa: argumen harus berpasangan

```go
js.Info("x", "user")       // lupa value
js.Info("y", "a", 1, "b")  // value terakhir hilang
```

Output:

```
{"level":"INFO","msg":"x","!BADKEY":"user"}
{"level":"INFO","msg":"y","a":1,"!BADKEY":"b"}
```

slog tidak panic, tapi menulis key aneh `!BADKEY`. Kabar baiknya, `go vet` menangkap ini sebelum kode jalan:

```
call to slog.Logger.Info missing a final value
```

### Data sensitif jangan sampai masuk log

```go
type User struct{ Email, Password string }
js.Info("bocor", "user", User{"andi@x.com", "rahasia"})
```

Output:

```
{"level":"INFO","msg":"bocor","user":{"Email":"andi@x.com","Password":"rahasia"}}
```

Password-nya tercetak. Log biasanya disimpan lama dan bisa dibaca banyak orang (tim ops, vendor monitoring), jadi ini kebocoran data sungguhan. slog punya mekanisme untuk mencegahnya, yaitu `LogValuer`. Caranya ada di Pendalaman bagian 6.

### Logger default dan log lama

Paket `slog` punya logger global: `slog.Info(...)`, `slog.Error(...)`. Kamu bisa menggantinya sekali di `main`:

```go
slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
log.Printf("dari log lama %d", 1)
slog.Info("dari slog")
```

Output:

```
{"level":"INFO","msg":"dari log lama 1"}
{"level":"INFO","msg":"dari slog"}
```

Bonusnya: `log.Printf` dari library lama ikut keluar sebagai JSON.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Structured logging** | Log berupa pesan + atribut key-value yang bisa di-query, bukan string bebas. |
| **Logger** (`*slog.Logger`) | Objek yang kamu panggil. Ia membuat `Record` lalu menyerahkannya ke Handler. |
| **Handler** | Interface yang menentukan format dan tujuan log (`TextHandler`, `JSONHandler`, atau buatanmu). |
| **Record** | Satu kejadian log: waktu, level, pesan, dan atribut. |
| **Attr** | Satu pasangan key-value (`slog.String("user", "andi")`). |
| **Group** | Kumpulan Attr di bawah satu nama (`user.id`, `user.plan`). |
| **Level** | Tingkat kepentingan: Debug (-4), Info (0), Warn (4), Error (8). |
| **LevelVar** | Level yang bisa diubah saat program berjalan, aman untuk banyak goroutine. |
| **LogValuer** | Interface dengan method `LogValue()`; tipe yang mengimplementasikannya menentukan sendiri bagaimana ia muncul di log. |
| **Redaksi** | Menyembunyikan data sensitif, misalnya mengganti token dengan `[REDACTED]`. |
| **Log aggregator** | Sistem yang mengumpulkan log dari banyak service agar bisa dicari (Loki, ELK, CloudWatch). |
| **Request ID / correlation ID** | ID unik per request untuk menyatukan semua log dari request yang sama. |
| **Hot path** | Bagian kode yang dipanggil sangat sering. Biaya kecil di sana jadi besar. |
| **PII** | *Personally Identifiable Information*: data yang bisa mengidentifikasi orang (email, NIK, nomor HP). |

### Cek pemahaman

**1.** Apa output `js.Info("bayar", "amount", 5000, "ok", true)` dengan `JSONHandler`? Apakah `amount` ditulis sebagai string?

<details><summary>Jawaban</summary>

`{"level":"INFO","msg":"bayar","amount":5000,"ok":true}` (ditambah `time`). Tipe terjaga: `amount` angka, `ok` boolean. Ini salah satu kelebihan dibanding `Printf`, yang mengubah semuanya jadi teks.

</details>

**2.** Handler dibuat dengan `HandlerOptions{Level: slog.LevelWarn}`. Log mana yang muncul: `Debug`, `Info`, `Warn`, `Error`?

<details><summary>Jawaban</summary>

Hanya `Warn` dan `Error`. Handler menulis level yang sama atau lebih tinggi dari minimumnya.

</details>

**3.** `base := slog.New(h); l := base.With("a", 1); base.Info("x")`. Apakah log dari `base` membawa `a=1`?

<details><summary>Jawaban</summary>

Tidak. `With` mengembalikan logger **baru**; `base` tidak berubah. Hanya log lewat `l` yang membawa `a=1`.

</details>

**4.** Kamu melihat `"!BADKEY"` di log production. Apa penyebabnya dan bagaimana mencegahnya?

<details><summary>Jawaban</summary>

Ada argumen key-value yang tidak berpasangan (misalnya value terlupa, atau value ditulis tanpa key). Cegah dengan menjalankan `go vet` di CI, atau pakai Attr bertipe seperti `slog.String(...)`, `slog.Int(...)` yang tidak mungkin salah pasang.

</details>

**5.** Kenapa production biasanya memakai `JSONHandler`, bukan `TextHandler`?

<details><summary>Jawaban</summary>

Log aggregator bisa mem-parse JSON tanpa aturan parsing khusus, termasuk tipe data dan atribut bersarang. Format text lebih nyaman dibaca manusia, tapi parsing-nya lebih rapuh (quoting, spasi, grup).

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa structured logging

Bandingkan dua baris ini di sistem dengan 2 juta log per jam:

```
2026/12/09 10:00:01 order 9812 gagal untuk user 42: timeout setelah 3s
{"time":"...","level":"ERROR","msg":"order gagal","order_id":9812,"user_id":42,"err":"timeout","durasi_ms":3000}
```

Dengan baris pertama, pertanyaan "rata-rata durasi order yang gagal karena timeout" butuh regex yang harus ikut diubah setiap kali seseorang mengedit kalimatnya. Dengan baris kedua, aggregator mengindeks `user_id`, `err`, dan `durasi_ms` sebagai field, sehingga query-nya stabil.

Prinsip desain yang mengikuti dari sini:

- **Pesan konstan, data di atribut.** `"order gagal"` selalu sama. Data yang berubah-ubah masuk ke atribut. Pesan konstan juga bisa dihitung ("berapa kali `order gagal` per menit") tanpa regex.
- **Nama key konsisten di seluruh service.** Kalau satu service menulis `user_id` dan yang lain `userId`, query lintas service jadi menyakitkan. Sepakati konvensinya (misalnya snake_case) dan jadikan konstanta.
- **Log adalah data, bukan cerita.** Tulis sesuatu yang bisa di-filter, bukan paragraf.

---

## 2. Arsitektur: Logger → Record → Handler

```
 kode kamu                    slog                          Handler
 ─────────                    ────                          ───────
 logger.Info("x", "a", 1)
        │
        ▼
 ┌───────────────┐   1. Enabled(ctx, INFO)?  ───────────►  ┌──────────────────┐
 │ *slog.Logger  │   ◄──────────── false → selesai, murah  │ Enabled          │
 │  handler ─────┼─┐                                       │                  │
 └───────────────┘ │ 2. true → bangun Record               │                  │
                   │    {Time, Level, Msg, PC, attrs...}   │                  │
                   └──► 3. Handle(ctx, record) ──────────► │ Handle → io.Writer│
                                                           └──────────────────┘
 logger.With("k", v)   ────────────────────────────────►    WithAttrs([k=v]) → Handler baru
 logger.WithGroup("g") ────────────────────────────────►    WithGroup("g")   → Handler baru
```

Pembagian tugasnya:

- **`Logger`** adalah *frontend*: API yang enak dipakai (`Info`, `With`, `LogAttrs`), mengubah argumen `...any` menjadi `Attr`, mengisi waktu dan lokasi pemanggil, lalu memanggil handler. Logger sendiri hanyalah struct berisi satu field `handler`.
- **`Handler`** adalah *backend*: memutuskan apakah log ditulis (`Enabled`), memformat dan menulisnya (`Handle`), serta menyimpan atribut/grup tetap (`WithAttrs`, `WithGroup`).
- **`Record`** adalah satu kejadian log yang mengalir di antara keduanya.

Konsekuensi penting: **semua perilaku menarik ada di Handler.** Redaksi, sampling, menambah trace ID, mengirim ke dua tujuan, semuanya dilakukan dengan membungkus handler (pola *middleware*, sama seperti `http.Handler`).

Interface-nya:

```go
type Handler interface {
    Enabled(context.Context, Level) bool
    Handle(context.Context, Record) error
    WithAttrs(attrs []Attr) Handler
    WithGroup(name string) Handler
}
```

---

## 3. Attr, Value, dan Kind

`Attr` adalah `{Key string; Value slog.Value}`. `slog.Value` bukan sekadar `any`: ia struct kecil yang bisa menyimpan angka, bool, durasi, dan waktu **tanpa alokasi heap**, dan hanya memakai `any` untuk tipe lain.

```go
slog.String("user", "andi")     // KindString
slog.Int("status", 200)         // KindInt64
slog.Bool("cache_hit", true)    // KindBool
slog.Duration("lat", d)         // KindDuration
slog.Time("at", t)              // KindTime
slog.Any("err", err)            // KindAny (atau KindLogValuer kalau tipe itu LogValuer)
slog.Group("user", "id", 7)     // KindGroup
```

Saat kamu menulis `logger.Info("x", "status", 200)`, slog mengubah pasangan `"status", 200` menjadi `slog.Int("status", 200)` dengan *type switch*. Hasil akhirnya sama, tapi ada biaya di tengah jalan: nilai `200` harus dimasukkan ke `any` dulu (variadic `...any`), dan itu bisa berarti alokasi.

Cara handler bawaan menampilkan beberapa tipe (sudah dijalankan di Go 1.26):

```go
text.Info("q", "durasi", 1500*time.Millisecond, "kosong", "", "spasi", "a b", "kutip", `x"y`)
js.Info("q", "t", time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), "nil", nil, "bytes", []byte("hi"), "m", map[string]int{"a": 1})
```

```
level=INFO msg=q durasi=1.5s kosong="" spasi="a b" kutip="x\"y"
{"level":"INFO","msg":"q","t":"2026-01-02T03:04:05Z","nil":null,"bytes":"aGk=","m":{"a":1}}
```

Catatan: `[]byte` di JSON menjadi base64 (perilaku `encoding/json`), dan nilai `KindAny` di JSON di-marshal dengan `encoding/json`. Di `TextHandler`, nilai `KindAny` dicetak dengan `fmt` (`%+v`), yang mencetak **semua field struct**, termasuk yang sensitif.

### error

```go
err := fmt.Errorf("query user: %w", errors.New("connection refused"))
js.Error("gagal", "err", err)
```

```
{"level":"ERROR","msg":"gagal","err":"query user: connection refused"}
```

Handler bawaan memanggil `err.Error()`. Konvensi umum: key `"err"` atau `"error"`, dan pilih satu untuk seluruh codebase.

---

## 4. Biaya logging: ukur, jangan menebak

Logging terlihat gratis sampai profiler menunjukkan 15% CPU habis di `encoding/json` dan alokasi log. Angka di bawah ini diukur dengan `testing.AllocsPerRun` di Go 1.26 (darwin/arm64), logger `JSONHandler` ke writer yang membuang output, nilai berasal dari **variabel** (bukan konstanta):

| Panggilan | Alokasi per log |
|---|---|
| `l.Info("x", "a", n, "b", s, "c", n)` (3 pasang `...any`) | 3 |
| `l.LogAttrs(ctx, slog.LevelInfo, "x", slog.Int("a", n), slog.String("b", s), slog.Int("c", n))` | 0 |
| `l.Info` dengan 8 pasang | 9 |
| `l.LogAttrs` dengan 8 Attr | 1 |
| `l.Debug("x", "a", n, "b", s)` saat Debug **mati** | 2 |
| `l.Debug(fmt.Sprintf("x %d", 1))` saat Debug **mati** | 1 |
| `l.With("a", n)` | 7 |

Yang bisa dipetik:

1. **`LogAttrs` menghindari boxing ke `any`.** Di hot path, pakai `LogAttrs` dengan Attr bertipe. `Record` menyimpan 5 atribut pertama secara inline; lebih dari itu butuh alokasi slice tambahan (8 Attr → 1 alokasi).
2. **Log yang dimatikan tetap punya biaya**, karena argumen dievaluasi *sebelum* `Debug` dipanggil. `fmt.Sprintf` di argumen tetap jalan walau Debug mati. Untuk kerja mahal, cek dulu:

   ```go
   if logger.Enabled(ctx, slog.LevelDebug) {
       logger.Debug("payload", "dump", dumpPayload(req)) // hanya dihitung bila perlu
   }
   ```

   Atau bungkus nilai mahal dengan `LogValuer` (bagian 6): `LogValue()` hanya dipanggil kalau log benar-benar ditulis.
3. **`With` itu mahal sekali, murah berkali-kali.** Handler bawaan mem-*preformat* atribut `With` menjadi byte saat `With` dipanggil, jadi setiap log berikutnya tinggal menyalin byte itu. Membuat logger per request (sekali) lalu log 5 kali itu bagus. Membuat `With` di dalam loop per item itu boros.
4. **Jangan log di loop ketat.** Satu log per item untuk 10.000 item adalah 10.000 baris, 10.000 kali I/O, dan tagihan log aggregator. Ringkas: satu log di akhir dengan `processed=10000 failed=3`.

---

## 5. With dan WithGroup: preformat dan urutan

`With` dan `WithGroup` bisa dikombinasikan, dan urutannya berpengaruh:

```go
js.With("a", 1).WithGroup("g").With("b", 2).Info("m", "c", 3)
js.WithGroup("empty").Info("tanpa attr")
```

```
{"level":"INFO","msg":"m","a":1,"g":{"b":2,"c":3}}
{"level":"INFO","msg":"tanpa attr"}
```

- Atribut yang ditambahkan **sebelum** `WithGroup("g")` tetap di luar grup.
- Atribut **sesudahnya**, termasuk atribut di record, masuk ke grup `g`.
- Grup yang tidak punya atribut sama sekali **tidak ditulis** (bukan `"empty":{}`).

`WithGroup` berguna saat sebuah library menerima logger dari pemanggil dan ingin semua atributnya terkurung di namespace sendiri, misalnya `logger.WithGroup("http")` sehingga `status` dari library HTTP tidak bentrok dengan `status` milik domain.

### Jebakan: key duplikat

```go
js.With("user", "a").Info("dup", "user", "b")
```

```
{"level":"INFO","msg":"dup","user":"a","user":"b"}
```

slog **tidak** mendeduplikasi key. JSON dengan key ganda itu sah secara sintaks tapi perilakunya tergantung parser: kebanyakan mengambil yang terakhir, sebagian yang pertama. Akibatnya dashboard bisa menampilkan nilai yang berbeda dari yang kamu kira. Cegah dengan konvensi: atribut "konteks" (request_id, user_id) hanya ditambah di satu tempat, atau beri namespace lewat `WithGroup`.

---

## 6. LogValuer dan redaksi data sensitif

`LogValuer` adalah interface satu method:

```go
type LogValuer interface {
    LogValue() slog.Value
}
```

Kalau sebuah nilai mengimplementasikannya, handler memanggil `LogValue()` dan memakai hasilnya. Ini memberi **tipe** kendali penuh atas bagaimana ia muncul di log, di mana pun ia dilog.

```go
type Secret string

func (Secret) LogValue() slog.Value { return slog.StringValue("[REDACTED]") }

type User struct {
    ID       int
    Email    string
    Password string
}

func (u User) LogValue() slog.Value {
    return slog.GroupValue(slog.Int("id", u.ID), slog.String("email", u.Email))
}

js.Info("login", "user", User{7, "andi@x.com", "rahasia"}, "token", Secret("abc123"))
```

```
{"level":"INFO","msg":"login","user":{"id":7,"email":"andi@x.com"},"token":"[REDACTED]"}
```

Kenapa pendekatan "di tipe" lebih kuat daripada "ingat untuk tidak me-log password":

- **Default aman.** Developer baru yang menulis `logger.Info("debug", "user", u)` tidak bisa membocorkan password, karena yang menentukan tampilannya adalah tipe `User`.
- **Lazy.** `LogValue()` hanya dipanggil kalau log benar-benar ditulis (setelah `Enabled` true). Ini juga trik untuk nilai yang mahal dihitung.
- **Berlaku di semua handler**, termasuk handler kustom, asalkan handler itu memanggil `Value.Resolve()` (aturan dari dokumentasi `Handler`).

Hati-hati: `LogValuer` hanya bekerja kalau nilainya masuk ke slog **sebagai nilai**. Kode seperti ini tetap bocor:

```go
logger.Info(fmt.Sprintf("user login: %+v", u)) // fmt tidak tahu LogValuer
logger.Info("x", "user", &u)                   // *User: method set pointer juga punya LogValue → aman
logger.Info("x", "raw", string(secret))        // dikonversi ke string biasa → bocor
```

Untuk tipe `Secret` yang sering dipakai, pertimbangkan juga mengimplementasikan `String()` dan `MarshalJSON()` yang meredaksi, supaya `fmt` dan `encoding/json` ikut aman.

### ReplaceAttr: jaring pengaman di handler

`HandlerOptions.ReplaceAttr` dipanggil untuk **setiap atribut non-grup** sebelum ditulis, termasuk atribut bawaan `time`, `level`, `msg`, `source`. Kembalikan Attr kosong untuk membuangnya.

```go
func noTime(groups []string, a slog.Attr) slog.Attr {
    if a.Key == slog.TimeKey && len(groups) == 0 {
        return slog.Attr{} // buang kolom time (dipakai di contoh-contoh topik ini)
    }
    return a
}
```

Untuk redaksi berdasarkan nama key:

```go
sensitive := map[string]bool{"password": true, "token": true, "authorization": true}
opts := &slog.HandlerOptions{
    ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
        if sensitive[strings.ToLower(a.Key)] {
            return slog.String(a.Key, "[REDACTED]")
        }
        return a
    },
}
```

Batasan yang perlu diketahui (dari dokumentasi `HandlerOptions`):

- `ReplaceAttr` **tidak dipanggil untuk atribut grup**, hanya isinya. Grup bernama `password` berisi `{hash, salt}` tidak akan teredaksi berdasarkan namanya.
- Ia dipanggil **setelah** `LogValuer` di-resolve.
- Argumen `groups` menunjukkan grup yang sedang terbuka; jangan disimpan atau diubah.
- Redaksi berdasarkan key adalah *daftar hitam*. Key baru seperti `api_secret` lolos. Karena itu, **lapisan utamanya tetap tipe (`LogValuer`)**; `ReplaceAttr` adalah jaring kedua.

---

## 7. Level dinamis dengan LevelVar

Level adalah `int`: Debug = -4, Info = 0, Warn = 4, Error = 8. Jaraknya 4 supaya ada ruang untuk level kustom di antaranya.

```go
fmt.Println(slog.LevelDebug, slog.LevelInfo+1, slog.LevelWarn+2, slog.Level(-8))
```

```
DEBUG INFO+1 WARN+2 DEBUG-4
```

`HandlerOptions.Level` bertipe `Leveler` (interface dengan method `Level()`), dan handler bawaan memanggilnya **setiap kali** ada log. `*slog.LevelVar` mengimplementasikannya dengan atomic, jadi bisa diubah saat program berjalan tanpa membuat logger baru:

```go
var lv slog.LevelVar // zero value = Info
l := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: &lv}))
l.Debug("debug 1")      // tidak muncul
lv.Set(slog.LevelDebug)
l.Debug("debug 2")      // muncul
```

```
level=DEBUG msg="debug 2"
```

`LevelVar` juga bisa di-parse dari teks (cocok untuk env var atau endpoint admin), tidak peka huruf besar/kecil:

```go
var lv2 slog.LevelVar
fmt.Println(lv2.UnmarshalText([]byte("warn")), lv2.Level())
fmt.Println(lv2.UnmarshalText([]byte("verbose")))
```

```
<nil> WARN
slog: level string "verbose": unknown name
```

Skenario production: ada insiden, kamu butuh log Debug dari satu instance selama 5 menit tanpa redeploy. Endpoint admin `PUT /admin/log-level` dengan body `DEBUG` memanggil `lv.UnmarshalText`. **Endpoint ini wajib dilindungi** (port internal atau autentikasi), karena siapa pun yang bisa menyalakan Debug bisa membanjiri disk dan, kalau ada log Debug yang ceroboh, membaca data sensitif.

Pola tambahan yang sering dipakai: kembalikan level ke semula secara otomatis setelah beberapa menit (`time.AfterFunc`), supaya tidak ada yang lupa mematikannya.

---

## 8. Menulis Handler kustom dengan benar

Membungkus handler yang sudah ada (wrapper) cukup untuk kebanyakan kebutuhan. Tapi kamu perlu memahami kontraknya, karena kesalahan kecil di `WithAttrs`/`WithGroup` menghasilkan bug yang hanya muncul di sebagian log.

### Aturan dari dokumentasi `Handler`

`Handle` yang menghasilkan output harus:

1. Mengabaikan `r.Time` kalau zero.
2. Mengabaikan `r.PC` kalau nol.
3. Me-**resolve** nilai Attr (`a.Value = a.Value.Resolve()`) supaya `LogValuer` bekerja.
4. Mengabaikan Attr yang key dan value-nya zero (`a.Equal(slog.Attr{})`).
5. Grup dengan key kosong: **inline**-kan isinya.
6. Grup tanpa Attr: **abaikan**, meski key-nya tidak kosong.

Selain itu: `WithGroup("")` harus mengembalikan receiver apa adanya, dan **semua method bisa dipanggil bersamaan dari banyak goroutine**.

### Bug paling sering: wrapper yang "hilang" setelah With

Handler ini menambahkan `request_id` dari context, tapi `WithAttrs`/`WithGroup`-nya mengembalikan handler **dalam**, bukan wrapper:

```go
type BadCtxHandler struct{ inner slog.Handler }

func (h BadCtxHandler) Enabled(ctx context.Context, l slog.Level) bool { return h.inner.Enabled(ctx, l) }
func (h BadCtxHandler) Handle(ctx context.Context, r slog.Record) error {
    if id, ok := ctx.Value(ctxKey{}).(string); ok {
        r.AddAttrs(slog.String("request_id", id))
    }
    return h.inner.Handle(ctx, r)
}
func (h BadCtxHandler) WithAttrs(as []slog.Attr) slog.Handler { return h.inner.WithAttrs(as) } // BUG
func (h BadCtxHandler) WithGroup(n string) slog.Handler     { return h.inner.WithGroup(n) }   // BUG
```

```go
l := slog.New(BadCtxHandler{slog.NewJSONHandler(os.Stdout, opts)})
l.InfoContext(ctx, "langsung")
l.With("user", "andi").InfoContext(ctx, "setelah With")
```

```
{"level":"INFO","msg":"langsung","request_id":"r-1"}
{"level":"INFO","msg":"setelah With","user":"andi"}
```

`request_id` hilang begitu ada `With`. Di production, hampir semua log melewati logger turunan, jadi bug ini membuat fitur tersebut praktis tidak bekerja, dan test sederhana yang tidak memakai `With` tetap hijau. Perbaikannya, bungkus ulang:

```go
func (h BadCtxHandler) WithAttrs(as []slog.Attr) slog.Handler {
    return BadCtxHandler{h.inner.WithAttrs(as)}
}
func (h BadCtxHandler) WithGroup(n string) slog.Handler {
    return BadCtxHandler{h.inner.WithGroup(n)}
}
```

### Handler dari nol: state, aliasing, dan mutex

Kalau kamu menulis handler yang memformat sendiri (bukan wrapper), ada tiga jebakan:

```
                  h (root)
             mu ─────────────┐ (pointer, DIBAGI)
             pre = ""        │
                │            │
     WithAttrs([a=1])        │
                ▼            │
               h1            │
             mu ─────────────┤
             pre = "a=1 "    │   ← salinan BARU, bukan append ke milik h
                │            │
      WithGroup("g")         │
                ▼            │
               h2            │
             mu ─────────────┘
             prefix = "g."
```

1. **Aliasing slice.** Kalau state disimpan sebagai `[]Attr` dan `WithAttrs` melakukan `append(h.attrs, as...)`, dua turunan dari handler yang sama bisa saling menimpa backing array (persis bug `append` di topik Slice). Salin dulu: `slices.Clip(h.attrs)` sebelum append, atau simpan hasil preformat sebagai string/[]byte baru.
2. **Mutex harus dibagi.** Semua handler turunan menulis ke `io.Writer` yang sama. Kalau setiap turunan punya `sync.Mutex` sendiri (disalin by value), mereka tidak saling mengunci dan baris log bisa tercampur. Simpan `*sync.Mutex` supaya semua turunan memakai kunci yang sama.
3. **Satu record, satu `Write`.** Format seluruh baris ke buffer dulu, lalu panggil `w.Write` sekali di dalam lock. Beberapa `Write` kecil (bahkan dengan lock) itu lebih lambat, dan tanpa lock bisa menghasilkan baris yang terpotong-potong.

Kerangka handler yang memformat sendiri:

```go
type myHandler struct {
    mu     *sync.Mutex
    w      io.Writer
    level  slog.Leveler
    pre    string // atribut dari WithAttrs, sudah diformat
    prefix string // grup yang terbuka, mis. "http.req."
}

func (h *myHandler) Enabled(_ context.Context, l slog.Level) bool {
    return l >= h.level.Level()
}

func (h *myHandler) Handle(_ context.Context, r slog.Record) error {
    buf := make([]byte, 0, 256)
    buf = append(buf, r.Level.String()...)
    // ... msg, h.pre, lalu r.Attrs(func(a slog.Attr) bool { ...; return true })
    buf = append(buf, '\n')
    h.mu.Lock()
    defer h.mu.Unlock()
    _, err := h.w.Write(buf)
    return err
}

func (h *myHandler) WithGroup(name string) slog.Handler {
    if name == "" {
        return h
    }
    h2 := *h // salinan struct; mu tetap pointer yang sama
    h2.prefix += name + "."
    return &h2
}
```

`WithAttrs` mengikuti pola yang sama: salin struct, lalu `h2.pre = h.pre + format(attrs dengan h.prefix)`. Karena string immutable, tidak ada risiko aliasing.

### Uji handler-mu dengan testing/slogtest

Standard library punya `testing/slogtest` yang menjalankan puluhan kasus aturan di atas (grup kosong, Attr kosong, inline group, `WithGroup` + `WithAttrs`, resolve LogValuer) terhadap handler-mu:

```go
func TestHandler(t *testing.T) {
    var buf bytes.Buffer
    h := NewMyJSONHandler(&buf)
    results := func() []map[string]any { /* parse buf per baris */ }
    if err := slogtest.TestHandler(h, results); err != nil {
        t.Fatal(err)
    }
}
```

Syaratnya, output handler bisa diubah kembali menjadi `map[string]any` per record. Untuk handler JSON ini mudah; untuk format teks kamu perlu parser kecil.

---

## 9. Context-aware logging: request ID dan trace ID

Handler bawaan **mengabaikan** `ctx`. `logger.InfoContext(ctx, ...)` meneruskan ctx ke handler, tapi `JSONHandler` tidak membaca apa pun darinya. Supaya `request_id` di context ikut otomatis, kamu butuh wrapper seperti di bagian 8.

Alur lengkapnya di aplikasi web:

```
request masuk
   │
   ▼
middleware RequestID ──► id := r.Header.Get("X-Request-ID") atau generate
   │                     ctx = WithRequestID(r.Context(), id)
   │                     w.Header().Set("X-Request-ID", id)
   ▼
handler ──► service.CreateOrder(ctx, ...) ──► repo.Insert(ctx, ...)
                 │                                 │
                 └── logger.InfoContext(ctx, ...)  └── logger.ErrorContext(ctx, ...)
                                │
                                ▼
                      ContextHandler.Handle(ctx, r)
                      r.AddAttrs(request_id=...)  → JSONHandler
```

Dua cara menyebarkan konteks ke log, dan kapan memilih masing-masing:

| Cara | Kelebihan | Kekurangan |
|---|---|---|
| Logger turunan (`With`) disimpan di ctx atau dioper sebagai parameter | Atribut di-preformat sekali, murah per log | Setiap fungsi harus menerima/mengambil logger yang benar |
| Handler membaca ctx (`*Context` methods) | Cukup satu logger global; atribut selalu ikut asal ctx dioper | Butuh disiplin memakai `InfoContext` (bukan `Info`); sedikit lebih mahal per log |

Banyak tim memakai keduanya: logger global dengan `ContextHandler`, dan `InfoContext` di semua tempat. Linter seperti `sloglint` bisa memaksa pemakaian varian `Context`.

Detail perilaku yang perlu diingat: atribut yang ditambahkan di `Handle` lewat `r.AddAttrs` diperlakukan seperti atribut record biasa. Kalau logger sudah melewati `WithGroup("http")`, `request_id` akan masuk ke grup `http` di output JSON. Kalau kamu ingin `request_id` selalu di top-level, handler-mu harus memformat sendiri, atau atribut itu ditambahkan lewat `With` sebelum `WithGroup`.

Request ID dari header klien adalah **input tidak tepercaya**: batasi panjangnya dan karakter yang diizinkan, supaya orang tidak bisa menyuntikkan string raksasa atau karakter aneh ke log.

Trace ID dari OpenTelemetry mengikuti pola yang sama persis; itu dibahas di topik Tracing.

---

## 10. Integrasi: SetDefault, log lama, MultiHandler, DiscardHandler

### Logger default

Sebelum `SetDefault`, `slog.Info` menulis lewat paket `log` dengan format:

```
2026/12/09 16:03:22 INFO halo k=v
```

(waktu akan berbeda). Setelah `slog.SetDefault(l)`:

- `slog.Info(...)` memakai `l`.
- `log.Printf(...)` dari paket `log` juga diarahkan ke handler `l`, dengan level Info.

Panggil `SetDefault` **sekali di `main`**, bukan di `init` library. Library sebaiknya menerima `*slog.Logger` lewat parameter/option, dengan fallback ke `slog.Default()`.

### Menjembatani API yang meminta *log.Logger

`http.Server.ErrorLog` bertipe `*log.Logger`. Gunakan `slog.NewLogLogger` supaya error server ikut terstruktur:

```go
el := slog.NewLogLogger(slog.NewJSONHandler(os.Stdout, opts), slog.LevelError)
el.Printf("http: TLS handshake error from %s", "1.2.3.4:5")
```

```
{"level":"ERROR","msg":"http: TLS handshake error from 1.2.3.4:5"}
```

### MultiHandler (Go 1.26)

Kirim log ke dua tujuan sekaligus, misalnya text ke stdout dan JSON ke file:

```go
m := slog.New(slog.NewMultiHandler(
    slog.NewTextHandler(os.Stdout, opts),
    slog.NewJSONHandler(os.Stdout, opts),
))
m.Info("dua tujuan", "n", 1)
```

```
level=INFO msg="dua tujuan" n=1
{"level":"INFO","msg":"dua tujuan","n":1}
```

Setiap handler di dalamnya tetap menerapkan level masing-masing. Sebelum Go 1.26, kamu harus menulis fan-out handler sendiri.

### DiscardHandler (Go 1.24)

```go
d := slog.New(slog.DiscardHandler)
fmt.Println(d.Enabled(context.Background(), slog.LevelError)) // false
```

Berguna di test atau benchmark yang tidak peduli output log. Karena `Enabled` selalu false, record bahkan tidak dibangun. Sebelum 1.24, orang menulis `slog.NewTextHandler(io.Discard, nil)`, yang tetap memformat setiap log sebelum membuangnya.

### Menguji log di test

Pola paling sederhana: arahkan handler ke `bytes.Buffer`, lalu decode JSON per baris dan periksa field-nya. Jangan membandingkan string mentah, karena urutan key, kolom `time`, dan spasi mudah berubah:

```go
var buf bytes.Buffer
l := slog.New(slog.NewJSONHandler(&buf, nil))
doSomething(l)
var m map[string]any
json.Unmarshal(buf.Bytes(), &m)
if m["msg"] != "order dibuat" { t.Errorf(...) }
```

---

## 11. Bug dan jebakan production

1. **Log-and-return.** `log.Error(err); return err` di setiap lapisan menghasilkan error yang sama 4 kali di log. Aturan praktis: **log di tempat error ditangani** (biasanya paling atas, di handler HTTP), dan di lapisan bawah cukup bungkus error dengan konteks (`fmt.Errorf("...: %w", err)`).
2. **PII dan secret bocor.** Body request di-dump ke log Debug, header `Authorization` ikut di-log oleh middleware, struct `User` dengan password di-log utuh. Pertahanan berlapis: tipe `Secret`/`LogValuer`, `ReplaceAttr` untuk key berbahaya, dan review kode.
3. **Log di hot loop** membuat CPU dan tagihan log aggregator membengkak. Ringkas di akhir, atau sampling (log 1 dari setiap N).
4. **Debug mahal walau dimatikan.** Argumen tetap dievaluasi. Gunakan `Enabled` atau `LogValuer`.
5. **Handler kustom kehilangan atribut** karena `WithAttrs`/`WithGroup` tidak membungkus ulang (bagian 8).
6. **Baris log tercampur** karena handler kustom memakai mutex per turunan, atau menulis dengan beberapa `Write`.
7. **Key tidak konsisten** (`userId`, `user_id`, `uid`) membuat query lintas service mustahil. Definisikan konstanta key bersama.
8. **Pesan berisi data** (`"user 42 login"`) membuat log tidak bisa dikelompokkan. Pesan konstan, data di atribut.
9. **Endpoint ubah level tanpa proteksi** (bagian 7).
10. **Error tidak pernah dilihat**: `Logger` membuang error dari `Handle` (misalnya disk penuh). Kalau itu penting, bungkus handler dan laporkan error-nya ke metrik.

---

## 12. Checklist best practice

1. `JSONHandler` di production, `TextHandler` di lokal; pilih lewat konfigurasi.
2. Pesan **konstan**, data di **atribut**, nama key **konsisten** (konstanta bersama).
3. Logger per request dengan `With` (atau `ContextHandler` + `*Context` methods) supaya `request_id` selalu ada.
4. Tipe sensitif mengimplementasikan `LogValuer`; `ReplaceAttr` sebagai jaring kedua.
5. Level lewat `*slog.LevelVar`; endpoint ubah level dilindungi.
6. Di hot path: `LogAttrs` + Attr bertipe; `Enabled` sebelum menghitung nilai mahal.
7. Handler kustom: bungkus ulang di `WithAttrs`/`WithGroup`, resolve nilai, `*sync.Mutex` bersama, satu `Write` per record. Uji dengan `testing/slogtest`.
8. `slog.SetDefault` sekali di `main`; library menerima `*slog.Logger` sebagai dependency.
9. Log error di satu tempat, bukan di setiap lapisan.
10. `go vet` di CI untuk menangkap pasangan key-value yang rusak.

---

## Ringkasan

- Structured logging = pesan konstan + atribut key-value yang bisa di-query. `slog` adalah implementasi standard library sejak Go 1.21.
- `Logger` adalah frontend, `Handler` adalah backend, `Record` mengalir di antaranya. Semua kustomisasi menarik dilakukan dengan membungkus handler.
- `Attr`/`Value` menyimpan tipe dasar tanpa alokasi; `LogAttrs` menghindari boxing `...any`. Log yang dimatikan tetap mengevaluasi argumennya.
- `With`/`WithGroup` mengembalikan logger baru dan mem-preformat atribut; slog tidak mendeduplikasi key.
- `LogValuer` membuat tipe mengontrol tampilannya di log (redaksi, lazy). `ReplaceAttr` adalah filter per atribut di handler, tidak dipanggil untuk grup.
- `LevelVar` memungkinkan level berubah saat runtime dengan aman.
- Handler kustom harus mematuhi aturan resolve, Attr kosong, grup kosong/inline, bungkus ulang di `WithAttrs`/`WithGroup`, dan aman untuk banyak goroutine.
- Handler bawaan mengabaikan `ctx`; request ID/trace ID dari context butuh wrapper.
- `SetDefault` juga mengarahkan paket `log`; `NewLogLogger` untuk API lama; `MultiHandler` (1.26) untuk fan-out; `DiscardHandler` (1.24) untuk test.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

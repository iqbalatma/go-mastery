# Interview: Desain Interface: Kecil, di Sisi Konsumen

Pertanyaan desain interface jarang berupa "apa definisi interface". Yang lebih sering: "Bagaimana kamu menstruktur service dan repository?", "Bagaimana kamu mengetes ini tanpa database?", atau review kode yang penuh `IUserService`. Jawabanmu menunjukkan apakah kamu menulis Go seperti Go, atau seperti Java yang diterjemahkan. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa maksud "accept interfaces, return structs"?

<details><summary>Lihat jawaban</summary>

- **Accept interfaces:** parameter berupa interface kecil membuat fungsi bisa dipakai dengan banyak implementasi, termasuk fake di test.
- **Return structs:** constructor mengembalikan tipe konkret, sehingga pemanggil bisa memakai semua method dan memilih interface kecil sendiri, dan produsen bisa menambah method tanpa merusak siapa pun.

Pengecualian: `error` selalu dikembalikan sebagai interface; fungsi yang memilih salah satu dari beberapa implementasi saat runtime (`sha256.New() hash.Hash`, `context.WithCancel`) wajar mengembalikan interface.

</details>

### Di package mana interface sebaiknya didefinisikan, dan kenapa?

<details><summary>Lihat jawaban</summary>

Biasanya di package **konsumen**, yang memakai nilai interface tersebut. Karena pemenuhan interface implisit, produsen tidak perlu tahu interface itu ada.

Keuntungannya: interface hanya berisi method yang dipakai, fake di test kecil, konsumen tidak perlu meng-import produsen (mencegah import cycle), dan setiap konsumen bisa punya kontrak berbeda atas tipe yang sama.

Produsen mendefinisikan interface ketika interface itu sendiri adalah produk yang ingin diimplementasikan pihak lain dan dipakai oleh package itu: `io.Reader`, `http.Handler`, `slog.Handler`, `driver.Conn`.

</details>

### Apa itu interface pollution? Bagaimana mengenalinya?

<details><summary>Lihat jawaban</summary>

Interface yang dibuat tanpa kebutuhan nyata. Tanda-tandanya: pasangan `XxxService`/`XxxServiceImpl` untuk setiap struct, interface dengan satu implementasi dan tanpa fake, interface yang menyalin semua method struct, constructor yang mengembalikan interface.

Biayanya: navigasi kode lebih sulit, perubahan menyentuh lebih banyak file, mock besar yang rapuh, dan konsumen bergantung pada kontrak yang lebih besar dari yang dipakai. Prinsipnya: "Don't design with interfaces, discover them." Buat interface saat ada implementasi kedua, kebutuhan memutus dependency, atau kebutuhan mengganti dependency di test.

</details>

### Kenapa interface kecil lebih baik? Kapan interface besar bisa dibenarkan?

<details><summary>Lihat jawaban</summary>

"The bigger the interface, the weaker the abstraction." Interface kecil mudah dipenuhi, mudah di-fake, dan mudah dikomposisi (`bufio.NewReader(gzip.NewReader(conn))`). Interface besar mengikat konsumen pada banyak hal yang tidak ia pakai.

Interface besar wajar jika semua method memang satu kesatuan konsep yang selalu dipakai bersama, misalnya `context.Context` (4 method) atau `reflect.Type`. Kalau ragu, pecah menjadi beberapa interface kecil dan gabungkan dengan embedding.

</details>

### Jelaskan cara kerja `http.HandlerFunc`.

<details><summary>Lihat jawaban</summary>

`type HandlerFunc func(ResponseWriter, *Request)` dengan method `func (f HandlerFunc) ServeHTTP(w, r) { f(w, r) }`. Mengonversi fungsi biasa ke `HandlerFunc` memberinya method `ServeHTTP`, sehingga ia memenuhi `http.Handler`. Konversi tidak memanggil fungsinya.

Pola ini (interface satu method + adapter func type) memungkinkan implementasi berupa struct (dengan state) maupun fungsi (ringan). Ia juga dasar middleware `func(http.Handler) http.Handler`.

</details>

### Bagaimana kamu mengetes service yang bergantung pada database dan email tanpa library mock?

<details><summary>Lihat jawaban</summary>

1. Service menerima interface kecil yang didefinisikan di package service (`userGetter`, `sender`).
2. Di test, buat **fake**: store in-memory berbasis map (dengan mutex jika dipakai concurrent), atau adapter func type (`senderFunc`) yang perilakunya ditentukan per test, termasuk mencatat argumen.
3. Untuk klien HTTP eksternal, pakai `httptest.NewServer` dan arahkan base URL ke sana.
4. Untuk repository sungguhan, tulis integration test terpisah dengan database sungguhan (SQLite in-memory atau container).

Fake menguji hasil, bukan urutan pemanggilan, sehingga test tidak rapuh saat refactor.

</details>

### Apa itu interface opsional? Beri contoh dari stdlib.

<details><summary>Lihat jawaban</summary>

Fungsi menerima interface dasar, lalu memakai type assertion untuk mengecek apakah nilai itu juga memenuhi interface yang lebih kuat, dan memakai jalur yang lebih efisien jika ya.

Contoh: `io.Copy` mengecek `io.WriterTo` pada src dan `io.ReaderFrom` pada dst (memungkinkan `sendfile`); handler streaming mengecek `http.Flusher`; WebSocket butuh `http.Hijacker`; `fs.ReadFile` mengecek `fs.ReadFileFS`; `database/sql` mengecek `driver.QueryerContext` dan kawan-kawan.

Pola ini juga cara mengembangkan interface publik tanpa breaking change: tambahkan interface baru, bukan method baru. Syaratnya, jalur cepat dan fallback harus menghasilkan hal yang sama.

</details>

### Apa masalah membungkus `http.ResponseWriter` di middleware, dan bagaimana solusinya?

<details><summary>Lihat jawaban</summary>

Struct pembungkus yang meng-embed `http.ResponseWriter` hanya punya method interface itu. Kemampuan opsional writer asli (`Flusher`, `Hijacker`, `ReaderFrom`) hilang, sehingga SSE tidak flush dan WebSocket gagal upgrade, hanya saat middleware itu dipasang.

Solusi: tambahkan `Unwrap() http.ResponseWriter` (Go 1.20+) dan pakai `http.NewResponseController(w)` di handler, yang menelusuri `Unwrap` sampai menemukan fitur. Alternatif lama: teruskan `Flush`/`Hijack` secara eksplisit, dengan risiko pembungkus terlihat mendukung fitur yang sebenarnya tidak ada.

</details>

---

## Tebak Output

### Soal 1

```go
func mw(name string) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        fmt.Println("bungkus", name)
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            fmt.Println("masuk", name)
            next.ServeHTTP(w, r)
        })
    }
}

func main() {
    var x http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        fmt.Println("handler")
    })
    for _, m := range []func(http.Handler) http.Handler{mw("A"), mw("B")} {
        x = m(x)
    }
    x.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
}
```

<details><summary>Lihat jawaban</summary>

```
bungkus A
bungkus B
masuk B
masuk A
handler
```

Membungkus secara berurutan maju membuat middleware **terakhir** menjadi lapisan terluar. Kalau kamu ingin A paling luar (urutan yang biasanya diharapkan saat membaca daftar), bungkus dari belakang. Bug ini sering membuat middleware auth berjalan sebelum middleware recovery/logging.

</details>

### Soal 2

```go
type loud struct {
    io.ReadCloser
}

func (l loud) Read(p []byte) (int, error) {
    n, err := l.ReadCloser.Read(p)
    copy(p, strings.ToUpper(string(p[:n])))
    return n, err
}

func main() {
    l := loud{io.NopCloser(strings.NewReader("halo"))}
    b, _ := io.ReadAll(l)
    fmt.Println(string(b))

    var empty loud
    defer func() { fmt.Println("recover:", recover()) }()
    fmt.Println(empty.Close())
}
```

<details><summary>Lihat jawaban</summary>

```
HALO
recover: runtime error: invalid memory address or nil pointer dereference
```

`loud` memenuhi `io.ReadCloser` karena meng-embed interface, dan hanya meng-override `Read`. Tapi `empty` tidak punya nilai di field embed, sehingga `Close()` yang diteruskan ke interface nil panic.

</details>

### Soal 3

```go
type logRW struct {
    http.ResponseWriter
    status int
}

func main() {
    var w http.ResponseWriter = &logRW{ResponseWriter: httptest.NewRecorder()}
    _, ok := w.(http.Flusher)
    fmt.Println(ok)
    fmt.Println(http.NewResponseController(w).Flush())
}
```

<details><summary>Lihat jawaban</summary>

```
false
feature not supported
```

`httptest.ResponseRecorder` punya `Flush`, tapi `*logRW` tidak: method set-nya hanya berisi method `http.ResponseWriter` (plus method miliknya sendiri). `ResponseController` juga gagal karena `logRW` tidak punya `Unwrap()`. Menambahkan `func (l *logRW) Unwrap() http.ResponseWriter { return l.ResponseWriter }` membuat baris kedua mencetak `<nil>`.

</details>

### Soal 4

```go
type sumber struct{ s string }

func (s sumber) Read(p []byte) (int, error) { return 0, io.EOF }
func (s sumber) WriteTo(w io.Writer) (int64, error) {
    fmt.Println("WriteTo dipakai")
    n, err := io.WriteString(w, s.s)
    return int64(n), err
}

func main() {
    n, _ := io.Copy(os.Stdout, sumber{"halo\n"})
    fmt.Println(n)
}
```

<details><summary>Lihat jawaban</summary>

```
WriteTo dipakai
halo
5
```

`io.Copy` mengecek `src.(io.WriterTo)` lebih dulu. Karena ada, `Read` tidak pernah dipanggil, walaupun implementasinya langsung `io.EOF`. Ini juga peringatan: jalur opsional dan jalur dasar harus konsisten, karena kamu tidak mengontrol mana yang dipakai pemanggil.

</details>

---

## Live Coding

### Refactor: service ini sulit dites. Ubah supaya bisa dites tanpa database.

```go
type OrderService struct{ db *sql.DB }

func (s *OrderService) Total(ctx context.Context, userID int64) (int64, error) {
    rows, err := s.db.QueryContext(ctx, "SELECT amount FROM orders WHERE user_id = ?", userID)
    // ... jumlahkan amount
}
```

<details><summary>Lihat jawaban</summary>

```go
// package order (konsumen)
type amountLister interface {
    ListAmounts(ctx context.Context, userID int64) ([]int64, error)
}

type Service struct{ orders amountLister }

func NewService(o amountLister) *Service { return &Service{orders: o} }

func (s *Service) Total(ctx context.Context, userID int64) (int64, error) {
    amounts, err := s.orders.ListAmounts(ctx, userID)
    if err != nil {
        return 0, fmt.Errorf("list amounts: %w", err)
    }
    var total int64
    for _, a := range amounts {
        total += a
    }
    return total, nil
}

// package postgres (produsen): *Store punya ListAmounts dan banyak method lain.

// test
type fakeOrders map[int64][]int64

func (f fakeOrders) ListAmounts(_ context.Context, id int64) ([]int64, error) {
    return f[id], nil
}

func TestTotal(t *testing.T) {
    s := NewService(fakeOrders{1: {100, 250}})
    got, err := s.Total(context.Background(), 1)
    if err != nil || got != 350 {
        t.Fatalf("got %d, %v", got, err)
    }
}
```

Yang dicari interviewer:

- SQL dipindahkan ke repository; logika bisnis (menjumlahkan) tinggal di service.
- Interface **satu method**, didefinisikan di package service, tidak diekspor.
- Constructor mengembalikan `*Service` (struct).
- Fake berbasis map, tanpa generator mock.
- Bonus: menyebut bahwa repository-nya tetap perlu integration test dengan database sungguhan.

</details>

### Tulis middleware yang mencatat durasi dan status code, tanpa merusak streaming.

<details><summary>Lihat jawaban</summary>

```go
type statusWriter struct {
    http.ResponseWriter
    status int
}

func (w *statusWriter) WriteHeader(code int) {
    if w.status == 0 {
        w.status = code
    }
    w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
    if w.status == 0 {
        w.status = http.StatusOK
    }
    return w.ResponseWriter.Write(p)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func AccessLog(logger *slog.Logger) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            start := time.Now()
            sw := &statusWriter{ResponseWriter: w}
            next.ServeHTTP(sw, r)
            if sw.status == 0 {
                sw.status = http.StatusOK
            }
            logger.LogAttrs(r.Context(), slog.LevelInfo, "request",
                slog.String("method", r.Method),
                slog.String("path", r.URL.Path),
                slog.Int("status", sw.status),
                slog.Duration("dur", time.Since(start)))
        })
    }
}
```

Yang dicari interviewer:

- Mencatat status pertama saja, dan default 200 jika handler tidak menulis apa pun.
- `Unwrap()` supaya `http.NewResponseController` tetap bisa `Flush`/`Hijack`. Bonus jika menyebut bahwa handler lama yang memakai `w.(http.Flusher)` langsung tetap butuh method `Flush` diteruskan.
- Middleware berbentuk `func(http.Handler) http.Handler`.
- Bonus: `LogAttrs` dengan atribut bertipe untuk menghindari boxing `...any`.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Kemampuan menahan diri.** Kandidat senior tidak langsung menggambar 6 interface untuk sebuah fitur. Mereka mulai dari struct konkret dan menjelaskan *kapan* interface akan muncul.
- **Testability yang realistis.** Bisa menunjukkan fake 5 baris, bukan hanya berkata "pakai mock".
- **Pengetahuan stdlib.** Menyebut `io.Reader`, `http.HandlerFunc`, `io.Copy` + `WriterTo`, `http.ResponseController` sebagai contoh desain yang baik menunjukkan kamu belajar dari sumbernya.

**Red flag yang harus dihindari:**

- "Setiap struct harus punya interface supaya bisa di-mock."
- Mendefinisikan interface repository di package repository lalu mengembalikannya dari constructor, tanpa alasan.
- Interface dengan nama berawalan `I` (`IUserService`). Konvensi Go: nama berdasarkan perilaku, sering berakhiran `-er` (`Reader`, `UserGetter`).
- Menambah method ke interface publik di minor release.
- Middleware yang membungkus `ResponseWriter` tanpa memikirkan `Flusher`/`Hijacker`.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari kebutuhan: "Service ini hanya butuh `GetUser`, jadi interface-nya cukup itu."
2. Tunjukkan letaknya: "Interface ada di package service; package postgres tidak tahu apa-apa."
3. Tunjukkan manfaatnya di test: tulis fake-nya.
4. Akui trade-off: "Kalau nanti ada lima konsumen yang butuh method sama, mungkin saya gabungkan. Tapi tidak sebelum itu terjadi."

**Pertanyaan balik yang bagus:** "Di tim ini, bagaimana kebijakan mock vs fake, dan apakah ada integration test untuk repository dengan database sungguhan?" Ini menunjukkan kamu peduli pada strategi test, bukan sekadar alatnya.

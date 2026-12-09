# Testing Handler dengan httptest

Handler HTTP adalah tempat bug paling mahal sering bersembunyi: status code yang salah, header yang lupa diset, JSON dengan field yang berubah nama, middleware yang tidak meneruskan request, client yang tidak menangani 503. Kabar baiknya, Go menyediakan paket `net/http/httptest` di standard library, sehingga kamu bisa menguji semua itu dengan cepat, tanpa framework, tanpa port tetap, dan tanpa jaringan luar. Topik ini membahas cara memakainya dengan benar, dari test handler paling sederhana sampai menguji streaming, timeout, dan kode client.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menguji handler dengan `httptest.NewRequest` + `httptest.NewRecorder`.
- **(Dasar)** Menulis table-driven test untuk handler, dengan subtest yang mudah dibaca.
- **(Dasar)** Menjalankan server lokal dengan `httptest.NewServer` untuk menguji kode client.
- Memilih antara Recorder, Server, dan TLSServer berdasarkan apa yang ingin dibuktikan.
- Menguji middleware, handler dengan `r.PathValue`, dan respons JSON tanpa library assertion.
- Memakai golden file untuk respons yang besar.
- Menguji timeout, pembatalan, dan handler streaming secara deterministik.
- Menulis helper test yang baik (`t.Helper`, `t.Cleanup`, `t.Errorf` vs `t.Fatalf`).

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: simulator penerbangan

Pilot tidak belajar mendarat dengan pesawat sungguhan di bandara sungguhan. Mereka memakai **simulator**: kokpitnya asli, tapi langit, landasan, dan cuacanya dibuat-buat dan bisa diatur.

`httptest` adalah simulator untuk handler kamu:

- **`httptest.NewRequest`** membuat "penumpang" (request) buatan, lengkap dengan method, URL, header, dan body yang kamu atur.
- **`httptest.NewRecorder`** adalah "kotak hitam": ia berpura-pura menjadi `http.ResponseWriter` dan merekam semua yang ditulis handler (status, header, body), supaya bisa kamu periksa.
- **`httptest.NewServer`** adalah "bandara mini" sungguhan di `127.0.0.1` dengan port acak, untuk saat kamu perlu jaringan beneran, misalnya menguji kode client.

Handler-nya tetap asli. Yang palsu hanya lingkungannya.

### Test handler pertama

Handler yang akan diuji:

```go
func hello(w http.ResponseWriter, r *http.Request) {
    nama := r.URL.Query().Get("nama")
    if nama == "" {
        http.Error(w, "nama wajib diisi", http.StatusBadRequest)
        return
    }
    w.Header().Set("Content-Type", "text/plain")
    fmt.Fprintf(w, "halo, %s", nama)
}
```

Memanggilnya dengan recorder:

```go
req := httptest.NewRequest(http.MethodGet, "/hello?nama=Ani", nil)
rec := httptest.NewRecorder()
hello(rec, req) // panggil handler langsung, seperti fungsi biasa
fmt.Println(rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())

rec = httptest.NewRecorder()
hello(rec, httptest.NewRequest(http.MethodGet, "/hello", nil))
fmt.Printf("%d %q\n", rec.Code, rec.Body.String())
```

Output:

```
200 text/plain halo, Ani
400 "nama wajib diisi\n"
```

Perhatikan `\n` di akhir pesan error: `http.Error` selalu menambahkan newline. Detail kecil seperti ini yang sering membuat test pertama gagal.

Tiga field recorder yang paling sering dipakai:

| Field | Isi |
|---|---|
| `rec.Code` | Status code. Default 200 kalau handler tidak memanggil `WriteHeader`. |
| `rec.Header()` | Header response. |
| `rec.Body` | `*bytes.Buffer` berisi body. |

### Dari contoh ke test sungguhan

Test di Go adalah fungsi `TestXxx(t *testing.T)` di file `_test.go`. Pola paling umum untuk handler adalah **table-driven test**: daftar kasus dalam slice, lalu satu loop yang menjalankan semuanya.

```go
func TestHello(t *testing.T) {
    tests := []struct {
        name       string
        target     string
        wantStatus int
        wantBody   string
    }{
        {"nama ada", "/hello?nama=Ani", 200, "halo, Ani"},
        {"nama kosong", "/hello", 400, "nama wajib diisi\n"},
        {"nama dengan spasi", "/hello?nama=Ani+Budi", 200, "halo, Ani Budi"},
    }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            rec := httptest.NewRecorder()
            hello(rec, httptest.NewRequest(http.MethodGet, tt.target, nil))
            if rec.Code != tt.wantStatus {
                t.Errorf("status = %d, mau %d", rec.Code, tt.wantStatus)
            }
            if got := rec.Body.String(); got != tt.wantBody {
                t.Errorf("body = %q, mau %q", got, tt.wantBody)
            }
        })
    }
}
```

Output `go test -v -run TestHello`:

```
=== RUN   TestHello
=== RUN   TestHello/nama_ada
=== RUN   TestHello/nama_kosong
=== RUN   TestHello/nama_dengan_spasi
--- PASS: TestHello (0.00s)
    --- PASS: TestHello/nama_ada (0.00s)
    --- PASS: TestHello/nama_kosong (0.00s)
    --- PASS: TestHello/nama_dengan_spasi (0.00s)
```

`t.Run` membuat **subtest** per kasus. Spasi di nama diganti `_`, dan kamu bisa menjalankan satu kasus saja: `go test -run 'TestHello/nama_kosong'`.

Seperti apa test yang gagal? Misalnya ekspektasinya salah tulis:

```
    main_test.go:38: body = "halo, Ani", mau "halo Ani"
--- FAIL: TestHelloSalah (0.00s)
```

Biasakan format pesan **"didapat X, mau Y"** dan pakai `%q` untuk string supaya spasi dan newline terlihat.

### Menguji dengan server sungguhan

Kalau yang ingin diuji adalah kode yang **memanggil** HTTP (client), kamu butuh URL sungguhan. `httptest.NewServer` menyalakan server di port acak:

```go
srv := httptest.NewServer(http.HandlerFunc(hello))
defer srv.Close()

resp, err := http.Get(srv.URL + "/hello?nama=Budi")
if err != nil { ... }
b, _ := io.ReadAll(resp.Body)
resp.Body.Close()
fmt.Println(resp.StatusCode, string(b), srv.URL[:17])
```

Output:

```
200 halo, Budi http://127.0.0.1:
```

`srv.URL` berbentuk `http://127.0.0.1:<port acak>`. Karena port-nya acak, banyak test bisa berjalan paralel tanpa bentrok, dan tidak ada yang bergantung pada port 8080 yang kebetulan kosong.

### PathValue: handler yang memakai `{id}`

Sejak Go 1.22, handler sering membaca parameter path dengan `r.PathValue("id")`. Nilai itu **diisi oleh `ServeMux`** saat routing. Kalau handler dipanggil langsung, nilainya kosong:

```go
pv := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    fmt.Fprintf(w, "id=%q", r.PathValue("id"))
})

rec := httptest.NewRecorder()
pv(rec, httptest.NewRequest("GET", "/users/42", nil))
fmt.Println("tanpa mux:", rec.Body.String())

r2 := httptest.NewRequest("GET", "/users/42", nil)
r2.SetPathValue("id", "42") // Go 1.22+
rec = httptest.NewRecorder()
pv(rec, r2)
fmt.Println("SetPathValue:", rec.Body.String())

mux := http.NewServeMux()
mux.Handle("GET /users/{id}", pv)
rec = httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("GET", "/users/42", nil))
fmt.Println("lewat mux:", rec.Body.String())
```

Output:

```
tanpa mux: id=""
SetPathValue: id="42"
lewat mux: id="42"
```

Dua cara yang benar: pasang nilainya dengan `req.SetPathValue`, atau kirim request lewat mux yang sama dengan production. Cara kedua sekaligus menguji pattern routing-nya.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **`httptest.NewRequest`** | Membuat `*http.Request` untuk test. Panic jika target tidak valid (wajar di test). |
| **`httptest.ResponseRecorder`** | `ResponseWriter` palsu yang merekam status, header, dan body. |
| **`httptest.Server`** | Server HTTP sungguhan di `127.0.0.1` dengan port acak. |
| **`NewTLSServer`** | Sama, tapi HTTPS dengan sertifikat self-signed. |
| **Table-driven test** | Kasus-kasus test ditulis sebagai data (slice struct), lalu dijalankan dalam satu loop. |
| **Subtest** | Test bernama di dalam test lain, dibuat dengan `t.Run`. |
| **Test helper** | Fungsi bantu di test yang memanggil `t.Helper()` agar lokasi error menunjuk ke pemanggil. |
| **Golden file** | File berisi output yang "benar", dibandingkan dengan output aktual. |
| **Test double / fake** | Pengganti komponen sungguhan (misalnya server upstream palsu) yang perilakunya kamu kendalikan. |
| **Flaky test** | Test yang kadang lulus, kadang gagal, tanpa perubahan kode. Biasanya karena waktu atau urutan goroutine. |
| **`-race`** | Flag `go test` yang mendeteksi data race saat test berjalan. |

### Cek pemahaman

**1.** Handler tidak memanggil `WriteHeader` dan tidak menulis body. Berapa `rec.Code`?

<details><summary>Jawaban</summary>

200. Recorder diinisialisasi dengan `Code: 200`, sama seperti server sungguhan yang mengirim 200 bila handler tidak menentukan status.

</details>

**2.** Kapan kamu butuh `httptest.NewServer` dan bukan cukup `NewRecorder`?

<details><summary>Jawaban</summary>

Saat yang diuji butuh jaringan sungguhan: kode client (`http.Client`, retry, timeout), perilaku koneksi (keep-alive, disconnect), TLS, atau seluruh stack server (middleware + mux + `http.Server`). Untuk logika handler saja, recorder lebih cepat dan cukup.

</details>

**3.** Handler memakai `r.PathValue("id")`, dan test memanggilnya langsung dengan `httptest.NewRequest("GET", "/users/9", nil)`. Kenapa `id` kosong, dan bagaimana memperbaikinya?

<details><summary>Jawaban</summary>

Path value diisi oleh `ServeMux` saat pencocokan pattern, bukan oleh `NewRequest`. Perbaiki dengan `req.SetPathValue("id", "9")`, atau jalankan request lewat mux yang mendaftarkan `GET /users/{id}`.

</details>

**4.** Kenapa memakai `t.Run(tt.name, ...)` di table-driven test, bukan loop biasa?

<details><summary>Jawaban</summary>

Setiap kasus punya nama di output, kegagalan satu kasus tidak menghentikan kasus lain (bahkan jika memakai `t.Fatal` di dalam subtest), dan kamu bisa menjalankan satu kasus dengan `-run 'TestX/nama'`.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Recorder vs Server vs TLSServer

```
                   httptest.NewRecorder              httptest.NewServer / NewTLSServer
                   ────────────────────              ─────────────────────────────────
 test ──► handler.ServeHTTP(rec, req)     test ──► http.Client ──► TCP 127.0.0.1:port
          (pemanggilan fungsi biasa)                                   │
                                                                  http.Server
                                                                       │
                                                                    handler
```

| | Recorder | Server | TLSServer |
|---|---|---|---|
| Kecepatan | mikrodetik | milidetik (TCP lokal) | lebih lambat (handshake) |
| Menguji | logika handler, middleware | client, koneksi, timeout, server penuh | HTTPS, HTTP/2, sertifikat |
| Header `Content-Length`, `Date`, chunked | tidak dibuat | dibuat oleh `http.Server` | sama |
| `r.Context()` batal saat client pergi | tidak (kamu yang mengatur) | ya | ya |
| Flush / streaming | dicatat sebagai `Flushed = true` | sungguhan | sungguhan |
| Data race di handler terlihat `-race` | ya | ya | ya |

**Aturan praktis:** mulai dari Recorder. Naik ke Server bila yang ingin dibuktikan melibatkan jaringan atau perilaku `http.Server`.

### Hal yang tidak disimulasikan Recorder

Recorder bukan server, jadi beberapa perilaku server tidak muncul. Contoh nyata: header yang diset **setelah** body ditulis.

```go
late := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    io.WriteString(w, "ok")
    w.Header().Set("X-Telat", "1") // terlambat: header sudah terkirim
})
```

Hasil uji di Go 1.26:

```
rec.Header(): "1"  Result().Header: ""
server sungguhan: ""
```

`rec.Header()` mengembalikan map hidup yang masih bisa diubah, sehingga test yang membaca `rec.Header()` **lulus** untuk bug ini. `rec.Result()` memakai snapshot header saat `WriteHeader`, sama seperti yang dilihat client. Untuk memeriksa header, **lebih aman memakai `rec.Result().Header`**.

```go
res := rec.Result()
defer res.Body.Close()
if got := res.Header.Get("Content-Type"); got != "application/json" { ... }
```

### Detail NewRequest

```
NewRequest: example.com 192.0.2.1:1234 /hello?nama=Ani HTTP/1.1
```

`httptest.NewRequest` mengisi `Host` = `example.com`, `RemoteAddr` = `192.0.2.1:1234` (alamat dokumentasi, RFC 5737), `RequestURI`, dan `Proto` HTTP/1.1. Jika handler kamu membaca IP client dari `RemoteAddr`, test akan melihat `192.0.2.1`. Atur `req.RemoteAddr` sendiri bila perlu menguji logika IP.

Berbeda dengan `http.NewRequest` (untuk client), `httptest.NewRequest` menghasilkan request **sisi server**: `RequestURI` terisi dan tidak mengembalikan error (panic bila target tidak valid). Jangan menukar keduanya.

---

## 2. Menguji lewat mux: test routing sekaligus

Untuk API sungguhan, lebih jujur menguji **handler yang sama yang dipasang di `main`**, yaitu mux lengkap dengan middleware:

```go
func NewRouter(store Store) http.Handler {
    mux := http.NewServeMux()
    mux.HandleFunc("GET /users/{id}", getUser(store))
    mux.HandleFunc("POST /users", createUser(store))
    return withRequestID(withRecover(mux))
}

func TestRouter(t *testing.T) {
    h := NewRouter(newMemStore())
    rec := httptest.NewRecorder()
    h.ServeHTTP(rec, httptest.NewRequest("DELETE", "/users/1", nil))
    if rec.Code != http.StatusMethodNotAllowed {
        t.Errorf("status = %d, mau 405", rec.Code)
    }
}
```

Kasus routing yang pantas masuk tabel: method salah (405 + header `Allow`), path tidak ada (404), trailing slash, parameter path yang aneh (`/users/%20`), dan pattern yang saling tumpang tindih.

Desain yang membuat ini mudah: **router dibuat oleh fungsi yang menerima dependensi** (`NewRouter(store)`), bukan memakai variabel global atau `http.DefaultServeMux`. Kalau `main` yang merakit semuanya secara inline, test tidak bisa memakai rakitan yang sama.

---

## 3. Menguji middleware

Middleware berbentuk `func(http.Handler) http.Handler`. Ujinya dengan handler "mata-mata" di dalamnya:

```go
func TestRequireAuth(t *testing.T) {
    var called bool
    var gotUser string
    next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        called = true
        gotUser, _ = r.Context().Value(userKey{}).(string)
    })
    h := RequireAuth(next)

    t.Run("tanpa token", func(t *testing.T) {
        called = false
        rec := httptest.NewRecorder()
        h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
        if rec.Code != http.StatusUnauthorized || called {
            t.Errorf("code=%d called=%v; mau 401 dan next tidak dipanggil", rec.Code, called)
        }
    })

    t.Run("token valid", func(t *testing.T) {
        called = false
        req := httptest.NewRequest("GET", "/", nil)
        req.Header.Set("Authorization", "Bearer rahasia")
        h.ServeHTTP(httptest.NewRecorder(), req)
        if !called || gotUser != "ani" {
            t.Errorf("called=%v user=%q", called, gotUser)
        }
    })
}
```

Yang perlu dibuktikan untuk sebuah middleware:

1. **Kapan `next` dipanggil dan kapan tidak** (auth, rate limit, CORS preflight).
2. **Apa yang diubah pada request** sebelum diteruskan (context value, header).
3. **Apa yang diubah pada response** (header tambahan, status yang dicatat).
4. **Urutan** saat dirangkai: tulis handler mata-mata yang mencatat urutan pemanggilan ke slice.
5. **Panic** (untuk middleware recover): `next` yang `panic("boom")` harus menghasilkan 500.

---

## 4. Assert JSON tanpa library

Membandingkan JSON sebagai string itu rapuh: urutan key, spasi, dan newline dari `json.Encoder` membuat test gagal untuk perubahan yang tidak berarti. Ada dua pendekatan yang kokoh.

### Decode ke struct (paling umum)

```go
var got struct {
    ID   int    `json:"id"`
    Nama string `json:"nama"`
}
res := rec.Result()
if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
    t.Fatalf("Content-Type = %q", ct)
}
dec := json.NewDecoder(res.Body)
dec.DisallowUnknownFields() // field baru yang tidak disengaja → test gagal
if err := dec.Decode(&got); err != nil {
    t.Fatalf("decode: %v", err)
}
if got.ID != 1 || got.Nama != "Ani" {
    t.Errorf("got %+v", got)
}
```

`DisallowUnknownFields` membuat test peka terhadap field yang **bocor** ke respons, misalnya `password_hash` yang tidak sengaja ikut ter-encode karena struct database dipakai langsung sebagai respons. Itu bug keamanan yang sering lolos review.

### Bandingkan secara semantik

Untuk respons yang bentuknya bebas, unmarshal keduanya ke `any` lalu `reflect.DeepEqual`:

```go
func jsonEqual(a, b []byte) (bool, error) {
    var va, vb any
    if err := json.Unmarshal(a, &va); err != nil {
        return false, err
    }
    if err := json.Unmarshal(b, &vb); err != nil {
        return false, err
    }
    return reflect.DeepEqual(va, vb), nil
}
```

Ke `any`, object menjadi `map[string]any` (urutan key hilang), array menjadi `[]any` (urutan tetap), dan angka menjadi `float64`, sehingga `1` dan `1.0` setara. Batasannya: integer di atas 2^53 kehilangan presisi sebagai `float64`. Kalau API kamu mengirim ID 64-bit sebagai angka, pakai `Decoder.UseNumber()` dan bandingkan string angkanya.

### Pesan gagal yang membantu

Saat JSON tidak sama, cetak keduanya dalam bentuk ter-indent:

```go
if ok, _ := jsonEqual(got, want); !ok {
    var g, w bytes.Buffer
    json.Indent(&g, got, "", "  ")
    json.Indent(&w, want, "", "  ")
    t.Errorf("JSON berbeda\n got: %s\nwant: %s", g.String(), w.String())
}
```

---

## 5. Golden file

Untuk respons besar (laporan, halaman HTML, JSON dengan puluhan field), menulis ekspektasi di kode Go itu melelahkan. **Golden file** menyimpan output yang benar di `testdata/`:

```go
var update = flag.Bool("update", false, "tulis ulang golden file")

func TestReport(t *testing.T) {
    rec := httptest.NewRecorder()
    reportHandler(rec, httptest.NewRequest("GET", "/report?bulan=2026-01", nil))

    path := filepath.Join("testdata", t.Name()+".golden")
    if *update {
        os.MkdirAll("testdata", 0o755)
        os.WriteFile(path, rec.Body.Bytes(), 0o644)
    }
    want, err := os.ReadFile(path)
    if err != nil {
        t.Fatalf("baca golden: %v (jalankan dengan -update)", err)
    }
    if !bytes.Equal(rec.Body.Bytes(), want) {
        t.Errorf("respons berbeda dari %s", path)
    }
}
```

Alurnya:

```
1. tulis/ubah handler
2. go test ./... -run TestReport -update   → golden ditulis ulang
3. git diff testdata/                      → REVIEW perubahannya seperti review kode
4. commit golden bersama kodenya
```

Direktori `testdata` diabaikan oleh tool Go saat membangun paket, jadi aman untuk file apa pun.

Jebakan golden file:

- **Data yang berubah setiap run** (timestamp, UUID, urutan map) membuat golden selalu berbeda. Injeksikan clock dan generator ID ke handler, atau normalisasi output sebelum dibandingkan.
- **`-update` tanpa review** mengubah test menjadi "apa pun outputnya, itulah yang benar". Langkah 3 wajib.
- **Pesan gagal yang tidak informatif.** Tunjukkan baris pertama yang berbeda, bukan hanya "berbeda".

---

## 6. Menguji kode client dengan server palsu

Kode yang memanggil API luar (payment, email, service lain) diuji dengan server palsu yang **perilakunya kamu atur**:

```go
func TestInventoryClient_Retry(t *testing.T) {
    var hits atomic.Int32
    srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if r.URL.Path != "/stock/42" {
            t.Errorf("path = %q", r.URL.Path) // Errorf aman dari goroutine handler
        }
        if hits.Add(1) < 3 {
            http.Error(w, "sibuk", http.StatusServiceUnavailable)
            return
        }
        w.Header().Set("Content-Type", "application/json")
        io.WriteString(w, `{"stock":3}`)
    }))
    t.Cleanup(srv.Close)

    c := NewInventoryClient(srv.URL, srv.Client())
    got, err := c.Stock(t.Context(), 42)
    if err != nil || got != 3 || hits.Load() != 3 {
        t.Errorf("got=%d err=%v hits=%d", got, err, hits.Load())
    }
}
```

Hal penting:

- **Base URL harus bisa diinjeksi.** Client yang meng-hardcode `https://api.vendor.com` tidak bisa diuji tanpa trik. Terima base URL dan `*http.Client` di constructor.
- **Handler berjalan di goroutine lain.** `t.Errorf` aman dipanggil dari sana; `t.Fatal`/`t.FailNow` **tidak** boleh (hanya boleh dari goroutine test). State yang dibagi (counter, slice request) harus atomic atau dilindungi mutex, dan `-race` akan menangkapnya jika lupa.
- **`t.Cleanup(srv.Close)`** lebih baik daripada `defer` di helper, karena helper bisa mengembalikan server dan penutupannya tetap terjadi saat test selesai.
- **`t.Context()`** (Go 1.24+) memberi context yang dibatalkan saat test selesai.

### Skenario yang layak diuji

| Perilaku upstream | Yang dibuktikan |
|---|---|
| 200 dengan JSON valid | jalur sukses, decode |
| 404 | dipetakan ke error domain (`ErrNotFound`) |
| 500 / 503 | retry (jika ada), pesan error |
| JSON rusak / field hilang | error decode yang jelas |
| Body sangat besar | `io.LimitReader` bekerja |
| Lambat (tidur > timeout) | timeout client bekerja |
| Menutup koneksi di tengah (`panic(http.ErrAbortHandler)`) | error jaringan ditangani |

### Alternatif tanpa server: RoundTripper palsu

Untuk test unit yang hanya butuh "jawab X saat dipanggil Y", `http.Client{Transport: fakeRT}` lebih ringan (lihat topik http.Client). Gunakan `httptest.Server` saat kamu ingin membuktikan perilaku jaringan: timeout, header yang benar-benar terkirim, koneksi yang dipakai ulang.

---

## 7. NewTLSServer

```go
ts := httptest.NewTLSServer(http.HandlerFunc(hello))
defer ts.Close()

_, err = http.Get(ts.URL + "/hello?nama=x")
fmt.Println("http.Get ke TLS:", err)

resp, err = ts.Client().Get(ts.URL + "/hello?nama=x")
fmt.Println("ts.Client():", resp.StatusCode, err, resp.Proto)
```

Output (Go 1.26, port disingkat):

```
http.Get ke TLS: Get "https://127.0.0.1:62270/hello?nama=x": tls: failed to verify certificate: x509: certificate signed by unknown authority
ts.Client(): 200 <nil> HTTP/1.1
```

Server memakai sertifikat self-signed. `ts.Client()` mengembalikan client yang sudah memercayai sertifikat itu. **Jangan** menyelesaikan error ini dengan `InsecureSkipVerify: true` di kode production; di test pun, `ts.Client()` sudah cukup.

Untuk menguji HTTP/2, buat dengan `NewUnstartedServer`, set `ts.EnableHTTP2 = true`, lalu `ts.StartTLS()`.

---

## 8. Menguji timeout dan pembatalan

Test yang melibatkan waktu adalah sumber flaky test nomor satu. Prinsipnya:

1. **Jangan `time.Sleep` lalu berharap.** Tunggu sinyal (channel) dengan batas waktu yang longgar.
2. **Buat bagian lambatnya tak terbatas**, bukan "tidur 2 detik". Handler palsu yang menunggu `r.Context().Done()` tidak pernah selesai sendiri, sehingga hasilnya tidak bergantung pada kecepatan mesin CI.
3. **Batas waktu kecil untuk hal yang diuji, batas besar untuk pengaman test.** Misalnya timeout client 100 ms, tapi test baru dinyatakan gagal setelah 3 detik tanpa sinyal.

```go
func TestClientTimeout(t *testing.T) {
    canceled := make(chan struct{})
    srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        <-r.Context().Done() // tidak pernah menjawab
        close(canceled)
    }))
    t.Cleanup(srv.Close)

    c := &http.Client{Timeout: 100 * time.Millisecond}
    _, err := c.Get(srv.URL)
    var ne net.Error
    if !errors.As(err, &ne) || !ne.Timeout() {
        t.Fatalf("err = %v, mau timeout", err)
    }
    select {
    case <-canceled: // bukti: pembatalan sampai ke server
    case <-time.After(3 * time.Second):
        t.Fatal("server tidak melihat pembatalan")
    }
}
```

Test ini membuktikan dua hal sekaligus: client menyerah tepat waktu, **dan** server berhenti bekerja (tidak ada goroutine yang terus menghitung untuk client yang sudah pergi).

### Timeout dengan Recorder

Untuk handler yang seharusnya berhenti saat context batal, tidak perlu server:

```go
ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
defer cancel()
req := httptest.NewRequest("GET", "/lambat", nil).WithContext(ctx)
done := make(chan struct{})
go func() { h.ServeHTTP(httptest.NewRecorder(), req); close(done) }()
select {
case <-done:
case <-time.After(3 * time.Second):
    t.Fatal("handler tidak menghormati context")
}
```

### srv.Close dan handler yang menggantung

`httptest.Server.Close` menunggu semua request yang sedang berjalan selesai. Handler palsu yang memblokir tanpa memantau context akan membuat `Close` (dan seluruh test) **hang**. Selalu buat handler palsu yang bisa berhenti: pantau `r.Context().Done()` atau channel yang ditutup di `t.Cleanup`.

Untuk kode yang penuh timer (retry dengan backoff, TTL cache), pertimbangkan `testing/synctest` (stabil sejak Go 1.25): waktu di dalam "bubble" maju secara virtual sehingga backoff 10 detik selesai seketika. Untuk test yang memakai jaringan sungguhan seperti `httptest.Server`, tetap pakai pola sinyal + batas waktu di atas.

---

## 9. Menguji handler streaming

`ResponseRecorder` hanya mencatat `Flushed = true`, bukan *kapan* dan *apa* yang di-flush. Ada dua cara menguji streaming:

**Recorder yang mencatat per Flush** (cepat, deterministik):

```go
type chunkRecorder struct {
    *httptest.ResponseRecorder
    chunks []string
    sent   int
}

func (c *chunkRecorder) Flush() {
    if b := c.Body.Bytes(); len(b) > c.sent {
        c.chunks = append(c.chunks, string(b[c.sent:]))
        c.sent = len(b)
    }
    c.ResponseRecorder.Flush()
}
```

Karena `*chunkRecorder` punya method `Flush`, `http.NewResponseController(w).Flush()` di handler akan memanggil versi ini. Test kemudian bisa menegaskan `chunks == []string{"data: 1\n\n", "data: 2\n\n"}`, yang membuktikan setiap event di-flush tersendiri.

**Server sungguhan + baca bertahap** (membuktikan data benar-benar mengalir): baca satu baris, **baru** kirim event berikutnya dari test. Kalau handler lupa Flush, baris pertama tidak pernah tiba dan test gagal karena batas waktu, bukan hang:

```go
br := bufio.NewReader(resp.Body)
events <- Event{Data: "pertama"}
line := readLineWithin(t, br, 3*time.Second) // helper dengan goroutine + select
```

Pola lengkapnya ada di topik Streaming dan di `soal_test.go` topik tersebut.

---

## 10. Helper test yang baik

```go
func doJSON(t *testing.T, h http.Handler, method, target string, body any) *http.Response {
    t.Helper()
    var r io.Reader
    if body != nil {
        b, err := json.Marshal(body)
        if err != nil {
            t.Fatalf("marshal: %v", err)
        }
        r = bytes.NewReader(b)
    }
    req := httptest.NewRequest(method, target, r)
    req.Header.Set("Content-Type", "application/json")
    rec := httptest.NewRecorder()
    h.ServeHTTP(rec, req)
    return rec.Result()
}
```

| Kebiasaan | Alasan |
|---|---|
| `t.Helper()` di baris pertama | Pesan error menunjuk baris di test pemanggil, bukan di dalam helper. |
| `t.Fatalf` untuk kegagalan *persiapan* | Tidak ada gunanya melanjutkan jika request saja gagal dibuat. |
| `t.Errorf` untuk *assertion* | Semua ketidaksesuaian terlihat dalam satu run. |
| `t.Cleanup` untuk resource | Penutupan terjadi walaupun helper sudah return, dan urutannya LIFO. |
| Terima `testing.TB` | Helper bisa dipakai di test dan benchmark. |
| Pesan memuat nama kasus | Di table-driven test, kamu langsung tahu kasus mana yang gagal. |

`t.Fatal` hanya boleh dipanggil dari goroutine test. Dari goroutine lain (handler `httptest.Server`, goroutine yang kamu buat), pakai `t.Error`/`t.Errorf`, atau kirim error lewat channel.

---

## 11. Jebakan yang sering muncul

| Gejala | Penyebab | Perbaikan |
|---|---|---|
| Test lulus, production salah header | Membaca `rec.Header()` setelah handler menulis header terlambat | `rec.Result().Header` |
| `r.PathValue` kosong di test | Handler dipanggil tanpa mux | `req.SetPathValue` atau lewat mux |
| Test JSON gagal karena urutan key/newline | Bandingkan string | Decode ke struct atau bandingkan semantik |
| Test hang di akhir | Handler palsu memblokir tanpa memantau context; `srv.Close` menunggu | Pantau `r.Context().Done()` |
| Flaky di CI | `time.Sleep` + asumsi kecepatan | Sinyal channel + batas waktu longgar |
| Data race di handler palsu | Counter/slice dibagi tanpa sinkronisasi | `atomic` / mutex, jalankan `-race` |
| Test bergantung urutan | State global (`http.DefaultServeMux`, var paket) | Rakit router lewat fungsi, state per test |
| Golden selalu berubah | Timestamp/UUID di output | Injeksi clock/ID, normalisasi |
| Port bentrok | Port tetap (`:8080`) di test | `httptest.NewServer` / `127.0.0.1:0` |

---

## 12. Checklist best practice

1. **Recorder dulu**, Server saat butuh jaringan, TLSServer saat butuh HTTPS.
2. **Uji router yang sama dengan production**, dirakit oleh fungsi yang menerima dependensi.
3. **Table-driven + `t.Run`** dengan nama kasus yang deskriptif.
4. **Periksa status, header penting (lewat `Result()`), dan body**, dalam urutan itu.
5. **JSON: decode ke struct dengan `DisallowUnknownFields`**, atau bandingkan secara semantik.
6. **Golden file untuk output besar**, dan selalu review diff-nya.
7. **Server palsu untuk client**, base URL dan `*http.Client` diinjeksi.
8. **Timeout/cancel: handler palsu yang menunggu context**, sinyal lewat channel, batas waktu longgar.
9. **Streaming: recorder per-Flush** atau baca bertahap dari server sungguhan.
10. **Helper: `t.Helper()`, `t.Cleanup`, `testing.TB`**, dan `t.Fatal` hanya dari goroutine test.
11. **Selalu `go test -race`.**

---

## Ringkasan

- `httptest.NewRequest` + `NewRecorder` menguji handler sebagai pemanggilan fungsi, cepat dan tanpa jaringan.
- `httptest.NewServer` memberi server sungguhan di port acak untuk menguji client, koneksi, dan timeout; `NewTLSServer` + `ts.Client()` untuk HTTPS.
- Recorder tidak menyimulasikan semua perilaku server. Baca header dari `rec.Result()`.
- `r.PathValue` diisi mux. Di test, pakai `req.SetPathValue` atau lewat mux.
- Table-driven test dengan `t.Run` membuat kasus mudah ditambah dan dijalankan satu per satu.
- JSON: decode ketat ke struct atau bandingkan semantik dengan `any` + `reflect.DeepEqual`.
- Golden file untuk output besar, dengan flag `-update` dan review diff.
- Uji timeout dengan handler yang menunggu context, bukan sleep; buktikan pembatalan sampai ke server.
- Streaming diuji dengan recorder yang mencatat per Flush atau pembacaan bertahap.
- Helper yang baik: `t.Helper`, `t.Cleanup`, `t.Errorf` untuk assertion, `t.Fatal` hanya dari goroutine test.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

# Interview: Testing Handler dengan httptest

Interviewer jarang bertanya "bagaimana cara memakai httptest" secara langsung. Biasanya pertanyaannya muncul dalam bentuk "bagaimana kamu menguji endpoint ini?" atau "kode ini sulit dites, kenapa?". Yang dinilai adalah apakah kamu tahu *apa* yang perlu dibuktikan, memilih alat yang tepat, dan menulis test yang tidak flaky. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda httptest.NewRecorder dan httptest.NewServer? Kapan memakai masing-masing?

<details><summary>Lihat jawaban</summary>

`NewRecorder` adalah `ResponseWriter` palsu: handler dipanggil sebagai fungsi biasa (`h.ServeHTTP(rec, req)`), tanpa TCP, sangat cepat. Cocok untuk logika handler, middleware, dan routing.

`NewServer` menjalankan `http.Server` sungguhan di `127.0.0.1` dengan port acak. Cocok untuk menguji kode client (`http.Client`, retry, timeout), perilaku koneksi (disconnect, keep-alive), streaming yang benar-benar mengalir, dan seluruh stack server. `NewTLSServer` untuk HTTPS/HTTP/2, dengan `ts.Client()` yang sudah memercayai sertifikatnya.

Aturan: mulai dari recorder, naik ke server hanya bila yang ingin dibuktikan melibatkan jaringan.

</details>

### Apa saja yang TIDAK disimulasikan ResponseRecorder?

<details><summary>Lihat jawaban</summary>

- Header yang diubah setelah `WriteHeader`/`Write` tetap terlihat di `rec.Header()` (map hidup), padahal di server sungguhan sudah terlambat. Pakai `rec.Result().Header`.
- Tidak ada `Date`, tidak ada framing chunked, `Content-Length` tidak dihitung seperti `http.Server`.
- `r.Context()` tidak batal sendiri; kamu yang memasang context.
- `Flush` hanya mencatat `Flushed = true`, tanpa tahu isi per flush.
- Tidak ada `SetWriteDeadline` (`ResponseController` mengembalikan `ErrNotSupported`), tidak ada Hijack.
- Timeout `http.Server` (Read/Write/Idle) tidak berlaku.

</details>

### Kenapa r.PathValue kosong di test, dan bagaimana memperbaikinya?

<details><summary>Lihat jawaban</summary>

Path value diisi oleh `http.ServeMux` saat mencocokkan pattern seperti `GET /users/{id}`. Jika handler dipanggil langsung dengan `httptest.NewRequest`, tidak ada pencocokan pattern. Dua perbaikan: `req.SetPathValue("id", "42")` (Go 1.22+) untuk unit test handler, atau kirim request lewat mux yang sama dengan production untuk sekaligus menguji routing.

</details>

### Bagaimana menyusun table-driven test untuk handler?

<details><summary>Lihat jawaban</summary>

Slice struct berisi nama kasus, input (method, target, body, header, path value), dan ekspektasi (status, header, body/JSON). Loop dengan `t.Run(tt.name, ...)`: setiap kasus menjadi subtest bernama yang bisa dijalankan sendiri (`-run 'TestX/nama'`), dan kegagalan satu kasus tidak menghentikan yang lain. Di dalamnya: buat request, recorder, panggil handler, lalu assert dengan `t.Errorf` yang memuat "didapat vs mau".

Poin plus: sebutkan bahwa tabel membuat kasus tepi (input kosong, method salah, ID tidak valid, body rusak) murah ditambahkan, dan bahwa setiap bug yang ditemukan di production sebaiknya menjadi satu baris baru di tabel.

</details>

### Bagaimana menguji middleware?

<details><summary>Lihat jawaban</summary>

Bungkus handler "mata-mata" yang mencatat apakah ia dipanggil dan apa yang ia terima (context value, header). Lalu uji: kapan `next` dipanggil dan kapan tidak (misalnya 401 tanpa token), apa yang ditambahkan ke request, apa yang ditambahkan ke response, perilaku saat `next` panic (untuk recover), dan urutan bila beberapa middleware dirangkai (mata-mata mencatat urutan ke slice). Semua cukup dengan recorder.

</details>

### Bagaimana membandingkan respons JSON tanpa library assertion?

<details><summary>Lihat jawaban</summary>

Dua cara:

1. Decode ke struct dengan `json.Decoder` + `DisallowUnknownFields()`, lalu bandingkan field. Ketat terhadap field yang bocor (misalnya `password_hash`).
2. Bandingkan semantik: unmarshal keduanya ke `any`, lalu `reflect.DeepEqual`. Urutan key dan whitespace diabaikan, angka menjadi `float64`.

Jangan membandingkan string mentah: `json.Encoder` menambahkan `\n`, dan urutan key dari map tidak dijamin. Batasan cara kedua: integer > 2^53 kehilangan presisi; pakai `UseNumber()` jika relevan.

</details>

### Apa itu golden file dan apa risikonya?

<details><summary>Lihat jawaban</summary>

File di `testdata/` berisi output yang dianggap benar. Test membandingkan output aktual dengan file itu; flag `-update` menulis ulang file saat perubahan memang disengaja. Cocok untuk output besar (laporan, HTML, JSON panjang).

Risikonya: data non-deterministik (timestamp, UUID, urutan map) membuat test selalu gagal, sehingga perlu injeksi clock/ID atau normalisasi. Dan `-update` tanpa membaca diff membuat test kehilangan makna. Golden diff harus di-review seperti kode.

</details>

### Bagaimana menguji kode yang memanggil API pihak ketiga?

<details><summary>Lihat jawaban</summary>

Desain client agar base URL dan `*http.Client` bisa diinjeksi. Di test, jalankan `httptest.NewServer` dengan handler yang perilakunya diatur per kasus: sukses, 404, 500/503 (untuk retry), JSON rusak, body raksasa, lambat (untuk timeout), dan memutus koneksi (`panic(http.ErrAbortHandler)`). Handler palsu juga bisa memeriksa request yang diterimanya (path, header auth, body). State yang dibagi dengan goroutine handler harus atomic/mutex, dan `t.Fatal` tidak boleh dipanggil dari handler.

Untuk test unit yang sangat sederhana, `RoundTripper` palsu cukup dan lebih cepat.

</details>

### Kenapa t.Fatal tidak boleh dipanggil dari handler httptest.Server?

<details><summary>Lihat jawaban</summary>

`t.Fatal` memanggil `runtime.Goexit` untuk menghentikan goroutine **test**. Handler berjalan di goroutine milik server, sehingga `Goexit` hanya menghentikan goroutine handler. Test tetap jalan dan perilakunya tidak terdefinisi; dokumentasi `testing` melarangnya. Pakai `t.Errorf` (aman dari goroutine mana pun), atau kirim error ke goroutine test lewat channel.

</details>

### Bagaimana menguji timeout tanpa membuat test flaky?

<details><summary>Lihat jawaban</summary>

- Buat sisi lambatnya **tak terbatas**: handler palsu menunggu `r.Context().Done()`, bukan `time.Sleep(2 * time.Second)`. Hasil test tidak bergantung pada kecepatan mesin.
- Timeout yang diuji kecil (100 ms), tapi batas pengaman test besar (beberapa detik) dengan `select` + `time.After`.
- Tunggu **sinyal** (channel ditutup saat server melihat pembatalan), bukan sleep lalu memeriksa.
- Untuk logika berbasis timer tanpa jaringan sungguhan, `testing/synctest` (Go 1.25+) membuat waktu virtual.

Bonus: test seperti ini juga membuktikan pembatalan merambat ke server, sehingga tidak ada pekerjaan sia-sia untuk client yang sudah pergi.

</details>

### Kenapa test bisa hang saat srv.Close()?

<details><summary>Lihat jawaban</summary>

`httptest.Server.Close` menunggu semua request yang sedang berjalan selesai. Handler palsu yang memblokir (misalnya `select {}` atau menunggu channel yang tidak pernah ditutup) tanpa memantau `r.Context()` tidak pernah selesai, sehingga Close menunggu selamanya. Perbaikan: handler palsu selalu memantau `r.Context().Done()`, atau channel yang ditutup di `t.Cleanup` sebelum server ditutup (ingat Cleanup berjalan LIFO).

</details>

### Apa yang membuat sebuah handler sulit dites, dan bagaimana memperbaikinya?

<details><summary>Lihat jawaban</summary>

- Dependensi global (`db` paket-level, `http.DefaultClient`, `time.Now()` langsung) → injeksi lewat struct/constructor atau closure.
- Routing dirakit inline di `main` → fungsi `NewRouter(deps) http.Handler` yang dipakai `main` dan test.
- Handler yang mencampur parsing HTTP, logika bisnis, dan akses data → pisahkan; logika bisnis diuji tanpa HTTP, handler diuji untuk pemetaan input/output dan status.
- Output non-deterministik (UUID, waktu) → generator yang bisa diganti.

Jawaban ini menunjukkan kamu melihat testability sebagai properti desain, bukan urusan test semata.

</details>

---

## Tebak Output

### Soal 1

```go
rec := httptest.NewRecorder()
http.Error(rec, "nama wajib diisi", http.StatusBadRequest)
fmt.Printf("%d %q\n", rec.Code, rec.Body.String())
```

<details><summary>Lihat jawaban</summary>

```
400 "nama wajib diisi\n"
```

`http.Error` selalu menambahkan newline. Test yang membandingkan body dengan `"nama wajib diisi"` akan gagal.

</details>

### Soal 2

```go
late := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    io.WriteString(w, "ok")
    w.Header().Set("X-Telat", "1")
})
rec := httptest.NewRecorder()
late(rec, httptest.NewRequest("GET", "/", nil))
fmt.Printf("%q %q\n", rec.Header().Get("X-Telat"), rec.Result().Header.Get("X-Telat"))
```

<details><summary>Lihat jawaban</summary>

```
"1" ""
```

`rec.Header()` adalah map hidup yang masih bisa diubah setelah body ditulis. `rec.Result()` memakai snapshot saat header "dikirim", yang sama dengan yang diterima client sungguhan (`""`). Test yang membaca `rec.Header()` akan lulus untuk bug ini.

</details>

### Soal 3

```go
h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    fmt.Fprintf(w, "id=%q", r.PathValue("id"))
})
rec := httptest.NewRecorder()
h(rec, httptest.NewRequest("GET", "/users/42", nil))
fmt.Println(rec.Body.String())
```

<details><summary>Lihat jawaban</summary>

```
id=""
```

Tidak ada mux yang mengisi path value. Dengan `req.SetPathValue("id", "42")` atau lewat `mux.Handle("GET /users/{id}", h)`, hasilnya `id="42"`.

</details>

### Soal 4

```go
rec := httptest.NewRecorder()
http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}).
    ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
fmt.Println(rec.Code, rec.Body.Len())
```

<details><summary>Lihat jawaban</summary>

```
200 0
```

Recorder dimulai dengan `Code` 200, sama seperti server yang mengirim 200 bila handler tidak menentukan status.

</details>

### Soal 5

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /users/{id}", func(http.ResponseWriter, *http.Request) {})
mux.HandleFunc("POST /users", func(http.ResponseWriter, *http.Request) {})
rec := httptest.NewRecorder()
mux.ServeHTTP(rec, httptest.NewRequest("DELETE", "/users/1", nil))
fmt.Println(rec.Code, rec.Header().Get("Allow"))
```

<details><summary>Lihat jawaban</summary>

```
405 GET, HEAD
```

Path cocok dengan `/users/{id}` tapi method tidak, jadi mux Go 1.22+ menjawab 405 dengan header `Allow`. Pattern `GET` otomatis juga melayani `HEAD`.

</details>

### Soal 6

```go
ts := httptest.NewTLSServer(h)
defer ts.Close()
_, err := http.Get(ts.URL)
fmt.Println(err != nil)
resp, err := ts.Client().Get(ts.URL)
fmt.Println(resp.StatusCode, err)
```

<details><summary>Lihat jawaban</summary>

```
true
200 <nil>
```

Error pertama berbunyi `... tls: failed to verify certificate: x509: certificate signed by unknown authority`, karena sertifikat test self-signed. `ts.Client()` sudah dikonfigurasi untuk memercayainya. (Server juga mencatat `TLS handshake error ... bad certificate` ke log.)

</details>

### Soal 7

```go
req := httptest.NewRequest("GET", "/hello?nama=Ani", nil)
fmt.Println(req.Host, req.RemoteAddr, req.RequestURI)
```

<details><summary>Lihat jawaban</summary>

```
example.com 192.0.2.1:1234 /hello?nama=Ani
```

Nilai default `httptest.NewRequest`. `192.0.2.1` adalah alamat khusus dokumentasi (RFC 5737). Handler yang membaca IP client dari `RemoteAddr` akan melihat alamat ini di test.

</details>

---

## Live Coding

### Tulis test untuk handler POST /users yang menerima JSON, memvalidasi, dan mengembalikan 201.

<details><summary>Lihat jawaban</summary>

```go
func TestCreateUser(t *testing.T) {
    tests := []struct {
        name       string
        body       string
        wantStatus int
        wantID     bool
    }{
        {"valid", `{"nama":"Ani","email":"ani@x.id"}`, http.StatusCreated, true},
        {"email kosong", `{"nama":"Ani"}`, http.StatusUnprocessableEntity, false},
        {"json rusak", `{"nama":`, http.StatusBadRequest, false},
        {"field asing", `{"nama":"Ani","email":"a@x.id","admin":true}`, http.StatusBadRequest, false},
    }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            store := newMemStore()
            h := NewRouter(store)
            req := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(tt.body))
            req.Header.Set("Content-Type", "application/json")
            rec := httptest.NewRecorder()
            h.ServeHTTP(rec, req)

            res := rec.Result()
            defer res.Body.Close()
            if res.StatusCode != tt.wantStatus {
                t.Fatalf("status = %d, mau %d; body %s", res.StatusCode, tt.wantStatus, rec.Body)
            }
            if !tt.wantID {
                if store.Len() != 0 {
                    t.Errorf("request gagal tapi data tersimpan")
                }
                return
            }
            var got struct {
                ID    int64  `json:"id"`
                Nama  string `json:"nama"`
                Email string `json:"email"`
            }
            dec := json.NewDecoder(res.Body)
            dec.DisallowUnknownFields()
            if err := dec.Decode(&got); err != nil {
                t.Fatalf("decode: %v", err)
            }
            if got.ID == 0 || got.Nama != "Ani" {
                t.Errorf("got %+v", got)
            }
            if loc := res.Header.Get("Location"); loc != fmt.Sprintf("/users/%d", got.ID) {
                t.Errorf("Location = %q", loc)
            }
        })
    }
}
```

Yang dicari interviewer: store baru per kasus (tidak ada state bocor antar kasus), router yang sama dengan production, kasus negatif (validasi, JSON rusak, mass assignment lewat field asing), pemeriksaan efek samping (data tidak tersimpan saat gagal), header dari `Result()`, decode ketat, dan pesan gagal yang menyertakan body untuk debugging.

</details>

### Tulis helper yang menjalankan server palsu dan mengembalikan URL serta pencatat request.

<details><summary>Lihat jawaban</summary>

```go
type recorded struct {
    Method, Path string
    Header       http.Header
    Body         []byte
}

func fakeServer(t *testing.T, status int, body string) (string, func() []recorded) {
    t.Helper()
    var mu sync.Mutex
    var reqs []recorded
    srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        b, _ := io.ReadAll(r.Body)
        mu.Lock()
        reqs = append(reqs, recorded{r.Method, r.URL.Path, r.Header.Clone(), b})
        mu.Unlock()
        w.WriteHeader(status)
        io.WriteString(w, body)
    }))
    t.Cleanup(srv.Close)
    return srv.URL, func() []recorded {
        mu.Lock()
        defer mu.Unlock()
        return slices.Clone(reqs)
    }
}
```

Poin yang dinilai: `t.Helper()`, `t.Cleanup` (bukan `defer` yang akan menutup server sebelum dipakai), mutex untuk slice yang ditulis dari goroutine handler, `Header.Clone()` karena `*http.Request` tidak boleh dipegang dan dibaca lagi setelah handler selesai, dan getter yang mengembalikan salinan supaya pemanggil tidak berbagi slice dengan goroutine handler.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Tahu apa yang dibuktikan.** "Test ini membuktikan bahwa request tanpa token tidak pernah sampai ke handler" jauh lebih kuat daripada "test ini mengecek status 401".
- **Memilih alat yang paling ringan yang cukup.** Recorder untuk handler, server untuk client dan jaringan, TLSServer hanya saat perlu.
- **Test yang stabil.** Tanpa sleep, tanpa port tetap, tanpa state global, lulus dengan `-race`.
- **Testability sebagai desain.** Dependensi yang bisa diinjeksi dan router yang dirakit oleh fungsi.

**Red flag yang harus dihindari:**

- Menjalankan server di `:8080` dalam test, atau memanggil API sungguhan.
- Membandingkan JSON sebagai string mentah.
- `time.Sleep` untuk "menunggu server siap" atau "menunggu timeout".
- `t.Fatal` dari goroutine handler.
- Hanya menguji jalur sukses.

**Cara menjelaskan dengan meyakinkan:**

1. Sebutkan lapisan yang diuji: "Logika bisnis diuji tanpa HTTP; handler diuji dengan recorder untuk pemetaan request → response; client diuji dengan httptest.Server."
2. Tunjukkan tabel kasus: sukses, validasi, not found, error dependensi, input berbahaya.
3. Bahas determinisme: injeksi clock/ID, sinyal channel untuk timeout, `-race`.
4. Tutup dengan trade-off: golden file untuk output besar, tapi dengan review diff.

**Pertanyaan balik yang bagus:** "Di tim ini, test HTTP lebih banyak di level handler dengan recorder, atau end-to-end dengan server sungguhan dan database test?" Ini membuka diskusi tentang piramida test dan menunjukkan kamu memikirkan biaya dan kecepatan suite.

# Interview: Handler, ServeMux & Pattern Routing Go 1.22+

Pertanyaan `net/http` muncul di hampir semua interview backend Go. Junior biasanya ditanya cara membuat endpoint dan membaca parameter. Senior diharapkan paham concurrency handler, urutan penulisan response, aturan routing, dan alasan desain di baliknya. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa itu http.Handler dan http.HandlerFunc? Kenapa keduanya ada?

<details><summary>Lihat jawaban</summary>

`http.Handler` adalah interface dengan satu method `ServeHTTP(ResponseWriter, *Request)`. Server hanya tahu cara memanggil interface ini, jadi semua hal lain (router, middleware, file server) dibangun dengan menyusun handler.

`http.HandlerFunc` adalah tipe fungsi `func(ResponseWriter, *Request)` yang punya method `ServeHTTP` berisi `f(w, r)`. Ia adapter: fungsi biasa bisa dikonversi menjadi `Handler` tanpa membuat struct. `mux.HandleFunc(p, f)` hanyalah `mux.Handle(p, http.HandlerFunc(f))`.

Poin plus: sebutkan bahwa pola "tipe fungsi dengan method" ini idiom Go untuk memenuhi interface satu method, dan bahwa middleware memanfaatkannya.

</details>

### Apakah handler di Go dipanggil secara concurrent? Apa implikasinya?

<details><summary>Lihat jawaban</summary>

Ya. `Server.Serve` menjalankan satu goroutine per koneksi (dan di HTTP/2, satu per stream). Handler yang sama dipanggil bersamaan untuk banyak request. Implikasinya: semua state yang dibagi antar request (field struct handler, variabel yang ditangkap closure, variabel package) harus disinkronkan dengan mutex, atomic, atau channel. Variabel lokal di dalam handler aman.

Jawaban senior: sebutkan bahwa di HTTP/1.1 request dalam satu koneksi keep-alive diproses berurutan, tetapi kamu tidak boleh bergantung pada itu. Sebutkan juga bahwa test handler harus dijalankan dengan `-race`, dan bahwa `*sql.DB`, `*http.Client`, `*slog.Logger` memang aman dipakai bersama.

</details>

### Jelaskan aturan presedensi ServeMux sejak Go 1.22.

<details><summary>Lihat jawaban</summary>

Pattern yang **paling spesifik** menang. Pattern A lebih spesifik dari B jika himpunan request yang cocok dengan A adalah subset ketat dari milik B. Contoh: `GET /users/me` mengalahkan `GET /users/{id}`, dan `GET /users/{id}` mengalahkan `/users/{id}` (tanpa method). Urutan registrasi tidak berpengaruh.

Ada satu pengecualian demi kompatibilitas: jika dua pattern seharusnya konflik dan hanya satu yang punya host, yang ber-host menang.

Bandingkan dengan aturan lama (Go ≤ 1.21): prefix path terpanjang menang, tanpa method dan tanpa wildcard. Perilaku lama bisa diaktifkan dengan `GODEBUG=httpmuxgo121=1`.

</details>

### Apa yang terjadi jika dua pattern konflik? Kenapa desainnya begitu?

<details><summary>Lihat jawaban</summary>

`Handle`/`HandleFunc` panic saat registrasi, dengan pesan yang menyebut kedua pattern, lokasi registrasinya, dan contoh path yang ambigu (misalnya `/posts/latest` untuk `GET /posts/{id}` vs `GET /{resource}/latest`).

Alasannya: konflik routing adalah bug konfigurasi. Lebih baik aplikasi gagal start (atau test gagal di CI) daripada request tertentu diam-diam diarahkan ke handler yang salah di production. Ini juga yang membuat urutan registrasi tidak penting: tidak pernah ada dua pattern yang "seri".

</details>

### Kapan ServeMux membalas 404, 405, dan redirect?

<details><summary>Lihat jawaban</summary>

- **404**: tidak ada pattern yang path-nya cocok (dan tidak ada catch-all `/`).
- **405** + header `Allow`: ada pattern yang path-nya cocok, tapi tidak ada yang method-nya cocok. `GET` otomatis juga melayani `HEAD`, jadi `Allow` berisi `GET, HEAD`.
- **Redirect** (307 di Go 1.26): request ke akar subtree tanpa slash (`/images` saat `"/images/"` terdaftar, atau `/files` saat `"/files/{p...}"` terdaftar), dan path yang tidak bersih (`/a/../b`, `//x`).

Jebakan yang perlu disebut: catch-all `"/"` tanpa method cocok dengan semuanya, jadi ia menelan 404 maupun 405.

</details>

### Jelaskan urutan Header, WriteHeader, dan Write. Apa itu "superfluous WriteHeader"?

<details><summary>Lihat jawaban</summary>

`Header()` mengembalikan map yang bisa diubah sampai status dikirim. `WriteHeader(code)` mengirim status dan men-snapshot header. `Write` pertama memanggil `WriteHeader(200)` jika belum. Setelah itu, perubahan header diabaikan dan `WriteHeader` berikutnya juga diabaikan, sambil mencetak log `http: superfluous response.WriteHeader call from <fungsi> (<file:baris>)`.

Penyebab paling sering: lupa `return` setelah `http.Error(...)`. Hasilnya status error yang benar tapi body tergabung dengan body sukses.

</details>

### Kenapa sebaiknya tidak memakai http.DefaultServeMux di production?

<details><summary>Lihat jawaban</summary>

`DefaultServeMux` adalah variabel global. Package apa pun yang diimport bisa mendaftarkan handler ke sana, contoh klasiknya `import _ "net/http/pprof"` yang memasang `/debug/pprof/` (bisa membocorkan informasi dan memberi vektor DoS). Mux global juga membuat test sulit diisolasi dan berisiko panic konflik antar test. Buat mux sendiri dengan `http.NewServeMux()` dan pasang pprof di port internal terpisah jika dibutuhkan.

</details>

### Apa beda `{id}`, `{path...}`, `{$}`, dan pattern berakhiran `/`?

<details><summary>Lihat jawaban</summary>

- `{id}`: tepat satu segmen tidak kosong.
- `{path...}`: sisa path (boleh kosong), hanya di akhir pattern.
- `{$}`: menandai akhir path; `/{$}` hanya cocok dengan `/`, `/posts/{$}` hanya `/posts/`.
- Berakhiran `/` tanpa `{$}`: subtree, cocok dengan semua path di bawahnya.

Nilai wildcard sudah di-unescape, jadi `/items/a%2Fb` memberi `id = "a/b"`. Penting saat nilai dipakai untuk path file.

</details>

### Kenapa r.Pattern berguna, terutama untuk observability?

<details><summary>Lihat jawaban</summary>

Sejak Go 1.23 `ServeMux` mengisi `r.Pattern` dengan pattern yang cocok, misalnya `GET /users/{id}`. Metrics dan tracing butuh label dengan **kardinalitas rendah**. Memakai `r.URL.Path` menghasilkan satu label per ID user (`/users/1`, `/users/2`, ...), yang bisa membuat Prometheus kehabisan memori. `r.Pattern` memberi satu label per route. Catatan: `r.Pattern` baru terisi setelah mux memilih route, jadi middleware yang membungkus mux harus membacanya **setelah** `next.ServeHTTP` selesai.

</details>

---

## Tebak Output

### Soal 1

```go
m := http.NewServeMux()
m.HandleFunc("get /a", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "a") })
rec := httptest.NewRecorder()
m.ServeHTTP(rec, httptest.NewRequest("GET", "/a", nil))
fmt.Println(rec.Code, strings.TrimSpace(rec.Body.String()))
```

<details><summary>Lihat jawaban</summary>

```
405 Method Not Allowed
```

Method di pattern case-sensitive. `"get"` adalah method yang sah secara sintaks, jadi registrasi berhasil, tapi request `GET` tidak cocok. Karena path-nya cocok dengan pattern bermethod lain, mux membalas 405, bukan 404.

</details>

### Soal 2

```go
h := func(w http.ResponseWriter, r *http.Request) {
    if r.URL.Query().Get("name") == "" {
        http.Error(w, "name wajib", http.StatusBadRequest)
    }
    w.WriteHeader(http.StatusCreated)
    fmt.Fprint(w, "dibuat")
}
rec := httptest.NewRecorder()
h(rec, httptest.NewRequest("POST", "/", nil))
fmt.Printf("%d %q\n", rec.Code, rec.Body.String())
```

<details><summary>Lihat jawaban</summary>

```
400 "name wajib\ndibuat"
```

Lupa `return`. `http.Error` mengirim 400 dan menulis pesan plus newline. `WriteHeader(201)` diabaikan (di server sungguhan muncul log superfluous), tapi `Fprint` tetap menulis ke body. Klien menerima status error dengan body campuran.

</details>

### Soal 3

```go
m := http.NewServeMux()
m.HandleFunc("GET /users/{id}", func(w http.ResponseWriter, r *http.Request) {
    fmt.Fprintf(w, "[%s][%s]", r.PathValue("ID"), r.PathValue("id"))
})
rec := httptest.NewRecorder()
m.ServeHTTP(rec, httptest.NewRequest("GET", "/users/7", nil))
fmt.Println(rec.Body.String())
```

<details><summary>Lihat jawaban</summary>

```
[][7]
```

Nama wildcard case-sensitive, dan `PathValue` untuk nama yang tidak ada mengembalikan string kosong tanpa error. Typo seperti ini hanya tertangkap oleh test.

</details>

### Soal 4

```go
m := http.NewServeMux()
m.HandleFunc("GET /users/me", ...)     // tulis "me"
m.HandleFunc("GET /users/{id}", ...)   // tulis "id=" + id
m.HandleFunc("POST /users", ...)       // tulis "create"
```

Apa status dan body untuk `GET /users/me`, `GET /users/42`, `DELETE /users/42`, `GET /users`, `GET /users/`?

<details><summary>Lihat jawaban</summary>

```
GET /users/me → 200 me
GET /users/42 → 200 id=42
DELETE /users/42 → 405 Method Not Allowed   (Allow: GET, HEAD)
GET /users → 405 Method Not Allowed          (Allow: POST)
GET /users/ → 404 404 page not found
```

`/users/me` lebih spesifik dari `/users/{id}`. `GET /users` cocok path-nya dengan `POST /users`, jadi 405. `/users/` punya segmen terakhir kosong, sedangkan `{id}` butuh segmen tidak kosong, dan tidak ada pattern subtree `/users/`, jadi 404.

</details>

### Soal 5

```go
func salah(w http.ResponseWriter, r *http.Request) {
    fmt.Fprint(w, `{"ok":true}`)
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(http.StatusCreated)
}
// dipanggil dengan httptest.NewRecorder(), lalu:
res := rec.Result()
fmt.Println(res.StatusCode, res.Header.Get("Content-Type"))
```

<details><summary>Lihat jawaban</summary>

```
200 text/plain; charset=utf-8
```

`Write` pertama mengunci status 200. `Content-Type` belum di-set, jadi Go menebak dari isi body: `{"ok":true}` tidak dikenali sebagai JSON oleh `DetectContentType`, sehingga hasilnya `text/plain; charset=utf-8`.

</details>

---

## Live Coding

### Tulis handler `GET /users/{id}` yang memvalidasi id, membaca dari store yang aman untuk concurrency, dan membalas JSON. Sertakan test-nya.

<details><summary>Lihat jawaban</summary>

```go
type User struct {
    ID   int    `json:"id"`
    Name string `json:"name"`
}

type UserStore struct {
    mu    sync.RWMutex
    users map[int]User
}

func (s *UserStore) Get(w http.ResponseWriter, r *http.Request) {
    id, err := strconv.Atoi(r.PathValue("id"))
    if err != nil || id <= 0 {
        writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id tidak valid"})
        return
    }
    s.mu.RLock()
    u, ok := s.users[id]
    s.mu.RUnlock()
    if !ok {
        writeJSON(w, http.StatusNotFound, map[string]string{"error": "user tidak ditemukan"})
        return
    }
    writeJSON(w, http.StatusOK, u)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
    b, err := json.Marshal(v)
    if err != nil {
        http.Error(w, "internal error", http.StatusInternalServerError)
        return
    }
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(status)
    w.Write(b)
}

func TestGetUser(t *testing.T) {
    s := &UserStore{users: map[int]User{1: {1, "Budi"}}}
    mux := http.NewServeMux()
    mux.HandleFunc("GET /users/{id}", s.Get)

    for _, c := range []struct {
        path string
        code int
    }{{"/users/1", 200}, {"/users/2", 404}, {"/users/abc", 400}} {
        rec := httptest.NewRecorder()
        mux.ServeHTTP(rec, httptest.NewRequest("GET", c.path, nil))
        if rec.Code != c.code {
            t.Errorf("%s → %d, mau %d", c.path, rec.Code, c.code)
        }
    }
}
```

Yang dicari interviewer:

- Validasi input menjadi 400, bukan 500.
- `return` setelah setiap response error.
- Lock yang dilepas sebelum menulis ke jaringan, dan `RWMutex` untuk beban baca.
- Test yang melewati **mux**, bukan memanggil handler langsung. Kalau dipanggil langsung, `r.PathValue` kosong karena tidak ada mux yang mengisinya (kecuali kamu memanggil `req.SetPathValue` sendiri).

</details>

### Di Go ≤ 1.21 tidak ada method di pattern. Tulis helper `methods(map[string]http.Handler) http.Handler` yang membalas 405 dengan header Allow yang benar.

<details><summary>Lihat jawaban</summary>

```go
func methods(hs map[string]http.Handler) http.Handler {
    if h, ok := hs[http.MethodGet]; ok {
        if _, has := hs[http.MethodHead]; !has {
            hs[http.MethodHead] = h // GET juga melayani HEAD
        }
    }
    allow := slices.Sorted(maps.Keys(hs))
    allowHeader := strings.Join(allow, ", ")
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        h, ok := hs[r.Method]
        if !ok {
            w.Header().Set("Allow", allowHeader)
            http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
            return
        }
        h.ServeHTTP(w, r)
    })
}
```

Poin yang dinilai: header `Allow` dihitung sekali (bukan per request), terurut supaya deterministik, `HEAD` diturunkan dari `GET`, dan map hanya dibaca setelah konstruksi sehingga aman dipakai bersamaan. Lalu sebutkan bahwa sejak Go 1.22 semua ini sudah dikerjakan `ServeMux`.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Paham bahwa handler berjalan concurrent.** Ini pembeda terbesar antara developer yang "bisa bikin endpoint" dan yang siap menangani production. Sebutkan `-race` tanpa diminta.
- **Detail response yang benar:** urutan header/status/body, `return` setelah error, `Content-Type` eksplisit, 400 vs 404 vs 500 yang tepat.
- **Mengenal fitur standar library terbaru.** Menjawab "pakai gorilla/mux untuk path parameter" di tahun ini terdengar ketinggalan. Tahu bahwa `ServeMux` 1.22+ sudah mendukung method, wildcard, dan presedensi adalah nilai plus.

**Red flag yang harus dihindari:**

- Mengatakan "Go membuat thread per request" atau "handler dijalankan satu per satu".
- Menyimpan state request (user saat ini, request ID) di field struct handler. Itu dibagi antar semua request.
- Memakai `DefaultServeMux` dan `http.ListenAndServe` tanpa timeout di contoh kode "production".
- Tidak tahu kenapa header yang di-set setelah `Write` tidak sampai ke klien.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari interface: "Semuanya `http.Handler`. Router dan middleware hanyalah handler yang memanggil handler lain."
2. Jelaskan aliran: listener → goroutine per koneksi → mux → handler.
3. Tunjukkan konsekuensi: concurrency, urutan response, aturan presedensi.
4. Tutup dengan praktik: mux sendiri, method di pattern, `r.Pattern` untuk metrics, test dengan `httptest` dan `-race`.

**Pertanyaan balik yang bagus:** "Di service kalian, routing memakai `ServeMux` bawaan atau router pihak ketiga? Apa alasannya?" Ini membuka diskusi trade-off, bukan sekadar hafalan API.

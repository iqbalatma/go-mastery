# Latihan: Handler, ServeMux & Pattern Routing Go 1.22+

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/06-http/01-handler/`.

Semua test memakai `httptest.NewRecorder` atau `httptest.NewServer` di `127.0.0.1`, tanpa jaringan luar. Beberapa test memanggil handler-mu dari banyak goroutine sekaligus dengan race detector aktif, persis seperti server sungguhan.

**Aturan main:** Soal 3 wajib memakai `http.ServeMux` Go 1.22+. Soal 4 dan 5 **tidak boleh** memakai `http.ServeMux`: tujuannya membangun pencocokan pattern sendiri.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar. Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — Hello ⭐

**Test:** `TestPemanasan01Hello`

Tulis `Hello(w, r)` yang membalas `Halo, <nama>!` dengan nama dari query string `?nama=`. Jika kosong atau tidak ada, pakai `dunia`. Set `Content-Type: text/plain; charset=utf-8`.

```
GET /hello?nama=Budi            → 200 "Halo, Budi!"
GET /hello?nama=Siti%20Aminah   → 200 "Halo, Siti Aminah!"
GET /hello                      → 200 "Halo, dunia!"
```

<details><summary>Petunjuk</summary>

`r.URL.Query().Get("nama")` mengembalikan string kosong jika parameter tidak ada, dan sudah men-decode `%20`. Set header sebelum `fmt.Fprintf(w, ...)`.

</details>

---

## Pemanasan 2 — NewMux ⭐

**Test:** `TestPemanasan02NewMux`

Kembalikan `*http.ServeMux` dengan dua route:

```
GET /ping         → "pong"
GET /users/{id}   → "user <id>"
```

Test juga memeriksa bahwa `POST /ping` mendapat **405** dan `GET /users` serta `GET /users/1/posts` mendapat **404**. Kamu tidak perlu menulis kode apa pun untuk itu: cukup tulis method di pattern.

<details><summary>Petunjuk</summary>

`mux.HandleFunc("GET /users/{id}", func(w http.ResponseWriter, r *http.Request) { ... })`, lalu `r.PathValue("id")`.

</details>

---

## Soal 1 — WriteJSON ⭐

**Test:** `TestSoal01WriteJSON`

Helper yang akan kamu pakai di semua handler JSON. `WriteJSON(w, status, v)`:

- Men-set `Content-Type: application/json` **sebelum** `WriteHeader`.
- Encode `v` ke memori dulu. Jika gagal (misalnya `v` berisi `chan`), balas **500** dengan body `{"error":"internal server error"}` dan kembalikan error-nya.
- Jika sukses, tulis `status` lalu body JSON (boleh diakhiri newline).

```go
WriteJSON(w, 201, map[string]any{"id": 7})  // 201, {"id":7}
WriteJSON(w, 200, []int{})                  // 200, []
WriteJSON(w, 200, map[string]any{"c": make(chan int)}) // 500, error != nil
```

Test membaca header dari `rec.Result()`, yaitu snapshot saat `WriteHeader`. Header yang di-set terlambat tidak akan terlihat.

<details><summary>Petunjuk</summary>

`json.Marshal` dulu, baru putuskan status. Lihat "Pola WriteJSON yang benar" di materi bagian 8.

</details>

---

## Soal 2 — HitCounter ⭐⭐

**Test:** `TestSoal02HitCounter`

`HitCounter` adalah handler berbentuk struct yang menghitung request per `r.URL.Path` dan membalas `"<path>: <hitungan>"`.

```
GET /a → "/a: 1"
GET /a → "/a: 2"
GET /b → "/b: 1"
```

- **Zero value siap pakai**: `var c HitCounter` langsung bisa melayani request (map belum dibuat!).
- `Hits(path)` mengembalikan hitungan path (0 jika belum pernah).
- Test menjalankan 100 request bersamaan plus request lewat server HTTP sungguhan. Hitungan harus tepat dan tidak boleh ada data race.

<details><summary>Petunjuk</summary>

Lock `c.mu` di awal `ServeHTTP`, lakukan lazy init `if c.hits == nil { c.hits = map[string]int{} }` **di dalam lock**, naikkan hitungan, simpan nilainya ke variabel lokal, unlock, baru tulis response. Menulis ke jaringan sambil memegang lock membuat semua request mengantre di belakang klien yang lambat.

</details>

---

## Soal 3 — Item API dengan ServeMux ⭐⭐

**Test:** `TestSoal03ItemAPI`

Bangun REST API in-memory dengan `http.ServeMux`:

| Request | Response |
|---|---|
| `GET /items` | 200, JSON array semua item terurut ID (`[]` jika kosong) |
| `POST /items` body `{"name":"kopi"}` | 201, JSON item baru, header `Location: /items/1` |
| `POST /items` JSON rusak / `name` kosong | 400 |
| `GET /items/{id}` | 200 + JSON item; 400 jika id bukan angka; 404 jika tidak ada |
| `DELETE /items/{id}` | 204; 400 jika id bukan angka; 404 jika tidak ada |
| method lain (`PUT /items/2`, `PATCH /items`) | 405 + header `Allow` (otomatis dari ServeMux) |

- ID mulai dari 1 dan terus naik, tidak dipakai ulang setelah delete.
- Setiap pemanggilan `NewItemAPI()` punya store sendiri.
- Test mengirim 50 `POST` bersamaan: ID harus unik 1..50 dan `GET /items` harus terurut.

```
POST /items {"name":"kopi"}  → 201 {"id":1,"name":"kopi"}   Location: /items/1
POST /items {"name":"teh"}   → 201 {"id":2,"name":"teh"}
DELETE /items/1              → 204
GET /items                   → 200 [{"id":2,"name":"teh"}]
PUT /items/2                 → 405  Allow: DELETE, GET, HEAD
```

<details><summary>Petunjuk</summary>

- Simpan state di variabel lokal `NewItemAPI` (map, counter, mutex) yang ditangkap closure handler. Setiap pemanggilan `NewItemAPI` jadi punya state sendiri.
- `strconv.Atoi(r.PathValue("id"))` gagal → 400.
- Map tidak terurut: salin ke slice lalu `slices.SortFunc`. Mulai dengan `make([]Item, 0, len(items))` supaya hasilnya `[]`, bukan `null`.
- Pakai `WriteJSON` dari Soal 1. Header `Location` harus di-set sebelum `WriteJSON` memanggil `WriteHeader`.

</details>

---

## Soal 4 — MatchPattern ⭐⭐

**Test:** `TestSoal04MatchPattern`

Langkah pertama membangun router sendiri: cocokkan satu path dengan satu pattern.

- Pisahkan pattern dan path per `/`. Segmen literal harus sama persis.
- `{nama}` cocok dengan tepat **satu segmen yang tidak kosong**.
- `{nama...}` (hanya di segmen terakhir) cocok dengan sisa path, **boleh kosong**.
- Cocok → map wildcard (non-nil, kosong jika tanpa wildcard) dan `true`. Tidak cocok → `nil, false`.

| Pattern | Path | Hasil |
|---|---|---|
| `/users/{id}` | `/users/42` | `map[id:42], true` |
| `/users/{id}` | `/users/` | `nil, false` |
| `/users/{uid}/posts/{pid}` | `/users/7/posts/99` | `map[pid:99 uid:7], true` |
| `/files/{path...}` | `/files/a/b/c.txt` | `map[path:a/b/c.txt], true` |
| `/files/{path...}` | `/files/` | `map[path:], true` |
| `/files/{path...}` | `/files` | `nil, false` |
| `/` | `/` | `map[], true` |
| `/a/` | `/a` | `nil, false` |

<details><summary>Petunjuk</summary>

`strings.Split("/users/42", "/")` menghasilkan `["", "users", "42"]`, dan `strings.Split("/users/", "/")` menghasilkan `["", "users", ""]`. Segmen kosong di akhir inilah yang membedakan `/a` dan `/a/`. Untuk `{x...}` di index `i`, sisa path adalah `strings.Join(segPath[i:], "/")`, asalkan index `i` ada di path.

</details>

---

## Soal 5 — Mini Router ⭐⭐⭐

**Test:** `TestSoal05Router`

Bangun `Router` dengan `Handle(method, pattern, h)` dan `ServeHTTP`, memakai `MatchPattern`:

1. **Zero value siap pakai**, dan `ServeHTTP` aman dipanggil bersamaan.
2. `method == ""` berarti semua method. Route `GET` juga melayani `HEAD`.
3. **Presedensi** (urutan registrasi tidak boleh berpengaruh): dari semua route yang path **dan** method-nya cocok, pilih yang paling spesifik. Bandingkan segmen pattern dari kiri; di segmen pertama yang jenisnya berbeda, literal > `{x}` > `{x...}`. Jika seri, route dengan method spesifik menang atas route `""`.
4. Tidak ada route yang path-nya cocok → **404** (`http.NotFound`).
5. Ada path yang cocok tapi tidak ada method yang cocok → **405** dengan header `Allow` berisi method dari semua route yang path-nya cocok, terurut, dipisah `", "`, dan `HEAD` ikut jika ada `GET`.
6. Sebelum memanggil handler, panggil `r.SetPathValue(nama, nilai)` untuk setiap wildcard, supaya handler bisa memakai `r.PathValue`.

```go
rt.Handle("GET", "/users/{id}", getUser)
rt.Handle("GET", "/users/me", me)
rt.Handle("DELETE", "/users/{id}", delUser)
rt.Handle("GET", "/files/{path...}", files)
rt.Handle("GET", "/files/{id}", oneFile)

GET    /users/me     → me            (literal > wildcard)
DELETE /users/me     → delUser       (hanya route DELETE yang method-nya cocok)
GET    /files/b.txt  → oneFile       ({x} > {x...})
GET    /files/a/b    → files
PUT    /users/42     → 405  Allow: DELETE, GET, HEAD
GET    /nope         → 404
```

<details><summary>Petunjuk</summary>

- Simpan route di slice dan lindungi dengan `sync.RWMutex` (Handle menulis, ServeHTTP membaca).
- Di `ServeHTTP`, iterasi semua route. Untuk setiap path yang cocok, catat method-nya ke set `allow`. Jika method juga cocok, bandingkan dengan kandidat terbaik sejauh ini memakai fungsi `moreSpecific(a, b route) bool`.
- Jenis segmen: berakhiran `...}` → 0, diawali `{` → 1, lainnya → 2. Angka lebih besar = lebih spesifik.
- Ingat `"HEAD"` ke set `allow` saat menemukan route `GET`, lalu urutkan dengan `slices.Sort`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan dukungan `{$}` ke `MatchPattern` dan `Router`.
2. Deteksi konflik saat `Handle`: panic jika dua route punya method sama dan pattern yang "sama bentuknya" (misalnya `/a/{x}` dan `/a/{y}`), seperti yang dilakukan `ServeMux`.
3. Ganti scan linear dengan tree per segmen (lihat materi bagian 9), lalu buat benchmark untuk 1.000 route.

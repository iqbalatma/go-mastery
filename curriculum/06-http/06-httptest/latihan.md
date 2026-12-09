# Latihan: Testing Handler dengan httptest

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/06-http/06-httptest/`.

Topik ini sedikit berbeda: yang kamu tulis adalah **helper test**, yaitu fungsi-fungsi kecil yang nantinya kamu pakai berulang di test handler dan test client di proyekmu sendiri. `soal_test.go` menguji helper-helper itu. Untuk `RunTable`, test memakai `testing.TB` palsu yang mencatat setiap `Errorf`, supaya bisa memeriksa *pesan* yang dihasilkan helper-mu tanpa membuat test sungguhan gagal.

Semua berjalan lokal (`httptest`, `t.TempDir()`), tanpa jaringan luar dan tanpa library assertion.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (NewRequest + NewRecorder, membaca respons JSON). Soal 1–6 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — DoRequest ⭐

**Test:** `TestPemanasan01DoRequest`

Bungkus pola `NewRequest` + `NewRecorder` + `ServeHTTP` menjadi satu fungsi.

```go
rec := DoRequest(h, "POST", "/x?a=1", strings.NewReader("isi"))
rec.Code          // status dari handler
rec.Body.String() // body dari handler

DoRequest(h, "", "/kosong", nil) // method kosong → GET
```

<details><summary>Petunjuk</summary>

`httptest.NewRequest(method, target, body)` menerima `body` nil. Buat `rec := httptest.NewRecorder()`, panggil `h.ServeHTTP(rec, req)`, kembalikan `rec`.

</details>

---

## Pemanasan 2 — DecodeJSON ⭐

**Test:** `TestPemanasan02DecodeJSON`

Decode body recorder ke `v` secara **ketat**.

| Respons | Hasil |
|---|---|
| `Content-Type: application/json; charset=utf-8`, `{"id":7,"nama":"Ani"}\n` | sukses |
| `Content-Type: text/plain` atau tanpa Content-Type | error |
| field yang tidak ada di struct (`"umur"`) | error |
| `{"id":1}{"id":2}` (data sisa) | error |
| bukan JSON | error |

<details><summary>Petunjuk</summary>

- `strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json")`.
- `dec := json.NewDecoder(rec.Body)`, `dec.DisallowUnknownFields()`, `dec.Decode(v)`.
- Untuk data sisa: setelah Decode, panggil `dec.Token()`. Jika tidak ada apa-apa lagi (selain whitespace), hasilnya `io.EOF`.

</details>

---

## Soal 1 — JSONEqual ⭐⭐

**Test:** `TestSoal01JSONEqual`

Bandingkan dua JSON secara makna.

```go
JSONEqual(`{"a":1,"b":[1,2]}`, `{ "b": [1, 2], "a": 1 }`) // true, nil   (urutan key & spasi diabaikan)
JSONEqual(`{"a":1}`, `{"a":1.0}`)                          // true, nil   (angka dibandingkan nilainya)
JSONEqual(`[1,2]`, `[2,1]`)                                // false, nil  (urutan array penting)
JSONEqual(`{"a":null}`, `{}`)                              // false, nil
JSONEqual(`{"a":{"x":"1"}}`, `{"a":{"x":1}}`)              // false, nil  (string "1" ≠ angka 1)
JSONEqual(`{"a":1}`, `{"a":1`)                             // false, error
JSONEqual(`{}`, `{} {}`)                                   // false, error
```

(Argumen sebenarnya bertipe `[]byte`.)

<details><summary>Petunjuk</summary>

`json.Unmarshal` ke variabel `any` untuk keduanya, lalu `reflect.DeepEqual`. `json.Unmarshal` sudah menolak data sisa setelah nilai pertama.

</details>

---

## Soal 2 — RunTable ⭐⭐

**Test:** `TestSoal02RunTable`

Helper table-driven: jalankan setiap `Case` terhadap handler dan laporkan **setiap** ketidaksesuaian dengan `t.Errorf`. Pesan wajib memuat `Case.Name`.

```go
RunTable(t, h, []Case{
    {Name: "ambil user", Target: "/users/42", PathValues: map[string]string{"id": "42"},
        WantStatus: 200, WantBody: `"id":"42"`,
        WantHeader: map[string]string{"Content-Type": "application/json"}},
    {Name: "buat user", Method: "POST", Target: "/users/7", Body: "data",
        PathValues: map[string]string{"id": "7"}, WantStatus: 200},
})
```

Yang diuji:

- `t.Helper()` dipanggil.
- Handler dipanggil **langsung** (bukan lewat mux), jadi `PathValues` harus dipasang dengan `req.SetPathValue`.
- Kasus yang gagal (status, body, header) masing-masing dilaporkan dengan namanya; kasus yang lolos tidak menghasilkan pesan.
- Tidak memakai `t.Fatal` (semua kasus tetap diperiksa).
- `WantStatus` 0 dan `WantBody` kosong berarti tidak dicek.

<details><summary>Petunjuk</summary>

Loop biasa atas `cases`. Untuk setiap kasus: tentukan method (default GET), `httptest.NewRequest(method, c.Target, strings.NewReader(c.Body))`, pasang path value, `ServeHTTP` ke recorder baru, lalu tiga blok `if` dengan `t.Errorf("%s: status = %d, mau %d", c.Name, ...)`.

Kenapa bukan `t.Run`? `testing.TB` tidak punya method `Run` (ia juga dipakai oleh benchmark). Di proyekmu sendiri, versi dengan `*testing.T` dan `t.Run` per kasus lebih nyaman.

</details>

---

## Soal 3 — CheckGolden ⭐⭐

**Test:** `TestSoal03CheckGolden`

Bandingkan output dengan golden file.

```go
CheckGolden("testdata/user.golden", got, true)  // tulis (buat folder testdata bila belum ada)
CheckGolden("testdata/user.golden", got, false) // nil jika sama persis
```

- File belum ada → error yang membungkus `fs.ErrNotExist` (`errors.Is` harus bekerja).
- Berbeda → error memuat `"baris N"` (baris pertama yang berbeda, mulai dari 1) **dan** isi baris itu di kedua sisi. Format persisnya bebas, misalnya `testdata/user.golden berbeda di baris 3: got "  \"nama\": \"Budi\"" want "  \"nama\": \"Ani\""`.
- Perbedaan newline di akhir file tetap terdeteksi.

Test memakai `t.TempDir()`, jadi tidak ada file yang tertinggal di repo.

<details><summary>Petunjuk</summary>

- Update: `os.MkdirAll(filepath.Dir(path), 0o755)` lalu `os.WriteFile`.
- Bandingkan dulu dengan `bytes.Equal`. Jika beda, `strings.Split` keduanya per `"\n"` dan cari index pertama yang berbeda, termasuk saat salah satu sisi lebih pendek.
- Bungkus error baca dengan `fmt.Errorf("...: %w", err)`.

</details>

---

## Soal 4 — FakeUpstream ⭐⭐

**Test:** `TestSoal04FakeUpstream`

Server palsu untuk menguji kode client.

```go
f := NewFakeUpstream(t)               // server ditutup otomatis saat test selesai
f.Reply("GET /users/{id}", 200, `{"ok":true}`)
http.Get(f.URL() + "/users/5")        // 200 {"ok":true}
f.Calls("GET /users/{id}")            // 1
f.Reply("GET /users/{id}", 503, "sibuk") // ganti jawaban; tidak boleh panic
http.Get(f.URL() + "/tidak-ada")      // 404
```

Yang diuji: 20 request paralel (dengan `-race`), penggantian jawaban, 404 untuk path tak terdaftar, `Calls` untuk pattern tak dikenal = 0, dan server **sudah mati** setelah subtest yang membuatnya selesai.

<details><summary>Petunjuk</summary>

- Simpan `*httptest.Server`, `*http.ServeMux`, mutex, map jawaban, dan map hitungan.
- `t.Cleanup(srv.Close)`.
- `http.ServeMux` panic jika pattern yang sama didaftarkan dua kali. Daftarkan handler hanya pada `Reply` pertama untuk pattern itu; handler membaca jawaban terbaru dari map (di bawah lock).

</details>

---

## Soal 5 — ChunkRecorder ⭐⭐

**Test:** `TestSoal05ChunkRecorder`

Recorder yang mencatat isi body per Flush, untuk menguji handler streaming.

```go
cr := NewChunkRecorder()
// handler: Write "a", Flush, Write "b", Write "c", Flush, Flush, Write "d"
h.ServeHTTP(cr, req)
cr.Chunks        // ["a", "bc"]   (Flush tanpa data baru tidak dicatat; "d" belum di-flush)
cr.Body.String() // "abcd"
cr.Flushed       // true
```

Handler di test memanggil `http.NewResponseController(w).Flush()`, jadi method `Flush` milikmu yang harus terpanggil.

<details><summary>Petunjuk</summary>

Simpan berapa byte yang sudah dicatat (`sent`). Di `Flush`: `b := c.Body.Bytes()`; jika `len(b) > c.sent`, append `string(b[c.sent:])` dan perbarui `sent`. Terakhir panggil `c.ResponseRecorder.Flush()` (method milik field yang di-embed).

</details>

---

## Soal 6 — BlockingHandler ⭐⭐

**Test:** `TestSoal06BlockingHandler`

Handler palsu yang tidak pernah menjawab sampai request-nya dibatalkan, plus channel yang ditutup saat pembatalan pertama terlihat. Ini alat untuk membuktikan bahwa timeout di sisi client **benar-benar sampai** ke server.

Yang diuji:

- Dengan recorder dan request ber-context yang habis dalam 50 ms: `ServeHTTP` return dan channel tertutup.
- Dengan `httptest.Server` dan client `Timeout: 100ms`: tiga request paralel semuanya timeout, channel tertutup, dan **tidak ada panic** karena menutup channel dua kali.
- Setiap panggilan `BlockingHandler()` punya channel sendiri.

<details><summary>Petunjuk</summary>

`ch := make(chan struct{})`, `var once sync.Once`. Handler: `<-r.Context().Done()` lalu `once.Do(func() { close(ch) })`. Kembalikan handler dan `ch`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Pakai helper-helper ini untuk menulis test lengkap bagi salah satu handler di topik Handler atau Middleware modul ini (misalnya middleware Auth: kapan `next` dipanggil, apa yang masuk ke context).
2. Tambahkan flag `-update` di test-mu sendiri (`var update = flag.Bool("update", false, "...")`) dan pakai `CheckGolden` untuk respons JSON yang sudah di-indent.
3. Ubah `FakeUpstream` agar juga menyimpan body dan header request terakhir per pattern, lalu uji bahwa `AuthTransport` dari topik http.Client benar-benar mengirim header `Authorization`.

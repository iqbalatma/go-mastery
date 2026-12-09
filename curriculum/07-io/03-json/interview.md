# Interview: JSON: Streaming, Custom Marshal & Jebakan

Hampir semua interview backend Go menyentuh JSON, biasanya lewat pertanyaan yang terlihat sederhana: "kenapa response-nya `null`?", "bagaimana mengirim enum sebagai string?", "file JSON 5 GB, bagaimana memprosesnya?". Interviewer ingin melihat apakah kamu tahu perilaku default `encoding/json` yang mengejutkan, bisa menulis marshaler kustom tanpa jebakan, dan berpikir streaming untuk data besar. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Bagaimana `encoding/json` tahu field mana yang harus di-encode?

<details><summary>Lihat jawaban</summary>

Lewat reflection. Saat pertama kali bertemu sebuah tipe, ia memeriksa field-field yang diekspor, membaca struct tag `json`, menangani embedded struct, lalu membangun fungsi encoder/decoder khusus tipe itu dan menyimpannya di cache (`sync.Map` dengan key `reflect.Type`). Pemakaian berikutnya langsung memakai cache.

Konsekuensi yang perlu disebut: field huruf kecil diabaikan, panggilan pertama untuk tipe baru lebih lambat, `map[string]any` lebih lambat dari struct karena tipe dinamis harus diperiksa per nilai, dan tipe yang mengimplementasikan `json.Marshaler`/`encoding.TextMarshaler` didahulukan.

</details>

### Apa beda `omitempty` dan `omitzero`?

<details><summary>Lihat jawaban</summary>

`omitempty` menghilangkan field jika nilainya false, 0, nil pointer/interface, atau slice/map/string/array dengan panjang 0. Struct tidak pernah dianggap kosong, sehingga `time.Time{}` tetap muncul sebagai `"0001-01-01T00:00:00Z"`.

`omitzero` (Go 1.24) menghilangkan field jika nilainya zero value tipe tersebut, termasuk struct. Jika tipe punya method `IsZero() bool`, method itu yang dipakai. Bedanya terlihat pada slice kosong non-nil: `omitempty` menghilangkannya (len 0), `omitzero` tidak (bukan zero value). Keduanya bisa dipakai bersama.

</details>

### Kenapa API kamu mengembalikan `null` dan bukan `[]`? Bagaimana mencegahnya secara sistematis?

<details><summary>Lihat jawaban</summary>

Nil slice di-marshal menjadi `null`; hanya slice non-nil berpanjang 0 yang menjadi `[]`. Pola `var items []Item` lalu `append` di dalam loop query menghasilkan nil jika query kosong.

Pencegahan: inisialisasi `items := []Item{}` atau `make([]Item, 0)` di layer yang membangun response, buat test kontrak untuk kasus kosong, atau normalisasi di constructor DTO. `encoding/json/v2` (eksperimental) mengubah default ini menjadi `[]`.

</details>

### Bagaimana membuat `MarshalJSON` kustom yang hanya mengubah satu field tanpa rekursi tak hingga?

<details><summary>Lihat jawaban</summary>

Definisikan tipe baru di dalam method dengan struktur yang sama tapi tanpa method set, lalu embed dan timpa field yang ingin diubah:

```go
func (e Event) MarshalJSON() ([]byte, error) {
    type alias Event
    return json.Marshal(struct {
        alias
        CreatedAt int64 `json:"created_at"`
    }{alias(e), e.CreatedAt.Unix()})
}
```

`type alias Event` adalah type definition, jadi tidak mewarisi `MarshalJSON`. Memanggil `json.Marshal(e)` langsung akan memanggil `Event.MarshalJSON` lagi tanpa henti sampai `fatal error: stack overflow`, yang tidak bisa di-recover dan mematikan proses.

Poin plus: sebut bahwa type alias sungguhan (`type alias = Event`) tetap rekursi, dan bahwa field luar menang karena kedalamannya lebih dangkal.

</details>

### Kenapa `MarshalJSON` sebaiknya memakai receiver value?

<details><summary>Lihat jawaban</summary>

Method dengan receiver pointer hanya ada di method set `*T`. Encoder hanya bisa memanggilnya jika nilai yang di-encode addressable. `json.Marshal(T{})` atau field `T` di dalam struct yang dioper sebagai nilai tidak addressable, sehingga `MarshalJSON` **diam-diam tidak dipanggil** dan encoder memakai jalur default. Elemen slice addressable, jadi `[]T` justru memanggilnya. Perilaku yang tidak konsisten ini sulit di-debug. Receiver value bekerja di semua kasus.

`UnmarshalJSON` sebaliknya harus pointer, karena ia mengubah nilai.

</details>

### Bagaimana menangani JSON polimorfik, misalnya webhook dengan field `type` yang menentukan isi `data`?

<details><summary>Lihat jawaban</summary>

Decode dua tahap dengan `json.RawMessage`:

```go
type Envelope struct {
    Type string          `json:"type"`
    Data json.RawMessage `json:"data"`
}
```

Tahap pertama membaca `Type` dan menyimpan `Data` sebagai byte mentah. Tahap kedua `switch Type` lalu `json.Unmarshal(Data, &konkret)`. Selalu sediakan `default` yang mengembalikan error untuk type tak dikenal, supaya event baru dari provider tidak diam-diam terabaikan (atau tangani secara eksplisit sebagai "abaikan dan log").

Alternatif: implementasikan `UnmarshalJSON` pada tipe envelope yang melakukan dua tahap itu di dalamnya, supaya pemanggil cukup `json.Unmarshal(b, &env)`.

</details>

### Bagaimana memproses file JSON berisi array 5 GB?

<details><summary>Lihat jawaban</summary>

Jangan `json.Unmarshal` atau `Decode(&slice)`, karena seluruh array akan dimuat ke memori. Pakai `json.Decoder` dengan `Token` dan `More`:

```go
dec := json.NewDecoder(f)
if _, err := dec.Token(); err != nil { return err } // '['
for dec.More() {
    var it Item
    if err := dec.Decode(&it); err != nil { return err }
    process(it)
}
_, err := dec.Token() // ']'
```

Memori sebanding dengan satu elemen. Poin diskusi: deklarasikan `it` di dalam loop (Unmarshal menggabungkan ke nilai lama), periksa error di akhir untuk mendeteksi file terpotong, batch insert ke database, dan jika formatnya bisa diatur, sarankan NDJSON yang lebih mudah di-stream, di-split, dan di-resume.

</details>

### Apa masalah ID `int64` besar di API JSON, dan bagaimana solusinya?

<details><summary>Lihat jawaban</summary>

JavaScript memakai float64 untuk semua angka, sehingga bilangan bulat di atas 2^53 − 1 (9007199254740991) kehilangan presisi: `9007199254740993` dibaca sebagai `9007199254740992`. Hal yang sama terjadi di Go jika JSON di-decode ke `any` (angka menjadi `float64`).

Solusi:

- Sisi Go menerima: decode ke struct dengan `int64`, atau `Decoder.UseNumber()` untuk `any`.
- Sisi klien JS: kirim sebagai string dengan tag `json:"id,string"`. Perhatikan bahwa decoder lalu **mewajibkan** string; untuk transisi butuh tipe kustom yang menerima keduanya.
- Untuk uang: jangan float. Pakai satuan terkecil (`int64`) atau string desimal.

</details>

### Apa yang dilakukan `DisallowUnknownFields`, dan apa yang tidak dicegahnya?

<details><summary>Lihat jawaban</summary>

Ia membuat `Decode` mengembalikan error jika JSON berisi key yang tidak cocok dengan field mana pun, sehingga typo klien dan percobaan mass-assignment ketahuan.

Yang tidak dicegah: matching tetap case-insensitive (`"NAME"` dianggap cocok dengan `name`), key duplikat tetap diterima (yang terakhir menang), dan data sisa setelah objek pertama tidak diperiksa oleh `Decode`. Untuk yang terakhir, panggil `dec.Token()` dan pastikan hasilnya `io.EOF`.

</details>

### Apa itu `encoding/json/v2`, dan bolehkah dipakai sekarang?

<details><summary>Lihat jawaban</summary>

Generasi baru `encoding/json` (bersama `encoding/json/jsontext`) yang hadir sebagai **eksperimen** sejak Go 1.25 dan masih eksperimental di Go 1.26: hanya bisa di-import dengan `GOEXPERIMENT=jsonv2`. Perubahan default yang penting: nil slice/map menjadi `[]`/`{}`, matching nama field case-sensitive, key duplikat menjadi error, `time.Duration` butuh format eksplisit, dan opsi diberikan per panggilan. Dalam mode eksperimen, v1 diimplementasikan ulang di atas v2 dengan perilaku lama dipertahankan.

Jawaban yang baik: "Saya mengikuti perkembangannya, tapi belum memakainya di production karena API-nya belum stabil. Banyak jebakan v1 yang dibahas di sini adalah alasan v2 dibuat."

</details>

---

## Tebak Output

### Soal 1

```go
type Item struct {
    ID   int    `json:"id"`
    Name string `json:"name"`
}

dec := json.NewDecoder(strings.NewReader(`[{"id":1,"name":"a"},{"id":2}]`))
dec.Token()
var it Item
for dec.More() {
    dec.Decode(&it)
    fmt.Printf("%+v\n", it)
}
```

<details><summary>Lihat jawaban</summary>

```
{ID:1 Name:a}
{ID:2 Name:a}
```

Decode **menggabungkan** ke nilai yang sudah ada. Elemen kedua tidak punya `name`, sehingga `Name` masih berisi `a` dari elemen pertama. Perbaikannya: `var it Item` di dalam loop.

</details>

### Soal 2

```go
var v struct {
    Name string `json:"name"`
}
json.Unmarshal([]byte(`{"name":"asli","NAME":"palsu"}`), &v)
fmt.Println(v.Name)
```

<details><summary>Lihat jawaban</summary>

`palsu`

Matching v1 case-insensitive, dan untuk key yang cocok ke field yang sama, nilai terakhir menang. Ini bisa dipakai untuk melewati validasi di komponen lain yang memeriksa `name` secara case-sensitive.

</details>

### Soal 3

```go
type T struct {
    A []int          `json:"a"`
    M map[string]int `json:"m"`
    B []byte         `json:"b"`
}
b, _ := json.Marshal(T{B: []byte("ok")})
fmt.Println(string(b))
```

<details><summary>Lihat jawaban</summary>

`{"a":null,"m":null,"b":"b2s="}`

Nil slice dan nil map menjadi `null`. `[]byte` di-encode sebagai string **base64**, bukan array angka dan bukan teks `"ok"`.

</details>

### Soal 4

```go
type Ptr struct{ X int }

func (p *Ptr) MarshalJSON() ([]byte, error) { return []byte(`"custom"`), nil }

a, _ := json.Marshal(Ptr{X: 1})
b, _ := json.Marshal([]Ptr{{1}})
fmt.Println(string(a), string(b))
```

<details><summary>Lihat jawaban</summary>

`{"X":1} ["custom"]`

`Ptr{X: 1}` tidak addressable, jadi method dengan receiver pointer tidak bisa dipanggil dan encoder memakai jalur struct biasa. Elemen slice addressable, jadi `MarshalJSON` dipanggil.

</details>

### Soal 5

```go
b, _ := json.Marshal(map[string]string{"url": "/cari?q=go&page=2"})
fmt.Println(string(b))
```

<details><summary>Lihat jawaban</summary>

`{"url":"/cari?q=go&page=2"}`

`json.Marshal` meng-escape `<`, `>`, dan `&` agar aman disisipkan di HTML. Klien JSON tetap membacanya sebagai `&`, tapi log dan debugging jadi sulit dibaca. Untuk API, pakai `json.NewEncoder(w)` dengan `SetEscapeHTML(false)`.

</details>

### Soal 6

```go
var m map[string]any
json.Unmarshal([]byte(`{"id": 9007199254740993}`), &m)
fmt.Println(m["id"])
```

<details><summary>Lihat jawaban</summary>

`9.007199254740992e+15`

Angka di dalam `any` menjadi `float64`. Selain format cetaknya ilmiah, nilainya juga **berubah** (…992, bukan …993) karena melewati presisi 2^53.

</details>

---

## Live Coding

### Tulis tipe `Duration` yang di-JSON-kan sebagai string seperti `"1m30s"`, dan menerima string yang sama.

<details><summary>Lihat jawaban</summary>

```go
type Duration time.Duration

func (d Duration) MarshalJSON() ([]byte, error) {
    return json.Marshal(time.Duration(d).String())
}

func (d *Duration) UnmarshalJSON(b []byte) error {
    var s string
    if err := json.Unmarshal(b, &s); err != nil {
        return fmt.Errorf("duration harus string seperti \"1m30s\": %w", err)
    }
    v, err := time.ParseDuration(s)
    if err != nil {
        return err
    }
    *d = Duration(v)
    return nil
}
```

Yang dicari interviewer:

- Receiver value untuk Marshal, pointer untuk Unmarshal.
- `json.Marshal(string)` untuk menghasilkan string JSON yang ter-escape dengan benar, bukan `[]byte("\"" + s + "\"")`.
- `json.Unmarshal(b, &s)` untuk membuka string, bukan memotong kutip manual.
- Diskusi: alternatifnya `MarshalText`/`UnmarshalText`, yang otomatis dipakai JSON (sebagai string) dan juga oleh format lain. Default `time.Duration` di v1 adalah angka nanodetik, yang membingungkan klien.

</details>

### Handler menerima body JSON. Tulis fungsi decode yang aman untuk production.

<details><summary>Lihat jawaban</summary>

```go
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
    if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
        return &apiError{Status: http.StatusUnsupportedMediaType, Msg: "Content-Type harus application/json"}
    }
    r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
    dec := json.NewDecoder(r.Body)
    dec.DisallowUnknownFields()

    if err := dec.Decode(dst); err != nil {
        var syn *json.SyntaxError
        var typ *json.UnmarshalTypeError
        var tooBig *http.MaxBytesError
        switch {
        case errors.As(err, &syn):
            return &apiError{400, fmt.Sprintf("JSON rusak di posisi %d", syn.Offset)}
        case errors.Is(err, io.ErrUnexpectedEOF):
            return &apiError{400, "JSON terpotong"}
        case errors.As(err, &typ):
            return &apiError{400, fmt.Sprintf("field %q harus bertipe %s", typ.Field, typ.Type)}
        case strings.HasPrefix(err.Error(), "json: unknown field "):
            return &apiError{400, strings.TrimPrefix(err.Error(), "json: ")}
        case errors.Is(err, io.EOF):
            return &apiError{400, "body kosong"}
        case errors.As(err, &tooBig):
            return &apiError{413, "body terlalu besar"}
        default:
            return err
        }
    }
    if _, err := dec.Token(); err != io.EOF {
        return &apiError{400, "body harus berisi satu objek JSON"}
    }
    return nil
}
```

Poin yang dinilai: batas ukuran, field tak dikenal, data sisa, pesan error yang membantu klien tanpa membocorkan nama tipe internal, dan status code yang tepat. Catatan jujur: error "unknown field" di v1 tidak punya tipe khusus, sehingga terpaksa dicocokkan lewat teks pesan.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Hafal perilaku default yang mengejutkan**: nil → `null`, field tak dikenal diabaikan, case-insensitive, Unmarshal menggabungkan, angka di `any` → float64, `[]byte` → base64.
- **Marshaler kustom yang benar**: receiver yang tepat, tanpa rekursi, tanpa memotong kutip manual.
- **Berpikir streaming** untuk data besar, dan **berpikir kontrak** untuk API (apa yang klien terima saat data kosong, angka besar, waktu).

**Red flag yang harus dihindari:**

- `io.ReadAll(r.Body)` lalu `json.Unmarshal` tanpa batas ukuran.
- Mengembalikan struct model database langsung sebagai response (password hash, field internal ikut terkirim).
- `json.Marshal(self)` di dalam `MarshalJSON`.
- Menyimpan uang sebagai `float64`.
- Mengabaikan error dari `json.Marshal` dengan alasan "tidak mungkin gagal" (tipe dengan `chan`, `NaN`, atau `MarshalJSON` yang error membuktikan sebaliknya).

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari mekanisme: "encoding/json memakai reflection dan cache per tipe."
2. Sebut default dan konsekuensinya dengan contoh nyata: "nil slice jadi null, pernah bikin frontend crash."
3. Tawarkan solusi sesuai konteks: struct DTO, `omitzero`, `,string`, `RawMessage`, `Token`/`More`.
4. Tutup dengan arah ke depan: "v2 memperbaiki banyak default ini, tapi masih eksperimental."

**Pertanyaan balik yang bagus:** "Apakah tim punya konvensi untuk kontrak JSON, misalnya array selalu `[]`, ID sebagai string, waktu dalam UTC RFC 3339? Dan apakah ada contract test antara backend dan frontend?" Ini menunjukkan kamu memikirkan JSON sebagai kontrak API, bukan sekadar serialisasi.

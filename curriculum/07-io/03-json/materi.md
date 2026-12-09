# JSON: Streaming, Custom Marshal & Jebakan

JSON adalah bahasa sehari-hari API web, dan `encoding/json` adalah salah satu package yang paling sering kamu pakai. Justru karena terasa mudah (`json.Marshal`, selesai), banyak bug JSON yang lolos ke production: ID 19 digit yang berubah di frontend, field `password` yang ikut terkirim, `null` padahal klien mengharapkan `[]`, typo nama field yang diam-diam diabaikan, sampai `MarshalJSON` yang membuat server crash karena stack overflow. Topik ini membahas cara kerja `encoding/json`, cara memproses JSON berukuran besar tanpa memuatnya ke memori, cara menulis marshaler kustom yang benar, dan daftar jebakan yang perlu kamu hafal.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Mengatur nama dan kemunculan field dengan struct tag (`json:"name"`, `omitempty`, `omitzero`, `-`).
- **(Dasar)** Membaca request body dengan `json.Decoder` dan menulis response dengan `json.Encoder`.
- **(Dasar)** Tahu kenapa nil slice menjadi `null` dan field tak dikenal diabaikan.
- Menjelaskan bagaimana `encoding/json` memakai reflection dan cache per tipe.
- Memproses array JSON raksasa elemen per elemen dengan `Decoder.Token` dan `More`.
- Menulis `MarshalJSON`/`UnmarshalJSON` tanpa rekursi tak hingga (trik type alias).
- Menangani JSON polimorfik dengan `json.RawMessage`.
- Menjaga presisi angka besar (`UseNumber`, opsi `,string`), dan tahu jebakan case-insensitive matching, waktu, dan `[]byte`.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: formulir dan petugas pengisi

Bayangkan struct Go sebagai **formulir resmi** dengan kolom-kolom tertentu, dan JSON sebagai **surat bebas** dari luar. `encoding/json` adalah **petugas** yang memindahkan isi surat ke formulir (Unmarshal) atau menulis surat dari formulir (Marshal).

Petugas ini punya kebiasaan yang perlu kamu tahu:

- Ia hanya mengisi kolom yang **boleh dilihat publik** (field dengan huruf besar).
- Kalau surat menyebut kolom yang **tidak ada** di formulir, ia **diam saja dan melewatinya**.
- Kalau surat **tidak menyebut** sebuah kolom, kolom itu dibiarkan seperti semula.
- Label kolom di surat boleh berbeda dari nama field Go. Kamu yang mengatur lewat **struct tag**.

### Marshal dan struct tag

```go
type User struct {
    ID       int64    `json:"id"`
    Name     string   `json:"name"`
    Email    string   `json:"email,omitempty"` // hilang jika kosong
    Password string   `json:"-"`               // tidak pernah ikut
    Tags     []string `json:"tags"`
    internal string                            // huruf kecil: diabaikan
}

u := User{ID: 1, Name: "Andi", Password: "rahasia", internal: "x"}
b, _ := json.Marshal(u)
fmt.Println(string(b))
u.Tags = []string{}
b, _ = json.Marshal(u)
fmt.Println(string(b))
```

Output:

```
{"id":1,"name":"Andi","tags":null}
{"id":1,"name":"Andi","tags":[]}
```

Perhatikan:

- `Email` kosong hilang karena `omitempty`.
- `Password` tidak pernah muncul karena `json:"-"`. **Ini wajib** untuk field sensitif di struct yang kamu kirim sebagai response.
- `internal` (huruf kecil) diabaikan sepenuhnya, tanpa error.
- **Nil slice menjadi `null`**, slice kosong menjadi `[]`. Banyak frontend crash saat menerima `null` di tempat yang seharusnya array (`data.tags.map(...)`). Inisialisasi `[]string{}` jika API kamu berjanji selalu mengirim array.

| Tag | Arti |
|---|---|
| `json:"nama"` | Pakai `nama` sebagai key JSON |
| `json:"nama,omitempty"` | Hilangkan jika "kosong": `0`, `""`, `false`, `nil`, slice/map panjang 0 |
| `json:"nama,omitzero"` | Hilangkan jika zero value (Go 1.24+), termasuk struct seperti `time.Time{}` |
| `json:"-"` | Jangan pernah ikutkan |
| `json:",string"` | Kirim angka/bool sebagai string JSON (`"42"`), dibahas di Pendalaman |
| tanpa tag | Key = nama field Go apa adanya (`"Name"`) |

### omitzero (Go 1.24)

`omitempty` tidak bekerja untuk struct seperti `time.Time`, karena struct tidak pernah dianggap "kosong":

```go
type Ev struct {
    A time.Time `json:"a,omitempty"`
    B time.Time `json:"b,omitzero"`
}
b, _ := json.Marshal(Ev{})
fmt.Println(string(b))
```

Output:

```
{"a":"0001-01-01T00:00:00Z"}
```

`B` hilang dengan `omitzero`, sedangkan `A` tetap muncul sebagai tanggal tahun 1. Untuk field waktu opsional seperti `deleted_at` atau `updated_at`, pakai `omitzero`.

### Unmarshal

```go
var u User
err := json.Unmarshal([]byte(`{"id":7,"name":"Budi","role":"admin"}`), &u)
```

- Argumen kedua harus **pointer**. `json.Unmarshal(data, u)` mengembalikan error `json: Unmarshal(non-pointer main.User)`.
- `"role"` tidak ada di struct, dan **diabaikan tanpa error**. Typo nama field dari klien (`"nmae"`) juga diabaikan diam-diam.
- Field yang tidak disebut di JSON dibiarkan seperti nilai sebelumnya.

### Request body: json.Decoder

Di handler HTTP, body adalah `io.Reader`. Pakai `json.NewDecoder` langsung, tanpa `io.ReadAll` dulu:

```go
func createUser(w http.ResponseWriter, r *http.Request) {
    r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // batasi 1 MB

    dec := json.NewDecoder(r.Body)
    dec.DisallowUnknownFields() // "role", "nmae" → error, bukan diabaikan

    var in CreateUserInput
    if err := dec.Decode(&in); err != nil {
        http.Error(w, "JSON tidak valid: "+err.Error(), http.StatusBadRequest)
        return
    }
    // ...
}
```

Dengan `DisallowUnknownFields`, input `{"id":7,"role":"admin"}` menghasilkan error:

```
json: unknown field "role"
```

Ini membantu klien menemukan typo dengan cepat, dan mencegah mass-assignment (klien mengirim field yang tidak seharusnya bisa mereka atur).

### Response: json.Encoder

```go
w.Header().Set("Content-Type", "application/json")
if err := json.NewEncoder(w).Encode(resp); err != nil {
    log.Printf("menulis response: %v", err) // header sudah terkirim; cukup log
}
```

`Encoder.Encode` menulis langsung ke `w` dan menambahkan **newline** di akhir. Itu normal.

### Angka di dalam `any`

Kalau kamu decode ke `map[string]any` atau `any`, semua angka JSON menjadi **`float64`**:

```go
var m map[string]any
json.Unmarshal([]byte(`{"id": 9007199254740993, "n": 3}`), &m)
fmt.Println(m["id"], fmt.Sprintf("%T", m["n"]))
fmt.Printf("%.0f\n", m["id"])
```

Output:

```
9.007199254740992e+15 float64
9007199254740992
```

ID-nya **berubah** (berakhir 2, bukan 3), karena `float64` hanya bisa menyimpan bilangan bulat dengan tepat sampai 2^53. Ini dibahas lengkap di Pendalaman bagian 8.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Marshal / encode** | Mengubah nilai Go menjadi JSON. |
| **Unmarshal / decode** | Mengisi nilai Go dari JSON. |
| **Struct tag** | Teks di belakang field (`` `json:"id"` ``) yang dibaca lewat reflection. |
| **Reflection** | Kemampuan program memeriksa tipe dan field saat runtime (package `reflect`). |
| **Streaming** | Memproses JSON sedikit demi sedikit dari `io.Reader`, tanpa memuat semuanya. |
| **Token** | Satu unsur JSON: `{`, `}`, `[`, `]`, string, angka, `true`, `false`, `null`. |
| **NDJSON** | Newline-delimited JSON: satu nilai JSON per baris, umum untuk log dan export. |
| **Marshaler** | Tipe yang punya method `MarshalJSON`, sehingga menentukan sendiri bentuk JSON-nya. |
| **Polimorfik** | Satu field/array yang bisa berisi beberapa bentuk data berbeda (misalnya event bertipe beda). |
| **Zero value** | Nilai default tipe: `0`, `""`, `false`, `nil`, struct berisi zero value. |
| **Mass assignment** | Klien mengisi field yang tidak seharusnya bisa diatur, misalnya `is_admin`. |

### Cek pemahaman

**1.** Field `Password string` tanpa tag di struct `User` yang kamu kembalikan sebagai response. Apa yang terjadi?

<details><summary>Jawaban</summary>

Password ikut terkirim sebagai `"Password":"..."`. Field yang diekspor (huruf besar) selalu ikut kecuali diberi `json:"-"`. Lebih aman lagi: pakai struct khusus response yang memang tidak punya field password.

</details>

**2.** Handler mengembalikan `{"items":null}` untuk hasil query kosong, dan frontend error. Kenapa, dan bagaimana memperbaikinya?

<details><summary>Jawaban</summary>

Slice hasil query masih nil (tidak pernah di-append), dan nil slice di-marshal menjadi `null`. Perbaiki dengan inisialisasi `items := []Item{}` (atau `make([]Item, 0)`) sebelum diisi.

</details>

**3.** Klien mengirim `{"emial":"a@b.com"}` (typo). Apa yang terjadi dengan `json.Unmarshal` biasa, dan bagaimana membuatnya error?

<details><summary>Jawaban</summary>

Field typo diabaikan, `Email` tetap kosong, tanpa error. Pakai `json.NewDecoder(r)` lalu `dec.DisallowUnknownFields()` sebelum `Decode`.

</details>

**4.** Kenapa field `DeletedAt time.Time` dengan `omitempty` tetap muncul sebagai `"0001-01-01T00:00:00Z"`?

<details><summary>Jawaban</summary>

`omitempty` hanya mengenal "kosong" untuk angka, string, bool, pointer, interface, slice, map, dan array. Struct tidak pernah dianggap kosong. Pakai `omitzero` (Go 1.24+) yang menghilangkan zero value termasuk struct, atau pakai `*time.Time` dengan `omitempty`.

</details>

**5.** Kenapa ID `9007199254740993` berubah setelah di-decode ke `map[string]any`?

<details><summary>Jawaban</summary>

Angka JSON di dalam `any` menjadi `float64`, yang hanya presisi sampai 2^53 (9007199254740992). Angka di atasnya dibulatkan. Solusinya: decode ke struct dengan field `int64`, atau `Decoder.UseNumber()`.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Cara kerja encoding/json: reflection dan cache

`encoding/json` tidak tahu apa pun tentang struct kamu saat compile. Ia memakai package `reflect` untuk memeriksa tipe saat runtime:

```
json.Marshal(v)
   │
   ▼
typeEncoder(reflect.TypeOf(v))
   │   ┌───────────────────────────────────────────┐
   ├──►│ encoderCache (sync.Map: reflect.Type → fn) │── ada? pakai
   │   └───────────────────────────────────────────┘
   ▼ belum ada
newTypeEncoder(t):
   - implement json.Marshaler?      → panggil MarshalJSON
   - implement encoding.TextMarshaler? → panggil MarshalText, jadikan string
   - struct?  → cachedTypeFields(t): parse semua tag SEKALI, urutkan, simpan
   - slice/map/ptr/... → encoder untuk elemennya (rekursif)
   │
   ▼
simpan fungsi encoder di cache → panggilan berikutnya langsung pakai
```

Konsekuensinya:

- **Panggilan pertama untuk sebuah tipe lebih lambat**: parsing tag dan membangun fungsi encoder. Setelah itu dipakai ulang dari cache (`encoderCache` di `$(go env GOROOT)/src/encoding/json/encode.go`).
- **Biaya per nilai tetap ada**: reflection untuk mengambil setiap field, dan `interface{}` yang menyembunyikan tipe konkret harus diperiksa setiap kali. Itu sebabnya `map[string]any` lebih lambat dari struct.
- **Field yang tidak diekspor tidak terlihat** oleh reflection dari package lain, sehingga diabaikan.
- **Embedded struct dipromosikan**: field dari struct yang di-embed muncul di level atas.

```go
type Base struct {
    ID int `json:"id"`
}
type Order struct {
    Base
    Total int `json:"total"`
}
b, _ := json.Marshal(Order{Base{1}, 50})
fmt.Println(string(b)) // {"id":1,"total":50}
```

Jika performa JSON benar-benar menjadi bottleneck (dibuktikan dengan profiling), pilihannya adalah library dengan code generation (`easyjson`) atau optimasi reflection, atau `encoding/json/v2` (bagian 11). Untuk mayoritas API, `encoding/json` sudah cukup.

---

## 2. Encoder dan Decoder

| | `Marshal`/`Unmarshal` | `Encoder`/`Decoder` |
|---|---|---|
| Input/output | `[]byte` | `io.Writer` / `io.Reader` |
| Memori | Seluruh dokumen di memori | Decoder tetap menampung **satu nilai** penuh, kecuali kamu memakai `Token` |
| Banyak nilai berurutan | Tidak | Ya (NDJSON) |
| Opsi | Tidak ada | `DisallowUnknownFields`, `UseNumber`, `SetEscapeHTML`, `SetIndent` |

### Encoder: newline dan escape HTML

```go
var buf bytes.Buffer
json.NewEncoder(&buf).Encode(map[string]int{"b": 1, "a": 2})
fmt.Printf("%q\n", buf.String()) // "{\"a\":2,\"b\":1}\n"
```

Key map **diurutkan** secara alfabetis, jadi output deterministik. Dan ada newline di akhir.

Secara default `<`, `>`, dan `&` di dalam string di-escape:

```go
b, _ := json.Marshal("<a href=x>&</a>")
fmt.Println(string(b)) // "<a href=x>&</a>"

enc := json.NewEncoder(os.Stdout)
enc.SetEscapeHTML(false)
enc.Encode("<a>&") // "<a>&"
```

Escape ini ada supaya JSON aman disisipkan di dalam tag `<script>` HTML. Untuk API murni, ini hanya membuat output lebih panjang dan sulit dibaca (misalnya URL dengan `&` di query string). `SetEscapeHTML(false)` hanya tersedia di `Encoder`.

### Decoder membaca lebih banyak dari yang dibutuhkan

`json.Decoder` membaca dari reader dalam potongan, jadi ia bisa mengambil byte **setelah** nilai JSON yang sedang di-decode:

```go
r := strings.NewReader(`{"a":1}{"b":2}`)
dec := json.NewDecoder(r)
var v map[string]int
dec.Decode(&v)
rest, _ := io.ReadAll(r)
buffered, _ := io.ReadAll(dec.Buffered())
fmt.Printf("sisa reader=%q buffered=%q\n", rest, buffered)
// sisa reader="" buffered="{\"b\":2}"
```

Jika kamu perlu membaca sisa stream dengan cara lain setelah Decode, gabungkan `io.MultiReader(dec.Buffered(), r)`.

### Data sisa setelah nilai pertama

`json.Unmarshal` menolak data sisa:

```go
json.Unmarshal([]byte(`{} x`), &x) // invalid character 'x' after top-level value
```

Tapi `Decoder.Decode` **tidak** memeriksanya. Ia hanya membaca satu nilai:

```go
d := json.NewDecoder(strings.NewReader(`{"a":1} sampah`))
var v map[string]int
fmt.Println(d.Decode(&v), v) // <nil> map[a:1]
```

Untuk request body yang harus berisi tepat satu objek, periksa setelah Decode:

```go
if _, err := dec.Token(); err != io.EOF {
    return errors.New("body harus berisi satu objek JSON saja")
}
```

---

## 3. Streaming array besar: Token dan More

`dec.Decode(&items)` pada array 2 GB memuat seluruh array ke memori. Untuk export/import besar, decode **elemen per elemen**:

```go
dec := json.NewDecoder(strings.NewReader(`[{"id":1},{"id":2},{"id":3}]`))
tok, _ := dec.Token() // membaca '['
fmt.Printf("%T %v\n", tok, tok)
for dec.More() {      // masih ada elemen sebelum ']'?
    var item struct{ ID int `json:"id"` }
    dec.Decode(&item) // decode SATU elemen
    fmt.Println("item", item.ID)
}
tok, _ = dec.Token() // membaca ']'
fmt.Printf("%T %v\n", tok, tok)
```

Output:

```
json.Delim [
item 1
item 2
item 3
json.Delim ]
```

```
 [ {"id":1} , {"id":2} , {"id":3} ]
 ▲ └──┬───┘   └──┬───┘   └──┬───┘ ▲
Token Decode    Decode    Decode  Token
       ◄── More() == true ──►     More() == false
```

Memori yang dipakai hanya sebesar satu elemen (plus buffer Decoder), berapa pun panjang array. Ini Soal 5 di latihan.

`Token()` mengembalikan tipe-tipe berikut:

```go
d := json.NewDecoder(strings.NewReader(`{"a":[1,"x",true,null]}`))
for {
    t, err := d.Token()
    if err != nil { break }
    fmt.Printf("%T:%v ", t, t)
}
// json.Delim:{ string:a json.Delim:[ float64:1 string:x bool:true <nil>:<nil> json.Delim:] json.Delim:}
```

Kamu bisa menavigasi dokumen dengan `Token` sampai menemukan array yang diinginkan (misalnya `{"meta":{...},"data":[...]}`), lalu mulai `More`/`Decode`.

### NDJSON

Untuk format satu-objek-per-baris, cukup panggil `Decode` berulang sampai `io.EOF`:

```go
d := json.NewDecoder(r)
for {
    var v Event
    if err := d.Decode(&v); err == io.EOF {
        break
    } else if err != nil {
        return err
    }
    handle(v)
}
```

Tidak perlu `bufio.Scanner`, sehingga tidak ada batas 64 KB per baris.

---

## 4. MarshalJSON dan UnmarshalJSON kustom

Tipe yang mengimplementasikan `json.Marshaler`/`json.Unmarshaler` menentukan sendiri bentuk JSON-nya. Contoh enum yang dikirim sebagai string:

```go
type Status int

const (
    Active Status = iota + 1
    Banned
)

func (s Status) MarshalJSON() ([]byte, error) { // receiver VALUE
    switch s {
    case Active:
        return []byte(`"active"`), nil
    case Banned:
        return []byte(`"banned"`), nil
    }
    return nil, fmt.Errorf("status tidak dikenal: %d", int(s))
}

func (s *Status) UnmarshalJSON(b []byte) error { // receiver POINTER (harus mengubah s)
    var str string
    if err := json.Unmarshal(b, &str); err != nil {
        return err
    }
    switch str {
    case "active":
        *s = Active
    case "banned":
        *s = Banned
    default:
        return fmt.Errorf("status tidak dikenal: %q", str)
    }
    return nil
}
```

Hasil:

```
json.Marshal(map[string]Status{"a": Active}) → {"a":"active"}
json.Marshal(Status(9))                       → json: error calling MarshalJSON for type main.Status: status tidak dikenal: 9
```

Aturan:

- `MarshalJSON` harus mengembalikan **JSON valid**. `encoding/json` memvalidasi dan meng-compact hasilnya. Mengembalikan `[]byte("active")` (tanpa tanda kutip) adalah error.
- Di `UnmarshalJSON`, parameter `b` adalah JSON mentah, termasuk tanda kutip. Pakai `json.Unmarshal(b, &str)`, jangan `string(b)` lalu memotong kutip secara manual (escape `\"` dan `é` akan rusak).
- `UnmarshalJSON` juga dipanggil untuk literal `null`. Konvensinya: `null` tidak mengubah apa-apa.
- `b` milik decoder. Jika kamu menyimpannya, salin dulu.

### Jebakan: receiver pointer pada MarshalJSON

```go
type Ptr struct{ X int }

func (p *Ptr) MarshalJSON() ([]byte, error) { return []byte(`"custom"`), nil }

json.Marshal(Ptr{X: 1})                // {"X":1}       ← MarshalJSON TIDAK dipanggil
json.Marshal(&Ptr{X: 1})               // "custom"
json.Marshal([]Ptr{{1}})               // ["custom"]    ← elemen slice addressable
json.Marshal(struct{ P Ptr }{})        // {"P":{"X":0}} ← field dari nilai non-addressable
```

Method dengan receiver pointer hanya ada pada `*Ptr`. Encoder hanya bisa mengambil alamat jika nilainya **addressable**, jadi hasilnya bergantung pada cara nilai itu dioper. Aturan aman: **`MarshalJSON` dengan receiver value, `UnmarshalJSON` dengan receiver pointer.**

### Jebakan: rekursi tak hingga

Kamu ingin mengubah satu field saja, misalnya `CreatedAt` dikirim sebagai Unix timestamp. Percobaan pertama:

```go
type Event struct {
    Name      string    `json:"name"`
    CreatedAt time.Time `json:"created_at"`
}

func (e Event) MarshalJSON() ([]byte, error) {
    return json.Marshal(e) // memanggil Event.MarshalJSON lagi → lagi → lagi ...
}
```

Hasilnya bukan error biasa, tapi proses mati:

```
runtime: goroutine stack exceeds 1000000000-byte limit
fatal error: stack overflow
```

Ini **tidak bisa di-recover** dengan `recover()`. Satu request dengan tipe ini mematikan seluruh server.

### Trik type alias (type definition baru)

Buat tipe baru dengan struktur yang sama tapi **tanpa method**:

```go
func (e Event) MarshalJSON() ([]byte, error) {
    type alias Event // tipe baru: field sama, method set KOSONG
    return json.Marshal(struct {
        alias
        CreatedAt int64 `json:"created_at"` // menimpa field created_at milik alias
    }{
        alias:     alias(e),
        CreatedAt: e.CreatedAt.Unix(),
    })
}
```

Output:

```
{"name":"deploy","created_at":1700000000}
```

Cara kerjanya:

1. `type alias Event` adalah **type definition** (bukan alias `=`), jadi `alias` tidak mewarisi `MarshalJSON`. Encoder memakai jalur struct biasa, sehingga tidak ada rekursi.
2. `alias` di-embed, sehingga field-fieldnya dipromosikan ke level atas.
3. Field `CreatedAt` di struct luar punya nama JSON yang sama (`created_at`) dengan field promosi, tapi berada di **kedalaman lebih dangkal**, jadi ia yang menang. Field `time.Time` dari alias tersembunyi.

Arah sebaliknya sama:

```go
func (e *Event) UnmarshalJSON(b []byte) error {
    type alias Event
    aux := struct {
        *alias
        CreatedAt int64 `json:"created_at"`
    }{alias: (*alias)(e)} // tulis langsung ke e lewat pointer
    if err := json.Unmarshal(b, &aux); err != nil {
        return err
    }
    e.CreatedAt = time.Unix(aux.CreatedAt, 0).UTC()
    return nil
}
```

(Catatan nama: walaupun disebut "alias trick", yang dipakai adalah type definition `type alias Event`. Type alias sungguhan `type alias = Event` justru **membawa** method set dan tetap rekursi.)

### MarshalText untuk tipe "skalar"

Jika tipe kamu direpresentasikan sebagai string (ID, enum, kode), cukup implementasikan `encoding.TextMarshaler`/`TextUnmarshaler`. `encoding/json` membungkusnya menjadi string JSON dengan escape yang benar, dan tipe non-string dengan `MarshalText` juga bisa menjadi key map. Bonus: format lain (YAML, flag, env parser) juga memakainya.

---

## 5. omitempty vs omitzero

Satu contoh yang memperlihatkan perbedaannya:

```go
type Ev struct {
    A time.Time `json:"a,omitempty"`
    B time.Time `json:"b,omitzero"`
    C []int     `json:"c,omitzero"`
    D []int     `json:"d,omitempty"`
}
b, _ := json.Marshal(Ev{C: []int{}, D: []int{}})
fmt.Println(string(b))
```

Output:

```
{"a":"0001-01-01T00:00:00Z","c":[]}
```

| Field | Nilai | `omitempty` | `omitzero` |
|---|---|---|---|
| `time.Time{}` | zero struct | tetap muncul | **hilang** |
| `[]int{}` | slice kosong non-nil | **hilang** (len 0) | tetap muncul (bukan nil) |
| `[]int(nil)` | nil | hilang | hilang |
| `0`, `""`, `false` | | hilang | hilang |

- `omitempty`: "kosong" menurut `len == 0` atau nilai false/0/nil. Tidak berlaku untuk struct.
- `omitzero` (Go 1.24): "zero value". Jika tipe punya method `IsZero() bool` (seperti `time.Time`), method itu yang dipakai.
- Keduanya bisa digabung: `json:"x,omitempty,omitzero"` menghilangkan jika salah satu terpenuhi.

---

## 6. JSON polimorfik dengan json.RawMessage

Webhook dan event bus sering mengirim bentuk seperti ini:

```json
[
  {"type": "circle", "data": {"r": 2}},
  {"type": "rect",   "data": {"w": 3, "h": 4}}
]
```

Isi `data` bergantung pada `type`. `json.RawMessage` (alias `[]byte`) menunda decoding bagian itu:

```go
type Envelope struct {
    Type string          `json:"type"`
    Data json.RawMessage `json:"data"` // disimpan mentah, belum di-decode
}

var envs []Envelope
json.Unmarshal(input, &envs)

for _, e := range envs {
    switch e.Type {
    case "circle":
        var c Circle
        if err := json.Unmarshal(e.Data, &c); err != nil { ... }
    case "rect":
        ...
    default:
        return fmt.Errorf("tipe tidak dikenal: %q", e.Type)
    }
}
```

```
 {"type":"circle","data":{"r":2}}
          │              └──┬──┘
     decode dulu      RawMessage: byte mentah {"r":2}
          │                 │
     switch Type ──────► Unmarshal ke Circle
```

Dua kali parsing untuk bagian `data`, tapi kodenya sederhana dan aman. Alternatif: decode ke `map[string]any` lalu konversi, yang lebih lambat dan kehilangan tipe.

`RawMessage` juga berguna untuk arah sebaliknya: menyisipkan JSON yang sudah jadi (dari cache atau database) ke response tanpa decode-encode ulang.

---

## 7. Decoding yang ketat dan jebakan matching

### Case-insensitive matching

`encoding/json` (v1) mencocokkan key JSON ke field **tanpa membedakan huruf besar/kecil**:

```go
var u User // Name punya tag json:"name"
json.Unmarshal([]byte(`{"ID":7,"NAME":"Budi"}`), &u)
// u.ID = 7, u.Name = "Budi"
```

Dan jika key yang sama muncul dua kali dengan kapitalisasi berbeda, **yang terakhir menang**:

```go
json.Unmarshal([]byte(`{"name":"a","Name":"b"}`), &u3)
fmt.Println(u3.Name) // b
```

Ini pernah menjadi masalah keamanan nyata: jika komponen lain (gateway, validator di bahasa lain) memeriksa `"name"` secara case-sensitive dan melihat `"a"`, sedangkan Go memakai `"b"`, pemeriksaan itu bisa dilewati. `DisallowUnknownFields` **tidak** mencegah ini, karena `"NAME"` dianggap field yang dikenal. Di v1 tidak ada opsi untuk mematikannya. `encoding/json/v2` case-sensitive secara default (bagian 11).

### Unmarshal menggabungkan, bukan mengganti

```go
type P struct{ A, B int }
p := P{A: 1, B: 2}
json.Unmarshal([]byte(`{"B":5}`), &p)
fmt.Println(p) // {1 5}
```

`A` tetap 1. Ini berguna untuk PATCH, tapi berbahaya jika kamu memakai ulang variabel antar iterasi:

```go
var item Item
for dec.More() {
    dec.Decode(&item) // BUG: field yang tidak ada di elemen ini masih berisi nilai elemen sebelumnya
}
```

Deklarasikan `var item Item` **di dalam** loop. Untuk map, perilakunya sama: key lama dipertahankan, key baru ditambahkan.

### Membedakan "tidak dikirim" dari "dikirim nol"

Untuk PATCH, `{"stock":0}` berbeda dengan `{}`. Pakai pointer:

```go
type Patch struct {
    Stock *int `json:"stock"`
}
// {"stock":0} → Stock != nil, *Stock == 0
// {}          → Stock == nil
```

---

## 8. Angka besar

JavaScript menyimpan semua angka sebagai float64 (IEEE 754). Bilangan bulat hanya tepat sampai `2^53 - 1 = 9007199254740991` (`Number.MAX_SAFE_INTEGER`). ID dari Twitter/Snowflake, ID database `BIGINT`, atau nominal dalam satuan terkecil bisa melewati batas ini.

```
 Go int64:   9007199254740993  ──JSON──►  JS: 9007199254740992   (berubah!)
```

Ada dua sisi masalah:

### Sisi Go menerima angka ke `any`

Sudah dilihat di Dasar: `float64` membulatkan. Solusi: `UseNumber`:

```go
d := json.NewDecoder(strings.NewReader(`{"id": 9007199254740993}`))
d.UseNumber()
var m map[string]any
d.Decode(&m)
fmt.Printf("%v %T\n", m["id"], m["id"]) // 9007199254740993 json.Number
n, _ := m["id"].(json.Number).Int64()   // 9007199254740993
```

`json.Number` adalah string berisi teks angka aslinya. Kamu yang memutuskan konversinya (`Int64()`, `Float64()`, atau `big.Int`). Decode ke struct dengan field `int64` juga aman, karena decoder mem-parse langsung ke int64.

### Sisi klien JavaScript menerima angka dari Go

Kirim sebagai string dengan opsi `,string`:

```go
type T struct {
    ID int64 `json:"id,string"`
}
b, _ := json.Marshal(T{ID: 9007199254740993})
fmt.Println(string(b)) // {"id":"9007199254740993"}

var t T
json.Unmarshal([]byte(`{"id":"42"}`), &t) // t.ID = 42
json.Unmarshal([]byte(`{"id":42}`), &t)   // error: invalid use of ,string struct tag, trying to unmarshal unquoted value into int64
```

Perhatikan bahwa dengan `,string`, decoder **mewajibkan** string. Jika klien lama mengirim angka biasa, decode gagal. Untuk masa transisi, kamu butuh tipe kustom dengan `UnmarshalJSON` yang menerima keduanya.

### Float

```go
json.Marshal(map[string]float64{"x": 1e21, "y": 0.000001, "z": 3.0})
// {"x":1e+21,"y":0.000001,"z":3}
```

`3.0` menjadi `3`. JSON tidak membedakan integer dan float. `NaN` dan `Inf` tidak bisa di-marshal (error `json: unsupported value`). Untuk uang, jangan pakai float: simpan dalam satuan terkecil (`int64` sen/rupiah) atau string desimal.

---

## 9. Tipe-tipe dengan perilaku khusus

| Tipe Go | JSON | Catatan |
|---|---|---|
| nil slice | `null` | slice kosong → `[]` |
| nil map | `null` | map kosong → `{}` |
| nil pointer | `null` | |
| `[]byte` | string **base64** | `[]byte("hi")` → `"aGk="` |
| `time.Time` | string RFC 3339 dengan nanodetik | `"2024-03-01T10:30:00.0000005+07:00"` |
| `time.Duration` | angka nanodetik | `90s` → `90000000000`, jarang yang diharapkan klien |
| `map[int]T` | key integer menjadi string | `{"1": ...}` |
| `chan`, `func`, `complex` | error | `json: unsupported type: chan int` |
| `interface{}` berisi nilai | sesuai tipe dinamisnya | |

### time.Time

Marshal selalu memakai RFC 3339 (`time.RFC3339Nano`). Unmarshal hanya menerima RFC 3339:

```go
var tm time.Time
err := json.Unmarshal([]byte(`"2024-03-01 10:30:00"`), &tm)
// parsing time "2024-03-01 10:30:00" as "2006-01-02T15:04:05Z07:00": cannot parse " 10:30:00" as "T"
```

Jika API pihak ketiga memakai format lain (tanggal saja, Unix timestamp, format MySQL), buat tipe kustom dengan `UnmarshalJSON` atau pakai trik alias seperti di bagian 4.

---

## 10. Membaca error JSON

```go
var x struct{ Age int }
err := json.Unmarshal([]byte(`{"Age":"tiga"}`), &x)
// json: cannot unmarshal string into Go struct field .Age of type int
var te *json.UnmarshalTypeError
errors.As(err, &te) // true: te.Field, te.Value, te.Type, te.Offset

err = json.Unmarshal([]byte(`{"Age": 3,}`), &x)
// invalid character '}' looking for beginning of object key string
var se *json.SyntaxError
errors.As(err, &se) // true: se.Offset == 11
```

Di API, ubah error ini menjadi pesan 400 yang berguna ("field `age` harus angka", "JSON rusak di posisi 11") daripada meneruskan teks error mentah. Pesan error mentah bisa membocorkan nama tipe internal.

---

## 11. encoding/json/v2 (eksperimental)

Go sedang menyiapkan generasi baru: `encoding/json/v2` dan `encoding/json/jsontext`. Di Go 1.25 dan 1.26 package ini **masih eksperimental**: hanya bisa di-import jika build memakai `GOEXPERIMENT=jsonv2`. Tanpa itu:

```
imports encoding/json/jsontext: build constraints exclude all Go files in .../encoding/json/jsontext
```

Perbedaan yang sudah dicoba di Go 1.26 dengan `GOEXPERIMENT=jsonv2`:

| Perilaku | v1 (`encoding/json`) | v2 (`encoding/json/v2`) |
|---|---|---|
| nil slice / nil map | `null` | `[]` / `{}` |
| Matching nama field | case-insensitive | **case-sensitive** (`"NAME"` tidak mengisi `name`) |
| Key duplikat | yang terakhir menang | **error** `duplicate object member name` |
| Field tak dikenal | diabaikan; opsi `DisallowUnknownFields` | diabaikan; opsi `RejectUnknownMembers(true)` |
| `time.Duration` | angka nanodetik | error tanpa format eksplisit (tag `format:...`) |
| Opsi | method di Encoder/Decoder | functional options per panggilan, misalnya `jsontext.EscapeForHTML(false)` |

Saat `GOEXPERIMENT=jsonv2` aktif, `encoding/json` v1 juga diimplementasikan ulang di atas v2 (perilakunya dipertahankan sama). Karena API-nya masih bisa berubah, **jangan memakai v2 di production** sampai dinyatakan stabil. Untuk sekarang, cukup tahu arah perubahannya: banyak jebakan di topik ini (null, case-insensitive, duplikat) adalah alasan v2 dibuat.

---

## 12. Checklist best practice

1. **Struct khusus request/response**, jangan expose struct database langsung. Field sensitif minimal diberi `json:"-"`.
2. **Inisialisasi slice** (`[]T{}`) jika API menjanjikan array.
3. **Pakai `omitzero`** untuk `time.Time` dan struct opsional (Go 1.24+).
4. **Request body:** `MaxBytesReader` + `json.NewDecoder` + `DisallowUnknownFields` + cek data sisa.
5. **Array besar:** `Token` + `More` + `Decode` per elemen. Variabel elemen dideklarasikan di dalam loop.
6. **`MarshalJSON` receiver value, `UnmarshalJSON` receiver pointer.** Jangan pernah `json.Marshal(self)` di dalam `MarshalJSON`; pakai trik type definition.
7. **Polimorfik:** `json.RawMessage` + switch pada field `type`, dengan default yang mengembalikan error.
8. **Angka besar:** struct `int64` atau `UseNumber` di sisi Go; `,string` jika klien JavaScript.
9. **Waktu:** RFC 3339, UTC di boundary API. Format lain → tipe kustom.
10. **Jangan kirim error JSON mentah** ke klien; terjemahkan `UnmarshalTypeError`/`SyntaxError`.

---

## Ringkasan

- `encoding/json` memakai reflection; informasi per tipe (field, tag, fungsi encoder) di-cache setelah pemakaian pertama.
- Struct tag mengatur nama dan kemunculan: `omitempty` (kosong menurut len/nilai), `omitzero` (zero value, Go 1.24), `-`, `,string`.
- Nil slice → `null`, field tak dikenal diabaikan, matching case-insensitive, Unmarshal menggabungkan ke nilai yang ada.
- `Decoder` untuk stream: `DisallowUnknownFields`, `UseNumber`, `Token`/`More` untuk array besar; ia membaca lebih dari satu nilai ke buffer internal.
- `Encoder` menambah newline dan meng-escape HTML secara default (`SetEscapeHTML(false)`).
- `MarshalJSON` dengan receiver value; rekursi dicegah dengan `type alias T` (type definition tanpa method).
- `json.RawMessage` menunda decoding untuk data polimorfik.
- Angka di `any` menjadi float64 (presisi 2^53); pakai `UseNumber`, `int64`, atau `,string`.
- `encoding/json/v2` masih eksperimental (`GOEXPERIMENT=jsonv2`) dan memperbaiki banyak default v1.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

# Latihan: JSON: Streaming, Custom Marshal & Jebakan

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap bagian yang bertanda `TODO` (dan struct tag yang diminta), lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/07-io/03-json/`.

**Aturan main:** hanya stdlib, `encoding/json` v1. Tipe `Shape`, `Circle`, `Rect`, dan `Item` ada di `pendukung.go`; kamu tidak perlu mengubah file itu. Dua soal (Pemanasan 1 dan sebagian Soal 4) dikerjakan dengan **mengisi struct tag**, bukan menulis kode.

> **Peringatan Soal 2:** jika `MarshalJSON` memanggil `json.Marshal(e)` pada dirinya sendiri, seluruh test berhenti dengan `fatal error: stack overflow`, bukan sekadar satu test gagal. Itu memang perilaku Go (lihat materi bagian 4), dan menjadi pelajaran tersendiri.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (struct tag, `Decoder`). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — Product tags ⭐

**Test:** `TestPemanasan01ProductTags`

Isi struct tag `Product` (tanpa menulis fungsi apa pun):

| Field | Key JSON | Aturan |
|---|---|---|
| `ID` | `id` | |
| `Name` | `name` | |
| `Price` | `price` | tetap muncul walaupun 0 |
| `Tags` | `tags` | hilang jika nil **atau** kosong |
| `Secret` | — | tidak pernah muncul, dan tidak terisi saat Unmarshal |
| `UpdatedAt` | `updated_at` | hilang jika `time.Time{}` |

```go
json.Marshal(Product{ID: 1, Name: "Kopi", Price: 25000, Secret: "harga-modal"})
// {"id":1,"name":"Kopi","price":25000}
```

<details><summary>Petunjuk</summary>

`omitempty` untuk `Tags` (karena slice kosong juga harus hilang), `omitzero` untuk `UpdatedAt` (karena `omitempty` tidak bekerja untuk struct), dan `json:"-"` untuk `Secret`.

</details>

---

## Pemanasan 2 — DecodeProduct ⭐

**Test:** `TestPemanasan02DecodeProduct`

Decode **tepat satu** objek `Product` secara ketat, seperti yang seharusnya dilakukan handler HTTP.

```go
DecodeProduct(strings.NewReader(`{"id":7,"name":"Kopi","price":25000}`)) // OK
DecodeProduct(strings.NewReader(`{"id":7,"role":"admin"}`))             // error: field tak dikenal
DecodeProduct(strings.NewReader(`{"id":7} {"id":8}`))                   // error: data sisa
DecodeProduct(strings.NewReader(``))                                    // error
```

Spasi/newline di akhir input tetap boleh.

<details><summary>Petunjuk</summary>

`dec := json.NewDecoder(r)`, `dec.DisallowUnknownFields()`, lalu `dec.Decode(&p)`. `Decode` tidak memeriksa data setelah objek pertama, jadi setelahnya panggil `dec.Token()`: jika hasilnya bukan `io.EOF`, masih ada data lain.

</details>

---

## Soal 1 — Status sebagai string ⭐

**Test:** `TestSoal01Status`

Implementasikan `MarshalJSON` dan `UnmarshalJSON` untuk enum `Status`:

```go
json.Marshal(order{ID: 1, Status: Suspended}) // {"id":1,"status":"suspended"}
json.Marshal(Status(9))                       // error
json.Unmarshal([]byte(`{"status":"active"}`), &o) // o.Status == Active
json.Unmarshal([]byte(`{"status":1}`), &o)        // error: harus string
```

Hal yang diperiksa:

- `order` dioper sebagai **nilai**, jadi receiver `MarshalJSON` harus dipilih dengan benar (materi bagian 4, "receiver pointer pada MarshalJSON").
- Input `"suspended"` (escape unicode yang sah) harus terbaca sebagai `suspended`. Memotong tanda kutip secara manual dengan `string(b[1:len(b)-1])` tidak akan lolos.
- Nilai tak dikenal, string kosong, angka, dan `true` → error.

<details><summary>Petunjuk</summary>

`MarshalJSON` dengan receiver value: `switch s { case Active: return []byte(`"active"`), nil ... }`. `UnmarshalJSON` dengan receiver pointer: `json.Unmarshal(b, &str)` dulu (ini sekaligus menolak angka/bool dan menangani escape), lalu `switch str` dan isi `*s`.

</details>

---

## Soal 2 — Event dengan Unix timestamp ⭐⭐

**Test:** `TestSoal02EventUnix`

`Event.CreatedAt` harus dikirim dan diterima sebagai **Unix detik** (angka), sedangkan field lain tetap mengikuti tag-nya:

```go
json.Marshal(Event{Name: "deploy", Tags: []string{"prod"}, CreatedAt: time.Unix(1700000000, 0)})
// {"name":"deploy","tags":["prod"],"created_at":1700000000}

json.Marshal(Event{Name: "x", CreatedAt: time.Unix(5, 0)})
// {"name":"x","created_at":5}     ← omitempty pada tags tetap berlaku
```

- `UnmarshalJSON` membaca angka detik dan menghasilkan `CreatedAt` dalam **UTC**.
- `created_at` berupa string RFC 3339 → error.
- Urutan key harus sama dengan contoh: `name`, `tags`, `created_at`.

<details><summary>Petunjuk</summary>

Pakai trik di materi bagian 4. Di `MarshalJSON`: `type alias Event`, lalu marshal struct anonim yang meng-embed `alias` dan punya field `CreatedAt int64 `json:"created_at"``. Field luar menimpa `created_at` milik alias karena lebih dangkal, dan posisinya mengikuti posisi field yang ditimpa. Di `UnmarshalJSON`: embed `*alias` yang menunjuk ke `e`, decode, lalu `e.CreatedAt = time.Unix(aux.CreatedAt, 0).UTC()`.

</details>

---

## Soal 3 — DecodeShapes (polimorfik) ⭐⭐

**Test:** `TestSoal03DecodeShapes`

```go
DecodeShapes([]byte(`[{"type":"circle","data":{"r":2}},{"type":"rect","data":{"w":3,"h":4}}]`))
// []Shape{Circle{R: 2}, Rect{W: 3, H: 4}}, nil
```

- Hasil berisi **nilai** `Circle`/`Rect`, bukan pointer (test memakai `reflect.DeepEqual`).
- `type` tidak dikenal → error yang menyebut nama type-nya (misalnya `"hexagon"`).
- `data` yang tidak cocok (`{"r":"besar"}`, array untuk rect), input bukan array, atau JSON terpotong → error.
- `[]` → slice kosong, nil error.

<details><summary>Petunjuk</summary>

Decode dulu ke `[]struct{ Type string `json:"type"`; Data json.RawMessage `json:"data"` }`. Lalu loop dan `switch e.Type`, decode `e.Data` ke `Circle` atau `Rect`, dan `append` nilainya. Bungkus error dengan index elemen (`fmt.Errorf("shape %d: %w", i, err)`) supaya mudah dilacak.

</details>

---

## Soal 4 — Angka besar ⭐⭐

**Test:** `TestSoal04BigNumbers`

Dua bagian:

**a) Struct tag `Account`** untuk klien JavaScript:

```go
json.Marshal(Account{ID: 9007199254740993, Balance: 1500})
// {"id":"9007199254740993","balance":1500}
```

`ID` ditulis sebagai string (supaya tidak berubah di JavaScript) dan dibaca dari string.

**b) `DecodeGeneric`**: decode objek ke `map[string]any` tanpa kehilangan presisi. Semua angka, termasuk yang bersarang di objek dan array, harus menjadi `json.Number` dengan teks aslinya:

```go
m, _ := DecodeGeneric([]byte(`{"id": 9007199254740993, "price": 1.50, "list": [1, 2.5e3]}`))
m["id"]    // json.Number("9007199254740993")
m["price"] // json.Number("1.50")   ← teks asli, bukan 1.5
```

Data sisa setelah objek, JSON terpotong, atau input berupa array → error.

<details><summary>Petunjuk</summary>

a) Opsi `,string` di tag: `json:"id,string"`.

b) `json.Unmarshal` tidak punya opsi `UseNumber`, jadi pakai `json.NewDecoder(bytes.NewReader(data))`, panggil `dec.UseNumber()`, decode ke `map[string]any`, lalu periksa data sisa dengan `dec.Token()` seperti di Pemanasan 2. Decode array ke `map[string]any` otomatis error.

</details>

---

## Soal 5 — StreamItems ⭐⭐⭐

**Test:** `TestSoal05StreamItems`

Proses array JSON raksasa elemen per elemen:

```go
n, err := StreamItems(r, func(it Item) error {
    return db.Insert(it)
})
```

Syarat:

- **Streaming sungguhan.** Test memakai reader yang **menahan** sisa data sampai `fn` dipanggil untuk item pertama. Jika kamu memuat seluruh array dulu (`Decode(&[]Item{})`, `io.ReadAll`), reader menyerah setelah 2 detik dengan error "tidak streaming".
- Jika `fn` mengembalikan error, **berhenti** dan kembalikan error itu. Test memakai array 100.000 item dan memastikan kamu membaca kurang dari 10% input saat berhenti di item ke-3.
- Hasil pertama adalah jumlah item yang `fn`-nya sukses.
- Input bukan array, JSON terpotong, elemen bertipe salah, atau dua elemen tanpa koma → error. `[]` → `(0, nil)`.

<details><summary>Petunjuk</summary>

Ikuti pola di materi bagian 3: `dec.Token()` dan pastikan hasilnya `json.Delim('[')`; loop `for dec.More()` dengan `var it Item` **di dalam** loop (ingat jebakan Unmarshal yang menggabungkan), `dec.Decode(&it)`, panggil `fn`; terakhir `dec.Token()` untuk membaca `]`, yang sekaligus mendeteksi input terpotong.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Ubah `StreamItems` supaya bisa menemukan array di dalam objek, misalnya `{"meta":{"total":3},"data":[...]}`, dengan navigasi `Token` sampai key `"data"`.
2. Buat tipe `FlexInt64` yang `UnmarshalJSON`-nya menerima `42` maupun `"42"`, untuk masa transisi API dari angka ke string.
3. Jalankan solusimu dengan `GOEXPERIMENT=jsonv2 go test ./curriculum/07-io/03-json/`. `encoding/json` v1 diimplementasikan ulang di atas v2 dalam mode ini; apakah semua test masih lulus? Lalu coba tulis ulang `DecodeShapes` memakai `encoding/json/v2` dan bandingkan API-nya.

# Protobuf: Encoding & Evolusi Schema

Selama ini service kamu kemungkinan besar bicara JSON: `{"id":42,"name":"Budi"}`. JSON mudah dibaca manusia, tapi setiap pesan membawa nama field berulang-ulang, angka dikirim sebagai teks, dan tidak ada kontrak tipe yang dicek mesin. **Protocol Buffers (protobuf)** adalah format biner milik Google yang menjadi "bahasa" gRPC. Pesan yang sama di protobuf hanya 8 byte. Lebih penting lagi, protobuf dirancang supaya **schema bisa berubah tanpa merusak service yang sudah berjalan**, asal kamu mengikuti beberapa aturan. Topik ini membedah format biner tersebut sampai level bit, lalu memakai pemahaman itu untuk menjelaskan aturan evolusi schema.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Membaca file `.proto` sederhana dan tahu peran nomor field.
- **(Dasar)** Menjelaskan apa itu varint dan kenapa angka kecil hanya butuh 1 byte.
- **(Dasar)** Tahu kenapa field bernilai default (0, "", false) tidak ikut terkirim.
- Meng-encode dan men-decode pesan protobuf dengan tangan (dan dengan `protowire`).
- Menjelaskan tag, wire type, zigzag, length-delimited, dan packed repeated.
- Menentukan perubahan schema mana yang aman dan mana yang merusak production.
- Memilih kapan butuh `optional` (presence) di proto3.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: formulir bernomor

Bayangkan kantor kelurahan yang memakai formulir bernomor. Petugas tidak menulis "Nama Lengkap: Budi", cukup "2: Budi", karena semua orang tahu kotak nomor 2 itu nama. Kalau kotak tidak diisi, ia tidak ditulis sama sekali. Kalau suatu hari formulir baru menambah kotak nomor 9 ("Nomor HP"), petugas lama yang belum punya formulir baru tetap bisa memproses: ia melihat "9: 0812...", tidak tahu artinya, lalu menyimpannya begitu saja.

Itulah protobuf:

- **Nama field tidak dikirim.** Yang dikirim hanya **nomor field** + nilainya.
- **Field kosong tidak dikirim.** Penerima menganggapnya bernilai default.
- **Field yang tidak dikenal dilewati**, bukan dianggap error. Inilah kunci evolusi schema.

### File .proto

Schema protobuf ditulis di file `.proto`:

```proto
syntax = "proto3";

package user.v1;

message User {
  int64  id     = 1;
  string name   = 2;
  bool   active = 3;
}
```

Angka `= 1`, `= 2`, `= 3` **bukan** nilai default. Itu **nomor field**, identitas permanen field tersebut di format biner. Nama `id`, `name`, dan `active` hanya ada di kode, tidak pernah ada di kabel.

Di proyek nyata, file ini diproses oleh compiler `protoc` (atau `buf`) yang menghasilkan kode Go:

```bash
protoc --go_out=. --go-grpc_out=. user.proto
# atau, dengan buf:
buf generate
```

Hasilnya `user.pb.go` berisi `type User struct { Id int64; Name string; Active bool; ... }` beserta method untuk marshal/unmarshal. Di kurikulum ini kamu **tidak** menjalankan `protoc`. Kita menulis encoder/decoder sendiri supaya paham apa yang dilakukan kode hasil generate itu.

### Angka kecil, byte sedikit: varint

JSON mengirim angka `42` sebagai dua karakter `'4' '2'`. Sebuah `int64` biasa butuh 8 byte. Protobuf memakai **varint** (*variable-length integer*): angka kecil memakai byte sedikit, angka besar memakai byte lebih banyak.

Aturannya: setiap byte membawa **7 bit data**. Bit ke-8 (bit tertinggi, `0x80`) adalah tanda "masih ada byte berikutnya".

```
150 dalam biner = 1001 0110 (8 bit, tidak muat di 7 bit)

pecah per 7 bit, mulai dari yang paling RENDAH:
  7 bit rendah : 001 0110  → tambah bit lanjut (1) → 1001 0110 = 0x96
  sisa         : 000 0001  → bit lanjut 0 (terakhir) → 0000 0001 = 0x01

150 → [0x96 0x01]
```

Output asli dari `protowire.AppendVarint`:

```
0 -> 00 (1 byte)
1 -> 01 (1 byte)
127 -> 7f (1 byte)
128 -> 80 01 (2 byte)
150 -> 96 01 (2 byte)
300 -> ac 02 (2 byte)
16384 -> 80 80 01 (3 byte)
9223372036854775808 -> 80 80 80 80 80 80 80 80 80 01 (10 byte)
```

Angka 0 sampai 127 cukup 1 byte. ID, umur, jumlah item, status code, hampir semuanya kecil, jadi penghematannya besar.

### Satu field di kabel: tag + nilai

Setiap field ditulis sebagai **tag** lalu **nilai**. Tag adalah satu varint yang menggabungkan dua informasi:

```
tag = (nomor_field << 3) | wire_type
```

**Wire type** (3 bit terbawah) memberi tahu cara membaca nilainya: varint (0), panjang + isi (2), dan seterusnya. Contoh `id = 42` dan `name = "Budi"`:

```go
var b []byte
b = protowire.AppendTag(b, 1, protowire.VarintType) // id = 1
b = protowire.AppendVarint(b, 42)
b = protowire.AppendTag(b, 2, protowire.BytesType) // name = 2
b = protowire.AppendString(b, "Budi")
fmt.Printf("% x\n", b)
fmt.Println(len(b), "byte")
```

Output:

```
08 2a 12 04 42 75 64 69
8 byte
```

Cara membacanya:

```
08          tag: 0x08 = 0000 1000 → field 1, wire type 0 (varint)
2a          nilai varint: 42
12          tag: 0x12 = 0001 0010 → field 2, wire type 2 (length-delimited)
04          panjang: 4 byte
42 75 64 69 "Budi"
```

Bandingkan dengan JSON `{"id":42,"name":"Budi"}` yang 23 byte.

### Membaca kembali

Decoder membaca tag, melihat wire type, lalu tahu berapa byte yang harus dikonsumsi:

```go
for len(b) > 0 {
    num, typ, n := protowire.ConsumeTag(b)
    b = b[n:]
    switch typ {
    case protowire.VarintType:
        v, m := protowire.ConsumeVarint(b)
        fmt.Printf("field %d (varint) = %d\n", num, v)
        b = b[m:]
    case protowire.BytesType:
        v, m := protowire.ConsumeBytes(b)
        fmt.Printf("field %d (len) = %q\n", num, v)
        b = b[m:]
    }
}
```

Output:

```
field 1 (varint) = 42
field 2 (len) = "Budi"
```

Perhatikan: decoder ini **tidak butuh schema** untuk melompati field. Wire type sudah cukup untuk tahu batas setiap field. Itu sebabnya decoder lama bisa melewati field baru yang tidak ia kenal.

(Kode di atas sengaja tidak memeriksa `n < 0`. Kode sungguhan wajib memeriksanya, lihat Pendalaman.)

### Default value tidak dikirim

Di proto3, field skalar bernilai default **tidak ditulis** ke kabel:

| Tipe | Default |
|---|---|
| angka (`int32`, `int64`, `double`, ...) | `0` |
| `string` | `""` |
| `bool` | `false` |
| `bytes` | kosong |
| `repeated` | list kosong |
| enum | nilai pertama (harus bernomor 0) |

Pesan `User{}` yang semua field-nya default di-encode menjadi **0 byte**. Penerima yang tidak menemukan field 3 akan mengisi `active = false`.

Konsekuensinya penting: **penerima tidak bisa membedakan "dikirim 0" dan "tidak dikirim".** Untuk field seperti `discount_percent`, "0%" dan "tidak diisi" mungkin artinya berbeda. Proto3 menyediakan kata kunci `optional` untuk kasus ini (dibahas di Pendalaman).

### Nomor field adalah kontrak

Karena hanya nomor yang dikirim, **nomor field tidak boleh diganti** setelah schema dipakai. Kalau `name = 2` kamu ubah menjadi `name = 5`, service lama yang mengirim field 2 akan diabaikan oleh service baru, dan nama user "hilang" diam-diam tanpa error.

Sebaliknya, mengganti **nama** field (misalnya `name` → `full_name`) aman untuk format biner, karena nama tidak pernah dikirim. (Tapi tidak aman untuk format JSON protobuf, yang memakai nama.)

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Protobuf** | Format serialisasi biner + bahasa schema (`.proto`) dari Google. |
| **Message** | Struktur data di `.proto`, mirip `struct` di Go. |
| **Nomor field** | Identitas permanen sebuah field di format biner (1 sampai 2^29−1). |
| **Varint** | Encoding integer 7 bit per byte; angka kecil = byte sedikit. |
| **Tag** | Varint `nomor_field << 3 \| wire_type` yang mendahului setiap nilai. |
| **Wire type** | 3 bit yang memberi tahu cara membaca nilai (varint, 64-bit, length-delimited, 32-bit). |
| **Length-delimited** | Nilai berformat "panjang (varint) lalu isi": string, bytes, sub-message, packed repeated. |
| **ZigZag** | Trik memetakan angka negatif kecil ke angka positif kecil, dipakai tipe `sint32`/`sint64`. |
| **Packed repeated** | Elemen list angka disatukan dalam satu field length-delimited. |
| **Unknown field** | Field yang nomornya tidak dikenal penerima; dilewati (dan disimpan) tanpa error. |
| **Presence** | Kemampuan membedakan "tidak diset" dari "diset ke nilai default". |
| **Schema evolution** | Mengubah `.proto` (tambah/hapus field) tanpa merusak service yang sudah berjalan. |
| **protoc / buf** | Compiler yang menghasilkan kode Go dari `.proto`. |
| **Wire format** | Representasi byte yang benar-benar dikirim lewat jaringan. |

### Cek pemahaman

**1.** Di `message User { int64 id = 1; }`, apa arti `= 1`?

<details><summary>Jawaban</summary>

Nomor field, bukan nilai default. Nomor inilah yang dikirim lewat kabel (di dalam tag), sedangkan nama `id` tidak pernah dikirim.

</details>

**2.** Berapa byte varint untuk angka 100? Untuk 200?

<details><summary>Jawaban</summary>

100 ≤ 127, jadi 1 byte (`0x64`). 200 > 127, jadi 2 byte (`c8 01`). Satu byte varint hanya membawa 7 bit data.

</details>

**3.** Tag sebuah field adalah `0x12`. Field nomor berapa, wire type apa?

<details><summary>Jawaban</summary>

`0x12` = `0001 0010`. Tiga bit terbawah `010` = 2 (length-delimited). Sisanya `0x12 >> 3` = 2. Jadi field 2, wire type 2, misalnya sebuah string.

</details>

**4.** Service A mengirim `User{id: 7, active: false}`. Berapa field yang benar-benar ada di kabel?

<details><summary>Jawaban</summary>

Satu: hanya `id`. `active` bernilai default `false`, sehingga tidak ditulis. Penerima tetap membaca `active = false`.

</details>

**5.** Rekan kerjamu mengubah `string email = 3;` menjadi `string email = 4;` "supaya urutannya rapi". Apa akibatnya?

<details><summary>Jawaban</summary>

Service lama mengirim email di field 3, service baru mencarinya di field 4. Email akan kosong di sisi baru (field 3 dianggap unknown), tanpa error apa pun. Nomor field tidak boleh diubah setelah dipakai.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa format biner, dan kenapa protobuf

Masalah JSON antar service bukan hanya ukuran:

- **Tidak ada kontrak yang dicek mesin.** Field `"user_id"` vs `"userId"` baru ketahuan salah di runtime.
- **Angka ambigu.** `int64` besar melewati batas presisi `float64` di JavaScript (2^53). Itu sebabnya JSON protobuf mengirim `int64` sebagai string.
- **Parsing mahal.** Parser harus memindai teks karakter demi karakter, termasuk escape string.

Protobuf memberi tiga hal sekaligus: **schema** yang menjadi sumber kebenaran (dan kode yang di-generate darinya), **format biner** yang ringkas dan cepat di-parse, dan **aturan evolusi** yang jelas.

Biayanya juga jelas: payload tidak bisa dibaca manusia tanpa schema, butuh langkah codegen di build, dan debugging butuh tool (`protoc --decode`, `buf curl`, `grpcurl`).

---

## 2. Varint lebih dekat

### 2.1 Encode

```go
func encodeVarint(v uint64) []byte {
    var b []byte
    for v >= 0x80 {
        b = append(b, byte(v)|0x80) // ambil 7 bit rendah, set bit "lanjut"
        v >>= 7
    }
    return append(b, byte(v)) // byte terakhir: bit lanjut = 0
}
```

`byte(v)` mengambil 8 bit terendah. `| 0x80` memaksa bit ke-8 menyala. Karena `v >= 0x80` di dalam loop, bit ke-8 itu memang bukan bagian data 7-bit, jadi aman ditimpa.

### 2.2 Decode dan dua jenis kerusakan

```
byte ke-i : c
nilai     |= uint64(c & 0x7f) << (7*i)
selesai jika c < 0x80
```

Decoder yang benar harus menolak dua kondisi:

1. **Terpotong**: data habis padahal byte terakhir masih punya bit `0x80`. Terjadi pada pesan yang terpotong di jaringan atau buffer yang salah slicing.
2. **Overflow**: uint64 punya 64 bit = 9 × 7 bit + 1 bit. Jadi varint maksimal **10 byte**, dan byte ke-10 hanya boleh bernilai 0 atau 1. Lebih dari itu berarti data korup (atau serangan).

Decoder yang tidak membatasi panjang bisa diserang dengan input `ff ff ff ff ...` sepanjang megabyte. `protowire.ConsumeVarint` mengembalikan `n < 0` untuk kedua kondisi, dan `protowire.ParseError(n)` mengubahnya menjadi error:

```go
_, _, n := protowire.ConsumeTag([]byte{0x80})
fmt.Println(n, protowire.ParseError(n))
```

Output:

```
-1 unexpected EOF
```

### 2.3 Varint tidak harus minimal

`[0x80 0x00]` adalah encoding sah untuk angka 0 (dua byte, tidak minimal). Encoder resmi selalu menghasilkan bentuk minimal, tapi decoder harus menerima bentuk tidak minimal. Konsekuensinya: **dua byte stream berbeda bisa merepresentasikan pesan yang sama**. Jangan pernah membandingkan pesan protobuf dengan membandingkan byte-nya, atau memakai hash byte-nya sebagai cache key, kecuali kamu mengontrol encoder-nya.

---

## 3. Wire type dan tag

Ada enam wire type, dua sudah deprecated:

| ID | Nama | Dipakai untuk | Panjang nilai |
|---|---|---|---|
| 0 | VARINT | `int32`, `int64`, `uint32`, `uint64`, `sint32`, `sint64`, `bool`, `enum` | varint |
| 1 | I64 | `fixed64`, `sfixed64`, `double` | 8 byte tetap |
| 2 | LEN | `string`, `bytes`, message, packed repeated | varint panjang + isi |
| 3 | SGROUP | group (proto2, deprecated) | sampai EGROUP |
| 4 | EGROUP | group (proto2, deprecated) | - |
| 5 | I32 | `fixed32`, `sfixed32`, `float` | 4 byte tetap |

Wire type 6 dan 7 tidak sah. Decoder harus mengembalikan error, karena tanpa wire type yang valid ia tidak tahu harus melompati berapa byte.

### 3.1 Tag dan ukurannya

```
tag = field_number << 3 | wire_type

field 1, VARINT  : 1<<3 | 0  = 0x08
field 2, LEN     : 2<<3 | 2  = 0x12
field 16, VARINT : 16<<3 | 0 = 128 → varint 2 byte (80 01)
```

Karena tag sendiri adalah varint, **nomor field 1–15 memakan 1 byte tag, 16–2047 memakan 2 byte**. Output `protowire.SizeTag` untuk field 1, 15, 16, 2047, 2048:

```
1 1 2 2 3
```

Best practice: simpan nomor 1–15 untuk field yang **paling sering dikirim**. Untuk pesan yang dikirim jutaan kali per detik, satu byte per field terasa.

### 3.2 Batas nomor field

- Minimal 1. Nomor 0 tidak sah.
- Maksimal 2^29 − 1 = 536.870.911 (32 bit dikurangi 3 bit wire type).
- **19000–19999 dicadangkan** untuk implementasi protobuf. `protoc` menolak `.proto` yang memakainya, tapi parser tetap menerima jika data seperti itu datang di kabel.

---

## 4. Angka negatif: kenapa `sint32` ada

`int32` dan `int64` negatif di-encode sebagai **two's complement 64-bit**, sehingga -1 menjadi `0xFFFFFFFFFFFFFFFF` dan varint-nya selalu **10 byte**. Ini berlaku juga untuk `int32`, karena nilainya di-sign-extend ke 64 bit supaya `int32` dan `int64` kompatibel di kabel.

**ZigZag** memetakan angka bertanda ke tak bertanda secara bergantian:

```
 0 → 0     -1 → 1     1 → 2     -2 → 3     2 → 4    ...   -64 → 127   64 → 128
```

Rumusnya hanya operasi bit:

```go
func zigzag(v int64) uint64   { return uint64(v<<1) ^ uint64(v>>63) }
func unzigzag(u uint64) int64 { return int64(u>>1) ^ -int64(u&1) }
```

`v>>63` adalah *arithmetic shift*: hasilnya `0` untuk angka positif dan `-1` (semua bit 1) untuk angka negatif. XOR dengan semua bit 1 sama dengan membalik semua bit.

Ukuran -1 sebagai `int64` vs `sint64`:

```go
fmt.Println(protowire.SizeVarint(uint64(int64(neg))), protowire.SizeVarint(protowire.EncodeZigZag(neg))) // neg = -1
```

Output:

```
10 1
```

Panduan memilih tipe:

| Data | Tipe |
|---|---|
| ID, counter, umur (tidak pernah negatif) | `int64`/`int32` atau `uint64`/`uint32` |
| Selisih, koordinat relatif, suhu (sering negatif) | `sint32`/`sint64` |
| Hash, angka acak yang selalu besar | `fixed64`/`fixed32` (selalu 8/4 byte, lebih murah dari varint 9–10 byte) |
| Uang | `int64` dalam satuan terkecil (sen), atau `google.type.Money`. **Jangan** `double`. |

---

## 5. Length-delimited: string, bytes, message, packed

Wire type 2 berarti: varint panjang, lalu sebanyak itu byte. Satu wire type dipakai untuk empat hal yang berbeda, dan hanya schema yang tahu yang mana:

```proto
message Order {
  string note    = 1;  // LEN: isi = UTF-8
  bytes  payload = 2;  // LEN: isi = byte mentah
  User   buyer   = 3;  // LEN: isi = pesan User yang di-encode
  repeated int32 qty = 4; // LEN: isi = deretan varint (packed)
}
```

**Sub-message** adalah pesan lengkap yang ditaruh di dalam field LEN. Karena panjangnya ditulis di depan, encoder harus tahu ukuran sub-message sebelum menulisnya. Itu sebabnya kode hasil generate menghitung `Size()` dulu (dan meng-cache-nya) sebelum marshal.

### 5.1 Packed repeated

Sejak proto3, `repeated` untuk tipe skalar angka otomatis **packed**: semua elemen disatukan dalam satu field LEN.

```
packed   1a 05 01 02 03 04 05 (7 byte)
unpacked 18 01 18 02 18 03 18 04 18 05 (10 byte)
```

Tanpa packing, setiap elemen membawa tag sendiri. Packing tidak berlaku untuk `string`, `bytes`, dan message (mereka sudah LEN, jadi tetap satu tag per elemen).

**Aturan parser:** decoder **wajib** menerima kedua bentuk, packed maupun tidak, untuk field repeated angka, dan menggabungkan semuanya. Ini yang membuat `repeated int32 x = 3 [packed=false]` di proto2 bisa dibaca oleh service proto3, dan sebaliknya.

### 5.2 Kemunculan berulang: last wins

Jika field skalar muncul lebih dari sekali, nilai **terakhir** yang dipakai. Untuk sub-message, kemunculan berulang di-**merge**. Untuk repeated, di-**append**. Aturan ini membuat **konkatenasi dua pesan valid adalah pesan valid** yang setara dengan merge keduanya, properti yang dipakai beberapa sistem untuk "patch" pesan.

---

## 6. Contoh lengkap: membedah satu pesan

```proto
message User {
  int64          id     = 1;
  string         name   = 2;
  repeated int32 scores = 3;
  sint32         delta  = 4;
  bool           active = 5;
  optional int32 age    = 6;
}
```

`User{id: 42, name: "Budi", scores: [90, 75, 100], delta: -3, active: true, age: 0}` di-encode oleh `proto.Marshal` asli menjadi (output asli, 19 byte):

```
08 2a 12 04 42 75 64 69 1a 03 5a 4b 64 20 05 28 01 30 00
```

```
08 2a              field 1 VARINT  = 42
12 04 42 75 64 69  field 2 LEN(4)  = "Budi"
1a 03 5a 4b 64     field 3 LEN(3)  = packed [90 75 100]
20 05              field 4 VARINT  = zigzag(-3) = 5
28 01              field 5 VARINT  = true
30 00              field 6 VARINT  = 0  ← tetap dikirim karena `optional`
```

JSON yang setara, `{"id":42,"name":"Budi","scores":[90,75,100],"delta":-3,"active":true,"age":0}`, berukuran 77 byte. Rasio 4× ini tipikal untuk pesan kecil berisi angka. Untuk pesan yang didominasi string panjang, selisihnya mengecil, karena string tetap dikirim apa adanya. Setelah kompresi gzip pun selisihnya mengecil. Jadi alasan utama memilih protobuf biasanya **kontrak schema dan kecepatan parsing**, bukan semata ukuran.

### 6.1 Encoder dengan protowire

Kode hasil generate pada dasarnya melakukan ini (dengan optimasi):

```go
func marshalUser(u User) []byte {
    var b []byte
    if u.ID != 0 {
        b = protowire.AppendTag(b, 1, protowire.VarintType)
        b = protowire.AppendVarint(b, uint64(u.ID))
    }
    if u.Name != "" {
        b = protowire.AppendTag(b, 2, protowire.BytesType)
        b = protowire.AppendString(b, u.Name)
    }
    // ... field lain
    return b
}
```

### 6.2 Decoder: loop, switch, dan cek `n < 0`

```go
for len(b) > 0 {
    num, typ, n := protowire.ConsumeTag(b)
    if n < 0 {
        return protowire.ParseError(n)
    }
    b = b[n:]
    switch {
    case num == 1 && typ == protowire.VarintType:
        v, m := protowire.ConsumeVarint(b)
        if m < 0 {
            return protowire.ParseError(m)
        }
        u.ID, b = int64(v), b[m:]
    // ...
    default:
        // tidak dikenal: lompati, tapi simpan
        m := protowire.ConsumeFieldValue(num, typ, b)
        if m < 0 {
            return protowire.ParseError(m)
        }
        u.unknown = append(u.unknown, raw[:n+m]...)
        b = b[m:]
    }
}
```

Dua hal penting:

- **Setiap** `Consume*` bisa gagal. Panjang LEN yang lebih besar dari sisa data adalah kasus paling umum (`ConsumeBytes([]byte{0x05, 'a'})` memberi `n = -1`, "unexpected EOF"). Mengabaikan cek ini berarti slicing di luar batas → panic di server, yang bisa dipicu siapa saja yang mengirim request rusak.
- Field yang nomornya dikenal tapi **wire type-nya tidak cocok** diperlakukan sebagai unknown oleh `protobuf-go`, bukan error. Ini menjaga decoder tetap toleran.

---

## 7. Unknown fields: jembatan antar versi

Sejak protobuf 3.5, proto3 **menyimpan** unknown fields saat parse dan **menulis ulang** saat serialize. Skenario yang dilindungi:

```
Service A (v2, tahu field 7) ──► Service B (v1, tidak tahu field 7) ──► Service C (v2)
                                   parse → ubah field lain → serialize
```

Jika B membuang field 7, data dari A hilang sebelum sampai ke C, padahal B tidak pernah sengaja menghapusnya. Dengan unknown fields dipertahankan, B meneruskannya utuh.

Di Go, unknown fields tersimpan di struct hasil generate (`unknownFields protoimpl.UnknownFields`) dan bisa diakses lewat `m.ProtoReflect().GetUnknown()`.

**Jebakan:** konversi ke tipe lain menghapus unknown fields. Contoh: `proto → struct domain → proto`, atau `proto → JSON → proto` (JSON tidak punya representasi untuk field yang tidak dikenal; `protojson.Unmarshal` bahkan menolak field tak dikenal kecuali `DiscardUnknown: true`). Service perantara yang memetakan pesan ke model internalnya akan "memakan" field baru.

---

## 8. Presence: proto3 `optional`

Di proto3 awal, field skalar tidak punya presence: `0` dan "tidak dikirim" tidak bisa dibedakan. Sejak protobuf 3.15, kata kunci `optional` kembali:

```proto
message UpdateProductRequest {
  int64           id       = 1;
  optional string name     = 2;
  optional int64  price    = 3;  // 0 = gratis, tidak diset = jangan ubah
}
```

Di Go, field `optional` menjadi pointer: `Price *int64`, dengan helper `GetPrice()` dan `proto.Int64(0)` untuk mengisinya. Jika pointer non-nil, field **ditulis walaupun nilainya 0** (lihat `30 00` di contoh bagian 6).

Opsi untuk presence:

| Cara | Kapan |
|---|---|
| `optional` | Field skalar yang "tidak diset" punya arti berbeda dari 0. Pilihan default sekarang. |
| Wrapper types (`google.protobuf.Int64Value`) | Cara lama sebelum 3.15; masih banyak di API publik. Lebih boros (sub-message). |
| Sub-message | Message selalu punya presence (nil vs non-nil). |
| `oneof` | Salah satu dari beberapa field; juga punya presence. |
| `google.protobuf.FieldMask` | Partial update: klien menyebutkan field mana yang ingin diubah. Pola API Google. |

Bug production klasik tanpa presence: endpoint PATCH `UpdateProduct` menerima `price = 0` karena klien tidak mengirim harga, lalu semua produk yang di-update deskripsinya mendadak gratis.

---

## 9. Evolusi schema: aturan dan alasannya

Semua aturan di bawah ini turunan dari fakta yang sudah kamu pelajari: hanya nomor dan wire type yang ada di kabel, default tidak dikirim, unknown dilewati.

### 9.1 Aman

- **Menambah field baru** dengan nomor yang belum pernah dipakai. Pembaca lama melewatinya (unknown), pembaca baru yang menerima data lama melihat default.
- **Mengganti nama field** (format biner). Hati-hati: JSON protobuf memakai nama, dan kode yang memanggil `GetName()` harus ikut diubah.
- **Menghapus field, asal nomornya di-`reserved`.**
- Mengubah tipe ke tipe yang **kompatibel di kabel**:
  - `int32`, `uint32`, `int64`, `uint64`, `bool`: semuanya VARINT. Nilai bisa terpotong (int64 besar dibaca sebagai int32), jadi aman hanya jika rentang nilainya muat.
  - `sint32` ↔ `sint64`.
  - `string` ↔ `bytes` (selama isinya UTF-8 valid).
  - `fixed32` ↔ `sfixed32`, `fixed64` ↔ `sfixed64`.
  - Field tunggal → `repeated` untuk tipe angka (pembaca repeated menerima elemen tunggal; pembaca tunggal mengambil elemen terakhir).

### 9.2 Merusak

- **Mengganti nomor field.** Data lama "hilang" diam-diam.
- **Mengganti tipe ke wire type lain**, misalnya `int64` → `string`. Pembaca baru menganggap field lama sebagai unknown (atau lebih buruk, parse error di implementasi lain).
- **`int32` ↔ `sint32`.** Sama-sama VARINT, tapi interpretasinya beda: -1 sebagai int32 dibaca sebagai angka besar oleh pembaca sint32. Tidak ada error, hanya data salah. Ini jenis bug paling berbahaya.
- **Memakai ulang nomor field yang sudah dihapus.** Data lama (di database, di queue, di cache, di klien mobile yang belum update) dengan field 3 = email kini dibaca sebagai field 3 = `is_admin`.
- Menambah/menghapus nilai `enum` tanpa memikirkan pembaca lama (nilai tak dikenal di proto3 dipertahankan sebagai angka, tapi kode `switch` kamu mungkin tidak siap).

### 9.3 `reserved`

```proto
message User {
  reserved 3, 15, 9 to 11;
  reserved "email", "legacy_id";

  int64  id   = 1;
  string name = 2;
}
```

`protoc` menolak schema yang memakai nomor atau nama di daftar `reserved`. Ini mencegah developer berikutnya, yang tidak tahu sejarahnya, memakai ulang nomor 3. Nama ikut di-reserve supaya tidak ada field baru bernama `email` yang JSON-nya bentrok dengan data JSON lama.

### 9.4 Urutan deploy

Pada perubahan yang aman pun, urutan deploy penting untuk field yang **wajib secara bisnis**:

1. Tambah field di schema, deploy **pembaca** (consumer/server) yang bisa menangani field ada maupun tidak.
2. Deploy **penulis** (producer/klien) yang mulai mengisi field.
3. Setelah semua data lama kedaluwarsa, baru logika boleh mengandalkan field itu.

Menghapus field adalah kebalikannya: berhenti membaca → berhenti menulis → hapus + `reserved`.

### 9.5 Otomatiskan

Jangan mengandalkan review manual. `buf breaking --against '.git#branch=main'` membandingkan schema dengan versi sebelumnya dan menggagalkan CI untuk perubahan yang merusak (nomor diubah, tipe tidak kompatibel, field dihapus tanpa reserved). Soal 5 di latihan adalah versi mini dari pemeriksaan ini.

---

## 10. Jebakan production lain

- **`proto.Equal`, bukan `==` atau `reflect.DeepEqual`.** Struct hasil generate berisi state internal (`sizeCache`, `unknownFields`, mutex). `go vet` (copylocks) memperingatkan jika kamu menyalin message by value. Selalu pakai pointer `*pb.User`.
- **Marshal tidak deterministik.** Urutan entri `map<string, string>` di kabel bisa berbeda setiap kali. Jika butuh byte stabil (signature, cache key), pakai `proto.MarshalOptions{Deterministic: true}`, dan itu pun hanya stabil untuk versi library yang sama.
- **Ukuran pesan.** gRPC membatasi pesan masuk 4 MB secara default. Jangan kirim file besar dalam satu pesan; pakai streaming dengan potongan.
- **`int64` di JSON.** `protojson` mengirim `int64` sebagai string (`"id":"42"`). Frontend yang mengharapkan angka akan kaget.
- **Default enum.** Nilai 0 enum dikirim sebagai "tidak ada". Selalu definisikan `STATUS_UNSPECIFIED = 0` supaya "tidak diisi" tidak tertukar dengan status valid.
- **Satu file `.proto` dipakai banyak repo** tanpa versioning paket (`user.v1`). Begitu butuh perubahan yang memang merusak, buat paket `user.v2` dan jalankan berdampingan.

---

## 11. Checklist best practice

1. **Jangan pernah mengubah nomor field** atau memakai ulang nomor yang dihapus.
2. **Hapus = `reserved`** nomor dan nama.
3. **Nomor 1–15** untuk field yang paling sering dikirim.
4. **`sint*`** untuk data yang sering negatif, **`fixed*`** untuk angka yang selalu besar.
5. **`optional`** jika 0/"" punya arti berbeda dari "tidak diset".
6. **Enum mulai dari `XXX_UNSPECIFIED = 0`.**
7. **Pertahankan unknown fields** di service perantara; jangan bolak-balik ke struct domain jika tidak perlu.
8. **`buf breaking`** di CI.
9. **Versikan paket** (`foo.v1`) dan buat `v2` untuk perubahan yang merusak.
10. **Decoder manual wajib cek setiap `n < 0`.**

---

## Ringkasan

- Pesan protobuf = deretan `tag + nilai`. Tag = `nomor_field << 3 | wire_type`. Nama field tidak pernah dikirim.
- Varint: 7 bit per byte, little-endian, bit 0x80 = lanjut, maksimal 10 byte. Angka 0–127 hanya 1 byte.
- `int32/int64` negatif selalu 10 byte; `sint*` memakai zigzag sehingga -1 hanya 1 byte.
- Wire type LEN dipakai string, bytes, sub-message, dan packed repeated. Parser wajib menerima repeated packed maupun tidak.
- Default value tidak dikirim. Butuh membedakan "0" dan "tidak diset"? Pakai `optional`.
- Unknown fields dilewati dan dipertahankan, itulah yang memungkinkan versi lama dan baru hidup berdampingan.
- Evolusi aman: tambah field baru, rename, hapus + `reserved`, tipe dalam grup kompatibel. Merusak: ganti nomor, ganti wire type, int32↔sint32, pakai ulang nomor.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.

# Interview: Protobuf: Encoding & Evolusi Schema

Pertanyaan protobuf muncul di interview untuk posisi backend yang memakai microservice atau gRPC. Junior cukup tahu bahwa nomor field tidak boleh diubah. Senior diharapkan bisa menjelaskan *kenapa* dari level wire format, dan bisa menilai apakah sebuah perubahan schema aman di-deploy. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Kenapa memakai protobuf antar service, bukan JSON?

<details><summary>Lihat jawaban</summary>

- **Kontrak tipe** di file `.proto` yang menjadi sumber kode untuk semua bahasa. Salah nama field ketahuan saat compile, bukan di production.
- **Aturan evolusi schema** yang jelas (tambah field, reserved, unknown fields), sehingga service bisa di-deploy independen.
- **Ringkas dan cepat di-parse**: tidak ada nama field di kabel, angka berupa varint, tidak ada escape string.

Trade-off: payload tidak bisa dibaca manusia, butuh codegen di pipeline build, butuh tool khusus untuk debugging. Untuk API publik yang dikonsumsi browser, JSON (atau protobuf + gateway JSON) sering lebih praktis.

Poin plus: sebutkan bahwa setelah gzip selisih ukurannya mengecil, jadi alasan utama biasanya kontrak dan CPU, bukan bandwidth.

</details>

### Jelaskan bagaimana sebuah field di-encode di wire format.

<details><summary>Lihat jawaban</summary>

Setiap field = **tag** lalu **nilai**. Tag adalah varint `field_number << 3 | wire_type`. Wire type menentukan bentuk nilai: 0 varint, 1 fixed 8 byte, 2 length-delimited (varint panjang + isi), 5 fixed 4 byte. Contoh `id = 150` di field 1: `08 96 01`.

Karena wire type ada di setiap field, decoder bisa melompati field yang tidak dikenal tanpa tahu schema-nya.

</details>

### Apa itu varint dan berapa ukuran maksimalnya?

<details><summary>Lihat jawaban</summary>

Encoding integer 7 bit per byte, little-endian, dengan bit tertinggi sebagai tanda "masih ada byte berikutnya". 0–127 butuh 1 byte, 128–16383 butuh 2 byte, dst. Maksimal **10 byte** untuk 64 bit (9 × 7 = 63, ditambah 1 bit di byte ke-10). Decoder harus menolak varint lebih dari 10 byte dan data yang terpotong.

</details>

### Kenapa ada `sint32` kalau sudah ada `int32`?

<details><summary>Lihat jawaban</summary>

`int32` negatif di-encode sebagai two's complement 64-bit (di-sign-extend supaya kompatibel dengan `int64`), jadi -1 selalu 10 byte. `sint32` memakai zigzag (`(n << 1) ^ (n >> 31)`) yang memetakan -1→1, 1→2, -2→3, sehingga angka negatif kecil tetap 1 byte. Pakai `sint*` untuk data yang sering negatif (delta, koordinat).

Jebakan: `int32` ↔ `sint32` **tidak** kompatibel walau sama-sama varint. Mengubahnya tidak menimbulkan error, hanya data yang salah.

</details>

### Kenapa field bernilai default tidak dikirim, dan apa masalahnya?

<details><summary>Lihat jawaban</summary>

Menghemat byte dan membuat "field baru yang belum diisi" otomatis terbaca sebagai default oleh pembaca. Masalahnya: penerima tidak bisa membedakan "diset ke 0" dan "tidak diset". Untuk partial update (PATCH) atau nilai di mana 0 bermakna (harga gratis, diskon 0%), pakai `optional` (proto3 ≥ 3.15, menjadi pointer di Go), wrapper types, atau `FieldMask`.

</details>

### Apa itu unknown fields dan kenapa penting?

<details><summary>Lihat jawaban</summary>

Field yang nomornya tidak dikenal oleh pembaca. Parser melewatinya (berkat wire type) dan, sejak protobuf 3.5, **menyimpannya** lalu menulis ulang saat serialize. Ini membuat service perantara versi lama tidak membuang field yang ditambahkan oleh producer versi baru.

Jebakan: unknown fields hilang jika pesan dikonversi ke struct domain lalu kembali ke proto, atau lewat JSON.

</details>

### Perubahan schema mana yang aman dan mana yang merusak?

<details><summary>Lihat jawaban</summary>

**Aman:** menambah field dengan nomor baru, mengganti nama field (untuk biner), menghapus field dengan `reserved` nomor dan namanya, mengubah tipe di dalam grup kompatibel (`int32/int64/uint32/uint64/bool`, `sint32/sint64`, `string/bytes`, `fixed32/sfixed32`, `fixed64/sfixed64`).

**Merusak:** mengganti nomor field, mengganti ke wire type lain (`int64` → `string`), `int32` ↔ `sint32`, memakai ulang nomor yang pernah dihapus, mengubah field tunggal message menjadi repeated, dan mengganti nama jika klien memakai JSON.

Jawaban senior: sebut `buf breaking` di CI dan urutan deploy (pembaca dulu, baru penulis).

</details>

### Untuk apa `reserved`?

<details><summary>Lihat jawaban</summary>

Mencegah nomor (dan nama) field yang sudah dihapus dipakai ulang di masa depan. Data lama masih bisa ada di database, queue, cache, atau aplikasi mobile yang belum update. Jika nomor 3 dulu `email` dan sekarang dipakai untuk `is_admin`, data lama akan dibaca dengan arti yang salah. `protoc` menolak schema yang memakai nomor/nama di `reserved`.

</details>

### Apa itu packed repeated?

<details><summary>Lihat jawaban</summary>

Untuk `repeated` angka, semua elemen disatukan dalam satu field wire type LEN (tag sekali, lalu panjang, lalu deretan varint/fixed), bukan satu tag per elemen. Default di proto3. Parser wajib menerima bentuk packed dan tidak packed untuk field yang sama, sehingga perubahan opsi packing tetap kompatibel. Tidak berlaku untuk `string`, `bytes`, dan message.

</details>

### Kenapa tidak boleh membandingkan dua pesan protobuf dengan membandingkan byte hasil marshal?

<details><summary>Lihat jawaban</summary>

Encoding tidak kanonik: urutan field bisa berbeda, varint boleh tidak minimal, entri `map` tidak punya urutan tetap, dan unknown fields ikut tertulis. Pesan yang sama secara logika bisa punya byte berbeda. Pakai `proto.Equal`. Jika butuh byte stabil (signature, cache key), pakai `proto.MarshalOptions{Deterministic: true}`, dengan catatan stabilnya hanya untuk versi library yang sama.

</details>

---

## Tebak Output

### Soal 1

```go
fmt.Printf("% x\n", protowire.AppendVarint(nil, 300))
```

<details><summary>Lihat jawaban</summary>

`ac 02`

300 = `1 0010 1100`. 7 bit rendah `010 1100` = 0x2c, ditambah bit lanjut = 0xac. Sisa `10` = 0x02.

</details>

### Soal 2

```go
var x int32 = -1
b := protowire.AppendTag(nil, 1, protowire.VarintType)
b = protowire.AppendVarint(b, uint64(x))
fmt.Println(len(b))
```

<details><summary>Lihat jawaban</summary>

`11`

1 byte tag + 10 byte varint. `uint64(x)` untuk `int32` negatif melakukan sign extension ke 64 bit, sama seperti protobuf untuk tipe `int32`. Kalau field ini bertipe `sint32`, totalnya hanya 2 byte.

</details>

### Soal 3

```go
var v wrapperspb.Int64Value // message Int64Value { int64 value = 1; }
err := proto.Unmarshal([]byte{0x08, 0x01, 0x08, 0x02}, &v)
fmt.Println(v.GetValue(), err)
```

<details><summary>Lihat jawaban</summary>

`2 <nil>`

Field 1 muncul dua kali. Untuk field skalar, nilai terakhir yang menang. Ini bukan error.

</details>

### Soal 4

```go
// Service lama menulis field 4 sebagai sint32, service baru membacanya sebagai int32.
w := protowire.AppendVarint(nil, protowire.EncodeZigZag(-1))
got, _ := protowire.ConsumeVarint(w)
fmt.Println(int32(got))
```

<details><summary>Lihat jawaban</summary>

`1`

Zigzag(-1) = 1. Pembaca `int32` tidak tahu soal zigzag, jadi membaca 1. Tidak ada error, saldo -1 berubah menjadi +1. Inilah sebabnya `sint32` ↔ `int32` termasuk perubahan yang merusak.

</details>

### Soal 5

```go
raw := []byte{0x08, 0x07, 0x9a, 0x06, 0x02, 'h', 'i'} // field 1 = 7, field 99 = "hi"
var u wrapperspb.Int64Value
_ = proto.Unmarshal(raw, &u)
out, _ := proto.Marshal(&u)
fmt.Printf("%d % x\n", u.GetValue(), out)
```

<details><summary>Lihat jawaban</summary>

`7 08 07 9a 06 02 68 69`

`Int64Value` hanya mengenal field 1. Field 99 disimpan sebagai unknown field dan ditulis kembali utuh saat marshal.

</details>

---

## Live Coding

### Tulis fungsi yang menghitung berapa kali setiap nomor field muncul di sebuah pesan protobuf, tanpa schema.

<details><summary>Lihat jawaban</summary>

```go
func CountFields(b []byte) (map[protowire.Number]int, error) {
    out := map[protowire.Number]int{}
    for len(b) > 0 {
        num, _, n := protowire.ConsumeField(b) // tag + value sekaligus
        if n < 0 {
            return nil, protowire.ParseError(n)
        }
        out[num]++
        b = b[n:]
    }
    return out, nil
}
```

Yang dicari interviewer:

- Paham bahwa tanpa schema pun pesan bisa dijelajahi karena wire type memberi tahu panjang nilai.
- Memeriksa `n < 0` (input dari jaringan tidak boleh membuat server panic).
- Bonus: sebutkan bahwa field LEN bisa berisi sub-message, tapi tanpa schema kamu tidak bisa yakin (bisa juga string). Tool seperti `protoc --decode_raw` menebaknya secara heuristik.

</details>

### Review PR ini: apa masalahnya?

```proto
 message Order {
   int64  id          = 1;
-  string customer_id = 2;
-  double total       = 3;
+  int64  customer_id = 2;
+  int64  total_cents = 4;
+  string note        = 3;
 }
```

<details><summary>Lihat jawaban</summary>

1. `customer_id`: `string` → `int64` mengubah wire type (LEN → VARINT). Pembaca baru akan memperlakukan data lama sebagai unknown, dan customer_id menjadi 0. **Merusak.** Buat field baru (`int64 customer_ref = 5`), hapus yang lama dengan `reserved`.
2. Nomor 3 dipakai ulang untuk `note` (`string`, LEN) padahal sebelumnya `total` (`double`, I64). Data lama: field 3 berwire type I64, dibaca sebagai unknown oleh pembaca baru, total hilang. Data baru dibaca oleh pembaca lama: field 3 berwire type LEN, dianggap unknown, total = 0. **Merusak.** Nomor 3 harus `reserved 3; reserved "total";`.
3. `total_cents = 4` sudah benar (field baru, tipe uang sebagai integer sen). Tapi selama transisi, producer sebaiknya mengisi `total` dan `total_cents` sekaligus sampai semua consumer pindah.

Yang dicari: kemampuan membaca diff schema dari sudut pandang wire format, dan menawarkan langkah migrasi, bukan sekadar "jangan".

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Penalaran dari wire format.** Jangan hanya hafal "jangan ubah nomor field". Jelaskan: "karena yang dikirim hanya nomor dan wire type, jadi...". Semua aturan evolusi bisa diturunkan dari sana.
- **Pengalaman operasional.** Sebut urutan deploy, `buf breaking` di CI, data lama di queue/database, dan klien mobile yang tidak bisa dipaksa update.
- **Tahu kapan tidak memakai protobuf.** Konfigurasi yang diedit manusia, API publik untuk browser, atau data yang perlu di-query langsung di database sering lebih cocok dengan JSON.

**Red flag yang harus dihindari:**

- Menganggap `= 1` adalah nilai default.
- Mengatakan "protobuf selalu lebih kecil 10×". Bergantung isi pesan; string panjang hampir sama ukurannya.
- Tidak tahu bahwa 0/""/false tidak dikirim, lalu bingung kenapa "field hilang" di log.
- Mengusulkan perubahan tipe atau nomor field "karena belum ada yang pakai" tanpa mengecek data tersimpan.

**Cara menjelaskan dengan meyakinkan:**

1. Gambar satu field: `[tag: nomor<<3 | wire type][nilai]`, lalu contoh hex kecil seperti `08 96 01`.
2. Turunkan aturannya: unknown field bisa dilewati karena wire type, default tidak dikirim, nama tidak dikirim.
3. Hubungkan ke evolusi: "maka menambah field aman, mengganti nomor tidak".
4. Tutup dengan praktik tim: `reserved`, `buf breaking`, versi paket `v1`/`v2`.

**Pertanyaan balik yang bagus:** "Bagaimana tim kalian mengelola file `.proto` lintas repo: monorepo, schema registry, atau Buf Schema Registry? Dan apakah ada pemeriksaan breaking change otomatis?"

# Latihan: Protobuf: Encoding & Evolusi Schema

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/15-grpc/01-protobuf/`.

**Aturan main:** Pemanasan 1, Pemanasan 2, Soal 1, dan Soal 2 dikerjakan **tanpa** package `protowire`, supaya kamu benar-benar memainkan bit-nya. Mulai Soal 3, pakai `google.golang.org/protobuf/encoding/protowire` (sudah tersedia di `go.mod`). Kamu tidak perlu menjalankan `protoc`: struct `User` sudah ditulis manual di `soal.go`, menggantikan kode yang biasanya di-generate.

**Mulai dari sini:** dua soal **Pemanasan** melatih varint dan zigzag dari bagian 🌱 Dasar. Soal 1–5 memakai konsep di bagian 🔬 Pendalaman. Test memakai `protowire` sebagai pembanding, dan fixture Soal 3 diambil dari output `proto.Marshal` asli.

---

## Pemanasan 1 — EncodeVarint ⭐

**Test:** `TestPemanasan01EncodeVarint`

Ubah `uint64` menjadi varint: 7 bit per byte, byte paling rendah dulu, bit `0x80` menyala jika masih ada byte berikutnya.

```go
EncodeVarint(1)    // [01]
EncodeVarint(150)  // [96 01]
EncodeVarint(300)  // [ac 02]
EncodeVarint(0)    // [00]   ← nol tetap 1 byte, bukan slice kosong
EncodeVarint(math.MaxUint64) // 10 byte, diakhiri 01
```

<details><summary>Petunjuk</summary>

Selama `v >= 0x80`: tambahkan `byte(v) | 0x80`, lalu `v >>= 7`. Setelah loop, tambahkan `byte(v)` (bit lanjut mati). Lihat bagian "Angka kecil, byte sedikit: varint" di materi Dasar.

</details>

---

## Pemanasan 2 — ZigZag ⭐

**Test:** `TestPemanasan02ZigZag`

Implementasikan `ZigZagEncode` dan kebalikannya `ZigZagDecode`.

| v | ZigZagEncode(v) |
|---|---|
| 0 | 0 |
| -1 | 1 |
| 1 | 2 |
| -2 | 3 |
| 64 | 128 |
| `math.MinInt64` | `math.MaxUint64` |

<details><summary>Petunjuk</summary>

Encode: `(v << 1) ^ (v >> 63)`, dengan `>>` pada `int64` (arithmetic shift), lalu konversi ke `uint64`. Decode: `int64(u >> 1) ^ -int64(u & 1)`. Coba hitung di kertas untuk -1 dan 1.

</details>

---

## Soal 1 — DecodeVarint ⭐

**Test:** `TestSoal01DecodeVarint`

Baca satu varint dari awal `b`. Kembalikan nilai, jumlah byte yang dipakai, dan error.

```go
DecodeVarint([]byte{0x96, 0x01})             // 150, 2, nil
DecodeVarint([]byte{0xac, 0x02, 0xff, 0xff}) // 300, 2, nil  (sisa byte diabaikan)
DecodeVarint([]byte{0x80, 0x00})             // 0, 2, nil    (tidak minimal, tapi sah)
DecodeVarint(nil)                            // 0, 0, ErrTruncated
DecodeVarint([]byte{0x96, 0x81})             // 0, 0, ErrTruncated
```

Overflow: varint lebih dari 10 byte, atau byte ke-10 bernilai lebih dari `0x01`, harus menghasilkan `ErrOverflow`. Test memeriksa dengan `errors.Is`, jadi kamu boleh membungkus error-nya.

<details><summary>Petunjuk</summary>

Loop `i` dari 0 sampai 9. Jika `i >= len(b)` → terpotong. Jika `i == 9 && b[i] > 1` → overflow. Akumulasikan `v |= uint64(b[i]&0x7f) << (7*i)`. Selesai saat `b[i] < 0x80`. Keluar dari loop tanpa selesai berarti lebih dari 10 byte → overflow.

</details>

---

## Soal 2 — MakeTag & ParseTag ⭐

**Test:** `TestSoal02Tag`

`MakeTag(field, wt)` menghasilkan `field<<3 | wt`. `ParseTag(tag)` memecahnya kembali.

```go
MakeTag(1, WireVarint) // 0x08
MakeTag(2, WireLen)    // 0x12
MakeTag(16, WireVarint)// 0x80 (sebagai varint butuh 2 byte!)
ParseTag(0x7d)         // 15, WireI32, nil
```

Validasi:

- `MakeTag` error jika field < 1, > `MaxFieldNumber`, atau di rentang **19000–19999**, atau wire type bukan 0, 1, 2, 5.
- `ParseTag` error jika nomor field 0 atau > `MaxFieldNumber`, atau wire type bukan 0, 1, 2, 5. Rentang 19000–19999 **diterima** oleh `ParseTag` (compiler yang menolaknya, bukan parser).

<details><summary>Petunjuk</summary>

`tag >> 3` untuk nomor field, `tag & 7` untuk wire type. Perhatikan `ParseTag(math.MaxUint64)`: nomor field-nya jauh di atas `MaxFieldNumber`, jadi bandingkan sebagai `uint64` **sebelum** dikonversi ke `int32`.

</details>

---

## Soal 3 — MarshalUser ⭐⭐

**Test:** `TestSoal03MarshalUser`

Encode `User` (lihat komentar `.proto` di `soal.go`) dengan `protowire`. Hasilnya harus **byte-per-byte sama** dengan `proto.Marshal` asli:

```go
MarshalUser(User{ID: 42, Name: "Budi", Scores: []int32{90, 75, 100}, Delta: -3, Active: true, Age: &zero})
// 08 2a 12 04 42 75 64 69 1a 03 5a 4b 64 20 05 28 01 30 00

MarshalUser(User{})                     // kosong (0 byte)
MarshalUser(User{Age: &zero})           // 30 00   ← optional: 0 tetap dikirim
MarshalUser(User{Scores: []int32{-1}})  // 1a 0a ff ff ff ff ff ff ff ff ff 01
MarshalUser(User{Delta: -1})            // 20 01
```

Aturan: urut nomor field, default tidak ditulis, `Scores` packed, `Unknown` ditempel di akhir apa adanya.

<details><summary>Petunjuk</summary>

- `protowire.AppendTag`, `AppendVarint`, `AppendString`, `AppendBytes`.
- Packed: encode semua varint ke buffer sementara, lalu `AppendTag(b, 3, BytesType)` + `AppendBytes(b, buf)`.
- `int32` negatif: `uint64(int64(s))`, bukan `uint64(uint32(s))`. Yang kedua menghasilkan 5 byte, bukan 10 byte seperti protobuf asli.
- `sint32`: `protowire.EncodeZigZag(int64(u.Delta))`.

</details>

---

## Soal 4 — UnmarshalUser ⭐⭐⭐

**Test:** `TestSoal04UnmarshalUser`

Decode kebalikan Soal 3, dengan semua toleransi yang dimiliki parser protobuf sungguhan:

- Field skalar berulang: **last wins**.
- `Scores` menerima bentuk packed (wire type LEN) **dan** tidak packed (wire type VARINT), digabung sesuai urutan.
- Nomor field tak dikenal, atau nomor dikenal dengan wire type yang salah, disimpan ke `Unknown` (tag + value mentah) tanpa error. `MarshalUser(UnmarshalUser(b))` harus mengembalikan `b` jika `b` sudah urut.
- `Age` yang dikirim bernilai 0 harus menjadi pointer non-nil.
- Input rusak (tag/varint/panjang terpotong, wire type 6/7, nomor field 0) → error.

```go
// 08 05 | 9a 06 0f "dari versi baru" ...
u, _ := UnmarshalUser(b)
u.ID       // 5
u.Unknown  // 9a 06 0f 64 61 72 69 ...  (field 99 utuh)
```

<details><summary>Petunjuk</summary>

Pola loop ada di materi bagian 6.2. Simpan `start := b` sebelum memotong tag, supaya kamu bisa menyalin `start[:n+m]` (tag + value) ke `Unknown`. `protowire.ConsumeFieldValue(num, typ, b)` melompati satu nilai apa pun wire type-nya, dan mengembalikan negatif untuk wire type tidak sah. Cek **setiap** `n < 0`. Untuk packed, loop `ConsumeVarint` di atas isi LEN sampai habis.

</details>

---

## Soal 5 — CheckCompat ⭐⭐

**Test:** `TestSoal05CheckCompat`

Versi mini `buf breaking`. Bandingkan schema lama dan baru, kembalikan daftar masalah yang **diurutkan** (`sort.Strings`), dengan format pesan persis seperti di doc comment `soal.go`.

```go
old := Schema{Fields: []FieldDef{{1, "id", "int64"}, {2, "name", "string"}, {3, "email", "string"}}}

// email dihapus tanpa reserved
CheckCompat(old, Schema{Fields: old.Fields[:2]})
// ["field 3 (email) dihapus tanpa reserved"]

// nomor 3 dipakai ulang
CheckCompat(old, Schema{Fields: []FieldDef{{1, "id", "int64"}, {2, "name", "string"}, {3, "is_admin", "bool"}}})
// ["field 3 (is_admin) tipe berubah string -> bool"]

// rename & int64 -> uint64 & string -> bytes: aman
// → [] (kosong)
```

Edge case: nomor ganda di schema baru dilaporkan **sekali** per nomor; field yang memakai nomor/nama reserved dilaporkan; `sint32 -> int32` tidak kompatibel walaupun wire type-nya sama (pikirkan kenapa, lihat materi 9.2).

<details><summary>Petunjuk</summary>

Buat map grup tipe (`"int32" → "varint"`, `"sint32" → "zigzag"`, ...). Dua tipe kompatibel jika sama persis, atau sama-sama ada di map dengan grup yang sama. Kelompokkan field baru per nomor (`map[int32][]FieldDef`) untuk mendeteksi nomor ganda dan mencari pasangan field lama. `slices.Contains` membantu untuk reserved.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan field `repeated string tags = 7;` ke `User`. Apakah perlu packed? Kenapa tidak?
2. Tulis benchmark `MarshalUser` vs `json.Marshal` untuk struct yang sama. Bandingkan ns/op dan B/op.
3. Perluas `CheckCompat` untuk mendeteksi field tunggal yang menjadi `repeated` (aman untuk angka, tidak untuk message) dan nilai enum yang dihapus.

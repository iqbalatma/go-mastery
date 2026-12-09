// Package protobuflab berisi latihan untuk topik "Protobuf: Encoding & Evolusi Schema".
//
// Aturan main: untuk Pemanasan 1, Pemanasan 2, Soal 1, dan Soal 2, JANGAN pakai package
// protowire. Tujuannya memahami bit-bit-nya. Mulai Soal 3, protowire boleh (dan dianjurkan)
// dipakai: google.golang.org/protobuf/encoding/protowire.
package protobuflab

import "errors"

// ===== Pemanasan 1 =====

// EncodeVarint mengubah v menjadi varint protobuf: 7 bit per byte, byte paling
// rendah lebih dulu (little-endian), bit tertinggi (0x80) = "masih ada byte berikutnya".
//
//	EncodeVarint(1)   → [0x01]
//	EncodeVarint(150) → [0x96 0x01]
func EncodeVarint(v uint64) []byte {
	// TODO: implementasikan
	return nil
}

// ===== Pemanasan 2 =====

// ZigZagEncode memetakan bilangan bertanda ke tak bertanda supaya angka negatif kecil
// tetap kecil: 0→0, -1→1, 1→2, -2→3, 2→4, ...
func ZigZagEncode(v int64) uint64 {
	// TODO: implementasikan
	return 0
}

// ZigZagDecode adalah kebalikan ZigZagEncode.
func ZigZagDecode(u uint64) int64 {
	// TODO: implementasikan
	return 0
}

// ===== Soal 1 =====

var (
	// ErrTruncated: input habis sebelum varint selesai (byte terakhir masih punya bit 0x80).
	ErrTruncated = errors.New("varint terpotong")
	// ErrOverflow: varint lebih panjang dari 10 byte, atau nilainya tidak muat di uint64.
	ErrOverflow = errors.New("varint overflow")
)

// DecodeVarint membaca satu varint dari awal b.
// Mengembalikan nilai, jumlah byte yang dipakai (n), dan error.
//
//   - Byte setelah varint diabaikan (n memberi tahu di mana varint berakhir).
//   - b kosong atau terpotong → (0, 0, ErrTruncated).
//   - Lebih dari 10 byte, atau byte ke-10 bernilai > 1 → (0, 0, ErrOverflow).
func DecodeVarint(b []byte) (v uint64, n int, err error) {
	// TODO: implementasikan
	return 0, 0, nil
}

// ===== Soal 2 =====

// WireType adalah 3 bit terbawah dari tag.
type WireType uint8

const (
	WireVarint     WireType = 0 // int32, int64, uint32, uint64, sint32, sint64, bool, enum
	WireI64        WireType = 1 // fixed64, sfixed64, double
	WireLen        WireType = 2 // string, bytes, message, packed repeated
	WireStartGroup WireType = 3 // deprecated (proto2 group)
	WireEndGroup   WireType = 4 // deprecated (proto2 group)
	WireI32        WireType = 5 // fixed32, sfixed32, float
)

// MaxFieldNumber adalah nomor field terbesar yang sah: 2^29 - 1.
const MaxFieldNumber = 1<<29 - 1

// MakeTag membuat tag = field<<3 | wireType.
//
// Error (non-nil) jika:
//   - field < 1 atau field > MaxFieldNumber,
//   - field di rentang 19000..19999 (dicadangkan untuk implementasi protobuf),
//   - wt bukan salah satu dari WireVarint, WireI64, WireLen, WireI32 (group tidak didukung).
func MakeTag(field int32, wt WireType) (uint64, error) {
	// TODO: implementasikan
	return 0, nil
}

// ParseTag memecah tag menjadi nomor field dan wire type.
//
// Error (non-nil) jika nomor field 0 atau > MaxFieldNumber, atau wire type bukan
// 0, 1, 2, atau 5. (Rentang 19000..19999 TIDAK dicek di sini: parser menerimanya.)
func ParseTag(tag uint64) (field int32, wt WireType, err error) {
	// TODO: implementasikan
	return 0, 0, nil
}

// ===== Soal 3 & 4 =====

// User adalah versi Go dari pesan berikut (proto3):
//
//	message User {
//	  int64          id     = 1;
//	  string         name   = 2;
//	  repeated int32 scores = 3; // packed (default proto3)
//	  sint32         delta  = 4; // zigzag
//	  bool           active = 5;
//	  optional int32 age    = 6; // punya presence: nil = tidak diset
//	}
//
// Di proyek nyata struct ini di-generate oleh protoc-gen-go. Di sini kita tulis manual.
type User struct {
	ID     int64
	Name   string
	Scores []int32
	Delta  int32
	Active bool
	Age    *int32

	// Unknown menyimpan field yang tidak dikenal (nomor selain 1..6) apa adanya,
	// byte mentah tag+value, dalam urutan kemunculan. Diisi oleh UnmarshalUser,
	// ditulis ulang di AKHIR oleh MarshalUser.
	Unknown []byte
}

// MarshalUser meng-encode u ke format wire protobuf.
//
//   - Field ditulis berurutan menurut nomor field (1, 2, 3, ...), lalu u.Unknown di akhir.
//   - Field berisi default value (0, "", false, slice kosong) TIDAK ditulis.
//   - Age ditulis jika non-nil, termasuk jika nilainya 0 (itulah gunanya presence).
//   - Scores ditulis packed: satu tag wire type LEN berisi deretan varint.
//   - int32 negatif di-encode sebagai varint 64-bit (10 byte), sint32 pakai zigzag.
func MarshalUser(u User) []byte {
	// TODO: implementasikan
	return nil
}

// UnmarshalUser men-decode b menjadi User.
//
//   - Field skalar yang muncul lebih dari sekali: nilai TERAKHIR yang menang.
//   - Scores harus menerima bentuk packed (LEN) MAUPUN tidak packed (satu varint per elemen),
//     dan menggabungkan (append) semua kemunculan.
//   - Nomor field tak dikenal, atau field dikenal dengan wire type yang tidak cocok,
//     disimpan mentah ke Unknown (tag+value) dan tidak menyebabkan error.
//   - Input rusak (tag/varint/panjang terpotong, wire type tidak valid) → error non-nil.
//   - Input kosong → User{} tanpa error.
func UnmarshalUser(b []byte) (User, error) {
	// TODO: implementasikan
	return User{}, nil
}

// ===== Soal 5 =====

// FieldDef mendeskripsikan satu field di file .proto.
// Type memakai nama tipe protobuf: "int32", "int64", "uint32", "uint64", "bool", "enum",
// "sint32", "sint64", "string", "bytes", "fixed32", "sfixed32", "fixed64", "sfixed64",
// "float", "double", "message".
type FieldDef struct {
	Number int32
	Name   string
	Type   string
}

// Schema adalah satu versi pesan.
type Schema struct {
	Fields          []FieldDef
	ReservedNumbers []int32
	ReservedNames   []string
}

// CheckCompat memeriksa apakah schema baru (next) aman di-deploy terhadap schema lama (old),
// yaitu data lama bisa dibaca kode baru dan sebaliknya. Kembalikan daftar masalah,
// DIURUTKAN dengan sort.Strings. Tidak ada masalah → slice kosong (nil boleh).
//
// Format pesan (persis):
//
//	"field %d (%s) dihapus tanpa reserved"   nomor di old hilang dari next dan tidak ada di next.ReservedNumbers (pakai nama lama)
//	"field %d (%s) tipe berubah %s -> %s"    nomor sama, tipe tidak kompatibel (pakai nama baru; tipe lama -> tipe baru)
//	"field %d (%s) memakai nomor reserved"   field di next memakai nomor yang ada di next.ReservedNumbers
//	"field %d (%s) memakai nama reserved"    field di next memakai nama yang ada di next.ReservedNames
//	"nomor %d dipakai lebih dari satu field" dua field atau lebih di next memakai nomor yang sama (sekali per nomor)
//
// Tipe dianggap kompatibel jika berada di grup yang sama:
//
//	{int32, int64, uint32, uint64, bool, enum}, {sint32, sint64}, {string, bytes},
//	{fixed32, sfixed32}, {fixed64, sfixed64}
//
// Tipe lain hanya kompatibel dengan dirinya sendiri. Mengganti nama field (nomor & tipe sama)
// BUKAN masalah untuk format biner.
func CheckCompat(old, next Schema) []string {
	// TODO: implementasikan
	return nil
}

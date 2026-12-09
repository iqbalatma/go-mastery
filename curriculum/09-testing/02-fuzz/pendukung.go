package fuzzlab

import (
	"encoding/binary"
	"encoding/hex"
	"strings"
)

// File ini berisi kode pendukung untuk soal. Kamu TIDAK perlu mengubahnya.

// ---------- Pemanasan 2: Reverse ----------

// Reverse membalik urutan RUNE di s. Ini implementasi yang BENAR untuk UTF-8 valid.
func Reverse(s string) string {
	r := []rune(s)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return string(r)
}

// VarianReverse berisi implementasi Reverse yang SALAH.
var VarianReverse = map[string]func(string) string{
	"per-byte": func(s string) string {
		b := []byte(s)
		for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
			b[i], b[j] = b[j], b[i]
		}
		return string(b)
	},
	"tukar-ujung-saja": func(s string) string { // hanya menukar rune pertama dan terakhir
		r := []rune(s)
		if len(r) > 1 {
			r[0], r[len(r)-1] = r[len(r)-1], r[0]
		}
		return string(r)
	},
	"buang-spasi-tepi": func(s string) string { return Reverse(strings.TrimSpace(s)) },
	"kosong-jadi-spasi": func(s string) string {
		if s == "" {
			return " "
		}
		return Reverse(s)
	},
}

// ---------- Soal 1: Codec ----------

// Codec mengubah byte menjadi teks dan sebaliknya.
type Codec interface {
	Encode(data []byte) string
	Decode(s string) ([]byte, error)
}

// HexCodec adalah codec hex huruf kecil yang BENAR.
//
// Kontraknya (inilah properti yang harus dicek CekCodec):
//   - Decode(Encode(data)) mengembalikan data yang sama, tanpa error.
//   - len(Encode(data)) == 2*len(data).
//   - Encode hanya menghasilkan karakter '0'-'9' dan 'a'-'f'.
type HexCodec struct{}

func (HexCodec) Encode(data []byte) string       { return hex.EncodeToString(data) }
func (HexCodec) Decode(s string) ([]byte, error) { return hex.DecodeString(s) }

// codecFunc memudahkan membuat varian.
type codecFunc struct {
	enc func([]byte) string
	dec func(string) ([]byte, error)
}

func (c codecFunc) Encode(d []byte) string          { return c.enc(d) }
func (c codecFunc) Decode(s string) ([]byte, error) { return c.dec(s) }

// VarianCodec berisi codec yang melanggar kontrak HexCodec.
var VarianCodec = map[string]Codec{
	"huruf-besar": codecFunc{
		enc: func(d []byte) string { return strings.ToUpper(hex.EncodeToString(d)) },
		dec: hex.DecodeString, // DecodeString menerima huruf besar, jadi roundtrip tetap lolos
	},
	"buang-nol-di-akhir": codecFunc{
		enc: hex.EncodeToString,
		dec: func(s string) ([]byte, error) {
			b, err := hex.DecodeString(s)
			for len(b) > 0 && b[len(b)-1] == 0 {
				b = b[:len(b)-1]
			}
			return b, err
		},
	},
	"tambah-newline": codecFunc{
		enc: func(d []byte) string { return hex.EncodeToString(d) + "\n" },
		dec: func(s string) ([]byte, error) { return hex.DecodeString(strings.TrimSuffix(s, "\n")) },
	},
	"kosong-error": codecFunc{
		enc: hex.EncodeToString,
		dec: func(s string) ([]byte, error) {
			if s == "" {
				return nil, hex.InvalidByteError(0)
			}
			return hex.DecodeString(s)
		},
	},
	"panic-di-ff": codecFunc{
		enc: func(d []byte) string {
			for _, b := range d {
				if b == 0xff {
					panic("encoder: byte 0xff tidak didukung")
				}
			}
			return hex.EncodeToString(d)
		},
		dec: hex.DecodeString,
	},
}

// ---------- Soal 5: TLV ----------

// Record adalah satu entri TLV (type-length-value).
type Record struct {
	Type  byte
	Value []byte
}

// MaxValue adalah panjang Value maksimum yang boleh diterima DecodeTLV.
const MaxValue = 1 << 16

// EncodeTLV menyandikan records: untuk setiap record, 1 byte Type, lalu
// panjang Value sebagai uvarint (encoding/binary), lalu byte Value.
func EncodeTLV(records []Record) []byte {
	var out []byte
	for _, r := range records {
		out = append(out, r.Type)
		out = binary.AppendUvarint(out, uint64(len(r.Value)))
		out = append(out, r.Value...)
	}
	return out
}

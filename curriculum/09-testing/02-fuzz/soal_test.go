package fuzzlab

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"testing"
	"unicode/utf8"
)

// aman menjalankan f dan mengubah panic menjadi kegagalan test biasa,
// supaya satu panic tidak mematikan test lain.
func aman(t *testing.T, apa string, f func()) (ok bool) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s panic: %v", apa, r)
			ok = false
		}
	}()
	f()
	return true
}

func TestPemanasan01CekSort(t *testing.T) {
	tests := []struct {
		nama    string
		in, out []int
		valid   bool
	}{
		{"kosong", nil, nil, true},
		{"kosong vs nil", []int{}, nil, true},
		{"satu", []int{5}, []int{5}, true},
		{"terurut", []int{3, 1, 2}, []int{1, 2, 3}, true},
		{"duplikat", []int{2, 1, 2}, []int{1, 2, 2}, true},
		{"negatif", []int{0, -5, 3}, []int{-5, 0, 3}, true},
		{"tidak urut", []int{3, 1, 2}, []int{1, 3, 2}, false},
		{"urut turun", []int{1, 2}, []int{2, 1}, false},
		{"elemen hilang", []int{3, 1, 2}, []int{1, 2}, false},
		{"elemen tambahan", []int{1, 2}, []int{1, 2, 3}, false},
		{"elemen diganti", []int{3, 1, 2}, []int{1, 2, 4}, false},
		{"jumlah duplikat beda", []int{1, 2, 2}, []int{1, 1, 2}, false},
		{"out kosong", []int{1}, nil, false},
		{"duplikat urut tapi bukan permutasi", []int{1, 2, 3}, []int{1, 1, 3}, false},
	}
	for _, tc := range tests {
		t.Run(tc.nama, func(t *testing.T) {
			in, out := slices.Clone(tc.in), slices.Clone(tc.out)
			var err error
			aman(t, "CekSort", func() { err = CekSort(in, out) })
			if (err == nil) != tc.valid {
				t.Errorf("CekSort(%v, %v) = %v; seharusnya valid=%v", tc.in, tc.out, err, tc.valid)
			}
			if !slices.Equal(in, tc.in) || !slices.Equal(out, tc.out) {
				t.Error("CekSort tidak boleh mengubah in atau out")
			}
		})
	}
}

func TestPemanasan02SeedReverse(t *testing.T) {
	seeds := SeedReverse()
	if len(seeds) == 0 {
		t.Fatal("SeedReverse mengembalikan corpus kosong")
	}
	for _, s := range seeds {
		if !utf8.ValidString(s) {
			t.Errorf("seed %q bukan UTF-8 valid", s)
		}
	}
	for nama, f := range VarianReverse {
		ketahuan := false
		for _, s := range seeds {
			if f(s) != Reverse(s) {
				ketahuan = true
				break
			}
		}
		if !ketahuan {
			t.Errorf("varian %q lolos dari semua seed; tambahkan seed yang menangkapnya", nama)
		}
	}
}

var dataCodec = [][]byte{
	nil, {}, {0}, {1, 2, 3}, []byte("halo"), {0xab, 0x00}, {0xff}, {0x10, 0xff, 0x20},
	{0xde, 0xad, 0xbe, 0xef},
}

func TestSoal01CekCodec(t *testing.T) {
	t.Run("codec benar", func(t *testing.T) {
		for _, d := range dataCodec {
			var err error
			if !aman(t, "CekCodec", func() { err = CekCodec(HexCodec{}, d) }) {
				continue
			}
			if err != nil {
				t.Errorf("CekCodec(HexCodec, %x) = %v; codec yang benar harus lolos", d, err)
			}
		}
	})
	for nama, c := range VarianCodec {
		t.Run(nama, func(t *testing.T) {
			ketahuan := false
			for _, d := range dataCodec {
				var err error
				if !aman(t, "CekCodec (panic dari codec harus diubah jadi error)", func() { err = CekCodec(c, d) }) {
					return
				}
				if err != nil {
					ketahuan = true
				}
			}
			if !ketahuan {
				t.Errorf("CekCodec tidak menangkap varian %q di data mana pun", nama)
			}
		})
	}
}

func TestSoal02Minimize(t *testing.T) {
	tests := []struct {
		nama  string
		input string
		gagal func([]byte) bool
		want  string // jika tidak kosong: hasil yang diharapkan persis
	}{
		{"satu byte pemicu", "aaaaXbbbb", func(b []byte) bool { return bytes.IndexByte(b, 'X') >= 0 }, "X"},
		{"x lalu y", "..x..x..y..", func(b []byte) bool {
			i := bytes.IndexByte(b, 'x')
			return i >= 0 && bytes.IndexByte(b[i+1:], 'y') >= 0
		}, "xy"},
		{"panjang >= 3", "abcdefgh", func(b []byte) bool { return len(b) >= 3 }, ""},
		{"jumlah nol genap >= 4", "0a0b0c0d0e", func(b []byte) bool { return bytes.Count(b, []byte("0")) >= 4 }, "0000"},
		{"substring persis", "zzBUGzz", func(b []byte) bool { return bytes.Contains(b, []byte("BUG")) }, "BUG"},
		{"sudah minimal", "Q", func(b []byte) bool { return bytes.Equal(b, []byte("Q")) }, "Q"},
		{"kosong pun gagal", "abc", func(b []byte) bool { return true }, ""},
	}
	for _, tc := range tests {
		t.Run(tc.nama, func(t *testing.T) {
			in := []byte(tc.input)
			var got []byte
			if !aman(t, "Minimize", func() { got = Minimize(in, tc.gagal) }) {
				return
			}
			if string(in) != tc.input {
				t.Fatalf("Minimize mengubah input menjadi %q", in)
			}
			if !tc.gagal(got) {
				t.Fatalf("hasil %q tidak lagi memicu kegagalan", got)
			}
			if tc.want != "" && string(got) != tc.want {
				t.Errorf("Minimize(%q) = %q, mau %q", tc.input, got, tc.want)
			}
			if tc.nama == "panjang >= 3" && len(got) != 3 {
				t.Errorf("Minimize(%q) = %q, mau panjang 3", tc.input, got)
			}
			if tc.nama == "kosong pun gagal" && len(got) != 0 {
				t.Errorf("Minimize(%q) = %q, mau kosong", tc.input, got)
			}
			for i := range got {
				kurang := slices.Delete(slices.Clone(got), i, i+1)
				if tc.gagal(kurang) {
					t.Errorf("hasil %q belum 1-minimal: menghapus byte ke-%d (%q) masih gagal", got, i, kurang)
					break
				}
			}
			// subsequence
			j := 0
			for i := 0; i < len(in) && j < len(got); i++ {
				if in[i] == got[j] {
					j++
				}
			}
			if j != len(got) {
				t.Errorf("hasil %q bukan subsequence dari input %q", got, tc.input)
			}
		})
	}
}

func FuzzSoal03ParseUint8(f *testing.F) {
	for _, s := range []string{"", "0", "7", "255", "256", "007", "00000000000000000000255",
		"+1", "-0", "1_0", " 1", "1 ", "a", "٣", "1000", "99999999999999999999"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		var got uint8
		var err error
		if !aman(t, "ParseUint8", func() { got, err = ParseUint8(s) }) {
			return
		}
		want, werr := strconv.ParseUint(s, 10, 8)
		if (err != nil) != (werr != nil) {
			t.Fatalf("ParseUint8(%q) error = %v, strconv error = %v", s, err, werr)
		}
		if err == nil && uint64(got) != want {
			t.Fatalf("ParseUint8(%q) = %d, strconv = %d", s, got, want)
		}
	})
}

func FuzzSoal04KV(f *testing.F) {
	f.Add("a", "1", "b", "2")
	f.Add("k;", "v=", `\`, "")
	f.Add("", "", "x", "y=z;")
	f.Add("sama", "1", "sama", "2")
	f.Add(`a\;b`, `\\=`, "=", ";")
	f.Fuzz(func(t *testing.T, k1, v1, k2, v2 string) {
		// Properti 1: roundtrip dari map.
		m := map[string]string{k1: v1, k2: v2}
		var s string
		var got map[string]string
		var err error
		if !aman(t, "FormatKV/ParseKV", func() { s = FormatKV(m); got, err = ParseKV(s) }) {
			return
		}
		if err != nil {
			t.Fatalf("ParseKV(FormatKV(%q)) error: %v (teks: %q)", m, err, s)
		}
		if !maps.Equal(got, m) {
			t.Fatalf("roundtrip gagal: map %q → teks %q → map %q", m, s, got)
		}
		if again := FormatKV(got); again != s {
			t.Fatalf("FormatKV tidak deterministik: %q vs %q", s, again)
		}

		// Properti 2: teks sembarang (k1 dipakai sebagai input mentah).
		var m2 map[string]string
		if !aman(t, "ParseKV(teks sembarang)", func() { m2, err = ParseKV(k1) }) {
			return
		}
		if err != nil {
			return // teks tidak valid boleh ditolak
		}
		if m2 == nil {
			t.Fatalf("ParseKV(%q) sukses tapi mengembalikan map nil", k1)
		}
		var m3 map[string]string
		aman(t, "ParseKV", func() { m3, err = ParseKV(FormatKV(m2)) })
		if err != nil || !maps.Equal(m2, m3) {
			t.Fatalf("ParseKV(%q) = %q, tapi format ulangnya tidak stabil: %q, err %v", k1, m2, m3, err)
		}
	})
}

func FuzzSoal05TLV(f *testing.F) {
	valid := EncodeTLV([]Record{{1, []byte("halo")}, {2, nil}, {255, bytes.Repeat([]byte{7}, 200)}})
	f.Add(valid, byte(1), []byte("abc"))
	f.Add([]byte{}, byte(0), []byte{})
	f.Add([]byte{1}, byte(9), []byte{0})                                              // panjang hilang
	f.Add([]byte{1, 5, 'a', 'b'}, byte(3), []byte("x"))                               // value terpotong
	f.Add(binary.AppendUvarint([]byte{1}, 1<<62), byte(4), []byte(nil))               // klaim 2^62 byte
	f.Add(binary.AppendUvarint([]byte{1}, MaxValue+1), byte(5), []byte("y"))          // melebihi MaxValue
	f.Add(append([]byte{1}, bytes.Repeat([]byte{0xff}, 11)...), byte(6), []byte("z")) // varint overflow
	f.Fuzz(func(t *testing.T, raw []byte, typ byte, val []byte) {
		// Properti 1: input sembarang tidak boleh panic; jika sukses, konsisten.
		var recs []Record
		var err error
		if !aman(t, fmt.Sprintf("DecodeTLV(%x)", raw), func() { recs, err = DecodeTLV(raw) }) {
			return
		}
		if err == nil {
			total := 0
			for _, r := range recs {
				if len(r.Value) > MaxValue {
					t.Fatalf("record dengan Value %d byte diterima (> MaxValue)", len(r.Value))
				}
				total += 2 + len(r.Value)
			}
			if total > len(raw) {
				t.Fatalf("DecodeTLV(%x) menghasilkan record lebih banyak dari isi input", raw)
			}
			again, err2 := DecodeTLV(EncodeTLV(recs))
			if err2 != nil || len(again) != len(recs) {
				t.Fatalf("decode → encode → decode tidak stabil: %v", err2)
			}
		}

		// Properti 2: roundtrip dari record.
		want := []Record{{typ, val}, {typ ^ 0xff, bytes.Repeat(val, 3)}}
		enc := EncodeTLV(want)
		var got []Record
		if !aman(t, "DecodeTLV", func() { got, err = DecodeTLV(enc) }) {
			return
		}
		if err != nil {
			t.Fatalf("DecodeTLV(EncodeTLV(%v)) error: %v", want, err)
		}
		if len(got) != len(want) {
			t.Fatalf("roundtrip: dapat %d record, mau %d", len(got), len(want))
		}
		for i := range want {
			if got[i].Type != want[i].Type || !bytes.Equal(got[i].Value, want[i].Value) {
				t.Fatalf("roundtrip record %d: dapat %v, mau %v", i, got[i], want[i])
			}
		}
		// Value harus salinan.
		for i := range enc {
			enc[i] ^= 0xff
		}
		for i := range want {
			if !bytes.Equal(got[i].Value, want[i].Value) {
				t.Fatal("Value masih berbagi memori dengan input; salin byte-nya")
			}
		}
	})
}

package protobuflab

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func hx(b []byte) string { return fmt.Sprintf("% x", b) }

func TestPemanasan01EncodeVarint(t *testing.T) {
	cases := []struct {
		in   uint64
		want []byte
	}{
		{0, []byte{0x00}},
		{1, []byte{0x01}},
		{127, []byte{0x7f}},
		{128, []byte{0x80, 0x01}},
		{150, []byte{0x96, 0x01}},
		{300, []byte{0xac, 0x02}},
		{16384, []byte{0x80, 0x80, 0x01}},
		{1 << 63, []byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01}},
		{math.MaxUint64, []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}},
	}
	for _, c := range cases {
		if got := EncodeVarint(c.in); !bytes.Equal(got, c.want) {
			t.Errorf("EncodeVarint(%d) = [%s], mau [%s]", c.in, hx(got), hx(c.want))
		}
	}
	for v := uint64(1); v < 1<<40; v = v*3 + 1 {
		if got, want := EncodeVarint(v), protowire.AppendVarint(nil, v); !bytes.Equal(got, want) {
			t.Fatalf("EncodeVarint(%d) = [%s], mau [%s]", v, hx(got), hx(want))
		}
	}
}

func TestPemanasan02ZigZag(t *testing.T) {
	cases := []struct {
		in   int64
		want uint64
	}{
		{0, 0}, {-1, 1}, {1, 2}, {-2, 3}, {2, 4}, {-64, 127}, {64, 128},
		{math.MaxInt64, math.MaxUint64 - 1}, {math.MinInt64, math.MaxUint64},
	}
	for _, c := range cases {
		if got := ZigZagEncode(c.in); got != c.want {
			t.Errorf("ZigZagEncode(%d) = %d, mau %d", c.in, got, c.want)
		}
		if got := ZigZagDecode(c.want); got != c.in {
			t.Errorf("ZigZagDecode(%d) = %d, mau %d", c.want, got, c.in)
		}
	}
}

func TestSoal01DecodeVarint(t *testing.T) {
	ok := []struct {
		in    []byte
		v     uint64
		nUsed int
	}{
		{[]byte{0x00}, 0, 1},
		{[]byte{0x96, 0x01}, 150, 2},
		{[]byte{0xac, 0x02, 0xff, 0xff}, 300, 2}, // byte setelahnya diabaikan
		{[]byte{0x80, 0x00}, 0, 2},               // tidak minimal tapi sah
		{[]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}, math.MaxUint64, 10},
	}
	for _, c := range ok {
		v, n, err := DecodeVarint(c.in)
		if err != nil || v != c.v || n != c.nUsed {
			t.Errorf("DecodeVarint([%s]) = (%d, %d, %v), mau (%d, %d, nil)", hx(c.in), v, n, err, c.v, c.nUsed)
		}
	}
	bad := []struct {
		in   []byte
		want error
	}{
		{nil, ErrTruncated},
		{[]byte{0x80}, ErrTruncated},
		{[]byte{0x96, 0x81}, ErrTruncated},
		{[]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x02}, ErrOverflow},
		{[]byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01}, ErrOverflow},
	}
	for _, c := range bad {
		v, n, err := DecodeVarint(c.in)
		if !errors.Is(err, c.want) || v != 0 || n != 0 {
			t.Errorf("DecodeVarint([%s]) = (%d, %d, %v), mau (0, 0, %v)", hx(c.in), v, n, err, c.want)
		}
	}
	for v := uint64(1); v < 1<<62; v = v*7 + 3 {
		b := protowire.AppendVarint(nil, v)
		got, n, err := DecodeVarint(b)
		if err != nil || got != v || n != len(b) {
			t.Fatalf("DecodeVarint([%s]) = (%d, %d, %v), mau (%d, %d, nil)", hx(b), got, n, err, v, len(b))
		}
	}
}

func TestSoal02Tag(t *testing.T) {
	good := []struct {
		field int32
		wt    WireType
		tag   uint64
	}{
		{1, WireVarint, 0x08},
		{2, WireLen, 0x12},
		{3, WireLen, 0x1a},
		{15, WireI32, 0x7d},
		{16, WireVarint, 0x80},
		{4, WireI64, 0x21},
		{MaxFieldNumber, WireLen, uint64(MaxFieldNumber)<<3 | 2},
	}
	for _, c := range good {
		tag, err := MakeTag(c.field, c.wt)
		if err != nil || tag != c.tag {
			t.Errorf("MakeTag(%d, %d) = (%#x, %v), mau (%#x, nil)", c.field, c.wt, tag, err, c.tag)
		}
		f, wt, err := ParseTag(c.tag)
		if err != nil || f != c.field || wt != c.wt {
			t.Errorf("ParseTag(%#x) = (%d, %d, %v), mau (%d, %d, nil)", c.tag, f, wt, err, c.field, c.wt)
		}
	}
	badMake := []struct {
		field int32
		wt    WireType
	}{
		{0, WireVarint}, {-1, WireVarint}, {MaxFieldNumber + 1, WireVarint},
		{19000, WireVarint}, {19999, WireLen},
		{1, WireStartGroup}, {1, WireEndGroup}, {1, 6}, {1, 7},
	}
	for _, c := range badMake {
		if _, err := MakeTag(c.field, c.wt); err == nil {
			t.Errorf("MakeTag(%d, %d) harus error", c.field, c.wt)
		}
	}
	if _, err := MakeTag(18999, WireVarint); err != nil {
		t.Errorf("MakeTag(18999) seharusnya sah: %v", err)
	}
	if f, _, err := ParseTag(19000<<3 | 0); err != nil || f != 19000 {
		t.Errorf("ParseTag untuk field 19000 harus sukses (parser menerimanya), dapat (%d, %v)", f, err)
	}
	for _, tag := range []uint64{0x00, 0x02, 0x0b, 0x0c, 0x0e, 0x0f, uint64(MaxFieldNumber+1) << 3, math.MaxUint64} {
		if _, _, err := ParseTag(tag); err == nil {
			t.Errorf("ParseTag(%#x) harus error", tag)
		}
	}
}

func i32(v int32) *int32 { return &v }

func TestSoal03MarshalUser(t *testing.T) {
	cases := []struct {
		name string
		in   User
		want string
	}{
		{"kosong", User{}, ""},
		{"lengkap (dicek dengan proto.Marshal asli)", User{ID: 42, Name: "Budi", Scores: []int32{90, 75, 100}, Delta: -3, Active: true, Age: i32(0)},
			"08 2a 12 04 42 75 64 69 1a 03 5a 4b 64 20 05 28 01 30 00"},
		{"hanya id", User{ID: 150}, "08 96 01"},
		{"default tidak ditulis", User{ID: 0, Name: "", Scores: []int32{}, Delta: 0, Active: false}, ""},
		{"age diset 30", User{Age: i32(30)}, "30 1e"},
		{"int32 negatif = 10 byte", User{Scores: []int32{-1}}, "1a 0a ff ff ff ff ff ff ff ff ff 01"},
		{"sint32 negatif kecil", User{Delta: -1}, "20 01"},
		{"int64 negatif", User{ID: -2}, "08 fe ff ff ff ff ff ff ff ff 01"},
		{"unknown di akhir", User{ID: 1, Unknown: []byte{0xba, 0x06, 0x01, 0x78}}, "08 01 ba 06 01 78"},
	}
	for _, c := range cases {
		got := MarshalUser(c.in)
		if hx(got) != c.want {
			t.Errorf("%s: MarshalUser(%+v)\n dapat [%s]\n  mau [%s]", c.name, c.in, hx(got), c.want)
		}
	}
	long := make([]byte, 200)
	for i := range long {
		long[i] = 'a'
	}
	got := MarshalUser(User{Name: string(long)})
	if len(got) < 3 || hx(got[:3]) != "12 c8 01" || len(got) != 203 {
		t.Errorf("string 200 byte: panjang harus di-encode sebagai varint 2 byte (12 c8 01 ...), dapat %d byte", len(got))
	}
}

func TestSoal04UnmarshalUser(t *testing.T) {
	full := User{ID: 42, Name: "Budi", Scores: []int32{90, 75, 100}, Delta: -3, Active: true, Age: i32(0)}
	b := []byte{0x08, 0x2a, 0x12, 0x04, 'B', 'u', 'd', 'i', 0x1a, 0x03, 0x5a, 0x4b, 0x64, 0x20, 0x05, 0x28, 0x01, 0x30, 0x00}
	got, err := UnmarshalUser(b)
	if err != nil || !reflect.DeepEqual(got, full) {
		t.Errorf("UnmarshalUser(lengkap) = (%+v, %v), mau %+v", got, err, full)
	}
	if got.Age == nil {
		t.Error("age=0 yang dikirim harus terbaca sebagai non-nil (presence)")
	}

	if got, err := UnmarshalUser(nil); err != nil || !reflect.DeepEqual(got, User{}) {
		t.Errorf("UnmarshalUser(nil) = (%+v, %v), mau User{}", got, err)
	}

	t.Run("scores tidak packed + packed digabung", func(t *testing.T) {
		var b []byte
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, 7)
		b = protowire.AppendTag(b, 3, protowire.BytesType)
		b = protowire.AppendBytes(b, []byte{0x08, 0x09})
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(math.MaxUint64)) // -1 sebagai int32
		got, err := UnmarshalUser(b)
		if err != nil || !reflect.DeepEqual(got.Scores, []int32{7, 8, 9, -1}) {
			t.Errorf("Scores = %v (err %v), mau [7 8 9 -1]", got.Scores, err)
		}
	})

	t.Run("last wins", func(t *testing.T) {
		var b []byte
		b = protowire.AppendTag(b, 2, protowire.BytesType)
		b = protowire.AppendString(b, "lama")
		b = protowire.AppendTag(b, 1, protowire.VarintType)
		b = protowire.AppendVarint(b, 1)
		b = protowire.AppendTag(b, 2, protowire.BytesType)
		b = protowire.AppendString(b, "baru")
		b = protowire.AppendTag(b, 4, protowire.VarintType)
		b = protowire.AppendVarint(b, protowire.EncodeZigZag(-100))
		got, err := UnmarshalUser(b)
		if err != nil || got.Name != "baru" || got.ID != 1 || got.Delta != -100 {
			t.Errorf("dapat %+v (err %v), mau Name=baru ID=1 Delta=-100", got, err)
		}
	})

	t.Run("unknown field disimpan & round-trip", func(t *testing.T) {
		var b []byte
		b = protowire.AppendTag(b, 1, protowire.VarintType)
		b = protowire.AppendVarint(b, 5)
		var unk []byte
		unk = protowire.AppendTag(unk, 99, protowire.BytesType)
		unk = protowire.AppendString(unk, "dari versi baru")
		unk = protowire.AppendTag(unk, 7, protowire.Fixed32Type)
		unk = protowire.AppendFixed32(unk, 0xdeadbeef)
		unk = protowire.AppendTag(unk, 2, protowire.VarintType) // nomor dikenal, wire type salah
		unk = protowire.AppendVarint(unk, 3)
		unk = protowire.AppendTag(unk, 8, protowire.Fixed64Type)
		unk = protowire.AppendFixed64(unk, 1)
		b = append(b, unk...)
		got, err := UnmarshalUser(b)
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		if got.ID != 5 || got.Name != "" || !bytes.Equal(got.Unknown, unk) {
			t.Fatalf("dapat ID=%d Name=%q Unknown=[%s]\nmau ID=5 Name=\"\" Unknown=[%s]", got.ID, got.Name, hx(got.Unknown), hx(unk))
		}
		if again := MarshalUser(got); !bytes.Equal(again, b) {
			t.Errorf("round-trip mengubah data:\n dapat [%s]\n  mau [%s]", hx(again), hx(b))
		}
	})

	t.Run("round-trip", func(t *testing.T) {
		users := []User{
			{},
			{ID: -1, Name: "Ani ✓", Scores: []int32{0, -5, math.MaxInt32, math.MinInt32}, Delta: math.MinInt32, Age: i32(-7)},
			{Delta: math.MaxInt32, Active: true},
		}
		for _, u := range users {
			got, err := UnmarshalUser(MarshalUser(u))
			if err != nil || !reflect.DeepEqual(got, u) {
				t.Errorf("round-trip %+v → %+v (err %v)", u, got, err)
			}
		}
	})

	t.Run("input rusak", func(t *testing.T) {
		bad := map[string][]byte{
			"tag terpotong":         {0x80},
			"varint terpotong":      {0x08, 0x96},
			"panjang melebihi data": {0x12, 0x05, 'a', 'b'},
			"packed terpotong":      {0x1a, 0x02, 0x96, 0x81},
			"wire type 6":           {0x0e, 0x01},
			"field nomor 0":         {0x00, 0x01},
			"unknown terpotong":     {0xba, 0x06, 0x05, 0x01},
		}
		for name, in := range bad {
			if _, err := UnmarshalUser(in); err == nil {
				t.Errorf("%s: UnmarshalUser([%s]) harus error", name, hx(in))
			}
		}
	})
}

func sameList(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

func TestSoal05CheckCompat(t *testing.T) {
	v1 := Schema{Fields: []FieldDef{
		{1, "id", "int64"},
		{2, "name", "string"},
		{3, "email", "string"},
		{4, "delta", "sint32"},
		{5, "score", "double"},
	}}
	clone := func(s Schema) Schema {
		return Schema{
			Fields:          append([]FieldDef(nil), s.Fields...),
			ReservedNumbers: append([]int32(nil), s.ReservedNumbers...),
			ReservedNames:   append([]string(nil), s.ReservedNames...),
		}
	}

	cases := []struct {
		name string
		next func() Schema
		want []string
	}{
		{"identik", func() Schema { return clone(v1) }, nil},
		{"tambah field baru", func() Schema {
			s := clone(v1)
			s.Fields = append(s.Fields, FieldDef{6, "phone", "string"})
			return s
		}, nil},
		{"rename saja aman", func() Schema {
			s := clone(v1)
			s.Fields[1].Name = "full_name"
			return s
		}, nil},
		{"hapus dengan reserved", func() Schema {
			s := clone(v1)
			s.Fields = append(s.Fields[:2:2], s.Fields[3:]...)
			s.ReservedNumbers = []int32{3}
			s.ReservedNames = []string{"email"}
			return s
		}, nil},
		{"hapus tanpa reserved", func() Schema {
			s := clone(v1)
			s.Fields = append(s.Fields[:2:2], s.Fields[3:]...)
			return s
		}, []string{"field 3 (email) dihapus tanpa reserved"}},
		{"tipe kompatibel", func() Schema {
			s := clone(v1)
			s.Fields[0].Type = "uint64"
			s.Fields[1].Type = "bytes"
			s.Fields[3].Type = "sint64"
			return s
		}, nil},
		{"tipe tidak kompatibel", func() Schema {
			s := clone(v1)
			s.Fields[0].Type = "string"
			s.Fields[3].Type = "int32"
			s.Fields[4].Type = "float"
			return s
		}, []string{
			"field 1 (id) tipe berubah int64 -> string",
			"field 4 (delta) tipe berubah sint32 -> int32",
			"field 5 (score) tipe berubah double -> float",
		}},
		{"nomor dipakai ulang", func() Schema {
			s := clone(v1)
			s.Fields[2] = FieldDef{3, "is_admin", "bool"}
			return s
		}, []string{"field 3 (is_admin) tipe berubah string -> bool"}},
		{"pakai nomor/nama reserved", func() Schema {
			s := clone(v1)
			s.ReservedNumbers = []int32{9, 10}
			s.ReservedNames = []string{"legacy"}
			s.Fields = append(s.Fields, FieldDef{10, "nickname", "string"}, FieldDef{11, "legacy", "bool"})
			return s
		}, []string{
			"field 10 (nickname) memakai nomor reserved",
			"field 11 (legacy) memakai nama reserved",
		}},
		{"nomor ganda", func() Schema {
			s := clone(v1)
			s.Fields = append(s.Fields, FieldDef{6, "a", "string"}, FieldDef{6, "b", "string"}, FieldDef{6, "c", "string"})
			return s
		}, []string{"nomor 6 dipakai lebih dari satu field"}},
		{"kombinasi", func() Schema {
			s := clone(v1)
			s.Fields = []FieldDef{{1, "id", "string"}, {2, "name", "string"}}
			s.ReservedNumbers = []int32{3}
			return s
		}, []string{
			"field 1 (id) tipe berubah int64 -> string",
			"field 4 (delta) dihapus tanpa reserved",
			"field 5 (score) dihapus tanpa reserved",
		}},
	}
	for _, c := range cases {
		got := CheckCompat(v1, c.next())
		if !sameList(got, c.want) {
			t.Errorf("%s:\n dapat %q\n  mau %q", c.name, got, c.want)
		}
	}
}

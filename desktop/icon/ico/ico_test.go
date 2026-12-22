package ico

import (
	"encoding/binary"
	"reflect"
	"testing"
)

func buildICO(entries ...struct {
	w, h byte
	data string
}) []byte {
	out := make([]byte, 6+16*len(entries))
	binary.LittleEndian.PutUint16(out[2:4], 1)
	binary.LittleEndian.PutUint16(out[4:6], uint16(len(entries)))
	payload := 6 + 16*len(entries)
	for i, e := range entries {
		entry := out[6+16*i : 6+16*(i+1)]
		entry[0] = e.w
		entry[1] = e.h
		binary.LittleEndian.PutUint16(entry[4:6], 1)
		binary.LittleEndian.PutUint16(entry[6:8], 32)
		binary.LittleEndian.PutUint32(entry[8:12], uint32(len(e.data)))
		binary.LittleEndian.PutUint32(entry[12:16], uint32(payload))
		out = append(out, e.data...)
		payload += len(e.data)
	}
	return out
}

func TestSelect(t *testing.T) {
	type entry = struct {
		w, h byte
		data string
	}
	icon := buildICO(
		entry{16, 16, "small"},
		entry{32, 32, "big"},
		entry{0, 0, "largest"},
	)

	for _, tc := range []struct {
		size int
		want string
	}{
		{16, "small"},
		{32, "big"},
		{24, "big"},
		{48, "largest"},
		{512, "largest"},
		{0, "big"},
	} {
		got, err := Select(icon, tc.size)
		if err != nil {
			t.Fatalf("Select(size=%d): %v", tc.size, err)
		}
		if string(got) != tc.want {
			t.Errorf("Select(size=%d) = %q, want %q", tc.size, string(got), tc.want)
		}
	}
}

func TestSelectFallsBackToLargestSmaller(t *testing.T) {
	icon := buildICO(
		struct {
			w, h byte
			data string
		}{16, 16, "a"},
		struct {
			w, h byte
			data string
		}{32, 32, "b"},
	)
	got, err := Select(icon, 256)
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if string(got) != "b" {
		t.Errorf("Select = %q, want b", got)
	}
}

func TestSelectPreservesPayloadBytes(t *testing.T) {
	icon := buildICO(
		struct {
			w, h byte
			data string
		}{32, 32, "\x00\x01\x02\xff"},
	)
	got, err := Select(icon, 32)
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	want := []byte{0x00, 0x01, 0x02, 0xff}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Select = %v, want %v", got, want)
	}
}

func TestSelectRejectsMalformed(t *testing.T) {
	valid := buildICO(struct {
		w, h byte
		data string
	}{16, 16, "x"})

	badHeader := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint16(badHeader[2:4], 2)
	badOffset := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint32(badOffset[6+12:6+16], uint32(len(valid)+1))
	badSize := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint32(badSize[6+8:6+12], uint32(len(valid)))

	for name, data := range map[string][]byte{
		"short":      []byte{0, 0, 1},
		"not icon":   badHeader,
		"truncated":  valid[:10],
		"bad offset": badOffset,
		"bad size":   badSize,
		"no images":  {0, 0, 1, 0, 0, 0},
		"reserved":   {1, 0, 1, 0, 1, 0},
	} {
		if _, err := Select(data, 16); err == nil {
			t.Errorf("Select(%s) succeeded, want error", name)
		}
	}
}

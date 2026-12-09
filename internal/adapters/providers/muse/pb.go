package muse

import "errors"

// Minimal protobuf wire writer/reader mirroring the reference codec
// (PbWriter/PbField): varint and length-delimited fields only on
// write; decode also skips fixed32/fixed64 unknown fields.

var errPB = errors.New("muse: protobuf decode failed")

type pbWriter struct{ buf []byte }

func (w *pbWriter) varint(v uint64) {
	for v > 0x7f {
		w.buf = append(w.buf, byte(v&0x7f)|0x80)
		v >>= 7
	}
	w.buf = append(w.buf, byte(v))
}

func (w *pbWriter) tag(field, wire uint32) {
	w.varint(uint64(field<<3 | wire))
}

func (w *pbWriter) uint(field uint32, v uint64) *pbWriter {
	w.tag(field, 0)
	w.varint(v)
	return w
}

func (w *pbWriter) bool(field uint32, v bool) *pbWriter {
	u := uint64(0)
	if v {
		u = 1
	}
	return w.uint(field, u)
}

func (w *pbWriter) bytes(field uint32, v []byte) *pbWriter {
	w.tag(field, 2)
	w.varint(uint64(len(v)))
	w.buf = append(w.buf, v...)
	return w
}

func (w *pbWriter) string(field uint32, v string) *pbWriter {
	return w.bytes(field, []byte(v))
}

func (w *pbWriter) finish() []byte { return w.buf }

type pbField struct {
	field  int
	num    uint64
	data   []byte
	hasNum bool
}

func readVarint(buf []byte, pos *int) (uint64, error) {
	var v uint64
	var shift uint
	for {
		if *pos >= len(buf) || shift > 63 {
			return 0, errPB
		}
		b := buf[*pos]
		*pos++
		v |= uint64(b&0x7f) << shift
		if b&0x80 == 0 {
			return v, nil
		}
		shift += 7
	}
}

func pbDecode(buf []byte) ([]pbField, error) {
	var out []pbField
	pos := 0
	for pos < len(buf) {
		key, err := readVarint(buf, &pos)
		if err != nil {
			return nil, err
		}
		field := int(key >> 3)
		wire := key & 7
		if field == 0 {
			return nil, errPB
		}
		switch wire {
		case 0:
			v, err := readVarint(buf, &pos)
			if err != nil {
				return nil, err
			}
			out = append(out, pbField{field: field, num: v, hasNum: true})
		case 2:
			l, err := readVarint(buf, &pos)
			if err != nil {
				return nil, err
			}
			if pos+int(l) > len(buf) {
				return nil, errPB
			}
			out = append(out, pbField{field: field, data: buf[pos : pos+int(l)]})
			pos += int(l)
		case 1:
			pos += 8
			if pos > len(buf) {
				pos = len(buf)
			}
		case 5:
			pos += 4
			if pos > len(buf) {
				pos = len(buf)
			}
		default:
			return nil, errPB
		}
	}
	return out, nil
}

func pbGet(fields []pbField, n int) *pbField {
	for i := range fields {
		if fields[i].field == n {
			return &fields[i]
		}
	}
	return nil
}

func pbUint(fields []pbField, n int, def uint64) uint64 {
	if f := pbGet(fields, n); f != nil && f.hasNum {
		return f.num
	}
	return def
}

func pbBytes(fields []pbField, n int) []byte {
	if f := pbGet(fields, n); f != nil {
		return f.data
	}
	return nil
}

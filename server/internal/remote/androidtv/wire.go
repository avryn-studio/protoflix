package androidtv

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
)

// The service speaks protocol buffers, each message after its length. Only a few fields matter here: they are
// written and read by hand rather than with a library.

// maxMessage bounds what is read from a TV.
const maxMessage = 64 << 10

var errWire = errors.New("androidtv: unreadable message")

// msg builds a message.
type msg []byte

func (m msg) num(field int, v uint64) msg {
	return msg(binary.AppendUvarint(binary.AppendUvarint(m, uint64(field)<<3), v))
}

func (m msg) bytes(field int, b []byte) msg {
	m = msg(binary.AppendUvarint(binary.AppendUvarint(m, uint64(field)<<3|2), uint64(len(b))))
	return append(m, b...)
}

func (m msg) str(field int, s string) msg { return m.bytes(field, []byte(s)) }

// fields is a message read: for each field its last value.
type fields struct {
	nums map[int]uint64
	subs map[int][]byte
}

func (f fields) has(field int) bool {
	_, num := f.nums[field]
	_, sub := f.subs[field]
	return num || sub
}

// sub reads the message held in field; an empty one when absent or unreadable.
func (f fields) sub(field int) fields {
	out, _ := parse(f.subs[field])
	return out
}

func parse(b []byte) (fields, error) {
	f := fields{nums: map[int]uint64{}, subs: map[int][]byte{}}
	for len(b) > 0 {
		key, n := binary.Uvarint(b)
		if n <= 0 || key>>3 == 0 || key>>3 > 1<<29 {
			return f, errWire
		}
		b = b[n:]
		field := int(key >> 3) //nolint:gosec // bounded above
		switch key & 7 {
		case 0:
			v, n := binary.Uvarint(b)
			if n <= 0 {
				return f, errWire
			}
			f.nums[field], b = v, b[n:]
		case 1, 5:
			size := 8
			if key&7 == 5 {
				size = 4
			}
			if len(b) < size {
				return f, errWire
			}
			b = b[size:]
		case 2:
			l, n := binary.Uvarint(b)
			if n <= 0 || l > uint64(len(b)-n) {
				return f, errWire
			}
			end := n + int(l) //nolint:gosec // bounded by len(b)
			f.subs[field], b = b[n:end], b[end:]
		default:
			return f, errWire
		}
	}
	return f, nil
}

func writeMsg(w io.Writer, m msg) error {
	_, err := w.Write(append(binary.AppendUvarint(nil, uint64(len(m))), m...))
	return err
}

func readMsg(r *bufio.Reader) (fields, error) {
	size, err := binary.ReadUvarint(r)
	if err != nil {
		return fields{}, err
	}
	if size > maxMessage {
		return fields{}, errWire
	}
	b := make([]byte, size)
	if _, err := io.ReadFull(r, b); err != nil {
		return fields{}, err
	}
	return parse(b)
}

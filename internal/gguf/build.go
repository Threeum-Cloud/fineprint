package gguf

import (
	"bytes"
	"encoding/binary"
	"sort"
)

// Builder writes small, valid GGUF files. Fineprint uses it for seeded-fault
// fixtures and the demo; it is not meant for real models.
type Builder struct {
	KV      map[string]any
	Tensors []Tensor
	// Trailing bytes appended after the last tensor (to seed that fault).
	Trailing []byte
}

// Bytes encodes the file. Supported KV value types: string, uint32,
// uint64, int32, float32, bool, []uint32 and []string.
func (b *Builder) Bytes() []byte {
	var buf bytes.Buffer
	w := func(v any) { _ = binary.Write(&buf, binary.LittleEndian, v) }
	ws := func(s string) { w(uint64(len(s))); buf.WriteString(s) }
	buf.WriteString("GGUF")
	w(uint32(3))
	w(uint64(len(b.Tensors)))
	w(uint64(len(b.KV)))
	keys := make([]string, 0, len(b.KV))
	for k := range b.KV {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		ws(k)
		switch v := b.KV[k].(type) {
		case string:
			w(tString)
			ws(v)
		case uint32:
			w(tUint32)
			w(v)
		case uint64:
			w(tUint64)
			w(v)
		case int32:
			w(tInt32)
			w(v)
		case float32:
			w(tFloat32)
			w(v)
		case bool:
			w(tBool)
			if v {
				buf.WriteByte(1)
			} else {
				buf.WriteByte(0)
			}
		case []uint32:
			w(tArray)
			w(tUint32)
			w(uint64(len(v)))
			for _, n := range v {
				w(n)
			}
		case []string:
			w(tArray)
			w(tString)
			w(uint64(len(v)))
			for _, s := range v {
				ws(s)
			}
		default:
			panic("gguf.Builder: unsupported value type")
		}
	}
	// lay tensors out back to back, each aligned to 32 bytes
	var offset uint64
	offsets := make([]uint64, len(b.Tensors))
	for i, t := range b.Tensors {
		offsets[i] = offset
		n, _ := tensorBytes(t)
		offset += (n + 31) / 32 * 32
	}
	for i, t := range b.Tensors {
		ws(t.Name)
		w(uint32(len(t.Dims)))
		for _, d := range t.Dims {
			w(d)
		}
		w(t.Type)
		w(offsets[i])
	}
	for buf.Len()%32 != 0 {
		buf.WriteByte(0)
	}
	for i, t := range b.Tensors {
		n, _ := tensorBytes(t)
		buf.Write(make([]byte, n))
		if i < len(b.Tensors)-1 {
			for pad := (n + 31) / 32 * 32; pad > n; pad-- {
				buf.WriteByte(0)
			}
		}
	}
	buf.Write(b.Trailing)
	return buf.Bytes()
}

// Package gguf reads the header, metadata and tensor table of GGUF model
// files (https://github.com/ggml-org/ggml/blob/master/docs/gguf.md).
//
// It never loads tensor data. Its job for Fineprint is provenance: the
// embedded chat template, the declared source model, and whether any bytes
// follow the last tensor (a place where unexpected content can hide).
// Inputs are untrusted, so every count and length is bounded and the parser
// is fuzzed.
package gguf

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
)

// Limits on untrusted input.
const (
	maxKV        = 1 << 20
	maxTensors   = 1 << 22
	maxString    = 64 << 20
	maxArray     = 1 << 26
	maxDims      = 8
	keptStrBytes = 1 << 20 // strings longer than this are not kept in KV
	maxKeptInts  = 1024    // integer arrays longer than this are not kept
)

// ErrNotGGUF is returned when the magic number is wrong.
var ErrNotGGUF = errors.New("not a GGUF file")

// Value types.
const (
	tUint8 uint32 = iota
	tInt8
	tUint16
	tInt16
	tUint32
	tInt32
	tFloat32
	tBool
	tString
	tArray
	tUint64
	tInt64
	tFloat64
)

// Tensor is one entry of the tensor table.
type Tensor struct {
	Name   string
	Dims   []uint64
	Type   uint32
	Offset uint64
}

// File is the parsed header of a GGUF file.
type File struct {
	Version     uint32
	TensorCount uint64
	// KV holds scalar metadata and strings up to 1 MiB. Arrays are stored
	// as ArrayInfo.
	KV        map[string]any
	Tensors   []Tensor
	Alignment uint64
	// DataOffset is where tensor data starts.
	DataOffset int64
	// DataEnd is the end of the last tensor's data, or -1 when a tensor
	// uses a type this package does not know the size of.
	DataEnd int64
	// Size is the file size, when known.
	Size int64
}

// ArrayInfo stands in for array values, which can be very large.
type ArrayInfo struct {
	Type  uint32
	Count uint64
	// Values holds short integer arrays, such as per-layer head counts.
	// Negative values are stored as 0.
	Values []uint64
}

// String returns a string metadata value.
func (f *File) String(key string) string {
	s, _ := f.KV[key].(string)
	return s
}

// Uint returns an integer metadata value.
func (f *File) Uint(key string) (uint64, bool) {
	return asUint(f.KV[key])
}

func asUint(v any) (uint64, bool) {
	switch v := v.(type) {
	case uint8:
		return uint64(v), true
	case uint16:
		return uint64(v), true
	case uint32:
		return uint64(v), true
	case uint64:
		return v, true
	case int8:
		if v >= 0 {
			return uint64(v), true
		}
	case int16:
		if v >= 0 {
			return uint64(v), true
		}
	case int32:
		if v >= 0 {
			return uint64(v), true
		}
	case int64:
		if v >= 0 {
			return uint64(v), true
		}
	}
	return 0, false
}

func toUint(v any) uint64 {
	n, _ := asUint(v)
	return n
}

func isInt(t uint32) bool {
	switch t {
	case tUint8, tInt8, tUint16, tInt16, tUint32, tInt32, tUint64, tInt64:
		return true
	}
	return false
}

// Architecture is general.architecture.
func (f *File) Architecture() string { return f.String("general.architecture") }

// ChatTemplate is tokenizer.chat_template.
func (f *File) ChatTemplate() string { return f.String("tokenizer.chat_template") }

// ContextLength is <arch>.context_length, the trained context window.
func (f *File) ContextLength() (uint64, bool) {
	return f.Uint(f.Architecture() + ".context_length")
}

// BaseModelRepo returns the declared source repository, if any, from
// general.base_model.0.repo_url or general.source.repo_url.
func (f *File) BaseModelRepo() string {
	for _, k := range []string{"general.base_model.0.repo_url", "general.source.repo_url"} {
		if u := f.String(k); u != "" {
			return u
		}
	}
	return ""
}

// Trailing is the number of bytes after the last tensor, or -1 when it
// cannot be computed.
func (f *File) Trailing() int64 {
	if f.DataEnd < 0 || f.Size <= 0 {
		return -1
	}
	return f.Size - f.DataEnd
}

// Open parses the GGUF file at path.
func Open(path string) (*File, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil {
		return nil, err
	}
	f, err := Parse(fh)
	if err != nil {
		return nil, err
	}
	f.Size = st.Size()
	return f, nil
}

// IsGGUF reports whether the file at path starts with the GGUF magic.
func IsGGUF(path string) bool {
	fh, err := os.Open(path)
	if err != nil {
		return false
	}
	defer fh.Close()
	var b [4]byte
	_, err = io.ReadFull(fh, b[:])
	return err == nil && string(b[:]) == "GGUF"
}

type reader struct {
	r   *bufio.Reader
	off int64
	err error
}

func (r *reader) read(n int) []byte {
	if r.err != nil {
		return nil
	}
	b := make([]byte, n)
	m, err := io.ReadFull(r.r, b)
	r.off += int64(m)
	if err != nil {
		r.err = fmt.Errorf("truncated at byte %d: %w", r.off, err)
		return nil
	}
	return b
}

func (r *reader) skip(n uint64) {
	if r.err != nil {
		return
	}
	for n > 0 {
		chunk := n
		if chunk > 1<<30 {
			chunk = 1 << 30
		}
		m, err := r.r.Discard(int(chunk))
		r.off += int64(m)
		if err != nil {
			r.err = fmt.Errorf("truncated at byte %d: %w", r.off, err)
			return
		}
		n -= chunk
	}
}

func (r *reader) u32() uint32 {
	b := r.read(4)
	if b == nil {
		return 0
	}
	return binary.LittleEndian.Uint32(b)
}

func (r *reader) u64() uint64 {
	b := r.read(8)
	if b == nil {
		return 0
	}
	return binary.LittleEndian.Uint64(b)
}

func (r *reader) str(keep bool) string {
	n := r.u64()
	if r.err != nil {
		return ""
	}
	if n > maxString {
		r.err = fmt.Errorf("string of %d bytes exceeds limit", n)
		return ""
	}
	if !keep || n > keptStrBytes {
		r.skip(n)
		return ""
	}
	return string(r.read(int(n)))
}

// Parse reads a GGUF header from r.
func Parse(src io.Reader) (*File, error) {
	r := &reader{r: bufio.NewReaderSize(src, 1<<16)}
	magic := r.read(4)
	if r.err != nil || string(magic) != "GGUF" {
		return nil, ErrNotGGUF
	}
	f := &File{KV: map[string]any{}, Alignment: 32, DataEnd: -1}
	f.Version = r.u32()
	if f.Version < 2 || f.Version > 3 {
		if r.err == nil {
			return nil, fmt.Errorf("unsupported GGUF version %d", f.Version)
		}
		return nil, r.err
	}
	f.TensorCount = r.u64()
	nkv := r.u64()
	if r.err != nil {
		return nil, r.err
	}
	if f.TensorCount > maxTensors || nkv > maxKV {
		return nil, fmt.Errorf("implausible header: %d tensors, %d metadata entries", f.TensorCount, nkv)
	}
	for i := uint64(0); i < nkv && r.err == nil; i++ {
		key := r.str(true)
		typ := r.u32()
		v := r.value(typ, true)
		if r.err == nil {
			f.KV[key] = v
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	if a, ok := f.Uint("general.alignment"); ok {
		if a == 0 || a > 1<<20 || a&(a-1) != 0 {
			return nil, fmt.Errorf("invalid alignment %d", a)
		}
		f.Alignment = a
	}
	f.Tensors = make([]Tensor, 0, min(f.TensorCount, 4096))
	for i := uint64(0); i < f.TensorCount && r.err == nil; i++ {
		t := Tensor{Name: r.str(true)}
		nd := r.u32()
		if nd > maxDims {
			return nil, fmt.Errorf("tensor %q has %d dimensions", t.Name, nd)
		}
		for d := uint32(0); d < nd; d++ {
			t.Dims = append(t.Dims, r.u64())
		}
		t.Type = r.u32()
		t.Offset = r.u64()
		f.Tensors = append(f.Tensors, t)
	}
	if r.err != nil {
		return nil, r.err
	}
	pad := (f.Alignment - uint64(r.off)%f.Alignment) % f.Alignment
	f.DataOffset = r.off + int64(pad)
	f.DataEnd = dataEnd(f)
	return f, nil
}

func dataEnd(f *File) int64 {
	var end uint64
	for _, t := range f.Tensors {
		n, ok := tensorBytes(t)
		if !ok {
			return -1
		}
		if t.Offset > math.MaxInt64-n {
			return -1
		}
		if e := t.Offset + n; e > end {
			end = e
		}
	}
	if end > math.MaxInt64-uint64(f.DataOffset) {
		return -1
	}
	return f.DataOffset + int64(end)
}

func (r *reader) value(typ uint32, keep bool) any {
	switch typ {
	case tUint8, tInt8, tBool:
		b := r.read(1)
		if b == nil {
			return nil
		}
		switch typ {
		case tInt8:
			return int8(b[0])
		case tBool:
			return b[0] != 0
		}
		return b[0]
	case tUint16, tInt16:
		b := r.read(2)
		if b == nil {
			return nil
		}
		v := binary.LittleEndian.Uint16(b)
		if typ == tInt16 {
			return int16(v)
		}
		return v
	case tUint32, tInt32, tFloat32:
		v := r.u32()
		switch typ {
		case tInt32:
			return int32(v)
		case tFloat32:
			return math.Float32frombits(v)
		}
		return v
	case tUint64, tInt64, tFloat64:
		v := r.u64()
		switch typ {
		case tInt64:
			return int64(v)
		case tFloat64:
			return math.Float64frombits(v)
		}
		return v
	case tString:
		return r.str(keep)
	case tArray:
		et := r.u32()
		n := r.u64()
		if r.err != nil {
			return nil
		}
		if n > maxArray {
			r.err = fmt.Errorf("array of %d items exceeds limit", n)
			return nil
		}
		if et == tArray {
			r.err = errors.New("nested arrays are not supported")
			return nil
		}
		if n <= maxKeptInts && isInt(et) {
			vals := make([]uint64, 0, n)
			for i := uint64(0); i < n && r.err == nil; i++ {
				vals = append(vals, toUint(r.value(et, true)))
			}
			return ArrayInfo{Type: et, Count: n, Values: vals}
		}
		if sz := scalarSize(et); sz > 0 {
			r.skip(n * uint64(sz))
		} else if et == tString {
			for i := uint64(0); i < n && r.err == nil; i++ {
				r.str(false)
			}
		} else {
			r.err = fmt.Errorf("unknown array element type %d", et)
			return nil
		}
		return ArrayInfo{Type: et, Count: n}
	}
	r.err = fmt.Errorf("unknown metadata value type %d", typ)
	return nil
}

func scalarSize(t uint32) int {
	switch t {
	case tUint8, tInt8, tBool:
		return 1
	case tUint16, tInt16:
		return 2
	case tUint32, tInt32, tFloat32:
		return 4
	case tUint64, tInt64, tFloat64:
		return 8
	}
	return 0
}

// ggml type sizes: block size in elements and bytes per block, from
// ggml's type traits table.
var typeTraits = map[uint32][2]uint64{
	0:  {1, 4},     // F32
	1:  {1, 2},     // F16
	2:  {32, 18},   // Q4_0
	3:  {32, 20},   // Q4_1
	6:  {32, 22},   // Q5_0
	7:  {32, 24},   // Q5_1
	8:  {32, 34},   // Q8_0
	9:  {32, 36},   // Q8_1
	10: {256, 84},  // Q2_K
	11: {256, 110}, // Q3_K
	12: {256, 144}, // Q4_K
	13: {256, 176}, // Q5_K
	14: {256, 210}, // Q6_K
	15: {256, 292}, // Q8_K
	16: {256, 66},  // IQ2_XXS
	17: {256, 74},  // IQ2_XS
	18: {256, 98},  // IQ3_XXS
	19: {256, 50},  // IQ1_S
	20: {32, 18},   // IQ4_NL
	21: {256, 110}, // IQ3_S
	22: {256, 82},  // IQ2_S
	23: {256, 136}, // IQ4_XS
	24: {1, 1},     // I8
	25: {1, 2},     // I16
	26: {1, 4},     // I32
	27: {1, 8},     // I64
	28: {1, 8},     // F64
	29: {256, 56},  // IQ1_M
	30: {1, 2},     // BF16
	34: {256, 54},  // TQ1_0
	35: {256, 66},  // TQ2_0
	39: {32, 17},   // MXFP4
}

// TypeName returns the ggml type name for display.
func TypeName(t uint32) string {
	names := map[uint32]string{0: "F32", 1: "F16", 2: "Q4_0", 3: "Q4_1", 6: "Q5_0", 7: "Q5_1", 8: "Q8_0", 9: "Q8_1", 10: "Q2_K", 11: "Q3_K", 12: "Q4_K", 13: "Q5_K", 14: "Q6_K", 15: "Q8_K", 16: "IQ2_XXS", 17: "IQ2_XS", 18: "IQ3_XXS", 19: "IQ1_S", 20: "IQ4_NL", 21: "IQ3_S", 22: "IQ2_S", 23: "IQ4_XS", 24: "I8", 25: "I16", 26: "I32", 27: "I64", 28: "F64", 29: "IQ1_M", 30: "BF16", 34: "TQ1_0", 35: "TQ2_0", 39: "MXFP4"}
	if n, ok := names[t]; ok {
		return n
	}
	return fmt.Sprintf("type%d", t)
}

func tensorBytes(t Tensor) (uint64, bool) {
	tr, ok := typeTraits[t.Type]
	if !ok {
		return 0, false
	}
	elems := uint64(1)
	for _, d := range t.Dims {
		if d != 0 && elems > math.MaxUint64/d {
			return 0, false
		}
		elems *= d
	}
	if elems%tr[0] != 0 {
		return 0, false
	}
	blocks := elems / tr[0]
	if tr[1] != 0 && blocks > math.MaxUint64/tr[1] {
		return 0, false
	}
	return blocks * tr[1], true
}

// SummaryType returns the most common tensor type, a reasonable stand-in
// for the quantization name when general.file_type is missing.
func (f *File) SummaryType() string {
	counts := map[uint32]int{}
	for _, t := range f.Tensors {
		counts[t.Type]++
	}
	best, bestN := uint32(0), -1
	for t, n := range counts {
		if n > bestN || (n == bestN && t < best) {
			best, bestN = t, n
		}
	}
	if bestN < 0 {
		return ""
	}
	return TypeName(best)
}

// RepoFromURL turns "https://huggingface.co/org/name" into "org/name".
func RepoFromURL(u string) string {
	u = strings.TrimSuffix(strings.TrimSpace(u), "/")
	for _, p := range []string{"https://huggingface.co/", "http://huggingface.co/", "hf.co/", "https://hf.co/"} {
		if strings.HasPrefix(u, p) {
			parts := strings.Split(strings.TrimPrefix(u, p), "/")
			if len(parts) >= 2 {
				return parts[0] + "/" + parts[1]
			}
		}
	}
	return ""
}

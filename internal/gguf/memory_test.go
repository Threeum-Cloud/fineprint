package gguf

import (
	"bytes"
	"testing"
)

func TestKVCacheBytes(t *testing.T) {
	parse := func(kv map[string]any) *File {
		t.Helper()
		kv["general.architecture"] = "llama"
		f, err := Parse(bytes.NewReader((&Builder{KV: kv}).Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	// Llama 3.1 8B: 32 layers, 8 KV heads of 128 → 1 GiB at 8,192 tokens.
	llama := map[string]any{"llama.block_count": uint32(32), "llama.attention.head_count": uint32(32), "llama.attention.head_count_kv": uint32(8), "llama.embedding_length": uint32(4096)}
	if n, ok := parse(llama).KVCacheBytes(8192); !ok || n != 1<<30 {
		t.Errorf("llama: %d %v, want 1 GiB", n, ok)
	}
	// Per-layer head counts: two layers with attention, one without.
	hybrid := map[string]any{"llama.block_count": uint32(3), "llama.attention.head_count": uint32(4), "llama.attention.head_count_kv": []uint32{4, 0, 4}, "llama.embedding_length": uint32(256)}
	if n, ok := parse(hybrid).KVCacheBytes(100); !ok || n != 2*4*(64+64)*2*100 {
		t.Errorf("hybrid: %d %v", n, ok)
	}
	if _, ok := parse(map[string]any{"llama.block_count": uint32(3)}).KVCacheBytes(100); ok {
		t.Error("missing attention sizes must be unknown, not zero")
	}
	huge := map[string]any{"llama.block_count": uint32(4096), "llama.attention.head_count": uint32(1 << 20), "llama.attention.key_length": uint32(1 << 20)}
	if n, ok := parse(huge).KVCacheBytes(1024); ok {
		t.Errorf("implausible cache of %d bytes accepted", n)
	}
	if _, ok := parse(huge).KVCacheBytes(1 << 28); ok {
		t.Error("overflow must be unknown")
	}
}

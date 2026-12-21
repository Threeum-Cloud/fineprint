package gguf

// KVCacheBytes estimates the memory of a 16-bit key/value cache for ctx
// tokens: for each layer, heads × (key + value length) × 2 bytes × ctx. It
// returns false when the header lacks the attention sizes (for example for
// recurrent models) or they are implausible.
func (f *File) KVCacheBytes(ctx uint64) (uint64, bool) {
	arch := f.Architecture()
	layers, _ := f.Uint(arch + ".block_count")
	heads, _ := f.Uint(arch + ".attention.head_count")
	embd, _ := f.Uint(arch + ".embedding_length")
	key, _ := f.Uint(arch + ".attention.key_length")
	val, _ := f.Uint(arch + ".attention.value_length")
	if key == 0 && heads > 0 {
		key = embd / heads
	}
	if val == 0 {
		val = key
	}
	// No real cache reaches 1 PiB, so a larger result means a broken header.
	const maxLayers, maxLen, maxCtx, maxCache = 1 << 12, 1 << 20, 1 << 28, 1 << 50
	if ctx == 0 || ctx > maxCtx || layers == 0 || layers > maxLayers || key == 0 || key > maxLen || val > maxLen {
		return 0, false
	}
	// head_count_kv is one number, or one per layer. Without it every
	// attention head has its own key and value.
	perLayer := func(uint64) uint64 { return heads }
	if n, ok := f.Uint(arch + ".attention.head_count_kv"); ok {
		perLayer = func(uint64) uint64 { return n }
	} else if a, ok := f.KV[arch+".attention.head_count_kv"].(ArrayInfo); ok {
		if uint64(len(a.Values)) < layers {
			return 0, false
		}
		perLayer = func(i uint64) uint64 { return a.Values[i] }
	}
	var total uint64
	for i := uint64(0); i < layers; i++ {
		h := perLayer(i)
		if h > maxLen {
			return 0, false
		}
		perToken := h * (key + val) * 2 // at most 2^42
		if perToken != 0 && ctx > (maxCache-total)/perToken {
			return 0, false
		}
		total += perToken * ctx
	}
	return total, total > 0
}

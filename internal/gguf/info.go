package gguf

// FromInfo builds a File from the model_info object that Ollama's API returns
// for a model. It has the same keys as the model file's header, decoded from
// JSON, so the memory estimate works without opening the file.
func FromInfo(info map[string]any) *File {
	kv := make(map[string]any, len(info))
	for k, v := range info {
		switch t := v.(type) {
		case float64:
			if t >= 0 && t < 1<<53 && t == float64(uint64(t)) {
				kv[k] = uint64(t)
			}
		case []any:
			a := ArrayInfo{}
			for _, e := range t {
				n, ok := e.(float64)
				if !ok || n < 0 || n >= 1<<53 {
					a.Values = nil
					break
				}
				a.Values = append(a.Values, uint64(n))
			}
			if a.Values != nil {
				kv[k] = a
			}
		case nil:
			// Ollama leaves out long lists. Keep the key, so the estimate
			// reports "unknown" instead of assuming a default.
			kv[k] = ArrayInfo{}
		case string:
			kv[k] = t
		}
	}
	return &File{KV: kv}
}

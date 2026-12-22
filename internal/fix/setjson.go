package fix

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/threeum-cloud/fineprint/internal/state"
)

// setJSON puts value (JSON text) at keys in the JSON object in path and
// returns what was there. An empty value removes the key.
func setJSON(path string, keys []string, value string) (prev string, existed bool, err error) {
	if len(keys) == 0 {
		return "", false, errors.New("no key to set")
	}
	root := map[string]any{}
	mode := os.FileMode(0o600)
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if err := dec.Decode(&root); err != nil {
			return "", false, fmt.Errorf("%s is not valid JSON: %w", path, err)
		}
		if st, err := os.Stat(path); err == nil {
			mode = st.Mode().Perm()
		}
	case !errors.Is(err, os.ErrNotExist):
		return "", false, adminOr(err)
	}
	obj := root
	for _, k := range keys[:len(keys)-1] {
		next, ok := obj[k].(map[string]any)
		if !ok {
			if obj[k] != nil {
				return "", false, fmt.Errorf("%s: %q is not an object", path, k)
			}
			next = map[string]any{}
			obj[k] = next
		}
		obj = next
	}
	last := keys[len(keys)-1]
	if old, ok := obj[last]; ok {
		b, err := json.Marshal(old)
		if err != nil {
			return "", false, err
		}
		prev, existed = string(b), true
	}
	if value == "" {
		delete(obj, last)
	} else {
		if !json.Valid([]byte(value)) {
			return "", false, errors.New("the new value is not valid JSON")
		}
		obj[last] = json.RawMessage(value)
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", false, err
	}
	return prev, existed, adminOr(state.WriteFileAtomic(path, append(out, '\n'), mode))
}

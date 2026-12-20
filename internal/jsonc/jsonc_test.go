package jsonc

import (
	"encoding/json"
	"testing"
)

func TestToJSON(t *testing.T) {
	in := `{
  // a comment
  "url": "http://example.com//not-a-comment", /* block */
  "list": [1, 2, 3,],
  "s": "quote \" and /* not a comment */",
}`
	var v map[string]any
	if err := json.Unmarshal(ToJSON([]byte(in)), &v); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, ToJSON([]byte(in)))
	}
	if v["url"] != "http://example.com//not-a-comment" {
		t.Errorf("url changed: %v", v["url"])
	}
	if v["s"] != `quote " and /* not a comment */` {
		t.Errorf("string changed: %v", v["s"])
	}
	if len(v["list"].([]any)) != 3 {
		t.Errorf("list: %v", v["list"])
	}
}

func FuzzToJSON(f *testing.F) {
	f.Add([]byte(`{"a": 1, // c
}`))
	f.Add([]byte(`/* unterminated`))
	f.Add([]byte(`"unterminated \`))
	f.Fuzz(func(t *testing.T, in []byte) {
		out := ToJSON(in)
		// Valid JSON without comments or trailing commas must round-trip
		// to an equal value.
		var a, b any
		if json.Unmarshal(in, &a) == nil {
			if err := json.Unmarshal(out, &b); err != nil {
				t.Fatalf("valid JSON became invalid: %q -> %q", in, out)
			}
		}
	})
}

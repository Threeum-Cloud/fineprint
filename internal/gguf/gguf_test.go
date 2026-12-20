package gguf

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func sample(trailing []byte) *Builder {
	return &Builder{
		KV: map[string]any{
			"general.architecture":          "llama",
			"general.name":                  "tiny",
			"general.base_model.0.repo_url": "https://huggingface.co/example-org/tiny-model",
			"llama.context_length":          uint32(8192),
			"tokenizer.chat_template":       "{% for m in messages %}{{ m.content }}{% endfor %}",
			"tokenizer.ggml.tokens":         []string{"a", "b", "c"},
		},
		Tensors: []Tensor{
			{Name: "tok_embd.weight", Dims: []uint64{64, 3}, Type: 0},       // F32
			{Name: "blk.0.attn_q.weight", Dims: []uint64{256, 2}, Type: 12}, // Q4_K
		},
		Trailing: trailing,
	}
}

func TestParseRoundTrip(t *testing.T) {
	data := sample(nil).Bytes()
	f, err := Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	f.Size = int64(len(data))
	if f.Architecture() != "llama" {
		t.Errorf("arch = %q", f.Architecture())
	}
	if n, ok := f.ContextLength(); !ok || n != 8192 {
		t.Errorf("context = %d %v", n, ok)
	}
	if f.ChatTemplate() == "" {
		t.Error("chat template missing")
	}
	if got := RepoFromURL(f.BaseModelRepo()); got != "example-org/tiny-model" {
		t.Errorf("repo = %q", got)
	}
	if ai, ok := f.KV["tokenizer.ggml.tokens"].(ArrayInfo); !ok || ai.Count != 3 {
		t.Errorf("tokens = %#v", f.KV["tokenizer.ggml.tokens"])
	}
	if f.Trailing() != 0 {
		t.Errorf("trailing = %d, want 0", f.Trailing())
	}
}

func TestTrailingBytesDetected(t *testing.T) {
	data := sample([]byte("#!/bin/sh\necho hidden\n")).Bytes()
	f, err := Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	f.Size = int64(len(data))
	if f.Trailing() != 22 {
		t.Fatalf("trailing = %d, want 22", f.Trailing())
	}
}

func TestOpenAndIsGGUF(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m.gguf")
	if err := os.WriteFile(p, sample(nil).Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if !IsGGUF(p) {
		t.Fatal("IsGGUF = false")
	}
	if _, err := Open(p); err != nil {
		t.Fatal(err)
	}
}

func TestRejectsGarbage(t *testing.T) {
	for _, in := range [][]byte{nil, []byte("GGU"), []byte("GGUF\x09\x00\x00\x00"), []byte("PK\x03\x04")} {
		if _, err := Parse(bytes.NewReader(in)); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
}

func TestImplausibleCounts(t *testing.T) {
	b := []byte("GGUF\x03\x00\x00\x00")
	b = append(b, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f) // tensors
	b = append(b, 0, 0, 0, 0, 0, 0, 0, 0)
	if _, err := Parse(bytes.NewReader(b)); err == nil {
		t.Fatal("accepted huge tensor count")
	}
}

func FuzzParse(f *testing.F) {
	f.Add(sample(nil).Bytes())
	f.Add(sample([]byte("x")).Bytes())
	f.Add([]byte("GGUF\x03\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, data []byte) {
		file, err := Parse(bytes.NewReader(data))
		if err != nil {
			return
		}
		file.Size = int64(len(data))
		_ = file.Trailing()
		_ = file.SummaryType()
		_, _ = file.ContextLength()
	})
}

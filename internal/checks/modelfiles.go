package checks

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/gguf"
)

var reShard = regexp.MustCompile(`(?i)^(.*)-(\d{5})-of-(\d{5})\.gguf$`)

// shard returns the place of a file in a split model: its number and the
// number of parts. Only the first part carries the model's metadata.
func shard(path string) (index, total int, ok bool) {
	m := reShard.FindStringSubmatch(filepath.Base(path))
	if m == nil {
		return 0, 0, false
	}
	index, _ = strconv.Atoi(m[2])
	total, _ = strconv.Atoi(m[3])
	return index, total, total > 0
}

// modelBytes returns the size of a model on disk. For a split model it adds
// up the parts, and returns false if one is missing.
func modelBytes(path string) (int64, bool) {
	_, total, split := shard(path)
	if !split {
		return fileBytes(path)
	}
	// Bound the loop: the count comes from a file name.
	if total > 1000 {
		return 0, false
	}
	base := filepath.Base(path)
	prefix := reShard.FindStringSubmatch(base)[1]
	suffix := base[len(prefix)+len("-00001"):] // "-of-00003.gguf", with its original case
	var sum int64
	for i := 1; i <= total; i++ {
		n, ok := fileBytes(filepath.Join(filepath.Dir(path), prefix+"-"+pad5(i)+suffix))
		if !ok {
			return 0, false
		}
		sum += n
	}
	return sum, true
}

func pad5(n int) string {
	s := strconv.Itoa(n)
	return strings.Repeat("0", max(0, 5-len(s))) + s
}

func fileBytes(path string) (int64, bool) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return 0, false
	}
	return st.Size(), true
}

// standaloneModel reports whether a GGUF file is a model that can be loaded
// by itself: not an adapter, a vision projector, an importance matrix or a
// later part of a split model.
func standaloneModel(m core.Model, f *gguf.File) bool {
	switch strings.ToLower(f.String("general.type")) {
	case "", "model":
	default:
		return false
	}
	if f.Architecture() == "clip" || strings.Contains(strings.ToLower(filepath.Base(m.Path)), "mmproj") {
		return false
	}
	if i, _, split := shard(m.Path); split && i != 1 {
		return false
	}
	return true
}

var chatNames = map[string]bool{
	"it": true, "instruct": true, "chat": true, "sft": true, "dpo": true, "hermes": true,
	"zephyr": true, "openchat": true, "vicuna": true, "wizardlm": true, "dolphin": true, "functionary": true,
}

// chatNamed returns the word in a model's file name or metadata name that
// says it is made for conversations ("" if none).
func chatNamed(m core.Model, f *gguf.File) string {
	name := strings.ToLower(filepath.Base(m.Path) + " " + f.String("general.name"))
	for _, tok := range strings.FieldsFunc(name, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}) {
		if chatNames[tok] {
			return tok
		}
	}
	return ""
}

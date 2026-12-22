package checks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/state"
)

// Disk reports how much space model files use and finds the same model
// stored more than once, for example in both LM Studio and Ollama.
type Disk struct{}

// Name implements core.Check.
func (Disk) Name() string { return "disk" }

// MinDuplicateBytes is the smallest file reported as a duplicate; smaller
// ones are not worth cleaning up. The demo and tests lower it.
var MinDuplicateBytes int64 = 64 << 20

// dupSample is how much of each end of a file the quick comparison reads.
const dupSample = 1 << 20

type modelFile struct {
	name, path string
	info       os.FileInfo
}

// Run implements core.Check.
func (Disk) Run(ctx context.Context, env *core.Env) []core.Finding {
	var total int64
	count := 0
	bySize := map[int64][]modelFile{}
	shared := loadShared(env)
	for _, m := range env.Models {
		st, err := os.Stat(m.Path) // follows links, as the runtime does
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		linked := shared.has(m.Path, st)
		for _, o := range bySize[st.Size()] {
			// A hard link or a second path to one file takes no extra space.
			linked = linked || os.SameFile(o.info, st)
		}
		if linked {
			continue
		}
		bySize[st.Size()] = append(bySize[st.Size()], modelFile{m.Name, m.Path, st})
		total += st.Size()
		count++
	}
	if count == 0 {
		return nil
	}
	sizes := make([]int64, 0, len(bySize))
	for n, files := range bySize {
		if len(files) > 1 && n >= MinDuplicateBytes {
			sizes = append(sizes, n)
		}
	}
	sort.Slice(sizes, func(i, j int) bool { return sizes[i] > sizes[j] })

	method := "same size, and the first and last megabyte are identical"
	if env.Options.VerifySources {
		method = "the whole files are identical (SHA-256)"
	}
	var evidence []string
	var extra int64
	groups := 0
	var changes []core.Change
	for _, n := range sizes {
		same := map[string][]modelFile{}
		var order []string
		for _, f := range bySize[n] {
			if ctxDone(ctx) {
				break
			}
			sum, err := sampleSHA256(f.path, n)
			if err == nil && env.Options.VerifySources {
				sum, err = fileSHA256(f.path)
			}
			if err != nil {
				continue
			}
			if same[sum] == nil {
				order = append(order, sum)
			}
			same[sum] = append(same[sum], f)
		}
		for _, sum := range order {
			files := same[sum]
			if len(files) < 2 {
				continue
			}
			groups++
			for _, f := range files[1:] {
				changes = append(changes, core.Change{Kind: core.ShareFile, From: files[0].path, Path: f.path,
					Describe: fmt.Sprintf("Compare %s with %s in full, then store them once (saves %s)", tilde(env, f.path), tilde(env, files[0].path), humanBytes(n))})
			}
			extra += int64(len(files)-1) * n
			if groups <= maxListed {
				evidence = append(evidence, fmt.Sprintf("%d copies of %s:", len(files), humanBytes(n)))
				for _, f := range files {
					evidence = append(evidence, tilde(env, f.path))
				}
			}
		}
	}
	use := fmt.Sprintf("%s model %s, %s", commas(count), plural(count, "file", "files"), humanBytes(total))
	if groups == 0 {
		f := finding("disk-ok", core.Working, "")
		f.Evidence = []string{use}
		return []core.Finding{f}
	}
	f := finding("disk-01", core.Attention, "")
	f.Title = "Duplicate model files take up " + humanBytes(extra) + " of extra space"
	f.Evidence = evidence
	if groups > maxListed {
		f.Evidence = append(f.Evidence, "and "+commas(groups-maxListed)+" more")
	}
	f.Evidence = append(f.Evidence, method, "in total: "+use)
	f.Fix = &core.Fix{Summary: "Store each model once and keep every name working", Changes: changes, Manual: []string{"No app loses a model: each file stays where its app expects it."}}
	return []core.Finding{f}
}

// sampleSHA256 hashes the first and last megabyte of a file of size n.
func sampleSHA256(path string, n int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, dupSample)); err != nil {
		return "", err
	}
	if n > dupSample {
		if _, err := io.Copy(h, io.NewSectionReader(f, max(dupSample, n-dupSample), dupSample)); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// SharedFile records a file that `fineprint fix` stored together with an
// identical one. On macOS and on Linux file systems that copy on write, such
// files look like full copies to every program, so Fineprint has to
// remember them. The size and time tell whether the file changed since.
type SharedFile struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified_ns"`
}

// SharedPath is where the list is kept.
func SharedPath(stateDir string) string { return filepath.Join(stateDir, "shared-files.json") }

type sharedFiles map[string]SharedFile

func loadShared(env *core.Env) sharedFiles {
	var list []SharedFile
	if env.StateDir != "" {
		_ = state.ReadJSON(SharedPath(env.StateDir), &list)
	}
	out := sharedFiles{}
	for _, f := range list {
		out[f.Path] = f
	}
	return out
}

func (s sharedFiles) has(path string, st os.FileInfo) bool {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	f, ok := s[path]
	return ok && f.Size == st.Size() && f.Modified == st.ModTime().UnixNano()
}

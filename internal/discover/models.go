package discover

import (
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

const maxModels = 2000

// findModels lists GGUF model files in the folders that Ollama, LM Studio,
// llama.cpp and the Hugging Face cache use. It reads directory entries and
// small manifests only; model files themselves are opened later, and only
// their headers are read.
func (d *Discoverer) findModels() []doctor.Model {
	var out []doctor.Model
	out = append(out, d.ollamaModels()...)
	out = append(out, d.lmstudioModels()...)
	out = append(out, d.hfCacheModels()...)
	out = append(out, d.llamaCacheModels()...)
	// de-duplicate by resolved path (HF cache snapshots are symlinks)
	seen := map[string]bool{}
	var uniq []doctor.Model
	for _, m := range out {
		key := m.Path
		if resolved, err := filepath.EvalSymlinks(m.Path); err == nil {
			key = resolved
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		uniq = append(uniq, m)
		if len(uniq) >= maxModels {
			break
		}
	}
	sort.Slice(uniq, func(i, j int) bool {
		if uniq[i].Runtime != uniq[j].Runtime {
			return uniq[i].Runtime < uniq[j].Runtime
		}
		return uniq[i].Name < uniq[j].Name
	})
	return uniq
}

func (d *Discoverer) ollamaModelDirs() []string {
	dirs := []string{}
	if v := d.Getenv("OLLAMA_MODELS"); v != "" {
		dirs = append(dirs, v)
	}
	dirs = append(dirs, filepath.Join(d.Home, ".ollama", "models"))
	if d.OS == "linux" {
		dirs = append(dirs, "/usr/share/ollama/.ollama/models", "/var/lib/ollama/.ollama/models")
	}
	return dirs
}

// ollamaModels reads manifests/<registry>/<namespace>/<model>/<tag> and
// maps each to its model blob.
func (d *Discoverer) ollamaModels() []doctor.Model {
	var out []doctor.Model
	for _, root := range d.ollamaModelDirs() {
		manifests := filepath.Join(root, "manifests")
		_ = filepath.WalkDir(manifests, func(p string, de fs.DirEntry, err error) error {
			if err != nil || de.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(manifests, p)
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) != 4 {
				return nil
			}
			data, err := readSmall(p, 1<<20)
			if err != nil {
				return nil
			}
			var m struct {
				Layers []struct {
					MediaType string `json:"mediaType"`
					Digest    string `json:"digest"`
					Size      int64  `json:"size"`
				} `json:"layers"`
			}
			if json.Unmarshal(data, &m) != nil {
				return nil
			}
			name := parts[2] + ":" + parts[3]
			if parts[1] != "library" {
				name = parts[1] + "/" + name
			}
			if parts[0] != "registry.ollama.ai" {
				name = parts[0] + "/" + name
			}
			for _, l := range m.Layers {
				if l.MediaType != "application/vnd.ollama.image.model" {
					continue
				}
				blob := filepath.Join(root, "blobs", strings.Replace(l.Digest, ":", "-", 1))
				out = append(out, doctor.Model{Runtime: doctor.KindOllama, Name: name, Path: blob, Size: l.Size})
			}
			return nil
		})
	}
	return out
}

// lmstudioModels walks <models>/<publisher>/<repo>/<file>.gguf. The
// publisher/repo folders are the Hugging Face repository the file came
// from.
func (d *Discoverer) lmstudioModels() []doctor.Model {
	var out []doctor.Model
	for _, root := range []string{
		filepath.Join(d.Home, ".lmstudio", "models"),
		filepath.Join(d.Home, ".cache", "lm-studio", "models"),
	} {
		_ = filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if de.IsDir() && depth(root, p) > 3 {
				return filepath.SkipDir
			}
			if de.IsDir() || !strings.EqualFold(filepath.Ext(p), ".gguf") {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			parts := strings.Split(filepath.ToSlash(rel), "/")
			m := doctor.Model{Runtime: doctor.KindLMStudio, Name: rel, Path: p, Size: size(p)}
			if len(parts) >= 3 {
				m.Repo = parts[0] + "/" + parts[1]
				m.File = strings.Join(parts[2:], "/")
				m.Name = m.Repo + "/" + m.File
			}
			out = append(out, m)
			return nil
		})
	}
	return out
}

// hfCacheModels walks hub/models--org--name/snapshots/<rev>/**.gguf.
func (d *Discoverer) hfCacheModels() []doctor.Model {
	root := d.Getenv("HF_HUB_CACHE")
	if root == "" {
		if hfHome := d.Getenv("HF_HOME"); hfHome != "" {
			root = filepath.Join(hfHome, "hub")
		} else {
			root = filepath.Join(d.Home, ".cache", "huggingface", "hub")
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []doctor.Model
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "models--") {
			continue
		}
		repo := strings.Replace(strings.TrimPrefix(e.Name(), "models--"), "--", "/", 1)
		snaps := filepath.Join(root, e.Name(), "snapshots")
		revs, _ := os.ReadDir(snaps)
		for _, rev := range revs {
			base := filepath.Join(snaps, rev.Name())
			_ = filepath.WalkDir(base, func(p string, de fs.DirEntry, err error) error {
				if err != nil || de.IsDir() || !strings.EqualFold(filepath.Ext(p), ".gguf") {
					return nil
				}
				rel, _ := filepath.Rel(base, p)
				out = append(out, doctor.Model{
					Runtime: "huggingface", Name: repo + "/" + filepath.ToSlash(rel), Path: p,
					Size: size(p), Repo: repo, Revision: rev.Name(), File: filepath.ToSlash(rel),
				})
				return nil
			})
		}
	}
	return out
}

// llamaCacheModels lists files downloaded by llama.cpp's -hf option.
func (d *Discoverer) llamaCacheModels() []doctor.Model {
	root := d.Getenv("LLAMA_CACHE")
	if root == "" {
		switch d.OS {
		case "darwin":
			root = filepath.Join(d.Home, "Library", "Caches", "llama.cpp")
		case "windows":
			root = filepath.Join(d.Getenv("LOCALAPPDATA"), "llama.cpp")
		default:
			root = filepath.Join(d.Home, ".cache", "llama.cpp")
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []doctor.Model
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".gguf") {
			continue
		}
		p := filepath.Join(root, e.Name())
		out = append(out, doctor.Model{Runtime: doctor.KindLlamaServer, Name: e.Name(), Path: p, Size: size(p)})
	}
	return out
}

func depth(root, p string) int {
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == "." {
		return 0
	}
	return len(strings.Split(filepath.ToSlash(rel), "/"))
}

func size(p string) int64 {
	st, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return st.Size()
}

func readSmall(p string, limit int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

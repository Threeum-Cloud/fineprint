package hw

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseNvidiaSMI(t *testing.T) {
	g, ok := parseNvidiaSMI("NVIDIA GeForce RTX 4090, 24564, 560.35.03\nNVIDIA GeForce RTX 3060, 12288, 560.35.03\n")
	if !ok || g.name != "NVIDIA GeForce RTX 4090" || g.memory != 24564<<20 || g.total != (24564+12288)<<20 || g.driver != "560.35.03" {
		t.Fatalf("%+v %v", g, ok)
	}
	if _, ok := parseNvidiaSMI("NVIDIA-SMI has failed"); ok {
		t.Fatal("garbage accepted")
	}
}

func TestHasNVIDIADisplay(t *testing.T) {
	root := t.TempDir()
	dev := func(name, vendor, class string) {
		d := filepath.Join(root, name)
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "vendor"), []byte(vendor+"\n"), 0o644)
		os.WriteFile(filepath.Join(d, "class"), []byte(class+"\n"), 0o644)
	}
	// Linux uses colons in these names, which Windows does not allow.
	dev("0000-01-00.1", "0x10de", "0x040300") // the GPU's audio function
	dev("0000-00-02.0", "0x8086", "0x030000")
	if hasNVIDIADisplay(root) {
		t.Fatal("no NVIDIA display device here")
	}
	dev("0000-01-00.0", "0x10de", "0x030000")
	if !hasNVIDIADisplay(root) {
		t.Fatal("NVIDIA display device missed")
	}
}

func TestLinuxDRM(t *testing.T) {
	root := t.TempDir()
	card := func(name, vendor, vram string) {
		d := filepath.Join(root, name, "device")
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "vendor"), []byte(vendor+"\n"), 0o644)
		if vram != "" {
			os.WriteFile(filepath.Join(d, "mem_info_vram_total"), []byte(vram+"\n"), 0o644)
		}
	}
	card("card0", "0x8086", "")
	card("card1", "0x1002", "17163091968")
	os.MkdirAll(filepath.Join(root, "card1-DP-1"), 0o755)
	v, vram := linuxDRM(root)
	if v != VendorAMD || vram != 17163091968 {
		t.Fatalf("%s %d", v, vram)
	}
}

func TestMemoryBucket(t *testing.T) {
	cases := map[uint64]string{0: "unknown", 8 << 30: "0-8GB", 12 << 30: "8-16GB", 24 << 30: "16-24GB", 32 << 30: "24-48GB", 128 << 30: "96-192GB", 512 << 30: "192GB+"}
	for b, want := range cases {
		if got := MemoryBucket(b); got != want {
			t.Errorf("MemoryBucket(%d) = %s, want %s", b, got, want)
		}
	}
	if (Info{OS: "darwin", GPUVendor: VendorApple}).Class() != "macos-apple" {
		t.Error("class")
	}
}

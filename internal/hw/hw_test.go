package hw

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseNvidiaSMI(t *testing.T) {
	name, mem, ok := parseNvidiaSMI("NVIDIA GeForce RTX 4090, 24564\nNVIDIA GeForce RTX 3060, 12288\n")
	if !ok || name != "NVIDIA GeForce RTX 4090" || mem != 24564<<20 {
		t.Fatalf("%q %d %v", name, mem, ok)
	}
	if _, _, ok := parseNvidiaSMI("NVIDIA-SMI has failed"); ok {
		t.Fatal("garbage accepted")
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
	cases := map[uint64]string{0: "unknown", 8 << 30: "<=8GB", 12 << 30: "8-16GB", 24 << 30: "16-24GB", 32 << 30: "24-48GB", 128 << 30: "96-192GB", 512 << 30: ">192GB"}
	for b, want := range cases {
		if got := MemoryBucket(b); got != want {
			t.Errorf("MemoryBucket(%d) = %s, want %s", b, got, want)
		}
	}
	if (Info{OS: "darwin", GPUVendor: VendorApple}).Class() != "macos-apple" {
		t.Error("class")
	}
}

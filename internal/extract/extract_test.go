package extract

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDetect(t *testing.T) {
	tests := []struct {
		name   string
		format Format
		stem   string
	}{
		{"a.tar", Tar, "a"},
		{"proj-1.0.tar.gz", Tar, "proj-1.0"},
		{"a.TGZ", Tar, "a"},
		{"a.tar.bz2", Tar, "a"}, {"a.tbz2", Tar, "a"}, {"a.tbz", Tar, "a"},
		{"a.tar.xz", Tar, "a"}, {"a.txz", Tar, "a"},
		{"a.tar.zst", Tar, "a"}, {"a.tzst", Tar, "a"}, {"a.tar.lzma", Tar, "a"},
		{"notes.txt.gz", Gzip, "notes.txt"},
		{"a.bz2", Bzip2, "a"}, {"a.xz", Xz, "a"}, {"a.zst", Zstd, "a"}, {"a.lzma", Lzma, "a"},
		{"a.Z", Compress, "a"}, {"a.tar.Z", Compress, "a.tar"},
		{"A.ZIP", Zip, "A"}, {"a.jar", Zip, "a"}, {"a.war", Zip, "a"}, {"a.ear", Zip, "a"},
		{"a.7z", SevenZip, "a"}, {"a.rar", Rar, "a"}, {"a.cab", Cab, "a"},
		{"a.iso", ISO, "a"}, {"a.cpio", Cpio, "a"}, {"a.deb", Deb, "a"}, {"a.rpm", RPM, "a"},
		{"ünï cødé.tar.gz", Tar, "ünï cødé"},
		{"..tar", Tar, "."}, // rejected later
	}
	for _, tt := range tests {
		format, stem, ok := Detect(tt.name)
		if !ok || format != tt.format || stem != tt.stem {
			t.Errorf("Detect(%q) = %q, %q, %v; want %q, %q", tt.name, format, stem, ok, tt.format, tt.stem)
		}
	}
	for _, name := range []string{"a.txt", ".gz", "tar", "a.tar.lz", "a.gzip", "Kelvin.Kip"} {
		if f, _, ok := Detect(name); ok {
			t.Errorf("Detect(%q) = %q, want unsupported", name, f)
		}
	}
}

func TestIsUDF(t *testing.T) {
	dir := t.TempDir()
	image := func(name string, ids ...string) string {
		buf := make([]byte, vrsOffset+vrsMaxScan*sectorSize)
		for i, id := range ids {
			copy(buf[vrsOffset+i*sectorSize+vrsIDOffset:], id)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, buf, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	tests := []struct {
		path string
		want bool
	}{
		{image("iso9660.iso", "CD001", "TEA01"), false},
		{image("udf.iso", "CD001", "BEA01", "NSR02", "TEA01"), true},
		{image("udf3.iso", "BEA01", "NSR03"), true},
		{image("text.iso", "xNSR02"), false}, // identifier must be at offset 1
	}
	for _, tt := range tests {
		got, err := IsUDF(tt.path)
		if err != nil || got != tt.want {
			t.Errorf("IsUDF(%s) = %v, %v; want %v", filepath.Base(tt.path), got, err, tt.want)
		}
	}
	short := filepath.Join(dir, "short.iso")
	os.WriteFile(short, []byte("tiny"), 0o644)
	if got, err := IsUDF(short); got || err != nil {
		t.Errorf("IsUDF(short) = %v, %v", got, err)
	}
}

func TestBackendArgs(t *testing.T) {
	tests := []struct {
		got, want []string
	}{
		{bsdtarArgs("/a.tar", "/s", false), []string{"bsdtar", "-x", "--no-same-owner", "-f", "/a.tar", "-C", "/s"}},
		{bsdtarArgs("-", "/s", true), []string{"bsdtar", "-x", "--no-same-owner", "-f", "-", "-C", "/s", "-v"}},
		{sevenZipArgs("7zz", "/a.7z", "/s", false), []string{"7zz", "x", "-y", "-bsp0", "-o/s", "-bso0", "--", "/a.7z"}},
		{sevenZipArgs("7z", "/a.7z", "/s", true), []string{"7z", "x", "-y", "-bsp0", "-o/s", "-ba", "-bb1", "--", "/a.7z"}},
		{decompressArgs(Gzip, "/a.gz"), []string{"gzip", "-dc", "--", "/a.gz"}},
		{decompressArgs(Compress, "/a.Z"), []string{"gzip", "-dc", "--", "/a.Z"}},
		{decompressArgs(Bzip2, "/a"), []string{"bzip2", "-dc", "--", "/a"}},
		{decompressArgs(Xz, "/a"), []string{"xz", "-dc", "--", "/a"}},
		{decompressArgs(Lzma, "/a"), []string{"xz", "--format=lzma", "-dc", "--", "/a"}},
		{decompressArgs(Zstd, "/a"), []string{"zstd", "-dcq", "--", "/a"}},
	}
	for _, tt := range tests {
		if !reflect.DeepEqual(tt.got, tt.want) {
			t.Errorf("got %q, want %q", tt.got, tt.want)
		}
	}
}

func TestDebPayload(t *testing.T) {
	for name, want := range map[string]bool{
		"data.tar": true, "data.tar.xz": true, "data.tar.zst": true, "data.tar.gz": true,
		"control.tar.gz": false, "debian-binary": false, "data.tar.xz.sig": false, "./data.tar": false,
	} {
		if debPayload.MatchString(name) != want {
			t.Errorf("debPayload(%q) != %v", name, want)
		}
	}
}

func TestContains(t *testing.T) {
	dir := t.TempDir()
	for _, tt := range []struct {
		target, path string
		want         bool
	}{
		{dir + "/a", dir + "/a", true},
		{dir + "/a", dir + "/a/b/c.tar", true},
		{dir + "/a", dir + "/ab.tar", false},
	} {
		if got := contains(tt.target, tt.path); got != tt.want {
			t.Errorf("contains(%q, %q) = %v", tt.target, tt.path, got)
		}
	}
}

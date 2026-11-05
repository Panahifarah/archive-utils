package extract

import (
	"errors"
	"io"
	"os"
	"strings"
)

// Format identifies how an input file is extracted.
type Format string

const (
	Tar      Format = "tar" // any tar, compressed or not
	Gzip     Format = "gz"
	Bzip2    Format = "bz2"
	Xz       Format = "xz"
	Lzma     Format = "lzma"
	Zstd     Format = "zst"
	Compress Format = "Z"
	Zip      Format = "zip"
	SevenZip Format = "7z"
	Rar      Format = "rar"
	Cab      Format = "cab"
	ISO      Format = "iso"
	Cpio     Format = "cpio"
	Deb      Format = "deb"
	RPM      Format = "rpm"
)

// suffixes maps file name suffixes to formats. More specific suffixes come
// first, so ".tar.gz" wins over ".gz".
var suffixes = []struct {
	suffix string
	format Format
}{
	{".tar.gz", Tar}, {".tar.bz2", Tar}, {".tar.xz", Tar}, {".tar.zst", Tar}, {".tar.lzma", Tar},
	{".tar", Tar}, {".tgz", Tar}, {".tbz2", Tar}, {".tbz", Tar}, {".txz", Tar}, {".tzst", Tar},
	{".gz", Gzip}, {".bz2", Bzip2}, {".xz", Xz}, {".zst", Zstd}, {".lzma", Lzma}, {".z", Compress},
	{".zip", Zip}, {".jar", Zip}, {".war", Zip}, {".ear", Zip},
	{".7z", SevenZip}, {".rar", Rar}, {".cab", Cab}, {".iso", ISO}, {".cpio", Cpio},
	{".deb", Deb}, {".rpm", RPM},
}

// Detect returns the format implied by the suffix of the file name name
// (case-insensitive) and name without that suffix.
func Detect(name string) (format Format, stem string, ok bool) {
	for _, s := range suffixes {
		n := len(name) - len(s.suffix)
		if n > 0 && strings.EqualFold(name[n:], s.suffix) {
			return s.format, name[:n], true
		}
	}
	return "", "", false
}

// Backends. "7z" stands for 7-Zip, whatever its executable is called.
const (
	bsdtar   = "bsdtar"
	sevenZip = "7z"
)

// backendFor returns the program that extracts a file of format f at path.
func backendFor(f Format, path string) (string, error) {
	switch f {
	case Tar, Zip, Cab, Cpio, Deb, RPM:
		return bsdtar, nil
	case ISO:
		udf, err := IsUDF(path)
		if err != nil {
			return "", err
		}
		if udf {
			return sevenZip, nil
		}
		return bsdtar, nil
	case SevenZip, Rar:
		return sevenZip, nil
	case Gzip, Compress:
		return "gzip", nil
	case Bzip2:
		return "bzip2", nil
	case Xz, Lzma:
		return "xz", nil
	case Zstd:
		return "zstd", nil
	}
	return "", errors.New("unknown format " + string(f))
}

// UDF detection. The Volume Recognition Sequence starts at byte 32768 with one
// descriptor per 2048-byte sector; a UDF filesystem is announced by a
// descriptor whose identifier (bytes 1-5) is NSR02 or NSR03.
const (
	vrsOffset   = 32768
	sectorSize  = 2048
	vrsMaxScan  = 16
	vrsIDOffset = 1
)

// IsUDF reports whether the disc image at path contains a UDF filesystem.
// bsdtar cannot read UDF, and UDF-only images (such as Windows installation
// media) carry an ISO 9660 "bridge" holding nothing but a README, so they
// must be read through UDF.
func IsUDF(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	buf := make([]byte, vrsMaxScan*sectorSize)
	n, err := f.ReadAt(buf, vrsOffset)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	for off := 0; off+vrsIDOffset+5 <= n; off += sectorSize {
		id := string(buf[off+vrsIDOffset : off+vrsIDOffset+5])
		if id == "NSR02" || id == "NSR03" {
			return true, nil
		}
	}
	return false, nil
}

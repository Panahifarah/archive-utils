package tests

// Builders for archives that no commonly installed tool creates (RPM, CAB,
// RAR, Unix compress) and for deliberately malicious archives.

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"hash/crc32"
)

// cpioEntry is one member of a cpio "newc" archive.
type cpioEntry struct {
	name string
	mode uint32
	data string
}

func newc(entries []cpioEntry) []byte {
	var b bytes.Buffer
	pad := func() {
		for b.Len()%4 != 0 {
			b.WriteByte(0)
		}
	}
	entries = append(entries, cpioEntry{name: "TRAILER!!!"})
	for i, e := range entries {
		fmt.Fprintf(&b, "070701%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X",
			i+1, e.mode, 0, 0, 1, 0, len(e.data), 0, 0, 0, 0, len(e.name)+1, 0)
		b.WriteString(e.name + "\x00")
		pad()
		b.WriteString(e.data)
		pad()
	}
	return b.Bytes()
}

// rpmFixture is a minimal RPM: lead, empty signature and header, and a
// gzip-compressed cpio payload with ./usr and ./etc.
func rpmFixture() []byte {
	var b bytes.Buffer
	lead := make([]byte, 96)
	copy(lead, "\xed\xab\xee\xdb\x03\x00")
	binary.BigEndian.PutUint16(lead[6:], 0)
	binary.BigEndian.PutUint16(lead[8:], 1)
	copy(lead[10:], "fixture")
	binary.BigEndian.PutUint16(lead[76:], 1)
	binary.BigEndian.PutUint16(lead[78:], 5)
	b.Write(lead)
	header := []byte("\x8e\xad\xe8\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")
	b.Write(header) // signature
	b.Write(header) // header
	gz := gzip.NewWriter(&b)
	gz.Write(newc([]cpioEntry{
		{"./usr", 0o40755, ""},
		{"./usr/bin", 0o40755, ""},
		{"./usr/bin/hello", 0o100755, "#!/bin/sh\necho hi\n"},
		{"./etc", 0o40755, ""},
		{"./etc/hello.conf", 0o100644, "x=1\n"},
	}))
	gz.Close()
	return b.Bytes()
}

// cabFixture is a cabinet with one uncompressed file, hello.txt.
func cabFixture() []byte {
	name, data := "hello.txt\x00", "hello cab\n"
	dataOffset := 36 + 8 + 16 + len(name)
	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("MSCF")
	le(uint32(0))
	le(uint32(dataOffset + 8 + len(data))) // cabinet size
	le(uint32(0))
	le(uint32(44)) // offset of the first file entry
	le(uint32(0))
	b.Write([]byte{3, 1})                              // format version 1.3
	le([]uint16{1, 1, 0, 0, 0})                        // folders, files, flags, set id, index
	le(uint32(dataOffset))                             // folder: first data block
	le([]uint16{1, 0})                                 // one block, no compression
	le([]uint32{uint32(len(data)), 0})                 // file: size, offset in folder
	le([]uint16{0, 0x5821, 0, 0x20})                   // folder index, date, time, attributes
	b.WriteString(name)                                // file name
	le(uint32(0))                                      // block checksum (none)
	le([]uint16{uint16(len(data)), uint16(len(data))}) // compressed and plain size
	b.WriteString(data)
	return b.Bytes()
}

// rarFixture is a RAR 4 archive with stored (uncompressed) files.
func rarFixture(files [][2]string) []byte {
	block := func(htype byte, flags uint16, body []byte, extra string) []byte {
		var h bytes.Buffer
		h.WriteByte(htype)
		binary.Write(&h, binary.LittleEndian, flags)
		binary.Write(&h, binary.LittleEndian, uint16(7+len(body)))
		h.Write(body)
		var out bytes.Buffer
		binary.Write(&out, binary.LittleEndian, uint16(crc32.ChecksumIEEE(h.Bytes())))
		out.Write(h.Bytes())
		out.WriteString(extra)
		return out.Bytes()
	}
	var b bytes.Buffer
	b.WriteString("Rar!\x1a\x07\x00")
	b.Write(block(0x73, 0, make([]byte, 6), ""))
	for _, f := range files {
		name, data := f[0], f[1]
		var body bytes.Buffer
		binary.Write(&body, binary.LittleEndian, []uint32{uint32(len(data)), uint32(len(data))})
		body.WriteByte(3) // host OS: Unix
		binary.Write(&body, binary.LittleEndian, []uint32{crc32.ChecksumIEEE([]byte(data)), 0x5a210000})
		body.Write([]byte{20, 0x30}) // version, method: store
		binary.Write(&body, binary.LittleEndian, uint16(len(name)))
		binary.Write(&body, binary.LittleEndian, uint32(0o100644))
		body.WriteString(name)
		b.Write(block(0x74, 0x8000, body.Bytes(), data))
	}
	b.Write(block(0x7b, 0x4000, nil, ""))
	return b.Bytes()
}

// compressFixture is a Unix compress (.Z) stream of data made of literal
// 9-bit LZW codes, which every decoder accepts.
func compressFixture(data string) []byte {
	out := []byte{0x1f, 0x9d, 0x90}
	var bits uint32
	n := 0
	for i := 0; i < len(data); i++ {
		bits |= uint32(data[i]) << n
		for n += 9; n >= 8; n -= 8 {
			out = append(out, byte(bits))
			bits >>= 8
		}
	}
	if n > 0 {
		out = append(out, byte(bits))
	}
	return out
}

// tarMember is one member of a hand-made tar archive.
type tarMember struct {
	name     string
	typeflag byte
	linkname string
}

func tarFixture(members ...tarMember) []byte {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, m := range members {
		h := &tar.Header{Name: m.name, Typeflag: m.typeflag, Linkname: m.linkname, Mode: 0o644, Format: tar.FormatGNU}
		if m.typeflag == tar.TypeReg {
			h.Size = int64(len("pwned\n"))
		}
		tw.WriteHeader(h)
		if m.typeflag == tar.TypeReg {
			tw.Write([]byte("pwned\n"))
		}
	}
	tw.Close()
	return b.Bytes()
}

func zipFixture(names ...string) []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, n := range names {
		f, _ := zw.Create(n)
		f.Write([]byte("pwned\n"))
	}
	zw.Close()
	return b.Bytes()
}

func file(name string) tarMember { return tarMember{name: name, typeflag: tar.TypeReg} }

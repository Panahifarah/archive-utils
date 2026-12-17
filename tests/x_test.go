package tests

import (
	"archive/tar"
	"crypto/rand"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// projArchive builds an archive of src/proj (a single top-level entry) with
// the real tools, independently of c.
func (w *work) projArchive(format, out string) {
	w.t.Helper()
	w.makeTree("src/proj")
	compress := map[string][]string{
		"gz": {"gzip", "-c"}, "bz2": {"bzip2", "-c"}, "xz": {"xz", "-c"},
		"zst": {"zstd", "-qc"}, "lzma": {"xz", "--format=lzma", "-c"},
	}
	tarThen := func(comp string) {
		w.sh("tar", "-cf", out+".plain", "-C", "src", "proj")
		w.shTo(out, compress[comp][0], append(compress[comp][1:], out+".plain")...)
		os.Remove(w.path(out + ".plain"))
	}
	switch format {
	case "tar":
		w.sh("tar", "-cf", out, "-C", "src", "proj")
	case "tar.gz", "tgz":
		tarThen("gz")
	case "tar.bz2", "tbz2", "tbz":
		tarThen("bz2")
	case "tar.xz", "txz":
		tarThen("xz")
	case "tar.zst", "tzst":
		tarThen("zst")
	case "tar.lzma":
		tarThen("lzma")
	case "zip", "jar", "war", "ear":
		w.sh("sh", "-c", `cd src && zip -qry ../tmp.zip proj && mv ../tmp.zip "../$1"`, "sh", out)
	case "7z":
		w.sh("7z", "a", "-bso0", "-bsp0", "-snl", out, "./src/proj")
	case "iso":
		w.sh("bsdtar", "--format", "iso9660", "-cf", out, "-C", "src", "proj")
	case "cpio":
		w.sh("bsdtar", "--format", "newc", "-cf", out, "-C", "src", "proj")
	default:
		w.t.Fatalf("unknown format %s", format)
	}
}

// --- argument parsing -----------------------------------------------------------

func TestXNoArgs(t *testing.T) {
	newWork(t).x().wantStatus(2).wantErr("missing archive operand").wantErr("Try 'x --help'")
}

func TestXInvalidOptions(t *testing.T) {
	w := newWork(t)
	w.x("-z", "a.tar").wantStatus(2).wantErr("invalid option '-z'")
	w.x("--bogus", "a.tar").wantStatus(2).wantErr("unrecognized option '--bogus'")
	w.x("--force=yes", "a.tar").wantStatus(2).wantErr("doesn't allow an argument")
}

func TestXMissingOptionValue(t *testing.T) {
	w := newWork(t)
	w.x("-d").wantStatus(2).wantErr("option '-d' requires an argument")
	w.x("--dest=", "a.tar").wantStatus(2).wantErr("destination must not be empty")
}

func TestXHelpAndVersion(t *testing.T) {
	w := newWork(t)
	if r := w.x("--help").wantStatus(0).wantNoStderr(); !strings.HasPrefix(r.stdout, "Usage: x") {
		t.Fatalf("help: %q", r.stdout)
	}
	if r := w.x("--version").wantStatus(0); r.stdout != "x 1.0.1\n" {
		t.Fatalf("version: %q", r.stdout)
	}
}

func TestXDoubleDash(t *testing.T) {
	require(t, "gzip")
	w := newWork(t)
	w.write("-data.txt", "dash\n")
	w.sh("gzip", "--", "-data.txt")
	w.x("--", "-data.txt.gz").wantStatus(0)
	w.wantFile("-data.txt", "dash\n")
}

func TestXOptionForms(t *testing.T) {
	require(t, "gzip")
	w := newWork(t)
	w.write("a.txt", "a\n")
	w.sh("gzip", "a.txt")
	w.x("-qk", "--dest=out1", "a.txt.gz").wantStatus(0).wantNoStderr()
	w.wantFile("out1/a.txt", "a\n")
	w.x("-dout2", "a.txt.gz", "-q").wantStatus(0) // options after operands
	w.wantFile("out2/a.txt", "a\n")
}

// --- formats --------------------------------------------------------------------

func TestXTarFamily(t *testing.T) {
	require(t, "tar", "gzip", "bzip2", "xz", "zstd", "bsdtar")
	for _, f := range []string{"tar", "tar.gz", "tgz", "tar.bz2", "tbz2", "tbz", "tar.xz", "txz", "tar.zst", "tzst", "tar.lzma"} {
		t.Run(f, func(t *testing.T) {
			w := newWork(t)
			w.projArchive(f, "a."+f)
			w.x("-d", "out", "a."+f).wantStatus(0)
			w.wantListing("out", "proj")
			w.wantSameTree("src/proj", "out/proj")
		})
	}
}

func TestXZipFamily(t *testing.T) {
	require(t, "zip", "bsdtar")
	for _, f := range []string{"zip", "jar", "war", "ear"} {
		t.Run(f, func(t *testing.T) {
			w := newWork(t)
			w.projArchive(f, "a."+f)
			w.x("-d", "out", "a."+f).wantStatus(0)
			w.wantSameTree("src/proj", "out/proj")
		})
	}
}

func TestX7z(t *testing.T) {
	require(t, "7z")
	w := newWork(t)
	w.projArchive("7z", "a.7z")
	w.x("a.7z").wantStatus(0)
	w.wantSameTree("src/proj", "proj")
}

func TestXRar(t *testing.T) {
	require(t, "7z")
	w := newWork(t)
	w.write("a.rar", string(rarFixture([][2]string{{"dir/a.txt", "rar A\n"}, {"b.txt", "rar B\n"}})))
	w.x("a.rar").wantStatus(0)
	w.wantListing("a", "dir", "b.txt") // several top-level entries -> a/
	w.wantFile("a/dir/a.txt", "rar A\n")
	w.wantFile("a/b.txt", "rar B\n")
}

func TestXCab(t *testing.T) {
	require(t, "bsdtar")
	w := newWork(t)
	w.write("a.cab", string(cabFixture()))
	w.x("a.cab").wantStatus(0)
	w.wantFile("hello.txt", "hello cab\n")
}

func TestXISO9660(t *testing.T) {
	require(t, "bsdtar")
	w := newWork(t)
	w.projArchive("iso", "a.iso")
	w.x("a.iso").wantStatus(0)
	w.wantSameTree("src/proj", "proj") // Rock Ridge keeps names and links
}

func TestXISOWithUDF(t *testing.T) {
	require(t, "7z", "genisoimage")
	w := newWork(t)
	w.makeTree("src/proj")
	w.sh("genisoimage", "-quiet", "-udf", "-R", "-o", "a.iso", "src")
	w.x("-v", "a.iso").wantStatus(0).wantErr("using 7z")
	w.wantFile("proj/sub/deeper/deep.txt", "deep\n")
}

func TestXReadOnlyDirectoriesAreCleanedUpOnFailure(t *testing.T) {
	require(t, "bsdtar")
	w := newWork(t)
	w.projArchive("iso", "a.iso") // Rock Ridge directories are read-only
	w.mkdir("proj")
	w.x("a.iso").wantStatus(1).wantErr("already exists")
	w.wantNoTemporaries(".")
}

func TestXCpio(t *testing.T) {
	require(t, "bsdtar")
	w := newWork(t)
	w.projArchive("cpio", "a.cpio")
	w.x("a.cpio").wantStatus(0)
	w.wantSameTree("src/proj", "proj")
}

func TestXDeb(t *testing.T) {
	require(t, "ar", "tar", "xz", "bsdtar")
	w := newWork(t)
	w.write("pkg/control/control", "Package: hello\n")
	w.write("pkg/data/usr/share/doc/hello/README", "doc\n")
	w.write("pkg/debian-binary", "2.0\n")
	w.sh("tar", "-czf", "pkg/control.tar.gz", "-C", "pkg/control", ".")
	w.sh("tar", "-cJf", "pkg/data.tar.xz", "-C", "pkg/data", ".")
	w.sh("sh", "-c", "cd pkg && ar rc ../hello_1.0_all.deb debian-binary control.tar.gz data.tar.xz")
	w.x("hello_1.0_all.deb").wantStatus(0)
	// The payload's single top-level entry is usr, so it lands as ./usr.
	w.wantFile("usr/share/doc/hello/README", "doc\n")
	w.wantAbsent("control")
}

func TestXDebWithoutPayload(t *testing.T) {
	require(t, "ar", "bsdtar")
	w := newWork(t)
	w.write("debian-binary", "2.0\n")
	w.sh("ar", "rc", "bad.deb", "debian-binary")
	w.x("bad.deb").wantStatus(1).wantErr("not a valid Debian package")
	w.wantListing(".", "debian-binary", "bad.deb")
}

func TestXRPM(t *testing.T) {
	require(t, "bsdtar")
	w := newWork(t)
	w.write("hello-1.0.rpm", string(rpmFixture()))
	w.x("hello-1.0.rpm").wantStatus(0)
	w.wantListing("hello-1.0", "usr", "etc")
	w.wantFile("hello-1.0/usr/bin/hello", "#!/bin/sh\necho hi\n")
	if info, _ := os.Stat(w.path("hello-1.0/usr/bin/hello")); info.Mode()&0o100 == 0 {
		t.Fatal("executable bit not preserved")
	}
}

func TestXStandaloneCompressors(t *testing.T) {
	require(t, "gzip", "bzip2", "xz", "zstd")
	w := newWork(t)
	w.write("data", "payload\n")
	w.shTo("data.gz", "gzip", "-c", "data")
	w.shTo("data.bz2", "bzip2", "-c", "data")
	w.shTo("data.xz", "xz", "-c", "data")
	w.shTo("data.zst", "zstd", "-qc", "data")
	w.shTo("data.lzma", "xz", "--format=lzma", "-c", "data")
	for _, ext := range []string{"gz", "bz2", "xz", "zst", "lzma"} {
		w.x("-d", "out-"+ext, "data."+ext).wantStatus(0)
		w.wantFile("out-"+ext+"/data", "payload\n")
		w.wantDir(".")
		if _, err := os.Stat(w.path("data." + ext)); err != nil {
			t.Fatalf("source data.%s removed", ext)
		}
	}
}

func TestXUnixCompress(t *testing.T) {
	require(t, "gzip")
	w := newWork(t)
	w.write("notes.txt.Z", string(compressFixture("hello compress\n")))
	w.x("notes.txt.Z").wantStatus(0)
	w.wantFile("notes.txt", "hello compress\n")
}

func TestXCaseInsensitiveExtension(t *testing.T) {
	require(t, "zip", "bsdtar")
	w := newWork(t)
	w.projArchive("zip", "A.ZIP")
	w.x("A.ZIP").wantStatus(0)
	w.wantDir("proj")
}

// --- destination behaviour ---------------------------------------------------------

func TestXSingleRootIsNotWrapped(t *testing.T) {
	require(t, "tar", "gzip")
	w := newWork(t)
	w.projArchive("tar.gz", "proj-1.0.tar.gz")
	w.x("proj-1.0.tar.gz").wantStatus(0).wantErr("proj-1.0.tar.gz -> proj/")
	w.wantListing(".", "src", "proj-1.0.tar.gz", "proj")
}

func TestXMultipleRootsGetADirectory(t *testing.T) {
	require(t, "tar", "gzip")
	w := newWork(t)
	w.makeTree("src")
	w.sh("tar", "-czf", "bomb.tar.gz", "-C", "src", ".")
	w.x("bomb.tar.gz").wantStatus(0)
	w.wantListing(".", "src", "bomb.tar.gz", "bomb")
	w.wantSameTree("src", "bomb")
	if info, _ := os.Stat(w.path("bomb")); info.Mode().Perm() != 0o755 {
		t.Fatalf("bomb/ mode %v, want 0755 (umask 022)", info.Mode().Perm())
	}
}

func TestXSingleFileRoot(t *testing.T) {
	require(t, "tar")
	w := newWork(t)
	w.write("only.txt", "one\n")
	w.sh("tar", "-cf", "one.tar", "only.txt")
	os.Remove(w.path("only.txt"))
	w.x("one.tar").wantStatus(0)
	w.wantFile("only.txt", "one\n")
}

func TestXEmptyArchives(t *testing.T) {
	require(t, "tar", "bsdtar")
	w := newWork(t)
	w.sh("tar", "-cf", "empty.tar", "-T", "/dev/null")
	w.write("empty.zip", string(zipFixture()))
	w.x("empty.tar", "empty.zip").wantStatus(0).wantErr("'empty.tar' is empty").wantErr("'empty.zip' is empty")
	w.wantListing(".", "empty.tar", "empty.zip")
}

func TestXDestCreatedAndReused(t *testing.T) {
	require(t, "tar", "gzip", "zip")
	w := newWork(t)
	w.projArchive("tar.gz", "a.tar.gz")
	w.write("b.txt", "b\n")
	w.sh("zip", "-q", "b.zip", "b.txt")
	os.Remove(w.path("b.txt"))
	w.x("-d", "new/nested dir", "a.tar.gz", "b.zip").wantStatus(0).wantErr("a.tar.gz -> new/nested dir/proj/")
	w.wantListing("new/nested dir", "proj", "b.txt")
}

func TestXDestIsAFile(t *testing.T) {
	require(t, "gzip")
	w := newWork(t)
	w.write("a", "a\n")
	w.sh("gzip", "a")
	w.write("notadir", "")
	w.x("-d", "notadir", "a.gz").wantStatus(3).wantErr("not a directory")
}

func TestXSpacesEverywhere(t *testing.T) {
	require(t, "tar", "gzip")
	w := newWork(t)
	w.mkdir("in dir")
	w.projArchive("tar.gz", "in dir/my archive.tar.gz")
	w.x("-d", "out dir", "in dir/my archive.tar.gz").wantStatus(0)
	w.wantSameTree("src/proj", "out dir/proj")
}

func TestXExistingFileIsNotOverwritten(t *testing.T) {
	require(t, "gzip")
	w := newWork(t)
	w.write("data", "new\n")
	w.sh("gzip", "data")
	w.write("data", "old\n")
	w.x("data.gz").wantStatus(1).wantErr("'data' already exists (use --force to overwrite)")
	w.wantFile("data", "old\n")
	w.wantNoTemporaries(".")
	w.x("-f", "data.gz").wantStatus(0)
	w.wantFile("data", "new\n")
}

func TestXExistingDirectoryConflictAndMerge(t *testing.T) {
	require(t, "tar", "gzip")
	w := newWork(t)
	w.projArchive("tar.gz", "a.tar.gz")
	w.write("proj/keep.txt", "mine\n")
	w.write("proj/top.txt", "stale\n")
	w.x("a.tar.gz").wantStatus(1)
	w.wantFile("proj/top.txt", "stale\n")
	w.x("--force", "a.tar.gz").wantStatus(0).wantErr("(merged)")
	w.wantFile("proj/keep.txt", "mine\n") // unrelated files survive a merge
	w.wantFile("proj/top.txt", "top\n")   // archived files win
	w.wantFile("proj/sub/deeper/deep.txt", "deep\n")
	w.wantNoTemporaries(".")
}

func TestXForceNeverSwapsFileAndDirectory(t *testing.T) {
	require(t, "tar", "gzip")
	w := newWork(t)
	w.projArchive("tar.gz", "a.tar.gz")
	w.write("proj", "file\n")
	w.x("-f", "a.tar.gz").wantStatus(1).wantErr("cannot replace non-directory")
	w.wantFile("proj", "file\n")
}

func TestXForceNeverOverwritesTheSourceArchive(t *testing.T) {
	require(t, "tar")
	w := newWork(t)
	w.write("self.tar", "inner\n")
	w.sh("tar", "-cf", "outer.tar", "self.tar")
	os.Rename(w.path("outer.tar"), w.path("self.tar")) // self.tar contains a member named self.tar
	before := w.read("self.tar")
	w.x("-f", "self.tar").wantStatus(1).wantErr("contains the source archive")
	if w.read("self.tar") != before {
		t.Fatal("source archive modified")
	}
}

func TestXSourcesArePreserved(t *testing.T) {
	require(t, "tar", "gzip")
	w := newWork(t)
	w.projArchive("tar.gz", "a.tar.gz")
	before := w.read("a.tar.gz")
	w.x("-k", "a.tar.gz").wantStatus(0)
	if w.read("a.tar.gz") != before {
		t.Fatal("source archive modified")
	}
}

func TestXQuietAndStdout(t *testing.T) {
	require(t, "tar", "gzip")
	w := newWork(t)
	w.projArchive("tar.gz", "a.tar.gz")
	w.x("-d", "one", "a.tar.gz").wantStatus(0).wantNoStdout()
	w.x("-q", "-d", "two", "a.tar.gz").wantStatus(0).wantNoStdout().wantNoStderr()
}

func TestXVerboseListsEntries(t *testing.T) {
	require(t, "tar", "gzip")
	w := newWork(t)
	w.projArchive("tar.gz", "a.tar.gz")
	w.x("-v", "a.tar.gz").wantStatus(0).wantNoStdout().wantErr("proj/sub/deeper/deep.txt")
}

func TestXNoColorWhenNotATerminal(t *testing.T) {
	if r := newWork(t).x("missing.tar"); strings.Contains(r.stderr, "\x1b") {
		t.Fatal("escape codes in redirected output")
	}
}

// --- validation and failures -------------------------------------------------------

func TestXInputErrors(t *testing.T) {
	w := newWork(t)
	w.mkdir("adir.tar")
	w.write("unknown.abc", "")
	w.write("..tar", "")
	w.x("missing.tar", "adir.tar", "unknown.abc", "..tar").wantStatus(3).
		wantErr("'missing.tar': no such file").
		wantErr("'adir.tar': not a regular file").
		wantErr("'unknown.abc': unsupported format").
		wantErr("'..tar': cannot derive an output name")
}

func TestXValidationBeforeExtraction(t *testing.T) {
	require(t, "tar", "gzip")
	w := newWork(t)
	w.projArchive("tar.gz", "good.tar.gz")
	w.x("good.tar.gz", "missing.zip").wantStatus(3)
	w.wantAbsent("proj")
}

func TestXCorruptedArchive(t *testing.T) {
	require(t, "tar", "gzip", "bsdtar")
	w := newWork(t)
	w.projArchive("tar.gz", "a.tar.gz")
	w.write("broken.tar.gz", w.read("a.tar.gz")[:300])
	w.x("broken.tar.gz").wantStatus(1).wantErr("extraction failed").wantErr("nothing was written")
	w.wantListing(".", "src", "a.tar.gz", "broken.tar.gz")
}

func TestXCorruptedStandalone(t *testing.T) {
	require(t, "gzip")
	w := newWork(t)
	w.write("fake.gz", "not gzip data\n")
	w.x("fake.gz").wantStatus(1).wantErr("gzip exited with status 1")
	w.wantListing(".", "fake.gz")
}

func TestXOneFailureDoesNotStopTheRest(t *testing.T) {
	require(t, "tar", "gzip", "bsdtar")
	w := newWork(t)
	w.projArchive("tar.gz", "good.tar.gz")
	w.write("bad.tar.gz", "junk\n")
	w.x("bad.tar.gz", "good.tar.gz").wantStatus(1)
	w.wantDir("proj")
	w.wantNoTemporaries(".")
}

func TestXMissingDependency(t *testing.T) {
	require(t, "7z", "zstd")
	w := newWork(t)
	w.projArchive("7z", "a.7z")
	w.write("z", "z\n")
	w.shTo("z.zst", "zstd", "-qc", "z")
	w.withPathWithout("7z", "7zz", "zstd")
	w.x("a.7z", "z.zst").wantStatus(4).
		wantErr("'a.7z': requires '7z', which is not installed").
		wantErr("'z.zst': requires 'zstd', which is not installed")
	w.wantAbsent("proj")
}

// --- unsafe archives ---------------------------------------------------------------

func TestXUnsafeDotDot(t *testing.T) {
	require(t, "bsdtar")
	w := newWork(t)
	w.write("dest/evil.tar", string(tarFixture(file("ok.txt"), file("../evil.txt"))))
	w.write("dest/evil.zip", string(zipFixture("ok.txt", "../evil.txt")))
	w.x("-d", "dest", "dest/evil.tar").wantStatus(1).wantErr("Path contains '..'")
	w.x("-d", "dest", "dest/evil.zip").wantStatus(1)
	w.wantAbsent("evil.txt")
	w.wantListing("dest", "evil.tar", "evil.zip") // all or nothing: not even ok.txt
}

func TestXUnsafeAbsolutePathsAreContained(t *testing.T) {
	require(t, "bsdtar")
	w := newWork(t)
	abs := "/tmp/archive-utils-abs-evil.txt"
	w.write("abs.tar", string(tarFixture(file(abs))))
	w.write("abs.zip", string(zipFixture(abs)))
	w.x("-d", "t", "abs.tar").wantStatus(0)
	w.x("-d", "z", "abs.zip").wantStatus(0)
	w.wantFile("t/tmp/archive-utils-abs-evil.txt", "pwned\n")
	w.wantFile("z/tmp/archive-utils-abs-evil.txt", "pwned\n")
	if _, err := os.Lstat(abs); err == nil {
		t.Fatal("wrote outside the destination")
	}
}

func TestXUnsafeSymlinkEscape(t *testing.T) {
	require(t, "bsdtar")
	w := newWork(t)
	w.mkdir("dest")
	w.write("evil.tar", string(tarFixture(
		tarMember{name: "link", typeflag: tar.TypeSymlink, linkname: ".."},
		file("link/evil.txt"))))
	w.x("-d", "dest", "evil.tar").wantStatus(1)
	w.wantAbsent("evil.txt")
	w.wantListing("dest")
}

func TestXUnsafeHardlinkEscape(t *testing.T) {
	require(t, "bsdtar")
	w := newWork(t)
	w.write("evil.tar", string(tarFixture(
		tarMember{name: "hl", typeflag: tar.TypeLink, linkname: "../../../../etc/hostname"})))
	w.x("evil.tar").wantStatus(1)
	w.wantAbsent("hl")
}

func TestXUnsafeRarIsContained(t *testing.T) {
	require(t, "7z")
	w := newWork(t)
	w.write("dest/evil.rar", string(rarFixture([][2]string{{"../evil.txt", "pwned\n"}})))
	w.x("-d", "dest", "dest/evil.rar")
	w.wantAbsent("evil.txt") // 7-Zip rewrites ".." so the entry stays inside dest
}

// --- shells ------------------------------------------------------------------------

func TestXRunsFromZsh(t *testing.T) {
	require(t, "zsh", "gzip")
	w := newWork(t)
	w.write("f", "z\n")
	w.sh("gzip", "f")
	w.sh("zsh", "-fc", `"$1" -q -d "out dir" f.gz`, "zsh", xBin)
	w.wantFile("out dir/f", "z\n")
}

// --- progress display -----------------------------------------------------------

// onTerminal runs a shell command line under a pseudo-terminal (util-linux
// script) of 90 columns and returns everything written to it.
func (w *work) onTerminal(cmdline string) string {
	w.t.Helper()
	cmd := exec.Command("script", "-qec", "stty cols 90 rows 30; "+cmdline, "/dev/null")
	cmd.Dir = w.dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	out, err := cmd.Output()
	if err != nil {
		w.t.Fatalf("%s: %v\n%s", cmdline, err, out)
	}
	return string(out)
}

// slowArchive writes a bzip2 tar of incompressible data that takes a moment
// to extract, so the progress display has time to appear.
func (w *work) slowArchive(name string) {
	w.t.Helper()
	data := make([]byte, 24<<20)
	rand.Read(data)
	w.write("src/big", string(data))
	w.sh("tar", "-cjf", name, "src")
}

func TestXProgressOnTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	require(t, "script", "stty", "tar", "bzip2", "bsdtar")
	w := newWork(t)
	w.slowArchive("big.tar.bz2")
	out := w.onTerminal(xBin + " -d out big.tar.bz2")
	for _, want := range []string{"extract", "█", "░", "data ", " / 24.", " MiB/s"} {
		if !strings.Contains(out, want) {
			t.Errorf("display lacks %q", want)
		}
	}
	// The display is erased; only the result line remains after it.
	if !strings.HasSuffix(out, "\r\x1b[2K\x1b[1A\x1b[2K\x1b[1A\x1b[2Kx: big.tar.bz2 -> out/src/\r\n") {
		t.Errorf("display not erased before the result: %q", out[max(0, len(out)-200):])
	}
	w.wantSameTree("src", "out/src")
}

func TestXProgressRespectsQuietAndNoColor(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	require(t, "script", "stty", "tar", "bzip2", "bsdtar")
	w := newWork(t)
	w.slowArchive("big.tar.bz2")
	if out := w.onTerminal(xBin + " -q -d q big.tar.bz2"); out != "" {
		t.Errorf("-q printed %q", out)
	}
	out := w.onTerminal("NO_COLOR=1 " + xBin + " -d nc big.tar.bz2")
	if !strings.Contains(out, "█") || strings.Contains(out, "\x1b[38;2") {
		t.Errorf("NO_COLOR display: %q", out[:min(len(out), 300)])
	}
}

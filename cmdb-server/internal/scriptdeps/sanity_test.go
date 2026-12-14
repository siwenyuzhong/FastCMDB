package scriptdeps

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestExpandAndBundle(t *testing.T) {
	// build a fake wheel (zip) with a package dir
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	f, _ := zw.Create("requests/__init__.py")
	f.Write([]byte("print('ok')"))
	f2, _ := zw.Create("../evil.py")
	f2.Write([]byte("bad"))
	zw.Close()

	files, err := expandZip(zbuf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "requests/__init__.py" {
		t.Fatalf("unexpected zip expansion: %+v", files)
	}

	// build tar.gz
	var tbuf bytes.Buffer
	gw := gzip.NewWriter(&tbuf)
	tw := tar.NewWriter(gw)
	body := []byte("x=1")
	tw.WriteHeader(&tar.Header{Name: "pkg/mod.py", Mode: 0644, Size: int64(len(body)), Typeflag: tar.TypeReg})
	tw.Write(body)
	tw.Close()
	gw.Close()
	files, err = expandTar(tbuf.Bytes())
	if err != nil || len(files) != 1 || files[0].Name != "pkg/mod.py" {
		t.Fatalf("tar expand: %v %+v", err, files)
	}

	// bundle write
	dir := t.TempDir()
	mainPath, err := WriteBundleToDir(dir, "main.py", "print(1)", files)
	if err != nil {
		t.Fatal(err)
	}
	if mainPath != filepath.Join(dir, "main.py") {
		t.Fatal("bad main path")
	}
	if _, err := os.Stat(filepath.Join(dir, "pkg/mod.py")); err != nil {
		t.Fatal("dep not written", err)
	}

	// tar.gz bundle for SSH
	tarball, err := BuildTarGz("main.py", "print(1)", files)
	if err != nil {
		t.Fatal(err)
	}
	if len(tarball) == 0 {
		t.Fatal("empty tarball")
	}
}

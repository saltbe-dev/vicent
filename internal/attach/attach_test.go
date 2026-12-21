package attach

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var png = []byte("\x89PNG\r\n\x1a\n0000rest")

func TestAdd(t *testing.T) {
	st := &Store{Dir: t.TempDir()}
	fs, _, err := st.Add("p1", "My Logo (final).PNG", bytes.NewReader(png))
	if err != nil || len(fs) != 1 || fs[0].Name != "my-logo-final.png" || fs[0].Kind != Image || fs[0].Mime != "image/png" {
		t.Fatalf("%v %+v", err, fs)
	}
	if f, path, err := st.Get("p1", fs[0].ID); err != nil || f.Name != fs[0].Name || filepath.Dir(filepath.Dir(path)) != filepath.Join(st.Dir, "p1") {
		t.Fatalf("get %v %q", err, path)
	}
	// A name that lies about its content, a video, an unknown kind, an empty file.
	var no Refused
	if _, _, err := st.Add("p1", "page.png", strings.NewReader("<html><script>")); !errors.As(err, &no) {
		t.Fatalf("html as png: %v", err)
	}
	if _, _, err := st.Add("p1", "clip.mov", strings.NewReader("x")); err != ErrVideo {
		t.Fatalf("video: %v", err)
	}
	if _, _, err := st.Add("p1", "page.html", strings.NewReader("<p>")); !errors.As(err, &no) {
		t.Fatalf("html: %v", err)
	}
	if _, _, err := st.Add("p1", "a.txt", strings.NewReader("")); !errors.As(err, &no) {
		t.Fatalf("empty: %v", err)
	}
	if _, _, err := st.Add("../x", "a.txt", strings.NewReader("x")); err == nil {
		t.Fatal("a scope out")
	}
	// SVG is text with <svg; a text is valid UTF-8 without NUL.
	if fs, _, err := st.Add("p1", "icon.svg", strings.NewReader(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`)); err != nil || fs[0].Kind != Image {
		t.Fatalf("svg %v", err)
	}
	if _, _, err := st.Add("p1", "notes.md", bytes.NewReader([]byte{'a', 0, 'b'})); err == nil {
		t.Fatal("binary as md")
	}
	if len(st.List("p1")) != 2 {
		t.Fatalf("list %d", len(st.List("p1")))
	}
	if err := st.Remove("p1", fs[0].ID); err != nil || len(st.List("p1")) != 1 {
		t.Fatalf("remove %v", err)
	}
	// HEIC without a converter is refused in words; with one it is a JPEG.
	heic := []byte("\x00\x00\x00\x18ftypheic0000")
	if _, _, err := st.Add("p1", "IMG_1.HEIC", bytes.NewReader(heic)); !errors.As(err, &no) || !strings.Contains(no.Why, "JPEG") {
		t.Fatalf("heic: %v", err)
	}
	st.HEIC = func(src, dst string) error { return os.WriteFile(dst, []byte("\xff\xd8\xff rest"), 0o600) }
	if fs, _, err := st.Add("p1", "IMG_1.HEIC", bytes.NewReader(heic)); err != nil || fs[0].Name != "img_1.jpg" || fs[0].From != "img_1.heic" {
		t.Fatalf("heic converted: %v %+v", err, fs)
	}
}

func TestZip(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	add := func(name string, data []byte) {
		w, _ := z.Create(name)
		w.Write(data)
	}
	add("brand/logo.png", png)
	add("../../escape.txt", []byte("out"))
	add("fonts/Inter.woff2", []byte("wOF2rest"))
	add(".env", []byte("SECRET=1"))
	add("__MACOSX/._logo.png", []byte("junk"))
	add("inner.zip", []byte("PK\x03\x04"))
	add("run.sh", []byte("#!/bin/sh"))
	h := &zip.FileHeader{Name: "link.png"}
	h.SetMode(os.ModeSymlink | 0o777)
	w, _ := z.CreateHeader(h)
	w.Write([]byte("/etc/passwd"))
	z.Close()
	st := &Store{Dir: t.TempDir()}
	fs, no, err := st.Add("p1", "Kit.zip", &b)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range fs {
		names = append(names, f.Name+"<"+f.From)
	}
	if strings.Join(names, ",") != "logo.png<kit.zip,escape.txt<kit.zip,inter.woff2<kit.zip" {
		t.Fatalf("taken %v", names)
	}
	if len(no) != 3 { // inner.zip, run.sh, link.png
		t.Fatalf("refused %+v", no)
	}
	// Nothing was written outside the scope.
	if _, err := os.Stat(filepath.Join(st.Dir, "escape.txt")); err == nil {
		t.Fatal("escaped")
	}
}

func TestCheck(t *testing.T) {
	if Check("a.png", 31<<20) == "" || Check("a.exe", 1) == "" || Check("a.mp4", 1) != ErrVideo.Error() || Check("a.ttf", 100) != "" {
		t.Fatal("check")
	}
}

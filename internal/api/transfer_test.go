package api

import (
	"archive/tar"
	"bytes"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func TestHostileTar(t *testing.T) {
	for _, name := range []string{"../bad", "/bad", "gathered/covers/../x", "gathered/covers/link"} {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		h := &tar.Header{Name: name, Mode: 0666}
		if name == "gathered/covers/link" {
			h.Typeflag = tar.TypeSymlink
			h.Linkname = "bad"
		}
		tw.WriteHeader(h)
		tw.Close()
		if err := extract(t.Context(), &buf, t.TempDir(), true); err == nil {
			t.Fatal(name)
		}
	}
}
func TestPartialCheckin(t *testing.T) {
	_, factory := setup(t)
	s := factory("me")
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir() + "/checkout"
	if err = s.Checkout(t.Context(), b.ID, dir); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(b.WorkDir + "/pipeline.json")
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	tw.WriteHeader(&tar.Header{Name: "pipeline.json", Mode: 0666, Size: int64(len(before))})
	tw.Write(before)
	tw.Close()
	req := httptest.NewRequest("POST", "/api/v1/checkin", bytes.NewReader(buf.Bytes()[:len(buf.Bytes())-1024]))
	req.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	NewServer(factory, "secret").ServeHTTP(w, req)
	after, _ := os.ReadFile(b.WorkDir + "/pipeline.json")
	got, _ := s.Resolve(t.Context(), b.ID)
	if w.Code < 400 || string(before) != string(after) || got.Status != book.CheckedOut {
		t.Fatal(w.Code, got)
	}
}
func TestRemoteCheckout(t *testing.T) {
	_, factory := setup(t)
	s := client(t, NewServer(factory, "secret"))
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir() + "/out"
	if err = s.Checkout(t.Context(), b.ID, dir); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(dir + "/pipeline.json"); err != nil {
		t.Fatal(err)
	}
	if err = s.Checkin(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	got, err := s.Resolve(t.Context(), b.ID)
	if err != nil || got.Status != b.Status {
		t.Fatal(got, err)
	}
	if err = s.Checkout(t.Context(), b.ID, t.TempDir()+"/out"); err != nil {
		t.Fatal(err)
	}
	if err = s.Discard(t.Context(), b.ID); err != nil {
		t.Fatal(err)
	}
}
func TestRemoteCover(t *testing.T) {
	_, factory := setup(t)
	s := client(t, NewServer(factory, "secret"))
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 12, 12)))
	if err = s.SetCover(t.Context(), b.ID, img.Bytes()); err != nil {
		t.Fatal(err)
	}
	d, err := s.Show(t.Context(), b.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(b.WorkDir + "/" + d.Document.Corrections["cover"].Value)
	if err != nil || !bytes.Equal(data, img.Bytes()) {
		t.Fatal(err)
	}
	if err = s.SetCover(t.Context(), b.ID, []byte("bad")); err == nil {
		t.Fatal("accepted invalid cover")
	}
	d.Document.Editions = []book.Edition{{Cover: &book.Cover{File: d.Document.Corrections["cover"].Value}}}
	if err = d.Document.Save(b.WorkDir + "/pipeline.json"); err != nil {
		t.Fatal(err)
	}
	data, err = s.EditionCover(t.Context(), b.ID, 1)
	if err != nil || !bytes.Equal(data, img.Bytes()) {
		t.Fatal(err)
	}
	if _, err = s.EditionCover(t.Context(), b.ID, 2); err == nil {
		t.Fatal("accepted unknown edition")
	}
}

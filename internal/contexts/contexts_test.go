package contexts

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestPickOrder(t *testing.T) {
	c := Config{Current: "one", Contexts: map[string]Context{"one": {Name: "one"}, "two": {Name: "two"}}}
	for _, v := range []struct{ flag, env, want string }{{"local", "two", "local"}, {"", "two", "two"}, {"", "", "one"}} {
		got, err := c.Pick(v.flag, v.env)
		if err != nil || got.Name != v.want {
			t.Fatal(got, err)
		}
	}
}
func TestUnknownContextFails(t *testing.T) {
	if _, err := (Config{}).Pick("nope", ""); err == nil {
		t.Fatal("unknown context")
	}
}
func TestLocalIsReserved(t *testing.T) {
	p := t.TempDir() + "/config.toml"
	c := Config{Contexts: map[string]Context{"local": {Name: "local"}}}
	if err := c.Save(p); err == nil {
		t.Fatal("reserved")
	}
	os.WriteFile(p, []byte("[contexts.local]\nserver='http://localhost'\n"), 0600)
	if _, err := Load(p); err == nil {
		t.Fatal("reserved")
	}
}
func TestMissingFileIsLocal(t *testing.T) {
	p := t.TempDir() + "/config.toml"
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	v, err := c.Pick("", "")
	if err != nil || v.Name != "local" {
		t.Fatal(v, err)
	}
	c.Current = "one"
	c.Contexts["one"] = Context{Name: "one", Server: "https://example.org", TokenCommand: []string{"op", "read"}, Paths: []Mapping{{"/a", "/b"}}}
	if err = c.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatal(got, err)
	}
	info, _ := os.Stat(p)
	if info.Mode().Perm() != 0600 {
		t.Fatal(info.Mode())
	}
}
func TestMapPath(t *testing.T) {
	c := Context{Name: "remote", Paths: []Mapping{{"/a", "/b"}, {"/a/c", "/d"}, {"/Volumes/Med", "/x"}}}
	for _, v := range []struct{ path, cwd, want string }{{"/a/c/book", "", "/d/book"}, {"/a/other", "", "/b/other"}, {"/Volumes/Media", "", "/Volumes/Media"}, {"a/c/book", "/", "/d/book"}, {"/q/../q", "", "/q/../q"}} {
		got, err := c.MapPath(v.path, v.cwd)
		if err != nil || got != v.want {
			t.Fatal(v, got, err)
		}
	}
	if _, err := c.MapPath("book", "/tmp"); err == nil {
		t.Fatal("relative without mapping")
	}
	if got, err := (Context{Name: "local"}).MapPath("book", "/tmp"); err != nil || got != "/tmp/book" {
		t.Fatal(got, err)
	}
}
func TestStalePartial(t *testing.T) {
	path := t.TempDir() + "/config.toml"
	os.WriteFile(path+".partial", []byte("old"), 0600)
	c := Config{Current: "local"}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "local") {
		t.Fatal(err, string(data))
	}
}

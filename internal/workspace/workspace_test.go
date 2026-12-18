package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func setup(t *testing.T) *Workspace {
	t.Helper()
	root := t.TempDir()
	ws, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return ws
}

func TestResolveInside(t *testing.T) {
	ws := setup(t)
	got, err := ws.Resolve("sub/dir/file.txt")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	want := filepath.Join(ws.Root, "sub/dir/file.txt")
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestResolveDotDot(t *testing.T) {
	ws := setup(t)
	if _, err := ws.Resolve("../outside.txt"); err == nil {
		t.Fatal("ожидалась ошибка выхода за область")
	}
}

func TestResolveAbsoluteOutside(t *testing.T) {
	ws := setup(t)
	if _, err := ws.Resolve("/etc/passwd"); err == nil {
		t.Fatal("ожидалась ошибка для абсолютного пути вне области")
	}
}

func TestResolveAbsoluteInside(t *testing.T) {
	ws := setup(t)
	p := filepath.Join(ws.Root, "a.txt")
	got, err := ws.Resolve(p)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != p {
		t.Fatalf("got %q want %q", got, p)
	}
}

func TestResolveSymlinkEscape(t *testing.T) {
	ws := setup(t)
	outside := t.TempDir()
	link := filepath.Join(ws.Root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink недоступен: %v", err)
	}
	if _, err := ws.Resolve("link/evil.txt"); err == nil {
		t.Fatal("ожидалась ошибка: symlink ведёт за область")
	}
}

func TestResolveNonExistentFile(t *testing.T) {
	ws := setup(t)
	got, err := ws.Resolve("new/deep/file.txt")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !filepath.IsAbs(got) {
		t.Fatal("ожидался абсолютный путь")
	}
}

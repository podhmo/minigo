package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	tmp, _ := os.MkdirTemp("", "x")
	defer os.RemoveAll(tmp)
	show := func(a ...any) { fmt.Print(strings.ReplaceAll(fmt.Sprintln(a...), tmp, "TMP")) }
	os.WriteFile(filepath.Join(tmp, "out.txt"), []byte("outside"), 0o600)
	d := filepath.Join(tmp, "d")
	os.Mkdir(d, 0o700)
	os.Chdir(tmp)
	os.Symlink(filepath.Join(tmp, "out.txt"), filepath.Join(d, "esc"))
	for _, p := range []string{d, "d", "none"} {
		r, err := os.OpenRoot(p)
		show(p, err, r == nil)
		if err != nil {
			continue
		}
		show(r.Name())
		f, err := r.Create("a.txt")
		show(f.Name(), err)
		io.WriteString(f, "hello")
		f.Close()
		b, err := fs.ReadFile(r.FS(), "a.txt")
		show(string(b), err)
		for _, n := range []string{"esc", "../out.txt", "no", "a.txt"} {
			f, err := r.Open(n)
			show(n, f == nil, err, errors.Is(err, fs.ErrNotExist))
			_, err = fs.Stat(r.FS(), n)
			show(err)
			f, err = os.OpenInRoot(p, n)
			show(f == nil, err)
		}
		show(r.Mkdir("s", 0o700))
		s, err := r.OpenRoot("s")
		show(s.Name(), err)
		fi, err := r.Stat("a.txt")
		show(fi.Name(), fi.Size(), err)
		show(r.Remove("a.txt"), r.RemoveAll("s"), r.Close())
		_, err = r.Open("a")
		show(err)
		var x any = r
		_, ok := x.(*os.Root)
		show(ok, fmt.Sprintf("%T", x))
	}
	l := []any{nil, 1}
	l[0] = l
	p := &l[0]
	fmt.Println(typ(l), typ(p))
	l[0] = p
	fmt.Println(typ(l), typ(p))
}
func typ[T any](v T) string { return fmt.Sprintf("%T", v) }

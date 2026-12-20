package sessions

import (
	"bytes"
	"io"
	"os"
)

// tail lit un fichier de lignes en ne relisant que ce qui est nouveau.
type tail struct {
	file string
	pos  int64
	rest []byte // ligne pas encore terminée
}

func (t *tail) each(line func([]byte)) {
	f, err := os.Open(t.file)
	if err != nil {
		return
	}
	defer f.Close()
	if _, err := f.Seek(t.pos, io.SeekStart); err != nil {
		return
	}
	buf := make([]byte, 1<<20)
	for {
		n, err := f.Read(buf)
		t.pos += int64(n)
		t.rest = append(t.rest, buf[:n]...)
		if end := bytes.LastIndexByte(t.rest, '\n'); end >= 0 {
			for _, l := range bytes.Split(t.rest[:end], []byte{'\n'}) {
				line(l)
			}
			t.rest = append([]byte(nil), t.rest[end+1:]...)
		}
		if err != nil || n == 0 {
			return
		}
	}
}

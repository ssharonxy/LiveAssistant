package collector

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

type recording struct {
	dir    string
	length int
	files  map[string]*segment
	sums   map[string]string
}
type segment struct {
	seq  int
	file *os.File
}

func begin(c Config, sources []Source) (*recording, error) {
	dir := filepath.Join(c.Root, c.Mode, c.Session, c.Trial, c.ID)
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return nil, err
	}
	// Never append to a previous attempt, including an interrupted one.
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	a := &recording{dir: dir, length: c.Segment, files: map[string]*segment{}, sums: map[string]string{}}
	safe := append([]Source(nil), sources...)
	for i := range safe {
		s := &safe[i]
		s.File = ""
		s.URL = ""
		s.DeviceURL = ""
		s.PasswordEnv = ""
		s.Target = ""
	}
	c.Root = ""
	c.Allow = nil
	c.Sources = safe
	if err := a.save("context.json", c); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *recording) commit(f *os.File) error {
	err := f.Sync()
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	name := f.Name()[:len(f.Name())-len(".partial")]
	input, err := os.Open(f.Name())
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(h, input)
	input.Close()
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), name); err != nil {
		return err
	}
	a.sums[filepath.Base(name)] = fmt.Sprintf("%x", h.Sum(nil))
	return nil
}

func (a *recording) save(name string, data any) error {
	f, err := os.OpenFile(filepath.Join(a.dir, name+".partial"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = json.NewEncoder(f).Encode(data); err != nil {
		f.Close()
		return err
	}
	return a.commit(f)
}

func (a *recording) append(name string, elapsed time.Duration, v any) error {
	seq := int(elapsed.Seconds()) / a.length
	seg := a.files[name]
	if seg == nil || seq != seg.seq {
		if seg != nil {
			delete(a.files, name)
			if err := a.commit(seg.file); err != nil {
				return err
			}
		}
		path := filepath.Join(a.dir, fmt.Sprintf("%s-%06d.jsonl.partial", name, seq))
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		seg = &segment{seq, file}
		a.files[name] = seg
	}
	return json.NewEncoder(seg.file).Encode(v)
}

func (a *recording) seal(q any, prior error) error {
	for _, seg := range a.files {
		if e := a.commit(seg.file); prior == nil {
			prior = e
		}
	}
	if prior != nil {
		return prior
	}
	if e := a.save("quality.json", q); e != nil {
		return e
	}
	return a.save("checksums.json", a.sums)
}

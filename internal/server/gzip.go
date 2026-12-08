package server

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"sync"
)

// gzipMinBytes is the smallest file worth compressing.
const gzipMinBytes = 1024

// gzipTypes are the file extensions that are sent compressed. Images and
// fonts are already compressed.
var gzipTypes = map[string]bool{
	".html": true, ".js": true, ".css": true, ".json": true,
	".svg": true, ".md": true, ".txt": true, ".map": true,
}

// gzipCache holds compressed copies of UI files. The UI files never change
// while the server runs, so each one is compressed once, on first request.
type gzipCache struct {
	ui    fs.FS
	files sync.Map // name -> *gzipEntry
}

type gzipEntry struct {
	once sync.Once
	data []byte // nil when the file is not worth compressing
}

// get returns the compressed file, or nil when it should be sent as is.
func (c *gzipCache) get(name string) []byte {
	if !gzipTypes[path.Ext(name)] {
		return nil
	}
	v, _ := c.files.LoadOrStore(name, &gzipEntry{})
	e := v.(*gzipEntry)
	e.once.Do(func() { e.data = compress(c.ui, name) })
	return e.data
}

func compress(ui fs.FS, name string) []byte {
	raw, err := fs.ReadFile(ui, name)
	if err != nil || len(raw) < gzipMinBytes {
		return nil
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := zw.Write(raw); err != nil {
		return nil
	}
	if err := zw.Close(); err != nil {
		return nil
	}
	if buf.Len() >= len(raw) {
		return nil
	}
	return buf.Bytes()
}

// acceptsGzip reports whether an Accept-Encoding header allows gzip.
func acceptsGzip(header string) bool {
	star := false
	for part := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(part, ";")
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "gzip" && name != "*" {
			continue
		}
		ok := true
		for p := range strings.SplitSeq(params, ";") {
			k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
			if strings.EqualFold(strings.TrimSpace(k), "q") {
				if q, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && q == 0 {
					ok = false
				}
			}
		}
		if name == "gzip" {
			return ok
		}
		star = ok
	}
	return star
}

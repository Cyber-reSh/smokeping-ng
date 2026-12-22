package api

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"math"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
)

// compressible lists the content types that gain from gzip; fonts and images are compressed already.
var compressible = map[string]bool{
	"application/json": true, "text/html": true, "text/css": true, "text/javascript": true,
	"application/javascript": true, "image/svg+xml": true, "text/plain": true,
}

func isCompressible(contentType string) bool {
	kind, _, err := mime.ParseMediaType(contentType)
	return err == nil && compressible[kind]
}

// acceptsGzip says whether the client takes gzip.
func acceptsGzip(r *http.Request) bool { return weightOf(r, "gzip") > 0 }

// weightOf reads how much a client wants a coding from its Accept-Encoding header: 0 when it does not take the coding
// (also with q=0), 1 when it names no weight.
func weightOf(r *http.Request, coding string) float64 {
	for _, part := range strings.Split(strings.Join(r.Header.Values("Accept-Encoding"), ","), ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if name = strings.TrimSpace(name); !strings.EqualFold(name, coding) {
			continue
		}
		key, value, weighted := strings.Cut(strings.TrimSpace(params), "=")
		if weighted && strings.EqualFold(strings.TrimSpace(key), "q") {
			q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil {
				return 0
			}
			return q
		}
		return 1
	}
	return 0
}

var gzipWriters = sync.Pool{New: func() any { return gzip.NewWriter(io.Discard) }}

// compress sends answers to GET requests with gzip when they reach server.compress_min_bytes and the client takes
// it. Shorter ones go out as they are: compression would make them larger.
func (s *server) compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		least := s.Settings.Current().Int("server.compress_min_bytes")
		if least <= 0 || r.Method != http.MethodGet || !acceptsGzip(r) {
			next.ServeHTTP(w, r)
			return
		}
		cw := &compressWriter{ResponseWriter: w, least: least, status: http.StatusOK}
		defer cw.finish()
		next.ServeHTTP(cw, r)
	})
}

// compressWriter holds the start of an answer back until it knows whether the answer is worth compressing.
type compressWriter struct {
	http.ResponseWriter
	least  int
	status int
	held   bytes.Buffer
	gz     *gzip.Writer
	direct bool // the answer goes out as it is
}

func (w *compressWriter) WriteHeader(status int) {
	if w.gz == nil && !w.direct {
		w.status = status
	}
}

func (w *compressWriter) Write(b []byte) (int, error) {
	switch {
	case w.gz != nil:
		return w.gz.Write(b)
	case w.direct:
		return w.ResponseWriter.Write(b)
	}
	h := w.Header()
	if h.Get("Content-Type") == "" {
		h.Set("Content-Type", http.DetectContentType(b))
	}
	if w.status != http.StatusOK || h.Get("Content-Encoding") != "" || !isCompressible(h.Get("Content-Type")) {
		if err := w.passOn(); err != nil {
			return 0, err
		}
		return w.ResponseWriter.Write(b)
	}
	w.held.Write(b)
	if w.held.Len() < w.least {
		return len(b), nil
	}
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	h.Add("Vary", "Accept-Encoding")
	w.ResponseWriter.WriteHeader(w.status)
	w.gz = gzipWriters.Get().(*gzip.Writer)
	w.gz.Reset(w.ResponseWriter)
	if _, err := w.gz.Write(w.held.Bytes()); err != nil {
		return 0, err
	}
	return len(b), nil
}

// passOn sends what was held back unchanged and lets the rest through.
func (w *compressWriter) passOn() error {
	w.direct = true
	w.ResponseWriter.WriteHeader(w.status)
	if w.held.Len() == 0 {
		return nil
	}
	_, err := w.ResponseWriter.Write(w.held.Bytes())
	return err
}

func (w *compressWriter) finish() {
	switch {
	case w.gz != nil:
		_ = w.gz.Close()
		w.gz.Reset(io.Discard)
		gzipWriters.Put(w.gz)
	case !w.direct:
		_ = w.passOn()
	}
}

// assetFiles remembers the compressed scripts and styles of the interface, so each is compressed once.
type assetFiles struct {
	mu     sync.Mutex
	zipped map[string][]byte
}

// gzipped returns a file compressed as small as gzip can make it.
func (a *assetFiles) gzipped(web fs.FS, name string) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if b, ok := a.zipped[name]; ok {
		return b, nil
	}
	raw, err := fs.ReadFile(web, name)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	zw, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(raw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if a.zipped == nil {
		a.zipped = map[string][]byte{}
	}
	a.zipped[name] = out.Bytes()
	return out.Bytes(), nil
}

// brotliSuffix is the ending of the files that web/scripts/precompress.mjs writes next to the scripts and styles.
const brotliSuffix = ".br"

// compressed returns the smallest form of a file the client takes: the brotli file made at build time, else gzip.
// The empty coding means that the file goes out as it is.
func (s *server) compressed(r *http.Request, name string) (body []byte, coding string) {
	br, gz := weightOf(r, "br"), weightOf(r, "gzip")
	if br > 0 && br >= gz {
		if body, err := fs.ReadFile(s.Web, name+brotliSuffix); err == nil {
			return body, "br"
		}
	}
	if gz > 0 {
		if body, err := s.files.gzipped(s.Web, name); err == nil {
			return body, "gzip"
		}
	}
	return nil, ""
}

// assets serves the scripts, styles and fonts of the interface. Their names carry a hash of the content, so a browser
// may keep them for server.asset_cache_days without asking again.
func (s *server) assets(w http.ResponseWriter, r *http.Request) {
	if !onlyRead(w, r) {
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if s.Web == nil || strings.HasSuffix(r.URL.Path, "/") {
		http.NotFound(w, r)
		return
	}
	info, err := fs.Stat(s.Web, name)
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	v := s.Settings.Current()
	if keep := int(v.Duration("server.asset_cache_days").Seconds()); keep > 0 {
		w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(keep)+", immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	contentType := mime.TypeByExtension(path.Ext(name))
	least := v.Int("server.compress_min_bytes")
	if least > 0 && info.Size() >= int64(least) && isCompressible(contentType) {
		w.Header().Add("Vary", "Accept-Encoding")
		if body, coding := s.compressed(r, name); coding != "" {
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Content-Encoding", coding)
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			_, _ = w.Write(body)
			return
		}
	}
	http.ServeFileFS(w, r, s.Web, name)
}

// rounded cuts a number to the given decimals. The graph needs microseconds at most; the digits beyond only make the
// answers longer.
func rounded(v float64, decimals int) float64 {
	f := math.Pow10(decimals)
	return math.Round(v*f) / f
}

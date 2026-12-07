package api

import (
	"compress/gzip"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/MateoV101/shadowsync-server/internal/httpx"
)

const gzipMinSize = 1024

var gzipPool = sync.Pool{New: func() any { w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed); return w }}

var incompressible = map[string]bool{
	".gz": true, ".tgz": true, ".zip": true, ".7z": true, ".xz": true, ".bz2": true, ".zst": true, ".rar": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".mp4": true, ".mov": true, ".mp3": true,
	".pdf": true, ".docx": true, ".xlsx": true, ".pptx": true, ".jar": true, ".apk": true, ".ipa": true, ".kdbx": true,
}

func Compressible(p string) bool { return !incompressible[strings.ToLower(path.Ext(p))] }

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		enc, q, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(enc), "gzip") && strings.TrimSpace(q) != "q=0" {
			return true
		}
	}
	return false
}

type gzipWriter struct {
	http.ResponseWriter
	r       *http.Request
	gz      *gzip.Writer
	decided bool
}

func (g *gzipWriter) decide(status int) {
	if g.decided {
		return
	}
	g.decided = true
	h := g.Header()
	if status != http.StatusOK || g.r.Method == http.MethodHead || h.Get("Content-Encoding") != "" ||
		strings.HasPrefix(h.Get("Content-Type"), "text/event-stream") || h.Get("Content-Type") == "application/zip" {
		return
	}
	if cl, err := strconv.ParseInt(h.Get("Content-Length"), 10, 64); err == nil && cl < gzipMinSize {
		return
	}
	if strings.Contains(g.r.URL.Path, "/files/") && !Compressible(g.r.URL.Path) {
		return
	}
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	h.Add("Vary", "Accept-Encoding")
	gz, ok := gzipPool.Get().(*gzip.Writer)
	if !ok {
		gz, _ = gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	}
	g.gz = gz
	g.gz.Reset(g.ResponseWriter)
}

func (g *gzipWriter) WriteHeader(code int) {
	g.decide(code)
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipWriter) Write(b []byte) (int, error) {
	if !g.decided {
		g.WriteHeader(http.StatusOK)
	}
	if g.gz != nil {
		return g.gz.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

func (g *gzipWriter) Flush() {
	if g.gz != nil {
		_ = g.gz.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func (g *gzipWriter) abort() {
	if g.gz != nil {
		g.gz.Reset(io.Discard)
		gzipPool.Put(g.gz)
		g.gz = nil
	}
}

func (g *gzipWriter) close() {
	if g.gz != nil {
		_ = g.gz.Close()
		gzipPool.Put(g.gz)
		g.gz = nil
	}
}

func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !acceptsGzip(r) || strings.HasSuffix(r.URL.Path, "/events") {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipWriter{ResponseWriter: w, r: r}
		defer gw.close()
		next.ServeHTTP(gw, r)
	})
}

func requestBody(w http.ResponseWriter, r *http.Request) (io.Reader, bool, bool) {
	switch enc := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding"))); enc {
	case "", "identity":
		return r.Body, false, true
	case "gzip":
		zr, err := gzip.NewReader(r.Body)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid gzip body")
			return nil, true, false
		}
		zr.Multistream(false)
		return zr, true, true
	default:
		httpx.Error(w, http.StatusUnsupportedMediaType, "unsupported Content-Encoding "+enc)
		return nil, false, false
	}
}

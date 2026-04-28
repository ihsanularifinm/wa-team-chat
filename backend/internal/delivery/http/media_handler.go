package http

import (
	"net/http"
	"path/filepath"
	"strings"
)

// MediaHandler men-serve file dari folder uploads. Auth wajib (di-mount di group ber-auth).
type MediaHandler struct {
	BaseDir string // absolute path ke folder uploads
}

// NewMediaHandler membuat handler. baseDir akan di-resolve ke absolute path.
func NewMediaHandler(baseDir string) (*MediaHandler, error) {
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, err
	}
	return &MediaHandler{BaseDir: abs}, nil
}

// Serve: GET /api/media/{date}/{filename}
// Path traversal di-cegah: hanya file di dalam BaseDir yang boleh di-serve.
func (h *MediaHandler) Serve(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/media/")
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" || strings.Contains(rel, "..") {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}

	full := filepath.Join(h.BaseDir, filepath.FromSlash(rel))
	abs, err := filepath.Abs(full)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}

	// Pastikan file masih di dalam BaseDir.
	if !strings.HasPrefix(abs, h.BaseDir+string(filepath.Separator)) && abs != h.BaseDir {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}

	http.ServeFile(w, r, abs)
}

package whatsapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
)

// MediaDownloader menyimpan file media yang masuk ke folder lokal.
//
// Struktur penyimpanan: BaseDir/yyyy-mm-dd/{messageID}{ext}
// PublicURL adalah prefix URL (mis. "/api/media") yang di-prepend ke path
// agar file bisa diakses via HTTP setelah login.
type MediaDownloader struct {
	BaseDir   string
	PublicURL string
}

// NewMediaDownloader memastikan BaseDir ada lalu return downloader siap pakai.
func NewMediaDownloader(baseDir, publicURL string) (*MediaDownloader, error) {
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir uploads: %w", err)
	}
	return &MediaDownloader{
		BaseDir:   baseDir,
		PublicURL: strings.TrimRight(publicURL, "/"),
	}, nil
}

// Download men-download payload media dari whatsmeow lalu menyimpannya ke disk.
// Mengembalikan (publicURL, mimeType, error). Aman dipanggil dengan msg = nil
// (tinggal return error informatif).
func (md *MediaDownloader) Download(
	ctx context.Context,
	client *whatsmeow.Client,
	msg whatsmeow.DownloadableMessage,
	messageID string,
	kind string,
) (string, string, error) {
	if md == nil {
		return "", "", fmt.Errorf("media downloader nil")
	}
	if client == nil || msg == nil {
		return "", "", fmt.Errorf("nil client or message")
	}

	data, err := client.Download(ctx, msg)
	if err != nil {
		return "", "", fmt.Errorf("download media: %w", err)
	}

	mime := ""
	if mm, ok := msg.(interface{ GetMimetype() string }); ok {
		mime = mm.GetMimetype()
	}
	ext := extFromMime(mime, kind)

	dateDir := time.Now().UTC().Format("2006-01-02")
	dir := filepath.Join(md.BaseDir, dateDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", fmt.Errorf("mkdir date dir: %w", err)
	}

	safeID := sanitizeFilename(messageID)
	if safeID == "" {
		safeID = fmt.Sprintf("%d", time.Now().UnixNano())
	}
	filename := safeID + ext
	fullPath := filepath.Join(dir, filename)

	if err := os.WriteFile(fullPath, data, 0o644); err != nil {
		return "", "", fmt.Errorf("write media file: %w", err)
	}

	publicURL := md.PublicURL + "/" + dateDir + "/" + filename
	return publicURL, mime, nil
}

// SaveBytes menyimpan byte slice (mis. file dari multipart upload outgoing)
// ke disk lokal dan mengembalikan public URL setelah disimpan.
//
// Lokasi: BaseDir/yyyy-mm-dd/{idHint}{ext}
// Jika idHint kosong, dipakai nano-timestamp.
func (md *MediaDownloader) SaveBytes(data []byte, mime, kind, idHint string) (string, error) {
	if md == nil {
		return "", fmt.Errorf("media downloader nil")
	}
	if len(data) == 0 {
		return "", fmt.Errorf("empty data")
	}

	ext := extFromMime(mime, kind)

	dateDir := time.Now().UTC().Format("2006-01-02")
	dir := filepath.Join(md.BaseDir, dateDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("mkdir date dir: %w", err)
	}

	safeID := sanitizeFilename(idHint)
	if safeID == "" {
		safeID = fmt.Sprintf("%d", time.Now().UnixNano())
	}
	filename := safeID + ext
	fullPath := filepath.Join(dir, filename)

	if err := os.WriteFile(fullPath, data, 0o644); err != nil {
		return "", fmt.Errorf("write media file: %w", err)
	}

	return md.PublicURL + "/" + dateDir + "/" + filename, nil
}

// DetectMediaKind menentukan tipe domain (image|audio|video|document) dari
// MIME type. Mengembalikan string kosong untuk tipe yang tidak didukung.
func DetectMediaKind(mime string) string {
	mime = strings.ToLower(strings.TrimSpace(mime))
	if i := strings.Index(mime, ";"); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	switch {
	case strings.HasPrefix(mime, "image/"):
		return "image"
	case strings.HasPrefix(mime, "audio/"):
		return "audio"
	case strings.HasPrefix(mime, "video/"):
		return "video"
	case mime != "":
		return "document"
	}
	return ""
}

// extFromMime memilih ekstensi yang sesuai berdasarkan MIME atau jenis pesan.
func extFromMime(mime, kind string) string {
	mime = strings.ToLower(strings.TrimSpace(mime))
	// strip parameters (e.g., "audio/ogg; codecs=opus")
	if i := strings.Index(mime, ";"); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}

	switch mime {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "audio/ogg":
		return ".ogg"
	case "audio/mpeg", "audio/mp3":
		return ".mp3"
	case "audio/aac":
		return ".aac"
	case "audio/wav":
		return ".wav"
	case "video/mp4":
		return ".mp4"
	case "video/3gpp":
		return ".3gp"
	case "application/pdf":
		return ".pdf"
	case "application/msword":
		return ".doc"
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return ".docx"
	case "application/vnd.ms-excel":
		return ".xls"
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return ".xlsx"
	case "application/zip":
		return ".zip"
	}

	switch kind {
	case "image":
		return ".jpg"
	case "audio":
		return ".ogg"
	case "video":
		return ".mp4"
	case "document":
		return ".bin"
	case "sticker":
		return ".webp"
	}
	return ""
}

// sanitizeFilename membersihkan karakter yang tidak aman pada path.
func sanitizeFilename(s string) string {
	if s == "" {
		return ""
	}
	bad := []string{"/", "\\", ":", "*", "?", "\"", "<", ">", "|", " "}
	for _, b := range bad {
		s = strings.ReplaceAll(s, b, "_")
	}
	if len(s) > 96 {
		s = s[:96]
	}
	return s
}

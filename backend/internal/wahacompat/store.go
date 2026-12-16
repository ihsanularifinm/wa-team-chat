package wahacompat

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ConfigStore menyimpan config sesi (terutama webhooks) yang dikirim klien
// lewat POST/PUT /api/sessions, ke satu file JSON supaya bertahan saat
// restart. Satu backend = satu akun WhatsApp, jadi isinya kecil.
type ConfigStore struct {
	path string

	mu   sync.RWMutex
	data map[string]SessionConfig
}

// NewConfigStore memuat file bila ada. path kosong = hanya di memori.
func NewConfigStore(path string) (*ConfigStore, error) {
	s := &ConfigStore{path: path, data: map[string]SessionConfig{}}
	if path == "" {
		return s, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("baca %s: %w", path, err)
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &s.data); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
	}
	return s, nil
}

// Get mengembalikan config sesi (nol bila belum pernah diset).
func (s *ConfigStore) Get(name string) SessionConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data[name]
}

// Set mengganti seluruh config sesi lalu menyimpannya.
func (s *ConfigStore) Set(name string, cfg SessionConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[name] = cfg
	return s.flushLocked()
}

// Delete menghapus config sesi.
func (s *ConfigStore) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, name)
	return s.flushLocked()
}

func (s *ConfigStore) flushLocked() error {
	if s.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	// File berisi kunci HMAC webhook: hanya pemilik proses yang boleh baca.
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

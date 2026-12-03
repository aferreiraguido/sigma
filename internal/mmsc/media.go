package mmsc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// MediaStore persists MMS payloads.
type MediaStore interface {
	Put(ctx context.Context, messageID, contentType string, data []byte) (string, error)
	Get(ctx context.Context, messageID string) ([]byte, string, error)
	Delete(ctx context.Context, messageID string) error
}

var safeID = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// MemoryMediaStore keeps payloads in memory (tests, single-process labs).
type MemoryMediaStore struct {
	mu      sync.RWMutex
	content map[string][]byte
	types   map[string]string
}

// NewMemoryMediaStore creates an in-memory media store.
func NewMemoryMediaStore() *MemoryMediaStore {
	return &MemoryMediaStore{
		content: make(map[string][]byte),
		types:   make(map[string]string),
	}
}

// Put implements MediaStore.
func (m *MemoryMediaStore) Put(_ context.Context, messageID, contentType string, data []byte) (string, error) {
	if !safeID.MatchString(messageID) {
		return "", errors.New("mmsc: invalid message id")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.content[messageID] = append([]byte(nil), data...)
	m.types[messageID] = contentType
	return "memory://" + messageID, nil
}

// Get implements MediaStore.
func (m *MemoryMediaStore) Get(_ context.Context, messageID string) ([]byte, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	data, ok := m.content[messageID]
	if !ok {
		return nil, "", os.ErrNotExist
	}
	return append([]byte(nil), data...), m.types[messageID], nil
}

// Delete implements MediaStore.
func (m *MemoryMediaStore) Delete(_ context.Context, messageID string) error {
	m.mu.Lock()
	delete(m.content, messageID)
	delete(m.types, messageID)
	m.mu.Unlock()
	return nil
}

// LocalMediaStore writes payloads to a local directory.
type LocalMediaStore struct {
	root string
}

// NewLocalMediaStore creates a filesystem-backed media store, creating root
// when needed.
func NewLocalMediaStore(root string) (*LocalMediaStore, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("mmsc: empty media root")
	}
	if err := os.MkdirAll(root, 0o750); err != nil {
		return nil, err
	}
	return &LocalMediaStore{root: root}, nil
}

func (l *LocalMediaStore) paths(messageID string) (string, string) {
	return filepath.Join(l.root, messageID+".bin"), filepath.Join(l.root, messageID+".type")
}

// Put implements MediaStore.
func (l *LocalMediaStore) Put(_ context.Context, messageID, contentType string, data []byte) (string, error) {
	if !safeID.MatchString(messageID) {
		return "", errors.New("mmsc: invalid message id")
	}
	contentPath, typePath := l.paths(messageID)
	if err := os.WriteFile(contentPath, data, 0o640); err != nil {
		return "", err
	}
	if err := os.WriteFile(typePath, []byte(contentType), 0o640); err != nil {
		return "", err
	}
	return contentPath, nil
}

// Get implements MediaStore.
func (l *LocalMediaStore) Get(_ context.Context, messageID string) ([]byte, string, error) {
	if !safeID.MatchString(messageID) {
		return nil, "", os.ErrNotExist
	}
	contentPath, typePath := l.paths(messageID)
	data, err := os.ReadFile(contentPath)
	if err != nil {
		return nil, "", err
	}
	contentType := "application/octet-stream"
	if raw, err := os.ReadFile(typePath); err == nil && len(raw) > 0 {
		contentType = string(raw)
	}
	return data, contentType, nil
}

// Delete implements MediaStore.
func (l *LocalMediaStore) Delete(_ context.Context, messageID string) error {
	if !safeID.MatchString(messageID) {
		return nil
	}
	contentPath, typePath := l.paths(messageID)
	errContent := os.Remove(contentPath)
	errType := os.Remove(typePath)
	if errContent != nil && !errors.Is(errContent, os.ErrNotExist) {
		return errContent
	}
	if errType != nil && !errors.Is(errType, os.ErrNotExist) {
		return errType
	}
	return nil
}

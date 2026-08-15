package knowledge

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const MaxFileSize int64 = 10 << 20

var allowedExtensions = map[string]bool{
	".txt":      true,
	".md":       true,
	".markdown": true,
	".json":     true,
	".csv":      true,
}

type Document struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Path string `json:"path"`
}

type Service struct{ root string }

func NewService(root string) *Service {
	if root == "" {
		root = "knowledge"
	}
	return &Service{root: root}
}

func (s *Service) SaveUploaded(file multipart.File, header *multipart.FileHeader) (Document, error) {
	name := safeFilename(header.Filename)
	ext := strings.ToLower(filepath.Ext(name))
	if name == "" || !allowedExtensions[ext] {
		return Document{}, fmt.Errorf("unsupported file type: %s; allowed: .txt, .md, .markdown, .json, .csv", ext)
	}
	if header.Size > MaxFileSize {
		return Document{}, fmt.Errorf("file is too large; maximum is %d MB", MaxFileSize/(1<<20))
	}
	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return Document{}, err
	}
	path := filepath.Join(s.root, name)
	temporary, err := os.CreateTemp(s.root, ".upload-*")
	if err != nil {
		return Document{}, err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	defer temporary.Close()
	written, err := io.CopyN(temporary, file, MaxFileSize+1)
	if err != nil && !errors.Is(err, io.EOF) {
		return Document{}, err
	}
	if written > MaxFileSize {
		return Document{}, fmt.Errorf("file is too large; maximum is %d MB", MaxFileSize/(1<<20))
	}
	if err := temporary.Close(); err != nil {
		return Document{}, err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return Document{}, err
	}
	return Document{Name: name, Size: written, Path: path}, nil
}

func (s *Service) List() ([]Document, error) {
	entries, err := os.ReadDir(s.root)
	if os.IsNotExist(err) {
		return []Document{}, nil
	}
	if err != nil {
		return nil, err
	}
	result := make([]Document, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".upload-") {
			continue
		}
		if !allowedExtensions[strings.ToLower(filepath.Ext(entry.Name()))] {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		result = append(result, Document{Name: entry.Name(), Size: info.Size(), Path: filepath.Join(s.root, entry.Name())})
	}
	return result, nil
}

func (s *Service) Delete(name string) (Document, error) {
	name = safeFilename(name)
	ext := strings.ToLower(filepath.Ext(name))
	if name == "" || !allowedExtensions[ext] {
		return Document{}, fmt.Errorf("invalid knowledge document name")
	}
	path := filepath.Join(s.root, name)
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Document{}, os.ErrNotExist
		}
		return Document{}, err
	}
	if info.IsDir() {
		return Document{}, fmt.Errorf("knowledge document is a directory")
	}
	if err := os.Remove(path); err != nil {
		return Document{}, err
	}
	return Document{Name: name, Size: info.Size(), Path: path}, nil
}

func safeFilename(value string) string {
	value = filepath.Base(strings.TrimSpace(value))
	var b strings.Builder
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

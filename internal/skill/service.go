package skill

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

type Service struct{ root string }

type CreateInput struct {
	Name         string `json:"name" jsonschema:"required,description=skill name"`
	Description  string `json:"description" jsonschema:"description=short description of the skill"`
	Instructions string `json:"instructions" jsonschema:"required,description=step by step instructions for using the skill"`
}

type Skill struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type File struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Size int64  `json:"size"`
}

func NewService(root string) *Service {
	if root == "" {
		root = "skills"
	}
	return &Service{root: root}
}

func (s *Service) Create(input CreateInput) (Skill, error) {
	name := slugify(input.Name)
	if name == "" {
		return Skill{}, errors.New("skill name must contain letters or numbers")
	}
	if strings.TrimSpace(input.Instructions) == "" {
		return Skill{}, errors.New("skill instructions must not be empty")
	}
	directory := filepath.Join(s.root, name)
	if _, err := os.Stat(directory); err == nil {
		return Skill{}, fmt.Errorf("skill %q already exists", name)
	} else if !os.IsNotExist(err) {
		return Skill{}, err
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return Skill{}, err
	}
	description := strings.TrimSpace(input.Description)
	if description == "" {
		description = "A reusable skill created through conversation."
	}
	content := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n%s\n", name, description, strings.TrimSpace(input.Instructions))
	path := filepath.Join(directory, "SKILL.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return Skill{}, err
	}
	return Skill{Name: name, Path: path}, nil
}

func (s *Service) List() ([]Skill, error) {
	entries, err := os.ReadDir(s.root)
	if os.IsNotExist(err) {
		return []Skill{}, nil
	}
	if err != nil {
		return nil, err
	}
	result := make([]Skill, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(s.root, entry.Name(), "SKILL.md")
		if _, err := os.Stat(path); err == nil {
			result = append(result, Skill{Name: entry.Name(), Path: path})
		}
	}
	return result, nil
}

func (s *Service) Read(name string) (string, error) {
	return s.ReadFile(name, "SKILL.md")
}

func (s *Service) Files(name string) ([]File, error) {
	directory, err := s.skillDirectory(name)
	if err != nil {
		return nil, err
	}
	result := make([]File, 0)
	err = filepath.WalkDir(directory, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(directory, path)
		if err != nil {
			return err
		}
		result = append(result, File{Name: filepath.ToSlash(relative), Path: path, Size: info.Size()})
		return nil
	})
	return result, err
}

func (s *Service) ReadFile(name, relativePath string) (string, error) {
	directory, err := s.skillDirectory(name)
	if err != nil {
		return "", err
	}
	relativePath = filepath.Clean(filepath.FromSlash(strings.TrimSpace(relativePath)))
	if relativePath == "." || filepath.IsAbs(relativePath) || relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) {
		return "", errors.New("invalid skill file path")
	}
	path := filepath.Join(directory, relativePath)
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(content), nil
}

func (s *Service) skillDirectory(name string) (string, error) {
	slug := slugify(name)
	if slug == "" {
		return "", errors.New("invalid skill name")
	}
	directory := filepath.Join(s.root, slug)
	info, err := os.Stat(directory)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("skill is not a directory")
	}
	return directory, nil
}

func slugify(value string) string {
	var result strings.Builder
	lastDash := false
	for _, character := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			result.WriteRune(character)
			lastDash = false
		} else if !lastDash && result.Len() > 0 {
			result.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(result.String(), "-")
}

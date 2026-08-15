package config

import (
	"encoding/json"
	"fmt"
	"os"
)

type Config struct {
	Model     ModelConfig
	Server    ServerConfig
	Skill     SkillConfig
	Knowledge KnowledgeConfig
	Embedding EmbeddingConfig
}

type ModelConfig struct {
	APIKey  string
	BaseURL string
	Model   string
}

type ServerConfig struct{ Address string }
type SkillConfig struct{ Directory string }
type KnowledgeConfig struct{ Directory string }

type EmbeddingConfig struct {
	APIKey        string
	BaseURL       string
	Model         string
	DBPath        string
	VectorBackend string
	ZvecPath      string
	Dimension     int
	ChunkSize     int
	ChunkOverlap  int
	TopK          int
}

func Load() Config {
	apiKey := loadAPIKey()
	return Config{
		Model: ModelConfig{
			APIKey:  apiKey,
			BaseURL: envOr("OPENAI_BASE_URL", "https://api.deepseek.com/v1"),
			Model:   envOr("OPENAI_MODEL_NAME", "deepseek-v4-flash"),
		},
		Server:    ServerConfig{Address: envOr("SERVER_ADDR", "127.0.0.1:8080")},
		Skill:     SkillConfig{Directory: envOr("SKILLS_DIR", "skills")},
		Knowledge: KnowledgeConfig{Directory: envOr("KNOWLEDGE_DIR", "knowledge")},
		Embedding: EmbeddingConfig{
			APIKey:        envOr("EMBEDDING_API_KEY", "ollama"),
			BaseURL:       envOr("EMBEDDING_BASE_URL", "http://127.0.0.1:11434/v1"),
			Model:         envOr("EMBEDDING_MODEL_NAME", "embeddinggemma"),
			DBPath:        envOr("VECTOR_DB_PATH", "knowledge/index.db"),
			VectorBackend: envOr("VECTOR_BACKEND", "zvec"),
			ZvecPath:      envOr("ZVEC_PATH", "knowledge/zvec"),
			Dimension:     envIntOr("EMBEDDING_DIMENSION", 768),
			ChunkSize:     envIntOr("KNOWLEDGE_CHUNK_SIZE", 1000),
			ChunkOverlap:  envIntOr("KNOWLEDGE_CHUNK_OVERLAP", 150),
			TopK:          envIntOr("KNOWLEDGE_TOP_K", 5),
		},
	}
}

type localConfig struct {
	APIKey string `json:"api_key"`
}

func loadAPIKey() string {
	if content, err := os.ReadFile("config.local.json"); err == nil {
		var local localConfig
		if json.Unmarshal(content, &local) == nil && local.APIKey != "" {
			return local.APIKey
		}
	}
	if value := os.Getenv("DEEPSEEK_API_KEY"); value != "" {
		return value
	}
	return os.Getenv("OPENAI_API_KEY")
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func envIntOr(name string, fallback int) int {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	var parsed int
	if _, err := fmt.Sscanf(value, "%d", &parsed); err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func firstEnv(names ...string) string {
	for _, name := range names {
		if value := os.Getenv(name); value != "" {
			return value
		}
	}
	return ""
}

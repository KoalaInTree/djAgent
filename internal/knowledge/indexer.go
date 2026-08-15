package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"djAgent/internal/config"

	"github.com/cloudwego/eino-ext/libs/acl/openai"
	"github.com/cloudwego/eino/components/embedding"
	"github.com/cloudwego/eino/components/retriever"
	"github.com/cloudwego/eino/schema"
	_ "modernc.org/sqlite"
)

type IndexService struct {
	db           *sql.DB
	embedder     embedding.Embedder
	chunkSize    int
	chunkOverlap int
	topK         int
}

// IndexBackend is the storage contract used by the HTTP layer and tools.
// SQLite remains available as a fallback while Zvec is the default backend.
type IndexBackend interface {
	IndexDocument(context.Context, Document) (int, error)
	IndexAll(context.Context, *Service) error
	DeleteDocument(context.Context, string) error
	Retriever() retriever.Retriever
	Close() error
}

func NewIndexService(ctx context.Context, cfg config.EmbeddingConfig) (*IndexService, error) {
	if cfg.ChunkSize <= 0 {
		cfg.ChunkSize = 1000
	}
	if cfg.ChunkOverlap < 0 || cfg.ChunkOverlap >= cfg.ChunkSize {
		cfg.ChunkOverlap = cfg.ChunkSize / 6
	}
	if cfg.TopK <= 0 {
		cfg.TopK = 5
	}
	if err := os.MkdirAll(filepathDir(cfg.DBPath), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", cfg.DBPath)
	if err != nil {
		return nil, err
	}
	if err := initSchema(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	embedder, err := openai.NewEmbeddingClient(ctx, &openai.EmbeddingConfig{
		APIKey:     cfg.APIKey,
		BaseURL:    cfg.BaseURL,
		Model:      cfg.Model,
		HTTPClient: http.DefaultClient,
	})
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &IndexService{db: db, embedder: embedder, chunkSize: cfg.ChunkSize, chunkOverlap: cfg.ChunkOverlap, topK: cfg.TopK}, nil
}

func (s *IndexService) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *IndexService) IndexDocument(ctx context.Context, document Document) (int, error) {
	content, err := os.ReadFile(document.Path)
	if err != nil {
		return 0, err
	}
	chunks := splitText(string(content), s.chunkSize, s.chunkOverlap)
	if len(chunks) == 0 {
		return 0, errors.New("document is empty")
	}
	vectors, err := s.embedder.EmbedStrings(ctx, chunks)
	if err != nil {
		return 0, fmt.Errorf("create embeddings: %w", err)
	}
	if len(vectors) != len(chunks) {
		return 0, fmt.Errorf("embedding count mismatch: got %d, want %d", len(vectors), len(chunks))
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM knowledge_chunks WHERE source_path = ?`, document.Path); err != nil {
		return 0, err
	}
	for i, chunk := range chunks {
		encoded, err := json.Marshal(vectors[i])
		if err != nil {
			return 0, err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO knowledge_chunks (source_name, source_path, chunk_index, content, vector_json)
			VALUES (?, ?, ?, ?, ?)`, document.Name, document.Path, i, chunk, string(encoded))
		if err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(chunks), nil
}

func (s *IndexService) IndexAll(ctx context.Context, files *Service) error {
	documents, err := files.List()
	if err != nil {
		return err
	}
	for _, document := range documents {
		if _, err := s.IndexDocument(ctx, document); err != nil {
			return fmt.Errorf("index %s: %w", document.Name, err)
		}
	}
	return nil
}

func (s *IndexService) DeleteDocument(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM knowledge_chunks WHERE source_path = ?`, path)
	return err
}

func (s *IndexService) Retriever() retriever.Retriever {
	return &SQLiteRetriever{db: s.db, embedder: s.embedder, topK: s.topK}
}

type SQLiteRetriever struct {
	db       *sql.DB
	embedder embedding.Embedder
	topK     int
}

func (r *SQLiteRetriever) Retrieve(ctx context.Context, query string, opts ...retriever.Option) ([]*schema.Document, error) {
	options := retriever.GetCommonOptions(&retriever.Options{TopK: &r.topK}, opts...)
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("query must not be empty")
	}
	queryVectors, err := r.embedder.EmbedStrings(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("create query embedding: %w", err)
	}
	if len(queryVectors) != 1 {
		return nil, errors.New("embedding service returned no query vector")
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, source_name, source_path, chunk_index, content, vector_json FROM knowledge_chunks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type scored struct {
		doc   *schema.Document
		score float64
	}
	items := make([]scored, 0)
	for rows.Next() {
		var id, sourceName, sourcePath, content, vectorJSON string
		var chunkIndex int
		if err := rows.Scan(&id, &sourceName, &sourcePath, &chunkIndex, &content, &vectorJSON); err != nil {
			return nil, err
		}
		var vector []float64
		if err := json.Unmarshal([]byte(vectorJSON), &vector); err != nil {
			return nil, err
		}
		score := cosineSimilarity(queryVectors[0], vector)
		if options.ScoreThreshold != nil && score < *options.ScoreThreshold {
			continue
		}
		doc := &schema.Document{
			ID:      id,
			Content: content,
			MetaData: map[string]any{
				"source_name": sourceName,
				"source_path": sourcePath,
				"chunk_index": chunkIndex,
			},
		}
		doc.WithScore(score)
		items = append(items, scored{doc: doc, score: score})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].score > items[j].score })
	topK := r.topK
	if options.TopK != nil && *options.TopK > 0 {
		topK = *options.TopK
	}
	if topK < len(items) {
		items = items[:topK]
	}
	result := make([]*schema.Document, len(items))
	for i := range items {
		result[i] = items[i].doc
	}
	return result, nil
}

func initSchema(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS knowledge_chunks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			source_name TEXT NOT NULL,
			source_path TEXT NOT NULL,
			chunk_index INTEGER NOT NULL,
			content TEXT NOT NULL,
			vector_json TEXT NOT NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(source_path, chunk_index)
		);
		CREATE INDEX IF NOT EXISTS idx_knowledge_chunks_source ON knowledge_chunks(source_path);
	`)
	return err
}

func splitText(content string, size, overlap int) []string {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil
	}
	runes := []rune(content)
	result := make([]string, 0, (len(runes)/size)+1)
	step := size - overlap
	for start := 0; start < len(runes); start += step {
		end := start + size
		if end > len(runes) {
			end = len(runes)
		}
		chunk := strings.TrimSpace(string(runes[start:end]))
		if chunk != "" {
			result = append(result, chunk)
		}
		if end == len(runes) {
			break
		}
	}
	return result
}

func cosineSimilarity(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

func filepathDir(path string) string {
	return filepath.Dir(path)
}

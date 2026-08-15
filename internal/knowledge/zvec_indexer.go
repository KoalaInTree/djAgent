//go:build zvec && cgo && windows && amd64

package knowledge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"djAgent/internal/config"
	"github.com/cloudwego/eino-ext/libs/acl/openai"
	"github.com/cloudwego/eino/components/embedding"
	"github.com/cloudwego/eino/components/retriever"
	"github.com/cloudwego/eino/schema"
	"github.com/zvec-ai/zvec-go"
)

const (
	zvecIDField         = "id"
	zvecSourceNameField = "source_name"
	zvecSourcePathField = "source_path"
	zvecChunkField      = "chunk_index"
	zvecContentField    = "content"
	zvecEmbeddingField  = "embedding"
)

// ZvecIndexService stores embeddings in an embedded Zvec collection. SQLite is
// intentionally left untouched so VECTOR_BACKEND=sqlite remains a rollback path.
type ZvecIndexService struct {
	collection   *zvec.Collection
	embedder     embedding.Embedder
	chunkSize    int
	chunkOverlap int
	topK         int
	dimension    int
}

func NewZvecIndexService(ctx context.Context, cfg config.EmbeddingConfig) (*ZvecIndexService, error) {
	if cfg.ChunkSize <= 0 {
		cfg.ChunkSize = 1000
	}
	if cfg.ChunkOverlap < 0 || cfg.ChunkOverlap >= cfg.ChunkSize {
		cfg.ChunkOverlap = cfg.ChunkSize / 6
	}
	if cfg.TopK <= 0 {
		cfg.TopK = 5
	}
	if cfg.Dimension <= 0 {
		cfg.Dimension = 768
	}
	if err := os.MkdirAll(filepath.Dir(cfg.ZvecPath), 0o755); err != nil {
		return nil, err
	}
	if err := zvec.Initialize(nil); err != nil && !zvec.IsInitialized() {
		return nil, fmt.Errorf("initialize zvec: %w", err)
	}

	collection, err := openZvecCollection(cfg.ZvecPath, cfg.Dimension)
	if err != nil {
		_ = zvec.Shutdown()
		return nil, err
	}
	embedder, err := openai.NewEmbeddingClient(ctx, &openai.EmbeddingConfig{
		APIKey: cfg.APIKey, BaseURL: cfg.BaseURL, Model: cfg.Model, HTTPClient: http.DefaultClient,
	})
	if err != nil {
		_ = collection.Close()
		_ = zvec.Shutdown()
		return nil, err
	}
	return &ZvecIndexService{collection: collection, embedder: embedder, chunkSize: cfg.ChunkSize,
		chunkOverlap: cfg.ChunkOverlap, topK: cfg.TopK, dimension: cfg.Dimension}, nil
}

func openZvecCollection(path string, dimension int) (*zvec.Collection, error) {
	if entries, err := os.ReadDir(path); err == nil && len(entries) > 0 {
		collection, openErr := zvec.Open(path, nil)
		if openErr == nil {
			return collection, nil
		}
		return nil, fmt.Errorf("open Zvec collection %s: %w", path, openErr)
	}
	schema := zvec.NewCollectionSchema("knowledge")
	if schema == nil {
		return nil, errors.New("create Zvec schema failed")
	}
	defer schema.Destroy()
	idField := zvec.NewFieldSchema(zvecIDField, zvec.DataTypeString, false, 0)
	idIndex, err := zvec.NewInvertIndexParams(true, false)
	if err != nil {
		return nil, err
	}
	defer idIndex.Destroy()
	if err := idField.SetIndexParams(idIndex); err != nil {
		return nil, err
	}
	if err := schema.AddField(idField); err != nil {
		return nil, err
	}
	for _, field := range []*zvec.FieldSchema{
		zvec.NewFieldSchema(zvecSourceNameField, zvec.DataTypeString, false, 0),
		zvec.NewFieldSchema(zvecSourcePathField, zvec.DataTypeString, false, 0),
		zvec.NewFieldSchema(zvecChunkField, zvec.DataTypeInt32, false, 0),
		zvec.NewFieldSchema(zvecContentField, zvec.DataTypeString, false, 0),
	} {
		if err := schema.AddField(field); err != nil {
			return nil, err
		}
	}
	embeddingField := zvec.NewFieldSchema(zvecEmbeddingField, zvec.DataTypeVectorFP32, false, uint32(dimension))
	hnsw, err := zvec.NewHNSWIndexParams(zvec.MetricTypeCosine, 16, 200)
	if err != nil {
		return nil, err
	}
	defer hnsw.Destroy()
	if err := embeddingField.SetIndexParams(hnsw); err != nil {
		return nil, err
	}
	if err := schema.AddField(embeddingField); err != nil {
		return nil, err
	}
	collection, err := zvec.CreateAndOpen(path, schema, nil)
	if err != nil {
		return nil, fmt.Errorf("create Zvec collection %s: %w", path, err)
	}
	return collection, nil
}

func (s *ZvecIndexService) Close() error {
	if s == nil {
		return nil
	}
	var closeErr error
	if s.collection != nil {
		closeErr = s.collection.Close()
	}
	shutdownErr := zvec.Shutdown()
	if closeErr != nil {
		return closeErr
	}
	return shutdownErr
}

func (s *ZvecIndexService) IndexDocument(ctx context.Context, document Document) (int, error) {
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
	if err := s.deleteSource(document.Path); err != nil {
		return 0, err
	}
	docs := make([]*zvec.Doc, 0, len(chunks))
	for i, chunk := range chunks {
		if len(vectors[i]) != s.dimension {
			return 0, fmt.Errorf("embedding dimension mismatch: got %d, want %d", len(vectors[i]), s.dimension)
		}
		vector := make([]float32, len(vectors[i]))
		for j, value := range vectors[i] {
			vector[j] = float32(value)
		}
		id := fmt.Sprintf("%s:%d", document.Path, i)
		doc := zvec.NewDoc()
		doc.SetPK(id)
		if err := doc.AddStringField(zvecIDField, id); err != nil {
			doc.Destroy()
			return 0, err
		}
		if err := doc.AddStringField(zvecSourceNameField, document.Name); err != nil {
			doc.Destroy()
			return 0, err
		}
		if err := doc.AddStringField(zvecSourcePathField, document.Path); err != nil {
			doc.Destroy()
			return 0, err
		}
		if err := doc.AddInt32Field(zvecChunkField, int32(i)); err != nil {
			doc.Destroy()
			return 0, err
		}
		if err := doc.AddStringField(zvecContentField, chunk); err != nil {
			doc.Destroy()
			return 0, err
		}
		if err := doc.AddVectorFP32Field(zvecEmbeddingField, vector); err != nil {
			doc.Destroy()
			return 0, err
		}
		docs = append(docs, doc)
	}
	result, err := s.collection.Upsert(docs)
	for _, doc := range docs {
		doc.Destroy()
	}
	if err != nil {
		return 0, err
	}
	if result.ErrorCount > 0 || result.SuccessCount != uint64(len(docs)) {
		return int(result.SuccessCount), fmt.Errorf("Zvec upsert incomplete: success=%d errors=%d", result.SuccessCount, result.ErrorCount)
	}
	if err := s.collection.Flush(); err != nil {
		return 0, err
	}
	return len(chunks), nil
}

func (s *ZvecIndexService) IndexAll(ctx context.Context, files *Service) error {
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

func (s *ZvecIndexService) DeleteDocument(_ context.Context, path string) error {
	if err := s.deleteSource(path); err != nil {
		return err
	}
	return s.collection.Flush()
}

func (s *ZvecIndexService) deleteSource(path string) error {
	filterPath := strings.ReplaceAll(path, "'", "''")
	return s.collection.DeleteByFilter(fmt.Sprintf("%s = '%s'", zvecSourcePathField, filterPath))
}

func (s *ZvecIndexService) Retriever() retriever.Retriever {
	return &ZvecRetriever{collection: s.collection, embedder: s.embedder, topK: s.topK}
}

type ZvecRetriever struct {
	collection *zvec.Collection
	embedder   embedding.Embedder
	topK       int
}

func (r *ZvecRetriever) Retrieve(ctx context.Context, query string, opts ...retriever.Option) ([]*schema.Document, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("query must not be empty")
	}
	options := retriever.GetCommonOptions(&retriever.Options{TopK: &r.topK}, opts...)
	vectors, err := r.embedder.EmbedStrings(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("create query embedding: %w", err)
	}
	if len(vectors) != 1 {
		return nil, errors.New("embedding service returned no query vector")
	}
	vector := make([]float32, len(vectors[0]))
	for i, value := range vectors[0] {
		vector[i] = float32(value)
	}
	topK := r.topK
	if options.TopK != nil && *options.TopK > 0 {
		topK = *options.TopK
	}
	queryObject := zvec.NewSearchQuery()
	defer queryObject.Destroy()
	if err := queryObject.SetFieldName(zvecEmbeddingField); err != nil {
		return nil, err
	}
	if err := queryObject.SetQueryVector(vector); err != nil {
		return nil, err
	}
	if err := queryObject.SetTopK(topK); err != nil {
		return nil, err
	}
	if err := queryObject.SetOutputFields([]string{zvecIDField, zvecSourceNameField, zvecSourcePathField, zvecChunkField, zvecContentField}); err != nil {
		return nil, err
	}
	results, err := r.collection.Query(queryObject)
	if err != nil {
		return nil, err
	}
	defer zvec.FreeDocs(results)
	documents := make([]*schema.Document, 0, len(results))
	for _, item := range results {
		sourceName, err := item.GetStringField(zvecSourceNameField)
		if err != nil {
			return nil, err
		}
		sourcePath, err := item.GetStringField(zvecSourcePathField)
		if err != nil {
			return nil, err
		}
		chunkIndex, err := item.GetInt32Field(zvecChunkField)
		if err != nil {
			return nil, err
		}
		content, err := item.GetStringField(zvecContentField)
		if err != nil {
			return nil, err
		}
		if options.ScoreThreshold != nil && float64(item.GetScore()) < *options.ScoreThreshold {
			continue
		}
		doc := &schema.Document{ID: item.GetPK(), Content: content, MetaData: map[string]any{
			"source_name": sourceName, "source_path": sourcePath, "chunk_index": int(chunkIndex),
		}}
		doc.WithScore(float64(item.GetScore()))
		documents = append(documents, doc)
	}
	return documents, nil
}

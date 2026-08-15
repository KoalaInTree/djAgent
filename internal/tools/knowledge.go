package tools

import (
	"context"
	"strings"

	"djAgent/internal/knowledge"
	"github.com/cloudwego/eino/components/retriever"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

type knowledgeToolset struct{ retriever retriever.Retriever }

type searchKnowledgeInput struct {
	Query string `json:"query" jsonschema:"required,description=the question or keywords to search in the knowledge base"`
	TopK  int    `json:"top_k,omitempty" jsonschema:"description=number of passages to return, default 5"`
}

type searchKnowledgeOutput struct {
	Documents []knowledgeResult `json:"documents"`
}

type knowledgeResult struct {
	Content    string  `json:"content"`
	SourceName string  `json:"source_name"`
	ChunkIndex int     `json:"chunk_index"`
	Score      float64 `json:"score"`
}

func KnowledgeTools(index knowledge.IndexBackend) ([]tool.BaseTool, error) {
	set := &knowledgeToolset{retriever: index.Retriever()}
	search, err := utils.InferTool("search_knowledge", "Search the local knowledge base for relevant passages before answering knowledge-based questions or creating a Skill.", set.search)
	if err != nil {
		return nil, err
	}
	return []tool.BaseTool{search}, nil
}

func (s *knowledgeToolset) search(ctx context.Context, input *searchKnowledgeInput) (*searchKnowledgeOutput, error) {
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return &searchKnowledgeOutput{}, nil
	}
	options := make([]retriever.Option, 0, 1)
	if input.TopK > 0 {
		options = append(options, retriever.WithTopK(input.TopK))
	}
	docs, err := s.retriever.Retrieve(ctx, query, options...)
	if err != nil {
		return nil, err
	}
	result := &searchKnowledgeOutput{Documents: make([]knowledgeResult, 0, len(docs))}
	for _, doc := range docs {
		result.Documents = append(result.Documents, knowledgeResult{
			Content:    doc.Content,
			SourceName: stringValue(doc.MetaData, "source_name"),
			ChunkIndex: intValue(doc.MetaData, "chunk_index"),
			Score:      doc.Score(),
		})
	}
	return result, nil
}

func stringValue(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return value
}

func intValue(values map[string]any, key string) int {
	value, _ := values[key].(int)
	return value
}

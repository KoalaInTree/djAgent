//go:build !zvec || !cgo || !windows || !amd64

package knowledge

import (
	"context"
	"errors"

	"djAgent/internal/config"
	"github.com/cloudwego/eino/components/retriever"
)

// ZvecIndexService is a compile-safe placeholder when cgo/Zvec is unavailable.
// The application falls back to the SQLite backend in this case.
type ZvecIndexService struct{}

func NewZvecIndexService(context.Context, config.EmbeddingConfig) (*ZvecIndexService, error) {
	return nil, errors.New("Zvec requires cgo on Windows amd64; use CGO_ENABLED=1 with a working MinGW GCC")
}

func (*ZvecIndexService) IndexDocument(context.Context, Document) (int, error) {
	return 0, errors.New("Zvec is unavailable because cgo is disabled")
}

func (*ZvecIndexService) IndexAll(context.Context, *Service) error {
	return errors.New("Zvec is unavailable because cgo is disabled")
}

func (*ZvecIndexService) DeleteDocument(context.Context, string) error {
	return errors.New("Zvec is unavailable because cgo is disabled")
}

func (*ZvecIndexService) Retriever() retriever.Retriever { return nil }
func (*ZvecIndexService) Close() error                   { return nil }

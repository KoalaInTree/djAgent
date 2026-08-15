package model

import (
	"context"
	"errors"

	"djAgent/internal/config"
	"github.com/cloudwego/eino-ext/components/model/openai"
)

func NewOpenAICompatible(ctx context.Context, cfg config.ModelConfig) (*openai.ChatModel, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("missing DEEPSEEK_API_KEY or OPENAI_API_KEY")
	}
	if cfg.Model == "" {
		return nil, errors.New("model name is required")
	}
	return openai.NewChatModel(ctx, &openai.ChatModelConfig{
		APIKey:  cfg.APIKey,
		BaseURL: cfg.BaseURL,
		Model:   cfg.Model,
	})
}

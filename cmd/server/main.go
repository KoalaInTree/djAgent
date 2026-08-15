package main

import (
	"context"
	"embed"
	"log"

	"djAgent/internal/agent"
	"djAgent/internal/config"
	"djAgent/internal/handler"
	"djAgent/internal/knowledge"
	"djAgent/internal/model"
	"djAgent/internal/skill"
	"djAgent/internal/tools"
)

//go:embed web/index.html web/knowledge.html
var webFS embed.FS

func main() {
	cfg := config.Load()
	ctx := context.Background()

	chatModel, err := model.NewOpenAICompatible(ctx, cfg.Model)
	if err != nil {
		log.Fatalf("create chat model: %v", err)
	}

	skillService := skill.NewService(cfg.Skill.Directory)
	knowledgeService := knowledge.NewService(cfg.Knowledge.Directory)
	var indexService knowledge.IndexBackend
	if cfg.Embedding.VectorBackend == "zvec" {
		indexService, err = knowledge.NewZvecIndexService(ctx, cfg.Embedding)
		if err != nil {
			log.Printf("create Zvec index failed, falling back to SQLite: %v", err)
		}
	}
	if indexService == nil {
		indexService, err = knowledge.NewIndexService(ctx, cfg.Embedding)
		if err != nil {
			log.Fatalf("create knowledge index: %v", err)
		}
	}
	defer indexService.Close()
	go func() {
		if err := indexService.IndexAll(ctx, knowledgeService); err != nil {
			log.Printf("initial knowledge indexing skipped: %v", err)
		}
	}()
	chatAgent, err := agent.NewReact(ctx, chatModel, tools.Default(skillService, indexService))
	if err != nil {
		log.Fatalf("create ReAct agent: %v", err)
	}

	server := handler.NewServer(chatAgent, knowledgeService, skillService, indexService, webFS, cfg.Server)
	log.Printf("Eino ReAct chat agent listening at http://%s", cfg.Server.Address)
	log.Fatal(server.ListenAndServe())
}

package handler

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"

	"djAgent/internal/agent"
	"djAgent/internal/config"
	"djAgent/internal/knowledge"
	"djAgent/internal/skill"
	"github.com/cloudwego/eino/schema"
)

type Server struct {
	agent        *agent.ChatAgent
	knowledge    *knowledge.Service
	skills       *skill.Service
	indexService knowledge.IndexBackend
	webFS        embed.FS
	cfg          config.ServerConfig
}

type chatRequest struct {
	Messages []messageDTO `json:"messages"`
}
type messageDTO struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type event struct {
	Type    string `json:"type"`
	Content string `json:"content,omitempty"`
	Error   string `json:"error,omitempty"`
}

func NewServer(chatAgent *agent.ChatAgent, knowledgeService *knowledge.Service, skillService *skill.Service, indexService knowledge.IndexBackend, webFS embed.FS, cfg config.ServerConfig) *Server {
	return &Server{agent: chatAgent, knowledge: knowledgeService, skills: skillService, indexService: indexService, webFS: webFS, cfg: cfg}
}

func (s *Server) ListenAndServe() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.index)
	mux.HandleFunc("/knowledge", s.knowledgePage)
	mux.HandleFunc("/api/chat", s.chat)
	mux.HandleFunc("/api/knowledge", s.knowledgeAPI)
	mux.HandleFunc("/api/skills", s.skillsAPI)
	mux.HandleFunc("/api/skill-chat", s.skillChat)
	return http.ListenAndServe(s.cfg.Address, mux)
}

func (s *Server) skillsAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		items, err := s.skills.List()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"skills": items})
		return
	}
	files, err := s.skills.Files(name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	file := strings.TrimSpace(r.URL.Query().Get("file"))
	response := map[string]any{"name": name, "files": files}
	if file != "" {
		content, err := s.skills.ReadFile(name, file)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		response["file"] = file
		response["content"] = content
	}
	_ = json.NewEncoder(w).Encode(response)
}

type skillChatRequest struct {
	Name     string       `json:"name"`
	File     string       `json:"file"`
	Messages []messageDTO `json:"messages"`
}

func (s *Server) skillChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req skillChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.File) == "" {
		http.Error(w, "skill name and file are required", http.StatusBadRequest)
		return
	}
	content, err := s.skills.ReadFile(req.Name, req.File)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	messages := toSchemaMessages(req.Messages)
	if len(messages) == 0 {
		http.Error(w, "messages must not be empty", http.StatusBadRequest)
		return
	}
	contextMessage := fmt.Sprintf("你正在帮助用户理解当前 Skill 文件。Skill 名称：%s，文件：%s。以下是文件内容：\n\n%s\n\n请基于这份内容回答用户问题；如果内容中没有答案，请明确说明。", req.Name, req.File, content)
	messages = append([]*schema.Message{schema.SystemMessage(contextMessage)}, messages...)
	s.streamAgent(w, r, messages)
}

func (s *Server) knowledgePage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/knowledge" {
		http.NotFound(w, r)
		return
	}
	http.ServeFileFS(w, r, s.webFS, "web/knowledge.html")
}

func (s *Server) knowledgeAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	switch r.Method {
	case http.MethodGet:
		documents, err := s.knowledge.List()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"documents": documents})
	case http.MethodPost:
		if err := r.ParseMultipartForm(12 << 20); err != nil {
			http.Error(w, "invalid multipart form", http.StatusBadRequest)
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "file is required", http.StatusBadRequest)
			return
		}
		defer file.Close()
		document, err := s.knowledge.SaveUploaded(file, header)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		chunks, err := s.indexService.IndexDocument(r.Context(), document)
		if err != nil {
			http.Error(w, "file saved but indexing failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"document": document, "chunks": chunks, "indexed": true})
	case http.MethodDelete:
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		if name == "" {
			http.Error(w, "name is required", http.StatusBadRequest)
			return
		}
		document, err := s.knowledge.Delete(name)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				http.Error(w, "document not found", http.StatusNotFound)
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := s.indexService.DeleteDocument(r.Context(), document.Path); err != nil {
			http.Error(w, "file deleted but index cleanup failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"deleted": true, "document": document})
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	http.ServeFileFS(w, r, s.webFS, "web/index.html")
}

func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req chatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	messages := toSchemaMessages(req.Messages)
	if len(messages) == 0 {
		http.Error(w, "messages must not be empty", http.StatusBadRequest)
		return
	}
	flusher, ok := prepareStream(w)
	if !ok {
		return
	}
	if err := writeEvent(w, flusher, event{Type: "start"}); err != nil {
		return
	}
	s.streamAgentAfterStart(w, r, messages, flusher)
}

func (s *Server) streamAgent(w http.ResponseWriter, r *http.Request, messages []*schema.Message) {
	flusher, ok := prepareStream(w)
	if !ok {
		return
	}
	if err := writeEvent(w, flusher, event{Type: "start"}); err != nil {
		return
	}
	s.streamAgentAfterStart(w, r, messages, flusher)
}

func (s *Server) streamAgentAfterStart(w http.ResponseWriter, r *http.Request, messages []*schema.Message, flusher http.Flusher) {
	reader, err := s.agent.Stream(r.Context(), messages)
	if err != nil {
		_ = writeEvent(w, flusher, event{Type: "error", Error: err.Error()})
		return
	}
	defer reader.Close()
	for {
		message, err := reader.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			_ = writeEvent(w, flusher, event{Type: "error", Error: err.Error()})
			return
		}
		if message != nil && message.Content != "" {
			if err := writeEvent(w, flusher, event{Type: "chunk", Content: message.Content}); err != nil {
				log.Printf("write SSE: %v", err)
				return
			}
		}
	}
	_ = writeEvent(w, flusher, event{Type: "done"})
}

func prepareStream(w http.ResponseWriter) (http.Flusher, bool) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
	}
	return flusher, ok
}

func writeEvent(w http.ResponseWriter, flusher http.Flusher, value event) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func toSchemaMessages(input []messageDTO) []*schema.Message {
	result := make([]*schema.Message, 0, len(input))
	for _, message := range input {
		content := strings.TrimSpace(message.Content)
		if content == "" {
			continue
		}
		result = append(result, &schema.Message{Role: roleOf(message.Role), Content: content})
	}
	return result
}

func roleOf(role string) schema.RoleType {
	switch strings.ToLower(role) {
	case "system":
		return schema.System
	case "assistant":
		return schema.Assistant
	default:
		return schema.User
	}
}

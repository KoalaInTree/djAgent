# djAgent：分层 Eino ReAct Skill Agent

这是一个纯 Go 的 Eino ReAct Skill 创作 Agent，包含 Web 对话页面、工具调用和 SSE 流式输出。用户通过对话描述目标，Agent 会澄清需求并创建可复用的 `SKILL.md`。

## ReAct 流程

```text
用户消息
  -> ChatModel 决策
  -> calculator / skill 工具
  -> 工具结果回传
  -> ChatModel 生成最终回答
```

当用户提出计算问题时，Agent 会自主调用 `calculator`；当需求明确后会调用 `create_skill`，将技能写入 `skills/<skill-name>/SKILL.md`。`list_skills` 和 `read_skill` 用于复用已有技能。`MaxStep=12` 用于限制 ReAct 循环，避免异常模型导致无限调用。

## 项目分层

- `cmd/server`：应用启动和依赖组装
- `internal/config`：环境变量和配置
- `internal/model`：OpenAI-compatible ChatModel 初始化
- `internal/agent`：ReAct Agent 编排和系统提示词
- `internal/tools`：工具实现与工具注册
- `internal/skill`：Skill 文件领域服务和名称规范化
- `internal/knowledge`：知识库文件上传、校验和本地存储
- `internal/knowledge/indexer.go`：SQLite 回滚索引
- `internal/knowledge/zvec_indexer.go`：Zvec 向量索引、Ollama Embedding 和 Eino Retriever
- `internal/handler`：HTTP、JSON、SSE 和消息转换
- `cmd/server/web`：前端对话页面和知识库导入页面

## 配置 DeepSeek（OpenAI 协议）

```powershell
$env:DEEPSEEK_API_KEY = "your-api-key"
$env:OPENAI_BASE_URL = "https://api.deepseek.com/v1"
$env:OPENAI_MODEL_NAME = "deepseek-v4-flash"
```

如果服务实际模型 ID 不是 `deepseek-v4-flash`，修改 `OPENAI_MODEL_NAME` 即可。也支持其他 OpenAI-compatible 服务：

```powershell
$env:OPENAI_API_KEY = "your-api-key"
$env:OPENAI_BASE_URL = "http://localhost:8000/v1"
$env:OPENAI_MODEL_NAME = "your-model"
```

## 启动

```powershell
go mod tidy
go run ./cmd/server
```

打开 <http://127.0.0.1:8080>。

## 导入知识库

打开 <http://127.0.0.1:8080/knowledge>，可以上传并查看知识库文件。
当前支持 `.txt`、`.md`、`.markdown`、`.json`、`.csv`，单文件最大 10 MiB，默认保存到项目根目录的 `knowledge` 文件夹。
可通过 `KNOWLEDGE_DIR` 修改存储目录。

页面支持删除文件，删除时会同步清理当前向量库中的对应索引。

知识库页面会触发文档切分、向量化和索引；Agent 可以通过 `search_knowledge` 检索相关片段后回答问题。

## 本地 RAG 配置

项目在 cgo 可用时默认使用本地嵌入式 Zvec 保存文档片段和向量，数据目录为 `knowledge/zvec`。如果 cgo 未启用或编译器不可用，会自动回退到 SQLite；原 SQLite 数据库 `knowledge/index.db` 始终保留。Embedding 默认连接本机 Ollama：

```powershell
ollama pull embeddinggemma
$env:EMBEDDING_BASE_URL = "http://127.0.0.1:11434/v1"
$env:EMBEDDING_MODEL_NAME = "embeddinggemma"
go run ./cmd/server
```

上传文件后，服务会自动切分文本、生成向量并写入 Zvec。ReAct Agent 通过 `search_knowledge` 工具召回相关片段，再结合 DeepSeek 生成回答。

可配置项：`VECTOR_BACKEND`（默认 `zvec`，可改为 `sqlite`）、`ZVEC_PATH`、`VECTOR_DB_PATH`、`EMBEDDING_API_KEY`、`EMBEDDING_BASE_URL`、`EMBEDDING_MODEL_NAME`、`EMBEDDING_DIMENSION`（默认 768）、`KNOWLEDGE_CHUNK_SIZE`、`KNOWLEDGE_CHUNK_OVERLAP`、`KNOWLEDGE_TOP_K`。

### Windows Zvec 运行依赖

Zvec Go SDK 使用 cgo，并通过显式构建标签启用。普通 GoLand 构建不需要 cgo，会使用 SQLite；启用 Zvec 时需要 Go 1.21+、`CGO_ENABLED=1`、MinGW/UCRT64 GCC，并在 GoLand 的 Build Tags 中填写 `zvec`。运行时需要让 `third_party/zvec-go/lib/windows_amd64/zvec_c_api.dll` 与 `server.exe` 同目录，或加入 `PATH`。项目已缓存 SDK 和 Windows x64 预编译库。

如果 Zvec 初始化失败，服务会自动回退到 SQLite；也可以显式回滚：

```powershell
$env:VECTOR_BACKEND = "sqlite"
go run ./cmd/server
```

启用 Zvec 构建：

```powershell
$env:CGO_ENABLED = "1"
$env:CC = "C:\msys64\ucrt64\bin\gcc.exe"
$env:Path = "C:\msys64\ucrt64\bin;third_party\zvec-go\lib\windows_amd64;" + $env:Path
go run -tags zvec ./cmd/server
```

Eino ReAct Agent 官方说明：[ReAct Agent Manual](https://www.cloudwego.io/docs/eino/core_modules/flow_integration_components/react_agent_manual/)。工具通过 `InvokableTool` 注册，Eino 会在 ChatModel 和 Tools 节点之间循环，直到模型不再产生 ToolCall。

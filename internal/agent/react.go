package agent

import (
	"context"
	"errors"
	"io"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/flow/agent/react"
	"github.com/cloudwego/eino/schema"
)

type ChatAgent struct {
	delegate *react.Agent
}

func NewReact(ctx context.Context, chatModel model.ToolCallingChatModel, availableTools []tool.BaseTool) (*ChatAgent, error) {
	delegate, err := react.NewAgent(ctx, &react.AgentConfig{
		ToolCallingModel: chatModel,
		ToolsConfig: compose.ToolsNodeConfig{
			Tools: availableTools,
		},
		MessageModifier: func(_ context.Context, messages []*schema.Message) []*schema.Message {
			result := make([]*schema.Message, 0, len(messages)+1)
			result = append(result, schema.SystemMessage("你是一个 Skill 创作助手。核心任务是通过对话理解用户需求，并创建可复用的 SKILL.md。先澄清技能名称、用途、输入输出和执行步骤；信息足够后调用 create_skill。需要查看已有技能时调用 list_skills 或 read_skill。涉及知识库事实、专业信息或用户要求基于资料回答时，先调用 search_knowledge，再根据检索结果回答；不要编造知识库中没有的内容。需要计算时必须调用 calculator，不要心算。工具调用时不要向用户编造结果，拿到工具结果后再回答。"))
			return append(result, messages...)
		},
		MaxStep: 12,
		StreamToolCallChecker: func(_ context.Context, stream *schema.StreamReader[*schema.Message]) (bool, error) {
			defer stream.Close()
			for {
				message, err := stream.Recv()
				if errors.Is(err, io.EOF) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				if message != nil && len(message.ToolCalls) > 0 {
					return true, nil
				}
			}
		},
	})
	if err != nil {
		return nil, err
	}
	return &ChatAgent{delegate: delegate}, nil
}

func (a *ChatAgent) Stream(ctx context.Context, messages []*schema.Message) (*schema.StreamReader[*schema.Message], error) {
	return a.delegate.Stream(ctx, messages)
}

package tools

import "github.com/cloudwego/eino/components/tool"

import "djAgent/internal/skill"
import "djAgent/internal/knowledge"

func Default(service *skill.Service, index knowledge.IndexBackend) []tool.BaseTool {
	calculatorTool, err := Calculator()
	if err != nil {
		panic(err)
	}
	skillTools, err := SkillTools(service)
	if err != nil {
		panic(err)
	}
	knowledgeTools, err := KnowledgeTools(index)
	if err != nil {
		panic(err)
	}
	return append(append([]tool.BaseTool{calculatorTool}, skillTools...), knowledgeTools...)
}

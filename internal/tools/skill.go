package tools

import (
	"context"

	"djAgent/internal/skill"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

type skillToolset struct{ service *skill.Service }

type listSkillsOutput struct {
	Skills []skill.Skill `json:"skills"`
}
type readSkillInput struct {
	Name string `json:"name" jsonschema:"required,description=name of the skill to read"`
}
type readSkillOutput struct {
	Content string `json:"content"`
}

func SkillTools(service *skill.Service) ([]tool.BaseTool, error) {
	set := &skillToolset{service: service}
	create, err := utils.InferTool("create_skill", "Create a reusable SKILL.md from the user's requirements. Use after clarifying the skill name, purpose, and instructions.", set.create)
	if err != nil {
		return nil, err
	}
	list, err := utils.InferTool("list_skills", "List all reusable skills already created in the workspace.", set.list)
	if err != nil {
		return nil, err
	}
	read, err := utils.InferTool("read_skill", "Read an existing skill before improving or reusing it.", set.read)
	if err != nil {
		return nil, err
	}
	return []tool.BaseTool{create, list, read}, nil
}

func (s *skillToolset) create(_ context.Context, input *skill.CreateInput) (*skill.Skill, error) {
	result, err := s.service.Create(*input)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *skillToolset) list(_ context.Context, _ *struct{}) (*listSkillsOutput, error) {
	items, err := s.service.List()
	if err != nil {
		return nil, err
	}
	return &listSkillsOutput{Skills: items}, nil
}

func (s *skillToolset) read(_ context.Context, input *readSkillInput) (*readSkillOutput, error) {
	content, err := s.service.Read(input.Name)
	if err != nil {
		return nil, err
	}
	return &readSkillOutput{Content: content}, nil
}

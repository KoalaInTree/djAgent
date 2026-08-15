package tools

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

type calculatorInput struct {
	A         float64 `json:"a" jsonschema:"required,description=first number"`
	B         float64 `json:"b" jsonschema:"required,description=second number"`
	Operation string  `json:"operation" jsonschema:"required,enum=add,enum=subtract,enum=multiply,enum=divide,description=arithmetic operation"`
}

type calculatorOutput struct {
	Result float64 `json:"result"`
	Text   string  `json:"text"`
}

func calculator(_ context.Context, input *calculatorInput) (*calculatorOutput, error) {
	var result float64
	switch input.Operation {
	case "add":
		result = input.A + input.B
	case "subtract":
		result = input.A - input.B
	case "multiply":
		result = input.A * input.B
	case "divide":
		if input.B == 0 {
			return nil, fmt.Errorf("cannot divide by zero")
		}
		result = input.A / input.B
	default:
		return nil, fmt.Errorf("unsupported operation %q", input.Operation)
	}
	return &calculatorOutput{Result: result, Text: fmt.Sprintf("%g", result)}, nil
}

func Calculator() (tool.InvokableTool, error) {
	return utils.InferTool("calculator", "Perform add, subtract, multiply, or divide. Use this tool for arithmetic instead of mental calculation.", calculator)
}

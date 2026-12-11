package plugins

import (
    "agent/tool"
    "context"
    "encoding/json"
    "fmt"
)

const (
    ADD      = "add"
    SUBTRACT = "subtract"
    MULTIPLY = "multiply"
    DIVIDE   = "divide"
)

type Calculator struct {
}

type CalculatorArgs struct {
    A         float64 `json:"a"`
    B         float64 `json:"b"`
    Operation string  `json:"operation"`
}

func (c *Calculator) Execute(ctx context.Context, arguments string) (string, error) {
    var args CalculatorArgs
    err := json.Unmarshal([]byte(arguments), &args)
    if err != nil {
        return "", fmt.Errorf("json 反序列化失败 %w", err)
    }
    var result float64
    switch args.Operation {
    case ADD:
        result = args.A + args.B
    case SUBTRACT:
        result = args.A - args.B
    case MULTIPLY:
        result = args.A * args.B
    case DIVIDE:
        if args.B == 0 {
            return "", fmt.Errorf("除数不得为0")
        }
        result = args.A / args.B
    default:
        return "", fmt.Errorf("非法运算")
    }
    return fmt.Sprintf("%v", result), nil
}

func (c *Calculator) Definition() tool.ToolDefinition {
    return tool.ToolDefinition{
        Name:        "Calculator",
        Description: "适用于两个数字的加减乘除",
        Parameters: map[string]any{
            "type": "object",
            "properties": map[string]any{
                "a": map[string]any{
                    "type":        "number",
                    "description": "第一个数字",
                },
                "b": map[string]any{
                    "type":        "number",
                    "description": "第二个数字",
                },
                "operation": map[string]any{
                    "type": "string",
                    "enum": []string{
                        "add",
                        "subtract",
                        "multiply",
                        "divide",
                    },
                },
            },
            "required": []string{
                "a",
                "b",
                "operation",
            },
            "additionalProperties": false,
        },
    }
}

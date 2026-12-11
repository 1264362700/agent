# 大模型接口调用与 Function Calling 协议规范

本文档梳理基于 OpenAI 兼容标准接口（如 DeepSeek、通义千问、Kimi、OpenAI 等）的调用协议与 Function Calling 报文时序规范。

---

## 一、请求接口与鉴权

- **Method**: `POST`
- **URL**: `{BASE_URL}/v1/chat/completions`
- **Headers**:
  ```http
  Content-Type: application/json
  Authorization: Bearer <API_KEY>
  ```
  > 注意：`Bearer` 与 Key 之间必须有且仅有一个空格。

---

## 二、报文结构体与 JSON 协议映射

### 1. 工具声明定义（Tools）
每个工具包装为一个 `ModelTool`：
```json
{
  "type": "function",
  "function": {
    "name": "Calculator",
    "description": "适用于两个数字的加减乘除",
    "parameters": {
      "type": "object",
      "properties": {
        "a": { "type": "number", "description": "第一个数字" },
        "b": { "type": "number", "description": "第二个数字" },
        "operation": { "type": "string", "enum": ["add", "subtract", "multiply", "divide"] }
      },
      "required": ["a", "b", "operation"],
      "additionalProperties": false
    }
  }
}
```

### 2. 消息体核心字段（Message）
| 字段名 | JSON 标签 | 角色/说明 |
| :--- | :--- | :--- |
| `Role` | `json:"role"` | `system` / `user` / `assistant` / `tool` |
| `Content` | `json:"content,omitempty"` | 消息文本内容；工具执行结果填在此处 |
| `ToolCalls`| `json:"tool_calls,omitempty"` | 当 assistant 决定调用工具时返回的数组 |
| `ToolCallID`| `json:"tool_call_id,omitempty"` | 当 role 为 `tool` 时必须携带，对应触发此工具的调用 ID |

---

## 三、Function Calling 完整交互时序图

```mermaid
sequenceDiagram
    autonumber
    actor User as 用户终端
    participant Agent as Go 本地程序
    participant LLM as 大模型 API

    User->>Agent: 输入："5乘以5等于多少"
    Note over Agent: 上下文添加: user: "5乘以5等于多少"
    Agent->>LLM: 第一次 POST: 带 tools + messages
    LLM-->>Agent: 返回: assistant, 带 tool_calls (id: call-xxx, func: Calculator)
    
    Note over Agent: 1. 上下文追加: assistant (带 tool_calls)<br/>2. 本地执行 Calculator.Execute(...) 计算出 25<br/>3. 上下文追加: tool (tool_call_id: call-xxx, content: "25")

    Agent->>LLM: 第二次 POST: 带完整 3 条上下文
    LLM-->>Agent: 返回: assistant, content: "5 乘以 5 等于 25"
    Note over Agent: 上下文追加: 最终 assistant 文本回答
    Agent-->>User: 终端打印回答
```

---

## 四、双向上下文数据结构对比

在发起第二次请求时，发送给大模型的 `messages` 数组真实形态如下：

```json
[
  {
    "role": "user",
    "content": "5乘以5等于多少"
  },
  {
    "role": "assistant",
    "content": null,
    "tool_calls": [
      {
        "id": "call-73ca928a-e338-4f7b-adf8-1c9ecc906a7f",
        "type": "function",
        "function": {
          "name": "Calculator",
          "arguments": "{\"a\":5,\"b\":5,\"operation\":\"multiply\"}"
        }
      }
    ]
  },
  {
    "role": "tool",
    "tool_call_id": "call-73ca928a-e338-4f7b-adf8-1c9ecc906a7f",
    "content": "25"
  }
]
```
大模型依据上下文中的 `tool_call_id` 与上一步发起的 `tool_calls[0].id` 成功配对后，即可精准生成最终答复。

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

const mcpProtocolVersion = "2025-03-26"

var toolNamePattern = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "MCP endpoint accepts POST requests", http.StatusMethodNotAllowed)
		return
	}
	var request rpcRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&request); err != nil {
		writeRPC(w, nil, nil, &rpcError{Code: -32700, Message: "Parse error"})
		return
	}
	if request.JSONRPC != "2.0" {
		writeRPC(w, request.ID, nil, &rpcError{Code: -32600, Message: "Invalid Request"})
		return
	}

	var result any
	var rpcErr *rpcError
	switch request.Method {
	case "initialize":
		result = map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]string{"name": "openai-mcp", "version": "1.0.0"},
		}
	case "notifications/initialized":
		if len(request.ID) == 0 {
			return
		}
		result = map[string]any{}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		result = map[string]any{"tools": s.tools()}
	case "tools/call":
		result, rpcErr = s.callTool(r, request.Params)
	default:
		rpcErr = &rpcError{Code: -32601, Message: "Method not found"}
	}
	if len(request.ID) == 0 {
		return
	}
	writeRPC(w, request.ID, result, rpcErr)
}

func writeRPC(w http.ResponseWriter, id json.RawMessage, result any, rpcErr *rpcError) {
	w.Header().Set("Content-Type", "application/json")
	response := rpcResponse{JSONRPC: "2.0", ID: json.RawMessage(id), Result: result, Error: rpcErr}
	if len(id) == 0 {
		response.ID = json.RawMessage("null")
	}
	_ = json.NewEncoder(w).Encode(response)
}

func (s *Server) tools() []map[string]any {
	cfg := s.store.Get()
	tools := make([]map[string]any, 0, len(cfg.Models))
	for _, model := range cfg.Models {
		description := strings.TrimSpace(model.Description)
		if description == "" {
			description = "通过 OpenAI 兼容 API 调用模型 " + model.ID
		}
		tools = append(tools, map[string]any{
			"name":        modelToolName(model.ID),
			"description": description,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"prompt":        map[string]string{"type": "string", "description": "发送给模型的用户提示词"},
					"system_prompt": map[string]string{"type": "string", "description": "可选的系统提示词"},
				},
				"required":             []string{"prompt"},
				"additionalProperties": false,
			},
		})
	}
	tools = append(tools, map[string]any{
		"name":        "openai_list_models",
		"description": "列出当前已配置并可通过 MCP 调用的模型",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
	})
	return tools
}

func modelToolName(modelID string) string {
	name := strings.Trim(toolNamePattern.ReplaceAllString(modelID, "_"), "_-")
	if name == "" {
		name = "model"
	}
	name = "openai_" + name
	if len(name) > 64 {
		name = name[:64]
	}
	return name
}

func (s *Server) callTool(r *http.Request, rawParams json.RawMessage) (any, *rpcError) {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(rawParams, &params); err != nil {
		return nil, &rpcError{Code: -32602, Message: "Invalid params"}
	}
	if params.Name == "openai_list_models" {
		models := s.store.Get().Models
		return textResult(marshalModels(models)), nil
	}
	cfg := s.store.Get()
	var selected *ModelConfig
	for i := range cfg.Models {
		if modelToolName(cfg.Models[i].ID) == params.Name {
			selected = &cfg.Models[i]
			break
		}
	}
	if selected == nil {
		return nil, &rpcError{Code: -32602, Message: "Unknown tool"}
	}
	var args struct {
		Prompt       string `json:"prompt"`
		SystemPrompt string `json:"system_prompt"`
	}
	if err := json.Unmarshal(params.Arguments, &args); err != nil || strings.TrimSpace(args.Prompt) == "" {
		return nil, &rpcError{Code: -32602, Message: "arguments.prompt is required"}
	}
	content, err := s.openai.Chat(r.Context(), cfg, selected.ID, args.Prompt, args.SystemPrompt)
	if err != nil {
		result := textResult(err.Error())
		result["isError"] = true
		return result, nil
	}
	return textResult(content), nil
}

func textResult(text string) map[string]any {
	return map[string]any{"content": []map[string]string{{"type": "text", "text": text}}}
}

func marshalModels(models []ModelConfig) string {
	data, err := json.Marshal(models)
	if err != nil {
		return fmt.Sprintf("无法序列化模型列表：%v", err)
	}
	return string(data)
}

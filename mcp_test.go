package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPListsConfiguredModelsAndCallsOpenAI(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected Authorization header")
		}
		var request struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode backend request: %v", err)
		}
		if request.Model != "gpt-test" || len(request.Messages) != 2 || request.Messages[0].Content != "Be concise" {
			t.Errorf("unexpected chat request: %#v", request)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Hello from model"}}]}`))
	}))
	defer backend.Close()

	store, err := NewConfigStore(t.TempDir() + "/config.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(Config{
		BaseURL: backend.URL + "/v1",
		APIKey:  "test-key",
		Models:  []ModelConfig{{ID: "gpt-test", Description: "Answers general questions"}},
	}); err != nil {
		t.Fatal(err)
	}
	server := &Server{store: store, openai: NewOpenAIClient()}

	list := callMCP(t, server, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	tools := list["result"].(map[string]any)["tools"].([]any)
	if tools[0].(map[string]any)["name"] != "openai_gpt-test" {
		t.Fatalf("unexpected tool list: %#v", tools)
	}
	if tools[0].(map[string]any)["description"] != "Answers general questions" {
		t.Fatalf("tool description missing: %#v", tools[0])
	}

	result := callMCP(t, server, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"openai_gpt-test","arguments":{"prompt":"Say hello","system_prompt":"Be concise"}}}`)
	callResult := result["result"].(map[string]any)
	content := callResult["content"].([]any)[0].(map[string]any)["text"]
	if content != "Hello from model" {
		t.Fatalf("tool response text = %v", content)
	}
}

func TestConfigAPIDoesNotExposeAPIKeyAndPreservesIt(t *testing.T) {
	store, err := NewConfigStore(t.TempDir() + "/config.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(Config{BaseURL: "https://example.com/v1", APIKey: "keep-me"}); err != nil {
		t.Fatal(err)
	}
	server := &Server{store: store, openai: NewOpenAIClient()}
	response := httptest.NewRecorder()
	server.handleConfig(response, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	if strings.Contains(response.Body.String(), "keep-me") || !strings.Contains(response.Body.String(), `"api_key_set":true`) {
		t.Fatalf("config response leaked or omitted key status: %s", response.Body.String())
	}

	request := httptest.NewRequest(http.MethodPut, "/api/config", strings.NewReader(`{"base_url":"https://example.com/v1","models":[]}`))
	response = httptest.NewRecorder()
	server.handleConfig(response, request)
	if response.Code != http.StatusOK || store.Get().APIKey != "keep-me" {
		t.Fatalf("blank key should preserve saved key; status=%d config=%#v", response.Code, store.Get())
	}
}

func TestModelsEndpointUsesUnsavedConnectionSettings(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer unsaved-key" {
			t.Errorf("unexpected Authorization header")
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"model-a"},{"id":"model-b"}]}`))
	}))
	defer backend.Close()

	store, err := NewConfigStore(t.TempDir() + "/config.json")
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{store: store, openai: NewOpenAIClient()}
	request := httptest.NewRequest(http.MethodPost, "/api/models", strings.NewReader(
		`{"base_url":"`+backend.URL+`/v1","api_key":"unsaved-key"}`,
	))
	response := httptest.NewRecorder()
	server.handleModels(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "model-a") {
		t.Fatalf("model sync response: status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestConsoleServesEmbeddedFrontend(t *testing.T) {
	store, err := NewConfigStore(t.TempDir() + "/config.json")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := newConsoleHandler(&Server{store: store, openai: NewOpenAIClient()})
	if err != nil {
		t.Fatal(err)
	}
	assets, err := webFiles.ReadDir("web/dist/assets")
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{"/"}
	for _, asset := range assets {
		paths = append(paths, "/assets/"+asset.Name())
	}
	for _, path := range paths {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || response.Body.Len() == 0 {
			t.Errorf("GET %s: status=%d body=%s", path, response.Code, response.Body.String())
		}
		if response.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("GET %s did not set a Content-Security-Policy", path)
		}
	}
}

func TestConsoleAndMCPHandlersUseSeparateEndpoints(t *testing.T) {
	store, err := NewConfigStore(t.TempDir() + "/config.json")
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{store: store, openai: NewOpenAIClient(), mcpAddr: "127.0.0.1:9090"}
	console, err := newConsoleHandler(server)
	if err != nil {
		t.Fatal(err)
	}
	mcp := newMCPHandler(server)

	configResponse := httptest.NewRecorder()
	configRequest := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	configRequest.Host = "console.example:8181"
	console.ServeHTTP(configResponse, configRequest)
	if configResponse.Code != http.StatusOK || !strings.Contains(configResponse.Body.String(), `"mcp_url":"http://console.example:9090/mcp"`) {
		t.Fatalf("console config did not return separate MCP URL: status=%d body=%s", configResponse.Code, configResponse.Body.String())
	}

	response := httptest.NewRecorder()
	console.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/mcp", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("console exposed MCP endpoint: status=%d", response.Code)
	}
	response = httptest.NewRecorder()
	mcp.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("MCP listener exposed console API: status=%d", response.Code)
	}

	request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	response = httptest.NewRecorder()
	mcp.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("MCP listener rejected MCP request: status=%d body=%s", response.Code, response.Body.String())
	}
}

func callMCP(t *testing.T, server *Server, body string) map[string]any {
	t.Helper()
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	server.handleMCP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("MCP status = %d: %s", response.Code, response.Body.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	return decoded
}

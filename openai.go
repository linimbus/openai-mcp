package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type OpenAIClient struct {
	httpClient *http.Client
}

func NewOpenAIClient() *OpenAIClient {
	return &OpenAIClient{httpClient: &http.Client{Timeout: 2 * time.Minute}}
}

type remoteModelsResponse struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

func (c *OpenAIClient) Models(ctx context.Context, cfg Config) ([]string, error) {
	var response remoteModelsResponse
	if err := c.request(ctx, cfg, http.MethodGet, "/models", nil, &response); err != nil {
		return nil, err
	}
	models := make([]string, 0, len(response.Data))
	for _, model := range response.Data {
		if model.ID != "" {
			models = append(models, model.ID)
		}
	}
	return models, nil
}

func (c *OpenAIClient) Chat(ctx context.Context, cfg Config, model, prompt, systemPrompt string) (string, error) {
	messages := make([]map[string]string, 0, 2)
	if systemPrompt != "" {
		messages = append(messages, map[string]string{"role": "system", "content": systemPrompt})
	}
	messages = append(messages, map[string]string{"role": "user", "content": prompt})
	body := map[string]any{"model": model, "messages": messages}
	var response struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := c.request(ctx, cfg, http.MethodPost, "/chat/completions", body, &response); err != nil {
		return "", err
	}
	if len(response.Choices) == 0 || len(response.Choices[0].Message.Content) == 0 {
		return "", fmt.Errorf("API 返回中没有 assistant 内容")
	}
	var content string
	if err := json.Unmarshal(response.Choices[0].Message.Content, &content); err == nil {
		return content, nil
	}
	return string(response.Choices[0].Message.Content), nil
}

func (c *OpenAIClient) request(ctx context.Context, cfg Config, method, path string, body any, output any) error {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	var requestBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode API request: %w", err)
		}
		requestBody = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, requestBody)
	if err != nil {
		return fmt.Errorf("create API request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("连接 OpenAI 兼容 API 失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if len(message) == 0 {
			return fmt.Errorf("API 请求失败：HTTP %d", resp.StatusCode)
		}
		return fmt.Errorf("API 请求失败：HTTP %d：%s", resp.StatusCode, strings.TrimSpace(string(message)))
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(output); err != nil {
		return fmt.Errorf("解析 API 响应失败：%w", err)
	}
	return nil
}

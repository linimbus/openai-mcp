package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
)

//go:embed web/dist
var webFiles embed.FS

type Server struct {
	store        *ConfigStore
	openai       *OpenAIClient
	mcpAddr      string
	mcpPublicURL string
}

type configRequest struct {
	BaseURL     string        `json:"base_url"`
	APIKey      string        `json:"api_key"`
	ClearAPIKey bool          `json:"clear_api_key"`
	Models      []ModelConfig `json:"models"`
}

type ginEmbeddedFS struct {
	fs.FS
}

func (embedded ginEmbeddedFS) Open(name string) (http.File, error) {
	return http.FS(embedded.FS).Open(strings.TrimPrefix(name, "/"))
}

func main() {
	configPath := os.Getenv("CONFIG_FILE")
	if configPath == "" {
		configPath = "config.json"
	}
	store, err := NewConfigStore(configPath)
	if err != nil {
		log.Fatal(err)
	}
	mcpAddr := envOrDefault("MCP_ADDR", "127.0.0.1:8080")
	consoleAddr := envOrDefault("CONSOLE_ADDR", "127.0.0.1:8081")
	server := &Server{
		store:        store,
		openai:       NewOpenAIClient(),
		mcpAddr:      mcpAddr,
		mcpPublicURL: strings.TrimRight(os.Getenv("MCP_PUBLIC_URL"), "/"),
	}
	consoleHandler, err := newConsoleHandler(server)
	if err != nil {
		log.Fatal(err)
	}
	mcpHandler := newMCPHandler(server)
	consoleHTTPServer := &http.Server{
		Addr:              consoleAddr,
		Handler:           consoleHandler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	mcpHTTPServer := &http.Server{
		Addr:              mcpAddr,
		Handler:           mcpHandler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	consoleListener, err := net.Listen("tcp", consoleAddr)
	if err != nil {
		log.Fatalf("listen on console address %s: %v", consoleAddr, err)
	}
	mcpListener, err := net.Listen("tcp", mcpAddr)
	if err != nil {
		_ = consoleListener.Close()
		log.Fatalf("listen on MCP address %s: %v", mcpAddr, err)
	}

	serverErrors := make(chan error, 2)
	go func() { serverErrors <- consoleHTTPServer.Serve(consoleListener) }()
	go func() { serverErrors <- mcpHTTPServer.Serve(mcpListener) }()
	log.Printf("console listening on http://%s", consoleAddr)
	log.Printf("MCP backend listening on http://%s/mcp", mcpAddr)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case <-ctx.Done():
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP server stopped: %v", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := consoleHTTPServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown console server: %v", err)
	}
	if err := mcpHTTPServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown MCP server: %v", err)
	}
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func newConsoleHandler(server *Server) (http.Handler, error) {
	webFS, err := fs.Sub(webFiles, "web/dist")
	if err != nil {
		return nil, err
	}
	assetsFS, err := fs.Sub(webFS, "assets")
	if err != nil {
		return nil, err
	}
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery(), securityHeaders)
	router.GET("/api/config", gin.WrapF(server.handleConfig))
	router.PUT("/api/config", gin.WrapF(server.handleConfig))
	router.POST("/api/models", gin.WrapF(server.handleModels))
	router.StaticFS("/assets", ginEmbeddedFS{FS: assetsFS})
	router.GET("/", gin.WrapF(server.handleWeb))
	router.NoRoute(func(c *gin.Context) {
		http.NotFound(c.Writer, c.Request)
	})
	return router, nil
}

func newMCPHandler(server *Server) http.Handler {
	router := gin.New()
	router.Use(gin.Recovery(), securityHeaders)
	router.POST("/mcp", gin.WrapF(server.handleMCP))
	router.NoRoute(func(c *gin.Context) {
		http.NotFound(c.Writer, c.Request)
	})
	return router
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := s.store.Get()
		writeJSON(w, http.StatusOK, map[string]any{
			"base_url":    cfg.BaseURL,
			"api_key_set": cfg.APIKey != "",
			"models":      cfg.Models,
			"mcp_url":     s.mcpURL(r),
		})
	case http.MethodPut:
		var request configRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&request); err != nil {
			http.Error(w, "无效的 JSON 配置", http.StatusBadRequest)
			return
		}
		cfg := s.store.Get()
		cfg.BaseURL = strings.TrimSpace(request.BaseURL)
		cfg.Models = request.Models
		if request.APIKey != "" {
			cfg.APIKey = request.APIKey
		} else if request.ClearAPIKey {
			cfg.APIKey = ""
		}
		if err := s.store.Save(cfg); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"saved": true, "api_key_set": cfg.APIKey != ""})
	default:
		methodNotAllowed(w, http.MethodGet+", "+http.MethodPut)
	}
}

func (s *Server) mcpURL(r *http.Request) string {
	if s.mcpPublicURL != "" {
		return s.mcpPublicURL
	}
	mcpAddr := s.mcpAddr
	if mcpAddr == "" {
		mcpAddr = "127.0.0.1:8080"
	}
	_, port, err := net.SplitHostPort(mcpAddr)
	if err != nil {
		return "http://" + r.Host + "/mcp"
	}
	host := r.Host
	if requestHost, _, err := net.SplitHostPort(r.Host); err == nil {
		host = requestHost
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return (&url.URL{
		Scheme: scheme,
		Host:   net.JoinHostPort(host, port),
		Path:   "/mcp",
	}).String()
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	cfg := s.store.Get()
	var request configRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&request); err != nil {
		http.Error(w, "无效的连接配置", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(request.BaseURL) != "" {
		cfg.BaseURL = strings.TrimSpace(request.BaseURL)
	}
	if request.APIKey != "" {
		cfg.APIKey = request.APIKey
	} else if request.ClearAPIKey {
		cfg.APIKey = ""
	}
	if cfg.BaseURL == "" {
		http.Error(w, "请先配置 API 地址", http.StatusBadRequest)
		return
	}
	models, err := s.openai.Models(r.Context(), cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"models": models})
}

func (s *Server) handleWeb(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := webFiles.ReadFile("web/dist/index.html")
	if err != nil {
		http.Error(w, "控制台资源不可用", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	http.Error(w, "不支持的请求方法", http.StatusMethodNotAllowed)
}

func securityHeaders(c *gin.Context) {
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'")
	c.Next()
}

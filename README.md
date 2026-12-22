# OpenAI MCP

将 OpenAI 及兼容 Chat Completions 的模型服务包装为 MCP 工具，并提供本地 Web 控制台配置 API 地址、密钥、模型及模型功能说明。

## 运行

后端使用 Gin，前端使用 React、TypeScript、Vite 和 Ant Design。需要 Go 1.23 或更高版本及 Node.js：

```sh
cd frontend
npm ci
npm run build
cd ..
go run .
```

控制台默认运行在 <http://127.0.0.1:8081>，MCP 后端默认监听 <http://127.0.0.1:8080/mcp>。API 地址填写完整 API 根路径（通常以 `/v1` 结尾），控制台可测试连接并获取模型。每个保存的模型都会成为一个 MCP 工具；工具名由模型 ID 转换得到，工具说明使用该模型的功能说明。配置及 API Key 写入当前目录 `config.json`，文件权限为 `0600`。

可分别通过 `CONSOLE_ADDR` 和 `MCP_ADDR` 修改控制台及 MCP 后端监听地址，通过 `CONFIG_FILE` 指定配置文件路径。若服务部署在反向代理或其他公网地址后，可用 `MCP_PUBLIC_URL` 设置客户端实际使用的 MCP URL：

```sh
CONSOLE_ADDR=127.0.0.1:8081 MCP_ADDR=127.0.0.1:8080 \
  MCP_PUBLIC_URL=https://mcp.example.com/mcp CONFIG_FILE=./config.json go run .
```

默认仅监听本机。控制台目前没有登录认证，不建议将控制台端口公开暴露到不可信网络。

前端开发时，在一个终端运行 `go run .` 启动服务，在另一个终端运行 `cd frontend && npm run dev`。Vite 会将 `/api` 请求代理到控制台端口 8081，将 `/mcp` 请求代理到后端端口 8080。前端生产构建输出至 `web/dist` 并嵌入 Go 程序；修改前端后重新运行 `npm run build`。

## Docker 镜像

使用仓库脚本构建多阶段镜像（镜像内会先构建 React 前端，再编译 Go 服务）：

```sh
./scripts/build-docker.sh
# 可选：自定义镜像标签
./scripts/build-docker.sh openai-mcp:1.0.0
```

配置目录挂载到 `/data`，重启容器后配置和 API Key 会保留：

```sh
docker run --rm -p 8080:8080 -p 8081:8081 \
  -v openai-mcp-data:/data \
  openai-mcp:latest
```

打开 <http://127.0.0.1:8081> 配置模型；MCP 客户端连接 <http://127.0.0.1:8080/mcp>。容器使用非 root 用户运行；建议只向可信网络开放控制台端口，控制台尚未启用登录认证。

## MCP 客户端

配置后，将 `http://127.0.0.1:8080/mcp` 添加为 Streamable HTTP MCP 服务。服务支持 `initialize`、`ping`、`tools/list` 和 `tools/call`。每个模型工具接收 `prompt` 和可选的 `system_prompt`，并调用对应的 OpenAI 兼容 `/chat/completions` 接口；`openai_list_models` 返回当前配置模型。

## 验证

```sh
go test ./...
```

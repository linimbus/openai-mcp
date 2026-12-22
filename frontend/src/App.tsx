import { useEffect, useState } from "react";
import {
  Alert,
  Button,
  Card,
  Checkbox,
  ConfigProvider,
  Divider,
  Input,
  Space,
  Tag,
  Typography,
  message,
} from "antd";

const { Text, Title } = Typography;

type ModelConfig = {
  id: string;
  description: string;
};

type ModelEntry = ModelConfig & {
  key: string;
};

type SavedConfig = {
  base_url: string;
  api_key_set: boolean;
  models: ModelConfig[];
  mcp_url: string;
};

type ApiConfig = {
  base_url: string;
  api_key?: string;
  clear_api_key?: boolean;
  models?: ModelConfig[];
};

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const response = await fetch(url, init);
  if (!response.ok) {
    const detail = (await response.text()).trim();
    throw new Error(detail || `请求失败（${response.status}）`);
  }
  return response.json() as Promise<T>;
}

function toolName(id: string): string {
  const safeID = id.trim().replace(/[^a-zA-Z0-9_-]+/g, "_").replace(/^[_-]+|[_-]+$/g, "");
  return `openai_${safeID || "model"}`.slice(0, 64);
}

export default function App() {
  const [messageApi, contextHolder] = message.useMessage();
  const [baseURL, setBaseURL] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [apiKeySet, setApiKeySet] = useState(false);
  const [clearApiKey, setClearApiKey] = useState(false);
  const [models, setModels] = useState<ModelEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [connecting, setConnecting] = useState(false);
  const [connection, setConnection] = useState<"untested" | "success" | "error">("untested");

  const [mcpURL, setMCPURL] = useState(`${window.location.protocol}//${window.location.hostname}:8080/mcp`);

  useEffect(() => {
    let active = true;
    requestJSON<SavedConfig>("/api/config")
      .then((config) => {
        if (!active) return;
        setBaseURL(config.base_url || "");
        setApiKeySet(config.api_key_set);
        setModels((config.models || []).map((model) => ({ ...model, key: crypto.randomUUID() })));
        if (config.mcp_url) setMCPURL(config.mcp_url);
      })
      .catch((error: unknown) => {
        if (active) messageApi.error(error instanceof Error ? error.message : "读取配置失败");
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [messageApi]);

  function updateModel(index: number, patch: Partial<ModelConfig>) {
    setModels((current) => current.map((model, itemIndex) =>
      itemIndex === index ? { ...model, ...patch } : model,
    ));
  }

  function connectionConfig(): ApiConfig {
    return {
      base_url: baseURL.trim(),
      api_key: apiKey,
      clear_api_key: clearApiKey,
    };
  }

  async function testConnection() {
    setConnecting(true);
    setConnection("untested");
    try {
      const result = await requestJSON<{ models: string[] }>("/api/models", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(connectionConfig()),
      });
      setModels((current) => {
        const existing = new Set(current.map((model) => model.id));
        return [
          ...current,
          ...result.models
            .filter((id) => !existing.has(id))
            .map((id) => ({ id, description: "", key: crypto.randomUUID() })),
        ];
      });
      setConnection("success");
      messageApi.success(`连接成功，发现 ${result.models.length} 个模型`);
    } catch (error) {
      setConnection("error");
      messageApi.error(error instanceof Error ? error.message : "连接失败");
    } finally {
      setConnecting(false);
    }
  }

  async function saveConfig() {
    setSaving(true);
    try {
      const result = await requestJSON<{ api_key_set: boolean }>("/api/config", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          ...connectionConfig(),
          models: models.map((model) => ({
            id: model.id.trim(),
            description: model.description.trim(),
          })),
        }),
      });
      setApiKey("");
      setClearApiKey(false);
      setApiKeySet(result.api_key_set);
      messageApi.success("配置已安全保存");
    } catch (error) {
      messageApi.error(error instanceof Error ? error.message : "配置保存失败");
    } finally {
      setSaving(false);
    }
  }

  async function copyMCPURL() {
    try {
      await navigator.clipboard.writeText(mcpURL);
      messageApi.success("MCP 地址已复制");
    } catch {
      messageApi.error("复制失败，请手动复制地址");
    }
  }

  return (
    <ConfigProvider
      theme={{
        token: {
          colorPrimary: "#157b55",
          colorText: "#17211d",
          colorTextSecondary: "#78827d",
          colorBorder: "#e7ebe8",
          borderRadius: 8,
          fontFamily: '"DM Sans", "Noto Sans SC", sans-serif',
        },
      }}
    >
      {contextHolder}
      <header className="topbar">
        <a className="brand" href="/" aria-label="OpenAI MCP 首页">
          <span className="brand-mark">M</span>
          <span>OpenAI <strong>MCP</strong></span>
        </a>
        <Tag color="green" bordered={false}>本地控制台</Tag>
      </header>

      <main className="page">
        <section className="intro">
          <Text className="eyebrow">MODEL CONNECTOR</Text>
          <Title level={1}>把你的模型，接入 MCP</Title>
          <Text className="intro-copy">
            配置 OpenAI 兼容接口，为每个模型编写功能说明，并将它们作为 MCP 工具提供给 AI 客户端。
          </Text>
        </section>

        <Card className="section-card" loading={loading}>
          <div className="section-heading">
            <div className="step">01</div>
            <div className="section-title">
              <Title level={4}>API 连接</Title>
              <Text type="secondary">连接 OpenAI 或其他兼容 Chat Completions 的服务</Text>
            </div>
            <Tag color={connection === "success" ? "success" : connection === "error" ? "error" : "default"}>
              {connection === "success" ? "连接成功" : connection === "error" ? "连接失败" : "未测试"}
            </Tag>
          </div>
          <div className="field">
            <label htmlFor="base-url">API 基础地址</label>
            <Input
              id="base-url"
              size="large"
              value={baseURL}
              onChange={(event) => setBaseURL(event.target.value)}
              placeholder="https://api.openai.com/v1"
            />
            <Text type="secondary" className="field-note">
              填写包含 /v1 的 API 根地址，例如 https://api.openai.com/v1
            </Text>
          </div>
          <div className="field">
            <label htmlFor="api-key">API Key {apiKeySet && <Tag color="green">已保存</Tag>}</label>
            <Input.Password
              id="api-key"
              size="large"
              value={apiKey}
              onChange={(event) => setApiKey(event.target.value)}
              placeholder={apiKeySet ? "已保存密钥；留空可继续使用" : "sk-..."}
              autoComplete="new-password"
            />
            <Text type="secondary" className="field-note">
              密钥只保存在服务端本机配置文件，不会回显。
            </Text>
          </div>
          {apiKeySet && (
            <Checkbox checked={clearApiKey} onChange={(event) => setClearApiKey(event.target.checked)}>
              清除已保存的 API Key
            </Checkbox>
          )}
          <Divider />
          <Space wrap>
            <Button type="default" size="large" loading={connecting} onClick={testConnection}>
              测试连接并获取模型
            </Button>
            <Text type="secondary">也可以手动添加模型 ID</Text>
          </Space>
        </Card>

        <Card className="section-card">
          <div className="section-heading">
            <div className="step">02</div>
            <div className="section-title">
              <Title level={4}>模型与工具说明</Title>
              <Text type="secondary">每个模型会生成一个 MCP 工具，说明将展示给 MCP 客户端</Text>
            </div>
            <Button
              type="default"
              onClick={() => setModels((current) => [
                ...current,
                { id: "", description: "", key: crypto.randomUUID() },
              ])}
            >
              ＋ 添加模型
            </Button>
          </div>
          {models.length === 0 ? (
            <div className="empty-state">尚未添加模型。点击「添加模型」开始配置。</div>
          ) : (
            <Space direction="vertical" size={12} className="model-list">
              {models.map((model, index) => (
                <div className="model-card" key={model.key}>
                  <div className="model-topline">
                    <div className="field model-id">
                      <label htmlFor={`model-${index}`}>模型 ID</label>
                      <Input
                        id={`model-${index}`}
                        value={model.id}
                        onChange={(event) => updateModel(index, { id: event.target.value })}
                        placeholder="gpt-4o-mini"
                      />
                    </div>
                    <Button
                      type="text"
                      danger
                      onClick={() => setModels((current) => current.filter((_, itemIndex) => itemIndex !== index))}
                    >
                      移除
                    </Button>
                  </div>
                  <div className="field">
                    <label htmlFor={`description-${index}`}>MCP 工具功能说明</label>
                    <Input.TextArea
                      id={`description-${index}`}
                      value={model.description}
                      onChange={(event) => updateModel(index, { description: event.target.value })}
                      placeholder="描述模型适合处理的任务，客户端将根据说明选择此工具"
                      maxLength={4000}
                      autoSize={{ minRows: 2, maxRows: 5 }}
                      showCount
                    />
                  </div>
                  <div className="tool-preview">
                    <Text type="secondary">生成的工具名</Text>
                    <code>{toolName(model.id)}</code>
                  </div>
                </div>
              ))}
            </Space>
          )}
        </Card>

        <div className="save-row">
          <Button type="primary" size="large" loading={saving} onClick={saveConfig}>
            保存配置
          </Button>
        </div>

        <Card className="section-card connection-card">
          <div className="section-heading">
            <div className="step">03</div>
            <div className="section-title">
              <Title level={4}>连接 MCP 客户端</Title>
              <Text type="secondary">将 MCP 服务地址添加到支持 Streamable HTTP 的客户端</Text>
            </div>
          </div>
          {connection === "error" && (
            <Alert type="warning" showIcon message="连接 API 失败" description="检查 API 地址、密钥以及服务端网络连接后重试。" />
          )}
          <div className="endpoint">
            <code>{mcpURL}</code>
            <Button onClick={copyMCPURL}>复制地址</Button>
          </div>
          <Text type="secondary" className="footnote">
            配置保存在服务端本机 config.json。控制台默认仅监听本机，建议不要将未启用身份验证的服务公开暴露。
          </Text>
        </Card>
        <footer>OpenAI MCP · 配置及密钥仅保存在本机</footer>
      </main>
    </ConfigProvider>
  );
}

package ragengine

import (
	"os"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Config 是连接引擎的配置。
type Config struct {
	Kind    string // ragflow | native | none
	BaseURL string
	APIKey  string
	Timeout time.Duration
	// DB 是 native 本地引擎的存储句柄；仅 native 使用，由 ragmodel.Service.ResolveConfig 注入。
	DB *gorm.DB
	// Embedder 是可选的向量化客户端（OpenAI 兼容 /embeddings），仅 native 使用，由 ResolveConfig 注入。
	// 为 nil（未配置 embedding）时 native 自动降级为纯关键词检索，无外部模型也能跑。
	Embedder Embedder
	// EmbeddingModel 是注入 Embedder 对应的模型标识，仅用于进程内向量缓存键（可空）。
	EmbeddingModel string
	// GraphRAG 是 native 本地引擎的图谱增强开关（默认 false，关闭时检索行为与原先完全一致）。
	// 开启后，检索会在常规打分之上叠加「启发式词项共现图」的加权扩展；本机无外部模型，该图不做 LLM 实体/关系抽取
	// （见 native_graph.go）。ragflow 等外部引擎不支持此开关，其 GraphRAG 能力由 Capabilities 自报。
	GraphRAG bool
}

// defaultTimeout 是引擎调用超时。
const defaultTimeout = 60 * time.Second

// defaultKind 是未指定引擎类型时的默认值：native（纯 DB 本地引擎，零外部依赖、无需 Docker，开箱可用）。
// 生产要向量 / 混合检索时显式设 NEXRAG_ENGINE=ragflow。
const defaultKind = "native"

// Normalize 补齐默认值（不修改接收者）。
func (c Config) Normalize() Config {
	c.Kind = strings.ToLower(strings.TrimSpace(c.Kind))
	if c.Kind == "" {
		c.Kind = defaultKind
	}
	if c.Timeout <= 0 {
		c.Timeout = defaultTimeout
	}
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	c.APIKey = strings.TrimSpace(c.APIKey)
	return c
}

// Enabled 报告配置是否可用（native 不需要地址）。
func (c Config) Enabled() bool {
	c = c.Normalize()
	switch c.Kind {
	case "none", "off", "disabled":
		return false
	case "native":
		return true
	default:
		return c.BaseURL != ""
	}
}

// FromEnv 读取 NEXRAG_* 环境变量（避免与框架 NEXADMIN_* 冲突）。
func FromEnv() Config {
	return Config{
		Kind:     os.Getenv("NEXRAG_ENGINE"),
		BaseURL:  os.Getenv("NEXRAG_ENGINE_BASE_URL"),
		APIKey:   os.Getenv("NEXRAG_ENGINE_API_KEY"),
		Timeout:  parseSeconds(os.Getenv("NEXRAG_ENGINE_TIMEOUT_SEC")),
		GraphRAG: parseBoolEnv(os.Getenv("NEXRAG_GRAPHRAG")),
	}.Normalize()
}

// parseBoolEnv 解析「真值」环境变量（1/true/yes/on/y，大小写不敏感），其余一律 false。
func parseBoolEnv(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on", "y":
		return true
	}
	return false
}

func parseSeconds(s string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(n) * time.Second
}

// New 按 Kind 创建引擎适配器；配置不可用时返回 ErrDisabled。
func New(cfg Config) (Engine, error) {
	cfg = cfg.Normalize()
	switch cfg.Kind {
	case "none", "off", "disabled":
		return nil, ErrDisabled
	case "native":
		return NewNative(cfg), nil
	case "ragflow":
		if cfg.BaseURL == "" {
			return nil, ErrDisabled
		}
		return NewRAGFlow(cfg), nil
	default:
		return nil, ErrBadInput
	}
}

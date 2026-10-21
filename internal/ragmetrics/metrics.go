// Package ragmetrics 把 RAG 业务指标接入框架的 Prometheus /metrics。
//
// 为什么不用改框架区：core/metrics 暴露了扩展点 `AddCollector(name, Collector)` 与
// `Writer`（Family / Sample / Gauge / Counter），二开只需在自己包里注册一个 Collector，
// 框架的 /metrics（默认仅回环、可配 Bearer）就会带上这些指标族。
//
// 口径说明：这里只做**进程内原子计数**（热路径零分配、无锁），提供「运行时可观测性」；
// 与 internal/ragusage 的权威用量（biz_rag_usage_daily，用于计费 / 配额）**刻意解耦**，
// 两者互不依赖、可互相佐证。
package ragmetrics

import (
	"sync/atomic"

	"nextrag--git/core/metrics"
)

var (
	ingestOK         atomic.Int64 // 摄取成功
	ingestFailed     atomic.Int64 // 摄取失败（引擎返回错误）
	retrieveTotal    atomic.Int64 // 检索轮次（多查询融合 / Agentic 迭代各计一次）
	chatTotal        atomic.Int64 // 问答出口（含拒答 / 闲聊 / 抽取式）
	chatRefusedTotal atomic.Int64 // 「依据不足」拒答
	citationsTotal   atomic.Int64 // 累计返回引用条数
	authDeniedTotal  atomic.Int64 // 对外 API Key 鉴权失败
	quotaRejected    atomic.Int64 // 每日配额超限被拒
)

// init 把采集器登记到框架注册表（同名替换，幂等）。
func init() { metrics.AddCollector("rag", render) }

// Ingest 记录一次文档摄取（ok=false 表示引擎返回错误）。
func Ingest(ok bool) {
	if ok {
		ingestOK.Add(1)
		return
	}
	ingestFailed.Add(1)
}

// Retrieve 记录一次检索轮次（retrieveQueries 每调用一次计一次）。
func Retrieve() { retrieveTotal.Add(1) }

// Chat 记录一次问答出口：refused 表示「依据不足」拒答（mode=no_evidence），
// citations 为该次回答返回的引用条数（含抽取式 / LLM 两种）。
func Chat(refused bool, citations int) {
	chatTotal.Add(1)
	if refused {
		chatRefusedTotal.Add(1)
	}
	if citations > 0 {
		citationsTotal.Add(int64(citations))
	}
}

// AuthDenied 记录一次对外 API Key 鉴权失败（非法 / 停用 / 过期）。
func AuthDenied() { authDeniedTotal.Add(1) }

// QuotaRejected 记录一次因每日配额超限被拒的请求。
func QuotaRejected() { quotaRejected.Add(1) }

// Snapshot 是一次全量计数快照（便于单测与本地核对）。
type Snapshot struct {
	IngestOK      int64
	IngestFailed  int64
	Retrieve      int64
	Chat          int64
	ChatRefused   int64
	Citations     int64
	AuthDenied    int64
	QuotaRejected int64
}

// Take 返回当前计数快照。
func Take() Snapshot {
	return Snapshot{
		IngestOK:      ingestOK.Load(),
		IngestFailed:  ingestFailed.Load(),
		Retrieve:      retrieveTotal.Load(),
		Chat:          chatTotal.Load(),
		ChatRefused:   chatRefusedTotal.Load(),
		Citations:     citationsTotal.Load(),
		AuthDenied:    authDeniedTotal.Load(),
		QuotaRejected: quotaRejected.Load(),
	}
}

// Reset 清零全部计数（仅供单测使用）。
func Reset() {
	ingestOK.Store(0)
	ingestFailed.Store(0)
	retrieveTotal.Store(0)
	chatTotal.Store(0)
	chatRefusedTotal.Store(0)
	citationsTotal.Store(0)
	authDeniedTotal.Store(0)
	quotaRejected.Store(0)
}

// render 由框架在抓取 /metrics 时调用。
func render(w *metrics.Writer) {
	w.Counter("rag_ingest_total", "RAG 文档摄取次数", float64(ingestOK.Load()), "result", "ok")
	w.Counter("rag_ingest_total", "RAG 文档摄取次数", float64(ingestFailed.Load()), "result", "failed")
	w.Counter("rag_retrieve_total", "RAG 检索轮次（多查询融合 / Agentic 迭代各计一次）", float64(retrieveTotal.Load()))
	w.Counter("rag_chat_total", "RAG 问答出口次数（含拒答 / 闲聊 / 抽取式）", float64(chatTotal.Load()))
	w.Counter("rag_chat_refused_total", "RAG 「依据不足」拒答次数", float64(chatRefusedTotal.Load()))
	w.Counter("rag_citations_returned_total", "RAG 问答累计返回引用条数", float64(citationsTotal.Load()))
	w.Counter("rag_auth_denied_total", "对外 API Key 鉴权失败次数", float64(authDeniedTotal.Load()))
	w.Counter("rag_quota_rejected_total", "每日配额超限被拒的请求次数", float64(quotaRejected.Load()))
}

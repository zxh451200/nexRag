/**
 * nexRag 官方 JS SDK（零依赖，Node 18+ / 现代浏览器）。
 *
 *   import { NexRAG } from './nexrag.mjs'
 *   const client = new NexRAG({ baseUrl: 'http://127.0.0.1:18080/api/v1', apiKey: 'nr-...' })
 *   const res = await client.chat({ messages: [{ role: 'user', content: '年假多少天？' }] })
 *   console.log(res.choices[0].message.content)
 */
export class NexRAGError extends Error {
  constructor(message, { status = 0, code = '', type = '' } = {}) {
    super(message)
    this.name = 'NexRAGError'
    this.status = status
    this.code = code
    this.type = type
  }
}

export class NexRAG {
  constructor({ baseUrl, apiKey, fetchImpl } = {}) {
    if (!baseUrl) throw new Error('NexRAG: baseUrl is required (e.g. http://host:18080/api/v1)')
    if (!apiKey) throw new Error('NexRAG: apiKey is required')
    this.baseUrl = String(baseUrl).replace(/\/+$/, '')
    this.apiKey = apiKey
    this.fetch = fetchImpl || globalThis.fetch
    if (typeof this.fetch !== 'function') throw new Error('NexRAG: fetch is not available')
  }

  headers(extra = {}) {
    return { Authorization: 'Bearer ' + this.apiKey, ...extra }
  }

  async #error(res) {
    let body = {}
    try { body = await res.json() } catch { /* ignore */ }
    const err = body?.error || {}
    throw new NexRAGError(err.message || `nexRAG HTTP ${res.status}`, {
      status: res.status, code: err.code || '', type: err.type || '',
    })
  }

  async #json(path, { method = 'GET', body, signal, headers } = {}) {
    const res = await this.fetch(this.baseUrl + path, {
      method,
      headers: this.headers({ ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}), ...headers }),
      body: body !== undefined ? JSON.stringify(body) : undefined,
      signal,
    })
    if (!res.ok) await this.#error(res)
    return res.json()
  }

  /** GET /v1/models */
  models() {
    return this.#json('/v1/models')
  }

  /** POST /v1/chat/completions（非流式） */
  chat({ messages, model, temperature, maxTokens, user, signal } = {}) {
    return this.#json('/v1/chat/completions', {
      method: 'POST',
      signal,
      body: {
        messages,
        ...(model ? { model } : {}),
        ...(temperature != null ? { temperature } : {}),
        ...(maxTokens != null ? { max_tokens: maxTokens } : {}),
        ...(user ? { user } : {}),
      },
    })
  }

  /** POST /v1/chat/completions（流式）：逐块产出 OpenAI 兼容 chunk。 */
  async *streamChat({ messages, model, temperature, maxTokens, user, signal } = {}) {
    const res = await this.fetch(this.baseUrl + '/v1/chat/completions', {
      method: 'POST',
      headers: this.headers({ 'Content-Type': 'application/json' }),
      body: JSON.stringify({
        messages,
        stream: true,
        ...(model ? { model } : {}),
        ...(temperature != null ? { temperature } : {}),
        ...(maxTokens != null ? { max_tokens: maxTokens } : {}),
        ...(user ? { user } : {}),
      }),
      signal,
    })
    if (!res.ok) await this.#error(res)
    const reader = res.body.getReader()
    const decoder = new TextDecoder()
    let buf = ''
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      buf += decoder.decode(value, { stream: true }).replace(/\r\n/g, '\n')
      let idx
      while ((idx = buf.indexOf('\n\n')) >= 0) {
        const block = buf.slice(0, idx)
        buf = buf.slice(idx + 2)
        for (const line of block.split('\n')) {
          if (!line.startsWith('data:')) continue
          const data = line.slice(5).trim()
          if (!data || data === '[DONE]') continue
          try { yield JSON.parse(data) } catch { /* ignore keep-alive */ }
        }
      }
    }
  }

  /** POST /v1/embeddings */
  embeddings(input, { model, user, signal, encodingFormat } = {}) {
    return this.#json('/v1/embeddings', {
      method: 'POST',
      signal,
      body: {
        input,
        ...(model ? { model } : {}),
        ...(user ? { user } : {}),
        ...(encodingFormat ? { encoding_format: encodingFormat } : {}),
      },
    })
  }

  /** POST /v1/rerank */
  rerank(query, documents, { model, topN, signal } = {}) {
    return this.#json('/v1/rerank', {
      method: 'POST',
      signal,
      body: {
        query,
        documents,
        ...(model ? { model } : {}),
        ...(topN != null ? { top_n: topN } : {}),
      },
    })
  }
}

/** 便捷方法：非流式问答并直接返回文本。 */
export async function ask(client, question, { system, model, signal } = {}) {
  const messages = []
  if (system) messages.push({ role: 'system', content: system })
  messages.push({ role: 'user', content: question })
  const res = await client.chat({ messages, model, signal })
  return res?.choices?.[0]?.message?.content ?? ''
}

export default NexRAG

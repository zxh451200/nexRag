# nexRag JS SDK / Web Widget

零依赖，Node 18+ 与现代浏览器可用。

## 安装

把 `nexrag.mjs`（或打包后的版本）放进你的项目：

```js
import { NexRAG, ask } from './nexrag.mjs'

const client = new NexRAG({
  baseUrl: 'http://127.0.0.1:18080/api/v1',
  apiKey: 'nr-xxxxxxxx', // 后台「开放平台」创建，scopes 留空 = chat/embeddings/rerank 全部
})

// 非流式
const answer = await ask(client, '年假有多少天？')
console.log(answer)

// 流式
for await (const chunk of client.streamChat({ messages: [{ role: 'user', content: '报销流程是什么？' }] })) {
  process.stdout.write(chunk.choices?.[0]?.delta?.content ?? '')
}

// Embeddings / Rerank
const emb = await client.embeddings(['hello', 'world'])
const rer = await client.rerank('报销', ['报销流程', '年假制度'])
```

## Web Widget（网页挂件）

后端已内置 `GET /api/v1/ragapps/widget.js`，在任意网页引入即可（`data-app-token` 来自应用发布后的分享 token）：

```html
<script
  src="http://127.0.0.1:18080/api/v1/ragapps/widget.js"
  data-base-url="http://127.0.0.1:18080"
  data-app-token="<发布分享 token>"
  data-title="在线咨询"
  data-position="right"
  defer
></script>
```

挂件在右下角创建悬浮按钮 + iframe（复用公开分享页 `/ragapps/public/:token`），移动端自动全屏，Esc 关闭。

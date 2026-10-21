# nexRag 引擎面部署（starter）

本目录是「引擎面」的一体化起步编排，**控制面（本仓库 Go 服务）单独部署**，通过以下环境变量接入引擎。

## 一、启动引擎面

```bash
cd internal/deploy/rag
docker compose up -d
```

启动后 RAGFlow Web/API 在 `http://<host>:9380`。首次进入需在 RAGFlow 内创建 API Key。

## 二、配置控制面（环境变量，前缀 NEXRAG_*，避免与框架 NEXADMIN_* 冲突）

| 变量 | 说明 | 示例 |
| --- | --- | --- |
| `NEXRAG_ENGINE` | 引擎类型：ragflow / native / none | `ragflow` |
| `NEXRAG_ENGINE_BASE_URL` | 引擎地址（不含 `/api/v1`） | `http://127.0.0.1:9380` |
| `NEXRAG_ENGINE_API_KEY` | 引擎 API Key | `ragflow-xxxx` |
| `NEXRAG_ENGINE_TIMEOUT_SEC` | 调用超时（秒，默认 60） | `60` |

也可在后台「RAG 模型」里新增一条 `kind=engine` 的配置，会覆盖上面的环境变量（优先级更高）。

## 三、组件与许可

| 组件 | 版本 | 许可 | 说明 |
| --- | --- | --- | --- |
| RAGFlow | v0.20.0 | Apache-2.0 | 默认知识引擎（解析 / 混合检索 / 重排 / GraphRAG） |
| Infinity | v0.6.0 | Apache-2.0 | 文档引擎（替代 Elasticsearch） |
| MySQL | 8.4 | GPLv2（独立服务运行，不链接分发） | RAGFlow 元数据库 |
| Valkey | 8 | BSD-3 | 缓存 |
| SeaweedFS | 3.80 | Apache-2.0 | 对象存储（替代 MinIO） |

> 镜像 tag 为起步参考值，生产请对照各项目最新 release 锁定版本后再上线。
> 刻意规避：Elasticsearch（Elastic License）、MinIO（AGPL）、Dify / FastGPT（附加限制）。

## 不装 Docker 也能跑通（native 本地引擎）

本目录的 `docker-compose.yml` **只在要接 RAGFlow 时才需要**。默认情况（`NEXRAG_ENGINE` 不设或设为 `native`）nexRag 使用**纯 DB 本地引擎**：
dataset / document / chunk 落在本库表 `biz_rag_engine_*`（迁移 `019_ragengine_native.sql`），无任何外部服务依赖。
零配置即可跑通「上传 → 分块 → 检索问答」；检索为关键词/字符级（可参考 `internal/ragengine/native.go` 与 `native_rank.go`）。
生产要向量/混合检索时，再启动本目录 compose 并把 `NEXRAG_ENGINE` 设为 `ragflow`。

## 三之二、非 Docker 一键起（本机自检 + 启动 + 停）

本机没装 Docker 时，一条命令完成自检 → 构建 → 起服务 → 健康检查 → 打印开箱清单（默认 native 本地引擎，零外部依赖）：

```powershell
pwsh -File internal/deploy/rag/tools/quickstart.ps1          # 起服务(18080)；-WithMock 加起 mockmodel(19090)；-SkipBuild 跳过构建
pwsh -File internal/deploy/rag/tools/quickstart.ps1 -Stop    # 只按 PID 停本脚本起过的进程
```

自检 MySQL 可达 / `wait_timeout` / 端口占用（失败分别退出码 2/3/4）；日志与 PID 落在 `data/.run/`（已 gitignore）；超管默认 `admin` / `Admin@12345`；首启自动执行 `migrations/`（含 001~029）并在 `sys_migration` 记录。

## 四、联调清单（含无 Docker 时）

### A. 有 Docker：接真实 RAGFlow

1. 起编排：`cd internal/deploy/rag && docker compose up -d`；确认 RAGFlow 起在 `http://<host>:9380`
   （`docker compose ps`，或 `curl -sf http://127.0.0.1:9380/`）。
2. 接控制面（二选一）：后台「RAG 模型」新增一条 `kind=engine` 记录（`provider=ragflow`、`baseUrl=http://<host>:9380`、填 API Key）；
   或设 `NEXRAG_ENGINE=ragflow` + `NEXRAG_ENGINE_BASE_URL=http://<host>:9380` + `NEXRAG_ENGINE_API_KEY=<key>`（+ `NEXRAG_ENGINE_TIMEOUT_SEC=60`）。
3. 勾选清单（每步都要过）：
   - [ ] 建库：后台「知识库」新建 -> 引擎侧 dataset 创建成功（记下返回的 dataset id）
   - [ ] 上传：上传文档 -> 引擎侧 document 创建 + 触发解析
   - [ ] 解析进度：轮询到 `done`（run=2）且分块数 > 0
   - [ ] 检索：问答有命中；带 `document_ids` / metadata 过滤时结果被裁剪
   - [ ] 分块：列出分块 -> 停用 / 启用 -> 编辑内容，检索结果随之变化
   - [ ] 删除：删文档、删库 -> 引擎侧对应对象消失
4. 端口对照：RAGFlow `9380`（宿主 `9380:9380`，HTTP API + Web UI）、SeaweedFS S3 `8333`（宿主 `8333:8333`）；
   Infinity `23817` / MySQL `3306` / Valkey `6379` 仅在 compose 内网使用（未对宿主发布，需要时按官方文档自行加 `ports`）。

### B. 无 Docker：用 mock 自助联调

不装 Docker、不接真实引擎时，用「假 RAGFlow」对上游契约做黑盒联调，两条路：

- **进程内 mock 集成测试**（推荐起点）：`go test ./internal/ragengine/ -run TestRAGFlowLifecycleE2E -v`。
  它在单个 `httptest` 假 RAGFlow 上用**同一个 dataset id** 打完整生命周期，并断言每步打到 mock 的路径与关键请求字段
  （含「上游 envelope error -> 包成 upstream 错误」负例）。见 `internal/ragengine/ragflow_e2e_test.go`。
- **把控制面指向任意自建 mock**：把 `NEXRAG_ENGINE_BASE_URL` 指到一个你说了算的假 RAGFlow（自写脚本 / WireMock / 临时
  `httptest` 进程，实现 `<base>/api/v1/datasets` 等路径），并设 `NEXRAG_ENGINE=ragflow`，
  即可在真实控制面里跑「建库 / 上传 / 检索 / 删除」而不依赖 Docker。请求体契约即上面测试断言的字段。

### C. 端口与镜像 tag = 起步值，生产必须锁定

> Infinity 端口 `23817`、SeaweedFS S3 端口 `8333`、RAGFlow 端口 `9380`，以及镜像 tag
> `infiniflow/ragflow:v0.20.0`、`infiniflow/infinity:v0.6.0`、`mysql:8.4`、`valkey/valkey:8`、`chrislusf/seaweedfs:3.80`
> 均为**起步参考值**，生产上线前请按各项目官方文档锁定与所用版本一致的口径（含环境变量名 / 默认值），不要照抄。

## 五、对象存储（文档原始 blob + 分片上传）

默认 `NEXRAG_OBJSTORE_KIND=off`：文档只落库表 + 引擎，不额外存原始 blob（与历史行为一致）。
需要「原始文件可回源下载 / 送 S3 / 大文件断点续传」时开启：

| 变量 | 说明 | 示例 |
| --- | --- | --- |
| `NEXRAG_OBJSTORE_KIND` | `off`（默认）/ `local` / `s3` | `s3` |
| `NEXRAG_OBJSTORE_LOCAL_DIR` | `local` 时的根目录 | `data/objects` |
| `NEXRAG_OBJSTORE_ENDPOINT` | `s3` 端点（path-style，含协议） | `http://127.0.0.1:8333` |
| `NEXRAG_OBJSTORE_REGION` / `NEXRAG_OBJSTORE_BUCKET` | 区域 / 桶 | `us-east-1` / `nexrag` |
| `NEXRAG_OBJSTORE_ACCESS_KEY` / `NEXRAG_OBJSTORE_SECRET_KEY` / `NEXRAG_OBJSTORE_SESSION_TOKEN` | 凭证（只走环境变量，不入库） | `...` |
| `NEXRAG_OBJSTORE_PREFIX` | key 前缀 | `rag/doc/` |
| `NEXRAG_OBJSTORE_ALLOW_PRIVATE` | 允许私网 / 回环端点（自建本机对象存储） | `true` |

S3 走**内置 AWS SigV4 签名**（path-style，不引入 SDK 依赖）；私网 / 回环地址默认被拒（SSRF 防护）。

文档相关接口：

- `POST /api/v1/ragdocs/upload-init` → 初始化分片上传
- `PATCH|HEAD|DELETE /api/v1/ragdocs/upload/:uploadId` → 断点续传（`Upload-Offset` / `Upload-Length`）
- `GET /api/v1/ragdocs/:id/download` → 预签名地址（或本地回源地址）
- `GET /api/v1/ragdocs/:id/blob` → 本地实现时直接回源字节

端到端契约：`pwsh -File internal/deploy/rag/tools/contract-objstore.ps1`（已纳入一键冒烟）。

真实 S3 端点端到端契约（用 mockmodel 的 path-style S3 假端点，自带第二个服务实例 + `NEXRAG_OBJSTORE_KIND=s3`，覆盖预签名下载与删除贯通）：
`pwsh -File internal/deploy/rag/tools/contract-objstore-s3.ps1 -ServerExe <nexadmin-server.exe> -MockUrl http://127.0.0.1:19090`（已纳入一键冒烟 4p 组）。

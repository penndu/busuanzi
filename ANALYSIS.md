# busuanzi 深度分析与 Docker 化改造报告

日期：2026-12-17

目标环境：`bsz.dusays.com`

原则：保留现有 API、前端接入方式、累计计数和 Redis key 布局；不在分析阶段切换线上流量。

## 1. 结论摘要

当前服务没有 CPU、内存或 Redis 吞吐瓶颈，不需要引入缓存层、消息队列、Redis 集群或数据库分片。真正需要优先处理的是：

1. 每次计数请求串行执行 4～6 次 Redis 命令，且错误全部被忽略。
2. `PUT /api` 在后台 goroutine 中使用可能已回收的 `gin.Context`，存在数据竞争、请求取消后写失败和退出丢计数风险。
3. 启动日志输出完整配置，会泄露 Redis 密码和身份签名密钥。
4. JSONP `callback` 原样拼接进 JavaScript，存在脚本注入风险。
5. 身份令牌使用自制 `SHA1(identity || secret)` 拼接签名，不是 JWT，也没有常量时间比较。
6. 公网 Redis 端口、无边界 key 增长、缺少 HTTP 超时和依赖漏洞是部署层面的主要风险。
7. 当前 Redis 数据模型只有累计 PV/UV，且 host/path 被不可逆哈希。要做站点列表、热门页面和历史趋势，必须新增元数据注册与时间序列，不能直接从旧哈希反推出原始信息。

本轮已完成兼容代码修复、依赖升级、单元测试、通用 Docker Compose、bsz.dusays.com 专用 Compose 和 OpenResty 示例。线上 Supervisor、OpenResty 和 Redis 数据尚未被切换或修改。

## 2. 线上基线与兼容性约束

通过 SSH 只读检查确认：

- Ubuntu 26.04，x86_64，2 核 CPU，3.8 GiB 内存。
- 不蒜子由 Supervisor 运行独立二进制，监听 `*:18080`。
- OpenResty 由 1Panel 管理，使用 host 网络；Redis 也由 1Panel 管理。
- Redis 持久化目录为 `/opt/1panel/apps/redis/redis/data`，当前启用 RDB 快照，未启用 AOF。
- Redis 总数据约 466,653 个 key、111.57 MiB 内存，无慢查询；`maxmemory=0`，策略为 `noeviction`。
- 日志采样窗口约为 02:30～16:43，共约 1.1 万条请求，其中 `POST /api` 约 5,795 次、`OPTIONS /api` 约 3,801 次；瞬时峰值约 44 QPS，平均请求量很低。
- Redis 命令平均执行时间约 5～22 微秒，没有证据支持“Redis 算力不足”的判断。

线上历史数据使用以下旧版兼容参数，必须保留：

| 配置 | 线上值 | 原因 |
|---|---|---|
| `REDIS_PREFIX` | `bsz_transfer` | 更换会读到另一套 key |
| `BSZ_ENCRYPT` | `MD532` | 更换会改变 host/path 哈希 |
| `BSZ_PATHSTYLE` | `false` | 旧 page key 使用 `host + "&" + path` |
| `BSZ_EXPIRE` | `0` | 当前累计数据不自动过期 |
| `WEB_CORS` | `*` | 用户确认允许所有网站接入 |
| `/jsonp` | 保留 | 用户确认兼容现有接入 |

仓库中的线上首页是定制版，而上游仓库默认首页不同。已将当前线上 `dist/index.html` 原样备份并纳入 Docker 构建上下文，避免部署后页面回退。静态文件备份位于项目主目录的 `online-dist-backup/`。

## 3. 性能分析与已落地优化

### 3.1 Redis 请求链路

原实现：

- `Count`：`INCR`、`ZINCRBY`、两次 `PFADD`、两次 `PFCOUNT`，共 6 次串行往返。
- `Put`：4 次串行往返。
- `Get`：4 次串行往返。
- 所有错误均被忽略，Redis 故障时可能返回看似正常的零值或部分值。

已修改 `core/count.go`：

- 三类操作分别合并为一个 go-redis pipeline：6→1、4→1、4→1 次网络往返。
- 保持相同 Redis 命令、相同 key、相同 PV/UV 语义，不使用事务包装，避免额外 `MULTI/EXEC` 开销。
- 显式处理错误；`GET` 对不存在的 key 仍返回 0，其他 Redis 故障返回 503，不再静默返回错误数据。

注意：pipeline 减少的是网络往返，不会减少 Redis 命令总数。按当前同机微秒级延迟，它主要提升代码质量和突发情况下的连接占用效率，不应期待页面响应出现数量级变化。

### 3.2 goroutine 与请求生命周期

原实现即使 `BSZ_EXPIRE=0`，每次请求也会启动一个立即退出的 `setExpire` goroutine。现已改为仅在启用过期功能时调度。

`PUT /api` 原先异步执行 `go core.Put(c, ...)` 后立即返回 204。`c` 是请求绑定且会被复用的对象，后台使用它不安全。现改为同步执行单条 pipeline，成功后返回 204；当前同机 Redis 延迟下，这比“快速响应但可能丢计数”更可靠。

### 3.3 HTTP 服务

已加入：

- `ReadHeaderTimeout=5s`、`ReadTimeout=10s`、`WriteTimeout=15s`、`IdleTimeout=60s`。
- `MaxHeaderBytes=16 KiB`。
- SIGINT/SIGTERM 优雅退出，最多等待 10 秒。
- `/readyz` Redis 就绪检查；健康检查不写入访问日志。
- Redis 连接、读取、写入和连接池等待超时。

线上专用 Compose 将连接池从原来的最小空闲 25 调整为 2、最大空闲 10、最大活动连接 50。当前平均负载下无需维持 25 条空闲连接，50 条上限仍可覆盖观察到的突发请求。

### 3.4 数据语义与剩余边界

- HyperLogLog 的 UV 是近似基数统计，不等同于精确人数；IP 或 UA 变化也会影响访客身份。
- 每页一个 HLL key 是支持任意页面 UV 的直接代价。当前内存充足，但 key 会随不同 host/path 持续增加，应通过长度限制、异常基数告警和明确的数据保留策略控制，而不是无提示淘汰。
- 旧 `InitExpire` 使用递归恢复、独立 ticker 和 100 长度队列；生产当前 `BSZ_EXPIRE=0` 不受影响。若未来启用自动过期，建议先重构为带关闭上下文的生命周期管理，并优先在计数 pipeline 中使用带条件的过期命令，避免队列积压。
- `NoRoute` 当前对所有未知路径返回首页 200，这属于兼容保留行为；后续可改成 404，减少扫描器误判和无效静态缓存，但需先确认没有用户依赖该回退。

### 3.5 不建议当前实施的“优化”

- 不增加进程内计数缓存：会使多实例数据不一致，并在重启时丢失增量。
- 不引入 Kafka/Redis Stream：当前流量远低于单机能力，只会增加运维成本。
- 不使用 Redis 副本分担写入：PV/UV 仍需写主节点，收益有限。
- 不为了减少 CORS 预检而强制切换 JSONP：JSONP 有其自身安全和缓存代价，现有 `Access-Control-Max-Age=86400` 应继续保留。

## 4. 安全加固

### 4.1 已完成的代码修复

| 风险 | 修复 |
|---|---|
| 启动日志泄露密码和密钥 | 仅记录配置文件路径，不输出 `viper.AllSettings()` |
| 弱签名与非常量时间比较 | 改为 HMAC-SHA256 和常量时间比较，限制令牌长度 |
| 默认/过短密钥无提示 | 启动时给出明确警告；Compose 强制要求显式配置 |
| JSONP callback 脚本注入 | 仅允许 JS 标识符及点分隔标识符，最大 128 字符 |
| 恶意/异常 Referer 导致 key 膨胀 | 仅接受绝对 HTTP(S) URL；URL 最大 8192、path 最大 4096 字节 |
| CORS 反射未授权 Origin | 白名单模式只返回匹配 Origin；通配模式统一返回 `*` |
| PUT 预检方法缺失 | `Access-Control-Allow-Methods` 增加 PUT |
| 动态统计被共享缓存 | 动态响应默认 `Cache-Control: no-store`；静态资源单独缓存 |
| MIME 嗅探 | 全局增加 `X-Content-Type-Options: nosniff` |
| 代理解析与伪造风险 | 新增 `WEB_TRUSTEDPROXIES`，默认只信任 loopback，不再依赖 Gin 默认宽松代理配置 |
| 畸形 Referer 日志崩溃 | 日志格式器检查 URL 解析错误和空 Host |
| Redis 故障静默成功 | 记录服务端错误并返回 503 |
| 慢连接与退出丢失 | HTTP 超时、最大 Header、优雅退出、Redis 超时 |

身份签名算法升级后，旧签名会失效一次，服务端会下发新令牌。身份主体仍由原来的 IP+User-Agent MD5 生成，因此在 IP 和 UA 不变时，历史 UV 身份不变，不需要清空 UV 数据。

### 4.2 依赖与构建链

已升级：

- `github.com/redis/go-redis/v9`：9.6.1 → 9.6.3。
- `golang.org/x/net`：0.38.0 → 0.64.0，并同步更新相关 `x/crypto`、`x/sys`、`x/text`。
- Go 构建版本固定为 1.26.12。
- 前端构建依赖升级至兼容版本，TypeScript 固定 5.9.x；所有 npm 包只作为构建依赖。

最终验证：

- Go 1.26.12：`govulncheck ./...` → `No vulnerabilities found`。
- npm：`pnpm audit` → `No known vulnerabilities found`。
- 前端 Webpack 构建成功。

### 4.3 上线时仍需处理的部署风险

1. **Redis 当前映射到 `0.0.0.0:6379`。** 新 bsz 容器通过 `1panel-network` 访问 Redis，不需要该公网映射。先确认其他应用是否依赖 `127.0.0.1:6379`，再在 1Panel 中移除端口映射，或至少改为仅绑定 `127.0.0.1` 并检查防火墙。不要直接对正在使用的 Redis 执行破坏性变更。
2. **Redis 密码出现在容器启动参数中。** 应避免把密码写入日志、仓库或 Compose 示例；生产 `.env.dusays` 权限设为 600。后续可改为权限受控的 Redis 配置文件或 secret，并安排密码轮换。
3. **开放接入不等于数据可信。** CORS 不是鉴权，Referer 和身份令牌都不能阻止脚本伪造 PV。用户要求允许所有网站，因此只能叠加 CDN/WAF/IP 限速、异常 host/path 基数监控和必要的站点封禁，无法在不改变接入协议的情况下彻底防伪。
4. **不要启用 `allkeys-lru` 等淘汰策略。** 这会静默删除累计计数。应监控 Redis 内存和 key 增速，在 60%/75%/85% 阈值告警，并提前扩容或制定数据保留策略。
5. **备份策略。** 当前只有 RDB。可在备份后评估启用 AOF `everysec`，并定期把 RDB/AOF 复制到另一台主机；容器内 `/data` 不是异地备份。
6. **隐私。** MD5(IP+UA) 只是哈希，不是不可逆匿名化的保证，理论上可字典枚举。若未来需要更强隐私，应使用带独立密钥的 HMAC 身份，并设计双读/迁移期，不能直接替换现有 UV 身份。

## 5. 后续功能扩展空间

### 5.1 第一阶段：数据可观测与元数据注册

建议先做这一层，再做页面：

- 写入时新增 host/path 元数据注册表，原累计 key 不变。
- 元数据可仅存于独立前缀，并对原始 host/path 做访问控制；如需降低泄露风险，可使用 AES-GCM 加密存储。
- 新增加日级 PV/UV 时间序列，日数据保留 400 天；如需小时趋势，小时数据只保留 30～35 天。
- 新增请求数、Redis 错误数、pipeline 延迟、连接池使用率、key 数和内存指标。

旧数据中的 host/path 已做 MD5，无法批量还原。站点列表和页面标题只能来自新注册数据或人工导入已知映射，不能承诺补全所有历史名称。

### 5.2 公开展示页

适合提供：

- 站点总 PV/UV、页面总 PV/UV卡片。
- 近 7/30/90 天趋势图、热门页面、接入代码生成器、服务状态。
- 按站点公开只读 API 和 JSON/CSV 导出。

现有 `page_pv` ZSET 可直接支持“累计热门页面”排序；历史趋势必须等时间序列写入后才有数据，不能用累计值伪造每日趋势。

### 5.3 后端管理页

建议先做单管理员版本：

- 站点和页面检索、数据导出、异常访问观察、Redis/服务健康状态。
- 元数据修正、站点封禁、限流配置、备份状态查看。
- 数据清理属于高风险操作，应单独确认并记录审计日志。

管理登录不要使用公开统计接口的身份令牌。应使用独立管理员密码（Argon2id 哈希）或 OIDC，配合 Secure/HttpOnly/SameSite Session、CSRF 防护和登录限速。Redis 查询使用带游标和数量上限的 `SCAN`，禁止在管理接口中直接执行 `KEYS *`。

### 5.4 推荐架构顺序

1. 保持 Go 单二进制 + Redis，新增只读查询层和元数据/时间序列。
2. 使用 Go Template 或轻量前端 + ECharts，无需为当前规模拆微服务。
3. 当复杂权限、团队协作或大规模报表出现时，再评估独立管理服务和 PostgreSQL，而不是现在就引入。

## 6. Docker 化方案

### 6.1 镜像改造

`Dockerfile` 已改为：

- Go、Node、Alpine 三阶段构建，前端使用锁文件安装。
- Go 1.26.12，CGO 禁用，裁剪调试信息。
- 运行时使用 UID/GID 10001 非 root 用户。
- Compose 设置只读根文件系统、移除全部 capabilities、`no-new-privileges`。
- 仅 `/app/dist` 使用小型 tmpfs；入口脚本每次从不可变模板生成 JS，`API_SERVER` 修改后可重复生效。
- 通用 Compose 自带 Redis 8、AOF everysec、命名卷、健康检查和日志轮转。
- 默认只绑定 `127.0.0.1`，不直接把应用暴露到公网。

通用部署：

```bash
cp .env.example .env
# 修改 .env 中两个 CHANGE_ME，并设置实际 API_SERVER
docker compose config --quiet
docker compose up -d --build
curl http://127.0.0.1:8080/readyz
```

### 6.2 bsz.dusays.com 专用拓扑

采用“应用 Docker 化、复用现有 Redis”的方式：

```text
浏览器/CDN
    ↓ HTTPS
1Panel OpenResty（host 网络）
    ↓ http://127.0.0.1:18080
busuanzi Docker 容器（127.0.0.1:18080 → 8080）
    ↓ Docker 网络 1panel-network
现有 1Panel Redis（数据、DB、密码均不变）
```

优点：无需迁移 46.7 万个 key，停机只发生在旧二进制停止到新容器就绪之间；回滚时直接重启旧 Supervisor 服务即可。

专用文件：

- `docker-compose.dusays.yaml`：生产 Compose。
- `.env.dusays.example`：生产环境变量模板，旧数据参数已固定。
- `deploy/openresty-bsz.conf`：反代示例，移除了重复 Cache-Control 的建议配置。

### 6.3 短暂停机迁移步骤

以下仅是执行方案，本轮未执行切换：

1. 把仓库放到服务器新目录，例如 `/opt/1panel/www/sites/bsz.dusays.com/docker`，不要覆盖旧 `index/`。
2. `cp .env.dusays.example .env.dusays`，复用现有 Redis 密码，生成新的高强度 `BSZ_SECRET`，执行 `chmod 600 .env.dusays`。
3. 校验并构建：

   ```bash
   docker compose --env-file .env.dusays -f docker-compose.dusays.yaml config --quiet
   docker compose --env-file .env.dusays -f docker-compose.dusays.yaml build
   ```

4. 记录旧服务只读计数，停止写入：

   ```bash
   curl -H 'x-bsz-referer: https://bsz.dusays.com/' http://127.0.0.1:18080/api
   supervisorctl stop busuanzi:busuanzi_00
   ```

5. 备份旧程序、配置、静态文件和 Redis。Redis 先执行 `BGSAVE`，等待 `rdb_bgsave_in_progress:0` 后，再复制 `/opt/1panel/apps/redis/redis/data/dump.rdb` 到异地备份目录。
6. 启动新容器并检查：

   ```bash
   docker compose --env-file .env.dusays -f docker-compose.dusays.yaml up -d
   curl http://127.0.0.1:18080/readyz
   curl -H 'x-bsz-referer: https://bsz.dusays.com/' http://127.0.0.1:18080/api
   curl https://bsz.dusays.com/readyz
   ```

   对比第 4 步与第 6 步的只读计数，除迁移窗口内真实新访问外，历史值应一致。检查 `/js` 中的 API 地址为 `https://bsz.dusays.com/api`，并验证一个使用 POST 和一个使用 JSONP 的真实站点。
7. OpenResty 仍将请求转发到 `127.0.0.1:18080`，无需改 DNS。应用配置稳定后，可按示例去掉重复的 `add_header Cache-Control no-cache`，先 `openresty -t` 再 reload。
8. 观察 24～48 小时后再考虑移除 Redis 的公网端口映射；不要一开始同时改变 Redis 网络、密码和数据位置，以免扩大故障面。

### 6.4 回滚

```bash
docker compose --env-file .env.dusays -f docker-compose.dusays.yaml down
supervisorctl start busuanzi:busuanzi_00
curl http://127.0.0.1:18080/readyz  # 旧版没有该路由，改用 /ping
curl http://127.0.0.1:18080/ping
```

旧 `index/` 不覆盖、Redis 不迁移，因此回滚不需要恢复数据库。只有确认旧数据损坏时才使用 RDB 备份，且必须先停止 Redis 写入并制定恢复步骤。

## 7. 验证清单

已完成：

- `go test ./...`。
- `go test -race ./app/... ./core/... ./library/...`。
- `go vet ./...`。
- 新旧 Redis key 布局单元测试，覆盖 `bsz_transfer + MD532 + PathStyle=false`。
- JSONP callback、Referer 边界、CORS PUT 预检、HMAC 防篡改测试。
- 前端 Webpack 构建。
- Go 与 npm 漏洞扫描。
- 通用及专用 Compose 通过线上 Docker Compose v2.29.2 的 `config --quiet`。
- 在目标主机成功构建 `busuanzi:dusays-candidate` 镜像。
- 使用独立临时 Redis 和容器通过 POST、PUT、GET、JSONP、CORS、静态首页、非 root 和日志脱敏冒烟测试；临时环境已自动清理。
- 候选容器通过 `1panel-network` 只读连接现有 Redis，与旧二进制对比同一历史计数，四项数值完全一致；未切换线上流量。

后续上线验收：

- 首页、POST、PUT、GET、JSONP、PJAX 和自定义 `data-api` 均正常。
- 历史 PV/UV 不归零，新访问能递增。
- Redis 故障返回 503，不再返回伪造的零计数。
- 日志不包含 Redis 密码、签名密钥和完整 Authorization。
- 容器以非 root 运行，公网不能直接访问 18080；Redis 不再对公网开放。

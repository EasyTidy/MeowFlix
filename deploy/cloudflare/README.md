# Trakt OAuth 回调 Worker（Cloudflare）

MeowFlix 使用固定的 Trakt OAuth 回调地址：

```
https://auth.meowflix.easytidy.net/oauth/trakt/callback
```

这个地址由 Cloudflare Worker（`trakt-oauth-worker.js`）处理。Worker 不持有任何密钥、不需要 KV/D1、不记录也不存储 `code`，只做一件事：

1. 读取查询参数 `code` 与 `state`；
2. 把 `state` 按 base64url（无 padding）解码为 JSON `{"n": nonce, "h": host, "p": port}`；
3. 校验 `h` 只能是 `127.0.0.1` / `localhost` / `::1`，`p` 必须是 1–65535 的整数，`n` 非空；`p` 缺失时直接拒绝（不隐式回退默认端口）；
4. 校验通过后 `302` 跳转到 `http://<h>:<p>/oauth/trakt/callback?code=...&state=...`；任何非法输入返回 `400` HTML 错误页（输入会做 HTML 转义），不产生 `Location`，避免 open redirect。

## 部署方式

### 方式一：Wrangler

`deploy/cloudflare/` 下已包含 `wrangler` 可直接使用的单文件 Worker。在该目录新建 `wrangler.toml`（或使用 Dashboard 绑定的路由/自定义域）示例：

```toml
name = "meowflix-trakt-oauth"
main = "trakt-oauth-worker.js"
compatibility_date = "2026-12-19"
workers_dev = false

routes = [
  { pattern = "auth.meowflix.easytidy.net", custom_domain = true },
]
```

然后执行：

```bash
wrangler deploy
```

> 使用 `custom_domain = true` 时 `pattern` 必须是纯主机名（Custom Domain 不接受带路径的 pattern）；Worker 绑定整个 `auth.meowflix.easytidy.net` 域名，对 `/oauth/trakt/callback` 以外的路径同样返回 400 错误页，因此绑定整域名是安全的。Cloudflare 会自动为 `auth.meowflix.easytidy.net` 创建并绑定自定义域及证书，无需手工配置 DNS 记录。如果你的 Cloudflare 账号通过 Dashboard 管理域名，也可以直接在 Workers & Pages → 对应 Worker → Settings → Domains & Routes 中添加自定义域 `auth.meowflix.easytidy.net`。

### 方式二：Dashboard 粘贴

1. Cloudflare Dashboard → Workers & Pages → Create → Create Worker；
2. 把 `trakt-oauth-worker.js` 的内容粘贴为 Worker 代码并 Deploy；
3. Settings → Domains & Routes → Add → Custom Domain，填写 `auth.meowflix.easytidy.net`。

不需要配置任何环境变量、KV、D1、R2 或 Secret。

## 与 Trakt 应用的对应关系

- Trakt Production 应用（MeowFlix 内置应用）的 **Redirect URI** 必须填写：
  `https://auth.meowflix.easytidy.net/oauth/trakt/callback`
- 用户使用自定义 Client ID 时，也要在自己的 Trakt 应用 Redirect URIs 里登记同一个地址（设置页会显示可复制的 Redirect URI）。
- 该域名只需处理 `/oauth/trakt/callback`；`meowflix.easytidy.net` 主域名可另作官网等用途，互不影响。

## 本地测试

在仓库根目录运行（Node 18+）：

```bash
node --test deploy/cloudflare/worker.test.mjs
node --check deploy/cloudflare/trakt-oauth-worker.js
```

`worker.test.mjs` 覆盖：合法 state 跳回 IPv4/IPv6 回环地址、拒绝非回环 host、拒绝非法 state/端口/code、拒绝缺失端口，以及错误页的 HTML 转义。


---

# TMDB 代理 Worker（Cloudflare）

`tmdb-proxy-worker.js` 是一个无状态、轻量的 TMDB API 代理：

- Cloudflare 端保存 TMDB **v4 Read Access Token**（Worker Secret `TMDB_V4_TOKEN`）和签名密钥（`PROXY_SIGNING_SECRET`），客户端不持有 TMDB key。
- 客户端第一次调用 `GET /v1/challenge` 拿到短期挑战，解一个 SHA-256 前导零工作量的 PoW，提交 `POST /v1/token` 换取 HMAC 签名的短期 Bearer token（默认 900 秒有效）。
- 之后所有 `GET /3/...` 请求必须携带有效 Bearer token 和 `X-MeowFlix-Client: 1`；Worker 每次请求都校验签名、过期时间、端点/参数白名单，不信任客户端传入的任何路径或任意参数。
- 只允许刮削器使用的只读接口（搜索、详情、季/集、集图、external_ids），禁止 discovery/trending/person/分页等批量接口；未知参数、重复参数、`api_key` 参数直接拒绝。
- 成功响应使用 Cloudflare Cache API 缓存；支持 Cloudflare Rate Limiting binding（`TMDB_AUTH_LIMIT` / `TMDB_API_LIMIT`），未配置时退化为 isolate 内存限流。仍建议在 Cloudflare Dashboard 配置 WAF 限流规则。
- 客户端兜底设置：如果用户填写自己的 `scrape.tmdb.api_key`（和可选 `api_base`），会直接走官方/自己的镜像，不再使用内置代理。

## 部署

```bash
cd deploy/cloudflare
wrangler secret put TMDB_V4_TOKEN -c wrangler.tmdb-proxy.toml
wrangler secret put PROXY_SIGNING_SECRET -c wrangler.tmdb-proxy.toml
wrangler deploy -c wrangler.tmdb-proxy.toml
```

部署后在 GitHub 仓库的 **Variables**（不是 Secrets）新增：

```text
TMDB_PROXY_URL=https://tmdb.domain.com/3
```

发布 workflow 会通过 `-X github.com/EasyTidy/MeowFlix/pkg/tmdbproxy.DefaultURL=...` 把这个地址注入二进制。本地构建可用 `TMDB_PROXY_URL=... scripts/build.sh`。图片仍由 `scrape.tmdb.image_base` 配置（可继续使用现有镜像）。

## 本地测试

```bash
node --test deploy/cloudflare/tmdb-proxy-worker.test.mjs
node --check deploy/cloudflare/tmdb-proxy-worker.js
```

## 安全边界

开放的源码客户端无法保存不可提取的长期密钥，因此这里不把“内置 URL”或静态密钥当作认证：客户端每次只拿短期 token，服务端把客户端视为不可信，强制校验 token 签名与有效期，并叠加 PoW、接口白名单、无分页限制、缓存和限流。若需要更强的身份/配额控制，需要额外的账号体系或硬件/平台证明，这不在当前轻量方案范围内。

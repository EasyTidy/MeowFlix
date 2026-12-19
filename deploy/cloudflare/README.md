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

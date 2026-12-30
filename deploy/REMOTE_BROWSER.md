# 通过账号代理登录 ChatGPT 和 Codex

远程浏览器默认关闭。启用后，完整管理员 JWT 可以在账号管理窗口里操作临时 Chromium，适用于新建 SIWC、重新授权以及绑定或重绑 Codex。每次启动都会创建独立的浏览器目录和显示环境。

- 选择账号代理时，浏览器和服务端换取令牌使用同一个代理。支持带认证的 HTTP、HTTPS、SOCKS5 和 SOCKS5H。目标域名交给代理解析。代理失效时请求失败，不会转为直连。
- 未选择代理时，浏览器使用服务器出口，界面显示直连警告。
- SIWC 保存成功后，默认有 60 秒可以继续绑定相同账号的 Codex。续接会复用临时 Cookie。仍须确认账号和工作区，身份提供方也可能要求再次验证。完成、关闭或超时后会删除临时目录。
- 本机打开链接和手动粘贴回调的入口始终保留。使用这些入口时，网页访问使用本机浏览器的网络设置。远程浏览器关闭或离线时，原有流程仍可用。

## Docker Compose

使用包含本功能的主服务与前端版本。从仓库根目录进入 `deploy/`。若使用当前源码，在该目录执行 `docker build -t sub2api:local ..`，并在 `.env` 中设置 `SUB2API_IMAGE=sub2api:local`。在本地 `.env` 设置下列变量。用 `openssl rand -hex 32` 生成独立的随机密钥，填入留空的一行并妥善保存。不要使用示例字符串、JWT 密钥或代理密码作为共享密钥。

```dotenv
OPENAI_REMOTE_BROWSER_ENABLED=true
OPENAI_REMOTE_BROWSER_ENDPOINT=http://remote-browser:9229
OPENAI_REMOTE_BROWSER_SHARED_SECRET=
```

```sh
docker compose --profile remote-browser up -d --build
docker compose --profile remote-browser ps remote-browser
docker compose --profile remote-browser exec remote-browser /app/remote-browserd -healthcheck
```

默认的 `docker compose up -d` 不启动这个服务。停用时将开关设为 `false`，更新主服务并执行 `docker compose --profile remote-browser stop remote-browser`。该容器只在 Compose 内网提供服务，不要将 9229 暴露到公网。每个会话通常需要数百 MB 内存，默认并发 3、容器内存限制 2 GiB、共享内存 1 GiB。机器负载高时可将 `OPENAI_REMOTE_BROWSER_MAX_SESSIONS` 调至 1 或 2。

Linux 的 PID 限额包括线程。测试环境同时打开 3 个有头浏览器时峰值为 554–555 个任务，因此 Compose 默认设置 `OPENAI_REMOTE_BROWSER_PIDS_LIMIT=768`。如需限制到 256，请同时将 `OPENAI_REMOTE_BROWSER_MAX_SESSIONS` 设为 1。调整并发后需按宿主机 CPU 和登录页实际资源开销复核容器限额。

容器以非 root 用户运行，丢弃全部 Linux capabilities，并保留 Chromium 沙箱。随附的 `remote-browser-seccomp.json` 基于 [Moby seccomp v0.1.0](https://github.com/moby/profiles/tree/seccomp/v0.1.0/seccomp) 的默认配置，调整了 Chromium 创建私有用户、PID 和网络命名空间及其内部 chroot 所需的规则。许可证见 `remote-browser-seccomp.LICENSE`。主机须允许非特权用户命名空间。若安全策略禁止启动 Chromium，使用本机模式或手动登录。

## 本机运行

Linux 需要 Xvfb 和 Chromium 或 Google Chrome。使用专用的非 root 用户运行浏览器服务，从仓库根目录执行以下命令。主服务应使用相同的密钥、开关和地址，重启时保留密钥。

```sh
make build-remote-browser
export OPENAI_REMOTE_BROWSER_SHARED_SECRET="$(openssl rand -hex 32)"
export OPENAI_REMOTE_BROWSER_ENABLED=true
export OPENAI_REMOTE_BROWSER_ENDPOINT=http://127.0.0.1:9229
./backend/bin/remote-browserd -listen 127.0.0.1:9229
```

可用 `OPENAI_REMOTE_BROWSER_CHROMIUM` 和 `OPENAI_REMOTE_BROWSER_XVFB` 指定二进制路径。macOS 或 Windows 本机调试可选 `OPENAI_REMOTE_BROWSER_HEADLESS=true`。Linux 使用有头 Chromium 和 Xvfb。

## 配置与网络边界

主服务读取静态 `openai.remote_browser` 配置，详见 [config.example.yaml](config.example.yaml)。Sidecar 读取环境变量。两端应使用相同的超时和容量设置。以下变量均以 `OPENAI_REMOTE_BROWSER_` 开头。

| 后缀 | 默认值 | 有效范围 |
| --- | --- | --- |
| MAX_SESSIONS | 3 | 1–20，每位管理员同时最多一个 |
| IDLE_TIMEOUT_SECONDS | 180 | 30–600，心跳和画面确认不算用户操作 |
| MAX_SESSION_DURATION_SECONDS | 600 | 60–900，同时受原授权和代理到期时间限制 |
| CHAIN_GRACE_SECONDS | 60 | 15–180，不能延长会话总时长 |
| VIEWPORT_WIDTH / VIEWPORT_HEIGHT | 1280 / 800 | 800–1600 / 600–1000 |
| DIAL_TIMEOUT_SECONDS | 10 | 1–60 |

仅允许可信主服务访问 Sidecar。共享密钥负责鉴权，HTTP 本身不加密。跨主机时应使用受保护的私有网络或有证书验证的 HTTPS/WSS 反代。请确保账号代理能被主服务和 Sidecar 同时访问。在 Docker 中，`127.0.0.1` 分别指向各自的容器。

代理桥只允许访问 Web 端口 80 和 443，拒绝回环、私网和元数据 IP、单段主机名及内部域名。直连时还会在建立连接前检查每个解析出的 IP。使用远程 DNS 时，只有上游代理能看到最终解析结果，请在代理端也禁止访问内网和云元数据地址。

管理后台应通过 HTTPS 或本机回环地址访问。Caddy 的 `reverse_proxy` 可直接转发 WebSocket。其他代理需传递 Upgrade、Connection、Origin 及 Sec-WebSocket-Protocol，并允许长连接。若反向代理重写 Host，只为实际可信的代理 IP 配置 `OPS_WS_TRUST_PROXY=true` 和 `OPS_WS_TRUSTED_PROXIES`。禁止记录含 JWT 的子协议头、Sidecar 请求体、授权回调参数、键盘输入和屏幕帧。

## 本地验证

```sh
make test-remote-browser
make test-remote-browser-login
```

第二个目标需要 Linux、Xvfb 和有头 Chromium。测试使用临时 TLS 证书、模拟 OAuth/OIDC 签发方、内存 Redis 和带认证的四种本地代理。模拟登录端点仅在代理隧道内响应。测试会检查浏览器画面、中文输入、授权同意、回调、PKCE、签名验证、两次令牌交换、Cookie 续接以及临时目录清理，无需真实账号。

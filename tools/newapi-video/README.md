# 宇熙和 Bobby 视频模型导入

适配 QuantumNous/New API `v1.0.0-rc.52`。Root 管理员进入「渠道 → 编辑」后，在已保存的宇熙或 Bobby 影策视频渠道中点击「更新视频模型」。弹窗按当前渠道 ID 读取账号 `/v1/models`，与上游 `/api/pricing` 的视频目录取交集。

## 构建和安装

包内包含视频任务驱动、后台管理接口和渠道页面。管理接口与页面需要一起编入 New API 镜像，单独上传 `plugin.js` 只安装任务驱动。

在干净的官方源码上构建。下面的命令从本目录运行。

```sh
git clone --branch v1.0.0-rc.52 --depth 1 --recurse-submodules https://github.com/QuantumNous/new-api.git /tmp/new-api-video-src
python3 install.py /tmp/new-api-video-src
docker build -t new-api:rc.52-yingce-video /tmp/new-api-video-src
```

将现有 **New API 服务**的镜像切到构建产物，沿用已有的数据库、环境变量和数据挂载。扩展使用原有 `channels`、`abilities` 和 `models` 表。升级到其他官方版本时，需要把管理接口和页面重新集成到该版本构建。回滚前先停用这两个视频渠道，等在途任务完成，再恢复原镜像。

## 首次配置

1. 在后台分别创建两个类型为「任务插件」的专用渠道，选择 `yingce-video`。Base URL 分别填写 `https://yuxibox.xyz` 和 `https://newapi.bobby707.xyz`，各填对应账号的 API Key，选择需要开放的用户分组。
2. 初始渠道模型选 `yingce-video-router`。首次导入后，渠道模型列表会显示管理员选定的对外名称。该路由模型内置 `tier("video", u("sale"))` 表达式，按请求使用的价格档位计费。
3. 点击对应平台的「更新视频模型」，勾选需要开放的行。每个价格档位可直接填本地 USD 基础售价；要批量加价时，填入上游目录单位对应的 USD 成本，再点击「所选按成本加价 30%」。宇熙目录使用 CNY，Bobby 使用 MDL，折算率按运营方的实际采购成本填写。
4. 「保存所选模型」会按上游平台与原始 ID 新增或更新。再次拉取时沿用已有别名和价格。按成本加价始终从本次拉到的上游目录价计算，分组倍率仍由 New API 结算。零价档不开放，未知公式会在弹窗标出。
5. 发布时可修改图标和模型描述。它们写入 New API 的模型资料，在「模型管理」中也可单独编辑。模型广场从同一份渠道售价读取各分辨率的按秒或按条单价。

## 对外调用

`POST /v1/videos` 创建任务，`GET /v1/videos/{id}` 查询，成功后用同一网关凭据读取 `GET /v1/videos/{id}/content`。请求中的 `model` 填所选的本地别名。示例需要使用已发布的别名和支持的分辨率。

```json
{
  "model": "yx-seedance2.5-Y",
  "prompt": "镜头沿海岸线向前移动",
  "seconds": 6,
  "resolution": "720p",
  "ratio": "16:9"
}
```

支持文本和 URL 参考素材（`images`、`videos`、`audios`），支持 `input.media` 与 `parameters` 的常用宇熙写法。参考素材能力和数量限制由具体上游模型决定。按秒模型需要给出时长，多分辨率价格需要给出分辨率或可识别的像素尺寸。一次提交生成一条视频。成功响应中的 `video_url` 是 `https://api.yingce.tv/v1/videos/{id}/content`，下载时使用与查询任务相同的 Bearer 鉴权。

宇熙返回的 `/video/{id}?ticket=…` 已包含下载授权。插件对这类链接使用无渠道密钥的 GET，让网关按现有出站规则跟随对象存储重定向。对象存储的签名限定 GET，因此客户端发起 HEAD 时也用 GET 读取上游响应头，网关不向客户端发送响应体。普通同源 API 下载仍使用渠道鉴权。

对于剪映 v5 和 v26 下载域名下的成片，任务查询成功后还会返回 `url`。影策的 OpenAI Videos 协议优先从该地址直接保存，避免视频经网关再次传输。客户端请求这个临时地址时请勿携带网关密钥或将完整链接写入日志。原有 `video_url` 仍是需要鉴权的网关下载地址。已经缓存旧下载地址的客户端需要重新查询原任务才能拿到新增字段。

## 已缓存的下载地址

部分协议只访问 `GET /v1/videos/{id}/content`，保存失败后也会复用这个地址。可在 New API 的 HTTPS 入口启用 `backend/cmd/newapi-video-delivery`。该服务只处理带 Bearer 的完整 GET。带 Origin、Range 或查询参数的请求、HEAD、其他接口仍走原代理。

1. 服务用原请求的 Bearer 和转发 IP 请求内网 New API 的 `GET /v1/tasks/{id}`。只有返回同一任务、平台为 `yingce-video` 且状态为 `SUCCESS`，才使用只读函数查询地址。历史任务 ID 重复时拒绝返回直链。
2. 剪映 v5、v26 成片返回原 CDN 地址。宇熙由服务端用 ticket 换取签名有效期不超过 900 秒的 HTTPS 存储地址。原 ticket 与渠道密钥不下发。存储路径可能含供应商品牌。服务仅接受已核对的存储域名、MP4 路径及签名字段。
3. 命中时返回 HTTP 307 和 `Cache-Control: private, no-store`。客户端应跟随 HTTPS 跳转，跨域时清空鉴权、Cookie 和自定义头，不记录完整 Location。重新下载仍请求原网关地址以便重新获取签名。未命中、网关鉴权失败、取件失败或服务连接失败时，Caddy 将原请求交回 New API，原鉴权和错误响应继续生效。

### 独立部署与回滚

此服务只用于带 PostgreSQL 的 New API 网关。影策的 Compose 和数据库迁移无需改动。部署前备份 New API 数据库、Redis、Compose 和 Caddyfile。以下构建目录仅放二进制、系统 CA 证书和 Dockerfile，不要包含密钥。

```sh
# 在仓库根目录为 Linux amd64 构建
mkdir -p .local/tmp/video-delivery
(cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o ../.local/tmp/video-delivery/delivery ./cmd/newapi-video-delivery)
cp tools/newapi-video/Dockerfile.delivery .local/tmp/video-delivery/
# 在 Linux 部署机的独立构建目录执行以下命令
cp /etc/ssl/certs/ca-certificates.crt .
chmod 0555 delivery
chmod 0444 ca-certificates.crt
docker build --network none -t newapi-video-delivery:1 -f Dockerfile.delivery .
```

- 在 New API 库内一次性运行 `delivery.sql`。用受保护的标准输入给 psql 提供变量 `delivery_password`，不要将密码放在命令行、命令历史或仓库中。该脚本创建 `yingce_download` 角色与 `yingce_delivery.video_address(text)` 函数，不授予表读取权限。用同一密码和库名写入仅管理员可读的 `delivery.env` 中的 `PGPASSWORD` 和 `PGDATABASE`。
- 将 `delivery.compose.yml` 的服务合入现有 Compose。依赖服务名为 `app` 与 `postgres`，数据库走隔离的 `default` 网络，出站使用 `egress`。只启动 `docker compose up -d --no-deps --pull never video-delivery`，默认只监听宿主机回环地址。用 `docker compose config --quiet` 校验，不打印含凭据的展开配置。
- 在原本整体代理到 `127.0.0.1:3001` 的 HTTPS 站点中，将对应的 `reverse_proxy` 替换为 `import` 指向 `delivery.caddy` 的绝对路径。先校验再平滑重载。直连容器发布端口的流量不经过此配置。服务的 204 仅为内部转交信号，不可作为公开下载响应。
- 先用隔离账号验证本人 307、其他账号 404、无效令牌 401，再验证可下载完整 MP4、登记素材并重新打开。日志只记录跳转来源或转交原因。307 不能作为已经保存的证据。
- 回滚时先恢复原 Caddyfile 并重载，再停用 `video-delivery`。确认没有服务使用该角色后，可按顺序移除专用函数、专用 schema 和角色。无需恢复业务数据。

## 专项验证

在已应用扩展的 New API 源码根目录运行 `go test ./controller -run '^TestVideoImport'`。加 `VIDEO_IMPORT_LIVE=1` 可读取两站实时公开目录。`new-api plugin test <本目录>/plugin.js --fixture <本目录>/fixtures.json` 用原生运行时回放协议与计费样例。这些检查不产生上游生成费用。

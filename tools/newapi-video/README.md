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

## 专项验证

在已应用扩展的 New API 源码根目录运行 `go test ./controller -run '^TestVideoImport'`。加 `VIDEO_IMPORT_LIVE=1` 可读取两站实时公开目录。`new-api plugin test <本目录>/plugin.js --fixture <本目录>/fixtures.json` 用原生运行时回放协议与计费样例。这些检查不产生上游生成费用。

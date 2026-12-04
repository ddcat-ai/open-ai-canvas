# HaryAI

[HaryAI](https://haryai.com/zh) 按官方价打折提供视频、图片和对话模型。本插件把影策的视频生成接到 HaryAI 网关 `https://api.haryai.com`。

## 接入

1. 在 [HaryAI 账户页](https://haryai.com/zh/dashboard) 复制 API Key。
2. 管理员打开「插件管理」，点「上传插件」，选择 `haryai.yingce-plugin`。安装后插件默认就是「已开放」。
3. 打开「渠道与模型」，点「从服务商目录接入」，再点「自定义配置」。Key 分组名称填写 HaryAI，Base URL 填写 `https://api.haryai.com`，模型目录格式保持 OpenAI /models，再填写 API Key，点「保存」。
4. 保存后影策会读取模型目录。在「选择要导入的模型」里点「全选」或勾选要用的模型，再点「确认导入」。以后要更新列表，点「读取模型」。
5. 设置请求协议：勾选视频模型，点「批量修改」，类型选「视频」，调用协议选「HaryAI 视频（Seedance）」，保存。对话模型选类型「文本」和 OpenAI Chat Completions，图片模型选类型「图片」和 OpenAI Images。
6. 为模型配好价格并启用，再启用这个 Key 分组（导入后默认停用）。

## 参考素材

参考图、参考视频和参考音频存在影策服务器本地时，随请求以内嵌数据发送，网关转存后再交给上游，所以影策服务器不需要能被公网访问，也不需要配置 `CANVAS_PUBLIC_BASE_URL`。素材存在对象存储（OSS、S3）时，影策默认发送对象存储的签名地址；要让它们也内嵌发送，把渠道的「参考素材发送方式」设为 Base64（影策 v1.8.2 起有这个设置，自带的火山方舟 Seedance 插件不允许 Base64）。

## 计费

从 HaryAI 余额扣费，价格见 [价格页](https://haryai.com/zh/pricing)。失败的任务不扣费。

完整接口见 [docs/interface.md](docs/interface.md)。

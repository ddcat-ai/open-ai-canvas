# 小米MiMo七模型：逐个导入五个协议包

解压 xiaomi-mimo-all-models.zip，逐个导入其中五个 .yingce-plugin。外层ZIP是交付归档，不能直接上传到插件安装入口。

- xiaomi-mimo-chat.yingce-plugin：mimo-v2.6-flash、mimo-v2.6-pro、mimo-v2.6-pro-ultraspeed；namespace和所选协议ID均为xiaomi-mimo-chat。
- xiaomi-mimo-responses.yingce-plugin：mimo-v2.6-flash、mimo-v2.6-pro、mimo-v2.6-pro-ultraspeed；namespace和所选协议ID均为xiaomi-mimo-responses。
- xiaomi-mimo-anthropic.yingce-plugin：mimo-v2.6-flash、mimo-v2.6-pro、mimo-v2.6-pro-ultraspeed；namespace和所选协议ID均为xiaomi-mimo-anthropic。
- xiaomi-mimo-asr.yingce-plugin：mimo-v2.5-asr；namespace和所选协议ID均为xiaomi-mimo-asr。
- xiaomi-mimo-tts.yingce-plugin：mimo-v2.5-tts、mimo-v2.5-tts-voiceclone、mimo-v2.5-tts-voicedesign；namespace和所选协议ID均为xiaomi-mimo-tts。

每个单包均含完整接口文档、参数Schema和示例。默认 https://api.xiaomimimo.com，Bearer鉴权。TTS仅支持非流同步返回，stream:true明确报错。不要同时安装组合包与单包以免Provider ID重复。组合包位于源码目录combined/xiaomi-mimo.yingce-plugin，仅保留供开发/具备较大持久化清单上限的宿主使用；旧宿主请使用五个单包。没有请求收费模型或安装生产。

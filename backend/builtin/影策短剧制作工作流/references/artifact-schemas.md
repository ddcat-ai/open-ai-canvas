# 画布产物与资产包结构

## 命名

以下代号、版本和文件名供制作台账标记来源与采用决定。文稿保存在 `text` 或 `markdown` 节点，媒体和角色卡另记实际节点 ID。本包中的 Markdown 示例可通过 `skill_read_file` 阅读。

```text
SRC-01 小说原文
EVT-001 事件
BIB-01 故事圣经
SKL-01 故事骨架
EP-01 分集
SC-01 场次
CH-01 角色
VO-CH-01 角色声音
LOC-01 环境
PROP-01 武器或道具
SH-001 镜头
```

## 小说原文节点

记录 `sourceId`、原文内容、来源、是否用户提供、改编范围、版本和状态。Agent 自己生成的故事只能标记为 `SOURCE_DRAFT`，用户确认后才能标记为 `SOURCE_APPROVED`。

## 故事圣经

```json
{
  "bibleId": "BIB-01",
  "version": 1,
  "characters": [],
  "world": {},
  "relationships": [],
  "tone": {},
  "taboos": [],
  "continuityRules": [],
  "visualRules": [],
  "openQuestions": [],
  "status": "DRAFT"
}
```

## 角色资产背板

使用 `FRAME-CHAR-<id>`，至少包含：

```text
CH-01-character-card（角色卡节点，核心角色必需）
CH-01-character-bible.md
CH-01-turnaround.png
CH-01-portrait.png
VO-CH-01-voice-profile.md
VO-CH-01-reference.wav（用户需要且平台支持时）
```

可选：表情表、姿态表、服装变体、伤势变体。

角色卡由 `canvas_create_character` 创建。台账可以记录 `CH-01@角色卡v1` 及其对应的真实角色卡节点、资产和版本。镜头绑定和生成参考均使用真实节点 ID。

## 环境资产背板

使用 `FRAME-LOC-<id>`，至少包含：

```text
LOC-01-environment-bible.md
LOC-01-master.png
LOC-01-lighting-variants.png
LOC-01-continuity.md
```

## 武器/道具资产背板

使用 `FRAME-PROP-<id>`，至少包含：

```text
PROP-01-spec.md
PROP-01-front-side-detail.png
PROP-01-use-state.png（需要时）
```

## 分镜行

下面是 `canvas_create_storyboard.rows` 中的一行，可直接作为镜头数据。创建还需提供本轮画布快照 `snapshotHash`、新 `nodeId` 和 `title`。每行需要正数 `durationSeconds`，以及 `plotDescription`、`imageGenerationPrompt`、`videoMotionPrompt` 中至少一段非空文本。

```json
{
  "durationSeconds": 4,
  "plotDescription": "送信人走到古巷门前，收住脚步。",
  "shotSize": "中景",
  "camera": "平视，固定机位",
  "lightingAndAtmosphere": "雨夜，门灯照亮湿石板。",
  "performanceBlocking": "送信人右手握信，停在门的左侧。",
  "audioEffects": "檐下雨声，脚步声停住。",
  "imageGenerationPrompt": "送信人立在门左侧，右手握信，暖光映在湿石板上。",
  "videoMotionPrompt": "送信人走近门口停步，固定机位，雨滴在前景落下。",
  "continuityOut": "送信人停在门左侧，信仍在右手。"
}
```

创建时由服务端分配行 ID 和镜头序号。回读 `canvas_read_storyboard`，用 `storyboard.rows[].shotNumber` 定位目标镜，取该行稳定的 `rowId`。使用 `canvas_edit_storyboard` 修改该行时，在 `snapshotHash` 填入回读的 `nodeSnapshotHash`。

为已有行关联资产用 `action=bind_assets`，关联关键帧或视频节点用 `action=bind_outputs`。两者都传分镜 `nodeId`、该行 `rowId`、真实 `linkedNodeIds`，并将 `snapshotHash` 设为最新回读的 `canvasSnapshotHash`。每行可关联一个图片输出和一个视频输出。绑定后回读核对，分镜草稿或空白输出节点只表示待制作。

## 接戏更新

每镜默认独立。需要当前镜承接直接前镜时，对当前 `rowId` 运行 `canvas_edit_storyboard`，选择 `action=update`。下面是该调用的 `patch`。

```json
{
  "continueFromPrevious": true
}
```

服务端记录直接前镜的真实身份。回读当前行，只读字段 `continuityFromRowId` 应等于直接前镜的 `rowId`。需要独立构图时把 `continueFromPrevious` 设为 `false`。首镜只能独立构图。

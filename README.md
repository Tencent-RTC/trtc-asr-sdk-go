# TRTC-ASR Go SDK

> [English](./README.en.md) | 中文
基于 TRTC 鉴权体系的语音识别（ASR）Go SDK，支持实时语音识别（WebSocket）、一句话识别（HTTP）和录音文件识别（异步 HTTP）三种模式。

本 SDK 面向**新版 v3 协议**：只需 `SDKAppID` + `SecretKey`（无需腾讯云 AppID），`auth`/`params` 分块、全 snake_case、扁平响应 + 数字错误码。v3 客户端位于 `asr/v3` 包。

> 旧版 v2 / v1 协议客户端（`asr` 包）继续维护、存量可用，文档见 [docs/v2_protocol.md](./docs/v2_protocol.md)。

> 其他语言 SDK：[Python](https://github.com/Tencent-RTC/trtc-asr-sdk-python) | [Node.js](https://github.com/Tencent-RTC/trtc-asr-sdk-nodejs) | [Java](https://github.com/Tencent-RTC/trtc-asr-sdk-java) | [Rust](https://github.com/Tencent-RTC/trtc-asr-sdk-rust) | [C++](https://github.com/Tencent-RTC/trtc-asr-sdk-cpp)

## 前提条件

使用本 SDK 前，您需要准备两个凭证：`SDKAppID`、`SecretKey`（v3 协议以 SDKAppID 为唯一客户维度，**不再需要腾讯云 AppID**）。国内站与国际站的账号体系不同，请按您的站点参照官方快速接入指南完成注册、创建应用与服务开通：

- **国内站**：[快速接入指南](https://xai.cloud-rtc.com/#gettingStarted) — 注册腾讯云账号并完成实名认证 → 在 [TRTC 控制台](https://console.cloud.tencent.com/trtc/app)创建应用 → 开通「AI 智能识别」（体验版可免费试用）
- **国际站**：[Quick Start](https://xai-intl.cloud-rtc.com/#gettingStarted) — 在 [trtc.io](https://www.trtc.io) 注册（自动开通 Tencentcloud 账号，无需实名认证）→ 在 [console.trtc.io](https://console.trtc.io) 创建应用 → 开通「AI Speech Recognition」（仅 RTC Engine Lite 及以上包月套餐，Free Trial 不支持）

## 协议说明（v3）

### 接口路径

| 模式 | 路径 |
|------|------|
| 实时识别（WebSocket） | `wss://{host}/asr/v3?voice_id=<voice_id>` |
| 一句话识别 | `POST https://{host}/v3/transcribe` |
| 录音文件识别 | `POST https://{host}/v3/create_transcription` |
| 录音文件识别极速版（同步） | `POST https://{host}/v3/flash_transcribe` |
| 任务查询 | `POST https://{host}/v3/describe_transcription` |

`{host}` 国内站为 `asr.cloud-rtc.com`，国际站为 `asr-intl.cloud-rtc.com`（`credential.SetSite(common.SiteIntl)`）。

### 鉴权与参数（auth / params 分块）

v3 把请求拆成两个正交的块，字段全程 snake_case：

- `auth`：身份与签名，由网关鉴权层消费——**在线与离线的字段不同，分别见下**。
- `params`：业务识别参数（引擎、VAD、热词、过滤等），snake_case，字段与 v2 在线 query 同名。

两块共用同一套签名规则：

- 未调用 `credential.SetUserSig()` 时，SDK 用 `SDKAppID + SecretKey` 本地生成，**有效期 86400 秒**，且每条连接 / 每次请求都重新生成——长跑服务无需自己管理过期。
- 调用 `credential.SetUserSig(sig)` 传入固定签名后，SDK **不再生成也不再刷新**：服务端用当前 identifier（在线 `voice_id`、离线 `request_id`）验签，因此签名必须用同一个 identifier 签发；固定签名场景（如浏览器端由业务后端下发签名）需自行处理过期与 identifier 对齐。
- 签名与站点绑定：`credential.SetSite(common.SiteIntl)` 决定 host 和验签集群，国际站的凭证不要用于国内站（反之亦然）。
- `SecretKey` 不会传输到网络，签名只用于服务端验签。

#### 在线（流式）鉴权

一条 WebSocket 连接 = 一条流，`voice_id` 既是流身份、也是签名 identifier（URL 与 `params` 都带它，`auth` 块里不再重复）。

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `sdkappid` | string | 是 | TRTC 应用 ID，取自 credential，SDK 自动填写 |
| `usersig` | string | 是 | TRTC 签名，identifier = 当前 `voice_id`（SDK 按该值签发） |

- **在线没有 `request_id`**：request_id 是离线「一次请求 = 一个事务」的概念（见下），流式协议里不存在。
- `voice_id` 同时出现在 URL `?voice_id=` 与 `params.voice_id`（两者一致或省略），≤128 字符；SDK 默认生成 uuid，可用 `SetVoiceID` 指定；客户端需自行保证 voice_id 唯一（推荐 UUID），重复的 voice_id 当前不会被服务端拒绝，多条连接各自独立识别。
- 一条流一个签名，随连接生成；重连即重签，不需要自己维护有效期。

WebSocket 建连后 **3 秒内**发送首帧 JSON：

```json
{
  "type": "start",
  "auth": {"sdkappid": "1400000001", "usersig": "eJw..."},
  "params": {"engine_model_type": "bigmodel", "language": "zh", "voice_format": 1, "needvad": 1}
}
```

鉴权通过后服务端回 `{"code":0,"message":"success","voice_id":"..."}`，之后上行 binary 音频帧、结束发 `{"type":"end"}`。SDK 的 `Start()` 会**同步等待这个 ack**，鉴权/参数错误直接从 `Start()` 返回。

#### 离线（HTTP）鉴权

每次 HTTP 请求是一个独立事务，`request_id` 既是单次请求 ID、也是签名 identifier（调用方无需自己生成）。

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `sdkappid` | string | 是 | TRTC 应用 ID，取自 credential，SDK 自动填写 |
| `usersig` | string | 是 | TRTC 签名，identifier = 本次请求的 `request_id`（SDK 按该值签发） |
| `request_id` | string | 是 | 单次请求 ID，SDK 每次请求自动生成 uuid；响应原样回显、`callback_url` 回调也会带回，是离线对账与排障的钥匙（SDK 不支持自定义） |

HTTP POST body 为对称的 `{"auth":{...},"params":{...}}`（适用于 `/v3/transcribe`、`/v3/create_transcription`、`/v3/describe_transcription`），响应扁平化（无 `Response` 外壳）：

```json
{"code": 0, "message": "success", "request_id": "req-uuid", "result": "识别文本", "audio_duration": 1234}
```

> **录音文件识别极速版（`/v3/flash_transcribe`）例外**：极速版单次请求可上传最大 100MB 音频，为避免服务端读完大 body 才鉴权并防止签名暴露在 URL 中，极速版将鉴权放在 **HTTP Header**（`X-TRTC-SdkAppId`、`X-TRTC-UserSig`），`request_id` 放在 URL query（`?request_id=...`），body 仅保留 `{"params":{...}}`（**不含 `auth` 块**）。签名算法不变，`X-TRTC-UserSig` 的 identifier 仍是该 `request_id`，详见下方[录音文件识别极速版](#录音文件识别极速版-v3flash_transcribe)。

> **注意**：v3 离线鉴权失败（含极速版）都是 **HTTP 200 + `{"code":4002}`**，判断结果请一律以 body 的 `code` 为准（SDK 已处理，`code != 0` 会返回携带该 code 的 error）。

### 在线交互流程（建联 → 鉴权 → 识别）

```mermaid
sequenceDiagram
    autonumber
    participant C as 客户端（v3 SDK）
    participant S as ASR 服务端

    Note over C,S: ① 建联
    C->>S: WebSocket Upgrade /asr/v3?voice_id=xxx
    S-->>C: 101 Switching Protocols

    Note over C,S: ② 鉴权 + 参数下发（首帧，须在 3s 内）
    C->>S: {"type":"start","auth":{"sdkappid","usersig"},"params":{...}}
    alt 鉴权通过
        S-->>C: ack {"code":0,"message":"success","voice_id":"xxx"}
    else 鉴权/参数失败
        S-->>C: {"code":4002/4001,...} 错误帧，随后正常关闭连接
    end

    Note over C,S: ③ 识别（全双工）
    loop 按实时率推流（16k 每 40ms 1280B，单帧 ≤256KB）
        C->>S: binary 音频帧
    end
    S-->>C: result.slice_type=0（句开始）
    S-->>C: result.slice_type=1（中间结果）×N
    S-->>C: result.slice_type=2（句末稳定结果）
    Note right of S: 多句时 index 递增，重复 0→1→2

    C->>S: {"type":"end"}（音频发完）
    S-->>C: {"final":1}（整流结束）
    C->>S: 关闭连接
```

> SDK 行为对应：`Start()` = ①+②（同步等 ack，失败立即返回 error）；`Write()` = ③上行；下行经 listener 回调（`OnSentenceBegin` / `OnRecognitionResultChange` / `OnSentenceEnd` / `OnRecognitionComplete`）；`Stop()` = 发 `end` 并等 `final:1`。空闲保护：15s 未发音频服务端会以 `4008` 断连。

### 在线首帧参数（params）

`needvad` / `vad_silence_time` / `vad_level` / `input_sample_rate` / `convert_num_mode` / `filter_empty_result` / `noise_threshold` 为可选三态字段：未传走服务端缺省，显式传 `0` 有业务含义（v2 的 query 传参会吞掉显式 0，v3 已修正）。

| 参数 | 类型 | 默认 | 说明 |
|------|------|------|------|
| `voice_id` | string | 取 URL | 流唯一标识（≤128 字符），与 URL 一致或省略 |
| `engine_model_type` | string | **必填** | 引擎模型，无默认值，必填；示例取 `bigmodel`（推荐，配 `language`） |
| `language` | string | 空 | 识别语言（`zh`/`en`/`ja`…），空=自动检测；`bigmodel` 建议显式指定（如 `zh`） |
| `voice_format` | int | `1` | 音频格式：`1`pcm/`4`speex/`6`silk/`8`mp3/`10`opus/`11`ogg/`12`wav/`14`m4a/`16`aac |
| `input_sample_rate` | int | 不传 | 仅 `8000`：声明 8k PCM 输入，配 16k 引擎升采样 |
| `needvad` | int | 引擎相关 | `0` 关 / `1` 开 VAD |
| `vad_silence_time` | int | `800` | 断句静音阈值（ms），`needvad=1` 时范围 240~2000 |
| `vad_level` | int | `1` | VAD 场景档：`0` 高召回 / `1` 远场过滤 |
| `noise_threshold` | float | 不传 | 噪声阈值 `0`~`4`，设置后覆盖 `vad_level` 档 |
| `max_speak_time` | int | `60000` | 强制断句时长（ms），范围 5000~90000 |
| `filter_dirty` | int | `0` | 脏词：`0` 不过滤 / `1` 过滤 / `2` 替换为 * |
| `filter_modal` | int | `0` | 语气词：`0` 不过滤 / `1` 部分 / `2` 严格 |
| `filter_punc` | int | `0` | 句末标点：`0` 不过滤 / `1` 过滤 |
| `filter_empty_result` | int | `1` | 空结果：`0` 下发 / `1` 不下发 |
| `convert_num_mode` | int | `1` | 数字转换：`0` 不转 / `1` 智能 / `3` 数学 |
| `word_info` | int | `0` | 词级时间戳：`0` 关 / `1` 开 / `2` 含标点 / `100` 字幕模式 |
| `word_with_space` | int | `0` | 英文单词间空格输出 |
| `hotword_id` | string | 空 | 热词表 ID（SDKAppID 维度） |
| `hotword_list` | string | 空 | 临时热词：`词\|权重` 逗号分隔，词 ≤30 字符，权重 1~11 或 100 |
| `speaker_diarization` | int | `0` | 说话人分离：`0` 关 / `1` 匿名聚类 / `3` 声纹角色认证 |
| `speaker_number` | int | `0` | 说话人数量提示，`0` 自动检测 |
| `enable_speaker_context` | int | `0` | 说话人分离**断点续传**：`0` 关 / `1` 同步返回恢复状态 / `2` 首响应立即返回（只给 id）；需配合 `speaker_diarization=1/3` |
| `speaker_context_id` | string | 空 | 上次首响应返回的上下文 ID，用于续传同一批说话人的编号 |
| `voiceprint_ids` | []string | 空 | 已注册声纹 ID（仅 `speaker_diarization=3`） |
| `speaker_roles` | []object | 空 | 临时声纹：`[{"audio_url":"...","role_name":"..."}]`（仅模式 3），`role_name` 会回显到结果 |

> `speaker_diarization=1/3` 时服务端会强制开启 VAD 并调整 `word_info`。`enable_speaker_context` 只在开启说话人分离时有效，SDK 会在本地拒绝「只开断点续传、不开分离」的组合。

### 在线响应

下行消息结构与 v2 完全一致（`code` / `message` / `voice_id` / `message_id` / `result` / `final`），首响应在开启断点续传时额外携带 `speaker_continue`：

| 字段 | 类型 | 说明 |
|------|------|------|
| `code` / `message` | Integer / String | 错误码与提示，`0` 表示成功 |
| `voice_id` / `message_id` | String | 音频流 ID / 单条消息 ID |
| `final` | Integer | `1` 表示会话结束包 |
| `speaker_continue` | Object | 仅在开启 `enable_speaker_context` 时的首响应返回，见[说话人分离断点续传](#说话人分离断点续传) |
| `result.slice_type` | Integer | `0` 句子开始，`1` 中间结果，`2` 句末稳定结果 |
| `result.index` | Integer | 句子序号 |
| `result.start_time` / `end_time` | Integer | 当前结果起止时间（ms） |
| `result.voice_text_str` | String | 当前结果文本 |
| `result.word_size` / `word_list` | Integer / Array | 词级（字级）时间戳，需 `word_info != 0` |
| `result.speaker_segments` | Array | 说话人分段，开启说话人分离后返回 |
| `result.language` | String | 识别语言（引擎上报时） |
| `result.finish_silence_ms` | Integer | 触发断句的尾部静音时长（ms） |
| `result.last_token_runtime_ms` | Integer | 末字服务端解码耗时（ms） |

### 一句话识别 /v3/transcribe

```mermaid
sequenceDiagram
    participant C as 客户端（v3 SDK）
    participant S as ASR 服务端

    C->>S: POST /v3/transcribe {"auth":{"sdkappid","usersig","request_id"},"params":{...}}
    Note right of S: 鉴权（usersig 绑定 request_id）→ 同步识别
    alt 成功
        S-->>C: {"code":0,"result":"...","word_list":[...]}
    else 失败
        S-->>C: {"code":4xxx/5xxx,"message":"..."}（鉴权失败 4002 也是 HTTP 200）
    end
```

`params` 字段：

| 参数 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `engine_model_type` | string | 是 | 引擎模型，必填；示例取 `bigmodel`（推荐，配 `language`） |
| `source_type` | int | 是 | `0` URL 上传 / `1` 本地数据（base64） |
| `voice_format` | string | 是 | 音频格式：`wav`、`pcm`、`ogg-opus`、`mp3`、`m4a` |
| `url` | string | 条件 | 音频 URL（`source_type=0` 必填） |
| `data` | string | 条件 | base64 音频数据（`source_type=1` 必填） |
| `data_len` | int | 条件 | 音频数据原始长度（`source_type=1` 必填） |
| `word_info` | int | 否 | 词级时间：`0` 关 / `1` 开 / `2` 含标点 |
| `filter_dirty` | int | 否 | 脏词过滤：`0` / `1` / `2`(替换 *) |
| `filter_modal` | int | 否 | 语气词过滤：`0` / `1` / `2` |
| `filter_punc` | int | 否 | 标点过滤：`0` 不过滤 / `1` 过滤 |
| `convert_num_mode` | int | 否 | 数字转换：`0` 不转 / `1` 智能 / `3` 数学 |
| `hotword_id` | string | 否 | 热词表 ID |
| `hotword_list` | string | 否 | 临时热词列表 |
| `input_sample_rate` | int | 否 | PCM 输入采样率（仅 8000，配 16k 引擎升采样） |
| `needvad` | int | 否 | 三态：不传走默认，`0` 关 / `1` 开 |
| `vad_silence_time` | int | 否 | 三态：不传走默认（800），断句静音阈值（ms） |
| `language` | string | 否 | 指定识别语言，留空自动检测 |
| `speaker_diarization` | int | 否 | 说话人分离：`0` 关 / `1` 聚类 / `3` 声纹角色 |
| `speaker_number` | int | 否 | 说话人数量提示，`0` 自动 |

**限制**：音频时长 ≤ 60s，文件大小 ≤ 3MB。

响应（`v3.TranscribeResponse`）：

| 字段 | 类型 | 说明 |
|------|------|------|
| `code` / `message` / `request_id` | int / string / string | 状态码 / 提示 / 请求 ID |
| `result` | string | 识别结果文本 |
| `audio_duration` | int | 音频时长（ms） |
| `language` / `language_b47` | string | 识别语言 |
| `word_size` / `word_list` | int / array | 词级结果，`word_list[]` 含 `word` / `start_time` / `end_time`（ms） |

### 录音文件识别 /v3/create_transcription

异步任务：创建返回 `transcription_id`（24 小时有效），再用任务查询接口轮询。

```mermaid
sequenceDiagram
    participant C as 客户端（v3 SDK）
    participant S as ASR 服务端

    C->>S: POST /v3/create_transcription {"auth","params"}
    S-->>C: {"code":0,"transcription_id":"tid-..."}

    loop 轮询（SDK WaitForResult 默认 1s 间隔）
        C->>S: POST /v3/describe_transcription {"auth","params":{"transcription_id":"tid-..."}}
        S-->>C: {"status":0/1}（排队 / 处理中）
    end
    S-->>C: {"status":2,"result":"...","result_detail":[...]}（成功）或 {"status":3,"error_msg":"..."}

    Note over S: 若创建时配置了 callback_url，任务完成后服务端会主动 POST 回调（见下表）
```

`params` 字段：

| 参数 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `engine_model_type` | string | 是 | 引擎模型，必填；示例取 `bigmodel`（推荐，配 `language`） |
| `channel_num` | int | 是 | 声道数：`1` 单声道；`2` 双声道（按 `channel_id` 出句，勿与分离同开） |
| `res_text_format` | int | 是 | 结果格式：`0` 基础 / `1` 含词级时间 / `2` 含标点时间 |
| `source_type` | int | 是 | `0` URL 上传 / `1` 本地数据（base64） |
| `url` | string | 条件 | 音频 URL（`source_type=0`，时长 ≤12h，大小 ≤1GB） |
| `data` / `data_len` | string / int | 条件 | base64 音频与原始长度（`source_type=1`，≤5MB） |
| `audio_urls` | array | 否 | 分布式录音：`[{"index":0,"url":"...","label":"..."}]` |
| `callback_url` | string | 否 | 结果回调 URL（任务完成后 POST） |
| `speaker_diarization` | int | 否 | 说话人分离：`0` 关 / `1` 聚类 / `3` 声纹角色 |
| `speaker_number` | int | 否 | 说话人数量提示 |
| `voiceprint_ids` | array | 否 | 已注册声纹 ID（仅模式 3） |
| `speaker_roles` | array | 否 | 临时声纹 `[{"audio_url","role_name"}]`（仅模式 3） |
| `hotword_id` | string | 否 | 热词表 ID |
| `hotword_list` | string | 否 | 临时热词列表 |
| `convert_num_mode` | int | 否 | 数字转换 |
| `filter_dirty` / `filter_punc` / `filter_modal` | int | 否 | 过滤类 |
| `vad_silence_ms` | int | 否 | 静音断句阈值（ms） |
| `vad_level` | int | 否 | VAD 场景档：`0` 高召回 / `1` 远场过滤 |
| `noise_threshold` | float | 否 | 噪声阈值 `0`~`4`（`0` 是合法取值，Go 里用 `*float64` 区分未设置） |
| `language` | string | 否 | 指定识别语言，留空自动检测 |

响应：`{"code":0,"message":"success","request_id":"...","transcription_id":"..."}`。

`callback_url` 回调（`application/x-www-form-urlencoded`，snake_case 字段）：

| 字段 | 说明 |
|------|------|
| `code` / `message` | `0` 成功 / 失败原因 |
| `request_id` | 创建时 `auth.request_id` 原值 |
| `transcription_id` | 任务 ID |
| `text` / `audio_duration` | 成功时：全文 / 时长（秒） |
| `audio_url` | 音频地址（存在且允许回传时） |
| `result_detail` | JSON 字符串，分句结构同任务查询响应 |

### 任务查询 /v3/describe_transcription

`params` 仅一个字段：`transcription_id`（创建任务返回的 ID；与 v1 `RecTaskId` 不通用）。

响应（`v3.TranscriptionStatus`）：

| 字段 | 类型 | 说明 |
|------|------|------|
| `code` / `message` / `request_id` | — | 状态码 / 提示 / 请求 ID |
| `transcription_id` | string | 任务 ID |
| `status` / `status_str` | int / string | `0` 排队 / `1` 处理中 / `2` 成功 / `3` 失败 |
| `progress` | int | 处理进度（0-100） |
| `audio_duration` | float | 音频时长（秒） |
| `result` | string | 完整识别文本 |
| `result_detail` | array | 分句结果（见下） |
| `error_msg` | string | 失败原因 |

`result_detail[]`（`v3.SentenceDetail`）：

| 字段 | 类型 | 说明 |
|------|------|------|
| `final_sentence` / `slice_sentence` / `written_text` | string | 终稿句 / 分片句 / 书面文本 |
| `start_ms` / `end_ms` | int | 句起止时间（ms） |
| `words_num` / `words` | int / array | 词级结果；`words[]` 含 `word` / `start_time` / `end_time` |
| `speech_speed` | float | 语速 |
| `speaker_id` | int | 说话人编号（开启分离后返回） |
| `channel_id` | int | 双声道场景声道编号：1=左、2=右 |
| `speaker_role_name` | string | 角色名（模式 3 命中声纹时返回） |
| `silence_time` | int | 句前静音（ms） |
| `language` / `language_b47` | string | 该句识别语言 |

### 录音文件识别极速版 /v3/flash_transcribe

同步识别：一次 HTTP 请求直接返回全量结果，不创建任务、不轮询、无回调。音频限制为 **100MB、2 小时**，更长音频请使用异步 `FileRecognizer`。使用 `v3.NewFlashRecognizer`：本地数据传原始 `[]byte`（**不要手动 base64**，由 SDK 内部编码并自动填 `source_type=1` / `data` / `data_len`），或传 HTTP(S) `URL`（`source_type=0`），二者必须且只能提供一个。

鉴权走 **HTTP Header**（`X-TRTC-SdkAppId`、`X-TRTC-UserSig`，仅 `request_id` 在 URL query，query 不得携带任何业务参数），请求体为 `application/json; charset=utf-8` 的 `{"params":{...}}`（**不含 `auth` 块**，除 `data` 外参数上限 **256KB**）。

```go
req := &v3.FlashTranscribeRequest{
    EngineModelType: "bigmodel",
    VoiceFormat:     "wav",
    Data:            audio, // 原始字节，SDK 内部 base64 编码
    WordInfo:        1,
    Language:        "zh",
    // 可选：声纹认人模式 3（VoiceprintIDs 与 SpeakerRoles 至少传其一）
    // SpeakerDiarization: v3.SpeakerDiarizationVoiceprint,
    // SpeakerRoles: []v3.SpeakerRole{{RoleName: "teacher", AudioURL: "https://example.com/teacher.wav"}},
}
result, err := v3.NewFlashRecognizer(credential).Recognize(req)
// URL 便捷调用：
// result, err := v3.NewFlashRecognizer(credential).RecognizeURL("https://example.com/audio.wav", "wav", "bigmodel")
```

支持的 `params` 字段：

| 参数 | 类型 | 默认 | 说明 |
|------|------|------|------|
| `engine_model_type` | string | **必填** | 引擎模型（≤64 字节）；推荐 `bigmodel`（配 `language`） |
| `voice_format` | string | **必填** | `wav`/`pcm`/`mp3`/`m4a`/`aac`/`ogg-opus`/`silk`/`amr`/`speex` |
| `source_type` | int | SDK 自动填写 | `0` URL / `1` 本地数据（base64） |
| `url` / `data`+`data_len` | string / []byte | 二选一 | 音频 HTTP(S) 地址或原始字节（≤100MB / ≤2h，SDK 自动 base64） |
| `first_channel_only` | *int | `1`（三态） | `1` 仅首声道 / 显式 `0` 分声道（不能与说话人分离同开） |
| `speaker_diarization` | int | `0` | `0` 关 / `1` 匿名聚类 / `3` 声纹认人 |
| `speaker_number` | int | `0` | 说话人数量提示，`0` 自动检测（非 0 需开启分离 `1` 或 `3`） |
| `voiceprint_ids` | []string | 空 | 已注册声纹 ID 列表（仅模式 `3`，最多 1000 条） |
| `speaker_roles` | []SpeakerRole | 空 | 临时声纹角色 `{"role_name","audio_url"}`（仅模式 `3`，最多 1000 条；模式 `3` 须至少提供 `voiceprint_ids` 或 `speaker_roles` 之一） |
| `hotword_id` / `hotword_list` | string | 空 | 临时热词优先于词表 ID；最多 128 条 |
| `filter_dirty` / `filter_modal` / `filter_punc` | int | `0` | 各支持 `0`/`1`/`2` |
| `convert_num_mode` | *int | `1`（三态） | `1` 智能转换；`nil` 未设置，显式 `0` 关闭 |
| `word_info` | int | `0` | `0` 不返回词 / `1` 词时间戳 / `2` 含标点时间戳 |
| `input_sample_rate` / `sample_format` | int / string | 默认 PCM | 仅 PCM：可显式声明 `8000`；采样格式 `s16le`（默认）/`u8` |
| `language` | string | 空 | 指定识别语言，空表示自动检测 |

响应为 `code`、`message`、`request_id`、`audio_duration`（毫秒）和 `flash_result[]`；每个声道含 `channel_id`（从 0 开始）、`text`、`sentence_list[]`，句子含 `text`/`start_time`/`end_time`、可选 `speaker_id`（`0` 为合法值）、`speaker_role_name`（模式 3 命中时返回）和 `word_list[]`，时间均为毫秒。默认 HTTP 总超时 **775 秒**（170 秒大音频上传余量 + 605 秒服务端预算），可用 `SetHTTPClient` 覆盖。

### 错误码

| code | 说明 | 常见触发 |
|------|------|----------|
| `4000` | 音频发送过多 | 1 秒内最多发送 3 秒音频 |
| `4001` | 参数不合法 | params 校验失败 |
| `4002` | 鉴权失败 | `auth` 缺失 / `usersig` 验签不通过 / 查询他人任务 |
| `4003` | 服务未开通 | 调度拒绝 |
| `4006` | 并发超限 | 账号并发或连接数超限 |
| `4007` | 音频解码失败 | 音频与 `voice_format` 不符 |
| `4008` | 超时 | 在线 15s 未发音频 / 首帧 3s 超时 |
| `4010` | 未知文本消息 | 首帧 JSON 非法 / `type` 非 `start` |
| `5000`/`5001`/`5002` | 服务端内部错误 | 无可用机器 / 调度失败，可重试 |
| `4011` / `4012` | 音频太大 / 为空 | 极速版音频超过 100MB / 没有音频 |
| `5003` | 识别超时 | 极速版同步识别超过服务端时间预算 |

离线接口的 HTTP 状态码与 `code` 组合：参数错误 `400`、鉴权失败 **`200`**、并发超限 `429`、body 过大 `413`、调度失败 `503`——**一律以 body 的 `code` 为准**。

### 说话人分离（实时）

开启 `speaker_diarization` 后，说话人归属通过两个入口返回：

- `result.speaker_segments[]`：**推荐入口**。一个 `result` 可能包含多个说话人，句子级归属天然有歧义，因此协议按说话人切段返回。`len(speaker_segments) == 1` 即为单说话人句。
- `result.word_list[].speaker_id`：字级归属，需同时设置 `word_info != 0`。

`speaker_id` 语义：会话内有效，从 `1` 开始编号，`-1` 表示未知，`0` 为保留值。

`speaker_segments[]` 字段：

| 字段 | 类型 | 说明 |
|------|------|------|
| `speaker_id` | Integer | 说话人编号 |
| `speaker_name` | String | 角色名，仅 `speaker_diarization=3` 命中注册声纹时返回，等于请求侧 `RoleName` |
| `start_time` / `end_time` | Integer | 该分段起止时间（ms） |
| `text` | String | 该分段文本 |
| `word_start` / `word_end` | Integer | 对应 `word_list` 的闭区间下标，即 `word_list[word_start:word_end+1]`；`word_info=0` 时不返回 |
| `stable_flag` | Integer | 该分段是否稳定：`1` 稳定，`0` 非稳定 |

Go 用法示例：

```go
recognizer := v3.NewSpeechRecognizer(credential, "bigmodel", &MyListener{})
recognizer.SetLanguage("zh")                                      // bigmodel 建议显式指定语种
recognizer.SetWordInfo(1)                                         // 需要字级说话人时开启
recognizer.SetSpeakerDiarization(v3.SpeakerDiarizationCluster)     // 1：匿名聚类

// 声纹角色认证（返回角色名）：
// recognizer.SetSpeakerDiarization(v3.SpeakerDiarizationVoiceprint) // 3
// recognizer.SetSpeakerRoles([]v3.SpeakerRole{
//     {RoleName: "teacher", AudioURL: "https://example.com/teacher.wav"},
// })
// recognizer.SetVoiceprintIDs([]string{"vp-1"}) // 已注册声纹
// recognizer.SetSpeakerNumber(2)                // 0 = 自动检测；两种分离模式都生效

// 回调里读取：
func (l *MyListener) OnSentenceEnd(resp *v3.SpeechRecognitionResponse) {
    for _, seg := range resp.Result.SpeakerSegments {
        name := seg.SpeakerName            // speaker_diarization=3 才有
        if name == "" {
            name = fmt.Sprintf("spk%d", seg.SpeakerID)
        }
        log.Printf("[%s] %s", name, seg.Text)
    }
}
```

### 说话人分离断点续传

默认情况下 `speaker_id` 只在单条连接内有效：断线重连或多段录音会从 `1` 重新编号。开启 **断点续传** 后，服务端会把本次会话已固化的说话人身份（声纹锚点）保存下来，并返回一个不透明的 `speaker_context_id`；下次连接带上同一个 ID，同一批人继续使用原来的 `speaker_id`。

调用方式（`speaker_diarization` 必须同时开启）：

```go
// 首次连接：声明要保存/恢复说话人上下文
recognizer.SetSpeakerDiarization(v3.SpeakerDiarizationCluster)
recognizer.SetEnableSpeakerContext(v3.SpeakerContextSync) // 1=同步，2=异步（见下表）
recognizer.Start()
if sc := recognizer.SpeakerContinue(); sc != nil {        // 也可在 OnRecognitionStart 回调里读
    save("speaker_context_id", sc.SpeakerContextID)       // 持久化，供下次重连使用
}

// 断线重连：带上上次保存的 ID（应在 24h 内）
recognizer.SetSpeakerDiarization(v3.SpeakerDiarizationCluster)
recognizer.SetEnableSpeakerContext(v3.SpeakerContextSync)
recognizer.SetSpeakerContextID(load("speaker_context_id"))
recognizer.Start() // 首响应 continue_status=resumed 表示说话人锚点已恢复
```

首响应 `speaker_continue` 字段：

| 字段 | 类型 | 说明 |
|------|------|------|
| `continue_status` | String | `fresh` 新会话（返回新签发的 id）/ `resumed` 已恢复说话人锚点 / `degraded` 有恢复意图但加载或恢复失败（按新会话继续，编号可能重置）/ `disabled` 服务端未保存上下文；异步模式（`2`）不返回该字段 |
| `speaker_context_id` | String | 上下文 ID，下次连接通过 `SetSpeakerContextID` 传回；**以最新一次首响应为准**，被重新签发时请覆盖本地保存值 |

两种模式：

| `enable_speaker_context` | 行为 |
|------|------|
| `1`（同步） | 携带 `speaker_context_id` 时，服务端先加载快照再回首响应，因此能拿到真实 `continue_status`；首次签发立刻返回 `fresh` |
| `2`（异步） | 首响应不等待快照加载，只返回 `speaker_context_id`（无 `continue_status`）；服务端在后台恢复，重连更快。同一续传任务需持续回传同一个 ID（即使快照过期也不会重签） |

约束与语义：

- 需要续传时建连必须同时带 `enable_speaker_context=1/2` 与保存的 `speaker_context_id`；**未带、过期或非法 ID 一律按新会话处理**，不会报错。
- 恢复的是**说话人身份**：新连接的识别时间与说话人时间都从 `0` 开始；ASR 文本上下文、断点期间未发送的音频不恢复；尚未固化的说话人可能在重连后重新编号。
- 正常结束（`Stop()`）与异常断连都会保存快照，快照默认 24h 有效，不会在恢复后删除。
- 同一个 `speaker_context_id` 同时只允许一条活动连接，并发复用不保证一致性。
- v3 的 `Start()` 仅在同步模式且携带 `speaker_context_id` 时等待快照加载，这条路径的首响应上限从 5s 放宽到 15s；首次签发、异步模式以及未开启续传仍是 5s。v2 的 `Start()` 在 WebSocket 建连后即返回，没有这段等待。

> **v2 实时接口同样支持断点续传**：URL query 参数 `enable_speaker_context`（`1` 同步 / `2` 异步）与
> `speaker_context_id`，语义与上文一致；首响应同样携带 `speaker_continue`。Go 侧 API 为
> `SetEnableSpeakerContext` / `SetSpeakerContextID` / `SpeakerContinue()`（见
> `SpeechRecognizer.SpeakerContinue()`）。注意 v2 的 `OnRecognitionStart` 在建连后本地合成
> （早于服务端首响应），因此该值只能事后通过 getter 读取，无法从开始回调里拿。
> 同步续传（模式 `1` 且带了 id）时，服务端在快照加载完成前不读音频，请等 `SpeakerContinue()` 有值再 `Write`。

### VAD 调优（noise_threshold / vad_level）

| 方法 | 取值 | 说明 |
|------|------|------|
| `SetVadLevel(level)` | `0` / `1` | `0` 高召回，`1` 远场过滤（服务端默认） |
| `SetNoiseThreshold(v)` | `0.0` - `4.0` | 噪声抑制微调，值越大抑制越强、召回越低；设置后覆盖 `vad_level` 档位 |
| `SetVadSilenceTime(ms)` | 240 - 2000 | 静音断句阈值 |

两者都是三态语义：**只有显式调用 setter 才会下发**，因此显式传 `0` 与「不配置」可以区分（服务端 `vad_level` 默认是 `1`）。超出范围会在 `Start()` 阶段本地报错，不会浪费一次连接。

## 安装

```bash
go get github.com/Tencent-RTC/trtc-asr-sdk-go@latest
```

**要求**：Go 1.21+

## 快速开始

v3 客户端在 `asr/v3` 包中：

```go
import (
    v3 "github.com/Tencent-RTC/trtc-asr-sdk-go/asr/v3"
    "github.com/Tencent-RTC/trtc-asr-sdk-go/common"
)

// 第一个参数是 SDKAppID（如 1400xxxxxx）；v3 不需要腾讯云 AppID。
credential := v3.NewCredential(sdkAppID, "your-sdk-secret-key")
// credential.SetSite(common.SiteIntl) // 国际站；不调用则走国内站
```

### 实时语音识别

`Start()` 同步等服务端 ack，鉴权/参数错误立即返回：

```go
type MyListener struct{ v3.UnimplementedSpeechRecognitionListener }

func (l *MyListener) OnSentenceEnd(resp *v3.SpeechRecognitionResponse) {
    log.Printf("Sentence end: %s", resp.Result.VoiceTextStr)
}
func (l *MyListener) OnFail(resp *v3.SpeechRecognitionResponse, err error) {
    log.Printf("Failed: %v", err) // err 为 *common.ASRError，Code 即服务端错误码（4001/4002/...）
}

recognizer := v3.NewSpeechRecognizer(credential, "bigmodel", &MyListener{})
recognizer.SetLanguage("zh") // bigmodel 建议显式指定语种
if err := recognizer.Start(); err != nil {
    log.Fatal(err) // 鉴权失败/参数非法在这里同步返回
}
// recognizer.Write(pcmChunk) ... 循环发送音频
recognizer.Stop() // 发送 {"type":"end"} 并等待 final
```

### 一句话识别

`POST /v3/transcribe`，请求/响应均为 snake_case 扁平结构：

```go
recognizer := v3.NewSentenceRecognizer(credential)
data, _ := os.ReadFile("audio.pcm")
resp, err := recognizer.RecognizeDataWithOptions(data, &v3.TranscribeRequest{
    EngineModelType: "bigmodel",
    VoiceFormat:     "pcm",
    Language:        "zh",
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(resp.Result, resp.AudioDuration, resp.WordList)
```

### 录音文件识别

`create_transcription` + `describe_transcription`，任务 ID 为 `transcription_id`，24 小时有效：

```go
recognizer := v3.NewFileRecognizer(credential)
taskID, err := recognizer.CreateTask(&v3.CreateTranscriptionRequest{
    EngineModelType: "bigmodel",
    ChannelNum:      1,
    ResTextFormat:   1,
    SourceType:      v3.SourceTypeURL,
    URL:             "https://example.com/audio.wav",
    Language:        "zh",
})
if err != nil {
    log.Fatal(err)
}
status, err := recognizer.WaitForResult(taskID) // 轮询直至完成
if err != nil {
    log.Fatal(err)
}
fmt.Println(status.Result, status.AudioDuration, status.ResultDetail)
```

## 凭证获取

| 参数 | 国内站 | 国际站 | 说明 |
|------|--------|--------|------|
| `SDKAppID` | [TRTC 控制台](https://console.cloud.tencent.com/trtc/app) > 应用管理 | [console.trtc.io](https://console.trtc.io) > 应用详情 | TRTC 应用 ID，v3 唯一客户维度 |
| `SecretKey` | [TRTC 控制台](https://console.cloud.tencent.com/trtc/app) > 应用概览 > SDK密钥 | [console.trtc.io](https://console.trtc.io) > 应用详情 | 用于生成 UserSig，不会传输到网络 |

> v2 旧版协议还需要腾讯云 `AppID`，见 [docs/v2_protocol.md](./docs/v2_protocol.md)。

## 配置项

实时语音识别（`v3.SpeechRecognizer`），setter 命名与 v2 保持一致：

| 方法 | 说明 | 默认值 |
|------|------|--------|
| `SetVoiceFormat(f)` | 音频格式 | 1 (PCM) |
| `SetNeedVad(v)` | 是否开启 VAD（显式 `0` 会真正下发关闭） | 1 (开启) |
| `SetConvertNumMode(m)` | 数字转换模式：`0` 不转 / `1` 智能 / `3` 数学（显式 `0` 生效） | 1 (智能) |
| `SetHotwordID(id)` | 热词表 ID（SDKAppID 维度） | - |
| `SetHotwordList(list)` | 临时热词列表 `词\|权重,...` | - |
| `SetFilterDirty(m)` | 脏词过滤 | 0 (关闭) |
| `SetFilterModal(m)` | 语气词过滤 | 0 (关闭) |
| `SetFilterPunc(m)` | 句号过滤 | 0 (关闭) |
| `SetFilterEmptyResult(m)` | 空结果是否回调 | 1 (不回调) |
| `SetWordInfo(m)` | 词级/字级时间：`0` 关 / `1` 开 / `2` 含标点 / `100` 字幕 | 0 (关闭) |
| `SetWordWithSpace(m)` | 英文单词间空格输出 | 0 (关闭) |
| `SetVadSilenceTime(ms)` | VAD 静音阈值（240-2000） | 800ms |
| `SetVadLevel(level)` | VAD 场景档：0 高召回 / 1 远场过滤 | 1 |
| `SetNoiseThreshold(v)` | VAD 噪声微调（0.0-4.0），覆盖场景档 | 未设置 |
| `SetMaxSpeakTime(ms)` | 强制断句时间（5000-90000） | 60000ms |
| `SetInputSampleRate(r)` | 输入 PCM 采样率，仅 8000 | - |
| `SetSpeakerDiarization(m)` | 说话人分离：0 关 / 1 聚类 / 3 声纹角色 | 0 (关闭) |
| `SetSpeakerNumber(n)` | 说话人数量提示（分离开启时生效） | 0 (自动) |
| `SetSpeakerRoles(roles)` | 临时声纹角色（仅模式 3，`{RoleName, AudioURL}`） | - |
| `SetVoiceprintIDs(ids)` | 已注册声纹 ID（仅模式 3） | - |
| `SetEnableSpeakerContext(m)` | 说话人分离断点续传：0 关 / 1 同步 / 2 异步 | 0 (关闭) |
| `SetSpeakerContextID(id)` | 续传上次返回的 `speaker_context_id` | - |
| `SetLanguage(lang)` | 指定识别语言 | 自动检测 |
| `SetVoiceID(id)` | 自定义 voice_id（UserSig 自动绑定该值） | 自动 UUID |

> v3 在线不支持 v2 的 `customization_id` / `replace_text_id`（v3 协议未包含）。

## 引擎模型

| 类型 | 说明 |
|------|------|
| `bigmodel` | 大模型引擎，推荐；配合 `language` 指定语种（如 `zh`） |
| `8k_zh` | 中文通用，常用于电话场景 |
| `16k_zh` | 中文通用 |
| `16k_zh_en` | 中英文通用 |

> `bigmodel` 的 `language` 不只是提示：服务端按它选择后端模型（`zh` 走自研大模型，留空走通用链路）。示例默认 `bigmodel` + `zh`。

## 示例

完整示例请参见：

- **实时语音识别（v3）**：[`examples/v3_realtime_asr/`](./examples/v3_realtime_asr/)
- **一句话识别（v3）**：[`examples/v3_sentence_asr/`](./examples/v3_sentence_asr/)
- **录音文件识别（v3）**：[`examples/v3_file_asr/`](./examples/v3_file_asr/)
- **录音文件识别极速版（v3 同步）**：[`examples/v3_flash_asr/`](./examples/v3_flash_asr/)
- **实时语音识别（v2）**：[`examples/realtime_asr/`](./examples/realtime_asr/)
- **一句话识别（v2）**：[`examples/sentence_asr/`](./examples/sentence_asr/)
- **录音文件识别（v2）**：[`examples/file_asr/`](./examples/file_asr/)

```bash
cd examples/v3_realtime_asr
go run main.go -e bigmodel -f ../test.pcm

# 说话人分离（匿名聚类 + 字级说话人）
go run main.go -e bigmodel -f ../test.pcm -diarization 1 -word-info 1

# 说话人分离（声纹角色认证，返回角色名）
go run main.go -e bigmodel -f ../test.pcm -diarization 3 \
  -roles "teacher=https://example.com/teacher.wav,student=https://example.com/student.wav"

# 查看所有选项
go run main.go -h

# 一句话识别
cd ../v3_sentence_asr && go run main.go -e bigmodel -f ../test.pcm -word-info 1

# 录音文件识别（URL / 本地文件 + 说话人分离）
cd ../v3_file_asr
go run main.go -e bigmodel -u https://example.com/audio.wav -diarization 1
```

## 项目结构

```
trtc-asr-sdk-go/
├── common/                     # 公共模块（v2/v3 共用）
│   ├── credential.go           # 凭证管理（SDKAppID + SDK密钥 + AppID[v2]）
│   ├── usersig.go              # TRTC UserSig 生成
│   ├── usersig_test.go         # UserSig 单元测试
│   ├── signature.go            # v2 URL 请求参数构建
│   ├── signature_test.go       # 参数构建单元测试
│   ├── signature_speaker_test.go # 说话人分离 / VAD 调优参数单元测试
│   └── errors.go               # 错误定义
├── asr/                        # v2 / v1 客户端（存量形态，见 docs/v2_protocol.md）
│   ├── speech_recognizer.go    # 实时语音识别器（WebSocket /asr/v2/{appid}）
│   ├── params.go               # 说话人分离 / VAD 调优参数校验
│   ├── sentence_recognizer.go  # 一句话识别器（/v1/SentenceRecognition）
│   ├── file_recognizer.go      # 录音文件识别器（/v1/CreateRecTask + DescribeTaskStatus）
│   └── *_test.go               # 单元测试
├── asr/v3/                     # v3 协议客户端（独立实现，不依赖 asr 包）
│   ├── doc.go                  # 包文档（协议速览）
│   ├── types.go                # wire 类型（auth/params/扁平响应，全 snake_case）
│   ├── params.go               # 参数校验（与 v3 服务端 validator 对齐）
│   ├── client.go               # 离线 HTTP 公共链路（{auth,params} 封装 + POST）
│   ├── speech_recognizer.go    # 实时语音识别器（/asr/v3 首帧协议）
│   ├── sentence_recognizer.go  # 一句话识别器（/v3/transcribe）
│   ├── file_recognizer.go      # 录音文件识别器（/v3/create_transcription + describe）
│   └── *_test.go               # mock server 端到端 wire 测试
├── docs/
│   └── v2_protocol.md           # v2 / v1 旧版协议与客户端文档
├── examples/                   # 示例代码
│   ├── test.pcm                # 测试音频文件（16kHz 16bit 单声道 PCM）
│   ├── v3_realtime_asr/        # v3 实时语音识别示例
│   │   └── main.go
│   ├── realtime_asr/           # v2 实时语音识别示例
│   │   └── main.go
│   ├── sentence_asr/           # v2 一句话识别示例
│   │   └── main.go
│   └── file_asr/               # v2 录音文件识别示例
│       └── main.go
├── go.mod                      # Go module 配置
├── go.sum                      # 依赖校验
├── .gitignore
└── README.md
```

## 常见问题

### v3 和 v2 怎么选？

- **新接入**：推荐 v3（`asr/v3` 包）——只需 SDKAppID + SecretKey，协议更干净（auth/params 分块、扁平响应、数字错误码），`Start()` 同步返回鉴权/参数错误。
- **存量**：v2（`asr` 包）继续全量可用，无需任何改动，文档见 [docs/v2_protocol.md](./docs/v2_protocol.md)。

### 错误码怎么看？

v3 全部使用数字错误码：参数非法 `4001`、鉴权失败 `4002`、并发超限 `4006`、超时 `4008`、服务端错误 `5000`。
SDK 返回的 error 是 `*common.ASRError`，其 `Code` 即服务端错误码（SDK 本地错误用 10xx 区间，如 `1001` 本地参数错误、`1002` 连接失败）。注意离线接口鉴权失败也是 HTTP 200，请以 body 的 `code` 为准（SDK 已处理）。

### v1 的任务 ID 能用 v3 接口查询吗？

不能。v1 `RecTaskId` 与 v3 `transcription_id` 是两套任务空间，互不通用。

### 旧版 v2 / v1 协议在哪？

`asr` 包导出的 v2 / v1 客户端继续维护，文档见 [docs/v2_protocol.md](./docs/v2_protocol.md)。v2 与 v3 的下行消息结构一致，
listener 用法相同，切换协议版本只需改 import 与构造方式。

### UserSig 是什么？

UserSig 是基于 SDKAppID 和 SDK 密钥计算的签名，用于 TRTC 服务鉴权。SDK 会自动生成（identifier 在线绑定
`voice_id`、离线绑定 `request_id`），无需手动计算。详见[鉴权文档](https://cloud.tencent.com/document/product/647/17275)。

### 支持哪些音频格式？

- **实时语音识别**：支持 PCM 格式（`voice_format=1`），建议 16kHz、16bit、单声道
- **一句话识别**：支持 wav、pcm、ogg-opus、mp3、m4a，音频时长 ≤ 60s，文件 ≤ 3MB
- **录音文件识别**：支持 wav、ogg-opus、mp3、m4a，本地文件 ≤ 5MB，URL ≤ 1GB / ≤ 12h

## License

MIT License

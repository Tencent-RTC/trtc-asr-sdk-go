# 更新日志

本文件记录 TRTC-ASR Go SDK 的所有重要变更。

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循[语义化版本](https://semver.org/lang/zh-CN/)。

## [未发布]

## [1.5.0] - 2026-12-03

### 新增

- v3 新增 `FlashRecognizer`：通过 `POST /v3/flash_transcribe` 同步识别不超过 100MB / 2 小时的本地音频或 HTTP(S) URL，无需任务与轮询；鉴权走 HTTP Header（`X-TRTC-SdkAppId` / `X-TRTC-UserSig`，仅 `request_id` 在 query），以 `application/json` `{"params":{...}}` 提交（本地原始字节由 SDK 内部 base64 编码）；支持声道、说话人分离（匿名聚类 `1` 与声纹认人 `3`，含 `SpeakerNumber` / `VoiceprintIDs` / `SpeakerRoles` 及响应 `SpeakerRoleName`）、热词、过滤、词级时间戳、PCM 参数及 `convert_num_mode` 显式 `0`，默认总超时 775 秒，并同步中英文文档和示例。

### 修复

- 外部调用 `Stop()` 与服务端自然 final 同时发生时，不再误报 `recognizer not running`；终态回调中重复调用 `Stop()` 的既有语义不变。

## [1.4.0] - 2026-11-11

### 变更

- 识别上下文 `context` 对外暂不支持：实时识别移除 setter（`SetContext`），一句话识别与录音文件请求不再携带该字段。
  该能力从未对外开放，按 v1 小版本发布，导入路径不变。

### 修复

- 重新以 v1.x 发布 v2.0.0 的内容。v2.0.0 tag 的 go.mod 模块路径没有 `/v2` 后缀，
  `go get github.com/Tencent-RTC/trtc-asr-sdk-go@v2.0.0` 报
  `module path must match major version`，任何客户都无法安装；该 tag 作废，请使用本版本。
- 发版脚本与 CI 新增模块路径检查（`scripts/check-module-path.sh`）：主版本号 ≥2
  而 go.mod 没有对应 `/vN` 时拒绝打 tag；推 tag 后经 proxy.golang.org 实际
  `go get` 并编译一次（`.github/workflows/release-check.yml`）。

## [2.0.0] - 2026-10-09 [作废]

无法通过 `go get` 安装（见 1.4.0），内容已在 1.4.0 重新发布。

## [1.3.0] - 2026-09-23

### 新增

- 实时说话人分离支持**断点续传**（`speaker context`）：
  - **v2 实时接口同步支持**：URL query 参数 `enable_speaker_context` / `speaker_context_id`
    （`SetEnableSpeakerContext` / `SetSpeakerContextID`），首响应 `speaker_continue` 解析为
    `SpeechRecognitionResponse.SpeakerContinue`，经 `SpeechRecognizer.SpeakerContinue()` 读取
    （v2 的 `OnRecognitionStart` 早于服务端首响应，回调里拿不到该字段）；
  - `SetEnableSpeakerContext(mode)`：`1` 同步（首响应等快照恢复完成并回报
    `continue_status`）/ `2` 异步（首响应只返回 `speaker_context_id`，
    恢复在后台进行）；`0` 或不调用为关闭（默认）。
  - `SetSpeakerContextID(id)`：传回上次首响应返回的 `speaker_context_id`，
    使新连接继续使用断点前的说话人编号；未带 / 过期 / 非法 ID 按新会话处理。
  - 首响应新增 `speaker_continue`（`continue_status`: `fresh`/`resumed`/
    `degraded`/`disabled`，`speaker_context_id`），SDK 通过新增的
    `SpeechRecognizer.SpeakerContinue()` 以及 `OnRecognitionStart` 回调
    （`SpeechRecognitionResponse.SpeakerContinue`）解出。
  - v3：同步模式携带 `speaker_context_id` 时，`Start()` 会等快照加载完成再返回，
    该路径的首响应等待上限由 5s 放宽到 15s；首次签发、异步模式以及未开启续传仍是 5s。
    v2 的 `Start()` 在 WebSocket 建连后即返回，没有这段等待；同步续传请等 getter
    拿到首响应再发送音频。
  - 两个参数需与 `speaker_diarization=1/3` 同开，否则 `Start()` 本地报错
    （`1001`），不浪费连接。
  - 示例 `examples/v3_realtime_asr` 新增 `-speaker-context` /
    `-speaker-context-id`；中英文 README 新增
    「说话人分离断点续传」章节（含重连流程与字段表）。

### 文档

- 修正 README（中/英）：v3 实时 `voice_id` 与活跃流重复时服务端**不会**返回
  `4001`（canary 实测：重复 voice_id 的各连接独立识别、互不影响），错误码表
  4001 行不再标注 "voice_id 冲突"，改为提示客户端自行保证 `voice_id` 唯一。

## [1.2.4] - 2026-09-16

### 文档

- v3 已全量开放，去掉示例、注释与 changelog 中「需为 SDKAppID 开启灰度开关」
  的使用前提；公开注释与测试只描述客户可见的 `auth` 字段
  （`sdkappid` / `usersig` / 离线 `request_id`）。

## [1.2.3] - 2026-09-15

### 文档

- 中英文 README 与其余五个语言 SDK 对齐：前提条件与凭证获取补上「v3 以
  `SDKAppID` 为唯一客户维度、不再需要腾讯云 `AppID`」；FAQ「错误码怎么看」补上
  v3 数字错误码清单与 SDK 本地 10xx 区间说明；配置项表补三态字段、热词维度、
  词级/字级时间与上下文字段说明，并标注 v3 不再携带 v2 的 `customization_id`
  / `replace_text_id`；示例清单补齐 v2 的三个示例；在线时序图补多句 index
  递增说明。

## [1.2.2] - 2026-09-14

### 变更

- 示例与 README 的默认引擎由 `16k_zh_en` 改为 `bigmodel`（推荐用法）；
  `engine_model_type` 为必填项，示例不再提供默认值（缺失时打印用法并以
  退出码 2 结束）；`language` 未显式指定时仅 `bigmodel` 默认补 `zh`，
  其他引擎保持服务端自动检测；参数表与引擎列表同步更新。

### 修复

- **录音文件识别（v2）词级时间戳恒为 0**：`DescribeTaskStatus` 返回的
  `ResultDetail[].Words[]` 里时间偏移字段名是 `StartTime` / `EndTime`，
  SDK 此前按 `OffsetStartMs` / `OffsetEndMs` 解析，取不到值，导致
  `SentenceWords.OffsetStartMs` / `OffsetEndMs` 全部为 0。现在通过自定义
  `UnmarshalJSON` 优先读 `StartTime` / `EndTime`，并保留
  `OffsetStartMs` / `OffsetEndMs` 作为回退兼容（显式 0 不会被回退覆盖）。

## [1.2.1] - 2026-09-10

### 变更

- README 鉴权章节按**在线（流式）/ 离线（HTTP）**拆分，各自给出 `auth` 字段表，
  并补充 UserSig 规则：identifier 绑定（在线 `voice_id` / 离线 `request_id`）、
  自动签名有效期 86400 秒且每条连接 / 每次请求重新生成、调用 `credential.SetUserSig()`
  传入固定签名后不再刷新、签名与站点（`credential.SetSite(common.SiteIntl)`）绑定。
  中英文 README 同步。

## [1.2.0] - 2026-09-09

### 新增

- 新增 v3 协议客户端，位于独立子包 `asr/v3`（`github.com/Tencent-RTC/trtc-asr-sdk-go/asr/v3`），
  与 v2/v1 客户端（`asr` 包）完全解耦，两者可独立选用、互不影响：
  - `v3.SpeechRecognizer`：WebSocket `/asr/v3`，URL 仅携带 `voice_id`，鉴权与识别参数通过
    首帧 JSON（`{"type":"start","auth":{...},"params":{...}}`）下发；`Start()` 同步等待服务端 ack，
    鉴权失败（4002）/参数非法（4001）等错误同步返回，不再只从 `OnFail` 异步感知
  - `v3.SentenceRecognizer`：`POST /v3/transcribe`，body 为 `{auth, params}` 分块，
    请求/响应均为 snake_case 扁平结构（无 `Response` 外壳）
  - `v3.FileRecognizer`：`POST /v3/create_transcription` + `/v3/describe_transcription`，
    任务 ID 为 `transcription_id`（与 v1 `RecTaskId` 不通用）
  - `v3.NewCredential(sdkAppID, secretKey)`：v3 不再需要腾讯云 AppID
  - 服务端数字错误码（4xxx/5xxx）直接作为 `common.ASRError.Code` 返回，与 SDK 本地错误码
    （10xx）区间不冲突；离线错误一律以响应 body 的 `code` 为准（鉴权失败也是 HTTP 200）
  - v3 新增能力：`word_with_space`、`context`（识别上下文
    text/terms/general）；`needvad`/`convert_num_mode` 显式传 0 会真正下发
    （v2 query 传参会吞掉 0 值）
  - 说话人分离的 `speaker_roles` 元素序列化为 snake_case（`role_name`/`audio_url`），
    声纹 ID 列表为 `voiceprint_ids`
- 新增 `examples/v3_realtime_asr` / `v3_sentence_asr` / `v3_file_asr` 示例
- README 改为只承载 v3 协议文档；v2 / v1 协议与客户端说明移至 `docs/v2_protocol.md`

## [1.1.0] - 2026-09-04

### 变更

- 仓库迁移至 `github.com/Tencent-RTC/trtc-asr-sdk-go`，Go module path 同步变更；
  下游用户需将 import 路径与 `go get` 从 `github.com/hydah/trtc-asr-sdk-go`
  替换为 `github.com/Tencent-RTC/trtc-asr-sdk-go`。功能与 API 无任何变化。
  旧仓库保留 `v1.0.0` 并归档，不再更新。

## [1.0.0] - 2026-09-02

首个正式版本。

### 新增

- Credential 可通过 `SetSite` 选择国内站（默认，`asr.cloud-rtc.com`）或国际站（`asr-intl.cloud-rtc.com`），三个识别器共用
- 实时语音识别（WebSocket），支持流式写入与优雅停止
- 一句话识别（HTTP）
- 录音文件识别（异步 HTTP，CreateRecTask + DescribeTaskStatus）
- 说话人分离：匿名聚类与声纹角色认证两种模式
- VAD 调优、热词、自定义语言模型、脏词/语气词/标点过滤等识别参数
- 所有请求上报 SDK 自身标识（`platform` / `sdk_lang` / `sdk_type` / `version`），
  便于服务端按语言、版本、平台定位客户问题
- MIT LICENSE
- GitHub Actions CI：Go 1.21/1.22/1.23 × Linux/macOS，含 `go vet`、gofmt 检查与
  `-race` 测试

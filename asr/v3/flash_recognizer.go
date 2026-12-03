// flash_recognizer.go implements synchronous long-audio recognition through
// POST /v3/flash_transcribe.
//
// Authentication travels in HTTP headers (X-TRTC-SdkAppId and X-TRTC-UserSig,
// with request_id in the query string) and the request body is an
// application/json payload {"params":{...}} carrying either base64-encoded
// audio (source_type=1) or an HTTP(S) URL (source_type=0).
package v3

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Tencent-RTC/trtc-asr-sdk-go/common"
	"github.com/google/uuid"
)

const (
	// FlashMaxAudioBytes is the public audio size limit (100 MiB, before base64).
	FlashMaxAudioBytes = 100 * 1024 * 1024
	// FlashMaxJSONParamsBytes is the max byte length of the JSON body excluding
	// the base64 data literal.
	FlashMaxJSONParamsBytes = 256 * 1024
	// FlashMaxEngineModelTypeBytes is the max UTF-8 byte length of engine_model_type.
	FlashMaxEngineModelTypeBytes = 64
	// FlashMaxSpeakerRoles is the decode-time cap on speaker_roles entries.
	FlashMaxSpeakerRoles = 1000
	// FlashMaxVoiceprintIDs is the decode-time cap on voiceprint_ids entries.
	FlashMaxVoiceprintIDs = 1000
)

// FlashTranscribeRequest contains the business parameters of
// /v3/flash_transcribe. Supply exactly one of Data and URL through Recognize.
type FlashTranscribeRequest struct {
	EngineModelType string // Required (<= 64 UTF-8 bytes).
	VoiceFormat     string // wav, pcm, mp3, m4a, aac, ogg-opus, silk, amr, speex.
	URL             string // Optional HTTP(S) audio URL; mutually exclusive with Data.
	Data            []byte // Raw audio bytes (base64-encoded internally by the SDK); mutually exclusive with URL.
	// nil means the server default (1); a non-nil 0 requests all channels.
	FirstChannelOnly *int
	// SpeakerDiarization: 0 off, 1 anonymous clustering, 3 voiceprint role auth.
	SpeakerDiarization int
	// SpeakerNumber: expected speaker count (0 = auto). Requires SpeakerDiarization=1 or 3.
	SpeakerNumber int
	// VoiceprintIDs: enrolled voiceprint IDs (only when SpeakerDiarization=3, max 1000).
	VoiceprintIDs []string
	// SpeakerRoles: temporary voiceprint roles (only when SpeakerDiarization=3, max 1000).
	SpeakerRoles []SpeakerRole
	HotwordID    string
	HotwordList  string // At most 128 "word|weight" entries.
	FilterDirty  int
	FilterModal  int
	FilterPunc   int
	// nil means server default 1; a non-nil 0 disables number conversion.
	ConvertNumMode  *int
	WordInfo        int    // 0: none, 1: words, 2: words and punctuation timing.
	InputSampleRate int    // 0 (default) or 8000; only valid for PCM.
	SampleFormat    string // PCM only: s16le (default) or u8.
	Language        string
}

// FlashSentence is one recognized sentence. SpeakerID is a pointer because 0
// is a valid speaker when speaker_diarization is enabled.
type FlashSentence struct {
	Text            string `json:"text"`
	StartTime       int    `json:"start_time"`
	EndTime         int    `json:"end_time"`
	SpeakerID       *int   `json:"speaker_id,omitempty"`
	SpeakerRoleName string `json:"speaker_role_name,omitempty"`
	WordList        []Word `json:"word_list,omitempty"`
}

// FlashChannelResult contains one channel's full text and sentences.
type FlashChannelResult struct {
	ChannelID    int             `json:"channel_id"`
	Text         string          `json:"text"`
	SentenceList []FlashSentence `json:"sentence_list"`
}

// FlashTranscribeResponse is the flat synchronous response. AudioDuration and
// all timestamps are in milliseconds.
type FlashTranscribeResponse struct {
	Code          int                  `json:"code"`
	Message       string               `json:"message"`
	RequestID     string               `json:"request_id"`
	AudioDuration int                  `json:"audio_duration"`
	FlashResult   []FlashChannelResult `json:"flash_result"`
}

// FlashRecognizer is the synchronous long-audio recognition client. It is
// independent of the asynchronous FileRecognizer task lifecycle.
type FlashRecognizer struct {
	credential *common.Credential
	endpoint   string
	httpClient *http.Client
}

// NewFlashRecognizer creates a FlashRecognizer. The total budget includes up
// to 170 seconds for uploading a ~150MB JSON body plus 600 seconds for the
// server proxy budget and a 5-second margin.
func NewFlashRecognizer(credential *common.Credential) *FlashRecognizer {
	return &FlashRecognizer{
		credential: credential,
		httpClient: &http.Client{Timeout: 775 * time.Second},
	}
}

// SetEndpoint overrides the default API endpoint (for testing).
func (r *FlashRecognizer) SetEndpoint(endpoint string) { r.endpoint = endpoint }

// SetHTTPClient sets a custom HTTP client, including its timeout.
func (r *FlashRecognizer) SetHTTPClient(client *http.Client) { r.httpClient = client }

// RecognizeData recognizes raw audio bytes with default options.
func (r *FlashRecognizer) RecognizeData(data []byte, voiceFormat, engineModelType string) (*FlashTranscribeResponse, error) {
	return r.Recognize(&FlashTranscribeRequest{
		Data: data, VoiceFormat: voiceFormat, EngineModelType: engineModelType,
	})
}

// RecognizeURL recognizes an HTTP(S) audio URL with default options.
func (r *FlashRecognizer) RecognizeURL(audioURL, voiceFormat, engineModelType string) (*FlashTranscribeResponse, error) {
	return r.Recognize(&FlashTranscribeRequest{
		URL: audioURL, VoiceFormat: voiceFormat, EngineModelType: engineModelType,
	})
}

// Recognize performs one synchronous recognition request.
func (r *FlashRecognizer) Recognize(req *FlashTranscribeRequest) (*FlashTranscribeResponse, error) {
	if err := validateFlashRequest(req); err != nil {
		return nil, err
	}
	requestID := uuid.NewString()
	auth, err := newAuthBlock(r.credential, requestID)
	if err != nil {
		return nil, err
	}
	payload, err := marshalFlashJSONBody(req)
	if err != nil {
		return nil, err
	}
	base, err := common.ResolveHTTPEndpoint(r.endpoint, common.SiteOf(r.credential))
	if err != nil {
		return nil, err
	}
	endpointURL := base + "/v3/flash_transcribe?request_id=" + url.QueryEscape(requestID)
	httpReq, err := http.NewRequest(http.MethodPost, endpointURL, bytes.NewReader(payload))
	if err != nil {
		return nil, common.NewASRErrorf(common.ErrCodeInvalidParam, "create http request failed: %v", err)
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	httpReq.Header.Set("X-TRTC-SdkAppId", auth.SdkAppID)
	httpReq.Header.Set("X-TRTC-UserSig", auth.UserSig)

	httpResp, err := r.httpClient.Do(httpReq)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return nil, common.NewASRErrorf(common.ErrCodeConnectFailed, "http request failed: %v", err)
	}
	defer httpResp.Body.Close()
	body, err := io.ReadAll(httpResp.Body)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return nil, common.NewASRErrorf(common.ErrCodeReadFailed, "read response body failed: %v", err)
	}
	var resp FlashTranscribeResponse
	if err := decodeFlatResponse(body, httpResp.StatusCode, &resp); err != nil {
		return nil, err
	}
	if resp.Code != 0 {
		return nil, serverError(resp.Code, resp.Message, resp.RequestID)
	}
	return &resp, nil
}

func marshalFlashJSONBody(req *FlashTranscribeRequest) ([]byte, error) {
	params := map[string]interface{}{
		"engine_model_type": req.EngineModelType,
		"voice_format":      strings.ToLower(req.VoiceFormat),
		"sdk_info":          common.SDKReportParams(),
	}
	var encodedData string
	if len(req.Data) > 0 {
		params["source_type"] = SourceTypeData
		encodedData = base64.StdEncoding.EncodeToString(req.Data)
		params["data"] = encodedData
		params["data_len"] = len(req.Data)
	} else {
		params["source_type"] = SourceTypeURL
		params["url"] = req.URL
	}
	if req.FirstChannelOnly != nil {
		params["first_channel_only"] = *req.FirstChannelOnly
	}
	if req.SpeakerDiarization != 0 {
		params["speaker_diarization"] = req.SpeakerDiarization
		if req.SpeakerNumber != 0 {
			params["speaker_number"] = req.SpeakerNumber
		}
	}
	if req.SpeakerDiarization == SpeakerDiarizationVoiceprint {
		if len(req.VoiceprintIDs) > 0 {
			params["voiceprint_ids"] = req.VoiceprintIDs
		}
		if len(req.SpeakerRoles) > 0 {
			params["speaker_roles"] = req.SpeakerRoles
		}
	}
	if req.HotwordID != "" {
		params["hotword_id"] = req.HotwordID
	}
	if req.HotwordList != "" {
		params["hotword_list"] = req.HotwordList
	}
	if req.FilterDirty != 0 {
		params["filter_dirty"] = req.FilterDirty
	}
	if req.FilterModal != 0 {
		params["filter_modal"] = req.FilterModal
	}
	if req.FilterPunc != 0 {
		params["filter_punc"] = req.FilterPunc
	}
	if req.ConvertNumMode != nil {
		params["convert_num_mode"] = *req.ConvertNumMode
	}
	if req.WordInfo != 0 {
		params["word_info"] = req.WordInfo
	}
	if req.InputSampleRate != 0 {
		params["input_sample_rate"] = req.InputSampleRate
	}
	if req.SampleFormat != "" {
		params["sample_format"] = req.SampleFormat
	}
	if req.Language != "" {
		params["language"] = req.Language
	}

	payload, err := json.Marshal(map[string]interface{}{"params": params})
	if err != nil {
		return nil, common.NewASRErrorf(common.ErrCodeReadFailed, "marshal request failed: %v", err)
	}
	dataLiteralBytes := 0
	if encodedData != "" {
		dataLiteralBytes = len(encodedData) + 2
	}
	if len(payload)-dataLiteralBytes > FlashMaxJSONParamsBytes {
		return nil, common.NewASRError(common.ErrCodeInvalidParam, "request body excluding data exceeds 256KB")
	}
	return payload, nil
}

func validateFlashRequest(req *FlashTranscribeRequest) error {
	invalid := func(format string, args ...interface{}) error {
		return common.NewASRErrorf(common.ErrCodeInvalidParam, format, args...)
	}
	if req == nil {
		return invalid("request is nil")
	}
	if req.EngineModelType == "" {
		return invalid("EngineModelType is required")
	}
	if len(req.EngineModelType) > FlashMaxEngineModelTypeBytes {
		return invalid("EngineModelType exceeds 64 bytes")
	}
	format := strings.ToLower(req.VoiceFormat)
	switch format {
	case "wav", "pcm", "mp3", "m4a", "aac", "ogg-opus", "silk", "amr", "speex":
	default:
		return invalid("unsupported VoiceFormat: %s", req.VoiceFormat)
	}
	hasData := len(req.Data) > 0
	hasURL := req.URL != ""
	if hasData == hasURL {
		return invalid("exactly one of Data and URL is required")
	}
	if len(req.Data) > FlashMaxAudioBytes {
		return invalid("audio data exceeds 100MB limit")
	}
	if hasURL {
		u, err := url.ParseRequestURI(req.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return invalid("URL must be a valid http/https URL")
		}
	}
	if req.FirstChannelOnly != nil && *req.FirstChannelOnly != 0 && *req.FirstChannelOnly != 1 {
		return invalid("FirstChannelOnly must be 0 or 1")
	}
	if req.FirstChannelOnly != nil && *req.FirstChannelOnly == 0 && req.SpeakerDiarization != 0 {
		return invalid("FirstChannelOnly=0 does not support SpeakerDiarization")
	}
	if len(req.SpeakerRoles) > FlashMaxSpeakerRoles {
		return invalid("SpeakerRoles exceeds 1000 entries")
	}
	if len(req.VoiceprintIDs) > FlashMaxVoiceprintIDs {
		return invalid("VoiceprintIDs exceeds 1000 entries")
	}
	if err := validateSpeakerDiarization(req.SpeakerDiarization, req.SpeakerNumber, req.SpeakerRoles, req.VoiceprintIDs); err != nil {
		return err
	}
	if req.SpeakerNumber != 0 && req.SpeakerDiarization == SpeakerDiarizationOff {
		return invalid("SpeakerNumber requires SpeakerDiarization=1 or 3")
	}
	if req.SpeakerDiarization == SpeakerDiarizationVoiceprint && len(req.VoiceprintIDs) == 0 && len(req.SpeakerRoles) == 0 {
		return invalid("SpeakerDiarization=3 requires VoiceprintIDs or SpeakerRoles")
	}
	if req.WordInfo < 0 || req.WordInfo > 2 {
		return invalid("WordInfo must be 0, 1 or 2")
	}
	for name, value := range map[string]int{
		"FilterDirty": req.FilterDirty, "FilterModal": req.FilterModal, "FilterPunc": req.FilterPunc,
	} {
		if value < 0 || value > 2 {
			return invalid("%s must be 0, 1 or 2", name)
		}
	}
	if req.ConvertNumMode != nil && *req.ConvertNumMode != 0 && *req.ConvertNumMode != 1 {
		return invalid("ConvertNumMode must be 0 or 1")
	}
	if req.InputSampleRate != 0 && (req.InputSampleRate != 8000 || format != "pcm") {
		return invalid("InputSampleRate only supports 8000 with VoiceFormat=pcm")
	}
	if req.SampleFormat != "" && (format != "pcm" || (req.SampleFormat != "s16le" && req.SampleFormat != "u8")) {
		return invalid("SampleFormat only supports s16le or u8 with VoiceFormat=pcm")
	}
	if req.HotwordList != "" && len(strings.Split(req.HotwordList, ",")) > 128 {
		return invalid("HotwordList exceeds 128 entries")
	}
	return nil
}

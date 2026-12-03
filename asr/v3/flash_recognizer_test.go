package v3

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Tencent-RTC/trtc-asr-sdk-go/common"
)

func parseFlashEnvelope(t *testing.T, body []byte) map[string]interface{} {
	t.Helper()
	var root map[string]json.RawMessage
	if err := json.Unmarshal(body, &root); err != nil {
		t.Fatalf("body is not JSON object: %v", err)
	}
	if _, hasAuth := root["auth"]; hasAuth {
		t.Fatal("JSON flash body must not carry auth block")
	}
	var params map[string]interface{}
	if err := json.Unmarshal(root["params"], &params); err != nil {
		t.Fatalf("params block missing/invalid: %v", err)
	}
	return params
}

func TestFlashRecognizeJSONDataModeHeaderAuthAndResponse(t *testing.T) {
	audio := []byte{0, 1, 0xff, 'R', 'I', 'F', 'F'}
	srv, captured := startHTTPServer(t, func(w http.ResponseWriter, c *capturedRequest) {
		writeFlatJSON(t, w, http.StatusOK, map[string]interface{}{
			"code": 0, "message": "success", "request_id": "req-1", "audio_duration": 1800,
			"flash_result": []map[string]interface{}{{
				"channel_id": 0, "text": "你好世界",
				"sentence_list": []map[string]interface{}{{
					"text": "你好世界", "start_time": 0, "end_time": 1800,
					"speaker_id": 0, "speaker_role_name": "teacher",
					"word_list": []map[string]interface{}{{"word": "你好", "start_time": 0, "end_time": 700}},
				}},
			}},
		})
	})
	r := NewFlashRecognizer(newTestCredential())
	r.SetEndpoint(srv.URL)
	firstChannel := 0
	resp, err := r.Recognize(&FlashTranscribeRequest{
		EngineModelType: "bigmodel", VoiceFormat: "WAV", Data: audio,
		FirstChannelOnly: &firstChannel, HotwordID: "hw", HotwordList: "腾讯|10",
		FilterDirty: 2, FilterModal: 1, FilterPunc: 1, ConvertNumMode: intPtr(0),
		WordInfo: 2, Language: "zh",
	})
	if err != nil {
		t.Fatalf("Recognize failed: %v", err)
	}
	if captured.path != "/v3/flash_transcribe" || captured.contentType != "application/json; charset=utf-8" {
		t.Fatalf("path/content-type = %q/%q", captured.path, captured.contentType)
	}
	if captured.headers.Get("X-TRTC-SdkAppId") != "1400000000" || captured.headers.Get("X-TRTC-UserSig") == "" {
		t.Fatalf("missing header auth: sdkappid=%q usersig=%q",
			captured.headers.Get("X-TRTC-SdkAppId"), captured.headers.Get("X-TRTC-UserSig"))
	}
	if captured.headers.Get("X-Business-Name") != "" {
		t.Errorf("must not send X-Business-Name header")
	}
	q, err := url.ParseQuery(captured.query)
	if err != nil {
		t.Fatal(err)
	}
	if q.Get("request_id") == "" {
		t.Error("request_id missing from query")
	}
	for _, bad := range []string{"sdkappid", "usersig", "business", "engine_model_type", "voice_format", "url"} {
		if q.Has(bad) {
			t.Errorf("query must not contain %s", bad)
		}
	}
	params := parseFlashEnvelope(t, captured.body)
	if params["engine_model_type"] != "bigmodel" || params["voice_format"] != "wav" {
		t.Errorf("unexpected engine/format: %v / %v", params["engine_model_type"], params["voice_format"])
	}
	if params["source_type"] != float64(SourceTypeData) {
		t.Errorf("source_type = %v, want %d", params["source_type"], SourceTypeData)
	}
	decoded, err := base64.StdEncoding.DecodeString(params["data"].(string))
	if err != nil || !bytes.Equal(decoded, audio) {
		t.Fatalf("decoded data mismatch: %v / %v", decoded, err)
	}
	if params["data_len"] != float64(len(audio)) {
		t.Errorf("data_len = %v, want %d", params["data_len"], len(audio))
	}
	if params["first_channel_only"] != float64(0) || params["convert_num_mode"] != float64(0) {
		t.Errorf("tristate 0 lost: first_channel_only=%v convert_num_mode=%v",
			params["first_channel_only"], params["convert_num_mode"])
	}
	if params["hotword_id"] != "hw" || params["hotword_list"] != "腾讯|10" ||
		params["filter_dirty"] != float64(2) || params["word_info"] != float64(2) || params["language"] != "zh" {
		t.Errorf("unexpected params: %+v", params)
	}
	for _, bad := range []string{"url", "business", "context", "domain"} {
		if _, ok := params[bad]; ok {
			t.Errorf("params must not contain %s", bad)
		}
	}
	sdkInfo, _ := params["sdk_info"].(map[string]interface{})
	for _, key := range []string{"platform", "sdk_lang", "sdk_type", "version"} {
		if s, _ := sdkInfo[key].(string); s == "" {
			t.Errorf("missing sdk_info.%s", key)
		}
	}
	if resp.AudioDuration != 1800 || len(resp.FlashResult) != 1 {
		t.Fatalf("response = %+v", resp)
	}
	sentence := resp.FlashResult[0].SentenceList[0]
	if sentence.SpeakerID == nil || *sentence.SpeakerID != 0 {
		t.Errorf("valid speaker_id=0 was lost: %+v", sentence)
	}
	if sentence.SpeakerRoleName != "teacher" {
		t.Errorf("speaker_role_name = %q, want teacher", sentence.SpeakerRoleName)
	}
	if len(sentence.WordList) != 1 || sentence.WordList[0].Word != "你好" {
		t.Errorf("word list = %+v", sentence.WordList)
	}
}

func TestFlashRecognizeJSONURLModeWireFormat(t *testing.T) {
	srv, captured := startHTTPServer(t, func(w http.ResponseWriter, c *capturedRequest) {
		writeFlatJSON(t, w, http.StatusOK, map[string]interface{}{"code": 0, "flash_result": []interface{}{}})
	})
	r := NewFlashRecognizer(newTestCredential())
	r.SetEndpoint(srv.URL)
	if _, err := r.RecognizeURL("https://example.com/a.wav?x=1&y=2", "wav", "bigmodel"); err != nil {
		t.Fatal(err)
	}
	if captured.contentType != "application/json; charset=utf-8" {
		t.Fatalf("content-type = %q", captured.contentType)
	}
	q, _ := url.ParseQuery(captured.query)
	if q.Has("url") {
		t.Errorf("url must not be in query")
	}
	params := parseFlashEnvelope(t, captured.body)
	if params["source_type"] != float64(SourceTypeURL) || params["url"] != "https://example.com/a.wav?x=1&y=2" {
		t.Errorf("unexpected URL params: %+v", params)
	}
	if _, hasData := params["data"]; hasData {
		t.Errorf("URL mode must not include data")
	}
	if _, hasLen := params["data_len"]; hasLen {
		t.Errorf("URL mode must not include data_len")
	}
}

func TestFlashVoiceprintDiarizationAndSpeakerRolesWireFormat(t *testing.T) {
	srv, captured := startHTTPServer(t, func(w http.ResponseWriter, c *capturedRequest) {
		writeFlatJSON(t, w, http.StatusOK, map[string]interface{}{
			"code": 0, "request_id": "r2", "audio_duration": 1000,
			"flash_result": []map[string]interface{}{{
				"channel_id": 0, "text": "上课了",
				"sentence_list": []map[string]interface{}{{
					"text": "上课了", "start_time": 0, "end_time": 1000,
					"speaker_id": 1, "speaker_role_name": "teacher",
				}},
			}},
		})
	})
	r := NewFlashRecognizer(newTestCredential())
	r.SetEndpoint(srv.URL)
	resp, err := r.Recognize(&FlashTranscribeRequest{
		EngineModelType:    "bigmodel",
		VoiceFormat:        "wav",
		Data:               []byte{0, 1, 2},
		SpeakerDiarization: SpeakerDiarizationVoiceprint,
		SpeakerNumber:      2,
		VoiceprintIDs:      []string{"vp-1"},
		SpeakerRoles:       []SpeakerRole{{RoleName: "teacher", AudioURL: "https://example.com/teacher.wav"}},
	})
	if err != nil {
		t.Fatalf("Recognize failed: %v", err)
	}
	params := parseFlashEnvelope(t, captured.body)
	if params["speaker_diarization"] != float64(3) || params["speaker_number"] != float64(2) {
		t.Errorf("unexpected diarization params: %+v", params)
	}
	vpIDs, _ := params["voiceprint_ids"].([]interface{})
	if len(vpIDs) != 1 || vpIDs[0] != "vp-1" {
		t.Errorf("voiceprint_ids = %+v", params["voiceprint_ids"])
	}
	roles, _ := params["speaker_roles"].([]interface{})
	if len(roles) != 1 {
		t.Fatalf("speaker_roles = %+v", params["speaker_roles"])
	}
	role0, _ := roles[0].(map[string]interface{})
	if role0["role_name"] != "teacher" || role0["audio_url"] != "https://example.com/teacher.wav" {
		t.Errorf("speaker_roles[0] = %+v", role0)
	}
	if resp.FlashResult[0].SentenceList[0].SpeakerRoleName != "teacher" {
		t.Errorf("speaker_role_name = %q", resp.FlashResult[0].SentenceList[0].SpeakerRoleName)
	}
}

func TestFlashRecognizeServerError(t *testing.T) {
	srv, _ := startHTTPServer(t, func(w http.ResponseWriter, c *capturedRequest) {
		writeFlatJSON(t, w, http.StatusGatewayTimeout, map[string]interface{}{
			"code": 5003, "message": "recognition timeout", "request_id": "req-timeout",
		})
	})
	r := NewFlashRecognizer(newTestCredential())
	r.SetEndpoint(srv.URL)
	_, err := r.RecognizeData([]byte("pcm"), "pcm", "bigmodel")
	var asrErr *common.ASRError
	if !errors.As(err, &asrErr) || asrErr.Code != 5003 || !strings.Contains(asrErr.Message, "req-timeout") {
		t.Fatalf("error = %v, want code 5003 with request ID", err)
	}
}

func TestFlashRecognizeValidation(t *testing.T) {
	r := NewFlashRecognizer(newTestCredential())
	r.SetEndpoint("http://127.0.0.1:1")
	r.SetHTTPClient(&http.Client{Timeout: time.Second})
	zero := 0
	two := 2
	tooManyIDs := make([]string, FlashMaxVoiceprintIDs+1)
	for i := range tooManyIDs {
		tooManyIDs[i] = "vp"
	}
	tooManyRoles := make([]SpeakerRole, FlashMaxSpeakerRoles+1)
	for i := range tooManyRoles {
		tooManyRoles[i] = SpeakerRole{RoleName: "t", AudioURL: "https://example.com/a.wav"}
	}
	cases := []struct {
		name string
		req  *FlashTranscribeRequest
	}{
		{"nil", nil},
		{"empty engine", &FlashTranscribeRequest{Data: []byte{1}, VoiceFormat: "wav"}},
		{"engine too long", &FlashTranscribeRequest{Data: []byte{1}, EngineModelType: strings.Repeat("a", 65), VoiceFormat: "wav"}},
		{"bad format", &FlashTranscribeRequest{Data: []byte{1}, EngineModelType: "bigmodel", VoiceFormat: "flac"}},
		{"no source", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav"}},
		{"both sources", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, URL: "https://example.com/a.wav"}},
		{"bad URL", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", URL: "file:///a.wav"}},
		{"dual channel and diarization", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, FirstChannelOnly: &zero, SpeakerDiarization: 1}},
		{"bad channel", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, FirstChannelOnly: &two}},
		{"bad diarization", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, SpeakerDiarization: 2}},
		{"mode 3 missing enrollment", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, SpeakerDiarization: 3}},
		{"speaker_number without diarization", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, SpeakerNumber: 2}},
		{"negative speaker_number", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, SpeakerDiarization: 1, SpeakerNumber: -1}},
		{"voiceprint_ids without mode 3", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, SpeakerDiarization: 1, VoiceprintIDs: []string{"vp-1"}}},
		{"speaker_roles without mode 3", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, SpeakerDiarization: 1, SpeakerRoles: []SpeakerRole{{RoleName: "t", AudioURL: "https://example.com/a.wav"}}}},
		{"empty role name", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, SpeakerDiarization: 3, SpeakerRoles: []SpeakerRole{{RoleName: "", AudioURL: "https://example.com/a.wav"}}}},
		{"bad role url", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, SpeakerDiarization: 3, SpeakerRoles: []SpeakerRole{{RoleName: "t", AudioURL: "ftp://example.com/a.wav"}}}},
		{"empty voiceprint id", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, SpeakerDiarization: 3, VoiceprintIDs: []string{""}}},
		{"too many voiceprint_ids", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, SpeakerDiarization: 3, VoiceprintIDs: tooManyIDs}},
		{"too many speaker_roles", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, SpeakerDiarization: 3, SpeakerRoles: tooManyRoles}},
		{"bad word info", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, WordInfo: 3}},
		{"bad filter", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, FilterPunc: 3}},
		{"bad number mode", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, ConvertNumMode: intPtr(3)}},
		{"rate requires PCM", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, InputSampleRate: 8000}},
		{"rate only 8k", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "pcm", Data: []byte{1}, InputSampleRate: 16000}},
		{"sample format requires PCM", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, SampleFormat: "s16le"}},
		{"bad sample format", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "pcm", Data: []byte{1}, SampleFormat: "f32le"}},
		{"too many hotwords", &FlashTranscribeRequest{EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1}, HotwordList: strings.Repeat("w|10,", 128) + "last|10"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := r.Recognize(tc.req); err == nil {
				t.Fatal("expected local validation error")
			} else {
				var asrErr *common.ASRError
				if !errors.As(err, &asrErr) || asrErr.Code != common.ErrCodeInvalidParam {
					t.Errorf("error = %v, want local invalid parameter", err)
				}
			}
		})
	}
	// Valid voiceprint_ids-only mode 3 passes validation (fails at dial, not INVALID_PARAM).
	_, err := r.Recognize(&FlashTranscribeRequest{
		EngineModelType: "bigmodel", VoiceFormat: "wav", Data: []byte{1},
		SpeakerDiarization: 3, VoiceprintIDs: []string{"vp-1", "vp-2"},
	})
	var asrErr *common.ASRError
	if !errors.As(err, &asrErr) || asrErr.Code != common.ErrCodeConnectFailed {
		t.Fatalf("valid mode 3 should fail at connect, got %v", err)
	}
}

func TestFlashConnectionErrorNeverLeaksUserSig(t *testing.T) {
	credential := newTestCredential()
	credential.SetUserSig("SECRET-SIG-XYZ")
	r := NewFlashRecognizer(credential)
	r.SetEndpoint("http://127.0.0.1:1")
	r.SetHTTPClient(&http.Client{Timeout: time.Second})
	_, err := r.RecognizeData([]byte{1}, "wav", "bigmodel")
	if err == nil || strings.Contains(err.Error(), "SECRET-SIG-XYZ") || strings.Contains(err.Error(), "usersig=") {
		t.Fatalf("connection error leaks UserSig: %v", err)
	}
}

func TestFlashPCMOptionsWire(t *testing.T) {
	srv, captured := startHTTPServer(t, func(w http.ResponseWriter, c *capturedRequest) {
		writeFlatJSON(t, w, http.StatusOK, map[string]interface{}{"code": 0, "flash_result": []interface{}{}})
	})
	r := NewFlashRecognizer(newTestCredential())
	r.SetEndpoint(srv.URL)
	_, err := r.Recognize(&FlashTranscribeRequest{
		EngineModelType: "bigmodel", VoiceFormat: "pcm", Data: []byte{1},
		InputSampleRate: 8000, SampleFormat: "u8",
	})
	if err != nil {
		t.Fatal(err)
	}
	params := parseFlashEnvelope(t, captured.body)
	if params["input_sample_rate"] != float64(8000) || params["sample_format"] != "u8" {
		t.Errorf("PCM options missing: %+v", params)
	}
}

func TestFlashRejectsOversizedAudio(t *testing.T) {
	r := NewFlashRecognizer(newTestCredential())
	_, err := r.RecognizeData(make([]byte, FlashMaxAudioBytes+1), "wav", "bigmodel")
	var asrErr *common.ASRError
	if !errors.As(err, &asrErr) || asrErr.Code != common.ErrCodeInvalidParam {
		t.Fatalf("oversized audio error = %v", err)
	}
}

func TestFlashRejectsOversizedNonDataJSONParams(t *testing.T) {
	r := NewFlashRecognizer(newTestCredential())
	r.SetEndpoint("http://127.0.0.1:1")
	longURL := "https://example.com/" + strings.Repeat("a", 600) + ".wav"
	roles := make([]SpeakerRole, 500)
	for i := range roles {
		roles[i] = SpeakerRole{RoleName: "role", AudioURL: longURL}
	}
	_, err := r.Recognize(&FlashTranscribeRequest{
		EngineModelType:    "bigmodel",
		VoiceFormat:        "wav",
		Data:               []byte{1},
		SpeakerDiarization: SpeakerDiarizationVoiceprint,
		SpeakerRoles:       roles,
	})
	var asrErr *common.ASRError
	if !errors.As(err, &asrErr) || asrErr.Code != common.ErrCodeInvalidParam || !strings.Contains(asrErr.Message, "256KB") {
		t.Fatalf("oversized non-data JSON params error = %v", err)
	}
}

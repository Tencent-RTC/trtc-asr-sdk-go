// Synchronous flash recognition (POST /v3/flash_transcribe).
// Credentials: TRTC_ASR_SDK_APP_ID, TRTC_ASR_SECRET_KEY.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"

	v3 "github.com/Tencent-RTC/trtc-asr-sdk-go/asr/v3"
)

func main() {
	file := flag.String("f", "", "local audio file (<=100MB, <=2h)")
	url := flag.String("u", "", "HTTP(S) audio URL (<=100MB, <=2h)")
	format := flag.String("fmt", "wav", "audio format: wav, pcm, mp3, m4a, aac, ogg-opus, silk, amr, speex")
	words := flag.Int("word-info", 0, "0=off, 1=words, 2=words and punctuation")
	flag.Parse()
	if (*file == "") == (*url == "") || flag.NArg() != 1 {
		log.Fatal("Usage: v3_flash_asr [-f local.wav | -u URL] [-fmt wav] [-word-info 1] bigmodel")
	}
	sdkAppID, _ := strconv.Atoi(os.Getenv("TRTC_ASR_SDK_APP_ID"))
	secretKey := os.Getenv("TRTC_ASR_SECRET_KEY")
	if sdkAppID == 0 || secretKey == "" {
		log.Fatal("Set TRTC_ASR_SDK_APP_ID and TRTC_ASR_SECRET_KEY first.")
	}
	r := v3.NewFlashRecognizer(v3.NewCredential(sdkAppID, secretKey))
	req := &v3.FlashTranscribeRequest{EngineModelType: flag.Arg(0), VoiceFormat: *format, WordInfo: *words}
	if req.EngineModelType == "bigmodel" {
		req.Language = "zh"
	}
	if *url != "" {
		req.URL = *url
	} else {
		data, err := os.ReadFile(*file)
		if err != nil {
			log.Fatal(err)
		}
		req.Data = data
	}
	result, err := r.Recognize(req)
	if err != nil {
		log.Fatal(err)
	}
	encoded, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(encoded))
}

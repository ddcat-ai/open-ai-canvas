package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func TestXiaomiMiMoTTSCanvasOptions(t *testing.T) {
	input := canvasGenerationInput{Mode: "audio", Prompt: "夜空", Config: providerConfig{InterfaceType: "xiaomi-mimo-tts", Model: "mimo-v2.5-tts", AudioSinging: true}}
	if req := protocolRequestFromInput(input); req.Prompt != "(唱歌)夜空" {
		t.Fatalf("singing prompt = %q", req.Prompt)
	}
	input.Prompt = "（singing）夜空"
	if req := protocolRequestFromInput(input); req.Prompt != input.Prompt {
		t.Fatalf("existing singing tag changed: %q", req.Prompt)
	}
	input.Config.Model = "mimo-v2.5-tts-voicedesign"
	input.Prompt = "夜空"
	if req := protocolRequestFromInput(input); req.Prompt != input.Prompt {
		t.Fatalf("design prompt changed: %q", req.Prompt)
	}
	cm := model.ChannelModel{Capability: "audio", Protocol: "xiaomi-mimo-tts", ModelKey: "my-studio-voice", ProviderModelKey: "mimo-v2.5-tts-voiceclone"}
	if variant := channelModelAudioVariant(&cm); variant != "clone" {
		t.Fatalf("aliased voice clone variant = %q", variant)
	}
}

func mimoInstalledRegistry(t *testing.T) *protocol.Registry {
	t.Helper()
	// Exercise upload installation independently of the repository's bundled catalog.
	t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", t.TempDir())
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"chat", "responses", "anthropic", "asr", "tts"} {
		name := "xiaomi-mimo-" + route + ".yingce-plugin"
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := protocol.ParsePluginPackage(data); err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		if _, err := center.install(data, name); err != nil {
			t.Fatalf("install %s: %v", name, err)
		}
	}
	return center.registrySnapshot()
}

func TestXiaomiMiMoTTSUpgradeKeepsProviderID(t *testing.T) {
	const id = "xiaomi-mimo-tts"
	const name = id + ".yingce-plugin"
	t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", t.TempDir())
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", name))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := protocol.ParsePluginPackage(updated)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Manifest.Metadata.ID != id || pkg.Manifest.Metadata.Version != "1.0.1" {
		t.Fatalf("updated package identity = %s@%s", pkg.Manifest.Metadata.ID, pkg.Manifest.Metadata.Version)
	}
	// A synthetic prior upload isolates the registry's same-ID version transition.
	previous := bytes.Replace(pkg.ManifestRaw, []byte(`"version":"1.0.1"`), []byte(`"version":"1.0.0"`), 1)
	if _, err := center.install(testPluginPackage(t, previous), name); err != nil {
		t.Fatal(err)
	}
	ctx := withProtocolRegistry(context.Background(), center.registrySnapshot())
	if adapter, ok := declarativeProtocolAdapterForContext(ctx, id); !ok || adapter.Metadata().Version != "1.0.0" {
		t.Fatalf("prior provider missing or version changed")
	}
	if _, err := center.install(updated, name); err != nil {
		t.Fatal(err)
	}
	ctx = withProtocolRegistry(context.Background(), center.registrySnapshot())
	if adapter, ok := declarativeProtocolAdapterForContext(ctx, id); !ok || adapter.Metadata().Version != "1.0.1" {
		t.Fatalf("upgraded provider missing or version unchanged")
	}
}

func mimoWAVFixture() []byte {
	// PCM16 mono, 24 kHz: a complete WAV header followed by two samples.
	wav := make([]byte, 48)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], 24000)
	binary.LittleEndian.PutUint32(wav[28:], 48000)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], 4)
	binary.LittleEndian.PutUint16(wav[46:], 100)
	return wav
}

func TestXiaomiMiMoInstalledHTTPModels(t *testing.T) {
	allowLoopbackProviderTest(t)
	registry := mimoInstalledRegistry(t)
	const prompt = "fixture answer"
	const reference = "data:audio/wav;base64,QUJD"
	wav := mimoWAVFixture()
	type fixture struct {
		id, model, path, mode       string
		defaultConfig, neutralSpeed bool
	}
	var fixtures []fixture
	for _, id := range []string{"xiaomi-mimo-chat", "xiaomi-mimo-responses", "xiaomi-mimo-anthropic"} {
		route := "/v1/chat/completions"
		if id == "xiaomi-mimo-responses" {
			route = "/v1/responses"
		}
		if id == "xiaomi-mimo-anthropic" {
			route = "/anthropic/v1/messages"
		}
		for _, model := range []string{"mimo-v2.6-pro", "mimo-v2.6-flash", "mimo-v2.6-pro-ultraspeed"} {
			fixtures = append(fixtures, fixture{id, model, route, "text", false, false})
		}
	}
	fixtures = append(fixtures, fixture{"xiaomi-mimo-asr", "mimo-v2.5-asr", "/v1/chat/completions", "text", false, false})
	for _, model := range []string{"mimo-v2.5-tts", "mimo-v2.5-tts-voiceclone", "mimo-v2.5-tts-voicedesign"} {
		fixtures = append(fixtures, fixture{"xiaomi-mimo-tts", model, "/v1/chat/completions", "audio", false, false})
	}
	fixtures = append(fixtures, fixture{"xiaomi-mimo-tts", "mimo-v2.5-tts", "/v1/chat/completions", "audio", true, false})
	fixtures = append(fixtures, fixture{"xiaomi-mimo-tts", "mimo-v2.5-tts", "/v1/chat/completions", "audio", false, true})
	for _, f := range fixtures {
		name := f.id + "/" + f.model
		if f.defaultConfig {
			name += "/default-config"
		}
		if f.neutralSpeed {
			name += "/ui-neutral-speed"
		}
		t.Run(name, func(t *testing.T) {
			options := map[string]any{"stream": false}
			input := canvasGenerationInput{Mode: f.mode, Prompt: prompt, Config: providerConfig{InterfaceType: f.id, Model: f.model, APIKey: "fixture-key"}, Metadata: map[string]any{"providerOptions": map[string]any{f.id: options}}}
			if f.mode == "text" && f.id != "xiaomi-mimo-asr" {
				options["temperature"] = 0
				if f.id == "xiaomi-mimo-responses" {
					options["reasoning"] = map[string]any{"effort": "none"}
				} else {
					options["thinking"] = map[string]any{"type": "disabled"}
				}
			}
			if f.id == "xiaomi-mimo-asr" {
				input.MaxOutputTokens = 16384
				input.Prompt = ""
				input.ReferenceAudios = []providerMedia{{DataURL: reference, MimeType: "audio/wav", Type: "audio"}}
				options["asr_options"] = map[string]any{"language": "zh"}
			}
			if f.mode == "audio" && !f.defaultConfig {
				input.Config.AudioFormat = "wav"
				switch f.model {
				case "mimo-v2.5-tts":
					input.Config.AudioVoice = "冰糖"
				case "mimo-v2.5-tts-voiceclone":
					input.ReferenceAudios = []providerMedia{{URL: "https://media.example/reference.wav", DataURL: reference, MimeType: "audio/wav", Type: "audio"}}
					input.Config.AudioVoice = "alloy"
				case "mimo-v2.5-tts-voicedesign":
					input.Config.AudioInstructions = "温柔沉稳的中文女性"
					options["audio"] = map[string]any{"optimize_text_preview": false}
				}
			}
			if f.neutralSpeed {
				input.Config.AudioSpeed = "1"
			}
			var response string
			switch f.id {
			case "xiaomi-mimo-responses":
				response = `{"id":"resp-fixture","object":"response","status":"completed","output":[{"id":"r1","type":"reasoning","content":[{"type":"reasoning_text","text":"fixture reasoning"}]},{"type":"function_call","call_id":"call1","name":"lookup","arguments":"{}"},{"id":"m1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"fixture "},{"type":"output_text","text":"answer"}]}],"usage":{"input_tokens":2,"output_tokens":3,"total_tokens":5,"input_tokens_details":{"cached_tokens":0}}}`
			case "xiaomi-mimo-anthropic":
				response = `{"id":"msg-fixture","type":"message","role":"assistant","content":[{"type":"thinking","thinking":"fixture reasoning","signature":"fixture-signature"},{"type":"tool_use","id":"call1","name":"lookup","input":{}},{"type":"text","text":"fixture "},{"type":"text","text":"answer"}],"stop_reason":"end_turn","usage":{"input_tokens":2,"output_tokens":3,"cache_read_input_tokens":0}}`
			default:
				response = `{"id":"chat-fixture","object":"chat.completion","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"fixture answer","reasoning_content":"fixture reasoning","tool_calls":[{"id":"call1","type":"function","function":{"name":"lookup","arguments":"{}"}}]}}],"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5,"seconds":4,"prompt_tokens_details":{"cached_tokens":0}}}`
			}
			if f.mode == "audio" {
				response = fmt.Sprintf(`{"id":"tts-fixture","object":"chat.completion","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"","audio":{"id":"audio-fixture","data":%q,"expires_at":null,"transcript":null}}}],"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5}}`, base64.StdEncoding.EncodeToString(wav))
			}
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != f.path {
					t.Errorf("request=%s %s want POST %s", r.Method, r.URL.Path, f.path)
					http.Error(w, "unexpected request", 400)
					return
				}
				if r.Header.Get("Authorization") != "Bearer "+input.Config.APIKey {
					t.Errorf("authorization=%q", r.Header.Get("Authorization"))
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body["model"] != f.model || body["stream"] != false {
					t.Errorf("model/stream lost: %#v", body)
				}
				if f.id == "xiaomi-mimo-asr" {
					for _, key := range []string{"max_tokens", "max_output_tokens", "max_completion_tokens"} {
						if _, exists := body[key]; exists {
							t.Errorf("internal text budget %s leaked to ASR: %#v", key, body)
						}
					}
					want := `[{"content":[{"input_audio":{"data":"data:audio/wav;base64,QUJD"},"type":"input_audio"}],"role":"user"}]`
					got, _ := json.Marshal(body["messages"])
					var expected any
					_ = json.Unmarshal([]byte(want), &expected)
					normalized, _ := json.Marshal(expected)
					if string(got) != string(normalized) {
						t.Errorf("ASR canonical messages=%s want %s", got, normalized)
					}
					asr, _ := body["asr_options"].(map[string]any)
					if asr["language"] != "zh" {
						t.Errorf("ASR options=%#v", body)
					}
				} else if f.mode == "audio" {
					messages, _ := body["messages"].([]any)
					if len(messages) == 0 {
						t.Error("missing messages")
					} else {
						last, _ := messages[len(messages)-1].(map[string]any)
						if last["role"] != "assistant" || last["content"] != prompt {
							t.Errorf("TTS target must be assistant: %#v", messages)
						}
					}
					audio, _ := body["audio"].(map[string]any)
					if _, exists := body["speed"]; exists {
						t.Errorf("unsupported speed leaked to wire: %#v", body)
					}
					if _, exists := audio["speed"]; exists {
						t.Errorf("unsupported audio.speed leaked to wire: %#v", audio)
					}
					if audio["format"] != "wav" && !(f.defaultConfig && audio["format"] == nil) {
						t.Errorf("audio format=%#v", audio)
					}
					switch f.model {
					case "mimo-v2.5-tts":
						if !f.defaultConfig && audio["voice"] != "冰糖" {
							t.Errorf("preset voice=%#v", audio)
						}
						if f.defaultConfig && audio["voice"] != nil && audio["voice"] != "mimo_default" {
							t.Errorf("default voice=%#v", audio)
						}
					case "mimo-v2.5-tts-voiceclone":
						if audio["voice"] != reference {
							t.Errorf("clone canonical sample lost: %#v", audio)
						}
					case "mimo-v2.5-tts-voicedesign":
						if _, ok := audio["voice"]; ok {
							t.Errorf("design voice must be omitted: %#v", audio)
						}
						if audio["optimize_text_preview"] != false {
							t.Errorf("false preview lost: %#v", audio)
						}
						if len(messages) != 2 {
							t.Errorf("design messages=%#v", messages)
						} else {
							first, _ := messages[0].(map[string]any)
							if first["role"] != "user" || first["content"] != input.Config.AudioInstructions {
								t.Errorf("design description=%#v", first)
							}
						}
					}
				} else {
					if body["temperature"] != float64(0) {
						t.Errorf("zero temperature lost on wire: %#v", body)
					}
					if f.id == "xiaomi-mimo-responses" {
						reasoning, _ := body["reasoning"].(map[string]any)
						if reasoning["effort"] != "none" {
							t.Errorf("disabled reasoning changed on wire: %#v", body)
						}
					} else {
						thinking, _ := body["thinking"].(map[string]any)
						if thinking["type"] != "disabled" {
							t.Errorf("disabled thinking changed on wire: %#v", body)
						}
					}
					key := "messages"
					if f.id == "xiaomi-mimo-responses" {
						key = "input"
					}
					encoded, _ := json.Marshal(body[key])
					if !strings.Contains(string(encoded), prompt) {
						t.Errorf("canonical prompt missing: %#v", body)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, response)
			}))
			defer server.Close()
			input.Config.BaseURL = server.URL + "/ignored/base/v1"
			ctx, cancel := context.WithTimeout(withProtocolRegistry(context.Background(), registry), 10*time.Second)
			defer cancel()
			adapter, ok := declarativeProtocolAdapterForContext(ctx, f.id)
			if !ok {
				t.Fatal("installed adapter unavailable")
			}
			var result map[string]interface{}
			var err error
			if f.mode == "text" {
				result, err = runTextTask(ctx, input)
			} else {
				result, err = runAudioTask(ctx, input)
			}
			if calls.Load() != 1 {
				t.Errorf("HTTP calls=%d want exactly one POST, no poll/download", calls.Load())
			}
			if err != nil {
				t.Fatal(err)
			}
			if result["mode"] != f.mode {
				t.Errorf("result=%#v", result)
			}
			if f.mode == "text" {
				if result["text"] != prompt {
					t.Errorf("final answer not located after reasoning/tool blocks: %#v", result)
				}
				if f.id != "xiaomi-mimo-asr" && result["reasoning"] != "fixture reasoning" {
					t.Errorf("reasoning=%#v", result)
				}
			} else {
				audio, ok := result["audio"].(map[string]any)
				if !ok {
					t.Fatalf("audio result=%#v", result)
				}
				inline, _ := audio["dataUrl"].(string)
				mime, decoded, err := decodeProviderDataURL(inline)
				if err != nil || mime != "audio/wav" || audio["mimeType"] != "audio/wav" || !bytes.Equal(decoded, wav) {
					t.Fatalf("audio mime=%q metadata=%#v bytes=%d err=%v", mime, audio, len(decoded), err)
				}
				target := filepath.Join(t.TempDir(), "generated.wav")
				if err := os.WriteFile(target, decoded, 0600); err != nil {
					t.Fatal(err)
				}
				saved, err := os.ReadFile(target)
				if err != nil || !bytes.Equal(saved, wav) {
					t.Fatalf("WAV save/read mismatch: %v", err)
				}
				t.Logf("runner returned Data URL; decoded and saved valid %d-byte WAV locally", len(saved))
			}
			if f.id == "xiaomi-mimo-asr" {
				created, err := adapter.ParseCreate(ctx, []byte(response))
				if err != nil || created.Result == nil {
					t.Fatalf("ASR parse=%#v err=%v", created, err)
				}
				if created.Result.Usage["seconds"] != float64(4) {
					t.Errorf("ASR seconds lost: %#v", created.Result.Usage)
				}
			}
		})
	}
}

func TestXiaomiMiMoInstalledRejectsInvalidAudioBeforeHTTP(t *testing.T) {
	allowLoopbackProviderTest(t)
	registry := mimoInstalledRegistry(t)
	for _, name := range []string{"unsupported-speed", "missing-clone", "remote-clone", "missing-asr", "remote-asr"} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); http.Error(w, "must not be called", 500) }))
			defer server.Close()
			input := canvasGenerationInput{Mode: "audio", Prompt: "fixture", Config: providerConfig{InterfaceType: "xiaomi-mimo-tts", Model: "mimo-v2.5-tts", BaseURL: server.URL, APIKey: "fixture-key", AudioFormat: "wav"}, Metadata: map[string]any{"providerOptions": map[string]any{"xiaomi-mimo-tts": map[string]any{"stream": false}}}}
			switch name {
			case "unsupported-speed":
				input.Config.AudioSpeed = "1.2"
			case "missing-clone":
				input.Config.Model = "mimo-v2.5-tts-voiceclone"
			case "remote-clone":
				input.Config.Model = "mimo-v2.5-tts-voiceclone"
				input.ReferenceAudios = []providerMedia{{URL: "https://example.com/sample.wav", MimeType: "audio/wav", Type: "audio"}}
			case "missing-asr", "remote-asr":
				input.Mode = "text"
				input.Prompt = ""
				input.Config.InterfaceType = "xiaomi-mimo-asr"
				input.Config.Model = "mimo-v2.5-asr"
				input.Metadata = map[string]any{"providerOptions": map[string]any{"xiaomi-mimo-asr": map[string]any{"stream": false}}}
				if name == "remote-asr" {
					input.ReferenceAudios = []providerMedia{{URL: "https://example.com/sample.wav", MimeType: "audio/wav", Type: "audio"}}
				}
			}
			ctx, cancel := context.WithTimeout(withProtocolRegistry(context.Background(), registry), 5*time.Second)
			defer cancel()
			var result map[string]interface{}
			var err error
			if input.Mode == "text" {
				result, err = runTextTask(ctx, input)
			} else {
				result, err = runAudioTask(ctx, input)
			}
			if err == nil || result != nil {
				t.Errorf("invalid input accepted: result=%#v err=%v", result, err)
			} else {
				want := ""
				switch name {
				case "unsupported-speed":
					want = "audioSpeed"
				case "missing-clone", "remote-clone":
					want = "voiceclone"
				case "missing-asr":
					want = "ASR requires exactly one user message"
				case "remote-asr":
					want = "audio"
				}
				if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(want)) {
					t.Errorf("wrong rejection for %s: %v (want %q)", name, err, want)
				}
			}
			if calls.Load() != 0 {
				t.Errorf("invalid input sent %d HTTP requests", calls.Load())
			}
		})
	}
}

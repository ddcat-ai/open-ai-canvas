package app

import "testing"

func TestNativeVideoProtocolDefaultsIncludeMultimodalProviders(t *testing.T) {
	protocols := cloneNativeVideoDefaults()
	for _, want := range []string{"km-kemei-qwen-omni", "chat-completion", "openai-response", "gemini-generate-content", "wagaga-gemini", "a6api-chat"} {
		if !nativeVideoProtocolAllowed(want, protocols) {
			t.Fatalf("default native video protocols missing %q: %v", want, protocols)
		}
	}
}

func TestNormalizeNativeVideoProtocols(t *testing.T) {
	protocols, err := normalizeNativeVideoProtocols([]string{" A6API-Chat ", "a6api-chat", "chat-completion", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(protocols) != 2 || protocols[0] != "a6api-chat" || protocols[1] != "chat-completion" {
		t.Fatalf("normalized protocols = %#v", protocols)
	}
	if _, err := normalizeNativeVideoProtocols([]string{"bad protocol!"}); err == nil {
		t.Fatal("invalid protocol id was accepted")
	}
}

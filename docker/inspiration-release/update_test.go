package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
)

type channelTransport func(*http.Request) (*http.Response, error)

func (transport channelTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestUpdateFromForkContentChannel(t *testing.T) {
	html := t.TempDir()
	first, firstSHA := releasePackage(t, "initial", nil)
	runOK(t, first, "install", html, firstSHA)
	second, secondSHA := releasePackage(t, "next", nil)
	lock := contentLock{SchemaVersion: 1, Repository: "fork/assets", Version: "2026.11.25.1", File: "inspiration-content-v1.zip", SHA256: secondSHA, SizeBytes: int64(len(second))}
	manifest, err := json.Marshal(lock)
	if err != nil {
		t.Fatal(err)
	}
	const channel = "fork/project"
	const indexURL = "https://raw.githubusercontent.com/fork/project/HEAD/web/inspiration-content.lock.json"
	const zipURL = "https://github.com/fork/assets/releases/download/inspirations-v1-2026.11.25.1/inspiration-content-v1.zip"
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	for _, scenario := range []struct {
		name           string
		index          []byte
		archive        []byte
		wantSHA        string
		wantDownloads  int
		wantSuccessful bool
	}{
		{"unavailable manifest", nil, nil, firstSHA, 0, false},
		{"bad manifest", []byte(`{"schemaVersion":3}`), nil, firstSHA, 0, false},
		{"unavailable release", manifest, nil, firstSHA, 1, false},
		{"truncated release", manifest, second[:len(second)/2], firstSHA, 1, false},
		{"different bytes of the same length", manifest, make([]byte, len(second)), firstSHA, 1, false},
		{"new release", manifest, second, secondSHA, 1, true},
		{"already installed", manifest, nil, secondSHA, 0, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			downloads := 0
			http.DefaultTransport = channelTransport(func(request *http.Request) (*http.Response, error) {
				var data []byte
				switch request.URL.String() {
				case indexURL:
					data = scenario.index
				case zipURL:
					downloads++
					data = scenario.archive
				default:
					return nil, fmt.Errorf("unexpected URL %s", request.URL)
				}
				status := http.StatusOK
				if data == nil {
					status = http.StatusNotFound
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data))}, nil
			})
			err := run([]string{"update", html, channel}, nil)
			if (err == nil) != scenario.wantSuccessful || downloads != scenario.wantDownloads {
				t.Fatalf("update returned %v and downloaded %d archives", err, downloads)
			}
			checkActive(t, html, scenario.wantSHA)
		})
	}
}

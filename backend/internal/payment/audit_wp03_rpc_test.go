package payment

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestRPCProviderExecutableConcurrent(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "backend", "provider")
	if err := os.MkdirAll(filepath.Dir(entry), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entry, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	provider, err := NewRPCProvider(Descriptor{ID: "test-provider", PluginID: "test-plugin"}, dir, "backend/provider")
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 64)
	pathCh := make(chan string, 640)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				command, err := provider.executable()
				if err != nil {
					select {
					case errCh <- err:
					default:
					}
					return
				}
				pathCh <- command
			}
		}()
	}
	wg.Wait()
	close(errCh)
	close(pathCh)
	for err := range errCh {
		t.Fatalf("concurrent executable failed: %v", err)
	}
	var first string
	for command := range pathCh {
		if first == "" {
			first = command
		}
		if command != first {
			t.Fatalf("inconsistent executable path: %q vs %q", first, command)
		}
	}
}

func TestRPCProviderDrainsStderr(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test provider uses a POSIX shell script")
	}
	// Writes ~1MB to stderr before emitting stdout; if stderr is drained only after
	// stdout EOF the child blocks on a full pipe and times out after 30 seconds.
	script := "#!/bin/sh\nhead -c 1048576 /dev/zero | tr '\\000' 'x' >&2\nprintf '%s\\n' '{\"ok\":true}'\n"
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "backend"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backend", "provider"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	provider, err := NewRPCProvider(Descriptor{ID: "test-provider", PluginID: "test-plugin"}, dir, "backend/provider")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err = provider.ValidateConfig(Config{})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("ValidateConfig failed with chatty stderr: %v (elapsed %s)", err, elapsed)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("stderr backpressure stalled call for %s", elapsed)
	}
}

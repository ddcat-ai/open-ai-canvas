package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func releasePackage(t *testing.T, revision string, customize func(map[string]string)) ([]byte, string) {
	t.Helper()
	files := map[string]string{"inspirations/credits.txt": revision}
	var manifest []string
	for _, source := range sources {
		manifest = append(manifest, fmt.Sprintf(`%q:{"count":1,"revision":%q}`, source, revision))
		file := fmt.Sprintf("inspiration-thumbs/%s/item.webp", source)
		files[file] = "RIFF0000WEBP" + revision
		files["inspirations/"+source+".json"] = fmt.Sprintf(`{"source":%q,"revision":%q,"count":1,"entries":[{"image":%q}]}`, source, revision, "/"+file)
	}
	files["inspirations/manifest.json"] = `{"sources":{` + strings.Join(manifest, ",") + `}}`
	if customize != nil {
		customize(files)
	}
	var content bytes.Buffer
	archive := zip.NewWriter(&content)
	for name, data := range files {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return content.Bytes(), fmt.Sprintf("%x", sha256.Sum256(content.Bytes()))
}

func writeFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
}

func runOK(t *testing.T, contents []byte, args ...string) {
	t.Helper()
	if err := run(args, bytes.NewReader(contents)); err != nil {
		t.Fatal(err)
	}
}

func checkActive(t *testing.T, html, digest string) {
	t.Helper()
	name, err := os.Readlink(filepath.Join(html, ".canvas-inspirations/current"))
	if err != nil || name != "releases/"+digest {
		t.Fatalf("current = %q, err = %v, want %s", name, err, digest)
	}
}

func TestBundledPackageAndLegacyVolume(t *testing.T) {
	packPath := "../../web/bootstrap/inspiration-content-v1.zip"
	contents, err := os.ReadFile(packPath)
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(contents))
	html := t.TempDir()
	writeFixture(t, filepath.Join(html, "inspirations/seedance.json"), []byte(`{"source":"seedance","entries":[{"image":"/inspiration-thumbs/seedance/old.webp"}]}`))
	writeFixture(t, filepath.Join(html, "inspiration-thumbs/seedance/old.webp"), []byte("old"))
	writeFixture(t, filepath.Join(html, "inspirations/gallery-pool.json"), []byte("[]"))
	writeFixture(t, filepath.Join(html, "inspiration-thumbs/seedance/personal.webp"), []byte("user addition"))
	writeFixture(t, filepath.Join(html, "inspirations/custom.json"), []byte("{}"))
	runOK(t, nil, "baseline", html, digest, packPath)
	checkActive(t, html, digest)
	for _, removed := range []string{"inspirations/seedance.json", "inspirations/gallery-pool.json", "inspiration-thumbs/seedance/old.webp"} {
		if _, err := os.Stat(filepath.Join(html, removed)); !os.IsNotExist(err) {
			t.Fatalf("legacy file still present: %s (%v)", removed, err)
		}
	}
	for _, kept := range []string{"inspirations/custom.json", "inspiration-thumbs/seedance/personal.webp", ".canvas-inspirations/current/inspirations/seedance.json", ".canvas-inspirations/current/inspirations/credits.txt"} {
		if _, err := os.Stat(filepath.Join(html, kept)); err != nil {
			t.Fatal(err)
		}
	}
	if err := run([]string{"rollback", html}, nil); err == nil {
		t.Fatal("rollback of the first install succeeded")
	}
	checkActive(t, html, digest)
}

func TestImageAndIndependentReleases(t *testing.T) {
	html := t.TempDir()
	first, firstDigest := releasePackage(t, "first", nil)
	second, secondDigest := releasePackage(t, "second", nil)
	selection, selectedDigest := releasePackage(t, "independent", nil)
	next, nextDigest := releasePackage(t, "independent-two", nil)
	bundle := filepath.Join(t.TempDir(), "offline.zip")
	writeFixture(t, bundle, first)
	runOK(t, nil, "baseline", html, firstDigest, bundle)
	writeFixture(t, bundle, second)
	runOK(t, nil, "baseline", html, secondDigest, bundle)
	checkActive(t, html, secondDigest)
	writeFixture(t, bundle, first)
	runOK(t, nil, "baseline", html, firstDigest, bundle)
	checkActive(t, html, firstDigest)
	runOK(t, selection, "install", html, selectedDigest)
	runOK(t, nil, "baseline", html, firstDigest, bundle)
	checkActive(t, html, selectedDigest)
	writeFixture(t, bundle, second)
	runOK(t, nil, "baseline", html, secondDigest, bundle)
	checkActive(t, html, selectedDigest)
	runOK(t, next, "install", html, nextDigest)
	runOK(t, next, "install", html, nextDigest)
	writeFixture(t, bundle, next)
	runOK(t, nil, "baseline", html, nextDigest, bundle)
	writeFixture(t, bundle, first)
	runOK(t, nil, "baseline", html, firstDigest, bundle)
	checkActive(t, html, nextDigest)
	runOK(t, nil, "rollback", html)
	checkActive(t, html, selectedDigest)
	entries, err := os.ReadDir(filepath.Join(html, ".canvas-inspirations/releases"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("retained %d releases: %v", len(entries), err)
	}
}

func TestFailedPackagesKeepCurrent(t *testing.T) {
	html := t.TempDir()
	good, active := releasePackage(t, "good", nil)
	runOK(t, good, "install", html, active)
	for name, modify := range map[string]func(map[string]string){
		"missing source":    func(files map[string]string) { delete(files, "inspirations/youmind.json") },
		"broken catalog":    func(files map[string]string) { files["inspirations/seedance.json"] = "[" },
		"broken references": func(files map[string]string) { delete(files, "inspiration-thumbs/seedance/item.webp") },
		"unexpected file":   func(files map[string]string) { files["inspirations/gallery-pool.json"] = "[]" },
	} {
		t.Run(name, func(t *testing.T) {
			invalid, digest := releasePackage(t, "failure", modify)
			if err := run([]string{"install", html, digest}, bytes.NewReader(invalid)); err == nil {
				t.Fatal("accepted invalid package")
			}
			checkActive(t, html, active)
		})
	}
	if err := run([]string{"install", html, active}, strings.NewReader("incomplete transfer")); err == nil {
		t.Fatal("accepted incorrect digest for existing release")
	}
	checkActive(t, html, active)
}

func TestConcurrentPublicationKeepsServingCurrent(t *testing.T) {
	html := t.TempDir()
	first, firstDigest := releasePackage(t, "first", nil)
	second, secondDigest := releasePackage(t, "second", nil)
	third, thirdDigest := releasePackage(t, "third", nil)
	runOK(t, first, "install", html, firstDigest)
	reader, writer := io.Pipe()
	defer writer.Close()
	defer reader.Close()
	result := make(chan error, 2)
	go func() { result <- run([]string{"install", html, secondDigest}, reader) }()
	middle := len(second) / 2
	if _, err := writer.Write(second[:middle]); err != nil {
		t.Fatal(err)
	}
	go func() { result <- run([]string{"install", html, thirdDigest}, bytes.NewReader(third)) }()
	checkActive(t, html, firstDigest)
	credit, err := os.ReadFile(filepath.Join(html, ".canvas-inspirations/current/inspirations/credits.txt"))
	if err != nil || string(credit) != "first" {
		t.Fatalf("served partial publication %q (%v)", credit, err)
	}
	if _, err := writer.Write(second[middle:]); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	for range 2 {
		if err := <-result; err != nil {
			t.Fatal(err)
		}
	}
	checkActive(t, html, thirdDigest)
	runOK(t, nil, "rollback", html)
	checkActive(t, html, secondDigest)
}

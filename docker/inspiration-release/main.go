package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

const maxPackageBytes = 64 << 20
const maxExpandedBytes = 128 << 20

var (
	digestName = regexp.MustCompile(`^[a-f0-9]{64}$`)
	thumbName  = regexp.MustCompile(`^inspiration-thumbs/(seedance|haohaoxue|youmind)/[A-Za-z0-9_-]+\.webp$`)
	sources    = []string{"seedance", "haohaoxue", "youmind"}
)

type catalogInfo struct {
	Count    int    `json:"count"`
	Revision string `json:"revision"`
}

type catalog struct {
	catalogInfo
	Source  string `json:"source"`
	Entries []struct {
		Image string `json:"image"`
	} `json:"entries"`
}

func loadJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

func checkCatalogs(root string, images map[string]bool) error {
	var manifest struct {
		Sources map[string]catalogInfo `json:"sources"`
	}
	if err := loadJSON(filepath.Join(root, "inspirations/manifest.json"), &manifest); err != nil {
		return err
	}
	for _, source := range sources {
		var pack catalog
		if err := loadJSON(filepath.Join(root, "inspirations", source+".json"), &pack); err != nil {
			return err
		}
		if pack.Source != source || pack.Count == 0 || len(pack.Entries) != pack.Count || pack.Revision == "" || manifest.Sources[source] != pack.catalogInfo {
			return fmt.Errorf("catalog does not match manifest: %s", source)
		}
		for _, entry := range pack.Entries {
			if strings.HasPrefix(entry.Image, "https://") || strings.HasPrefix(entry.Image, "http://") {
				continue
			}
			name := strings.TrimPrefix(entry.Image, "/")
			if _, found := images[name]; !found || !strings.HasPrefix(entry.Image, "/inspiration-thumbs/"+source+"/") {
				return fmt.Errorf("missing or invalid thumbnail: %s", entry.Image)
			}
			images[name] = true
		}
	}
	for name, referenced := range images {
		if !referenced {
			return fmt.Errorf("unreferenced thumbnail: %s", name)
		}
	}
	return nil
}

func extractPackage(contents []byte, output string) error {
	archive, err := zip.NewReader(bytes.NewReader(contents), int64(len(contents)))
	if err != nil {
		return err
	}
	catalogs := map[string]bool{"inspirations/manifest.json": false, "inspirations/credits.txt": false}
	for _, source := range sources {
		catalogs["inspirations/"+source+".json"] = false
	}
	images := make(map[string]bool)
	remaining := uint64(maxExpandedBytes)
	for _, file := range archive.File {
		duplicateCatalog, isCatalog := catalogs[file.Name]
		isThumb := thumbName.MatchString(file.Name)
		_, duplicateThumb := images[file.Name]
		if !file.Mode().IsRegular() || (!isCatalog && !isThumb) || duplicateCatalog || duplicateThumb || file.UncompressedSize64 == 0 || file.UncompressedSize64 > remaining {
			return fmt.Errorf("invalid content package member: %s", file.Name)
		}
		remaining -= file.UncompressedSize64
		stream, err := file.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(stream, int64(file.UncompressedSize64)+1))
		stream.Close()
		if err != nil || uint64(len(data)) != file.UncompressedSize64 {
			return fmt.Errorf("invalid ZIP member data: %s", file.Name)
		}
		if isThumb {
			if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
				return fmt.Errorf("invalid WebP: %s", file.Name)
			}
			images[file.Name] = false
		} else {
			catalogs[file.Name] = true
		}
		path := filepath.Join(output, file.Name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			return err
		}
	}
	for name, found := range catalogs {
		if !found {
			return fmt.Errorf("missing content package member: %s", name)
		}
	}
	return checkCatalogs(output, images)
}

type publication struct {
	root  string
	stage string
}

func (pub publication) prepare(digest string, reader io.Reader) error {
	contents, err := io.ReadAll(io.LimitReader(reader, maxPackageBytes+1))
	if err != nil {
		return err
	}
	if len(contents) > maxPackageBytes || fmt.Sprintf("%x", sha256.Sum256(contents)) != digest {
		return errors.New("content package size or SHA-256 does not match")
	}
	path := filepath.Join(pub.root, "releases", digest)
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return nil
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	candidate := filepath.Join(pub.stage, "candidate")
	if err := extractPackage(contents, candidate); err != nil {
		return err
	}
	return os.Rename(candidate, path)
}

func (pub publication) reference(name string) (string, error) {
	target, err := os.Readlink(filepath.Join(pub.root, name))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	digest, ok := strings.CutPrefix(target, "releases/")
	if !ok || !digestName.MatchString(digest) {
		return "", fmt.Errorf("invalid %s content pointer", name)
	}
	if name != "image-baseline" {
		if info, err := os.Stat(filepath.Join(pub.root, target)); err != nil || !info.IsDir() {
			return "", fmt.Errorf("missing %s content release: %s", name, digest)
		}
	}
	return digest, nil
}

func (pub publication) link(name, digest string) error {
	path := filepath.Join(pub.stage, name)
	if err := os.Symlink("releases/"+digest, path); err != nil {
		return err
	}
	return os.Rename(path, filepath.Join(pub.root, name))
}

func (pub publication) activate(current, next string) error {
	if current == next {
		return nil
	}
	if current != "" {
		if err := pub.link("previous", current); err != nil {
			return err
		}
	}
	return pub.link("current", next)
}

func (pub publication) selectContent(current, next string) error {
	if err := pub.activate(current, next); err != nil {
		return err
	}
	err := os.Remove(filepath.Join(pub.root, "image-baseline"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (pub publication) prune() error {
	current, err := pub.reference("current")
	if err != nil {
		return err
	}
	previous, err := pub.reference("previous")
	if err != nil {
		return err
	}
	releases := filepath.Join(pub.root, "releases")
	entries, err := os.ReadDir(releases)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() && digestName.MatchString(entry.Name()) && entry.Name() != current && entry.Name() != previous {
			if err := os.RemoveAll(filepath.Join(releases, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func removeLegacyFiles(html string) error {
	root, err := os.OpenRoot(html)
	if err != nil {
		return err
	}
	defer root.Close()
	remove := func(name string) error {
		err := root.Remove(name)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, source := range sources {
		filename := "inspirations/" + source + ".json"
		data, err := root.ReadFile(filename)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		var pack catalog
		if json.Unmarshal(data, &pack) != nil || pack.Source != source {
			fmt.Fprintf(os.Stderr, "Keeping unrecognized legacy catalog %s\n", filename)
			continue
		}
		for _, entry := range pack.Entries {
			name := strings.TrimPrefix(entry.Image, "/")
			if thumbName.MatchString(name) && strings.HasPrefix(entry.Image, "/inspiration-thumbs/"+source+"/") {
				if err := remove(name); err != nil {
					return err
				}
			}
		}
		if err := remove(filename); err != nil {
			return err
		}
	}
	if err := remove("inspirations/gallery-pool.json"); err != nil {
		return err
	}
	return remove("inspirations/manifest.json")
}

func (pub publication) publish(args []string, input io.Reader) error {
	current, err := pub.reference("current")
	if err != nil {
		return err
	}
	switch args[0] {
	case "rollback":
		previous, err := pub.reference("previous")
		if err != nil {
			return err
		}
		if previous == "" {
			return errors.New("no previous inspiration content release")
		}
		return pub.selectContent(current, previous)
	case "install":
		if err := pub.prepare(args[2], input); err != nil {
			return err
		}
		return pub.selectContent(current, args[2])
	case "baseline":
		baseline, err := pub.reference("image-baseline")
		if err != nil {
			return err
		}
		digest := args[2]
		if current != "" && current != baseline {
			return removeLegacyFiles(args[1])
		}
		if current != digest {
			file, err := os.Open(args[3])
			if err != nil {
				return err
			}
			defer file.Close()
			if err := pub.prepare(digest, file); err != nil {
				return err
			}
			if err := pub.activate(current, digest); err != nil {
				return err
			}
		}
		if digest != baseline {
			if err := pub.link("image-baseline", digest); err != nil {
				return err
			}
		}
		return removeLegacyFiles(args[1])
	}
	return errors.New("unknown publication command")
}

func run(args []string, input io.Reader) error {
	arity := map[string]int{"rollback": 2, "install": 3, "baseline": 4, "update": 3}
	if len(args) == 0 || arity[args[0]] != len(args) {
		return errors.New("expected rollback <web-root>, install <web-root> <sha256>, baseline <web-root> <sha256> <zip>, or update <web-root> <repository>")
	}
	if args[0] == "update" {
		return updateFromGitHub(args[1], args[2])
	}
	if len(args) > 2 && !digestName.MatchString(args[2]) {
		return errors.New("invalid inspiration package SHA-256")
	}
	root := filepath.Join(args[1], ".canvas-inspirations")
	if err := os.MkdirAll(filepath.Join(root, "releases"), 0755); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(root, "publish.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	stage := filepath.Join(root, ".stage")
	if err := os.RemoveAll(stage); err != nil {
		return err
	}
	if err := os.Mkdir(stage, 0700); err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	pub := publication{root: root, stage: stage}
	if err := pub.publish(args, input); err != nil {
		return err
	}
	return pub.prune()
}

func main() {
	if err := run(os.Args[1:], os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

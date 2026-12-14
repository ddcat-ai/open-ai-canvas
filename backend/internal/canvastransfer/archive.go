package canvastransfer

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
)

func SafePath(name string) bool {
	return name != "" && name != "." && !strings.ContainsAny(name, "\\\x00") && !strings.HasPrefix(name, "/") && path.Clean(name) == name && !strings.HasPrefix(name, "../") && !strings.Contains(name, ":")
}

// WritePortable 逐个流式写入原文件，清单最后写入；读取失败的截断包缺少有效清单，不能导入。
func WritePortable(output io.Writer, snapshot Snapshot, open func(File) (io.ReadCloser, error)) error {
	if err := ValidateSnapshot(snapshot); err != nil {
		return err
	}
	archive := zip.NewWriter(output)
	for index, file := range snapshot.Files {
		reader, err := open(file)
		if err != nil {
			return err
		}
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: file.Path, Method: zip.Store})
		if err != nil {
			reader.Close()
			return err
		}
		digest := sha256.New()
		written, copyErr := io.Copy(io.MultiWriter(entry, digest), io.LimitReader(reader, file.Bytes+1))
		closeErr := reader.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if written != file.Bytes {
			return fmt.Errorf("媒体文件大小已变化")
		}
		snapshot.Files[index].SHA256 = hex.EncodeToString(digest.Sum(nil))
	}
	entry, err := archive.Create(ManifestPath)
	if err != nil {
		return err
	}
	manifest := Manifest{Format: Format, SchemaVersion: SchemaVersion, Mode: "portable", ExportedAt: time.Now().UTC(), Snapshot: &snapshot}
	if err = json.NewEncoder(entry).Encode(manifest); err != nil {
		return err
	}
	return archive.Close()
}

func WriteInternal(output io.Writer, ticket Ticket) error {
	archive := zip.NewWriter(output)
	entry, err := archive.Create(ManifestPath)
	if err != nil {
		return err
	}
	if err = json.NewEncoder(entry).Encode(Manifest{Format: Format, SchemaVersion: SchemaVersion, Mode: "internal", ExportedAt: time.Now().UTC(), Ticket: &ticket}); err != nil {
		return err
	}
	return archive.Close()
}

func ReadArchive(reader io.ReaderAt, size int64) (Manifest, map[string]*zip.File, error) {
	var manifest Manifest
	if size <= 0 || size > MaxArchiveBytes {
		return manifest, nil, fmt.Errorf("ZIP 体积超过限制")
	}
	archive, err := zip.NewReader(reader, size)
	if err != nil {
		return manifest, nil, err
	}
	if len(archive.File) > MaxFiles+1 {
		return manifest, nil, fmt.Errorf("ZIP 文件条目过多")
	}
	entries := map[string]*zip.File{}
	var total uint64
	for _, file := range archive.File {
		if file.FileInfo().IsDir() {
			continue
		}
		if !SafePath(file.Name) || entries[file.Name] != nil {
			return manifest, nil, fmt.Errorf("ZIP 路径无效或重复")
		}
		if file.UncompressedSize64 > uint64(MaxArchiveBytes) {
			return manifest, nil, fmt.Errorf("ZIP 解压体积超过限制")
		}
		total += file.UncompressedSize64
		if total > uint64(MaxArchiveBytes)+MaxMetadataBytes {
			return manifest, nil, fmt.Errorf("ZIP 解压体积超过限制")
		}
		entries[file.Name] = file
	}
	metadata := entries[ManifestPath]
	if metadata == nil {
		return manifest, nil, fmt.Errorf("缺少 transfer.json，旧版包请通过画布导入入口转换")
	}
	if metadata.UncompressedSize64 > MaxMetadataBytes {
		return manifest, nil, fmt.Errorf("清单超过限制")
	}
	stream, err := metadata.Open()
	if err != nil {
		return manifest, nil, err
	}
	defer stream.Close()
	raw, err := io.ReadAll(io.LimitReader(stream, MaxMetadataBytes+1))
	if err != nil {
		return manifest, nil, err
	}
	if len(raw) > MaxMetadataBytes || json.Unmarshal(raw, &manifest) != nil || manifest.Format != Format || manifest.SchemaVersion != SchemaVersion {
		return manifest, nil, fmt.Errorf("不支持的画布迁移格式")
	}
	if manifest.Mode == "internal" {
		if manifest.Ticket == nil || manifest.Snapshot != nil {
			return manifest, nil, fmt.Errorf("站内领取凭证无效")
		}
		return manifest, entries, nil
	}
	if manifest.Mode != "portable" || manifest.Snapshot == nil || manifest.Ticket != nil {
		return manifest, nil, fmt.Errorf("完整包清单无效")
	}
	if err := ValidateSnapshot(*manifest.Snapshot); err != nil {
		return manifest, nil, err
	}
	for _, file := range manifest.Snapshot.Files {
		entry := entries[file.Path]
		if entry == nil || entry.UncompressedSize64 != uint64(file.Bytes) || len(file.SHA256) != 64 {
			return manifest, nil, fmt.Errorf("媒体缺失或清单校验无效：%s", file.Path)
		}
	}
	return manifest, entries, nil
}

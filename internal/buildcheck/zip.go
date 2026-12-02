package buildcheck

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"vyshbuild/internal/httpx"
)

const (
	maxEntries       = 256
	maxExpandedEntry = 2 << 20
	maxExpandedZIP   = 24 << 20
)

func readZIP(data []byte) (map[string][]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("ZIP повреждён или содержит недопустимые пути.")
	}
	if len(reader.File) == 0 || len(reader.File) > maxEntries {
		return nil, fmt.Errorf("В ZIP должно быть от 1 до %d записей.", maxEntries)
	}

	files := make(map[string][]byte)
	paths := make(map[string]bool)
	var expanded uint64
	for _, entry := range reader.File {
		name := strings.TrimSuffix(entry.Name, "/")
		if !validArchivePath(name) {
			return nil, fmt.Errorf("В ZIP есть недопустимый путь.")
		}
		if _, exists := paths[name]; exists {
			return nil, fmt.Errorf("В ZIP повторяется путь %q.", name)
		}
		paths[name] = entry.FileInfo().IsDir()
		if entry.FileInfo().IsDir() {
			if entry.UncompressedSize64 != 0 {
				return nil, fmt.Errorf("У папки %q в ZIP есть содержимое.", name)
			}
			continue
		}
		if !entry.Mode().IsRegular() {
			return nil, fmt.Errorf("В ZIP допустимы только обычные файлы и папки.")
		}
		if entry.UncompressedSize64 > maxExpandedEntry || entry.UncompressedSize64 > maxExpandedZIP-expanded {
			return nil, fmt.Errorf("Превышен лимит распакованных данных ZIP.")
		}

		content, err := readEntry(entry, min(maxExpandedEntry, maxExpandedZIP-expanded))
		if err != nil {
			return nil, fmt.Errorf("Не удалось полностью прочитать запись ZIP %q.", name)
		}
		expanded += uint64(len(content))
		files[name] = content
	}
	for name := range paths {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if isDir, exists := paths[parent]; exists && !isDir {
				return nil, fmt.Errorf("В ZIP файл используется как папка.")
			}
		}
	}
	return files, nil
}

func readEntry(entry *zip.File, limit uint64) ([]byte, error) {
	reader, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return httpx.ReadLimited(reader, int64(limit))
}

func validArchivePath(name string) bool {
	return name != "." && len(name) <= 240 && utf8.ValidString(name) && fs.ValidPath(name) &&
		!strings.ContainsAny(name, "\\:") && strings.IndexFunc(name, unicode.IsControl) == -1
}

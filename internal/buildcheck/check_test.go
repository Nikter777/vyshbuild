package buildcheck

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"vyshbuild/internal/contract"
)

const mainSource = "package main\nfunc main() {}\n"

func TestStandaloneSource(t *testing.T) {
	for _, tt := range []struct {
		name, filename, source, lastCode string
		passed                           bool
	}{
		{"valid", "main.go", mainSource, "entrypoint", true},
		{"library", "lib.go", "package lib\nfunc main() {}", "entrypoint", false},
		{"parameters", "main.go", "package main\nfunc main(n int) {}", "entrypoint", false},
		{"type parameters", "main.go", "package main\nfunc main[T any]() {}", "entrypoint", false},
		{"method", "main.go", "package main\nfunc (X) main() {}", "entrypoint", false},
		{"missing body", "main.go", "package main\nfunc main()", "entrypoint", false},
		{"syntax error", "main.go", "package main\nfunc main( {", "go_syntax", false},
		{"nontext", "main.go", "\x00\xff\x00", "go_syntax", false},
		{"test only", "main_test.go", mainSource, "go_sources", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assertLastCheck(t, Run(tt.filename, []byte(tt.source)), tt.lastCode, tt.passed)
		})
	}
}

func TestZIPLayoutAndSourceChecks(t *testing.T) {
	mod := zipEntry{"go.mod", "module example.com/course\ngo 1.24\n", 0}
	main := zipEntry{"cmd/school/main.go", mainSource, 0}
	for _, tt := range []struct {
		name     string
		entries  []zipEntry
		lastCode string
		passed   bool
	}{
		{"root", []zipEntry{mod, {"main.go", mainSource, 0}}, "entrypoint", true},
		{"cmd and test fixture", []zipEntry{mod, main, {"testdata/broken.go", "bad syntax", 0}}, "entrypoint", true},
		{"wrapper", []zipEntry{{"project/", "", os.ModeDir | 0755},
			{"project/go.mod", mod.content, 0}, {"project/cmd/school/main.go", mainSource, 0}}, "entrypoint", true},
		{"missing module", []zipEntry{main}, "module", false},
		{"bad module", []zipEntry{{"go.mod", "module", 0}, main}, "module", false},
		{"duplicate module declarations", []zipEntry{{"go.mod", "module a\nmodule b", 0}, main}, "module", false},
		{"no sources", []zipEntry{mod, {"main_test.go", mainSource, 0}}, "go_sources", false},
		{"unsupported entry location", []zipEntry{mod, {"extra/main.go", mainSource, 0}}, "entrypoint", false},
		{"bad secondary file", []zipEntry{mod, main, {"helper/helper.go", "package helper\nfunc (", 0}}, "go_syntax", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assertLastCheck(t, Run("work.ZIP", makeZIP(t, tt.entries)), tt.lastCode, tt.passed)
		})
	}
}

func TestZIPRejectsUnsafeOrCorruptEntries(t *testing.T) {
	for _, tt := range []struct {
		name    string
		entries []zipEntry
	}{
		{"empty", nil},
		{"parent path", []zipEntry{{"../main.go", mainSource, 0}}},
		{"absolute path", []zipEntry{{"/main.go", mainSource, 0}}},
		{"backslash", []zipEntry{{"project\\main.go", mainSource, 0}}},
		{"drive path", []zipEntry{{"C:/main.go", mainSource, 0}}},
		{"symlink", []zipEntry{{"main.go", "real.go", os.ModeSymlink | 0777}}},
		{"duplicate", []zipEntry{{"main.go", mainSource, 0}, {"main.go", mainSource, 0}}},
		{"not a directory", []zipEntry{{"cmd", "", 0}, {"cmd/main.go", mainSource, 0}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assertLastCheck(t, Run("work.zip", makeZIP(t, tt.entries)), "archive", false)
		})
	}

	assertLastCheck(t, Run("work.zip", []byte("incorrect archive")), "archive", false)
	const payload = "unique file payload for CRC check"
	corrupt := makeZIP(t, []zipEntry{{"data.txt", payload, 0}})
	i := bytes.Index(corrupt, []byte(payload))
	if i < 0 {
		t.Fatal("test ZIP must store the payload without compression")
	}
	corrupt[i] ^= 1
	assertLastCheck(t, Run("work.zip", corrupt), "archive", false)
}

func TestZIPRejectsExpansionLimits(t *testing.T) {
	var entries []zipEntry
	for i := 0; i < maxEntries+1; i++ {
		entries = append(entries, zipEntry{fmt.Sprintf("file-%d", i), "", 0})
	}
	assertLastCheck(t, Run("large.zip", makeZIP(t, entries)), "archive", false)
	assertLastCheck(t, Run("large.zip", makeZIP(t, []zipEntry{{"large", strings.Repeat("x", maxExpandedEntry+1), 0}})), "archive", false)

	entries = nil
	payload := strings.Repeat("x", maxExpandedEntry)
	for i := 0; i <= maxExpandedZIP/maxExpandedEntry; i++ {
		entries = append(entries, zipEntry{fmt.Sprintf("file-%d", i), payload, 0})
	}
	assertLastCheck(t, Run("large.zip", makeZIP(t, entries)), "archive", false)
}

type zipEntry struct {
	name, content string
	mode          os.FileMode
}

func makeZIP(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Store}
		if len(entry.content) > 4096 {
			header.Method = zip.Deflate
		}
		if entry.mode != 0 {
			header.SetMode(entry.mode)
		}
		file, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(entry.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func assertLastCheck(t *testing.T, checks []contract.Check, code string, passed bool) {
	t.Helper()
	if len(checks) == 0 || checks[len(checks)-1].Code != code || checks[len(checks)-1].Passed != passed {
		t.Fatalf("checks = %+v, expected last %q with passed=%t", checks, code, passed)
	}
}

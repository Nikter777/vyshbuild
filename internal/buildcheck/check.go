package buildcheck

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"vyshbuild/internal/contract"
)

func Run(filename string, data []byte) []contract.Check {
	if strings.EqualFold(path.Ext(filename), ".zip") {
		return checkZIP(data)
	}
	if !isSource(filename) {
		return checkSources(nil)
	}
	return checkSources(map[string][]byte{filename: data})
}

func checkZIP(data []byte) []contract.Check {
	files, err := readZIP(data)
	if err != nil {
		return []contract.Check{result("archive", false, err.Error())}
	}
	checks := []contract.Check{result("archive", true, "ZIP прочитан полностью, структура и контрольные суммы проверены.")}
	root, ok := moduleRoot(files)
	if !ok || !validModule(files[root+"go.mod"]) {
		return append(checks, result("module", false, "Нужен go.mod с корректной директивой module в корне ZIP или в единственной папке проекта."))
	}
	checks = append(checks, result("module", true, "Найдена директива module в "+root+"go.mod."))

	sources := make(map[string][]byte)
	for name, content := range files {
		name = strings.TrimPrefix(name, root)
		if isSource(name) {
			sources[name] = content
		}
	}
	return append(checks, checkSources(sources)...)
}

func moduleRoot(files map[string][]byte) (string, bool) {
	if _, ok := files["go.mod"]; ok {
		return "", true
	}
	var root string
	for name := range files {
		first, _, nested := strings.Cut(name, "/")
		if !nested || (root != "" && root != first) {
			return "", false
		}
		root = first
	}
	if root == "" {
		return "", false
	}
	return root + "/", true
}

func validModule(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	found := false
	for _, line := range strings.Split(string(data), "\n") {
		line, _, _ = strings.Cut(line, "//")
		parts := strings.Fields(line)
		if len(parts) == 0 || parts[0] != "module" {
			continue
		}
		if found || len(parts) != 2 || parts[1] == "." || !fs.ValidPath(parts[1]) ||
			strings.ContainsAny(parts[1], "\\:\"'") {
			return false
		}
		found = true
	}
	return found
}

func isSource(name string) bool {
	if !strings.EqualFold(path.Ext(name), ".go") || strings.HasSuffix(strings.ToLower(name), "_test.go") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") || part == "vendor" || part == "testdata" {
			return false
		}
	}
	return true
}

func checkSources(sources map[string][]byte) []contract.Check {
	if len(sources) == 0 {
		return []contract.Check{result("go_sources", false, "В проекте нет рабочих файлов .go.")}
	}
	names := make([]string, 0, len(sources))
	for name := range sources {
		names = append(names, name)
	}
	sort.Strings(names)

	entry := ""
	for _, name := range names {
		file, err := parser.ParseFile(token.NewFileSet(), name, sources[name], parser.AllErrors|parser.SkipObjectResolution)
		if err != nil {
			if list, ok := err.(scanner.ErrorList); ok && len(list) > 0 {
				err = list[0]
			}
			return []contract.Check{result("go_syntax", false, err.Error())}
		}
		if entry == "" && entryDirectory(name) && hasMain(file) {
			entry = name
		}
	}

	checks := []contract.Check{result("go_syntax", true, fmt.Sprintf("Синтаксис проверен, файлов Go: %d.", len(names)))}
	if entry == "" {
		return append(checks, result("entrypoint", false, "Нужна функция main() в package main, в корне проекта или в cmd/<имя>."))
	}
	return append(checks, result("entrypoint", true, "Точка входа найдена в "+entry+"."))
}

func entryDirectory(name string) bool {
	dir := path.Dir(name)
	return dir == "." || (path.Dir(dir) == "cmd")
}

func hasMain(file *ast.File) bool {
	if file.Name.Name != "main" {
		return false
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Recv == nil && fn.Name.Name == "main" && fn.Body != nil &&
			fn.Type.TypeParams.NumFields() == 0 && fn.Type.Params.NumFields() == 0 && fn.Type.Results.NumFields() == 0 {
			return true
		}
	}
	return false
}

func result(code string, passed bool, message string) contract.Check {
	const maxMessageRunes = 300
	if utf8.RuneCountInString(message) > maxMessageRunes {
		message = string([]rune(message)[:maxMessageRunes]) + "…"
	}
	return contract.Check{Code: code, Passed: passed, Message: message}
}

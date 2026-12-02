package gateway_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"vyshbuild/internal/analyze"
	"vyshbuild/internal/contract"
	"vyshbuild/internal/gateway"
	"vyshbuild/internal/httpx"
	"vyshbuild/internal/store"
	"vyshbuild/internal/storeapi"
)

const validSource = "package main\nfunc main() {}\n"

func TestSubmissionFlowAndAssignmentReports(t *testing.T) {
	storeServer := startStore(t)
	analyzer := startAnalyze(t, storeServer.URL)
	server := startGateway(t, storeServer.URL, analyzer.URL, time.Second)

	first := send(t, server, submission(t, "a", "hw3", "<b>project.go", validSource), http.StatusCreated)
	passed := decode[contract.Report](t, first.Body)
	id := passed.Submission.ID
	if !contract.ValidArtifactID(id) || !passed.Success || passed.Status != "passed" ||
		passed.Submission.StudentID != "a" || passed.Submission.AssignmentID != "hw3" ||
		passed.Submission.SizeBytes != len(validSource) || passed.Submission.SubmittedAt.IsZero() ||
		passed.AnalyzedAt.Before(passed.Submission.SubmittedAt) {
		t.Fatalf("invalid report: %+v", passed)
	}
	route := "/submissions/" + id
	if first.Header().Get("Location") != route {
		t.Fatal("missing submission location")
	}

	failed := send(t, server, submission(t, "b", "hw3", "project.zip", "broken"), http.StatusCreated)
	report := decode[contract.Report](t, failed.Body)
	if report.Success || report.Status != "failed" || report.Checks[0].Code != "archive" {
		t.Fatalf("invalid damaged ZIP report: %+v", report)
	}
	send(t, server, submission(t, "a", "hw4", "main.go", validSource), http.StatusCreated)
	summary := get(t, server, "/assignments/hw3/reports?download=1", http.StatusOK)
	list := decode[contract.AssignmentReports](t, summary.Body)
	if list.AssignmentID != "hw3" || list.Summary.Total != 2 || list.Summary.Passed != 1 ||
		list.Summary.Failed != 1 || list.Summary.SuccessRate == nil || *list.Summary.SuccessRate != .5 ||
		len(list.Reports) != 2 || list.Reports[0].Submission.StudentID != "b" ||
		summary.Header().Get("Content-Disposition") != "attachment; filename=hw3-reports.json" {
		t.Fatalf("invalid summary: %+v", list)
	}
	emptySummary := get(t, server, "/assignments/empty/reports", http.StatusOK)
	empty := decode[contract.AssignmentReports](t, emptySummary.Body)
	if empty.Summary.Total != 0 || empty.Summary.SuccessRate != nil || empty.Reports == nil || len(empty.Reports) != 0 {
		t.Fatalf("invalid empty summary: %+v", empty)
	}

	metadata := get(t, server, route, http.StatusOK)
	if actual := decode[contract.Artifact](t, metadata.Body); actual != passed.Submission {
		t.Fatalf("metadata = %+v", actual)
	}
	attachment := get(t, server, route+"/artifact", http.StatusOK)
	kind, params, err := mime.ParseMediaType(attachment.Header().Get("Content-Disposition"))
	if err != nil || kind != "attachment" || params["filename"] != "<b>project.go" ||
		attachment.Body.String() != validSource {
		t.Fatalf("invalid attachment: %v %s", err, attachment.Body)
	}
	reportResponse := get(t, server, route+"/report", http.StatusOK)
	if r := decode[contract.Report](t, reportResponse.Body); r.AnalyzedAt != passed.AnalyzedAt || !r.Success {
		t.Fatalf("wrong persisted report: %+v", r)
	}
	page := get(t, server, route+"/view", http.StatusOK)
	if !strings.Contains(page.Body.String(), "&lt;b&gt;project.go") ||
		strings.Contains(page.Body.String(), "<b>project.go") ||
		!strings.Contains(page.Body.String(), "Проверка пройдена") ||
		page.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("invalid HTML report: %s", page.Body)
	}
}

func TestPartialFailureAndRetryAfterAnalyzeRecovers(t *testing.T) {
	fileStore := startStore(t)
	analyzer := startAnalyze(t, fileStore.URL)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpx.Error(http.StatusServiceUnavailable, "analyze_busy", "Повторите запрос.").Write(w)
	}))
	t.Cleanup(proxy.Close)
	server := startGateway(t, fileStore.URL, proxy.URL, time.Second)

	partial := send(t, server, submission(t, "a", "hw3", "main.go", validSource), http.StatusServiceUnavailable)
	p := decode[httpx.Problem](t, partial.Body)
	if p.Code != "analyze_busy" || p.Service != "analyze" || !contract.ValidArtifactID(p.SubmissionID) {
		t.Fatalf("invalid partial failure: %+v", p)
	}
	path := "/submissions/" + p.SubmissionID
	if partial.Header().Get("Location") != path {
		t.Fatal("missing recovery location")
	}
	get(t, server, path, http.StatusOK)
	server.Close()
	server = startGateway(t, fileStore.URL, analyzer.URL, time.Second)
	get(t, server, path+"/report", http.StatusNotFound)

	const retries = 6
	var wg sync.WaitGroup
	for i := 0; i < retries; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := server.Client().Post(server.URL+path+"/analysis", "", nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusServiceUnavailable {
				t.Errorf("concurrent retry status %d", resp.StatusCode)
			}
		}()
	}
	wg.Wait()
	first := send(t, server, httptest.NewRequest(http.MethodPost, path+"/analysis", nil), http.StatusOK)
	second := send(t, server, httptest.NewRequest(http.MethodPost, path+"/analysis", nil), http.StatusOK)
	if !bytes.Equal(first.Body.Bytes(), second.Body.Bytes()) {
		t.Fatal("retry changed the saved report")
	}
	result := decode[contract.Report](t, first.Body)
	if !result.Success || result.Submission.ID != p.SubmissionID {
		t.Fatalf("retry returned the wrong submission: %+v", result)
	}

	fileStore.Close()
	degraded := send(t, server, submission(t, "a", "hw3", "main.go", validSource), http.StatusServiceUnavailable)
	outage := decode[httpx.Problem](t, degraded.Body)
	if outage.Service != "store" || outage.SubmissionID != "" {
		t.Fatalf("wrong Store outage: %+v", outage)
	}
	get(t, server, path+"/report", http.StatusOK)
	get(t, server, path+"/artifact", http.StatusServiceUnavailable)
}

func TestGatewayUpstreamTimeoutAndMalformedResponse(t *testing.T) {
	storeServer := startStore(t)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	}))
	t.Cleanup(slow.Close)
	server := startGateway(t, storeServer.URL, slow.URL, 60*time.Millisecond)
	timeout := send(t, server, submission(t, "a", "hw3", "main.go", validSource), http.StatusGatewayTimeout)
	p := decode[httpx.Problem](t, timeout.Body)
	if p.Code != "upstream_timeout" || p.Service != "analyze" || !contract.ValidArtifactID(p.SubmissionID) {
		t.Fatalf("wrong timeout: %+v", p)
	}

	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "{")
	}))
	t.Cleanup(broken.Close)
	server = startGateway(t, storeServer.URL, broken.URL, time.Second)
	result := send(t, server, submission(t, "a", "hw3", "main.go", validSource), http.StatusBadGateway)
	p = decode[httpx.Problem](t, result.Body)
	if p.Code != "invalid_upstream_response" || p.Service != "analyze" || !contract.ValidArtifactID(p.SubmissionID) {
		t.Fatalf("wrong upstream error: %+v", p)
	}
}

func TestUploadValidationBeforeNetwork(t *testing.T) {
	server := startGateway(t, "http://127.0.0.1:1", "http://127.0.0.1:1", time.Second)
	for _, tt := range []struct {
		name, student, filename, data, code string
		status                              int
	}{
		{"empty", "s", "a.go", "", "empty_file", 400},
		{"bad student", "../s", "a.go", validSource, "invalid_identity", 400},
		{"missing student", "", "a.go", validSource, "invalid_identity", 400},
		{"long student", strings.Repeat("s", 65), "a.go", validSource, "invalid_identity", 400},
		{"unsafe filename", "s", "../a.go", validSource, "invalid_filename", 400},
		{"absent file", "s", "", "", "missing_file", 400},
		{"unsupported", "s", "a.txt", validSource, "unsupported_file", 415},
		{"large", "s", "a.go", strings.Repeat("x", contract.MaxUpload+1), "upload_too_large", 413},
	} {
		t.Run(tt.name, func(t *testing.T) {
			response := send(t, server, submission(t, tt.student, "hw3", tt.filename, tt.data), tt.status)
			if p := decode[httpx.Problem](t, response.Body); p.Code != tt.code {
				t.Fatalf("expected %s, got %+v", tt.code, p)
			}
		})
	}
	response := send(t, server, httptest.NewRequest(http.MethodPost, "/submissions", strings.NewReader("json")), http.StatusUnsupportedMediaType)
	if p := decode[httpx.Problem](t, response.Body); p.Code != "expected_multipart" {
		t.Fatalf("invalid media type: %+v", p)
	}
	duplicate := multipartRequest(t, [][2]string{{"student_id", "s"}, {"student_id", "t"}}, "", "")
	response = send(t, server, duplicate, http.StatusBadRequest)
	if p := decode[httpx.Problem](t, response.Body); p.Code != "invalid_multipart" {
		t.Fatalf("expected duplicate rejection: %+v", p)
	}
	response = get(t, server, "/submissions/%2e%2e%2fetc/report", http.StatusBadRequest)
	if p := decode[httpx.Problem](t, response.Body); p.Code != "invalid_submission_id" {
		t.Fatalf("invalid ID route: %+v", p)
	}
	response = get(t, server, "/submissions", http.StatusMethodNotAllowed)
	if response.Header().Get("Allow") != "POST" {
		t.Fatal("missing Allow header")
	}
	get(t, server, "/unknown", http.StatusNotFound)
}

func startStore(t *testing.T) *httptest.Server {
	t.Helper()
	s, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(s.Handler())
	t.Cleanup(server.Close)
	return server
}

func startAnalyze(t *testing.T, storeURL string) *httptest.Server {
	t.Helper()
	a, err := analyze.New(t.TempDir(), storeapi.New(storeURL, time.Second))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a.Handler())
	t.Cleanup(server.Close)
	return server
}

func startGateway(t *testing.T, storeURL, analyzeURL string, limit time.Duration) *httptest.Server {
	t.Helper()
	s := gateway.New(storeapi.New(storeURL, time.Second), httpx.NewClient(analyzeURL, "analyze", limit))
	server := httptest.NewServer(s.Handler())
	t.Cleanup(server.Close)
	return server
}

func submission(t *testing.T, student, assignment, filename, source string) *http.Request {
	t.Helper()
	return multipartRequest(t, [][2]string{{"student_id", student}, {"assignment_id", assignment}}, filename, source)
}

func multipartRequest(t *testing.T, fields [][2]string, filename, source string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, field := range fields {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	if filename != "" {
		file, err := writer.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, source); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/submissions", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func get(t *testing.T, server *httptest.Server, path string, status int) *response {
	t.Helper()
	return send(t, server, httptest.NewRequest(http.MethodGet, path, nil), status)
}

func send(t *testing.T, server *httptest.Server, req *http.Request, status int) *response {
	t.Helper()
	r, err := http.NewRequest(req.Method, server.URL+req.URL.RequestURI(), req.Body)
	if err != nil {
		t.Fatal(err)
	}
	r.ContentLength = req.ContentLength
	r.Header = req.Header
	resp, err := server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != status {
		t.Fatalf("%s %s = %d, expected %d: %.500s", req.Method, req.URL, resp.StatusCode, status, data)
	}
	return &response{Body: bytes.NewBuffer(data), header: resp.Header}
}

type response struct {
	Body   *bytes.Buffer
	header http.Header
}

func (r response) Header() http.Header { return r.header }

func decode[T any](t *testing.T, body *bytes.Buffer) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(body.Bytes(), &value); err != nil {
		t.Fatalf("decode response: %v: %.500s", err, body)
	}
	return value
}

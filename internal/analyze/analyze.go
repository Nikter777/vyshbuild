package analyze

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"vyshbuild/internal/buildcheck"
	"vyshbuild/internal/contract"
	"vyshbuild/internal/httpx"
)

type Analyze struct {
	store   *httpx.Client
	reports reports
	slots   chan struct{}
}

func New(dir string, store *httpx.Client) (*Analyze, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return &Analyze{store: store, reports: reports{dir: dir}, slots: make(chan struct{}, 4)}, nil
}

func (a *Analyze) Handler() http.Handler {
	return httpx.Routes(
		httpx.Route{Method: http.MethodPost, Pattern: "/analysis/{id}", Handle: a.analyze},
		httpx.Route{Method: http.MethodGet, Pattern: "/reports/{id}", Handle: a.report},
		httpx.Route{Method: http.MethodGet, Pattern: "/assignments/{id}/reports", Handle: a.assignment},
	)
}

func (a *Analyze) analyze(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validID(w, id) {
		return
	}
	report, err := a.reports.get(id)
	if err == nil {
		httpx.JSON(w, http.StatusOK, report)
		return
	}
	if !errors.Is(err, os.ErrNotExist) {
		reportReadError(w, err)
		return
	}

	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		httpx.Error(http.StatusServiceUnavailable, "analyze_busy", "Все места проверки заняты. Повторите запрос.").Write(w)
		return
	}

	artifact, data, problem := a.fetchArtifact(r.Context(), id)
	if problem != nil {
		problem.Write(w)
		return
	}
	checks := buildcheck.Run(artifact.Filename, data)
	report = contract.Report{Submission: artifact, Status: "passed", Success: true,
		AnalyzedAt: time.Now().UTC(), Checks: checks}
	for _, check := range checks {
		if !check.Passed {
			report.Status = "failed"
			report.Success = false
			break
		}
	}
	report, err = a.reports.save(report)
	if err != nil {
		httpx.Internal(w, "report_write_failed", "Не удалось сохранить отчёт.", err)
		return
	}
	httpx.JSON(w, http.StatusOK, report)
}

func (a *Analyze) fetchArtifact(ctx context.Context, id string) (contract.Artifact, []byte, *httpx.Problem) {
	artifact, problem := httpx.CallJSON[contract.Artifact](ctx, a.store, http.MethodGet, "/artifacts/"+id, nil)
	if problem != nil {
		return artifact, nil, problem
	}
	if artifact.ID != id || artifact.SizeBytes < 1 || artifact.SizeBytes > contract.MaxUpload ||
		!contract.ValidFilename(artifact.Filename) || !contract.SupportedFilename(artifact.Filename) ||
		!contract.ValidExternalID(artifact.StudentID) || !contract.ValidExternalID(artifact.AssignmentID) ||
		artifact.SubmittedAt.IsZero() {
		return artifact, nil, invalidArtifact()
	}
	data, problem := a.store.Call(ctx, http.MethodGet, "/artifacts/"+id+"/content", nil)
	if problem == nil && len(data) != artifact.SizeBytes {
		problem = invalidArtifact()
	}
	return artifact, data, problem
}

func invalidArtifact() *httpx.Problem {
	p := httpx.Error(http.StatusBadGateway, "invalid_artifact", "Store вернул несогласованные данные артефакта.")
	p.Service = "store"
	return p
}

func (a *Analyze) report(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validID(w, id) {
		return
	}
	report, err := a.reports.get(id)
	switch {
	case errors.Is(err, os.ErrNotExist):
		httpx.Error(http.StatusNotFound, "report_not_found", "Отчёт по этой сдаче ещё не сохранён.").Write(w)
	case err != nil:
		reportReadError(w, err)
	default:
		httpx.JSON(w, http.StatusOK, report)
	}
}

func (a *Analyze) assignment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !contract.ValidExternalID(id) {
		httpx.Error(http.StatusBadRequest, "invalid_assignment_id", "Некорректный идентификатор задания.").Write(w)
		return
	}
	result, err := a.reports.assignment(id)
	if err != nil {
		reportReadError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

func validID(w http.ResponseWriter, id string) bool {
	if !contract.ValidArtifactID(id) {
		httpx.Error(http.StatusBadRequest, "invalid_submission_id", "Некорректный идентификатор сдачи.").Write(w)
		return false
	}
	return true
}

func reportReadError(w http.ResponseWriter, err error) {
	httpx.Internal(w, "report_read_failed", "Не удалось прочитать отчёты.", err)
}

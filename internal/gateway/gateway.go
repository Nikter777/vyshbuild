package gateway

import (
	"bytes"
	"context"
	"mime"
	"net/http"
	"net/url"

	"vyshbuild/internal/contract"
	"vyshbuild/internal/httpx"
)

type Gateway struct {
	store   *httpx.Client
	analyze *httpx.Client
}

func New(store, analyze *httpx.Client) *Gateway {
	return &Gateway{store: store, analyze: analyze}
}

func (g *Gateway) Handler() http.Handler {
	return httpx.Routes(
		httpx.Route{Method: http.MethodPost, Pattern: "/submissions", Handle: g.submit},
		httpx.Route{Method: http.MethodGet, Pattern: "/submissions/{id}", Handle: g.submission},
		httpx.Route{Method: http.MethodGet, Pattern: "/submissions/{id}/artifact", Handle: g.artifact},
		httpx.Route{Method: http.MethodGet, Pattern: "/submissions/{id}/report", Handle: g.report},
		httpx.Route{Method: http.MethodPost, Pattern: "/submissions/{id}/analysis", Handle: g.retry},
		httpx.Route{Method: http.MethodGet, Pattern: "/submissions/{id}/view", Handle: g.view},
		httpx.Route{Method: http.MethodGet, Pattern: "/assignments/{id}/reports", Handle: g.assignment},
	)
}

type outcome struct {
	contract.Report
	ReportURL string `json:"report_url"`
	ViewURL   string `json:"view_url"`
}

func (g *Gateway) submit(w http.ResponseWriter, r *http.Request) {
	u, problem := readUpload(w, r)
	if problem != nil {
		problem.Write(w)
		return
	}
	query := url.Values{"student_id": {u.studentID}, "assignment_id": {u.assignmentID}, "filename": {u.filename}}
	artifact, problem := httpx.CallJSON[contract.Artifact](r.Context(), g.store, http.MethodPost,
		"/artifacts?"+query.Encode(), bytes.NewReader(u.data))
	if problem != nil {
		problem.Write(w)
		return
	}
	if !contract.ValidArtifactID(artifact.ID) {
		p := httpx.Error(http.StatusBadGateway, "invalid_upstream_response", "Store вернул некорректный идентификатор артефакта.")
		p.Service = "store"
		p.Write(w)
		return
	}
	w.Header().Set("Location", "/submissions/"+artifact.ID)
	g.runAnalysis(w, r, artifact.ID, http.StatusCreated)
}

func (g *Gateway) retry(w http.ResponseWriter, r *http.Request) {
	if id := submissionID(w, r); id != "" {
		g.runAnalysis(w, r, id, http.StatusOK)
	}
}

func (g *Gateway) runAnalysis(w http.ResponseWriter, r *http.Request, id string, status int) {
	report, problem := httpx.CallJSON[contract.Report](r.Context(), g.analyze, http.MethodPost, "/analysis/"+id, nil)
	if problem != nil {
		problem.SubmissionID = id
		problem.Write(w)
		return
	}
	base := "/submissions/" + id
	httpx.JSON(w, status, outcome{Report: report, ReportURL: base + "/report", ViewURL: base + "/view"})
}

func (g *Gateway) submission(w http.ResponseWriter, r *http.Request) {
	id := submissionID(w, r)
	if id == "" {
		return
	}
	artifact, problem := g.metadata(r.Context(), id)
	if problem != nil {
		problem.Write(w)
		return
	}
	httpx.JSON(w, http.StatusOK, artifact)
}

func (g *Gateway) artifact(w http.ResponseWriter, r *http.Request) {
	id := submissionID(w, r)
	if id == "" {
		return
	}
	artifact, problem := g.metadata(r.Context(), id)
	if problem != nil {
		problem.Write(w)
		return
	}
	data, problem := g.store.Call(r.Context(), http.MethodGet, "/artifacts/"+id+"/content", nil)
	if problem != nil {
		problem.Write(w)
		return
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": artifact.Filename}))
	httpx.Bytes(w, http.StatusOK, "application/octet-stream", data)
}

func (g *Gateway) metadata(ctx context.Context, id string) (contract.Artifact, *httpx.Problem) {
	return httpx.CallJSON[contract.Artifact](ctx, g.store, http.MethodGet, "/artifacts/"+id, nil)
}

func (g *Gateway) report(w http.ResponseWriter, r *http.Request) {
	id := submissionID(w, r)
	if id == "" {
		return
	}
	report, problem := g.getReport(r.Context(), id)
	if problem != nil {
		problem.Write(w)
		return
	}
	httpx.JSON(w, http.StatusOK, report)
}

func (g *Gateway) getReport(ctx context.Context, id string) (contract.Report, *httpx.Problem) {
	return httpx.CallJSON[contract.Report](ctx, g.analyze, http.MethodGet, "/reports/"+id, nil)
}

func (g *Gateway) assignment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !contract.ValidExternalID(id) {
		httpx.Error(http.StatusBadRequest, "invalid_assignment_id", "Некорректный идентификатор задания.").Write(w)
		return
	}
	report, problem := httpx.CallJSON[contract.AssignmentReports](r.Context(), g.analyze, http.MethodGet, "/assignments/"+id+"/reports", nil)
	if problem != nil {
		problem.Write(w)
		return
	}
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": id + "-reports.json"}))
	}
	httpx.JSON(w, http.StatusOK, report)
}

func submissionID(w http.ResponseWriter, r *http.Request) string {
	id := r.PathValue("id")
	if !contract.ValidArtifactID(id) {
		httpx.Error(http.StatusBadRequest, "invalid_submission_id", "Некорректный идентификатор сдачи.").Write(w)
		return ""
	}
	return id
}

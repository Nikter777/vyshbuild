package gateway

import (
	"bytes"
	"embed"
	"html/template"
	"net/http"

	"vyshbuild/internal/httpx"
)

//go:embed report.html
var views embed.FS

var reportPage = template.Must(template.ParseFS(views, "report.html"))

func (g *Gateway) view(w http.ResponseWriter, r *http.Request) {
	id := submissionID(w, r)
	if id == "" {
		return
	}
	report, problem := g.getReport(r.Context(), id)
	if problem != nil {
		problem.Write(w)
		return
	}
	var body bytes.Buffer
	if err := reportPage.Execute(&body, report); err != nil {
		httpx.Internal(w, "view_failed", "Не удалось отобразить отчёт.", err)
		return
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	httpx.Bytes(w, http.StatusOK, "text/html; charset=utf-8", body.Bytes())
}

package storeapi

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"time"

	"vyshbuild/internal/contract"
	"vyshbuild/internal/httpx"
)

type Client struct{ http *httpx.Client }

func New(baseURL string, timeout time.Duration) *Client {
	return &Client{http: httpx.NewClient(baseURL, "store", timeout)}
}

func (c *Client) Save(ctx context.Context, student, assignment, filename string, data []byte) (contract.Artifact, *httpx.Problem) {
	query := url.Values{"student_id": {student}, "assignment_id": {assignment}, "filename": {filename}}
	artifact, problem := httpx.CallJSON[contract.Artifact](ctx, c.http, http.MethodPost, "/artifacts?"+query.Encode(), bytes.NewReader(data))
	if problem == nil && (!artifact.Valid() || artifact.StudentID != student || artifact.AssignmentID != assignment ||
		artifact.Filename != filename || artifact.SizeBytes != len(data)) {
		problem = c.invalidMetadata()
	}
	return artifact, problem
}

func (c *Client) Metadata(ctx context.Context, id string) (contract.Artifact, *httpx.Problem) {
	artifact, problem := httpx.CallJSON[contract.Artifact](ctx, c.http, http.MethodGet, "/artifacts/"+id, nil)
	if problem == nil && (artifact.ID != id || !artifact.Valid()) {
		problem = c.invalidMetadata()
	}
	return artifact, problem
}

func (c *Client) Content(ctx context.Context, artifact contract.Artifact) ([]byte, *httpx.Problem) {
	data, problem := c.http.Call(ctx, http.MethodGet, "/artifacts/"+artifact.ID+"/content", nil)
	if problem == nil && len(data) != artifact.SizeBytes {
		problem = c.http.InvalidResponse("Размер файла не совпадает с метаданными Store.")
	}
	return data, problem
}

func (c *Client) invalidMetadata() *httpx.Problem {
	return c.http.InvalidResponse("Store вернул несогласованные метаданные артефакта.")
}

package contract

import (
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxUpload  = 8 << 20
	MaxRequest = MaxUpload + 64<<10
)

var (
	externalID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	artifactID = regexp.MustCompile(`^[a-f0-9]{32}$`)
)

func ValidExternalID(id string) bool { return externalID.MatchString(id) }
func ValidArtifactID(id string) bool { return artifactID.MatchString(id) }

func ValidFilename(name string) bool {
	return name != "" && len(name) <= 200 && utf8.ValidString(name) &&
		!strings.ContainsAny(name, "/\\:") && strings.IndexFunc(name, unicode.IsControl) == -1
}

func SupportedFilename(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".go" || ext == ".zip"
}

type Artifact struct {
	ID           string    `json:"id"`
	StudentID    string    `json:"student_id"`
	AssignmentID string    `json:"assignment_id"`
	Filename     string    `json:"filename"`
	SizeBytes    int       `json:"size_bytes"`
	SubmittedAt  time.Time `json:"submitted_at"`
}

func (a Artifact) Valid() bool {
	return ValidArtifactID(a.ID) && ValidExternalID(a.StudentID) && ValidExternalID(a.AssignmentID) &&
		ValidFilename(a.Filename) && SupportedFilename(a.Filename) &&
		a.SizeBytes > 0 && a.SizeBytes <= MaxUpload && !a.SubmittedAt.IsZero()
}

type Check struct {
	Code    string `json:"code"`
	Passed  bool   `json:"passed"`
	Message string `json:"message"`
}

type Report struct {
	Submission Artifact  `json:"submission"`
	Status     string    `json:"status"`
	Success    bool      `json:"success"`
	AnalyzedAt time.Time `json:"analyzed_at"`
	Checks     []Check   `json:"checks"`
}

func (r Report) ValidFor(id string) bool {
	if !r.Submission.Valid() || r.Submission.ID != id || r.AnalyzedAt.IsZero() || len(r.Checks) == 0 {
		return false
	}
	if r.Success {
		return r.Status == "passed"
	}
	return r.Status == "failed"
}

type Summary struct {
	Total       int      `json:"total"`
	Passed      int      `json:"passed"`
	Failed      int      `json:"failed"`
	SuccessRate *float64 `json:"success_rate"`
}

type AssignmentReports struct {
	AssignmentID string   `json:"assignment_id"`
	Summary      Summary  `json:"summary"`
	Reports      []Report `json:"reports"`
}

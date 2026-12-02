package analyze

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"vyshbuild/internal/contract"
)

type reports struct {
	dir string
}

func (r reports) get(id string) (contract.Report, error) {
	var report contract.Report
	data, err := os.ReadFile(r.path(id))
	if err != nil {
		return report, err
	}
	err = json.Unmarshal(data, &report)
	return report, err
}

func (r reports) save(report contract.Report) (contract.Report, error) {
	file, err := os.CreateTemp(r.dir, ".incoming-")
	if err != nil {
		return report, err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(report)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return report, err
	}
	err = os.Link(file.Name(), r.path(report.Submission.ID))
	if errors.Is(err, os.ErrExist) {
		return r.get(report.Submission.ID)
	}
	return report, err
}

func (r reports) assignment(id string) (contract.AssignmentReports, error) {
	result := contract.AssignmentReports{AssignmentID: id, Reports: []contract.Report{}}
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return result, err
	}
	for _, entry := range entries {
		reportID, hasExt := strings.CutSuffix(entry.Name(), ".json")
		if !hasExt || !contract.ValidArtifactID(reportID) || !entry.Type().IsRegular() {
			continue
		}
		report, err := r.get(reportID)
		if err != nil {
			return result, err
		}
		if report.Submission.AssignmentID == id {
			result.Reports = append(result.Reports, report)
			if report.Success {
				result.Summary.Passed++
			} else {
				result.Summary.Failed++
			}
		}
	}
	slices.SortFunc(result.Reports, func(a, b contract.Report) int {
		if cmp := b.Submission.SubmittedAt.Compare(a.Submission.SubmittedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Submission.ID, b.Submission.ID)
	})
	result.Summary.Total = len(result.Reports)
	if result.Summary.Total > 0 {
		rate := float64(result.Summary.Passed) / float64(result.Summary.Total)
		result.Summary.SuccessRate = &rate
	}
	return result, nil
}

func (r reports) path(id string) string {
	return filepath.Join(r.dir, id+".json")
}

package gateway

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"

	"vyshbuild/internal/contract"
	"vyshbuild/internal/httpx"
)

type upload struct {
	studentID    string
	assignmentID string
	filename     string
	data         []byte
}

func readUpload(w http.ResponseWriter, r *http.Request) (upload, *httpx.Problem) {
	var result upload
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "multipart/form-data" {
		return result, httpx.Error(http.StatusUnsupportedMediaType, "expected_multipart", "Используйте multipart/form-data.")
	}
	if r.ContentLength > contract.MaxRequest {
		return result, httpx.BodyError(&http.MaxBytesError{Limit: contract.MaxRequest})
	}
	r.Body = http.MaxBytesReader(w, r.Body, contract.MaxRequest)
	reader, err := r.MultipartReader()
	if err != nil {
		return result, invalidMultipart()
	}
	seen := make(map[string]bool)
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			if errors.As(err, new(*http.MaxBytesError)) {
				return result, httpx.BodyError(err)
			}
			return result, invalidMultipart()
		}
		disposition, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		name := params["name"]
		if err != nil || disposition != "form-data" || seen[name] {
			return result, invalidMultipart()
		}
		seen[name] = true
		if problem := result.readPart(name, params["filename"], part); problem != nil {
			return result, problem
		}
	}
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		return result, httpx.BodyError(err)
	}
	if !contract.ValidExternalID(result.studentID) || !contract.ValidExternalID(result.assignmentID) {
		return result, invalidIdentity()
	}
	if !seen["file"] {
		return result, httpx.Error(http.StatusBadRequest, "missing_file", "Добавьте файл в поле file.")
	}
	return result, nil
}

func (u *upload) readPart(name, filename string, part *multipart.Part) *httpx.Problem {
	switch name {
	case "student_id", "assignment_id":
		if filename != "" {
			return invalidMultipart()
		}
		value, err := httpx.ReadLimited(part, 64)
		if err != nil {
			return invalidIdentity()
		}
		if name == "student_id" {
			u.studentID = string(value)
		} else {
			u.assignmentID = string(value)
		}
	case "file":
		if !contract.ValidFilename(filename) {
			return httpx.Error(http.StatusBadRequest, "invalid_filename", "Укажите имя файла без компонентов пути.")
		}
		if !contract.SupportedFilename(filename) {
			return httpx.Error(http.StatusUnsupportedMediaType, "unsupported_file", "Поддерживаются файлы .go и .zip.")
		}
		data, err := httpx.ReadLimited(part, contract.MaxUpload)
		if err != nil {
			return httpx.BodyError(err)
		}
		if len(data) == 0 {
			return httpx.Error(http.StatusBadRequest, "empty_file", "Прикреплённый файл пуст.")
		}
		u.filename = filename
		u.data = data
	default:
		return invalidMultipart()
	}
	return nil
}

func invalidMultipart() *httpx.Problem {
	return httpx.Error(http.StatusBadRequest, "invalid_multipart", "Форма должна содержать по одному полю student_id, assignment_id и file.")
}

func invalidIdentity() *httpx.Problem {
	return httpx.Error(http.StatusBadRequest, "invalid_identity", "Укажите допустимые идентификаторы студента и задания.")
}

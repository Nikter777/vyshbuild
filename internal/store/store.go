package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"vyshbuild/internal/contract"
	"vyshbuild/internal/httpx"
)

type Store struct {
	dir string
}

func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

func (s *Store) Handler() http.Handler {
	return httpx.Routes(
		httpx.Route{Method: http.MethodPost, Pattern: "/artifacts", Handle: s.create},
		httpx.Route{Method: http.MethodGet, Pattern: "/artifacts/{id}", Handle: s.metadata},
		httpx.Route{Method: http.MethodGet, Pattern: "/artifacts/{id}/content", Handle: s.content},
	)
}

func (s *Store) create(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	a := contract.Artifact{StudentID: query.Get("student_id"), AssignmentID: query.Get("assignment_id"), Filename: query.Get("filename")}
	switch {
	case !contract.ValidExternalID(a.StudentID) || !contract.ValidExternalID(a.AssignmentID):
		httpx.Error(http.StatusBadRequest, "invalid_identity", "Укажите допустимые идентификаторы студента и задания.").Write(w)
		return
	case !contract.ValidFilename(a.Filename):
		httpx.Error(http.StatusBadRequest, "invalid_filename", "Укажите имя файла без компонентов пути.").Write(w)
		return
	case !contract.SupportedFilename(a.Filename):
		httpx.Error(http.StatusUnsupportedMediaType, "unsupported_file", "Поддерживаются файлы .go и .zip.").Write(w)
		return
	}

	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, contract.MaxUpload))
	if err != nil {
		httpx.BodyError(err).Write(w)
		return
	}
	if len(data) == 0 {
		httpx.Error(http.StatusBadRequest, "empty_file", "Прикреплённый файл пуст.").Write(w)
		return
	}

	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		httpx.Internal(w, "store_write_failed", "Не удалось создать идентификатор артефакта.", err)
		return
	}
	a.ID = hex.EncodeToString(random[:])
	a.SizeBytes = len(data)
	a.SubmittedAt = time.Now().UTC()
	if err := s.save(a, data); err != nil {
		httpx.Internal(w, "store_write_failed", "Не удалось сохранить артефакт.", err)
		return
	}
	httpx.JSON(w, http.StatusCreated, a)
}

func (s *Store) save(a contract.Artifact, data []byte) error {
	temp, err := os.MkdirTemp(s.dir, ".incoming-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)

	meta, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(temp, "metadata.json"), meta, 0600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(temp, "artifact"), data, 0600); err != nil {
		return err
	}
	return os.Rename(temp, filepath.Join(s.dir, a.ID))
}

func (s *Store) metadata(w http.ResponseWriter, r *http.Request) {
	s.read(w, r, "metadata.json", "application/json; charset=utf-8")
}

func (s *Store) content(w http.ResponseWriter, r *http.Request) {
	s.read(w, r, "artifact", "application/octet-stream")
}

func (s *Store) read(w http.ResponseWriter, r *http.Request, leaf, contentType string) {
	id := r.PathValue("id")
	if !contract.ValidArtifactID(id) {
		httpx.Error(http.StatusBadRequest, "invalid_submission_id", "Некорректный идентификатор сдачи.").Write(w)
		return
	}
	data, err := os.ReadFile(filepath.Join(s.dir, id, leaf))
	switch {
	case errors.Is(err, os.ErrNotExist):
		httpx.Error(http.StatusNotFound, "artifact_not_found", "Артефакт не найден.").Write(w)
	case err != nil:
		httpx.Internal(w, "store_read_failed", "Не удалось прочитать артефакт.", err)
	default:
		httpx.Bytes(w, http.StatusOK, contentType, data)
	}
}

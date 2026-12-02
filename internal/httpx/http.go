package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
)

type Problem struct {
	Status       int    `json:"-"`
	Code         string `json:"code"`
	Message      string `json:"message"`
	Service      string `json:"service,omitempty"`
	SubmissionID string `json:"submission_id,omitempty"`
}

func Error(status int, code, message string) *Problem {
	return &Problem{Status: status, Code: code, Message: message}
}

func (p *Problem) Write(w http.ResponseWriter) {
	JSON(w, p.Status, p)
}

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write JSON response: %v", err)
	}
}

func Internal(w http.ResponseWriter, code, message string, err error) {
	log.Printf("%s: %v", code, err)
	Error(http.StatusInternalServerError, code, message).Write(w)
}

type Route struct {
	Method  string
	Pattern string
	Handle  http.HandlerFunc
}

func Routes(routes ...Route) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", method(http.MethodGet, func(w http.ResponseWriter, _ *http.Request) {
		JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}))
	for _, route := range routes {
		mux.HandleFunc(route.Pattern, method(route.Method, route.Handle))
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		Error(http.StatusNotFound, "route_not_found", "Такого маршрута нет.").Write(w)
	})
	return mux
}

func method(allowed string, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != allowed {
			w.Header().Set("Allow", allowed)
			Error(http.StatusMethodNotAllowed, "method_not_allowed", "Для этого маршрута используйте "+allowed+".").Write(w)
			return
		}
		handler(w, r)
	}
}

func BodyError(err error) *Problem {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return Error(http.StatusRequestEntityTooLarge, "upload_too_large", "Загрузка превышает допустимый размер.")
	}
	return Error(http.StatusBadRequest, "invalid_body", "Тело запроса повреждено или прочитано не полностью.")
}

func Bytes(w http.ResponseWriter, status int, contentType string, data []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if _, err := w.Write(data); err != nil {
		log.Printf("write response: %v", err)
	}
}

func ReadLimited(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, &http.MaxBytesError{Limit: limit}
	}
	return body, nil
}

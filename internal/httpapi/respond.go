// Package httpapi implements the HTTP transport for the taskflow service:
// routing, request decoding, response encoding and error mapping. Handlers
// delegate all business decisions to the service layer and only translate
// between HTTP and domain types.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/example/taskflow/internal/model"
)

// apiError is the standard error envelope returned by every endpoint.
type apiError struct {
	Error   string                  `json:"error"`
	Details []model.ValidationError `json:"details,omitempty"`
}

// listEnvelope wraps list responses with a total count so clients can render
// pagination UI without an extra request.
type listEnvelope struct {
	Total int         `json:"total"`
	Items interface{} `json:"items"`
}

// writeJSON serialises v with the given status code. Serialisation errors are
// logged by the caller's recovery middleware; there is nothing else sensible
// to do at this point of the response.
func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// writeError maps a domain error onto an HTTP status and writes the standard
// error envelope.
func writeError(w http.ResponseWriter, err error) {
	status, message := mapError(err)
	writeJSON(w, status, apiError{Error: message})
}

// writeValidationErrors writes a 400 response carrying every field failure so
// clients can highlight all problems at once.
func writeValidationErrors(w http.ResponseWriter, errs model.ValidationErrors) {
	writeJSON(w, http.StatusBadRequest, apiError{
		Error:   "validation failed",
		Details: errs,
	})
}

// mapError converts domain errors into status code and user facing message
// pairs. Unknown errors become 500s without leaking internals.
func mapError(err error) (int, string) {
	switch {
	case errors.Is(err, model.ErrNotFound):
		return http.StatusNotFound, "resource not found"
	case errors.Is(err, model.ErrAlreadyExists):
		return http.StatusConflict, "resource already exists"
	case errors.Is(err, model.ErrConflict):
		return http.StatusConflict, err.Error()
	case errors.Is(err, model.ErrInvalidInput):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, model.ErrUnauthorized):
		return http.StatusUnauthorized, "unauthorized"
	case errors.Is(err, model.ErrForbidden):
		return http.StatusForbidden, "forbidden"
	default:
		return http.StatusInternalServerError, "internal server error"
	}
}

// decodeJSON reads the request body into dst, enforcing the maximum body size
// and rejecting trailing garbage after the JSON document.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst interface{}, maxBytes int64) error {
	if r.Body == nil {
		return fmt.Errorf("%w: empty request body", model.ErrInvalidInput)
	}
	limited := http.MaxBytesReader(w, r.Body, maxBytes)
	defer limited.Close()

	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return fmt.Errorf("%w: request body too large", model.ErrInvalidInput)
		}
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%w: empty request body", model.ErrInvalidInput)
		}
		return fmt.Errorf("%w: malformed JSON: %v", model.ErrInvalidInput, err)
	}

	// Reject documents with trailing content, e.g. two concatenated objects.
	if dec.More() {
		return fmt.Errorf("%w: unexpected trailing data", model.ErrInvalidInput)
	}
	return nil
}

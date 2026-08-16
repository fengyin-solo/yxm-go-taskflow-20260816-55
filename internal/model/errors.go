// Package model error definitions.
//
// Domain errors are declared here so every layer can compare against the same
// sentinel values. The HTTP layer maps these errors onto status codes, the
// service layer returns them, and the store layer produces them.
package model

import "errors"

// Sentinel errors shared across layers. Use errors.Is to test for them.
var (
	// ErrNotFound indicates the requested entity does not exist.
	ErrNotFound = errors.New("resource not found")

	// ErrAlreadyExists indicates a create operation collided with an
	// existing identifier.
	ErrAlreadyExists = errors.New("resource already exists")

	// ErrInvalidInput indicates the request payload failed validation.
	ErrInvalidInput = errors.New("invalid input")

	// ErrConflict indicates the requested state transition is not allowed
	// given the entity's current state.
	ErrConflict = errors.New("state conflict")

	// ErrUnauthorized indicates the request lacks valid credentials.
	ErrUnauthorized = errors.New("unauthorized")

	// ErrForbidden indicates the credentials are valid but lack permission.
	ErrForbidden = errors.New("forbidden")
)

// ValidationError captures a single field level validation failure. Multiple
// validation errors are aggregated by the validator package.
type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Error implements the error interface.
func (v *ValidationError) Error() string {
	return v.Field + ": " + v.Message
}

// ValidationErrors is a collection of field failures. It implements error so
// it can be returned directly from validation functions.
type ValidationErrors []ValidationError

// Error renders every field failure into a single readable line.
func (ve ValidationErrors) Error() string {
	if len(ve) == 0 {
		return "no validation errors"
	}
	parts := make([]string, 0, len(ve))
	for _, e := range ve {
		parts = append(parts, e.Error())
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += "; " + p
	}
	return out
}

// Add appends a new field failure to the collection.
func (ve *ValidationErrors) Add(field, message string) {
	*ve = append(*ve, ValidationError{Field: field, Message: message})
}

// HasErrors reports whether any failures were recorded.
func (ve ValidationErrors) HasErrors() bool {
	return len(ve) > 0
}

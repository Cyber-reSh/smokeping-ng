// Package apperr defines the error type that carries a readable message for people.
//
// Every error a person can see has a stable Code (for logs and clients), a Message that says
// what happened and why, and a Hint that says what to do next.
package apperr

// Error is an error with a stable code, a readable message and a hint for the next step.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

// New creates an Error. The hint may be empty when no next step exists.
func New(code, message, hint string) *Error {
	return &Error{Code: code, Message: message, Hint: hint}
}

// Error returns the message followed by the hint.
func (e *Error) Error() string {
	if e.Hint == "" {
		return e.Message
	}
	return e.Message + " " + e.Hint
}

// Is reports whether target is an *Error with the same code. This lets callers compare
// against package-level sentinel errors even when the message names a concrete item.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

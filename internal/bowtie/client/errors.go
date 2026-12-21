package client

import (
	"errors"
	"net/http"
)

// ErrNotFound reports that a list the Controller returned does not contain the
// requested object.
var ErrNotFound = errors.New("not found")

// APIError is a response the Controller answered with an error status.
type APIError struct {
	StatusCode int
	message    string
}

func (e *APIError) Error() string {
	return e.message
}

// IsNotFound reports whether err means the requested object does not exist. It
// looks at the status code rather than the message, because the Controller also
// mentions missing objects when it rejects a payload that refers to one.
func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound) || HasStatus(err, http.StatusNotFound)
}

// HasStatus reports whether err is a Controller response with that status code.
func HasStatus(err error, status int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == status
}

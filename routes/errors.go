package routes

import (
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// apiError keeps the old {"error":"..."} shape instead of RFC 9457 problem details.
type apiError struct {
	status  int
	Message string `json:"error"`
}

func (e *apiError) Error() string  { return e.Message }
func (e *apiError) GetStatus() int { return e.status }

func init() {
	huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
		if len(errs) > 0 {
			parts := make([]string, 0, len(errs)+1)
			if msg != "" {
				parts = append(parts, msg)
			}
			for _, err := range errs {
				if err != nil {
					parts = append(parts, err.Error())
				}
			}
			msg = strings.Join(parts, ": ")
		}
		return &apiError{status: status, Message: msg}
	}
}

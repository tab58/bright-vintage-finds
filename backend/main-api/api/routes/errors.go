package routes

import (
	"errors"
	"log/slog"

	"main-api/internal/app/domain"

	"github.com/danielgtaylor/huma/v2"
)

// toHTTP turns an application error into the HTTP error the client sees. The
// message comes from the domain, which owns the wording; this only picks the
// status code.
//
// Anything that is not a domain error becomes a bare 500: returning it as-is
// would have huma attach the cause to the response's `errors` array, and
// `/public/*` is unauthenticated, so a dead database would spell out its
// driver error to anyone. The cause is logged instead of served.
func toHTTP(err error) error {
	var domainErr *domain.Error
	if !errors.As(err, &domainErr) {
		return internal(err)
	}

	switch domainErr.Kind {
	case domain.KindInvalid:
		return huma.Error400BadRequest(domainErr.Msg)
	case domain.KindNotFound:
		return huma.Error404NotFound(domainErr.Msg)
	case domain.KindConflict:
		return huma.Error409Conflict(domainErr.Msg)
	case domain.KindTooLarge:
		return huma.Error413RequestEntityTooLarge(domainErr.Msg)
	case domain.KindUnavailable:
		return huma.Error503ServiceUnavailable(domainErr.Msg)
	default:
		return internal(err)
	}
}

// internal logs the cause and returns a detail-free 500.
func internal(err error) error {
	slog.Error("request failed", "error", err)
	return huma.Error500InternalServerError("unexpected error occurred")
}

package service

import (
	"errors"

	"petition/internal/blocks"
)

// ErrPublishConflict reports that the Working Copy changed since the rev
// the caller last loaded it: the service's own read found a different rev,
// or the store's audited transaction re-checked and found one. Nothing is
// published. See ADR-0043.
var ErrPublishConflict = errors.New("publish: working copy changed since it was last loaded")

// PublishRefusalError reports that a Publish was refused by one of
// blocks.CheckPublish's rules. Nothing is published. Reason is never "".
type PublishRefusalError struct {
	Reason blocks.PublishRefusal
}

func (e PublishRefusalError) Error() string {
	return "publish refused: " + string(e.Reason)
}

package web

import (
	"errors"

	"petition/internal/blocks"
	"petition/internal/service"
	"petition/internal/web/i18n"
)

// publishCodeConflict is the "?publish=<code>" value a Publish route
// appends when the Working Copy changed since the rev the Admin last
// loaded. See ADR-0043.
const publishCodeConflict = "conflict"

// publishBannerKeys maps every known "?publish=<code>" value — a
// blocks.PublishRefusal reason, or publishCodeConflict — to its Snippet
// Catalog key. Every key here must exist in every registered locale: the
// catalog's startup coverage check enforces it.
var publishBannerKeys = map[string]string{
	publishCodeConflict:                        "admin.publish.conflict",
	string(blocks.PublishRefusalNoTitle):       "admin.publish.refused.no_title",
	string(blocks.PublishRefusalNoVisibleText): "admin.publish.refused.no_visible_text",
	string(blocks.PublishRefusalImageAlt):      "admin.publish.refused.image_alt",
	string(blocks.PublishRefusalSchema):        "admin.publish.refused.schema",
}

// publishOutcomeCode maps a Publish operation's error to its "?publish="
// query code: a conflict maps to publishCodeConflict, a refusal maps to its
// reason, and nil maps to "" (no code). Any other error is not mapped (""):
// the caller answers 500 instead of appending a code it doesn't recognize.
func publishOutcomeCode(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, service.ErrPublishConflict) {
		return publishCodeConflict
	}
	var refusal service.PublishRefusalError
	if errors.As(err, &refusal) {
		return string(refusal.Reason)
	}
	return ""
}

// publishBanner renders the localized banner text for a "?publish=<code>"
// value through loc. An unknown code renders no text.
func publishBanner(loc i18n.Loc, code string) string {
	key, ok := publishBannerKeys[code]
	if !ok {
		return ""
	}
	return loc.T(key)
}

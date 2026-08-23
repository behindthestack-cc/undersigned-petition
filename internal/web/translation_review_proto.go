package web

// PROTOTYPE (issue #148, throwaway): "Translation review UX — approval,
// staleness, human-edit reconciliation".
//
// Three radically different answers to "where does translation review live?",
// on one throwaway route, switchable via ?variant=A|B|C:
//
//	A — Queue    a worklist; review is its own inbox, the editor stays source-only
//	B — Matrix   an entity x locale coverage grid; drill-in is a locked side-by-side
//	C — In place no review surface at all; the block editor gains a locale strip
//
// The variants disagree on the question #144 handed here: are translations
// edited inside the block editor, or only on a review screen? A and B say no,
// C says yes.
//
// Sub-shape B (a new page) rather than adjusting an existing one, because the
// block system this reviews does not exist on main yet: there are no content
// documents, no per-locale rows and no jobs to hang variants off. All data is
// hardcoded in the template. Nothing here talks to the store.

import (
	"net/http"

	"petition/internal/web/i18n"
)

type translationProtoData struct {
	adminChrome

	Variant     string
	VariantName string
	PrevVariant string
	NextVariant string
	Narrow      bool
	Frame       bool
	SelfPath    string
}

// adminChrome is what base.html needs to draw the admin shell around a page.
type adminChrome struct {
	i18n.Loc
	AdminEmail     string
	CSRFToken      string
	BypassActive   bool
	ActiveAdminNav string
}

const translationProtoPath = "/admin/translations"

var (
	transProtoNames = map[string]string{"A": "Queue", "B": "Matrix", "C": "In place"}
	transProtoCycle = map[string][2]string{
		"A": {"C", "B"},
		"B": {"A", "C"},
		"C": {"B", "A"},
	}
)

func (h *Handler) registerTranslationProtoRoutes() {
	h.mux.HandleFunc("GET "+translationProtoPath, h.translationReviewProto)
}

// translationReviewProto serves one of the three variants.
//
// Dev-mode only so a stray merge cannot ship it. Out of dev mode it says so
// loudly rather than 404ing quietly, which would just look broken.
func (h *Handler) translationReviewProto(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if !h.devMode {
		http.Error(w, "The translation-review prototype (issue #148) is dev-mode only.\n"+
			"Restart the server with APP_ENV=development, e.g. `make proto-translations`.",
			http.StatusNotFound)
		return
	}

	// C is the chosen base (issue #148, first round of feedback), so it is
	// what a bare /admin/translations lands on.
	v := r.URL.Query().Get("variant")
	if _, known := transProtoNames[v]; !known {
		v = "C"
	}

	h.renderTemplate(w, "admin_translation_review_prototype.html", translationProtoData{
		adminChrome: adminChrome{
			Loc:            h.adminLoc(r),
			AdminEmail:     adminEmail,
			CSRFToken:      h.ensureCSRFCookie(w, r),
			ActiveAdminNav: "translations",
		},
		Variant:     v,
		VariantName: transProtoNames[v],
		PrevVariant: transProtoCycle[v][0],
		NextVariant: transProtoCycle[v][1],
		Narrow:      r.URL.Query().Get("narrow") == "1",
		Frame:       r.URL.Query().Get("frame") == "1",
		SelfPath:    translationProtoPath,
	})
}

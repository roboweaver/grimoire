package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/roboweaver/grimoire/internal/content"
)

// schemaSettings is the Settings schema (class-wp-rest-settings-controller.php):
// every setting is readable and writable in the view and edit contexts. It is
// the property table PR 3's OPTIONS prints.
var schemaSettings = restSchemaDef{Title: "settings", Props: []restProp{
	{Name: "title", Type: "string", Description: "Site title.", Contexts: ctxEE},
	{Name: "description", Type: "string", Description: "Site tagline.", Contexts: ctxEE},
	{Name: "url", Type: "string", Description: "Site URL.", Contexts: ctxEE},
	{Name: "email", Type: "string", Description: "This address is used for admin purposes, like new user notification.", Contexts: ctxEE},
	{Name: "timezone", Type: "string", Description: "A city in the same timezone as you.", Contexts: ctxEE},
	{Name: "date_format", Type: "string", Description: "A date format for all date strings.", Contexts: ctxEE},
	{Name: "time_format", Type: "string", Description: "A time format for all time strings.", Contexts: ctxEE},
	{Name: "start_of_week", Type: "integer", Description: "A day number of the week that the week should start on.", Contexts: ctxEE},
	{Name: "language", Type: "string", Description: "WordPress locale code.", Contexts: ctxEE},
	{Name: "use_smilies", Type: "boolean", Description: "Convert emoticons like :-) and :-P to graphics on display.", Contexts: ctxEE},
	{Name: "default_category", Type: "integer", Description: "Default post category.", Contexts: ctxEE},
	{Name: "default_post_format", Type: "string", Description: "Default post format.", Contexts: ctxEE},
	{Name: "posts_per_page", Type: "integer", Description: "Blog pages show at most.", Contexts: ctxEE},
	{Name: "show_on_front", Type: "string", Description: "What to show on the front page", Contexts: ctxEE},
	{Name: "page_on_front", Type: "integer", Description: "The ID of the page that should be displayed on the front page", Contexts: ctxEE},
	{Name: "page_for_posts", Type: "integer", Description: "The ID of the page that should display the latest posts", Contexts: ctxEE},
	{Name: "default_ping_status", Type: "string", Description: "Allow link notifications from other blogs (pingbacks and trackbacks) on new articles.", Contexts: ctxEE},
	{Name: "default_comment_status", Type: "string", Description: "Allow people to submit comments on new posts.", Contexts: ctxEE},
	{Name: "site_logo", Type: "integer", Description: "Site logo.", Contexts: ctxEE},
	{Name: "site_icon", Type: "integer", Description: "Site icon.", Contexts: ctxEE},
}}

// registerRESTSettings mounts /settings when the settings service is wired.
func (s *Server) registerRESTSettings(r chi.Router) {
	if s.restSettings == nil {
		return
	}
	r.Method(http.MethodGet, "/settings", s.handleRESTSettingsGet())
	r.Method(http.MethodOptions, "/settings", s.restOptionsHandler(restSettingsOptions()))
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
		r.Method(m, "/settings", s.handleRESTSettingsUpdate())
	}
}

const restSettingsDenied = "Sorry, you are not allowed to do that."

// writeRESTSettingsError maps a service error to its REST answer (design
// "Error Handling").
func writeRESTSettingsError(w http.ResponseWriter, r *http.Request, err error) {
	var inv *content.InvalidSettingsError
	switch {
	case errors.Is(err, content.ErrForbidden):
		writeRESTDenied(w, r, "rest_forbidden", restSettingsDenied)
	case errors.As(err, &inv):
		writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): "+strings.Join(inv.Params, ", "))
	case errors.Is(err, content.ErrInvalidStoredValue):
		writeRESTError(w, http.StatusInternalServerError, "rest_invalid_stored_value", "The stored value of a setting is invalid.")
	default:
		writeRESTError(w, http.StatusInternalServerError, "rest_setting_update_failed", "The settings could not be read or updated.")
	}
}

// handleRESTSettingsGet serves GET .../settings (Req 5). The service decides
// authorization; an anonymous caller is the zero Principal and gets 401.
func (s *Server) handleRESTSettingsGet() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, _ := PrincipalFrom(r.Context())
		settings, err := s.restSettings.Get(r.Context(), principal)
		if err != nil {
			writeRESTSettingsError(w, r, err)
			return
		}
		_ = writeRESTResponse(w, r, http.StatusOK, settings)
	}
}

// handleRESTSettingsUpdate serves POST, PUT and PATCH .../settings (Req 6).
func (s *Server) handleRESTSettingsUpdate() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isAppPasswordAuth(r.Context()) {
			if _, hasSession := sessionFrom(r.Context()); hasSession {
				if !s.requireSessionCSRFREST(w, r) {
					return
				}
			}
		}
		principal, _ := PrincipalFrom(r.Context())
		var patch map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
			writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Invalid request body.") // Req 6.9
			return
		}
		settings, err := s.restSettings.Update(r.Context(), principal, patch)
		if err != nil {
			writeRESTSettingsError(w, r, err)
			return
		}
		_ = writeRESTResponse(w, r, http.StatusOK, settings)
	}
}

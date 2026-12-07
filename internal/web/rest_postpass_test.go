package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// Task 1.1 — REST half of the password-protection disclosure proof (M26 PR 1).
// Written RED first: content.rendered and excerpt.rendered of a protected row
// are served to an anonymous caller until the REST gate lands.

type restProtectedPost struct {
	ID      int64 `json:"id"`
	Content struct {
		Rendered  string `json:"rendered"`
		Protected bool   `json:"protected"`
	} `json:"content"`
	Excerpt struct {
		Rendered string `json:"rendered"`
	} `json:"excerpt"`
}

func assertRESTPostLocked(t *testing.T, p restProtectedPost) {
	t.Helper()
	all := append([]string{protectedMarker}, strings.Fields(protectedWords)...)
	for _, leak := range all {
		if strings.Contains(p.Content.Rendered, leak) {
			t.Errorf("content.rendered discloses %q to an anonymous caller", leak)
		}
		if strings.Contains(p.Excerpt.Rendered, leak) {
			t.Errorf("excerpt.rendered discloses %q to an anonymous caller", leak)
		}
	}
	if !p.Content.Protected {
		t.Errorf("content.protected = false, want true")
	}
}

func TestRESTPostPassLeak(t *testing.T) {
	h := newRESTRouterSeeded(t, &fakeSessions{}, "", seedProtectedPost)

	t.Run("item", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/wp-json/wp/v2/posts/"+strconv.Itoa(protectedID), nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET item = %d, want 200 (setup error, not the disclosure); body: %.300s", rec.Code, rec.Body.String())
		}
		var p restProtectedPost
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatalf("decode: %v", err)
		}
		assertRESTPostLocked(t, p)
	})

	t.Run("collection", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/wp-json/wp/v2/posts", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET collection = %d, want 200; body: %.300s", rec.Code, rec.Body.String())
		}
		var ps []restProtectedPost
		if err := json.Unmarshal(rec.Body.Bytes(), &ps); err != nil {
			t.Fatalf("decode: %v", err)
		}
		found := false
		for _, p := range ps {
			if p.ID == protectedID {
				found = true
				assertRESTPostLocked(t, p)
			}
		}
		if !found {
			t.Fatalf("protected post %d not in collection (setup error)", protectedID)
		}
	})
}

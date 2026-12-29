package space

import (
	"net/http"
	"strings"
	"testing"
)

func TestRefusalCodeIsReadOnlyFromTheDirectorysExactAnswer(t *testing.T) {
	for body, want := range map[string]string{
		"{\"error\":\"forbidden\"}\n":                "forbidden",
		" { \"error\" : \"not_found\" } ":            "not_found",
		"":                                           "",
		"<html><h1>403 Forbidden</h1></html>":        "",
		`"forbidden"`:                                "",
		`["error","forbidden"]`:                      "",
		`{"Error":"forbidden"}`:                      "",
		`{"message":"forbidden"}`:                    "",
		`{"error":403}`:                              "",
		`{"error":{"code":"forbidden"}}`:             "",
		`{"error":"forbidden","request_id":"1"}`:     "",
		`{"error":"proxy","error":"forbidden"}`:      "",
		`{"error":"forbidden"}{"error":"forbidden"}`: "",
		`{"error":"forbidden"} trailing`:             "",
		`{"error":"forbidden"`:                       "",
	} {
		if got := refusal(http.StatusForbidden, []byte(body)).Code; got != want {
			t.Errorf("%q: code %q, want %q", body, got, want)
		}
	}
}

func TestOnlyTheDirectorysOwnForbiddenIsDenied(t *testing.T) {
	for _, tc := range []struct {
		r    Refusal
		want bool
	}{
		{Refusal{http.StatusForbidden, "forbidden"}, true},
		{Refusal{http.StatusForbidden, ""}, false},
		{Refusal{http.StatusForbidden, "Forbidden"}, false},
		{Refusal{http.StatusForbidden, "personal_spaces_off"}, false},
		{Refusal{http.StatusUnauthorized, "forbidden"}, false},
	} {
		if got := tc.r.Denied(); got != tc.want {
			t.Errorf("%+v: denied %v, want %v", tc.r, got, tc.want)
		}
	}
}

func TestAForeign403SaysItIsNotTheDirectorys(t *testing.T) {
	foreign := (&Refusal{Status: http.StatusForbidden}).Error()
	for _, part := range []string{"403", "isn't the directory's own refusal", "proxy or firewall"} {
		if !strings.Contains(foreign, part) {
			t.Errorf("%q lacks %q", foreign, part)
		}
	}
	// The CLI reads this text as the owner-only refusal.
	own := (&Refusal{http.StatusForbidden, "forbidden"}).Error()
	if own != "space: directory answered 403 forbidden" || strings.Contains(foreign, "directory answered 403") {
		t.Errorf("own %q, foreign %q", own, foreign)
	}
}

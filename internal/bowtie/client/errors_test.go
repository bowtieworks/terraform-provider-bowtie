package client

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func answering(t *testing.T, status int, body string) *Client {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(ts.Close)
	return newTestClient(t, ts)
}

func TestIsNotFoundLooksAtTheStatus(t *testing.T) {
	_, err := answering(t, http.StatusNotFound, "").GetController("c")
	if !IsNotFound(err) {
		t.Errorf("a 404 must count as not found: %v", err)
	}

	_, err = answering(t, http.StatusUnprocessableEntity, "resource group not found").UpsertPolicy(BowtiePolicy{
		Source: BowtiePolicySource{Predicate: BowtiePredicate{Always: true}},
	})
	if err == nil || IsNotFound(err) {
		t.Errorf("a rejected payload must not look like a missing object: %v", err)
	}
	if !HasStatus(err, http.StatusUnprocessableEntity) {
		t.Errorf("expected status 422 to be kept: %v", err)
	}

	if IsNotFound(errors.New("something not found")) {
		t.Error("only typed errors count as not found")
	}
}

func TestLookupsReportNotFound(t *testing.T) {
	c := answering(t, http.StatusOK, `{}`)
	if _, err := c.GetPolicy("p"); !IsNotFound(err) {
		t.Errorf("GetPolicy: %v", err)
	}
	if _, err := FindSite("s", nil); !IsNotFound(err) {
		t.Errorf("FindSite: %v", err)
	}
}

func TestDeleteToleratesMissingObjects(t *testing.T) {
	if err := answering(t, http.StatusNotFound, "").DeleteCollection("c"); err != nil {
		t.Errorf("deleting a missing collection: %v", err)
	}
	if err := answering(t, http.StatusConflict, "").DeleteCollection("c"); !HasStatus(err, http.StatusConflict) {
		t.Errorf("a refused delete must fail: %v", err)
	}
}

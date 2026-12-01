package jira

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestScopedTokenFallsBackToGateway(t *testing.T) {
	var siteAPICalls, gwCalls int
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_edge/tenant_info" {
			if _, _, ok := r.BasicAuth(); ok {
				t.Errorf("tenant_info must not carry credentials")
			}
			w.Write([]byte(`{"cloudId":"cloud-123"}`))
			return
		}
		siteAPICalls++
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer site.Close()
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gwCalls++
		if r.URL.Path != "/ex/jira/cloud-123/rest/api/3/myself" {
			t.Errorf("gateway path = %s", r.URL.Path)
		}
		if u, p, ok := r.BasicAuth(); !ok || u != "me@x.com" || p != "secret-token" {
			t.Errorf("bad basic auth")
		}
		w.Write([]byte(`{"accountId":"a1","displayName":"Me"}`))
	}))
	defer gw.Close()

	old := gatewayRoot
	gatewayRoot = gw.URL
	t.Cleanup(func() { gatewayRoot = old; apiBases.Delete(site.URL) })

	for i := 0; i < 2; i++ {
		c := New(site.URL, "me@x.com", "secret-token")
		u, err := c.Myself(context.Background())
		if err != nil || u.DisplayName != "Me" {
			t.Fatalf("call %d: user = %+v, err = %v", i, u, err)
		}
		if got := c.BrowseURL("DEMO-1"); got != site.URL+"/browse/DEMO-1" {
			t.Fatalf("BrowseURL = %s", got)
		}
	}
	if siteAPICalls != 1 || gwCalls != 2 {
		t.Fatalf("site API calls = %d, gateway calls = %d", siteAPICalls, gwCalls)
	}
}

func TestGatewayAlsoRejectedIsUnauthorized(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_edge/tenant_info" {
			w.Write([]byte(`{"cloudId":"cloud-456"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer site.Close()
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer gw.Close()
	old := gatewayRoot
	gatewayRoot = gw.URL
	t.Cleanup(func() { gatewayRoot = old; apiBases.Delete(site.URL) })

	_, err := New(site.URL, "me@x.com", "secret-token").Myself(context.Background())
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v", err)
	}
	if _, ok := apiBases.Load(site.URL); ok {
		t.Fatal("failed gateway must not be cached")
	}
}

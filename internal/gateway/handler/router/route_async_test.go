package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"gateway/internal/gateway/constants"
	"gateway/internal/gateway/core"
)

func TestRouteMarksAsyncForward(t *testing.T) {
	route, err := NewRoute(RouteConfig{
		ID:           "r1",
		Name:         "hook",
		Path:         "/hook",
		MatchType:    MatchTypeExact,
		Enabled:      true,
		ServiceID:    "svc",
		BackendType:  BackendTypeProxy,
		AsyncForward: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/hook", nil)
	ctx := core.NewContext(httptest.NewRecorder(), req)
	if !route.Handle(ctx) {
		t.Fatalf("route handle failed: %v", ctx.GetErrors())
	}
	enabled, ok := ctx.GetBool(constants.ContextKeyAsyncForward)
	if !ok || !enabled {
		t.Fatal("未标记异步转发")
	}
}

func TestAsyncForwardRejectsRedirect(t *testing.T) {
	_, err := NewRoute(RouteConfig{
		ID:               "r2",
		Path:             "/go",
		MatchType:        MatchTypeExact,
		Enabled:          true,
		BackendType:      BackendTypeRedirect,
		RedirectStatus:   302,
		RedirectLocation: "/next",
		AsyncForward:     true,
	})
	if err == nil {
		t.Fatal("重定向不能开启异步转发")
	}
}

package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/frheg/athena/internal/engine"
	"github.com/frheg/athena/internal/gate"
	"github.com/frheg/athena/internal/llm"
	"github.com/frheg/athena/internal/store"
	"github.com/frheg/athena/internal/toolbox"
)

func TestCommands(t *testing.T) {
	url := os.Getenv("ATHENA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ATHENA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, url, func(string, ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	pol, _ := gate.Parse([]byte("{}"))
	e := &engine.Engine{Store: st, LLM: &llm.Client{Primary: llm.Endpoint{URL: "http://unused"}}, Tools: toolbox.New(nil, slog.Default()),
		Policy: func() *gate.Policy { return pol }, Hub: engine.NewHub(time.Minute), Log: slog.Default(), Zone: time.UTC, Name: "Athena"}
	a := &API{E: e, Scheduler: engine.NewScheduler(e, nil), Owner: "cmd-" + engine.NewID()[:8]}
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()
	do := func(method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, body := do("GET", "/api/commands", ""); code != 200 || !strings.Contains(body, `"commands":[]`) {
		t.Fatalf("none yet: %d %s", code, body)
	}
	for _, bad := range []string{
		`{"commands":[{"name":"Has Space","prompt":"x"}]}`,
		`{"commands":[{"name":"a","prompt":"x"},{"name":"/A","prompt":"y"}]}`,
		`{"commands":[{"name":"a","prompt":"  "}]}`,
	} {
		if code, _ := do("PUT", "/api/commands", bad); code != 400 {
			t.Errorf("%s: %d, want 400", bad, code)
		}
	}
	if code, body := do("PUT", "/api/commands", `{"commands":[{"name":"/Sum","description":" Summary ","prompt":"Summarize: $ARGS"}]}`); code != 200 ||
		!strings.Contains(body, `{"name":"sum","description":"Summary","prompt":"Summarize: $ARGS"}`) {
		t.Fatalf("save: %d %s", code, body)
	}
	if _, body := do("GET", "/api/commands", ""); !strings.Contains(body, `"name":"sum"`) {
		t.Errorf("not kept: %s", body)
	}
	other := &API{E: e, Scheduler: engine.NewScheduler(e, nil), Owner: "cmd-other"}
	osrv := httptest.NewServer(other.Handler())
	defer osrv.Close()
	res, _ := http.Get(osrv.URL + "/api/commands")
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Contains(string(b), "sum") {
		t.Errorf("another user sees them: %s", b)
	}
}

package insights

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLocalOnly(t *testing.T) {
	for _, raw := range []string{"https://gateway.example:443", "http://user@localhost:80", "http://0.0.0.0:3762", "http://127.0.0.1:0"} {
		if endpoint([]byte(fmt.Sprintf(`{"running":true,"url":%q}`, raw))) != "" {
			t.Fatal("unsafe address")
		}
	}
	if got := endpoint([]byte(`{"running":true,"url":"http://localhost:3600/v1"}`)); got != "http://127.0.0.1:3600/v1/magpie/" {
		t.Fatal(got)
	}
	if (Source{}).Read(t.Context(), "today").Source != "" {
		t.Fatal("no source expected")
	}
}

func TestUsageSummary(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "" {
			t.Error("expected unauthenticated local read")
		}
		switch r.RequestURI {
		case "/accounts":
			fmt.Fprint(w, `{"data":[{"provider":"studio","pin":"privatepin","label":"private@example.com"}]}`)
		case "/quotas":
			fmt.Fprint(w, `{"data":[{"provider":"studio","pin":"privatepin","windows":[{"name":"weekly","amount":1,"limit":4},{"name":"reset","used":0,"notReadSince":123}]}]}`)
		case "/usage?period=7d":
			fmt.Fprint(w, `{"period":"7d","calls":2,"accounts":[{"provider":"studio","account":"private@example.com","calls":2,"cost":0,"unpriced":1}]}`)
		case "/usage/requests?period=7d&limit=1":
			fmt.Fprint(w, `{"period":"7d","calls":3,"rows":[{"session":"private-session"}]}`)
		default:
			t.Errorf("unexpected %s", r.RequestURI)
		}
	}))
	defer api.Close()
	got := query(t.Context(), api.URL+"/", "7d", false)
	if !got.Complete || !got.Usage || !got.Quota || len(got.Accounts) != 1 || *got.Total.Calls != 3 {
		t.Fatal("summary unavailable")
	}
	a := got.Accounts[0]
	if *a.Calls != 2 || a.Unpriced != 1 || len(a.Windows) != 2 || *a.Windows[0].Used != 25 || a.Windows[1].Used != nil {
		t.Fatalf("bad record %+v", a)
	}
	if b, err := json.Marshal(got); err != nil || strings.Contains(string(b), "private") {
		t.Fatal("private data crossed the boundary")
	}
}

func TestAmbiguousMapping(t *testing.T) {
	n := int64(12)
	rows := merge([]profile{{Provider: "A", Pin: "one", Label: "same"}, {Provider: "A", Pin: "two", Label: "same"}}, nil, []subscription{{"A", "same", Totals{Calls: &n}}}, false)
	if len(rows) != 3 || rows[1].Calls != nil || rows[2].Calls != nil || !rows[0].Unmatched {
		t.Fatal("ambiguous account")
	}
}

func TestNoRedirectOrInventedZero(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/follow" {
			t.Error("redirect followed")
		}
		if r.URL.Path == "/usage" {
			fmt.Fprint(w, `{"period":"today"}`)
			return
		}
		http.Redirect(w, r, "/follow", 302)
	}))
	defer api.Close()
	got := query(t.Context(), api.URL+"/", "today", false)
	if got.Usage || got.Quota || got.Complete || got.Total != nil {
		t.Fatalf("invented totals: %+v", got)
	}
}

func TestRecentEndpointChecksIdentity(t *testing.T) {
	var valid atomic.Bool
	var reads atomic.Int32
	valid.Store(true)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/hello" {
			if valid.Load() {
				fmt.Fprint(w, `{"name":"magpie"}`)
			} else {
				fmt.Fprint(w, `{"name":"unrelated"}`)
			}
			return
		}
		reads.Add(1)
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer api.Close()
	src := Source{CLI: "missing-orbit-fixture.com"}
	reader := UsageReader{src.CLI, api.URL + "/v1/magpie/", time.Now().Add(time.Minute)}
	if reader.Read(t.Context(), src, "today").Gateway != "online" || reads.Load() == 0 {
		t.Fatal("verified local port not used")
	}
	old := reads.Load()
	valid.Store(false)
	if reader.Read(t.Context(), src, "7d").Gateway != "offline" || reads.Load() != old || reader.base != "" {
		t.Fatal("must forget changed endpoint without querying accounts")
	}
}

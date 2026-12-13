package cmdHassio

import "testing"

func TestDashboardDemand(t *testing.T) {
	if liveViewer([]byte(`{"schema":1,"action":"active","viewer":"v"}`)) != "v" {
		t.Fatal("valid signal")
	}
	for _, p := range []string{"null", "{", `{"schema":"1","action":"active","viewer":"v"}`, `{"schema":1,"action":"active","viewer":" "}`, `{"schema":1,"action":"active","viewer":"v","topic":"x"}`} {
		if liveViewer([]byte(p)) != "" {
			t.Fatal("accepted invalid demand")
		}
	}
}

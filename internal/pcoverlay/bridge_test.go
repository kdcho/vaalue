package pcoverlay

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

func TestBridgeAuthAndEndpoints(t *testing.T) {
	assets := fstest.MapFS{
		"overlay.html": {Data: []byte("<html>ok</html>")},
	}
	var hid, expanded bool
	bs, err := startBridge(assets, Callbacks{
		OnHide:   func() { hid = true },
		OnExpand: func(e bool) { expanded = e },
	})
	if err != nil {
		t.Fatalf("startBridge: %v", err)
	}
	t.Cleanup(bs.close)

	base := strings.Split(bs.url, "/overlay.html")[0]

	// Missing token must return 401.
	resp, err := http.Post(base+"/api/hide", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatalf("POST /api/hide: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// Valid token succeeds.
	req, _ := http.NewRequest(http.MethodPost, base+"/api/expand", bytes.NewReader([]byte(`{"expanded":true}`)))
	req.Header.Set("X-Overlay-Token", bs.token)
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /api/expand: %v", err)
	}
	var out map[string]bool
	_ = json.NewDecoder(resp2.Body).Decode(&out)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || !expanded || !out["expanded"] {
		t.Fatalf("expand failed: status=%d expanded=%v out=%v", resp2.StatusCode, expanded, out)
	}

	reqHide, _ := http.NewRequest(http.MethodPost, base+"/api/hide", bytes.NewReader([]byte(`{}`)))
	reqHide.Header.Set("X-Overlay-Token", bs.token)
	resp3, err := http.DefaultClient.Do(reqHide)
	if err != nil {
		t.Fatalf("POST /api/hide auth: %v", err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK || !hid {
		t.Fatalf("hide failed: status=%d hid=%v", resp3.StatusCode, hid)
	}
}

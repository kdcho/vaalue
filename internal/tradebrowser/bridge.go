// Package tradebrowser provides a native Edge WebView2-backed HTTP transport
// and optional interactive Sign-In window for https://pathofexile2.com.
//
// In public builds, Price Checker, Trade Data, and Trade-Site Rate requests
// run unauthenticated (Public Guest Mode) out of the box using WebView2's own
// Chromium network stack. Users can optionally open the built-in Trade Browser
// window to sign in directly on pathofexile2.com for higher account-tier rate
// limits or private leagues, and sign out at any time. Vaalue never asks
// for browser session cookies, never reads external browser databases, and
// never persists credentials in config.toml.
package tradebrowser

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	// AllowedOrigin is the sole origin permitted for same-origin trade requests.
	AllowedOrigin = "https://pathofexile2.com"
	// OriginAnchorURL is a lightweight, non-redirecting endpoint on pathofexile2.com
	// used to keep the hidden background WebView2 anchored on AllowedOrigin without
	// executing the trade SPA's automatic guest-to-login redirect to www.pathofexile.com.
	OriginAnchorURL = "https://pathofexile2.com/api/trade/data/leagues"
	// TradeURL is the interactive trade page loaded when the user visibly opens
	// the built-in Trade Browser to sign in or complete a site check.
	TradeURL = "https://pathofexile2.com/trade/search/poe2"
)

// Options configures a WebView2 trade browser session.
type Options struct {
	// DataDir overrides the persistent WebView2 user-data directory. When empty,
	// defaults to %LocalAppData%\Vaalue\trade-browser.
	DataDir string
	// OnSessionChange is invoked whenever the session transitions between
	// Public Guest Mode (false) and Signed-In Account Mode (true).
	OnSessionChange func(signedIn bool)
}

type bridgeMessage struct {
	Type        string              `json:"type"`
	ID          string              `json:"id,omitempty"`
	Status      int                 `json:"status,omitempty"`
	Headers     map[string][]string `json:"headers,omitempty"`
	Body        string              `json:"body,omitempty"`
	Error       string              `json:"error,omitempty"`
	OffOrigin   bool                `json:"offOrigin,omitempty"`
	Origin      string              `json:"origin,omitempty"`
	DisplayURL  string              `json:"displayUrl,omitempty"`
	SignedIn    bool                `json:"signedIn,omitempty"`
	HasAuth     bool                `json:"hasAuth,omitempty"`
	ProbeStatus int                 `json:"probeStatus,omitempty"`
	ProbeRules  string              `json:"probeRules,omitempty"`
}

const baseWindowTitle = "Vaalue Trade Browser"

// formatWindowTitle formats the Trade Browser native window title with the
// live HTTPS origin + path (query strings stripped) so users can visually
// verify they are on GGG's real HTTPS domain while signing in.
func formatWindowTitle(displayURL string) string {
	u := strings.TrimSpace(displayURL)
	if strings.HasPrefix(u, "https://") {
		if len(u) > 96 {
			u = u[:96] + "…"
		}
		return baseWindowTitle + " — " + u
	}
	return baseWindowTitle
}

// validateTargetURL ensures requests routed through the browser bridge strictly
// target https://pathofexile2.com and returns the relative path+query for a
// guaranteed same-origin fetch().
func validateTargetURL(u *url.URL) (string, error) {
	if u == nil {
		return "", fmt.Errorf("missing request URL")
	}
	if !strings.EqualFold(u.Scheme, "https") || !strings.EqualFold(u.Hostname(), "pathofexile2.com") {
		return "", fmt.Errorf("trade browser transport only permits %s (got %s)", AllowedOrigin, u.Redacted())
	}
	rel := u.RequestURI()
	if rel == "" || !strings.HasPrefix(rel, "/") {
		rel = "/" + rel
	}
	return rel, nil
}

// safeForwardHeaders selects only standard non-forbidden fetch headers.
// WebView2 supplies its own authentic User-Agent, Origin, Referer, and session
// state automatically.
func safeForwardHeaders(h http.Header) map[string]string {
	out := make(map[string]string, 4)
	for _, key := range []string{"Accept", "Accept-Language", "Content-Type", "X-Requested-With"} {
		if v := strings.TrimSpace(h.Get(key)); v != "" {
			out[key] = v
		}
	}
	return out
}

// buildFetchScript generates a self-contained async JS snippet that performs a
// same-origin fetch() inside the pathofexile2.com WebView2 document and posts
// the structured response back to Go via window.chrome.webview.postMessage.
func buildFetchScript(id, method, relPath string, headers map[string]string, body string) (string, error) {
	idJSON, err := json.Marshal(id)
	if err != nil {
		return "", err
	}
	methodJSON, err := json.Marshal(method)
	if err != nil {
		return "", err
	}
	pathJSON, err := json.Marshal(relPath)
	if err != nil {
		return "", err
	}
	hdrJSON, err := json.Marshal(headers)
	if err != nil {
		return "", err
	}
	bodyJSON, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	originJSON, _ := json.Marshal(AllowedOrigin)

	return fmt.Sprintf(`(async () => {
  const id = %s;
  const post = (payload) => {
    try { window.chrome.webview.postMessage(JSON.stringify(payload)); } catch (_) {}
  };
  try {
    if (window.location.origin !== %s) {
      post({
        type: "fetch",
        id,
        offOrigin: true,
        origin: window.location.origin || "",
        error: "Trade Browser is currently on " + (window.location.origin || "another page") + " — finish signing in and close the browser window, then retry."
      });
      return;
    }
    const opts = {
      method: %s,
      credentials: "include",
      headers: %s
    };
    const bodyText = %s;
    if (bodyText !== "" && opts.method !== "GET" && opts.method !== "HEAD") {
      opts.body = bodyText;
    }
    const resp = await fetch(%s, opts);
    const headers = {};
    resp.headers.forEach((v, k) => {
      if (!headers[k]) headers[k] = [];
      headers[k].push(v);
    });
    const text = await resp.text();
    post({ type: "fetch", id, status: resp.status, headers, body: text });
  } catch (e) {
    post({ type: "fetch", id, error: String(e && e.message ? e.message : e) });
  }
})();`, idJSON, originJSON, methodJSON, hdrJSON, bodyJSON, pathJSON), nil
}

// buildSessionProbeScript reports the current origin + pathname (for window
// title and navigation tracking) and checks authentication only when settled on
// the origin anchor (/api/trade/data/leagues) or a /trade/ page — never during
// intermediate login/OAuth redirects — without ever reading cookie values.
func buildSessionProbeScript() string {
	return `(async () => {
  try {
    const origin = window.location.origin || "";
    const pathname = window.location.pathname || "";
    const displayUrl = origin ? (origin + pathname) : "";
    const post = (payload) => {
      try { window.chrome.webview.postMessage(JSON.stringify(payload)); } catch (_) {}
    };

    // Report navigation immediately so the title bar updates right away.
    post({
      type: "session",
      origin,
      displayUrl,
      signedIn: false,
      hasAuth: false
    });

    if (origin !== "https://pathofexile2.com") {
      return;
    }
    const isAnchor = pathname === "/api/trade/data/leagues";
    const isTradePage = pathname === "/trade" || pathname.startsWith("/trade/");
    if (!isAnchor && !isTradePage) {
      return;
    }
    // On interactive /trade pages, let any immediate login/OAuth redirect settle
    // before probing session status so we never race an active redirect.
    if (isTradePage) {
      await new Promise((r) => setTimeout(r, 1200));
      if (window.location.origin !== "https://pathofexile2.com") {
        return;
      }
    }

    let signedIn = false;
    let hasAuth = false;
    let probeStatus = 0;
    let probeRules = "";
    try {
      const resp = await fetch("/api/trade/ignore", {
        method: "GET",
        credentials: "include",
        headers: { "Accept": "application/json", "X-Requested-With": "XMLHttpRequest" }
      });
      probeStatus = resp.status;
      probeRules = resp.headers.get("x-rate-limit-rules") || "";
      const rulesLower = probeRules.toLowerCase();
      if (rulesLower.includes("account") || resp.status === 200) {
        hasAuth = true;
        signedIn = true;
      } else if (resp.status === 401 || resp.status === 403) {
        hasAuth = true;
        signedIn = false;
      }
    } catch (_) {}

    if (hasAuth) {
      post({
        type: "session",
        origin,
        displayUrl,
        signedIn,
        hasAuth,
        probeStatus,
        probeRules
      });
    }
  } catch (_) {}
})();`
}

// detectSignedInFromHeaders infers whether GGG evaluated the request under an
// authenticated account rate-limit tier ("Account") or guest IP tier ("Ip").
func detectSignedInFromHeaders(h http.Header) (signedIn bool, known bool) {
	raw := strings.TrimSpace(h.Get("X-Rate-Limit-Rules"))
	if raw == "" {
		return false, false
	}
	hasAccount := false
	hasIP := false
	for _, part := range strings.Split(raw, ",") {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "account":
			hasAccount = true
		case "ip":
			hasIP = true
		}
	}
	if hasAccount {
		return true, true
	}
	if hasIP {
		return false, true
	}
	return false, false
}

// responseToHTTP converts a WebView2 bridge message into a standard *http.Response
// with canonicalized HTTP headers.
func responseToHTTP(req *http.Request, msg bridgeMessage) *http.Response {
	hdr := make(http.Header, len(msg.Headers))
	for k, vals := range msg.Headers {
		for _, v := range vals {
			hdr.Add(k, v)
		}
	}
	statusText := http.StatusText(msg.Status)
	if statusText == "" {
		statusText = fmt.Sprintf("%d", msg.Status)
	} else {
		statusText = fmt.Sprintf("%d %s", msg.Status, statusText)
	}
	return &http.Response{
		Status:        statusText,
		StatusCode:    msg.Status,
		Proto:         "HTTP/2.0",
		ProtoMajor:    2,
		ProtoMinor:    0,
		Header:        hdr,
		Body:          io.NopCloser(strings.NewReader(msg.Body)),
		ContentLength: int64(len(msg.Body)),
		Request:       req,
	}
}

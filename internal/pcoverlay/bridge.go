// Package pcoverlay hosts the pre-warmed, interactive WebView2 price-checker
// overlay over borderless-windowed Path of Exile 2 and serves its shared UI
// over an authenticated localhost-only HTTP bridge.
package pcoverlay

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/kdcho/vaalue/internal/api"
	"github.com/kdcho/vaalue/internal/pricecheck"
)

// Callbacks connects overlay user actions back to the desktop application.
type Callbacks struct {
	Service    *pricecheck.Service
	RateLimits func() []api.PolicySnapshot
	OnResult   func(*pricecheck.CheckResult)
	OnOpenURL  func(string)
	OnHide     func()
	OnPin      func(bool)
	OnExpand   func(bool)
}

type bridgeServer struct {
	token string
	url   string
	ln    net.Listener
	srv   *http.Server
	cb    Callbacks
}

func startBridge(assets fs.FS, cb Callbacks) (*bridgeServer, error) {
	var rawTok [16]byte
	if _, err := rand.Read(rawTok[:]); err != nil {
		return nil, fmt.Errorf("generating overlay token: %w", err)
	}
	token := hex.EncodeToString(rawTok[:])

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listening loopback overlay bridge: %w", err)
	}

	bs := &bridgeServer{
		token: token,
		url:   fmt.Sprintf("http://%s/overlay.html?token=%s", ln.Addr().String(), token),
		ln:    ln,
		cb:    cb,
	}

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(assets)))
	mux.HandleFunc("/api/query", bs.auth(bs.handleQuery))
	mux.HandleFunc("/api/more", bs.auth(bs.handleMore))
	mux.HandleFunc("/api/relax", bs.auth(bs.handleRelax))
	mux.HandleFunc("/api/drop", bs.auth(bs.handleDrop))
	mux.HandleFunc("/api/base", bs.auth(bs.handleBase))
	mux.HandleFunc("/api/open", bs.auth(bs.handleOpen))
	mux.HandleFunc("/api/hide", bs.auth(bs.handleHide))
	mux.HandleFunc("/api/pin", bs.auth(bs.handlePin))
	mux.HandleFunc("/api/expand", bs.auth(bs.handleExpand))

	bs.srv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = bs.srv.Serve(ln)
	}()
	return bs, nil
}

func (b *bridgeServer) close() {
	if b == nil || b.srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_ = b.srv.Shutdown(ctx)
}

func (b *bridgeServer) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		if r.Header.Get("X-Overlay-Token") != b.token {
			writeJSONErr(w, http.StatusUnauthorized, "invalid overlay token")
			return
		}
		next(w, r)
	}
}

func (b *bridgeServer) handleQuery(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Spec pricecheck.FilterSpec `json:"spec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	res, err := b.cb.Service.ExecuteQuery(ctx, req.Spec)
	if err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if b.cb.OnResult != nil {
		b.cb.OnResult(&res)
	}
	writeJSON(w, res)
}

func (b *bridgeServer) handleMore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Spec pricecheck.FilterSpec `json:"spec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	res, err := b.cb.Service.LoadMore(ctx, req.Spec)
	if err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if b.cb.OnResult != nil {
		b.cb.OnResult(&res)
	}
	writeJSON(w, res)
}

func (b *bridgeServer) handleRelax(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Spec pricecheck.FilterSpec `json:"spec"`
		Pct  int                   `json:"pct"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	mut := pricecheck.RelaxSpec(req.Spec, req.Pct)
	built, err := pricecheck.BuildTradeQuery(mut)
	if err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, pricecheck.PreparedCheck{Spec: mut, TradeURL: built.TradeURL})
}

func (b *bridgeServer) handleDrop(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Spec pricecheck.FilterSpec `json:"spec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	mut, ok := pricecheck.DropWeakestMod(req.Spec)
	if !ok {
		writeJSONErr(w, http.StatusBadRequest, "no enabled mod filters left to drop")
		return
	}
	built, err := pricecheck.BuildTradeQuery(mut)
	if err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, pricecheck.PreparedCheck{Spec: mut, TradeURL: built.TradeURL})
}

func (b *bridgeServer) handleBase(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Spec pricecheck.FilterSpec `json:"spec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	mut := pricecheck.CleanBaseSpec(req.Spec)
	built, err := pricecheck.BuildTradeQuery(mut)
	if err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, pricecheck.PreparedCheck{Spec: mut, TradeURL: built.TradeURL})
}

func (b *bridgeServer) handleOpen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !strings.HasPrefix(strings.TrimSpace(req.URL), "https://") {
		writeJSONErr(w, http.StatusBadRequest, "https URL required")
		return
	}
	if b.cb.OnOpenURL != nil {
		b.cb.OnOpenURL(strings.TrimSpace(req.URL))
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (b *bridgeServer) handleHide(w http.ResponseWriter, _ *http.Request) {
	if b.cb.OnHide != nil {
		b.cb.OnHide()
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (b *bridgeServer) handlePin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Pinned bool `json:"pinned"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if b.cb.OnPin != nil {
		b.cb.OnPin(req.Pinned)
	}
	writeJSON(w, map[string]bool{"pinned": req.Pinned})
}

func (b *bridgeServer) handleExpand(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Expanded bool `json:"expanded"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if b.cb.OnExpand != nil {
		b.cb.OnExpand(req.Expanded)
	}
	writeJSON(w, map[string]bool{"expanded": req.Expanded})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

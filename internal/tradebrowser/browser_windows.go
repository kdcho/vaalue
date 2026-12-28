//go:build windows

package tradebrowser

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

var (
	tbUser32   = windows.NewLazySystemDLL("user32.dll")
	tbKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	tbDwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	pTBRegisterClassExW      = tbUser32.NewProc("RegisterClassExW")
	pTBCreateWindowExW       = tbUser32.NewProc("CreateWindowExW")
	pTBDefWindowProcW        = tbUser32.NewProc("DefWindowProcW")
	pTBShowWindow            = tbUser32.NewProc("ShowWindow")
	pTBSetForegroundWindow   = tbUser32.NewProc("SetForegroundWindow")
	pTBSetWindowTextW        = tbUser32.NewProc("SetWindowTextW")
	pTBLoadImageW            = tbUser32.NewProc("LoadImageW")
	pTBSendMessageW          = tbUser32.NewProc("SendMessageW")
	pTBDestroyWindow         = tbUser32.NewProc("DestroyWindow")
	pTBGetMessageW           = tbUser32.NewProc("GetMessageW")
	pTBTranslateMessage      = tbUser32.NewProc("TranslateMessage")
	pTBDispatchMessageW      = tbUser32.NewProc("DispatchMessageW")
	pTBPostMessageW          = tbUser32.NewProc("PostMessageW")
	pTBPostQuitMessage       = tbUser32.NewProc("PostQuitMessage")
	pTBGetSystemMetrics      = tbUser32.NewProc("GetSystemMetrics")
	pTBGetModuleHandleW      = tbKernel32.NewProc("GetModuleHandleW")
	pTBDwmSetWindowAttribute = tbDwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	tbWSOverlappedWindow = 0x00CF0000
	tbWSClipChildren     = 0x02000000
	tbSWHide             = 0
	tbSWRestore          = 9
	tbWMClose            = 0x0010
	tbWMDestroy          = 0x0002
	tbWMSize             = 0x0005
	tbWMApp              = 0x8000
	tbWMAppExec          = tbWMApp + 1
	tbWMAppQuit          = tbWMApp + 2
	tbSMCXScreen              = 0
	tbSMCYScreen              = 1
	tbImageIcon               = 1
	tbLRShared                = 0x8000
	tbWMSetIcon               = 0x0080
	tbIconSmall               = 0
	tbIconBig                 = 1
	tbDWMWAUseImmersiveDark   = 20

	tbWindowWidth  = 1080
	tbWindowHeight = 760
)

type tbPoint struct{ X, Y int32 }
type tbMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      tbPoint
}
type tbWndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

// Browser manages a dedicated Edge WebView2 instance on a Win32 STA thread.
// It serves hidden same-origin trade API fetches by default (Public Guest Mode)
// and opens as a visible window whenever the user chooses to sign in on
// pathofexile2.com or complete a Cloudflare check.
type Browser struct {
	opts     Options
	dataDir  string
	hwnd     uintptr
	chromium *edge.Chromium

	ready chan error
	done  chan struct{}

	cmdMu sync.Mutex
	cmds  []func()

	pendMu  sync.Mutex
	pending map[string]chan bridgeMessage
	nextID  atomic.Uint64

	stateMu           sync.RWMutex
	signedIn          bool
	visible           bool
	autoCloseOnSignIn bool
	lastOrigin        string
	originWaiters     []chan struct{}
	closed            bool
}

var (
	tbRegistryMu sync.RWMutex
	tbByHWND     = map[uintptr]*Browser{}
	tbClassOnce  sync.Once
	tbClassErr   error
)

// New creates and pre-warms the hidden Edge WebView2 trade browser session.
func New(opts Options) (*Browser, error) {
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			dataDir = filepath.Join(base, "Vaalue", "trade-browser")
		} else {
			dataDir = filepath.Join(os.TempDir(), "vaalue-trade-browser")
		}
	}
	_ = os.MkdirAll(dataDir, 0700)

	b := &Browser{
		opts:    opts,
		dataDir: dataDir,
		ready:   make(chan error, 1),
		done:    make(chan struct{}),
		pending: make(map[string]chan bridgeMessage),
	}

	go b.run()
	if err := <-b.ready; err != nil {
		return nil, err
	}
	return b, nil
}

// SignedIn reports whether the embedded trade session is currently signed in
// to a Path of Exile account.
func (b *Browser) SignedIn() bool {
	if b == nil {
		return false
	}
	b.stateMu.RLock()
	defer b.stateMu.RUnlock()
	return b.signedIn
}

// Open shows the built-in Trade Browser window pointing at pathofexile2.com so
// the user can optionally sign in for higher rate limits or complete a site check.
// When opened while in Public Guest Mode, the window automatically hides itself
// once sign-in completes and returns the hidden view to the origin anchor.
func (b *Browser) Open() {
	if b == nil {
		return
	}
	b.postSTA(func() {
		if b.chromium == nil || b.hwnd == 0 {
			return
		}
		b.stateMu.Lock()
		b.visible = true
		b.autoCloseOnSignIn = !b.signedIn
		b.stateMu.Unlock()
		b.setWindowTitleSTA(formatWindowTitle(TradeURL))
		b.chromium.Navigate(TradeURL)
		pTBShowWindow.Call(b.hwnd, tbSWRestore)
		_ = b.chromium.Show()
		b.chromium.Resize()
		pTBSetForegroundWindow.Call(b.hwnd)
	})
}

func (b *Browser) setWindowTitleSTA(title string) {
	if b.hwnd == 0 {
		return
	}
	if ptr, err := windows.UTF16PtrFromString(title); err == nil {
		pTBSetWindowTextW.Call(b.hwnd, uintptr(unsafe.Pointer(ptr)))
	}
}

func (b *Browser) hideAndAnchor() {
	b.postSTA(func() {
		b.stateMu.Lock()
		b.visible = false
		b.autoCloseOnSignIn = false
		b.lastOrigin = ""
		b.stateMu.Unlock()
		if b.hwnd != 0 {
			pTBShowWindow.Call(b.hwnd, tbSWHide)
		}
		if b.chromium != nil {
			_ = b.chromium.Hide()
			b.chromium.Navigate(OriginAnchorURL)
		}
	})
}

func (b *Browser) navigateToAnchor() {
	b.postSTA(func() {
		if b.chromium == nil {
			return
		}
		b.chromium.Navigate(OriginAnchorURL)
	})
}

func (b *Browser) waitForOrigin(ctxDone <-chan struct{}, timeout time.Duration) error {
	b.stateMu.Lock()
	if b.lastOrigin == AllowedOrigin {
		b.stateMu.Unlock()
		return nil
	}
	ch := make(chan struct{})
	b.originWaiters = append(b.originWaiters, ch)
	b.stateMu.Unlock()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
		return nil
	case <-ctxDone:
		return fmt.Errorf("request canceled while waiting for Trade Browser")
	case <-b.done:
		return fmt.Errorf("trade browser closed")
	case <-timer.C:
		return nil
	}
}

// SignOut clears the embedded WebView2 session cookies and returns the browser
// to Public Guest Mode.
func (b *Browser) SignOut() error {
	if b == nil {
		return nil
	}
	resCh := make(chan error, 1)
	b.postSTA(func() {
		if b.chromium == nil {
			resCh <- fmt.Errorf("trade browser is not initialized")
			return
		}
		cm, err := b.chromium.GetCookieManager()
		if err != nil {
			resCh <- fmt.Errorf("getting cookie manager: %w", err)
			return
		}
		defer cm.Release()
		if err := cm.DeleteAllCookies(); err != nil {
			resCh <- fmt.Errorf("clearing session cookies: %w", err)
			return
		}
		b.chromium.Eval(`try { localStorage.clear(); sessionStorage.clear(); if (window.caches) { caches.keys().then(ks => ks.forEach(k => caches.delete(k))); } } catch (_) {}`)
		b.setSignedIn(false)
		b.stateMu.Lock()
		vis := b.visible
		b.lastOrigin = ""
		b.stateMu.Unlock()
		if vis {
			b.setWindowTitleSTA(formatWindowTitle(TradeURL))
			b.chromium.Navigate(TradeURL)
		} else {
			b.chromium.Navigate(OriginAnchorURL)
		}
		resCh <- nil
	})
	select {
	case err := <-resCh:
		return err
	case <-b.done:
		return fmt.Errorf("trade browser closed")
	case <-time.After(10 * time.Second):
		return fmt.Errorf("timed out signing out of trade browser")
	}
}

// RoundTrip executes a same-origin fetch() inside the WebView2 session for
// https://pathofexile2.com requests, returning a standard *http.Response with
// all rate-limit headers preserved.
func (b *Browser) RoundTrip(req *http.Request) (*http.Response, error) {
	if b == nil {
		return nil, fmt.Errorf("trade browser transport is nil")
	}
	b.stateMu.RLock()
	closed := b.closed
	b.stateMu.RUnlock()
	if closed {
		return nil, fmt.Errorf("trade browser is closed")
	}

	relPath, err := validateTargetURL(req.URL)
	if err != nil {
		return nil, err
	}

	// Ensure the hidden browser is on https://pathofexile2.com before firing
	// same-origin fetch() (e.g. on initial startup or right after closing a
	// login redirect on www.pathofexile.com).
	b.stateMu.RLock()
	onOrigin := b.lastOrigin == AllowedOrigin
	isVisible := b.visible
	hasNavigated := b.lastOrigin != ""
	b.stateMu.RUnlock()
	if !onOrigin && !isVisible {
		if hasNavigated {
			b.navigateToAnchor()
		}
		if err := b.waitForOrigin(req.Context().Done(), 15*time.Second); err != nil {
			return nil, err
		}
	}

	var bodyStr string
	if req.Body != nil {
		raw, readErr := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("reading request body: %w", readErr)
		}
		bodyStr = string(raw)
	}

	for attempt := 0; attempt < 2; attempt++ {
		msg, err := b.execFetch(req, relPath, bodyStr)
		if err != nil {
			return nil, err
		}
		if msg.OffOrigin {
			b.stateMu.Lock()
			if msg.Origin != "" {
				b.lastOrigin = msg.Origin
			}
			vis := b.visible
			b.stateMu.Unlock()
			if !vis && attempt == 0 {
				log.Printf("tradebrowser: hidden view was on %q, returning to %s and retrying", msg.Origin, OriginAnchorURL)
				b.navigateToAnchor()
				if err := b.waitForOrigin(req.Context().Done(), 15*time.Second); err != nil {
					return nil, err
				}
				continue
			}
			return nil, fmt.Errorf("%s", msg.Error)
		}
		if msg.Error != "" {
			return nil, fmt.Errorf("%s", msg.Error)
		}
		resp := responseToHTTP(req, msg)
		if signedIn, known := detectSignedInFromHeaders(resp.Header); known {
			b.setSignedIn(signedIn)
		}
		return resp, nil
	}
	return nil, fmt.Errorf("trade browser could not reach %s", AllowedOrigin)
}

func (b *Browser) execFetch(req *http.Request, relPath, bodyStr string) (bridgeMessage, error) {
	id := strconv.FormatUint(b.nextID.Add(1), 10)
	script, err := buildFetchScript(id, req.Method, relPath, safeForwardHeaders(req.Header), bodyStr)
	if err != nil {
		return bridgeMessage{}, err
	}

	respCh := make(chan bridgeMessage, 1)
	b.pendMu.Lock()
	b.pending[id] = respCh
	b.pendMu.Unlock()

	defer func() {
		b.pendMu.Lock()
		delete(b.pending, id)
		b.pendMu.Unlock()
	}()

	b.postSTA(func() {
		if b.chromium == nil {
			b.deliverFetchError(id, "trade browser not initialized")
			return
		}
		b.chromium.Eval(script)
	})

	select {
	case msg := <-respCh:
		return msg, nil
	case <-req.Context().Done():
		return bridgeMessage{}, req.Context().Err()
	case <-b.done:
		return bridgeMessage{}, fmt.Errorf("trade browser closed")
	}
}

// Close destroys the hidden Win32 window and tears down the WebView2 STA thread.
func (b *Browser) Close() {
	if b == nil {
		return
	}
	b.stateMu.Lock()
	if b.closed {
		b.stateMu.Unlock()
		return
	}
	b.closed = true
	b.stateMu.Unlock()

	if b.hwnd != 0 {
		pTBPostMessageW.Call(b.hwnd, tbWMAppQuit, 0, 0)
		<-b.done
	}
}

func (b *Browser) postSTA(fn func()) {
	b.cmdMu.Lock()
	b.cmds = append(b.cmds, fn)
	b.cmdMu.Unlock()
	if b.hwnd != 0 {
		pTBPostMessageW.Call(b.hwnd, tbWMAppExec, 0, 0)
	}
}

func (b *Browser) drainSTA() {
	for {
		b.cmdMu.Lock()
		if len(b.cmds) == 0 {
			b.cmdMu.Unlock()
			return
		}
		batch := b.cmds
		b.cmds = nil
		b.cmdMu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}
}

func (b *Browser) deliverFetchError(id, msg string) {
	b.pendMu.Lock()
	ch := b.pending[id]
	delete(b.pending, id)
	b.pendMu.Unlock()
	if ch != nil {
		select {
		case ch <- bridgeMessage{Type: "fetch", ID: id, Error: msg}:
		default:
		}
	}
}

func (b *Browser) setSignedIn(signedIn bool) {
	b.stateMu.Lock()
	changed := b.signedIn != signedIn
	b.signedIn = signedIn
	b.stateMu.Unlock()
	if changed && b.opts.OnSessionChange != nil {
		go b.opts.OnSessionChange(signedIn)
	}
}

func (b *Browser) handleMessage(raw string) {
	var msg bridgeMessage
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		return
	}
	switch msg.Type {
	case "fetch":
		b.pendMu.Lock()
		ch := b.pending[msg.ID]
		delete(b.pending, msg.ID)
		b.pendMu.Unlock()
		if ch != nil {
			select {
			case ch <- msg:
			default:
			}
		}
	case "session":
		b.stateMu.Lock()
		prevOrigin := b.lastOrigin
		prevSignedIn := b.signedIn
		vis := b.visible
		b.lastOrigin = msg.Origin
		shouldAutoClose := vis && b.autoCloseOnSignIn && msg.Origin == AllowedOrigin && msg.HasAuth && msg.SignedIn
		var waiters []chan struct{}
		if msg.Origin == AllowedOrigin && len(b.originWaiters) > 0 {
			waiters = b.originWaiters
			b.originWaiters = nil
		}
		b.stateMu.Unlock()
		for _, ch := range waiters {
			close(ch)
		}
		if msg.DisplayURL != "" {
			title := formatWindowTitle(msg.DisplayURL)
			b.postSTA(func() { b.setWindowTitleSTA(title) })
		}
		if vis || prevOrigin != msg.Origin || (msg.HasAuth && prevSignedIn != msg.SignedIn) {
			log.Printf("tradebrowser: url=%q hasAuth=%v signedIn=%v probeStatus=%d rules=%q",
				msg.DisplayURL, msg.HasAuth, msg.SignedIn, msg.ProbeStatus, msg.ProbeRules)
		}
		if msg.HasAuth {
			b.setSignedIn(msg.SignedIn)
		}
		if shouldAutoClose {
			log.Printf("tradebrowser: sign-in detected, closing Trade Browser window")
			b.hideAndAnchor()
		}
	}
}

func (b *Browser) run() {
	defer close(b.done)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	_ = ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED)
	defer ole.CoUninitialize()

	hInst, _, _ := pTBGetModuleHandleW.Call(0)
	className, _ := windows.UTF16PtrFromString("VaalueTradeBrowserWindow")
	title, _ := windows.UTF16PtrFromString(baseWindowTitle)
	hIconBig, _, _ := pTBLoadImageW.Call(hInst, 1, tbImageIcon, 48, 48, tbLRShared)
	hIconSmall, _, _ := pTBLoadImageW.Call(hInst, 1, tbImageIcon, 16, 16, tbLRShared)

	tbClassOnce.Do(func() {
		wc := tbWndClassExW{
			lpfnWndProc:   windows.NewCallback(tbWndProc),
			hInstance:     hInst,
			hIcon:         hIconBig,
			hIconSm:       hIconSmall,
			lpszClassName: className,
		}
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		if atom, _, err := pTBRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
			tbClassErr = fmt.Errorf("RegisterClassExW: %v", err)
		}
	})
	if tbClassErr != nil {
		b.ready <- tbClassErr
		return
	}

	scrW, _, _ := pTBGetSystemMetrics.Call(tbSMCXScreen)
	scrH, _, _ := pTBGetSystemMetrics.Call(tbSMCYScreen)
	x := (int(scrW) - tbWindowWidth) / 2
	y := (int(scrH) - tbWindowHeight) / 2
	if x < 0 {
		x = 40
	}
	if y < 0 {
		y = 40
	}

	hwnd, _, err := pTBCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		uintptr(tbWSOverlappedWindow|tbWSClipChildren),
		uintptr(x), uintptr(y), tbWindowWidth, tbWindowHeight,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		b.ready <- fmt.Errorf("CreateWindowExW: %v", err)
		return
	}
	if hIconBig != 0 {
		pTBSendMessageW.Call(hwnd, tbWMSetIcon, tbIconBig, hIconBig)
	}
	if hIconSmall != 0 {
		pTBSendMessageW.Call(hwnd, tbWMSetIcon, tbIconSmall, hIconSmall)
	}
	darkMode := uint32(1)
	pTBDwmSetWindowAttribute.Call(hwnd, tbDWMWAUseImmersiveDark, uintptr(unsafe.Pointer(&darkMode)), unsafe.Sizeof(darkMode))
	b.hwnd = hwnd

	tbRegistryMu.Lock()
	tbByHWND[hwnd] = b
	tbRegistryMu.Unlock()
	defer func() {
		tbRegistryMu.Lock()
		delete(tbByHWND, hwnd)
		tbRegistryMu.Unlock()
	}()

	ch := edge.NewChromium()
	ch.DataPath = b.dataDir
	ch.SetErrorCallback(func(e error) {
		log.Printf("tradebrowser webview2 error: %v", e)
	})
	ch.MessageCallback = func(message string, _ *edge.ICoreWebView2, _ *edge.ICoreWebView2WebMessageReceivedEventArgs) {
		b.handleMessage(message)
	}
	ch.NavigationCompletedCallback = func(_ *edge.ICoreWebView2, _ *edge.ICoreWebView2NavigationCompletedEventArgs) {
		// Fail any in-flight fetch promises torn down by a page navigation so
		// callers recover immediately instead of hanging until context timeout.
		b.pendMu.Lock()
		for id, ch := range b.pending {
			delete(b.pending, id)
			select {
			case ch <- bridgeMessage{Type: "fetch", ID: id, OffOrigin: true, Error: "Trade Browser navigated mid-request — please retry."}:
			default:
			}
		}
		b.pendMu.Unlock()
		if b.chromium != nil {
			b.chromium.Eval(buildSessionProbeScript())
		}
	}

	if !ch.Embed(hwnd) {
		_, _, _ = pTBDestroyWindow.Call(hwnd)
		b.ready <- fmt.Errorf("failed to embed WebView2 into trade browser window")
		return
	}
	ch.SetBackgroundColour(16, 18, 24, 255)
	ch.Resize()
	_ = ch.Hide()
	b.chromium = ch
	ch.Navigate(OriginAnchorURL)

	b.ready <- nil

	var msg tbMsg
	for {
		r, _, _ := pTBGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTBTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		pTBDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func tbWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	tbRegistryMu.RLock()
	b := tbByHWND[hwnd]
	tbRegistryMu.RUnlock()

	if b != nil {
		switch msg {
		case tbWMAppExec:
			b.drainSTA()
			return 0
		case tbWMAppQuit:
			pTBDestroyWindow.Call(hwnd)
			return 0
		case tbWMSize:
			if b.chromium != nil {
				b.chromium.Resize()
			}
			return 0
		case tbWMClose:
			// Hide instead of destroying so the WebView2 trade session stays warm,
			// and return the hidden view to the non-redirecting origin anchor so
			// same-origin trade API fetches never get bounced to www.pathofexile.com.
			b.stateMu.Lock()
			b.visible = false
			b.autoCloseOnSignIn = false
			b.lastOrigin = ""
			b.stateMu.Unlock()
			pTBShowWindow.Call(hwnd, tbSWHide)
			if b.chromium != nil {
				_ = b.chromium.Hide()
				b.chromium.Navigate(OriginAnchorURL)
			}
			return 0
		case tbWMDestroy:
			pTBPostQuitMessage.Call(0)
			return 0
		}
	}
	ret, _, _ := pTBDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

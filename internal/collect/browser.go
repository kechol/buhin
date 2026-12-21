// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/launcher/flags"
	"github.com/go-rod/rod/lib/proto"
	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/evidence"
	"golang.org/x/net/html"
)

// Browser renders pages in one shared headless browser process, with an
// isolated (incognito) context per target (spec §4.4). It is started on the
// first Render and stopped by Close.
type Browser struct {
	f      *Fetcher
	notice io.Writer

	mu       sync.Mutex
	proxy    *browserProxy
	launcher *launcher.Launcher
	browser  *rod.Browser
	err      error
	// launchFlags are added to the browser's command line; tests use them
	// to reproduce what Chrome does on real sites, such as running a frame
	// in a process of its own.
	launchFlags map[string]string
}

// NewBrowser creates a Browser whose requests follow the destination and
// header rules of f. Messages about downloading a browser go to notice.
func NewBrowser(f *Fetcher, notice io.Writer) *Browser {
	return &Browser{f: f, notice: notice}
}

// BrowserPath returns an installed Chrome or Chromium, if any.
func BrowserPath() (string, bool) { return launcher.LookPath() }

func (b *Browser) start() (*rod.Browser, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.browser == nil && b.err == nil {
		if b.err = b.launch(); b.err != nil {
			b.teardown()
		}
	}
	return b.browser, b.err
}

// launch starts the checking proxy and the browser behind it, recording
// each part as it starts so that teardown can stop what did.
func (b *Browser) launch() error {
	bin, ok := BrowserPath()
	if !ok {
		fmt.Fprintln(b.notice, "no Chrome or Chromium found; downloading Chromium into the cache")
		// The launcher logs its progress to standard output by default,
		// which holds the results.
		lb := launcher.NewBrowser()
		lb.Logger = log.New(b.notice, "", 0)
		var err error
		if bin, err = lb.Get(); err != nil {
			return err
		}
	}
	px, err := startBrowserProxy(b.f)
	if err != nil {
		return err
	}
	b.proxy = px
	// All traffic, loopback included, goes through the checking proxy.
	b.launcher = launcher.New().Bin(bin).Headless(true).NoSandbox(false).Leakless(true).
		Proxy(px.URL()).Set("proxy-bypass-list", "<-loopback>").
		// WebRTC may not send UDP past the proxy, and the browser resolves
		// no names itself; only the proxy's own address is left to it.
		Set("force-webrtc-ip-handling-policy", "disable_non_proxied_udp").
		Set("host-resolver-rules", "MAP * ~NOTFOUND, EXCLUDE 127.0.0.1")
	if b.f.o.Insecure {
		b.launcher.Set("ignore-certificate-errors")
	}
	for name, value := range b.launchFlags {
		b.launcher.Set(flags.Flag(name), value)
	}
	u, err := b.launcher.Launch()
	if err != nil {
		return err
	}
	br := rod.New().ControlURL(u)
	if err := br.Connect(); err != nil {
		return err
	}
	b.browser = br
	return nil
}

// Close stops the browser process and removes its profile directory.
func (b *Browser) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.teardown()
}

// teardown stops whatever launch started; b.mu is held.
func (b *Browser) teardown() {
	if b.browser != nil {
		b.browser.Close()
	}
	if b.launcher != nil {
		b.launcher.Kill()
		b.launcher.Cleanup()
	}
	if b.proxy != nil {
		b.proxy.Close()
	}
	b.browser, b.launcher, b.proxy = nil, nil, nil
}

// PID returns the browser process id, or 0 when not running.
func (b *Browser) PID() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.launcher == nil {
		return 0
	}
	return b.launcher.PID()
}

// Rendered is what rendering a page produced.
type Rendered struct {
	HTML     string
	Evidence []evidence.Evidence
	Warnings []string
}

// renderIdle and renderStable bound how long the page must stay quiet.
const (
	renderIdle   = 500 * time.Millisecond
	renderStable = 300 * time.Millisecond
)

// Render loads target in a fresh incognito context, waits for the network
// and the DOM to settle without interacting, and records the requests made,
// their response headers, the rendered DOM and the cookies (spec §4.4).
// Scope follows pageURL, the URL the fetched page was served at.
// Every request is checked like the HTTP fetcher's: denied destinations
// fail, and -H values other than User-Agent go only to the target's origin.
func (b *Browser) Render(ctx context.Context, target, pageURL string, globals []string, dom [][2]string) (*Rendered, error) {
	r, err := b.render(ctx, target, pageURL, globals, dom)
	if err != nil {
		return nil, fmt.Errorf("browser: %w", err)
	}
	return r, nil
}

func (b *Browser) render(ctx context.Context, target, pageURL string, globals []string, dom [][2]string) (*Rendered, error) {
	br, err := b.start()
	if err != nil {
		return nil, err
	}
	tu, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	inc, err := br.Context(ctx).Incognito()
	if err != nil {
		return nil, err
	}
	defer inc.Close()
	err = proto.BrowserSetDownloadBehavior{
		Behavior: proto.BrowserSetDownloadBehaviorBehaviorDeny, BrowserContextID: inc.BrowserContextID,
	}.Call(inc)
	if err != nil {
		return nil, err
	}
	// Granting an empty set rejects every permission request in the
	// context; headless Chrome would otherwise leave them pending (spec §4.4).
	err = proto.BrowserGrantPermissions{Permissions: []proto.BrowserPermissionType{}, BrowserContextID: inc.BrowserContextID}.Call(inc)
	if err != nil {
		return nil, err
	}
	page, err := inc.Page(proto.TargetCreateTarget{})
	if err != nil {
		return nil, err
	}
	defer page.Close()
	if err := (proto.NetworkSetUserAgentOverride{UserAgent: b.f.userAgent()}).Call(page); err != nil {
		return nil, err
	}

	out := &Rendered{}
	// mu guards out; once closed, late events no longer touch it.
	var mu sync.Mutex
	closed := false
	pu, err := url.Parse(pageURL)
	if err != nil {
		return nil, err
	}
	domain := evidence.RegistrableDomain(pu.Hostname())
	// Event loops run until the page's context is cancelled on return.
	ectx, stopEvents := context.WithCancel(ctx)
	defer stopEvents()
	events := page.Context(ectx)
	go events.EachEvent(func(e *proto.FetchRequestPaused) {
		go b.decide(ctx, page, e, tu, func(w string) {
			mu.Lock()
			defer mu.Unlock()
			if !closed {
				out.Warnings = append(out.Warnings, w)
			}
		})
	})()
	if err := (proto.FetchEnable{Patterns: []*proto.FetchRequestPattern{{URLPattern: "*"}}}).Call(page); err != nil {
		return nil, err
	}

	go events.EachEvent(func(e *proto.NetworkResponseReceived) {
		r := e.Response
		scope := evidence.ScopeOf(domain, r.URL)
		mu.Lock()
		defer mu.Unlock()
		if closed {
			return
		}
		out.Evidence = append(out.Evidence, evidence.Evidence{In: "net.request", Value: r.URL, URL: target, Scope: scope, Mode: evidence.Render})
		// Spec §4.4: a third-party response's headers describe the vendor's
		// servers, not the target.
		if scope != evidence.FirstParty {
			return
		}
		h := http.Header{}
		for name, v := range r.Headers {
			// The protocol joins repeated headers with line breaks.
			h[name] = strings.Split(v.String(), "\n")
		}
		out.Evidence = append(out.Evidence, headerEvidence("http.header", h, "", r.URL, scope, evidence.Render)...)
	})()

	p := page.Context(ctx)
	settle, stopSettle := context.WithTimeout(ctx, config.RenderSettleMax)
	defer stopSettle()
	waiting := page.Context(settle)
	idle := waiting.WaitRequestIdle(renderIdle, nil, nil, nil)
	if err := p.Navigate(target); err != nil {
		return nil, err
	}
	if err := waiting.WaitLoad(); err != nil && settle.Err() == nil {
		return nil, err
	}
	idle()
	if err := waiting.WaitStable(renderStable); err != nil && settle.Err() == nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// The event loops still append to out; what is read here is gathered
	// in read and added under mu at the end.
	read := &Rendered{}
	if settle.Err() != nil {
		read.Warnings = append(read.Warnings, fmt.Sprintf("page did not settle within %s; read as it was then", config.RenderSettleMax))
	}
	html, err := p.HTML()
	if err != nil {
		return nil, err
	}
	if len(dom) > 0 {
		frameDOM(p, target, domain, dom, config.RenderFrameDepth, read)
	}
	if len(globals) > 0 {
		gev, err := globalEvidence(p, target, globals)
		if err != nil {
			read.Warnings = append(read.Warnings, fmt.Sprintf("js.global: %v", err))
		}
		read.Evidence = append(read.Evidence, gev...)
	}
	cookies, err := inc.Context(ctx).GetCookies()
	if err != nil {
		return nil, err
	}
	for _, c := range cookies {
		host := strings.TrimPrefix(c.Domain, ".")
		read.Evidence = append(read.Evidence, evidence.Evidence{
			In: "http.cookie", Name: c.Name, Value: c.Value, URL: "https://" + host + c.Path,
			Scope: evidence.ScopeOf(domain, "https://"+host+"/"), Mode: evidence.Render,
		})
	}
	mu.Lock()
	defer mu.Unlock()
	closed = true
	out.HTML = html
	out.Evidence = append(out.Evidence, read.Evidence...)
	out.Warnings = append(out.Warnings, read.Warnings...)
	return out, nil
}

// decide lets a paused browser request continue or fails it. Denied
// destinations fail here with a warning; the browser proxy refuses them
// anyway, for requests this page-level interception does not see. -H values
// other than User-Agent are set only on requests on the target's origin
// that are not redirect hops, since the chain before a hop is not known
// here (see Fetcher.setHeaders), and removed from every other request.
func (b *Browser) decide(ctx context.Context, page *rod.Page, e *proto.FetchRequestPaused, target *url.URL, warn func(string)) {
	u, err := url.Parse(e.Request.URL)
	if err == nil {
		err = b.f.allowed(ctx, u)
	}
	if err != nil {
		warn(fmt.Sprintf("browser request to %s refused: %v", e.Request.URL, err))
		proto.FetchFailRequest{RequestID: e.RequestID, ErrorReason: proto.NetworkErrorReasonBlockedByClient}.Call(page)
		return
	}
	headers := map[string]string{}
	for name, v := range e.Request.Headers {
		headers[name] = v.String()
	}
	same := e.RedirectedRequestID == "" && sameOrigin(u, target)
	for _, h := range b.f.headers {
		if strings.EqualFold(h[0], "User-Agent") {
			continue
		}
		for name := range headers {
			if strings.EqualFold(name, h[0]) {
				delete(headers, name)
			}
		}
		if same {
			headers[h[0]] = h[1]
		}
	}
	entries := make([]*proto.FetchHeaderEntry, 0, len(headers))
	for name, v := range headers {
		entries = append(entries, &proto.FetchHeaderEntry{Name: name, Value: v})
	}
	proto.FetchContinueRequest{RequestID: e.RequestID, Headers: entries}.Call(page)
}

// globalsJS reads every path in one evaluation. A path that is missing, or
// whose property access throws, is left out; strings, numbers and booleans
// are stringified, anything else is recorded as present with an empty value
// (spec §4.4).
const globalsJS = `(paths) => {
	const out = {};
	for (const path of paths) {
		let v = window, ok = true;
		for (const k of path.split('.')) {
			try {
				if (v === null || v === undefined || !(k in Object(v))) { ok = false; break; }
				v = v[k];
			} catch (e) { ok = false; break; }
		}
		if (!ok || v === undefined) continue;
		const t = typeof v;
		out[path] = (t === 'string' || t === 'number' || t === 'boolean' || t === 'bigint') ? String(v) : '';
	}
	return out;
}`

func globalEvidence(p *rod.Page, target string, paths []string) ([]evidence.Evidence, error) {
	res, err := p.Eval(globalsJS, paths)
	if err != nil {
		return nil, err
	}
	values := res.Value.Map()
	var out []evidence.Evidence
	for _, path := range paths {
		if v, ok := values[path]; ok {
			out = append(out, evidence.Evidence{In: "js.global", Path: path, Value: v.Str(), URL: target, Scope: evidence.FirstParty, Mode: evidence.Render})
		}
	}
	return out, nil
}

// frameDOM evaluates the html.dom queries in the frames of p, down to depth
// levels, as evidence scoped by each frame's URL: what a third-party iframe
// holds counts as third party (spec §5.1). The top document is not read
// here: it is stored in the bundle and evaluated when judging.
func frameDOM(p *rod.Page, parentURL, domain string, queries [][2]string, depth int, out *Rendered) {
	if depth == 0 {
		return
	}
	frames, err := p.Elements("iframe, frame")
	if err != nil {
		out.Warnings = append(out.Warnings, fmt.Sprintf("frames of %s: %v", parentURL, err))
		return
	}
	for _, el := range frames {
		n, err := el.Describe(1, true)
		if err != nil {
			continue
		}
		// Chrome runs some frames in a process of their own, such as those
		// of always-isolated origins like accounts.google.com. Their element
		// carries no document, and they cannot be read through it (spec §4.4).
		if n.ContentDocument == nil {
			src := ""
			for i := 0; i+1 < len(n.Attributes); i += 2 {
				if n.Attributes[i] == "src" {
					src = n.Attributes[i+1]
				}
			}
			out.Warnings = append(out.Warnings, fmt.Sprintf("frame %q in %s runs in another process; not read", src, parentURL))
			continue
		}
		f, err := el.Frame()
		if err != nil {
			continue
		}
		res, err := f.Eval(`() => [location.href, document.documentElement ? document.documentElement.outerHTML : ""]`)
		if err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("frame in %s: %v", parentURL, err))
			continue
		}
		v := res.Value.Arr()
		frameURL, src := v[0].Str(), v[1].Str()
		// about:blank and srcdoc frames belong to the document that made them.
		if !strings.HasPrefix(frameURL, "http:") && !strings.HasPrefix(frameURL, "https:") {
			frameURL = parentURL
		}
		if doc, err := html.Parse(strings.NewReader(src)); err == nil {
			ev, w := DOMEvidence(doc, queries, frameURL, evidence.ScopeOf(domain, frameURL), evidence.Render)
			out.Evidence = append(out.Evidence, ev...)
			out.Warnings = append(out.Warnings, w...)
		}
		frameDOM(f, frameURL, domain, queries, depth-1, out)
	}
}

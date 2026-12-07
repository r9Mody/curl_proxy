package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/r9Mody/curl_proxy/internal/gateway"
)

// maxRedirects matches curl's default redirection ceiling.
const maxRedirects = 10

// gatewayTimeout is the hard API Gateway integration timeout.
const gatewayTimeout = 29 * time.Second

// hopByHop headers are connection-specific and must not be forwarded.
var hopByHop = []string{
	"Connection",
	"Keep-Alive",
	"Proxy-Authenticate",
	"Proxy-Authorization",
	"Te",
	"Trailer",
	"Transfer-Encoding",
	"Upgrade",
	"Host",
}

// Runner carries the dependencies needed to execute a request.
type Runner struct {
	Manager *gateway.Manager
	Stdout  io.Writer
	Stderr  io.Writer
}

// Run executes the request described by o and returns the final HTTP status
// code (0 if none) and an error if the transfer failed.
func (r *Runner) Run(ctx context.Context, o *Options) (int, error) {
	target, err := url.Parse(o.URL)
	if err != nil {
		return 0, fmt.Errorf("invalid URL %q: %w", o.URL, err)
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return 0, fmt.Errorf("unsupported URL scheme %q (only http and https)", target.Scheme)
	}

	body, err := resolveData(o.Data)
	if err != nil {
		return 0, err
	}
	method := resolveMethod(o, len(body) > 0)
	header := r.buildHeader(o, body)

	if o.Insecure {
		fmt.Fprintln(r.Stderr, "warning: TLS verification of the target is disabled (-k)")
	}

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if o.Insecure {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // #nosec G402 -- requested with -k
		client.Transport = tr
	}

	start := time.Now()
	var resp *http.Response
	redirects := 0

	for {
		origin := target.Scheme + "://" + target.Host
		base, gerr := r.Manager.Ensure(ctx, origin)
		if gerr != nil {
			return 0, gerr
		}
		invoke := buildInvokeURL(base, target)

		var reqBody io.Reader
		if body != nil {
			reqBody = bytes.NewReader(body)
		}
		req, rerr := http.NewRequestWithContext(ctx, method, invoke, reqBody)
		if rerr != nil {
			return 0, fmt.Errorf("building request: %w", rerr)
		}
		req.Header = cloneHeader(header)
		stripHopByHop(req.Header)

		if o.Verbose {
			r.logRequest(method, target, req.Header)
		}

		res, derr := client.Do(req)
		if derr != nil {
			return 0, r.describeError(derr, o, start)
		}

		if o.Verbose {
			r.logResponse(res)
		}

		if o.Location && isRedirect(res.StatusCode) && redirects < maxRedirects {
			loc := res.Header.Get("Location")
			if loc != "" {
				nextURL, perr := target.Parse(loc)
				if perr != nil {
					res.Body.Close()
					return res.StatusCode, fmt.Errorf("invalid redirect target %q: %w", loc, perr)
				}
				io.Copy(io.Discard, res.Body)
				res.Body.Close()
				redirects++
				target = nextURL
				method, body, header = adjustForRedirect(res.StatusCode, method, body, header)
				continue
			}
		}

		resp = res
		break
	}
	defer resp.Body.Close()

	size, err := r.writeOutput(o, target, resp)
	if err != nil {
		return resp.StatusCode, err
	}

	elapsed := time.Since(start)
	if o.WriteOut != "" {
		fmt.Fprint(r.Stdout, formatWriteOut(o.WriteOut, resp.StatusCode, target.String(), size, elapsed))
	}

	return resp.StatusCode, nil
}

// resolveMethod picks the HTTP method following curl's rules.
func resolveMethod(o *Options, hasBody bool) string {
	switch {
	case o.Head:
		return http.MethodHead
	case o.Method != "":
		return o.Method
	case hasBody:
		return http.MethodPost
	default:
		return http.MethodGet
	}
}

// resolveData joins the data flags into a single body, reading files and stdin
// as curl does. Multiple values are joined with '&'.
func resolveData(items []dataItem) ([]byte, error) {
	if len(items) == 0 {
		return nil, nil
	}
	var parts [][]byte
	for _, it := range items {
		b, err := resolveDataItem(it)
		if err != nil {
			return nil, err
		}
		parts = append(parts, b)
	}
	return bytes.Join(parts, []byte("&")), nil
}

func resolveDataItem(it dataItem) ([]byte, error) {
	if it.kind == dataRaw {
		return []byte(it.value), nil
	}
	if !strings.HasPrefix(it.value, "@") {
		return []byte(it.value), nil
	}

	name := it.value[1:]
	var raw []byte
	var err error
	if name == "-" {
		raw, err = io.ReadAll(os.Stdin)
	} else {
		raw, err = os.ReadFile(name)
	}
	if err != nil {
		return nil, fmt.Errorf("reading data from %q: %w", name, err)
	}

	if it.kind == dataAscii {
		// curl strips carriage returns and newlines for --data/-d.
		raw = bytes.ReplaceAll(raw, []byte("\r"), nil)
		raw = bytes.ReplaceAll(raw, []byte("\n"), nil)
	}
	return raw, nil
}

// buildHeader assembles the outgoing headers from the options.
func (r *Runner) buildHeader(o *Options, body []byte) http.Header {
	h := http.Header{}

	if !headerHasName(o.Headers, "User-Agent") {
		ua := o.UserAgent
		if ua == "" {
			ua = "curl_proxy/" + Version
		}
		h.Set("User-Agent", ua)
	} else if o.UserAgent != "" {
		h.Set("User-Agent", o.UserAgent)
	}

	if o.Referer != "" {
		h.Set("Referer", o.Referer)
	}
	if o.Cookie != "" {
		h.Set("Cookie", o.Cookie)
	}
	if o.User != "" {
		token := base64.StdEncoding.EncodeToString([]byte(o.User))
		h.Set("Authorization", "Basic "+token)
	}
	if len(body) > 0 && !headerHasName(o.Headers, "Content-Type") {
		h.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	// User-supplied headers are applied last so they can override defaults.
	for _, raw := range o.Headers {
		name, value, ok := splitHeader(raw)
		if !ok {
			continue
		}
		if value == "" {
			h.Del(name)
			continue
		}
		h.Set(name, value)
	}
	return h
}

// splitHeader parses a curl -H argument into a name and value. "Name:" removes
// the header (empty value); "Name;" sends it empty (treated here as removal).
func splitHeader(raw string) (name, value string, ok bool) {
	if idx := strings.IndexByte(raw, ':'); idx >= 0 {
		return strings.TrimSpace(raw[:idx]), strings.TrimSpace(raw[idx+1:]), true
	}
	if idx := strings.IndexByte(raw, ';'); idx >= 0 {
		return strings.TrimSpace(raw[:idx]), "", true
	}
	return "", "", false
}

func headerHasName(headers []string, name string) bool {
	for _, raw := range headers {
		n, _, ok := splitHeader(raw)
		if ok && strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

// buildInvokeURL appends the target path and query to the gateway invoke base.
func buildInvokeURL(base string, target *url.URL) string {
	p := target.EscapedPath()
	invoke := base + p
	if target.RawQuery != "" {
		invoke += "?" + target.RawQuery
	}
	return invoke
}

func cloneHeader(h http.Header) http.Header {
	out := make(http.Header, len(h))
	for k, v := range h {
		cp := make([]string, len(v))
		copy(cp, v)
		out[k] = cp
	}
	return out
}

func stripHopByHop(h http.Header) {
	for _, name := range hopByHop {
		h.Del(name)
	}
}

func isRedirect(code int) bool {
	switch code {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}

// adjustForRedirect applies curl's method/body rules when following a redirect.
func adjustForRedirect(code int, method string, body []byte, header http.Header) (string, []byte, http.Header) {
	switch code {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther:
		if method != http.MethodHead && method != http.MethodGet {
			method = http.MethodGet
			body = nil
			header = cloneHeader(header)
			header.Del("Content-Type")
			header.Del("Content-Length")
		}
	}
	return method, body, header
}

// writeOutput writes response headers and/or body to the chosen destination
// and returns the number of body bytes written.
func (r *Runner) writeOutput(o *Options, target *url.URL, resp *http.Response) (int64, error) {
	out, closeFn, err := r.outputWriter(o, target)
	if err != nil {
		return 0, err
	}
	defer closeFn()

	if o.Include || o.Head {
		if herr := writeHeaders(out, resp); herr != nil {
			return 0, herr
		}
	}
	if o.Head {
		// HEAD responses carry no body.
		return 0, nil
	}

	n, err := io.Copy(out, resp.Body)
	if err != nil {
		return n, fmt.Errorf("writing response body: %w", err)
	}
	return n, nil
}

// outputWriter resolves -o/-O to a file, or stdout otherwise.
func (r *Runner) outputWriter(o *Options, target *url.URL) (io.Writer, func(), error) {
	name := o.Output
	if name == "" && o.RemoteName {
		name = path.Base(target.EscapedPath())
		if name == "" || name == "/" || name == "." {
			return nil, nil, errors.New("remote file name has no path (use -o to name the file)")
		}
	}
	if name == "" {
		return r.Stdout, func() {}, nil
	}
	f, err := os.Create(name)
	if err != nil {
		return nil, nil, fmt.Errorf("creating output file %q: %w", name, err)
	}
	return f, func() { f.Close() }, nil
}

func writeHeaders(w io.Writer, resp *http.Response) error {
	if _, err := fmt.Fprintf(w, "%s %s\r\n", resp.Proto, resp.Status); err != nil {
		return err
	}
	keys := make([]string, 0, len(resp.Header))
	for k := range resp.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, v := range resp.Header[k] {
			if _, err := fmt.Fprintf(w, "%s: %s\r\n", k, v); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprint(w, "\r\n")
	return err
}

// logRequest prints the outgoing request line and headers to stderr, redacting
// credentials.
func (r *Runner) logRequest(method string, target *url.URL, h http.Header) {
	fmt.Fprintf(r.Stderr, "> %s %s\n", method, target.String())
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.EqualFold(k, "Authorization") {
			fmt.Fprintf(r.Stderr, "> %s: <redacted>\n", k)
			continue
		}
		for _, v := range h[k] {
			fmt.Fprintf(r.Stderr, "> %s: %s\n", k, v)
		}
	}
	fmt.Fprintln(r.Stderr, ">")
}

func (r *Runner) logResponse(resp *http.Response) {
	fmt.Fprintf(r.Stderr, "< %s %s\n", resp.Proto, resp.Status)
	keys := make([]string, 0, len(resp.Header))
	for k := range resp.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, v := range resp.Header[k] {
			fmt.Fprintf(r.Stderr, "< %s: %s\n", k, v)
		}
	}
	fmt.Fprintln(r.Stderr, "<")
}

// describeError turns transport errors into a user-facing message, calling out
// the 29-second API Gateway limit when the timing points to it.
func (r *Runner) describeError(err error, o *Options, start time.Time) error {
	elapsed := time.Since(start)
	timedOut := errors.Is(err, context.DeadlineExceeded)
	if !timedOut {
		var ne interface{ Timeout() bool }
		if errors.As(err, &ne) && ne.Timeout() {
			timedOut = true
		}
	}

	if timedOut {
		if o.MaxTimeSet && time.Duration(o.MaxTime*float64(time.Second)) < gatewayTimeout {
			return fmt.Errorf("request timed out after the -m limit of %gs", o.MaxTime)
		}
		return fmt.Errorf("request timed out after %s; API Gateway integrations are limited to 29 seconds", elapsed.Round(time.Second))
	}
	return fmt.Errorf("request failed: %w", err)
}

// formatWriteOut expands the supported -w variables and escape sequences.
func formatWriteOut(format string, code int, urlEffective string, size int64, total time.Duration) string {
	replacer := strings.NewReplacer(
		"%{http_code}", strconv.Itoa(code),
		"%{url_effective}", urlEffective,
		"%{size_download}", strconv.FormatInt(size, 10),
		"%{time_total}", strconv.FormatFloat(total.Seconds(), 'f', 6, 64),
		"\\n", "\n",
		"\\t", "\t",
		"\\r", "\r",
		"\\\\", "\\",
	)
	return replacer.Replace(format)
}

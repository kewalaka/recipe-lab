package importer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

const (
	// DefaultHTTPTimeout is the maximum time allowed for fetching an imported URL.
	DefaultHTTPTimeout = 15 * time.Second

	// MaxImportBodyBytes caps the downloaded response body at 5 MB.
	MaxImportBodyBytes = 5 << 20

	// DefaultMaxRedirects caps redirect hops when fetching a recipe URL.
	DefaultMaxRedirects = 5

	defaultUserAgent = "Mozilla/5.0 (compatible; RecipeLab/1.0; +https://recipelab.eat)"
)

var (
	// ErrInvalidURL indicates a malformed URL or non-http(s) scheme.
	ErrInvalidURL = errors.New("invalid or unsupported URL")

	// ErrBlockedAddress indicates an SSRF guard blocked a loopback, private, link-local, or metadata IP.
	ErrBlockedAddress = errors.New("blocked non-public IP address")

	// ErrFetchFailed indicates the upstream URL could not be fetched or returned a non-2xx status.
	ErrFetchFailed = errors.New("failed to fetch URL")

	// ErrBodyTooLarge indicates the response body exceeded MaxImportBodyBytes (5 MB).
	ErrBodyTooLarge = errors.New("response body exceeds 5 MB limit")
)

var blockedPrefixes = mustParsePrefixes([]string{
	// IPv4 unspecified / "this" network
	"0.0.0.0/8",
	// IPv4 loopback
	"127.0.0.0/8",
	// IPv4 RFC 1918 private networks
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	// IPv4 CGNAT / shared address space (includes Alibaba Cloud metadata 100.100.100.200)
	"100.64.0.0/10",
	// IPv4 link-local (includes AWS/Azure/GCP IMDS 169.254.169.254)
	"169.254.0.0/16",
	// IPv4 IETF protocol assignments & documentation/benchmarking ranges
	"192.0.0.0/24",
	"192.0.2.0/24",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	// IPv4 multicast & reserved/broadcast
	"224.0.0.0/4",
	"240.0.0.0/4",
	"255.255.255.255/32",
	// IPv6 unspecified & loopback
	"::/128",
	"::1/128",
	// IPv6 IPv4-mapped / translated prefixes (Unmap handles ::ffff:0:0/96, but keep explicit)
	"::ffff:0:0/96",
	"64:ff9b::/96",
	"64:ff9b:1::/48",
	// IPv6 discard-only & documentation
	"100::/64",
	"2001:db8::/32",
	// IPv6 Unique Local Addresses (ULA, RFC 4193) — includes AWS IPv6 IMDS fd00:ec2::254
	"fc00::/7",
	// IPv6 link-local & multicast
	"fe80::/10",
	"ff00::/8",
})

func mustParsePrefixes(cidrs []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		p, err := netip.ParsePrefix(c)
		if err != nil {
			panic(fmt.Sprintf("invalid CIDR %q: %v", c, err))
		}
		out = append(out, p)
	}
	return out
}

// IsBlockedAddr returns true if the IP address is invalid, unspecified, loopback,
// RFC 1918 private, CGNAT, link-local, multicast, or a cloud metadata endpoint.
// IPv4-mapped IPv6 addresses (e.g. ::ffff:127.0.0.1) are unmapped before checking.
func IsBlockedAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() {
		return true
	}
	for _, prefix := range blockedPrefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// SafeHTTPClientOptions configures the SSRF-safe HTTP client.
type SafeHTTPClientOptions struct {
	Timeout       time.Duration
	MaxRedirects  int
	LookupNetIP   func(ctx context.Context, network, host string) ([]netip.Addr, error)
	DialContext   func(ctx context.Context, network, address string) (net.Conn, error)
	AllowSocketIP func(addr netip.Addr) bool
}

// NewSafeHTTPClient constructs an *http.Client that blocks loopback, RFC 1918,
// link-local, and cloud metadata IPs on both the initial connection and every
// HTTP redirect hop, with a 15-second timeout and no environment proxy bypass.
func NewSafeHTTPClient(opts *SafeHTTPClientOptions) *http.Client {
	timeout := DefaultHTTPTimeout
	maxRedirects := DefaultMaxRedirects
	var lookupFn func(ctx context.Context, network, host string) ([]netip.Addr, error)
	var dialFn func(ctx context.Context, network, address string) (net.Conn, error)
	var allowSocketIP func(addr netip.Addr) bool

	if opts != nil {
		if opts.Timeout > 0 {
			timeout = opts.Timeout
		}
		if opts.MaxRedirects > 0 {
			maxRedirects = opts.MaxRedirects
		}
		lookupFn = opts.LookupNetIP
		dialFn = opts.DialContext
		allowSocketIP = opts.AllowSocketIP
	}

	if lookupFn == nil {
		resolver := net.DefaultResolver
		lookupFn = resolver.LookupNetIP
	}

	if dialFn == nil {
		baseDialer := &net.Dialer{
			Timeout:   timeout,
			KeepAlive: 15 * time.Second,
			Control: func(network, address string, c syscall.RawConn) error {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					return fmt.Errorf("%w: invalid dial address %q", ErrBlockedAddress, address)
				}
				ip, err := netip.ParseAddr(host)
				if err != nil {
					return fmt.Errorf("%w: non-literal dial address %q", ErrBlockedAddress, address)
				}
				if allowSocketIP != nil && allowSocketIP(ip) {
					return nil
				}
				if IsBlockedAddr(ip) {
					return fmt.Errorf("%w: %s", ErrBlockedAddress, ip)
				}
				return nil
			},
		}
		dialFn = baseDialer.DialContext
	}

	resolveAndValidate := func(ctx context.Context, host string) ([]netip.Addr, error) {
		host = strings.TrimSpace(host)
		if host == "" {
			return nil, fmt.Errorf("%w: empty host", ErrInvalidURL)
		}
		if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
			return nil, fmt.Errorf("%w: localhost is not allowed", ErrBlockedAddress)
		}
		if ip, err := netip.ParseAddr(host); err == nil {
			if IsBlockedAddr(ip) {
				return nil, fmt.Errorf("%w: %s", ErrBlockedAddress, ip)
			}
			return []netip.Addr{ip.Unmap()}, nil
		}
		addrs, err := lookupFn(ctx, "ip", host)
		if err != nil {
			return nil, fmt.Errorf("%w: DNS lookup failed for %q: %v", ErrFetchFailed, host, err)
		}
		if len(addrs) == 0 {
			return nil, fmt.Errorf("%w: no IP addresses found for %q", ErrFetchFailed, host)
		}
		validated := make([]netip.Addr, 0, len(addrs))
		for _, addr := range addrs {
			if IsBlockedAddr(addr) {
				return nil, fmt.Errorf("%w: host %q resolved to blocked address %s", ErrBlockedAddress, host, addr)
			}
			validated = append(validated, addr.Unmap())
		}
		return validated, nil
	}

	transport := &http.Transport{
		Proxy: nil, // Never allow HTTP_PROXY/HTTPS_PROXY to bypass SSRF checks.
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidURL, err)
			}
			addrs, err := resolveAndValidate(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, addr := range addrs {
				target := net.JoinHostPort(addr.String(), port)
				conn, err := dialFn(ctx, network, target)
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
		ExpectContinueTimeout: 1 * time.Second,
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("%w: stopped after %d redirects", ErrFetchFailed, maxRedirects)
			}
			if err := validateHTTPURL(req.URL); err != nil {
				return err
			}
			if _, err := resolveAndValidate(req.Context(), req.URL.Hostname()); err != nil {
				return err
			}
			return nil
		},
	}
}

func validateHTTPURL(u *url.URL) error {
	if u == nil {
		return ErrInvalidURL
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: scheme must be http or https", ErrInvalidURL)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return fmt.Errorf("%w: missing host", ErrInvalidURL)
	}
	if u.User != nil {
		return fmt.Errorf("%w: userinfo in URL is not permitted", ErrInvalidURL)
	}
	return nil
}

// FetchedPage holds the raw HTML/text payload and resolved URLs from a safe HTTP fetch.
type FetchedPage struct {
	RequestedURL string
	FinalURL     string
	CanonicalURL string
	ContentType  string
	Body         []byte
}

// FetchPage validates rawURL, fetches it using client (or a default SSRF-safe client),
// enforces a 2xx status code and a 5 MB body cap, and returns the page bytes.
func FetchPage(ctx context.Context, client *http.Client, rawURL string) (*FetchedPage, error) {
	trimmed := strings.TrimSpace(rawURL)
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidURL, err)
	}
	if err := validateHTTPURL(u); err != nil {
		return nil, err
	}

	if client == nil {
		client = NewSafeHTTPClient(nil)
	}

	timeout := client.Timeout
	if timeout <= 0 {
		timeout = DefaultHTTPTimeout
	}
	var cancel context.CancelFunc
	ctx, cancel = context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidURL, err)
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,text/plain;q=0.8,*/*;q=0.5")
	req.Header.Set("Accept-Language", "en-NZ,en-GB;q=0.9,en;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrBlockedAddress) || errors.Is(err, ErrInvalidURL) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %v", ErrFetchFailed, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: upstream returned HTTP %d", ErrFetchFailed, resp.StatusCode)
	}

	limited := io.LimitReader(resp.Body, MaxImportBodyBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("%w: reading response body: %v", ErrFetchFailed, err)
	}
	if len(body) > MaxImportBodyBytes {
		return nil, ErrBodyTooLarge
	}

	finalURL := u.String()
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}

	return &FetchedPage{
		RequestedURL: u.String(),
		FinalURL:     finalURL,
		CanonicalURL: CanonicalizeURL(finalURL),
		ContentType:  resp.Header.Get("Content-Type"),
		Body:         body,
	}, nil
}

// CanonicalizeURL normalizes a recipe URL for attribution and future deduplication:
// lowercases scheme and host, removes URL fragments and common tracking query parameters,
// and strips trailing slashes on non-root paths.
func CanonicalizeURL(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return strings.TrimSpace(rawURL)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""

	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			lk := strings.ToLower(k)
			if strings.HasPrefix(lk, "utm_") ||
				lk == "fbclid" ||
				lk == "gclid" ||
				lk == "mc_cid" ||
				lk == "mc_eid" ||
				lk == "ref" {
				q.Del(k)
			}
		}
		u.RawQuery = q.Encode()
	}

	if len(u.Path) > 1 {
		u.Path = strings.TrimRight(u.Path, "/")
	}
	return u.String()
}

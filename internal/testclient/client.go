package client

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

type Credentials struct {
	Operator string `json:"operator"`
	Device   string `json:"device"`
	CertPEM  string `json:"cert"`
	KeyPEM   string `json:"key"`
	CAPEM    string `json:"ca"`
}

type Client struct {
	base  string
	http  *http.Client
	creds Credentials
}

type APIError struct {
	Status  int
	Message string
	Code    string
}

func (e *APIError) Error() string { return fmt.Sprintf("%d: %s", e.Status, e.Message) }

func StatusOf(err error) int {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Status
	}
	return 0
}

func CodeOf(err error) string {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func Login(ctx context.Context, publicURL, code, deviceID string, knownCA ...string) (Credentials, error) {
	_, pin, ok := strings.Cut(strings.TrimSpace(code), ".")
	switch {
	case len(knownCA) > 0 && knownCA[0] != "":
		ca, err := ParseCertPEM([]byte(knownCA[0]))
		if err != nil {
			return Credentials{}, fmt.Errorf("stored CA: %w", err)
		}
		pin = Fingerprint(ca)
	case !ok:
		return Credentials{}, errors.New("device code missing CA fingerprint suffix")
	case len(pin) < MinPinLen:
		return Credentials{}, errors.New("this device code carries a short (old-format) CA fingerprint: create a new device code in the web console")
	}
	keyPEM, csrPEM, err := NewDeviceKeyAndCSR()
	if err != nil {
		return Credentials{}, err
	}
	hc := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true,
		VerifyConnection:   func(cs tls.ConnectionState) error { return verifyPinned(cs.PeerCertificates, pin) },
	}}}
	body, _ := json.Marshal(map[string]string{"key": strings.TrimSpace(code), "csr": string(csrPEM), "device": deviceID})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(publicURL, "/")+"/v1/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return Credentials{}, err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return Credentials{}, err
	}
	var out struct{ Cert, CA, Operator, Device string }
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return Credentials{}, err
	}
	ca, err := ParseCertPEM([]byte(out.CA))
	if err != nil || !strings.HasPrefix(Fingerprint(ca), pin) {
		return Credentials{}, errors.New("returned CA does not match pinned fingerprint")
	}
	return Credentials{Operator: out.Operator, Device: out.Device, CertPEM: out.Cert, KeyPEM: string(keyPEM), CAPEM: out.CA}, nil
}

const MinPinLen = 32

func verifyPinned(chain []*x509.Certificate, pin string) error {
	if len(chain) == 0 {
		return errors.New("no server certificate")
	}
	for _, c := range chain[1:] {
		if strings.HasPrefix(Fingerprint(c), pin) {
			pool := x509.NewCertPool()
			pool.AddCert(c)
			_, err := chain[0].Verify(x509.VerifyOptions{Roots: pool})
			return err
		}
	}
	return errors.New("server CA does not match the device code fingerprint")
}

func New(apiURL string, c Credentials) (*Client, error) {
	cert, err := tls.X509KeyPair([]byte(c.CertPEM), []byte(c.KeyPEM))
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(c.CAPEM)) {
		return nil, errors.New("invalid CA PEM")
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
		RootCAs:      pool,
	}}
	return &Client{base: strings.TrimRight(apiURL, "/"), http: &http.Client{Transport: tr}, creds: c}, nil
}

func (c *Client) Credentials() Credentials { return c.creds }

func checkStatus(resp *http.Response) error {
	if resp.StatusCode < 300 || resp.StatusCode == http.StatusNotModified {
		return nil
	}
	var e struct{ Error, Code string }
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = json.Unmarshal(b, &e)
	if e.Error == "" {
		e.Error = strings.TrimSpace(string(b))
	}
	return &APIError{Status: resp.StatusCode, Message: e.Error, Code: e.Code}
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader, hdr map[string]string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return err
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) postJSON(ctx context.Context, path string, in, out any) error {
	b, _ := json.Marshal(in)
	err := c.do(ctx, http.MethodPost, path, bytes.NewReader(b), map[string]string{"Content-Type": "application/json"}, out)
	return err
}

func filePath(eng, p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return "/v1/eng/" + url.PathEscape(eng) + "/files/" + strings.Join(segs, "/")
}

type PutOptions struct {
	IfMatch     string
	IfNoneMatch bool
}

type PutResult struct {
	ETag  string `json:"etag"`
	Seq   int64  `json:"seq"`
	Owner string `json:"owner"`
	Size  int64  `json:"size"`
}

func (c *Client) Put(ctx context.Context, eng, p string, data []byte, o PutOptions) (PutResult, error) {
	sum := sha256.Sum256(data)
	h := map[string]string{"X-Content-SHA256": hex.EncodeToString(sum[:])}
	if o.IfMatch != "" {
		h["If-Match"] = `"` + o.IfMatch + `"`
	}
	if o.IfNoneMatch {
		h["If-None-Match"] = "*"
	}
	body := data
	if z := gzipIfWorthIt(p, data); z != nil {
		body = z
		h["Content-Encoding"] = "gzip"
	}
	var res PutResult
	err := c.do(ctx, http.MethodPut, filePath(eng, p), bytes.NewReader(body), h, &res)
	return res, err
}

func gzipIfWorthIt(p string, data []byte) []byte {
	if len(data) < 1024 || !compressiblePath(p) {
		return nil
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if _, err := zw.Write(data); err != nil || zw.Close() != nil {
		return nil
	}
	if buf.Len() > len(data)*9/10 {
		return nil
	}
	return buf.Bytes()
}

var incompressibleExt = map[string]bool{
	".gz": true, ".tgz": true, ".zip": true, ".7z": true, ".xz": true, ".bz2": true, ".zst": true, ".rar": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".mp4": true, ".mov": true, ".mp3": true,
	".pdf": true, ".docx": true, ".xlsx": true, ".pptx": true, ".jar": true, ".apk": true, ".ipa": true, ".kdbx": true,
}

func compressiblePath(p string) bool { return !incompressibleExt[strings.ToLower(path.Ext(p))] }

type File struct {
	Data  []byte
	ETag  string
	Owner string
	Seq   int64
}

func (c *Client) Get(ctx context.Context, eng, p string) (File, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.base+filePath(eng, p), nil)
	resp, err := c.http.Do(req)
	if err != nil {
		return File{}, err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return File{}, err
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return File{}, err
	}
	seq, _ := strconv.ParseInt(resp.Header.Get("X-Seq"), 10, 64)
	etag := strings.Trim(resp.Header.Get("ETag"), `"`)

	if sum := sha256.Sum256(data); etag != "" && hex.EncodeToString(sum[:]) != etag {
		return File{}, fmt.Errorf("download of %s failed integrity check", p)
	}
	return File{Data: data, ETag: etag, Owner: resp.Header.Get("X-Owner"), Seq: seq}, nil
}

func (c *Client) Delete(ctx context.Context, eng, p, ifMatch string) error {
	h := map[string]string{}
	if ifMatch != "" {
		h["If-Match"] = `"` + ifMatch + `"`
	}
	err := c.do(ctx, http.MethodDelete, filePath(eng, p), nil, h, nil)
	return err
}

type Change struct {
	Seq   int64     `json:"seq"`
	Path  string    `json:"path"`
	Op    string    `json:"op"`
	Owner string    `json:"owner"`
	ETag  string    `json:"etag"`
	Size  int64     `json:"size"`
	Actor string    `json:"actor"`
	TS    time.Time `json:"ts"`
}

type ChangesPage struct {
	Changes []Change `json:"changes"`
	Next    int64    `json:"next"`
	More    bool     `json:"more"`
}

func (c *Client) Changes(ctx context.Context, eng string, since int64, limit int) (ChangesPage, error) {
	var p ChangesPage
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/eng/%s/changes?since=%d&limit=%d", url.PathEscape(eng), since, limit), nil, nil, &p)
	return p, err
}

type FileMeta struct {
	Path    string    `json:"path"`
	Owner   string    `json:"owner"`
	ETag    string    `json:"etag"`
	Size    int64     `json:"size"`
	Seq     int64     `json:"seq"`
	Updated time.Time `json:"updated"`
}

type Snapshot struct {
	Files []FileMeta `json:"files"`
	Seq   int64      `json:"seq"`
}

func (c *Client) Snapshot(ctx context.Context, eng string) (Snapshot, error) {
	var s Snapshot
	err := c.do(ctx, http.MethodGet, "/v1/eng/"+url.PathEscape(eng)+"/snapshot", nil, nil, &s)
	return s, err
}

type Membership struct {
	Engagement string `json:"engagement"`
	Role       string `json:"role"`
}

type Me struct {
	Operator     string       `json:"operator"`
	Device       string       `json:"device"`
	Admin        bool         `json:"admin"`
	CertNotAfter time.Time    `json:"cert_not_after"`
	Memberships  []Membership `json:"memberships"`
}

func (c *Client) Me(ctx context.Context) (Me, error) {
	var m Me
	err := c.do(ctx, http.MethodGet, "/v1/me", nil, nil, &m)
	return m, err
}

func (c *Client) Members(ctx context.Context, eng string) (map[string]string, error) {
	m := map[string]string{}
	err := c.do(ctx, http.MethodGet, "/v1/eng/"+url.PathEscape(eng)+"/members", nil, nil, &m)
	return m, err
}

func (c *Client) Renew(ctx context.Context) (Credentials, error) {
	csr, err := CSRForKey([]byte(c.creds.KeyPEM))
	if err != nil {
		return Credentials{}, err
	}
	var out struct{ Cert, CA string }
	if err := c.postJSON(ctx, "/v1/renew", map[string]string{"csr": string(csr)}, &out); err != nil {
		return Credentials{}, err
	}
	n := c.creds
	n.CertPEM, n.CAPEM = out.Cert, out.CA
	return n, nil
}

func (c *Client) CreateEngagement(ctx context.Context, id string) error {
	return c.postJSON(ctx, "/v1/admin/engagements", map[string]string{"id": id}, nil)
}

func (c *Client) SetMember(ctx context.Context, eng, operator, role string) error {
	return c.postJSON(ctx, "/v1/admin/members", map[string]string{"engagement": eng, "operator": operator, "role": role}, nil)
}

func (c *Client) RemoveMember(ctx context.Context, eng, operator string) error {
	q := url.Values{"engagement": {eng}, "operator": {operator}}
	err := c.do(ctx, http.MethodDelete, "/v1/admin/members?"+q.Encode(), nil, nil, nil)
	return err
}

func (c *Client) Revoke(ctx context.Context, operator, device string) error {
	return c.postJSON(ctx, "/v1/admin/revoke", map[string]string{"operator": operator, "device": device}, nil)
}

type NewBroadcast struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	Path     string `json:"path,omitempty"`
	Agent    string `json:"agent,omitempty"`
}

type Broadcast struct {
	ID        int64     `json:"id"`
	Operator  string    `json:"operator"`
	Device    string    `json:"device"`
	Agent     string    `json:"agent"`
	Kind      string    `json:"kind"`
	Severity  string    `json:"severity"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Path      string    `json:"path"`
	CreatedAt time.Time `json:"created_at"`
}

type BroadcastList struct {
	Broadcasts []Broadcast `json:"broadcasts"`
	Latest     int64       `json:"latest"`
}

func (c *Client) PostBroadcast(ctx context.Context, eng string, b NewBroadcast) (Broadcast, error) {
	return c.PostBroadcastJSON(ctx, eng, b)
}

func (c *Client) PostBroadcastJSON(ctx context.Context, eng string, body any) (Broadcast, error) {
	var out Broadcast
	err := c.postJSON(ctx, "/v1/eng/"+url.PathEscape(eng)+"/broadcasts", body, &out)
	return out, err
}

func (c *Client) ListBroadcasts(ctx context.Context, eng string, after int64, limit int) (BroadcastList, error) {
	q := url.Values{"after": {strconv.FormatInt(after, 10)}}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var out BroadcastList
	err := c.do(ctx, http.MethodGet, "/v1/eng/"+url.PathEscape(eng)+"/broadcasts?"+q.Encode(), nil, nil, &out)
	return out, err
}

func (c *Client) EventsData(pctx context.Context, eng string, idle time.Duration, onEvent func(name, data string)) error {
	return c.events(pctx, eng, idle, onEvent)
}

func (c *Client) Events(pctx context.Context, eng string, idle time.Duration, onEvent func(name string)) error {
	return c.events(pctx, eng, idle, func(name, _ string) { onEvent(name) })
}

func (c *Client) events(pctx context.Context, eng string, idle time.Duration, onEvent func(name, data string)) error {
	ctx, cancel := context.WithCancel(pctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/v1/eng/"+url.PathEscape(eng)+"/events", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return err
	}

	alive := make(chan struct{}, 1)
	go func() {
		t := time.NewTimer(idle)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-alive:
				if !t.Stop() {
					<-t.C
				}
				t.Reset(idle)
			case <-t.C:
				cancel()
				return
			}
		}
	}()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 4096), 64<<10)
	name, data := "", ""
	for sc.Scan() {
		select {
		case alive <- struct{}{}:
		default:
		}
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event:"):
			name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		case line == "":
			if name != "" {
				onEvent(name, data)
			}
			name, data = "", ""
		}
	}
	switch {
	case pctx.Err() != nil:
		return pctx.Err()
	case ctx.Err() != nil:
		return errors.New("event stream went silent")
	case sc.Err() != nil:
		return sc.Err()
	}
	return io.EOF
}

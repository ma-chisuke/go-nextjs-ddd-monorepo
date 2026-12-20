package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The request get-vanilla of the test suite of Signature Version 4 that AWS
// publishes, with the example credentials of its documentation.
const (
	exampleSigningKey = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"
	exampleAuth       = "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, " +
		"SignedHeaders=host;x-amz-date, Signature=5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"
)

func vanilla(t *testing.T) *http.Request {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.amazonaws.com/", http.NoBody)
	r.Header.Set("X-Amz-Date", "20150830T123600Z")
	r.Header.Set("Authorization", exampleAuth)
	return r
}

func TestVerify(t *testing.T) {
	tests := []struct {
		name    string
		change  func(r *http.Request)
		body    string
		secret  string
		verdict string
	}{
		{name: "valid", change: func(*http.Request) {}, secret: exampleSigningKey, verdict: "valid"},
		{name: "another secret", change: func(*http.Request) {}, secret: "other", verdict: "the signature does not match the request"},
		{name: "another host", change: func(r *http.Request) { r.Host = "other.amazonaws.com" }, secret: exampleSigningKey, verdict: "the signature does not match the request"},
		{name: "another body", change: func(*http.Request) {}, body: "x", secret: exampleSigningKey, verdict: "the signature does not match the request"},
		{name: "unsigned", change: func(r *http.Request) { r.Header.Del("Authorization") }, secret: exampleSigningKey, verdict: "no Authorization header of AWS4-HMAC-SHA256"},
		{name: "another day", change: func(r *http.Request) { r.Header.Set("X-Amz-Date", "20150831T000000Z") }, secret: exampleSigningKey, verdict: "X-Amz-Date is missing or not of the day of the credential"},
		{
			name: "date unsigned",
			change: func(r *http.Request) {
				r.Header.Set("Authorization", strings.Replace(exampleAuth, "host;x-amz-date", "host", 1))
			},
			secret:  exampleSigningKey,
			verdict: "the signed headers lack host or x-amz-date",
		},
		{
			name:    "wrong hash",
			change:  func(r *http.Request) { r.Header.Set("X-Amz-Content-Sha256", "00") },
			secret:  exampleSigningKey,
			verdict: "X-Amz-Content-Sha256 is not the hash of the body",
		},
		{
			name: "short credential",
			change: func(r *http.Request) {
				r.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service, SignedHeaders=host, Signature=00")
			},
			secret:  exampleSigningKey,
			verdict: "the credential is not <key>/<date>/<region>/<service>/aws4_request",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := vanilla(t)
			tt.change(r)
			region, service, verdict := verify(r, []byte(tt.body), tt.secret)
			if verdict != tt.verdict {
				t.Fatalf("verdict = %q, want %q", verdict, tt.verdict)
			}
			if verdict == "valid" && (region != "us-east-1" || service != "service") {
				t.Fatalf("scope = %s/%s, want us-east-1/service", region, service)
			}
		})
	}
}

func compressed(t *testing.T, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInspect(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tests := []struct {
		name               string
		body               []byte
		encoding           string
		wantSpan, wantMetr bool
	}{
		{name: "span, compressed", body: compressed(t, traces(now)), encoding: "gzip", wantSpan: true},
		{name: "metric, compressed", body: compressed(t, metrics(now)), encoding: "gzip", wantMetr: true},
		{name: "span, plain", body: traces(now), wantSpan: true},
		{name: "not gzip", body: traces(now), encoding: "gzip"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://xray.ap-northeast-1.amazonaws.com/v1/traces", bytes.NewReader(tt.body))
			r.Header.Set("Content-Encoding", tt.encoding)
			r.Header.Set("X-Aws-Log-Group", "/stg/reservation")
			r.Header.Set("X-Aws-Log-Stream", "spans")
			rec := inspect(r, exampleSigningKey)
			if rec.HoldsSpan != tt.wantSpan || rec.HoldsMetric != tt.wantMetr {
				t.Fatalf("holds span %v, metric %v; want %v, %v", rec.HoldsSpan, rec.HoldsMetric, tt.wantSpan, tt.wantMetr)
			}
			if rec.Path != "/v1/traces" || rec.Host != "xray.ap-northeast-1.amazonaws.com" || rec.LogGroup != "/stg/reservation" || rec.LogStream != "spans" {
				t.Fatalf("record = %+v", rec)
			}
			if rec.Signature != "no Authorization header of AWS4-HMAC-SHA256" {
				t.Fatalf("signature = %q", rec.Signature)
			}
		})
	}
}

func TestBytesField(t *testing.T) {
	// A length of 300 takes two bytes of varint: 0xac 0x02.
	field := bytesField(1, make([]byte, 300))
	if !bytes.Equal(field[:3], []byte{0x0a, 0xac, 0x02}) || len(field) != 303 {
		t.Fatalf("field starts with % x and has %d bytes", field[:3], len(field))
	}
}

func TestSend(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	refused := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		defer mu.Unlock()
		// The first request finds the collector not ready yet.
		if refused {
			refused = false
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		paths = append(paths, r.URL.Path+" "+r.Header.Get("Content-Type"))
	}))
	defer server.Close()
	if err := send(context.Background(), server.URL+"/", 10*time.Second, time.Now()); err != nil {
		t.Fatal(err)
	}
	want := []string{"/v1/traces application/x-protobuf", "/v1/metrics application/x-protobuf"}
	if !slices.Equal(paths, want) {
		t.Fatalf("paths = %q, want %q", paths, want)
	}
}

func TestSendGivesUp(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	err := send(context.Background(), server.URL, time.Second, time.Now())
	if err == nil || !strings.Contains(err.Error(), "/v1/traces: the collector answered 503") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"other"}, {"serve"}, {"send", "-unknown"}} {
		var stderr bytes.Buffer
		if code := run(args, &stderr); code != exitUsage || !strings.Contains(stderr.String(), "usage: otlp-standin serve") {
			t.Fatalf("run(%q) = %d, %q", args, code, stderr.String())
		}
	}
}

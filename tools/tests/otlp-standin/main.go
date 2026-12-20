// Command otlp-standin stands in for the OTLP endpoints of AWS X-Ray and
// Amazon CloudWatch in the test of the image of the collector
// (tools/scripts/collector-image.sh), which AWS Emulator does not serve. It
// also sends the collector one span and one metric, as a process of a task
// would.
//
// Usage:
//
//	otlp-standin serve -dir <dir> -region <region> -secret <key> [-addr <host:port>]
//	otlp-standin send [-wait <duration>]
//
// serve makes a certificate for xray.<region>.amazonaws.com and
// monitoring.<region>.amazonaws.com, writes it to <dir>/ca.pem for the
// collector to trust (SSL_CERT_FILE), and answers every request over HTTPS
// with an empty success, as the endpoints answer an export that they took.
// It writes one line of JSON for each request to <dir>/requests.jsonl: the
// path, the host, the headers that name the log group of the spans, whether
// the Signature Version 4 of the request is valid for the secret access key
// <key>, and whether the body holds the span or the metric that send sends.
// Both files are for the user that runs the command alone; the test lets the
// collector read the certificate.
//
// send posts the span to http://127.0.0.1:4318/v1/traces and the metric to
// /v1/metrics there, the receiver of the collector (infra/collector), as
// OTLP over HTTP in protobuf, and tries again until the collector takes them
// or the time runs out.
//
// The exit status is 0 on success, 1 on a failure, and 2 on a usage error.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const usage = "usage: otlp-standin serve -dir <dir> -region <region> -secret <key> [-addr <host:port>]\n" +
	"       otlp-standin send [-wait <duration>]\n"

// Exit statuses.
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

// What send sends, and serve looks for in each body.
const (
	serviceName = "collector-check"
	spanName    = "collector-check-span"
	metricName  = "collector.check.value"
)

// The receiver of the collector, where a process sends (infra/collector).
const receiver = "http://127.0.0.1:4318"

// The largest body that the endpoint of the traces accepts, decompressed.
const maxBody = 20 << 20

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = io.WriteString(stderr, usage)
		return exitUsage
	}
	flags := flag.NewFlagSet("otlp-standin "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {}
	var err error
	switch args[0] {
	case "serve":
		dir := flags.String("dir", "", "the directory for ca.pem and requests.jsonl")
		region := flags.String("region", "", "the Region of the endpoints")
		secret := flags.String("secret", "", "the secret access key that signs the requests")
		addr := flags.String("addr", "127.0.0.1:443", "the address to listen on")
		if flags.Parse(args[1:]) != nil || *dir == "" || *region == "" || *secret == "" {
			_, _ = io.WriteString(stderr, usage)
			return exitUsage
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err = serve(ctx, *dir, *region, *secret, *addr)
	case "send":
		wait := flags.Duration("wait", 30*time.Second, "how long to try")
		if flags.Parse(args[1:]) != nil {
			_, _ = io.WriteString(stderr, usage)
			return exitUsage
		}
		err = send(context.Background(), receiver, *wait, time.Now())
	default:
		_, _ = io.WriteString(stderr, usage)
		return exitUsage
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "otlp-standin: %v\n", err)
		return exitFailure
	}
	return exitOK
}

// The stand-in of the endpoints ------------------------------------------------

// record is what serve writes for one request.
type record struct {
	Method          string `json:"method"`
	Host            string `json:"host"`
	Path            string `json:"path"`
	ContentType     string `json:"content_type"`
	ContentEncoding string `json:"content_encoding"`
	LogGroup        string `json:"log_group"`
	LogStream       string `json:"log_stream"`
	// The Region and the service of the scope of the signature, and "valid"
	// or why the signature is not.
	Region      string `json:"region"`
	Service     string `json:"service"`
	Signature   string `json:"signature"`
	HoldsSpan   bool   `json:"holds_span"`
	HoldsMetric bool   `json:"holds_metric"`
}

func serve(ctx context.Context, dir, region, secret, addr string) error {
	cert, certPEM, err := certificate([]string{"xray." + region + ".amazonaws.com", "monitoring." + region + ".amazonaws.com"})
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	out, err := root.OpenFile("requests.jsonl", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	var mu sync.Mutex
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		line, err := json.Marshal(inspect(r, secret))
		if err == nil {
			mu.Lock()
			_, err = out.Write(append(line, '\n'))
			mu.Unlock()
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	})
	config := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, TLSConfig: config}
	var listenConfig net.ListenConfig
	plain, err := listenConfig.Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	// The certificate is written once the port is open, so that whoever
	// waits for the file may connect at once.
	if err := writeFile(root, "ca.pem", certPEM); err != nil {
		_ = plain.Close()
		return err
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	if err := server.Serve(tls.NewListener(plain, config)); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// writeFile writes the file under a temporary name first, so that a reader
// never sees half of it.
func writeFile(root *os.Root, name string, data []byte) error {
	tmp := name + ".tmp"
	if err := root.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}

// certificate makes a self-signed certificate for the names, which is its
// own authority.
func certificate(names []string) (tls.Certificate, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	serial, err := rand.Int(rand.Reader, big.NewInt(math.MaxInt64))
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: names[0]},
		DNSNames:              names,
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, certPEM, nil
}

// inspect reads one request into its record.
func inspect(r *http.Request, secret string) record {
	rec := record{
		Method:          r.Method,
		Host:            r.Host,
		Path:            r.URL.Path,
		ContentType:     r.Header.Get("Content-Type"),
		ContentEncoding: r.Header.Get("Content-Encoding"),
		LogGroup:        r.Header.Get("X-Aws-Log-Group"),
		LogStream:       r.Header.Get("X-Aws-Log-Stream"),
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		rec.Signature = "the body could not be read: " + err.Error()
		return rec
	}
	rec.Region, rec.Service, rec.Signature = verify(r, body, secret)
	plain := body
	if rec.ContentEncoding == "gzip" {
		plain = gunzip(body)
	}
	rec.HoldsSpan = bytes.Contains(plain, []byte(spanName))
	rec.HoldsMetric = bytes.Contains(plain, []byte(metricName))
	return rec
}

// gunzip is the body decompressed, or nothing if it is not gzip.
func gunzip(body []byte) []byte {
	reader, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	plain, err := io.ReadAll(io.LimitReader(reader, maxBody+1))
	if err != nil {
		return nil
	}
	return plain
}

// verify checks the Signature Version 4 of a request: the Region and the
// service of its scope, and "valid" or why it is not. It computes the hash of
// the body that came, so a signature of another body, such as the body before
// its compression, is not valid.
func verify(r *http.Request, body []byte, secret string) (region, service, verdict string) {
	const algorithm = "AWS4-HMAC-SHA256"
	rest, ok := strings.CutPrefix(r.Header.Get("Authorization"), algorithm+" ")
	if !ok {
		return "", "", "no Authorization header of " + algorithm
	}
	parts := map[string]string{}
	for field := range strings.SplitSeq(rest, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(field), "=")
		parts[name] = value
	}
	scope := strings.Split(parts["Credential"], "/")
	if len(scope) != 5 || scope[4] != "aws4_request" {
		return "", "", "the credential is not <key>/<date>/<region>/<service>/aws4_request"
	}
	day, region, service := scope[1], scope[2], scope[3]
	amzDate := r.Header.Get("X-Amz-Date")
	if !strings.HasPrefix(amzDate, day) {
		return region, service, "X-Amz-Date is missing or not of the day of the credential"
	}
	signed := strings.Split(parts["SignedHeaders"], ";")
	if !slices.Contains(signed, "host") || !slices.Contains(signed, "x-amz-date") {
		return region, service, "the signed headers lack host or x-amz-date"
	}
	payload := sha256.Sum256(body)
	payloadHash := hex.EncodeToString(payload[:])
	if claimed := r.Header.Get("X-Amz-Content-Sha256"); claimed != "" && claimed != payloadHash {
		return region, service, "X-Amz-Content-Sha256 is not the hash of the body"
	}
	hashed := sha256.Sum256([]byte(canonicalRequest(r, signed, payloadHash)))
	stringToSign := strings.Join([]string{algorithm, amzDate, strings.Join(scope[1:], "/"), hex.EncodeToString(hashed[:])}, "\n")
	key := []byte("AWS4" + secret)
	for _, part := range []string{day, region, service, "aws4_request"} {
		key = mac(key, part)
	}
	want := hex.EncodeToString(mac(key, stringToSign))
	if !hmac.Equal([]byte(want), []byte(parts["Signature"])) {
		return region, service, "the signature does not match the request"
	}
	return region, service, "valid"
}

// canonicalRequest is the canonical request of Signature Version 4, for a
// path without characters to escape.
func canonicalRequest(r *http.Request, signed []string, payloadHash string) string {
	headers := make([]string, 0, len(signed))
	for _, name := range signed {
		var values []string
		switch {
		case name == "host":
			values = []string{r.Host}
		case name == "content-length" && r.Header.Get("Content-Length") == "":
			values = []string{strconv.FormatInt(r.ContentLength, 10)}
		default:
			for _, value := range r.Header.Values(name) {
				values = append(values, strings.Join(strings.Fields(value), " "))
			}
		}
		headers = append(headers, name+":"+strings.Join(values, ",")+"\n")
	}
	path := r.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	return strings.Join([]string{r.Method, path, r.URL.RawQuery, strings.Join(headers, ""), strings.Join(signed, ";"), payloadHash}, "\n")
}

func mac(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(data))
	return h.Sum(nil)
}

// The sender --------------------------------------------------------------------

func send(ctx context.Context, endpoint string, wait time.Duration, now time.Time) error {
	base := strings.TrimSuffix(endpoint, "/")
	deadline := time.Now().Add(wait)
	exports := []struct {
		path string
		body []byte
	}{
		{"/v1/traces", traces(now)},
		{"/v1/metrics", metrics(now)},
	}
	for _, export := range exports {
		for {
			err := post(ctx, base+export.path, export.body)
			if err == nil {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("%s: %w", export.path, err)
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	return nil
}

func post(ctx context.Context, url string, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the collector answered %s", resp.Status)
	}
	return nil
}

// The messages of OTLP, written field by field in the wire format of
// protobuf (opentelemetry-proto, collector/*/v1/*_service.proto).

// traces is an ExportTraceServiceRequest with one server span of
// serviceName.
func traces(now time.Time) []byte {
	span := slices.Concat(
		bytesField(1, bytes.Repeat([]byte{0x4b}, 16)), // trace_id
		bytesField(2, bytes.Repeat([]byte{0x5a}, 8)),  // span_id
		bytesField(5, []byte(spanName)),
		varintField(6, 2), // SPAN_KIND_SERVER
		timeField(7, now.Add(-time.Millisecond)),
		timeField(8, now),
	)
	scopeSpans := slices.Concat(bytesField(1, scope()), bytesField(2, span))
	return bytesField(1, slices.Concat(bytesField(1, resource()), bytesField(2, scopeSpans)))
}

// metrics is an ExportMetricsServiceRequest with one gauge of serviceName.
func metrics(now time.Time) []byte {
	point := slices.Concat(timeField(3, now), doubleField(4, 1))
	metric := slices.Concat(
		bytesField(1, []byte(metricName)),
		bytesField(3, []byte("s")),
		bytesField(5, bytesField(1, point)), // a gauge with one data point
	)
	scopeMetrics := slices.Concat(bytesField(1, scope()), bytesField(2, metric))
	return bytesField(1, slices.Concat(bytesField(1, resource()), bytesField(2, scopeMetrics)))
}

func resource() []byte {
	attribute := slices.Concat(bytesField(1, []byte("service.name")), bytesField(2, bytesField(1, []byte(serviceName))))
	return bytesField(1, attribute)
}

func scope() []byte {
	return bytesField(1, []byte("otlp-standin"))
}

func varintField(number, value uint64) []byte {
	return binary.AppendUvarint(tag(number, 0), value)
}

// timeField is a fixed64 of the nanoseconds since 1970.
func timeField(number uint64, t time.Time) []byte {
	field, err := binary.Append(tag(number, 1), binary.LittleEndian, t.UnixNano())
	if err != nil {
		panic(err) // an int64 always encodes
	}
	return field
}

func doubleField(number uint64, value float64) []byte {
	return binary.LittleEndian.AppendUint64(tag(number, 1), math.Float64bits(value))
}

func bytesField(number uint64, value []byte) []byte {
	return append(binary.AppendUvarint(tag(number, 2), uint64(len(value))), value...)
}

func tag(number, wireType uint64) []byte {
	return binary.AppendUvarint(nil, number<<3|wireType)
}

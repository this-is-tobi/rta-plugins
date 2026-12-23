package main

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"iter"
	stdnet "net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/minio/minio-go/v7/pkg/s3utils"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// connFields are the inputs every capability here shares.
//
// address/region/tls default to a local MinIO's own defaults (127.0.0.1:9000,
// plain HTTP) rather than a real AWS endpoint, the same reason plugins/vault
// defaults address to a local `vault server -dev` — zero config should reach
// something a person can actually stand up and try this against, not a SaaS
// endpoint that needs an account first. Real S3 (or R2, or Ceph) is an
// operator's own config: address: s3.amazonaws.com, tls: true.
//
// access-key mirrors pg's `user`: identifying, not secret, Config-settable.
// secret-key mirrors pg's `password` and vault's `token`: Secret, Local, and
// EnvFallback, so an MCP server resolves it from RTA_S3_SECRET_KEY rather
// than an agent ever supplying or inventing one.
// Every field here is Local, and that is the security property rather than a
// detail — the same reasoning plugins/pg's own connFields documents at
// length. Together they name which endpoint this call
// reaches and as whom, and an MCP caller may not choose that: an agent that
// could set `address` could point rta at a bucket it controls and have the
// host supply $RTA_S3_SECRET_KEY beside it. They remain Config-backed and
// remain ordinary flags for a person at a terminal.
func connFields() []plugin.Field {
	return []plugin.Field{
		// One input holding host[:port], which is the address role. This is
		// the shape that made a two-role Host/Port scheme unworkable and the
		// reason the roles are what they are.
		{Name: "address", Type: plugin.String, Default: "127.0.0.1:9000", Config: "address",
			Local: true, Endpoint: plugin.EndpointAddress, Help: "S3-compatible service address, host[:port]"},
		{Name: "region", Type: plugin.String, Default: "us-east-1", Config: "region",
			Local: true, Help: "bucket region"},
		// Local for the downgrade reason rather than the redirect one: an
		// agent that could set this could ask for plaintext against an
		// endpoint the operator configured as HTTPS.
		{Name: "tls", Type: plugin.Bool, Default: false, Config: "tls",
			Local: true, Endpoint: plugin.EndpointTLS,
			Help: "use HTTPS (a local MinIO ordinarily does not)"},
		{Name: "access-key", Type: plugin.String, Config: "access-key",
			Local: true, Help: "access key ID"},
		{Name: "secret-key", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "secret access key"},
		// Local for the same reason plugins/etcd's own ca-file is: it is read
		// off this machine's disk, not held as a value rta's own store could
		// manage. Not a plugin.Secret, and deliberately: a CA certificate is
		// the public half of a key pair — it is what a CA hands out for
		// wide distribution so anyone can verify what it signed, the same
		// reason a browser or an OS trust store ships thousands of them in
		// the clear. Nothing about it needs secrecy; ca-file only needs Local
		// for the same file-read-primitive reason address does, not because
		// its contents are sensitive.
		{Name: "ca-file", Type: plugin.String, Default: "", Config: "ca-file",
			Local: true, Help: "PEM bundle of the CA to verify the server against, in place of this machine's own trust store"},
		// The name the certificate is checked for when it is not the host
		// dialled — above all through a kube: or ssh: forward, whose end is
		// 127.0.0.1 whatever the server is called, and which a service's
		// certificate names only by luck. Checked as strictly as the host would
		// have been: it moves the check, never loosens it. Local for the reason
		// tls is: what a certificate has to prove is the operator's to say.
		{Name: "tls-server-name", Type: plugin.String, Default: "", Config: "tls-server-name",
			Local: true, Help: "name to check the server's certificate for, in place of the address's host"},
	}
}

// connect opens a client. minio-go's New never itself dials the network — it
// only parses the endpoint and builds the signer — so a bad endpoint or a
// dead server surfaces on the first real call, classified the same way any
// other request failure is.
func connect(req plugin.Request) (*minio.Client, *view.Error) {
	return connectWith(req, 1)
}

// connectWith is connect with a say in how many times a request may be tried.
func connectWith(req plugin.Request, attempts int) (*minio.Client, *view.Error) {
	endpoint := req.String("address")
	// Before anything else reads it, and in words that hold none of it: every
	// refusal that names the server prints the address, so a password typed
	// into it was repeated to the caller and to whatever records the answer.
	if strings.Contains(endpoint, "@") {
		setting := req.Surface().SettingName("address")
		return nil, view.Errorf("s3.conn.invalid", "%s holds a user or a password", setting).
			WithHint(setting + " is host[:port] alone: the credential is the access-key and secret-key settings").
			WithInput("address")
	}
	access := req.String("access-key")
	secret := req.String("secret-key")
	opts := &minio.Options{
		Creds: credentials.NewStaticV4(access, secret, ""),
		// ca-file only means anything over TLS, so setting it turns TLS on
		// the same way etcd's own ca-file does — the alternative is a value
		// that silently does nothing until --tls is also typed. tls-server-name,
		// for the same reason: through a forward the host turns tls off, and a
		// name given in the profile beside it was a plain-HTTP call to a TLS port.
		Secure: req.Bool("tls") || req.String("ca-file") != "" || serverName(req) != "",
		Region: req.String("region"),
		// One attempt for a call. minio-go asks ten times, with a backoff
		// between, before it gives up on anything it reads as transient — a
		// refused connection among it — so a call to an endpoint that was down
		// answered three seconds late with the same refusal it would have had
		// at once. Every call here is one an agent or an operator can simply
		// make again, and asking again is theirs to decide. A transfer is the
		// exception, which asks for the library's own ten (see
		// withTransferClient).
		MaxRetries: attempts,
	}
	// The path with a leading ~ resolved, as every other path a plugin reads
	// is. Opened as typed, ~/ca.pem was a path under a directory named ~, and
	// a CA sitting in the operator's home was answered as no such file.
	if ca := plugin.ExpandHome(req.String("ca-file")); ca != "" || serverName(req) != "" {
		transport, verr := tlsTransport(req.Surface(), ca, serverName(req))
		if verr != nil {
			return nil, verr
		}
		opts.Transport = transport
	}
	client, err := minio.New(endpoint, opts)
	if err != nil {
		return nil, view.Errorf("s3.conn.invalid", "%s: %v", endpoint, err).
			WithHint(req.Surface().SettingName("address") + " is host[:port] with no scheme — set " +
				req.Surface().SettingName("tls") + " separately").WithInput("address")
	}
	return client, nil
}

// tlsTransport is minio-go's own default HTTPS transport (proxying, idle
// connection pooling, timeouts — the same one Secure:true would have built
// anyway) with its trust replaced by ca-file's bundle rather than the host's
// system trust store, the same full-replacement etcd's and vault's own
// ca-file already give: an operator naming a private CA means exactly that
// CA, not that CA in addition to the public web PKI. And with name, when
// tls-server-name gives one, as what the certificate is checked for and the
// SNI sent, in place of the endpoint's host.
func tlsTransport(sf plugin.Surface, ca, name string) (*http.Transport, *view.Error) {
	transport, err := minio.DefaultTransport(true)
	if err != nil {
		return nil, view.Errorf("s3.tls.transport", "%v", err)
	}
	transport.TLSClientConfig.ServerName = name
	if ca == "" {
		return transport, nil
	}
	pem, err := os.ReadFile(ca)
	if err != nil {
		return nil, view.Errorf("s3.tls.ca.unreadable", "%v", err).
			WithHint(sf.SettingName("ca-file") + " is a path on this machine, read by rta rather than by the server").
			WithInput(plugin.PathInput("ca-file", err))
	}
	pool := x509.NewCertPool()
	// What the file has to hold, rather than a guess at what it held instead.
	// The hint once said "not the server's own certificate", and a local
	// MinIO's self-signed public.crt is exactly what belongs here — the
	// untrusted-certificate hint in classify sends the reader to put it here —
	// while one in PEM never reaches this line at all: only a file with no PEM
	// certificate in it does, a private key or a DER-encoded certificate.
	if !pool.AppendCertsFromPEM(pem) {
		return nil, view.Errorf("s3.tls.ca.invalid", "%s holds no PEM certificate", ca).
			WithHint(sf.SettingName("ca-file") + " wants a PEM certificate — the CA's, or a self-signed " +
				"server's own such as a local MinIO's public.crt — and a private key or a DER-encoded " +
				"certificate is not one").WithInput("ca-file")
	}
	transport.TLSClientConfig.RootCAs = pool
	return transport, nil
}

// serverName is the name the certificate is checked for in place of the
// endpoint's host, or "" for the host.
func serverName(req plugin.Request) string { return strings.TrimSpace(req.String("tls-server-name")) }

// tlsExpected is the refusal for a plain-HTTP call to a port that speaks only
// TLS. Through a forward that is the host's doing — it turns tls off, since
// the forward's own end is plain — so the way out is named on the profile's
// connection, where the endpoint the forward filled names nothing the
// operator could change.
//
// **Not tunnel-tls, which this plugin never sees.** The host reads it for a
// setting that is a URL and turns tls off whatever it says, and this one is
// an address beside a switch: the hint that named it sent the operator to set
// a key that changed nothing, and the call refused again. tls-server-name is
// what turns HTTPS on through a forward (connectWith's Secure), and the one a
// forward needs in any case, since the address it reaches is 127.0.0.1 and the
// certificate is for the server's own name.
func tlsExpected(req plugin.Request) *view.Error {
	refusal := view.Errorf("s3.tls.expected", "this call spoke plain HTTP to %s, which speaks only HTTPS",
		req.Reached(req.String("address")))
	if req.Tunnel() != plugin.TunnelNone {
		return refusal.WithHint("a forward carries plain HTTP: tls-server-name on that connection, the name the " +
			"server's certificate is for, turns HTTPS on through it — with ca-file when this machine does not " +
			"trust its issuer")
	}
	return refusal.WithHint(req.Surface().SettingName("tls") + " turns HTTPS on")
}

// classify turns a client error into something an operator can act on.
//
// minio-go returns its own errors as a value type, minio.ErrorResponse (not
// a pointer — confirmed against the vendored source's own ToErrorResponse,
// which type-switches on the bare value rather than a pointer). errors.As
// still works against a value type target: it compares the target's type,
// not its kind, against each error in the chain. Anything that never got a
// response at all — the connection itself failing — comes back as whatever
// the standard http.Client produced, the same net.OpError/net.DNSError/
// *url.Error family plugins/pg and plugins/vault already classify.
func classify(err error, req plugin.Request) *view.Error {
	where, sf := req.String("address"), req.Surface()
	// The server as its reader reaches it again, for a refusal the server
	// itself gave: through a forward the endpoint is 127.0.0.1 and a port
	// that closed with the call, and the credentials it rejected were the
	// profile's, which is the one thing the reader can change.
	answered := req.Reached(where)

	// Checked ahead of the network-error family below because a context
	// error can arrive bare — the listing iterator hands back ctx.Err()
	// directly, with no transport in between to wrap it in a *url.Error —
	// and errors.Is still finds it wrapped, where a caller's own cancel
	// reaches classify through a *url.Error that has already unwound the
	// in-flight request.
	if errors.Is(err, context.Canceled) {
		return view.Errorf("s3.cancelled", "the call to %s was abandoned before it answered", where).
			WithHint("whoever made this call stopped waiting for it — nothing here to fix")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return view.Errorf("s3.timeout", "%s did not answer in time", where).
			WithHint("a firewall that drops rather than refuses looks exactly like this")
	}

	// A bucket name minio-go refuses is refused before anything is dialled, and
	// in a plain error that is no ErrorResponse, so it fell through every check
	// below to "could not reach 127.0.0.1:9000: Bucket name cannot be shorter
	// than 3 characters": a connection failure, with a hint to the connection's
	// settings, for an argument. The same check minio-go ran, on the name the
	// call carried, and only when it is the error in hand — a name that is fine
	// is no explanation for any other failure.
	//
	// The destination of a copy or a rename too: only the source was read, and
	// an invalid dest-bucket came back as the server's InvalidBucketName under
	// the hint to the connection's settings.
	for _, name := range []string{"bucket", "dest-bucket"} {
		bucket := req.String(name)
		if bucket == "" {
			continue
		}
		if invalid := s3utils.CheckValidBucketName(bucket); invalid != nil && strings.Contains(err.Error(), invalid.Error()) {
			return view.Errorf("s3.bucket.invalid", "%s is not a valid bucket name: %s", quoted(bucket), invalid.Error()).
				WithHint("a bucket name is 3 to 63 characters of lowercase letters, digits, dots and hyphens; " +
					nextCall(req, "s3.bucket.list") + " shows the buckets there are").WithInput(name)
		}
	}

	var errResp minio.ErrorResponse
	if errors.As(err, &errResp) {
		// The names the call asked for, where the server's answer leaves them
		// out. A GET's 404 carries an XML body, and a body's fields are the
		// server's to fill: real S3 names the key and not the bucket, and
		// MinIO neither, so the refusal read `no object "" in ""` — the one
		// sentence whose whole job is to say which object, in which bucket.
		bucket := cmp.Or(errResp.BucketName, req.String("bucket"))
		switch errResp.Code {
		case minio.NoSuchBucket:
			return view.Errorf("s3.bucket.notfound", "%s has no bucket %s", answered, quoted(bucket)).
				WithHint(nextCall(req, "s3.bucket.list") + " shows what is there").
				WithInput(inputHolding(req, bucket, "bucket", "dest-bucket"))
		case minio.NoSuchKey:
			key := cmp.Or(errResp.Key, req.String("key"))
			return view.Errorf("s3.object.notfound", "no object %s in %s", quoted(key), quoted(bucket)).
				WithHint(nextCall(req, "s3.object.list", plugin.Arg{Name: "bucket", Value: bucket}) +
					" shows what is there").WithInput(inputHolding(req, key, "key"))
		case minio.NoSuchBucketPolicy:
			return noPolicy(bucket)
		case minio.AccessDenied:
			return view.Errorf("s3.denied", "%s refused: %s", answered, errResp.Message).
				WithHint("the credentials are valid but not authorized for this — check the bucket policy or IAM")
		case minio.InvalidAccessKeyID, minio.SignatureDoesNotMatch:
			return view.Errorf("s3.auth.failed", "%s rejected the credentials", answered).
				// Where the secret comes from rather than a verb telling the
				// reader to set one: these reads answer an agent too, which has
				// no host environment to set and no secret to pass, since the
				// bridge drops a Local input given.
				WithHint("the secret key is read from $" + plugin.LocalEnvVar("s3.overview", "secret-key") + " or " +
					sf.SettingName("secret-key") + " — check it, and " + sf.SettingName("access-key"))
		case minio.BucketAlreadyExists, minio.BucketAlreadyOwnedByYou:
			return view.Errorf("s3.bucket.exists", "%s already exists", quoted(bucket)).
				WithHint(nextCall(req, "s3.bucket.list") + " shows who owns what this plugin can see")
		}
		// Go's own answer, from the listener rather than from the S3 API behind
		// it, to a plain-HTTP request on a port that speaks only TLS — MinIO's
		// listener is Go's. A forward carries plain HTTP unless the profile's
		// connection says its far end speaks TLS, and quoted as the server's
		// refusal, with the page of every input for a hint, it named nothing
		// the operator could change.
		if errResp.StatusCode == http.StatusBadRequest && plugin.TLSExpected(errResp) {
			return tlsExpected(req)
		}
		// A 5xx is the service failing, which no setting here changes: the hint that
		// sent its reader to the page of every input sent them to look for a fault
		// of their own in a SlowDown.
		if errResp.StatusCode >= http.StatusInternalServerError {
			return view.Errorf("s3.request.failed", "%s: %s", errResp.Code, errResp.Message).
				WithHint("the service is overloaded or restarting; retry")
		}
		return view.Errorf("s3.request.failed", "%s: %s", errResp.Code, errResp.Message).
			WithHint(sf.SettingsHint("s3.overview"))
	}

	// The name first: a dial that could not resolve its host fails with a
	// *net.OpError wrapping the *net.DNSError, and read the other way round
	// every name nothing resolves was reported as a port nothing listens on.
	var dnsErr *stdnet.DNSError
	if errors.As(err, &dnsErr) {
		return view.Errorf("s3.host.unknown", "no address for %q", plugin.HostOf(where)).
			WithHint(sf.DNSHint(where))
	}
	// The certificate before the dial. A verdict on one is typed, so read
	// first it answers for nothing else; the dial's questions
	// (plugin.DialUnroutable, plugin.DialRefused) read an error's words when
	// it carries no errno, as no verdict does, and a verdict's words hold the
	// certificate's own names, which are the server's to choose. Read after
	// them, a certificate valid for "connection refused", or on macOS a
	// revoked one named so, was nothing listening, on a port that had
	// answered with a certificate.
	//
	// The CA, and never TLS off. A server that got as far as presenting a
	// certificate speaks only TLS on that port — a MinIO given a certs
	// directory serves HTTPS alone — so turning tls off reaches nothing, and
	// with ca-file set it does not even turn TLS off, since ca-file alone
	// turns it on. The hint once offered it anyway, as the quick way round.
	//
	// Asked of plugin.CertUntrusted rather than of the type Go's verifier
	// alone gives: with no ca-file, macOS answers a private CA's chain
	// untyped, and it was "could not reach". And only for a verdict that
	// means an issuer nothing here vouches for — a revoked certificate is
	// answered untyped too, and the CA file is no cure for it but a way
	// around the check that caught it.
	if plugin.CertUntrusted(err) {
		return view.Errorf("s3.tls.untrusted", "%s presented a certificate nothing here trusts", answered).
			WithHint(sf.CAHint("ca-file") + "; for a local MinIO that is its public.crt, and " +
				"turning TLS off is no way round it, as the server refuses plain HTTP")
	}
	// Every other verdict is its own reason, quoted in the verifier's words —
	// the system's, for one macOS gives untyped — and never "could not reach":
	// the server was reached, and answered with a certificate.
	//
	// A certificate that is not for the end of a forward the host opened is
	// no fault of the server's, and not one the endpoint can fix: through a
	// forward the host fills the endpoint with 127.0.0.1 and a port of its
	// own, which a service's certificate names only by luck. So the refusal
	// names the forward and the name the certificate is for, and sends the
	// reader to tls-server-name, which checks that name in 127.0.0.1's place
	// — never to anything that checks less. Only when tls-server-name is not
	// set: a name given and not matched is the certificate's to explain.
	var hostErr x509.HostnameError
	if errors.As(err, &hostErr) && req.Tunnel() != plugin.TunnelNone && serverName(req) == "" {
		return plugin.ForwardNameRefusal(req, "s3.tls.forward", where, "server", hostErr)
	}
	var verifyErr *tls.CertificateVerificationError
	if errors.As(err, &verifyErr) {
		checked := "the host in " + sf.SettingName("address")
		if serverName(req) != "" {
			checked = "the name in " + sf.SettingName("tls-server-name")
		}
		rejected := view.Errorf("s3.tls.rejected", "%s presented a certificate that does not verify: %v", answered, verifyErr.Err)
		// A rule of macOS's own, which the verdict's words do not name: a
		// ten-year certificate, the usual one for a MinIO of one's own, is
		// "not standards compliant" there, and the hint below would have
		// sent its reader to check dates that were fine.
		if hint := plugin.CertPolicyHint(err); hint != "" {
			return rejected.WithHint(hint)
		}
		return rejected.WithHint("a certificate is checked for " + checked +
			", its dates and the use it was issued for, as well as for who issued it")
	}
	// Short of the host, before the port: a dial that found no way there
	// reached nothing that could refuse it, and read as refused, an endpoint
	// behind a VPN that is down, or at an address of another network's, was
	// "nothing is listening" about a port no packet reached.
	//
	// Each read by the operating system's own error (plugin.DialUnroutable,
	// plugin.DialRefused), never by the *net.OpError around it, which every
	// failed dial is: read that way, a dial that was reset was "nothing is
	// listening" too, and one that timed out never reached the timeout below.
	if plugin.DialUnroutable(err) {
		reason := err
		var netErr *stdnet.OpError
		if errors.As(err, &netErr) {
			reason = netErr.Err
		}
		return view.Errorf("s3.conn.unreachable", "%s cannot be reached from this machine: %v", where, reason).
			WithHint("no route leads there from here — a VPN or tunnel the server sits behind that is " +
				"down looks exactly like this, and so does " + sf.SettingName("address") + " naming " +
				"an address on a network this machine is not on")
	}
	if plugin.DialRefused(err) {
		refused := view.Errorf("s3.conn.refused", "nothing is listening on %s", where)
		// Through a forward the endpoint is the host's own, a local port that
		// closed with the call, and the setting question asks about an address
		// nobody typed: the forward is what to ask about.
		if req.Tunnel() != plugin.TunnelNone {
			return refused.WithHint("the forward the host opened for this call ended before the call reached it, or " +
				"points at a port the server does not answer on: is the server up, and does the profile forward the " +
				"port it serves S3 on? MinIO serves it on 9000 by default")
		}
		return refused.WithHint("is the server up, and is " + sf.SettingName("address") + " right? " +
			"MinIO serves S3 on 9000 by default")
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Timeout() {
		return view.Errorf("s3.timeout", "%s did not answer in time", where).
			WithHint("a firewall that drops rather than refuses looks exactly like this")
	}
	return view.Errorf("s3.conn.failed", "could not reach %s: %v", where, err).
		WithHint(sf.SettingsHint("s3.overview"))
}

// inputHolding is the first of names whose value in req is value: the input a
// refusal of that value names (view.Error.Input), so the form the call came
// from opens again on that box and an agent is told which argument to send
// again. None when value is empty, or when no input of the call holds it.
//
// **By the value, because classify serves every capability alike.** The
// bucket a NoSuchBucket names is a copy's source or its destination, by the
// name the server gave, and the key a NoSuchKey names may be one a download's
// listing found rather than one the caller typed. Stamped by which input a
// capability declares, a copy's form would reopen on the source bucket when
// the destination was the one missing, and a download's would name a key box
// it does not have.
func inputHolding(req plugin.Request, value string, names ...string) string {
	if value == "" {
		return ""
	}
	for _, name := range names {
		if req.String(name) == value {
			return name
		}
	}
	return ""
}

// listObjects is every listing this plugin makes, so what every listing asks
// for is decided once. minio-go asks the server for each object's owner unless
// it is told not to, which is a third more bytes a page on a real server
// (333 KB against 212 KB for a thousand keys) and a field nothing here reads:
// a key's owner is not something any capability shows or decides on. The
// parameter is left off the request when false, which S3 reads as not wanted.
//
// The iterator form and not the channel one, for the reason complete.go gives:
// it runs in the caller's goroutine, pulled a page at a time, so stopping at a
// bound is a break and nothing is left parked on a send nobody reads.
func listObjects(ctx context.Context, client *minio.Client, bucket string, opts minio.ListObjectsOptions) iter.Seq[minio.ObjectInfo] {
	owner := false
	opts.FetchOwner = &owner
	return client.ListObjectsIter(ctx, bucket, opts)
}

// ctxErr is what a ListObjectsIter walk needs checked once it stops,
// whatever stopped it. A context already done when the walk starts makes
// minio-go's own iterator return having yielded nothing at all — no error
// value, no round trip, the same shape as a bucket with nothing in it — so
// a caller that only reacts to what came out of the loop reads a cancelled
// call as an empty listing and answers as if the walk had actually run.
// Checked after the loop rather than raced against inside it: that is the
// one place a normal finish, a break at some caller-side bound, and this
// silent stop all rejoin.
func ctxErr(ctx context.Context, req plugin.Request) *view.Error {
	if err := ctx.Err(); err != nil {
		return classify(err, req)
	}
	return nil
}

// rmCall is the removal that clears the destination a copy or a move found
// taken, spelled for the surface that will make it, and pointed at the server
// the copy reached (reachArgs). The bucket is Local on s3.object.rm, so an
// agent's call carries the key alone and runs against the bucket the operator
// configured — the only one an agent's copy can have written to, since the
// destination bucket is Local too and defaults to the source's.
func rmCall(req plugin.Request, bucket, key string) string {
	sf := req.Surface()
	args := []plugin.Arg{{Name: "key", Value: key, Positional: true}}
	if sf != plugin.SurfaceMCP {
		args = append(args, plugin.Arg{Name: "bucket", Value: bucket})
	}
	return sf.Call("s3.object.rm", append(args, reachArgs(req)...)...)
}

// reachArgs points a call this one hands its reader at the server it reached:
// the profile it came through whenever there was one, since the credentials
// it used may be the profile's and no other layer holds them, and the
// endpoint only when the host opened no forward (Request.Tunnel) — through
// one, the endpoint was 127.0.0.1 and a port that closed with the call, and
// the profile is what reaches the same server again. Reached directly, the
// endpoint stays, since it may be one typed over the profile's, and with it
// how it was reached when that was protected: tls when on, ca-file and
// tls-server-name when named, as qdrant's restore line carries them.
//
// **Without them, the removal reached another server.** A copy made through
// --profile, or with --address typed, was handed a removal naming neither,
// and pasted it ran against whatever endpoint the configuration named — a
// delete on a server the copy never touched, of an object that may well be
// there under the same name. Over MCP the call gives the profile alone: the
// rest are Local, and the bridge drops one an agent sends.
func reachArgs(req plugin.Request) []plugin.Arg {
	if req.Surface() == plugin.SurfaceMCP {
		return req.ReachArgs()
	}
	args := req.ReachArgs(plugin.Arg{Name: "address", Value: req.String("address")})
	if req.Bool("tls") {
		args = append(args, plugin.Arg{Name: "tls", Value: true})
	}
	if ca := req.String("ca-file"); ca != "" {
		args = append(args, plugin.Arg{Name: "ca-file", Value: ca})
	}
	if name := serverName(req); name != "" {
		args = append(args, plugin.Arg{Name: "tls-server-name", Value: name})
	}
	return args
}

// nextCall names capability id called with args and reachArgs, for a hint
// that sends its reader to it next, quoted for the sentence around it — or by
// its name alone when there is nothing to give, which reads better to an
// agent than a tool beside an empty object.
//
// **Without reachArgs, the listing a refusal offers reads another server.**
// "No such bucket" through --profile or a typed --address was answered with
// a listing naming neither, and pasted it listed whatever the configuration
// there named.
func nextCall(req plugin.Request, id string, args ...plugin.Arg) string {
	if call := spelledCall(req, id, args...); call != "" {
		return "`" + call + "`"
	}
	return req.Surface().CapabilityName(id)
}

// spelledCall is capability id called with args and reachArgs as req's
// surface spells it, unquoted, or "" when there is nothing to give.
func spelledCall(req plugin.Request, id string, args ...plugin.Arg) string {
	args = append(args, reachArgs(req)...)
	if len(args) == 0 {
		return ""
	}
	return req.Surface().Call(id, args...)
}

// outHint says how to have an object too large to print written to a file
// instead. out is Local — a person's input, since a grant authorizes revealing
// the content and not choosing where on this machine it lands — so over MCP
// the file is the operator's to ask for, in the one phrase that hands an
// agent a command line.
func outHint(req plugin.Request, bucket, key string) string {
	sf := req.Surface()
	if sf == plugin.SurfaceMCP {
		return "a file is the operator's to write — " + plugin.AskOperator(strings.TrimPrefix(
			plugin.SurfaceCLI.Call("s3.object.get",
				plugin.Arg{Name: "key", Value: key, Positional: true},
				plugin.Arg{Name: "bucket", Value: bucket},
				plugin.Arg{Name: "out", Value: plugin.Placeholder("file")}), "rta "))
	}
	return "use " + sf.InputName("out") + " to write it to a file instead of printing it"
}

// withClient is the shape every capability here has: connect, or return the
// classified error; run. ctx is the call's own — the host cancels it when
// the caller stops waiting, which is what makes a cancelled call stop
// before it reaches the endpoint instead of running to completion for
// nobody.
func withClient(ctx context.Context, req plugin.Request, fn func(context.Context, *minio.Client) (view.View, error)) (view.View, error) {
	client, verr := connect(req)
	if verr != nil {
		return nil, verr
	}
	return fn(ctx, client)
}

// transferAttempts is how many times a transfer's request may be tried, 0 being
// minio-go's own ten. A variable only so the suite need not wait out the
// library's backoff against a server that is meant to fail: the tests that
// drive a failing transfer set it to 1.
var transferAttempts = 0

// withTransferClient is withClient for a bulk download or upload, which keeps
// the library's own retries: a transfer is hundreds of requests under one
// refusal-on-failure, a run that fails takes the whole directory with it, and
// one transient 503 in the middle of a backup should not cost the backup. A
// call a person can simply make again is a different thing from a transfer
// that was nine tenths done. MaxRetries 0 is minio-go's way of saying its
// default.
func withTransferClient(ctx context.Context, req plugin.Request, fn func(context.Context, *minio.Client) (view.View, error)) (view.View, error) {
	client, verr := connectWith(req, transferAttempts)
	if verr != nil {
		return nil, verr
	}
	return fn(ctx, client)
}

// cap builds a capability with the shared connection inputs appended, so no
// declaration here can forget one and no two can disagree about a default —
// the same helper plugins/pg and plugins/vault document at length. Every
// capability here reaches off the box for the same reason theirs do, so
// every one is NoPreview for the same reason: the automatic dashboard runs
// Read capabilities unasked, and a live bucket is not something this plugin
// gets to decide, on its own, is fine to poll every few seconds. An operator
// who has looked at their own deployment and decided otherwise still can —
// dashboard.tiles accepts any capability regardless of NoPreview, because
// naming one in a config file is the asking.
func cap(c plugin.Capability, own ...plugin.Field) plugin.Capability {
	c.Inputs = append(own, connFields()...)
	c.NoPreview = true
	return c
}

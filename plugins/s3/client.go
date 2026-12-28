package main

import (
	"cmp"
	"context"
	"crypto/x509"
	"errors"
	"iter"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/minio/minio-go/v7/pkg/s3utils"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// service is the connection to the object store: its settings, how the server
// is checked, the transport a call goes through and the words for a call that
// never got an answer are the SDK's. What is left here is S3's own: the
// credential pair and region, what minio-go's transport did that the SDK's
// does not, and what an S3 server's answers mean.
//
// The url's scheme is the TLS switch, and nothing follows a redirect:
// minio-go follows none, and a signed request is bound to the address it was
// signed for. The minute is how long minio-go waited for a response to start,
// which a server-side copy of a large object uses.
//
// The url defaults to a local MinIO's own, plain HTTP on 127.0.0.1:9000, the
// same reason plugins/vault defaults to a local `vault server -dev` — zero
// config should reach something a person can actually stand up and try this
// against, not a SaaS endpoint that needs an account first. Real S3 (or R2,
// or Ceph) is an operator's own config: url: https://s3.amazonaws.com.
var service = plugin.Service{
	Namespace:       "s3",
	Product:         "S3",
	Reach:           plugin.EndpointURL,
	Switch:          plugin.TLSByScheme,
	Default:         "http://127.0.0.1:9000",
	PortHint:        "MinIO serves S3 on 9000 by default",
	Redirects:       plugin.RedirectNever,
	ResponseTimeout: time.Minute,
}

// connFields are the inputs every capability here shares.
//
// access-key mirrors pg's `user`: identifying, not secret, Config-settable.
// secret-key mirrors pg's `password` and vault's `token`: Secret, Local, and
// EnvFallback, so an MCP server resolves it from RTA_S3_SECRET_KEY rather
// than an agent ever supplying or inventing one.
// Every field here is Local, and that is the security property rather than a
// detail — the same reasoning plugins/pg's own connFields documents at
// length. Together they name which endpoint this call
// reaches and as whom, and an MCP caller may not choose that: an agent that
// could set `url` could point rta at a bucket it controls and have the
// host supply $RTA_S3_SECRET_KEY beside it. They remain Config-backed and
// remain ordinary flags for a person at a terminal.
func connFields() []plugin.Field {
	fields := service.Fields()
	// The first of them is url, and S3 has no path below it (serverURL).
	fields[0].Help += "; the host and port alone, since S3 has no path below them"
	return append(fields,
		plugin.Field{Name: "region", Type: plugin.String, Default: "us-east-1", Config: "region",
			Local: true, Help: "bucket region"},
		plugin.Field{Name: "access-key", Type: plugin.String, Config: "access-key",
			Local: true, Help: "access key ID"},
		plugin.Field{Name: "secret-key", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "secret access key"})
}

// endpoint is the server as its url names it, for a sentence. Only for after
// serverURL has accepted it, which is what keeps a password typed into it out of
// what is said.
func endpoint(req plugin.Request) string { return strings.TrimSpace(req.String("url")) }

// serverURL is where the call goes. The SDK's reading of the url, and S3's own
// limit on it: a request is signed for and addressed by its host, so a server
// published below a path cannot be reached, and a path dropped in silence
// would send every call to whatever answers at the host.
func serverURL(req plugin.Request) (*url.URL, *view.Error) {
	u, verr := service.Target(req)
	if verr != nil {
		return nil, verr
	}
	if u.Path != "" {
		setting := req.Surface().SettingName("url")
		return nil, view.Errorf("s3.url.invalid", "%s holds a path below the host, which S3 clients do not support", setting).
			WithHint(setting + " is http:// or https://, a host and its port: a server published below a path " +
				"needs a host name of its own").WithInput("url")
	}
	return u, nil
}

// transportFor is the SDK's transport for the call with what minio-go's own had
// that a transfer relies on.
func transportFor(req plugin.Request) (*http.Transport, *view.Error) {
	client, verr := service.HTTPClient(req)
	if verr != nil {
		return nil, verr
	}
	// The SDK builds a transport of its own for the call, never a shared one.
	transport := client.Transport.(*http.Transport)
	// Left on, Go asks for gzip and unpacks what comes back, so an object
	// stored compressed arrived as something other than what was stored.
	transport.DisableCompression = true
	transport.MaxIdleConns, transport.MaxIdleConnsPerHost = 256, 16
	transport.IdleConnTimeout = time.Minute
	transport.ExpectContinueTimeout = 10 * time.Second
	addCertFile(transport)
	return transport, nil
}

// addCertFile adds $SSL_CERT_FILE to what a server's certificate is checked
// against, as minio-go's own transport did. An operator who reaches their
// server that way is not to lose it: on macOS Go itself does not read the
// variable here (go.mod). Never in place of a CA the operator named.
func addCertFile(transport *http.Transport) {
	file, cfg := os.Getenv("SSL_CERT_FILE"), transport.TLSClientConfig
	if file == "" || cfg == nil || cfg.RootCAs != nil {
		return
	}
	pem, err := os.ReadFile(file) //nolint:gosec // the operator's own variable, naming a file of theirs
	if err != nil {
		return
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		roots = x509.NewCertPool()
	}
	roots.AppendCertsFromPEM(pem)
	cfg.RootCAs = roots
}

// connect opens a client. minio-go's New never itself dials the network — it
// only parses the endpoint and builds the signer — so a dead server surfaces on
// the first real call, classified the same way any other request failure is.
func connect(req plugin.Request) (*minio.Client, *view.Error) {
	return connectWith(req, 1)
}

// connectWith is connect with a say in how many times a request may be tried.
func connectWith(req plugin.Request, attempts int) (*minio.Client, *view.Error) {
	server, verr := serverURL(req)
	if verr != nil {
		return nil, verr
	}
	transport, verr := transportFor(req)
	if verr != nil {
		return nil, verr
	}
	client, err := minio.New(server.Host, &minio.Options{
		Creds:     credentials.NewStaticV4(req.String("access-key"), req.String("secret-key"), ""),
		Secure:    server.Scheme == "https",
		Region:    req.String("region"),
		Transport: transport,
		// One attempt for a call. minio-go asks ten times, with a backoff
		// between, before it gives up on anything it reads as transient — a
		// refused connection among it — so a call to an endpoint that was down
		// answered three seconds late with the same refusal it would have had
		// at once. Every call here is one an agent or an operator can simply
		// make again, and asking again is theirs to decide. A transfer is the
		// exception, which asks for the library's own ten (see
		// withTransferClient).
		MaxRetries: attempts,
	})
	if err != nil {
		setting := req.Surface().SettingName("url")
		return nil, view.Errorf("s3.url.invalid", "%s names a host an S3 client will not take: %v", setting, err).
			WithHint(setting + " is http:// or https://, a host and its port; at AWS it is the service's own " +
				"endpoint, never a bucket's").WithInput("url")
	}
	return client, nil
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
	where, sf := endpoint(req), req.Surface()
	// The server as its reader reaches it again, for a refusal the server
	// itself gave: through a forward the endpoint is 127.0.0.1 and a port
	// that closed with the call, and the credentials it rejected were the
	// profile's, which is the one thing the reader can change.
	answered := req.Reached(where)

	// Checked first because a context error can arrive bare — the listing
	// iterator hands back ctx.Err() directly, with no transport in between to
	// wrap it in a *url.Error — and errors.Is still finds it wrapped, where a
	// caller's own cancel reaches classify through a *url.Error that has already
	// unwound the in-flight request.
	if errors.Is(err, context.Canceled) {
		return view.Errorf("s3.cancelled", "the call to %s was abandoned before it answered", where).
			WithHint("whoever made this call stopped waiting for it — nothing here to fix")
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
			if missing := emptyKeys(req); missing != "" {
				return view.Errorf("s3.denied", "%s refused a call sent unsigned: %s", answered, errResp.Message).
					WithHint(missing)
			}
			return view.Errorf("s3.denied", "%s refused: %s", answered, errResp.Message).
				WithHint(notAuthorized + "check the bucket policy or IAM; " + parentRights)
		case minio.InvalidAccessKeyID, minio.SignatureDoesNotMatch:
			return view.Errorf("s3.auth.failed", "%s rejected the credentials", answered).
				// Where the secret comes from rather than a verb telling the
				// reader to set one: these reads answer an agent too, which has
				// no host environment to set and no secret to pass, since the
				// bridge drops a Local input given.
				WithHint(secretSources(req) + " — check it, and " + sf.SettingName("access-key"))
		case minio.BucketAlreadyExists, minio.BucketAlreadyOwnedByYou:
			return view.Errorf("s3.bucket.exists", "%s already exists", quoted(bucket)).
				WithHint(nextCall(req, "s3.bucket.list") + " shows who owns what this plugin can see")
		}
		// A TLS port's answer to a call in the clear, and a proxy's to one it did
		// not carry: neither is the S3 API's.
		if refusal := service.AnswerRefusal(req, errResp.StatusCode, []byte(errResp.Error())); refusal != nil {
			return refusal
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

	return unreached(req, err)
}

// What a key the server knew and refused is told whatever the call was: that it
// was accepted, and whose rights it has, since the policy to look at on MinIO and
// rustfs is that user's and not one the key itself shows.
const (
	notAuthorized = "the credentials are valid but not authorized for this — "
	parentRights  = "an access key made in a server's console has at most the rights of its parent user"
)

// classifyListing is classify for the account's listing of its buckets, whose
// permission has a name a refusal can give. No other call's is named: which one
// a server asked for there depends on the server and on what the bucket holds.
//
// s3:ListBucket too, since a server such as rustfs answers a key without
// s3:ListAllMyBuckets with the buckets it may list, and refuses only one that may
// list none. And the way round for a key that is to keep to its one bucket: the
// overview asks each bucket it is given for its keys, and needs no listing.
func classifyListing(err error, req plugin.Request) *view.Error {
	verr := classify(err, req)
	if verr.Code != "s3.denied" || emptyKeys(req) != "" {
		return verr
	}
	return verr.WithHint(notAuthorized + "the account's bucket listing takes s3:ListAllMyBuckets, or on some servers " +
		"s3:ListBucket on at least one bucket; " + nextCall(req, "s3.overview") +
		" reads the buckets " + req.Surface().InputName("bucket") + " names, or a profile's `only: bucket:`, without " +
		"that listing; " + parentRights)
}

// emptyKeys says which of the two keys this call has not got and where each of
// those is read from, or "" when it has both.
//
// **With either one empty, minio-go sends the call unsigned and says nothing.**
// A server answers that with the same AccessDenied as a key it knows and does
// not allow, and "the credentials are valid" was then said of credentials
// nobody had sent. It is a refusal's explanation and no check before the call:
// a public bucket is read exactly this way.
func emptyKeys(req plugin.Request) string {
	var which, sources []string
	if req.String("access-key") == "" {
		which, sources = append(which, "access key"), append(sources, accessSources(req))
	}
	if req.String("secret-key") == "" {
		which, sources = append(which, "secret key"), append(sources, secretSources(req))
	}
	if len(which) == 0 {
		return ""
	}
	return "the " + strings.Join(which, " and the ") + " " + format.Plural(len(which), "is", "are") +
		" empty, and a call missing either key is sent unsigned, which reaches only what is public; " + strings.Join(sources, ", and ")
}

// secretSources says where the secret key is read from.
func secretSources(req plugin.Request) string {
	return "the secret key is read from " + plugin.CredentialSources(req, "s3.overview", "secret-key")
}

// accessSources says where this call's access key is read from. An identifier
// and no secret, so rta's configuration holds it and no variable does.
func accessSources(req plugin.Request) string {
	where := "under this plugin's section in rta's config"
	if profile := req.Profile(); profile != "" {
		where = "in profile " + profile + "'s set:"
	}
	return "the access key is read from " + req.Surface().SettingName("access-key") + " or `access-key:` " + where
}

// unreached is the refusal of a call no S3 answer came back from: the SDK's
// words, with what this plugin knows of MinIO added, and for what the SDK does
// not name, the reason alone — Go puts the address it asked in front of it.
func unreached(req plugin.Request, err error) *view.Error {
	sf := req.Surface()
	verr := service.Refusal(req, err)
	if verr == nil {
		reason := err
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			reason = urlErr.Err
		}
		return view.Errorf("s3.conn.failed", "could not reach %s: %v", endpoint(req), reason).
			WithHint(sf.SettingsHint("s3.overview"))
	}
	// Not beside a CA the operator named, which the SDK words for itself. The CA,
	// and never TLS off: a server that got as far as presenting a certificate speaks
	// only TLS on that port, as a MinIO given a certs directory does.
	if verr.Code == "s3.tls.untrusted" && req.String("ca-file") == "" {
		return verr.WithHint(verr.Hint + "; for a local MinIO that is its public.crt, and an http:// url is " +
			"no way round it, as the server refuses plain HTTP")
	}
	return verr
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
	if opts.Recursive {
		return client.ListObjectsIter(ctx, bucket, opts)
	}
	return listInKeyOrder(ctx, client, bucket, opts)
}

// mostPageKeys is the most keys S3 answers in one page of a listing.
const mostPageKeys = 1000

// listInKeyOrder is a listing by folder, in the order of the keys.
//
// **minio-go gives the files of a page and then its folders**, which is how S3 writes
// the answer, though a page is cut where the keys and the folders together are in
// order. Whoever stopped at a bound inside a page had the files of it alone, and went
// on after the last of them: each folder whose name sorts before that file was on no
// page. So a page is read whole, sorted, and handed on.
//
// Where a page ends is not something the iterator says, and a server may end one short
// of what it was asked for. It asks for the next one between two of its entries, so an
// entry that comes after a request is the first of a page. A page as long as was asked
// for is handed on without that, or a listing that wants no more would ask for one more
// page to learn it.
func listInKeyOrder(ctx context.Context, client *minio.Client, bucket string, opts minio.ListObjectsOptions) iter.Seq[minio.ObjectInfo] {
	whole := mostPageKeys
	if opts.MaxKeys > 0 {
		whole = min(opts.MaxKeys, mostPageKeys)
	}
	return func(yield func(minio.ObjectInfo) bool) {
		var page []minio.ObjectInfo
		handOn := func() bool {
			slices.SortFunc(page, func(a, b minio.ObjectInfo) int { return strings.Compare(a.Key, b.Key) })
			for _, obj := range page {
				if !yield(obj) {
					return false
				}
			}
			page = page[:0]
			return true
		}
		var requests atomic.Int64
		ctx := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GetConn: func(string) { requests.Add(1) }})
		answered := int64(0)
		for obj := range client.ListObjectsIter(ctx, bucket, opts) {
			if n := requests.Load(); n != answered || obj.Err != nil {
				answered = n
				if !handOn() {
					return
				}
			}
			if obj.Err != nil {
				yield(obj)
				return
			}
			if page = append(page, obj); len(page) == whole && !handOn() {
				return
			}
		}
		handOn()
	}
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

// reachArgs points a call this one hands its reader at the server it reached
// (Service.ReachArgs).
//
// **Without them, the removal reached another server.** A copy made through
// --profile, or with --url typed, was handed a removal naming neither,
// and pasted it ran against whatever endpoint the configuration named — a
// delete on a server the copy never touched, of an object that may well be
// there under the same name.
func reachArgs(req plugin.Request) []plugin.Arg { return service.ReachArgs(req) }

// nextCall names capability id called with args and reachArgs, for a hint
// that sends its reader to it next, quoted for the sentence around it — or by
// its name alone when there is nothing to give, which reads better to an
// agent than a tool beside an empty object.
//
// **Without reachArgs, the listing a refusal offers reads another server.**
// "No such bucket" through --profile or a typed --url was answered with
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

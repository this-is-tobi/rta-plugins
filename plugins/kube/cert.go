package main

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kube.cert.list: every TLS certificate this cluster stores, and how close
// to expiry it is.
//
// Reads only `type: kubernetes.io/tls` Secrets, selected server-side with
// `--field-selector` rather than fetched-and-filtered — an Opaque secret's
// `data` is API-token and password material with no reason to ever leave
// the API server for this process's memory, let alone transit a JSON
// unmarshal it has no use for. That half holds: a non-TLS secret's data
// genuinely never comes back.
//
// **Within a TLS secret, `tls.key` does arrive, and the struct below does not
// stop it.** This comment used to say the opposite — that the private key "is
// never requested", and that its absence from every struct here was "the
// property under test, not an oversight". That was a category error worth
// naming rather than quietly deleting, because it is an easy one to make
// again: a struct governs what json.Unmarshal *keeps*, never what the API
// server *sends*. Kubernetes has no field projection for a Secret's `data` —
// `--field-selector` chooses which objects come back, never which keys inside
// one — so every selected Secret arrives whole, private key included. Measured
// rather than reasoned about: on a mid-sized cluster that is tens of TLS
// secrets and tens of kilobytes of base64 key material, on every call. Asking
// differently cannot avoid it; only asking less often can.
//
// What is true, and is the property actually worth stating: `tls.key` is never
// decoded, never rendered, never logged and never written anywhere — it is
// dropped at the unmarshal and the response buffer is all that ever held it.
// What is not true is that it stays on the API server. So anything that raises
// how often this runs multiplies how often every private key in the cluster
// crosses the wire into this process — a dashboard tile on a refresh timer
// most of all, which is the tradeoff to weigh before adding one.
//
// **So the read is made at most once in certLife, and shared.** kube.overview
// runs every minute as a tile and reads the same Secrets, and each read is a
// Secret list in the API server's audit log and every key on the wire: sixty an
// hour per open terminal, for a verdict — expired, expiring within a month —
// that moves by the day. The result is kept in this process for a quarter of an
// hour per context and scope, and both capabilities draw on it. What is kept is
// what the pages print (tlsCert): never the key, and not the certificate either.
// The status is worked out from the expiry when an answer is made, not when the
// read was, so a certificate that expires inside the quarter hour is expired in
// the answer that follows it. A read that failed is not kept.
//
// Expiry judgement would ideally be builtin/internal/x509check, the same
// package `cert expiry` and `audit.web` use so two implementations cannot
// disagree about the same certificate's window — but that package sits under
// builtin/internal, and this plugin is a separate Go module entirely (its own
// go.mod, per plugins/kube/kubectl.go's own reasoning for shelling out rather
// than linking a client): an internal package is not reachable across that
// boundary, full stop, regardless of directory nesting. warnDays below is
// x509check.DefaultWarnDays's value, restated rather than shared — if that
// constant ever changes, this should change with it, and there is no
// compiler to enforce that today. It is the window of a certificate a person
// renews. What x509check is asked about is a certificate on a server or in a
// file, of which nobody can say who renews it; a Secret often says, and one that
// a controller renews is judged on that (window).

type tlsSecretItem struct {
	Metadata struct {
		meta
		// The one annotation, so that what else is written on a Secret (its whole
		// last applied manifest, for one) is dropped at the unmarshal.
		Annotations struct {
			Certificate string `json:"cert-manager.io/certificate-name"`
		} `json:"annotations"`
		OwnerReferences []struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
		} `json:"ownerReferences"`
	} `json:"metadata"`
	Data struct {
		Cert string `json:"tls.crt"`
	} `json:"data"`
}

// renewer is who replaces a certificate before it lapses, as far as its Secret
// says: a controller known to, or nobody this can name, which is taken for a
// person.
type renewer string

const (
	certManager   renewer = "cert-manager"
	cloudNativePG renewer = "CloudNativePG"
)

// renewer reads who keeps the Secret. cert-manager writes the name of the
// Certificate it issues for beside the certificate, and CloudNativePG owns the
// Secrets it generates and leaves alone the ones it was given, which no Cluster
// owns.
func (s tlsSecretItem) renewer() renewer {
	if s.Metadata.Annotations.Certificate != "" {
		return certManager
	}
	for _, o := range s.Metadata.OwnerReferences {
		if o.Kind == "Cluster" && strings.HasPrefix(o.APIVersion, "postgresql.cnpg.io/") {
			return cloudNativePG
		}
	}
	return ""
}

// tlsCert is what is kept of one TLS Secret: where it lives, who renews it and
// what the pages print of its leaf certificate. Not the Secret, not tls.crt's
// bytes and not the key, so what the cache holds for a quarter of an hour is a
// name and two dates. Problem is set instead of Subject and the dates when
// tls.crt could not be read.
type tlsCert struct {
	Namespace string
	Name      string
	Subject   string
	NotBefore time.Time
	NotAfter  time.Time
	Renewer   renewer
	Problem   string
}

// certLife is how long a read of the certificates is reused.
const certLife = 15 * time.Minute

// certScope is what a read covered: the context it was made against, resolved
// to a name, and one namespace or every namespace ("*", which no namespace
// can be named).
type certScope struct{ context, namespace string }

// certEntry is one scope's read. Its mutex is held through the read itself, so
// two callers that find nothing kept (the overview and a listing, started on
// the same tick) make one Secret list between them rather than two.
type certEntry struct {
	mu    sync.Mutex
	at    time.Time
	certs []tlsCert
}

var certReads = struct {
	sync.Mutex
	byScope map[certScope]*certEntry
}{byScope: map[certScope]*certEntry{}}

func certEntryFor(scope certScope) *certEntry {
	certReads.Lock()
	defer certReads.Unlock()
	e, ok := certReads.byScope[scope]
	if !ok {
		e = &certEntry{}
		certReads.byScope[scope] = e
	}
	return e
}

// The kept reads are one for each namespace anyone named, so a plugin that lives
// as long as the server that started it would hold one for every name it was ever
// asked about, and an overview of thirty names is thirty at a time. They are kept
// down in two places, when a read has been kept and when one has failed. What is
// older than certLife is a read nobody would use (forgetOld), and a read that
// failed (a namespace the credential may not list, named or not) holds nothing at
// all (forgetUnread). A caller who had found an entry before it was dropped keeps
// a read of its own that nobody else is given, which costs one read.

// forgetOld drops the kept reads that are older than certLife. An entry in use is
// passed over, by TryLock, so that this never waits for a read in progress: it is
// not old, or it is about to be written, and the caller who holds it is the one
// calling.
func forgetOld() {
	certReads.Lock()
	defer certReads.Unlock()
	for scope, e := range certReads.byScope {
		if !e.mu.TryLock() {
			continue
		}
		old := !e.at.IsZero() && time.Since(e.at) >= certLife
		e.mu.Unlock()
		if old {
			delete(certReads.byScope, scope)
		}
	}
}

// forgetUnread drops the entry of a read that failed, which the caller holds
// the lock of and which has never held a read.
func forgetUnread(scope certScope, e *certEntry) {
	certReads.Lock()
	defer certReads.Unlock()
	if certReads.byScope[scope] == e && e.at.IsZero() {
		delete(certReads.byScope, scope)
	}
}

// certRead is the certificates an answer is made of, and when they were read.
type certRead struct {
	certs []tlsCert
	at    time.Time
	// reused says the read is an earlier one: the answer is not about now.
	reused bool
}

// certScopeOf names what a read of s would cover, and pins s to it. A context
// or a namespace the caller left to kubectl is resolved from the kubeconfig and
// then passed to the read explicitly: resolved first and read under whatever is
// current a moment later, one cluster's certificates could be kept under
// another's name. ok is false when the scope cannot be named, and the read is
// then made, and not kept.
func certScopeOf(ctx context.Context, s selection, cfg *kubeconfig) (certScope, selection, bool) {
	scope := certScope{context: s.Context, namespace: s.Namespace}
	if s.AllNS {
		scope.namespace = "*"
	}
	if scope.context == "" || scope.namespace == "" {
		if cfg == nil {
			read, verr := readConfig(ctx, s.sf)
			if verr != nil {
				return certScope{}, s, false
			}
			cfg = &read
		}
		if scope.context == "" {
			scope.context = cfg.CurrentContext
		}
		if scope.namespace == "" {
			scope.namespace = cfg.namespaceOf(scope.context)
		}
	}
	if scope.context == "" {
		return certScope{}, s, false
	}
	s.Context = scope.context
	if !s.AllNS {
		s.Namespace = scope.namespace
	}
	return scope, s, true
}

// tlsCerts is the certificates of the TLS Secrets s selects, from a read made
// at most certLife ago. It is shared with kube.overview's own composition, so
// both read the same Secrets the same way and draw on the same read. cfg is the
// kubeconfig when the caller has it already, an empty one when the caller asked
// and could not read it (it names no context, so the read is made and not kept,
// and the file is not asked again), and nil when the caller has not asked.
func tlsCerts(ctx context.Context, s selection, cfg *kubeconfig) (certRead, *view.Error) {
	scope, pinned, ok := certScopeOf(ctx, s, cfg)
	if !ok {
		certs, verr := readTLSCerts(ctx, s)
		return certRead{certs: certs, at: time.Now()}, verr
	}
	e := certEntryFor(scope)
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.at.IsZero() && time.Since(e.at) < certLife {
		return certRead{certs: e.certs, at: e.at, reused: true}, nil
	}
	certs, verr := readTLSCerts(ctx, pinned)
	if verr != nil {
		forgetUnread(scope, e)
		return certRead{}, verr
	}
	e.at, e.certs = time.Now(), certs
	forgetOld()
	return certRead{certs: certs, at: e.at}, nil
}

func readTLSCerts(ctx context.Context, s selection) ([]tlsCert, *view.Error) {
	raw, runErr := run(ctx, s.sf, s.args("get", "secrets", "-o", "json",
		"--field-selector=type=kubernetes.io/tls")...)
	if runErr != nil {
		return nil, runErr
	}
	var secrets list[tlsSecretItem]
	if err := json.Unmarshal(raw, &secrets); err != nil {
		return nil, view.Errorf("kube.unreadable",
			"kubectl's answer for secrets could not be read: %v", err)
	}
	certs := make([]tlsCert, 0, len(secrets.Items))
	for _, sec := range secrets.Items {
		c := parseCert(sec.Data.Cert)
		c.Namespace, c.Name, c.Renewer = sec.Metadata.Namespace, sec.Metadata.Name, sec.renewer()
		certs = append(certs, c)
	}
	sort.Slice(certs, func(i, j int) bool {
		if certs[i].Namespace != certs[j].Namespace {
			return certs[i].Namespace < certs[j].Namespace
		}
		return certs[i].Name < certs[j].Name
	})
	return certs, nil
}

// mergeCertReads is the certificates of every namespace that was read. The answer
// is an earlier read when any of them was, and as old as the oldest of those.
func mergeCertReads(reads []certRead) certRead {
	var out certRead
	for _, r := range reads {
		out.certs = append(out.certs, r.certs...)
		if r.reused && (!out.reused || r.at.Before(out.at)) {
			out.reused, out.at = true, r.at
		}
	}
	return out
}

func runCertList(ctx context.Context, req plugin.Request) (view.View, error) {
	l, verr := listingOf(req)
	if verr != nil {
		return nil, verr
	}
	// A page of several namespaces asks for the kubeconfig once, and not once for
	// each of them as the reads would when the call names no context: the scope
	// each read is kept under is resolved from it (certScopeOf). One that cannot be
	// read is the empty one readConfig returns, which names no context: the reads
	// are then made and not kept, and the file is not asked again.
	var cfg *kubeconfig
	if len(l.names) > 1 && l.s.Context == "" {
		read, _ := readConfig(ctx, l.s.sf)
		cfg = &read
	}
	reads, unread, secErr := readListing(ctx, l, func(ctx context.Context, s selection) ([]certRead, *view.Error) {
		read, verr := tlsCerts(ctx, s, cfg)
		if verr != nil {
			return nil, verr
		}
		return []certRead{read}, nil
	})
	if secErr != nil {
		return nil, secErr
	}
	read := mergeCertReads(reads)

	t := withUnread(withEmpty(certTable(read.certs, l.wide(), time.Now()),
		"no TLS Secrets in "+l.scopeWords()), unread, 1)
	// Said once the read is old enough to matter: the overview's own tile
	// reads a moment before a listing of the same Secrets, and "read 0s ago"
	// is a note about nothing.
	if read.reused && time.Since(read.at) >= time.Minute {
		t.Warnings = append(t.Warnings, view.Error{
			Code:    "kube.cert.reused",
			Message: "read " + age(read.at) + " ago, not just now",
			Hint: "the TLS Secrets are read at most every " + format.Duration(certLife) +
				", because each read brings every private key in them across the wire",
		})
	}
	return t, nil
}

// certTable is the certificates as rows, for the listing and for the ones the
// overview names.
func certTable(certs []tlsCert, withNS bool, now time.Time) view.Table {
	cols := []view.Column{}
	if withNS {
		cols = append(cols, view.Column{Name: "namespace"})
	}
	cols = append(cols,
		view.Column{Name: "secret", Role: view.RoleTitle},
		view.Column{Name: "subject", Priority: 1},
		view.Column{Name: "not-after", Kind: view.KindTimestamp},
		view.Column{Name: "status", Kind: view.KindStatus},
		// What the status of two certificates with the same date turns on.
		view.Column{Name: "renewed by", Priority: 2},
	)
	t := view.Table{Columns: cols}
	for _, c := range certs {
		var row []view.Cell
		if withNS {
			row = append(row, view.Plain(c.Namespace))
		}
		t.Add(append(row, view.Plain(c.Name), view.Plain(c.Subject), view.Time(c.expiry(), c.NotAfter),
			view.Plain(c.status(now)), view.Plain(string(c.Renewer)))...)
	}
	t.Total = len(t.Rows)
	return t
}

// warnDays mirrors builtin/internal/x509check.DefaultWarnDays — see the
// package comment above for why this plugin cannot import that constant
// instead of restating it.
const warnDays = 30

const day = 24 * time.Hour

// window is how much of its life a certificate may have left before somebody has
// to look at it.
//
// One that a person renews is theirs thirty days ahead. One that a controller
// renews is nobody's until the controller is late, and a fixed thirty days called
// every one of them late, for days of each renewal cycle of a cluster with nothing
// wrong: cert-manager replaces a certificate with a third of its life left, which
// for ninety days is that very day, and CloudNativePG one of ninety days with seven
// to go.
//
// cert-manager's is an eighth of the life, and three weeks at most. When it renews
// is the Certificate's to say (renewBefore) and the Secret does not repeat it, so
// this has to lie past what a Certificate may ordinarily ask for: below the third
// that is the default, and below the sixth of its documentation's own example, a
// ninety-day certificate renewed fifteen days ahead. The three weeks are for the
// long ones, whose renewBefore is written as a month whatever they live. What is
// left between is the time an issuance that fails is tried again, an hour later and
// then twice as long each time, and an eighth of ninety days still leaves a person
// eleven. A Certificate told to renew later than this is warned of before its
// turn, which is the side to be wrong on; one that was deleted leaves its Secret
// behind, annotation and all, and nobody renewing it, which is what being late says.
//
// CloudNativePG's is a day less than its seven, because it looks when it next
// reconciles the cluster and not on the hour. An operator told to renew later
// (EXPIRING_CHECK_THRESHOLD) says so nowhere this can read.
func (c tlsCert) window() time.Duration {
	switch c.Renewer {
	case certManager:
		return min(c.NotAfter.Sub(c.NotBefore)/8, 21*day)
	case cloudNativePG:
		return 6 * day
	}
	return warnDays * day
}

// parseCert decodes one Secret's tls.crt and keeps what is printed of it. A
// Secret that fails to decode or parse reports that as its problem rather than
// being dropped — silently skipping a certificate this capability exists to
// check is the one wrong way to fail here. Only the leaf certificate (the first
// PEM block, the order Kubernetes and every TLS peer both use) is judged; a
// bundle's intermediates typically outlive it by years and are not the
// question being asked.
func parseCert(b64PEM string) tlsCert {
	raw, err := base64.StdEncoding.DecodeString(b64PEM)
	if err != nil {
		return tlsCert{Problem: "tls.crt is not valid base64"}
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" {
		return tlsCert{Problem: "tls.crt has no parseable certificate"}
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return tlsCert{Problem: "tls.crt does not parse: " + err.Error()}
	}
	return tlsCert{Subject: leaf.Subject.CommonName, NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter}
}

// status is the word a page prints for the certificate at the moment it is
// asked, which is not the moment it was read.
func (c tlsCert) status(now time.Time) string {
	switch {
	case c.Problem != "":
		// Led by the grade: "tls.crt is not valid base64" leads with a name,
		// which the renderer draws plain and a program reads as no state at
		// all, on the one row that says the certificate cannot be checked.
		return "invalid — " + c.Problem
	case c.NotAfter.Before(now):
		return "expired"
	case c.NotAfter.Sub(now) >= c.window():
		return "ok"
	case c.Renewer != "":
		// Not the same work: the certificate of a person is renewed, and the one of
		// a controller is found out about there.
		return "expiring — " + string(c.Renewer) + " has not renewed it"
	}
	return "expiring soon"
}

// expiry is the date a listing prints, empty for a certificate that did not
// parse.
func (c tlsCert) expiry() string {
	if c.NotAfter.IsZero() {
		return ""
	}
	return c.NotAfter.Format("2006-01-02")
}

// certTrouble is the certificates kube.overview names, the most pressing of each
// first: of the ones about to lapse the one with least left, and of the lapsed the
// one that lapsed last, which is today's outage where another is a Secret nobody
// has used for a year.
type certTrouble struct{ expired, invalid, soon []tlsCert }

func (t certTrouble) all() []tlsCert { return slices.Concat(t.expired, t.invalid, t.soon) }

// certPressure is kube.overview's own summary: which secrets are already
// past their certificate's expiry, which hold no certificate that parses, and
// which are inside their window but not yet there.
//
// An invalid one is as broken as an expired one, and was in neither count: a
// TLS secret whose tls.crt is not a certificate is red in kube.cert.list and
// was nowhere in the overview whose job is to say a certificate needs looking
// at.
func certPressure(certs []tlsCert, now time.Time) certTrouble {
	var t certTrouble
	for _, c := range certs {
		switch left := c.NotAfter.Sub(now); {
		case c.Problem != "":
			t.invalid = append(t.invalid, c)
		case left < 0:
			t.expired = append(t.expired, c)
		case left < c.window():
			t.soon = append(t.soon, c)
		}
	}
	// Stable over a read that is sorted by namespace and name.
	slices.SortStableFunc(t.expired, func(a, b tlsCert) int { return b.NotAfter.Compare(a.NotAfter) })
	slices.SortStableFunc(t.soon, func(a, b tlsCert) int { return a.NotAfter.Compare(b.NotAfter) })
	return t
}

package main

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// keycloak.overview is one realm at a glance: its verdict, how many logins failed
// of late, how many sessions and users it holds and, with --detail, the settings
// that matter most and the clients, flows and sessions behind those numbers,
// composed through the one token its own Run minted rather than through
// plugin.Page.AddAs, which would mint one per section for what is supposed to be
// a single glance.
//
// A tile shows the first eight lines of the glance, so it opens with the verdict
// and ends with the realm's name, which never changes between two refreshes. The
// settings are as constant, so they are the detailed page's with the browser flow
// and the version: one of them that is wrong is named by the verdict, and one that
// is right is nothing to look at again every two minutes.
//
// **The glance is what a tile polls, so it reads what it prints and no more.**
// A run mints a token, which Keycloak writes down as a CLIENT_LOGIN event in
// the realm's own log, so a tile that ran every thirty seconds put one hundred
// and twenty of them an hour in the log an operator reads for real failures.
// And it asked for the client list to print a tally of it — a list that carries
// every confidential client's secret to whoever holds view-clients — and for
// the whole of /admin/serverinfo to print one version. Those two are what
// --detail adds, where somebody asked for the clients; the glance is the realm,
// a count of users, the session counts and the login failures of a day, none of
// which carries a secret. Refresh is the declared pace, a floor a configuration
// can only lengthen.

func overviewCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "keycloak.overview",
		Title:      "Realm",
		Summary:    "One realm at a glance: its verdict, failed logins, sessions and users",
		Keywords:   []string{"summary", "status", "dashboard", "sso", "logins", "failures"},
		Safety:     plugin.Read,
		Idempotent: true,
		Detailed:   true,
		Refresh:    2 * time.Minute,
		Description: "The first row, `status`, is the verdict: ok, or fail or warn with the worst facts " +
			"in a few words. Fail is a disabled realm, which refuses every login; warn is a protection " +
			"that is off and `keycloak.audit` grades (brute-force detection, TLS required nowhere, login " +
			"or admin events not recorded) or a row the client's roles cannot read. Then how many logins " +
			"failed in the last 24 hours, how many sessions the clients hold, the user count and, last, " +
			"the realm. Nothing here reads " +
			"the client list, which carries every confidential client's secret to its reader. " +
			"`detail` adds the settings the verdict is about (brute-force detection, SSL requirement, " +
			"self-registration, whether login and admin events are recorded), the client tally, the flow " +
			"each login goes through, the server version " +
			"when the client is allowed to see it — only a master-realm client is — the client " +
			"list, the flows and the active sessions per client. " +
			"For the grade, `keycloak.audit`.\n\n" +
			"The failed logins are a count and nothing else: who failed, and from where, is " +
			"`keycloak.event.list`, which needs a grant. It stops at 100, and it is not graded, since how " +
			"many is too many is the realm's own: a dashboard tile draws how it moves. It says `not recorded` " +
			"where the realm keeps no such event, and names the role where the client lacks `view-events`; " +
			"neither is a warning of its own.",
		Agent: "`status` is the verdict (ok; fail for a disabled realm; warn for brute force off, TLS required " +
			"nowhere, events not recorded or a row the role cannot read, with the facts), then the logins that " +
			"failed in 24 hours (a count, stopping at 100; who and from where is keycloak.event.list), " +
			"sessions, users and the " +
			"realm. The client list, which carries secrets, is not read. `detail` adds brute force, SSL " +
			"requirement, self-registration, events, the client tally, " +
			"browser flow, server version (a master-realm client only), clients, flows and sessions per " +
			"client. The grade is keycloak.audit.",
		Actions: []plugin.Action{
			{Key: "enter", Label: "show", Target: "keycloak.client.show", Source: plugin.ActionRow, Bare: true, Section: "clients"},
			{Key: "enter", Label: "show", Target: "keycloak.flow.show", Source: plugin.ActionRow, Bare: true, Section: "flows"},
			{Key: "enter", Label: "show", Target: "keycloak.client.show", Source: plugin.ActionRow, Bare: true, Section: "sessions"},
		},
		Run: runOverview,
	})
}

func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		detail := req.Bool("detail")
		rows, reads, verr := s.glance(ctx, detail)
		if verr != nil {
			return nil, verr
		}
		if detail {
			return detailedOverview(ctx, req, s, rows, reads)
		}
		return rows, nil
	})
}

// glanceReads is what the rows were made of that --detail prints again as
// tables, handed back so the page asks the server once.
type glanceReads struct {
	clients     []clientRep
	clientsErr  *view.Error
	sessions    []clientSessionStat
	sessionsErr *view.Error
}

// valueRoom is the width a value of the glance may take on one line of 80
// columns: less the widest key of the page, `self-registration`, and the two
// cells a renderer sets after it.
const valueRoom = 61

// glance reads the realm and the rows it is the glance of, the verdict first and
// the realm last. A row its role cannot read says so: one that left the page
// read as a realm with nothing to count, and the half-provisioned service
// account is the ordinary setup. The verdict says so too, as a warning.
//
// The verdict grades the facts the page shows, as keycloak.audit grades the same
// facts, so that a tile never says ok over a row the audit fails: a realm that is
// disabled fails the tile, and brute-force detection off, TLS required nowhere
// and no login or admin events recorded are its warnings (the audit fails them;
// a tile that is red on every realm left at its defaults is not read). "external", Keycloak's default, is the
// audit's warning and not this page's: it is a setting chosen on purpose behind a
// proxy, and a tile that is amber on every realm left at its default is not read.
func (s *session) glance(ctx context.Context, detail bool) (view.KeyValue, glanceReads, *view.Error) {
	var realm realmRep
	var reads glanceReads
	if verr := s.get(ctx, "", nil, &realm); verr != nil {
		return view.KeyValue{}, reads, verr
	}
	var rows []view.Pair
	numbers := map[string]float64{}
	add := func(key, value string) {
		if value != "" {
			rows = append(rows, view.Pair{Key: key, Value: value})
		}
	}
	// setting is a line that is graded where the verdict names it.
	setting := func(key, value string, off bool) {
		row := view.Pair{Key: key, Value: value}
		if off {
			row.Status = view.GradeWarn
		}
		rows = append(rows, row)
	}
	count := func(key, value, figure string, n int) {
		rows = append(rows, view.Pair{Key: key, Value: value, Figure: figure})
		numbers[figure] = float64(n)
	}
	var fails, warns, unread []string
	unreadRow := func(key, why string) {
		add(key, format.Clip(view.CouldNotRead(why), valueRoom))
		unread = append(unread, key)
	}

	switch failed, verr := s.failedLogins(ctx, realm, time.Now()); {
	case verr != nil:
		unreadRow("failed logins", verr.Message)
	case failed.why != "":
		rows = append(rows, view.Pair{Key: "failed logins", Value: failed.why, Status: view.GradePlain})
	default:
		count("failed logins", failed.text(), "failed_logins", failed.n)
	}
	reads.sessions, reads.sessionsErr = s.clientSessionStats(ctx)
	if reads.sessionsErr != nil {
		unreadRow("sessions", reads.sessionsErr.Message)
	} else if active, offline, ok := sessionTally(reads.sessions); ok {
		count("sessions", sessionLine(active, offline), "active_sessions", active)
		numbers["offline_sessions"] = float64(offline)
	} else {
		unreadRow("sessions", "a session count that is not a number")
	}
	if n, verr := s.userCount(ctx); verr != nil {
		unreadRow("users", verr.Message)
	} else {
		count("users", strconv.Itoa(n), "users", n)
	}
	if detail {
		reads.clients, reads.clientsErr = s.clients(ctx)
		if reads.clientsErr != nil {
			unreadRow("clients", reads.clientsErr.Message)
		} else {
			add("clients", clientTally(reads.clients))
		}
	}

	// The name is whoever's made the realm, and grades nothing by the word it
	// begins with.
	identity := view.Pair{Key: "realm", Value: listed(realm.Realm), Status: view.GradePlain}
	if realm.partial() {
		unreadRow("settings", s.settingsDenied().Message)
	} else {
		if detail {
			setting("brute force", onOff(realm.BruteForceProtected), !realm.BruteForceProtected)
			setting("ssl required", realm.SSLRequired, realm.SSLRequired == "none")
			add("self-registration", yesNo(realm.RegistrationAllowed)+" · verify email: "+yesNo(realm.VerifyEmail))
			setting("events", "login "+onOff(realm.EventsEnabled)+" · admin "+onOff(realm.AdminEventsEnabled),
				!realm.EventsEnabled || !realm.AdminEventsEnabled)
		}
		if realm.Enabled {
			identity.Value += " · enabled"
		} else {
			identity.Value += " · disabled"
			identity.Status = view.GradeFail
			fails = append(fails, "realm disabled")
		}
		warns = append(warns, realm.protectionsOff()...)
	}

	// The realm is who this is, the one row of identity, and it comes last: it
	// is the part of the page that never changes between two refreshes.
	rows = append(rows, identity)
	if detail {
		if realm.BrowserFlow != "" {
			rows = append(rows, view.Pair{Key: "browser flow", Value: listed(realm.BrowserFlow), Status: view.GradePlain})
		}
		// The version is on /admin/serverinfo, which Keycloak answers in full
		// to a master-realm admin and as a stripped-down document — themes,
		// providers, no systemInfo — to anyone else. Silent rather than an
		// error when it is the latter: the realm answered, and the version is
		// the one thing about it the operator's own choice of client scope
		// withholds. A server that does not answer at all is not that.
		if v, verr := s.serverVersion(ctx); verr != nil {
			unreadRow("version", verr.Message)
		} else if v != "" {
			add("version", v)
		}
	}
	return view.KeyValue{Pairs: append([]view.Pair{glanceVerdict(fails, warns, unread)}, rows...), Numbers: numbers}, reads, nil
}

// protectionsOff is what the realm leaves open that the audit grades, in the few
// words a verdict has.
func (r realmRep) protectionsOff() []string {
	var off []string
	if !r.BruteForceProtected {
		off = append(off, "brute force off")
	}
	if r.SSLRequired == "none" {
		off = append(off, "ssl not required")
	}
	switch {
	case !r.EventsEnabled && !r.AdminEventsEnabled:
		off = append(off, "events off")
	case !r.EventsEnabled:
		off = append(off, "login events off")
	case !r.AdminEventsEnabled:
		off = append(off, "admin events off")
	}
	return off
}

// glanceVerdict is ok, or the worst grade and the facts that earn it: the
// failures, then the protections that are off, then the rows that could not be
// read, as many as fit and the rest counted. Only a fact that stops the realm
// from working fails the tile; a protection left off is a posture, amber and not
// red, because a tile that is red on every realm left at its defaults is a tile
// nobody reads (keycloak.audit is where each of them is graded in full).
//
// Several facts and not the first alone, as view.Verdict has it: a tile has no
// other line for a setting, so one left out here is one nobody is told of.
func glanceVerdict(fails, warns, unread []string) view.Pair {
	texts := slices.Clone(fails)
	texts = append(texts, warns...)
	if len(unread) > 0 {
		texts = append(texts, strings.Join(unread, ", ")+" could not be read")
	}
	if len(texts) == 0 {
		return view.StatusLine(view.GradeOK, "")
	}
	word := view.GradeWarn
	if len(fails) > 0 {
		word = view.GradeFail
	}
	room := valueRoom - utf8.RuneCountInString(string(word)+" — ")
	for k := len(texts); k >= 1; k-- {
		s := strings.Join(texts[:k], ", ")
		if k < len(texts) {
			s += " +" + strconv.Itoa(len(texts)-k)
		}
		if utf8.RuneCountInString(s) <= room {
			return view.StatusLine(word, s)
		}
	}
	return view.StatusLine(word, texts[0]+" +"+strconv.Itoa(len(texts)-1))
}

func detailedOverview(ctx context.Context, req plugin.Request, s *session, glance view.KeyValue, reads glanceReads) (view.View, error) {
	p := plugin.NewPage(ctx, req)
	put := func(id, title string, v view.View, verr *view.Error) {
		if verr != nil {
			p.Warn(verr)
			return
		}
		p.PutAs(id, title, v)
	}

	p.PutAs("summary", "at a glance", glance)

	var clients view.View
	if reads.clientsErr == nil {
		clients = clientTableOf(reads.clients)
	}
	put("clients", "clients", clients, reads.clientsErr)
	flows, verr := s.flowTable(ctx)
	put("flows", "flows", flows, verr)
	var sessions view.View
	if reads.sessionsErr == nil {
		sessions = sessionStatTable(reads.sessions)
	}
	put("sessions", "sessions per client", sessions, reads.sessionsErr)

	return p.View(), nil
}

// serverVersion is the Keycloak version, or "" when this client may not
// see it.
func (s *session) serverVersion(ctx context.Context) (string, *view.Error) {
	var info serverInfo
	if verr := s.getServer(ctx, "serverinfo", &info); verr != nil {
		return "", verr
	}
	return info.SystemInfo.Version, nil
}

// userCount is the realm's user count — the API has an endpoint for the
// number alone, so a realm of fifty thousand costs one small answer.
func (s *session) userCount(ctx context.Context) (int, *view.Error) {
	var n int
	if verr := s.get(ctx, "users/count", nil, &n); verr != nil {
		return 0, verr
	}
	return n, nil
}

// clientTally is "8 · 3 confidential, 5 public" — the split is the part
// that says what kind of realm this is.
func clientTally(clients []clientRep) string {
	var confidential, public, bearer int
	for _, c := range clients {
		switch c.kind() {
		case "confidential":
			confidential++
		case "public":
			public++
		default:
			bearer++
		}
	}
	out := strconv.Itoa(len(clients)) + " · " + strconv.Itoa(confidential) + " confidential, " + strconv.Itoa(public) + " public"
	if bearer > 0 {
		out += ", " + strconv.Itoa(bearer) + " bearer-only"
	}
	return out
}

// sessionTally is how many client sessions the realm holds open, and how many it
// keeps for a client that is away. A user signed in to two applications is two of
// them, which is what the per-client table below sums to as well. The counts are
// strings, which is Keycloak's choice, so one that is not a number is the reply
// being something other than what was asked for, and said so rather than counted as
// nothing.
func sessionTally(stats []clientSessionStat) (active, offline int, ok bool) {
	for _, st := range stats {
		a, errA := strconv.Atoi(st.Active)
		o, errO := strconv.Atoi(st.Offline)
		if errA != nil || errO != nil {
			return 0, 0, false
		}
		active += a
		offline += o
	}
	return active, offline, true
}

func sessionLine(active, offline int) string {
	switch {
	case active == 0 && offline == 0:
		return "none"
	case offline == 0:
		return strconv.Itoa(active) + " active"
	}
	return strconv.Itoa(active) + " active, " + strconv.Itoa(offline) + " offline"
}

// failuresCounted is how many failed logins the overview counts. One more is
// asked for, which is what tells a hundred from the first hundred of more.
const failuresCounted = 100

// failureWindow is how far back they are counted. A window that moves with the
// clock and not "since yesterday", which is a day long in the morning and two at
// night: a tile keeps the count over time, and one that climbs all day and falls
// at midnight is drawn as an attack that is not there.
const failureWindow = 24 * time.Hour

// loginFailure is a LOGIN_ERROR event with the one field a count needs. The event
// carries what was typed as a username and the address it was typed from, which
// keycloak.event.list needs a grant to show. A shape with no field for either is
// how neither becomes anything this page could, as clientRep has none for a secret.
type loginFailure struct {
	Time int64 `json:"time"`
}

// failures is how many logins failed in the window, or why that is not known.
type failures struct {
	n      int
	more   bool
	window time.Duration
	why    string
}

func (f failures) text() string {
	n := strconv.Itoa(f.n)
	switch {
	case f.more:
		n += "+"
	case f.n == 0:
		n = "none"
	}
	return n + " in " + format.Duration(f.window)
}

// failedLogins counts the logins that failed, and says why it cannot where that is
// no trouble of the realm's: one that keeps no such event, and a client without
// the one role that reads them, which everything else here does without.
func (s *session) failedLogins(ctx context.Context, realm realmRep, now time.Time) (failures, *view.Error) {
	switch {
	case realm.partial():
		return failures{why: "not known"}, nil
	// No type named is every type Keycloak saves by default, this one among them.
	case !realm.EventsEnabled, len(realm.EnabledEventTypes) > 0 && !slices.Contains(realm.EnabledEventTypes, "LOGIN_ERROR"):
		return failures{why: "not recorded"}, nil
	}
	out := failures{window: failureWindow}
	if kept := time.Duration(realm.EventsExpiration) * time.Second; kept > 0 {
		out.window = min(out.window, kept)
	}
	// A date is the one form of dateFrom every version takes, and the day it starts
	// is the server's own in the older ones, as much as twelve hours after UTC's. So
	// it is asked for from a day that covers the window anywhere, and the window is
	// counted here.
	from := now.Add(-failureWindow - 12*time.Hour).UTC().Format(time.DateOnly)
	var events []loginFailure
	if verr := s.get(ctx, "events", query("type", "LOGIN_ERROR", "dateFrom", from, "max", strconv.Itoa(failuresCounted+1)), &events); verr != nil {
		if verr.Code == "keycloak.denied" {
			return failures{why: "needs view-events"}, nil
		}
		return failures{}, verr
	}
	// Keycloak lists the newest first, so the ones left out are older than all of
	// these.
	since := now.Add(-out.window).UnixMilli()
	for _, e := range events {
		if e.Time >= since {
			out.n++
		}
	}
	if out.n > failuresCounted {
		out.n, out.more = failuresCounted, true
	}
	return out, nil
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// query is the shorthand for the Admin API's paging and filter parameters.
func query(pairs ...string) url.Values {
	q := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			q.Set(pairs[i], pairs[i+1])
		}
	}
	return q
}

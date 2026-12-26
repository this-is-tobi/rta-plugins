// Command rta-plugin-keycloak reads a Keycloak realm the way its owner
// needs to: who exists and whether they have a second factor, which
// clients are registered and how each one authenticates, what the
// authentication flows require, who is signed in, what the event log
// says — and, behind keycloak.audit, a grade of the realm against named
// controls: MFA, brute-force detection, password policy, client settings,
// token lifetimes, event logging, realm defaults and who holds admin.
//
// # What it acts as
//
// A confidential client's service account, never an administrator. The
// operator creates a client with service accounts enabled, grants that
// account the realm-management roles view-users, view-clients, view-realm,
// view-events and view-authorization, gives the client the default client
// scope kc-admin-api where the realm has one (Keycloak 26.8.2 on), and gives
// this plugin the client id and secret. Every call mints a five-minute token from the secret and
// throws it away — no admin session, no stored bearer token, and a blast
// radius that is exactly the view-* roles the operator chose. The direct
// access grant (an admin's own password through a public client) would
// answer the same questions, and keycloak.audit flags it wherever a client
// has it on: the plugin must not be what it grades.
//
// # Nothing here changes a realm, and what the read tier holds
//
// Identity administration is authority-expanding by nature — a user created,
// a role granted, a client registered is how an agent would mint itself an
// identity — so a write set is its own design with its own gates, and none of
// it is here.
//
// The tiers draw the line where pg's and etcd's do: the read tier describes
// the thing, and anything that returns a value somebody stored is behind a
// grant. What is read describes how the realm is set up — its size and
// protections, its clients and what each may do, its roles and flows, and the
// grade of all of that. What is Write, for what it discloses and not for what
// it changes, is the realm's people: who exists (keycloak.user.list,
// keycloak.user.show), who is signed in and from where (keycloak.session.list),
// who signed in or failed to, and from which address (keycloak.event.list), and
// who changed what, from where (keycloak.event.admin). Those are values a
// person stored, and a grant for a profile's reads is not consent to them.
// keycloak.audit stays a read because grading is its job, and a finding that
// names the accounts it is about — who holds an administrative role, the first
// few without a second factor — is the finding; it is a handful, and never the
// directory.
// keycloak.overview says how many logins failed and no more: it reads the same
// events as keycloak.event.list, into a shape with no field for who or from where.
//
// Two things a read could return are never returned. A client's secret:
// a client representation carries it to anyone with view-clients, and this
// plugin decodes into a shape that has no field for it (types.go says how).
// And a user's credentials: what exists is listed by type — password, otp,
// webauthn — and never by value, which the API does not hand out either.
//
// Build it and put it on your $PATH as `rta-plugin-keycloak`:
//
//	cd plugins/keycloak && go build -o ~/.local/bin/rta-plugin-keycloak .
//
// State the instance once, in rta's config, under the artifact's own
// section — `rta explain keycloak.overview` prints the exact heading
// including the digest:
//
//	plugins:
//	  keycloak@<digest>:
//	    url: https://sso.internal
//	    realm: main
//	    client-id: rta
//
// and export RTA_KEYCLOAK_CLIENT_SECRET, or map it from the store in a
// profile. Every capability here reaches off the box, so none of them —
// keycloak.overview included — appear on the automatic dashboard on their
// own (see cap's comment); add one explicitly once you have decided
// polling it is fine:
//
//	dashboard:
//	  tiles:
//	    - id: keycloak.overview
package main

import (
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk"
	"github.com/this-is-tobi/rta/pkg/view"
)

func main() { sdk.Serve(Plugin()) }

// cap builds a capability with the shared connection inputs appended, so no
// declaration here can forget one and no two can disagree about a default.
//
// Every capability here is NoPreview because every one reaches off the
// box: the automatic dashboard runs Read capabilities unasked every few
// seconds, and an identity provider that every login in the company goes
// through is not something this plugin gets to decide, on its own, is
// fine to poll — each poll is a token minted and a login event written
// to that realm's own log. An operator who has looked at their deployment
// and decided otherwise still can: dashboard.tiles accepts any capability
// regardless of NoPreview, because naming one in a config file is the
// asking.
func cap(c plugin.Capability, own ...plugin.Field) plugin.Capability {
	c.Inputs = append(own, connFields()...)
	c.NoPreview = true
	return c
}

// version is what this build claims to be, stamped by whatever built it:
// `-X main.version=`, which is the Makefile's flag and GoReleaser's own
// default. A build nobody stamped says "dev" rather than claiming a release
// number that was never cut.
var version = "dev"

func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "keycloak",
		Summary: "Keycloak: users, clients, roles, flows, sessions, events — and a realm graded against named controls",
		Version: version,
		Capabilities: []plugin.Capability{
			overviewCapability(),
			userListCapability(),
			userShowCapability(),
			clientListCapability(),
			clientShowCapability(),
			roleListCapability(),
			flowListCapability(),
			flowShowCapability(),
			sessionListCapability(),
			eventListCapability(),
			eventAdminCapability(),
			auditCapability(),
		},
	}
}

// mostListed is the most one call lists, which is what bounds the limit of
// each listing here.
const mostListed = 1000

// limitField is the bound every listing here carries. The Admin API pages
// with first/max and defaults to a hundred; a realm with fifty thousand
// users is ordinary, and "list them all" is a report nobody reads on a
// terminal. Config-backed so an operator who knows their realm sets it
// once.
//
// Named limit, as every other plugin's row bound is, and not max, which is
// the Admin API's own word for it: an agent that learned `limit` from pg, etcd
// and s3 passed it here and was refused as an unknown argument.
func limitField(key string, def, ceiling int, help string) plugin.Field {
	return plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: key, Default: def, Min: 1, Max: ceiling, Help: help}
}

// one past the bound is what the Admin API is asked for, so a page that
// ends on the boundary can be told from one that was cut off — the
// difference between "that is all of them" and "there are more" cannot be
// guessed from a count.
func askFor(limit int) int { return limit + 1 }

// bounded cuts rows back to limit, and reports whether rows beyond it came.
func bounded[T any](rows []T, limit int) ([]T, bool) {
	if len(rows) > limit {
		return rows[:limit], true
	}
	return rows, false
}

// stoppedAt says a listing was cut off where a reader of the table looks.
// A listing that quietly ended at its bound reads exactly like a realm with
// that many in it, which is the answer an agent would act on. The sentence is
// for a person. A program is told by More (view.Table.More), since none of
// these lists is counted, and the key that asks for more rows goes by it: a
// Total of the rows sent would say they are all there are. narrow is what else
// makes the list shorter, or nothing.
func stoppedAt(t view.Table, limit int, noun string, sf plugin.Surface, narrow string) view.Table {
	t.More, t.Total = true, 0
	var ways []string
	if limit < mostListed {
		ways = append(ways, "raise "+sf.InputName("limit"))
	}
	if narrow != "" {
		ways = append(ways, narrow)
	}
	hint := strings.Join(ways, ", or ")
	if hint == "" {
		hint = strconv.Itoa(mostListed) + " is the most one call lists"
	}
	t.Warnings = append(t.Warnings, view.Error{
		Code:    "keycloak.list.partial",
		Message: "stopped at " + format.CountOf(limit, noun) + "; the realm has more",
		Hint:    hint,
	})
	return t
}

// finish stamps a table's Total once its rows are in, unless the list goes on
// past them.
func finish(t view.Table) view.Table {
	if !t.More {
		t.Total = len(t.Rows)
	}
	return t
}

// withEmpty says what a table with no rows is, for the person reading it: the
// table is the answer to a program and to an agent, and a bare grid of headings
// reads on a terminal like a listing that failed.
func withEmpty(t view.Table, sentence string) view.Table {
	if len(t.Rows) == 0 {
		t.Empty = sentence
	}
	return t
}

// columns is the shorthand for a table with plain text columns and a few
// kinded ones — the kinds are what let a renderer align and grade.
func columns(cols ...view.Column) view.Table { return view.Table{Columns: cols} }

func col(name string) view.Column { return view.Column{Name: name} }

// nameCol is a column of names somebody else chose — a username, a client's
// id, a flow, a role — whose cells are nameCell's: the drawing a person reads,
// and beside it the name a program and a row's action take.
func nameCol(name string) view.Column { return view.Column{Name: name, Kind: view.KindName} }

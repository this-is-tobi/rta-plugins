package main

import (
	"encoding/json"
	"strings"
	"time"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// nearTheEnd is the most of a token's life its end is news for: a week is enough
// to ask somebody for another, and a tenth of a token of a year is five.
const nearTheEnd = 7 * 24 * time.Hour

// tokenLine is when the token the page reads with stops working, whether it can be
// renewed, and what the page costs a token that can be used only so many times.
//
// **A token is graded in the last tenth of what a renewal gives it**, or its last
// week where that is less. What renews a token does it well before: Vault's own
// client, which the agent and most operators are built on, with a third of the
// life left, and it stops trying between a fifth and a tenth to log in for another.
// So a token down there is one that nothing renews, and a short one that something
// does is never amber on its way round.
func tokenLine(secret *vaultapi.Secret, now time.Time, found *view.Verdict) view.Pair {
	uses := secret.Data["num_uses"]
	if n, _ := wholeNumber(uses); n < 0 {
		// Whatever time it had left: it was gone with the lookup that said so.
		found.Warn("the token has no uses left")
		return view.Pair{Key: "token", Value: "no uses left, this page spent the last one", Status: view.GradeWarn}
	}
	line := view.Pair{Key: "token"}
	text, ending := tokenExpiry(secret.Data, now)
	if ending != "" {
		found.Warn("the token " + ending)
		line.Status = view.GradeWarn
	}
	line.Value = text
	if spent := tokenUses(uses); spent != "" {
		line.Value += ", " + spent
	}
	return line
}

// tokenExpiry is when a token ends, and the same in fewer words when that is near.
//
// A token that never expires says so, without a grade: a bare "0" reads as one
// already out of time, which is the opposite fact and the one an agent would act
// on. Vault answers a ttl of 0 for it and no expire_time; with one, the token is in
// its last second.
//
// The creation_ttl is what the token was made with, and a renewal sets the ttl
// back to it. A token with a period is set back to the period instead. An explicit
// max TTL is an end no renewal moves: the ttl of a login falls short of
// creation_ttl as it nears it and the token is graded by its last tenth like any
// other, since what logged in logs in again. **A token with a period is made to be
// renewed for ever**, by something that holds it and cannot make another, so its
// own end is told as far ahead as that of a token nothing renews.
func tokenExpiry(data map[string]any, now time.Time) (text, ending string) {
	left, ok := secondsOf(data["ttl"])
	expires, _ := data["expire_time"].(string)
	switch {
	case !ok:
		return "expiry not reported", ""
	case left <= 0 && expires == "":
		return "does not expire", ""
	case left <= 0:
		return "expires now", "expires now"
	}
	whole, _ := secondsOf(data["creation_ttl"])
	if period, _ := secondsOf(data["period"]); period > 0 {
		whole = period
		limit, _ := secondsOf(data["explicit_max_ttl"])
		if made, ok := wholeNumber(data["creation_time"]); ok && limit > 0 {
			if end := time.Unix(made, 0).Add(limit).Sub(answeredAt(expires, left, now)); nearItsEnd(end, limit) {
				ending = "ends in " + format.Left(end) + " for good"
				return ending + " (explicit max TTL)", ending
			}
		}
	}
	text = "expires in " + format.Left(left)
	if nearItsEnd(left, whole) {
		ending = text
	}
	switch data["renewable"] {
	case true:
		text += ", renewable"
	case false:
		text += ", not renewable"
	}
	return text, ending
}

func nearItsEnd(left, whole time.Duration) bool {
	return left < min(whole/10, nearTheEnd)
}

// answeredAt is the moment the token was looked up by the clock of the Vault, which
// is the one that ends it: when it expires, less what it said was left. This
// machine's own clock where Vault gave no time.
func answeredAt(expires string, left time.Duration, now time.Time) time.Time {
	at, err := time.Parse(time.RFC3339Nano, expires)
	if err != nil {
		return now
	}
	return at.Add(-left)
}

func secondsOf(v any) (time.Duration, bool) {
	n, ok := wholeNumber(v)
	return time.Duration(n) * time.Second, ok
}

// unknownToken is whether Vault refused the lookup because it knows no such token:
// one that expired, was revoked or was mistyped. Vault has said so beside its
// "permission denied" for some versions (1.19 does, 1.15 does not); an older one
// has the same words for this and for a policy, and its row cannot tell them apart.
func unknownToken(verr *view.Error) bool {
	return verr.Code == "vault.denied" &&
		(strings.Contains(verr.Message, "invalid token") || strings.Contains(verr.Message, "bad token"))
}

// tokenUses says what this page costs a token that can be used only so many
// times, and nothing for one that can be used without limit.
//
// **Reading a token spends one of its uses**, and the overview reads it every
// time: a token made with -use-limit=3 answered three runs and the fourth said
// "token unreadable — permission denied", on a tile that re-ran every thirty
// seconds. Vault reports num_uses once the lookup has been counted: 0 for a
// token with no limit, the uses left otherwise, and -1 on the lookup that spent
// the last, which tokenLine says in place of the rest.
func tokenUses(v any) string {
	if n, _ := wholeNumber(v); n > 0 {
		return "has " + format.CountOf(int(n), "use") + " left; this page spends one"
	}
	return ""
}

// wholeNumber reads the integer Vault's JSON decoded into whichever type the
// decoder handed back.
func wholeNumber(v any) (int64, bool) {
	switch t := v.(type) {
	case json.Number:
		n, err := t.Int64()
		return n, err == nil
	case float64:
		return int64(t), true
	case int:
		return int64(t), true
	case int64:
		return t, true
	}
	return 0, false
}

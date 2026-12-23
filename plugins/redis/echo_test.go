package main

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A server with no AUTH, a proxy above all, answers it as an unknown command
// and quotes the arguments, the password among them, and a refusal is printed,
// sent to an agent and recorded.
func TestTheServersAnswerToAUTHDoesNotRepeatThePassword(t *testing.T) {
	password := "pw-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	for name, tc := range map[string]struct{ answer, code string }{
		"arguments quoted": {"-ERR unknown command 'AUTH', with args beginning with: '" + password + "', \r\n",
			"redis.unsupported"},
		"arguments quoted another way": {"-ERR unknown command: AUTH " + password + "\r\n", "redis.unsupported"},
		"a code of its own":            {"-DENIED AUTH " + password + " is filtered\r\n", "redis.server.error"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := newFakeServer(t, map[string]string{"AUTH " + password: tc.answer})
			_, err := run(t, "redis.overview", srv, map[string]any{"password": password})
			ve := view.AsError(err, "x")
			if ve.Code != tc.code {
				t.Fatalf("code = %s, want %s: %s", ve.Code, tc.code, ve.Message)
			}
			if said := ve.Message + "\n" + ve.Hint; strings.Contains(said, password) {
				t.Errorf("the refusal repeats the password: %q", said)
			}
		})
	}
}

// What a server says that does not quote the password is relayed as it was.
func TestAServersOwnWordsAreStillRelayed(t *testing.T) {
	srv := newFakeServer(t, map[string]string{"PING": "-ERR unknown command 'PING', with args beginning with: \r\n"})
	_, err := run(t, "redis.overview", srv, nil)
	if ve := view.AsError(err, "x"); !strings.Contains(ve.Message, "with args beginning with") {
		t.Errorf("message = %q, want the server's words", ve.Message)
	}
}

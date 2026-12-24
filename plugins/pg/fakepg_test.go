package main

import (
	"crypto/tls"
	"net"
	"slices"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgproto3"
)

// login is what one connection that reached a fakePG's login showed it.
type login struct {
	overTLS bool
	// name is the server name the handshake asked for.
	name string
	// presented is the common name of the client certificate, "" for none.
	presented string
	password  string
}

// fakePG is as much of a PostgreSQL as a connection needs. It answers the
// request for TLS with the certificate offers holds, or, when offers is nil, as
// a server with ssl = off does; it asks for the password in the clear and takes
// any; and it is then ready for a statement nobody sends. It returns its port
// and the logins so far, each one kept before the client is told it is in.
func fakePG(t *testing.T, offers *tls.Config) (port int, logins func() []login) {
	t.Helper()
	return fakePGServing(t, offers, func(backend *pgproto3.Backend) {
		for backend.Flush() == nil {
			if _, err := backend.Receive(); err != nil {
				return
			}
		}
	})
}

// fakePGServing is a fakePG that hands each connection to serve once it is logged in, with the
// word that says so still to be flushed.
func fakePGServing(t *testing.T, offers *tls.Config, serve func(*pgproto3.Backend)) (port int, logins func() []login) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	var mu sync.Mutex
	var seen []login
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				answerLogin(conn, offers, func(in login) {
					mu.Lock()
					defer mu.Unlock()
					seen = append(seen, in)
				}, serve)
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, func() []login {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(seen)
	}
}

func answerLogin(conn net.Conn, offers *tls.Config, keep func(login), serve func(*pgproto3.Backend)) {
	var in login
	backend := pgproto3.NewBackend(conn, conn)
	asked, err := backend.ReceiveStartupMessage()
	if err != nil {
		return
	}
	if _, forTLS := asked.(*pgproto3.SSLRequest); forTLS {
		if offers == nil {
			// The client hangs up, or goes on in the clear on this connection.
			if _, err := conn.Write([]byte{'N'}); err != nil {
				return
			}
		} else {
			if _, err := conn.Write([]byte{'S'}); err != nil {
				return
			}
			secured := tls.Server(conn, offers)
			if err := secured.Handshake(); err != nil {
				return
			}
			state := secured.ConnectionState()
			in.overTLS, in.name = true, state.ServerName
			if len(state.PeerCertificates) > 0 {
				in.presented = state.PeerCertificates[0].Subject.CommonName
			}
			backend = pgproto3.NewBackend(secured, secured)
		}
		if _, err := backend.ReceiveStartupMessage(); err != nil {
			return
		}
	}
	backend.Send(&pgproto3.AuthenticationCleartextPassword{})
	if backend.Flush() != nil || backend.SetAuthType(pgproto3.AuthTypeCleartextPassword) != nil {
		return
	}
	answer, err := backend.Receive()
	if err != nil {
		return
	}
	if given, ok := answer.(*pgproto3.PasswordMessage); ok {
		in.password = given.Password
	}
	keep(in)
	backend.Send(&pgproto3.AuthenticationOk{})
	backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
	serve(backend)
}

// mariadb is a separate module, like every plugin here: a first-party plugin is
// the proof the SDK works, and it only proves it by consuming the SDK exactly
// as a stranger would. A stranger cannot reach into rta's internal packages,
// and neither can this.
//
module github.com/this-is-tobi/rta-plugins/plugins/mariadb

go 1.27.5

// Keeps macOS's own certificate verifier when SSL_CERT_FILE or SSL_CERT_DIR
// is set, as rta's go.mod does, and says why. Go 1.31 removes the setting
// and refuses this line; the check recipe in the Makefile says what then.
godebug x509sslcertoverrideplatform=0

require (
	github.com/this-is-tobi/rta v0.98.0
	github.com/this-is-tobi/rta-plugins/plugins/mysql v0.24.0
)

require (
	filippo.io/edwards25519 v1.2.0 // indirect
	github.com/charmbracelet/x/ansi v0.12.2 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/go-sql-driver/mysql v1.11.0 // indirect
	github.com/lucasb-eyer/go-colorful v1.5.0 // indirect
	github.com/mattn/go-runewidth v0.0.34 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

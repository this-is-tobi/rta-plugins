// Command rta-plugin-archive looks inside, shows, unpacks and makes archives —
// zip, tar, and tar or a single file compressed with gzip, zstd, snappy or
// bzip2 — and seals or opens them with age.
//
// # What it is for
//
// An agent with a shell already has unzip and tar, and they do what the
// archive says: an entry named ../../.bashrc is written there, a link planted
// in the archive is followed by the next entry written through it, and a few
// kilobytes that unpack to a hundred gigabytes fill the disk. What this adds
// is the refusal, made before a byte is written:
//
//   - every entry must land inside the folder named — no absolute path, no
//     "..", no backslash a Windows tool meant as a separator;
//   - a link must point inside that folder, and no entry may be written
//     through a link the same archive made;
//   - device files, pipes and sockets are refused, setuid, setgid and
//     world-write bits are dropped, and no owner is ever set;
//   - what it unpacks to is counted as it is decompressed, against a total, a
//     number of entries and a ratio to the archive's own size that the
//     operator sets and an agent cannot raise;
//   - nothing already there is overwritten.
//
// The whole archive is read once to judge it, and written on a second pass
// only when nothing was refused, so a refused archive leaves nothing behind.
// The writes go through the destination opened as an os.Root, so even a
// check that missed something cannot put a file outside it.
//
// # Looking at one entry
//
// archive.show is what an entry holds, with nothing unpacked: a text, a picture, what is in
// a folder, where a link points. The same refusals hold, and no more is read than is shown.
// It is a person's, as the built-in fs.show is: what an agent reads of a file is for its
// own client's rules to say, and those see a file that was unpacked and not an entry named
// in a call.
//
// # Packing
//
// archive.pack packs one file or one folder. Files named like credentials —
// .env, keys, certificates' private halves, .netrc and its kind, Terraform
// state, anything under a folder called secrets — are left out and named in
// the receipt, unless the operator includes them. Links are stored as links,
// never followed, so packing a folder cannot reach out of it.
//
// # Sealing
//
// An archive whose name ends in .age is encrypted with age: to recipients
// (age or SSH public keys), or to a passphrase. The passphrase and the
// identity file that opens one are the operator's, never an agent's: an
// agent that could name them could open whatever they protect. A zip with a
// password is not offered: the zip format's own encryption is either broken
// (ZipCrypto) or a vendor extension, and age is neither.
//
// # Paths
//
// Over MCP every path is judged by rta against the server's roots, and what
// this plugin is handed is the path rta judged. What it then writes below a
// destination it writes through an os.Root opened on it.
//
// Build it and put it on your $PATH as `rta-plugin-archive`:
//
//	cd plugins/archive && go build -o ~/.local/bin/rta-plugin-archive .
package main

import (
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk"
	"github.com/this-is-tobi/rta/pkg/view"
)

func main() { sdk.Serve(Plugin()) }

// version is what this build claims to be, stamped by whatever built it:
// `-X main.version=`, which is the Makefile's flag and GoReleaser's own
// default. A build nobody stamped says "dev" rather than claiming a release
// number that was never cut.
var version = "dev"

func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "archive",
		Summary: "Archives looked into, unpacked and made safely: zip, tar, gzip, zstd, snappy, bzip2, sealed with age",
		Version: version,
		Capabilities: []plugin.Capability{
			listCapability(),
			showCapability(),
			unpackCapability(),
			packCapability(),
		},
	}
}

// limitFields are the bounds an unpacking is held to. Local: an agent that
// could raise them could unpack the bomb they exist to refuse, so they are
// the operator's, in config or on the command line.
func limitFields() []plugin.Field {
	return []plugin.Field{
		{Name: "max-mib", Type: plugin.Int, Config: "max-mib", Default: 2048, Min: 1, Max: 1 << 20, Local: true,
			Help: "the most an archive may unpack to, in MiB"},
		{Name: "max-entries", Type: plugin.Int, Config: "max-entries", Default: 100000, Min: 1, Max: 10000000, Local: true,
			Help: "the most entries an archive may hold, each folder that only their paths name counted as one"},
		{Name: "max-ratio", Type: plugin.Int, Config: "max-ratio", Default: 1000, Min: 2, Max: 1000000, Local: true,
			Help: "the most an archive may unpack to, as a multiple of its own size"},
	}
}

// openFields are what opens a sealed archive. Local, both: the passphrase,
// and the identity file whose key opens what was sealed to it, are the
// operator's to give, and an agent that could name either could open
// anything sealed with it.
func openFields() []plugin.Field {
	return []plugin.Field{
		{Name: "identity", Type: plugin.Path, Config: "identity", Default: "", Local: true,
			Help: "an age identity file, to open an archive sealed to its key"},
		passphraseField(),
	}
}

func passphraseField() plugin.Field {
	return plugin.Field{Name: "passphrase", Type: plugin.Secret, Local: true, EnvFallback: true,
		Help: "the passphrase an archive is sealed with, or opened with"}
}

func col(name string) view.Column { return view.Column{Name: name} }

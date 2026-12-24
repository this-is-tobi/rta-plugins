// Command rta-plugin-terraform reads a Terraform or OpenTofu working
// directory: what it outputs, what its state holds, and whether the
// infrastructure has drifted from its configuration — and hands one output's
// value over as it is, for a Helm --set or a values file.
//
// # Nothing here applies anything
//
// There is no apply, no destroy, no import and no state edit, and that is the
// design rather than a first version's gap: those change infrastructure on the
// strength of a plan nobody read, and an agent is the last caller that should
// run one. What is here is reading, and a plan, which changes nothing either
// but runs the configuration's providers with their credentials — so it needs
// a grant.
//
// # Shelling out
//
// To the terraform (or tofu) the operator already runs, in the directory they
// name, so the backend, the provider credentials and the version are theirs:
// no state format, backend protocol or provider is reimplemented here, and a
// working directory that `terraform init` was never run in says so.
//
// Build it and put it on your $PATH as `rta-plugin-terraform`:
//
//	cd plugins/terraform && go build -o ~/.local/bin/rta-plugin-terraform .
//
// State the directory once, in rta's config, under the artifact's own section
// — `rta explain terraform.overview` prints the exact heading including the
// digest:
//
//	plugins:
//	  terraform@<digest>:
//	    dir: ~/infra/prod
//	    binary: tofu
//
// A state kept in S3 or GCS needs that cloud's credentials, which the plugin
// declares and the operator gives with `rta plugin access add terraform`.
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
		Name:    "terraform",
		Summary: "Terraform and OpenTofu: outputs, state, and drift, read from a working directory",
		Version: version,
		// The two remote state backends whose credentials live at a well-known
		// path. Declaring is asking; a local or HTTP backend needs neither.
		Needs: []plugin.Need{plugin.NeedAWS, plugin.NeedGCloud},
		Runs:  []plugin.Program{{Name: "terraform", Setting: "binary"}},
		Capabilities: []plugin.Capability{
			overviewCapability(),
			outputListCapability(),
			outputGetCapability(),
			stateListCapability(),
			workspaceListCapability(),
			planCapability(),
		},
	}
}

// cap appends the working-directory inputs every capability shares.
//
// NoPreview because every one runs terraform, which reads a remote backend
// for most configurations: the automatic dashboard runs Read capabilities
// unasked every few seconds, and a state read is a request to that backend
// with the operator's cloud credentials.
func cap(c plugin.Capability, own ...plugin.Field) plugin.Capability {
	c.Inputs = append(own, dirFields()...)
	c.NoPreview = true
	return c
}

const defaultBinary = "terraform"

// dirFields are which directory and which binary. Local: the directory decides
// which state and which credentials are read, and the binary is a program
// this machine runs, so both are the operator's to choose and never a remote
// caller's.
func dirFields() []plugin.Field {
	return []plugin.Field{
		{Name: "dir", Short: "C", Type: plugin.Path, Config: "dir", Default: "", Local: true,
			Help: "the working directory — where terraform init was run; the current one when omitted"},
		{Name: "binary", Type: plugin.String, Config: "binary", Default: defaultBinary, Local: true,
			Options: []string{"terraform", "tofu"}, Help: "which tool to run: terraform or tofu, found on $PATH"},
	}
}

func col(name string) view.Column { return view.Column{Name: name} }

func finish(t view.Table, empty string) view.Table {
	t.Total = len(t.Rows)
	if len(t.Rows) == 0 {
		t.Empty = empty
	}
	return t
}

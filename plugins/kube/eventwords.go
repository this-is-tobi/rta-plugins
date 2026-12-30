package main

import (
	"regexp"
	"slices"
	"strings"
)

// The words of an event, and of a container that waits, for a reader nobody gave a grant.
//
// Whatever fails on a pod says so by quoting what it was given: the runtime the command line, or
// the whole environment, a probe what its command printed, the mount command its options. Any of
// it can hold a password. There are several runtimes, and each words it in its own way and in
// another one a version later, so where such a thing is quoted, what is let through is what is
// known to be the kubelet's own, and a fixed sentence stands for the rest. A rule that names what
// to take out reads every runtime it has not met.

// probeSays is what the kubelet writes itself of a probe that failed: one over the network, whose
// answer it read, and not a command, whose output it copies
// (https://github.com/kubernetes/kubernetes/tree/master/pkg/probe). What follows the match is not
// its own, and nor is what stands in quotes at the end, which is the answer.
var probeSays = compiled(
	`HTTP probe failed with statuscode: \d+`,
	`Get "https?://[^"]*": [^"]*`,
	`dial tcp [0-9a-fA-F.:\[\]]+: (?:connect: [a-z ]+|i/o timeout)`,
	`service unhealthy \(responded with "[A-Z_]+"\)`,
	`timeout: health rpc did not complete within \S+`,
	`error: failed to connect service at "[^"]*": [^"]*`,
	`error: this server does not implement the grpc health protocol`,
)

// startSays is what the kubelet writes itself of a container that did not start: of its image, and
// of what the pod names and the cluster does not have.
var startSays = compiled(
	`Failed to (?:pull|inspect) image .*`,
	`Error: [A-Z][A-Za-z]+$`,
	`Error: (?:secret|configmap) "[^"]*" not found$`,
	`Error: couldn't find key \S+ in (?:Secret|ConfigMap) \S+$`,
	`Error: failed to sync (?:secret|configmap) cache: timed out waiting for the condition$`,
	`Error: container has runAsNonRoot and .*`,
	`Error: context deadline exceeded$`,
)

func compiled(leads ...string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(leads))
	for i, lead := range leads {
		out[i] = regexp.MustCompile("^" + lead)
	}
	return out
}

// ownOf is as much of said as one of known matches, and nothing where none does.
func ownOf(known []*regexp.Regexp, said string) string {
	for _, re := range known {
		if own := re.FindString(said); own != "" {
			return strings.TrimSpace(own)
		}
	}
	return ""
}

// withoutOutput is an event's message without what a container was given to run or printed, nor a
// value of a manifest that was refused. The first is the kubelet's to say, of a pod. The rest may
// be in an event about anything, and are looked for in every one: the message says what wrote it,
// not the kind it is about.
//
// What a webhook or a controller says in words of its own cannot be told from a value it repeats,
// and is left as it is.
func withoutOutput(e eventItem) string {
	msg := oneLine(e.Message)
	if kind := e.InvolvedObject.Kind; kind == "Pod" || kind == "" {
		switch e.Reason {
		case "Unhealthy":
			return withoutQuery(probeFailed(msg, strings.Contains(strings.TrimSpace(e.Message), "\n")))
		case "ProbeWarning":
			if probe, _, warned := strings.Cut(msg, " probe warning: "); warned {
				return probe + " probe warning"
			}
			return "a probe has a warning"
		case "FailedPostStartHook", "FailedPreStopHook":
			return "the hook's command failed"
		case "Failed":
			if own := ownOf(startSays, msg); own != "" {
				return withoutQuery(own)
			}
			return notStarted(msg)
		}
	}
	// A controller may repeat in an event of its own what a runtime said of a container it made.
	if quotesCommand(msg) {
		return notStarted(msg)
	}
	return withoutQuery(withoutRefused(withoutMountOptions(e.Message)))
}

// probeFailed is msg with the kubelet's own words of a probe and no others. An answer of several
// lines is a command's, whatever it opens with: the kubelet's are of one.
func probeFailed(msg string, lines bool) string {
	if probe, said, failed := strings.Cut(msg, " probe failed: "); failed {
		const late = "command timed out"
		own := ownOf(probeSays, said)
		switch {
		case strings.HasPrefix(said, late):
			own = late
		case lines:
			own = ""
		}
		if own == "" {
			return probe + " probe failed"
		}
		return probe + " probe failed: " + own
	}
	if probe, _, errored := strings.Cut(msg, " probe errored"); errored {
		said, why, _ := strings.Cut(msg[len(probe):], ": ")
		if code, _, coded := strings.Cut(why, " desc = "); coded && strings.HasPrefix(code, "rpc error: code = ") {
			return probe + said + ": " + code
		}
		return probe + said
	}
	return "a probe failed"
}

// quotesCommand reports whether msg has the words with which runc and crun lead to a command they
// could not run.
func quotesCommand(msg string) bool {
	return strings.Contains(msg, `exec: "`) || strings.Contains(msg, `exec: \"`) || strings.Contains(msg, "executable file")
}

// notStarted is that a container did not start, and why where the runtime says it in words that
// can be told without its own.
func notStarted(msg string) string {
	said := "the container could not be started"
	switch {
	case strings.Contains(msg, "executable file"), strings.Contains(msg, "error finding executable"),
		quotesCommand(msg) && strings.Contains(msg, "no such file or directory"):
		return said + ": its command is not in its image"
	case strings.Contains(msg, "permission denied"):
		return said + ": permission denied"
	case strings.Contains(msg, "context deadline exceeded"):
		return said + ": the container runtime did not answer in time"
	}
	return said
}

// mounting is where a failed mount begins to quote its command, the program first and the options
// after it. The driver of a share has its own words for it.
var mounting = regexp.MustCompile(`(?i)(?:occurred while running )?\bmount(?:ing)? (?:command|arguments|args):`)

// mountSays is what the two commands that mount a share over the network say of one they could not,
// which is the server's answer and holds none of the options.
var mountSays = regexp.MustCompile(`mount\.nfs4?: [^\n]+|mount error\(\d+\): [^\n]+`)

// withoutMountOptions is msg on one line, without the command that a failed mount quotes: its
// options hold the account a share is mounted with.
func withoutMountOptions(msg string) string {
	at := mounting.FindStringIndex(msg)
	if at == nil {
		return oneLine(msg)
	}
	said := strings.TrimRight(oneLine(msg[:at[0]]), ": ")
	if answer := mountSays.FindString(msg[at[1]:]); answer != "" {
		said += ": " + oneLine(answer)
	}
	return said
}

// hidden stands in the place of a value that is not shown.
const hidden = "<hidden>"

var (
	// refusing is how Kubernetes says that it did not take a value, up to that value: the field,
	// then what is wrong with it
	// (https://github.com/kubernetes/apimachinery/blob/master/pkg/util/validation/field/errors.go).
	// An apply says it of a value of another type.
	refusing = regexp.MustCompile(`(?i)(\S+: )?\b(?:(?:invalid|unsupported|duplicate) value: *|expected [a-z]+, got &)`)
	// bareValue is a value written without quotes, as a number is, and what may follow one.
	bareValue = regexp.MustCompile(`^([-+.\w]+)(?:[:,\]\n]|$)`)
	// tellsNothing is a value that says nothing of what is stored: an empty one, a yes or a no,
	// and the bare name of a type, which is all that a rule of a CRD says it refused.
	tellsNothing = regexp.MustCompile(`^(?:\\*"(?:|object|array|string|integer|number|boolean|null)\\*"|true|false|null)$`)
)

// immutable is the one thing said behind an object that is worth keeping, and is the same whatever
// the object is.
const immutable = "field is immutable"

// withoutRefused is text without the values that Kubernetes says it refused. Which field, and why,
// is what helps, and a field of a resource of somebody's own is as often a password as not. What is
// refused under metadata is a name or a label, but for an annotation, which may hold anything.
//
// The reason may quote the value a second time, so it goes from the rest of the text too.
func withoutRefused(text string) string {
	leads := refusing.FindAllStringSubmatchIndex(text, -1)
	if leads == nil {
		return text
	}
	var out strings.Builder
	var again []string
	begin := leads[0][0]
	done := begin
	for _, at := range leads {
		from := at[1]
		// One that a value holds went with it.
		if from <= done {
			continue
		}
		value := refusedValue(text[from:])
		if at[2] >= 0 && namesOnly(text[at[2]:at[3]]) || tellsNothing.MatchString(value) {
			continue
		}
		out.WriteString(text[done:from] + hidden)
		done = from + len(value)
		if done == len(text) && strings.Contains(value, immutable) {
			out.WriteString(": " + immutable)
		}
		if strings.HasSuffix(value, `"`) {
			again = append(again, value, hidden)
		}
	}
	out.WriteString(text[done:])
	return text[:begin] + strings.NewReplacer(again...).Replace(out.String())
}

// namesOnly reports whether what a field at path is given is a name and no value.
func namesOnly(path string) bool {
	path = strings.TrimLeft(path, "[('\"`\\.")
	return strings.HasPrefix(path, "metadata.") && !strings.HasPrefix(path, "metadata.annotations")
}

// refusedValue is the value text begins with, or all of text where nobody can say where that ends:
// an object, or a value that is not written as Kubernetes writes one.
func refusedValue(text string) string {
	if bare := bareValue.FindStringSubmatch(text); bare != nil {
		return bare[1]
	}
	escapes := len(text) - len(strings.TrimLeft(text, `\`))
	if !strings.HasPrefix(text[escapes:], `"`) {
		return text
	}
	run := 0
	for i := escapes + 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			run++
		case '"':
			// The whole sentence may have been quoted in turn, and each time it was a quote of the
			// value's own has more escapes before it than the one that ends the value.
			if run <= escapes || (run-escapes)/(escapes+1)%2 == 0 {
				return text[:i+1]
			}
			run = 0
		default:
			run = 0
		}
	}
	return text
}

// address is a URL in a sentence: its scheme, the account in it, the host and the path, and the rest.
var address = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s"'?#]*@)?([^\s"'?#]*)([?#][^\s"']*)?`)

// withoutQuery is msg with no account in an address and no query behind one: a probe is asked with a
// token there, and the layer of an image is fetched from a signed address.
func withoutQuery(msg string) string { return address.ReplaceAllString(msg, "$1$3") }

// ownWords are the waits whose message is the kubelet's own, about an image or about a
// thing the pod names.
var ownWords = []string{
	"ErrImagePull", "ImagePullBackOff", "ErrImageNeverPull", "InvalidImageName", "ImageInspectError", "RegistryUnavailable",
	"SignatureValidationFailed", "CreateContainerConfigError", podCrashLoop,
}

// waitWords is the message of a container that waits for reason. A hook's is dropped whole: it opens
// with the hook's command and ends with what that printed.
func waitWords(reason, msg string) string {
	switch {
	case msg == "":
		return ""
	case slices.Contains(ownWords, reason):
		return withoutQuery(msg)
	case reason == "RunContainerError", reason == "CreateContainerError":
		return notStarted(msg)
	}
	return ""
}

package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The HTTPRoutes of kube.ingress.list, which are to the Gateway API what an Ingress is
// without it. A cluster may hold both, and one that moved from the first to the second
// answered with an empty list while every host it serves was in the other.
//
// The Gateways themselves are not read. A route is most often in a namespace of its team's
// and its Gateway in one of the operator's, so all of them in one call is a read of every
// namespace: a Role in the route's own is refused it, and to a profile fenced to a few it
// would answer with what stands outside them. So a route says which Gateway it asks for, by
// its own word, and nothing of the address or the certificate that are the Gateway's to say.

const httpRouteResource = "httproutes.gateway.networking.k8s.io"

type httpRouteItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		ParentRefs []objectRef `json:"parentRefs"`
		Hostnames  []string    `json:"hostnames"`
		Rules      []httpRule  `json:"rules"`
	} `json:"spec"`
	Status struct {
		Parents []struct {
			ParentRef  objectRef      `json:"parentRef"`
			Conditions []podCondition `json:"conditions"`
		} `json:"parents"`
	} `json:"status"`
}

// objectRef is how a route names what it is of or leads to: a kind it leaves out is the
// usual one there, and a namespace its own.
type objectRef struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// from is the object as a route of namespace names it, usual being the kind that goes
// without saying.
func (r objectRef) from(namespace, usual string) string {
	name := r.Name
	if r.Namespace != "" && r.Namespace != namespace {
		name = r.Namespace + "/" + name
	}
	if r.Kind != "" && r.Kind != usual {
		name = r.Kind + "/" + name
	}
	return plugin.ListedName(name)
}

type httpRule struct {
	Matches []httpMatch `json:"matches"`
	Filters []struct {
		Redirect *httpRedirect `json:"requestRedirect"`
	} `json:"filters"`
	BackendRefs []struct {
		objectRef
		Port   int  `json:"port"`
		Weight *int `json:"weight"`
	} `json:"backendRefs"`
}

// httpMatch is what a request has to be. The value a header or a parameter is held to is not
// decoded: it is as often what lets a caller through as it is a name.
type httpMatch struct {
	Path struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	} `json:"path"`
	Method  string `json:"method"`
	Headers []struct {
		Name string `json:"name"`
	} `json:"headers"`
	QueryParams []struct {
		Name string `json:"name"`
	} `json:"queryParams"`
}

// String has the type of the path as an Ingress has it, whose Prefix is this API's PathPrefix.
func (m httpMatch) String() string {
	words := []string{cmp.Or(m.Path.Value, "/") + " " + strings.TrimPrefix(cmp.Or(m.Path.Type, "PathPrefix"), "Path")}
	if m.Method != "" {
		words = append(words, m.Method)
	}
	for _, h := range m.Headers {
		words = append(words, "header "+h.Name)
	}
	for _, q := range m.QueryParams {
		words = append(words, "query "+q.Name)
	}
	return oneLine(strings.Join(words, ", "))
}

type httpRedirect struct {
	Scheme   string `json:"scheme"`
	Hostname string `json:"hostname"`
	Port     int    `json:"port"`
	Path     struct {
		Full   string `json:"replaceFullPath"`
		Prefix string `json:"replacePrefixMatch"`
	} `json:"path"`
}

// of is where a request for host is sent, which is host again where the redirect names none. A
// query is cut off the path itself, since what goes before it is an address for withoutQuery only
// where the redirect names a scheme.
func (r httpRedirect) of(host string) string {
	to := cmp.Or(r.Hostname, host)
	if r.Scheme != "" {
		to = r.Scheme + "://" + to
	}
	if r.Port != 0 {
		to += ":" + strconv.Itoa(r.Port)
	}
	path := cmp.Or(r.Path.Full, r.Path.Prefix)
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	return oneLine("redirect to " + to + path)
}

// backend is where the rule of a route of namespace leads a request for host.
func (r httpRule) backend(namespace, host string) string {
	words := make([]string, len(r.BackendRefs))
	for i, b := range r.BackendRefs {
		words[i] = b.from(namespace, "Service")
		if b.Port != 0 {
			words[i] += ":" + strconv.Itoa(b.Port)
		}
		if len(r.BackendRefs) > 1 {
			// One that is left out is 1, by the API's word.
			weight := 1
			if b.Weight != nil {
				weight = *b.Weight
			}
			words[i] += " (weight " + strconv.Itoa(weight) + ")"
		}
	}
	if len(words) == 0 {
		for _, f := range r.Filters {
			if f.Redirect != nil {
				return f.Redirect.of(host)
			}
		}
	}
	return strings.Join(words, ", ")
}

// services is the Services among the backends of the rule of a route of namespace.
func (r httpRule) services(namespace string) []string {
	var out []string
	for _, b := range r.BackendRefs {
		if cmp.Or(b.Kind, "Service") == "Service" {
			out = append(out, cmp.Or(b.Namespace, namespace)+"/"+b.Name)
		}
	}
	return out
}

func (r httpRouteItem) routes() []route {
	hosts := r.Spec.Hostnames
	if len(hosts) == 0 {
		hosts = []string{"*"}
	}
	var out []route
	for _, host := range hosts {
		if len(r.Spec.Rules) == 0 {
			out = append(out, route{host: host})
		}
		for _, rule := range r.Spec.Rules {
			matches := rule.Matches
			if len(matches) == 0 {
				matches = []httpMatch{{}}
			}
			for _, m := range matches {
				out = append(out, route{host: host, path: m.String(), backend: rule.backend(r.Metadata.Namespace, host),
					services: rule.services(r.Metadata.Namespace)})
			}
		}
	}
	return out
}

// gateways is what the route asks to be served by, once each: it names a Gateway again for
// each of its listeners.
func (r httpRouteItem) gateways() []string {
	var out []string
	for _, p := range r.Spec.ParentRefs {
		if name := p.from(r.Metadata.Namespace, "Gateway"); !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// What the Gateways of a route made of it, the worst last. The words are the API's, which
// calls the conditions Accepted and ResolvedRefs.
var routeStates = []view.Cell{
	view.Status("accepted", view.GradeOK),
	view.Status("waiting", view.GradeWarn),
	view.Status("unresolved", view.GradeFail),
	view.Status("not accepted", view.GradeFail),
}

const (
	routeWaits = iota + 1
	routeUnresolved
	routeRefused
)

// standing is the worst that a Gateway of the route says of it, and what each of them says.
//
// One that wrote no answer is not one that has nothing to say: a route that names a Gateway
// that is not there, or whose controller does not run, is written by nobody, and reads in
// every other way like one that serves. A condition of another type is a controller's own, and
// whether True or False is the good half of it is for that controller to know.
func (r httpRouteItem) standing() (status view.Cell, detail string) {
	at, said := 0, []string{}
	say := func(state int, words string) {
		at = max(at, state)
		if !slices.Contains(said, words) {
			said = append(said, words)
		}
	}
	gateways := r.gateways()
	if len(gateways) == 0 {
		say(routeWaits, "it names no Gateway")
	}
	for _, gateway := range gateways {
		whose, answered := "", false
		if len(gateways) > 1 {
			whose = gateway + ": "
		}
		for _, p := range r.Status.Parents {
			if p.ParentRef.from(r.Metadata.Namespace, "Gateway") != gateway {
				continue
			}
			for _, c := range p.Conditions {
				state := routeUnresolved
				switch c.Type {
				case "Accepted":
					state, answered = routeRefused, true
				case "ResolvedRefs":
				default:
					continue
				}
				if c.Status == "Unknown" {
					state = routeWaits
				}
				if c.Status != "True" {
					say(state, whose+conditionWords(c))
				}
			}
		}
		if !answered {
			say(routeWaits, gateway+" has not answered for it")
		}
	}
	return routeStates[at], strings.Join(said, "; ")
}

func (r httpRouteItem) entry() entry {
	status, detail := r.standing()
	return entry{kind: "httproute", meta: r.Metadata, class: strings.Join(r.gateways(), ", "), status: status, detail: detail, routes: r.routes()}
}

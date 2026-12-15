// Package api is the URL layout every InfraPI service exposes its resources
// under, shared by pkg/server, which mounts it, pkg/client, which calls it,
// and pkg/auth, which authorizes it. A resource lives in a namespace, or in
// none, cluster-scoped:
//
//	/apis/{group}/{version}/namespaces/{namespace}/{resource}[/{id}[/{action}[/{id}...]]]
//	/apis/{group}/{version}/{resource}[/{id}[/{action}[/{id}...]]]
//
// for instance /apis/compute.infrapi.io/v1/namespaces/core/vm/123/reboot, or
// /apis/compute.infrapi.io/v1/flavors/large. A group is named in full, like
// a Kubernetes API group: compute.infrapi.io. Only Kayra has a domain of
// its own, for its built-in groups (system, catalog, authorization), which
// clients discover. After the namespace, or the version for a
// cluster-scoped resource, segments alternate a resource or action name and
// an instance id. The package has no dependency, so a client does not pull
// in the server's.
//
// A resource, as Group.Path takes it and Parse returns it, is its segments
// escaped (url.PathEscape) and joined by "/": an id holding a "/", such as a
// composite eu-west/web-1, is one segment, vms/eu-west%2Fweb-1. Resource
// builds one, Segments takes it apart.
package api

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Prefix starts every API path.
const Prefix = "/apis"

// namespacesSegment sits between the version and the namespace.
const namespacesSegment = "namespaces"

var (
	// label is a DNS label, RFC 1123, lower case: each part of a group's
	// name, a namespace.
	label = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	// version is v1, v2, ... with an optional alpha or beta level, v1beta2.
	version = regexp.MustCompile(`^v[1-9][0-9]*((alpha|beta)[1-9][0-9]*)?$`)
)

// Group is an API: what a service exposes, named in full and served at
// Version.
type Group struct {
	// Name of the group, a lower case DNS name of two labels or more, the
	// name the API is registered under in Kayra: compute.infrapi.io.
	Name string
	// Version served: v1, v2beta1.
	Version string
}

// Validate reports the first field that does not fit the layout.
func (g Group) Validate() error {
	if err := ValidateGroupName(g.Name); err != nil {
		return err
	}
	return ValidateVersion(g.Version)
}

// Root is the path of the group: /apis/compute.infrapi.io/v1.
func (g Group) Root() string {
	return Prefix + "/" + g.Name + "/" + g.Version
}

// NamespacePath is the path namespace's resources sit under:
// /apis/compute.infrapi.io/v1/namespaces/core. namespace is used as
// given, so that a router pattern such as ":namespace" goes through.
func (g Group) NamespacePath(namespace string) string {
	return g.Root() + "/" + namespacesSegment + "/" + namespace
}

// Path is the path of resource in namespace: Path("core", "vm/123") is
// /apis/compute.infrapi.io/v1/namespaces/core/vm/123. A cluster-scoped
// resource is in no namespace: Path("", "flavors/large") is
// /apis/compute.infrapi.io/v1/flavors/large. resource is escaped segments
// (see Resource): each is unescaped then escaped again, so that "vm/a b" is
// .../vm/a%20b, and an id holding "/" is given escaped,
// Resource("vms", "eu-west/web-1").
func (g Group) Path(namespace, resource string) (string, error) {
	if err := g.Validate(); err != nil {
		return "", err
	}
	if namespace != "" {
		if err := ValidateNamespace(namespace); err != nil {
			return "", err
		}
	}
	segments, err := Segments(resource)
	if err != nil {
		return "", err
	}
	if namespace == "" {
		return g.Root() + "/" + Resource(segments...), nil
	}
	return g.NamespacePath(namespace) + "/" + Resource(segments...), nil
}

// Path is an API path taken apart.
type Path struct {
	// API is the group's name: compute.infrapi.io.
	API string
	// Version of the group: v1.
	Version string
	// Namespace the resource lives in: "" for a cluster-scoped one.
	Namespace string
	// Resource is everything after the namespace, or the version for a
	// cluster-scoped resource, without leading or trailing slash, its
	// segments escaped: vm, vm/123, vm/123/reboot, vms/eu-west%2Fweb-1.
	// Segments takes it apart.
	Resource string
}

// Parse takes apart an escaped request path, net/http's URL.EscapedPath(),
// laid out as the package describes: never the unescaped URL.Path, where a
// %2F within an id would be a separator. A path is namespaced when
// "namespaces" follows the version, then a namespace and a resource;
// otherwise it is cluster-scoped, its resource everything after the
// version: /apis/system.infrapi.io/v1/namespaces/core is the cluster-scoped
// namespaces/core.
func Parse(p string) (Path, error) {
	rest, ok := strings.CutPrefix(p, Prefix+"/")
	if !ok {
		return Path{}, fmt.Errorf("api: path %q does not start with %s/", p, Prefix)
	}
	parts := strings.SplitN(rest, "/", 3)
	if len(parts) < 3 {
		return Path{}, fmt.Errorf("api: path %q is not %s/{api}/{version}/[namespaces/{namespace}/]{resource}", p, Prefix)
	}
	group, ver := parts[0], parts[1]
	if err := (Group{Name: group, Version: ver}).Validate(); err != nil {
		return Path{}, err
	}
	ns, resource := "", parts[2]
	if inNs := strings.SplitN(strings.Trim(parts[2], "/"), "/", 3); len(inNs) == 3 && inNs[0] == namespacesSegment {
		ns, resource = inNs[1], inNs[2]
		if err := ValidateNamespace(ns); err != nil {
			return Path{}, err
		}
	}
	segments, err := Segments(resource)
	if err != nil {
		return Path{}, err
	}
	return Path{API: group, Version: ver, Namespace: ns, Resource: Resource(segments...)}, nil
}

// ValidateVersion reports whether version is like v1 or v2beta1.
func ValidateVersion(v string) error {
	if !version.MatchString(v) {
		return fmt.Errorf("api: version %q is not like v1 or v2beta1", v)
	}
	return nil
}

// ValidateNamespace reports whether namespace is a lower case DNS label, the
// form every namespace takes.
func ValidateNamespace(namespace string) error {
	if !label.MatchString(namespace) {
		return fmt.Errorf("api: namespace %q is not a lower case DNS label", namespace)
	}
	return nil
}

// Segments takes resource apart: escaped segments joined by "/", a leading
// or trailing one ignored. It returns each segment unescaped, and refuses
// one that does not unescape, or is empty, "." or "..", escaped or not.
func Segments(resource string) ([]string, error) {
	trimmed := strings.Trim(resource, "/")
	if trimmed == "" {
		return nil, fmt.Errorf("api: empty resource")
	}
	escaped := strings.Split(trimmed, "/")
	segments := make([]string, len(escaped))
	for i, e := range escaped {
		s, err := url.PathUnescape(e)
		if err != nil {
			return nil, fmt.Errorf("api: resource %q: %w", resource, err)
		}
		if s == "" || s == "." || s == ".." {
			return nil, fmt.Errorf("api: resource %q has an empty, . or .. segment", resource)
		}
		segments[i] = s
	}
	return segments, nil
}

// Resource is segments, each escaped, joined by "/": Resource("rules",
// "eu-west/web-1") is vms/eu-west%2Fweb-1, what Group.Path and pkg/client
// take.
func Resource(segments ...string) string {
	escaped := make([]string, len(segments))
	for i, s := range segments {
		escaped[i] = url.PathEscape(s)
	}
	return strings.Join(escaped, "/")
}

// ValidateGroupName reports whether name is a group's full name: a lower
// case DNS name of two labels or more, compute.infrapi.io.
func ValidateGroupName(name string) error {
	labels := strings.Split(name, ".")
	if len(labels) < 2 {
		return fmt.Errorf("api: group %q is not a full name, like compute.infrapi.io", name)
	}
	for _, l := range labels {
		if !label.MatchString(l) {
			return fmt.Errorf("api: group %q is not a lower case DNS name, like compute.infrapi.io", name)
		}
	}
	return nil
}

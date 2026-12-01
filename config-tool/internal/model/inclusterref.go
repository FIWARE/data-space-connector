package model

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"text/template"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// inClusterReferenceKeys are the keys an inClusterReference message may use.
var inClusterReferenceKeys = []string{MessagePath, MessageHost}

// urlScheme separates a URL's scheme from its authority; a value without it is a bare hostname.
const urlScheme = "://"

// RuleInClusterReference finds each final-values location that names one of Hosts as a hostname: the in-cluster
// addresses of a component a chosen mode no longer deploys, in keys the tool does not own (ADR 0030).
type RuleInClusterReference struct {
	// Hosts are templates over answers and the reserved refs; one whose refs do not resolve is dropped.
	Hosts []string `yaml:"hosts"`
	// Except are templates of the same kind resolving to URLs or hostnames; a host equal in hostname to one of them,
	// case-insensitively, is dropped, so an external component at the derived in-cluster host is not reported.
	Except []string `yaml:"except"`
	// Skip are chart paths whose subtrees are not searched, such as the disabled subchart's own key.
	Skip []string `yaml:"skip"`
}

// Resolve renders the rule's hosts over the resolved answers, keyed by foundation id, and the reserved refs with a
// value in reserved. Hosts whose refs do not resolve and hosts an except entry names are left out.
func (k RuleInClusterReference) Resolve(id string, answers map[string]any, reserved map[string]string) ([]string, error) {
	hosts, err := renderResolved(id, k.Hosts, answers, reserved)
	if err != nil {
		return nil, err
	}
	except, err := renderResolved(id, k.Except, answers, reserved)
	if err != nil {
		return nil, err
	}
	for i, e := range except {
		except[i] = hostnameOf(e)
	}
	return slices.DeleteFunc(hosts, func(h string) bool {
		return h == "" || slices.ContainsFunc(except, func(e string) bool { return strings.EqualFold(h, e) })
	}), nil
}

// renderResolved renders each template of srcs whose refs all resolve, in order.
func renderResolved(id string, srcs []string, answers map[string]any, reserved map[string]string) ([]string, error) {
	var out []string
	for _, src := range srcs {
		t, refs, err := parseTemplate(id, src)
		if err != nil {
			return nil, err
		}
		s, ok, err := executeResolved(t, refs, answers, reserved)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, s)
		}
	}
	return out, nil
}

// executeResolved runs t over the refs it reads; false when one of them has no value.
func executeResolved(t *template.Template, refs []string, answers map[string]any, reserved map[string]string) (string, bool, error) {
	ns := map[string]any{}
	for _, ref := range refs {
		if v, ok := reserved[ref]; ok && slices.Contains(reservedRefs, ref) {
			SetNested(ns, ref, v)
			continue
		}
		v, ok := answers[ref]
		if !ok {
			return "", false, nil
		}
		SetNested(ns, ref, v)
	}
	s, err := Execute(t, ns)
	return s, err == nil, err
}

// hostnameOf is the hostname of a URL, or s itself when it is not one.
func hostnameOf(s string) string {
	if !strings.Contains(s, urlScheme) {
		return s
	}
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	return u.Hostname()
}

// checkInClusterReference refuses an empty hosts list, a template that does not parse or reads an id that is
// neither a foundation nor a reserved ref, a skip path outside the chart, and a message using other keys.
func checkInClusterReference(r CheckRule, c ruleContext) error {
	k := r.InClusterReference
	if len(k.Hosts) == 0 {
		return errors.New("inClusterReference: hosts is empty")
	}
	for _, list := range []struct {
		name string
		srcs []string
	}{{"hosts", k.Hosts}, {"except", k.Except}} {
		for i, src := range list.srcs {
			if err := checkReferenceTemplate(r.ID, src, c.fs); err != nil {
				return fmt.Errorf("inClusterReference: %s[%d]: %w", list.name, i, err)
			}
		}
	}
	for i, s := range k.Skip {
		if err := checkChartPath(s, c.topLevelKeys); err != nil {
			return fmt.Errorf("inClusterReference: skip[%d]: %w", i, err)
		}
	}
	return checkMessage(r, inClusterReferenceKeys)
}

// checkReferenceTemplate refuses an empty template, one that does not parse and one that reads an unknown id.
func checkReferenceTemplate(id, src string, fs []CompiledFoundation) error {
	if src == "" {
		return errors.New("is empty")
	}
	_, refs, err := parseTemplate(id, src)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		known := slices.Contains(reservedRefs, ref) || slices.ContainsFunc(fs, func(f CompiledFoundation) bool { return f.ID == ref })
		if !known {
			return fmt.Errorf("{{ .%s }} is neither a foundation nor a reserved ref", ref)
		}
	}
	return nil
}

// checkChartPath refuses a path that does not parse, is empty or starts outside the chart's top-level keys.
func checkChartPath(s string, topLevelKeys []string) error {
	p, err := roundtrip.ParsePath(s)
	if err != nil {
		return err
	}
	if len(p) == 0 {
		return errors.New("is missing")
	}
	if k, ok := p[0].Key(); !ok || !slices.Contains(topLevelKeys, k) {
		return fmt.Errorf("%q does not start with one of the chart's top-level keys", s)
	}
	return nil
}

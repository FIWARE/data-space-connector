package check

import (
	"fmt"
	"slices"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

const (
	// listSeparator joins the reasons and releases of a message.
	listSeparator = "; "
	// releaseIn formats one release of a message as "name in namespace".
	releaseIn = "%s in %s"
	// noReleaseNamed fills {{ .releases }} when neither the releases probe nor a controller names a release.
	noReleaseNamed = "no release named"
)

// reasonText is how a clusterWideOwner message names each reason; ReasonForeignController is worded by reasonPhrase.
var reasonText = map[ownership.Reason]string{
	ownership.ReasonOtherRelease: "another connector or Trust Anchor release runs in this cluster",
	ownership.ReasonDeclared:     "Stage 1 says another connector or Trust Anchor runs in this cluster",
}

const (
	// reasonAnnotated names ReasonForeignController when a controller carries another release's annotations.
	reasonAnnotated = "its controller belongs to another Helm release"
	// reasonUnannotated names it when no controller carries Helm release annotations, so its owner is unknown.
	reasonUnannotated = "a controller without Helm release annotations runs in this cluster"
)

// reasonPhrase names reason x of ref from the evidence: a foreign controller is only said to belong to another
// release when its annotations show it.
func reasonPhrase(ref ownership.Refusal, x ownership.Reason) string {
	if x != ownership.ReasonForeignController {
		return reasonText[x]
	}
	if slices.ContainsFunc(ref.Controllers, cluster.Finding.HasReleaseAnnotations) {
		return reasonAnnotated
	}
	return reasonUnannotated
}

// collisionText is how a releaseCollision message names each collision, with the fix only that kind offers.
var collisionText = map[ownership.Collision]string{
	ownership.CollisionOtherNamespace: "it has this release name in another namespace",
	ownership.CollisionNamespaceTaken: "it already lives in this namespace and would share its fixed-name objects",
	ownership.CollisionOtherChart:     "it has this namespace and release name but is of the other chart",
	ownership.CollisionSameRelease: "it has this namespace, release name and chart; confirm *Reconfigure the existing " +
		"release* on Stage 1 if this is the release you are reopening",
	ownership.CollisionUnmanaged: "it has this namespace, release name and chart but was applied without Helm (e.g. by " +
		"Argo CD); confirm *Reconfigure the existing release* on Stage 1 if this is the installation you are reopening, " +
		"since a plain `helm install` over its objects fails unless they are adopted first",
	ownership.CollisionUninstalled: "it was uninstalled with its history kept, and Helm refuses to reuse its name in " +
		"this namespace until you purge it with `helm uninstall %s -n %s`",
}

// collisionPhrase is collisionText for c, filled with its release where the text names it.
func collisionPhrase(c ownership.TargetCollision) string {
	if c.Kind == ownership.CollisionUninstalled {
		return fmt.Sprintf(collisionText[c.Kind], c.Release.Name, c.Release.Namespace)
	}
	return collisionText[c.Kind]
}

// clusterWideOwner returns one finding per refused cluster-wide dependency whose effective mode is bundled and whose
// refusal is verified for a clusterWideOwner rule, unverified for a clusterWideOwnerUnverified one.
func clusterWideOwner(b model.Bundle, r model.CheckRule, p profile.Profile, env ownership.Env, v render.Values) ([]Finding, error) {
	verified := r.ClusterWideOwner != nil
	refusals := ownership.Refusals(b, p, env.Scan)
	var out []Finding
	for _, d := range b.Infrastructure {
		ref, ok := refusals[d.ID]
		if !ok || ref.Verified != verified {
			continue
		}
		if mode, _ := ownership.EffectiveMode(d, p, nil, v); mode != model.ModeBundled {
			continue
		}
		reasons := make([]string, len(ref.Reasons))
		for i, x := range ref.Reasons {
			reasons[i] = reasonPhrase(ref, x)
		}
		cluster, _ := d.Mode(model.ModeCluster)
		msg, err := r.RenderMessage(map[string]string{
			model.MessageDependency:   d.Title,
			model.MessageReasons:      strings.Join(reasons, listSeparator),
			model.MessageReleases:     strings.Join(refusalReleases(ref), listSeparator),
			model.MessageDependencyID: d.ID,
			model.MessageClusterLabel: cluster.Label,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, finding(r, model.InfrastructureFieldPrefix+d.ID, "", msg))
	}
	return out, nil
}

// refusalReleases names the other releases of ref, else the releases its controllers' Helm annotations name, else
// noReleaseNamed, so the message never renders empty parentheses. ref.Controllers already excludes the target's own.
func refusalReleases(ref ownership.Refusal) []string {
	var out []string
	for _, x := range ref.Releases {
		out = append(out, fmt.Sprintf(releaseIn, x.Name, x.Namespace))
	}
	if len(out) > 0 {
		return out
	}
	for _, c := range ref.Controllers {
		if c.ReleaseName != "" {
			out = append(out, fmt.Sprintf(releaseIn, c.ReleaseName, c.ReleaseNamespace))
		}
	}
	if len(out) == 0 {
		return []string{noReleaseNamed}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// collisionField is the field a collision points at: the namespace when the namespace is what is taken, else the
// release name. The rule's field is a pattern over both, so it is never echoed.
func collisionField(kind ownership.Collision) string {
	if kind == ownership.CollisionNamespaceTaken {
		return model.FieldTargetNamespace
	}
	return model.FieldTargetReleaseName
}

// releaseCollision returns one finding per scanned release that collides with the target, except the same release or
// unmanaged installation while env confirms reconfiguring it.
func releaseCollision(b model.Bundle, r model.CheckRule, p profile.Profile, env ownership.Env, v render.Values) ([]Finding, error) {
	var out []Finding
	for _, c := range ownership.Collisions(env.Scan, p.Target, ownership.PostgresCluster(b.Chart, v)) {
		if c.Kind.Reconfigurable() && env.Reconfigure {
			continue
		}
		msg, err := r.RenderMessage(map[string]string{
			model.MessageRelease: c.Release.Name, model.MessageNamespace: c.Release.Namespace,
			model.MessageChart: c.Release.Chart, model.MessageCollision: collisionPhrase(c),
		})
		if err != nil {
			return nil, err
		}
		out = append(out, finding(r, collisionField(c.Kind), "", msg))
	}
	return out, nil
}

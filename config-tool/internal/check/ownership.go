package check

import (
	"fmt"
	"slices"
	"strings"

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

// reasonText is how a clusterWideOwner message names each reason.
var reasonText = map[ownership.Reason]string{
	ownership.ReasonOtherRelease:      "another connector or Trust Anchor release runs in this cluster",
	ownership.ReasonForeignController: "its controller runs outside this release",
	ownership.ReasonDeclared:          "Stage 1 says another connector or Trust Anchor runs in this cluster",
}

// collisionText is how a releaseCollision message names each collision.
var collisionText = map[ownership.Collision]string{
	ownership.CollisionOtherNamespace: "it has this release name in another namespace",
	ownership.CollisionNamespaceTaken: "it already lives in this namespace and would share its fixed-name objects",
	ownership.CollisionOtherChart:     "it has this namespace and release name but is of the other chart",
	ownership.CollisionSameRelease:    "it has this namespace, release name and chart",
	ownership.CollisionUninstalled:    "it was uninstalled with its history kept, and Helm refuses to reuse its name in this namespace",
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
		if mode, _ := ownership.EffectiveMode(d, p, v); mode != model.ModeBundled {
			continue
		}
		reasons := make([]string, len(ref.Reasons))
		for i, x := range ref.Reasons {
			reasons[i] = reasonText[x]
		}
		msg, err := r.RenderMessage(map[string]string{
			model.MessageDependency: d.Title,
			model.MessageReasons:    strings.Join(reasons, listSeparator),
			model.MessageReleases:   strings.Join(refusalReleases(ref), listSeparator),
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
// rule's own field.
func collisionField(r model.CheckRule, kind ownership.Collision) string {
	if kind == ownership.CollisionNamespaceTaken {
		return model.FieldTargetNamespace
	}
	return r.Field
}

// releaseCollision returns one finding per scanned release that collides with the target, except the same release
// while env confirms reconfiguring it.
func releaseCollision(b model.Bundle, r model.CheckRule, p profile.Profile, env ownership.Env, v render.Values) ([]Finding, error) {
	var out []Finding
	for _, c := range ownership.Collisions(env.Scan, p.Target, ownership.PostgresCluster(b.Chart, v)) {
		if c.Kind == ownership.CollisionSameRelease && env.Reconfigure {
			continue
		}
		msg, err := r.RenderMessage(map[string]string{
			model.MessageRelease: c.Release.Name, model.MessageNamespace: c.Release.Namespace,
			model.MessageChart: c.Release.Chart, model.MessageCollision: collisionText[c.Kind],
		})
		if err != nil {
			return nil, err
		}
		out = append(out, finding(r, collisionField(r, c.Kind), "", msg))
	}
	return out, nil
}

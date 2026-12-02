package check

import (
	"fmt"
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
		releases := make([]string, len(ref.Releases))
		for i, x := range ref.Releases {
			releases[i] = fmt.Sprintf(releaseIn, x.Name, x.Namespace)
		}
		msg, err := r.RenderMessage(map[string]string{
			model.MessageDependency: d.Title,
			model.MessageReasons:    strings.Join(reasons, listSeparator),
			model.MessageReleases:   strings.Join(releases, listSeparator),
		})
		if err != nil {
			return nil, err
		}
		out = append(out, finding(r, model.InfrastructureFieldPrefix+d.ID, "", msg))
	}
	return out, nil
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
		out = append(out, finding(r, r.Field, "", msg))
	}
	return out, nil
}

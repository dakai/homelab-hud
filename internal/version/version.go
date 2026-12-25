// Package version holds build identity. Override Version at build time with
// -ldflags "-X homelab-hud/internal/version.Version=x.y.z".
package version

var (
	Version = "0.2.0-m2"
	Commit  = "dev"
)

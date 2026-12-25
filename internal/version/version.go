// Package version holds build identity. Override Version at build time with
// -ldflags "-X homelab-hud/internal/version.Version=x.y.z".
package version

var (
	Version = "0.1.0-m1"
	Commit  = "dev"
)

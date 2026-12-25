// Package version holds build identity. Override Version at build time with
// -ldflags "-X homelab-hud/internal/version.Version=x.y.z".
package version

var (
	Version = "0.5.0-m5"
	Commit  = "dev"
)

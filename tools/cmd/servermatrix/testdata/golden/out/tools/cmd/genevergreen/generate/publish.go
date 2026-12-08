package generate

// distros - if updating this list verify build/ci/repo_config.yaml matches.
var distros = map[string]Platform{
	"amazon2023": {
		extension:     rpm,
		architectures: []string{x86_64, aarch64},
	},
	"debian12": {
		extension:     deb,
		architectures: []string{x86_64, arm64},
	},
	"debian13": {
		extension:     deb,
		architectures: []string{x86_64, arm64},
	},
	"debian99": {
		extension:     deb,
		architectures: []string{x86_64, arm64},
	},
}

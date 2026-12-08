package generate

var (
	oses = []string{
		"debian12",
		"debian13",
		"ubuntu26.04",
	}
	repos      = []string{"org", "enterprise"}
	postPkgImg = map[string]string{
		"ubuntu26.04": "ubuntu26.04-deb",
		"debian12":    "debian12-deb",
		"debian13":    "debian13-deb",
	}
	newOs = map[string]string{
		"ubuntu26.04":     "ubuntu2604",
		"debian12":        "debian12",
		"debian13":        "debian13",
		"amazonlinux2023": "amazon2023",
	}
)

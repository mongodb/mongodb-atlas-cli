package main

func platforms(version string) []*Platform {
	return []*Platform{
		newPlatform(version, "x86_64", "linux", "Debian 12, 13, 99 / Ubuntu 22.04, 24.04, 26.04 (x86_64)", []string{"deb"}),
		newPlatform(version, "arm64", "linux", "Debian 12, 13, 99 / Ubuntu 22.04, 24.04, 26.04 (arm64)", []string{"deb"}),
		newPlatform(version, "x86_64", "linux", "Red Hat + CentOS 8, 9, 10 / SUSE 15, 16 / Amazon Linux 2023 (x86_64)", []string{"rpm"}),
		newPlatform(version, "arm64", "linux", "Red Hat + CentOS 8, 9, 10 / SUSE 15, 16 / Amazon Linux 2023 (arm64)", []string{"rpm"}),
	}
}

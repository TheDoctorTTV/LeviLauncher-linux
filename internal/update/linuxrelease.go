package update

import (
	"strings"

	semver "github.com/Masterminds/semver/v3"
)

// The Linux build is released from the Linux fork, not upstream. Its tags
// end in linuxTagSuffix (v1.2.0-linux) and each release carries an AppImage.
const (
	linuxReleasesAPI = "https://api.github.com/repos/TheDoctorTTV/LeviLauncher-linux/releases"
	linuxTagSuffix   = "-linux"
)

// releasesAPIFor returns the GitHub releases API URL that serves goos.
func releasesAPIFor(goos string) string {
	if goos == "linux" {
		return linuxReleasesAPI
	}
	return "https://api.github.com/repos/LiteLDev/LeviLauncher/releases"
}

// parseLinuxVersion parses "v1.2.0-linux" or "1.2.0-beta.1-linux" as the
// version without the suffix. Tags without the suffix are not Linux releases.
func parseLinuxVersion(tag string) (*semver.Version, bool) {
	tag = strings.TrimPrefix(strings.TrimSpace(tag), "v")
	if !strings.HasSuffix(tag, linuxTagSuffix) {
		return nil, false
	}
	v, err := semver.NewVersion(strings.TrimSuffix(tag, linuxTagSuffix))
	if err != nil {
		return nil, false
	}
	return v, true
}

// appImageArch is the architecture name AppImage file names use.
func appImageArch(goarch string) string {
	switch goarch {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "aarch64"
	}
	return goarch
}

// selectAppImageAsset finds the release's AppImage for arch (not its .zsync).
func selectAppImageAsset(release githubRelease, goarch string) (githubReleaseAsset, bool) {
	want := strings.ToLower(appImageArch(goarch))
	for _, a := range release.Assets {
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if strings.HasSuffix(low, ".appimage") && strings.Contains(low, want) && strings.TrimSpace(a.BrowserDownloadURL) != "" {
			return a, true
		}
	}
	return githubReleaseAsset{}, false
}

// selectLinuxRelease picks the newest Linux release newer than version that
// has an AppImage for goarch. Pre-releases count only when acceptBeta is set.
func selectLinuxRelease(releases []githubRelease, version string, acceptBeta bool, goarch string) (githubRelease, bool) {
	cur, curOK := parseLinuxVersion(version)
	if !curOK {
		// A build without the suffix (a local "dev" build, say): compare the
		// plain version so it still finds releases.
		v, err := semver.NewVersion(strings.TrimPrefix(strings.TrimSpace(version), "v"))
		if err != nil {
			return githubRelease{}, false
		}
		cur = v
	}
	var best githubRelease
	var bestVer *semver.Version
	for _, release := range releases {
		v, ok := parseLinuxVersion(release.TagName)
		if !ok {
			continue
		}
		if (release.Prerelease || v.Prerelease() != "") && !acceptBeta {
			continue
		}
		if !v.GreaterThan(cur) {
			continue
		}
		if _, ok := selectAppImageAsset(release, goarch); !ok {
			continue
		}
		if bestVer == nil || v.GreaterThan(bestVer) {
			best, bestVer = release, v
		}
	}
	return best, bestVer != nil
}

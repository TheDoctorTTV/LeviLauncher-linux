package update

import "testing"

func TestSelectLinuxRelease(t *testing.T) {
	appImage := func(name string) []githubReleaseAsset {
		return []githubReleaseAsset{
			{Name: name, BrowserDownloadURL: "https://example.com/" + name},
			{Name: name + ".zsync", BrowserDownloadURL: "https://example.com/" + name + ".zsync"},
		}
	}
	releases := []githubRelease{
		{TagName: "v1.4.0"},
		{TagName: "v1.3.1-beta.1-linux", Prerelease: true, Assets: appImage("LeviLauncher-1.3.1-beta.1-linux-x86_64.AppImage")},
		{TagName: "v1.3.0-linux", Assets: []githubReleaseAsset{{Name: "notes.txt", BrowserDownloadURL: "https://example.com/n"}}},
		{TagName: "v1.2.1-linux", Assets: appImage("LeviLauncher-1.2.1-linux-x86_64.AppImage")},
		{TagName: "v1.2.0-linux", Assets: appImage("LeviLauncher-1.2.0-linux-x86_64.AppImage")},
		{TagName: "v0.1.0-linux", Prerelease: true, Assets: appImage("LeviLauncher-3-x86_64.AppImage")},
	}
	for _, tc := range []struct {
		current string
		beta    bool
		arch    string
		want    string
	}{
		// Skips the beta, the release without an AppImage and upstream tags.
		{"1.2.0-linux", false, "amd64", "v1.2.1-linux"},
		{"1.2.0-linux", true, "amd64", "v1.3.1-beta.1-linux"},
		{"v0.1.0-linux", false, "amd64", "v1.2.1-linux"},
		// Already the newest; no aarch64 AppImage; unparsable current version.
		{"1.2.1-linux", false, "amd64", ""},
		{"1.2.0-linux", false, "arm64", ""},
		{"not-a-version", false, "amd64", ""},
	} {
		got, ok := selectUpdateReleaseForPlatform(releases, tc.current, tc.beta, "linux", tc.arch)
		if tc.want == "" {
			if ok {
				t.Errorf("%s beta=%v %s: offered %s, want none", tc.current, tc.beta, tc.arch, got.TagName)
			}
			continue
		}
		if !ok || got.TagName != tc.want {
			t.Errorf("%s beta=%v %s: got %q, want %q", tc.current, tc.beta, tc.arch, got.TagName, tc.want)
		}
	}
}

func TestSelectAppImageAssetSkipsZsync(t *testing.T) {
	rel := githubRelease{Assets: []githubReleaseAsset{
		{Name: "LeviLauncher-1.2.0-linux-x86_64.AppImage.zsync", BrowserDownloadURL: "https://example.com/z"},
		{Name: "LeviLauncher-1.2.0-linux-x86_64.AppImage", BrowserDownloadURL: "https://example.com/a"},
	}}
	a, ok := selectAppImageAsset(rel, "amd64")
	if !ok || a.BrowserDownloadURL != "https://example.com/a" {
		t.Fatalf("got %+v, %v", a, ok)
	}
}

package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAppSettingsAddsBackgroundLayoutToOldJSON(t *testing.T) {
	setTestAppData(t)
	exeDir := filepath.Join(t.TempDir(), "bin")
	settingsDir := PortableUserDataDir(exeDir)
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{
		"version": 1,
		"language": "en-US",
		"platformBgs": {
			"Steam": {"image": "platform-Steam-bg.webp"}
		}
	}`)
	if err := os.WriteFile(filepath.Join(settingsDir, settingsFileName), data, 0o644); err != nil {
		t.Fatal(err)
	}
	ResetPathSingletonsForTest(exeDir)
	settings, err := LoadAppSettings(exeDir)
	if err != nil {
		t.Fatal(err)
	}

	if settings.AppBgAlignment != defaultBgAlignment || settings.AppBgFit != defaultBgFit {
		t.Fatalf("app background layout = %q/%q, want %q/%q", settings.AppBgAlignment, settings.AppBgFit, defaultBgAlignment, defaultBgFit)
	}
	steam := settings.PlatformBgs["Steam"]
	if steam.Alignment != defaultBgAlignment || steam.Fit != defaultBgFit {
		t.Fatalf("Steam background layout = %q/%q, want %q/%q", steam.Alignment, steam.Fit, defaultBgAlignment, defaultBgFit)
	}
}

func TestNormalizeAppSettingsDefaultsSanitizesBackgroundLayout(t *testing.T) {
	settings := AppSettings{
		AppBgAlignment: "outside",
		AppBgFit:       "stretch-more",
		PlatformBgs: map[string]PlatformBgSettings{
			"Steam": {Alignment: " RIGHT ", Fit: " SCALE-DOWN "},
			"Epic":  {Alignment: " RIGHT ", Fit: " SCALE-DOWN "},
		},
	}

	normalizeAppSettingsDefaults(&settings, map[string]json.RawMessage{})

	if settings.AppBgAlignment != defaultBgAlignment || settings.AppBgFit != defaultBgFit {
		t.Fatalf("invalid app layout normalized to %q/%q, want %q/%q", settings.AppBgAlignment, settings.AppBgFit, defaultBgAlignment, defaultBgFit)
	}
	steam := settings.PlatformBgs["Steam"]
	if steam.Alignment != "right" || steam.Fit != "scale-down" {
		t.Fatalf("valid platform layout normalized to %q/%q, want right/scale-down", steam.Alignment, steam.Fit)
	}
	// Steam-only: backgrounds for removed platforms are dropped on load.
	if _, ok := settings.PlatformBgs["Epic"]; ok {
		t.Fatalf("Epic background kept, want dropped: %#v", settings.PlatformBgs)
	}
}

func TestBuildAppBgInfoAlwaysReturnsNormalizedBackgroundLayout(t *testing.T) {
	info := buildAppBgInfo("", nil, 0, "Top", "contain", BackgroundLuma{}, "")
	if info.Alignment != "top" || info.Fit != "contain" {
		t.Fatalf("background info layout = %q/%q, want top/contain", info.Alignment, info.Fit)
	}

	info = buildAppBgInfo("app-bg.webp", opacityPtr(0.5), 2, "diagonal", "crop", BackgroundLuma{}, "")
	if info.Alignment != defaultBgAlignment || info.Fit != defaultBgFit {
		t.Fatalf("invalid background info layout = %q/%q, want %q/%q", info.Alignment, info.Fit, defaultBgAlignment, defaultBgFit)
	}
}

func TestBuildAppBgInfoCarriesMeasuredLuma(t *testing.T) {
	luma := BackgroundLuma{Measured: true, Mean: 0.12, Low: 0.04, High: 0.31}
	info := buildAppBgInfo("app-bg.png", opacityPtr(0.5), 2, "top", "cover", luma, "")
	if info.Luma != luma {
		t.Fatalf("luma = %+v, want %+v", info.Luma, luma)
	}

	// No image means no background to measure, so the luma must not leak through
	// and tell the UI how bright a picture that is not showing is.
	if info := buildAppBgInfo("", nil, 0, "top", "cover", luma, ""); info.Luma.Measured {
		t.Fatalf("luma = %+v, want unmeasured when there is no image", info.Luma)
	}
}

func TestBgCacheTokenChangesWhenImageIsReplaced(t *testing.T) {
	dir := t.TempDir()
	name := "app-bg.jpg"
	path := filepath.Join(dir, name)

	if err := os.WriteFile(path, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := bgCacheToken(dir, name)
	if before == "" {
		t.Fatal("no token for an installed image")
	}
	if got := bgCacheToken(dir, name); got != before {
		t.Fatalf("token changed without the image changing: %q then %q", before, got)
	}

	// A replacement of the same type keeps the filename, so the token is the only
	// thing that can move the URL off the bytes the WebView already cached.
	if err := os.WriteFile(path, []byte("second image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if after := bgCacheToken(dir, name); after == before {
		t.Fatalf("token = %q for both the old and the replacement image", after)
	}
}

func TestBuildAppBgInfoAppendsCacheTokenToImageURL(t *testing.T) {
	info := buildAppBgInfo("app-bg.jpg", opacityPtr(0.5), 2, "top", "cover", BackgroundLuma{}, "123-45")
	if info.ImageURL != "/backgrounds/app-bg.jpg?_xssv=123-45" {
		t.Fatalf("image URL = %q", info.ImageURL)
	}

	info = buildAppBgInfo("app-bg.jpg", opacityPtr(0.5), 2, "top", "cover", BackgroundLuma{}, "")
	if info.ImageURL != "/backgrounds/app-bg.jpg" {
		t.Fatalf("image URL without a token = %q", info.ImageURL)
	}
}

func opacityPtr(v float64) *float64 { return &v }

// An explicit 0% on the opacity slider is a choice, not "unset": it must
// survive a restart instead of reading back as the 60% default.
func TestBackgroundOpacityZeroIsHonored(t *testing.T) {
	info := buildAppBgInfo("app-bg.jpg", opacityPtr(0), 2, "top", "cover", BackgroundLuma{}, "")
	if info.Opacity != 0 {
		t.Fatalf("explicit 0 opacity = %v, want 0", info.Opacity)
	}
	info = buildAppBgInfo("app-bg.jpg", nil, 2, "top", "cover", BackgroundLuma{}, "")
	if info.Opacity != defaultBgOpacity {
		t.Fatalf("unset opacity = %v, want default %v", info.Opacity, defaultBgOpacity)
	}

	// The stored form round-trips: 0 is written, unset is omitted.
	data, err := json.Marshal(AppSettings{AppBgOpacity: opacityPtr(0)})
	if err != nil {
		t.Fatal(err)
	}
	var decoded AppSettings
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.AppBgOpacity == nil || *decoded.AppBgOpacity != 0 {
		t.Fatalf("round-tripped AppBgOpacity = %v, want explicit 0 (json %s)", decoded.AppBgOpacity, data)
	}
	data, err = json.Marshal(PlatformBgSettings{Opacity: opacityPtr(0)})
	if err != nil {
		t.Fatal(err)
	}
	var decodedBg PlatformBgSettings
	if err := json.Unmarshal(data, &decodedBg); err != nil {
		t.Fatal(err)
	}
	if decodedBg.Opacity == nil || *decodedBg.Opacity != 0 {
		t.Fatalf("round-tripped platform Opacity = %v, want explicit 0 (json %s)", decodedBg.Opacity, data)
	}
}

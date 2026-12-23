package platform

import (
	"XinSteamSwitcher/internal/security"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultBgOpacity   float64 = 0.6
	defaultBgBlur      float64 = 6.0
	defaultBgAlignment         = "center"
	defaultBgFit               = "cover"
	bgSubDir                   = "backgrounds"
	bgMaxBytes         int64   = 50 << 20 // 50 MB
)

var bgAllowedExts = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".webp": true,
	".gif":  true,
}

var bgResolveSourcePath = resolveBackgroundSourcePath

func bgSanitizeExt(fsPath string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(fsPath))
	return ext, bgAllowedExts[ext]
}

func bgDir(wwwroot string) string {
	return filepath.Join(wwwroot, bgSubDir)
}

func bgAppPrefix() string { return "app-bg" }

func bgPlatformPrefix(platformKey string) string {
	return "platform-" + sanitizePlatformSettingsFilePrefix(platformKey) + "-bg"
}

func bgClearFiles(dir, prefix string) error {
	for ext := range bgAllowedExts {
		p := filepath.Join(dir, prefix+ext)
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func bgCopyFile(src, dst string) error {
	src = filepath.Clean(src)
	if strings.Contains(src, "\x00") {
		return errors.New("invalid path")
	}
	in, err := os.Open(src)
	if err != nil {
		resolved, ok := bgResolveSourcePath(src)
		if !ok || strings.EqualFold(filepath.Clean(resolved), src) {
			return err
		}
		in, err = os.Open(resolved)
		if err != nil {
			return err
		}
	}
	defer in.Close()

	st, err := in.Stat()
	if err != nil {
		return err
	}
	if st.Size() > bgMaxBytes {
		return fmt.Errorf("image too large (max %d MB)", bgMaxBytes>>20)
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func bgInstallFile(src, dir, prefix, ext string) (string, error) {
	incoming := filepath.Join(dir, prefix+".incoming")
	_ = os.Remove(incoming)
	if err := bgCopyFile(src, incoming); err != nil {
		return "", err
	}
	defer os.Remove(incoming)

	if err := bgClearFiles(dir, prefix); err != nil {
		return "", err
	}
	dstName := prefix + ext
	if err := os.Rename(incoming, filepath.Join(dir, dstName)); err != nil {
		return "", err
	}
	return dstName, nil
}

// bgInstallDir is where installed background images live, or "" when wwwroot cannot be
// resolved. That only costs the cache-busting token below, so it is not worth failing a
// background read over.
func bgInstallDir() string {
	wwwroot, err := WwwrootDir()
	if err != nil {
		return ""
	}
	return bgDir(wwwroot)
}

// bgCacheToken identifies the bytes currently installed under name. Installed files are
// named prefix+ext, so replacing an image with one of the same type reuses the filename —
// and, without a token, the URL, leaving the WebView free to keep serving the image it
// already cached. Size and mtime both change on install and neither changes while the
// image does not, so the URL stays cacheable until the image is actually replaced.
func bgCacheToken(dir, name string) string {
	if dir == "" || name == "" {
		return ""
	}
	st, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d-%d", st.ModTime().UnixNano(), st.Size())
}

func normalizeBackgroundAlignment(alignment string) string {
	value := strings.ToLower(strings.TrimSpace(alignment))
	switch value {
	case "left", "right", "top", "bottom":
		return value
	default:
		return defaultBgAlignment
	}
}

func normalizeBackgroundFit(fit string) string {
	value := strings.ToLower(strings.TrimSpace(fit))
	switch value {
	case "contain", "fill", "none", "scale-down":
		return value
	default:
		return defaultBgFit
	}
}

// bgOpacityOrDefault resolves a stored opacity: nil is unset and reads as
// the default, while an explicit 0 stays 0.
func bgOpacityOrDefault(opacity *float64) float64 {
	if opacity == nil {
		return defaultBgOpacity
	}
	return min(max(*opacity, 0), 1)
}

func buildAppBgInfo(img string, opacity *float64, blur float64, alignment, fit string, luma BackgroundLuma, cacheToken string) AppBackgroundInfo {
	alignment = normalizeBackgroundAlignment(alignment)
	fit = normalizeBackgroundFit(fit)
	if img == "" {
		return AppBackgroundInfo{Opacity: defaultBgOpacity, Blur: defaultBgBlur, Alignment: alignment, Fit: fit}
	}
	op := bgOpacityOrDefault(opacity)
	bl := blur
	if bl < 0 {
		bl = defaultBgBlur
	}
	url := "/" + bgSubDir + "/" + img
	if cacheToken != "" {
		url += "?_xssv=" + cacheToken
	}
	return AppBackgroundInfo{
		HasImage:  true,
		ImageURL:  url,
		Opacity:   op,
		Blur:      bl,
		Alignment: alignment,
		Fit:       fit,
		Luma:      luma,
	}
}

// measureInstalledBg samples the copy that was just installed under wwwroot. A
// failure is not fatal: the frontend falls back to sampling the image on a canvas,
// so a format we cannot decode costs adaptive text colour, not the background.
func measureInstalledBg(dir, name string) BackgroundLuma {
	luma, err := computeBackgroundLuma(filepath.Join(dir, name))
	if err != nil {
		return BackgroundLuma{}
	}
	return luma
}

func (p *PlatformService) GetAppBackground() (AppBackgroundInfo, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	exeDir, err := ResolveExeDir()
	if err != nil {
		return AppBackgroundInfo{}, err
	}
	s, err := loadSettings(exeDir)
	if err != nil {
		return AppBackgroundInfo{}, err
	}
	return buildAppBgInfo(s.AppBgImage, s.AppBgOpacity, s.AppBgBlur, s.AppBgAlignment, s.AppBgFit, s.AppBgLuma, bgCacheToken(bgInstallDir(), s.AppBgImage)), nil
}

func (p *PlatformService) SetAppBackground(imagePath string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	imagePath = strings.TrimSpace(imagePath)
	ext, ok := bgSanitizeExt(imagePath)
	if !ok {
		return fmt.Errorf("unsupported image type: %q", strings.ToLower(filepath.Ext(imagePath)))
	}

	wwwroot, err := WwwrootDir()
	if err != nil {
		return err
	}
	dir := bgDir(wwwroot)
	prefix := bgAppPrefix()

	dstName, err := bgInstallFile(imagePath, dir, prefix, ext)
	if err != nil {
		return err
	}

	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	// UpdateAppSettings, not load+save: p.mu does not exclude the
	// Steam-side writers, which hold only the settings lock, so a
	// snapshot taken here could drop their fields on save.
	return UpdateAppSettings(exeDir, func(s *AppSettings) error {
		s.AppBgImage = dstName
		s.AppBgLuma = measureInstalledBg(dir, dstName)
		if s.AppBgOpacity == nil {
			opacity := defaultBgOpacity
			s.AppBgOpacity = &opacity
		}
		if s.AppBgBlur < 0 {
			s.AppBgBlur = defaultBgBlur
		}
		return nil
	})
}

func (p *PlatformService) ClearAppBackground() error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	wwwroot, err := WwwrootDir()
	if err != nil {
		return err
	}
	_ = bgClearFiles(bgDir(wwwroot), bgAppPrefix())

	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	// UpdateAppSettings, not load+save: p.mu does not exclude the
	// Steam-side writers, which hold only the settings lock, so a
	// snapshot taken here could drop their fields on save.
	return UpdateAppSettings(exeDir, func(s *AppSettings) error {
		s.AppBgImage = ""
		s.AppBgOpacity = nil
		s.AppBgBlur = 0
		s.AppBgLuma = BackgroundLuma{}
		return nil
	})
}

func (p *PlatformService) SetAppBackgroundOpacity(opacity float64) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if opacity < 0 {
		opacity = 0
	} else if opacity > 1 {
		opacity = 1
	}
	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	// UpdateAppSettings, not load+save: p.mu does not exclude the
	// Steam-side writers, which hold only the settings lock, so a
	// snapshot taken here could drop their fields on save.
	return UpdateAppSettings(exeDir, func(s *AppSettings) error {
		s.AppBgOpacity = &opacity
		return nil
	})
}

func (p *PlatformService) SetAppBackgroundBlur(blur float64) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if blur < 0 {
		blur = 0
	} else if blur > 40 {
		blur = 40
	}
	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	// UpdateAppSettings, not load+save: p.mu does not exclude the
	// Steam-side writers, which hold only the settings lock, so a
	// snapshot taken here could drop their fields on save.
	return UpdateAppSettings(exeDir, func(s *AppSettings) error {
		s.AppBgBlur = blur
		return nil
	})
}

func (p *PlatformService) SetAppBackgroundAlignment(alignment string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	// UpdateAppSettings, not load+save: p.mu does not exclude the
	// Steam-side writers, which hold only the settings lock, so a
	// snapshot taken here could drop their fields on save.
	return UpdateAppSettings(exeDir, func(s *AppSettings) error {
		s.AppBgAlignment = normalizeBackgroundAlignment(alignment)
		return nil
	})
}

func (p *PlatformService) SetAppBackgroundFit(fit string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	// UpdateAppSettings, not load+save: p.mu does not exclude the
	// Steam-side writers, which hold only the settings lock, so a
	// snapshot taken here could drop their fields on save.
	return UpdateAppSettings(exeDir, func(s *AppSettings) error {
		s.AppBgFit = normalizeBackgroundFit(fit)
		return nil
	})
}

func (p *PlatformService) GetPlatformBackground(platformKey string) (AppBackgroundInfo, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	platformKey = strings.TrimSpace(platformKey)
	if platformKey == "" {
		return AppBackgroundInfo{Opacity: defaultBgOpacity, Blur: defaultBgBlur, Alignment: defaultBgAlignment, Fit: defaultBgFit}, nil
	}
	if err := RequireSteamPlatform(platformKey); err != nil {
		return AppBackgroundInfo{}, err
	}
	platformKey = SteamPlatformName
	exeDir, err := ResolveExeDir()
	if err != nil {
		return AppBackgroundInfo{}, err
	}
	s, err := loadSettings(exeDir)
	if err != nil {
		return AppBackgroundInfo{}, err
	}
	ps, ok := s.PlatformBgs[platformKey]
	if !ok {
		return AppBackgroundInfo{Opacity: defaultBgOpacity, Blur: defaultBgBlur, Alignment: defaultBgAlignment, Fit: defaultBgFit}, nil
	}
	return buildAppBgInfo(ps.Image, ps.Opacity, ps.Blur, ps.Alignment, ps.Fit, ps.Luma, bgCacheToken(bgInstallDir(), ps.Image)), nil
}

func (p *PlatformService) SetPlatformBackground(platformKey, imagePath string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	platformKey = strings.TrimSpace(platformKey)
	if err := RequireSteamPlatform(platformKey); err != nil {
		return err
	}
	platformKey = SteamPlatformName
	imagePath = strings.TrimSpace(imagePath)
	ext, ok := bgSanitizeExt(imagePath)
	if !ok {
		return fmt.Errorf("unsupported image type: %q", strings.ToLower(filepath.Ext(imagePath)))
	}

	wwwroot, err := WwwrootDir()
	if err != nil {
		return err
	}
	dir := bgDir(wwwroot)
	prefix := bgPlatformPrefix(platformKey)

	dstName, err := bgInstallFile(imagePath, dir, prefix, ext)
	if err != nil {
		return err
	}

	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	// UpdateAppSettings, not load+save: p.mu does not exclude the
	// Steam-side writers, which hold only the settings lock, so a
	// snapshot taken here could drop their fields on save.
	return UpdateAppSettings(exeDir, func(s *AppSettings) error {
		ps := s.PlatformBgs[platformKey]
		ps.Image = dstName
		ps.Luma = measureInstalledBg(dir, dstName)
		if ps.Opacity == nil {
			opacity := defaultBgOpacity
			ps.Opacity = &opacity
		}
		if ps.Blur < 0 {
			ps.Blur = defaultBgBlur
		}
		if s.PlatformBgs == nil {
			s.PlatformBgs = make(map[string]PlatformBgSettings)
		}
		s.PlatformBgs[platformKey] = ps
		return nil
	})
}

func (p *PlatformService) ClearPlatformBackground(platformKey string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	platformKey = strings.TrimSpace(platformKey)
	if err := RequireSteamPlatform(platformKey); err != nil {
		return err
	}
	platformKey = SteamPlatformName

	wwwroot, err := WwwrootDir()
	if err != nil {
		return err
	}
	_ = bgClearFiles(bgDir(wwwroot), bgPlatformPrefix(platformKey))

	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	// UpdateAppSettings, not load+save: p.mu does not exclude the
	// Steam-side writers, which hold only the settings lock, so a
	// snapshot taken here could drop their fields on save.
	return UpdateAppSettings(exeDir, func(s *AppSettings) error {
		delete(s.PlatformBgs, platformKey)
		return nil
	})
}

func (p *PlatformService) SetPlatformBackgroundOpacity(platformKey string, opacity float64) error {
	clamped := min(max(opacity, 0), 1)
	return p.updatePlatformBg(platformKey, func(ps *PlatformBgSettings) { ps.Opacity = &clamped })
}

func (p *PlatformService) SetPlatformBackgroundBlur(platformKey string, blur float64) error {
	return p.updatePlatformBg(platformKey, func(ps *PlatformBgSettings) { ps.Blur = min(max(blur, 0), 40) })
}

func (p *PlatformService) SetPlatformBackgroundAlignment(platformKey, alignment string) error {
	return p.updatePlatformBg(platformKey, func(ps *PlatformBgSettings) { ps.Alignment = normalizeBackgroundAlignment(alignment) })
}

func (p *PlatformService) SetPlatformBackgroundFit(platformKey, fit string) error {
	return p.updatePlatformBg(platformKey, func(ps *PlatformBgSettings) { ps.Fit = normalizeBackgroundFit(fit) })
}

// updatePlatformBg applies one change to a platform's saved background settings.
func (p *PlatformService) updatePlatformBg(platformKey string, change func(*PlatformBgSettings)) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	platformKey = strings.TrimSpace(platformKey)
	if err := RequireSteamPlatform(platformKey); err != nil {
		return err
	}
	platformKey = SteamPlatformName
	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	// UpdateAppSettings, not load+save: p.mu does not exclude the
	// Steam-side writers, which hold only the settings lock, so a
	// snapshot taken here could drop their fields on save.
	return UpdateAppSettings(exeDir, func(s *AppSettings) error {
		ps := s.PlatformBgs[platformKey]
		change(&ps)
		if s.PlatformBgs == nil {
			s.PlatformBgs = make(map[string]PlatformBgSettings)
		}
		s.PlatformBgs[platformKey] = ps
		return nil
	})
}

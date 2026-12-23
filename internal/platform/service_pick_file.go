package platform

import (
	"XinSteamSwitcher/internal/security"
	"errors"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func (p *PlatformService) PickProfileImageFile() (string, error) {
	if err := security.RequireUnlocked(); err != nil {
		return "", err
	}
	app := application.Get()
	if app == nil {
		return "", errors.New("application not initialised")
	}
	sel, err := app.Dialog.OpenFile().
		SetTitle("Choose profile image").
		AddFilter("Images", "*.png;*.jpg;*.jpeg;*.webp;*.gif").
		AddFilter("Video avatars", "*.webm;*.mp4").
		AddFilter("All supported", "*.png;*.jpg;*.jpeg;*.webp;*.gif;*.webm;*.mp4").
		AddFilter("All files", "*.*").
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(sel), nil
}

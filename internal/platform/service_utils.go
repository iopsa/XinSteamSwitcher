package platform

import (
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/stats"
)

func (p *PlatformService) GetPlatformSettings(platformKey string) (PlatformSettings, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return LoadPlatformSettings(platformKey)
}

func (p *PlatformService) SavePlatformSettings(platformKey string, s PlatformSettings) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return SavePlatformSettings(platformKey, s)
}

func (p *PlatformService) ResetPlatformSettings(platformKey string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return resetPlatformJSONToDefaults(platformKey)
}

// GetStatsReport returns the local statistics snapshot. Statistics are
// stored only on this device and are never uploaded.
func (p *PlatformService) GetStatsReport() (StatsReport, error) {
	data, err := stats.GetReportData()
	if err != nil {
		return StatsReport{}, err
	}
	return assembleStatsReport(data), nil
}

func (p *PlatformService) ResetStatistics() error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	return stats.ResetStatistics()
}

func (p *PlatformService) StatsRecordPageVisit(pagePath string) error {
	return stats.RecordPageVisit(pagePath)
}

func (p *PlatformService) StatsAddPageTime(pagePath string, seconds int) error {
	return stats.AddPageTime(pagePath, seconds)
}

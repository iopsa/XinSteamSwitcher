package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"XinSteamSwitcher/internal/cli"
	"XinSteamSwitcher/internal/platform"
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/steam"
)

// Dispatch routes CLI commands to the Steam service. Steam is the only
// platform; there is no basic/generic service.
type Dispatch struct {
	SteamSvc    *steam.SteamService
	PlatformSvc *platform.PlatformService
}

type ListAccountRow struct {
	UniqueID     string `json:"uniqueId"`
	DisplayName  string `json:"displayName"`
	LastLoggedIn string `json:"lastLoggedIn,omitempty"`
}

type ListPlatformRow struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func (d *Dispatch) RunList(p cli.Parsed, idx *cli.PlatformIndex) error {
	switch p.Kind {
	case cli.KindListPlatforms:
		if idx == nil {
			return fmt.Errorf("platforms file not loaded")
		}
		rows := make([]ListPlatformRow, 0, 1)
		for _, name := range idx.OrderedNames {
			if !strings.EqualFold(name, steam.PlatformKey) {
				continue
			}
			code := cli.ShortTokenForPlatform(idx, name)
			if code == "" {
				code = "?"
			}
			rows = append(rows, ListPlatformRow{Code: code, Name: name})
		}
		if p.OutputJSON {
			b, err := json.Marshal(struct {
				Platforms []ListPlatformRow `json:"platforms"`
			}{Platforms: rows})
			if err != nil {
				return err
			}
			fmt.Println(string(b))
			return nil
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintf(tw, "code:\tplatform name:\n")
		for _, row := range rows {
			fmt.Fprintf(tw, "%s\t%s\n", row.Code, row.Name)
		}
		_ = tw.Flush()
		return nil

	case cli.KindListAccounts:
		if err := security.RequireUnlocked(); err != nil {
			return err
		}
		if strings.TrimSpace(p.ListAccountsPlatform) != "" &&
			!strings.EqualFold(strings.TrimSpace(p.ListAccountsPlatform), steam.PlatformKey) {
			return fmt.Errorf("unsupported platform %q: only Steam is supported", p.ListAccountsPlatform)
		}
		platNames := []string{steam.PlatformKey}

		if p.OutputJSON {
			if len(platNames) == 1 {
				rows, err := d.accountRowsForPlatform(platNames[0])
				if err != nil {
					return err
				}
				b, err := json.Marshal(struct {
					Platform string           `json:"platform"`
					Accounts []ListAccountRow `json:"accounts"`
				}{Platform: platNames[0], Accounts: rows})
				if err != nil {
					return err
				}
				fmt.Println(string(b))
				return nil
			}
			type platBlock struct {
				Platform string           `json:"platform"`
				Accounts []ListAccountRow `json:"accounts"`
			}
			blocks := make([]platBlock, 0, len(platNames))
			for _, pk := range platNames {
				rows, err := d.accountRowsForPlatform(pk)
				if err != nil {
					return fmt.Errorf("%s: %w", pk, err)
				}
				if len(rows) == 0 {
					continue
				}
				blocks = append(blocks, platBlock{Platform: pk, Accounts: rows})
			}
			b, err := json.Marshal(struct {
				Platforms []platBlock `json:"platforms"`
			}{Platforms: blocks})
			if err != nil {
				return err
			}
			fmt.Println(string(b))
			return nil
		}

		for _, pk := range platNames {
			rows, err := d.accountRowsForPlatform(pk)
			if err != nil {
				return fmt.Errorf("%s: %w", pk, err)
			}
			if len(rows) == 0 {
				continue
			}
			fmt.Printf("%s:\n", pk)
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintf(tw, "  ID\tname\tlast login\n")
			for _, r := range rows {
				last := r.LastLoggedIn
				if last == "" {
					last = "-"
				}
				fmt.Fprintf(tw, "  %s\t%s\t%s\n", r.UniqueID, r.DisplayName, last)
			}
			_ = tw.Flush()
		}
		return nil

	default:
		return fmt.Errorf("internal: not a list command")
	}
}

func (d *Dispatch) accountRowsForPlatform(platformKey string) ([]ListAccountRow, error) {
	adapter, err := d.commandAdapter(platformKey)
	if err != nil {
		return nil, err
	}
	return adapter.AccountRows()
}

func (d *Dispatch) RunHeadless(p cli.Parsed) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	switch p.Kind {
	case cli.KindSwapSteam:
		adapter, err := d.commandAdapter(steam.PlatformKey)
		if err != nil {
			return err
		}
		if err := adapter.Swap(p.SteamID64, p.PersonaState, p.PassthroughLaunchArgs); err != nil {
			return err
		}
		return nil
	case cli.KindLogout:
		return d.RunLogout(p)
	default:
		return nil
	}
}

func (d *Dispatch) RunLogout(p cli.Parsed) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	plat := strings.TrimSpace(p.LogoutPlatform)
	if plat == "" {
		plat = steam.PlatformKey
	}
	adapter, err := d.commandAdapter(plat)
	if err != nil {
		return err
	}
	return adapter.Logout()
}

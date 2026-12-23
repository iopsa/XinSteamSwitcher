package winutil

import "strings"

// singletonMutexSpec is one named mutex to hold. Global specs are
// best-effort: creating a Global\ object can be denied to standard
// users, in which case the per-session names still apply.
type singletonMutexSpec struct {
	name   string
	global bool
}

// singletonMutexSpecs lists the mutexes that together mean "this user
// already has an instance": a Global\ name carrying the user SID (so the
// same user in another session - RDP, fast user switching - is still a
// second instance, matching the per-user pipe and vault, while another
// Windows user is unaffected), plus the per-session new and legacy
// names so a pre-rename or older build in this session is detected.
func singletonMutexSpecs(sid string) []singletonMutexSpec {
	specs := []singletonMutexSpec{}
	if sid = sanitizeMutexComponent(sid); sid != "" {
		specs = append(specs, singletonMutexSpec{name: `Global\XinSteamSwitcher-Singleton-` + sid, global: true})
	}
	return append(specs,
		singletonMutexSpec{name: "XinSteamSwitcher-Singleton"},
		singletonMutexSpec{name: "TcNo-Acc-Switcher-Singleton"},
	)
}

func sanitizeMutexComponent(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

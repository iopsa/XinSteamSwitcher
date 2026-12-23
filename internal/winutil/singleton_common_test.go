package winutil

import "testing"

func TestSingletonMutexSpecs(t *testing.T) {
	specs := singletonMutexSpecs("S-1-5-21-1000")
	if len(specs) != 3 {
		t.Fatalf("specs = %+v, want global-per-user + new + legacy", specs)
	}
	if specs[0].name != `Global\XinSteamSwitcher-Singleton-S-1-5-21-1000` || !specs[0].global {
		t.Fatalf("first spec = %+v", specs[0])
	}
	if specs[1].name != "XinSteamSwitcher-Singleton" || specs[2].name != "TcNo-Acc-Switcher-Singleton" {
		t.Fatalf("local specs = %+v", specs[1:])
	}
	if specs := singletonMutexSpecs(""); len(specs) != 2 {
		t.Fatalf("empty SID specs = %+v, want local names only", specs)
	}
}

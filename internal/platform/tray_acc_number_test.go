package platform

import "testing"

func TestNormalizeTrayAccNumberClampsIntoRange(t *testing.T) {
	cases := map[int]int{
		-100: 0,
		-1:   0,
		0:    0, // explicit 0 turns the tray account list off
		3:    3,
		365:  365,
		366:  365,
		9999: 365,
	}
	for in, want := range cases {
		if got := NormalizeTrayAccNumber(in); got != want {
			t.Errorf("NormalizeTrayAccNumber(%d) = %d, want %d", in, got, want)
		}
	}
}

package grid

import "testing"

func TestAutoRepeat(t *testing.T) {
	for _, list := range []string{"repeat(auto-fill, [name])", "10px repeat(auto-fit, [name])"} {
		if tracks, _ := ParseTracks(list, true, 16, 16, 800); len(tracks) != 0 {
			t.Errorf("accepted %q without a repeated track", list)
		}
	}
	tracks, text := ParseTracks("[a] repeat(auto-fill, 2em [b]) [c]", true, 16, 16, 800)
	if len(tracks) != 1 || !tracks[0].AutoFill || tracks[0].Lead != "a" || tracks[0].After != "b" || tracks[0].Trail != "c" || text != "[a] repeat(auto-fill, 32px [b]) [c]" {
		t.Fatalf("tracks %v, text %q", tracks, text)
	}
}

package graphics

import (
	"image"
	"testing"
)

func TestVideoControls(t *testing.T) {
	for _, tc := range []struct {
		attributes string
		scripted   bool
		icons      int
		time       bool
	}{
		{`width="250" height="159"`, true, 0, false},
		{`width="250" height="159"`, false, 4, true},
		{`controls width="250" height="159"`, true, 4, true},
		{`controls width="150" height="159"`, true, 2, true},
		{`controls width="120" height="70"`, true, 1, false},
		{`controls width="250" height="40"`, true, 0, false},
	} {
		p := preparedFrames(t, `<body style="margin:0"><video style="display:block;border-radius:9px" `+tc.attributes+`></video>`)
		p.Page.Scripted = tc.scripted
		l, err := p.Layout(400)
		if err != nil {
			t.Fatal(err)
		}
		icons, time := 0, false
		for _, c := range l.Commands {
			if c.Image != nil && c.Bounds.Size() == image.Pt(20, 20) {
				icons++
			}
			time = time || c.Text == "0:00"
			if c.Gradient != nil && c.ImageClip == nil {
				t.Errorf("%s: the shade has square corners", tc.attributes)
			}
		}
		if icons != tc.icons || time != tc.time {
			t.Errorf("%s, scripts %v: %d icons, time %v", tc.attributes, tc.scripted, icons, time)
		}
	}
}

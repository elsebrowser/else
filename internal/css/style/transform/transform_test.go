package transform

import "testing"

func TestParseTransformList(t *testing.T) {
	ctx := Context{Em: 16, Root: 16}
	for _, v := range []string{"translate(10px) scale()", "translateZ(50%)", "scale(1, 2, 3)", "translate(1em) invalid(2)"} {
		if tr, ok := ctx.Parse(v); ok || tr != nil {
			t.Errorf("accepted %s", v)
		}
	}
	if tr, ok := ctx.Parse("translate(1em) scale(2)"); !ok || tr.Matrix3D(0, 0)[3] != 16 {
		t.Fatal("translation lost its font size")
	}
}

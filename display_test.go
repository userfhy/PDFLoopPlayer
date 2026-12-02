package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestDisplayOptionUsesPhysicalResolution(t *testing.T) {
	screen := application.Screen{
		ID: "2", Name: " spacedesk ",
		Bounds:         application.Rect{X: -2080, Width: 2080, Height: 960},
		PhysicalBounds: application.Rect{X: -3120, Y: -176, Width: 3120, Height: 1440},
	}
	got := displayOption(&screen)
	want := ScreenOption{ID: "2", Name: "spacedesk", Width: 3120, Height: 1440}
	if got != want {
		t.Fatalf("displayOption = %+v, want %+v", got, want)
	}

	screen.PhysicalBounds = application.Rect{}
	screen.IsPrimary = true
	want.Width, want.Height, want.IsPrimary = 2080, 960, true
	if got = displayOption(&screen); got != want {
		t.Fatalf("fallback displayOption = %+v, want %+v", got, want)
	}
}

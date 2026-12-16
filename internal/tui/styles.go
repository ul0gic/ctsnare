// Does:  Defines the TUI's palette and styles, each colour taking its light or dark side when rendered.
// Holds: An adaptive colour reads hasDarkBackground at render time, so a palette change rebuilds no style.

package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/ul0gic/ctsnare/internal/domain"
)

var hasDarkBackground = true

// Why: lipgloss/v2/compat has this type, but its package init queries the terminal on every command.
type adaptiveColor struct {
	Light color.Color
	Dark  color.Color
}

func (c adaptiveColor) RGBA() (r, g, b, a uint32) {
	if hasDarkBackground {
		return c.Dark.RGBA()
	}
	return c.Light.RGBA()
}

var (
	colorHighSeverity = adaptiveColor{Light: lipgloss.Color("#FF0000"), Dark: lipgloss.Color("#FF4444")}
	colorMedSeverity  = adaptiveColor{Light: lipgloss.Color("#CC8800"), Dark: lipgloss.Color("#FFAA00")}
	colorLowSeverity  = adaptiveColor{Light: lipgloss.Color("#008800"), Dark: lipgloss.Color("#44CC44")}
	colorMuted        = adaptiveColor{Light: lipgloss.Color("#666666"), Dark: lipgloss.Color("#888888")}
	colorSubtle       = adaptiveColor{Light: lipgloss.Color("#AAAAAA"), Dark: lipgloss.Color("#555555")}
	colorText         = adaptiveColor{Light: lipgloss.Color("#1A1A1A"), Dark: lipgloss.Color("#FAFAFA")}
	colorStatusBg     = adaptiveColor{Light: lipgloss.Color("#DDDDDD"), Dark: lipgloss.Color("#333333")}
	colorLive         = adaptiveColor{Light: lipgloss.Color("#008800"), Dark: lipgloss.Color("#22DD22")}
	colorBookmark     = adaptiveColor{Light: lipgloss.Color("#CC8800"), Dark: lipgloss.Color("#FFD700")}
)

var StyleHighSeverity = lipgloss.NewStyle().
	Bold(true).
	Foreground(colorHighSeverity)

var StyleMedSeverity = lipgloss.NewStyle().
	Bold(true).
	Foreground(colorMedSeverity)

var StyleLowSeverity = lipgloss.NewStyle().
	Foreground(colorLowSeverity)

var StyleHelpKey = lipgloss.NewStyle().
	Bold(true).
	Foreground(colorMuted)

var StyleHelpDesc = lipgloss.NewStyle().
	Foreground(colorMuted)

var StyleRowChosen = lipgloss.NewStyle().
	Bold(true).
	Foreground(colorStatusBg).
	Background(colorText)

var StyleTitle = lipgloss.NewStyle().
	Bold(true).
	Padding(0, 1)

// Why: Lip Gloss v2 counts the border in Width, so a box n columns wide inside it takes Width(n+2).
var StyleBorder = lipgloss.NewStyle().
	BorderStyle(lipgloss.RoundedBorder()).
	BorderForeground(colorSubtle)

var StyleLiveDomain = lipgloss.NewStyle().
	Bold(true).
	Foreground(colorLive)

var StyleBookmarked = lipgloss.NewStyle().
	Foreground(colorBookmark)

var colorAppName = adaptiveColor{Light: lipgloss.Color("#008888"), Dark: lipgloss.Color("#00AAAA")}

var StyleAppName = lipgloss.NewStyle().
	Bold(true).
	Foreground(colorAppName)

var StyleTabActive = lipgloss.NewStyle().
	Bold(true).
	Background(colorStatusBg).
	Foreground(colorText).
	Padding(0, 1)

var StyleTabInactive = lipgloss.NewStyle().
	Foreground(colorMuted).
	Padding(0, 1)

var StylePanel = lipgloss.NewStyle().
	BorderStyle(lipgloss.RoundedBorder()).
	BorderForeground(colorSubtle)

var StyleDottedSep = lipgloss.NewStyle().
	Foreground(colorSubtle)

var StyleConfirmOverlay = lipgloss.NewStyle().
	Bold(true).
	Background(colorHighSeverity).
	Foreground(lipgloss.Color("#FFFFFF")).
	Padding(0, 1)

var StyleType = lipgloss.NewStyle().
	Foreground(colorAppName)

var StyleLive = lipgloss.NewStyle().
	Foreground(colorLive)

var StyleStaged = lipgloss.NewStyle().
	Foreground(colorMedSeverity)

// Does:  Picks the colour of a score's severity band, as the explorer colours a hit's score.
func scoreStyle(score int) lipgloss.Style {
	return SeverityStyle(string(domain.SeverityFor(score)))
}

// Does:  Picks green for a live count when any site answered and dim when none did.
func liveStyle(live int) lipgloss.Style {
	if live > 0 {
		return StyleLive
	}
	return StyleHelpDesc
}

// Does:  Renders a cell in its style, or plain on the highlighted row, whose background a styled cell's reset would cut short.
func paint(style lipgloss.Style, text string, plain bool) string {
	if plain {
		return text
	}
	return style.Render(text)
}

func SeverityStyle(severity string) lipgloss.Style {
	switch severity {
	case "HIGH":
		return StyleHighSeverity
	case "MED":
		return StyleMedSeverity
	case "LOW":
		return StyleLowSeverity
	default:
		return lipgloss.NewStyle()
	}
}

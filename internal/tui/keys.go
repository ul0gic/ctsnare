// Does:  Defines the TUI's key bindings and the groups the help overlay lists.
// Holds: Every help label names a key its view handles, even where the view matches the key by name.

package tui

import "charm.land/bubbles/v2/key"

type KeyMap struct {
	Quit          key.Binding
	Tab           key.Binding
	Search        key.Binding
	Sort          key.Binding
	Filter        key.Binding
	Enter         key.Binding
	Escape        key.Binding
	Clear         key.Binding
	Help          key.Binding
	Up            key.Binding
	Down          key.Binding
	PageUp        key.Binding
	PageDown      key.Binding
	Bookmark      key.Binding
	Delete        key.Binding
	SelectToggle  key.Binding
	SelectAll     key.Binding
	DeselectAll   key.Binding
	ConfirmDelete key.Binding
	Pause         key.Binding
	TypePick      key.Binding
	TypePrev      key.Binding
	TypeNext      key.Binding
}

func DefaultKeyMap() KeyMap {
	return KeyMap{
		Quit: key.NewBinding(
			key.WithKeys("q", "ctrl+c"),
			key.WithHelp("q", "quit"),
		),
		Tab: key.NewBinding(
			key.WithKeys("tab"),
			key.WithHelp("tab", "cycle the four views"),
		),
		Search: key.NewBinding(
			key.WithKeys("/"),
			key.WithHelp("/", "search keyword"),
		),
		Sort: key.NewBinding(
			key.WithKeys("s"),
			key.WithHelp("s", "sort"),
		),
		Filter: key.NewBinding(
			key.WithKeys("f"),
			key.WithHelp("f", "filter"),
		),
		Enter: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "open the highlighted row"),
		),
		Escape: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "back one step; in Explorer, clear the filter"),
		),
		Clear: key.NewBinding(
			key.WithKeys("C"),
			key.WithHelp("C", "clear all (wipes DB)"),
		),
		Help: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "help"),
		),
		Up: key.NewBinding(
			key.WithKeys("up", "k"),
			key.WithHelp("↑ or k", "up; on Explorer's top row, into the type bar"),
		),
		Down: key.NewBinding(
			key.WithKeys("down", "j"),
			key.WithHelp("↓ or j", "down"),
		),
		PageUp: key.NewBinding(
			key.WithKeys("pgup", "ctrl+u"),
			key.WithHelp("pgup", "page up"),
		),
		PageDown: key.NewBinding(
			key.WithKeys("pgdown", "ctrl+d"),
			key.WithHelp("pgdn", "page down"),
		),
		Bookmark: key.NewBinding(
			key.WithKeys("b"),
			key.WithHelp("b", "bookmark"),
		),
		Delete: key.NewBinding(
			key.WithKeys("d"),
			key.WithHelp("d", "delete"),
		),
		SelectToggle: key.NewBinding(
			key.WithKeys("space"),
			key.WithHelp("space", "select"),
		),
		SelectAll: key.NewBinding(
			key.WithKeys("a"),
			key.WithHelp("a", "select all"),
		),
		DeselectAll: key.NewBinding(
			key.WithKeys("A"),
			key.WithHelp("A", "deselect all"),
		),
		ConfirmDelete: key.NewBinding(
			key.WithKeys("D"),
			key.WithHelp("D", "delete selected"),
		),
		Pause: key.NewBinding(
			key.WithKeys("p"),
			key.WithHelp("p", "pause/resume"),
		),
		TypePick: key.NewBinding(
			key.WithKeys("1", "2", "3", "4", "5", "6", "7", "8", "9"),
			key.WithHelp("1-9", "Explorer: pick a scam type from the type bar (1 is all)"),
		),
		TypePrev: key.NewBinding(
			key.WithKeys("left", "h"),
			key.WithHelp("← or h", "type bar: previous scam type"),
		),
		TypeNext: key.NewBinding(
			key.WithKeys("right", "l"),
			key.WithHelp("→ or l", "type bar: next scam type; ↓ or enter back to the table"),
		),
	}
}

func (k KeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Quit, k.Tab, k.Bookmark, k.Help}
}

func (k KeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.PageUp, k.PageDown},
		{k.Tab, k.Search, k.Sort, k.Filter},
		{k.Enter, k.Escape, k.Clear, k.Quit},
		{k.Bookmark, k.Delete, k.SelectToggle, k.SelectAll, k.DeselectAll, k.ConfirmDelete},
		{k.TypePick, k.TypePrev, k.TypeNext},
	}
}

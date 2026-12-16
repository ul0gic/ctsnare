// Does:  Fits a table's columns to its width, hiding columns by rank and giving one flexible column the space left.
// Holds: The columns' total, padding included, equals the width whenever the flexible column is wider than one cell.

package tui

import "charm.land/bubbles/v2/table"

// Does:  Describes one column: its title, its full width, and its rank in the order columns hide when space runs short.
type fitColumn struct {
	title string
	width int
	// Does:  Ranks the hiding: the highest rank hides first, and 0 never hides.
	hide int
}

// Why: The table's default cell and header styles pad each column with one space on either side.
const cellPadding = 2

// Does:  Hides columns by rank until the flexible column has its full width, then gives the flexible column the rest.
func fitColumns(set []fitColumn, flex, width int) []table.Column {
	cols := make([]table.Column, len(set))
	used := 0
	for i, c := range set {
		cols[i] = table.Column{Title: c.title, Width: c.width}
		used += c.width + cellPadding
	}
	// Why: The table skips a column of width zero in its header and rows, so a hidden column keeps its cell in every row.
	for rank := len(set); rank > 0 && used > width; rank-- {
		for i, c := range set {
			if c.hide == rank {
				used -= c.width + cellPadding
				cols[i].Width = 0
			}
		}
	}
	cols[flex].Width = max(1, cols[flex].Width+width-used)
	return cols
}

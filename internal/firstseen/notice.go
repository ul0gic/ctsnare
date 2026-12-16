// Does:  Builds the sentence watch prints at start about the first-seen set's state.
// Holds: Every state yields a sentence naming it; a cold one gives the share and the bar, a failed one only the failure word, never an error or a path.

package firstseen

import "fmt"

func Notice(s Status, o Options) string {
	switch s.State {
	case stateArmed:
		return fmt.Sprintf("first-seen: armed, %.1f%% of %d domains seen in the last %s were new (bar %.1f%%); a new domain on a name that scores gains the signal",
			100*s.NewShare, s.Observed, o.ArmWindow, 100*o.ArmBelow)
	case stateCold:
		return fmt.Sprintf("first-seen: cold, %.1f%% of %d domains seen in the last %s were new and %d of %d slots hold observations; it arms below %.1f%% with %d slots, and until then no hit gets the signal",
			100*s.NewShare, s.Observed, o.ArmWindow, s.Slots, SlotCount, 100*o.ArmBelow, SlotsNeeded)
	default:
		return "first-seen set failed: " + s.Failure + "; the signal is off until restart"
	}
}

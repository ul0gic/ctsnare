// Does:  Defines the numbers that decide when a learned naming pattern may be armed and how many stay armed.
// Holds: Each number is defined here once; the learner, the engine and the store's sample read these names, never a copy.

package pattern

const (
	// Why: Held-out recall was 89 to 95% from 17 training domains up and varied 64 to 100% with 11 to 15.
	MinNames = 17

	// Why: The false-match bar was measured against 6,113 to 7,381 other flagged names, so the test sample is of that order.
	SampleSize = 5000

	// Why: Against other flagged names the measured campaigns matched 0, 0.81, 1.37, 14.3, 15.5 and 25.2 per 1,000.
	MaxPerThousand = 1

	// Why: The most varied measured campaign needed 39 templates for half its names.
	MaxTemplates = 64

	// Why: Each armed pattern can raise one notice per quiet period, so this bounds pattern notices per quiet period.
	MaxArmed = 100

	// Why: The measured capture held 2.1 hits per registrable domain, so four times the sample leaves a margin of two.
	SampleWindow = 4
)

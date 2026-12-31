package ng

// ScreenLayout is the sizes the user picked for the screen's panels by dragging their borders.
// A zero size is ng's own, and a size is what the user picked, not what fits the window now.
type ScreenLayout struct {
	// ListsWidth is the width of the column of lists beside the session.
	ListsWidth int
	// OrchestratorsHeight and OthersHeight are the heights of the panels above and under Workers, which takes the rest.
	OrchestratorsHeight int
	OthersHeight        int
}

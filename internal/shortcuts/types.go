package shortcuts

// FilesDroppedEvent is emitted from main when the OS drops files onto the window.
const FilesDroppedEvent = "files-dropped"

type FileDropTargetDetails struct {
	ElementID string   `json:"elementId"`
	ClassList []string `json:"classList"`
	X         int      `json:"x"`
	Y         int      `json:"y"`
}

type FilesDroppedPayload struct {
	Files  []string              `json:"files"`
	Target FileDropTargetDetails `json:"target"`
}

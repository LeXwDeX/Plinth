package schemaimages

// ComposeSlots is the process-wide bound on masked compositions.
func ComposeSlots() chan struct{} { return composeSlots }

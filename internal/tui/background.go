package tui

import (
	_ "embed"
	"strings"
)

//go:embed assets/background.txt
var backgroundAnimationText string

var backgroundAnimationFrames = parseASCIIAnimation(backgroundAnimationText)

func parseASCIIAnimation(raw string) []string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	parts := strings.Split(normalized, "\n---\n")
	frames := make([]string, 0, len(parts))
	for _, part := range parts {
		frame := strings.Trim(part, "\n")
		if strings.TrimSpace(frame) == "" {
			continue
		}
		frames = append(frames, frame)
	}
	return frames
}

func (m model) renderAmbientBackground(width, height, rowOffset int) string {
	if width < 1 || height < 1 || len(backgroundAnimationFrames) == 0 {
		return ""
	}
	frame := backgroundAnimationFrames[m.backgroundFrame%len(backgroundAnimationFrames)]
	return backgroundStyle.Render(renderASCIIBackgroundFrame(frame, width, height, rowOffset))
}

func renderASCIIBackgroundFrame(frame string, width, height, rowOffset int) string {
	if width < 1 || height < 1 {
		return ""
	}

	frame = strings.ReplaceAll(frame, "\r\n", "\n")
	frame = strings.ReplaceAll(frame, "\r", "\n")
	sourceLines := strings.Split(strings.Trim(frame, "\n"), "\n")
	if len(sourceLines) == 0 {
		sourceLines = []string{""}
	}

	lines := make([]string, height)
	for y := range height {
		source := sourceLines[(y+rowOffset)%len(sourceLines)]
		lines[y] = repeatASCIIToWidth(source, width)
	}
	return strings.Join(lines, "\n")
}

func repeatASCIIToWidth(s string, width int) string {
	if width < 1 {
		return ""
	}
	if s == "" {
		return strings.Repeat(" ", width)
	}
	if len(s) >= width {
		return s[:width]
	}

	var b strings.Builder
	b.Grow(width)
	for b.Len() < width {
		remaining := width - b.Len()
		if remaining >= len(s) {
			b.WriteString(s)
		} else {
			b.WriteString(s[:remaining])
		}
	}
	return b.String()
}

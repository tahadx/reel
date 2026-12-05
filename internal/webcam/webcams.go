package webcam

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/tahadx/reel/internal/platform"
)

// webcamChoice is a camera Reel can record. id is what `webcamDevice` stores:
// the /dev/v4l/by-id link when udev made one, because /dev/videoN numbers move
// when cameras are unplugged and plugged back in. path is the node it resolves
// to today, so older configs that stored the node still match. label is the
// human name, falling back to the id.
type webcamChoice struct {
	ID    string
	Path  string
	Label string
}

// Webcams lists the cameras available for the webcam corner.
func (s *Service) Webcams(asJSON bool) platform.Result {
	found := listWebcams()
	if asJSON {
		cameras := make([]map[string]any, 0, len(found))
		for _, camera := range found {
			cameras = append(cameras, map[string]any{
				"id":    camera.ID,
				"path":  camera.Path,
				"label": camera.Label,
			})
		}
		return platform.Result{JSON: map[string]any{"cameras": cameras}}
	}
	if len(found) == 0 {
		return platform.Result{Text: "No cameras found."}
	}
	lines := make([]string, 0, len(found))
	for _, camera := range found {
		lines = append(lines, camera.ID+"\t"+camera.Label)
	}
	return platform.Result{Text: strings.Join(lines, "\n")}
}

// listWebcams discovers the camera nodes with the tools Omarchy ships, in order
// of preference, and resolves each to its stable by-id link.
func listWebcams() []webcamChoice {
	var pairs [][2]string
	if platform.ToolAvailable("omarchy-capture-webcam-list") {
		if list, err := platform.RunStdout("omarchy-capture-webcam-list"); err == nil {
			pairs = parseOmarchyCameras(list)
		}
	}
	if len(pairs) == 0 {
		list, err := platform.RunStdout("gpu-screen-recorder", "--list-v4l2-devices")
		if err != nil {
			return []webcamChoice{}
		}
		pairs = parseGSRCameras(list)
	}

	cameras := make([]webcamChoice, 0, len(pairs))
	for _, pair := range pairs {
		node, label := pair[0], pair[1]
		id := stableCameraID(node)
		if label == node {
			label = id
		}
		cameras = append(cameras, webcamChoice{ID: id, Path: node, Label: label})
	}
	return cameras
}

// parseOmarchyCameras reads `"/dev/video0  Some Camera: (usb-...)"`.
func parseOmarchyCameras(list string) [][2]string {
	pairs := make([][2]string, 0)
	for _, line := range strings.Split(list, "\n") {
		line = strings.TrimRight(line, "\r")
		split := strings.IndexFunc(line, unicode.IsSpace)
		if split < 0 {
			split = len(line)
		}
		id := strings.TrimSpace(line[:split])
		if id == "" {
			continue
		}
		label := strings.TrimSpace(line[split:])
		label = strings.TrimRight(label, ":")
		if before, _, found := strings.Cut(label, ":"); found {
			label = strings.TrimSpace(before)
		} else {
			label = strings.TrimSpace(label)
		}
		if label == "" {
			label = id
		}
		pairs = append(pairs, [2]string{id, label})
	}
	return pairs
}

// parseGSRCameras reads `"/dev/video0|Some Camera"`.
func parseGSRCameras(list string) [][2]string {
	pairs := make([][2]string, 0)
	for _, line := range strings.Split(list, "\n") {
		line = strings.TrimRight(line, "\r")
		id, label, found := strings.Cut(line, "|")
		id = strings.TrimSpace(id)
		if !found {
			label = id
		} else {
			label = strings.TrimSpace(label)
		}
		if id == "" {
			continue
		}
		if label == "" {
			label = id
		}
		pairs = append(pairs, [2]string{id, label})
	}
	return pairs
}

// stableCameraID is the first by-id link that resolves to node, or node itself.
func stableCameraID(node string) string {
	target, ok := platform.CanonicalPath(node)
	if !ok {
		return node
	}
	entries, err := os.ReadDir("/dev/v4l/by-id")
	if err != nil {
		return node
	}
	links := make([]string, 0, len(entries))
	for _, entry := range entries {
		link := filepath.Join("/dev/v4l/by-id", entry.Name())
		resolved, ok := platform.CanonicalPath(link)
		if ok && resolved == target {
			links = append(links, link)
		}
	}
	if len(links) == 0 {
		return node
	}
	sort.Strings(links)
	return links[0]
}

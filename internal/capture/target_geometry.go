package capture

import "strings"

// TargetGeometry is (x, y, width, height) in compositor coordinates.
func TargetGeometry(target string) (x, y, width, height int64, ok bool) {
	if body, found := strings.CutPrefix(target, "region:"); found {
		w, h, ox, oy, ok := ParseGeometry(body)
		if !ok {
			return 0, 0, 0, 0, false
		}
		return ox, oy, int64(w), int64(h), true
	}
	if name, found := strings.CutPrefix(target, "monitor:"); found {
		for _, monitor := range Monitors() {
			if monitor.Name != name {
				continue
			}
			w, h := MonitorSize(monitor)
			return monitor.X, monitor.Y, w, h, true
		}
	}
	return 0, 0, 0, 0, false
}

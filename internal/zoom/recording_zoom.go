package zoom

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tahadx/reel/internal/platform"
)

// zoomMarker records that the per-take compositor controller is installed.
const zoomMarker = "zoom_gestures"

// Marker contents. MARKER_PRIOR means a user pinch binding was removed for the
// take and has to be restored from the config on cleanup.
const (
	zoomMarkerOurs  = "1"
	zoomMarkerPrior = "prior"
)

// zoomReadMirror is the live zoom factor telemetry stamps events with.
func zoomReadMirror(path string) float64 {
	text, err := os.ReadFile(path)
	if err != nil {
		return 1.0
	}
	zoom, err := strconv.ParseFloat(strings.TrimSpace(string(text)), 64)
	if err != nil || !platform.Finite(zoom) || zoom < 1.0 {
		return 1.0
	}
	return platform.Clamp(zoom, 1.0, 4.0)
}

// zoomWriteMirror mirrors the live factor for telemetry. A temp file and
// rename keep a reader from seeing a half-written number, and a failed mirror
// never fails a zoom.
func zoomWriteMirror(paths platform.Paths, zoom float64) {
	if !platform.Finite(zoom) {
		zoom = 1.0
	}
	zoom = platform.Clamp(zoom, 1.0, 4.0)
	temp := strings.TrimSuffix(paths.ZoomFactor, filepath.Ext(paths.ZoomFactor)) + ".tmp"
	if err := os.WriteFile(temp, []byte(fmt.Sprintf("%.4f", zoom)), 0o644); err == nil {
		_ = os.Rename(temp, paths.ZoomFactor)
	}
}

// zoomLuaPath is a parseable Lua string literal for a path.
func zoomLuaPath(path string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(path)
}

// unsetPinchGesture removes the two-finger pinch gesture. It returns true when
// one was registered, which means the user had their own binding to restore.
func unsetPinchGesture() bool {
	return platform.RunOK("hyprctl", "eval",
		"hl.gesture({ fingers = 2, direction = 'pinch', action = 'unset' })") == nil
}

// restoreConfigGestures re-registers the gestures declared in the user's Lua
// config. Reloading is the only way to recover a pinch binding.
func restoreConfigGestures() {
	_ = platform.RunOK("hyprctl", "reload")
}

func markerRestoresPrior(contents string) bool {
	return strings.TrimSpace(contents) == zoomMarkerPrior
}

// zoomLuaTemplate is the compositor side of recording zoom. Every manual input
// moves one target, and a 16 ms timer eases the applied factor toward it, so
// wheel, keyboard, pinch, and reset all share one motion without spawning
// hyprctl per step.
const zoomLuaTemplate = `
_G.reel_zoom_delay = hl.get_config('binds:scroll_event_delay')
hl.config({ binds = { scroll_event_delay = 0 } })

local max_z = __MAX_Z__
local follow = __FOLLOW__
local push = __PUSH__
-- Critically damped springs. A half-life is the time to cover half the
-- remaining distance; the whole move reads as a slow ease-in/ease-out.
local wheel_half_life = 0.11
local key_half_life = 0.15
local pinch_half_life = 0.06
local reset_half_life = 0.16
local spring_dt = 0.016

-- Telemetry stamps every event with the zoom that was live when it happened.
_G.reel_zoom_mirror = function(z)
    local f = io.open('__MIRROR__.tmp', 'w')
    if f then
        f:write(string.format('%.4f', z))
        f:close()
        os.rename('__MIRROR__.tmp', '__MIRROR__')
    end
end

_G.reel_zoom_current = 1.0
_G.reel_zoom_target = 1.0
_G.reel_zoom_velocity = 0.0
_G.reel_zoom_half_life = wheel_half_life

_G.reel_zoom_stop = function()
    if _G.reel_zoom_timer then
        _G.reel_zoom_timer:set_enabled(false)
    end
end

_G.reel_zoom_apply = function(z)
    _G.reel_zoom_current = z
    -- Follow is Hyprland's attached rigid camera: the point under the pointer
    -- is pinned to the middle of the crop. Push is the detached camera that
    -- holds still and pans only at the edge. At 1x the camera is detached.
    local attached = follow and not push and z > 1.01
    hl.config({ cursor = { zoom_factor = z, zoom_detached_camera = not attached, zoom_rigid = attached } })
    _G.reel_zoom_mirror(z)
end

_G.reel_zoom_tick = function()
    local omega = 0.6931471805599453 / _G.reel_zoom_half_life
    local error = _G.reel_zoom_current - _G.reel_zoom_target
    local velocity = _G.reel_zoom_velocity + omega * error
    local decay = math.exp(-omega * spring_dt)
    local next_value = _G.reel_zoom_target + (error + velocity * spring_dt) * decay
    local next_velocity = (velocity - omega * (error + velocity * spring_dt)) * decay

    if next_value < 1.0 then
        next_value = 1.0
        next_velocity = 0.0
    elseif next_value > max_z then
        next_value = max_z
        next_velocity = 0.0
    end

    _G.reel_zoom_velocity = next_velocity
    _G.reel_zoom_apply(next_value)

    if math.abs(next_value - _G.reel_zoom_target) < 0.001
        and math.abs(next_velocity) < 0.02 then
        _G.reel_zoom_velocity = 0.0
        _G.reel_zoom_apply(_G.reel_zoom_target)
        _G.reel_zoom_stop()
    end
end

_G.reel_zoom_sync = function()
    local actual = hl.get_config('cursor:zoom_factor') or _G.reel_zoom_current
    if math.abs(actual - _G.reel_zoom_current) > 0.02 then
        _G.reel_zoom_current = actual
        _G.reel_zoom_target = actual
        _G.reel_zoom_velocity = 0.0
    end
end

_G.reel_zoom_start = function()
    if _G.reel_zoom_timer then
        _G.reel_zoom_timer:set_enabled(true)
    else
        _G.reel_zoom_timer = hl.timer(_G.reel_zoom_tick, { timeout = 16, type = 'repeat' })
    end
    _G.reel_zoom_tick()
end

_G.reel_zoom_to = function(target, half_life)
    _G.reel_zoom_sync()
    target = math.max(1.0, math.min(max_z, target))
    -- Keep momentum when the new goal is in the same direction, but stop
    -- cleanly on a reversal instead of carrying the camera past the new goal.
    local old_error = _G.reel_zoom_target - _G.reel_zoom_current
    local new_error = target - _G.reel_zoom_current
    if old_error * new_error < 0 then
        _G.reel_zoom_velocity = 0.0
    end
    _G.reel_zoom_half_life = half_life or wheel_half_life
    _G.reel_zoom_target = target
    _G.reel_zoom_start()
end

_G.reel_zoom_step = function(delta, half_life)
    _G.reel_zoom_sync()
    -- Step from the target, not the applied factor, so rapid notches
    -- accumulate instead of each one restarting from the same place.
    _G.reel_zoom_to(_G.reel_zoom_target + delta, half_life)
end

_G.reel_zoom_key_step = function(delta)
    _G.reel_zoom_step(delta, key_half_life)
end

_G.reel_zoom_toggle = function(factor)
    _G.reel_zoom_sync()
    local goal = 1.0
    if _G.reel_zoom_target <= 1.05 then
        goal = math.max(1.1, math.min(max_z, factor or max_z))
    end
    _G.reel_zoom_to(goal, reset_half_life)
end

_G.reel_zoom_settle = function()
    _G.reel_zoom_sync()
    local goal = _G.reel_zoom_target
    if goal <= 1.01 then
        goal = 1.0
    end
    _G.reel_zoom_to(goal, wheel_half_life)
end

_G.reel_wheel_zoom = function(direction)
    _G.reel_zoom_step(direction * 0.15)
end

_G.reel_wheel_binds = {
    hl.bind('CTRL + mouse_up', function() _G.reel_wheel_zoom(1) end, { description = 'Reel zoom in' }),
    hl.bind('CTRL + mouse_down', function() _G.reel_wheel_zoom(-1) end, { description = 'Reel zoom out' }),
}

_G.reel_zoom_handler = function()
    local start_z = 1.0
    local mode = 'zoom'
    local accum_dx = 0
    local accum_dy = 0

    return {
        start = function(ev)
            _G.reel_zoom_sync()
            start_z = _G.reel_zoom_current
            -- The push camera is detached, so a pinch only zooms. Pan is part
            -- of the opt-in follow camera.
            mode = (start_z <= 1.02 or not follow or push) and 'zoom' or 'undecided'
            accum_dx = 0
            accum_dy = 0
        end,
        update = function(ev)
            if not ev then return end

            local dx = (ev.delta and ev.delta.x) or 0
            local dy = (ev.delta and ev.delta.y) or 0
            local scale = ev.scale or 1.0
            local scale_diff = math.abs(scale - 1.0)

            accum_dx = accum_dx + dx
            accum_dy = accum_dy + dy
            local pan_dist = math.sqrt(accum_dx * accum_dx + accum_dy * accum_dy)

            -- Intent arbitration: at 1.0x, zoom responds immediately. When
            -- already zoomed in, disambiguate between zoom and viewport pan.
            if mode == 'undecided' then
                if scale_diff >= 0.008 then
                    mode = 'zoom'
                elseif pan_dist >= 8.0 and pan_dist > (scale_diff * 400.0) then
                    mode = 'pan'
                    hl.config({ cursor = { zoom_detached_camera = false, zoom_rigid = true } })
                end
            end

            if mode == 'zoom' then
                if scale > 0 then
                    local z = math.max(1.0, math.min(max_z, start_z * scale))
                    if math.abs(z - _G.reel_zoom_target) >= 0.002 then
                        _G.reel_zoom_to(z, pinch_half_life)
                    end
                end
            elseif mode == 'pan' then
                if dx ~= 0 or dy ~= 0 then
                    local p = hl.get_cursor_pos()
                    if p and p.x and p.y then
                        hl.dispatch(hl.dsp.cursor.move({
                            x = p.x + dx,
                            y = p.y + dy
                        }))
                    end
                end
            end
        end,
        finish = function(ev)
            _G.reel_zoom_settle()
            mode = 'undecided'
        end,
        ['end'] = function(ev)
            _G.reel_zoom_settle()
            mode = 'undecided'
        end
    }
end

hl.gesture({ fingers = 2, direction = 'pinch', action = _G.reel_zoom_handler() })
_G.reel_zoom_apply(1.0)
`

// recordingZoomLua builds the per-take controller with the take's depth and
// camera mode baked in.
func recordingZoomLua(paths platform.Paths, maxZoom float64, follow, push bool) string {
	maxZ := platform.Clamp(maxZoom, 1.1, 4.0)
	return strings.NewReplacer(
		"__MAX_Z__", fmt.Sprintf("%.2f", maxZ),
		"__FOLLOW__", strconv.FormatBool(follow),
		"__PUSH__", strconv.FormatBool(push),
		"__MIRROR__", zoomLuaPath(paths.ZoomFactor),
	).Replace(zoomLuaTemplate)
}

// clearZoomLua removes the per-take wheel binds and restores the user's scroll
// delay.
const clearZoomLua = `
if _G.reel_zoom_timer then
    _G.reel_zoom_timer:set_enabled(false)
    _G.reel_zoom_timer = nil
end
if _G.reel_wheel_binds then
    for _, bind in ipairs(_G.reel_wheel_binds) do
        if bind then bind:remove() end
    end
    _G.reel_wheel_binds = nil
end
if _G.reel_zoom_delay ~= nil then
    hl.config({ binds = { scroll_event_delay = _G.reel_zoom_delay } })
    _G.reel_zoom_delay = nil
end
_G.reel_wheel_zoom = nil
_G.reel_zoom_handler = nil
_G.reel_zoom_mirror = nil
_G.reel_zoom_current = nil
_G.reel_zoom_target = nil
_G.reel_zoom_velocity = nil
_G.reel_zoom_half_life = nil
_G.reel_zoom_stop = nil
_G.reel_zoom_apply = nil
_G.reel_zoom_tick = nil
_G.reel_zoom_sync = nil
_G.reel_zoom_start = nil
_G.reel_zoom_to = nil
_G.reel_zoom_step = nil
_G.reel_zoom_key_step = nil
_G.reel_zoom_toggle = nil
_G.reel_zoom_settle = nil
`

// EnableRecordingZoom activates manual zoom for recording: live tracking,
// touchpad pinch, and Ctrl+scroll wheel zoom. `follow` is true for monitor
// captures; `push` selects the stable detached monitor camera.
func (s *Service) EnableRecordingZoom(maxZoom float64, follow, push bool) {
	marker := filepath.Join(s.paths.Runtime, zoomMarker)

	// A marker from a take that crashed still points at Reel's gesture. Undo it
	// first so the probe sees the user's own binding rather than ours.
	if platform.PathExists(marker) {
		s.DisableRecordingZoom()
	}

	// Hyprland rejects a second gesture on the same fingers and direction, so a
	// user's pinch binding has to come off for the take. Remember that and put
	// it back when the take ends.
	hadPrior := unsetPinchGesture()

	zoomWriteMirror(s.paths, 1.0)
	if platform.RunOK("hyprctl", "eval", recordingZoomLua(s.paths, maxZoom, follow, push)) == nil {
		state := zoomMarkerOurs
		if hadPrior {
			state = zoomMarkerPrior
		}
		_ = os.WriteFile(marker, []byte(state), 0o644)
		return
	}
	// A failed eval may have registered the wheel binds before the error. Clean
	// up so the next take does not inherit half of the controller.
	_ = platform.RunOK("hyprctl", "eval", clearZoomLua)
	if hadPrior {
		restoreConfigGestures()
	}
}

// DisableRecordingZoom unsets touchpad pinch again, removes the per-take wheel
// binds, restores default cursor options, and returns the mirror to 1x.
func (s *Service) DisableRecordingZoom() {
	marker := filepath.Join(s.paths.Runtime, zoomMarker)
	if platform.PathExists(marker) {
		contents, _ := os.ReadFile(marker)
		_ = unsetPinchGesture()
		cleaned := platform.RunOK("hyprctl", "eval", clearZoomLua) == nil
		if !cleaned {
			s.logf("zoom: take cleanup failed")
		}
		if markerRestoresPrior(string(contents)) {
			restoreConfigGestures()
		}
		platform.RemoveQuiet(marker)
	}
	zoomWriteMirror(s.paths, 1.0)
	s.zoomResetCompositor()
}

// recordingZoomInstalled reports whether the per-take controller is installed.
func recordingZoomInstalled(paths platform.Paths) bool {
	return platform.PathExists(filepath.Join(paths.Runtime, zoomMarker))
}

// glideCompositorZoom asks the installed controller to ease toward target and
// returns false when there is no take controller.
func glideCompositorZoom(paths platform.Paths, target float64, slow bool) bool {
	if !recordingZoomInstalled(paths) || !platform.Finite(target) {
		return false
	}
	target = platform.Clamp(target, 1.0, 4.0)
	halfLife := "0.11"
	if slow {
		halfLife = "0.16"
	}
	lua := fmt.Sprintf("if _G.reel_zoom_to then _G.reel_zoom_to(%.3f, %s) end", target, halfLife)
	return platform.RunOK("hyprctl", "eval", lua) == nil
}

// stepCompositorZoom adds one step to the controller's target so rapid presses
// accumulate instead of restarting from the applied factor.
func stepCompositorZoom(paths platform.Paths, delta float64) bool {
	if !recordingZoomInstalled(paths) || !platform.Finite(delta) || math.Abs(delta) < 1e-9 {
		return false
	}
	lua := fmt.Sprintf("if _G.reel_zoom_key_step then _G.reel_zoom_key_step(%.3f) end", delta)
	return platform.RunOK("hyprctl", "eval", lua) == nil
}

// toggleCompositorZoom toggles the controller's target between 1x and factor.
func toggleCompositorZoom(paths platform.Paths, factor *float64) bool {
	if !recordingZoomInstalled(paths) {
		return false
	}
	factorText := "nil"
	if factor != nil && platform.Finite(*factor) && *factor > 1.05 {
		factorText = fmt.Sprintf("%.3f", platform.Clamp(*factor, 1.1, 4.0))
	}
	lua := fmt.Sprintf("if _G.reel_zoom_toggle then _G.reel_zoom_toggle(%s) end", factorText)
	return platform.RunOK("hyprctl", "eval", lua) == nil
}

# Overlay and Drop

The overlay is a separate topmost layered window owned by the Go process. It is click-through except over a drawing or the state pill (see Drawing interactions) and it never moves the real pointer.

## Painting a frame

`overlay.New` starts one window thread with a 16 ms timer. `tick` reads the pointer, calls `advanceLocked`, and invalidates the window only when something visible changes. `paint` clears an `image.RGBA` frame, calls `renderOverlay`, and `present` copies the pixels to a 32-bit top-down DIB and sends it with `UpdateLayeredWindow(..., ULW_ALPHA)`.

The DIB is premultiplied BGRA. The renderer writes its pixels in that order, including the red and blue swap expected by the byte layout, so presenting needs no separate channel conversion. The canvas covers the whole virtual screen, including every display.

`renderOverlay` draws in this order: shapes, trail, ripple, Drop. A frame is cleared first, so earlier drawings do not leave residue behind until the window invalidates again.

## Drawings

`Shape` records kind, geometry, label, colour, width, the straight-arrow flag, timing, and whether it expires. `ApplyDraw` fills it from the mapped screen arguments. Every draw verb in the reference reaches the overlay: `box`, `highlight`, `circle`, `ellipse`, `line`, `arrow`, `stroke`, `pen`, `marker`, `step`, `label`, `text`, `card`, `answer`, `erase`, `clear`, and the element forms `el_box` through `el_answer`.

`overlayArgs` in `desktop/internal/server/framemap.go` (described in [request flow](request-flow.md)) does the frame conversion. For `stroke` it maps the point list. For `pen` and `marker` it adds the relative moves onto the start point, then maps the resulting path. `step`, `card`, `answer` and the rectangle `erase` map like the older verbs. An `el_*` line carries the element's frame-pixel rectangle; that rectangle is mapped and passed on as `element`, and the frame's display or capture region goes in `bounds` so `el_arrow` can pick a side that is on screen.

| Property | Value |
|---|---|
| Stroke-in | 450 ms, ease-out cubic |
| Ink pacing | linear; path length / speed, held between 0.2 and 6 s |
| Default ink speed | `stroke` 1400, `pen` 700, `marker` 900 (px/s); `speed` overrides |
| Marker | width 16 by default, 38% opacity, no glow |
| Step badge | 26 px disc; 0.6 → 1.08 → 1 pop during its 450 ms stroke-in |
| Fade in | 150 ms |
| Lifetime | 6 s after the stroke-in, unless `keep` is set; an `answer` card stays until removed |
| Fade out | 800 ms |
| Arrow bend | `min(distance * 0.2, 80)` |
| Arrowhead | appears after 80% progress; size `11 + width * 1.6` |

Outlines are flattened to points, then trimmed by arc length for the stroke-in. `render_windows.go` uses `golang.org/x/image/vector` for antialiased fills. A stroke is the union of a quad for each segment and a round disc at each vertex. The reference's blurred glow is approximated with several wider translucent strokes, then a dark halo and the ink stroke. Text and labels use the installed Segoe UI Semibold font through `opentype`.

Labels use the same pill metrics as `DrawMetrics.labelRect`: the text width plus padding for the F mark, a capsule outline, a shadow, and the mark plus semibold text. Shape-label anchors follow the reference's side, tail, or below placement; `point_at` puts its label below the point and `step` puts its label to the left of the badge, or to the right when the left side has no room.

### Ink, cards, and step badges

`stroke`, `pen`, and `marker` keep their path in `Shape.Pts`. The path is smoothed with the reference's Catmull-Rom cubic (one per segment, tension 1/6) in `draw_geometry.go` and then trimmed by arc length. Their progress is linear, unlike the shapes' ease-out. The step badge draws a shadow, the coloured disc, a white ring, the bold number, and the optional label pill. `step` and `answer` also carry the `n` and `text` arguments the parser writes for them.

`card` and `answer` are drawn by `draw_cards_windows.go` as a light Freefall surface: a rounded white card with a soft shadow, an accent bar on notes, the F mark and "Freefall" in the header, and wrapped body text. A note wraps at 224 px, is between 120 and 280 px wide, and is text height plus 42 px. An answer is 380 px wide, capped at 420 px tall, and understands the reference's markdown subset: headings, paragraphs, bullets, numbered items, code fences, and rules. Inline bold and code markers are stripped rather than styled. Answer headers paint the same Copy pill and close disc as the reference, but they are not clickable yet.

Cards placed from a point or an element get the dashed leader the reference draws toward their target. A free `answer` sits in the top-right corner of the overlay area (16 px margin, 40 px top inset). Element forms use the same placements as `DrawGeometry.placeOnElement`: box and highlight grow 4 px, ellipse 10 by 8, circle by the diagonal plus 4, an arrow comes in from a free corner, a step pins to the element's left edge, a label sits just below it, and a card attaches to its right.

`erase @id` removes the drawing with that name. A redrawn `@id` replaces the old one. `erase X Y W H` removes every drawing whose placement rectangle (grown by 2 px) touches the rectangle, or whose anchor is inside it. Both paths live in `applyErase`.

## Drawing interactions

The overlay is click-through everywhere except over a drawing. `interact_windows.go` ports `DrawHitTest`: the pointer is tested topmost first, the empty interior of a box passes through, and the hit band around a stroke is `max(12, width + 8)` wide. Labels, step badges and text count as solids; a note card is click-through and an answer card is a full hit target. A drawing's close button is the 18 px disc at the corner `DrawMetrics.closeRect` names, drawn only while that drawing is hovered (`Shape.uid` is the hover key).

`WM_NCHITTEST` returns `HTCLIENT` only when the pointer hits one of those and `HTTRANSPARENT` everywhere else; `WS_EX_TRANSPARENT` was removed so the hit test can run. `WM_LBUTTONDOWN` on a shape, its close button or an answer card removes it. The window still never activates (`WS_EX_NOACTIVATE` plus `MA_NOACTIVATE`). `Overlay.SetOnDismiss` passes the removed shape's `@id` (none when unnamed) to the server, which records the same planner note a client `draw.event` would leave: "The user dismissed ... Do not draw it again unless asked."

Still absent here: window and element tracking (a drawing does not follow its window or element when either moves), the context menu, and Esc to clear.

## Window coordinates

The overlay window's origin is the virtual screen's top-left, which is negative when a display sits left of or above the primary one. `paint` shifts its snapshot of the shapes and the Drop by `-originX/-originY` before rendering; the model keeps screen coordinates. `Shape.translated` knows that an arrow stores its head in `W,H` and an ink path in `Pts`, and `cursorModel.translated` copies the flight and ripple so the live model is not changed.

## Cursor artwork

The visible cursor is vector art, not a bitmap. `desktop/internal/overlay/cursor_art_windows.go` holds three closed contours traced from the supplied blue reference, scaled into the same 64×67 box the earlier sprite used: the silhouette (which includes the pale rim), the light-blue plate, and the deep inner fold. `closedCatmull` smooths them with the same Catmull-Rom cubic the ink uses. The anchors did not move: the top-left of the opaque body at `(18,20)` is the hotspot that lands on a target, and `(32.5,34.5)` is the pivot for tilt and swell.

`drawDrop` maps the paths through `dropPose`: scale and tilt about the body centre, then place the centre so the hotspot sits on `cursorModel.X/Y`. The gradients run through transformed axis points: the rim from `#E8F1FE` to `#C7DAFB`, the plate from `#2B80FD` to `#4697FF`, and the fold from `#0D5DF8` to `#0238C9`. `fillPolygonGradient` takes the rasterizer's per-pixel coverage as alpha, so the image keeps a clean antialiased edge at any angle. The shadow is deliberately very subtle: a 1.04× silhouette run through three box-blur passes (radius 2, gamma 0.8) at 30% opacity. The reference's heavy navy halo was dialled down on request. Nothing is embedded or resampled; every pose is drawn fresh. No `go:embed` cursor asset remains.

The cursor palette is used by the rest of the overlay: `defaultInkRGB` (`#2C80FC`) is the default ink and label colour, `cursorEffectRGB` (`#4A9BFF`) covers trails and ripples, `cursorOutlineRGB` (`#D0E1FC`) is the label rim, and `cursorShadowRGB` (`#111623`) is the halo and shadow colour. Explicit `color` arguments still override the default ink.

## Drop state

`cursorModel` holds position, velocity, tilt, scale, an optional `cursorFlight`, a hold deadline, and a ripple.

- With no flight it springs toward the real pointer plus `(24, 20)`, using `k = 120` and damping `2 * sqrt(k) * 0.72`.
- `FlyTo` builds an upward quadratic Bézier from `Flight.swift`. The control point is lifted by `min(distance * 0.22, 110)`. Duration is `distance / 900`, clamped to 0.55–1.2 s, with ease-in-out-cubic progress.
- In flight, the tangent sets tilt, capped at ±40°, and a small `sin(pi * u)` term sets the swell. The trail uses 12 samples at 22 ms intervals, shrinking and fading with age.
- On landing, a 600 ms ripple starts. Pointer actions hold for 1.6 s; `point_at` holds for 6 s. The spring then brings the Drop back to the pointer.

The Drop follows the SwiftUI reference's display-only behaviour. For pointer actions the server calls `actionTarget` on the mapped frame point and `Overlay.FlyTo` after the gate and before the wire command. The action still runs immediately. `point_at` starts its own flight from `ApplyDraw`; draw commands do not fly the Drop. Their outlines animate instead.

### State label and stop button

`sendLabel` also calls `Overlay.SetStateLabel`. The label pill under the Drop follows the reference's `LabelPill`: a state dot (`Waiting for you` and `Paused` amber, `Error` red, `Done` green, otherwise the cursor blue), the state word in semibold, and an 18 px stop button. A click in the stop button calls `Overlay.SetOnStop`, which the app wires to `Server.StopAll`. The state still comes only from the label the server sends; nothing emits Error/Done labels yet, and there is no listening pulse or confirm pill. The pointer tick also sets `StopHover` when the stop button is under the pointer and no drawing is hit, which draws its stronger hover disc.

## Files

- `desktop/internal/overlay/overlay_windows.go`: window, timer, state, and presentation.
- `desktop/internal/overlay/cursor.go`: spring, flight math, and trail.
- `desktop/internal/overlay/render_windows.go`: vector ink, shapes, labels, trails, and ripples.
- `desktop/internal/overlay/shape.go`: the drawing record, its bounds, anchor, and window translation.
- `desktop/internal/overlay/draw_geometry.go`: ink duration, smoothing, element placement, and card placement.
- `desktop/internal/overlay/draw_cards_windows.go`: ink, marker and step rendering, note and answer cards, connectors.
- `desktop/internal/overlay/draw_test.go`: draw-verb placement, erase, timing, translation, and render tests.
- `desktop/internal/overlay/interact_windows.go`: hit test, close button, dismiss callbacks, and state-pill stop hit.
- `desktop/internal/overlay/interact_windows_test.go`: hit bands, hover close, dismiss, and card targets.
- `desktop/internal/overlay/state_pill_windows.go`: the label pill, state dot and stop button.
- `desktop/internal/overlay/cursor_art_windows.go`: the traced contours, pose, gradient fills, and blurred shadow that draw the blue Drop.
- `desktop/internal/overlay/cursor_art_windows_test.go`, `cursor_test.go`, and `overlay_windows_test.go`: cursor art, motion, and window tests.

## Known gaps

Window and element tracking, the answer card's Copy and close glyphs, Drop state glyphs, speech bubbles, reduced motion, and the confirm pill are still absent. Free answers use the whole overlay's top-right corner rather than the display holding the pointer. See [desktop/PARITY.md](../desktop/PARITY.md) for the complete list.

The vector cursor recreates the reference's gradient, rim, and blurred shadow; its contour comes from the reference image, so the shapes match but the blur is approximate. Shapes and label pills still approximate the reference's Gaussian glow with stacked translucent strokes; those effects use the cursor's blue palette.

//! Captured pixels to the frame that is sent, pure: D3D11 readback rows to a
//! packed BGRA image, the full-screen crop, the Private-mode composite (only
//! the target's own window captures on black, nothing else), downscaling,
//! and the 24-bit BGR rows the JPEG encoder takes.

use std::time::{Duration, Instant};

/// Packed 8-bit BGRA, `width * 4` bytes per row.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Bgra {
    pub width: u32,
    pub height: u32,
    pub data: Vec<u8>,
}

/// Limit the longer edge before encoding, the macOS capture's `maxEdge`
/// default. A second resize by the model can put its pixel coordinates in a
/// different space than the sent frame, and the brain refuses frames over 16 MP.
pub const MAX_EDGE: u32 = 1280;

/// Resend an unchanged frame this often so the brain never works from a stale
/// view (the macOS capture's heartbeat).
pub const HEARTBEAT: Duration = Duration::from_secs(1);

/// Change gating and its heartbeat, ported from the macOS `FrameGate` and
/// `Capture.swift`: a dense 256 x 160 luma grid per frame (one point every
/// ~5 px of a 1280 px frame) and a frame counts as changed when any point
/// moves by more than `threshold`.
///
/// `observe` returns None when the frame must not be sent. A changed frame
/// returns its changed rect `[x, y, w, h]` in frame pixels; a heartbeat returns
/// an empty rect (the same picture, nothing to re-check).
pub struct ChangeGate {
    threshold: u8,
    last: Option<Vec<u8>>,
    size: (u32, u32),
    last_sent: Option<Instant>,
}

impl Default for ChangeGate {
    fn default() -> Self {
        Self::new(6)
    }
}

impl ChangeGate {
    pub const COLS: usize = 256;
    pub const ROWS: usize = 160;

    pub fn new(threshold: u8) -> Self {
        ChangeGate {
            threshold,
            last: None,
            size: (0, 0),
            last_sent: None,
        }
    }

    /// Sample a luma grid from BGRA pixels, at cell centres.
    pub fn grid(img: &Bgra) -> Vec<u8> {
        let (w, h) = (img.width as usize, img.height as usize);
        let mut out = vec![0u8; Self::COLS * Self::ROWS];
        if w == 0 || h == 0 {
            return out;
        }
        for r in 0..Self::ROWS {
            let y = ((r * h + h / 2) / Self::ROWS).min(h - 1);
            for c in 0..Self::COLS {
                let x = ((c * w + w / 2) / Self::COLS).min(w - 1);
                let o = (y * w + x) * 4;
                let b = img.data[o] as u32;
                let g = img.data[o + 1] as u32;
                let r_ = img.data[o + 2] as u32;
                out[r * Self::COLS + c] = ((b * 29 + g * 150 + r_ * 77) >> 8) as u8;
            }
        }
        out
    }

    /// The changed rect `[x, y, w, h]` when the grid differs enough from the
    /// last one sent, nil when unchanged. The first frame, or a new frame size,
    /// is the whole frame. The baseline is kept on an unchanged grid so small
    /// updates accumulate instead of disappearing into a heartbeat.
    pub fn feed(&mut self, grid: &[u8], width: u32, height: u32) -> Option<Vec<i64>> {
        let first = self
            .last
            .as_ref()
            .is_none_or(|p| p.len() != grid.len() || self.size != (width, height));
        if first {
            self.last = Some(grid.to_vec());
            self.size = (width, height);
            return Some(vec![0, 0, width as i64, height as i64]);
        }
        let prev = self.last.as_ref().unwrap();
        let (mut min_c, mut min_r) = (usize::MAX, usize::MAX);
        let (mut max_c, mut max_r) = (0usize, 0usize);
        let mut any = false;
        for i in 0..grid.len() {
            if grid[i].abs_diff(prev[i]) > self.threshold {
                let r = i / Self::COLS;
                let c = i % Self::COLS;
                min_c = min_c.min(c);
                max_c = max_c.max(c);
                min_r = min_r.min(r);
                max_r = max_r.max(r);
                any = true;
            }
        }
        if !any {
            return None;
        }
        self.last = Some(grid.to_vec());
        self.size = (width, height);
        let cw = width as f64 / Self::COLS as f64;
        let rh = height as f64 / Self::ROWS as f64;
        let x = (min_c as f64 * cw) as i64;
        let y = (min_r as f64 * rh) as i64;
        Some(vec![
            x,
            y,
            ((max_c + 1) as f64 * cw) as i64 - x,
            ((max_r + 1) as f64 * rh) as i64 - y,
        ])
    }

    /// Feed a frame; Some(rect) says send it (an empty rect is a heartbeat),
    /// None says the frame is unchanged and no heartbeat is due.
    pub fn observe(&mut self, img: &Bgra, now: Instant) -> Option<Vec<i64>> {
        let changed = self.feed(&Self::grid(img), img.width, img.height);
        let heartbeat = self
            .last_sent
            .is_none_or(|t| now.saturating_duration_since(t) >= HEARTBEAT);
        if changed.is_none() && !heartbeat {
            return None;
        }
        self.last_sent = Some(now);
        Some(changed.unwrap_or_default())
    }
}

/// Scale down until neither edge is over `max_edge` (box filter, aspect kept).
pub fn fit(src: Bgra, max_edge: u32) -> Bgra {
    let edge = max_edge.max(1);
    if src.height <= src.width.max(edge) || src.width == 0 {
        return downscale(src, edge);
    }
    // Fix the height directly. A narrow crop may already be one pixel wide.
    let width = ((src.width as u64 * edge as u64) / src.height as u64).max(1) as u32;
    resize(src, width, edge)
}

/// Whether a captured frame's content size has pixels to read. Windows
/// Graphics Capture sends 0x0 (or negative) sizes while a window is
/// minimized or being resized; such a frame is skipped.
pub fn has_pixels(width: i32, height: i32) -> bool {
    width > 0 && height > 0
}

impl Bgra {
    pub fn black(width: u32, height: u32) -> Bgra {
        let mut data = vec![0u8; width as usize * height as usize * 4];
        for px in data.chunks_exact_mut(4) {
            px[3] = 255;
        }
        Bgra { width, height, data }
    }

    /// Rows of a mapped staging texture (`row_pitch` bytes apart, padded).
    pub fn from_rows(width: u32, height: u32, row_pitch: usize, src: &[u8]) -> Result<Bgra, String> {
        let row = width as usize * 4;
        if row_pitch < row || src.len() < row_pitch * (height as usize).saturating_sub(1) + row {
            return Err("capture: short texture readback".into());
        }
        let mut data = Vec::with_capacity(row * height as usize);
        for y in 0..height as usize {
            data.extend_from_slice(&src[y * row_pitch..y * row_pitch + row]);
        }
        Ok(Bgra { width, height, data })
    }

    fn px(&self, x: u32, y: u32) -> &[u8] {
        let i = (y as usize * self.width as usize + x as usize) * 4;
        &self.data[i..i + 4]
    }
}

fn clamp_rect(r: [f64; 4], w: u32, h: u32) -> Option<[u32; 4]> {
    let x0 = r[0].floor().max(0.0) as i64;
    let y0 = r[1].floor().max(0.0) as i64;
    let x1 = ((r[0] + r[2]).ceil() as i64).min(w as i64);
    let y1 = ((r[1] + r[3]).ceil() as i64).min(h as i64);
    (x1 > x0 && y1 > y0).then_some([x0 as u32, y0 as u32, (x1 - x0) as u32, (y1 - y0) as u32])
}

/// The part of `src` (whose top-left pixel is at global `origin`) inside
/// `region` (global pixels).
pub fn crop(src: &Bgra, origin: [f64; 2], region: [f64; 4]) -> Result<Bgra, String> {
    let local = [region[0] - origin[0], region[1] - origin[1], region[2], region[3]];
    let [x, y, w, h] = clamp_rect(local, src.width, src.height).ok_or("capture: region outside the display")?;
    let mut data = Vec::with_capacity(w as usize * h as usize * 4);
    for row in y..y + h {
        let start = (row as usize * src.width as usize + x as usize) * 4;
        data.extend_from_slice(&src.data[start..start + w as usize * 4]);
    }
    Ok(Bgra {
        width: w,
        height: h,
        data,
    })
}

/// One captured window of the target: its pixels and where they sit
/// (global pixels, top-left), and the parts of it the plan keeps.
pub struct Layer<'a> {
    pub image: &'a Bgra,
    pub origin: [f64; 2],
    pub keep: [f64; 4],
}

/// Private mode: a black frame of `region`, with each layer's own pixels
/// painted inside its `keep` rect, bottom layer first. Pixels from anything
/// but these per-window captures never enter it.
pub fn composite(region: [f64; 4], layers: &[Layer]) -> Bgra {
    let w = region[2].round().max(1.0) as u32;
    let h = region[3].round().max(1.0) as u32;
    let mut out = Bgra::black(w, h);
    for l in layers {
        let local = [l.keep[0] - region[0], l.keep[1] - region[1], l.keep[2], l.keep[3]];
        let Some([x, y, kw, kh]) = clamp_rect(local, w, h) else {
            continue;
        };
        // Find contiguous source columns, then reuse each span across rows.
        let src_x = |ox: u32| region[0] + ox as f64 - l.origin[0];
        let mut ox = x;
        while ox < x + kw {
            let gx = src_x(ox);
            if !(0.0..l.image.width as f64).contains(&gx) {
                ox += 1;
                continue;
            }
            let sx = gx as u32;
            // Usually one run. With fractional origins the global-to-window
            // calculation can repeat or skip a column at a rounding boundary.
            let limit = (x + kw - ox).min(l.image.width - sx);
            let len = (1..limit).find(|&i| src_x(ox + i) as u32 != sx + i).unwrap_or(limit);
            let bytes = len as usize * 4;
            for oy in y..y + kh {
                let gy = region[1] + oy as f64 - l.origin[1];
                if !(0.0..l.image.height as f64).contains(&gy) {
                    continue;
                }
                let s = (gy as usize * l.image.width as usize + sx as usize) * 4;
                let d = (oy as usize * w as usize + ox as usize) * 4;
                let src = &l.image.data[s..s + bytes];
                let dst = &mut out.data[d..d + bytes];
                for (to, from) in dst.chunks_exact_mut(4).zip(src.chunks_exact(4)) {
                    to[..3].copy_from_slice(&from[..3]); // keep the frame opaque
                }
            }
            ox += len;
        }
    }
    out
}

/// Scale down to at most `max_width` wide (box filter), keeping the aspect.
pub fn downscale(src: Bgra, max_width: u32) -> Bgra {
    if src.width <= max_width {
        return src;
    }
    let w = max_width;
    let h = ((src.height as u64 * w as u64) / src.width as u64).max(1) as u32;
    resize(src, w, h)
}

fn resize(src: Bgra, w: u32, h: u32) -> Bgra {
    let mut data = vec![0u8; w as usize * h as usize * 4];
    for y in 0..h {
        let y0 = y as u64 * src.height as u64 / h as u64;
        let y1 = ((y as u64 + 1) * src.height as u64 / h as u64).max(y0 + 1);
        for x in 0..w {
            let x0 = x as u64 * src.width as u64 / w as u64;
            let x1 = ((x as u64 + 1) * src.width as u64 / w as u64).max(x0 + 1);
            let mut acc = [0u64; 4];
            for sy in y0..y1 {
                for sx in x0..x1 {
                    let p = src.px(sx as u32, sy as u32);
                    for c in 0..4 {
                        acc[c] += p[c] as u64;
                    }
                }
            }
            let n = (y1 - y0) * (x1 - x0);
            let i = (y as usize * w as usize + x as usize) * 4;
            for c in 0..4 {
                data[i + c] = (acc[c] / n) as u8;
            }
        }
    }
    Bgra {
        width: w,
        height: h,
        data,
    }
}

/// 24-bit BGR rows (GUID_WICPixelFormat24bppBGR), each padded to 4 bytes.
/// Returns the stride and the buffer.
pub fn to_bgr24(src: &Bgra) -> (u32, Vec<u8>) {
    let stride = (src.width as usize * 3).div_ceil(4) * 4;
    let mut out = vec![0u8; stride * src.height as usize];
    for y in 0..src.height as usize {
        for x in 0..src.width as usize {
            let s = (y * src.width as usize + x) * 4;
            let d = y * stride + x * 3;
            out[d..d + 3].copy_from_slice(&src.data[s..s + 3]);
        }
    }
    (stride as u32, out)
}

/// Why Windows.Graphics.Capture cannot start, or None when it can (public
/// #1266, from public #1013). `session`: this process's Windows session id;
/// `supported`: what `GraphicsCaptureSession::IsSupported` returned. The
/// check's own error is kept: it used to read as "not supported", which on
/// Windows 11 sent people looking at their Windows version. Session 0 (an
/// SSH or service logon) has no desktop to capture.
pub fn capture_unavailable(session: Option<u32>, supported: Result<bool, String>) -> Option<String> {
    if session == Some(0) {
        return Some(
            "capture: this process runs in Windows session 0 (an SSH or service logon), which has no desktop \
             to capture. Run eddy-windows from a signed-in desktop session, or use --fake"
                .into(),
        );
    }
    match supported {
        Ok(true) => None,
        Ok(false) => Some(
            "capture: Windows says screen capture (Windows.Graphics.Capture) is not available in this session. \
             It needs Windows 10 1903 or later and a desktop with a display driver: a remote, virtual or \
             locked-down session (no GPU or Basic Display Adapter only, capture blocked by policy) can turn it \
             off. Run eddy-windows from the signed-in desktop of this PC, or use --fake to check the rest"
                .into(),
        ),
        Err(e) => Some(format!(
            "capture: the Windows.Graphics.Capture check failed: {e}. Run eddy-windows from the signed-in \
             desktop of this PC, and include this line if you report it"
        )),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn capture_in_session_zero_names_the_session_not_the_windows_version() {
        let why = capture_unavailable(Some(0), Err("the specified service is not installed".into())).unwrap();
        assert!(why.contains("session 0"), "{why}");
        assert!(!why.contains("1903"), "{why}");
    }

    #[test]
    fn capture_reports_the_real_error_and_what_to_try() {
        assert_eq!(capture_unavailable(Some(7), Ok(true)), None);
        assert_eq!(capture_unavailable(None, Ok(true)), None);
        let off = capture_unavailable(Some(7), Ok(false)).unwrap();
        assert!(
            off.contains("not available in this session") && off.contains("--fake"),
            "{off}"
        );
        let why = capture_unavailable(Some(7), Err("Class not registered (0x80040154)".into())).unwrap();
        assert!(
            why.contains("0x80040154") && why.contains("check failed") && !why.contains("1903"),
            "{why}"
        );
        // A session id that cannot be read does not count as session 0.
        assert!(capture_unavailable(None, Ok(false)).unwrap().contains("not available"));
    }

    #[test]
    fn empty_capture_frames_have_no_pixels() {
        assert!(!has_pixels(0, 720));
        assert!(!has_pixels(1280, 0));
        assert!(!has_pixels(-1, -1));
        assert!(has_pixels(1280, 720));
    }

    #[test]
    fn fit_caps_the_longer_edge_at_the_macos_default() {
        // 1280 px, not 1920: the macOS app's maxEdge default.
        for ((w, h), want) in [
            ((2160, 3840), (720, 1280)),
            ((1600, 2560), (800, 1280)),
            ((1920, 2880), (853, 1280)),
            ((1, 2160), (1, 1280)),
            ((2, 4096), (1, 1280)),
            ((1001, 3000), (427, 1280)),
        ] {
            let out = fit(Bgra::black(w, h), MAX_EDGE);
            assert_eq!((out.width, out.height), want, "{w}x{h}");
        }
        for ((w, h), want) in [
            ((3840, 2160), (1280, 720)),
            ((3440, 1440), (1280, 535)),
            ((1920, 1080), (1280, 720)),
            ((1280, 720), (1280, 720)),
            ((1080, 1920), (720, 1280)),
        ] {
            let out = fit(Bgra::black(w, h), MAX_EDGE);
            assert_eq!((out.width, out.height), want, "{w}x{h}");
        }
    }

    #[test]
    fn fit_averages_rows_even_when_the_width_cannot_shrink() {
        let mut strip = Bgra::black(1, 4);
        for (i, px) in strip.data.chunks_exact_mut(4).enumerate() {
            px[0] = 20 * i as u8;
        }
        let out = fit(strip, 2);
        assert_eq!((out.width, out.height), (1, 2));
        assert_eq!(out.data, [10, 0, 0, 255, 50, 0, 0, 255]);
    }

    #[test]
    fn fit_keeps_both_edges_within_the_cap_and_the_aspect() {
        for w in 1..=40 {
            for h in 1..=40 {
                let src = Bgra::black(w, h);
                let out = fit(src.clone(), 16);
                let got = format!("{w}x{h} -> {}x{}", out.width, out.height);
                if w.max(h) <= 16 {
                    assert_eq!(out, src, "{got}");
                    continue;
                }
                if h <= w {
                    assert_eq!(out, downscale(src, 16), "{got}");
                }
                assert_eq!(out.width.max(out.height), 16, "{got}");
                assert!(out.width.min(out.height) >= 1, "{got}");
                let skew = (out.width * h).abs_diff(out.height * w);
                assert!(skew <= w.max(h), "{got}");
            }
        }
    }

    /// Frame pixel -> global point, the way the session maps a click on
    /// the frame it sent (`Mapping` in the core).
    fn click(region: [f64; 4], out: &Bgra, px: i64, py: i64) -> (f64, f64) {
        eddy_client_core::plan::Mapping {
            region,
            frame: [out.width, out.height],
        }
        .to_global(px, py)
        .unwrap()
    }

    #[test]
    fn clicks_on_a_fitted_portrait_frame_land_on_both_axes() {
        // A 2160x3840 portrait monitor to the right of a 1920-wide one.
        let region = [1920.0, 0.0, 2160.0, 3840.0];
        let out = fit(Bgra::black(2160, 3840), MAX_EDGE);
        assert_eq!((out.width, out.height), (720, 1280));
        // Each frame pixel covers 3x3 screen pixels; its centre is +1.5.
        assert_eq!(click(region, &out, 0, 0), (1921.5, 1.5));
        assert_eq!(click(region, &out, 360, 640), (1920.0 + 1081.5, 1921.5));
        assert_eq!(click(region, &out, 719, 1279), (1920.0 + 2158.5, 3838.5));
        // The bottom row of the frame reaches the bottom of the monitor,
        // and a point past the frame is refused rather than clamped.
        let map = eddy_client_core::plan::Mapping {
            region,
            frame: [out.width, out.height],
        };
        assert!(map.to_global(0, 1280).is_err());
        assert!(map.to_global(720, 0).is_err());
        // A narrow crop that does not divide evenly keeps each axis on
        // its own scale: the last pixel still lands inside the region.
        let region = [0.0, 0.0, 1001.0, 3000.0];
        let out = fit(Bgra::black(1001, 3000), MAX_EDGE);
        assert_eq!((out.width, out.height), (427, 1280));
        let (x, y) = click(region, &out, 426, 1279);
        assert!((999.0..1001.0).contains(&x) && (2998.0..3000.0).contains(&y), "{x},{y}");
    }

    #[test]
    fn clicks_on_a_landscape_frame_map_as_before() {
        let region = [0.0, 0.0, 3840.0, 2160.0];
        let out = fit(Bgra::black(3840, 2160), MAX_EDGE);
        assert_eq!(out, downscale(Bgra::black(3840, 2160), MAX_EDGE));
        assert_eq!((out.width, out.height), (1280, 720));
        assert_eq!(click(region, &out, 0, 0), (1.5, 1.5));
        assert_eq!(click(region, &out, 640, 360), (1921.5, 1081.5));
        assert_eq!(click(region, &out, 1279, 719), (3838.5, 2158.5));
        // A 1280x720 screen is sent as it is: one frame pixel per point.
        let region = [-1280.0, 0.0, 1280.0, 720.0];
        let out = fit(Bgra::black(1280, 720), MAX_EDGE);
        assert_eq!((out.width, out.height), (1280, 720));
        assert_eq!(click(region, &out, 100, 200), (-1280.0 + 100.5, 200.5));
    }

    fn solid(w: u32, h: u32, bgr: [u8; 3]) -> Bgra {
        let mut b = Bgra::black(w, h);
        for px in b.data.chunks_exact_mut(4) {
            px[..3].copy_from_slice(&bgr);
        }
        b
    }

    #[test]
    fn readback_strips_row_padding() {
        let mut rows = vec![0u8; 2 * 16];
        rows[..8].copy_from_slice(&[1, 2, 3, 4, 5, 6, 7, 8]);
        rows[16..24].copy_from_slice(&[9, 10, 11, 12, 13, 14, 15, 16]);
        let b = Bgra::from_rows(2, 2, 16, &rows).unwrap();
        assert_eq!(b.data, (1..=16).collect::<Vec<u8>>());
        assert!(Bgra::from_rows(2, 2, 4, &rows).is_err());
        assert!(Bgra::from_rows(2, 3, 16, &rows).is_err());
    }

    #[test]
    fn crop_takes_the_region_from_a_display_with_an_origin() {
        let mut d = solid(4, 2, [0, 0, 0]);
        let (x, y, width) = (3, 1, 4);
        d.data[(y * width + x) * 4] = 77; // pixel (3, 1)
        let c = crop(&d, [-4.0, 0.0], [-1.0, 1.0, 1.0, 1.0]).unwrap();
        assert_eq!((c.width, c.height, c.data[0]), (1, 1, 77));
        assert!(crop(&d, [0.0, 0.0], [10.0, 10.0, 5.0, 5.0]).is_err());
    }

    #[test]
    fn composite_holds_only_the_target_windows_on_black() {
        let red = solid(4, 4, [0, 0, 255]);
        let blue = solid(4, 4, [255, 0, 0]);
        // Region 10x6 at (100, 100). Red window at (101, 101), blue at (104, 102) on top of it.
        let layers = [
            Layer {
                image: &red,
                origin: [101.0, 101.0],
                keep: [101.0, 101.0, 4.0, 4.0],
            },
            Layer {
                image: &blue,
                origin: [104.0, 102.0],
                keep: [104.0, 102.0, 4.0, 4.0],
            },
        ];
        let out = composite([100.0, 100.0, 10.0, 6.0], &layers);
        let at = |x: usize, y: usize| out.data[(y * 10 + x) * 4..(y * 10 + x) * 4 + 3].to_vec();
        assert_eq!((out.width, out.height), (10, 6));
        assert_eq!(at(0, 0), vec![0, 0, 0], "padding is black");
        assert_eq!(at(1, 1), vec![0, 0, 255]);
        assert_eq!(at(4, 2), vec![255, 0, 0], "upper window wins");
        assert_eq!(at(9, 0), vec![0, 0, 0]);
        // A keep rect larger than the capture: the uncaptured part stays black.
        let small = solid(1, 1, [9, 9, 9]);
        let out = composite(
            [0.0, 0.0, 3.0, 1.0],
            &[Layer {
                image: &small,
                origin: [0.0, 0.0],
                keep: [0.0, 0.0, 3.0, 1.0],
            }],
        );
        assert_eq!(&out.data[..3], &[9, 9, 9]);
        assert_eq!(&out.data[4..7], &[0, 0, 0]);
    }

    #[test]
    fn composite_keeps_lower_pixels_outside_the_upper_capture() {
        let region = [-3.0, -1.0, 5.0, 3.0];
        let lower = solid(5, 3, [9, 7, 8]);
        let mut upper = solid(3, 2, [0, 7, 8]);
        for (i, pixel) in upper.data.chunks_exact_mut(4).enumerate() {
            pixel[0] = i as u8 + 1;
            pixel[3] = 0;
        }
        // The upper window's keep rect is larger than its captured pixels.
        let layers = [
            Layer {
                image: &lower,
                origin: [-3.0, -1.0],
                keep: region,
            },
            Layer {
                image: &upper,
                origin: [-2.0, -1.0],
                keep: region,
            },
        ];
        let out = composite(region, &layers);
        let expected = [9, 1, 2, 3, 9, 9, 4, 5, 6, 9, 9, 9, 9, 9, 9];
        let pixels: Vec<_> = expected.into_iter().flat_map(|blue| [blue, 7, 8, 255]).collect();
        assert_eq!(out.data, pixels);
    }

    #[test]
    fn composite_keeps_the_pixel_mapping_at_fractional_origins() {
        let mut image = solid(7, 1, [0, 0, 0]);
        for (i, pixel) in image.data.chunks_exact_mut(4).enumerate() {
            pixel[0] = i as u8 + 1;
        }
        let layer = Layer {
            image: &image,
            origin: [0.1, 0.0],
            keep: [1.1, 0.0, 5.0, 1.0],
        };
        // At x=4, (0.1 + 4) - 0.1 rounds just below 4, repeating column 3.
        let out = composite([0.1, 0.0, 7.0, 1.0], &[layer]);
        let blue: Vec<_> = out.data.chunks_exact(4).map(|p| p[0]).collect();
        assert_eq!(blue, [0, 2, 3, 4, 4, 6, 0]);
    }

    /// The per-pixel compositor `composite` replaced: one window lookup per
    /// pixel. The column runs must give the same bytes.
    fn composite_per_pixel(region: [f64; 4], layers: &[Layer]) -> Bgra {
        let w = region[2].round().max(1.0) as u32;
        let h = region[3].round().max(1.0) as u32;
        let mut out = Bgra::black(w, h);
        for l in layers {
            let local = [l.keep[0] - region[0], l.keep[1] - region[1], l.keep[2], l.keep[3]];
            let Some([x, y, kw, kh]) = clamp_rect(local, w, h) else {
                continue;
            };
            for oy in y..y + kh {
                for ox in x..x + kw {
                    let gx = region[0] + ox as f64 - l.origin[0];
                    let gy = region[1] + oy as f64 - l.origin[1];
                    if gx < 0.0 || gy < 0.0 || gx >= l.image.width as f64 || gy >= l.image.height as f64 {
                        continue;
                    }
                    let src = l.image.px(gx as u32, gy as u32);
                    let i = (oy as usize * w as usize + ox as usize) * 4;
                    out.data[i..i + 3].copy_from_slice(&src[..3]);
                }
            }
        }
        out
    }

    struct Rng(u64);

    impl Rng {
        fn next(&mut self) -> u64 {
            self.0 ^= self.0 << 13;
            self.0 ^= self.0 >> 7;
            self.0 ^= self.0 << 17;
            self.0
        }

        /// A whole number in [-span, span] plus a fraction. Region and
        /// origins share these fractions, so global-to-window positions land
        /// just below or above whole columns as often as they do on screen.
        fn coord(&mut self, span: u64) -> f64 {
            const FRACTIONS: [f64; 8] = [0.0, 0.0, 0.1, 0.2, 0.25, 0.3, 0.7, 0.9];
            let whole = (self.next() % (2 * span + 1)) as f64 - span as f64;
            whole + FRACTIONS[(self.next() % 8) as usize]
        }
    }

    #[test]
    fn composite_matches_the_per_pixel_mapping_on_random_layouts() {
        let mut r = Rng(0x9e37_79b9_7f4a_7c15);
        for _ in 0..2_000 {
            let region = [
                r.coord(50),
                r.coord(50),
                r.coord(30).abs() + 1.0,
                r.coord(20).abs() + 1.0,
            ];
            let images: Vec<Bgra> = (0..1 + r.next() % 3)
                .map(|_| {
                    let (w, h) = (1 + r.next() % 40, 1 + r.next() % 30);
                    let data = (0..w * h * 4).map(|_| r.next() as u8).collect();
                    Bgra {
                        width: w as u32,
                        height: h as u32,
                        data,
                    }
                })
                .collect();
            let layers: Vec<Layer> = images
                .iter()
                .map(|image| Layer {
                    image,
                    origin: [r.coord(60), r.coord(60)],
                    keep: [r.coord(60), r.coord(60), r.coord(45).abs(), r.coord(45).abs()],
                })
                .collect();
            assert_eq!(
                composite(region, &layers).data,
                composite_per_pixel(region, &layers).data,
                "region {region:?}"
            );
        }
    }

    #[test]
    fn downscale_keeps_aspect_and_averages() {
        let mut b = solid(4, 2, [0, 0, 0]);
        b.data[0] = 200; // (0,0) blue 200
        let d = downscale(b.clone(), 2);
        assert_eq!((d.width, d.height), (2, 1));
        assert_eq!(d.data[0], 50, "four pixels averaged");
        assert_eq!(downscale(b.clone(), 1920), b, "small frames untouched");
    }

    #[test]
    fn bgr24_rows_are_padded_to_four_bytes() {
        let (stride, buf) = to_bgr24(&solid(3, 2, [1, 2, 3]));
        assert_eq!(stride, 12);
        assert_eq!(&buf[..9], &[1, 2, 3, 1, 2, 3, 1, 2, 3]);
        assert_eq!(buf.len(), 24);
    }

    fn gray(w: u32, h: u32, v: u8) -> Bgra {
        let mut b = Bgra::black(w, h);
        for px in b.data.chunks_exact_mut(4) {
            px[0] = v;
            px[1] = v;
            px[2] = v;
        }
        b
    }

    #[test]
    fn change_gate_samples_luma_at_cell_centres() {
        assert_eq!((ChangeGate::COLS, ChangeGate::ROWS), (256, 160));
        // At 1280x720 the first grid point is frame pixel (2, 2).
        let mut img = Bgra::black(1280, 720);
        img.data[(2 * 1280 + 2) * 4] = 255; // blue
        let g = ChangeGate::grid(&img);
        assert_eq!(g[0], ((255u32 * 29) >> 8) as u8);
        assert_eq!(g[1], 0);
        // At 256x160 every grid point is one frame pixel.
        let mut small = Bgra::black(256, 160);
        small.data[(5 * 256 + 7) * 4 + 1] = 255; // green
        let g = ChangeGate::grid(&small);
        assert_eq!(g[5 * 256 + 7], ((255u32 * 150) >> 8) as u8);
        assert_eq!(g[5 * 256 + 8], 0);
    }

    #[test]
    fn change_gate_ignores_changes_at_the_threshold_and_keeps_small_ones() {
        let mut gate = ChangeGate::new(6);
        let black = gray(256, 160, 0);
        let t0 = Instant::now();
        assert_eq!(gate.observe(&black, t0), Some(vec![0, 0, 256, 160]));

        // A luma difference of exactly the threshold is not a change.
        let small = gray(256, 160, 6);
        assert_eq!(gate.observe(&small, t0 + Duration::from_millis(100)), None);
        // The baseline is still black, so the next step accumulates from 0.
        let changed = gray(256, 160, 8);
        assert_eq!(
            gate.observe(&changed, t0 + Duration::from_millis(200)),
            Some(vec![0, 0, 256, 160])
        );
        assert_eq!(gate.observe(&changed, t0 + Duration::from_millis(300)), None);
    }

    #[test]
    fn change_gate_returns_the_changed_rect_in_frame_pixels() {
        let mut gate = ChangeGate::new(6);
        let img = Bgra::black(1280, 720);
        let g0 = ChangeGate::grid(&img);
        assert_eq!(gate.feed(&g0, 1280, 720), Some(vec![0, 0, 1280, 720]));
        let mut g = g0.clone();
        g[20 * 256 + 10] = 255;
        g[25 * 256 + 20] = 255;
        // cell -> frame: x=col*5, y=row*4.5; the rect spans both corners.
        assert_eq!(gate.feed(&g, 1280, 720), Some(vec![50, 90, 55, 27]));
        assert_eq!(gate.feed(&g, 1280, 720), None);

        // A new frame size is a whole new frame, never a sliver of the old.
        let small = vec![0u8; 256 * 160];
        assert_eq!(gate.feed(&small, 256, 160), Some(vec![0, 0, 256, 160]));
    }

    #[test]
    fn change_gate_sends_a_heartbeat_after_a_second_of_no_change() {
        let mut gate = ChangeGate::default();
        let black = gray(256, 160, 0);
        let t = Instant::now();
        assert_eq!(gate.observe(&black, t), Some(vec![0, 0, 256, 160]));
        assert_eq!(gate.observe(&black, t + Duration::from_millis(999)), None);
        assert_eq!(gate.observe(&black, t + Duration::from_secs(1)), Some(vec![]));
        assert_eq!(gate.observe(&black, t + Duration::from_millis(1500)), None);

        // A changed frame restarts the heartbeat clock.
        let white = gray(256, 160, 255);
        let changed = gate.observe(&white, t + Duration::from_millis(1600)).unwrap();
        assert_eq!(changed, vec![0, 0, 256, 160]);
        assert_eq!(gate.observe(&white, t + Duration::from_millis(2000)), None);
        assert_eq!(gate.observe(&white, t + Duration::from_millis(2600)), Some(vec![]));
    }
}

//! Screen-frame change gating and heartbeat, shared by the Rust clients.
//!
//! Ported from the macOS `FrameGate` and `Capture.swift`: a dense 256 x 160
//! luma sample grid per frame (one point every ~5 px of a 1280 px frame), a
//! frame counts as changed when any point moves by more than the threshold,
//! and an unchanged frame is resent once a second as a heartbeat.

use std::time::{Duration, Instant};

pub const GRID_COLS: usize = 256;
pub const GRID_ROWS: usize = 160;
pub const DEFAULT_THRESHOLD: u8 = 6;
/// Resend an unchanged frame this often so the brain never works from a stale
/// view (the macOS capture's heartbeat).
pub const HEARTBEAT: Duration = Duration::from_secs(1);

/// Sample a GRID_COLS x GRID_ROWS luma grid at cell centres. `pixel` returns
/// `(red, green, blue)` for a frame pixel; the luma weights are the macOS
/// capture's.
pub fn luma_grid(width: u32, height: u32, pixel: impl Fn(usize, usize) -> (u8, u8, u8)) -> Vec<u8> {
    let (w, h) = (width as usize, height as usize);
    let mut out = vec![0u8; GRID_COLS * GRID_ROWS];
    if w == 0 || h == 0 {
        return out;
    }
    for r in 0..GRID_ROWS {
        let y = ((r * h + h / 2) / GRID_ROWS).min(h - 1);
        for c in 0..GRID_COLS {
            let x = ((c * w + w / 2) / GRID_COLS).min(w - 1);
            let (red, green, blue) = pixel(x, y);
            out[r * GRID_COLS + c] = ((blue as u32 * 29 + green as u32 * 150 + red as u32 * 77) >> 8) as u8;
        }
    }
    out
}

/// Change gating and its heartbeat.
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
        Self::new(DEFAULT_THRESHOLD)
    }
}

impl ChangeGate {
    pub fn new(threshold: u8) -> Self {
        ChangeGate {
            threshold,
            last: None,
            size: (0, 0),
            last_sent: None,
        }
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
                let r = i / GRID_COLS;
                let c = i % GRID_COLS;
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
        let cw = width as f64 / GRID_COLS as f64;
        let rh = height as f64 / GRID_ROWS as f64;
        let x = (min_c as f64 * cw) as i64;
        let y = (min_r as f64 * rh) as i64;
        Some(vec![
            x,
            y,
            ((max_c + 1) as f64 * cw) as i64 - x,
            ((max_r + 1) as f64 * rh) as i64 - y,
        ])
    }

    /// Feed a grid; Some(rect) says send it (an empty rect is a heartbeat),
    /// None says the frame is unchanged and no heartbeat is due.
    pub fn observe(&mut self, grid: &[u8], width: u32, height: u32, now: Instant) -> Option<Vec<i64>> {
        let changed = self.feed(grid, width, height);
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

#[cfg(test)]
mod tests {
    use super::*;

    fn black() -> Vec<u8> {
        vec![0u8; GRID_COLS * GRID_ROWS]
    }

    #[test]
    fn luma_grid_samples_cell_centres_and_weighs_rgb() {
        // At 1280x720 the first grid point is frame pixel (2, 2).
        let g = luma_grid(1280, 720, |x, y| if (x, y) == (2, 2) { (0, 0, 255) } else { (0, 0, 0) });
        assert_eq!(g[0], ((255u32 * 29) >> 8) as u8);
        assert_eq!(g[1], 0);
        // At 256x160 every grid point is one frame pixel.
        let g = luma_grid(256, 160, |x, y| if (x, y) == (7, 5) { (0, 255, 0) } else { (0, 0, 0) });
        assert_eq!(g[5 * GRID_COLS + 7], ((255u32 * 150) >> 8) as u8);
        assert_eq!(g[5 * GRID_COLS + 8], 0);
    }

    #[test]
    fn change_gate_ignores_changes_at_the_threshold_and_keeps_small_ones() {
        let mut gate = ChangeGate::new(6);
        let t0 = Instant::now();
        assert_eq!(gate.observe(&black(), 256, 160, t0), Some(vec![0, 0, 256, 160]));
        // A luma difference of exactly the threshold is not a change.
        let mut small = black();
        small[5 * GRID_COLS + 7] = 6;
        assert_eq!(gate.observe(&small, 256, 160, t0 + Duration::from_millis(100)), None);
        // The baseline is still black, so the next step accumulates from 0.
        let mut changed = black();
        changed[5 * GRID_COLS + 7] = 8;
        assert_eq!(
            gate.observe(&changed, 256, 160, t0 + Duration::from_millis(200)),
            Some(vec![7, 5, 1, 1])
        );
        assert_eq!(gate.observe(&changed, 256, 160, t0 + Duration::from_millis(300)), None);
    }

    #[test]
    fn change_gate_returns_the_changed_rect_in_frame_pixels() {
        let mut gate = ChangeGate::new(6);
        let g0 = black();
        assert_eq!(gate.feed(&g0, 1280, 720), Some(vec![0, 0, 1280, 720]));
        let mut g = g0.clone();
        g[20 * GRID_COLS + 10] = 255;
        g[25 * GRID_COLS + 20] = 255;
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
        let black = black();
        let t = Instant::now();
        assert_eq!(gate.observe(&black, 256, 160, t), Some(vec![0, 0, 256, 160]));
        assert_eq!(gate.observe(&black, 256, 160, t + Duration::from_millis(999)), None);
        assert_eq!(gate.observe(&black, 256, 160, t + Duration::from_secs(1)), Some(vec![]));
        assert_eq!(gate.observe(&black, 256, 160, t + Duration::from_millis(1500)), None);

        // A changed frame restarts the heartbeat clock.
        let white = vec![255u8; GRID_COLS * GRID_ROWS];
        let changed = gate.observe(&white, 256, 160, t + Duration::from_millis(1600)).unwrap();
        assert_eq!(changed, vec![0, 0, 256, 160]);
        assert_eq!(gate.observe(&white, 256, 160, t + Duration::from_millis(2000)), None);
        assert_eq!(
            gate.observe(&white, 256, 160, t + Duration::from_millis(2600)),
            Some(vec![])
        );
    }
}

//! The focused password field, read from UI Automation only for its bounds:
//! the Windows counterpart of the macOS SecureFieldMask's focused-field check.
//! A password field is blacked out of the frame before JPEG encoding; its
//! value is never read.

use windows::Win32::System::Com::{CLSCTX_INPROC_SERVER, CoCreateInstance};
use windows::Win32::UI::Accessibility::{CUIAutomation, IUIAutomation};

pub struct SecureFields {
    uia: Option<IUIAutomation>,
}

impl SecureFields {
    pub fn new() -> Self {
        // SAFETY: COM is initialized (MTA) by win::init on this thread.
        let uia = unsafe { CoCreateInstance(&CUIAutomation, None, CLSCTX_INPROC_SERVER) }.ok();
        SecureFields { uia }
    }

    /// The focused element's screen rect `[x, y, w, h]` when it is a password
    /// field. None when the focus is something else, there is no focus, or
    /// UI Automation cannot answer. Only `IsPassword` and the bounding
    /// rectangle are read, never a value.
    pub fn focused_password_rect(&self) -> Option<[f64; 4]> {
        let uia = self.uia.as_ref()?;
        // SAFETY: current (not cached) property reads on this thread's UIA client.
        unsafe {
            let focused = uia.GetFocusedElement().ok()?;
            if !focused.CurrentIsPassword().ok()?.as_bool() {
                return None;
            }
            let r = focused.CurrentBoundingRectangle().ok()?;
            let w = (r.right - r.left) as f64;
            let h = (r.bottom - r.top) as f64;
            (w > 0.0 && h > 0.0).then_some([r.left as f64, r.top as f64, w, h])
        }
    }
}

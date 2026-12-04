import { System } from "@wailsio/runtime";

// WebKitGTK aborts its web process when document.startViewTransition() runs
// while the page is not composited: the view transition switches compositing
// on, and the non-accelerated renderer has no graphics layer factory
// (WebKit/WebProcess/WebPage/CoordinatedGraphics/FrameRenderer.h). The window
// then freezes and goes blank. React Aria's toast queue and React Router call
// it, but only after checking that it exists, so on Linux it is removed and
// they update without the transition animation.
// Wails injects its environment before the page's scripts; the user agent
// covers it arriving late.
const isLinux = (): boolean => {
  try {
    if (System.IsLinux()) return true;
  } catch {
    // fall through to the user agent
  }
  const ua = String(navigator.userAgent || "");
  return /\bLinux\b/.test(ua) && !/\bAndroid\b/.test(ua);
};

if (isLinux() && typeof document !== "undefined" && "startViewTransition" in document) {
  delete (Document.prototype as { startViewTransition?: unknown }).startViewTransition;
  delete (document as { startViewTransition?: unknown }).startViewTransition;
}

export {};

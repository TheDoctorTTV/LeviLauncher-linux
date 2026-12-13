import { System } from "@wailsio/runtime";

/**
 * True where the launcher runs the Windows GDK build through Wine (macOS and
 * Linux). Use System.IsMac() only for macOS-specific chrome and wording.
 */
export const usesWine = (): boolean => System.IsMac() || System.IsLinux();

/**
 * True where the window keeps the desktop's own title bar (Linux): the
 * desktop draws the minimise, maximise and close buttons and moves the
 * window, so the app shows no window buttons and no drag area of its own.
 */
export const usesNativeTitleBar = (): boolean => System.IsLinux();

/** The id that makes the app's top bar a window drag area, where it is one. */
export const dragAreaId = (): string | undefined =>
  usesNativeTitleBar() ? undefined : "wails-draggable";

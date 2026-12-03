import { System } from "@wailsio/runtime";

/**
 * True where the launcher runs the Windows GDK build through Wine (macOS and
 * Linux). Use System.IsMac() only for macOS-specific chrome and wording.
 */
export const usesWine = (): boolean => System.IsMac() || System.IsLinux();

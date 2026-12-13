// File pickers for the whole frontend. Use these instead of Wails'
// Dialogs.OpenFile / Dialogs.SaveFile: on Linux they open the desktop's own
// picker through xdg-desktop-portal (KDE's on Plasma, COSMIC's on COSMIC,
// GTK's on GNOME), where Wails always draws its own GTK dialog.
import * as DialogService from "bindings/github.com/liteldev/LeviLauncher/internal/app/dialogservice";
import {
  OpenOptions,
  SaveOptions,
} from "bindings/github.com/liteldev/LeviLauncher/internal/filedialog/models";

export type FileFilter = { DisplayName: string; Pattern: string };

export type OpenFileOptions = {
  Title?: string;
  Directory?: string;
  CanChooseFiles?: boolean;
  /** Makes it a folder picker, as in Wails. */
  CanChooseDirectories?: boolean;
  CanCreateDirectories?: boolean;
  AllowsMultipleSelection?: boolean;
  ShowHiddenFiles?: boolean;
  Filters?: FileFilter[];
};

export type SaveFileOptions = {
  Title?: string;
  Directory?: string;
  Filename?: string;
  CanCreateDirectories?: boolean;
  ShowHiddenFiles?: boolean;
  Filters?: FileFilter[];
};

/** Returns the chosen paths; an empty list when the user cancelled. */
export async function OpenFile(options: OpenFileOptions): Promise<string[]> {
  return (await DialogService.OpenFile(new OpenOptions(options))) ?? [];
}

/** Returns the chosen path; "" when the user cancelled. */
export async function SaveFile(options: SaveFileOptions): Promise<string> {
  return (await DialogService.SaveFile(new SaveOptions(options))) ?? "";
}

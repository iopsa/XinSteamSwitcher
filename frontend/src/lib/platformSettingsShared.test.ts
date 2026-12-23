import { describe, expect, it } from "vitest";
import {
  ARG_OFFLINE,
  hasLaunchArgFlag,
  normalizeTrayMax,
  partialBackupWarning,
  withLaunchArgFlag,
} from "./platformSettingsShared";

describe("Steam offline launch argument", () => {
  it("uses Steam's offline launch flag", () => {
    expect(ARG_OFFLINE).toBe("-offline");
  });

  it("can be enabled and disabled without disturbing other launch arguments", () => {
    const enabled = withLaunchArgFlag("-silent -console", ARG_OFFLINE, true);
    expect(enabled).toBe("-silent -console -offline");
    expect(hasLaunchArgFlag(enabled, ARG_OFFLINE)).toBe(true);

    const disabled = withLaunchArgFlag(enabled, ARG_OFFLINE, false);
    expect(disabled).toBe("-silent -console");
    expect(hasLaunchArgFlag(disabled, ARG_OFFLINE)).toBe(false);
  });

  it("normalises duplicate and mixed-case offline flags", () => {
    expect(withLaunchArgFlag("-OFFLINE -silent -offline", ARG_OFFLINE, true)).toBe(
      "-silent -offline",
    );
  });
});

describe("normalizeTrayMax", () => {
  it("keeps in-range integers, including 0 (tray list off)", () => {
    expect(normalizeTrayMax(0, 3)).toBe(0);
    expect(normalizeTrayMax(3, 3)).toBe(3);
    expect(normalizeTrayMax(365, 3)).toBe(365);
  });

  it("clamps typed out-of-range and fractional values", () => {
    expect(normalizeTrayMax(-5, 3)).toBe(0);
    expect(normalizeTrayMax(9999, 3)).toBe(365);
    expect(normalizeTrayMax(2.9, 3)).toBe(2);
  });

  it("falls back to the last saved value for empty/invalid input", () => {
    expect(normalizeTrayMax(null, 7)).toBe(7);
    expect(normalizeTrayMax(Number.NaN, 7)).toBe(7);
    expect(normalizeTrayMax("", 7)).toBe(7);
    expect(normalizeTrayMax(undefined, 9999)).toBe(365);
  });
});

describe("partialBackupWarning", () => {
  it("is null for a clean backup/restore result", () => {
    expect(partialBackupWarning({})).toBeNull();
    expect(partialBackupWarning({ warning: "", skipped: [] })).toBeNull();
    expect(partialBackupWarning({ warning: "   " })).toBeNull();
    expect(partialBackupWarning(null)).toBeNull();
    expect(partialBackupWarning(undefined)).toBeNull();
  });

  it("carries the backend warning for a partial result", () => {
    expect(
      partialBackupWarning({
        warning: "Partial backup: 2 path(s) were skipped (symlink/junction or unreadable) and are not in the archive.",
        skipped: ["a", "b"],
      }),
    ).toEqual({
      warning: "Partial backup: 2 path(s) were skipped (symlink/junction or unreadable) and are not in the archive.",
      skippedCount: 2,
    });
  });

  it("still counts as partial when only skipped paths are reported", () => {
    expect(partialBackupWarning({ skipped: ["a"] })).toEqual({ warning: "", skippedCount: 1 });
  });
});

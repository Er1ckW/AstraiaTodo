import { colorScheme } from "nsh";

/** Signature Things 3 jewel-tone palette aligned with `clients/desktop/theme.go`. */
export const JEWEL = {
  blue: "#2E7CF6",
  gold: "#F5B700",
  coral: "#EE4B6A",
  teal: "#1AA6B7",
  green: "#2BB673",
  amber: "#E69900",
  dangerLight: "#E5484D",
  dangerDark: "#F26368",
} as const;

export interface AstraiaPalette {
  isDark: boolean;
  selectedRowBg: string;
  pillBg: string;
  tagPillBg: string;
  warnPillBg: string;
  blockedPillBg: string;
  expandCardBg: string;
  todayColBg: string;
  eventCardBg: string;
  eventPastBg: string;
  timeBlockCardBg: string;
  timeBlockPastBg: string;
  subEventCardBg: string;
  subPastBg: string;
  subAccent: string;
  dueActiveBg: string;
  dueOverdueBg: string;
  dueResolvedBg: string;
  pastColBg: string;
  pastTimeWash: string;
  dragPreviewBg: string;
  hourLine: string;
  halfHourLine: string;
  danger: string;
  warning: string;
}

export function usePalette(): AstraiaPalette {
  const dark = colorScheme() === "dark";
  return {
    isDark: dark,
    selectedRowBg: dark ? "#20324D" : "#EAF2FF",
    pillBg: dark ? "#232C3B" : "#EEF3FB",
    tagPillBg: dark ? "#1E3329" : "#EDF7F1",
    warnPillBg: dark ? "#382A14" : "#FFF4E5",
    blockedPillBg: dark ? "#3A1E22" : "#FFF1F2",
    expandCardBg: dark ? "#1E232B" : "#FAFBFC",
    todayColBg: dark ? "rgba(76, 150, 255, 0.05)" : "rgba(46, 124, 246, 0.03)",
    eventCardBg: dark ? "#361E26" : "#FFF2F5",
    eventPastBg: dark ? "#252023" : "#F6F2F3",
    timeBlockCardBg: dark ? "#1A3327" : "#ECF9F2",
    timeBlockPastBg: dark ? "#1E2521" : "#F2F5F3",
    subEventCardBg: dark ? "#202833" : "#EEF3F8",
    subPastBg: dark ? "#1D2026" : "#F5F6F8",
    subAccent: dark ? "#7EA3CC" : "#5B7FA6",
    dueActiveBg: dark ? "#2C2518" : "#FFFBF2",
    dueOverdueBg: dark ? "#3A1E22" : "#FFF1F2",
    dueResolvedBg: dark ? "#1E2229" : "#F5F6F8",
    pastColBg: dark ? "rgba(15, 23, 42, 0.24)" : "rgba(148, 163, 184, 0.055)",
    pastTimeWash: dark ? "rgba(15, 23, 42, 0.30)" : "rgba(148, 163, 184, 0.085)",
    dragPreviewBg: dark ? "rgba(76, 150, 255, 0.22)" : "rgba(46, 124, 246, 0.16)",
    hourLine: dark ? "#262C36" : "#ECEFF4",
    halfHourLine: dark ? "#20252E" : "#F4F6F9",
    danger: dark ? JEWEL.dangerDark : JEWEL.dangerLight,
    warning: dark ? JEWEL.gold : JEWEL.amber,
  };
}

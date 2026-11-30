import type { WatchTarget } from "../utils/watch.ts"

/** Who started a caffeinate session. */
export type Owner =
  | { kind: "latte" }
  /** The parent process of a session latte did not start. */
  | { kind: "app"; pid: number; name: string }
  /** The parent is launchd (PPID 1) or could not be read. */
  | { kind: "unknown" }

export interface CaffeinateInfo {
  pid: number
  flags: string
  startTime: Date
  duration: number | null
  remaining: number | null
  /** The process whose exit ends the session (caffeinate -w). */
  watching: WatchTarget | null
  owner: Owner
}

export type WatchResult =
  | { ok: true; target: WatchTarget }
  | { ok: false; error: string }

export type TuiResult =
  | { ok: true; info: CaffeinateInfo | null }
  | { ok: false; error: string }

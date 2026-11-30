import { Effect, Option } from "effect"
import { CaffeinateSpawnError, NoCaffeinateError, ProcessError } from "../errors/index.ts"
import { ProcessService } from "./Process.ts"
import type { CaffeinateInfo, Owner } from "../types/index.ts"
import { nameOf, parsePsTable, type ProcessEntry, type WatchTarget } from "../utils/watch.ts"

/** The argv[0] latte gives caffeinate, so `ps` shows which sessions are latte's. `pgrep -x caffeinate` still matches it. */
export const LATTE_ARGV0 = "latte/caffeinate"

export interface StartSpec {
  flags: string
  /** Seconds until caffeinate exits on its own (-t). */
  duration?: number
  /** caffeinate exits when this process exits (-w). */
  watch?: WatchTarget
}

export class CaffeinateService extends Effect.Service<CaffeinateService>()("CaffeinateService", {
  effect: Effect.gen(function* () {
    const proc = yield* ProcessService

    const commOf = (pid: number): Effect.Effect<string> =>
      proc.exec(["ps", "-o", "comm=", "-p", String(pid)]).pipe(
        Effect.map((out) => out.trim()),
        Effect.catchAll(() => Effect.succeed("")),
      )

    const ownerOf = (ppid: number): Effect.Effect<Owner> =>
      Effect.gen(function* () {
        if (ppid === 1) return { kind: "unknown" }
        const exe = yield* commOf(ppid)
        return exe ? { kind: "app", pid: ppid, name: nameOf(exe) } : { kind: "unknown" }
      })

    const detect = (): Effect.Effect<Option.Option<CaffeinateInfo>> =>
      Effect.gen(function* () {
        const pgrepOutput = yield* proc.exec(["pgrep", "-x", "caffeinate"]).pipe(
          Effect.catchAll(() => Effect.succeed("")),
        )

        const pids = pgrepOutput.split("\n").map((l) => l.trim()).filter((l) => /^\d+$/.test(l))
        if (pids.length === 0) return Option.none()

        const psOutput = yield* proc.exec(["ps", "-o", "pid=,ppid=,lstart=,args=", "-p", pids.join(",")]).pipe(
          Effect.catchAll(() => Effect.succeed("")),
        )

        const sessions = psOutput.split("\n").flatMap((line) => parsePsLine(line) ?? [])
        const session = sessions.find((s) => s.ours) ?? sessions[0]
        if (session === undefined) return Option.none()

        const { watchPid, ppid, ours, ...info } = session
        const owner: Owner = ours ? { kind: "latte" } : yield* ownerOf(ppid)
        if (watchPid === null) return Option.some({ ...info, watching: null, owner })

        const exe = yield* commOf(watchPid)
        const name = exe ? nameOf(exe) : `PID ${watchPid}`
        return Option.some({ ...info, watching: { pid: watchPid, name }, owner })
      })

    const processes = (): Effect.Effect<ProcessEntry[], ProcessError> =>
      proc.exec(["ps", "-axo", "pid=,ppid=,comm="]).pipe(Effect.map(parsePsTable))

    const start = ({ flags, duration, watch }: StartSpec): Effect.Effect<CaffeinateInfo, CaffeinateSpawnError> =>
      Effect.gen(function* () {
        const args = flags ? ["caffeinate", flags] : ["caffeinate"]
        if (watch !== undefined) {
          args.push("-w", String(watch.pid))
        }
        if (duration !== undefined) {
          args.push("-t", String(duration))
        }

        const pid = yield* proc.spawnDetached(args, LATTE_ARGV0).pipe(
          Effect.mapError((e) => new CaffeinateSpawnError({ message: "Failed to spawn caffeinate", cause: e })),
        )

        // Brief pause to let the process start, then detect to get full info
        yield* Effect.promise(() => new Promise((resolve) => setTimeout(resolve, 100)))

        const info = yield* detect()
        if (Option.isSome(info)) {
          return info.value
        }

        // Fallback: construct info from what we know
        return {
          pid,
          flags,
          startTime: new Date(),
          duration: duration ?? null,
          remaining: duration ?? null,
          watching: watch ?? null,
          owner: { kind: "latte" },
        }
      })

    const kill = (): Effect.Effect<void, NoCaffeinateError> =>
      proc.exec(["pkill", "-x", "caffeinate"]).pipe(
        Effect.map(() => undefined),
        Effect.catchAll(() => Effect.fail(new NoCaffeinateError())),
      )

    return { detect, start, kill, processes }
  }),
  dependencies: [ProcessService.Default],
}) {}

interface PsSession extends Omit<CaffeinateInfo, "watching" | "owner"> {
  ppid: number
  ours: boolean
  watchPid: number | null
}

/** `ps -o pid=,ppid=,lstart=,args=`, e.g. "  42     1 Mon Apr  6 10:00:00 2026 latte/caffeinate -is -t 1800". */
const PS_LINE = /^\s*(\d+)\s+(\d+)\s+(\S+\s+\S+\s+\d+\s+\d+:\d+:\d+\s+\d+)\s+(\S+)(.*)$/

function parsePsLine(line: string): PsSession | null {
  const match = line.match(PS_LINE)
  if (match === null) return null
  const [, pid, ppid, lstart, argv0, rest = ""] = match
  const startTime = new Date(lstart!)

  const flags = rest.match(/^\s+(-[dimsu]+)/)?.[1] ?? ""
  const durationMatch = rest.match(/-t\s+(\d+)/)
  const duration = durationMatch ? parseInt(durationMatch[1]!, 10) : null
  const watchMatch = rest.match(/-w\s+(\d+)/)
  const watchPid = watchMatch ? parseInt(watchMatch[1]!, 10) : null

  const remaining = duration === null
    ? null
    : Math.max(0, duration - Math.floor((Date.now() - startTime.getTime()) / 1000))

  return {
    pid: Number(pid),
    ppid: Number(ppid),
    ours: argv0 === LATTE_ARGV0,
    flags,
    startTime,
    duration,
    remaining,
    watchPid,
  }
}

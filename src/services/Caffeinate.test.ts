import { test, expect, describe } from "bun:test"
import { Effect, Either, Layer, Option } from "effect"
import { CaffeinateService, type StartSpec } from "./Caffeinate.ts"
import { ProcessService } from "./Process.ts"
import { ProcessError } from "../errors/index.ts"

// Helper to create a mock ProcessService
const mockProcessService = (responses: Record<string, string | Error>) =>
  Layer.succeed(ProcessService, {
    exec: (args: string[]) => {
      const key = args.join(" ")
      for (const [pattern, response] of Object.entries(responses)) {
        if (key.includes(pattern)) {
          if (response instanceof Error) {
            return Effect.fail(new ProcessError({ command: key, cause: response }))
          }
          return Effect.succeed(response)
        }
      }
      return Effect.fail(new ProcessError({ command: key, cause: new Error("unexpected command") }))
    },
    spawnDetached: (_args: string[]) => Effect.succeed(12345),
  } as any)

const runWithMock = <A, E>(
  responses: Record<string, string | Error>,
  effect: Effect.Effect<A, E, CaffeinateService>,
) => {
  const testLayer = CaffeinateService.DefaultWithoutDependencies.pipe(
    Layer.provide(mockProcessService(responses)),
  )
  return Effect.runPromise(Effect.provide(effect, testLayer))
}

describe("CaffeinateService.detect", () => {
  test("returns None when no caffeinate is running", async () => {
    const result = await runWithMock(
      { pgrep: new Error("no match") },
      Effect.gen(function* () {
        const svc = yield* CaffeinateService
        return yield* svc.detect()
      }),
    )
    expect(Option.isNone(result)).toBe(true)
  })

  test("returns info when caffeinate is running (indefinite)", async () => {
    const result = await runWithMock(
      {
        pgrep: "42\n",
        ps: "42 1 Mon Apr  6 10:00:00 2026 caffeinate -imsu\n",
      },
      Effect.gen(function* () {
        const svc = yield* CaffeinateService
        return yield* svc.detect()
      }),
    )
    expect(Option.isSome(result)).toBe(true)
    if (Option.isSome(result)) {
      expect(result.value.pid).toBe(42)
      expect(result.value.flags).toBe("-imsu")
      expect(result.value.duration).toBeNull()
    }
  })

  test("returns info with duration when caffeinate has -t flag", async () => {
    const result = await runWithMock(
      {
        pgrep: "42\n",
        ps: "42 1 Mon Apr  6 10:00:00 2026 caffeinate -imsu -t 1800\n",
      },
      Effect.gen(function* () {
        const svc = yield* CaffeinateService
        return yield* svc.detect()
      }),
    )
    expect(Option.isSome(result)).toBe(true)
    if (Option.isSome(result)) {
      expect(result.value.pid).toBe(42)
      expect(result.value.flags).toBe("-imsu")
      expect(result.value.duration).toBe(1800)
    }
  })

  test("returns empty flags when caffeinate has no mode flags", async () => {
    const result = await runWithMock(
      {
        pgrep: "42\n",
        ps: "42 1 Mon Apr  6 10:00:00 2026 caffeinate -t 1800\n",
      },
      Effect.gen(function* () {
        const svc = yield* CaffeinateService
        return yield* svc.detect()
      }),
    )
    expect(Option.isSome(result)).toBe(true)
    if (Option.isSome(result)) {
      expect(result.value.flags).toBe("")
      expect(result.value.duration).toBe(1800)
    }
  })

  test("names the watched process from its executable", async () => {
    const result = await runWithMock(
      {
        pgrep: "42\n",
        "comm=": "/Applications/Cursor.app/Contents/MacOS/Cursor\n",
        ps: "42 1 Mon Apr  6 10:00:00 2026 caffeinate -is -w 4242\n",
      },
      Effect.gen(function* () {
        const svc = yield* CaffeinateService
        return yield* svc.detect()
      }),
    )
    expect(Option.getOrThrow(result).watching).toEqual({ pid: 4242, name: "Cursor" })
    expect(Option.getOrThrow(result).flags).toBe("-is")
  })

  test("falls back to the PID when the watched process can't be looked up", async () => {
    const result = await runWithMock(
      {
        pgrep: "42\n",
        "comm=": new Error("gone"),
        ps: "42 1 Mon Apr  6 10:00:00 2026 caffeinate -is -w 4242 -t 600\n",
      },
      Effect.gen(function* () {
        const svc = yield* CaffeinateService
        return yield* svc.detect()
      }),
    )
    expect(Option.getOrThrow(result).watching).toEqual({ pid: 4242, name: "PID 4242" })
    expect(Option.getOrThrow(result).duration).toBe(600)
  })

  test("a session without -w watches nothing", async () => {
    const result = await runWithMock(
      { pgrep: "42\n", ps: "42 1 Mon Apr  6 10:00:00 2026 caffeinate -is\n" },
      Effect.gen(function* () {
        const svc = yield* CaffeinateService
        return yield* svc.detect()
      }),
    )
    expect(Option.getOrThrow(result).watching).toBeNull()
  })
})

describe("CaffeinateService.detect ownership", () => {
  const detect = (responses: Record<string, string | Error>) =>
    runWithMock(
      responses,
      Effect.gen(function* () {
        const svc = yield* CaffeinateService
        return Option.getOrThrow(yield* svc.detect())
      }),
    )

  test("prefers latte's session when another app's is listed first", async () => {
    const info = await detect({
      pgrep: "57131\n88991\n",
      "comm=": "/Applications/T3 Code.app/Contents/MacOS/T3 Code\n",
      ps: [
        "57131 24976 Sun Nov 29 22:18:00 2026 caffeinate -i -w 24976",
        "88991 20325 Sun Nov 29 15:00:00 2026 latte/caffeinate -dis -w 24976",
      ].join("\n"),
    })
    expect(info.pid).toBe(88991)
    expect(info.owner).toEqual({ kind: "latte" })
    expect(info.flags).toBe("-dis")
    expect(info.startTime).toEqual(new Date("Sun Nov 29 15:00:00 2026"))
  })

  test("names the app that started a session latte did not", async () => {
    const info = await detect({
      pgrep: "57131\n",
      "comm= -p 24976": "/Applications/T3 Code.app/Contents/MacOS/T3 Code\n",
      ps: "57131 24976 Sun Nov 29 22:18:00 2026 caffeinate -i -w 24976\n",
    })
    expect(info.owner).toEqual({ kind: "app", pid: 24976, name: "T3 Code" })
  })

  test("an orphaned session latte did not start has an unknown owner", async () => {
    const info = await detect({ pgrep: "42\n", ps: "42 1 Mon Apr  6 10:00:00 2026 caffeinate -is\n" })
    expect(info.owner).toEqual({ kind: "unknown" })
  })

  test("a parent that can't be looked up leaves the owner unknown", async () => {
    const info = await detect({
      pgrep: "42\n",
      "comm=": new Error("gone"),
      ps: "42 500 Mon Apr  6 10:00:00 2026 caffeinate -is\n",
    })
    expect(info.owner).toEqual({ kind: "unknown" })
  })

  test("reads a latte session's flags, timeout and start time", async () => {
    const info = await detect({ pgrep: "42\n", ps: "  42     1 Mon Apr  6 10:00:00 2026 latte/caffeinate -is -t 1800\n" })
    expect(info).toMatchObject({ pid: 42, flags: "-is", duration: 1800, owner: { kind: "latte" } })
    expect(info.startTime).toEqual(new Date("Mon Apr  6 10:00:00 2026"))
  })
})

describe("CaffeinateService.processes", () => {
  test("parses the process table", async () => {
    const result = await runWithMock(
      { "ps -axo": "  1     0 /sbin/launchd\n60100     1 /Applications/Cursor.app/Contents/MacOS/Cursor\n" },
      Effect.gen(function* () {
        const svc = yield* CaffeinateService
        return yield* svc.processes()
      }),
    )
    expect(result).toEqual([
      { pid: 1, ppid: 0, exe: "/sbin/launchd" },
      { pid: 60100, ppid: 1, exe: "/Applications/Cursor.app/Contents/MacOS/Cursor" },
    ])
  })
})

interface FakeCaffeinate {
  pid: number
  ppid: number
  args: string
}

/** A machine with `running` caffeinates. A spawn adds one with PID 12345 unless `exitsAtOnce`. */
const startOn = async (spec: StartSpec, running: FakeCaffeinate[] = [], exitsAtOnce = false) => {
  const live = [...running]
  let spawned: { args: string[]; argv0?: string } | undefined
  const layer = CaffeinateService.DefaultWithoutDependencies.pipe(
    Layer.provide(
      Layer.succeed(ProcessService, {
        exec: (args: string[]) => {
          if (args[0] === "pgrep") return Effect.succeed(live.map((c) => `${c.pid}\n`).join(""))
          if (args.includes("comm=")) return Effect.succeed("/Applications/T3 Code.app/Contents/MacOS/T3 Code\n")
          const pids = args.at(-1)!.split(",").map(Number)
          return Effect.succeed(
            live.filter((c) => pids.includes(c.pid)).map((c) => `${c.pid} ${c.ppid} Mon Apr  6 10:00:00 2026 ${c.args}\n`).join(""),
          )
        },
        spawnDetached: (args: string[], argv0?: string) => {
          spawned = { args, argv0 }
          if (!exitsAtOnce) live.push({ pid: 12345, ppid: 1, args: [argv0, ...args.slice(1)].join(" ") })
          return Effect.succeed(12345)
        },
      } as any),
    ),
  )
  const result = await Effect.runPromise(
    Effect.gen(function* () {
      return yield* (yield* CaffeinateService).start(spec)
    }).pipe(Effect.either, Effect.provide(layer)),
  )
  return { spawned, result }
}

const T3_CODE_SESSION: FakeCaffeinate = { pid: 57131, ppid: 24976, args: "caffeinate -i -w 24976" }

describe("CaffeinateService.start", () => {
  test("spawns caffeinate without -t for indefinite", async () => {
    const { spawned, result } = await startOn({ flags: "-is" })
    expect(spawned?.args).toEqual(["caffeinate", "-is"])
    expect(Either.getOrThrow(result)).toMatchObject({ pid: 12345, flags: "-is", duration: null })
  })

  test("spawns caffeinate as latte/caffeinate so ps shows the session is latte's", async () => {
    const { spawned, result } = await startOn({ flags: "-is" })
    expect(spawned?.argv0).toBe("latte/caffeinate")
    expect(Either.getOrThrow(result).owner).toEqual({ kind: "latte" })
  })

  test("spawns caffeinate with -t for timed session", async () => {
    const { spawned, result } = await startOn({ flags: "-is", duration: 1800 })
    expect(spawned?.args).toEqual(["caffeinate", "-is", "-t", "1800"])
    expect(Either.getOrThrow(result).duration).toBe(1800)
  })

  test("spawns caffeinate with -w before -t for a watched session", async () => {
    const { spawned, result } = await startOn({ flags: "-is", duration: 600, watch: { pid: 4242, name: "Cursor" } })
    expect(spawned?.args).toEqual(["caffeinate", "-is", "-w", "4242", "-t", "600"])
    expect(Either.getOrThrow(result).watching?.pid).toBe(4242)
  })

  test("spawns caffeinate with custom flags", async () => {
    const { spawned } = await startOn({ flags: "-dimsu" })
    expect(spawned?.args).toEqual(["caffeinate", "-dimsu"])
  })

  test("spawns caffeinate with no flags when empty string", async () => {
    const { spawned } = await startOn({ flags: "" })
    expect(spawned?.args).toEqual(["caffeinate"])
  })

  test("returns the session it spawned, not another app's listed first", async () => {
    const { result } = await startOn({ flags: "-d" }, [T3_CODE_SESSION])
    expect(Either.getOrThrow(result)).toMatchObject({ pid: 12345, flags: "-d", owner: { kind: "latte" } })
  })

  test("fails when its caffeinate exits at once, even while another app's runs", async () => {
    const { result } = await startOn({ flags: "-d", watch: { pid: 8171, name: "sleep" } }, [T3_CODE_SESSION], true)
    expect(Either.isLeft(result)).toBe(true)
    if (Either.isLeft(result)) expect(result.left.message).toBe("caffeinate exited as soon as it started")
  })
})

describe("CaffeinateService.kill", () => {
  test("kills caffeinate when running", async () => {
    let killedWith: string[] = []
    const testLayer = CaffeinateService.DefaultWithoutDependencies.pipe(
      Layer.provide(
        Layer.succeed(ProcessService, {
          exec: (args: string[]) => {
            if (args.join(" ").includes("pkill")) {
              killedWith = args
              return Effect.succeed("")
            }
            return Effect.succeed("")
          },
          spawnDetached: () => Effect.succeed(0),
        } as any),
      ),
    )

    await Effect.runPromise(
      Effect.gen(function* () {
        const svc = yield* CaffeinateService
        yield* svc.kill()
      }).pipe(Effect.provide(testLayer)),
    )

    expect(killedWith).toEqual(["pkill", "-x", "caffeinate"])
  })
})

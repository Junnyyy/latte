import { test, expect, spyOn } from "bun:test"
import { Effect, Layer } from "effect"
import { CaffeinateService } from "../services/Caffeinate.ts"
import { ProcessService } from "../services/Process.ts"
import { statusHandler } from "./status.ts"

/** A date as `ps -o lstart=` prints it, e.g. "Mon Apr  6 10:00:00 2026". */
const lstart = (date: Date) => {
  const [weekday, month, day, year, time] = date.toString().split(" ")
  return `${weekday} ${month} ${day!.replace(/^0/, " ")} ${time} ${year}`
}

const EXECUTABLES: Record<string, string> = {
  "4242": "/Applications/Cursor.app/Contents/MacOS/Cursor\n",
  "24976": "/Applications/T3 Code.app/Contents/MacOS/T3 Code\n",
}

/** `psArgs` is the running caffeinate's argv, `ppid` its parent. */
const statusLines = async (psArgs: string, ppid = 1) => {
  const processLayer = Layer.succeed(ProcessService, {
    exec: (args: string[]) => {
      if (args[0] === "pgrep") return Effect.succeed("42\n")
      if (args.includes("comm=")) return Effect.succeed(EXECUTABLES[args.at(-1)!] ?? "")
      return Effect.succeed(`42 ${ppid} ${lstart(new Date())} ${psArgs}\n`)
    },
    spawnDetached: () => Effect.die("status must not spawn"),
  } as any)
  const layer = CaffeinateService.DefaultWithoutDependencies.pipe(Layer.provide(processLayer))

  const log = spyOn(console, "log").mockImplementation(() => {})
  try {
    await Effect.runPromise(statusHandler().pipe(Effect.provide(layer)))
    return log.mock.calls.map((args) => args.join(" ").replace(/\x1b\[[0-9;]*m/g, ""))
  } finally {
    log.mockRestore()
  }
}

test("status headlines a preset session by its summary", async () => {
  const lines = await statusLines("latte/caffeinate -dis")
  expect(lines[0]).toBe("☕ Active — Mac and screen stay awake")
  expect(lines[1]).toStartWith("   Running for:")
  expect(lines[2]).toBe("   Duration: indefinite")
  expect(lines).toHaveLength(3)
})

test("status names the modes of a custom session", async () => {
  const lines = await statusLines("latte/caffeinate -dm -t 1800")
  expect(lines[0]).toBe("☕ Active — custom flags -dm (display, disk)")
  expect(lines[2]).toStartWith("   Remaining:")
})

test("status says what a watched session waits for instead of indefinite", async () => {
  const lines = await statusLines("latte/caffeinate -is -w 4242")
  expect(lines[2]).toBe("   Until: Cursor exits (PID 4242)")
  expect(lines).toHaveLength(3)
})

test("status shows both the watch and the time left", async () => {
  const lines = await statusLines("latte/caffeinate -is -w 4242 -t 7200")
  expect(lines[2]).toBe("   Until: Cursor exits (PID 4242)")
  expect(lines[3]).toStartWith("   Remaining:")
  expect(lines).toHaveLength(4)
})

test("status names the app that started a session latte did not", async () => {
  const lines = await statusLines("caffeinate -i -w 24976", 24976)
  expect(lines[0]).toBe("☕ Active — custom flags -i (idle)")
  expect(lines[1]).toBe("   Started by: T3 Code (PID 24976)")
  expect(lines[2]).toStartWith("   Running for:")
})

test("status says another app started an orphaned session latte did not", async () => {
  const lines = await statusLines("caffeinate -dis")
  expect(lines[1]).toBe("   Started by: another app")
  expect(lines).toHaveLength(4)
})

import { test, expect, spyOn } from "bun:test"
import { Effect, Layer } from "effect"
import { CaffeinateService } from "../services/Caffeinate.ts"
import { ProcessService } from "../services/Process.ts"
import { ProcessError } from "../errors/index.ts"
import { offHandler } from "./off.ts"

/** Run `latte off` over a caffeinate with this ps line. Returns printed lines and whether latte killed caffeinate. */
const runOff = async (psLine: string) => {
  let killed = false
  const replies: Record<string, string> = {
    "pgrep -x caffeinate": "42\n",
    "ps -o pid=,ppid=,lstart=,args= -p 42": `${psLine}\n`,
    "ps -o comm= -p 24976": "/Applications/T3 Code.app/Contents/MacOS/T3 Code\n",
  }
  const processLayer = Layer.succeed(ProcessService, {
    exec: (args: string[]) => {
      const command = args.join(" ")
      if (command === "pkill -x caffeinate") {
        killed = true
        return Effect.succeed("")
      }
      const reply = replies[command]
      return reply !== undefined
        ? Effect.succeed(reply)
        : Effect.fail(new ProcessError({ command, cause: "unexpected command" }))
    },
    spawnDetached: () => Effect.die("off must not spawn"),
  } as any)
  const layer = CaffeinateService.DefaultWithoutDependencies.pipe(Layer.provide(processLayer))

  const log = spyOn(console, "log").mockImplementation(() => {})
  try {
    await Effect.runPromise(offHandler().pipe(Effect.provide(layer)))
    return { killed, lines: log.mock.calls.map((args) => args.join(" ").replace(/\x1b\[[0-9;]*m/g, "")) }
  } finally {
    log.mockRestore()
  }
}

test("latte off names the app that started the session it stopped", async () => {
  const { killed, lines } = await runOff("42 24976 Sun Nov 29 22:18:00 2026 caffeinate -i -w 24976")
  expect(killed).toBe(true)
  expect(lines).toEqual(["☕ Caffeinate stopped (started by T3 Code)"])
})

test("latte off says another app started an orphaned session it stopped", async () => {
  const { lines } = await runOff("42 1 Sun Nov 29 22:18:00 2026 caffeinate -is")
  expect(lines).toEqual(["☕ Caffeinate stopped (started by another app)"])
})

test("latte off stopping its own session names no owner", async () => {
  const { killed, lines } = await runOff("42 1 Sun Nov 29 22:18:00 2026 latte/caffeinate -is")
  expect(killed).toBe(true)
  expect(lines).toEqual(["☕ Caffeinate stopped"])
})

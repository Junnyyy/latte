import { test, expect, describe, beforeEach, afterEach } from "bun:test"
import React from "react"
import { render } from "ink-testing-library"
import { App } from "./App.tsx"
import type { CaffeinateInfo, TuiResult, WatchResult } from "../types/index.ts"
import type { StartSpec } from "../services/Caffeinate.ts"

const activeInfo: CaffeinateInfo = {
  pid: 42,
  flags: "-is",
  startTime: new Date(Date.now() - 60_000), // started 1 min ago
  duration: null,
  remaining: null,
  watching: null,
  owner: { kind: "latte" },
}

const timedInfo: CaffeinateInfo = {
  pid: 42,
  flags: "-is",
  startTime: new Date(Date.now() - 60_000),
  duration: 1800,
  remaining: 1740,
  watching: null,
  owner: { kind: "latte" },
}

const noop = async (_spec?: StartSpec): Promise<TuiResult> => ({ ok: true, info: null })
const noopDetect = async () => null
const unresolved = async (query: string): Promise<WatchResult> => ({ ok: false, error: `${query} isn't running.` })
const cursor = { pid: 123, name: "Cursor" }
const resolvesCursor = async (_query: string): Promise<WatchResult> => ({ ok: true, target: cursor })

const recordStarts = () => {
  const starts: StartSpec[] = []
  const onStart = async (spec: StartSpec): Promise<TuiResult> => {
    starts.push(spec)
    return { ok: true, info: startedWith(spec) }
  }
  return { starts, onStart }
}

const startedWith = (spec: StartSpec): CaffeinateInfo => ({
  pid: 42,
  flags: spec.flags,
  startTime: new Date(),
  duration: spec.duration ?? null,
  remaining: spec.duration ?? null,
  watching: spec.watch ?? null,
  owner: { kind: "latte" },
})

const originalEnv = process.env.LATTE_FLAGS
beforeEach(() => {
  delete process.env.LATTE_FLAGS
})
afterEach(() => {
  if (originalEnv === undefined) delete process.env.LATTE_FLAGS
  else process.env.LATTE_FLAGS = originalEnv
})

function wait(ms: number = 50): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

describe("App", () => {
  test("renders inactive state when no caffeinate", () => {
    const { lastFrame } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={noop} onStop={noop} onDetect={noopDetect} />,
    )
    const frame = lastFrame()
    expect(frame).toContain("Inactive")
    expect(frame).toContain("no caffeinate running")
  })

  test("renders active state with caffeinate info", () => {
    const { lastFrame } = render(
      <App onResolveWatch={unresolved} initialInfo={activeInfo} onStart={noop} onStop={noop} onDetect={async () => activeInfo} />,
    )
    const frame = lastFrame()
    expect(frame).toContain("Active")
    expect(frame).toContain("preventing sleep")
  })

  test("renders timed session with remaining", () => {
    const { lastFrame } = render(
      <App onResolveWatch={unresolved} initialInfo={timedInfo} onStart={noop} onStop={noop} onDetect={async () => timedInfo} />,
    )
    const frame = lastFrame()
    expect(frame).toContain("Active")
    expect(frame).toContain("Remaining")
  })

  test("names the app that started a session latte did not", () => {
    const foreign: CaffeinateInfo = { ...activeInfo, owner: { kind: "app", pid: 24976, name: "T3 Code" } }
    const { lastFrame } = render(
      <App onResolveWatch={unresolved} initialInfo={foreign} onStart={noop} onStop={noop} onDetect={async () => foreign} />,
    )
    const lines = lastFrame()!.split("\n").map((l) => l.trim())
    expect(lines[lines.indexOf("● Active — preventing sleep") + 1]).toBe("Started by T3 Code (PID 24976)")
  })

  test("says another app started an orphaned session latte did not", () => {
    const orphan: CaffeinateInfo = { ...activeInfo, owner: { kind: "unknown" } }
    const { lastFrame } = render(
      <App onResolveWatch={unresolved} initialInfo={orphan} onStart={noop} onStop={noop} onDetect={async () => orphan} />,
    )
    expect(lastFrame()).toContain("Started by another app")
  })

  test("names no owner for latte's own session", () => {
    const { lastFrame } = render(
      <App onResolveWatch={unresolved} initialInfo={activeInfo} onStart={noop} onStop={noop} onDetect={async () => activeInfo} />,
    )
    expect(lastFrame()).not.toContain("Started by")
  })

  test("renders what a watched session waits for instead of indefinite", () => {
    const watchedInfo: CaffeinateInfo = { ...activeInfo, watching: { pid: 123, name: "Cursor" } }
    const { lastFrame } = render(
      <App onResolveWatch={unresolved} initialInfo={watchedInfo} onStart={noop} onStop={noop} onDetect={async () => watchedInfo} />,
    )
    expect(lastFrame()).toContain("Until Cursor exits (PID 123)")
    expect(lastFrame()).not.toContain("indefinite")
  })

  test("shows action bar with keybinds", () => {
    const { lastFrame } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={noop} onStop={noop} onDetect={noopDetect} />,
    )
    const frame = lastFrame()
    expect(frame).toContain("[o]")
    expect(frame).toContain("[x]")
    expect(frame).toContain("[t]")
    expect(frame).toContain("[q]")
  })

  test("pressing o on inactive state starts caffeinate", async () => {
    let startCalled = false
    const onStart = async ({ duration }: StartSpec): Promise<TuiResult> => {
      startCalled = true
      expect(duration).toBeUndefined()
      return { ok: true, info: activeInfo }
    }

    const { stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("o")
    await wait()

    expect(startCalled).toBe(true)
  })

  test("pressing o on an indefinite session with the same flags does nothing", async () => {
    const { starts, onStart } = recordStarts()
    const { stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={activeInfo} onStart={onStart} onStop={noop} onDetect={async () => activeInfo} />,
    )

    stdin.write("o")
    await wait()

    expect(starts).toEqual([])
  })

  test("pressing o on a timed session replaces it with an indefinite one at once", async () => {
    const { starts, onStart } = recordStarts()
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={timedInfo} onStart={onStart} onStop={noop} onDetect={async () => timedInfo} />,
    )

    stdin.write("o")
    await wait()

    expect(starts).toEqual([{ flags: "-is" }])
    expect(lastFrame()).toContain("Duration: indefinite")
  })

  test("pressing x on active state stops caffeinate", async () => {
    let stopCalled = false
    const onStop = async (): Promise<TuiResult> => {
      stopCalled = true
      return { ok: true, info: null }
    }

    const { stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={activeInfo} onStart={noop} onStop={onStop} onDetect={async () => activeInfo} />,
    )

    stdin.write("x")
    await wait()

    expect(stopCalled).toBe(true)
  })

  test("pressing x while a session starts stops it once it has started", async () => {
    let finishStart: (result: TuiResult) => void = () => {}
    const onStart = (_spec: StartSpec) => new Promise<TuiResult>((resolve) => { finishStart = resolve })
    let stops = 0
    const onStop = async (): Promise<TuiResult> => {
      stops++
      return { ok: true, info: null }
    }

    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={onStop} onDetect={noopDetect} />,
    )

    stdin.write("o")
    await wait()
    stdin.write("x")
    await wait()
    expect(stops).toBe(0)

    finishStart({ ok: true, info: activeInfo })
    await wait()
    expect(stops).toBe(1)
    expect(lastFrame()).toContain("Inactive")
  })

  test("pressing t shows duration input", async () => {
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={noop} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("t")
    await wait()

    const frame = lastFrame()
    expect(frame).toContain("Duration:")
    expect(frame).toContain("e.g. 30m, 2h, 90s")
    expect(frame).toContain("[enter]")
    expect(frame).toContain("[esc]")
  })

  test("an invalid duration shows its error until the value changes", async () => {
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={noop} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("t")
    await wait()
    for (const c of "abc") {
      stdin.write(c)
      await wait()
    }
    stdin.write("\r")
    await wait()
    expect(lastFrame()).toContain('"abc" is not a valid duration')

    stdin.write("\u007F")
    await wait()
    expect(lastFrame()).toContain("Duration: ab")
    expect(lastFrame()).not.toContain("not a valid duration")
  })

  test("a duration entered during a session replaces it at once", async () => {
    const starts: StartSpec[] = []
    const onStart = async (spec: StartSpec): Promise<TuiResult> => {
      starts.push(spec)
      return { ok: true, info: timedInfo }
    }

    const { stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={activeInfo} onStart={onStart} onStop={noop} onDetect={async () => activeInfo} />,
    )

    stdin.write("t")
    await wait()
    for (const c of "90s") {
      stdin.write(c)
      await wait()
    }
    stdin.write("\r")
    await wait()
    expect(starts).toEqual([{ duration: 90, flags: "-is" }])
  })

  test("pressing w asks what to stay awake for", async () => {
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={noop} onStop={noop} onDetect={noopDetect} />,
    )
    expect(lastFrame()).toContain("[w] while")

    stdin.write("w")
    await wait()

    expect(lastFrame()).toContain("Stay awake while:")
    expect(lastFrame()).toContain("An app name or PID, e.g. claude, cursor, 4242")
  })

  test("a resolved app starts a session that waits for it", async () => {
    const queries: string[] = []
    const starts: StartSpec[] = []
    const onResolveWatch = async (query: string): Promise<WatchResult> => {
      queries.push(query)
      return { ok: true, target: cursor }
    }
    const onStart = async (spec: StartSpec): Promise<TuiResult> => {
      starts.push(spec)
      return { ok: true, info: { ...activeInfo, watching: cursor } }
    }

    const { lastFrame, stdin } = render(
      <App onResolveWatch={onResolveWatch} initialInfo={null} onStart={onStart} onStop={noop} onDetect={async () => ({ ...activeInfo, watching: cursor })} />,
    )

    stdin.write("w")
    await wait()
    for (const c of "cursor") {
      stdin.write(c)
      await wait()
    }
    stdin.write("\r")
    await wait()

    expect(queries).toEqual(["cursor"])
    expect(starts).toEqual([{ watch: cursor, flags: "-is" }])
    expect(lastFrame()).toContain("Until Cursor exits (PID 123)")
  })

  test("an app that is not running shows why and starts nothing", async () => {
    const starts: StartSpec[] = []
    const onStart = async (spec: StartSpec): Promise<TuiResult> => {
      starts.push(spec)
      return { ok: true, info: activeInfo }
    }

    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("w")
    await wait()
    for (const c of "zed") {
      stdin.write(c)
      await wait()
    }
    stdin.write("\r")
    await wait()

    expect(lastFrame()).toContain("zed isn't running.")
    expect(lastFrame()).toContain("Stay awake while: zed")
    expect(starts).toEqual([])
  })

  test("cancelling while an app resolves starts nothing", async () => {
    let finish: (result: WatchResult) => void = () => {}
    const onResolveWatch = (_query: string) => new Promise<WatchResult>((resolve) => { finish = resolve })
    const starts: StartSpec[] = []
    const onStart = async (spec: StartSpec): Promise<TuiResult> => {
      starts.push(spec)
      return { ok: true, info: activeInfo }
    }

    const { lastFrame, stdin } = render(
      <App onResolveWatch={onResolveWatch} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("w")
    await wait()
    stdin.write("c")
    await wait()
    stdin.write("\r")
    await wait()
    stdin.write("\u001B")
    await wait()
    finish({ ok: true, target: cursor })
    await wait()

    expect(starts).toEqual([])
    expect(lastFrame()).toContain("Inactive")
    expect(lastFrame()).not.toContain("Stay awake while:")
  })

  test("a second enter while a watched session starts does not start another", async () => {
    let finish: (result: TuiResult) => void = () => {}
    const starts: StartSpec[] = []
    const onStart = (spec: StartSpec) => {
      starts.push(spec)
      return new Promise<TuiResult>((resolve) => { finish = resolve })
    }

    const { stdin } = render(
      <App onResolveWatch={resolvesCursor} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("w")
    await wait()
    stdin.write("c")
    await wait()
    stdin.write("\r")
    await wait()
    stdin.write("\r")
    await wait()
    finish({ ok: true, info: { ...activeInfo, watching: cursor } })
    await wait()

    expect(starts).toEqual([{ watch: cursor, flags: "-is" }])
  })

  test("an enter whose resolve lands after the first start finishes starts nothing", async () => {
    const resolves: ((result: WatchResult) => void)[] = []
    const onResolveWatch = (_query: string) => new Promise<WatchResult>((resolve) => { resolves.push(resolve) })
    let finishStart: (result: TuiResult) => void = () => {}
    const starts: StartSpec[] = []
    const onStart = (spec: StartSpec) => {
      starts.push(spec)
      return new Promise<TuiResult>((resolve) => { finishStart = resolve })
    }

    const { stdin } = render(
      <App onResolveWatch={onResolveWatch} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("w")
    await wait()
    stdin.write("c")
    await wait()
    stdin.write("\r")
    await wait()
    resolves[0]!({ ok: true, target: cursor })
    await wait()
    stdin.write("\r")
    await wait()
    finishStart({ ok: true, info: { ...activeInfo, watching: cursor } })
    await wait()
    resolves[1]?.({ ok: true, target: cursor })
    await wait()

    expect(starts).toEqual([{ watch: cursor, flags: "-is" }])
  })

  test("a resolve from a cancelled submit is ignored after the same query is resubmitted", async () => {
    const resolves: ((result: WatchResult) => void)[] = []
    const onResolveWatch = (_query: string) => new Promise<WatchResult>((resolve) => { resolves.push(resolve) })
    const starts: StartSpec[] = []
    const onStart = async (spec: StartSpec): Promise<TuiResult> => {
      starts.push(spec)
      return { ok: true, info: activeInfo }
    }

    const { stdin } = render(
      <App onResolveWatch={onResolveWatch} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("w")
    await wait()
    stdin.write("c")
    await wait()
    stdin.write("\r")
    await wait()
    stdin.write("\u001B")
    await wait()
    stdin.write("w")
    await wait()
    stdin.write("c")
    await wait()
    stdin.write("\r")
    await wait()
    resolves[0]!({ ok: true, target: { pid: 1, name: "stale" } })
    await wait()
    expect(starts).toEqual([])

    resolves[1]!({ ok: true, target: cursor })
    await wait()
    expect(starts).toEqual([{ watch: cursor, flags: "-is" }])
  })

  test("pressing o twice while a session starts starts it once", async () => {
    let finish: (result: TuiResult) => void = () => {}
    let starts = 0
    const onStart = (_spec: StartSpec) => {
      starts++
      return new Promise<TuiResult>((resolve) => { finish = resolve })
    }

    const { stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("o")
    await wait()
    stdin.write("o")
    await wait()
    finish({ ok: true, info: activeInfo })
    await wait()

    expect(starts).toBe(1)
  })

  test("a while target that resolves after another start finishes replaces it", async () => {
    const first = { pid: 1, name: "Slack" }
    const resolves: ((result: WatchResult) => void)[] = []
    const onResolveWatch = (_query: string) => new Promise<WatchResult>((resolve) => { resolves.push(resolve) })
    let finishStart: (result: TuiResult) => void = () => {}
    const starts: StartSpec[] = []
    const onStart = (spec: StartSpec) => {
      starts.push(spec)
      return new Promise<TuiResult>((resolve) => { finishStart = resolve })
    }

    const { stdin } = render(
      <App onResolveWatch={onResolveWatch} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("w")
    await wait()
    stdin.write("s")
    await wait()
    stdin.write("\r")
    await wait()
    resolves[0]!({ ok: true, target: first })
    await wait()
    stdin.write("\u001B")
    await wait()
    stdin.write("w")
    await wait()
    stdin.write("c")
    await wait()
    stdin.write("\r")
    await wait()
    finishStart({ ok: true, info: { ...activeInfo, watching: first } })
    await wait()
    expect(starts).toEqual([{ watch: first, flags: "-is" }])

    resolves[1]!({ ok: true, target: cursor })
    await wait()
    expect(starts).toEqual([{ watch: first, flags: "-is" }, { watch: cursor, flags: "-is" }])
  })

  test("cancelling a while target that waits on another start starts nothing", async () => {
    const first = { pid: 1, name: "Slack" }
    let finishStart: (result: TuiResult) => void = () => {}
    const starts: StartSpec[] = []
    const onStart = (spec: StartSpec) => {
      starts.push(spec)
      return new Promise<TuiResult>((resolve) => { finishStart = resolve })
    }
    const onResolveWatch = async (query: string): Promise<WatchResult> =>
      ({ ok: true, target: query === "s" ? first : cursor })

    const { stdin } = render(
      <App onResolveWatch={onResolveWatch} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("w")
    await wait()
    stdin.write("s")
    await wait()
    stdin.write("\r")
    await wait()
    stdin.write("\u001B")
    await wait()
    stdin.write("w")
    await wait()
    stdin.write("c")
    await wait()
    stdin.write("\r")
    await wait()
    stdin.write("\u001B")
    await wait()
    finishStart({ ok: true, info: { ...activeInfo, watching: first } })
    await wait()

    expect(starts).toEqual([{ watch: first, flags: "-is" }])
  })

  test("a duration entered while a session starts replaces it after that start", async () => {
    let finishStart: (result: TuiResult) => void = () => {}
    const starts: StartSpec[] = []
    const onStart = (spec: StartSpec) => {
      starts.push(spec)
      return new Promise<TuiResult>((resolve) => { finishStart = resolve })
    }

    const { stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("o")
    await wait()
    stdin.write("t")
    await wait()
    for (const char of "30m") {
      stdin.write(char)
      await wait()
    }
    stdin.write("\r")
    await wait()
    expect(starts).toEqual([{ flags: "-is" }])

    finishStart({ ok: true, info: activeInfo })
    await wait()
    expect(starts).toEqual([{ flags: "-is" }, { duration: 1800, flags: "-is" }])
  })

  test("cancelling a duration that waits on another start starts nothing", async () => {
    let finishStart: (result: TuiResult) => void = () => {}
    const starts: StartSpec[] = []
    const onStart = (spec: StartSpec) => {
      starts.push(spec)
      return new Promise<TuiResult>((resolve) => { finishStart = resolve })
    }

    const { stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("o")
    await wait()
    stdin.write("t")
    await wait()
    for (const char of "30m") {
      stdin.write(char)
      await wait()
    }
    stdin.write("\r")
    await wait()
    stdin.write("\u001B")
    await wait()
    finishStart({ ok: true, info: activeInfo })
    await wait()

    expect(starts).toEqual([{ flags: "-is" }])
  })

  test("cancelling a duration that waits on a start that fails starts nothing", async () => {
    let finishStart: (result: TuiResult) => void = () => {}
    const starts: StartSpec[] = []
    const onStart = (spec: StartSpec) => {
      starts.push(spec)
      return new Promise<TuiResult>((resolve) => { finishStart = resolve })
    }

    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("o")
    await wait()
    stdin.write("t")
    await wait()
    for (const char of "30m") {
      stdin.write(char)
      await wait()
    }
    stdin.write("\r")
    await wait()
    stdin.write("\u001B")
    await wait()
    finishStart({ ok: false, error: "Failed to start: boom" })
    await wait()

    expect(lastFrame()).toContain("Failed to start: boom")
    expect(starts).toEqual([{ flags: "-is" }])
  })

  test("a second enter on a duration while it starts does not start it twice", async () => {
    let finishStart: (result: TuiResult) => void = () => {}
    const starts: StartSpec[] = []
    const onStart = (spec: StartSpec) => {
      starts.push(spec)
      return new Promise<TuiResult>((resolve) => { finishStart = resolve })
    }

    const { stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("t")
    await wait()
    for (const char of "30m") {
      stdin.write(char)
      await wait()
    }
    stdin.write("\r")
    await wait()
    stdin.write("\r")
    await wait()
    finishStart({ ok: true, info: timedInfo })
    await wait()

    expect(starts).toEqual([{ duration: 1800, flags: "-is" }])
  })

  test("a start that waited on a failed start shows the failure and starts nothing", async () => {
    let finishStart: (result: TuiResult) => void = () => {}
    const starts: StartSpec[] = []
    const onStart = (spec: StartSpec) => {
      starts.push(spec)
      return new Promise<TuiResult>((resolve) => { finishStart = resolve })
    }

    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("o")
    await wait()
    stdin.write("o")
    await wait()
    finishStart({ ok: false, error: "Failed to start: boom" })
    await wait()

    expect(lastFrame()).toContain("Failed to start: boom")
    expect(starts).toEqual([{ flags: "-is" }])
  })

  test("a failed start shows inline, and the next key clears it and does its action", async () => {
    const onStart = async (_spec: StartSpec): Promise<TuiResult> => ({ ok: false, error: "Failed to start: boom" })

    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("o")
    await wait()
    expect(lastFrame()).toContain("Failed to start: boom")

    stdin.write("t")
    await wait()
    expect(lastFrame()).not.toContain("Failed to start")
    expect(lastFrame()).toContain("Duration:")
  })

  test("a while target that resolves after the start ahead of it fails starts nothing", async () => {
    let finishResolve: (result: WatchResult) => void = () => {}
    const onResolveWatch = (_query: string) => new Promise<WatchResult>((resolve) => { finishResolve = resolve })
    let finishStart: (result: TuiResult) => void = () => {}
    const starts: StartSpec[] = []
    const onStart = (spec: StartSpec) => {
      starts.push(spec)
      return new Promise<TuiResult>((resolve) => { finishStart = resolve })
    }

    const { lastFrame, stdin } = render(
      <App onResolveWatch={onResolveWatch} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("o")
    await wait()
    stdin.write("w")
    await wait()
    stdin.write("c")
    await wait()
    stdin.write("\r")
    await wait()
    finishStart({ ok: false, error: "Failed to start: boom" })
    await wait()
    finishResolve({ ok: true, target: cursor })
    await wait()

    expect(lastFrame()).toContain("Failed to start: boom")
    expect(starts).toEqual([{ flags: "-is" }])
  })

  test("a while target that is not running shows why while another start runs", async () => {
    const onStart = (_spec: StartSpec) => new Promise<TuiResult>(() => {})

    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("o")
    await wait()
    stdin.write("w")
    await wait()
    for (const char of "zed") {
      stdin.write(char)
      await wait()
    }
    stdin.write("\r")
    await wait()

    expect(lastFrame()).toContain("zed isn't running.")
    expect(lastFrame()).toContain("Stay awake while: zed")
  })

  test("waiting for an app during a session replaces it at once", async () => {
    const starts: StartSpec[] = []
    const onStart = async (spec: StartSpec): Promise<TuiResult> => {
      starts.push(spec)
      return { ok: true, info: { ...activeInfo, watching: cursor } }
    }

    const { lastFrame, stdin } = render(
      <App onResolveWatch={resolvesCursor} initialInfo={activeInfo} onStart={onStart} onStop={noop} onDetect={async () => activeInfo} />,
    )

    stdin.write("w")
    await wait()
    stdin.write("c")
    await wait()
    stdin.write("\r")
    await wait()
    expect(starts).toEqual([{ watch: cursor, flags: "-is" }])
    expect(lastFrame()).toContain("Until Cursor exits (PID 123)")
  })

  test("shows the screen toggle off and the advanced picker in the action bar", () => {
    const { lastFrame } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={noop} onStop={noop} onDetect={noopDetect} />,
    )
    const frame = lastFrame()
    expect(frame).toContain("[s] screen ○")
    expect(frame).toContain("[f] advanced")
  })

  test("active state describes the preset", () => {
    const { lastFrame } = render(
      <App onResolveWatch={unresolved} initialInfo={activeInfo} onStart={noop} onStop={noop} onDetect={async () => activeInfo} />,
    )
    expect(lastFrame()).toContain("Mac stays awake, screen can sleep")
  })

  test("pressing s turns the screen on for the next start", async () => {
    let startFlags: string | undefined
    const onStart = async ({ flags }: StartSpec): Promise<TuiResult> => {
      startFlags = flags
      return { ok: true, info: { ...activeInfo, flags } }
    }

    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("s")
    await wait()
    expect(lastFrame()).toContain("[s] screen ●")

    stdin.write("o")
    await wait()

    expect(startFlags).toBe("-dis")
    expect(lastFrame()).toContain("Mac and screen stay awake")
  })

  test("pressing s during a session restarts it with the screen on, and s again turns it off", async () => {
    const { starts, onStart } = recordStarts()
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={activeInfo} onStart={onStart} onStop={noop} onDetect={async () => activeInfo} />,
    )

    stdin.write("s")
    await wait()
    expect(starts).toEqual([{ flags: "-dis" }])
    expect(lastFrame()).toContain("Mac and screen stay awake")

    stdin.write("s")
    await wait()
    expect(starts).toEqual([{ flags: "-dis" }, { flags: "-is" }])
    expect(lastFrame()).toContain("Mac stays awake, screen can sleep")
  })

  test("pressing s with no session starts nothing", async () => {
    const { starts, onStart } = recordStarts()
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )
    stdin.write("s")
    await wait()
    expect(lastFrame()).toContain("[s] screen ●")
    expect(starts).toEqual([])
  })

  test("pressing s on a timed session keeps its seconds left", async () => {
    const { starts, onStart } = recordStarts()
    const startedAMinuteAgo = { ...timedInfo, startTime: new Date(Date.now() - 60_000) }
    const { stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={startedAMinuteAgo} onStart={onStart} onStop={noop} onDetect={async () => startedAMinuteAgo} />,
    )

    stdin.write("s")
    await wait()

    expect(starts).toHaveLength(1)
    expect(starts[0]!.flags).toBe("-dis")
    expect(starts[0]!.duration).toBeGreaterThanOrEqual(1739)
    expect(starts[0]!.duration).toBeLessThanOrEqual(1740)
  })

  test("pressing s on a watched session keeps the watched process", async () => {
    const { starts, onStart } = recordStarts()
    const watched = { ...activeInfo, watching: cursor }
    const { stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={watched} onStart={onStart} onStop={noop} onDetect={async () => watched} />,
    )

    stdin.write("s")
    await wait()

    expect(starts).toEqual([{ flags: "-dis", watch: cursor }])
  })

  test("pressing s on a timed session with no time left does not restart it", async () => {
    const { starts, onStart } = recordStarts()
    const spent = { ...timedInfo, startTime: new Date(Date.now() - 31 * 60_000) }
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={spent} onStart={onStart} onStop={noop} onDetect={async () => spent} />,
    )

    stdin.write("s")
    await wait()

    expect(starts).toEqual([])
    expect(lastFrame()).toContain("[s] screen ●")
  })

  test("pressing s on a screen session started elsewhere turns the screen off", async () => {
    const { starts, onStart } = recordStarts()
    const screen = { ...activeInfo, flags: "-dis" }
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={screen} onStart={onStart} onStop={noop} onDetect={async () => screen} />,
    )
    expect(lastFrame()).toContain("[s] screen ●")

    stdin.write("s")
    await wait()

    expect(starts).toEqual([{ flags: "-is" }])
  })

  test("toggles pressed while a restart runs converge on the last setting", async () => {
    let finishStart: (result: TuiResult) => void = () => {}
    const starts: StartSpec[] = []
    const onStart = (spec: StartSpec) => {
      starts.push(spec)
      return new Promise<TuiResult>((resolve) => { finishStart = resolve })
    }

    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={activeInfo} onStart={onStart} onStop={noop} onDetect={async () => activeInfo} />,
    )

    stdin.write("s")
    await wait()
    stdin.write("s")
    await wait()
    stdin.write("s")
    await wait()
    finishStart({ ok: true, info: startedWith({ flags: "-dis" }) })
    await wait()

    expect(starts).toEqual([{ flags: "-dis" }])
    expect(lastFrame()).toContain("Mac and screen stay awake")
  })

  test("the first frame after a restart shows 0s and the new flags", async () => {
    const { onStart } = recordStarts()
    const { frames, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={activeInfo} onStart={onStart} onStop={noop} onDetect={async () => activeInfo} />,
    )

    stdin.write("s")
    await wait()

    expect(frames.find((frame) => frame.includes("Mac and screen stay awake"))).toContain("Running for 0s")
  })

  test("a status detect that started before a change does not overwrite it", async () => {
    const detects: ((info: CaffeinateInfo | null) => void)[] = []
    const onDetect = () => new Promise<CaffeinateInfo | null>((resolve) => { detects.push(resolve) })
    const { onStart } = recordStarts()
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={activeInfo} onStart={onStart} onStop={noop} onDetect={onDetect} />,
    )

    await wait(1100)
    expect(detects).toHaveLength(1)
    stdin.write("s")
    await wait()
    detects[0]!(activeInfo)
    await wait()

    expect(lastFrame()).toContain("Mac and screen stay awake")
  })

  test("pressing s twice turns the screen back off", async () => {
    let startFlags: string | undefined
    const onStart = async ({ flags }: StartSpec): Promise<TuiResult> => {
      startFlags = flags
      return { ok: true, info: activeInfo }
    }

    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("s")
    await wait()
    stdin.write("s")
    await wait()
    expect(lastFrame()).toContain("[s] screen ○")

    stdin.write("o")
    await wait()

    expect(startFlags).toBe("-is")
  })

  test("the screen toggle and the picker share one flag set", async () => {
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={noop} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("f")
    await wait()
    stdin.write("d")
    await wait()
    stdin.write("\r")
    await wait()

    expect(lastFrame()).toContain("[s] screen ●")
  })

  test("picker enter applies its set to the running session, and esc does not", async () => {
    const { starts, onStart } = recordStarts()
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={activeInfo} onStart={onStart} onStop={noop} onDetect={async () => activeInfo} />,
    )

    stdin.write("f")
    await wait()
    expect(lastFrame()).toContain("[enter] apply")
    stdin.write("m")
    await wait()
    stdin.write("\u001B")
    await wait()
    expect(starts).toEqual([])

    stdin.write("f")
    await wait()
    stdin.write("m")
    await wait()
    stdin.write("\r")
    await wait()
    expect(starts).toEqual([{ flags: "-ims" }])
  })

  test("picker reset returns to the awake preset", async () => {
    let startFlags: string | undefined
    const onStart = async ({ flags }: StartSpec): Promise<TuiResult> => {
      startFlags = flags
      return { ok: true, info: activeInfo }
    }

    const { stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("s")
    await wait()
    stdin.write("f")
    await wait()
    stdin.write("m")
    await wait()
    stdin.write("r")
    await wait()
    stdin.write("\r")
    await wait()
    stdin.write("o")
    await wait()

    expect(startFlags).toBe("-is")
  })

  test("pressing f opens flag picker and hides action bar", async () => {
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={noop} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("f")
    await wait()

    const frame = lastFrame()
    expect(frame).toContain("Flags:")
    expect(frame).toContain("[d]")
    expect(frame).toContain("[enter]")
    expect(frame).toContain("[esc]")
    // ActionBar should be hidden
    expect(frame).not.toContain("[o]")
    expect(frame).not.toContain("[q]")
    // Disabled flags show ○
    expect(frame).toContain("○")
  })

  test("toggling a flag in picker updates display", async () => {
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={noop} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("f")
    await wait()

    expect(lastFrame()).toContain("[d] display ○")
    stdin.write("d")
    await wait()

    expect(lastFrame()).toContain("[d] display ●")
  })

  test("confirming flag picker returns to idle", async () => {
    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={noop} onStop={noop} onDetect={noopDetect} />,
    )

    stdin.write("f")
    await wait()
    expect(lastFrame()).toContain("Flags:")

    // Press enter to confirm
    stdin.write("\r")
    await wait()

    const frame = lastFrame()
    expect(frame).not.toContain("Flags:")
    expect(frame).toContain("[o]")
  })

  test("cancelling flag picker discards changes", async () => {
    let startFlags: string | undefined
    const onStart = async ({ flags }: StartSpec): Promise<TuiResult> => {
      startFlags = flags
      return { ok: true, info: activeInfo }
    }

    const { lastFrame, stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    // Open picker, toggle display on
    stdin.write("f")
    await wait()
    stdin.write("d")
    await wait()

    // Cancel with escape
    stdin.write("\u001B") // ESC
    await wait()

    // Start — should use defaults (no display)
    stdin.write("o")
    await wait()

    expect(startFlags).toBe("-is")
  })

  test("onStart receives session flags after picker confirm", async () => {
    let startFlags: string | undefined
    const onStart = async ({ flags }: StartSpec): Promise<TuiResult> => {
      startFlags = flags
      return { ok: true, info: { ...activeInfo, flags: "-dimsu" } }
    }

    const { stdin } = render(
      <App onResolveWatch={unresolved} initialInfo={null} onStart={onStart} onStop={noop} onDetect={noopDetect} />,
    )

    // Open picker, toggle display on, confirm
    stdin.write("f")
    await wait()
    stdin.write("d")
    await wait()
    stdin.write("\r")
    await wait()

    // Start — should include display
    stdin.write("o")
    await wait()

    expect(startFlags).toBe("-dis")
  })
})

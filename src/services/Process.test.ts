import { test, expect } from "bun:test"

// Bun.spawn without `env` passes the environment latte started with, not later edits to process.env,
// so the French locale has to be set on a fresh process.
test("exec prints ps dates in English when latte runs under a French locale", async () => {
  const script = `
    import { Effect } from "effect"
    import { ProcessService } from "${import.meta.dir}/Process.ts"
    const out = await Effect.runPromise(
      Effect.flatMap(ProcessService, (p) => p.exec(["ps", "-o", "lstart=", "-p", String(process.pid)])).pipe(Effect.provide(ProcessService.Default)),
    )
    process.stdout.write(out.trim())
  `
  const child = Bun.spawn([process.execPath, "-e", script], { env: { ...process.env, LC_ALL: "fr_FR.UTF-8" }, stdout: "pipe" })
  const out = await new Response(child.stdout).text()
  expect(await child.exited).toBe(0)
  expect(out).toMatch(/^(Mon|Tue|Wed|Thu|Fri|Sat|Sun) (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) /)
})

import { Console, Effect, Option } from "effect"
import { CaffeinateService } from "../services/Caffeinate.ts"
import { fail } from "../utils/exit.ts"
import { bold, green, dim } from "../utils/format.ts"
import { describeFlags } from "../utils/flags.ts"
import { formatDuration } from "../utils/duration.ts"

export const statusHandler = () =>
  Effect.gen(function* () {
    const svc = yield* CaffeinateService
    const info = yield* svc.detect()

    if (Option.isNone(info)) {
      yield* Console.log(`${bold("☕")} No caffeinate running`)
      return
    }

    const { flags, startTime, duration, remaining, watching, owner } = info.value
    const elapsed = Math.floor((Date.now() - startTime.getTime()) / 1000)

    yield* Console.log(`${bold("☕")} ${green("Active")} — ${describeFlags(flags)}`)
    if (owner.kind === "app") {
      yield* Console.log(`   Started by: ${owner.name} ${dim(`(PID ${owner.pid})`)}`)
    } else if (owner.kind === "unknown") {
      yield* Console.log("   Started by: another app")
    }
    yield* Console.log(`   Running for: ${formatDuration(elapsed)}`)

    if (watching !== null) {
      yield* Console.log(`   Until: ${watching.name} exits ${dim(`(PID ${watching.pid})`)}`)
    }
    if (duration !== null && remaining !== null) {
      yield* Console.log(`   Remaining: ${formatDuration(remaining)}`)
    } else if (watching === null) {
      yield* Console.log(`   Duration: ${dim("indefinite")}`)
    }
  }).pipe(
    Effect.catchAll((e: unknown) => fail(`Error: ${e instanceof Error ? e.message : String(e)}`)),
  )

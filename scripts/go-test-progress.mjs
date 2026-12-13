import { createInterface } from 'node:readline'
import { performance } from 'node:perf_hooks'

const activeTests = new Map()
const packageLogs = new Map()
let finished = 0
let sawTest = false

function reportProgress() {
  const oldest = activeTests.entries().next().value
  let detail = sawTest ? 'between tests' : 'waiting for the first test to start'
  if (oldest) {
    const [name, { started }] = oldest
    detail = `${name} running for ${Math.floor((performance.now() - started) / 1000)}s`
  }
  console.log(`[go test] ${finished} packages finished · ${detail}`)
}

function handleEvent(event) {
  const { Action, Package, Test, Output, Elapsed } = event
  if (Action === 'build-output') {
    process.stdout.write(Output)
    return
  }
  if (!Package) return

  const name = `${Package}/${Test}`
  if (Action === 'output') {
    if (!packageLogs.has(Package)) packageLogs.set(Package, [])
    packageLogs.get(Package).push(Output)
  } else if (Action === 'run' || Action === 'cont') {
    sawTest = true
    activeTests.set(name, { pkg: Package, started: performance.now() })
  } else if (Test) {
    if (['pause', 'skip', 'fail', 'pass'].includes(Action)) activeTests.delete(name)
  } else if (['skip', 'fail', 'pass'].includes(Action)) {
    if (Action === 'fail') process.stdout.write((packageLogs.get(Package) ?? []).join(''))
    packageLogs.delete(Package)
    for (const [key, test] of activeTests) {
      if (test.pkg === Package) activeTests.delete(key)
    }
    finished++
    console.log(`[go test] ${Action.toUpperCase()} ${Package} (${Elapsed ?? 0}s)`)
  }
}

reportProgress()
const heartbeat = setInterval(reportProgress, 30_000)
try {
  for await (const line of createInterface({ input: process.stdin, crlfDelay: Infinity })) {
    let event
    try {
      event = JSON.parse(line)
    } catch {
      console.log(line)
      continue
    }
    handleEvent(event)
  }
} finally {
  clearInterval(heartbeat)
  for (const lines of packageLogs.values()) process.stdout.write(lines.join(''))
}

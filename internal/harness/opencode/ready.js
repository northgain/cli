import { mkdir, rename, writeFile } from "node:fs/promises"

export default {
  id: "ng-ready",
  async setup() {
    await mkdir("/home/agent/.ng", { recursive: true })
    await writeFile("/home/agent/.ng/status.new", "ready\n")
    await rename("/home/agent/.ng/status.new", "/home/agent/.ng/status")
  },
}

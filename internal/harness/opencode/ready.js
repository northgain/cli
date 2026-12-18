import { mkdir, rename, writeFile } from "node:fs/promises"

export default {
  id: "ng-ready",
  async setup() {
    await mkdir("{{.StatusDir}}", { recursive: true })
    await writeFile("{{.StatusFile}}.new", "{{.Ready}}\n")
    await rename("{{.StatusFile}}.new", "{{.StatusFile}}")
  },
}

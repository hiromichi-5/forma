import { describe, expect, it } from "vitest"
import { diffLines } from "@/lib/line-diff"

const changed = (lines: { changed: boolean }[]) => lines.map((l) => l.changed)

describe("diffLines", () => {
  it("共通の行は changed にせず、片方にしかない行だけを changed にする", () => {
    const { a, b } = diffLines("挨拶\n電話を希望\n来週", "挨拶\nメールを希望\n来週\n追記")

    expect(changed(a)).toEqual([false, true, false])
    expect(changed(b)).toEqual([false, true, false, true])
  })

  it("同じ文章なら、どの行も changed にしない", () => {
    const { a, b } = diffLines("1行目\n2行目", "1行目\n2行目")

    expect(changed(a)).toEqual([false, false])
    expect(changed(b)).toEqual([false, false])
  })

  it("並べ替えた行は、共通部分列に入らなかった方を changed にする", () => {
    const { a, b } = diffLines("A\nB", "B\nA")

    expect(changed(a).filter(Boolean)).toHaveLength(1)
    expect(changed(b).filter(Boolean)).toHaveLength(1)
  })

  it("行数が多すぎる場合は、行の有無だけで比べる", () => {
    const many = Array.from({ length: 600 }, (_, i) => `行${i}`)
    const { a, b } = diffLines(many.join("\n"), [...many, "追記"].join("\n"))

    expect(changed(a).some(Boolean)).toBe(false)
    expect(changed(b).at(-1)).toBe(true)
  })
})

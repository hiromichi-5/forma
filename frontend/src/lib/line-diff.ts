export type DiffLine = {
  text: string
  /** もう一方の文章に対応する行がない。 */
  changed: boolean
}

// LCS の表は行数の積だけ大きくなるため、これを超えたら行の有無だけで比べる。
const MAX_TABLE_SIZE = 250_000

/** 2つの文章を行単位で比べ、それぞれの行がもう一方にもあるかを返す。 */
export function diffLines(a: string, b: string): { a: DiffLine[]; b: DiffLine[] } {
  const linesA = a.split("\n")
  const linesB = b.split("\n")

  if (linesA.length * linesB.length > MAX_TABLE_SIZE) {
    const setA = new Set(linesA)
    const setB = new Set(linesB)
    return {
      a: linesA.map((text) => ({ text, changed: !setB.has(text) })),
      b: linesB.map((text) => ({ text, changed: !setA.has(text) })),
    }
  }

  const n = linesA.length
  const m = linesB.length
  // lcs[i][j] は linesA[i:] と linesB[j:] の最長共通部分列の長さ。
  const lcs = Array.from({ length: n + 1 }, () => new Array<number>(m + 1).fill(0))
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      lcs[i][j] =
        linesA[i] === linesB[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1])
    }
  }

  const changedA = new Array<boolean>(n).fill(true)
  const changedB = new Array<boolean>(m).fill(true)
  let i = 0
  let j = 0
  while (i < n && j < m) {
    if (linesA[i] === linesB[j]) {
      changedA[i] = false
      changedB[j] = false
      i++
      j++
    } else if (lcs[i + 1][j] >= lcs[i][j + 1]) {
      i++
    } else {
      j++
    }
  }

  return {
    a: linesA.map((text, index) => ({ text, changed: changedA[index] })),
    b: linesB.map((text, index) => ({ text, changed: changedB[index] })),
  }
}

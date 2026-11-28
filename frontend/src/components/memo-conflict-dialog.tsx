import { useMemo } from "react"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Textarea } from "@/components/ui/textarea"
import { MAX_MEMO_LENGTH } from "@/hooks/use-ticket-memo"
import { diffLines, type DiffLine } from "@/lib/line-diff"
import { cn } from "@/lib/utils"

type MemoConflictDialogProps = {
  onClose: () => void
  /** 他のメンバーが保存した最新のメモ。開いている間に更新されれば追従する。 */
  latest: string
  /** 競合に気づいた時点の、操作者のメモ。 */
  mine: string
  /** 保存する内容。編集のたびに下書きとして退避される。 */
  value: string
  onChange: (value: string) => void
  /** 保存できたら true。直前にまた更新されていたら false。 */
  onSave: () => Promise<boolean>
  saving: boolean
}

/**
 * 他のメンバーと同時にメモを変更した時に、2つを見比べて保存する内容を決めるダイアログ。
 * もう一方にない行を色で示す。
 */
export function MemoConflictDialog({
  onClose,
  latest,
  mine,
  value,
  onChange,
  onSave,
  saving,
}: MemoConflictDialogProps) {
  const diff = useMemo(() => diffLines(latest, mine), [latest, mine])

  const handleSave = async () => {
    if (await onSave()) onClose()
  }

  const combine = () => onChange([latest, mine].filter((text) => text !== "").join("\n\n"))

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90vh] max-w-4xl overflow-y-auto sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle>メモの変更を見比べる</DialogTitle>
          <DialogDescription>
            他のメンバーが同時に変更しようとしました。2つを見比べて、保存する内容を決めてください。
          </DialogDescription>
        </DialogHeader>

        <div className="grid grid-cols-2 gap-4">
          <MemoPanel
            title="他のメンバーの最新のメモ"
            lines={diff.a}
            highlight="border-sky-500 bg-sky-100"
            onUse={() => onChange(latest)}
          />
          <MemoPanel
            title="あなたのメモ"
            lines={diff.b}
            highlight="border-emerald-500 bg-emerald-100"
            onUse={() => onChange(mine)}
          />
        </div>

        <div className="flex flex-col gap-2">
          <div className="flex items-center justify-between">
            <span className="text-sm font-medium">保存する内容</span>
            <Button variant="outline" size="sm" onClick={combine}>
              両方をつなげる
            </Button>
          </div>
          <Textarea
            aria-label="保存する内容"
            value={value}
            onChange={(e) => onChange(e.target.value)}
            maxLength={MAX_MEMO_LENGTH}
            className="h-40 resize-none"
          />
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={saving}>
            あとで決める
          </Button>
          <Button onClick={handleSave} disabled={saving}>
            {saving ? "保存中..." : "この内容で保存"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

type MemoPanelProps = {
  title: string
  lines: DiffLine[]
  highlight: string
  onUse: () => void
}

function MemoPanel({ title, lines, highlight, onUse }: MemoPanelProps) {
  const empty = lines.length === 1 && lines[0].text === ""
  return (
    <section aria-label={title} className="flex min-w-0 flex-col gap-2">
      <div className="flex items-center justify-between">
        <span className="text-sm font-medium">{title}</span>
        <Button variant="outline" size="sm" onClick={onUse}>
          この内容を使う
        </Button>
      </div>
      <div className="h-48 overflow-y-auto rounded-md border bg-muted/30 p-2 font-mono text-xs">
        {empty ? (
          <p className="text-muted-foreground">（空）</p>
        ) : (
          lines.map((line, index) => (
            <p
              key={index}
              className={cn(
                "min-h-4 px-1 break-words whitespace-pre-wrap",
                line.changed && highlight,
              )}
            >
              {line.text}
            </p>
          ))
        )}
      </div>
    </section>
  )
}

import { useState } from "react"
import { MemoConflictDialog } from "@/components/memo-conflict-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { MAX_MEMO_LENGTH, useTicketMemo } from "@/hooks/use-ticket-memo"

type TicketMemoProps = {
  formId: string
  ticketId: string
}

/** チケット詳細の、チーム内で共有するメモ欄。チケットが変わったら key で作り直す。 */
export function TicketMemo({ formId, ticketId }: TicketMemoProps) {
  const memo = useTicketMemo(formId, ticketId)
  // 見比べる時の「あなたのメモ」は、ダイアログで編集しても変わらないよう開いた時点の内容に固定する。
  const [comparing, setComparing] = useState<{ mine: string } | null>(null)

  const status =
    memo.saveState === "saving"
      ? "保存中..."
      : memo.saveState === "error"
        ? "保存できませんでした"
        : memo.hasUnsavedChanges && !memo.conflict
          ? "未保存の変更があります"
          : null

  return (
    <>
      <div className="mb-2 flex shrink-0 items-center gap-2">
        <Badge variant="secondary">メモ</Badge>
        <span className="text-xs text-muted-foreground">
          回答者には表示されません。チーム内で共有できます
        </span>
        {status && (
          <span className="ml-auto flex items-center gap-2 text-xs text-muted-foreground">
            {status}
            {memo.saveState !== "saving" && (
              <Button variant="link" size="sm" className="h-auto p-0 text-xs" onClick={memo.save}>
                保存
              </Button>
            )}
          </span>
        )}
      </div>
      {memo.conflict && (
        <div
          role="alert"
          className="mb-2 flex shrink-0 items-center gap-2 rounded-md bg-warning/10 px-3 py-2 text-xs"
        >
          <span className="min-w-0 flex-1">
            他のメンバーが同時に変更しようとしました。あなたの変更はまだ保存されていません。
          </span>
          <Button
            variant="link"
            size="sm"
            className="h-auto shrink-0 p-0 text-xs"
            onClick={() => setComparing({ mine: memo.value })}
          >
            見比べて決める
          </Button>
        </div>
      )}
      {comparing && (
        <MemoConflictDialog
          onClose={() => setComparing(null)}
          latest={memo.latest}
          mine={comparing.mine}
          value={memo.value}
          onChange={memo.change}
          onSave={() => memo.resolve(memo.value)}
          saving={memo.saveState === "saving"}
        />
      )}
      <Textarea
        placeholder="メモを入力..."
        aria-label="メモ"
        value={memo.value}
        onChange={(e) => memo.change(e.target.value)}
        onBlur={memo.save}
        maxLength={MAX_MEMO_LENGTH}
        disabled={!memo.isLoaded}
        className="min-h-10 flex-1 resize-none"
      />
    </>
  )
}

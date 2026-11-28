import { useEffect, useRef, useState } from "react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { hasApiErrorCode, toastApiError } from "@/lib/api-error"
import { refreshTicket, sendTicketUpdate } from "@/lib/ticket-update"
import { queryKeys } from "@/queries/keys"
import { ticketQueries } from "@/queries/tickets"
import type { TicketDetail } from "@/types"

export const MAX_MEMO_LENGTH = 10000

/** 保存していないメモ。保存に失敗しても入力を失わないよう、localStorage にも退避する。 */
type MemoDraft = {
  text: string
  /** 編集を始めた時点のサーバーのメモ。他のメンバーによる変更を見分けるのに使う。 */
  base: string
}

const draftKey = (ticketId: string) => `forma:ticket-memo-draft:${ticketId}`

function readDraft(ticketId: string): MemoDraft | null {
  try {
    const raw = localStorage.getItem(draftKey(ticketId))
    return raw ? (JSON.parse(raw) as MemoDraft) : null
  } catch {
    return null
  }
}

function writeDraft(ticketId: string, draft: MemoDraft | null) {
  try {
    if (draft) {
      localStorage.setItem(draftKey(ticketId), JSON.stringify(draft))
    } else {
      localStorage.removeItem(draftKey(ticketId))
    }
  } catch {
    // 保存できない環境では、画面の中の状態だけで続ける。
  }
}

export type MemoSaveState = "idle" | "saving" | "error"

/**
 * チケットのメモの編集。フォーカスが外れた時に保存する。
 * 編集中に他のメンバーがメモを変えていた場合は自動では保存せず、conflict で知らせる。
 * 操作者は2つを見比べて保存する内容を決め、resolve で保存する。
 */
export function useTicketMemo(formId: string, ticketId: string) {
  const queryClient = useQueryClient()
  const { data: detail } = useQuery(ticketQueries.detail(ticketId))
  const serverMemo = detail?.memo
  const [draft, setDraft] = useState<MemoDraft | null>(() => readDraft(ticketId))
  const draftRef = useRef(draft)
  const [saveState, setSaveState] = useState<MemoSaveState>("idle")

  // 描画を待たずに、SSE などで届いた最新の内容と比べる。
  const latestServerMemo = () =>
    queryClient.getQueryData<TicketDetail>(queryKeys.ticket(ticketId))?.memo

  const updateDraft = (next: MemoDraft | null) => {
    draftRef.current = next
    setDraft(next)
    writeDraft(ticketId, next)
  }

  // サーバーのメモが下書きと同じになったら、下書きは要らない。
  const pending = draft && draft.text !== serverMemo ? draft : null
  const conflict = pending !== null && serverMemo !== undefined && pending.base !== serverMemo

  useEffect(() => {
    if (draft && draft.text === serverMemo) writeDraft(ticketId, null)
  }, [draft, serverMemo, ticketId])

  const persist = async (target: MemoDraft, retryOnConflict: boolean): Promise<boolean> => {
    setSaveState("saving")
    try {
      await sendTicketUpdate(queryClient, formId, ticketId, { memo: target.text })
      // 保存中に続けて入力していた場合は、その入力を下書きとして残す。
      if (draftRef.current?.text === target.text) updateDraft(null)
      setSaveState("idle")
      return true
    } catch (error) {
      if (!hasApiErrorCode(error, "TICKET_VERSION_CONFLICT")) {
        console.error("Failed to save memo:", error)
        toastApiError(error, {}, "メモを保存できませんでした")
        setSaveState("error")
        return false
      }
      let latest
      try {
        latest = await refreshTicket(queryClient, ticketId)
      } catch (refreshError) {
        console.error("Failed to refresh ticket:", refreshError)
        toastApiError(refreshError, {}, "メモを保存できませんでした")
        setSaveState("error")
        return false
      }
      // メモ以外の項目だけが変わっていたなら、最新の version で送り直せば足りる。
      if (retryOnConflict && latest.memo === target.base) {
        return persist(target, false)
      }
      setSaveState("idle")
      return false
    }
  }

  const change = (text: string) => {
    const server = latestServerMemo()
    if (server === undefined) return
    updateDraft({ text, base: draftRef.current?.base ?? server })
  }

  const save = async () => {
    const current = draftRef.current
    const server = latestServerMemo()
    if (!current || server === undefined || saveState === "saving") return
    if (current.text === server) {
      updateDraft(null)
      return
    }
    if (current.base !== server) return
    await persist(current, true)
  }

  /**
   * 競合を解決した内容を、いま見えている最新のメモを土台にして保存する。
   * 保存の直前にまた他のメンバーがメモを変えていたら false を返し、競合の状態に戻る。
   */
  const resolve = async (text: string): Promise<boolean> => {
    const server = latestServerMemo()
    if (server === undefined) return false
    if (text === server) {
      updateDraft(null)
      setSaveState("idle")
      return true
    }
    const rebased = { text, base: server }
    updateDraft(rebased)
    return persist(rebased, false)
  }

  return {
    value: pending?.text ?? serverMemo ?? "",
    latest: serverMemo ?? "",
    isLoaded: serverMemo !== undefined,
    hasUnsavedChanges: pending !== null,
    conflict,
    saveState,
    change,
    save,
    resolve,
  }
}

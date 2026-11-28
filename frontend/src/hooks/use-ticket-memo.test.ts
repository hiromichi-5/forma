import { act, renderHook, waitFor } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { ApiError, apiClient } from "@/lib/api"
import { useTicketMemo } from "@/hooks/use-ticket-memo"
import { queryKeys } from "@/queries/keys"
import { ticketDetail } from "@/test/factories"
import { createQueryWrapper } from "@/test/query"
import type { TicketDetail } from "@/types"

const FORM = "form-1"
const conflict = new ApiError(409, { code: "TICKET_VERSION_CONFLICT" })
const draftKey = (ticketId: string) => `forma:ticket-memo-draft:${ticketId}`
const updated = (ticket: TicketDetail) => ({ ...ticket, notification_results: [] })

const setup = (ticket: TicketDetail) => {
  vi.spyOn(apiClient, "getTicket").mockResolvedValue(ticket)
  const query = createQueryWrapper()
  const hook = renderHook(() => useTicketMemo(FORM, ticket.id), query)
  return { ...hook, client: query.client }
}

beforeEach(() => {
  localStorage.clear()
  vi.spyOn(console, "error").mockImplementation(() => undefined)
})

describe("useTicketMemo", () => {
  it("フォーカスが外れたら、手元の version を付けて保存し、下書きを消す", async () => {
    const ticket = ticketDetail({ memo: "", version: 1 })
    const updateTicket = vi
      .spyOn(apiClient, "updateTicket")
      .mockResolvedValue(updated({ ...ticket, memo: "折り返し希望", version: 2 }))

    const { result } = setup(ticket)
    await waitFor(() => expect(result.current.isLoaded).toBe(true))

    act(() => result.current.change("折り返し希望"))
    expect(localStorage.getItem(draftKey(ticket.id))).not.toBeNull()

    await act(() => result.current.save())

    expect(updateTicket).toHaveBeenCalledWith(ticket.id, { memo: "折り返し希望", version: 1 })
    expect(result.current.value).toBe("折り返し希望")
    expect(result.current.hasUnsavedChanges).toBe(false)
    expect(localStorage.getItem(draftKey(ticket.id))).toBeNull()
  })

  it("変更がなければ保存しない", async () => {
    const ticket = ticketDetail({ memo: "既存" })
    const updateTicket = vi.spyOn(apiClient, "updateTicket")

    const { result } = setup(ticket)
    await waitFor(() => expect(result.current.isLoaded).toBe(true))

    act(() => result.current.change("既存"))
    await act(() => result.current.save())

    expect(updateTicket).not.toHaveBeenCalled()
  })

  it("メモ以外の項目だけが先に更新されていたら、最新の version で送り直す", async () => {
    const ticket = ticketDetail({ memo: "", version: 1 })
    const latest = { ...ticket, priority: "high" as const, version: 2 }
    vi.spyOn(apiClient, "getTicket").mockResolvedValueOnce(ticket).mockResolvedValueOnce(latest)
    const updateTicket = vi
      .spyOn(apiClient, "updateTicket")
      .mockRejectedValueOnce(conflict)
      .mockResolvedValueOnce(updated({ ...latest, memo: "追記", version: 3 }))

    const query = createQueryWrapper()
    const { result } = renderHook(() => useTicketMemo(FORM, ticket.id), query)
    await waitFor(() => expect(result.current.isLoaded).toBe(true))

    act(() => result.current.change("追記"))
    await act(() => result.current.save())

    expect(updateTicket).toHaveBeenLastCalledWith(ticket.id, { memo: "追記", version: 2 })
    expect(result.current.conflict).toBe(false)
    expect(result.current.hasUnsavedChanges).toBe(false)
  })

  it("編集中に他のメンバーがメモを変えたら、自動では保存せず下書きを残して知らせる", async () => {
    const ticket = ticketDetail({ memo: "元のメモ", version: 1 })
    const updateTicket = vi.spyOn(apiClient, "updateTicket")

    const { result, client } = setup(ticket)
    await waitFor(() => expect(result.current.isLoaded).toBe(true))

    act(() => result.current.change("自分の追記"))
    // SSE で他のメンバーの更新が届いた状態。
    act(() => {
      client.setQueryData(queryKeys.ticket(ticket.id), {
        ...ticket,
        memo: "他のメンバーのメモ",
        version: 2,
      })
    })
    await act(() => result.current.save())

    expect(updateTicket).not.toHaveBeenCalled()
    // Query は変更の通知をまとめて行うため、再描画を待つ。
    await waitFor(() => expect(result.current.conflict).toBe(true))
    expect(result.current.value).toBe("自分の追記")
    expect(result.current.latest).toBe("他のメンバーのメモ")
    expect(JSON.parse(localStorage.getItem(draftKey(ticket.id)) ?? "null")).toEqual({
      text: "自分の追記",
      base: "元のメモ",
    })
  })

  it("保存の直前に他のメンバーがメモを変えていたら、409 の後に競合として知らせる", async () => {
    const ticket = ticketDetail({ memo: "元のメモ", version: 1 })
    const latest = { ...ticket, memo: "他のメンバーのメモ", version: 2 }
    vi.spyOn(apiClient, "getTicket").mockResolvedValueOnce(ticket).mockResolvedValueOnce(latest)
    const updateTicket = vi.spyOn(apiClient, "updateTicket").mockRejectedValue(conflict)

    const query = createQueryWrapper()
    const { result } = renderHook(() => useTicketMemo(FORM, ticket.id), query)
    await waitFor(() => expect(result.current.isLoaded).toBe(true))

    act(() => result.current.change("自分の追記"))
    await act(() => result.current.save())

    expect(updateTicket).toHaveBeenCalledTimes(1)
    expect(result.current.conflict).toBe(true)
    expect(result.current.value).toBe("自分の追記")
  })

  const conflicted = async (ticket: TicketDetail, others: TicketDetail) => {
    const hook = setup(ticket)
    await waitFor(() => expect(hook.result.current.isLoaded).toBe(true))
    act(() => hook.result.current.change("自分の追記"))
    act(() => {
      hook.client.setQueryData(queryKeys.ticket(ticket.id), others)
    })
    await waitFor(() => expect(hook.result.current.conflict).toBe(true))
    return hook
  }

  it("競合を解決した内容を、最新の version で保存する", async () => {
    const ticket = ticketDetail({ memo: "元のメモ", version: 1 })
    const others = { ...ticket, memo: "他のメンバーのメモ", version: 2 }
    const merged = "他のメンバーのメモ\n自分の追記"
    const updateTicket = vi
      .spyOn(apiClient, "updateTicket")
      .mockResolvedValue(updated({ ...others, memo: merged, version: 3 }))
    const { result } = await conflicted(ticket, others)

    let saved = false
    await act(async () => {
      saved = await result.current.resolve(merged)
    })

    expect(saved).toBe(true)
    expect(updateTicket).toHaveBeenCalledWith(ticket.id, { memo: merged, version: 2 })
    expect(result.current.conflict).toBe(false)
    expect(result.current.value).toBe(merged)
    expect(localStorage.getItem(draftKey(ticket.id))).toBeNull()
  })

  it("最新のメモをそのまま選んだら、送らずに下書きを捨てる", async () => {
    const ticket = ticketDetail({ memo: "元のメモ", version: 1 })
    const others = { ...ticket, memo: "他のメンバーのメモ", version: 2 }
    const updateTicket = vi.spyOn(apiClient, "updateTicket")
    const { result } = await conflicted(ticket, others)

    await act(() => result.current.resolve("他のメンバーのメモ"))

    expect(updateTicket).not.toHaveBeenCalled()
    expect(result.current.conflict).toBe(false)
    expect(result.current.value).toBe("他のメンバーのメモ")
    expect(localStorage.getItem(draftKey(ticket.id))).toBeNull()
  })

  it("解決した内容の保存の直前にまた更新されていたら、false を返して競合の状態に戻る", async () => {
    const ticket = ticketDetail({ memo: "元のメモ", version: 1 })
    const others = { ...ticket, memo: "他のメンバーのメモ", version: 2 }
    const again = { ...ticket, memo: "さらに更新されたメモ", version: 3 }
    vi.spyOn(apiClient, "updateTicket").mockRejectedValue(conflict)
    const { result } = await conflicted(ticket, others)
    vi.spyOn(apiClient, "getTicket").mockResolvedValue(again)

    let saved = true
    await act(async () => {
      saved = await result.current.resolve("解決した内容")
    })

    expect(saved).toBe(false)
    await waitFor(() => expect(result.current.latest).toBe("さらに更新されたメモ"))
    expect(result.current.conflict).toBe(true)
    expect(result.current.value).toBe("解決した内容")
  })

  it("保存に失敗しても、退避した下書きを次に開いた時に復元する", async () => {
    const ticket = ticketDetail({ memo: "", version: 1 })
    vi.spyOn(apiClient, "updateTicket").mockRejectedValue(
      new ApiError(0, { code: "NETWORK_ERROR" }),
    )

    const first = setup(ticket)
    await waitFor(() => expect(first.result.current.isLoaded).toBe(true))
    act(() => first.result.current.change("書きかけ"))
    await act(() => first.result.current.save())
    expect(first.result.current.saveState).toBe("error")
    first.unmount()

    const second = setup(ticket)
    await waitFor(() => expect(second.result.current.isLoaded).toBe(true))

    expect(second.result.current.value).toBe("書きかけ")
    expect(second.result.current.hasUnsavedChanges).toBe(true)
  })
})

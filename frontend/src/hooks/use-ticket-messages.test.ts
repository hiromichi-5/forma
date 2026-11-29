import { act, renderHook, waitFor } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { toast } from "sonner"
import { ApiError, apiClient } from "@/lib/api"
import { useTicketMessages } from "@/hooks/use-ticket-messages"
import { ticketMessage } from "@/test/factories"
import { createQueryWrapper } from "@/test/query"

const TICKET = "ticket-1"

const setup = () => {
  const first = ticketMessage({ ticket_id: TICKET, created_at: "2026-11-01T00:00:00Z" })
  vi.spyOn(apiClient, "getTicketMessages").mockResolvedValue({ messages: [first] })
  const hook = renderHook(() => useTicketMessages(TICKET), createQueryWrapper())
  return { ...hook, first }
}

beforeEach(() => {
  vi.restoreAllMocks()
})

describe("useTicketMessages", () => {
  it("送信したメッセージを一覧の末尾に加える", async () => {
    const { result, first } = setup()
    await waitFor(() => expect(result.current.isLoading).toBe(false))
    const sent = ticketMessage({ ticket_id: TICKET, created_at: "2026-11-02T00:00:00Z" })
    const sendTicketMessage = vi.spyOn(apiClient, "sendTicketMessage").mockResolvedValue(sent)

    let ok = false
    await act(async () => {
      ok = await result.current.send("こんにちは")
    })

    expect(ok).toBe(true)
    expect(sendTicketMessage).toHaveBeenCalledWith(TICKET, { body: "こんにちは" })
    expect(result.current.messages.map((m) => m.id)).toEqual([first.id, sent.id])
  })

  it("送信が拒否されたら false を返し、理由を知らせる", async () => {
    const { result } = setup()
    await waitFor(() => expect(result.current.isLoading).toBe(false))
    vi.spyOn(apiClient, "sendTicketMessage").mockRejectedValue(
      new ApiError(409, { code: "RESPONDENT_EMAIL_MISSING" }),
    )
    const toastError = vi.spyOn(toast, "error").mockImplementation(() => "")

    let ok = true
    await act(async () => {
      ok = await result.current.send("こんにちは")
    })

    expect(ok).toBe(false)
    expect(toastError).toHaveBeenCalledWith("回答者のメールアドレスがないため送信できません")
    expect(result.current.messages).toHaveLength(1)
  })

  it("再送したメッセージの状態を差し替える", async () => {
    const { result, first } = setup()
    await waitFor(() => expect(result.current.isLoading).toBe(false))
    vi.spyOn(apiClient, "resendTicketMessage").mockResolvedValue({ ...first, status: "sent" })

    await act(() => result.current.resend(first.id))

    expect(result.current.messages).toEqual([{ ...first, status: "sent" }])
    expect(result.current.resendingId).toBeNull()
  })
})

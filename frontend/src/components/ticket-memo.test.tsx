import { act, render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { TicketMemo } from "@/components/ticket-memo"
import { apiClient } from "@/lib/api"
import { queryKeys } from "@/queries/keys"
import { ticketDetail } from "@/test/factories"
import { createQueryWrapper } from "@/test/query"

beforeEach(() => {
  localStorage.clear()
})

describe("TicketMemo", () => {
  it("競合したら2つを見比べ、片方を土台に編集した内容を保存できる", async () => {
    const user = userEvent.setup()
    const ticket = ticketDetail({ memo: "元のメモ", version: 1 })
    const others = { ...ticket, memo: "元のメモ\n電話は不要", version: 2 }
    vi.spyOn(apiClient, "getTicket").mockResolvedValue(ticket)
    const updateTicket = vi
      .spyOn(apiClient, "updateTicket")
      .mockImplementation((_, body) =>
        Promise.resolve({ ...others, memo: body.memo ?? "", version: 3, notification_results: [] }),
      )
    const { client, wrapper: Wrapper } = createQueryWrapper()
    render(
      <Wrapper>
        <TicketMemo formId={ticket.form_id} ticketId={ticket.id} />
      </Wrapper>,
    )

    const memo = await screen.findByLabelText("メモ")
    await waitFor(() => expect(memo).toBeEnabled())
    await user.type(memo, "\n来週に折り返す")
    act(() => {
      client.setQueryData(queryKeys.ticket(ticket.id), others)
    })
    await user.click(await screen.findByRole("button", { name: "見比べて決める" }))

    const latestPanel = screen.getByRole("region", { name: "他のメンバーの最新のメモ" })
    const minePanel = screen.getByRole("region", { name: "あなたのメモ" })
    expect(within(latestPanel).getByText("電話は不要")).toBeInTheDocument()
    expect(within(minePanel).getByText("来週に折り返す")).toBeInTheDocument()

    await user.click(within(latestPanel).getByRole("button", { name: "この内容を使う" }))
    const editor = screen.getByLabelText("保存する内容")
    expect(editor).toHaveValue("元のメモ\n電話は不要")
    await user.type(editor, "\n来週に折り返す")
    await user.click(screen.getByRole("button", { name: "この内容で保存" }))

    expect(updateTicket).toHaveBeenCalledWith(ticket.id, {
      memo: "元のメモ\n電話は不要\n来週に折り返す",
      version: 2,
    })
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "この内容で保存" })).not.toBeInTheDocument(),
    )
    expect(screen.queryByRole("button", { name: "見比べて決める" })).not.toBeInTheDocument()
  })
})

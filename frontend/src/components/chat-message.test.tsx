import { render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"
import { ChatMessage } from "@/components/chat-message"
import { ticketMessage } from "@/test/factories"

describe("ChatMessage", () => {
  it("折りたたんだ引用は、操作すると表示される", async () => {
    const user = userEvent.setup()
    const message = ticketMessage({
      direction: "inbound",
      status: "received",
      body: "明日の午後でお願いします。",
      quoted_body: "> ご都合のよい日時を教えてください。",
    })
    render(<ChatMessage message={message} />)

    expect(screen.queryByText(message.quoted_body!)).toBeNull()
    await user.click(screen.getByRole("button", { name: "引用を表示" }))
    expect(screen.getByText(message.quoted_body!)).toBeInTheDocument()
  })

  it("自動返信、別のアドレスからの返信、添付を、通常の返信と区別して表示する", () => {
    const message = ticketMessage({
      direction: "inbound",
      status: "received",
      is_auto_reply: true,
      sender_mismatch: true,
      from_address: "other@example.com",
      attachments: [{ filename: "photo.jpg", content_type: "image/jpeg", size: 2048 }],
    })
    render(<ChatMessage message={message} />)

    expect(screen.getByText("自動返信")).toBeInTheDocument()
    expect(screen.getByText("別のアドレスからの返信: other@example.com")).toBeInTheDocument()
    expect(screen.getByText("photo.jpg")).toBeInTheDocument()
    expect(screen.getByText("2.0 KB")).toBeInTheDocument()
  })

  it("送信に失敗したメッセージは再送できる", async () => {
    const user = userEvent.setup()
    const onResend = vi.fn()
    const message = ticketMessage({ status: "failed", failure_reason: "timeout" })
    render(<ChatMessage message={message} onResend={onResend} />)

    expect(screen.getByText("送信できませんでした")).toBeInTheDocument()
    await user.click(screen.getByRole("button", { name: "再送" }))
    expect(onResend).toHaveBeenCalledWith(message.id)
  })

  it("バウンスしたメッセージは、再送できずに届かなかったことを表示する", () => {
    render(<ChatMessage message={ticketMessage({ status: "bounced" })} onResend={vi.fn()} />)

    expect(screen.getByText("相手に届きませんでした")).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "再送" })).toBeNull()
  })
})

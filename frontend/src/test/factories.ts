import type { TicketDetail, TicketMessage, TicketSummary } from "@/types"

let seq = 0

/** テスト用のチケット。必要な項目だけ上書きして使う。 */
export function ticketSummary(overrides: Partial<TicketSummary> = {}): TicketSummary {
  seq += 1
  return {
    id: `ticket-${seq}`,
    form_id: "form-1",
    form_title: "フォーム",
    response_id: `response-${seq}`,
    respondent_email: `user${seq}@example.com`,
    status: { id: "status-open", name: "未対応", color: "#EF4444" },
    priority: "medium",
    title: `回答 ${seq}`,
    assignee: null,
    submitted_at: `2026-10-${String(seq).padStart(2, "0")}T00:00:00Z`,
    created_at: "2026-10-01T00:00:00Z",
    updated_at: "2026-10-01T00:00:00Z",
    version: 1,
    memo: "",
    awaiting_reply: false,
    ...overrides,
  }
}

export function ticketDetail(overrides: Partial<TicketDetail> = {}): TicketDetail {
  return { ...ticketSummary(overrides), answers: [], notifications: [], ...overrides }
}

export function ticketMessage(overrides: Partial<TicketMessage> = {}): TicketMessage {
  seq += 1
  return {
    id: `message-${seq}`,
    ticket_id: "ticket-1",
    direction: "outbound",
    status: "sent",
    sender_name: "担当者",
    from_address: "no-reply@forma.example.com",
    body: `本文 ${seq}`,
    quoted_body: null,
    is_auto_reply: false,
    sender_mismatch: false,
    attachments: [],
    failure_reason: null,
    created_at: `2026-11-${String((seq % 28) + 1).padStart(2, "0")}T00:00:00Z`,
    ...overrides,
  }
}

import { useEffect } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { API_BASE_URL } from "@/lib/api"
import { applyTicketMessage, applyTicketUpdate } from "@/lib/ticket-cache"
import type { TicketMessageEvent, TicketUpdatedEvent } from "@/types"

function parseEvent<T>(e: MessageEvent<string>): T | null {
  try {
    return JSON.parse(e.data) as T
  } catch (error) {
    console.error(`Failed to parse ${e.type} event:`, error)
    return null
  }
}

/**
 * 他のメンバーによるチケットの更新と、回答者とのメッセージの送受信を SSE で受け取り、
 * 表示中の一覧と詳細に反映する。
 */
export function useTicketStream(formId: string | null) {
  const queryClient = useQueryClient()

  useEffect(() => {
    if (!formId) return

    const es = new EventSource(`${API_BASE_URL}/v1/forms/${formId}/stream`, {
      withCredentials: true,
    })

    es.addEventListener("ticket_updated", (e: MessageEvent<string>) => {
      const event = parseEvent<TicketUpdatedEvent>(e)
      if (event) applyTicketUpdate(queryClient, event.ticket)
    })
    const onMessage = (e: MessageEvent<string>) => {
      const event = parseEvent<TicketMessageEvent>(e)
      if (event) applyTicketMessage(queryClient, event.message)
    }
    es.addEventListener("message_created", onMessage)
    es.addEventListener("message_updated", onMessage)

    return () => es.close()
  }, [formId, queryClient])
}

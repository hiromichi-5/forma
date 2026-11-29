import { useState } from "react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { apiClient } from "@/lib/api"
import { toastApiError, type ApiErrorMessageMap } from "@/lib/api-error"
import { applyTicketMessage } from "@/lib/ticket-cache"
import { ticketQueries } from "@/queries/tickets"
import type { TicketMessage } from "@/types"

export const MAX_MESSAGE_LENGTH = 10000

const EMPTY_MESSAGES: TicketMessage[] = []

const ERROR_MESSAGES: ApiErrorMessageMap = {
  VALIDATION_ERROR: `本文は${MAX_MESSAGE_LENGTH.toLocaleString()}文字以内で入力してください`,
  RESPONDENT_EMAIL_MISSING: "回答者のメールアドレスがないため送信できません",
  MESSAGE_NOT_RESENDABLE: "このメッセージは再送できません",
  RESOURCE_HIDDEN: "回答が見つかりません",
}

/**
 * 回答者とのメッセージの取得、送信、再送。
 * 他のメンバーの送信や受信、配信状態の変化は useTicketStream が同じキャッシュに反映する。
 */
export function useTicketMessages(ticketId: string | null) {
  const queryClient = useQueryClient()
  const {
    data: messages = EMPTY_MESSAGES,
    isPending,
    error,
  } = useQuery({ ...ticketQueries.messages(ticketId ?? ""), enabled: Boolean(ticketId) })
  const [isSending, setIsSending] = useState(false)
  const [resendingId, setResendingId] = useState<string | null>(null)

  /** 送信できたら true を返す。Resend への送信に失敗したメッセージも、再送できる形で保存されるため true になる。 */
  const send = async (body: string): Promise<boolean> => {
    if (!ticketId) return false
    setIsSending(true)
    try {
      const message = await apiClient.sendTicketMessage(ticketId, { body })
      applyTicketMessage(queryClient, message)
      return true
    } catch (e) {
      toastApiError(e, ERROR_MESSAGES, "メッセージを送信できませんでした")
      return false
    } finally {
      setIsSending(false)
    }
  }

  const resend = async (messageId: string) => {
    if (!ticketId) return
    setResendingId(messageId)
    try {
      applyTicketMessage(queryClient, await apiClient.resendTicketMessage(ticketId, messageId))
    } catch (e) {
      toastApiError(e, ERROR_MESSAGES, "メッセージを再送できませんでした")
    } finally {
      setResendingId(null)
    }
  }

  return { messages, isLoading: isPending, error, send, isSending, resend, resendingId }
}

import type { QueryClient } from "@tanstack/react-query"
import { apiClient } from "@/lib/api"
import { applyTicketUpdate, findCachedTicket } from "@/lib/ticket-cache"
import { ticketQueries } from "@/queries/tickets"
import type { NotificationResult, TicketDetail, UpdateTicketRequest } from "@/types"

export type TicketChange = Omit<UpdateTicketRequest, "version">

/**
 * 手元で把握している最新の version を付けて更新を送る。
 * 他のメンバーが先に更新していれば、サーバーが TICKET_VERSION_CONFLICT を返す。
 */
export async function sendTicketUpdate(
  queryClient: QueryClient,
  formId: string,
  ticketId: string,
  change: TicketChange,
): Promise<{ detail: TicketDetail; notificationResults: NotificationResult[] }> {
  const current =
    findCachedTicket(queryClient, formId, ticketId) ??
    (await queryClient.fetchQuery(ticketQueries.detail(ticketId)))
  const { notification_results, ...detail } = await apiClient.updateTicket(ticketId, {
    ...change,
    version: current.version,
  })
  applyTicketUpdate(queryClient, detail)
  return { detail, notificationResults: notification_results }
}

/** 競合した時に、サーバーの最新の内容を取り直してキャッシュに反映する。 */
export async function refreshTicket(
  queryClient: QueryClient,
  ticketId: string,
): Promise<TicketDetail> {
  const latest = await apiClient.getTicket(ticketId)
  applyTicketUpdate(queryClient, latest)
  return latest
}

/** 最新の内容に、変更しようとした値がすでに入っているか。 */
export function isChangeApplied(ticket: TicketDetail, change: TicketChange): boolean {
  return (
    (change.status_id === undefined || change.status_id === ticket.status.id) &&
    (change.assignee_id === undefined || change.assignee_id === (ticket.assignee?.id ?? null)) &&
    (change.priority === undefined || change.priority === ticket.priority) &&
    (change.memo === undefined || change.memo === ticket.memo)
  )
}

import { useState } from "react"
import { formatDistanceToNow } from "date-fns"
import { ja } from "date-fns/locale"
import { Paperclip, RotateCw } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { formatFileSize } from "@/lib/ticket-display"
import { cn } from "@/lib/utils"
import type { MessageAttachment, TicketMessage } from "@/types"

type ChatMessageProps = {
  message: TicketMessage
  onResend?: (messageId: string) => void
  isResending?: boolean
}

/** タイムラインの1件のメッセージ。担当者が送ったものは右、回答者から届いたものは左に寄せる。 */
export function ChatMessage({ message, onResend, isResending = false }: ChatMessageProps) {
  const [showQuote, setShowQuote] = useState(false)
  const outbound = message.direction === "outbound"
  const undelivered = message.status === "failed" || message.status === "bounced"

  return (
    <div className={cn("flex flex-col gap-1", outbound ? "items-end" : "items-start")}>
      <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <span className="font-medium">{message.sender_name}</span>
        {message.is_auto_reply && <Badge variant="secondary">自動返信</Badge>}
        <span>
          {formatDistanceToNow(new Date(message.created_at), { addSuffix: true, locale: ja })}
        </span>
      </div>
      {message.sender_mismatch && (
        <p className="text-xs text-amber-700">別のアドレスからの返信: {message.from_address}</p>
      )}
      <div
        className={cn(
          "max-w-[80%] rounded-2xl px-3 py-2 text-sm",
          outbound ? "bg-primary text-primary-foreground" : "bg-muted",
          message.is_auto_reply && "bg-muted/50 text-muted-foreground",
          undelivered && "border border-destructive",
        )}
      >
        <p className="break-words whitespace-pre-wrap">{message.body}</p>
        {message.quoted_body && (
          <div className="mt-2">
            <button
              type="button"
              className="text-xs underline opacity-80 hover:opacity-100"
              onClick={() => setShowQuote((v) => !v)}
              aria-expanded={showQuote}
            >
              {showQuote ? "引用を隠す" : "引用を表示"}
            </button>
            {showQuote && (
              <p className="mt-1 border-l-2 pl-2 text-xs break-words whitespace-pre-wrap opacity-80">
                {message.quoted_body}
              </p>
            )}
          </div>
        )}
        {message.attachments.length > 0 && <AttachmentList attachments={message.attachments} />}
      </div>
      {outbound && (
        <DeliveryStatus message={message} onResend={onResend} isResending={isResending} />
      )}
    </div>
  )
}

function AttachmentList({ attachments }: { attachments: MessageAttachment[] }) {
  return (
    <ul className="mt-2 space-y-1 border-t pt-2 text-xs" aria-label="添付ファイル">
      {attachments.map((attachment, index) => (
        <li key={`${attachment.filename}-${index}`} className="flex items-center gap-1">
          <Paperclip className="h-3 w-3 shrink-0" />
          <span className="truncate">{attachment.filename}</span>
          <span className="shrink-0 opacity-70">{formatFileSize(attachment.size)}</span>
        </li>
      ))}
    </ul>
  )
}

function DeliveryStatus({ message, onResend, isResending }: ChatMessageProps) {
  switch (message.status) {
    case "sending":
      return <span className="text-xs text-muted-foreground">送信中</span>
    case "failed":
      return (
        <div className="flex items-center gap-2 text-xs text-destructive">
          <span title={message.failure_reason ?? undefined}>送信できませんでした</span>
          {onResend && (
            <Button
              variant="outline"
              size="sm"
              className="h-6 gap-1 px-2 text-xs"
              onClick={() => onResend(message.id)}
              disabled={isResending}
            >
              <RotateCw className="h-3 w-3" />
              再送
            </Button>
          )}
        </div>
      )
    case "bounced":
      return (
        <span className="text-xs text-destructive" title={message.failure_reason ?? undefined}>
          相手に届きませんでした
        </span>
      )
    default:
      return null
  }
}

import { MessageCircle } from "lucide-react"
import { Badge } from "@/components/ui/badge"

/** 回答者からの返信に、まだ担当者が返信していないことを示す。 */
export function AwaitingReplyBadge() {
  return (
    <Badge className="gap-1 border-transparent bg-blue-100 text-blue-700">
      <MessageCircle aria-hidden="true" />
      返信あり
    </Badge>
  )
}

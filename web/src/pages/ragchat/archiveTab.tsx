import { useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { Can } from "@/framework/auth/Can"
import { Button } from "@/framework/ui/button"
import { Input } from "@/framework/ui/input"
import { useArchiveStats, usePurgeArchive, useRunArchive } from "./api"

function Stat({ label, value }: { label: string; value: number | string }) {
  return (
    <div className="rounded-lg border border-border bg-card p-4">
      <div className="text-xs text-muted-foreground">{label}</div>
      <div className="mt-1 text-2xl font-semibold tabular-nums text-foreground">{value}</div>
    </div>
  )
}

/** 会话归档：查看归档概览、按保留期执行归档与清理。 */
export default function ArchiveTab() {
  const { t } = useTranslation()
  const { data, isLoading } = useArchiveStats()
  const run = useRunArchive()
  const purge = usePurgeArchive()
  const [beforeDays, setBeforeDays] = useState(90)
  const [keepDays, setKeepDays] = useState(365)

  const onRun = async () => {
    try {
      const r = await run.mutateAsync({ beforeDays, limit: 200 })
      toast.success(t("ragchat.archive.runOk") + " · " + r.conversations + " / " + r.messages)
    } catch {
      toast.error(t("common.operateFailed"))
    }
  }

  const onPurge = async () => {
    try {
      const r = await purge.mutateAsync({ keepDays })
      toast.success(t("ragchat.archive.purgeOk") + " · " + r.purged)
    } catch {
      toast.error(t("common.operateFailed"))
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-muted-foreground">{t("ragchat.archive.note")}</p>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <Stat label={t("ragchat.archive.archivedConversations")} value={isLoading ? "-" : data?.archivedConversations ?? 0} />
        <Stat label={t("ragchat.archive.archivedMessages")} value={isLoading ? "-" : data?.archivedMessages ?? 0} />
        <Stat label={t("ragchat.archive.liveMessages")} value={isLoading ? "-" : data?.liveMessages ?? 0} />
      </div>

      <div className="flex flex-wrap items-end gap-3 rounded-lg border border-border p-4">
        <label className="flex flex-col gap-1 text-sm">
          <span className="text-muted-foreground">{t("ragchat.archive.beforeDays")}</span>
          <Input type="number" className="md:w-32" value={beforeDays} onChange={(e) => setBeforeDays(Number(e.target.value))} />
        </label>
        <Can perm="ragchat:edit">
          <Button onClick={() => void onRun()} disabled={run.isPending}>
            {t("ragchat.archive.run")}
          </Button>
        </Can>
      </div>

      <div className="flex flex-wrap items-end gap-3 rounded-lg border border-border p-4">
        <label className="flex flex-col gap-1 text-sm">
          <span className="text-muted-foreground">{t("ragchat.archive.keepDays")}</span>
          <Input type="number" className="md:w-32" value={keepDays} onChange={(e) => setKeepDays(Number(e.target.value))} />
        </label>
        <Can perm="ragchat:delete">
          <Button variant="outline" onClick={() => void onPurge()} disabled={purge.isPending}>
            {t("ragchat.archive.purge")}
          </Button>
        </Can>
      </div>
    </div>
  )
}
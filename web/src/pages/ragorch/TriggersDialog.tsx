import { useEffect, useState } from "react"
import { Pencil, Play, Plus, ScrollText, Trash2 } from "lucide-react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { Can } from "@/framework/auth/Can"
import { useConfirm } from "@/framework/components/ConfirmDialog"
import { DataTable, type Column } from "@/framework/components/DataTable"
import { ResponsiveDialog } from "@/framework/components/ResponsiveDialog"
import { Badge } from "@/framework/ui/badge"
import { Button } from "@/framework/ui/button"
import { Input } from "@/framework/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/framework/ui/select"
import { Switch } from "@/framework/ui/switch"
import { Textarea } from "@/framework/ui/textarea"
import {
  useDeleteTrigger,
  useFireTrigger,
  useSaveTrigger,
  useTriggerLogs,
  useTriggers,
  useWorkflowList,
  type Trigger,
  type TriggerForm,
  type TriggerLog,
} from "./api"

const EVENT_OPTIONS = [
  "user.created", "user.updated", "user.deleted",
  "dept.created", "dept.updated", "dept.deleted",
  "role.created", "role.updated", "role.deleted",
  "notice.published",
]

function emptyForm(): TriggerForm {
  return { name: "", kind: "schedule", cron: "", intervalSec: 3600, event: "user.created", target: "", question: "", secret: "", enabled: true }
}

function TriggerFormDialog({ open, onOpenChange, editing }: { open: boolean; onOpenChange: (o: boolean) => void; editing: Trigger | null }) {
  const { t } = useTranslation()
  const save = useSaveTrigger()
  const { data: wfData } = useWorkflowList({ page: 1, pageSize: 100 }, open)
  const workflows = wfData?.list ?? []
  const [form, setForm] = useState<TriggerForm>(emptyForm)

  useEffect(() => {
    if (!open) return
    setForm(editing ? {
      name: editing.name,
      kind: editing.kind,
      cron: editing.cron,
      intervalSec: editing.intervalSec,
      event: editing.event,
      target: editing.target,
      question: editing.question,
      secret: "",
      enabled: editing.enabled,
    } : emptyForm())
  }, [open, editing])

  const patch = (p: Partial<TriggerForm>) => setForm((f) => ({ ...f, ...p }))

  const onSubmit = async () => {
    if (!form.name.trim()) {
      toast.error(t("ragorch.validation.nameRequired"))
      return
    }
    if (!form.target) {
      toast.error(t("ragorch.trigger.targetRequired"))
      return
    }
    try {
      await save.mutateAsync({ id: editing?.id, data: form })
      toast.success(t("common.operateSuccess"))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t("common.operateFailed"))
    }
  }

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t("ragorch.trigger.edit") : t("ragorch.trigger.add")}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>{t("common.cancel")}</Button>
          <Button type="button" disabled={save.isPending} onClick={() => void onSubmit()}>{t("common.save")}</Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <label className="flex flex-col gap-1 text-sm">
          <span className="text-muted-foreground">{t("ragorch.field.name")}</span>
          <Input value={form.name} onChange={(e) => patch({ name: e.target.value })} />
        </label>

        <label className="flex flex-col gap-1 text-sm">
          <span className="text-muted-foreground">{t("ragorch.trigger.field.kind")}</span>
          <Select value={form.kind} onValueChange={(v) => patch({ kind: v as TriggerForm["kind"] })}>
            <SelectTrigger><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="schedule">{t("ragorch.trigger.kind.schedule")}</SelectItem>
              <SelectItem value="webhook">{t("ragorch.trigger.kind.webhook")}</SelectItem>
              <SelectItem value="event">{t("ragorch.trigger.kind.event")}</SelectItem>
            </SelectContent>
          </Select>
        </label>

        <label className="flex flex-col gap-1 text-sm">
          <span className="text-muted-foreground">{t("ragorch.trigger.field.target")}</span>
          <Select value={form.target} onValueChange={(v) => patch({ target: v })}>
            <SelectTrigger><SelectValue placeholder={t("ragorch.trigger.field.target")} /></SelectTrigger>
            <SelectContent>
              {workflows.map((w) => (<SelectItem key={w.id} value={w.id}>{w.name}</SelectItem>))}
            </SelectContent>
          </Select>
        </label>

        {form.kind === "schedule" ? (
          <>
            <label className="flex flex-col gap-1 text-sm">
              <span className="text-muted-foreground">{t("ragorch.trigger.field.intervalSec")}</span>
              <Input type="number" value={form.intervalSec ?? 0} onChange={(e) => patch({ intervalSec: Number(e.target.value) })} />
            </label>
            <label className="flex flex-col gap-1 text-sm">
              <span className="text-muted-foreground">{t("ragorch.trigger.field.cron")}</span>
              <Input value={form.cron ?? ""} onChange={(e) => patch({ cron: e.target.value })} placeholder="*/5 * * * *" />
            </label>
          </>
        ) : null}

        {form.kind === "event" ? (
          <label className="flex flex-col gap-1 text-sm">
            <span className="text-muted-foreground">{t("ragorch.trigger.field.event")}</span>
            <Select value={form.event} onValueChange={(v) => patch({ event: v })}>
              <SelectTrigger><SelectValue /></SelectTrigger>
              <SelectContent>
                {EVENT_OPTIONS.map((ev) => (<SelectItem key={ev} value={ev}>{ev}</SelectItem>))}
              </SelectContent>
            </Select>
          </label>
        ) : null}

        {form.kind === "webhook" ? (
          <label className="flex flex-col gap-1 text-sm">
            <span className="text-muted-foreground">{t("ragorch.trigger.field.secret")}</span>
            <Input value={form.secret ?? ""} onChange={(e) => patch({ secret: e.target.value })} placeholder={t("ragorch.trigger.field.secret")} />
            <span className="text-xs text-muted-foreground">{t("ragorch.trigger.hookHint")}</span>
          </label>
        ) : null}

        <label className="flex flex-col gap-1 text-sm">
          <span className="text-muted-foreground">{t("ragorch.trigger.field.question")}</span>
          <Textarea rows={2} value={form.question ?? ""} onChange={(e) => patch({ question: e.target.value })} />
        </label>

        <label className="flex flex-row items-center justify-between gap-2 text-sm">
          <span className="text-muted-foreground">{t("ragorch.field.enabled")}</span>
          <Switch checked={form.enabled ?? true} onCheckedChange={(v) => patch({ enabled: v })} />
        </label>
      </div>
    </ResponsiveDialog>
  )
}

function TriggerLogsDialog({ trigger, onOpenChange }: { trigger: Trigger | null; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const { data, isLoading } = useTriggerLogs(trigger?.id ?? null, page, pageSize)
  const cols: Column<TriggerLog>[] = [
    { key: "status", title: t("ragorch.trigger.field.status"), render: (r) => (<Badge variant={r.status === "success" ? "success" : "secondary"}>{r.status}</Badge>) },
    { key: "source", title: t("ragorch.trigger.field.source"), mobile: "hidden" },
    { key: "message", title: t("ragorch.trigger.field.message"), mobile: "hidden", render: (r) => (<span className="line-clamp-2 break-all text-xs">{r.message}</span>) },
    { key: "firedAt", title: t("ragorch.trigger.field.firedAt"), mobile: "hidden" },
  ]
  return (
    <ResponsiveDialog open={!!trigger} onOpenChange={onOpenChange} title={t("ragorch.trigger.logs")}>
      <DataTable
        columns={cols}
        data={data?.list ?? []}
        rowKey="id"
        loading={isLoading}
        pagination={{
          page,
          pageSize,
          total: data?.total ?? 0,
          onChange: (p, s) => {
            setPage(p)
            setPageSize(s)
          },
        }}
        emptyText={t("ragorch.trigger.logsEmpty")}
      />
    </ResponsiveDialog>
  )
}

/** 工作流触发器管理：列表 / 新建编辑 / 手动触发 / 触发记录 / 删除。 */
export function TriggersDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const confirm = useConfirm()
  const { data, isLoading } = useTriggers(open)
  const remove = useDeleteTrigger()
  const fire = useFireTrigger()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Trigger | null>(null)
  const [logsFor, setLogsFor] = useState<Trigger | null>(null)

  const onDelete = async (id: string) => {
    if (!(await confirm({ destructive: true, description: t("common.deleteConfirm") }))) return
    try {
      await remove.mutateAsync(id)
      toast.success(t("common.operateSuccess"))
    } catch {
      toast.error(t("common.operateFailed"))
    }
  }

  const onFire = async (id: string) => {
    try {
      const r = await fire.mutateAsync({ id })
      if (r.status === "success") toast.success(t("ragorch.trigger.fireOk"))
      else toast.error(r.message || t("common.operateFailed"))
    } catch {
      toast.error(t("common.operateFailed"))
    }
  }

  const kindLabel = (k: string) => t("ragorch.trigger.kind." + k, { defaultValue: k })

  const columns: Column<Trigger>[] = [
    { key: "name", title: t("ragorch.field.name"), mobile: "title" },
    { key: "kind", title: t("ragorch.trigger.field.kind"), mobile: "sub", render: (r) => (<Badge variant="outline">{kindLabel(r.kind)}</Badge>) },
    {
      key: "detail",
      title: t("ragorch.trigger.field.detail"),
      mobile: "hidden",
      render: (r) => (
        <span className="text-xs text-muted-foreground">
          {r.kind === "schedule"
            ? (r.intervalSec > 0
              ? r.intervalSec + "s"
              : r.cron + (r.nextFireAt ? " · " + t("ragorch.trigger.field.nextFire") + " " + new Date(r.nextFireAt).toLocaleString() : ''))
            : r.kind === "webhook"
              ? (r.hasSecret ? t("ragorch.trigger.field.hasSecret") : "-")
              : r.event}
        </span>
      ),
    },
    { key: "enabled", title: t("ragorch.field.enabled"), width: 90, render: (r) => (<Badge variant={r.enabled ? "success" : "secondary"}>{r.enabled ? t("common.enable") : t("common.disable")}</Badge>) },
  ]

  return (
    <>
      <ResponsiveDialog
        open={open}
        onOpenChange={onOpenChange}
        title={t("ragorch.trigger.title")}
        footer={<Button type="button" variant="outline" onClick={() => onOpenChange(false)}>{t("common.cancel")}</Button>}
      >
        <div className="flex flex-col gap-3">
          <div className="flex justify-end">
            <Can perm="ragorch:edit">
              <Button onClick={() => { setEditing(null); setFormOpen(true) }}>
                <Plus aria-hidden="true" />
                {t("ragorch.trigger.add")}
              </Button>
            </Can>
          </div>
          <DataTable
            columns={columns}
            data={data?.list ?? []}
            rowKey="id"
            loading={isLoading}
            pagination={false}
            emptyText={t("ragorch.trigger.empty")}
            rowActions={(r) => (
              <>
                <Can perm="ragorch:edit">
                  <Button variant="ghost" size="icon" aria-label={t("ragorch.trigger.fire")} disabled={fire.isPending} onClick={() => void onFire(r.id)}>
                    <Play aria-hidden="true" />
                  </Button>
                  <Button variant="ghost" size="icon" aria-label={t("common.edit")} onClick={() => { setEditing(r); setFormOpen(true) }}>
                    <Pencil aria-hidden="true" />
                  </Button>
                </Can>
                <Button variant="ghost" size="icon" aria-label={t("ragorch.trigger.logs")} onClick={() => setLogsFor(r)}>
                  <ScrollText aria-hidden="true" />
                </Button>
                <Can perm="ragorch:delete">
                  <Button variant="ghost" size="icon" className="text-destructive" aria-label={t("common.delete")} onClick={() => void onDelete(r.id)}>
                    <Trash2 aria-hidden="true" />
                  </Button>
                </Can>
              </>
            )}
          />
        </div>
      </ResponsiveDialog>

      <TriggerFormDialog open={formOpen} onOpenChange={setFormOpen} editing={editing} />
      <TriggerLogsDialog trigger={logsFor} onOpenChange={(o) => { if (!o) setLogsFor(null) }} />
    </>
  )
}

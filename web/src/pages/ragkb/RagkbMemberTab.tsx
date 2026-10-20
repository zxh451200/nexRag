import { useEffect, useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Can } from '@/framework/auth/Can'
import { useConfirm } from '@/framework/components/ConfirmDialog'
import { DataTable, type Column } from '@/framework/components/DataTable'
import { FormGrid, FormLayout } from '@/framework/components/FormLayout'
import { ResponsiveDialog } from '@/framework/components/ResponsiveDialog'
import { Badge } from '@/framework/ui/badge'
import { Button } from '@/framework/ui/button'
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/framework/ui/form'
import { Input } from '@/framework/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/framework/ui/select'
import {
  useAddMember,
  useDeleteMember,
  useKbList,
  useMemberList,
  useUpdateMember,
  type Member,
  type MemberForm,
} from './api'

const SUBJECT_TYPES = ['user', 'role', 'dept'] as const
const MEMBER_ROLES = ['owner', 'editor', 'viewer'] as const

interface FormValues {
  subjectType: string
  subjectId: string
  role: string
}

const empty: FormValues = { subjectType: 'user', subjectId: '', role: 'viewer' }

function MemberDialog({
  open,
  onOpenChange,
  kbId,
  editing,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  kbId: string
  editing: Member | null
}) {
  const { t } = useTranslation()
  const add = useAddMember(kbId)
  const update = useUpdateMember(kbId)

  const schema = useMemo(
    () =>
      z.object({
        subjectType: z.string().min(1, t('ragkb.validation.subjectTypeRequired')),
        subjectId: z.string().trim().min(1, t('ragkb.validation.subjectIdRequired')),
        role: z.string().min(1, t('ragkb.validation.roleRequired')),
      }),
    [t],
  )

  const form = useForm<FormValues>({ resolver: zodResolver(schema) as never, defaultValues: empty })

  useEffect(() => {
    if (open) {
      form.reset(
        editing ? { subjectType: editing.subjectType, subjectId: editing.subjectId, role: editing.role } : empty,
      )
    }
  }, [open, editing, form])

  const onSubmit = form.handleSubmit(async (v) => {
    try {
      if (editing) {
        await update.mutateAsync({ id: editing.id, role: v.role })
      } else {
        const data: MemberForm = { subjectType: v.subjectType, subjectId: v.subjectId.trim(), role: v.role }
        await add.mutateAsync(data)
      }
      toast.success(t('common.operateSuccess'))
      onOpenChange(false)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('common.operateFailed'))
    }
  })

  const formId = 'ragkb-member-form'
  const pending = add.isPending || update.isPending

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t('ragkb.member.edit') : t('ragkb.member.add')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" form={formId} disabled={pending}>
            {t('common.save')}
          </Button>
        </>
      }
    >
      <Form {...form}>
        <FormLayout id={formId} onSubmit={onSubmit} showRequiredHint>
          <FormGrid cols={1}>
            <FormField
              control={form.control}
              name="subjectType"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.field.subjectType')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange} disabled={!!editing}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      {SUBJECT_TYPES.map((s) => (
                        <SelectItem key={s} value={s}>
                          {t(`ragkb.member.subject.${s}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="subjectId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.field.subjectId')}</FormLabel>
                  <FormControl>
                    <Input inputMode="numeric" disabled={!!editing} {...field} value={field.value as string} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="role"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('ragkb.field.role')}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      {MEMBER_ROLES.map((r) => (
                        <SelectItem key={r} value={r}>
                          {t(`ragkb.member.role.${r}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
          </FormGrid>
        </FormLayout>
      </Form>
    </ResponsiveDialog>
  )
}

export function RagkbMemberTab() {
  const { t } = useTranslation()
  const confirm = useConfirm()
  const [kbId, setKbId] = useState('')
  const { data: kbData } = useKbList({ page: 1, pageSize: 200 })
  const { data: members, isLoading } = useMemberList(kbId || null)
  const remove = useDeleteMember(kbId)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<Member | null>(null)

  const onDelete = async (m: Member) => {
    if (!(await confirm({ destructive: true, description: t('common.deleteConfirm') }))) return
    try {
      await remove.mutateAsync(m.id)
      toast.success(t('common.operateSuccess'))
    } catch {
      toast.error(t('common.operateFailed'))
    }
  }

  const subjectLabel = (s: string) => t(`ragkb.member.subject.${s}`, { defaultValue: s })
  const roleLabel = (s: string) => t(`ragkb.member.role.${s}`, { defaultValue: s })

  const columns: Column<Member>[] = [
    {
      key: 'subjectType',
      title: t('ragkb.field.subjectType'),
      mobile: 'title',
      render: (r) => subjectLabel(r.subjectType),
    },
    { key: 'subjectId', title: t('ragkb.field.subjectId'), mobile: 'sub' },
    {
      key: 'role',
      title: t('ragkb.field.role'),
      render: (r) => <Badge variant="secondary">{roleLabel(r.role)}</Badge>,
    },
  ]

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-end gap-3">
        <div className="w-full md:w-72">
          <Select value={kbId} onValueChange={setKbId}>
            <SelectTrigger aria-label={t('ragkb.member.selectKb')}>
              <SelectValue placeholder={t('ragkb.member.selectKb')} />
            </SelectTrigger>
            <SelectContent>
              {(kbData?.list ?? []).map((kb) => (
                <SelectItem key={kb.id} value={kb.id}>
                  {kb.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <Can perm="ragkb:edit">
          <Button
            disabled={!kbId}
            onClick={() => {
              setEditing(null)
              setDialogOpen(true)
            }}
          >
            <Plus aria-hidden="true" />
            {t('ragkb.member.add')}
          </Button>
        </Can>
      </div>

      {kbId ? (
        <DataTable
          columns={columns}
          data={members ?? []}
          rowKey="id"
          loading={isLoading}
          pagination={false}
          emptyText={t('ragkb.member.empty')}
          rowActions={(r) => (
            <>
              <Can perm="ragkb:edit">
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={t('common.edit')}
                  onClick={() => {
                    setEditing(r)
                    setDialogOpen(true)
                  }}
                >
                  <Pencil aria-hidden="true" />
                </Button>
              </Can>
              <Can perm="ragkb:delete">
                <Button
                  variant="ghost"
                  size="icon"
                  className="text-destructive"
                  aria-label={t('common.delete')}
                  onClick={() => onDelete(r)}
                >
                  <Trash2 aria-hidden="true" />
                </Button>
              </Can>
            </>
          )}
        />
      ) : (
        <div className="py-6 text-center text-sm text-muted-foreground">{t('ragkb.member.selectKbHint')}</div>
      )}

      <MemberDialog open={dialogOpen} onOpenChange={setDialogOpen} kbId={kbId} editing={editing} />
    </div>
  )
}
'use client';

import { useEffect, useRef, useState } from 'react';
import { Plus } from 'lucide-react';
import { toast } from 'sonner';
import useSWR from 'swr';

import { useProductSchema } from '@/components/product-schema-provider';
import { TableSections, type TableRow } from '@/components/studio/table-popover';
import { SkillCreator, type SkillEditTarget } from '@/components/workspace/skill-creator';
import type { AgentEffectiveConfiguration, AgentSkillConfiguration } from '@/lib/agent-configuration';
import type { ChatSkill, ChatSkillCatalog } from '@/lib/chat/browser-client';
import type { ProductSchema } from '@/lib/product-schema';
import { deletePersonalSkill, listPersonalSkillIds } from '@/lib/personal-skills';
import { formatSchemaText, schemaText } from '@/lib/product-schema';
import { unavailableLabel } from '@/lib/unavailable';
import { UnavailableNotice } from '@/components/ui/unavailable-notice';
import { withErrorReference } from '@/lib/problem-reference';

/** The row id of "use no Skill"; it cannot collide with a catalog skill id. */
const NO_SKILL = '';

/** 服务端给出的原因（#1447）；没有时退回通用说明。 */
export function skillUnavailableReason(schema: ProductSchema, skill: ChatSkill, effective: AgentEffectiveConfiguration | null): string {
  return effective?.unavailable_skills?.find((item) => item.id === skill.id)?.message
    || schemaText(schema, skill.tool ? 'ui.unavailable.reason.picker.skill_not_enabled' : 'ui.workspace.skills.unavailable');
}

/** #1447：自建与共享 Skill 的类型（画风或做法）；绑定工具的系统 Skill 没有。 */
export function skillKindLabel(schema: ProductSchema, skill: ChatSkill): string {
  if (skill.tool || !skill.apply) return '';
  return schemaText(schema, skill.apply === 'instruction' ? 'ui.workspace.skills.kind.instruction' : 'ui.workspace.skills.kind.style');
}

/**
 * Skill 表格的行：目录里的每个 Skill 一行（当前模型不可用的变暗），末尾是“不使用”。
 * 只有本人的个人 Skill 带删除操作（#238）；“不使用”与系统/共享 Skill 都没有。
 */
export function skillPickerRows({
  catalog, effective, personalIds, noneLabel, noneHint, editLabel, deleteLabel, deleting, onEdit, onDelete, notEnabledReason, reasonForSkill, derivedLabel, kindLabel, switchFor,
}: {
  catalog: ChatSkillCatalog | null;
  effective: AgentEffectiveConfiguration | null;
  personalIds: ReadonlySet<string>;
  noneLabel: string;
  noneHint: string;
  editLabel: (name: string) => string;
  deleteLabel: (name: string) => string;
  deleting: ReadonlySet<string>;
  onEdit: (id: string) => void;
  onDelete: (id: string) => void;
  /** Why a row the effective configuration leaves out is dimmed (#94); no hint when omitted. */
  notEnabledReason?: string;
  reasonForSkill?: (skill: ChatSkill) => string;
  /** #548：本人 Skill 的说明是派生的时，在说明后面加这句提示。 */
  derivedLabel?: string;
  /** #1447：写在说明前面的类型。 */
  kindLabel?: (skill: ChatSkill) => string;
  /** #1447：停用行下的「换用某模型」按钮；没有可换的模型时为空。 */
  switchFor?: (skill: ChatSkill) => { label: string; onClick: () => void; testId?: string } | undefined;
}): TableRow[] {
  return [
    ...(catalog?.skills ?? []).map((skill) => ({
      key: skill.id,
      disabled: !effective?.skills.some((item) => item.id === skill.id),
      ...(!effective?.skills.some((item) => item.id === skill.id) && (reasonForSkill || notEnabledReason)
        ? { disabledReason: reasonForSkill?.(skill) ?? notEnabledReason, focusableDisabled: Boolean(reasonForSkill),
          // Only a reason the server gave is written out: without a configuration (no session) nothing is known of the Skill.
          ...(reasonForSkill && effective?.unavailable_skills?.some((item) => item.id === skill.id)
            ? { note: { text: reasonForSkill(skill), action: switchFor?.(skill) } } : {}) } : {}),
      cells: [
        { text: skill.displayName, strong: true, kind: 'name' as const },
        // #548：列出说明（description）；没有时退回正文。本人 Skill 的派生说明标出“建议补写”。
        { text: [ kindLabel?.(skill) ?? '', (skill.description ?? skill.prompt).replace(/\s+/g, ' '),
          skill.descriptionDerived && derivedLabel && personalIds.has(skill.id) ? derivedLabel : '' ].filter(Boolean).join(' · '), muted: true },
        { text: skill.recommendedSize || '—', muted: true },
      ],
      actions: personalIds.has(skill.id)
        ? [
          { label: editLabel(skill.displayName), onClick: () => onEdit(skill.id), testId: 'skill-edit', kind: 'edit' as const },
          { label: deleteLabel(skill.displayName), onClick: () => onDelete(skill.id), busy: deleting.has(skill.id), testId: 'skill-delete', kind: 'delete' as const },
        ]
        : undefined,
    })),
    { key: NO_SKILL, cells: [{ text: noneLabel, strong: true, kind: 'name' as const }, { text: noneHint, muted: true }, { text: '—', muted: true }] },
  ];
}

export interface SkillPickerProps {
  sessionId: string | null;
  catalog: ChatSkillCatalog | null;
  effective: AgentEffectiveConfiguration | null;
  selectedId: string | null;
  unavailable: boolean;
  loading: boolean;
  failed: boolean;
  disabled: boolean;
  onSelect: (id: string | null) => void;
  /** 新建个人 Skill 已保存：此时列表还没刷新，保存结果整条交给调用方（#1099）。 */
  onCreated: (skill: AgentSkillConfiguration) => void;
  /** 个人 Skill 编辑成功或已不可访问：刷新目录与有效配置，不改变当前选择。 */
  onUpdated?: (id: string) => void;
  /** #1447：一步换到能用这条 Skill 的生图模型；走设置页选模型的同一条路径（会话锁）。 */
  onSwitchModel?: (modelId: string) => void;
  /** 本人删除了一个个人 Skill（#238）；调用方刷新目录并把指向它的选择改为“不使用”。 */
  onDeleted?: (id: string) => void;
}

/**
 * 设置页的「Skills」页（#405）：与模型选择同样的小表格；Skill 不可用于当前模型时该行变暗。没有会话，或本轮正在进行、
 * 准备时，整张表停用并写明原因（原先这些情况下入口按钮是停用的）。新建与编辑的对话框是这一页的子对话框，
 * 关闭后回到设置页。
 */
export function SkillPicker({
  sessionId, catalog, effective, selectedId, unavailable, loading, failed, disabled, onSelect, onCreated, onUpdated, onDeleted, onSwitchModel,
}: SkillPickerProps) {
  const { schema } = useProductSchema();
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<SkillEditTarget | null>(null);
  const [editingOpen, setEditingOpen] = useState(false);
  const [deleting, setDeleting] = useState<ReadonlySet<string>>(() => new Set());
  // Deleted here: hidden at once, before the refreshed catalog arrives (#238).
  const [removed, setRemoved] = useState<ReadonlySet<string>>(() => new Set());
  // Set when a delete succeeded while the keyboard was in the list; consumed once the row has left the page.
  const refocus = useRef(false);
  // 只有本人的个人 Skill 可编辑与删除；系统与共享 Skill 不出现行尾操作（#152/#238）。
  const canManagePersonal = Boolean((onUpdated || onDeleted) && schema.chat.skills.creation.item_route);
  const personal = useSWR(
    canManagePersonal ? ['personal-skills', schema.chat.skills.creation.route, catalog?.revision ?? ''] : null,
    () => listPersonalSkillIds(schema),
    // The key follows the catalog revision; keep the old ids while the new revision loads, or every
    // personal row would lose its trash button for a moment and remount, dropping focus (#238).
    { revalidateOnFocus: false, keepPreviousData: true },
  );
  const personalIds = new Set(personal.data ?? []);
  const remove = async (id: string) => {
    setDeleting((current) => new Set(current).add(id));
    try {
      await deletePersonalSkill(schema, id);
      await personal.mutate((ids) => (ids ?? []).filter((item) => item !== id), { revalidate: false });
      refocus.current = true;
      setRemoved((current) => new Set(current).add(id));
      onDeleted?.(id);
    } catch (cause) {
      toast.error(withErrorReference(schemaText(schema, 'ui.workspace.skills.delete_failed'), cause));
    } finally {
      setDeleting((current) => {
        const next = new Set(current);
        next.delete(id);
        return next;
      });
    }
  };
  // The deleted row took the focused trash button with it (and a busy, disabled button may already have
  // dropped focus to the body): keep the keyboard in the list instead of the page (#238). Runs after the
  // render that removed the row, so the list it focuses is the one on screen.
  useEffect(() => {
    if (!refocus.current) return;
    refocus.current = false;
    const panel = document.querySelector<HTMLElement>('[data-testid="workspace-skill-picker-panel"]');
    if (!panel || !focusWasLost(document.activeElement, panel)) return;
    // The first row can be disabled (三视图 on a 3D stage); focus() on it does nothing, so take the first usable
    // row ("不使用" always is).
    panel.querySelector<HTMLElement>('[role="menuitemradio"]:not([disabled]):not([aria-disabled="true"])')?.focus();
  }, [removed]);
  const selected = catalog?.skills.find((skill) => skill.id === selectedId);
  const selectedReason = selectedId && !loading && (failed || unavailable)
    ? failed ? schemaText(schema, 'ui.workspace.skills.load_failed')
      : selected ? skillUnavailableReason(schema, selected, effective)
        : schemaText(schema, 'ui.workspace.skills.unavailable')
    : undefined;
  const visibleCatalog = catalog && removed.size > 0
    ? { ...catalog, skills: catalog.skills.filter((skill) => !removed.has(skill.id)) }
    : catalog;
  // 编辑预填当前内容；ID 保持不变，保存后由调用方刷新目录与有效配置。
  const edit = (id: string) => {
    const skill = visibleCatalog?.skills.find((item) => item.id === id);
    if (!skill) return;
    setEditing({
      id: skill.id, name: skill.name, prompt: skill.prompt, recommendedSize: skill.recommendedSize,
      slug: skill.slug ?? '', description: skill.description ?? '', descriptionDerived: Boolean(skill.descriptionDerived),
    });
    setEditingOpen(true);
  };
  // #1447: after a switch the table reloads and its button is gone: the keyboard goes back to the Skill's row.
  const switched = useRef<string | null>(null);
  useEffect(() => {
    if (loading || !effective || !switched.current) return;
    const panel = document.querySelector<HTMLElement>('[data-testid="workspace-skill-picker-panel"]');
    const row = Array.from(panel?.querySelectorAll<HTMLElement>('[data-row-key]') ?? []).find((item) => item.dataset.rowKey === switched.current);
    switched.current = null;
    const active = document.activeElement;
    if (panel && (focusWasLost(active, panel) || active?.getAttribute('role') === 'dialog')) row?.focus();
  }, [loading, effective]);
  const switchFor = (skill: ChatSkill) => {
    const model = effective?.unavailable_skills?.find((item) => item.id === skill.id)?.switch_models[0];
    const label = model ? formatSchemaText(schemaText(schema, 'ui.workspace.skills.switch_model'), { model: model.name }) : '';
    if (!model || !label || !onSwitchModel) return undefined;
    return { label, onClick: () => { switched.current = skill.id; onSwitchModel(model.model_id); }, testId: 'skill-switch-model' };
  };
  // The list of models does not depend on the picked one: it stays while a switch reloads the configuration.
  const lastModels = useRef(effective?.style_models);
  if (effective) lastModels.current = effective.style_models;
  const scope = skillScopeLines(schema, lastModels.current ?? []);
  const rows = skillPickerRows({
    catalog: visibleCatalog, effective, personalIds: canManagePersonal ? personalIds : new Set(),
    noneLabel: schemaText(schema, 'ui.studio.skill.none'),
    noneHint: schemaText(schema, 'ui.studio.skill.none_hint'),
    editLabel: (name) => formatSchemaText(schemaText(schema, 'ui.workspace.skills.edit_label'), { name }),
    deleteLabel: (name) => formatSchemaText(schemaText(schema, 'ui.workspace.skills.delete_label'), { name }),
    deleting, onEdit: edit, onDelete: (id) => { void remove(id); },
    reasonForSkill: (skill) => skillUnavailableReason(schema, skill, effective),
    kindLabel: (skill) => skillKindLabel(schema, skill),
    switchFor,
    derivedLabel: schemaText(schema, 'ui.workspace.skills.description_derived'),
  });

  // The table is off while nothing can be chosen; the short reason is the one the shared notice shows (#94).
  const offReason = !sessionId
    ? schemaText(schema, 'ui.unavailable.reason.picker.no_session')
    : disabled ? schemaText(schema, 'ui.unavailable.reason.picker.turn_busy') : '';

  return (
    <>
      {scope.length > 0 ? (
        <div data-testid="skill-scope" className="mb-3 flex flex-col gap-1 px-2 text-xs leading-5 text-muted-foreground">
          {scope.map((line) => <p key={line} className="break-words">{line}</p>)}
        </div>
      ) : null}
      <TableSections
        testId="workspace-skill-picker-panel"
        sections={[{
          testId: 'workspace-skill-picker-section',
          title: schemaText(schema, 'ui.studio.skill.title'),
          hint: schemaText(schema, 'ui.studio.skill.hint'),
          head: [schemaText(schema, 'ui.studio.skill.col.name'), schemaText(schema, 'ui.studio.skill.col.description'), schemaText(schema, 'ui.studio.skill.col.size')],
          columns: 'minmax(0,1.2fr) minmax(0,2fr) 40px',
          rows,
          selectedKey: selectedId ?? NO_SKILL,
          loading,
          loadingText: schemaText(schema, 'ui.workspace.skills.loading'),
          failedText: failed ? schemaText(schema, 'ui.workspace.skills.load_failed') : undefined,
          emptyText: schemaText(schema, 'ui.workspace.skills.empty'),
          ...(offReason ? { disabledReason: offReason, disabledLabel: unavailableLabel(schema, offReason) } : {}),
          onPick: (key) => onSelect(key === NO_SKILL ? null : key),
          foot: (
            <div className="flex flex-col gap-1">
              {selectedId && !loading && (failed || unavailable)
                ? (
                  <UnavailableNotice
                    testId="skill-picker-unavailable"
                    label={unavailableLabel(schema, schemaText(schema, failed ? 'ui.unavailable.reason.picker.skill_load_failed' : 'ui.unavailable.reason.picker.skill_unavailable'))}
                    detail={selectedReason}
                  />
                )
                : null}
              <button
                type="button"
                disabled={offReason !== ''}
                onClick={() => setCreating(true)}
                className="flex h-6 items-center gap-1 self-start rounded-md px-1.5 text-[11px] text-muted-foreground hover:bg-panel-raised hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:opacity-40"
              >
                <Plus aria-hidden className="size-3" />
                {schemaText(schema, 'ui.workspace.skills.create')}
              </button>
            </div>
          ),
        }]}
      />
      <SkillCreator
        sessionId={sessionId}
        disabled={disabled}
        onCreated={onCreated}
        control={{ open: creating, onOpenChange: setCreating }}
      />
      <SkillCreator
        sessionId={sessionId}
        disabled={disabled}
        editing={editing}
        onUpdated={(skill) => onUpdated?.(skill.id)}
        onMissing={() => { if (editing) onUpdated?.(editing.id); }}
        control={{ open: editingOpen, onOpenChange: (next) => { setEditingOpen(next); if (!next) setEditing(null); } }}
      />
    </>
  );
}

/**
 * #1447：表格上方直接写清画风 Skill 哪些模型能用、哪些不能用及原因，以及做法 Skill 不受模型限制。
 * 名单与原因都来自服务端按 Product Schema 声明给出的 style_models，这里不认识任何模型名。
 */
export function skillScopeLines(schema: ProductSchema, models: NonNullable<AgentEffectiveConfiguration['style_models']>): string[] {
  const usable = models.filter((model) => model.supported);
  const separator = schemaText(schema, 'ui.studio.list_separator');
  return [
    usable.length > 0
      ? formatSchemaText(schemaText(schema, 'ui.workspace.skills.scope.style'), { models: usable.map((model) => model.name).join(separator) })
      : models.length > 0 ? schemaText(schema, 'ui.workspace.skills.unavailable_no_model') : '',
    ...models.filter((model) => !model.supported).map((model) => (
      formatSchemaText(schemaText(schema, 'ui.workspace.skills.scope.style_unsupported'), { model: model.name, reason: model.reason ?? '' })
    )),
    schemaText(schema, 'ui.workspace.skills.scope.instruction'),
  ].filter(Boolean);
}

/** Focus that no control holds: nothing, the page body or root, or the picker panel's own container. */
export function focusWasLost(active: Element | null, panel: Element): boolean {
  return !active || active === document.body || active === document.documentElement || active === panel;
}

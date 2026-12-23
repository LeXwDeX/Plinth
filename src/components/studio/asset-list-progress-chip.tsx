'use client';

import { ListChecks } from 'lucide-react';

import { useProductSchema } from '@/components/product-schema-provider';
import { HintTooltip } from '@/components/ui/hint-tooltip';
import { useAssetListRun } from '@/hooks/use-asset-list-run';
import type { AssetListClient } from '@/lib/asset-lists/client';
import { runProgressText, runStatusText } from '@/lib/asset-lists/run';
import { formatSchemaText, schemaText } from '@/lib/product-schema';
import { useProjectStore } from '@/store/project-store';
import { useStudioStore } from '@/store/studio-store';

export interface AssetListProgressChipProps {
  /** Test seam; the studio chip follows the open session's project. */
  projectId?: string | null;
  /** Test seam; the real chip builds its client from the Schema. */
  client?: AssetListClient;
  /** Test seam; polling defaults to the Schema's task polling interval. */
  intervalMs?: number;
}

/**
 * #328: the studio top bar's progress chip. It follows the newest confirmed
 * list of the open project and shows its run summary; clicking opens the
 * project tab of the right panel, where the same card offers the controls.
 * Nothing is drawn without a project or a run.
 */
export function AssetListProgressChip({ projectId, client, intervalMs }: AssetListProgressChipProps = {}) {
  const { schema } = useProductSchema();
  const storedProjectId = useProjectStore((state) => state.activeProjectId);
  const setPanelTab = useStudioStore((state) => state.setPanelTab);
  const activeProjectId = projectId !== undefined ? projectId : storedProjectId;
  const { run } = useAssetListRun({
    projectId: activeProjectId,
    client,
    intervalMs,
    enabled: Boolean(schema.asset_list),
  });
  if (!schema.asset_list || !run) return null;
  const status = runStatusText(schema, run);
  const progress = runProgressText(schema, run);
  const label = `${status} · ${progress}`;
  const locate = () => {
    // The project tab is offered by both families; setting both also expands a
    // folded panel, so one click lands on the card from any stage context.
    setPanelTab('board', 'project');
    setPanelTab('model', 'project');
    if (typeof document !== 'undefined') {
      requestAnimationFrame(() => {
        document.querySelector('[data-testid="project-panel"]')?.scrollIntoView({ block: 'nearest' });
      });
    }
  };
  return (
    <HintTooltip name={status} hint={progress} className="shrink-0">
      <button
        type="button"
        onClick={locate}
        aria-label={formatSchemaText(schemaText(schema, 'ui.common.label_value'), {
          label: schemaText(schema, 'ui.asset_list.run_status'),
          value: label,
        })}
        className="flex max-w-20 items-center gap-1.5 lg:max-w-24 2xl:max-w-36 min-[120rem]:max-w-72 truncate rounded-full border border-input bg-panel-raised px-1.5 py-1 text-[11px] transition-colors md:px-2 hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring"
        data-testid="asset-list-progress-chip"
        data-topbar-extra=""
        data-status={run.status}
      >
        <ListChecks className="size-3.5 shrink-0 md:hidden" aria-hidden="true" />
        <span className="truncate font-medium max-md:hidden min-[120rem]:shrink-0" data-testid="asset-list-progress-chip-status">{status}</span>
        <span className="truncate tabular-nums text-muted-foreground max-[120rem]:hidden" data-testid="asset-list-progress-chip-progress">
          {progress}
        </span>
      </button>
    </HintTooltip>
  );
}
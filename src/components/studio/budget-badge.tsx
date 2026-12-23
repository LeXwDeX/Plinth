'use client';

import { useState } from 'react';
import { Popover } from '@base-ui/react/popover';
import { Wallet } from 'lucide-react';
import { useShallow } from 'zustand/react/shallow';

import { useProductSchema } from '@/components/product-schema-provider';
import { PlanCard } from '@/components/studio/plan-card';
import { budgetIsShown, budgetUsageText } from '@/lib/chat/budget';
import { HintTooltip } from '@/components/ui/hint-tooltip';
import { anchoredPositionMethod, useAnchoredPositioner } from '@/components/ui/overlay';
import { formatSchemaText, schemaText } from '@/lib/product-schema';
import { cn } from '@/lib/utils';
import { sessionTurnRunning } from '@/lib/chat/turn-running';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore } from '@/store/workspace-store';

/**
 * #103: the session's production budget in the top bar. It only exists once the
 * session has a plan; the badge shows spent and limit, and opening it shows the
 * plan summary with each step's Task state.
 */
export function BudgetBadge() {
  const { schema } = useProductSchema();
  const activeSessionId = useChatStore((state) => state.activeSessionId);
  const budget = useChatStore((state) => state.sessions.find((session) => session.id === state.activeSessionId)?.budget ?? null);
  const tasks = useWorkspaceStore(useShallow((state) => state.trackedTasks.filter((task) => task.sessionId === activeSessionId)));
  // #403/#410: a step without a task reads "not run" once the session's turn has ended (the plan area in the chat
  // reads the same turn state; this summary has only the messages, and the server's own projection wins anyway).
  const stepsMayStillRun = useChatStore((state) => sessionTurnRunning(
    state.activeSessionId ? state.messagesBySession[state.activeSessionId] : undefined,
    Boolean(state.activeSessionId && state.streamingBuffers[state.activeSessionId]),
  ));
  const [open, setOpen] = useState(false);
  const layer = useAnchoredPositioner();
  // #120: a refused plan is hidden by its Schema role, not by a state id.
  if (!activeSessionId || !budgetIsShown(schema, budget)) return null;
  const usage = formatSchemaText(schemaText(schema, 'ui.studio.budget.badge'), { amounts: budgetUsageText(schema, budget.units) });
  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <HintTooltip name={schemaText(schema, 'ui.studio.budget.title')} hint={usage} className="shrink-0">
        <Popover.Trigger
          data-testid="studio-budget-badge"
          data-topbar-extra=""
          aria-label={schemaText(schema, 'ui.studio.budget.title')}
          className={cn(
            'flex h-8 shrink-0 items-center gap-1.5 rounded-md px-1.5 text-xs text-muted-foreground transition-colors md:px-2 2xl:max-w-40 min-[120rem]:max-w-none',
            'hover:bg-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring data-popup-open:bg-primary/15 data-popup-open:text-primary',
          )}
        >
          <Wallet aria-hidden className="size-3.5 shrink-0" />
          <span className="truncate tabular-nums max-2xl:hidden">
            {usage}
          </span>
        </Popover.Trigger>
      </HintTooltip>
      <Popover.Portal>
        <Popover.Positioner positionMethod={anchoredPositionMethod} side="bottom" align="end" sideOffset={6} collisionPadding={12} className={layer}>
          <Popover.Popup className="flex w-80 max-w-(--available-width) flex-col gap-2 rounded-lg bg-popover p-2 text-popover-foreground shadow-xl outline-none ring-1 ring-foreground/10">
            <Popover.Title className="px-1 text-xs font-semibold">{schemaText(schema, 'ui.studio.budget.title')}</Popover.Title>
            <PlanCard plan={budget.plan} tasks={tasks} progress={budget} stepsMayStillRun={stepsMayStillRun} />
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}

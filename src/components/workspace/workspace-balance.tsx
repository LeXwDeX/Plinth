'use client';

import { useEffect, useMemo, useRef, useState } from 'react';
import { Coins, TriangleAlert } from 'lucide-react';
import { Popover } from '@base-ui/react/popover';

import { anchoredPositionMethod, useAnchoredPositioner } from '@/components/ui/overlay';
import { useProductSchema } from '@/components/product-schema-provider';
import { ProviderStatusTable } from '@/components/workspace/provider-status-table';
import { useBalance, type ProviderBalanceAccountView } from '@/hooks/use-balance';
import { useProviderStatus } from '@/hooks/use-provider-status';
import { formatBalanceAmount } from '@/lib/i18n/format';
import { activeLocale } from '@/lib/i18n/locale';
import { formatPriceTotal } from '@/lib/pricing';
import { formatSchemaText } from '@/lib/product-schema';
import { cn } from '@/lib/utils';

export function knownBalances(accounts: ReadonlyArray<ProviderBalanceAccountView>) {
  return accounts
    .filter((account) => typeof account.balance === 'number' && Number.isFinite(account.balance))
    .sort((a, b) => (a.balance ?? 0) - (b.balance ?? 0));
}

export function WorkspaceBalance() {
  const { schema, text } = useProductSchema();
  const { accounts } = useBalance();
  const known = useMemo(() => knownBalances(accounts), [accounts]);
  const minimum = known[0];
  const native = accounts.find((account) => account.priceMode === 'native');
  const [open, setOpen] = useState(false);
  const providers = useProviderStatus(open);
  // An unavailable provider is often just not configured here: marking it would keep the mark on for good.
  const attention = providers.status?.rows.some((row) => row.state === 'abnormal') ?? false;
  const closeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  // Base UI may return focus to the trigger after Escape or an outside press.
  // That focus belongs to dismissal, not a new request to open the popover.
  const dismissFocusReturn = useRef(false);
  // A mouse press arrives after its hover has already opened the popover: that press keeps it open, the next one closes it.
  const openedByHover = useRef(false);
  // #1280: only the hover opened it and nobody has pressed or focused it since. The focus then stays where the person is
  // typing, on opening and on closing. False again from the first focus or press on the trigger or the popup.
  const [hoverOnly, setHoverOnly] = useState(false);
  const layer = useAnchoredPositioner();
  useEffect(() => {
    // A later Tab is a new keyboard navigation, including when an outside
    // press moved focus elsewhere without ever blurring the trigger.
    const onTab = (event: KeyboardEvent) => {
      if (event.key === 'Tab') dismissFocusReturn.current = false;
    };
    document.addEventListener('keydown', onTab, true);
    return () => {
      document.removeEventListener('keydown', onTab, true);
      if (closeTimer.current) clearTimeout(closeTimer.current);
    };
  }, []);
  const keepOpen = () => {
    if (closeTimer.current) clearTimeout(closeTimer.current);
    closeTimer.current = null;
    dismissFocusReturn.current = false;
    setOpen(true);
  };
  const closeLater = () => {
    if (closeTimer.current) clearTimeout(closeTimer.current);
    closeTimer.current = setTimeout(() => {
      openedByHover.current = false;
      // Closing returns focus to the trigger; that focus must not open the popover again.
      dismissFocusReturn.current = true;
      setOpen(false);
    }, 120);
  };
  const points = text('ui.workspace.balance.points');
  const unavailable = text('ui.workspace.balance.unavailable');
  const nativeUnknown = text('ui.pricing.balance_unknown');
  const locale = activeLocale(schema);
  const format = (amount: number) => formatBalanceAmount(amount, locale);
  const labelValue = (label: string | null, value: string) => formatSchemaText(text('ui.common.label_value'), { label: label ?? '', value });
  const summary = minimum
    ? labelValue(minimum.label, `${format(minimum.balance!)}${points}`)
    : native
      ? labelValue(native.label, (native.nativeBalance ? formatPriceTotal(native.nativeBalance) : null) ?? nativeUnknown)
      // No account declared at all: the control still opens the providers' table, so it is named after that. While the
      // balances load, or when they cannot be read, `accounts` is empty too and the control stays the balance.
      : !schema.runtime.http.legacy_provider_balance.accounts.length && providers.declared ? text('ui.workspace.provider_status.title') : unavailable;

  return <Popover.Root open={open} onOpenChange={(nextOpen, details) => {
    if (closeTimer.current) clearTimeout(closeTimer.current);
    closeTimer.current = null;
    const pressAfterHover = !nextOpen && details.reason === 'trigger-press' && openedByHover.current;
    openedByHover.current = false;
    if (pressAfterHover) {
      setHoverOnly(false);
      details.cancel();
      return;
    }
    dismissFocusReturn.current = !nextOpen;
    // Closing keeps the value: it decides whether the focus returns to the trigger.
    if (nextOpen) setHoverOnly(false);
    setOpen(nextOpen);
  }}>
    <Popover.Trigger
      type="button"
      onPointerEnter={(event) => {
        if (event.pointerType !== 'mouse') return;
        if (!open) {
          openedByHover.current = true;
          setHoverOnly(true);
        }
        keepOpen();
      }}
      onPointerLeave={(event) => { if (event.pointerType === 'mouse') closeLater(); }}
      onFocus={(event) => {
        setHoverOnly(false);
        if (!dismissFocusReturn.current && event.currentTarget.matches(':focus-visible')) keepOpen();
      }}
      onBlur={() => { dismissFocusReturn.current = false; }}
      // Enter and Space arrive as a trigger press too, but they are not the mouse press that follows a hover.
      onKeyDown={() => { openedByHover.current = false; }}
      // #1275: below lg the icon alone, a long amount does not fit beside a full bar at 768; the balance stays its accessible name and is the first thing in the popup.
      className="flex h-9 min-w-0 shrink-0 items-center gap-1 rounded-lg px-1.5 text-xs text-foreground transition-colors hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary lg:max-w-44 lg:px-2"
    >
      <Coins className={cn('size-3.5 shrink-0 text-warning', attention && 'max-lg:hidden')} aria-hidden="true" />
      <span className="min-w-0 truncate whitespace-nowrap tabular-nums max-lg:sr-only">
        {summary}
      </span>
      {attention ? <>
        <TriangleAlert className="size-3.5 shrink-0 text-warning lg:size-3" aria-hidden="true" data-testid="provider-status-attention" />
        <span className="sr-only">{text('ui.workspace.provider_status.attention')}</span>
      </> : null}
    </Popover.Trigger>
    <Popover.Portal>
      <Popover.Positioner
        positionMethod={anchoredPositionMethod}
        side="bottom"
        align="end"
        sideOffset={8}
        // #1460: in a window too short for the whole list, stay below the bar and scroll; Base UI would otherwise move it beside the control, over the bar.
        collisionAvoidance={{ fallbackAxisSide: 'none' }}
        className={layer}
      >
        <Popover.Popup
          // Booleans keep Base UI's own rules: a focus that has moved elsewhere is not pulled back.
          initialFocus={hoverOnly ? () => false : undefined}
          finalFocus={!hoverOnly}
          onFocus={() => setHoverOnly(false)}
          onPointerEnter={(event) => { if (event.pointerType === 'mouse') keepOpen(); }}
          onPointerLeave={(event) => { if (event.pointerType === 'mouse') closeLater(); }}
          // #1460: as tall as its content, up to the room below the bar. A window shorter than that still scrolls, with no scrollbar drawn.
          className="max-h-(--available-height) min-w-44 max-w-[min(26rem,calc(100vw-1rem))] overflow-y-auto overscroll-contain [scrollbar-width:none] [&::-webkit-scrollbar]:hidden rounded-xl bg-popover p-2 text-popover-foreground shadow-lg ring-1 ring-foreground/10 outline-none"
        >
          <Popover.Title className="px-2 py-1 text-xs font-medium text-muted-foreground">
            {text('ui.dashboard.balance')}
          </Popover.Title>
          {accounts.length ? accounts.map((account) => <div key={account.provider} className="flex items-center justify-between gap-4 rounded-md px-2 py-1.5 text-xs">
            <span className="truncate">{account.label}</span>
            <span className="shrink-0 tabular-nums">{account.priceMode === 'native'
              ? account.nativeBalance ? formatPriceTotal(account.nativeBalance) : nativeUnknown
              : typeof account.balance === 'number' ? `${format(account.balance)}${points}` : unavailable}</span>
          </div>) : <p className="px-2 py-1.5 text-xs text-muted-foreground">{unavailable}</p>}
          {providers.declared ? <ProviderStatusTable status={providers.status} failed={providers.failed} /> : null}
        </Popover.Popup>
      </Popover.Positioner>
    </Popover.Portal>
  </Popover.Root>;
}

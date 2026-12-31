'use client';

import type { ReactNode } from 'react';
import { Box, CircleHelp, LogOut, Settings2, UserRound } from 'lucide-react';
import { toast } from 'sonner';

import { LocaleMenuGroup } from '@/components/common/locale-switcher';
import { useProductSchema } from '@/components/product-schema-provider';
import Link from '@/components/ui/browser-link';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { buttonVariants } from '@/components/ui/button';
import { WorkspaceBalance } from '@/components/workspace/workspace-balance';
import { useAuth } from '@/hooks/use-auth';
import { createAuthenticationBrowserClient } from '@/lib/authentication/browser-client';
import { schemaText, serviceReleaseLabel } from '@/lib/product-schema';
import { useSendQueueStore } from '@/store/send-queue-store';
import { HintTooltip } from '@/components/ui/hint-tooltip';

function UserMenu() {
  const { schema } = useProductSchema();
  const { user, isAdmin } = useAuth();
  const adminEntry = isAdmin
    ? schema.administration.navigation.find((item) => item.match === 'exact') ?? schema.administration.navigation[0]
    : undefined;
  const accountEntry = schema.content.navigation.find((item) => item.key === 'account');
  const logoutLabel = schemaText(schema, 'ui.workspace.user.logout');
  const initial = (user?.name ?? schemaText(schema, 'ui.dashboard.fallback_initial')).slice(0, 1);

  const logout = async () => {
    try {
      await createAuthenticationBrowserClient(schema).logout();
    } catch {
      // Logging out still returns to the sign-in page when the request fails.
    } finally {
      // #665: the queued messages are this account's words: they leave this browser (page and storage) on every
      // logout, also where the server's Clear-Site-Data does not apply.
      useSendQueueStore.getState().clear();
      window.location.href = schema.runtime.frontend.client_routes.login;
    }
  };

  return (
    <DropdownMenu>
      <HintTooltip name={user?.name ?? ''}>
        <DropdownMenuTrigger
          className="flex size-8 items-center justify-center rounded-full border border-input bg-panel-raised text-xs font-semibold text-foreground transition-colors hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring"
          aria-label={user?.name ?? schemaText(schema, 'ui.studio.user.menu')}
          data-testid="app-user-menu"
        >
          {initial}
        </DropdownMenuTrigger>
      </HintTooltip>
      <DropdownMenuContent align="end" className="w-56">
        <DropdownMenuGroup>
          {accountEntry ? (
            <DropdownMenuItem render={<Link href={accountEntry.href} />}>
              <UserRound className="size-4" />
              {accountEntry.label}
            </DropdownMenuItem>
          ) : null}
          {adminEntry ? (
            <DropdownMenuItem render={<a href={adminEntry.href} />}>
              <Settings2 className="size-4" />
              {adminEntry.label}
            </DropdownMenuItem>
          ) : null}
        </DropdownMenuGroup>
        <LocaleMenuGroup />
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          <DropdownMenuItem
            onClick={() => {
              logout().catch(() => toast.error(logoutLabel));
            }}
          >
            <LogOut className="size-4" />
            {logoutLabel}
          </DropdownMenuItem>
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** #1470: the user guide, between the brand and the page's own controls. A new tab, so the work on this page stays open. */
function HelpEntry() {
  const { schema } = useProductSchema();
  const href = schema.runtime.frontend.client_routes.help;
  if (!href) return null;
  const label = schemaText(schema, 'ui.help.entry');
  return (
    <HintTooltip name={label} hint={schemaText(schema, 'ui.help.entry_hint')} className="shrink-0">
      <a
        href={href}
        target="_blank"
        rel="noopener"
        aria-label={label}
        className={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}
        data-testid="app-help-entry"
      >
        <CircleHelp aria-hidden="true" />
      </a>
    </HintTooltip>
  );
}

interface AppTopbarProps {
  /** Controls before the brand, such as the menu toggle that opens the admin navigation on small screens. */
  start?: ReactNode;
  /** Page-specific controls next to the brand, such as the session menu or a way back. */
  leading?: ReactNode;
  /** Page-specific controls before the balance and the user menu. */
  actions?: ReactNode;
  testId?: string;
}

/**
 * 全站唯一的 48px 顶栏：左边是品牌和页面自己的入口，右边是页面操作、余额和用户菜单。
 * 工作台、我的资源和管理后台都渲染这一个组件，所以高度、品牌和右侧区域始终一致。
 * #1275：右侧区域不收缩，所以放不下时由控件自己收起文字：md 以下只留图标（余额到 lg），xl 起显示文字，最长的 3D 步数到 2xl；
 * 预算或清单进度（data-topbar-extra）出现时再推后一档：批准方式与预算的文字到 2xl、3D 步数与清单计数到 120rem（1920px）才显示。
 * 预算与会话积分的长度随计价单位个数增长，所以任何宽度都有上限；收起或截断的文字都留在悬停提示、可访问名称或弹层里。
 */
export function AppTopbar({ start, leading, actions, testId = 'app-topbar' }: AppTopbarProps) {
  const { schema } = useProductSchema();
  // #676: the brand is followed by the release, never the commit.
  const release = serviceReleaseLabel(schema);
  return (
    <header
      className="group/topbar relative z-sticky flex h-12 shrink-0 items-center gap-1.5 border-b border-border bg-panel px-2 max-[360px]:gap-0.5 max-[360px]:px-1 md:gap-3 md:px-3"
      data-testid={testId}
    >
      {start}
      <Link
        href={schema.runtime.frontend.client_routes.home}
        className="flex shrink-0 items-center gap-2"
      >
        <span className="flex size-6 items-center justify-center rounded-md bg-primary text-primary-foreground" aria-hidden="true">
          <Box className="size-3.5" />
        </span>
        <span className="hidden items-baseline gap-1.5 md:inline-flex">
          <span className="text-sm font-semibold tracking-tight">{schema.content.brand.title}</span>
          {release ? (
            <span className="text-xs text-muted-foreground" data-testid="app-topbar-release">{release}</span>
          ) : null}
        </span>
      </Link>
      <HelpEntry />
      {leading ? (
        <>
          <span className="hidden h-5 w-px shrink-0 bg-border md:block" aria-hidden="true" />
          {leading}
        </>
      ) : null}
      <div className="ml-auto flex shrink-0 items-center md:gap-1">
        {actions}
        <WorkspaceBalance />
        <UserMenu />
      </div>
    </header>
  );
}

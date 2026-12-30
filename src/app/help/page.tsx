'use client';

import { useEffect, useSyncExternalStore } from 'react';

import { GuideDocument } from '@/components/guide/guide-document';
import { useProductSchema } from '@/components/product-schema-provider';
import Link from '@/components/ui/browser-link';
import { useSearchParams } from '@/lib/browser-navigation';
import { guideAddress, guideChapters } from '@/lib/guide/guide';
import { cn } from '@/lib/utils';

function subscribe(callback: () => void) {
  const events = ['hashchange', 'popstate', 'art-ai:navigate'];
  events.forEach((name) => window.addEventListener(name, callback));
  return () => events.forEach((name) => window.removeEventListener(name, callback));
}

function scrollToAnchor() {
  let anchor = '';
  try { anchor = decodeURIComponent(window.location.hash.slice(1)); } catch { /* A broken address opens the top of the chapter. */ }
  const target = (anchor && document.getElementById(anchor)) || document.getElementById('guide-top');
  target?.scrollIntoView();
}

/** The user guide (#1470): the chapters on the left, with the headings of the open one, and the chapter itself. */
export default function HelpPage() {
  const { schema, text } = useProductSchema();
  const requested = useSearchParams().get('chapter');
  const hash = useSyncExternalStore(subscribe, () => window.location.hash, () => '');
  const base = schema.runtime.frontend.client_routes.help ?? '';
  const chapter = guideChapters.find((entry) => entry.name === requested) ?? guideChapters[0];

  useEffect(scrollToAnchor, [chapter.name, hash]);
  // A link to the address already open changes neither of them, and still goes back to its heading.
  useEffect(() => {
    window.addEventListener('art-ai:navigate', scrollToAnchor);
    return () => window.removeEventListener('art-ai:navigate', scrollToAnchor);
  }, []);

  // The guide is written in the default language; every other one says so.
  const localization = schema.localization;
  const foreign = localization?.active_locale !== undefined && localization.active_locale !== localization.default_locale;
  return (
    <div id="guide-top" className="mx-auto flex max-w-6xl scroll-mt-6 flex-col gap-6 lg:flex-row lg:gap-10" data-testid="guide-page">
      <nav aria-label={text('ui.help.chapters')} className="shrink-0 lg:sticky lg:top-0 lg:max-h-[calc(100dvh-6rem)] lg:w-60 lg:self-start lg:overflow-y-auto">
        <p className="px-2 pb-2 text-xs font-medium text-muted-foreground">{text('ui.help.chapters')}</p>
        <ul className="space-y-0.5 text-[13px]" lang={schema.localization?.default_locale}>
          {guideChapters.map((entry) => {
            const current = entry === chapter;
            return (
              <li key={entry.name}>
                <Link
                  href={guideAddress(base, entry.name)}
                  aria-current={current ? 'page' : undefined}
                  className={cn('block rounded-md px-2 py-1.5 transition-colors hover:bg-muted', current ? 'bg-muted font-medium text-foreground' : 'text-muted-foreground')}
                >
                  {entry.title}
                </Link>
                {current ? (
                  <ul className="my-1 ml-3 hidden border-l border-border pl-2 lg:block">
                    {entry.headings.filter((heading) => heading.level === 2).map((heading) => (
                      <li key={heading.id}>
                        <Link href={guideAddress(base, entry.name, heading.id)} className="block rounded-md px-2 py-1 text-xs text-muted-foreground transition-colors hover:text-foreground">
                          {heading.text}
                        </Link>
                      </li>
                    ))}
                  </ul>
                ) : null}
              </li>
            );
          })}
        </ul>
      </nav>
      <div className="min-w-0 max-w-3xl flex-1 space-y-4 pb-16">
        {foreign ? <p className="text-xs text-muted-foreground" data-testid="guide-language-note">{text('ui.help.language_note')}</p> : null}
        {requested && requested !== chapter.name ? <p role="status" className="text-xs text-warning">{text('ui.help.chapter_missing')}</p> : null}
        <GuideDocument chapter={chapter} base={base} />
      </div>
    </div>
  );
}

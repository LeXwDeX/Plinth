import { Fragment, useEffect, useMemo, useRef, useState } from 'react';
import { Check, Copy } from 'lucide-react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import Link from '@/components/ui/browser-link';
import { Action } from '@/components/ui/button';
import type { MarkdownBlock, MarkdownInline } from '@/lib/chat/markdown';
import { guidePicture, guideSections, headingAnchor, plainText, resolveGuideLink, type GuideChapter } from '@/lib/guide/guide';

/** One chapter of the user guide. Every part is a React element made from the parsed text (see `lib/guide/guide.ts`). */
export function GuideDocument({ chapter, base }: { chapter: GuideChapter; base: string }) {
  const { schema } = useProductSchema();
  const sections = useMemo(
    () => guideSections(chapter.source, (url) => resolveGuideLink(url, chapter.name, base)),
    [chapter, base],
  );
  return (
    <article className="space-y-4 text-sm leading-7 [overflow-wrap:anywhere]" lang={schema.localization?.default_locale} data-testid="guide-document">
      {sections.map((section, index) => section.type === 'note'
        ? <aside key={index} className="space-y-2 rounded-lg border border-border bg-muted/40 px-4 py-3 text-muted-foreground"><Blocks blocks={section.blocks} /></aside>
        : <Fragment key={index}><Blocks blocks={section.blocks} /></Fragment>)}
    </article>
  );
}

function Blocks({ blocks }: { blocks: MarkdownBlock[] }) {
  return <>{blocks.map((block, index) => <Block key={index} block={block} />)}</>;
}

function Block({ block }: { block: MarkdownBlock }) {
  switch (block.type) {
    case 'paragraph':
      return <div className="whitespace-pre-line"><Inlines nodes={block.children} /></div>;
    case 'heading': {
      const id = headingAnchor(plainText(block.children));
      const words = <Inlines nodes={block.children} />;
      if (block.level === 1) return <h1 id={id} className="scroll-mt-6 text-2xl font-semibold tracking-tight">{words}</h1>;
      if (block.level === 2) return <h2 id={id} className="scroll-mt-6 border-b border-border pt-6 pb-2 text-lg font-semibold">{words}</h2>;
      return <h3 id={id} className="scroll-mt-6 pt-3 text-base font-semibold">{words}</h3>;
    }
    case 'code':
      return <CodeBlock text={block.text} />;
    case 'table':
      return (
        <div className="overflow-x-auto rounded-lg border border-border">
          <table className="w-full border-collapse text-left text-[13px] leading-6">
            <thead className="bg-muted">
              <tr>{block.header.map((cell, index) => <th key={index} scope="col" className="min-w-[7rem] px-3 py-2 font-semibold"><Inlines nodes={cell} /></th>)}</tr>
            </thead>
            <tbody>
              {block.rows.map((row, rowIndex) => (
                <tr key={rowIndex} className="border-t border-border">
                  {row.map((cell, index) => <td key={index} className="min-w-[7rem] px-3 py-2 align-top"><Inlines nodes={cell} /></td>)}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      );
    case 'rule':
      return <hr className="border-border" />;
    case 'list': {
      const items = block.items.map((item, index) => <li key={index} className="space-y-2"><Blocks blocks={item} /></li>);
      return block.ordered
        ? <ol className="list-decimal space-y-2 pl-6" start={block.start}>{items}</ol>
        : <ul className="list-disc space-y-2 pl-6">{items}</ul>;
    }
  }
}

function Inlines({ nodes }: { nodes: MarkdownInline[] }) {
  return (
    <>
      {nodes.map((node, index) => {
        switch (node.type) {
          case 'text':
            return <Fragment key={index}>{node.text}</Fragment>;
          case 'strong':
            return <strong key={index} className="font-semibold text-foreground"><Inlines nodes={node.children} /></strong>;
          case 'em':
            return <em key={index}><Inlines nodes={node.children} /></em>;
          case 'code':
            return <code key={index} className="rounded-sm bg-muted px-1.5 py-0.5 font-mono text-[0.9em]">{node.text}</code>;
          case 'link': {
            const picture = guidePicture(node.href);
            if (picture) {
              // The file has twice the pixels it is shown with, so a click opens it at full size.
              return (
                <a key={index} href={picture.src} target="_blank" rel="noopener" className="my-1 block w-fit max-w-full">
                  <img
                    {...picture}
                    alt={plainText(node.children)}
                    loading="lazy"
                    decoding="async"
                    className="h-auto max-w-full rounded-lg border border-border"
                  />
                </a>
              );
            }
            const style = 'text-primary underline underline-offset-4 hover:opacity-80';
            return node.href.startsWith('/')
              ? <Link key={index} href={node.href} className={style}><Inlines nodes={node.children} /></Link>
              : <a key={index} href={node.href} target="_blank" rel="noopener noreferrer" className={style}><Inlines nodes={node.children} /></a>;
          }
        }
      })}
    </>
  );
}

const COPIED_MILLISECONDS = 1600;

/** Nearly every block is a sentence to send to the Agent, so each one can be copied. */
function CodeBlock({ text: content }: { text: string }) {
  const { text } = useProductSchema();
  const [copied, setCopied] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(content);
      setCopied(true);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => setCopied(false), COPIED_MILLISECONDS);
    } catch {
      toast.error(text('ui.help.copy_failed'));
    }
  };
  return (
    <div className="flex items-start gap-2 rounded-lg border border-border bg-muted/60 py-2 pr-2 pl-4">
      <pre className="min-w-0 flex-1 py-0.5 font-sans whitespace-pre-wrap"><code className="font-sans">{content}</code></pre>
      <Action variant="ghost" size="xs" onClick={copy} data-testid="guide-copy">
        {copied ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
        <span aria-live="polite">{text(copied ? 'ui.help.copied' : 'ui.help.copy')}</span>
      </Action>
    </div>
  );
}

/// <reference types="vite/client" />
/**
 * The user guide (#1470). `docs/guide/*.md` is its only source: the build takes the text and the pictures from there.
 * It is read with the parser of the Agent replies, so the page is made of values and never of HTML from the file. The
 * two things that parser does not know, pictures on a line of their own and quoted notes, are read here.
 */
import { parseMarkdown, safeLinkHref, type MarkdownBlock, type MarkdownInline } from '@/lib/chat/markdown';

const sources = import.meta.glob<string>('../../../docs/guide/*.md', { query: '?raw', import: 'default', eager: true });
const pictures = import.meta.glob<string>('../../../docs/guide/images/*.webp', { query: '?no-inline', import: 'default', eager: true });

const nameOf = (path: string) => path.slice(path.lastIndexOf('/') + 1);
const pictureUrls = new Map(Object.entries(pictures).map(([path, url]) => [nameOf(path), url]));

/** The introduction, shown when the address names no chapter. */
export const GUIDE_INTRODUCTION = 'README';

export interface GuideHeading { id: string; level: number; text: string }

export type GuideSection =
  | { type: 'text'; blocks: MarkdownBlock[] }
  | { type: 'note'; blocks: MarkdownBlock[] };

export interface GuideChapter { name: string; title: string; headings: GuideHeading[]; source: string }

export interface GuidePicture { src: string; width?: number; height?: number }

/** Pictures travel through the parser as links to this path, which no chapter can be named. */
const PICTURE = 'images/';

export function plainText(nodes: readonly MarkdownInline[]): string {
  return nodes.map((node) => node.type === 'text' || node.type === 'code' ? node.text : plainText(node.children)).join('');
}

/** The anchor GitHub gives a heading, so one link works there and here. */
export function headingAnchor(text: string): string {
  return text.trim().toLowerCase().replace(/[^\p{L}\p{N}\p{M}_\- ]/gu, '').replace(/ /g, '-');
}

/** `<img …>` and `![…](images/…)` become a link the parser carries; every other tag stays the text it is. */
function carryPictures(line: string): string {
  const tag = /^(\s*)<img\s+([^<>]*?)\s*\/?>\s*$/.exec(line);
  if (!tag) return line.replace(/!\[([^\]]*)\]\((images\/[^()\s]+)\)/g, '[$1]($2)');
  const attribute = (name: string) => new RegExp(`(?:^|\\s)${name}="([^"]*)"`).exec(tag[2])?.[1] ?? '';
  const label = attribute('alt').replace(/[\\[\]]/g, '\\$&');
  return `${tag[1]}[${label}](${attribute('src')}?w=${attribute('width')}&h=${attribute('height')})`;
}

/** The picture a carried link stands for; undefined for any other link and for a file the build does not have. */
export function guidePicture(href: string): GuidePicture | undefined {
  if (!href.startsWith(PICTURE)) return undefined;
  const [path, query = ''] = href.split('?', 2);
  const src = pictureUrls.get(path.slice(PICTURE.length));
  if (!src) return undefined;
  const size = new URLSearchParams(query);
  return { src, width: Number(size.get('w')) || undefined, height: Number(size.get('h')) || undefined };
}

/** Where a link of `chapter` leads: a chapter, an anchor, a picture or a web page; null leaves only its words. */
export function resolveGuideLink(url: string, chapter: string, base: string): string | null {
  if (url.startsWith(PICTURE)) return guidePicture(url) ? url : null;
  if (url.startsWith('#')) return guideAddress(base, chapter, url.slice(1));
  const link = /^([\w-]+)\.md(?:#(.*))?$/.exec(url);
  if (link) return chapterNames.has(link[1]) ? guideAddress(base, link[1], link[2]) : null;
  return safeLinkHref(url);
}

export function guideAddress(base: string, chapter: string, anchor?: string): string {
  const query = chapter === GUIDE_INTRODUCTION ? '' : `?chapter=${encodeURIComponent(chapter)}`;
  return `${base}${query}${anchor ? `#${encodeURIComponent(anchor)}` : ''}`;
}

/** The chapter as runs of text and of quoted notes, in order. */
export function guideSections(source: string, resolveLink: (url: string) => string | null): GuideSection[] {
  const sections: Array<{ type: GuideSection['type']; lines: string[] }> = [];
  let fence = false;
  for (const line of source.split(/\r?\n/)) {
    if (/^\s*```/.test(line)) fence = !fence;
    const note = !fence && /^> ?/.test(line);
    const type = note ? 'note' : 'text';
    if (sections.at(-1)?.type !== type) sections.push({ type, lines: [] });
    sections.at(-1)!.lines.push(fence ? line : carryPictures(note ? line.replace(/^> ?/, '') : line));
  }
  return sections
    .map(({ type, lines }) => ({ type, blocks: parseMarkdown(lines.join('\n'), { resolveLink }) }))
    .filter((section) => section.blocks.length > 0);
}

function readChapter(name: string, source: string): GuideChapter {
  const headings = parseMarkdown(source).flatMap((block) => {
    if (block.type !== 'heading') return [];
    const text = plainText(block.children);
    return [{ id: headingAnchor(text), level: block.level, text }];
  });
  return { name, title: headings.find((heading) => heading.level === 1)?.text ?? name, headings, source };
}

/** The introduction first, then the chapters by their number, the appendix (`appendix.md`) last. */
export const guideChapters: readonly GuideChapter[] = Object.entries(sources)
  .map(([path, source]) => readChapter(nameOf(path).replace(/\.md$/, ''), source))
  .sort((left, right) => Number(right.name === GUIDE_INTRODUCTION) - Number(left.name === GUIDE_INTRODUCTION)
    || left.name.localeCompare(right.name));

const chapterNames = new Set(guideChapters.map((chapter) => chapter.name));

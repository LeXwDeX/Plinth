import { readdirSync, readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

import type { MarkdownBlock, MarkdownInline } from '@/lib/chat/markdown';
import { guideChapters, guidePicture, guideSections, headingAnchor, plainText, resolveGuideLink } from './guide';

const directory = new URL('../../../docs/guide/', import.meta.url);
/** Written out in full: a commit that only changes .md files runs the tests that name them (scripts/host-ci/run.py). */
const chapterFiles = [
  'docs/guide/README.md',
  'docs/guide/01-basics.md',
  'docs/guide/02-standard-workflow.md',
  'docs/guide/03-image-2d.md',
  'docs/guide/04-model-3d.md',
  'docs/guide/05-2d-to-3d.md',
  'docs/guide/06-delivery.md',
  'docs/guide/appendix.md',
];
const file = (name: string) => readFileSync(new URL(name, directory));

function inlines(blocks: MarkdownBlock[]): MarkdownInline[] {
  const deep = (nodes: MarkdownInline[]): MarkdownInline[] => nodes.flatMap((node) => 'children' in node ? [node, ...deep(node.children)] : [node]);
  return blocks.flatMap((block) => {
    if (block.type === 'paragraph' || block.type === 'heading') return deep(block.children);
    if (block.type === 'list') return block.items.flatMap(inlines);
    if (block.type === 'table') return deep([...block.header, ...block.rows.flat()].flat());
    return [];
  });
}
const read = (source: string, chapter = 'README') => guideSections(source, (url) => resolveGuideLink(url, chapter, '/help'));

/** Width and height of a WebP file, from its first chunk. */
function webpSize(bytes: Buffer): [number, number] {
  const kind = bytes.toString('latin1', 12, 16);
  if (kind === 'VP8X') return [bytes.readUIntLE(24, 3) + 1, bytes.readUIntLE(27, 3) + 1];
  if (kind === 'VP8L') { const bits = bytes.readUInt32LE(21); return [(bits & 0x3fff) + 1, ((bits >>> 14) & 0x3fff) + 1]; }
  return [bytes.readUInt16LE(26) & 0x3fff, bytes.readUInt16LE(28) & 0x3fff];
}

describe('the user guide (#1470)', () => {
  it('has every chapter of the directory, the introduction first and the appendix last', () => {
    const names = guideChapters.map((chapter) => chapter.name);
    expect(names[0]).toBe('README');
    expect(names.at(-1)).toBe('appendix');
    expect(names.map((name) => `docs/guide/${name}.md`)).toEqual(chapterFiles);
    expect([...chapterFiles].sort()).toEqual(readdirSync(directory).filter((name) => name.endsWith('.md')).map((name) => `docs/guide/${name}`).sort());
  });

  it.each(guideChapters.map((chapter) => [chapter.name, chapter] as const))('%s: every link, anchor and picture resolves', (name, chapter) => {
    for (const [, target] of chapter.source.matchAll(/\]\(([^)]+)\)/g)) {
      expect(resolveGuideLink(target, name, '/help'), target).not.toBeNull();
      const [path, anchor] = target.split('#');
      if (!anchor) continue;
      const linked = guideChapters.find((entry) => entry.name === (path ? path.replace(/\.md$/, '') : name));
      expect(linked?.headings.map((heading) => heading.id), target).toContain(anchor);
    }
    const ids = chapter.headings.map((heading) => heading.id);
    expect(new Set(ids).size).toBe(ids.length);
    const nodes = read(chapter.source, name).flatMap((section) => inlines(section.blocks));
    const shown = nodes.flatMap((node) => node.type === 'link' && guidePicture(node.href) ? [{ ...guidePicture(node.href)!, alt: plainText(node.children) }] : []);
    expect(shown).toHaveLength(chapter.source.split('images/').length - 1);
    for (const picture of shown) expect(picture.alt).not.toBe('');
    // A tag or a comment that the page cannot read would show as text.
    expect(nodes.filter((node) => node.type === 'text' && /<\/?[a-z!]|!\[/i.test(node.text))).toEqual([]);
  });

  it('states the true proportions of every picture and leaves no file unused', () => {
    const used = new Set<string>();
    for (const chapter of guideChapters) {
      for (const [, name, width, height] of chapter.source.matchAll(/<img src="images\/([^"]+)" alt="[^"]+" width="(\d+)" height="(\d+)">/g)) {
        used.add(name);
        const [w, h] = webpSize(file(`images/${name}`));
        expect(Math.abs((Number(width) * h) / w - Number(height)), name).toBeLessThan(1);
      }
    }
    expect([...used].sort()).toEqual(readdirSync(new URL('images/', directory)).sort());
  });

  it('never turns the text of a chapter into markup or a script address', () => {
    const [section] = read('<script>alert(1)</script> [a](javascript:alert(1)) [b](//evil.test) [c](unknown.md)');
    expect(inlines(section.blocks).every((node) => node.type === 'text')).toBe(true);
    const [picture] = read('<img src="https://evil.test/a.png" onerror="alert(1)" alt="x">');
    expect(inlines(picture.blocks).filter((node) => node.type === 'link' && guidePicture(node.href))).toEqual([]);
    expect(resolveGuideLink('images/missing.webp', 'README', '/help')).toBeNull();
  });

  it('keeps notes apart and code untouched', () => {
    const sections = read('a\n\n> note\n\n```text\n> kept <img src="images/x.webp">\n```');
    expect(sections.map((section) => section.type)).toEqual(['text', 'note', 'text']);
    expect(sections[2].blocks).toEqual([{ type: 'code', language: 'text', text: '> kept <img src="images/x.webp">' }]);
  });

  it('gives headings the anchors GitHub gives them', () => {
    expect(headingAnchor('4.5 减面、绑骨和其他加工')).toBe('45-减面绑骨和其他加工');
    expect(headingAnchor('2.3 Batch A-b')).toBe('23-batch-a-b');
  });
});

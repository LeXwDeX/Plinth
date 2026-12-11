import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import defaultCatalog from '../../../internal/catalog/default_catalog.json';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');
const shell = read('./studio-shell.tsx');
const chat = read('./chat-column.tsx');
const board = read('../workspace/workspace-canvas-board.tsx');
const boardDrop = read('../workspace/board-file-drop.ts');
const zh = defaultCatalog.application.content.messages as Record<string, string>;
const en = defaultCatalog.application.localization.bundles.en.messages as Record<string, string>;

// #954: where the window-wide drop is mounted and who receives it. The behaviour is in window-drop-layer.test.tsx and
// composer-drop-954.test.tsx; this pins the wiring the canvas board (not renderable in jsdom) and the shell rely on.
describe('window-wide drop wiring (#954)', () => {
  it('mounts one layer in the studio shell, measuring the chat slot', () => {
    expect(shell.match(/<WindowDropLayer /g)).toHaveLength(1);
    expect(shell).toContain('<WindowDropLayer chatSlot={chatSlot} />');
    expect(shell).toContain('ref={chatSlot}');
  });

  it('the chat column registers its attach path and reports its locked state', () => {
    expect(chat).toContain('registerChatDropTarget({');
    expect(chat).toContain('locked: dropLocked');
    // The receiver hands back what was really attached, so "added" is only said when a picture was.
    expect(chat).toContain('return attachFiles(files);');
    expect(chat).toContain('const attachFiles = useCallback(async (files: File[]): Promise<boolean> => {');
  });

  it('the canvas board takes every outside file drop, splits it, and registers the placement for the rest of the window', () => {
    // #1027: the board answers through the shared outside-drag check (a picture of the page is not an outside file).
    expect(board).toContain('takeBoardFileDrop(event, { schema: dropContext.current.schema, place: placeFiles })');
    expect(board).toContain('takeBoardFileDragOver(event)');
    expect(board).not.toContain('isExternalFileDrag');
    expect(board).not.toContain("types.includes('Files')");
    expect(boardDrop).toContain('isOutsideFileDrag(event.dataTransfer?.types)');
    expect(boardDrop).toContain('routeDroppedFiles(event.dataTransfer?.files');
    expect(board).toContain('registerBoardDropTarget({ accept: placeFiles })');
    // The old filter that left a non-picture to the browser is gone.
    expect(board).not.toContain("filter((file) => file.type.startsWith('image/'));\n      if (files.length === 0) return;\n      event.preventDefault();");
  });

  it('#955: the board takes a 3D drop (preventDefault first) and hands it to the import; the shell registers that import once', () => {
    // The board's drop handler takes every outside file drop before it looks at what the files are.
    const takeIndex = boardDrop.indexOf('if (!isOutsideFileDrag(event.dataTransfer?.types)) return false;\n  event.preventDefault();');
    expect(takeIndex).toBeGreaterThan(0);
    expect(boardDrop.indexOf('models: (files) => { deliverDroppedModels(schema, files); }')).toBeGreaterThan(takeIndex);
    expect(shell).toContain('registerModelDropTarget({ accept: (files) => { void importDroppedModels(schema, files); } })');
    expect(shell.match(/registerModelDropTarget\(/g)).toHaveLength(1);
  });

  it('declares every drop text in both bundles', () => {
    const keys = ['chat_title', 'chat_hint', 'board_title', 'board_hint', 'board_unavailable_hint', 'board_fallback',
      'unsupported', 'unsupported_one', 'locked', 'field_disabled', 'no_session', 'field_intent', 'field_disabled_intent',
      'model_hint', 'format_separator', 'unsupported_model', 'unsupported_model_one', 'model_too_large', 'model_too_large_one', 'model_importing', 'model_opened',
      'model_imported_elsewhere', 'model_continues_elsewhere', 'model_queued', 'model_imported_held', 'model_imported', 'model_failed', 'model_failed_plain',
      'model_unavailable', 'model_picker_unsupported', 'model_picker_unsupported_one'].map((key) => `ui.studio.window_drop.${key}`);
    for (const key of keys) {
      expect(zh[key], key).toBeTruthy();
      expect(en[key], key).toBeTruthy();
    }
    // The count texts keep their placeholders in both languages.
    expect(zh['ui.studio.window_drop.unsupported']).toContain('{count}');
    expect(en['ui.studio.window_drop.unsupported']).toContain('{filename}');
    // #1068: the picker's refusal names the file and the count, and the import-unavailable reason exists in both bundles.
    for (const bundle of [zh, en]) {
      expect(bundle['ui.studio.window_drop.model_picker_unsupported']).toContain('{filename}');
      expect(bundle['ui.studio.window_drop.model_picker_unsupported_one']).toContain('{filename}');
      expect(bundle['ui.unavailable.reason.stage.import_unavailable']).toBeTruthy();
    }
    // #955: the texts that say what can be dropped read the Schema's formats and ceiling (placeholders, not a copy of them).
    for (const bundle of [zh, en]) {
      for (const key of ['unsupported_model', 'unsupported_model_one', 'model_too_large', 'model_too_large_one', 'model_picker_unsupported', 'model_picker_unsupported_one']) {
        expect(bundle[`ui.studio.window_drop.${key}`], key).toContain('{formats}');
        expect(bundle[`ui.studio.window_drop.${key}`], key).toContain('{limit}');
        expect(bundle[`ui.studio.window_drop.${key}`], key).not.toMatch(/GLB|PLY|\d+ ?MB/);
      }
      expect(bundle['ui.studio.window_drop.model_failed']).toContain('{reason}');
    }
  });
});

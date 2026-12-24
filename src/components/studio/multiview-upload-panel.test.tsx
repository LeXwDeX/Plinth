// @vitest-environment jsdom
import { Component, useState, type ReactNode } from 'react';
import { cleanup, fireEvent, render, screen, type RenderResult } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { MultiviewUploadPanel } from '@/components/studio/multiview-upload-panel';
import type { MultiviewOffering } from '@/lib/workspace/multiview-upload';
import { useChatStore } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore } from '@/store/workspace-store';

vi.hoisted(() => {
  const memory = new Map<string, string>();
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      getItem: (key: string) => memory.get(key) ?? null, setItem: (key: string, value: string) => { memory.set(key, value); },
      removeItem: (key: string) => { memory.delete(key); }, clear: () => memory.clear(),
    },
  });
});
const schema = defaultCatalog.application;
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema }) }));

const target = {
  offering: { model_name: 'Tripo H3' },
  views: [{ value: 'front', label: '正面' }, { value: 'left', label: '左侧' }, { value: 'back', label: '背面' }, { value: 'right', label: '右侧' }],
  mode: 'labelled',
  defaultViews: ['front', 'left', 'back', 'right'],
  requiredView: 'front',
  minPictures: 2,
  maxPictures: 4,
} as unknown as MultiviewOffering;
const images = ['/api/v1/tasks/t1/assets/a1', '/api/v1/tasks/t1/assets/a2'];
const messages = (defaultCatalog.application as { content: { messages: Record<string, string> } }).content.messages;

/** Opens a picker of the panel (the project's own dropdown) and returns its options' labels. */
function open(trigger: HTMLElement): HTMLElement[] {
  fireEvent.click(trigger);
  return screen.getAllByRole('option');
}
function options(trigger: HTMLElement): string[] {
  const labels = open(trigger).map((option) => option.textContent ?? '');
  fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' });
  return labels;
}
function choose(trigger: HTMLElement, label: string): void {
  const option = open(trigger).find((item) => item.textContent === label)!;
  fireEvent.pointerDown(option, { pointerType: 'mouse' });
  fireEvent.mouseMove(option);
  fireEvent.click(option);
}
const shown = (view: RenderResult) => view.getAllByTestId('studio-multiview-upload-view').map((node) => node.querySelector('span')?.textContent);

/** Stands in for the chat region's error boundary: records what the real one would have replaced the chat with. */
class Boundary extends Component<{ caught: Error[]; children: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() { return { failed: true }; }
  componentDidCatch(error: Error) { this.props.caught.push(error); }
  render() { return this.state.failed ? <p data-testid="boundary-fallback" /> : this.props.children; }
}

beforeEach(() => {
  useStudioStore.setState({ stageImage: null });
  useChatStore.setState({ activeSessionId: 's1', messagesBySession: { s1: [] } });
  useWorkspaceStore.setState({ attachmentSources: {} });
  // React logs a caught render error; the assertions below are what count.
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe('dismissing the multiview question keeps the hook order (#387)', () => {
  it('hides the panel without a render error and shows it again for different pictures', () => {
    const caught: Error[] = [];
    const onDismiss = vi.fn();
    const panel = (pictures: readonly string[]) => (
      <Boundary caught={caught}><MultiviewUploadPanel images={pictures} target={target} onConfirm={vi.fn()} onDismiss={onDismiss} /></Boundary>
    );
    const view = render(panel(images));
    expect(view.getByTestId('studio-multiview-upload')).toBeTruthy();

    // "收起" (#721; "不是" before): the panel returns null on the next render. Returning before the store hooks ran made React throw
    // #300 ("Rendered fewer hooks than expected") and the chat region fell back to its error boundary.
    fireEvent.click(view.getByTestId('studio-multiview-upload-dismiss'));
    expect(caught.map((error) => error.message)).toEqual([]);
    expect(onDismiss).toHaveBeenCalledTimes(1);
    expect(view.queryByTestId('studio-multiview-upload')).toBeNull();

    // New pictures make the question relevant again; the reverse hook-count change (#310) must not throw either.
    view.rerender(panel([...images, '/api/v1/tasks/t1/assets/a3']));
    expect(caught.map((error) => error.message)).toEqual([]);
    expect(view.getByTestId('studio-multiview-upload')).toBeTruthy();
    expect(view.getAllByTestId('studio-multiview-upload-thumb')).toHaveLength(3);
  });
});

// #752: the chat column re-derives the target from the offerings projection, so a new views array arrives on every
// render (and when the 3D pick changes to a model with the same views). The labels the person chose stay. #1392: other
// view keys used to reset every label to the default order; now a label the new target takes stays, and one it does not
// take becomes 不用这张, because the model can be changed on the panel itself.
describe('the views the person chose in the multiview panel', () => {
  it('stay when the target is re-derived with the same view keys, and one the new keys lack is left out', () => {
    const panel = (next: MultiviewOffering) => <MultiviewUploadPanel images={images} target={next} onConfirm={vi.fn()} />;
    const view = render(panel(target));
    choose(view.getAllByTestId('studio-multiview-upload-view')[1], '背面');
    expect(shown(view)).toEqual(['正面', '背面']);

    const sameKeys = { ...target, offering: { model_name: 'Tripo P2' }, views: target.views.map((option) => ({ ...option })) };
    view.rerender(panel(sameKeys as unknown as MultiviewOffering));
    expect(shown(view)).toEqual(['正面', '背面']);

    const otherKeys = { ...target, views: [target.views[0], target.views[3], target.views[1]] };
    view.rerender(panel(otherKeys as unknown as MultiviewOffering));
    expect(shown(view)).toEqual(['正面', messages['ui.studio.multiview_upload.view_none']]);
  });
});

// #1392: the panel offers every view of the chosen model, and the model itself for this time.
describe('the model and the views of the multiview panel (#1392)', () => {
  const more = [['top', '顶部'], ['bottom', '底部'], ['front_left', '左前'], ['front_right', '右前'], ['back_left', '左后'], ['back_right', '右后'], ['unknown', '不确定']]
    .map(([value, label]) => ({ value, label }));
  const tripo = { ...target, offering: { model_id: 'tripo', model_name: 'Tripo H3' } } as unknown as MultiviewOffering;
  const meshy = { ...tripo, offering: { model_id: 'meshy', model_name: 'Meshy 7.5' }, mode: 'ordered', firstViewOnly: true, minPictures: 1,
    views: [...target.views, ...more.slice(0, 2)] } as unknown as MultiviewOffering;
  const rodin = { ...tripo, offering: { model_id: 'rodin', model_name: 'Rodin Gen-2.5' }, mode: 'marked', requiredView: '', minPictures: 1, maxPictures: 5,
    views: [...target.views, ...more], defaultViews: [...target.defaultViews, 'unknown'] } as unknown as MultiviewOffering;
  const five = [1, 2, 3, 4, 5].map((index) => `/api/v1/assets/a${index}`);
  const none = messages['ui.studio.multiview_upload.view_none'];
  function Panel({ onConfirm }: { onConfirm: (choices: string[]) => void }) {
    const [model, setModel] = useState('tripo');
    const targets = [tripo, meshy, rodin];
    return <MultiviewUploadPanel images={five} targets={targets} onTargetChange={setModel} onConfirm={onConfirm}
      target={targets.find((item) => item.offering.model_id === model)!} />;
  }

  it('names the models that take the views the chosen one has not, and switches with one press', () => {
    const view = render(<Panel onConfirm={vi.fn()} />);
    const others = () => view.queryAllByTestId('studio-multiview-upload-more-views-use');
    expect(others().map((node) => node.textContent)).toEqual([
      '换 Meshy 7.5（顶部、底部）', '换 Rodin Gen-2.5（顶部、底部、左前、右前、左后、右后、不确定）',
    ]);
    choose(view.getAllByTestId('studio-multiview-upload-view')[1], '右侧');
    fireEvent.click(others()[0]);
    expect(view.getByTestId('studio-multiview-upload-model').textContent).toContain('Meshy 7.5');
    expect(shown(view)[1]).toBe('右侧');
    expect(others().map((node) => node.textContent)).toEqual(['换 Rodin Gen-2.5（左前、右前、左后、右后、不确定）']);
    fireEvent.click(others()[0]);
    expect(view.queryByTestId('studio-multiview-upload-more-views')).toBeNull();
  });

  it('lists the models and gives each picture the views of the chosen one', () => {
    const view = render(<Panel onConfirm={vi.fn()} />);
    const model = view.getByTestId('studio-multiview-upload-model');
    expect(options(model)).toEqual(['Tripo H3', 'Meshy 7.5', 'Rodin Gen-2.5']);
    const last = () => view.getAllByTestId('studio-multiview-upload-view')[4];
    expect(options(last())).toEqual([none, '正面', '左侧', '背面', '右侧']);
    expect(shown(view)).toEqual(['正面', '左侧', '背面', '右侧', none]);
    choose(model, 'Meshy 7.5');
    expect(options(last())).toEqual([none, '正面', '左侧', '背面', '右侧', '顶部', '底部']);
    expect(shown(view)).toEqual(['正面', '左侧', '背面', '右侧', none]);
    choose(model, 'Rodin Gen-2.5');
    expect(options(last())).toEqual([none, '正面', '左侧', '背面', '右侧', ...more.map((item) => item.label)]);
    expect(shown(view)).toEqual(['正面', '左侧', '背面', '右侧', '不确定']);
    expect(view.getByTestId('studio-multiview-upload').textContent).toContain(messages['ui.studio.multiview_upload.tip']);
  });

  it('takes a repeated view and no front on Rodin, and says why Tripo does not', () => {
    const onConfirm = vi.fn();
    const view = render(<Panel onConfirm={onConfirm} />);
    const model = view.getByTestId('studio-multiview-upload-model');
    const confirm = view.getByTestId('studio-multiview-upload-confirm') as HTMLButtonElement;
    choose(view.getAllByTestId('studio-multiview-upload-view')[0], '左侧');
    expect(confirm.disabled).toBe(true);
    expect(view.getByTestId('studio-multiview-upload-invalid')).toBeTruthy();
    choose(model, 'Rodin Gen-2.5');
    expect(shown(view)).toEqual(['左侧', '左侧', '背面', '右侧', '不确定']);
    expect(view.queryByTestId('studio-multiview-upload-invalid')).toBeNull();
    expect(view.getByTestId('studio-multiview-upload-hint').textContent).toBe(
      messages['ui.studio.multiview_upload.hint_marked'].replace('{maximum}', '5').replace('{model}', 'Rodin Gen-2.5'));
    fireEvent.click(confirm);
    expect(onConfirm).toHaveBeenCalledWith(['left', 'left', 'back', 'right', 'unknown']);
    // Back on Tripo the person's own mark stays and the default that repeats it is left out.
    choose(model, 'Tripo H3');
    expect(shown(view)).toEqual(['左侧', none, '背面', '右侧', none]);
  });

  it('has its texts in both language packs, with the numbers and the model filled in', () => {
    const english = (schema.localization.bundles as Record<string, { messages: Record<string, string> }>).en.messages;
    for (const [key, fields] of Object.entries({
      model_label: [], tip: [], hint: ['{model}', '{maximum}'], hint_marked: ['{model}', '{maximum}'],
      invalid: ['{model}', '{minimum}', '{maximum}'], invalid_marked: ['{model}', '{minimum}', '{maximum}'], lock_note: ['{locked}', '{model}'],
    })) {
      for (const pack of [messages, english]) {
        for (const field of ['', ...fields]) expect(pack[`ui.studio.multiview_upload.${key}`]).toContain(field);
        expect(pack[`ui.studio.multiview_upload.${key}`]).toBeTruthy();
      }
    }
  });
});

// #373: the panel makes the model it names even when the session's 3D pick takes no views; it says so in one line.
describe('the multiview panel note about the picked 3D model', () => {
  it('names the picked model and the model this one uses', () => {
    const view = render(<MultiviewUploadPanel images={images} target={target} lockNote={{ locked: 'Rodin Gen-2.5', model: 'Tripo P2 多视图' }} onConfirm={vi.fn()} />);
    const note = view.getByTestId('studio-multiview-upload-lock-note');
    expect(note.textContent).toBe(messages['ui.studio.multiview_upload.lock_note'].replace('{locked}', 'Rodin Gen-2.5').replace('{model}', 'Tripo P2 多视图'));
    expect(note.textContent).toContain('Rodin Gen-2.5');
    expect(note.textContent).toContain('Tripo P2 多视图');
  });

  // #670: each picture and its view picker are named in words, not by a bare number.
  it('names each picture and its view picker in words', () => {
    const messages = schema.content.messages as Record<string, string>;
    const view = render(<MultiviewUploadPanel images={images} target={target} onConfirm={vi.fn()} />);
    const second = (key: string) => messages[key].replace('{index}', '2');
    expect(view.getAllByRole('img').map((node) => node.getAttribute('alt'))[1]).toBe(second('ui.studio.multiview_upload.image_label'));
    expect(view.getAllByTestId('studio-multiview-upload-view')[1].getAttribute('aria-label')).toBe(second('ui.studio.multiview_upload.view_label'));
  });

  it('shows no note when the target is the pick or nothing is picked', () => {
    const same = render(<MultiviewUploadPanel images={images} target={target} lockNote={null} onConfirm={vi.fn()} />);
    expect(same.queryByTestId('studio-multiview-upload-lock-note')).toBeNull();
    same.unmount();
    const absent = render(<MultiviewUploadPanel images={images} target={target} onConfirm={vi.fn()} />);
    expect(absent.queryByTestId('studio-multiview-upload-lock-note')).toBeNull();
  });
});

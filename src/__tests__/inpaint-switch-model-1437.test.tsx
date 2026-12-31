// @vitest-environment jsdom
import React from 'react';
import { readFileSync } from 'node:fs';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';

import defaultCatalog from '../../internal/catalog/default_catalog.json';
import type { OfferingWire } from '@/lib/agent-offerings';
import { InpaintDialog } from '@/components/workspace/canvas-image-actions';
import { formatSchemaText } from '@/lib/product-schema';

/**
 * #1437: the chosen model cannot inpaint. The dialog names a model that can and switches to it on one click;
 * nothing switches by itself, and without such a model it only explains.
 */
const schema = defaultCatalog.application;
const messages = schema.content.messages as Record<string, string>;

vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema, text: (key: string) => messages[key] ?? '' }),
}));
vi.mock('@/hooks/use-style-lock', () => ({
  useStyleLock: () => ({ lock: { enabled: false, text: '', references: [] } }),
}));

const size = { width: 2048, height: 1152 };
const request = {
  imageUrl: '/api/v1/assets/a1', source: new Blob(['s']), mask: new Blob(['m']), frame: { x: 0, y: 0, ...size }, size,
};
function model(id: string, inpaints: boolean, output = '2048x1152', available = true): OfferingWire {
  return {
    id: `p/${id}/image-to-image`, revision: '1', provider_id: 'p', provider_name: 'P', model_id: id, model_name: `Model ${id}`,
    capability: 'image-to-image', available,
    parameters: [
      { name: 'prompt', type: 'text', semantic: 'prompt', label: 'Prompt', required: true },
      { name: 'picture', type: 'asset-array', semantic: 'reference-image', label: 'Picture', required: true },
      ...(inpaints ? [{ name: 'region', type: 'asset', semantic: 'mask', label: 'Mask' }] : []),
      { name: 'size', type: 'select', semantic: 'output-size', label: 'Size', options: [{ value: output, label: output }] },
    ] as OfferingWire['parameters'],
  };
}
const switchText = (name: string) => formatSchemaText(messages['ui.common.parenthetical'], {
  text: messages['ui.canvas.mask.switch_title'], detail: name,
});

function Page({ offerings, onSwitch }: { offerings: OfferingWire[]; onSwitch: (id: string) => void }) {
  const [modelId, setModelId] = React.useState('plain');
  return (
    <InpaintDialog request={request} offerings={offerings} modelId={modelId} uploadBlob={async () => ''} onClose={() => undefined}
      onSwitchModel={(id) => { onSwitch(id); setModelId(id); }} />
  );
}

afterEach(cleanup);

it('switches to the named model on one click and goes on with the same selection', () => {
  const onSwitch = vi.fn();
  render(<Page offerings={[model('plain', false), model('masked', true)]} onSwitch={onSwitch} />);
  expect(screen.getByTestId('inpaint-unavailable')).toBeTruthy();
  const button = screen.getByTestId('inpaint-switch-model');
  expect(button.textContent).toBe(switchText('Model masked'));
  expect(onSwitch).not.toHaveBeenCalled();
  fireEvent.click(button);
  expect(onSwitch.mock.calls).toEqual([['masked']]);
  expect(screen.queryByTestId('inpaint-unavailable')).toBeNull();
  expect(screen.getByText(messages['ui.canvas.inpaint.prepare'])).toBeTruthy();
});

it('offers a model that returns the canvas size before one that does not', () => {
  render(<Page offerings={[model('plain', false), model('square', true, '1024x1024'), model('fits', true)]} onSwitch={vi.fn()} />);
  expect(screen.getByTestId('inpaint-switch-model').textContent).toBe(switchText('Model fits'));
});

it('only explains when no available model can inpaint', () => {
  render(<Page offerings={[model('plain', false), model('off', true, '2048x1152', false)]} onSwitch={vi.fn()} />);
  expect(screen.getByTestId('inpaint-unavailable')).toBeTruthy();
  expect(screen.queryByTestId('inpaint-switch-model')).toBeNull();
});

it('switches through the same pick as the model picker, here and in the board mask tool (#1440)', () => {
  const board = readFileSync('src/components/workspace/workspace-canvas-board.tsx', 'utf8');
  expect(board).toContain("onSwitchModel={(modelId) => pickModel('image', modelId)}");
  expect(board).toContain("pickModel('image', maskSwitchTarget.model_id);");
  expect(board).toContain('const pickModel = usePickGenerationModel();');
  expect(board).not.toContain("setModel('image'");
});

import { readFileSync } from 'node:fs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { drawInpaintLayer, InpaintSizeMismatchError, readInpaintJob, readInpaintJobs, removeInpaintJob, saveInpaintJob, type InpaintJob } from './inpaint-layer';

const job = (taskId: string, extra: Partial<InpaintJob> = {}): InpaintJob => ({
  taskId, sessionId: 's1', maskUrl: '/api/v1/assets/mask', frame: { x: 10, y: 20, width: 300, height: 200 }, size: { width: 900, height: 600 }, ...extra,
});

function picture(tag: string, width: number, height: number): CanvasImageSource {
  return { tag, width, height } as unknown as CanvasImageSource;
}

function contextRecorder() {
  const calls: string[] = [];
  const context = {
    globalCompositeOperation: 'source-over',
    clearRect: (...args: number[]) => calls.push(`clear:${args.join(',')}`),
    drawImage: (image: { tag: string }, ...args: number[]) => calls.push(`draw:${image.tag}:${context.globalCompositeOperation}:${args.join(',')}`),
  };
  return { calls, context };
}

describe('inpaint layer drawing', () => {
  it('draws the result at the mask size, then knocks the mask out of it', () => {
    const { calls, context } = contextRecorder();
    drawInpaintLayer(context as never, picture('result', 900, 600), picture('mask', 900, 600), { width: 900, height: 600 });
    expect(calls).toEqual(['clear:0,0,900,600', 'draw:result:source-over:0,0,900,600', 'draw:mask:destination-out:0,0,900,600']);
    expect(context.globalCompositeOperation).toBe('source-over');
  });

  it('refuses a result whose pixels do not match the mask size instead of stretching it', () => {
    const { calls, context } = contextRecorder();
    expect(() => drawInpaintLayer(context as never, picture('result', 2048, 2048), picture('mask', 3840, 2160), { width: 3840, height: 2160 }))
      .toThrow(InpaintSizeMismatchError);
    expect(calls).toEqual([]);
  });

  it('refuses a mask whose pixels do not match the target size', () => {
    const { calls, context } = contextRecorder();
    expect(() => drawInpaintLayer(context as never, picture('result', 3840, 2160), picture('mask', 2048, 2048), { width: 3840, height: 2160 }))
      .toThrow(InpaintSizeMismatchError);
    expect(calls).toEqual([]);
  });

});

type Rgba = readonly [number, number, number, number];
type Pixels = CanvasImageSource & { width: number; height: number; data: number[] };

function pixels(width: number, height: number, at: (x: number, y: number) => Rgba): Pixels {
  const data = Array.from({ length: width * height }, (_, index) => [...at(index % width, Math.floor(index / width))]).flat();
  return { width, height, data } as unknown as Pixels;
}

/** One pixel over another, both with straight alpha, as a canvas and the board's layers blend them. */
function over(top: readonly number[], under: readonly number[]): number[] {
  const alpha = top[3] / 255;
  const rest = (under[3] / 255) * (1 - alpha);
  const sum = alpha + rest;
  if (sum === 0) return [0, 0, 0, 0];
  return [...[0, 1, 2].map((channel) => Math.round((top[channel] * alpha + under[channel] * rest) / sum)), Math.round(sum * 255)];
}

/** A canvas that really holds pixels: enough of a 2D context for the layer, without scaling. */
function pixelContext(width: number, height: number, readable = true) {
  let data: number[] = new Array(width * height * 4).fill(0);
  const context = {
    globalCompositeOperation: 'source-over',
    clearRect: () => { data = data.map(() => 0); },
    drawImage: (image: Pixels) => {
      for (let index = 0; index < data.length; index += 4) {
        const [top, under] = [image.data.slice(index, index + 4), data.slice(index, index + 4)];
        const next = context.globalCompositeOperation === 'destination-out'
          ? [under[0], under[1], under[2], Math.round((under[3] * (255 - top[3])) / 255)]
          : over(top, under);
        data.splice(index, 4, ...next);
      }
    },
    getImageData: () => {
      if (!readable) throw new Error('out of memory');
      return { data: Uint8ClampedArray.from(data) };
    },
    putImageData: (image: { data: Uint8ClampedArray }) => { data = [...image.data]; },
  };
  return { context, at: (x: number, y: number) => data.slice((y * width + x) * 4, (y * width + x) * 4 + 4) };
}

describe('the layer over the picture it was made from (#1339)', () => {
  const size = { width: 16, height: 6 };
  // A shadow that fades to the right on a transparent ground; the selection is the columns 4 to 13.
  const shadow = (x: number): Rgba => (x < 15 ? [0, 0, 0, 150 - 10 * x] : [0, 0, 0, 0]);
  const selected = (x: number) => x >= 4 && x < 14;
  const mask = pixels(size.width, size.height, (x) => (selected(x) ? [0, 0, 0, 0] : [0, 0, 0, 255]));
  const draw = (result: Pixels, source?: CanvasImageSource | null, readable = true) => {
    const { context, at } = pixelContext(size.width, size.height, readable);
    drawInpaintLayer(context as never, result, mask, size, source);
    return at;
  };
  const each = (check: (x: number, y: number) => void) => {
    for (let y = 0; y < size.height; y += 1) for (let x = 0; x < size.width; x += 1) check(x, y);
  };
  const pixel = (image: Pixels, x: number, y: number) => image.data.slice((y * size.width + x) * 4, (y * size.width + x) * 4 + 4);

  it('gives the composed result again: an untouched shadow is not laid on itself', () => {
    const source = pixels(size.width, size.height, shadow);
    // The model drew an opaque red block over a part of the shadow and left the rest of the selection alone.
    const result = pixels(size.width, size.height, (x, y) => (x >= 6 && x < 9 && y >= 2 && y < 5 ? [200, 30, 30, 255] : shadow(x)));
    const layer = draw(result, source);
    each((x, y) => expect(over(layer(x, y), pixel(source, x, y)), `pixel ${x},${y}`).toEqual(pixel(result, x, y)));
  });

  it('takes a pixel a step off for untouched, and keeps a shadow the model changed', () => {
    const source = pixels(size.width, size.height, () => [40, 40, 40, 100]);
    const result = pixels(size.width, size.height, (x) => (x < 9 ? [41, 39, 40, 101] : [40, 40, 40, 130]));
    const layer = draw(result, source);
    expect(layer(5, 2)[3]).toBe(0);
    expect(layer(10, 2)).toEqual([40, 40, 40, 130]);
  });

  it('leaves the layer of an opaque picture as it was, unchanged pixels included', () => {
    const source = pixels(size.width, size.height, (x) => [x * 10, 90, 120, 255]);
    const result = pixels(size.width, size.height, (x, y) => (y < 3 ? [x * 10, 90, 120, 255] : [250, 250, 250, 255]));
    const [layer, before] = [draw(result, source), draw(result)];
    each((x, y) => {
      expect(layer(x, y)).toEqual(before(x, y));
      expect(layer(x, y)).toEqual(selected(x) ? pixel(result, x, y) : [...pixel(result, x, y).slice(0, 3), 0]);
    });
  });

  it('puts the whole patch down when the submitted picture is missing, of another size or unreadable', () => {
    const source = pixels(size.width, size.height, shadow);
    for (const layer of [draw(source), draw(source, null), draw(source, pixels(8, 6, shadow)), draw(source, source, false)]) {
      expect(layer(5, 2)).toEqual([...shadow(5)]);
      expect(layer(2, 2)[3]).toBe(0);
    }
  });

  it('is given the submitted picture by the dialog and the board', () => {
    const workspace = (name: string) => readFileSync(new URL(`../../components/workspace/${name}`, import.meta.url), 'utf8');
    expect(workspace('canvas-image-actions.tsx')).toMatch(/inpaint: \{[^}]*sourceUrl: request\.imageUrl/);
    expect(workspace('workspace-canvas-board.tsx')).toContain('renderInpaintLayer(result, mask, job.size, source)');
  });
});

describe('inpaint jobs in the browser session', () => {
  beforeEach(() => {
    const data = new Map<string, string>();
    vi.stubGlobal('sessionStorage', {
      get length() { return data.size; },
      key: (index: number) => [...data.keys()][index] ?? null,
      getItem: (name: string) => data.get(name) ?? null,
      setItem: (name: string, value: string) => { data.set(name, value); },
      removeItem: (name: string) => { data.delete(name); },
      clear: () => data.clear(),
    });
  });
  afterEach(() => vi.unstubAllGlobals());

  it('remembers a job across a reload and forgets it when done', () => {
    saveInpaintJob(job('t1'));
    expect(readInpaintJob('t1')).toEqual(job('t1'));
    removeInpaintJob('t1');
    expect(readInpaintJob('t1')).toBeNull();
  });

  it('lists only the jobs of the session in view', () => {
    saveInpaintJob(job('t1'));
    saveInpaintJob(job('t2', { sessionId: 's2' }));
    expect(readInpaintJobs('s1').map((item) => item.taskId)).toEqual(['t1']);
  });

  it('ignores corrupt or mismatched records', () => {
    sessionStorage.setItem('art-ai:inpaint-job:t3', '{not json');
    sessionStorage.setItem('art-ai:inpaint-job:t4', JSON.stringify({ ...job('t4'), size: { width: 0, height: 1 } }));
    sessionStorage.setItem('art-ai:inpaint-job:t5', JSON.stringify(job('other')));
    sessionStorage.setItem('art-ai:inpaint-job:t7', JSON.stringify(job('t7', { maskAssetId: 'not-an-asset' })));
    expect(readInpaintJob('t3')).toBeNull();
    expect(readInpaintJob('t4')).toBeNull();
    expect(readInpaintJob('t5')).toBeNull();
    expect(readInpaintJob('t7')).toBeNull();
  });

  it('keeps the submitted picture across a reload, and still reads a job without one (#1339)', async () => {
    saveInpaintJob(job('t8', { sourceUrl: '/api/v1/assets/source' }));
    sessionStorage.setItem('art-ai:inpaint-job:t9', JSON.stringify(job('t9')));
    vi.resetModules();
    const reloaded = await import('./inpaint-layer');
    expect(reloaded.readInpaintJob('t8')?.sourceUrl).toBe('/api/v1/assets/source');
    expect(reloaded.readInpaintJob('t9')).toEqual(job('t9'));
  });

  it('keeps the platform mask asset of a finished patch', () => {
    const maskAssetId = 'asset_0123456789abcdef0123456789abcdef';
    saveInpaintJob(job('t6', { maskAssetId }));
    expect(readInpaintJob('t6')?.maskAssetId).toBe(maskAssetId);
  });
});

import { Code } from '@connectrpc/connect';
import { expect, it } from 'vitest';
import {
  DesktopService,
  PointerButton,
  ScrollDirection,
  type DesktopAction,
} from '../src/gen/rpc/kibotos/ctrl/v1/desktop_service_pb';
import { CapabilityUnavailableError } from '../src/index';
import { FakeWorkspace, failure } from './fake-workspace';

it('performs every action', async () => {
  const requests: DesktopAction['action'][][] = [];
  const server = new FakeWorkspace({
    rpc: (router) =>
      router.service(DesktopService, {
        screenshot: () => ({ image: new Uint8Array([0x89, 0x50]), mediaType: 'image/png', width: 1280, height: 800 }),
        performActions: ({ actions }) => {
          requests.push(actions.map(({ action }) => action));
          return { pointer: { x: 5, y: 6 } };
        },
      }),
  });
  const { desktop } = server.workspace;
  expect(await desktop.screenshot()).toEqual({ image: new Uint8Array([0x89, 0x50]), width: 1280, height: 800 });
  await desktop.click(320, 180);
  await desktop.click(0, 0, { button: 'right', count: 3 });
  await desktop.doubleClick(1, 2);
  await desktop.move(3, 4);
  await desktop.drag({ x: 1, y: 2 }, { x: 3, y: 4 }, { button: 'middle' });
  await desktop.scroll('down', { amount: 5, x: 7, y: 8 });
  await desktop.scroll('left');
  await desktop.type('echo hello');
  await desktop.press('ctrl', 'c');
  await desktop.writeClipboard('text');
  await desktop.wait(250);
  expect(await desktop.perform([{ type: 'click' }, { type: 'press', keys: ['enter'] }])).toEqual({ x: 5, y: 6 });

  const { LEFT, MIDDLE, RIGHT } = PointerButton;
  expect(requests).toMatchObject([
    [{ case: 'clickPointer', value: { button: LEFT, count: 1, position: { x: 320, y: 180 } } }],
    [{ case: 'clickPointer', value: { button: RIGHT, count: 3, position: { x: 0, y: 0 } } }],
    [{ case: 'clickPointer', value: { button: LEFT, count: 2, position: { x: 1, y: 2 } } }],
    [{ case: 'movePointer', value: { position: { x: 3, y: 4 } } }],
    [
      { case: 'pressPointer', value: { button: MIDDLE, position: { x: 1, y: 2 } } },
      { case: 'movePointer', value: { position: { x: 3, y: 4 } } },
      { case: 'releasePointer', value: { button: MIDDLE } },
    ],
    [{ case: 'scrollPointer', value: { direction: ScrollDirection.DOWN, amount: 5, position: { x: 7, y: 8 } } }],
    [{ case: 'scrollPointer', value: { direction: ScrollDirection.LEFT, amount: 1 } }],
    [{ case: 'typeText', value: { text: 'echo hello' } }],
    [{ case: 'pressKeys', value: { keys: ['ctrl', 'c'] } }],
    [{ case: 'writeClipboard', value: { text: 'text' } }],
    [{ case: 'wait', value: { durationMs: 250 } }],
    [{ case: 'clickPointer', value: { count: 1 } }, { case: 'pressKeys', value: { keys: ['enter'] } }],
  ]);
  const last = requests.at(-1)![0]!;
  expect(last.case === 'clickPointer' && last.value.position).toBeUndefined();
});

/** A desktop that keeps the requests it gets. */
function recorder() {
  const requests: DesktopAction['action'][][] = [];
  const server = new FakeWorkspace({
    rpc: (router) =>
      router.service(DesktopService, {
        performActions: ({ actions }) => {
          requests.push(actions.map(({ action }) => action));
          return {};
        },
      }),
  });
  return { requests, desktop: server.workspace.desktop };
}

const bytes = (text: string) => new TextEncoder().encode(text).byteLength;

it('types long text in pieces that end between characters', async () => {
  const { desktop, requests } = recorder();
  // 1, 2, 3 and 4 bytes, so that the limits are somewhere within a character.
  const text = 'aü€😀'.repeat(1000);
  await desktop.type(text);
  const typed = requests.map((actions) => actions.map((action) => (action.case === 'typeText' ? action.value.text : '')));
  expect(typed.flat().join('')).toBe(text);
  expect(typed).toHaveLength(3);
  for (const texts of typed) {
    for (const piece of texts) expect(bytes(piece)).toBeLessThanOrEqual(1024);
    expect(texts.reduce((sum, piece) => sum + bytes(piece), 0)).toBeLessThanOrEqual(4096);
  }
  requests.length = 0;
  await desktop.type('x'.repeat(4096));
  await desktop.type('');
  expect(requests.map((actions) => actions.length)).toEqual([4]);
});

it('scrolls and waits longer than one action can', async () => {
  const { desktop, requests } = recorder();
  await desktop.scroll('up', { amount: 40, x: 1, y: 2 });
  await desktop.scroll('up', { amount: 16 * 65 });
  await desktop.scroll('up', { amount: 0 });
  await desktop.wait(12_500);
  const values = requests.map((actions) =>
    actions.map(({ case: kind, value }) => (kind === 'scrollPointer' ? value.amount : kind === 'wait' ? value.durationMs : 0)),
  );
  expect(values).toEqual([[16, 16, 8], Array(64).fill(16), [16], Array(5).fill(2000), [2000, 500]]);
});

it('names the limit before it sends too much', async () => {
  const { desktop, requests } = recorder();
  const text = 'x'.repeat(1024);
  for (const [actions, message] of [
    [[], 'number of actions in one request has to be from 1 to 64, not 0'],
    [Array(65).fill({ type: 'click' }), 'from 1 to 64, not 65'],
    [[{ type: 'click', count: 4 }], 'number of clicks has to be from 1 to 3'],
    [[{ type: 'scroll', direction: 'up', amount: 17 }], 'from 1 to 16'],
    [[{ type: 'press', keys: [] }], 'keys pressed together has to be from 1 to 8'],
    [[{ type: 'press', keys: Array(9).fill('a') }], 'from 1 to 8'],
    [[{ type: 'type', text: '' }], 'from 1 to 1024'],
    [[{ type: 'type', text: `${text}x` }], 'from 1 to 1024, not 1025'],
    [Array(5).fill({ type: 'type', text }), 'all texts typed in one request has to be from 1 to 4096'],
    [[{ type: 'writeClipboard', text: 'ü'.repeat(32_769) }], 'from 1 to 65536, not 65538'],
    [[{ type: 'wait', durationMs: 2001 }], 'from 1 to 2000'],
    [Array(6).fill({ type: 'wait', durationMs: 2000 }), 'all wait actions in one request has to be from 1 to 10000'],
  ] as [Parameters<typeof desktop.perform>[0], string][]) {
    await expect(desktop.perform(actions)).rejects.toThrow(message);
  }
  await expect(desktop.click(1, 2, { count: 4 })).rejects.toThrow('from 1 to 3');
  await expect(desktop.scroll('up', { amount: 1.5 })).rejects.toThrow('whole number');
  await expect(desktop.wait(-1)).rejects.toThrow('whole number');
  expect(requests).toEqual([]);
  // As much as is possible.
  await desktop.perform([
    ...Array<{ type: 'type'; text: string }>(4).fill({ type: 'type', text }),
    ...Array<{ type: 'wait'; durationMs: number }>(5).fill({ type: 'wait', durationMs: 2000 }),
    { type: 'writeClipboard', text: 'x'.repeat(65_536) },
  ]);
  expect(requests).toHaveLength(1);
});

it('says that a workspace has no desktop', async () => {
  const server = new FakeWorkspace({
    rpc: (router) =>
      router.service(DesktopService, {
        screenshot: () => {
          throw failure(Code.Unimplemented, 'CAPABILITY_UNAVAILABLE');
        },
      }),
  });
  await expect(server.workspace.desktop.screenshot()).rejects.toBeInstanceOf(CapabilityUnavailableError);
});

it('allows for the time that typing and waiting take', async () => {
  const limits: (number | undefined)[] = [];
  let busyMs = 0;
  const server = new FakeWorkspace({
    rpc: (router) =>
      router.service(DesktopService, {
        performActions: async (_, context) => {
          limits.push(Number(context.requestHeader.get('Connect-Timeout-Ms')));
          await new Promise((resolve) => setTimeout(resolve, busyMs));
          return {};
        },
      }),
  });
  const { desktop } = server.workspace;
  await desktop.click(1, 2);
  await desktop.type('a'.repeat(4096));
  // Characters count, not bytes.
  await desktop.type('😀'.repeat(1024));
  await desktop.perform([{ type: 'wait', durationMs: 2000 }, { type: 'type', text: 'ab' }, { type: 'wait', durationMs: 500 }]);
  await desktop.type('abc', { timeoutMs: 1000 });
  expect(limits).toEqual([30_000, 30_000 + 4096 * 30, 30_000 + 1024 * 30, 30_000 + 2500 + 60, 1000 + 90]);

  busyMs = 300;
  await desktop.type('a'.repeat(4096), { timeoutMs: 100 });
  await expect(desktop.click(1, 2, { timeoutMs: 100 })).rejects.toMatchObject({ timedOut: true });
});

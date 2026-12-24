import type { MessageInitShape } from '@bufbuild/protobuf';
import type { DataPlane } from './dataplane';
import { KibotosError } from './errors';
import {
  PointerButton,
  ScrollDirection,
  type DesktopActionSchema,
} from './gen/rpc/kibotos/ctrl/v1/desktop_service_pb';
import type { CallOptions } from './options';

export type MouseButton = 'left' | 'middle' | 'right';

/** The names of keys that are more than one character. The case does not matter. */
export type KeyName =
  | 'shift'
  | 'ctrl'
  | 'alt'
  | 'super'
  | 'enter'
  | 'tab'
  | 'escape'
  | 'backspace'
  | 'delete'
  | 'insert'
  | 'space'
  | 'home'
  | 'end'
  | 'pageup'
  | 'pagedown'
  | 'up'
  | 'down'
  | 'left'
  | 'right'
  | 'f1'
  | 'f2'
  | 'f3'
  | 'f4'
  | 'f5'
  | 'f6'
  | 'f7'
  | 'f8'
  | 'f9'
  | 'f10'
  | 'f11'
  | 'f12';

/** A key: its name, or the character it writes, such as `a` or `/`. */
export type Key = KeyName | (string & {});

/** Pixels from the top left corner of the screen. */
export interface Position {
  x: number;
  y: number;
}

/**
 * One step of {@link WorkspaceDesktop.perform}. Without a position the pointer stays where it is.
 *
 * A step has limits: 3 clicks, a scroll by 16, 8 keys, 1024 bytes of text, 65536 bytes for the
 * clipboard and a wait of 2000 ms.
 */
export type DesktopAction =
  | { type: 'move'; x: number; y: number }
  | { type: 'click'; x?: number; y?: number; button?: MouseButton; count?: number }
  | { type: 'pointerDown'; x?: number; y?: number; button?: MouseButton }
  | { type: 'pointerUp'; x?: number; y?: number; button?: MouseButton }
  | { type: 'scroll'; direction: 'up' | 'down' | 'left' | 'right'; amount?: number; x?: number; y?: number }
  | { type: 'type'; text: string }
  | { type: 'press'; keys: Key[] }
  | { type: 'writeClipboard'; text: string }
  | { type: 'wait'; durationMs: number };

export interface ClickOptions extends CallOptions {
  /** Default `left`. */
  button?: MouseButton;
  /** How often to click, at most 3. Default 1. */
  count?: number;
}

export interface ScrollOptions extends CallOptions {
  /** Steps of the wheel. Default 1. */
  amount?: number;
  /** Where to scroll. Default: where the pointer is. */
  x?: number;
  y?: number;
}

export interface Screenshot {
  /** A PNG. */
  image: Uint8Array;
  width: number;
  height: number;
}

const BUTTONS = { left: PointerButton.LEFT, middle: PointerButton.MIDDLE, right: PointerButton.RIGHT };
const DIRECTIONS = {
  up: ScrollDirection.UP,
  down: ScrollDirection.DOWN,
  left: ScrollDirection.LEFT,
  right: ScrollDirection.RIGHT,
};

function toMessage(action: DesktopAction): MessageInitShape<typeof DesktopActionSchema> {
  const position =
    'x' in action && action.x !== undefined && action.y !== undefined ? { x: action.x, y: action.y } : undefined;
  switch (action.type) {
    case 'move':
      return { action: { case: 'movePointer', value: { position } } };
    case 'click': {
      const { button = 'left', count = 1 } = action;
      return { action: { case: 'clickPointer', value: { button: BUTTONS[button], count, position } } };
    }
    case 'pointerDown':
      return { action: { case: 'pressPointer', value: { button: BUTTONS[action.button ?? 'left'], position } } };
    case 'pointerUp':
      return { action: { case: 'releasePointer', value: { button: BUTTONS[action.button ?? 'left'], position } } };
    case 'scroll': {
      const { direction, amount = 1 } = action;
      return { action: { case: 'scrollPointer', value: { direction: DIRECTIONS[direction], amount, position } } };
    }
    case 'type':
      return { action: { case: 'typeText', value: { text: action.text } } };
    case 'press':
      return { action: { case: 'pressKeys', value: { keys: action.keys } } };
    case 'writeClipboard':
      return { action: { case: 'writeClipboard', value: { text: action.text } } };
    case 'wait':
      return { action: { case: 'wait', value: { durationMs: action.durationMs } } };
  }
}

/** What one request carries at most. */
const LIMITS = {
  actions: 64,
  clicks: 3,
  scroll: 16,
  keys: 8,
  textBytes: 1024,
  allTextBytes: 4096,
  clipboardBytes: 65_536,
  waitMs: 2_000,
  allWaitsMs: 10_000,
  /** Typing and waiting, as {@link measure} counts it. After 30 seconds the platform ends a request. */
  durationMs: 20_000,
};

/** More than the platform needs to type a character, which it does one after the other. */
const TYPING_MS = 30;

const byteLength = (text: string): number => new TextEncoder().encode(text).byteLength;

/** What actions take together of the limits of one request. */
function measure(actions: DesktopAction[]): { textBytes: number; waitsMs: number; durationMs: number } {
  let textBytes = 0;
  let waitsMs = 0;
  let characters = 0;
  for (const action of actions) {
    if (action.type === 'type') {
      textBytes += byteLength(action.text);
      characters += [...action.text].length;
    }
    if (action.type === 'wait') waitsMs += action.durationMs;
  }
  return { textBytes, waitsMs, durationMs: characters * TYPING_MS + waitsMs };
}

function fitOneRequest(actions: DesktopAction[]): boolean {
  const { textBytes, waitsMs, durationMs } = measure(actions);
  return (
    actions.length <= LIMITS.actions &&
    textBytes <= LIMITS.allTextBytes &&
    waitsMs <= LIMITS.allWaitsMs &&
    durationMs <= LIMITS.durationMs
  );
}

/** Fails unless a request with these actions is one the workspace takes. */
function checkActions(actions: DesktopAction[]): void {
  const check = (what: string, value: number, limit: number): void => {
    if (!Number.isInteger(value) || value < 1 || value > limit) {
      throw new KibotosError(`${what} has to be from 1 to ${limit}, not ${value}`);
    }
  };
  check('The number of actions in one request', actions.length, LIMITS.actions);
  for (const action of actions) {
    switch (action.type) {
      case 'click':
        check('The number of clicks', action.count ?? 1, LIMITS.clicks);
        break;
      case 'scroll':
        check('The amount of a scroll action', action.amount ?? 1, LIMITS.scroll);
        break;
      case 'press':
        check('The number of keys pressed together', action.keys.length, LIMITS.keys);
        break;
      case 'type':
        check('The size in bytes of a text that is typed', byteLength(action.text), LIMITS.textBytes);
        break;
      case 'writeClipboard':
        check('The size in bytes of the text for the clipboard', byteLength(action.text), LIMITS.clipboardBytes);
        break;
      case 'wait':
        check('The time in ms of a wait action', action.durationMs, LIMITS.waitMs);
        break;
    }
  }
  const { textBytes, waitsMs, durationMs } = measure(actions);
  if (textBytes > 0) check('The size in bytes of all texts typed in one request', textBytes, LIMITS.allTextBytes);
  if (waitsMs > 0) check('The time in ms of all wait actions in one request', waitsMs, LIMITS.allWaitsMs);
  if (durationMs > 0) {
    const what = `The time in ms to type (${TYPING_MS} for a character) and wait in one request`;
    check(what, durationMs, LIMITS.durationMs);
  }
}

/** Cuts text into pieces that one action and one request can type, and never a character in two. */
function splitText(text: string): string[] {
  const pieces: string[] = [];
  let piece = '';
  let size = 0;
  let characters = 0;
  for (const character of text) {
    const bytes = byteLength(character);
    if (size + bytes > LIMITS.textBytes || (characters + 1) * TYPING_MS > LIMITS.durationMs) {
      pieces.push(piece);
      piece = '';
      size = 0;
      characters = 0;
    }
    piece += character;
    size += bytes;
    characters += 1;
  }
  if (piece) pieces.push(piece);
  return pieces;
}

/** Cuts a number into parts of at most `limit`. */
function splitNumber(what: string, value: number, limit: number): number[] {
  if (!Number.isInteger(value) || value < 0) throw new KibotosError(`${what} has to be a whole number, not ${value}`);
  const parts = Array<number>(Math.floor(value / limit)).fill(limit);
  if (value % limit > 0) parts.push(value % limit);
  return parts;
}

/** The desktop of a workspace that has a Pack with one. */
export class WorkspaceDesktop {
  readonly #dataPlane: DataPlane;

  /** @internal */
  constructor(dataPlane: DataPlane) {
    this.#dataPlane = dataPlane;
  }

  async screenshot(opts?: CallOptions): Promise<Screenshot> {
    const { image, width, height } = await this.#dataPlane.unary(
      'read',
      (clients, options) => clients.desktop.screenshot({}, options),
      opts,
    );
    return { image, width, height };
  }

  async click(x: number, y: number, opts: ClickOptions = {}): Promise<void> {
    await this.perform([{ type: 'click', x, y, button: opts.button, count: opts.count }], opts);
  }

  async doubleClick(x: number, y: number, opts?: Omit<ClickOptions, 'count'>): Promise<void> {
    await this.click(x, y, { ...opts, count: 2 });
  }

  async move(x: number, y: number, opts?: CallOptions): Promise<void> {
    await this.perform([{ type: 'move', x, y }], opts);
  }

  /** Moves from one point to another with a button held. */
  async drag(from: Position, to: Position, opts: Omit<ClickOptions, 'count'> = {}): Promise<void> {
    const { button } = opts;
    await this.perform(
      [
        { type: 'pointerDown', x: from.x, y: from.y, button },
        { type: 'move', x: to.x, y: to.y },
        { type: 'pointerUp', button },
      ],
      opts,
    );
  }

  async scroll(direction: 'up' | 'down' | 'left' | 'right', opts: ScrollOptions = {}): Promise<void> {
    const { amount = 1, x, y } = opts;
    const steps = splitNumber('The amount', amount, LIMITS.scroll);
    await this.#inTurn(
      steps.map((amount) => ({ type: 'scroll', direction, amount, x, y })),
      opts,
    );
  }

  /**
   * Types text of any length, character by character. Long text takes time: a thousand characters
   * need 12 seconds or more. Pasting is faster: {@link writeClipboard}, then `press('ctrl', 'v')`.
   *
   * Text of more than 666 characters is sent in several requests, one after the other. If one of
   * them fails, it is not repeated, and what was typed until then stays.
   */
  async type(text: string, opts?: CallOptions): Promise<void> {
    await this.#inTurn(
      splitText(text).map((piece) => ({ type: 'type', text: piece })),
      opts,
    );
  }

  /** Presses up to 8 keys together: `press('enter')`, `press('ctrl', 'c')`. */
  async press(...keys: Key[]): Promise<void> {
    await this.perform([{ type: 'press', keys }]);
  }

  /** Puts text of up to 64 KiB on the clipboard, for `press('ctrl', 'v')`. */
  async writeClipboard(text: string, opts?: CallOptions): Promise<void> {
    await this.perform([{ type: 'writeClipboard', text }], opts);
  }

  /** Waits in the workspace. */
  async wait(durationMs: number, opts?: CallOptions): Promise<void> {
    await this.#inTurn(
      splitNumber('The time', durationMs, LIMITS.waitMs).map((durationMs) => ({ type: 'wait', durationMs })),
      opts,
    );
  }

  /**
   * Performs several steps in one request, with nothing from elsewhere in between. Buttons that are
   * still down at the end are released. Returns where the pointer is.
   *
   * One request takes 64 steps, 4096 bytes of text to type, and waits of 10 seconds in all. Typing
   * and waiting may take 20 seconds together, at 30 ms for a character. More is an error and nothing
   * is done. The time limit of the request grows by the time that typing and waiting take.
   */
  async perform(actions: DesktopAction[], opts?: CallOptions): Promise<Position> {
    checkActions(actions);
    const timeoutMs = (opts?.timeoutMs ?? this.#dataPlane.http.timeoutMs) + measure(actions).durationMs;
    const { pointer } = await this.#dataPlane.unary(
      'write',
      (clients, options) => clients.desktop.performActions({ actions: actions.map(toMessage) }, options),
      { ...opts, timeoutMs },
    );
    return { x: pointer?.x ?? 0, y: pointer?.y ?? 0 };
  }

  /** Performs any number of actions, as many as possible in each request. */
  async #inTurn(actions: DesktopAction[], opts?: CallOptions): Promise<void> {
    let request: DesktopAction[] = [];
    for (const action of actions) {
      if (!fitOneRequest([...request, action])) {
        await this.perform(request, opts);
        request = [];
      }
      request.push(action);
    }
    if (request.length > 0) await this.perform(request, opts);
  }
}

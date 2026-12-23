import { Code, ConnectError, createConnectRouter, type ConnectRouter } from '@connectrpc/connect';
import { createFetchHandler } from '@connectrpc/connect/protocol';
import { ErrorDetailSchema, FailureReason, FailureStage } from '../src/gen/rpc/kibotos/ctrl/v1/types_pb';
import { Kibotos, type KibotosClientOptions } from '../src/index';
import { jsonResponse, sampleWorkspace } from './helpers';

export const ORIGIN = 'https://node.example.com';

export interface FakeRequest {
  method: string;
  url: URL;
  headers: Headers;
  body: Uint8Array;
}

/** What a workspace answers over HTTP, other than by RPC. */
export type HttpHandler = (request: FakeRequest) => Response | Promise<Response>;

export interface FakeWorkspaceOptions {
  rpc?: (router: ConnectRouter) => void;
  http?: HttpHandler;
  /** Answers other v1 requests than those for sessions. */
  api?: HttpHandler;
  client?: KibotosClientOptions;
}

/** A failure as the data plane reports it. */
export function failure(
  code: Code,
  reason: keyof typeof FailureReason,
  detail: { stage?: keyof typeof FailureStage; retryable?: boolean; inputOffset?: bigint; acceptedBytes?: bigint } = {},
): ConnectError {
  return new ConnectError('refused', code, undefined, [
    {
      desc: ErrorDetailSchema,
      value: {
        ...detail,
        reason: FailureReason[reason],
        stage: FailureStage[detail.stage ?? 'UNSPECIFIED'],
        message: `refused: ${reason}`,
      },
    },
  ]);
}

async function readBody(body: BodyInit | null | undefined): Promise<Uint8Array> {
  return new Uint8Array(await new Response(body).arrayBuffer());
}

/** Rejects as soon as the signal aborts, as a real `fetch` does. */
function untilAborted<T>(answer: Promise<T>, signal: AbortSignal | null | undefined): Promise<T> {
  if (!signal) return answer;
  return new Promise((resolve, reject) => {
    const abort = () => reject(signal.reason);
    signal.addEventListener('abort', abort, { once: true });
    answer.then(resolve, reject).finally(() => signal.removeEventListener('abort', abort));
  });
}

/** The API and the data plane of one workspace, as a `fetch`. */
export class FakeWorkspace {
  /** The bodies of the requests for sessions. */
  readonly sessionRequests: Record<string, unknown>[] = [];
  readonly requests: FakeRequest[] = [];
  /** Set by tests that change what sessions look like. */
  generation = 7;
  lifetimeMs = 300_000;
  maxRequestBodyBytes = 0;
  origin = ORIGIN;
  /** Answers requests for sessions with an error. */
  sessionError: (() => Response) | undefined;
  /** Credentials from before this number are refused. */
  validFrom = 1;
  refusal: () => ConnectError = () => failure(Code.Unauthenticated, 'SESSION_EXPIRED');
  /** Called before a request is handled; throw to break the connection. */
  before: (request: FakeRequest) => void | Promise<void> = () => {};
  /** Changes a response, for example to break it off. */
  after: (response: Response, request: FakeRequest) => Response = (response) => response;

  readonly kibotos: Kibotos;
  readonly #options: FakeWorkspaceOptions;
  readonly #handlers = new Map<string, (request: Request) => Promise<Response>>();

  constructor(options: FakeWorkspaceOptions = {}) {
    this.#options = options;
    const router = createConnectRouter({ connect: true, grpc: false, grpcWeb: false });
    options.rpc?.(router);
    for (const handler of router.handlers) this.#handlers.set(handler.requestPath, createFetchHandler(handler));
    this.kibotos = new Kibotos({
      apiKey: 'kb_test',
      baseUrl: 'https://api.example.com',
      fetch: (input, init) => untilAborted(this.#fetch(input as string | URL, init ?? {}), init?.signal),
      ...options.client,
    });
  }

  get workspace() {
    return this.kibotos.workspaces.ref('wks_123');
  }

  /** The credentials that the calls to a path used, in order. */
  credentials(path: string): (string | null)[] {
    return this.requests
      .filter(({ url }) => url.pathname.includes(path))
      .map(({ headers }) => headers.get('Authorization'));
  }

  async #fetch(input: string | URL, init: RequestInit): Promise<Response> {
    const url = new URL(input);
    const headers = new Headers(init.headers);
    init.signal?.throwIfAborted();
    const request: FakeRequest = {
      method: init.method ?? 'GET',
      url,
      headers,
      body: await readBody(init.body),
    };
    this.requests.push(request);
    if (init.redirect !== 'manual') throw new Error('Redirects have to be refused');

    if (url.hostname === 'api.example.com') {
      if (url.pathname.endsWith('/sessions')) return this.#session(request);
      if (this.#options.api) return this.#options.api(request);
      return jsonResponse(sampleWorkspace);
    }

    await this.before(request);
    const credential = Number(/^Bearer secret-(\d+)$/.exec(headers.get('Authorization') ?? '')?.[1]);
    const handler = this.#handlers.get(url.pathname);
    if (handler) {
      if (!(credential >= this.validFrom)) return this.after(this.#refuse(url.pathname), request);
      const response = await handler(
        new Request(url, { method: request.method, headers, body: request.body as BodyInit, signal: init.signal }),
      );
      return this.after(response, request);
    }
    if (!(credential >= this.validFrom)) return errorBody(401, 'unauthenticated', 'FAILURE_REASON_SESSION_EXPIRED');
    if (!this.#options.http) return errorBody(404, 'not_found', 'FAILURE_REASON_NOT_FOUND');
    return this.after(await this.#options.http(request), request);
  }

  #session(request: FakeRequest): Response {
    if (this.sessionError) return this.sessionError();
    const body = JSON.parse(new TextDecoder().decode(request.body)) as Record<string, unknown>;
    this.sessionRequests.push(body);
    if (body['expected_generation'] !== undefined && body['expected_generation'] !== this.generation) {
      return jsonResponse(
        { error: { code: 'generation_changed', message: 'Restarted', status: 409, request_id: 'r', retryable: false } },
        { status: 409 },
      );
    }
    return jsonResponse({
      id: `ses_${this.sessionRequests.length}`,
      workspace_id: 'wks_123',
      endpoint: this.origin,
      credential: `secret-${this.sessionRequests.length}`,
      expires_at: new Date(Date.now() + this.lifetimeMs).toISOString(),
      generation: this.generation,
      scopes: ['files:read', 'files:write', 'processes:execute', 'desktop:control', 'services:connect'],
      max_request_body_bytes: this.maxRequestBodyBytes,
    });
  }

  #refuse(path: string): Response {
    const error = this.refusal();
    const code = Code[error.code].replace(/(?!^)[A-Z]/g, '_$&').toLowerCase();
    // Streams report an error in their last message, unary calls in the response.
    const streaming = /\/(Start|Attach|WatchDir)$/.test(path);
    const detail = error.details[0] as unknown as { value: { reason: number; message: string } };
    const body = {
      code,
      message: error.rawMessage,
      details: [{ type: 'kibotos.ctrl.v1.ErrorDetail', value: encodeDetail(detail.value) }],
    };
    if (!streaming) {
      return new Response(JSON.stringify(body), {
        status: error.code === Code.PermissionDenied ? 403 : 401,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    const json = new TextEncoder().encode(JSON.stringify({ error: body }));
    const envelope = new Uint8Array(5 + json.byteLength);
    envelope[0] = 2;
    new DataView(envelope.buffer).setUint32(1, json.byteLength);
    envelope.set(json, 5);
    return new Response(envelope, { headers: { 'Content-Type': 'application/connect+proto' } });
  }
}

/** The one field of ErrorDetail that matters here, in the binary format: field 1, a number. */
function encodeDetail({ reason }: { reason: number }): string {
  return btoa(String.fromCharCode(0x08, reason)).replace(/=+$/, '');
}

export function errorBody(
  status: number,
  code: string,
  reason: string,
  init: { retryable?: boolean; headers?: Record<string, string> } = {},
): Response {
  return jsonResponse(
    { code, detail: { reason, message: `refused: ${reason}`, ...(init.retryable ? { retryable: true } : {}) } },
    { status, headers: init.headers },
  );
}

/** Lets a response deliver `messages` messages of a stream and then breaks the connection. */
export function breakAfter(response: Response, messages: number): Response {
  const reader = response.body!.getReader();
  let left = messages;
  const body = new ReadableStream<Uint8Array>({
    async pull(controller) {
      if (left === 0) {
        // An error discards what was not read yet.
        await new Promise((resolve) => setTimeout(resolve, 5));
        controller.error(new TypeError('terminated'));
        await reader.cancel().catch(() => {});
        return;
      }
      left -= 1;
      const { done, value } = await reader.read();
      if (done) controller.close();
      else controller.enqueue(value);
    },
  });
  return new Response(body, { status: response.status, headers: response.headers });
}

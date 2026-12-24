import { KibotosAPIError, hasErrorCode, isNotFound, type Workspace } from '@kibotos/sdk';
import { log } from './deployment';

export interface Services {
  /** Sends back what it gets, and ends when the client has ended. */
  echo: number;
  /** Answers HTTP requests. */
  http: number;
  /** The echo service on a Unix socket, or why there is none. */
  socket: { path: string } | { problem: string };
}

/** The platform connects to sockets in this directory only, if they are `root:root` and `0600`. */
const SOCKET = '/run/kibotos/services/echo.sock';
/** What the conformance server has in every workspace. */
const BUILT_IN: Services = { echo: 7, http: 8080, socket: { path: SOCKET } };
/** The ports that the program below serves in a real one. */
const STARTED = { echo: 17007, http: 18080 };

const ECHO = `
import http.server, os, socketserver, threading

class Echo(socketserver.BaseRequestHandler):
    def handle(self):
        while data := self.request.recv(65536):
            self.request.sendall(data)
`;

const PORTS = `${ECHO}
class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Length", "6")
        self.end_headers()
        self.wfile.write(b"hello\\n")

socketserver.ThreadingTCPServer.allow_reuse_address = True
echo = socketserver.ThreadingTCPServer(("127.0.0.1", ${STARTED.echo}), Echo)
page = http.server.ThreadingHTTPServer(("0.0.0.0", ${STARTED.http}), Page)
threading.Thread(target=page.serve_forever, daemon=True).start()
print("ready", flush=True)
echo.serve_forever()
`;

const UNIX_SOCKET = `${ECHO}
os.makedirs(os.path.dirname("${SOCKET}"), exist_ok=True)
os.umask(0o177)
server = socketserver.ThreadingUnixStreamServer("${SOCKET}", Echo)
print("ready", flush=True)
server.serve_forever()
`;

/** Runs a program that says when it is ready, and leaves it running. */
async function start(workspace: Workspace, program: string, user?: string): Promise<void> {
  const server = await workspace.spawn(['python3', '-c', program], { user });
  let output = '';
  for await (const { data } of server.output) {
    output += new TextDecoder().decode(data);
    if (/^ready$/m.test(output)) {
      server.detach();
      return;
    }
  }
  throw new Error(output.trim().split('\n').at(-1) || 'the program ended without a word');
}

/** Makes sure that something listens in the workspace. Returns undefined where that is not possible. */
export async function startServices(workspace: Workspace): Promise<Services | undefined> {
  try {
    (await workspace.connect(BUILT_IN.echo)).close();
    return BUILT_IN;
  } catch (error) {
    if (!isNotFound(error) && !hasErrorCode(error, 'unavailable', 'failed_precondition')) throw error;
  }
  if ((await workspace.exec(['sh', '-c', 'command -v python3'])).exitCode !== 0) return undefined;
  log('starting services in the workspace');
  await start(workspace, PORTS);
  return { ...STARTED, socket: await startSocket(workspace) };
}

async function startSocket(workspace: Workspace): Promise<Services['socket']> {
  try {
    await start(workspace, UNIX_SOCKET, 'root');
  } catch (error) {
    return { problem: `root cannot serve ${SOCKET}: ${(error as Error).message}` };
  }
  try {
    (await workspace.connectSocket(SOCKET)).close();
  } catch (error) {
    // The rules of the deployment. Anything else is for the test to find.
    if (error instanceof KibotosAPIError && error.status === 403) return { problem: `${SOCKET} is refused: ${error.message}` };
  }
  return { path: SOCKET };
}

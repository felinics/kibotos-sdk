import { hasErrorCode, isNotFound, type Workspace } from '@kibotos/sdk';
import { log } from './deployment';

export interface Services {
  /** Sends back what it gets, and ends when the client has ended. */
  echo: number;
  /** The same on a Unix socket. */
  echoSocket: string;
  /** Answers HTTP requests. */
  http: number;
}

/** What the conformance server has in every workspace. */
const BUILT_IN: Services = { echo: 7, echoSocket: '/run/echo.sock', http: 8080 };
/** What the program below serves in a real one. */
const STARTED: Services = { echo: 17007, echoSocket: '/tmp/kibotos-e2e-echo.sock', http: 18080 };

const PROGRAM = `
import http.server, os, socketserver, threading

class Echo(socketserver.BaseRequestHandler):
    def handle(self):
        while data := self.request.recv(65536):
            self.request.sendall(data)

class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Length", "6")
        self.end_headers()
        self.wfile.write(b"hello\\n")

socketserver.ThreadingTCPServer.allow_reuse_address = True
servers = [
    socketserver.ThreadingTCPServer(("127.0.0.1", ${STARTED.echo}), Echo),
    socketserver.ThreadingUnixStreamServer("${STARTED.echoSocket}", Echo),
    http.server.ThreadingHTTPServer(("0.0.0.0", ${STARTED.http}), Page),
]
for server in servers[1:]:
    threading.Thread(target=server.serve_forever, daemon=True).start()
print("ready", flush=True)
servers[0].serve_forever()
`;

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
  await workspace.files.write('/tmp/kibotos-e2e-services.py', PROGRAM);
  const server = await workspace.spawn(['python3', '/tmp/kibotos-e2e-services.py']);
  let output = '';
  for await (const { data } of server.output) {
    output += new TextDecoder().decode(data);
    if (output.includes('ready')) break;
  }
  if (!output.includes('ready')) throw new Error(`The services did not start: ${output}`);
  server.detach();
  return STARTED;
}

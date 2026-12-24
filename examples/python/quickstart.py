"""Create a workspace, work in it and delete it.

Usage:
    pip install kibotos
    export KIBOTOS_API_KEY="kb_..."
    python examples/python/quickstart.py
"""

from __future__ import annotations

import sys
import urllib.request

from kibotos import Kibotos, KibotosError

SERVER = """
import http.server

class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"hello from the workspace")

http.server.HTTPServer(("127.0.0.1", 8080), Handler).serve_forever()
"""


def main() -> None:
    with Kibotos() as client:
        print("Creating a workspace")
        workspace = client.workspaces.create(
            template="kibotos-coding",
            name="quickstart",
            resources={"vcpus": 1, "memory_mib": 1024},
            timeout={"seconds": 1800, "action": "delete"},
            labels={"example": "quickstart"},
        )
        try:
            print(f"{workspace.id} is {workspace.status} in {workspace.zone}")

            # A command, to its end
            result = workspace.exec(["python3", "--version"], check=True)
            print(result.stdout.strip())

            # A file, and a program that runs on
            workspace.files.write("server.py", SERVER)
            server = workspace.spawn(["python3", "server.py"])
            workspace.exec(["sh", "-c", "sleep 1"])

            # Its port, on this computer
            with (
                workspace.forward_port(8080) as tunnel,
                urllib.request.urlopen(f"http://127.0.0.1:{tunnel.local_port}/") as response,
            ):
                print(response.read().decode())

            server.terminate()
            print(f"The server ended with signal {server.wait().signal}")
        finally:
            workspace.delete()
            print(f"Deleted {workspace.id}")


if __name__ == "__main__":
    try:
        main()
    except (KibotosError, ValueError) as error:
        sys.exit(f"{type(error).__name__}: {error}")

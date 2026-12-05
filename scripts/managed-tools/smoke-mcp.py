#!/usr/bin/env python3
"""Exercise the actual packaged stdio connection, including Scrapling's browser policy."""

from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
import queue
import subprocess
import sys
import threading


class Fixture(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/script.js":
            content = b"document.body.append(' chromium rendered');"
            kind = "application/javascript"
        else:
            content = b"<html><body><main>fixture evidence</main><script src='/script.js'></script></body></html>"
            kind = "text/html"
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(content)))
        self.end_headers()
        self.wfile.write(content)

    def log_message(self, *_):
        pass


def smoke(launcher, profile, origin):
    env = os.environ | {"PRAIMATE_SCRAPLING_PROFILE": profile, "PRAIMATE_SCRAPLING_PRIVATE_ORIGINS": origin}
    with subprocess.Popen(launcher, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, env=env) as server:
        messages = queue.Queue()

        def read():
            for line in server.stdout:
                try:
                    messages.put(json.loads(line))
                except json.JSONDecodeError:
                    messages.put(line)
            messages.put(None)

        threading.Thread(target=read, daemon=True).start()
        request_id = 0

        def request(method, params=None, notify=False, error=False):
            nonlocal request_id
            request_id += 1
            payload = {"jsonrpc": "2.0", "method": method}
            if params is not None:
                payload["params"] = params
            if not notify:
                payload["id"] = request_id
            server.stdin.write(json.dumps(payload) + "\n")
            server.stdin.flush()
            if notify:
                return None
            while True:
                answer = messages.get(timeout=45)
                assert isinstance(answer, dict), f"Invalid stdout frame for {method}: {answer!r}"
                if answer.get("id") != request_id:
                    continue
                result = answer.get("result", {})
                failed = "error" in answer or result.get("isError", False)
                assert failed == error, f"{method}: {answer!r}"
                return result

        def call(name, arguments, error=False):
            return request("tools/call", {"name": name, "arguments": arguments}, error=error)

        try:
            request("initialize", {"protocolVersion": "2025-03-26", "capabilities": {}, "clientInfo": {"name": "praimate-smoke", "version": "1"}})
            request("notifications/initialized", notify=True)
            tools = {item["name"] for item in request("tools/list")["tools"]}
            assert tools
            if origin:
                assert {"make_request", "browser_fetch_once"} <= tools
                static = call("make_request", {"url": origin, "css_selector": "main", "format": "text"})
                assert "fixture evidence" in json.dumps(static)
                assert origin in json.dumps(static)
                call("make_request", {"url": "http://127.0.0.1:1/"}, error=True)
                call("make_request", {"url": "file:///etc/hosts"}, error=True)
                call("browser_evaluate", {"expression": "1"}, error=True)
                if profile == "reader":
                    assert tools == {"make_request", "browser_fetch_once"}
                    call("browser_open", {"url": origin}, error=True)
                    rendered = call("browser_fetch_once", {"url": origin})
                    assert "chromium rendered" in json.dumps(rendered), rendered
                else:
                    opened = call("browser_open", {"url": origin})
                    session = opened["structuredContent"]["session_id"]
                    state = call("browser_extract", {"session_id": session})
                    assert "chromium rendered" in json.dumps(state), state
                    capture = call("browser_screenshot", {"session_id": session})
                    assert capture["content"][0]["type"] == "image"
                    assert len(capture["content"][0]["data"]) < 700000
                    call("browser_actions", {"session_id": session, "action": "click"}, error=True)
                    call("browser_actions", {"session_id": session, "action": "scroll_down"})
                    assert session in json.dumps(call("list_sessions", {}))
                    assert session not in json.dumps(call("close_session", {"session_id": session}))
                    call("browser_extract", {"session_id": session}, error=True)
            print(f"MCP handshake and tools verified: {profile}, {len(tools)} tools")
        finally:
            server.stdin.close()
            try:
                server.wait(timeout=10)
            except subprocess.TimeoutExpired:
                server.kill()
                server.wait()
                raise RuntimeError("MCP process did not close when stdin closed")


if __name__ == "__main__":
    tool, *command = sys.argv[1:]
    if tool == "scrapling":
        with ThreadingHTTPServer(("127.0.0.1", 0), Fixture) as httpd:
            thread = threading.Thread(target=httpd.serve_forever)
            thread.start()
            try:
                for profile in ("reader", "browser", "advanced"):
                    smoke(command, profile, f"http://127.0.0.1:{httpd.server_port}")
            finally:
                httpd.shutdown()
                thread.join()
    else:
        smoke(command, "rea", "")

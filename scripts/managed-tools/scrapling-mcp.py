"""Read-only Scrapling adapter. Network policy also applies in external CLIs."""

import asyncio
from contextlib import asynccontextmanager, suppress
import http.client
import ipaddress
import os
from pathlib import Path
import socket
import ssl
import sys
import time
from typing import TypedDict
from urllib.parse import urljoin, urlsplit
from uuid import uuid4

from markdownify import markdownify
from mcp.server import MCPServer
from mcp.server.mcpserver import Image
from mcp.server.mcpserver.exceptions import ToolError
from scrapling import Selector, __version__

MAX_BYTES = 2 * 1024 * 1024
MAX_TEXT = 16000
SESSION_TTL = 180
MAX_SESSIONS = 3


class PageResult(TypedDict, total=False):
    source: str
    title: str
    content: str


class OpenedSession(TypedDict):
    session_id: str
    source: str


class ClosedSession(TypedDict):
    closed: bool


class SessionInfo(TypedDict):
    id: str
    source: str


class SessionList(TypedDict):
    sessions: list[SessionInfo]


class ResourceInfo(TypedDict):
    resource: str
    bytes: int


class NetworkResult(TypedDict):
    source: str
    resources: list[ResourceInfo]

ROOT = Path(__file__).resolve().parent
os.environ["PLAYWRIGHT_BROWSERS_PATH"] = str(ROOT / "browsers")
os.environ["PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD"] = "1"

PROFILE = os.environ.get("PRAIMATE_SCRAPLING_PROFILE", "reader").lower()
if PROFILE not in {"reader", "browser", "advanced"}:
    raise SystemExit("PRAIMATE_SCRAPLING_PROFILE must be reader, browser or advanced")


def split_url(url):
    if len(url) > 4000 or any(ord(char) <= 32 or ord(char) == 127 for char in url) or "\\" in url:
        raise ToolError("Invalid web URL")
    try:
        split = urlsplit(url)
        port = split.port or (443 if split.scheme == "https" else 80)
    except ValueError as exc:
        raise ToolError("Invalid web URL") from exc
    if split.scheme not in {"http", "https"} or not split.hostname or split.username is not None:
        raise ToolError("Use an HTTP(S) URL without embedded credentials")
    host = split.hostname.encode("idna").decode("ascii").lower().rstrip(".")
    return split, host, port


def origin(url):
    split, host, port = split_url(url)
    return split.scheme, host, port


def private_origins():
    origins = set()
    for entry in os.environ.get("PRAIMATE_SCRAPLING_PRIVATE_ORIGINS", "").split(","):
        if not entry.strip():
            continue
        split, host, port = split_url(entry.strip())
        if split.path not in {"", "/"} or split.query or split.fragment:
            raise SystemExit("Private origin entries must contain only scheme, host and optional port")
        origins.add((split.scheme, host, port))
    return frozenset(origins)


PRIVATE_ORIGINS = private_origins()


def connect_to_host(scheme, host, port):
    allow_private = (scheme, host, port) in PRIVATE_ORIGINS
    addresses = socket.getaddrinfo(host, port, type=socket.SOCK_STREAM)
    for family, kind, proto, _, address in addresses:
        ip = ipaddress.ip_address(address[0])
        if isinstance(ip, ipaddress.IPv6Address) and ip.ipv4_mapped:
            ip = ip.ipv4_mapped
        if ip.is_multicast or ip.is_unspecified or ip.is_reserved or ip.is_link_local:
            continue
        if not ip.is_global and not allow_private:
            continue
        sock = socket.socket(family, kind, proto)
        try:
            sock.settimeout(8)
            # Connect to the exact address vetted above, without a second DNS lookup.
            sock.connect(address)
            if scheme == "https":
                sock = ssl.create_default_context().wrap_socket(sock, server_hostname=host)
            return sock
        except OSError:
            sock.close()
    raise ToolError("Destination is unavailable or outside the allowed network scope")


def read_url(url, required_origin=None):
    expires = time.monotonic() + 16
    for _ in range(5):
        if time.monotonic() >= expires:
            raise ToolError("Web request deadline expired")
        split, host, port = split_url(url)
        if required_origin and (split.scheme, host, port) != required_origin:
            raise ToolError("Browser subresources must come from the page origin")
        conn = http.client.HTTPConnection(host, port, timeout=8)
        try:
            conn.sock = connect_to_host(split.scheme, host, port)
            target = split.path or "/"
            if split.query:
                target += "?" + split.query
            conn.request("GET", target, headers={"Accept-Encoding": "identity", "User-Agent": "PrAImate Scrapling Reader"})
            response = conn.getresponse()
            location = response.getheader("Location")
            if response.status in {301, 302, 303, 307, 308} and location:
                redirect = urljoin(url, location)
                if split.scheme == "https" and urlsplit(redirect).scheme != "https":
                    raise ToolError("Refused HTTPS downgrade")
                if required_origin:
                    # Playwright's fetches are fulfilled locally; do not attach
                    # redirected resources to the original browser URL.
                    raise ToolError("Browser resources must use their final URL")
                url = redirect
                continue
            if not 200 <= response.status < 300:
                raise ToolError(f"Web server returned HTTP {response.status}")
            content = bytearray()
            while time.monotonic() < expires:
                chunk = response.read1(min(65536, MAX_BYTES + 1 - len(content)))
                if not chunk:
                    break
                content.extend(chunk)
                if len(content) > MAX_BYTES:
                    raise ToolError("Web response exceeds 2 MiB")
            else:
                raise ToolError("Web request deadline expired")
            headers = {"content-type": response.getheader("Content-Type", "application/octet-stream")}
            return url, bytes(content), headers
        except (OSError, http.client.HTTPException, UnicodeError) as exc:
            raise ToolError("Web request failed") from exc
        finally:
            conn.close()
    raise ToolError("Too many redirects")


def extract(html, selector, format):
    if format not in {"markdown", "text"}:
        raise ToolError("Format must be markdown or text")
    if len(selector) > 256:
        raise ToolError("CSS selector is too long")
    document = Selector(html)
    selected = document.css(selector) if selector else document.css("body")
    value = "\n".join(str(item.get()) for item in selected[:40])
    if not value:
        return ""
    if format == "text":
        return Selector(value).get_all_text(separator=" ", strip=True, ignore_tags=("script", "style"))[:MAX_TEXT]
    return markdownify(value, strip=["img", "script", "style"])[:MAX_TEXT]


async def make_request(url: str, css_selector: str = "", format: str = "markdown") -> PageResult:
    """Read an HTTP(S) page with GET, returning bounded text or Markdown and its source URL."""
    final, body, headers = await asyncio.to_thread(read_url, url)
    content_type = headers["content-type"].split(";", 1)[0].lower()
    if content_type == "text/plain":
        return {"source": final, "content": body.decode("utf-8", "replace")[:MAX_TEXT]}
    if content_type not in {"text/html", "application/xhtml+xml"}:
        raise ToolError(f"Unsupported response type: {content_type[:100]}")
    return {"source": final, "content": extract(body.decode("utf-8", "replace"), css_selector, format)}


class BrowserSession:
    def __init__(self, browser_context, page):
        self.context, self.page = browser_context, page
        self.touched = time.monotonic()
        self.page_origin = None
        self.network = []
        self.remaining = 0

    async def route(self, route):
        url = route.request.url
        if route.request.method != "GET" or self.page_origin is None or self.remaining < 1:
            await route.abort()
            return
        self.remaining -= 1
        try:
            _, body, headers = await asyncio.to_thread(read_url, url, self.page_origin)
        except (ToolError, ValueError):
            await route.abort()
            return
        self.network.append({"resource": route.request.resource_type, "bytes": len(body)})
        # Cookie and authentication headers are neither forwarded nor retained.
        await route.fulfill(status=200, headers=headers, body=body)

    async def navigate(self, url):
        self.page_origin = origin(url)
        self.network.clear()
        self.remaining = 20
        await self.page.goto(url, wait_until="domcontentloaded", timeout=25000)


sessions = {}
session_lock = asyncio.Lock()
browser = None
playwright = None


async def open_browser():
    global playwright, browser
    if browser is None:
        from playwright.async_api import async_playwright
        playwright = await async_playwright().start()
        try:
            browser = await playwright.chromium.launch(
                headless=True,
                args=["--disable-background-networking", "--disable-sync", "--no-pings",
                      "--force-webrtc-ip-handling-policy=disable_non_proxied_udp"],
            )
        except BaseException:
            await playwright.stop()
            playwright = None
            raise
    context = await browser.new_context(accept_downloads=False, service_workers="block", offline=True,
                                        viewport={"width": 900, "height": 650})
    try:
        page = await context.new_page()
        session = BrowserSession(context, page)
        await context.route("**/*", session.route)
        await context.route_web_socket("**/*", lambda ws: ws.close())
    except BaseException:
        await context.close()
        raise
    return session


async def remove_expired():
    for key in list(sessions):
        if time.monotonic() - sessions[key].touched > SESSION_TTL:
            await sessions.pop(key).context.close()


async def snapshot(session, css_selector, format):
    return {"source": session.page.url, "title": (await session.page.title())[:500],
            "content": extract((await session.page.content())[:MAX_BYTES], css_selector, format)}


async def browser_fetch_once(url: str, css_selector: str = "", format: str = "markdown") -> PageResult:
    """Render a page in a temporary Chromium context, then close it."""
    async with session_lock:
        await remove_expired()
        session = await open_browser()
        try:
            await session.navigate(url)
            return await snapshot(session, css_selector, format)
        finally:
            await session.context.close()


def get_session(session_id):
    session = sessions.get(session_id)
    if session is None:
        raise ToolError("Browser session expired or was closed")
    session.touched = time.monotonic()
    return session


async def browser_open(url: str) -> OpenedSession:
    """Open an isolated browser conversation for related read-only navigation."""
    async with session_lock:
        await remove_expired()
        if len(sessions) >= MAX_SESSIONS:
            raise ToolError("Close an existing browser session first")
        session = await open_browser()
        try:
            await session.navigate(url)
        except BaseException:
            await session.context.close()
            raise
        session.touched = time.monotonic()
        key = uuid4().hex
        sessions[key] = session
        return {"session_id": key, "source": session.page.url}


async def browser_fetch(session_id: str, url: str, css_selector: str = "") -> PageResult:
    """Navigate the selected session to a page and return a bounded snapshot."""
    async with session_lock:
        await remove_expired()
        session = get_session(session_id)
        await session.navigate(url)
        return await snapshot(session, css_selector, "markdown")


async def browser_extract(session_id: str, css_selector: str = "", format: str = "markdown") -> PageResult:
    """Extract text or Markdown from a session's current page."""
    async with session_lock:
        await remove_expired()
        return await snapshot(get_session(session_id), css_selector, format)


async def close_session(session_id: str) -> ClosedSession:
    """Close the browser context and discard its local state."""
    async with session_lock:
        session = sessions.pop(session_id, None)
        if session:
            await session.context.close()
        return {"closed": session is not None}


async def list_sessions() -> SessionList:
    """List browser sessions belonging to this MCP connection."""
    async with session_lock:
        await remove_expired()
        return {"sessions": [{"id": key, "source": item.page.url} for key, item in sessions.items()]}


async def browser_actions(session_id: str, action: str) -> PageResult:
    """Scroll the current page up or down and return its text snapshot."""
    if action not in {"scroll_up", "scroll_down"}:
        raise ToolError("Supported browser actions: scroll_up and scroll_down")
    async with session_lock:
        await remove_expired()
        session = get_session(session_id)
        await session.page.mouse.wheel(0, 500 if action == "scroll_down" else -500)
        return await snapshot(session, "", "text")


async def browser_observe(session_id: str) -> PageResult:
    """Return a text snapshot of the current rendered page."""
    return await browser_extract(session_id, format="text")


async def browser_screenshot(session_id: str) -> Image:
    """Capture the current viewport for image-capable clients."""
    async with session_lock:
        await remove_expired()
        page = get_session(session_id).page
        image = await page.screenshot(type="jpeg", quality=60, timeout=8000)
        if len(image) > 512 * 1024:
            raise ToolError("Screenshot is too large; request browser_observe instead")
        return Image(data=image, format="jpeg")


async def browser_network_requests(session_id: str) -> NetworkResult:
    """Summarize resource types and response sizes from this page load."""
    async with session_lock:
        await remove_expired()
        return {"source": get_session(session_id).page.url,
                "resources": list(get_session(session_id).network[-20:])}


async def check():
    async with session_lock:
        session = await open_browser()
        await session.page.set_content("<html><body>PrAImate Chromium check</body></html>")
        assert "PrAImate Chromium check" in (await snapshot(session, "", "text"))["content"]
        await session.context.close()
        await browser.close()
        await playwright.stop()


async def expire_sessions():
    while True:
        await asyncio.sleep(30)
        async with session_lock:
            await remove_expired()


@asynccontextmanager
async def lifespan(_server):
    reaper = asyncio.create_task(expire_sessions())
    try:
        yield {}
    finally:
        reaper.cancel()
        with suppress(asyncio.CancelledError):
            await reaper
        if browser is not None:
            await browser.close()
        if playwright is not None:
            await playwright.stop()


def serve():
    server = MCPServer(name="PrAImate Scrapling", version=__version__, lifespan=lifespan)
    tools = [make_request, browser_fetch_once]
    if PROFILE in {"browser", "advanced"}:
        tools.extend([browser_open, browser_fetch, browser_extract, browser_actions, browser_observe,
                      browser_screenshot, close_session, list_sessions])
    if PROFILE == "advanced":
        tools.append(browser_network_requests)
    # Using the SDK registry for both list and call means unregistered names
    # cannot invoke functions, even when a client bypasses discovery.
    for tool in tools:
        server.add_tool(tool, structured_output=tool is not browser_screenshot)
    server.run()


if __name__ == "__main__":
    if sys.argv[1:] == ["--version"]:
        print(__version__)
    elif sys.argv[1:] == ["--check"]:
        asyncio.run(check())
    elif not sys.argv[1:]:
        serve()
    else:
        raise SystemExit("Unknown Scrapling launcher option")

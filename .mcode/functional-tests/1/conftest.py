"""Shared fixtures for milestone 1 functional tests (task-management-api-nb).

Environment:
  FT_BASE_URL     base URL of the running server (default http://localhost:8080)
  FT_SERVER_LOGS  colon-separated list of the server's stdout/stderr log files
                  (needed by the assignment-notification tests)
  FT_CAPTURE      JSONL file the primary request/response of every test is
                  appended to, so results can be recorded verbatim
"""
import json
import os
import time
import uuid

import pytest
import requests

BASE_URL = os.environ.get("FT_BASE_URL", "http://localhost:8080").rstrip("/")
API = f"{BASE_URL}/api/v1/tasks"
TIMEOUT = 10
RUN_ID = f"ftrun_{uuid.uuid4().hex[:8]}"
CAPTURE_FILE = os.environ.get("FT_CAPTURE", "/tmp/ft_capture_1.jsonl")


def server_logs():
    paths = [p for p in os.environ.get("FT_SERVER_LOGS", "").split(":") if p]
    return paths


def read_server_logs():
    paths = server_logs()
    assert paths, "FT_SERVER_LOGS is not set; cannot inspect the server log for notifications"
    out = []
    for p in paths:
        with open(p, "r", errors="replace") as f:
            out.append(f.read())
    return "\n".join(out)


def count_log_lines(substr):
    return sum(1 for line in read_server_logs().splitlines() if substr in line)


class Recorder:
    """Keeps the primary request/response of a test for result recording."""

    def __init__(self):
        self.primary = None

    def check(self, resp, expected_status, path=None):
        req = resp.request
        body = req.body
        if isinstance(body, bytes):
            body = body.decode("utf-8", "replace")
        u = requests.utils.urlparse(req.url)
        self.primary = {
            "method": req.method,
            "endpoint": path or (u.path + ("?" + u.query if u.query else "")),
            "request_body": body,
            "expected_status": expected_status,
            "actual_status": resp.status_code,
            "actual_output": resp.text,
        }
        assert resp.status_code == expected_status, (
            f"{req.method} {req.url}: expected {expected_status}, got {resp.status_code}: {resp.text}"
        )
        return resp


@pytest.fixture
def rec():
    return Recorder()


@pytest.hookimpl(hookwrapper=True)
def pytest_runtest_makereport(item, call):
    outcome = yield
    report = outcome.get_result()
    if report.when != "call":
        return
    r = item.funcargs.get("rec") if hasattr(item, "funcargs") else None
    entry = {
        "name": item.name,
        "nodeid": item.nodeid,
        "outcome": report.outcome,
        "duration_ms": round(report.duration * 1000, 1),
        "error": (str(call.excinfo.value)[:1500] if call.excinfo else None),
        "primary": r.primary if r else None,
    }
    with open(CAPTURE_FILE, "a") as f:
        f.write(json.dumps(entry) + "\n")


@pytest.fixture(scope="session", autouse=True)
def health_check():
    resp = requests.get(f"{BASE_URL}/health", timeout=5)
    assert resp.status_code == 200, resp.text
    assert resp.json().get("status") == "healthy"


@pytest.fixture
def tasks_factory():
    """Create tasks through the API; delete every created task on teardown."""
    created = []

    def create(title=None, **fields):
        payload = {"title": title or f"{RUN_ID} task {len(created)}"}
        payload.update(fields)
        resp = requests.post(API, json=payload, timeout=TIMEOUT)
        assert resp.status_code == 201, f"seed create failed: {resp.status_code} {resp.text}"
        task = resp.json()
        created.append(task["id"])
        return task

    def set_status(task_id, status):
        resp = requests.patch(f"{API}/{task_id}/status", json={"status": status}, timeout=TIMEOUT)
        assert resp.status_code == 200, f"seed status failed: {resp.status_code} {resp.text}"
        return resp.json()

    create.set_status = set_status
    create.created = created
    yield create
    for tid in created:
        requests.delete(f"{API}/{tid}", timeout=TIMEOUT)


def fetch_all_overdue(page_size=100):
    """Walk every page of /overdue; return (pages, all_tasks)."""
    pages, all_tasks, token = [], [], None
    for _ in range(1000):
        params = {"page_size": page_size}
        if token:
            params["page_token"] = token
        resp = requests.get(f"{API}/overdue", params=params, timeout=TIMEOUT)
        assert resp.status_code == 200, resp.text
        body = resp.json()
        pages.append(body)
        all_tasks.extend(body.get("tasks") or [])
        token = body.get("next_page_token")
        if not token:
            break
    return pages, all_tasks


PAST = "2001-03-0{d}T10:00:00Z"
FUTURE = "2099-06-0{d}T10:00:00Z"


def past(d=1):
    return PAST.format(d=d)


def future(d=1):
    return FUTURE.format(d=d)


def wait_for_log(substr, expected_count, timeout=3.0):
    deadline = time.time() + timeout
    n = count_log_lines(substr)
    while n < expected_count and time.time() < deadline:
        time.sleep(0.1)
        n = count_log_lines(substr)
    return n

import os, subprocess, time, uuid, json, pathlib
import pytest, requests

BASE = os.environ.get("BASE_URL", "http://localhost:8080")
API = BASE + "/api/v1/tasks"
T = 10
BIN = pathlib.Path(os.environ.get("WORKSPACE_DIR", "/l2l/workspace")) / "task-management-api-nb/src/bin/rest-server.exe"


@pytest.fixture(autouse=True, scope="module")
def healthy():
    assert requests.get(BASE + "/health", timeout=T).status_code == 200


def mk(title, **kw):
    r = requests.post(API, json={"title": title, **kw}, timeout=T)
    assert r.status_code == 201, r.text
    return r.json()


class TestHealth:
    def test_health(self):
        r = requests.get(BASE + "/health", timeout=T)
        assert r.status_code == 200 and r.json()["status"] == "healthy"


class TestTaskFlow:
    def test_crud_flow(self):
        t = mk("ftrun crud", description="d", priority="high", tags=["ftrun"], assigned_to="alice")
        tid = t["id"]
        assert t["status"] == "pending" and t["priority"] == "high"
        r = requests.get(f"{API}/{tid}", timeout=T)
        assert r.status_code == 200 and r.json()["title"] == "ftrun crud"
        r = requests.put(f"{API}/{tid}", json={"title": "ftrun crud2", "priority": "low"}, timeout=T)
        assert r.status_code == 200 and r.json()["title"] == "ftrun crud2" and r.json()["priority"] == "low"
        r = requests.patch(f"{API}/{tid}/status", json={"status": "completed"}, timeout=T)
        assert r.status_code == 200 and r.json()["status"] == "completed" and r.json().get("completed_at")
        r = requests.delete(f"{API}/{tid}", timeout=T)
        assert r.status_code == 204
        assert requests.get(f"{API}/{tid}", timeout=T).status_code == 404

    def test_stats(self):
        mk("ftrun stats")
        r = requests.get(API + "/stats", timeout=T)
        assert r.status_code == 200 and r.json()["total"] >= 1 and "by_status" in r.json()

    def test_search(self):
        tag = "zq" + uuid.uuid4().hex[:8]
        mk("ftrun " + tag)
        r = requests.get(API + "/search", params={"q": tag}, timeout=T)
        assert r.status_code == 200 and r.json()["total_count"] == 1

    def test_filters(self):
        tag = "tg" + uuid.uuid4().hex[:8]
        t = mk("ftrun filt", tags=[tag], assigned_to="bob" + tag)
        r = requests.get(API, params={"tags": tag}, timeout=T)
        assert r.status_code == 200 and [x["id"] for x in r.json()["tasks"]] == [t["id"]]
        r = requests.get(API, params={"assigned_to": "bob" + tag, "status": "pending"}, timeout=T)
        assert [x["id"] for x in r.json()["tasks"]] == [t["id"]]


class TestNegative:
    def test_missing_title(self):
        assert requests.post(API, json={}, timeout=T).status_code == 400

    def test_not_found(self):
        assert requests.get(API + "/nope-" + uuid.uuid4().hex, timeout=T).status_code == 404
        assert requests.delete(API + "/nope", timeout=T).status_code == 404

    def test_invalid_status(self):
        t = mk("ftrun badstatus")
        assert requests.patch(f"{API}/{t['id']}/status", json={"status": "bogus"}, timeout=T).status_code == 400

    def test_page_size_bounds(self):
        assert requests.get(API, params={"page_size": 101}, timeout=T).status_code == 400

    def test_search_requires_q(self):
        assert requests.get(API + "/search", timeout=T).status_code == 400


class TestComments:
    def test_comment_flow(self):
        t = mk("ftrun comments")
        url = f"{API}/{t['id']}/comments"
        r = requests.post(url, json={"author": "a", "body": "hello"}, timeout=T)
        assert r.status_code == 201
        cid = r.json()["id"]
        r = requests.get(url, timeout=T)
        assert r.status_code == 200 and r.json()["total"] == 1
        assert requests.delete(f"{url}/{cid}", timeout=T).status_code == 204
        assert requests.get(url, timeout=T).json()["total"] == 0

    def test_comment_on_missing_task(self):
        r = requests.post(API + "/nope/comments", json={"author": "a", "body": "b"}, timeout=T)
        assert r.status_code == 404

    def test_comment_invalid(self):
        t = mk("ftrun comments2")
        assert requests.post(f"{API}/{t['id']}/comments", json={"author": "a"}, timeout=T).status_code == 400


class TestPagination:
    @pytest.mark.parametrize("order", ["", "created_at_asc", "created_at_desc", "priority_desc", "due_date_asc"])
    def test_no_repeats(self, order):
        tag = "pg" + uuid.uuid4().hex[:8]
        ids = {mk(f"ftrun page {i}", tags=[tag], priority=["low", "high"][i % 2])["id"] for i in range(7)}
        seen, token, pages = [], "", 0
        while True:
            p = {"page_size": 3, "tags": tag}
            if token:
                p["page_token"] = token
            if order:
                p["sort_order"] = order
            r = requests.get(API, params=p, timeout=T)
            assert r.status_code == 200, r.text
            j = r.json()
            seen += [t["id"] for t in j["tasks"]]
            token = j.get("next_page_token", "")
            pages += 1
            if not token or pages > 10:
                break
        assert len(seen) == len(set(seen)), "repeated tasks across pages"
        assert set(seen) == ids and pages == 3

    def test_deterministic_order(self):
        q = {"page_size": 100, "sort_order": "priority_asc"}
        a = [t["id"] for t in requests.get(API, params=q, timeout=T).json()["tasks"]]
        b = [t["id"] for t in requests.get(API, params=q, timeout=T).json()["tasks"]]
        assert a == b


class TestRequestID:
    def test_echo(self):
        r = requests.get(BASE + "/health", headers={"X-Request-ID": "ftrun-abc-123"}, timeout=T)
        assert r.headers["X-Request-ID"] == "ftrun-abc-123"

    def test_generated(self):
        r = requests.get(BASE + "/health", timeout=T)
        uuid.UUID(r.headers["X-Request-ID"])
        r2 = requests.get(BASE + "/health", timeout=T)
        assert r.headers["X-Request-ID"] != r2.headers["X-Request-ID"]

    def test_on_error_response(self):
        r = requests.get(API + "/nope", headers={"X-Request-ID": "ftrun-err"}, timeout=T)
        assert r.status_code == 404 and r.headers["X-Request-ID"] == "ftrun-err"


def _run_server(port, fmt):
    env = dict(os.environ, PORT=str(port), GIN_MODE="release", LOG_LEVEL="info", LOG_FORMAT=fmt)
    out = open(f"ft_server_{fmt}_{port}.log", "w+")
    p = subprocess.Popen([str(BIN)], env=env, stdout=out, stderr=subprocess.STDOUT)
    for _ in range(50):
        try:
            if requests.get(f"http://localhost:{port}/health", timeout=1).status_code == 200:
                return p, out
        except Exception:
            time.sleep(0.2)
    p.kill()
    raise RuntimeError("server did not start")


def _logs(p, out):
    time.sleep(0.5)
    p.kill()
    p.wait()
    out.seek(0)
    return out.read()


class TestLogging:
    def test_json_logs(self):
        p, out = _run_server(18081, "json")
        try:
            rid = "ftrun-json-" + uuid.uuid4().hex[:6]
            requests.get("http://localhost:18081/api/v1/tasks/nope", headers={"X-Request-ID": rid}, timeout=T)
        finally:
            text = _logs(p, out)
        recs = [json.loads(l) for l in text.splitlines() if l.startswith("{")]
        m = [r for r in recs if r.get("request_id") == rid]
        assert m, text
        r = m[-1]
        assert r["status"] == 404 and r["method"] == "GET" and "/api/v1/tasks/nope" in r["path"] and "latency" in r

    def test_text_logs(self):
        p, out = _run_server(18082, "text")
        try:
            rid = "ftrun-text-" + uuid.uuid4().hex[:6]
            requests.get("http://localhost:18082/health", headers={"X-Request-ID": rid}, timeout=T)
        finally:
            text = _logs(p, out)
        lines = [l for l in text.splitlines() if rid in l]
        assert lines, text
        assert "status=200" in lines[-1] and "request_id=" + rid in lines[-1] and "path=/health" in lines[-1]
        assert not lines[-1].startswith("{")

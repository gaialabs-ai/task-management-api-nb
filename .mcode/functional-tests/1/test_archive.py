import json, os, uuid, requests, pytest

BASE = os.environ.get("BASE_URL", "http://localhost:8080")
API = BASE + "/api/v1/tasks"
LOG = os.environ.get("FT_LOG", "/tmp/ft_log.jsonl")


def rec(name, method, ep, body, r, expected):
    with open(LOG, "a") as f:
        f.write(json.dumps({"name": name, "method": method, "endpoint": ep, "body": body,
                            "expected": expected, "actual": r.status_code, "out": r.text}) + "\n")


@pytest.fixture(scope="module")
def tag():
    return "ftrun" + uuid.uuid4().hex[:10]


def mk(tag, status=None, title=None):
    r = requests.post(API, json={"title": title or tag + " task"}, timeout=10)
    assert r.status_code == 201, r.text
    t = r.json()
    if status:
        r2 = requests.patch(f"{API}/{t['id']}/status", json={"status": status}, timeout=10)
        assert r2.status_code == 200, r2.text
        t = r2.json()
    return t


@pytest.fixture(autouse=True)
def health():
    assert requests.get(BASE + "/health", timeout=5).status_code == 200


@pytest.mark.parametrize("status", ["completed", "cancelled"])
def test_archive_terminal(tag, status):
    t = mk(tag, status)
    ep = f"/api/v1/tasks/{t['id']}/archive"
    r = requests.post(BASE + ep, timeout=10)
    rec("test_archive_terminal_" + status, "POST", ep, None, r, 200)
    assert r.status_code == 200
    b = r.json()
    assert b["archived"] is True and b["archived_at"].endswith("Z")
    assert b["status"] == status


def test_archive_idempotent(tag):
    t = mk(tag, "completed")
    ep = f"/api/v1/tasks/{t['id']}/archive"
    r1 = requests.post(BASE + ep, timeout=10)
    r2 = requests.post(BASE + ep, timeout=10)
    rec("test_archive_idempotent", "POST", ep, None, r2, 200)
    assert r1.status_code == 200 and r2.status_code == 200
    assert r2.json()["archived"] is True
    assert r1.json()["archived_at"] == r2.json()["archived_at"]


@pytest.mark.parametrize("status", [None, "in_progress", "on_hold"])
def test_archive_non_terminal_conflict(tag, status):
    t = mk(tag, status)
    ep = f"/api/v1/tasks/{t['id']}/archive"
    r = requests.post(BASE + ep, timeout=10)
    rec("test_archive_conflict_" + str(status or "pending"), "POST", ep, None, r, 409)
    assert r.status_code == 409
    assert r.json()["error"]["code"] == "CONFLICT"
    assert requests.get(f"{API}/{t['id']}", timeout=10).json()["archived"] is False


def test_archive_unknown_404():
    ep = "/api/v1/tasks/does-not-exist/archive"
    r = requests.post(BASE + ep, timeout=10)
    rec("test_archive_unknown_404", "POST", ep, None, r, 404)
    assert r.status_code == 404 and r.json()["error"]["code"] == "NOT_FOUND"


def test_list_hides_archived_by_default(tag):
    t = mk(tag, "completed", tag + " listhide")
    keep = mk(tag, None, tag + " listkeep")
    requests.post(f"{API}/{t['id']}/archive", timeout=10)
    r = requests.get(API, params={"page_size": 100}, timeout=10)
    rec("test_list_hides_archived_by_default", "GET", "/api/v1/tasks", None, r, 200)
    ids = [x["id"] for x in r.json()["tasks"]]
    assert t["id"] not in ids and keep["id"] in ids
    r2 = requests.get(API, params={"page_size": 100, "include_archived": "true"}, timeout=10)
    rec("test_list_include_archived_true", "GET", "/api/v1/tasks?include_archived=true", None, r2, 200)
    ids2 = [x["id"] for x in r2.json()["tasks"]]
    assert t["id"] in ids2
    assert r2.json()["total_count"] == r.json()["total_count"] + sum(
        1 for x in r2.json()["tasks"] if x["archived"])
    r3 = requests.get(API, params={"page_size": 100, "include_archived": "false"}, timeout=10)
    assert t["id"] not in [x["id"] for x in r3.json()["tasks"]]


def test_list_pagination_after_filter(tag):
    ids = []
    for i in range(3):
        ids.append(mk(tag, "completed", f"{tag} page{i}")["id"])
    for i in ids[:2]:
        requests.post(f"{API}/{i}/archive", timeout=10)
    base = requests.get(API, params={"page_size": 100, "sort_order": "created_at_asc"}, timeout=10).json()
    total = base["total_count"]
    r = requests.get(API, params={"page_size": 1, "sort_order": "created_at_asc"}, timeout=10)
    rec("test_list_pagination_after_filter", "GET", "/api/v1/tasks?page_size=1", None, r, 200)
    b = r.json()
    assert b["total_count"] == total == len(base["tasks"])
    assert len(b["tasks"]) == 1
    seen = [x["id"] for x in b["tasks"]]
    tok = b.get("next_page_token")
    while tok:
        pg = requests.get(API, params={"page_size": 1, "sort_order": "created_at_asc", "page_token": tok}, timeout=10).json()
        seen += [x["id"] for x in pg["tasks"]]
        tok = pg.get("next_page_token")
    assert sorted(seen) == sorted(x["id"] for x in base["tasks"])
    assert not set(ids[:2]) & set(seen)


def test_search_include_archived(tag):
    word = tag + "srch"
    t = mk(tag, "cancelled", word)
    requests.post(f"{API}/{t['id']}/archive", timeout=10)
    r = requests.get(API + "/search", params={"q": word}, timeout=10)
    rec("test_search_hides_archived", "GET", "/api/v1/tasks/search?q=" + word, None, r, 200)
    assert r.json()["total_count"] == 0 and r.json()["tasks"] == []
    r2 = requests.get(API + "/search", params={"q": word, "include_archived": "true"}, timeout=10)
    rec("test_search_include_archived", "GET", "/api/v1/tasks/search?include_archived=true", None, r2, 200)
    assert r2.json()["total_count"] == 1 and r2.json()["tasks"][0]["id"] == t["id"]


def test_get_archived_and_stats(tag):
    before = requests.get(API + "/stats", timeout=10).json()
    t = mk(tag, "completed")
    requests.post(f"{API}/{t['id']}/archive", timeout=10)
    r = requests.get(f"{API}/{t['id']}", timeout=10)
    rec("test_get_archived_task", "GET", f"/api/v1/tasks/{t['id']}", None, r, 200)
    assert r.status_code == 200 and r.json()["archived"] is True and r.json()["archived_at"]
    s = requests.get(API + "/stats", timeout=10)
    rec("test_stats_counts_archived", "GET", "/api/v1/tasks/stats", None, s, 200)
    assert s.json()["total"] == before["total"] + 1
    assert s.json()["by_status"]["completed"] == before["by_status"]["completed"] + 1


def test_update_unknown_404():
    r = requests.put(API + "/nope", json={"title": "x"}, timeout=10)
    rec("test_update_unknown_404", "PUT", "/api/v1/tasks/nope", {"title": "x"}, r, 404)
    assert r.status_code == 404 and r.json()["error"]["code"] == "NOT_FOUND"


def test_update_invalid_priority_400(tag):
    t = mk(tag)
    r = requests.put(f"{API}/{t['id']}", json={"priority": "bogus"}, timeout=10)
    rec("test_update_invalid_priority_400", "PUT", f"/api/v1/tasks/{t['id']}", {"priority": "bogus"}, r, 400)
    assert r.status_code == 400 and r.json()["error"]["code"] == "VALIDATION_ERROR"


def test_update_happy(tag):
    t = mk(tag)
    r = requests.put(f"{API}/{t['id']}", json={"title": "new " + tag, "priority": "high"}, timeout=10)
    rec("test_update_happy", "PUT", f"/api/v1/tasks/{t['id']}", {"title": "new", "priority": "high"}, r, 200)
    assert r.status_code == 200 and r.json()["priority"] == "high"


def test_status_unknown_404():
    r = requests.patch(API + "/nope/status", json={"status": "completed"}, timeout=10)
    rec("test_status_unknown_404", "PATCH", "/api/v1/tasks/nope/status", {"status": "completed"}, r, 404)
    assert r.status_code == 404 and r.json()["error"]["code"] == "NOT_FOUND"


def test_status_invalid_400(tag):
    t = mk(tag)
    r = requests.patch(f"{API}/{t['id']}/status", json={"status": "bogus"}, timeout=10)
    rec("test_status_invalid_400", "PATCH", f"/api/v1/tasks/{t['id']}/status", {"status": "bogus"}, r, 400)
    assert r.status_code == 400 and r.json()["error"]["code"] == "VALIDATION_ERROR"


def test_comments_unknown_task_404():
    r = requests.get(API + "/nope/comments", timeout=10)
    rec("test_comments_list_unknown_404", "GET", "/api/v1/tasks/nope/comments", None, r, 404)
    assert r.status_code == 404 and r.json()["error"]["code"] == "NOT_FOUND"
    r = requests.post(API + "/nope/comments", json={"body": "hi", "author": "a"}, timeout=10)
    assert r.status_code == 404 and r.json()["error"]["code"] == "NOT_FOUND"


def test_comment_unknown_comment_404(tag):
    t = mk(tag)
    r = requests.delete(f"{API}/{t['id']}/comments/nope", timeout=10)
    rec("test_comment_delete_unknown_404", "DELETE", f"/api/v1/tasks/{t['id']}/comments/nope", None, r, 404)
    assert r.status_code == 404 and r.json()["error"]["code"] == "NOT_FOUND"

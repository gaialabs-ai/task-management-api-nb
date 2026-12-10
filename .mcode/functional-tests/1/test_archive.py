import os, uuid, pytest, requests

BASE = "http://localhost:%s/api/v1" % os.environ.get("PORT", "8080")
T = 10


def mk(tag, status=None):
    r = requests.post(BASE + "/tasks", json={"title": "ftrun_%s_%s" % (tag, uuid.uuid4().hex[:8]), "priority": "medium"}, timeout=T)
    assert r.status_code == 201, r.text
    t = r.json()
    if status:
        s = requests.patch(BASE + "/tasks/%s/status" % t["id"], json={"status": status}, timeout=T)
        assert s.status_code == 200, s.text
        t = s.json()
    return t


@pytest.fixture(autouse=True)
def health():
    assert requests.get(BASE.replace("/api/v1", "/health"), timeout=T).status_code == 200


def archive(i):
    return requests.post(BASE + "/tasks/%s/archive" % i, timeout=T)


@pytest.mark.parametrize("st", ["completed", "cancelled"])
def test_archive_ok(st):
    t = mk("ok", st)
    r = archive(t["id"])
    assert r.status_code == 200, r.text
    b = r.json()
    assert b["archived"] is True and b["archived_at"] and b["status"] == st


def test_archive_idempotent():
    t = mk("idem", "completed")
    a = archive(t["id"]); b = archive(t["id"])
    assert a.status_code == 200 and b.status_code == 200
    assert b.json()["archived"] is True
    assert a.json()["archived_at"] == b.json()["archived_at"]


def test_archive_not_found():
    r = archive("does-not-exist-" + uuid.uuid4().hex)
    assert r.status_code == 404
    assert r.json()["error"]["code"] == "NOT_FOUND"


@pytest.mark.parametrize("st", ["pending", "in_progress", "on_hold"])
def test_archive_conflict(st):
    t = mk("conf", None if st == "pending" else st)
    r = archive(t["id"])
    assert r.status_code == 409, r.text
    assert r.json()["error"]["code"] == "CONFLICT"
    assert requests.get(BASE + "/tasks/%s" % t["id"], timeout=T).json()["archived"] is False


def ids(resp):
    assert resp.status_code == 200, resp.text
    return [x["id"] for x in resp.json()["tasks"]]


def test_list_hides_archived_by_default_and_flag():
    t = mk("list", "completed"); archive(t["id"])
    p = {"page_size": 100}
    assert t["id"] not in ids(requests.get(BASE + "/tasks", params=p, timeout=T))
    assert t["id"] not in ids(requests.get(BASE + "/tasks", params=dict(p, include_archived="false"), timeout=T))
    assert t["id"] in ids(requests.get(BASE + "/tasks", params=dict(p, include_archived="true"), timeout=T))


def test_search_hides_archived_by_default_and_flag():
    t = mk("srch", "completed"); archive(t["id"])
    q = t["title"]
    assert t["id"] not in ids(requests.get(BASE + "/tasks/search", params={"q": q}, timeout=T))
    assert t["id"] in ids(requests.get(BASE + "/tasks/search", params={"q": q, "include_archived": "true"}, timeout=T))


@pytest.mark.parametrize("path", ["/tasks", "/tasks/search"])
def test_invalid_flag_400(path):
    r = requests.get(BASE + path, params={"q": "x", "include_archived": "notabool"}, timeout=T)
    assert r.status_code == 400, r.text


def test_get_by_id_unchanged_and_stats():
    t = mk("get", "completed"); archive(t["id"])
    r = requests.get(BASE + "/tasks/%s" % t["id"], timeout=T)
    assert r.status_code == 200 and r.json()["archived"] is True
    s = requests.get(BASE + "/tasks/stats", timeout=T)
    assert s.status_code == 200 and "total" in s.json()

import uuid, requests, pytest

BASE = "http://localhost:8080"
API = BASE + "/api/v1"
UNKNOWN = str(uuid.uuid4())


def assert_validation(r, field=None):
    assert r.status_code == 400, r.text
    e = r.json()["error"]
    assert e["code"] == "VALIDATION_ERROR"
    assert e["message"]
    assert isinstance(e["details"], list) and e["details"]
    for d in e["details"]:
        assert "field" in d and "message" in d
    if field:
        assert field in [d["field"] for d in e["details"]], r.text


@pytest.fixture
def task():
    r = requests.post(API + "/tasks", json={"title": "ftrun task"}, timeout=10)
    assert r.status_code == 201
    t = r.json()
    yield t
    requests.delete(f"{API}/tasks/{t['id']}", timeout=10)


def test_health():
    assert requests.get(BASE + "/health", timeout=10).status_code == 200


def test_create_get_update_status_delete():
    r = requests.post(API + "/tasks", json={"title": "ftrun a", "priority": "high", "tags": ["a"]}, timeout=10)
    assert r.status_code == 201
    t = r.json()
    assert r.headers["Location"].endswith(t["id"])
    assert requests.get(f"{API}/tasks/{t['id']}", timeout=10).status_code == 200
    r = requests.put(f"{API}/tasks/{t['id']}", json={"title": "ftrun b"}, timeout=10)
    assert r.status_code == 200 and r.json()["title"] == "ftrun b"
    r = requests.patch(f"{API}/tasks/{t['id']}/status", json={"status": "in_progress"}, timeout=10)
    assert r.status_code == 200 and r.json()["status"] == "in_progress"
    assert requests.delete(f"{API}/tasks/{t['id']}", timeout=10).status_code == 204
    assert requests.get(f"{API}/tasks/{t['id']}", timeout=10).status_code == 404


def test_list_search_stats(task):
    r = requests.get(API + "/tasks", params={"page_size": 10, "sort_order": "created_at_desc"}, timeout=10)
    assert r.status_code == 200 and "tasks" in r.json()
    assert requests.get(API + "/tasks/search", params={"q": "ftrun"}, timeout=10).status_code == 200
    assert requests.get(API + "/tasks/stats", timeout=10).status_code == 200


def test_comments_happy(task):
    r = requests.post(f"{API}/tasks/{task['id']}/comments", json={"author": "bob", "body": "hi"}, timeout=10)
    assert r.status_code == 201
    cid = r.json()["id"]
    r = requests.get(f"{API}/tasks/{task['id']}/comments", timeout=10)
    assert r.status_code == 200 and r.json()["total"] >= 1
    assert requests.delete(f"{API}/tasks/{task['id']}/comments/{cid}", timeout=10).status_code == 204


@pytest.mark.parametrize("body,field", [
    ({"title": ""}, "title"),
    ({"title": "   "}, "title"),
    ({"title": "x" * 201}, "title"),
    ({"title": "ok", "priority": "urgent"}, "priority"),
    ({"title": "ok", "tags": ["t" * 500]}, None),
])
def test_create_invalid(body, field):
    assert_validation(requests.post(API + "/tasks", json=body, timeout=10), field)


def test_create_malformed_json():
    r = requests.post(API + "/tasks", data="{bad", headers={"Content-Type": "application/json"}, timeout=10)
    assert_validation(r)


@pytest.mark.parametrize("params,field", [
    ({"page_size": 0}, "page_size"),
    ({"page_size": 101}, "page_size"),
    ({"sort_order": "bad"}, "sort_order"),
    ({"status": "bogus"}, "status"),
])
def test_list_invalid(params, field):
    assert_validation(requests.get(API + "/tasks", params=params, timeout=10), field)


def test_search_missing_q():
    assert_validation(requests.get(API + "/tasks/search", timeout=10), "q")


def test_patch_status_invalid(task):
    for body in ({}, {"status": ""}, {"status": "done"}):
        assert_validation(requests.patch(f"{API}/tasks/{task['id']}/status", json=body, timeout=10), "status")


def test_put_invalid(task):
    assert_validation(requests.put(f"{API}/tasks/{task['id']}", json={"title": "x" * 201}, timeout=10), "title")


@pytest.mark.parametrize("method,path,body", [
    ("GET", "/tasks/xyz", None),
    ("PUT", "/tasks/xyz", {"title": "a"}),
    ("DELETE", "/tasks/xyz", None),
    ("PATCH", "/tasks/xyz/status", {"status": "pending"}),
    ("GET", "/tasks/xyz/comments", None),
    ("POST", "/tasks/xyz/comments", {"author": "a", "body": "b"}),
    ("DELETE", "/tasks/xyz/comments/abc", None),
])
def test_non_uuid_ids(method, path, body):
    assert_validation(requests.request(method, API + path, json=body, timeout=10))


def test_unknown_uuid_404():
    r = requests.get(f"{API}/tasks/{UNKNOWN}", timeout=10)
    assert r.status_code == 404 and r.json()["error"]["code"] == "NOT_FOUND"
    assert requests.delete(f"{API}/tasks/{UNKNOWN}", timeout=10).status_code == 404


def test_comment_invalid(task):
    u = f"{API}/tasks/{task['id']}/comments"
    assert_validation(requests.post(u, json={"author": "  ", "body": "x"}, timeout=10), "author")
    assert_validation(requests.post(u, json={"author": "a", "body": ""}, timeout=10), "body")
    assert_validation(requests.post(u, json={"author": "a", "body": "  "}, timeout=10), "body")


def test_comment_delete_bad_comment_id(task):
    assert_validation(requests.delete(f"{API}/tasks/{task['id']}/comments/nope", timeout=10))

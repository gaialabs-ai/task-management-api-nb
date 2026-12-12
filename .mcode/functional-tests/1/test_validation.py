import os
import uuid
import pytest
import requests

BASE = os.environ.get("BASE_URL", "http://localhost:8080").rstrip("/")
API = BASE + "/api/v1"
T = 10
NOID = str(uuid.uuid4())


def assert_validation(r, field=None):
    assert r.status_code == 400, r.text
    e = r.json()["error"]
    assert e["code"] == "VALIDATION_ERROR"
    assert e["message"]
    assert isinstance(e["details"], list) and e["details"]
    for d in e["details"]:
        assert "field" in d and "message" in d
    if field:
        assert any(field in d["field"] for d in e["details"]), e


@pytest.fixture(scope="module")
def task():
    r = requests.post(API + "/tasks", json={"title": "ftrun task", "priority": "high", "tags": ["a"]}, timeout=T)
    assert r.status_code == 201, r.text
    t = r.json()
    yield t
    requests.delete(f"{API}/tasks/{t['id']}", timeout=T)


class TestHappy:
    def test_create_201_location(self):
        r = requests.post(API + "/tasks", json={"title": "ftrun create"}, timeout=T)
        assert r.status_code == 201
        assert r.headers.get("Location")
        requests.delete(f"{API}/tasks/{r.json()['id']}", timeout=T)

    def test_list(self):
        r = requests.get(API + "/tasks", params={"page_size": 5}, timeout=T)
        assert r.status_code == 200 and "tasks" in r.json()

    def test_search(self, task):
        r = requests.get(API + "/tasks/search", params={"q": "ftrun"}, timeout=T)
        assert r.status_code == 200

    def test_stats(self):
        assert requests.get(API + "/tasks/stats", timeout=T).status_code == 200

    def test_get(self, task):
        r = requests.get(f"{API}/tasks/{task['id']}", timeout=T)
        assert r.status_code == 200 and r.json()["id"] == task["id"]

    def test_update(self, task):
        r = requests.put(f"{API}/tasks/{task['id']}", json={"title": "ftrun updated"}, timeout=T)
        assert r.status_code == 200 and r.json()["title"] == "ftrun updated"

    def test_status(self, task):
        r = requests.patch(f"{API}/tasks/{task['id']}/status", json={"status": "in_progress"}, timeout=T)
        assert r.status_code == 200

    def test_comments_flow(self, task):
        r = requests.post(f"{API}/tasks/{task['id']}/comments", json={"author": "bob", "body": "hi"}, timeout=T)
        assert r.status_code == 201, r.text
        cid = r.json()["id"]
        assert requests.get(f"{API}/tasks/{task['id']}/comments", timeout=T).status_code == 200
        assert requests.delete(f"{API}/tasks/{task['id']}/comments/{cid}", timeout=T).status_code == 204

    def test_delete_204(self):
        r = requests.post(API + "/tasks", json={"title": "ftrun del"}, timeout=T)
        assert requests.delete(f"{API}/tasks/{r.json()['id']}", timeout=T).status_code == 204


class TestCreateValidation:
    @pytest.mark.parametrize("body,field", [
        ({"title": ""}, "title"),
        ({"title": "x" * 201}, "title"),
        ({"title": "   "}, "title"),
        ({}, "title"),
        ({"title": "ok", "priority": "bogus"}, "priority"),
        ({"title": "ok", "tags": ["x" * 51]}, "tags"),
        ({"title": "ok", "tags": ["t%d" % i for i in range(21)]}, "tags"),
    ])
    def test_invalid(self, body, field):
        assert_validation(requests.post(API + "/tasks", json=body, timeout=T), field)

    def test_malformed_json(self):
        r = requests.post(API + "/tasks", data="{bad", headers={"Content-Type": "application/json"}, timeout=T)
        assert_validation(r)

    def test_title_200_ok(self):
        r = requests.post(API + "/tasks", json={"title": "x" * 200}, timeout=T)
        assert r.status_code == 201
        requests.delete(f"{API}/tasks/{r.json()['id']}", timeout=T)


class TestUpdateValidation:
    def test_put_bad_title(self, task):
        assert_validation(requests.put(f"{API}/tasks/{task['id']}", json={"title": "x" * 201}, timeout=T), "title")

    def test_put_bad_status(self, task):
        assert_validation(requests.put(f"{API}/tasks/{task['id']}", json={"status": "nope"}, timeout=T), "status")

    def test_patch_bad_status(self, task):
        assert_validation(requests.patch(f"{API}/tasks/{task['id']}/status", json={"status": "nope"}, timeout=T), "status")

    def test_patch_missing_status(self, task):
        assert_validation(requests.patch(f"{API}/tasks/{task['id']}/status", json={}, timeout=T), "status")


class TestQueryValidation:
    @pytest.mark.parametrize("ps", [0, 101, -1])
    def test_list_page_size(self, ps):
        assert_validation(requests.get(API + "/tasks", params={"page_size": ps}, timeout=T), "page_size")

    def test_list_bad_status(self):
        assert_validation(requests.get(API + "/tasks", params={"status": "zzz"}, timeout=T), "status")

    def test_list_negative_page_token_no_panic(self):
        r = requests.get(API + "/tasks", params={"page_token": "-5"}, timeout=T)
        assert r.status_code in (200, 400), r.text
        if r.status_code == 400:
            assert_validation(r)
        assert requests.get(BASE + "/health", timeout=T).status_code == 200

    def test_search_missing_q(self):
        assert_validation(requests.get(API + "/tasks/search", timeout=T), "q")

    @pytest.mark.parametrize("ps", [0, 101])
    def test_search_page_size(self, ps):
        assert_validation(requests.get(API + "/tasks/search", params={"q": "a", "page_size": ps}, timeout=T), "page_size")


class TestIdValidation:
    @pytest.mark.parametrize("method,path,body", [
        ("GET", "/tasks/not-a-uuid", None),
        ("PUT", "/tasks/not-a-uuid", {"title": "x"}),
        ("PATCH", "/tasks/not-a-uuid/status", {"status": "pending"}),
        ("DELETE", "/tasks/not-a-uuid", None),
        ("GET", "/tasks/not-a-uuid/comments", None),
        ("POST", "/tasks/not-a-uuid/comments", {"author": "a", "body": "b"}),
        ("DELETE", "/tasks/not-a-uuid/comments/xyz", None),
    ])
    def test_bad_id(self, method, path, body):
        r = requests.request(method, API + path, json=body, timeout=T)
        assert_validation(r)

    def test_bad_comment_id(self, task):
        assert_validation(requests.delete(f"{API}/tasks/{task['id']}/comments/xyz", timeout=T))

    @pytest.mark.parametrize("method,path,body", [
        ("GET", f"/tasks/{NOID}", None),
        ("PUT", f"/tasks/{NOID}", {"title": "x"}),
        ("PATCH", f"/tasks/{NOID}/status", {"status": "pending"}),
        ("DELETE", f"/tasks/{NOID}", None),
        ("GET", f"/tasks/{NOID}/comments", None),
        ("POST", f"/tasks/{NOID}/comments", {"author": "a", "body": "b"}),
    ])
    def test_unknown_uuid_404(self, method, path, body):
        r = requests.request(method, API + path, json=body, timeout=T)
        assert r.status_code == 404, r.text
        assert r.json()["error"]["code"] == "NOT_FOUND"

    def test_unknown_comment_404(self, task):
        r = requests.delete(f"{API}/tasks/{task['id']}/comments/{NOID}", timeout=T)
        assert r.status_code == 404


class TestCommentValidation:
    @pytest.mark.parametrize("body,field", [
        ({"author": "", "body": "x"}, "author"),
        ({"author": "a", "body": ""}, "body"),
        ({"author": "a" * 101, "body": "x"}, "author"),
        ({"author": "a", "body": "x" * 5001}, "body"),
        ({}, "author"),
    ])
    def test_invalid(self, task, body, field):
        assert_validation(requests.post(f"{API}/tasks/{task['id']}/comments", json=body, timeout=T), field)

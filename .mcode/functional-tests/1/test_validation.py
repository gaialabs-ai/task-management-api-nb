import json
import os
import uuid

import pytest
import requests

BASE = os.environ.get("BASE_URL", "http://localhost:8080")
API = BASE + "/api/v1/tasks"
LOG = os.environ.get("FT_LOG", "/tmp/ft_log.jsonl")
MISSING = "00000000-0000-4000-8000-000000000000"


def log(name, resp):
    with open(LOG, "a") as f:
        f.write(json.dumps({"name": name, "status": resp.status_code, "body": resp.text}) + "\n")


@pytest.fixture(autouse=True)
def health():
    assert requests.get(BASE + "/health", timeout=5).status_code == 200


@pytest.fixture
def task():
    r = requests.post(API, json={"title": "ftrun_" + uuid.uuid4().hex[:8]}, timeout=10)
    assert r.status_code == 201
    t = r.json()
    yield t
    requests.delete(f"{API}/{t['id']}", timeout=10)


def assert_validation(resp, field=None):
    assert resp.status_code == 400, resp.text
    err = resp.json()["error"]
    assert err["code"] == "VALIDATION_ERROR"
    assert err["message"]
    assert isinstance(err["details"], list) and err["details"]
    for d in err["details"]:
        assert d["field"] and d["message"]
    if field:
        assert any(d["field"].startswith(field) for d in err["details"]), err


# ---- happy paths ----
def test_create_task_happy():
    r = requests.post(API, json={"title": "ftrun_create", "description": "d", "priority": "high",
                                 "tags": ["a", "b"]}, timeout=10)
    log("test_create_task_happy", r)
    assert r.status_code == 201
    b = r.json()
    assert r.headers["Location"] == "/api/v1/tasks/" + b["id"]
    assert b["title"] == "ftrun_create" and b["priority"] == "high" and b["status"] == "pending"
    requests.delete(f"{API}/{b['id']}", timeout=10)


def test_get_task_happy(task):
    r = requests.get(f"{API}/{task['id']}", timeout=10)
    log("test_get_task_happy", r)
    assert r.status_code == 200 and r.json()["id"] == task["id"]


def test_list_tasks_happy(task):
    r = requests.get(API, params={"page_size": 100, "sort_order": "created_at_desc"}, timeout=10)
    log("test_list_tasks_happy", r)
    assert r.status_code == 200
    assert any(t["id"] == task["id"] for t in r.json()["tasks"])


def test_search_happy(task):
    r = requests.get(API + "/search", params={"q": "ftrun_"}, timeout=10)
    log("test_search_happy", r)
    assert r.status_code == 200 and r.json()["total_count"] >= 1


def test_put_task_happy(task):
    r = requests.put(f"{API}/{task['id']}", json={"title": "ftrun_updated", "priority": "low"}, timeout=10)
    log("test_put_task_happy", r)
    assert r.status_code == 200 and r.json()["title"] == "ftrun_updated"


def test_patch_status_happy(task):
    r = requests.patch(f"{API}/{task['id']}/status", json={"status": "in_progress"}, timeout=10)
    log("test_patch_status_happy", r)
    assert r.status_code == 200 and r.json()["status"] == "in_progress"


def test_comment_lifecycle(task):
    r = requests.post(f"{API}/{task['id']}/comments", json={"author": "bob", "body": "hi"}, timeout=10)
    log("test_comment_add_happy", r)
    assert r.status_code == 201
    cid = r.json()["id"]
    r = requests.get(f"{API}/{task['id']}/comments", timeout=10)
    log("test_comment_list_happy", r)
    assert r.status_code == 200 and r.json()["total"] == 1
    r = requests.delete(f"{API}/{task['id']}/comments/{cid}", timeout=10)
    log("test_comment_delete_happy", r)
    assert r.status_code == 204


def test_delete_task_happy():
    t = requests.post(API, json={"title": "ftrun_del"}, timeout=10).json()
    r = requests.delete(f"{API}/{t['id']}", timeout=10)
    log("test_delete_task_happy", r)
    assert r.status_code == 204
    assert requests.get(f"{API}/{t['id']}", timeout=10).status_code == 404


# ---- create validation ----
@pytest.mark.parametrize("name,body,field", [
    ("blank_title", {"title": "   "}, "title"),
    ("empty_title", {"title": ""}, "title"),
    ("missing_title", {"description": "x"}, "title"),
    ("oversize_title", {"title": "x" * 201}, "title"),
    ("bad_priority", {"title": "ftrun_x", "priority": "urgent"}, "priority"),
    ("too_many_tags", {"title": "ftrun_x", "tags": ["t"] * 21}, "tags"),
    ("oversize_tag", {"title": "ftrun_x", "tags": ["x" * 51]}, "tags[0]"),
    ("wrong_type_title", {"title": 123}, "title"),
])
def test_create_invalid(name, body, field):
    r = requests.post(API, json=body, timeout=10)
    log("test_create_invalid_" + name, r)
    assert_validation(r, field)


def test_create_malformed_json():
    r = requests.post(API, data="{bad", headers={"Content-Type": "application/json"}, timeout=10)
    log("test_create_malformed_json", r)
    assert_validation(r)


def test_create_empty_body():
    r = requests.post(API, data="", headers={"Content-Type": "application/json"}, timeout=10)
    log("test_create_empty_body", r)
    assert_validation(r)


def test_create_boundary_title_200():
    r = requests.post(API, json={"title": "x" * 200}, timeout=10)
    log("test_create_boundary_title_200", r)
    assert r.status_code == 201
    requests.delete(f"{API}/{r.json()['id']}", timeout=10)


# ---- list/search validation ----
@pytest.mark.parametrize("name,params,field", [
    ("page_size_0", {"page_size": 0}, "page_size"),
    ("page_size_101", {"page_size": 101}, "page_size"),
    ("page_size_abc", {"page_size": "abc"}, None),
    ("bad_status", {"status": "bogus"}, "status"),
    ("bad_sort", {"sort_order": "random"}, "sort_order"),
])
def test_list_invalid(name, params, field):
    r = requests.get(API, params=params, timeout=10)
    log("test_list_invalid_" + name, r)
    assert_validation(r, field)


def test_list_page_size_boundaries():
    for n in (1, 100):
        r = requests.get(API, params={"page_size": n}, timeout=10)
        assert r.status_code == 200
    log("test_list_page_size_boundaries", r)


@pytest.mark.parametrize("name,params,field", [
    ("missing_q", {}, "q"),
    ("blank_q", {"q": "  "}, "q"),
    ("page_size_0", {"q": "a", "page_size": 0}, "page_size"),
    ("page_size_101", {"q": "a", "page_size": 101}, "page_size"),
])
def test_search_invalid(name, params, field):
    r = requests.get(API + "/search", params=params, timeout=10)
    log("test_search_invalid_" + name, r)
    assert_validation(r, field)


# ---- path IDs ----
def test_get_invalid_uuid():
    r = requests.get(f"{API}/not-a-uuid", timeout=10)
    log("test_get_invalid_uuid", r)
    assert_validation(r, "id")


def test_get_unknown_uuid():
    r = requests.get(f"{API}/{MISSING}", timeout=10)
    log("test_get_unknown_uuid", r)
    assert r.status_code == 404 and r.json()["error"]["code"] == "NOT_FOUND"


def test_delete_invalid_uuid():
    r = requests.delete(f"{API}/123", timeout=10)
    log("test_delete_invalid_uuid", r)
    assert_validation(r, "id")


def test_delete_unknown_uuid():
    r = requests.delete(f"{API}/{MISSING}", timeout=10)
    log("test_delete_unknown_uuid", r)
    assert r.status_code == 404


def test_put_invalid_uuid():
    r = requests.put(f"{API}/zzz", json={"title": "x"}, timeout=10)
    log("test_put_invalid_uuid", r)
    assert_validation(r, "id")


def test_put_unknown_uuid():
    r = requests.put(f"{API}/{MISSING}", json={"title": "x"}, timeout=10)
    log("test_put_unknown_uuid", r)
    assert r.status_code == 404


def test_patch_invalid_uuid():
    r = requests.patch(f"{API}/zzz/status", json={"status": "completed"}, timeout=10)
    log("test_patch_invalid_uuid", r)
    assert_validation(r, "id")


def test_patch_unknown_uuid():
    r = requests.patch(f"{API}/{MISSING}/status", json={"status": "completed"}, timeout=10)
    log("test_patch_unknown_uuid", r)
    assert r.status_code == 404


def test_comments_invalid_uuid():
    r = requests.get(f"{API}/zzz/comments", timeout=10)
    log("test_comments_list_invalid_uuid", r)
    assert_validation(r, "id")
    r = requests.post(f"{API}/zzz/comments", json={"author": "a", "body": "b"}, timeout=10)
    log("test_comments_add_invalid_uuid", r)
    assert_validation(r, "id")


def test_comments_unknown_task():
    r = requests.get(f"{API}/{MISSING}/comments", timeout=10)
    log("test_comments_list_unknown_task", r)
    assert r.status_code == 404
    r = requests.post(f"{API}/{MISSING}/comments", json={"author": "a", "body": "b"}, timeout=10)
    assert r.status_code == 404


def test_delete_comment_invalid_ids(task):
    r = requests.delete(f"{API}/{task['id']}/comments/nope", timeout=10)
    log("test_delete_comment_invalid_comment_id", r)
    assert_validation(r, "commentId")
    r = requests.delete(f"{API}/bad/comments/{MISSING}", timeout=10)
    assert_validation(r, "id")


def test_delete_comment_unknown(task):
    r = requests.delete(f"{API}/{task['id']}/comments/{MISSING}", timeout=10)
    log("test_delete_comment_unknown", r)
    assert r.status_code == 404


# ---- PUT / PATCH body validation ----
@pytest.mark.parametrize("name,body,field", [
    ("blank_title", {"title": " "}, "title"),
    ("oversize_title", {"title": "x" * 201}, "title"),
    ("bad_status", {"status": "bogus"}, "status"),
    ("bad_priority", {"priority": "bogus"}, "priority"),
    ("oversize_tag", {"tags": ["x" * 51]}, "tags"),
    ("too_many_tags", {"tags": ["t"] * 21}, "tags"),
])
def test_put_invalid(task, name, body, field):
    r = requests.put(f"{API}/{task['id']}", json=body, timeout=10)
    log("test_put_invalid_" + name, r)
    assert_validation(r, field)


def test_put_malformed_json(task):
    r = requests.put(f"{API}/{task['id']}", data="{", headers={"Content-Type": "application/json"}, timeout=10)
    log("test_put_malformed_json", r)
    assert_validation(r)


@pytest.mark.parametrize("name,body", [
    ("bad_status", {"status": "bogus"}),
    ("missing_status", {}),
    ("empty_status", {"status": ""}),
])
def test_patch_invalid(task, name, body):
    r = requests.patch(f"{API}/{task['id']}/status", json=body, timeout=10)
    log("test_patch_invalid_" + name, r)
    assert_validation(r, "status")


@pytest.mark.parametrize("name,body,field", [
    ("blank_author", {"author": " ", "body": "b"}, "author"),
    ("missing_body", {"author": "a"}, "body"),
    ("oversize_body", {"author": "a", "body": "x" * 5001}, "body"),
    ("oversize_author", {"author": "a" * 101, "body": "b"}, "author"),
])
def test_comment_invalid(task, name, body, field):
    r = requests.post(f"{API}/{task['id']}/comments", json=body, timeout=10)
    log("test_comment_invalid_" + name, r)
    assert_validation(r, field)


def test_comment_malformed_json(task):
    r = requests.post(f"{API}/{task['id']}/comments", data="nope", headers={"Content-Type": "application/json"}, timeout=10)
    log("test_comment_malformed_json", r)
    assert_validation(r)

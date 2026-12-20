import uuid
import pytest
import requests

B = "http://localhost:8080"
T = f"{B}/api/v1/tasks"
J = {"Content-Type": "application/json"}
MISSING = str(uuid.uuid4())


def err(r, status, code):
    assert r.status_code == status, r.text
    e = r.json()["error"]
    assert e["code"] == code and e["message"]
    return e


@pytest.fixture
def task():
    r = requests.post(T, json={"title": "ftrun task", "tags": ["ft"], "priority": "high"}, timeout=5)
    assert r.status_code == 201
    t = r.json()
    yield t
    requests.delete(f"{T}/{t['id']}", timeout=5)


def test_health():
    assert requests.get(f"{B}/health", timeout=5).json()["status"] == "healthy"


def test_create_task(task):
    assert task["status"] == "pending" and task["priority"] == "high" and task["tags"] == ["ft"]
    assert set(["id", "title", "created_at", "updated_at"]) <= set(task)


def test_get_task(task):
    r = requests.get(f"{T}/{task['id']}", timeout=5)
    assert r.status_code == 200 and r.json()["id"] == task["id"]


def test_get_task_not_found():
    err(requests.get(f"{T}/{MISSING}", timeout=5), 404, "NOT_FOUND")


def test_get_task_bad_uuid():
    e = err(requests.get(f"{T}/not-a-uuid", timeout=5), 400, "VALIDATION_ERROR")


def test_create_missing_title():
    e = err(requests.post(T, json={"description": "x"}, timeout=5), 400, "VALIDATION_ERROR")
    assert any(d["field"] == "title" for d in e["details"])


def test_create_title_too_long():
    e = err(requests.post(T, json={"title": "a" * 201}, timeout=5), 400, "VALIDATION_ERROR")
    assert any(d["field"] == "title" for d in e["details"])


def test_create_bad_priority():
    e = err(requests.post(T, json={"title": "x", "priority": "urgent"}, timeout=5), 400, "VALIDATION_ERROR")
    assert any(d["field"] == "priority" for d in e["details"])


def test_create_bad_tags():
    e = err(requests.post(T, json={"title": "x", "tags": ["a,b"]}, timeout=5), 400, "VALIDATION_ERROR")
    assert e["details"]


def test_create_malformed_json():
    e = err(requests.post(T, data="{bad", headers=J, timeout=5), 400, "VALIDATION_ERROR")
    assert e["message"] == "malformed JSON request body"


def test_put_task(task):
    r = requests.put(f"{T}/{task['id']}", json={"title": "renamed", "priority": "low"}, timeout=5)
    assert r.status_code == 200 and r.json()["title"] == "renamed" and r.json()["priority"] == "low"


def test_put_bad_status(task):
    e = err(requests.put(f"{T}/{task['id']}", json={"status": "bogus"}, timeout=5), 400, "VALIDATION_ERROR")
    assert any(d["field"] == "status" for d in e["details"])


def test_put_not_found():
    err(requests.put(f"{T}/{MISSING}", json={"title": "x"}, timeout=5), 404, "NOT_FOUND")


def test_patch_status(task):
    r = requests.patch(f"{T}/{task['id']}/status", json={"status": "completed"}, timeout=5)
    assert r.status_code == 200 and r.json()["status"] == "completed" and r.json().get("completed_at")


def test_patch_status_invalid(task):
    err(requests.patch(f"{T}/{task['id']}/status", json={"status": "nope"}, timeout=5), 400, "VALIDATION_ERROR")


def test_patch_status_missing(task):
    err(requests.patch(f"{T}/{task['id']}/status", json={}, timeout=5), 400, "VALIDATION_ERROR")


def test_delete_task():
    t = requests.post(T, json={"title": "ftrun del"}, timeout=5).json()
    assert requests.delete(f"{T}/{t['id']}", timeout=5).status_code == 204
    err(requests.get(f"{T}/{t['id']}", timeout=5), 404, "NOT_FOUND")


def test_list_tasks(task):
    r = requests.get(T, params={"page_size": 2}, timeout=5)
    assert r.status_code == 200
    b = r.json()
    assert len(b["tasks"]) <= 2 and "total_count" in b


def test_list_filter_status_and_sort(task):
    r = requests.get(T, params={"status": "pending", "sort_order": "priority_desc", "tags": "ft"}, timeout=5)
    assert r.status_code == 200
    assert all(t["status"] == "pending" for t in r.json()["tasks"])


@pytest.mark.parametrize("params,field", [
    ({"status": "bogus"}, "status"),
    ({"sort_order": "bogus"}, "sort_order"),
    ({"page_token": "abc"}, "page_token"),
    ({"page_size": 0}, "page_size"),
    ({"page_size": 101}, "page_size"),
    ({"tags": "a,,b"}, "tags"),
])
def test_list_invalid_query(params, field):
    e = err(requests.get(T, params=params, timeout=5), 400, "VALIDATION_ERROR")
    assert any(d["field"] == field for d in e["details"]), e


def test_search(task):
    r = requests.get(f"{T}/search", params={"q": "ftrun"}, timeout=5)
    assert r.status_code == 200 and r.json()["query"] == "ftrun" and r.json()["total_count"] >= 1


def test_search_missing_q():
    err(requests.get(f"{T}/search", timeout=5), 400, "VALIDATION_ERROR")


def test_search_q_too_long():
    err(requests.get(f"{T}/search", params={"q": "a" * 201}, timeout=5), 400, "VALIDATION_ERROR")


def test_stats():
    r = requests.get(f"{T}/stats", timeout=5)
    assert r.status_code == 200 and {"total", "by_status", "by_priority"} <= set(r.json())


def test_comments_lifecycle(task):
    u = f"{T}/{task['id']}/comments"
    r = requests.post(u, json={"author": "bob", "body": "hello"}, timeout=5)
    assert r.status_code == 201
    c = r.json()
    assert c["task_id"] == task["id"] and c["author"] == "bob"
    l = requests.get(u, timeout=5).json()
    assert l["total"] == 1 and l["comments"][0]["id"] == c["id"]
    assert requests.delete(f"{u}/{c['id']}", timeout=5).status_code == 204
    assert requests.get(u, timeout=5).json()["total"] == 0


def test_comment_validation(task):
    u = f"{T}/{task['id']}/comments"
    e = err(requests.post(u, json={"author": "", "body": ""}, timeout=5), 400, "VALIDATION_ERROR")
    assert e["details"]
    err(requests.post(u, json={"author": "a", "body": "b" * 5001}, timeout=5), 400, "VALIDATION_ERROR")


def test_comment_task_not_found():
    err(requests.post(f"{T}/{MISSING}/comments", json={"author": "a", "body": "b"}, timeout=5), 404, "NOT_FOUND")


def test_comment_delete_not_found_and_bad_id(task):
    u = f"{T}/{task['id']}/comments"
    err(requests.delete(f"{u}/{MISSING}", timeout=5), 404, "NOT_FOUND")
    err(requests.delete(f"{u}/xyz", timeout=5), 400, "VALIDATION_ERROR")


def test_no_route_envelope():
    err(requests.get(f"{B}/nope", timeout=5), 404, "NOT_FOUND")


def test_no_method_envelope():
    e = err(requests.request("PATCH", f"{B}/health", timeout=5), 405, "METHOD_NOT_ALLOWED")


def test_cors_headers():
    r = requests.options(T, headers={"Origin": "http://x.com", "Access-Control-Request-Method": "POST"}, timeout=5)
    assert r.status_code in (200, 204)
    assert r.headers.get("Access-Control-Allow-Origin")

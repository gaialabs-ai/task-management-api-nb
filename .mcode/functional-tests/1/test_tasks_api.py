import uuid
import datetime as dt
import os
import pytest
import requests

BASE = "http://localhost:" + os.environ.get("PORT", "8080")
API = BASE + "/api/v1/tasks"
T = 10
RUN = "ftrun" + uuid.uuid4().hex[:6]


def iso(days):
    return (dt.datetime.now(dt.timezone.utc) + dt.timedelta(days=days)).strftime("%Y-%m-%dT%H:%M:%SZ")


FUT = iso(5)
PAST = iso(-5)
MISSING = "00000000-0000-4000-8000-000000000000"


@pytest.fixture(autouse=True, scope="module")
def health():
    assert requests.get(BASE + "/health", timeout=T).status_code == 200


@pytest.fixture
def task():
    r = requests.post(API, json={"title": RUN + " task", "priority": "high", "tags": [RUN]}, timeout=T)
    assert r.status_code == 201, r.text
    t = r.json()
    yield t
    requests.delete(API + "/" + t["id"], timeout=T)


def verr(r, field=None):
    assert r.status_code == 400, r.text
    e = r.json()["error"]
    assert e["code"] == "VALIDATION_ERROR" and e["message"]
    assert isinstance(e["details"], list) and e["details"]
    for d in e["details"]:
        assert "field" in d and "message" in d
    if field:
        assert any(d["field"] == field for d in e["details"]), e
    return e


def test_health():
    r = requests.get(BASE + "/health", timeout=T)
    assert r.status_code == 200 and r.json()["status"] == "healthy"


def test_create_get_delete():
    r = requests.post(API, json={"title": "  " + RUN + " create  ", "description": "d", "priority": "low",
                                 "tags": [RUN], "due_date": FUT}, timeout=T)
    assert r.status_code == 201
    t = r.json()
    assert r.headers["Location"].endswith(t["id"])
    assert t["status"] == "pending" and t["priority"] == "low" and t["due_date"]
    assert t["title"].strip() == RUN + " create"
    g = requests.get(API + "/" + t["id"], timeout=T)
    assert g.status_code == 200 and g.json()["id"] == t["id"]
    d = requests.delete(API + "/" + t["id"], timeout=T)
    assert d.status_code == 204 and d.text == ""
    assert requests.get(API + "/" + t["id"], timeout=T).status_code == 404


def test_not_found_shape():
    r = requests.get(API + "/" + MISSING, timeout=T)
    assert r.status_code == 404
    assert r.json()["error"]["code"] == "NOT_FOUND"
    assert requests.delete(API + "/" + MISSING, timeout=T).status_code == 404
    assert requests.put(API + "/" + MISSING, json={"title": "x"}, timeout=T).status_code == 404
    assert requests.patch(API + "/" + MISSING + "/status", json={"status": "completed"}, timeout=T).status_code == 404


@pytest.mark.parametrize("body,field", [
    ({"title": ""}, "title"),
    ({"title": "   "}, "title"),
    ({"title": "x" * 201}, "title"),
    ({}, "title"),
    ({"title": "ok", "priority": "urgent"}, "priority"),
    ({"title": "ok", "due_date": PAST}, "due_date"),
    ({"title": "ok", "tags": ["bad tag!"]}, None),
])
def test_create_validation(body, field):
    verr(requests.post(API, json=body, timeout=T), field)


def test_create_malformed_json():
    r = requests.post(API, data="{bad", headers={"Content-Type": "application/json"}, timeout=T)
    assert r.status_code == 400


def test_update_and_validation(task):
    u = API + "/" + task["id"]
    r = requests.put(u, json={"title": "new title", "priority": "critical", "description": "dd"}, timeout=T)
    assert r.status_code == 200
    assert r.json()["title"] == "new title" and r.json()["priority"] == "critical"
    verr(requests.put(u, json={"status": "bogus"}, timeout=T), "status")
    verr(requests.put(u, json={"due_date": PAST}, timeout=T), "due_date")
    verr(requests.put(u, json={"title": "   "}, timeout=T), "title")
    assert requests.get(u, timeout=T).json()["title"] == "new title"


def test_status_change_completed_at(task):
    u = API + "/" + task["id"]
    r = requests.patch(u + "/status", json={"status": "completed"}, timeout=T)
    assert r.status_code == 200
    assert r.json()["status"] == "completed" and r.json().get("completed_at")
    r = requests.patch(u + "/status", json={"status": "in_progress"}, timeout=T)
    assert r.status_code == 200
    assert r.json()["status"] == "in_progress" and not r.json().get("completed_at")
    requests.patch(u + "/status", json={"status": "completed"}, timeout=T)
    r = requests.put(u, json={"status": "on_hold"}, timeout=T)
    assert r.status_code == 200 and not r.json().get("completed_at")


@pytest.mark.parametrize("body", [{"status": "nope"}, {}, {"status": ""}])
def test_status_invalid(task, body):
    verr(requests.patch(API + "/" + task["id"] + "/status", json=body, timeout=T))


def test_malformed_uuid():
    rs = [requests.get(API + "/not-a-uuid", timeout=T),
          requests.delete(API + "/not-a-uuid", timeout=T),
          requests.put(API + "/not-a-uuid", json={"title": "x"}, timeout=T),
          requests.patch(API + "/not-a-uuid/status", json={"status": "completed"}, timeout=T),
          requests.get(API + "/not-a-uuid/comments", timeout=T),
          requests.post(API + "/not-a-uuid/comments", json={"author": "a", "body": "b"}, timeout=T),
          requests.delete(API + "/" + MISSING + "/comments/not-a-uuid", timeout=T)]
    for r in rs:
        verr(r)


def test_list_filters_pagination_sort():
    ids = []
    for i, p in enumerate(["low", "high", "medium"]):
        r = requests.post(API, json={"title": RUN + " L" + str(i), "priority": p, "tags": [RUN, RUN + "x"],
                                     "assigned_to": RUN, "due_date": iso(10 - i)}, timeout=T)
        assert r.status_code == 201
        ids.append(r.json()["id"])

    def lst(**p):
        p["assigned_to"] = RUN
        r = requests.get(API, params=p, timeout=T)
        assert r.status_code == 200
        return r.json()

    try:
        j = lst(tags=RUN)
        assert j["total_count"] == 3 and len(j["tasks"]) == 3
        assert [t["id"] for t in lst(sort_order="created_at_asc")["tasks"]] == ids
        assert [t["id"] for t in lst(sort_order="created_at_desc")["tasks"]] == ids[::-1]
        assert [t["id"] for t in lst(sort_order="due_date_asc")["tasks"]] == ids[::-1]
        assert [t["id"] for t in lst(sort_order="due_date_desc")["tasks"]] == ids
        assert [t["priority"] for t in lst(sort_order="priority_desc")["tasks"]] == ["high", "medium", "low"]
        assert [t["priority"] for t in lst(sort_order="priority_asc")["tasks"]] == ["low", "medium", "high"]
        seen, tok = [], ""
        for _ in range(5):
            p = {"page_size": 2, "sort_order": "created_at_asc"}
            if tok:
                p["page_token"] = tok
            j = lst(**p)
            assert j["total_count"] == 3
            seen += [t["id"] for t in j["tasks"]]
            tok = j.get("next_page_token", "")
            if not tok:
                break
        assert seen == ids
        requests.patch(API + "/" + ids[0] + "/status", json={"status": "completed"}, timeout=T)
        assert [t["id"] for t in lst(status="completed")["tasks"]] == [ids[0]]
    finally:
        for i in ids:
            requests.delete(API + "/" + i, timeout=T)


@pytest.mark.parametrize("params", [
    {"page_size": 0}, {"page_size": 101}, {"page_size": "abc"}, {"page_token": "abc"},
    {"page_token": "-1"}, {"status": "bogus"}, {"sort_order": "bogus"},
    {"tags": ","}, {"tags": "a,,b"}, {"tags": " "},
])
def test_list_invalid_params(params):
    verr(requests.get(API, params=params, timeout=T))


def test_search(task):
    r = requests.get(API + "/search", params={"q": "  " + RUN + "  "}, timeout=T)
    assert r.status_code == 200
    j = r.json()
    assert j["query"] == RUN and j["total_count"] >= 1
    assert any(t["id"] == task["id"] for t in j["tasks"])
    r = requests.get(API + "/search", params={"q": RUN + "zzzzz"}, timeout=T)
    assert r.status_code == 200 and r.json()["total_count"] == 0


@pytest.mark.parametrize("params", [{}, {"q": ""}, {"q": "   "}, {"q": "a", "page_size": 0}, {"q": "a", "page_size": 101}])
def test_search_invalid(params):
    verr(requests.get(API + "/search", params=params, timeout=T))


def test_stats(task):
    b = requests.get(API + "/stats", timeout=T)
    assert b.status_code == 200
    b = b.json()
    assert {"total", "by_status", "by_priority"} <= set(b)
    assert b["total"] >= 1 and sum(b["by_status"].values()) == b["total"]
    requests.patch(API + "/" + task["id"] + "/status", json={"status": "cancelled"}, timeout=T)
    a = requests.get(API + "/stats", timeout=T).json()
    assert a["total"] == b["total"]
    assert a["by_status"].get("cancelled", 0) == b["by_status"].get("cancelled", 0) + 1


def test_comment_lifecycle(task):
    c = API + "/" + task["id"] + "/comments"
    assert requests.get(c, timeout=T).json()["total"] == 0
    r = requests.post(c, json={"author": "alice", "body": "hello"}, timeout=T)
    assert r.status_code == 201
    cm = r.json()
    assert cm["task_id"] == task["id"] and cm["author"] == "alice" and cm["body"] == "hello"
    j = requests.get(c, timeout=T).json()
    assert j["total"] == 1 and j["comments"][0]["id"] == cm["id"]
    assert requests.delete(c + "/" + cm["id"], timeout=T).status_code == 204
    assert requests.get(c, timeout=T).json()["total"] == 0
    assert requests.delete(c + "/" + cm["id"], timeout=T).status_code == 404


def test_comment_validation_and_missing_task(task):
    c = API + "/" + task["id"] + "/comments"
    verr(requests.post(c, json={"author": "", "body": "x"}, timeout=T))
    verr(requests.post(c, json={"author": "a"}, timeout=T), "body")
    assert requests.post(API + "/" + MISSING + "/comments", json={"author": "a", "body": "b"}, timeout=T).status_code == 404
    assert requests.get(API + "/" + MISSING + "/comments", timeout=T).status_code == 404


def test_repeated_reads_are_stable(task):
    a = requests.get(API + "/" + task["id"], timeout=T).json()
    b = requests.get(API + "/" + task["id"], timeout=T).json()
    assert a == b


def test_empty_list_null_and_search_empty_array():
    r = requests.get(API, params={"status": "on_hold", "priority": "low"}, timeout=T)
    assert r.status_code == 200
    assert r.json()["tasks"] is None and r.json()["total_count"] == 0
    s = requests.get(API + "/search", params={"q": "zzzqqq_nomatch"}, timeout=T)
    assert s.status_code == 200 and s.json()["tasks"] == []


@pytest.mark.parametrize("p,msg", [
    ({"status": "bogus"}, "must be one of: pending, in_progress, completed, cancelled, on_hold"),
    ({"sort_order": "x"}, "must be one of: created_at_asc, created_at_desc, due_date_asc, due_date_desc, priority_asc, priority_desc"),
])
def test_enum_error_messages_unchanged(p, msg):
    r = requests.get(API, params=p, timeout=T)
    assert r.status_code == 400
    assert msg in r.json()["error"]["message"]

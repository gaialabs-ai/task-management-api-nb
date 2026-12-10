import uuid, requests
from test_archive import BASE, T, mk


def test_search_invalid_flag_message_and_code():
    r = requests.get(BASE + "/tasks/search", params={"q": "x", "include_archived": "notabool"}, timeout=T)
    assert r.status_code == 400, r.text
    e = r.json()["error"]
    assert e["code"] == "VALIDATION_ERROR"
    assert "Query parameter 'q' is required" not in e["message"]
    assert "include_archived" in e["message"] or "bool" in e["message"].lower()


def test_search_missing_q_keeps_message():
    r = requests.get(BASE + "/tasks/search", timeout=T)
    assert r.status_code == 400, r.text
    e = r.json()["error"]
    assert e["code"] == "VALIDATION_ERROR"
    assert "Query parameter 'q' is required" in e["message"]


def test_update_not_found():
    r = requests.put(BASE + "/tasks/nope-" + uuid.uuid4().hex, json={"title": "x"}, timeout=T)
    assert r.status_code == 404, r.text
    assert r.json()["error"]["code"] == "NOT_FOUND"


def test_update_invalid_body():
    t = mk("upd")
    r = requests.put(BASE + "/tasks/%s" % t["id"], data="{bad", headers={"Content-Type": "application/json"}, timeout=T)
    assert r.status_code == 400, r.text
    assert "error" in r.json()


def test_update_ok():
    t = mk("updok")
    r = requests.put(BASE + "/tasks/%s" % t["id"], json={"title": "ftrun_renamed"}, timeout=T)
    assert r.status_code == 200, r.text
    assert r.json()["title"] == "ftrun_renamed"


def test_status_not_found():
    r = requests.patch(BASE + "/tasks/nope-" + uuid.uuid4().hex + "/status", json={"status": "completed"}, timeout=T)
    assert r.status_code == 404, r.text
    assert r.json()["error"]["code"] == "NOT_FOUND"


def test_status_invalid_value():
    t = mk("stinv")
    r = requests.patch(BASE + "/tasks/%s/status" % t["id"], json={"status": "bogus"}, timeout=T)
    assert r.status_code == 400, r.text
    assert "error" in r.json()

import os
import pytest
import requests

BASE = f"http://localhost:{os.environ.get('PORT', '8080')}"
T = 10


@pytest.fixture
def task():
    r = requests.post(f"{BASE}/api/v1/tasks", json={"title": "ftrun_task", "priority": "high"}, timeout=T)
    assert r.status_code == 201, r.text
    t = r.json()
    yield t
    requests.delete(f"{BASE}/api/v1/tasks/{t['id']}", timeout=T)


def test_health_contract():
    r = requests.get(f"{BASE}/health", timeout=T)
    assert r.status_code == 200
    b = r.json()
    assert b["status"] == "healthy"
    assert b["service"] == "task-api-go"
    assert b["version"] == "1.1.0"
    for k in ("owner", "hostname", "pid", "uptime"):
        assert k in b["process"]


def test_create_task():
    r = requests.post(f"{BASE}/api/v1/tasks", json={"title": "ftrun_create", "priority": "low"}, timeout=T)
    assert r.status_code == 201
    b = r.json()
    assert b["title"] == "ftrun_create" and b["id"] and b["status"] == "pending"
    assert r.headers["Location"].endswith(b["id"])
    requests.delete(f"{BASE}/api/v1/tasks/{b['id']}", timeout=T)


def test_get_task(task):
    r = requests.get(f"{BASE}/api/v1/tasks/{task['id']}", timeout=T)
    assert r.status_code == 200 and r.json()["id"] == task["id"]


def test_list_tasks(task):
    r = requests.get(f"{BASE}/api/v1/tasks", timeout=T)
    assert r.status_code == 200
    assert task["id"] in [t["id"] for t in r.json()["tasks"]]


def test_update_task(task):
    r = requests.put(f"{BASE}/api/v1/tasks/{task['id']}", json={"title": "ftrun_updated"}, timeout=T)
    assert r.status_code == 200 and r.json()["title"] == "ftrun_updated"


def test_patch_status(task):
    r = requests.patch(f"{BASE}/api/v1/tasks/{task['id']}/status", json={"status": "in_progress"}, timeout=T)
    assert r.status_code == 200 and r.json()["status"] == "in_progress"


def test_delete_task(task):
    r = requests.delete(f"{BASE}/api/v1/tasks/{task['id']}", timeout=T)
    assert r.status_code == 204
    assert requests.get(f"{BASE}/api/v1/tasks/{task['id']}", timeout=T).status_code == 404


def test_get_missing_404():
    assert requests.get(f"{BASE}/api/v1/tasks/nonexistent", timeout=T).status_code == 404


def test_create_missing_title_400():
    assert requests.post(f"{BASE}/api/v1/tasks", json={}, timeout=T).status_code == 400

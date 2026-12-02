"""Regression tests for existing routes: health, CRUD, search, stats, comments (milestone 1)."""
import uuid

import requests

from conftest import API, BASE_URL, RUN_ID, TIMEOUT, future


class TestHealth:
    def test_health_reports_healthy(self, rec):
        body = rec.check(requests.get(f"{BASE_URL}/health", timeout=TIMEOUT), 200).json()
        assert body["status"] == "healthy"
        assert body["service"] == "task-api-go"
        assert isinstance(body["process"]["pid"], int)


class TestTaskCrud:
    def test_create_task_201(self, tasks_factory, rec):
        payload = {"title": f"{RUN_ID} create", "priority": "low", "tags": ["a"], "due_date": future(3)}
        resp = rec.check(requests.post(API, json=payload, timeout=TIMEOUT), 201)
        body = resp.json()
        tasks_factory.created.append(body["id"])
        assert resp.headers.get("Location") == f"/api/v1/tasks/{body['id']}"
        assert body["status"] == "pending" and body["priority"] == "low"
        assert body["due_date"] == future(3)

    def test_create_task_missing_title_400(self, rec):
        resp = rec.check(requests.post(API, json={"description": "x"}, timeout=TIMEOUT), 400)
        assert resp.json()["error"]["code"] == "VALIDATION_ERROR"

    def test_create_task_invalid_priority_400(self, rec):
        resp = rec.check(requests.post(API, json={"title": f"{RUN_ID} bad", "priority": "urgent"}, timeout=TIMEOUT), 400)
        assert resp.json()["error"]["code"] == "VALIDATION_ERROR"

    def test_get_task_200(self, tasks_factory, rec):
        task = tasks_factory()
        body = rec.check(requests.get(f"{API}/{task['id']}", timeout=TIMEOUT), 200).json()
        assert body["id"] == task["id"] and body["title"] == task["title"]

    def test_get_task_unknown_404(self, rec):
        resp = rec.check(requests.get(f"{API}/{uuid.uuid4()}", timeout=TIMEOUT), 404)
        assert resp.json()["error"]["code"] == "NOT_FOUND"

    def test_update_task_200(self, tasks_factory, rec):
        task = tasks_factory()
        body = rec.check(
            requests.put(f"{API}/{task['id']}", json={"title": f"{RUN_ID} renamed", "priority": "critical"}, timeout=TIMEOUT),
            200,
        ).json()
        assert body["title"] == f"{RUN_ID} renamed" and body["priority"] == "critical"

    def test_update_task_unknown_404(self, rec):
        resp = rec.check(requests.put(f"{API}/{uuid.uuid4()}", json={"title": "x"}, timeout=TIMEOUT), 404)
        assert resp.json()["error"]["code"] == "NOT_FOUND"

    def test_patch_status_completed_200(self, tasks_factory, rec):
        task = tasks_factory()
        body = rec.check(
            requests.patch(f"{API}/{task['id']}/status", json={"status": "completed"}, timeout=TIMEOUT), 200
        ).json()
        assert body["status"] == "completed" and body.get("completed_at")

    def test_patch_status_invalid_400(self, tasks_factory, rec):
        task = tasks_factory()
        resp = rec.check(requests.patch(f"{API}/{task['id']}/status", json={"status": "done"}, timeout=TIMEOUT), 400)
        assert resp.json()["error"]["code"] == "VALIDATION_ERROR"

    def test_patch_status_unknown_404(self, rec):
        resp = rec.check(requests.patch(f"{API}/{uuid.uuid4()}/status", json={"status": "pending"}, timeout=TIMEOUT), 404)
        assert resp.json()["error"]["code"] == "NOT_FOUND"

    def test_delete_task_204(self, rec):
        create = requests.post(API, json={"title": f"{RUN_ID} delete"}, timeout=TIMEOUT)
        assert create.status_code == 201
        tid = create.json()["id"]
        rec.check(requests.delete(f"{API}/{tid}", timeout=TIMEOUT), 204)
        assert requests.get(f"{API}/{tid}", timeout=TIMEOUT).status_code == 404

    def test_delete_task_unknown_404(self, rec):
        resp = rec.check(requests.delete(f"{API}/{uuid.uuid4()}", timeout=TIMEOUT), 404)
        assert resp.json()["error"]["code"] == "NOT_FOUND"


class TestSearchAndStats:
    def test_search_finds_task(self, tasks_factory, rec):
        word = f"zq{uuid.uuid4().hex[:8]}"
        task = tasks_factory(title=f"{RUN_ID} {word}")
        body = rec.check(requests.get(f"{API}/search", params={"q": word}, timeout=TIMEOUT), 200).json()
        assert body["query"] == word and body["total_count"] == 1
        assert body["tasks"][0]["id"] == task["id"]

    def test_search_missing_q_400(self, rec):
        resp = rec.check(requests.get(f"{API}/search", timeout=TIMEOUT), 400)
        assert resp.json()["error"]["code"] == "VALIDATION_ERROR"

    def test_stats_counts(self, tasks_factory, rec):
        before = requests.get(f"{API}/stats", timeout=TIMEOUT).json()
        t = tasks_factory(priority="critical")
        tasks_factory.set_status(t["id"], "on_hold")
        body = rec.check(requests.get(f"{API}/stats", timeout=TIMEOUT), 200).json()
        assert body["total"] == before["total"] + 1
        assert body["by_status"]["on_hold"] == before["by_status"]["on_hold"] + 1
        assert body["by_priority"]["critical"] == before["by_priority"]["critical"] + 1
        assert set(body["by_status"]) == {"pending", "in_progress", "completed", "cancelled", "on_hold"}


class TestComments:
    def test_comment_lifecycle(self, tasks_factory, rec):
        task = tasks_factory()
        url = f"{API}/{task['id']}/comments"
        add = rec.check(requests.post(url, json={"author": "ft", "body": "hello"}, timeout=TIMEOUT), 201).json()
        assert add["task_id"] == task["id"] and add["body"] == "hello"
        lst = requests.get(url, timeout=TIMEOUT)
        assert lst.status_code == 200 and lst.json()["total"] == 1
        assert requests.delete(f"{url}/{add['id']}", timeout=TIMEOUT).status_code == 204
        assert requests.get(url, timeout=TIMEOUT).json()["total"] == 0

    def test_comment_unknown_task_404(self, rec):
        resp = rec.check(
            requests.post(f"{API}/{uuid.uuid4()}/comments", json={"author": "ft", "body": "x"}, timeout=TIMEOUT), 404
        )
        assert resp.json()["error"]["code"] == "NOT_FOUND"

    def test_comment_missing_author_400(self, tasks_factory, rec):
        task = tasks_factory()
        resp = rec.check(requests.post(f"{API}/{task['id']}/comments", json={"body": "x"}, timeout=TIMEOUT), 400)
        assert resp.json()["error"]["code"] == "VALIDATION_ERROR"

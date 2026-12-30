"""POST /api/v1/tasks/:id/assign functional tests (milestone 1)."""
import re
import uuid
from datetime import datetime

import requests

from conftest import API, RUN_ID, TIMEOUT, count_log_lines, wait_for_log


def parse_ts(s):
    """Parse RFC3339/RFC3339Nano into an aware datetime (nanoseconds truncated to micro)."""
    m = re.match(r"^(.*T\d\d:\d\d:\d\d)(\.(\d+))?(Z|[+-]\d\d:\d\d)$", s)
    assert m, s
    frac = (m.group(3) or "0")[:6].ljust(6, "0")
    tz = "+00:00" if m.group(4) == "Z" else m.group(4)
    return datetime.fromisoformat(f"{m.group(1)}.{frac}{tz}")


def _email(tag):
    return f"{RUN_ID}.{tag}@example.com"


def _notif(task_id):
    return f"task assigned: id={task_id} "


class TestAssignHappyPath:
    def test_assign_task_success(self, tasks_factory, rec):
        """200 with assigned_to and a newer updated_at; GET reflects the assignment; other fields unchanged."""
        task = tasks_factory(description="assign me", priority="high", tags=["ft"])
        email = _email("alice")
        resp = rec.check(
            requests.post(f"{API}/{task['id']}/assign", json={"assigned_to": email}, timeout=TIMEOUT), 200
        )
        body = resp.json()
        assert body["id"] == task["id"]
        assert body["assigned_to"] == email
        assert parse_ts(body["updated_at"]) > parse_ts(task["updated_at"]), (body["updated_at"], task["updated_at"])
        for k in ("title", "description", "priority", "status", "tags", "created_at"):
            assert body[k] == task[k], k
        got = requests.get(f"{API}/{task['id']}", timeout=TIMEOUT).json()
        assert got["assigned_to"] == email

    def test_assign_sends_one_log_notification(self, tasks_factory, rec):
        """Exactly one 'task assigned: id=... title=... assigned_to=...' line per success."""
        title = f"{RUN_ID} notify {uuid.uuid4().hex[:6]}"
        task = tasks_factory(title=title)
        email = _email("bob")
        assert count_log_lines(_notif(task["id"])) == 0
        rec.check(requests.post(f"{API}/{task['id']}/assign", json={"assigned_to": email}, timeout=TIMEOUT), 200)
        assert wait_for_log(_notif(task["id"]), 1) == 1
        lines = [l for l in __import__("conftest").read_server_logs().splitlines() if _notif(task["id"]) in l]
        assert title in lines[0] and f"assigned_to={email}" in lines[0], lines[0]

    def test_reassign_same_and_different_email(self, tasks_factory, rec):
        """Re-assigning (same email, then a new one) succeeds and notifies each time."""
        task = tasks_factory()
        url = f"{API}/{task['id']}/assign"
        e1, e2 = _email("carol"), _email("dave")
        assert requests.post(url, json={"assigned_to": e1}, timeout=TIMEOUT).status_code == 200
        r2 = requests.post(url, json={"assigned_to": e1}, timeout=TIMEOUT)
        assert r2.status_code == 200 and r2.json()["assigned_to"] == e1
        r3 = rec.check(requests.post(url, json={"assigned_to": e2}, timeout=TIMEOUT), 200)
        assert r3.json()["assigned_to"] == e2
        assert wait_for_log(_notif(task["id"]), 3) == 3

    def test_assign_terminal_status_tasks(self, tasks_factory, rec):
        """Completed and cancelled tasks can be assigned; status is kept."""
        done = tasks_factory()
        tasks_factory.set_status(done["id"], "completed")
        canc = tasks_factory()
        tasks_factory.set_status(canc["id"], "cancelled")
        r1 = requests.post(f"{API}/{done['id']}/assign", json={"assigned_to": _email("e")}, timeout=TIMEOUT)
        assert r1.status_code == 200, r1.text
        assert r1.json()["status"] == "completed"
        r2 = rec.check(
            requests.post(f"{API}/{canc['id']}/assign", json={"assigned_to": _email("f")}, timeout=TIMEOUT), 200
        )
        assert r2.json()["status"] == "cancelled"
        assert r2.json()["assigned_to"] == _email("f")

    def test_assigned_task_filterable_in_list(self, tasks_factory, rec):
        """GET /tasks?assigned_to=<email> finds the newly assigned task."""
        task = tasks_factory()
        email = _email("filter")
        assert requests.post(f"{API}/{task['id']}/assign", json={"assigned_to": email}, timeout=TIMEOUT).status_code == 200
        body = rec.check(requests.get(API, params={"assigned_to": email}, timeout=TIMEOUT), 200).json()
        assert [t["id"] for t in body["tasks"]] == [task["id"]]


class TestAssignErrors:
    def _assert_code(self, resp, code):
        assert resp.json()["error"]["code"] == code, resp.text

    def test_assign_unknown_id_404(self, rec):
        missing = str(uuid.uuid4())
        resp = rec.check(
            requests.post(f"{API}/{missing}/assign", json={"assigned_to": _email("x")}, timeout=TIMEOUT), 404
        )
        self._assert_code(resp, "NOT_FOUND")
        assert count_log_lines(_notif(missing)) == 0

    def test_assign_missing_field_400(self, tasks_factory, rec):
        task = tasks_factory()
        resp = rec.check(requests.post(f"{API}/{task['id']}/assign", json={}, timeout=TIMEOUT), 400)
        self._assert_code(resp, "VALIDATION_ERROR")
        assert count_log_lines(_notif(task["id"])) == 0
        assert "assigned_to" not in requests.get(f"{API}/{task['id']}", timeout=TIMEOUT).json()

    def test_assign_empty_email_400(self, tasks_factory, rec):
        task = tasks_factory()
        resp = rec.check(requests.post(f"{API}/{task['id']}/assign", json={"assigned_to": ""}, timeout=TIMEOUT), 400)
        self._assert_code(resp, "VALIDATION_ERROR")
        assert count_log_lines(_notif(task["id"])) == 0

    def test_assign_invalid_email_400(self, tasks_factory, rec):
        task = tasks_factory()
        resp = rec.check(
            requests.post(f"{API}/{task['id']}/assign", json={"assigned_to": "not-an-email"}, timeout=TIMEOUT), 400
        )
        self._assert_code(resp, "VALIDATION_ERROR")
        assert count_log_lines(_notif(task["id"])) == 0
        assert "assigned_to" not in requests.get(f"{API}/{task['id']}", timeout=TIMEOUT).json()

    def test_assign_wrong_type_400(self, tasks_factory, rec):
        task = tasks_factory()
        resp = rec.check(requests.post(f"{API}/{task['id']}/assign", json={"assigned_to": 12345}, timeout=TIMEOUT), 400)
        self._assert_code(resp, "VALIDATION_ERROR")

    def test_assign_malformed_json_400(self, tasks_factory, rec):
        task = tasks_factory()
        resp = rec.check(
            requests.post(
                f"{API}/{task['id']}/assign",
                data='{"assigned_to": "a@b.com"',
                headers={"Content-Type": "application/json"},
                timeout=TIMEOUT,
            ),
            400,
        )
        self._assert_code(resp, "VALIDATION_ERROR")
        assert count_log_lines(_notif(task["id"])) == 0

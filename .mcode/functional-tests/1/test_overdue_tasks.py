"""GET /api/v1/tasks/overdue functional tests (milestone 1)."""
import requests

from conftest import API, TIMEOUT, fetch_all_overdue, future, past


def _ids(tasks):
    return [t["id"] for t in tasks]


class TestOverdueHappyPath:
    def test_overdue_filters_by_due_date_and_status(self, tasks_factory, rec):
        """Only past-due pending/in_progress/on_hold tasks are listed; terminal, future and undated are excluded."""
        pending = tasks_factory(due_date=past(1))
        in_prog = tasks_factory(due_date=past(2))
        tasks_factory.set_status(in_prog["id"], "in_progress")
        on_hold = tasks_factory(due_date=past(3))
        tasks_factory.set_status(on_hold["id"], "on_hold")
        done = tasks_factory(due_date=past(1))
        tasks_factory.set_status(done["id"], "completed")
        cancelled = tasks_factory(due_date=past(1))
        tasks_factory.set_status(cancelled["id"], "cancelled")
        fut = tasks_factory(due_date=future(1))
        undated = tasks_factory()

        resp = rec.check(requests.get(f"{API}/overdue", params={"page_size": 100}, timeout=TIMEOUT), 200)
        body = resp.json()
        assert set(body.keys()) >= {"tasks", "total_count"}
        _, all_tasks = fetch_all_overdue()
        ids = set(_ids(all_tasks))
        assert {pending["id"], in_prog["id"], on_hold["id"]} <= ids
        for excluded in (done, cancelled, fut, undated):
            assert excluded["id"] not in ids, f"{excluded['id']} should not be overdue"
        # every returned task genuinely qualifies
        for t in all_tasks:
            assert t.get("due_date"), t
            assert t["status"] in ("pending", "in_progress", "on_hold"), t

    def test_overdue_sorted_by_due_date_then_created_at(self, tasks_factory, rec):
        """Ordering: due_date ascending, ties broken by created_at ascending."""
        later = tasks_factory(due_date=past(5))
        earliest = tasks_factory(due_date="2000-03-04T10:00:00Z")
        tie_a = tasks_factory(due_date=past(7))
        tie_b = tasks_factory(due_date=past(7))
        resp = rec.check(requests.get(f"{API}/overdue", params={"page_size": 100}, timeout=TIMEOUT), 200)
        _, all_tasks = fetch_all_overdue()
        order = [i for i in _ids(all_tasks) if i in {later["id"], earliest["id"], tie_a["id"], tie_b["id"]}]
        assert order == [earliest["id"], later["id"], tie_a["id"], tie_b["id"]], order
        # whole list is non-decreasing by due_date
        dues = [t["due_date"] for t in all_tasks]
        assert dues == sorted(dues, key=lambda s: s), dues
        assert resp.json()["total_count"] == len(all_tasks)

    def test_overdue_route_not_captured_by_id(self, rec):
        """/overdue is a static route: never a NOT_FOUND from the /:id handler."""
        resp = rec.check(requests.get(f"{API}/overdue", timeout=TIMEOUT), 200)
        body = resp.json()
        assert "error" not in body
        assert "total_count" in body and "tasks" in body
        assert isinstance(body["total_count"], int)

    def test_overdue_reflects_status_and_due_date_changes(self, tasks_factory, rec):
        """Completing a task or moving its due_date into the future removes it from /overdue."""
        a = tasks_factory(due_date=past(2))
        b = tasks_factory(due_date=past(2))
        _, before = fetch_all_overdue()
        assert {a["id"], b["id"]} <= set(_ids(before))
        tasks_factory.set_status(a["id"], "completed")
        r = requests.put(f"{API}/{b['id']}", json={"due_date": future(2)}, timeout=TIMEOUT)
        assert r.status_code == 200, r.text
        rec.check(requests.get(f"{API}/overdue", params={"page_size": 100}, timeout=TIMEOUT), 200)
        _, after = fetch_all_overdue()
        assert a["id"] not in _ids(after)
        assert b["id"] not in _ids(after)
        # reopening the completed task brings it back
        tasks_factory.set_status(a["id"], "pending")
        _, again = fetch_all_overdue()
        assert a["id"] in _ids(again)


class TestOverduePagination:
    def test_overdue_page_token_chaining(self, tasks_factory, rec):
        """page_size=2 chains via offset next_page_token; last page omits it; each task appears once."""
        mine = [tasks_factory(due_date=past(6))["id"] for _ in range(5)]
        first = rec.check(requests.get(f"{API}/overdue", params={"page_size": 2}, timeout=TIMEOUT), 200).json()
        assert len(first["tasks"]) == 2
        assert first["next_page_token"] == "2"
        pages, all_tasks = fetch_all_overdue(page_size=2)
        total = pages[0]["total_count"]
        assert len(all_tasks) == total
        assert all(p["total_count"] == total for p in pages)
        assert "next_page_token" not in pages[-1]
        for i, p in enumerate(pages[:-1]):
            assert p["next_page_token"] == str(2 * (i + 1))
        ids = _ids(all_tasks)
        assert len(ids) == len(set(ids))
        assert set(mine) <= set(ids)

    def test_overdue_default_page_size_is_20(self, tasks_factory, rec):
        """Without page_size, at most 20 tasks are returned and next_page_token is '20'."""
        for _ in range(21):
            tasks_factory(due_date=past(8))
        body = rec.check(requests.get(f"{API}/overdue", timeout=TIMEOUT), 200).json()
        assert body["total_count"] >= 21
        assert len(body["tasks"]) == 20
        assert body["next_page_token"] == "20"

    def test_overdue_page_size_boundaries_accepted(self, tasks_factory, rec):
        """page_size=1 and page_size=100 are valid."""
        tasks_factory(due_date=past(1))
        tasks_factory(due_date=past(1))
        one = requests.get(f"{API}/overdue", params={"page_size": 1}, timeout=TIMEOUT)
        assert one.status_code == 200, one.text
        assert len(one.json()["tasks"]) == 1
        assert one.json()["next_page_token"] == "1"
        hundred = rec.check(requests.get(f"{API}/overdue", params={"page_size": 100}, timeout=TIMEOUT), 200)
        assert len(hundred.json()["tasks"]) == min(100, hundred.json()["total_count"])

    def test_overdue_token_past_end_returns_empty_page(self, tasks_factory, rec):
        """A page_token beyond total_count yields no tasks and no next_page_token."""
        tasks_factory(due_date=past(1))
        body = rec.check(
            requests.get(f"{API}/overdue", params={"page_token": "100000"}, timeout=TIMEOUT), 200
        ).json()
        assert not body.get("tasks")
        assert "next_page_token" not in body
        assert body["total_count"] >= 1


class TestOverdueValidation:
    def _assert_validation(self, resp):
        body = resp.json()
        assert body["error"]["code"] == "VALIDATION_ERROR", body

    def test_overdue_page_size_zero_rejected(self, rec):
        self._assert_validation(
            rec.check(requests.get(f"{API}/overdue", params={"page_size": 0}, timeout=TIMEOUT), 400)
        )

    def test_overdue_page_size_over_max_rejected(self, rec):
        self._assert_validation(
            rec.check(requests.get(f"{API}/overdue", params={"page_size": 101}, timeout=TIMEOUT), 400)
        )

    def test_overdue_page_size_negative_rejected(self, rec):
        self._assert_validation(
            rec.check(requests.get(f"{API}/overdue", params={"page_size": -5}, timeout=TIMEOUT), 400)
        )

    def test_overdue_page_size_non_numeric_rejected(self, rec):
        self._assert_validation(
            rec.check(requests.get(f"{API}/overdue", params={"page_size": "abc"}, timeout=TIMEOUT), 400)
        )

"""GET /api/v1/tasks pagination regression tests (shared helper refactor, milestone 1)."""
import uuid

import pytest
import requests

from conftest import API, RUN_ID, TIMEOUT


@pytest.fixture
def tagged_tasks(tasks_factory):
    tag = f"{RUN_ID}_{uuid.uuid4().hex[:6]}"

    def make(n):
        return [tasks_factory(tags=[tag])["id"] for _ in range(n)]

    make.tag = tag
    return make


class TestListPagination:
    def test_list_page_token_chaining(self, tagged_tasks, rec):
        """page_size=2 over 5 tasks: tokens '2','4', last page has 1 task and no next_page_token."""
        ids = tagged_tasks(5)
        q = {"tags": tagged_tasks.tag, "sort_order": "created_at_asc", "page_size": 2}
        p1 = rec.check(requests.get(API, params=q, timeout=TIMEOUT), 200).json()
        assert [t["id"] for t in p1["tasks"]] == ids[0:2]
        assert p1["next_page_token"] == "2" and p1["total_count"] == 5
        p2 = requests.get(API, params={**q, "page_token": "2"}, timeout=TIMEOUT).json()
        assert [t["id"] for t in p2["tasks"]] == ids[2:4]
        assert p2["next_page_token"] == "4" and p2["total_count"] == 5
        p3 = requests.get(API, params={**q, "page_token": "4"}, timeout=TIMEOUT).json()
        assert [t["id"] for t in p3["tasks"]] == ids[4:5]
        assert "next_page_token" not in p3 and p3["total_count"] == 5

    def test_list_exact_last_page_has_no_token(self, tagged_tasks, rec):
        """When page_size == total, no next_page_token is returned."""
        tagged_tasks(3)
        body = rec.check(
            requests.get(API, params={"tags": tagged_tasks.tag, "page_size": 3}, timeout=TIMEOUT), 200
        ).json()
        assert len(body["tasks"]) == 3 and body["total_count"] == 3
        assert "next_page_token" not in body

    def test_list_default_page_size_20(self, tagged_tasks, rec):
        tagged_tasks(21)
        body = rec.check(requests.get(API, params={"tags": tagged_tasks.tag}, timeout=TIMEOUT), 200).json()
        assert len(body["tasks"]) == 20
        assert body["next_page_token"] == "20"
        assert body["total_count"] == 21

    def test_list_invalid_token_starts_at_zero(self, tagged_tasks, rec):
        """A non-numeric page_token is ignored (offset 0), as before the refactor."""
        ids = tagged_tasks(3)
        q = {"tags": tagged_tasks.tag, "sort_order": "created_at_asc", "page_size": 2}
        body = rec.check(requests.get(API, params={**q, "page_token": "abc"}, timeout=TIMEOUT), 200).json()
        assert [t["id"] for t in body["tasks"]] == ids[0:2]
        assert body["next_page_token"] == "2"

    def test_list_token_beyond_total_empty(self, tagged_tasks, rec):
        tagged_tasks(2)
        body = rec.check(
            requests.get(API, params={"tags": tagged_tasks.tag, "page_token": "50"}, timeout=TIMEOUT), 200
        ).json()
        assert not body.get("tasks")
        assert "next_page_token" not in body
        assert body["total_count"] == 2

    def test_list_page_size_out_of_range_400(self, rec):
        r0 = requests.get(API, params={"page_size": 0}, timeout=TIMEOUT)
        assert r0.status_code == 400 and r0.json()["error"]["code"] == "VALIDATION_ERROR"
        r = rec.check(requests.get(API, params={"page_size": 101}, timeout=TIMEOUT), 400)
        assert r.json()["error"]["code"] == "VALIDATION_ERROR"

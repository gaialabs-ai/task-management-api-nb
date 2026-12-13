import os, uuid, pytest, requests

BASE = "http://localhost:%s" % os.environ.get("PORT", "8080")
T = BASE + "/api/v1/tasks"
UNKNOWN = "11111111-1111-4111-8111-111111111111"


def mk(**kw):
    body = {"title": "ftrun_" + uuid.uuid4().hex[:6]}
    body.update(kw)
    return requests.post(T, json=body, timeout=10)


@pytest.fixture
def task():
    r = mk(description="d", priority="high", tags=["a"])
    assert r.status_code == 201, r.text
    t = r.json()
    yield t
    requests.delete("%s/%s" % (T, t["id"]), timeout=10)


def is_val(r, field=None):
    assert r.status_code == 400, r.text
    e = r.json()["error"]
    assert e["code"] == "VALIDATION_ERROR"
    assert e["message"]
    if field:
        assert any(d["field"] == field for d in e["details"]), e
        for d in e["details"]:
            assert "rule" in d and "message" in d


class TestCrud:
    def test_create_get_update_status_delete(self):
        r = mk(description="x", priority="low", tags=["t1"])
        assert r.status_code == 201, r.text
        tid = r.json()["id"]
        assert requests.get("%s/%s" % (T, tid), timeout=10).status_code == 200
        r = requests.put("%s/%s" % (T, tid), json={"title": "new", "priority": "critical"}, timeout=10)
        assert r.status_code == 200 and r.json()["title"] == "new"
        r = requests.patch("%s/%s/status" % (T, tid), json={"status": "in_progress"}, timeout=10)
        assert r.status_code == 200 and r.json()["status"] == "in_progress"
        assert requests.delete("%s/%s" % (T, tid), timeout=10).status_code in (200, 204)
        assert requests.get("%s/%s" % (T, tid), timeout=10).status_code == 404

    def test_comments_flow(self, task):
        u = "%s/%s/comments" % (T, task["id"])
        r = requests.post(u, json={"author": "bob", "body": "hi"}, timeout=10)
        assert r.status_code == 201, r.text
        cid = r.json()["id"]
        r = requests.get(u, timeout=10)
        assert r.status_code == 200 and r.json()["total"] >= 1
        assert requests.delete("%s/%s" % (u, cid), timeout=10).status_code in (200, 204)

    def test_list_and_search_valid(self, task):
        r = requests.get(T, params={"status": "pending", "sort_order": "priority_desc", "page_size": 5}, timeout=10)
        assert r.status_code == 200
        r = requests.get(T + "/search", params={"q": "ftrun", "page_size": 5}, timeout=10)
        assert r.status_code == 200


class TestCreateValidation:
    def test_missing_title(self):
        is_val(requests.post(T, json={}, timeout=10), "title")

    def test_empty_title(self):
        is_val(mk(title=""), "title")

    def test_long_title(self):
        is_val(mk(title="a" * 201), "title")

    def test_bad_priority(self):
        is_val(mk(priority="urgent"), "priority")

    def test_long_description(self):
        is_val(mk(description="a" * 5001), "description")

    def test_too_many_tags(self):
        is_val(mk(tags=["t"] * 21))

    def test_long_tag(self):
        is_val(mk(tags=["a" * 51]))

    def test_wrong_type(self):
        is_val(mk(title=123))

    def test_malformed_json(self):
        r = requests.post(T, data="{bad", headers={"Content-Type": "application/json"}, timeout=10)
        is_val(r)

    def test_unknown_field(self):
        is_val(mk(bogus=1), "bogus")

    def test_bad_due_date(self):
        is_val(mk(due_date="notadate"))


class TestUpdateValidation:
    def test_bad_status(self, task):
        is_val(requests.put("%s/%s" % (T, task["id"]), json={"status": "nope"}, timeout=10), "status")

    def test_empty_title(self, task):
        is_val(requests.put("%s/%s" % (T, task["id"]), json={"title": ""}, timeout=10), "title")

    def test_unknown_field(self, task):
        is_val(requests.put("%s/%s" % (T, task["id"]), json={"zzz": 1}, timeout=10), "zzz")

    def test_unknown_id_404(self):
        r = requests.put("%s/%s" % (T, UNKNOWN), json={"title": "x"}, timeout=10)
        assert r.status_code == 404 and r.json()["error"]["code"] == "NOT_FOUND"


class TestStatusValidation:
    def test_bad_status(self, task):
        is_val(requests.patch("%s/%s/status" % (T, task["id"]), json={"status": "bad"}, timeout=10), "status")

    def test_missing_status(self, task):
        is_val(requests.patch("%s/%s/status" % (T, task["id"]), json={}, timeout=10), "status")

    def test_unknown_id(self):
        r = requests.patch("%s/%s/status" % (T, UNKNOWN), json={"status": "completed"}, timeout=10)
        assert r.status_code == 404


class TestQueryValidation:
    def test_bad_list_status(self):
        is_val(requests.get(T, params={"status": "bogus"}, timeout=10), "status")

    def test_bad_sort_order(self):
        is_val(requests.get(T, params={"sort_order": "sideways"}, timeout=10), "sort_order")

    @pytest.mark.parametrize("ps", ["0", "101", "-1", "abc"])
    def test_bad_page_size(self, ps):
        is_val(requests.get(T, params={"page_size": ps}, timeout=10))

    def test_search_missing_q(self):
        is_val(requests.get(T + "/search", timeout=10), "q")

    @pytest.mark.parametrize("ps", ["0", "101"])
    def test_search_bad_page_size(self, ps):
        is_val(requests.get(T + "/search", params={"q": "a", "page_size": ps}, timeout=10), "page_size")

    def test_search_long_q(self):
        is_val(requests.get(T + "/search", params={"q": "a" * 201}, timeout=10), "q")


class TestPathIds:
    @pytest.mark.parametrize("method,suffix,body", [
        ("GET", "", None), ("PUT", "", {"title": "x"}), ("DELETE", "", None),
        ("PATCH", "/status", {"status": "completed"}),
        ("GET", "/comments", None), ("POST", "/comments", {"author": "a", "body": "b"}),
        ("DELETE", "/comments/" + UNKNOWN, None),
    ])
    def test_malformed_id_400(self, method, suffix, body):
        r = requests.request(method, "%s/not-a-uuid%s" % (T, suffix), json=body, timeout=10)
        is_val(r, "id")

    def test_malformed_comment_id(self, task):
        r = requests.delete("%s/%s/comments/zzz" % (T, task["id"]), timeout=10)
        is_val(r, "commentId")

    @pytest.mark.parametrize("method,suffix,body", [
        ("GET", "", None), ("DELETE", "", None), ("GET", "/comments", None),
        ("POST", "/comments", {"author": "a", "body": "b"}),
    ])
    def test_unknown_id_404(self, method, suffix, body):
        r = requests.request(method, "%s/%s%s" % (T, UNKNOWN, suffix), json=body, timeout=10)
        assert r.status_code == 404, r.text
        assert r.json()["error"]["code"] == "NOT_FOUND"

    def test_unknown_comment_404(self, task):
        r = requests.delete("%s/%s/comments/%s" % (T, task["id"], UNKNOWN), timeout=10)
        assert r.status_code == 404


class TestComments:
    def test_missing_fields(self, task):
        u = "%s/%s/comments" % (T, task["id"])
        is_val(requests.post(u, json={}, timeout=10), "author")

    def test_long_body(self, task):
        u = "%s/%s/comments" % (T, task["id"])
        is_val(requests.post(u, json={"author": "a", "body": "x" * 5001}, timeout=10), "body")

    def test_long_author(self, task):
        u = "%s/%s/comments" % (T, task["id"])
        is_val(requests.post(u, json={"author": "a" * 101, "body": "x"}, timeout=10), "author")

    def test_unknown_field(self, task):
        u = "%s/%s/comments" % (T, task["id"])
        is_val(requests.post(u, json={"author": "a", "body": "x", "z": 1}, timeout=10), "z")


class TestBodySize:
    def test_over_1mib_413(self):
        r = requests.post(T, data='{"title":"a","description":"' + "x" * (1 << 20 + 0) + '"}',
                          headers={"Content-Type": "application/json"}, timeout=20)
        assert r.status_code == 413, r.text[:200]
        assert r.json()["error"]["code"] == "PAYLOAD_TOO_LARGE"

    def test_over_1mib_413_comment(self, task):
        r = requests.post("%s/%s/comments" % (T, task["id"]),
                          data='{"author":"a","body":"' + "x" * (2 << 20) + '"}',
                          headers={"Content-Type": "application/json"}, timeout=20)
        assert r.status_code == 413

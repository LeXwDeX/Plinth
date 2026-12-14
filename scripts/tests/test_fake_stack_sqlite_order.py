#!/usr/bin/env python3
"""The SQLite readers of smoke-fake-stack.py order rows by insertion (rowid), not by time text (#1093, #1173).

Offline, no stack: the readers open `<work>/<stack>/app.db` read-only, so a synthetic database with the same tables
and columns is enough. The server stores these times as RFC3339Nano text with the trailing fractional zeros trimmed
(`formatTime`; only `formatTaskTime` is fixed-width), so "…52.588Z" (588000 µs) sorts AFTER "…52.5881Z" (588100 µs) and "…52Z" sorts after "…52.5Z".
A reader that orders by created_at/updated_at text then picks the earlier turn as the newest one when several turns of
one session land inside the same second. These tests build exactly that and need the reader to follow the insertion
order.
"""
import importlib.util
import json
import os
import sqlite3
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True

SCRIPTS = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
spec = importlib.util.spec_from_file_location("fakestack_order", os.path.join(SCRIPTS, "smoke", "smoke-fake-stack.py"))
fs = importlib.util.module_from_spec(spec)
spec.loader.exec_module(fs)

# Insertion order is the real time order; the text order is the reverse of it (trailing zeros trimmed).
TIMES = ["2026-12-11T10:00:52.588Z", "2026-12-11T10:00:52.5881Z", "2026-12-11T10:00:52.5882Z"]
# Also a real time order (52.0 < 52.5 < 52.50001 s) whose text order is exactly the reverse.
TIMES_REVERSED = ["2026-12-11T10:00:52Z", "2026-12-11T10:00:52.5Z", "2026-12-11T10:00:52.50001Z"]
SESSION = "session-1"


def checkpoint(*contents):
    return json.dumps({"completed": [{"Role": "tool", "Content": content} for content in contents]})


class SyntheticStack(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.work = self.tmp.name
        os.makedirs(os.path.join(self.work, "main"))
        self.db = sqlite3.connect(os.path.join(self.work, "main", "app.db"))
        self.db.executescript(
            "CREATE TABLE go_chat_turns (assistant_message_id TEXT PRIMARY KEY, session_id TEXT NOT NULL,"
            " checkpoint_json TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);"
            "CREATE TABLE generation_prepared_inputs (id TEXT PRIMARY KEY, session_id TEXT NOT NULL DEFAULT '',"
            " payload_json TEXT NOT NULL, created_at TEXT NOT NULL);"
            "CREATE TABLE processing_plans (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, state TEXT NOT NULL,"
            " failure TEXT, steps_json TEXT NOT NULL, version INTEGER, origin TEXT, source_task_id TEXT,"
            " approved_credits INTEGER, created_at TEXT NOT NULL);")
        self.addCleanup(self.db.close)

    def add_turns(self, times, session=SESSION):
        """One turn per time, inserted in the order given: turn `n` says `answer-n`."""
        for number, stamp in enumerate(times, 1):
            self.db.execute("INSERT INTO go_chat_turns VALUES (?,?,?,?,?)",
                            (f"turn-{session}-{number}", session, checkpoint(f"answer-{number}"), stamp, stamp))
        self.db.commit()

    def add_inputs(self, times, session=SESSION):
        for number, stamp in enumerate(times, 1):
            # ids sort the other way round than the insertion order, as random ids may.
            self.db.execute("INSERT INTO generation_prepared_inputs VALUES (?,?,?,?)",
                            (f"input-{session}-{9 - number}", session, json.dumps({"n": number}), stamp))
        self.db.commit()


class CheckpointReaderTests(SyntheticStack):
    def test_the_text_order_of_the_fixture_is_not_the_time_order(self):
        # The fixture only means something while text order and insertion order disagree.
        self.assertNotEqual(sorted(TIMES), TIMES)
        self.assertNotEqual(sorted(TIMES_REVERSED), TIMES_REVERSED)
        self.assertEqual(sorted(TIMES_REVERSED, reverse=True), TIMES_REVERSED)

    def test_the_newest_turn_is_the_last_inserted_one(self):
        for times in (TIMES, TIMES_REVERSED):
            with self.subTest(times=times):
                self.db.execute("DELETE FROM go_chat_turns")
                self.add_turns(times)
                self.assertEqual(fs._checkpoint_completed_contents(self.work, "main", SESSION), ["answer-3"])
                self.assertEqual(fs._work_ledger_checkpoint(self.work, SESSION)["completed"][0]["Content"], "answer-3")

    def test_the_image_refusal_reader_follows_the_newest_turn(self):
        self.db.execute("INSERT INTO go_chat_turns VALUES (?,?,?,?,?)",
                        ("turn-1", SESSION, checkpoint("不适合作为 3D 源：旧一轮"), TIMES[0], TIMES[0]))
        self.db.execute("INSERT INTO go_chat_turns VALUES (?,?,?,?,?)",
                        ("turn-2", SESSION, checkpoint("没有拒绝"), TIMES[1], TIMES[1]))
        self.db.commit()
        # The refusal belongs to the earlier turn; the newest turn carries none.
        self.assertEqual(fs._image_self_check_refusal(self.work, SESSION), "")

    def test_the_other_sessions_turns_do_not_leak_in(self):
        self.add_turns(TIMES, session="other")
        self.add_turns(TIMES[:2])
        self.assertEqual(fs._checkpoint_completed_contents(self.work, "main", SESSION), ["answer-2"])

    def test_the_tool_message_reader_is_oldest_first(self):
        self.db.execute("DELETE FROM go_chat_turns")
        for number, stamp in enumerate(TIMES, 1):
            body = {"assistant": {"ToolCalls": [{"ID": f"c{number}", "Name": "tool"}]},
                    "completed": [{"Role": "tool", "ToolCallID": f"c{number}", "Content": f"answer-{number}"}]}
            self.db.execute("INSERT INTO go_chat_turns VALUES (?,?,?,?,?)",
                            (f"turn-{number}", SESSION, json.dumps(body), stamp, stamp))
        self.db.commit()
        self.assertEqual(fs._tool_message_contents(self.work, "main", SESSION, "tool"),
                         ["answer-1", "answer-2", "answer-3"])


class PreparedInputReaderTests(SyntheticStack):
    def test_the_latest_input_is_the_last_inserted_one(self):
        for times in (TIMES, TIMES_REVERSED):
            with self.subTest(times=times):
                self.db.execute("DELETE FROM generation_prepared_inputs")
                self.add_inputs(times)
                self.assertEqual(fs._latest_prepared_input(self.work, "main", SESSION), {"n": 3})
                self.assertEqual([item["n"] for item in fs._prepared_inputs(self.work, "main", SESSION)], [1, 2, 3])

    def test_the_prompt_search_prefers_the_newest_input(self):
        for number, stamp in enumerate(TIMES, 1):
            payload = {"normalized_input": {"prompt": f"needle round {number}"}}
            self.db.execute("INSERT INTO generation_prepared_inputs VALUES (?,?,?,?)",
                            (f"input-{9 - number}", SESSION, json.dumps(payload), stamp))
        self.db.commit()
        self.assertEqual(fs._prepared_prompt(self.work, "main", SESSION, "needle"), "needle round 3")

    def test_an_empty_session_has_no_input(self):
        self.assertEqual(fs._latest_prepared_input(self.work, "main", "nobody"), {})


class ProcessingPlanReaderTests(SyntheticStack):
    def test_the_newest_plan_comes_first(self):
        for number, stamp in enumerate(TIMES, 1):
            self.db.execute("INSERT INTO processing_plans VALUES (?,?,?,?,?,?,?,?,?,?)",
                            (f"plan-{9 - number}", SESSION, "PENDING", "", "[]", 1, "agent", "task", 0, stamp))
        self.db.commit()
        plans = fs._processing_plans(self.work, "main", SESSION)
        self.assertEqual([plan["id"] for plan in plans], ["plan-6", "plan-7", "plan-8"])


if __name__ == "__main__":
    unittest.main()

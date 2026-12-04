#!/usr/bin/env python3
"""The #246 self-check limit assertions of smoke-fake-stack.py read the Schema (#632).

The refusal receipt follows the session language, so the smoke reads the declared
sentence from the Catalog instead of a literal, and a refusal with other text
must not pass. Offline: no stack, no network.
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
spec = importlib.util.spec_from_file_location("fakestack", os.path.join(SCRIPTS, "smoke", "smoke-fake-stack.py"))
fs = importlib.util.module_from_spec(spec)
spec.loader.exec_module(fs)

CATALOG = os.path.join(fs.REPO, "internal", "catalog", "default_catalog.json")


def work_with_receipt(directory, session, content):
    os.makedirs(os.path.join(directory, "self-check"))
    db = sqlite3.connect(os.path.join(directory, "self-check", "app.db"))
    db.execute("CREATE TABLE go_chat_turns (session_id TEXT, updated_at INTEGER, checkpoint_json TEXT)")
    db.execute("INSERT INTO go_chat_turns VALUES (?, 1, ?)",
               (session, json.dumps({"completed": [{"content": content}]})))
    db.commit()
    db.close()


class SelfCheckLimitText(unittest.TestCase):
    def test_declared_texts_cover_the_default_and_the_english_bundle(self):
        declared = fs._self_check_limit_texts(CATALOG)
        with open(CATALOG, encoding="utf-8") as handle:
            application = json.load(handle)["application"]
        self.assertIn(application["chat"]["self_check"]["texts"]["limit_reached"], declared)
        self.assertTrue(any(text.startswith("The self-check limit declared") for text in declared), declared)
        self.assertTrue(any("自检上限" in text for text in declared), declared)

    def test_a_receipt_with_a_declared_sentence_is_found_in_either_language(self):
        for text in fs._self_check_limit_texts(CATALOG):
            with tempfile.TemporaryDirectory() as directory:
                work_with_receipt(directory, "s1", text)
                found = fs._self_check_limit_refusal_texts(directory, "s1", fs._self_check_limit_texts(CATALOG), seconds=1)
                self.assertEqual(found, [text])

    def test_an_earlier_refusal_in_the_same_session_does_not_satisfy_a_later_check(self):
        declared = fs._self_check_limit_texts(CATALOG)
        with tempfile.TemporaryDirectory() as directory:
            work_with_receipt(directory, "s1", declared[0])
            before = len(fs._self_check_limit_refusals_now(directory, "s1", declared))
            self.assertEqual(before, 1)
            self.assertEqual(fs._self_check_limit_refusal_texts(directory, "s1", declared, seconds=1, before=before), [])
            db = sqlite3.connect(os.path.join(directory, "self-check", "app.db"))
            db.execute("INSERT INTO go_chat_turns VALUES (?, 2, ?)",
                       ("s1", json.dumps({"completed": [{"content": declared[0]}]})))
            db.commit()
            db.close()
            found = fs._self_check_limit_refusal_texts(directory, "s1", declared, seconds=1, before=before)
            self.assertEqual(len(found), 2)

    def test_a_refusal_for_another_reason_is_not_found(self):
        with tempfile.TemporaryDirectory() as directory:
            work_with_receipt(directory, "s1", "未知的自检状态 foo。可用：passed。")
            found = fs._self_check_limit_refusal_texts(directory, "s1", fs._self_check_limit_texts(CATALOG), seconds=1)
            self.assertEqual(found, [])


if __name__ == "__main__":
    unittest.main()

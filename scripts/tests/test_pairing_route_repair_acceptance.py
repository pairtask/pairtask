"""The image smoke must follow a repair's own pending and installed ledger row."""

from pathlib import Path
import runpy
import unittest


ROOT = Path(__file__).resolve().parents[2]
ROUTE = runpy.run_path(str(ROOT / "scripts/sandbox-pairing-route.py"))
KEY = "sha256:" + "a" * 64
OPERATION = "repair-operation"


def request(state, **fields):
    return {"requests": [{"identity_key": KEY, "state": state, **fields}]}


class RepairRouteAcceptanceTests(unittest.TestCase):
    def test_new_code_request_must_be_pending(self):
        ROUTE["require_pending_request"](request("pending_acceptance"), KEY, "fixture")

    def test_historical_accepted_mirror_does_not_pass_for_new_repair(self):
        with self.assertRaises(ValueError):
            ROUTE["require_pending_request"](request("accepted", kind="repair", operation_id=OPERATION),
                                             KEY, "fixture", OPERATION)

    def test_repair_lists_exact_durable_inviter_operation(self):
        ROUTE["require_pending_request"](request("pending_acceptance", kind="repair", operation_id=OPERATION),
                                         KEY, "fixture", OPERATION)
        for fields in ({"kind": "repair", "operation_id": "older-operation"},
                       {"kind": "first", "operation_id": OPERATION}):
            with self.subTest(fields=fields), self.assertRaises(ValueError):
                ROUTE["require_pending_request"](request("pending_acceptance", **fields),
                                                 KEY, "fixture", OPERATION)

    def test_exact_installed_candidate_must_have_decision_delivery_and_epoch(self):
        row = (KEY, "installed", "accepted", "delivered", "installed", 3)
        self.assertEqual(ROUTE["require_installed"](row, KEY, "fixture"), 3)
        for index, wrong in ((0, "other"), (1, "retired"), (2, "pending"),
                             (3, None), (4, None), (5, 0)):
            changed = list(row)
            changed[index] = wrong
            with self.subTest(field=index), self.assertRaises(ValueError):
                ROUTE["require_installed"](changed, KEY, "fixture")

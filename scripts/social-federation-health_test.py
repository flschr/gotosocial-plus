from contextlib import redirect_stdout
from io import StringIO
import json
from pathlib import Path
import runpy
import unittest
from unittest.mock import patch


monitor = runpy.run_path(str(Path(__file__).with_name("social-federation-health")))
assess = monitor["assess"]
main = monitor["main"]
NOW = 1_800_000_000


def outcome(age, code, host="mastodon.social", method="GET", signed=True, remote_id="",
            path="/private/path?test=secret"):
    public_key = " pubKeyID=https://social.example/users/test/main-key" if signed else ""
    correlation = f" remoteRequestID={remote_id}" if remote_id else ""
    return json.dumps({
        "__REALTIME_TIMESTAMP": str((NOW - age) * 1_000_000),
        "MESSAGE": (
            f"func=httpclient.(*Client).DoOnce level=INFO method={method} "
            f"url=https://{host}{path}{public_key} peerIPVersion=6"
            f'{correlation} msg="{code} fixture"'
        ),
    })


def deletion(age, actor, message="finished account delete"):
    return json.dumps({
        "__REALTIME_TIMESTAMP": str((NOW - age) * 1_000_000),
        "MESSAGE": (
            "func=account.(*Processor).Delete.func1 level=INFO "
            f'uri=https://mastodon.nu{actor} origin=test msg="{message}"'
        ),
    })


class FederationMonitorTest(unittest.TestCase):
    def test_collection_forbiddens_need_recent_completed_delete_of_same_actor(self):
        for variant in ("confirmed", "missing", "other actor", "too old", "failed", "after",
                        "other status", "other method"):
            with self.subTest(variant=variant):
                events = []
                # The 22:30:59 and 22:38:00 bursts fall on opposite sides of the 22:35 boundary.
                for age, actor in ((1141, "/ap/users/100"), (720, "/ap/users/200")):
                    if variant == "too old":
                        events.append(deletion(age + 6, actor))
                    code = 401 if variant == "other status" else 403
                    method = "POST" if variant == "other method" else "GET"
                    events.extend(outcome(age, 200, host="mastodon.nu", path=path, method=method)
                                  for path in (actor + "#rsa-test", actor, "/.well-known/webfinger"))
                    if variant not in ("missing", "too old", "after"):
                        events.append(deletion(
                            age, actor + "0" if variant == "other actor" else actor,
                            "fatal error during account delete" if variant == "failed"
                            else "finished account delete",
                        ))
                    for suffix in ("/collections/featured", "/followers", "/following", "/outbox"):
                        events.append(outcome(age, code, host="mastodon.nu", path=actor + suffix,
                                              method=method, remote_id="remote-123"))
                    if variant == "after":
                        events.append(deletion(age - 1, actor))
                expected = [] if variant == "confirmed" else [
                    f"mastodon.nu {method}: 8/14 failed; HTTP {code}; IPv6=8; remote request ID remote-123"
                ]
                self.assertEqual(expected, assess(events, NOW))

    def test_sustained_failure_groups_host_and_method(self):
        events = [outcome(age, 403, remote_id="remote-123") for age in (1000, 1100, 1200, 50, 100, 150)]
        events.extend(outcome(i, 200, method="POST") for i in range(10))
        events.extend(outcome(i, 200, host="healthy.example") for i in range(10))
        self.assertEqual(
            ["mastodon.social GET: 6/6 failed; HTTP 403; IPv6=6; remote request ID remote-123"],
            assess(events, NOW),
        )

    def test_single_window_or_low_failure_rate_does_not_alert(self):
        first = [outcome(i, 403) for i in range(10)]
        second = [outcome(i, 403) for i in range(950, 953)]
        self.assertEqual([], assess(first, NOW))
        self.assertEqual([], assess(first + second + [outcome(i, 200) for i in range(960, 980)], NOW))

    def test_preview_gone_and_out_of_window_events_are_ignored(self):
        events = [
            outcome(age, code, signed=signed)
            for age in (0, 5, 10, 1000, 1005, 1010)
            for code, signed in ((403, False), (404, True), (410, True))
        ]
        events.extend(outcome(age, 403) for age in (1800, 1850, 1900, -1))
        self.assertEqual([], assess(events + ["malformed journal entry"], NOW))

    def test_local_mode_uses_custom_unit_and_never_calls_report(self):
        events = [outcome(age, 403) for age in (1000, 1100, 1200, 50, 100, 150)]
        for entries, expected_status in (([], 0), (events, 1)):
            with self.subTest(expected_status=expected_status):
                with (
                    patch("sys.argv", ["social-federation-health", "--local", "--unit", "custom-gts.service"]),
                    patch.dict("os.environ", {"HC_FEDERATION_URL": "https://hc-ping.com/test"}),
                    patch("time.time", return_value=NOW),
                    patch("subprocess.Popen") as popen,
                    patch.dict(main.__globals__, {"report": self.fail}),
                    redirect_stdout(StringIO()) as output,
                ):
                    journal = popen.return_value.__enter__.return_value
                    journal.stdout = entries
                    journal.wait.return_value = 0
                    self.assertEqual(main(), expected_status)
                    self.assertIn("--unit=custom-gts.service", popen.call_args.args[0])
                    self.assertIn("6/6 failed" if expected_status else "no sustained failures", output.getvalue())


if __name__ == "__main__":
    unittest.main()

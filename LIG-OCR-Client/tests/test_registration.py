import importlib.util
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

CLIENT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(CLIENT))
spec = importlib.util.spec_from_file_location("registration", CLIENT / "registration.py")
registration = importlib.util.module_from_spec(spec)
spec.loader.exec_module(registration)
from certificates import create


class RegistrationTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.state = Path(self.temp.name)
        self.fingerprint = create(self.state, "192.168.10.25")
        self.ca = self.state / "server-ca.crt"
        self.ca.write_text("verified server CA", encoding="ascii")

    def tearDown(self):
        self.temp.cleanup()

    def register(self, **changes):
        args = {"server_url": "https://ragflow.mits3.internal", "client_ip": "192.168.10.25",
                "engine": "deepdoc", "directory": self.state, "ca_file": self.ca, "api_key": "personal-key"}
        args.update(changes)
        return registration.register(**args)

    def test_verified_request_and_matching_fingerprint(self):
        with patch.object(registration.requests, "Session") as factory:
            session = factory.return_value.__enter__.return_value
            session.headers = {}
            session.post.return_value.status_code = 200
            session.post.return_value.json.return_value = {"code": 0, "data": {"certificate_sha256": self.fingerprint}}
            self.assertEqual(self.register(), self.fingerprint)
            self.assertFalse(session.trust_env)
            self.assertEqual(session.headers["Authorization"], "Bearer personal-key")
            call = session.post.call_args
            self.assertFalse(call.kwargs["allow_redirects"])
            self.assertEqual(call.kwargs["verify"], str(self.ca))
            self.assertEqual(call.kwargs["json"]["url"], "https://192.168.10.25:42320")
            self.assertNotIn("PRIVATE KEY", call.kwargs["json"]["certificate"])
            self.assertNotIn("api_key", call.kwargs["json"])

    def test_untrusted_inputs_never_reach_network(self):
        for changes in (
            {"server_url": "http://server"}, {"server_url": "https://user:secret@server"},
            {"server_url": "https://server/evil"}, {"server_url": "https://server?evil=1"},
            {"client_ip": "127.0.0.1"}, {"client_ip": "0.0.0.0"}, {"client_ip": "8.8.8.8"},
            {"client_ip": "169.254.1.2"}, {"engine": "server"}, {"api_key": "bad\nkey"},
            {"ca_file": self.state / "missing"}, {"client_ip": "192.168.10.26"},
        ):
            with self.subTest(changes=changes), patch.object(registration.requests, "Session") as factory:
                with self.assertRaises((ValueError, OSError)):
                    self.register(**changes)
                factory.assert_not_called()

    def test_redirect_rejection_and_no_raw_error_disclosure(self):
        with patch.object(registration.requests, "Session") as factory:
            session = factory.return_value.__enter__.return_value
            session.post.return_value.status_code = 302
            session.post.return_value.text = "private credentials"
            with self.assertRaisesRegex(ValueError, "HTTP 302") as error:
                self.register()
            self.assertNotIn("private credentials", str(error.exception))

    def test_mismatched_or_rejected_registration_is_not_reported_successful(self):
        for payload in ({"code": 101}, {"code": 0, "data": {"certificate_sha256": "other"}}):
            with self.subTest(payload=payload), patch.object(registration.requests, "Session") as factory:
                session = factory.return_value.__enter__.return_value
                session.post.return_value.status_code = 200
                session.post.return_value.json.return_value = payload
                with self.assertRaises(ValueError):
                    self.register()


if __name__ == "__main__":
    unittest.main()

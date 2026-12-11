"""Drift test of scripts/smoke/check-provider-keys.sh against the built-in Catalog (#1132).

The check keeps its own copy of what the product calls: for each image connection the key variable, the base URL variable
and its default, the endpoint of the first Offering and the header that carries the key. This test reads the same facts
from internal/catalog/default_catalog.json and compares them with the script's CONNECTIONS, so a Catalog change to an
endpoint, a header or a variable name fails here and not as a probe-inconclusive in the release run.

Offline: no host, no gateway, no key; only two committed files are read.
"""
import json
from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts/smoke/check-provider-keys.sh"
CATALOG = ROOT / "internal/catalog/default_catalog.json"
# The connections the script is written for (Catalog provider_connections ids); the test names them so that dropping
# one from the script is a visible change, not a silent pass.
EXPECTED = {"gemini-native": "GEMINI_API_KEY", "openai-images": "OPENAI_API_KEY"}
FIELDS = ("key", "base", "default", "endpoint", "header")


def script_connections():
    """The CONNECTIONS array of the script as a list of dicts: "<key>|<base>|<default base URL>|<endpoint>|<header>"."""
    text = SCRIPT.read_text(encoding="utf-8")
    block = re.search(r"^CONNECTIONS=\((.*?)\)\s*$", text, re.M | re.S)
    if not block:
        raise AssertionError("check-provider-keys.sh has no CONNECTIONS array")
    items = re.findall(r'"([^"]*)"', block[1])
    return [dict(zip(FIELDS, item.split("|"))) for item in items]


def catalog_expectation(catalog, connection_id):
    """What the Catalog says for one connection: the variables, the default base URL, the first Offering's endpoint and the
    key header ("<name>: <prefix>"), read the way the product reads them (httpjson: an Offering without auth_header sends
    "Authorization: Bearer <key>")."""
    runtime = catalog["application"]["runtime"]
    connection = next(item for item in runtime["provider_connections"] if item["id"] == connection_id)
    settings = runtime["configuration"]["settings"]

    def variable(setting):
        return settings[setting]["environment"][0]["name"]

    offering = next(item for item in catalog["offerings"] if item["adapter_key"] == connection["adapter_key"])
    options = offering["provider_options"]
    name = options.get("auth_header") or "Authorization"
    prefix = options.get("auth_prefix", "") if options.get("auth_header") else "Bearer "
    return {"key": variable(connection["api_key_setting"]), "base": variable(connection["base_url_setting"]),
            "default": settings[connection["base_url_setting"]].get("default", ""),
            "endpoint": options["endpoint"], "header": f"{name}: {prefix}", "offering": offering["id"]}


def mismatches(script, catalog):
    """Readable differences between the script's connections and the Catalog, empty when they agree."""
    found = []
    for connection_id, key in EXPECTED.items():
        entry = next((item for item in script if item["key"] == key), None)
        if entry is None:
            found.append(f"{connection_id}: no CONNECTIONS entry for {key}")
            continue
        expected = catalog_expectation(catalog, connection_id)
        for field in FIELDS:
            if entry[field] != expected[field]:
                found.append(f"{connection_id}: {field} is {entry[field]!r} in check-provider-keys.sh, "
                             f"{expected[field]!r} in the Catalog (first Offering {expected['offering']})")
    return found


class ProviderKeysCatalogDriftTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.catalog = json.loads(CATALOG.read_text(encoding="utf-8"))
        cls.script = script_connections()

    def test_the_script_covers_exactly_the_expected_connections(self):
        self.assertEqual(sorted(item["key"] for item in self.script), sorted(EXPECTED.values()))

    def test_each_script_connection_matches_the_catalog(self):
        self.assertEqual(mismatches(self.script, self.catalog), [],
                         "update the CONNECTIONS array of scripts/smoke/check-provider-keys.sh (or the Catalog)")

    def test_a_connection_keeps_one_key_header_across_its_offerings(self):
        # The script probes the first Offering; the other Offerings of the connection (OpenAI edits) may use another
        # endpoint but must send the key the same way, so the probe of the first stands for the connection's auth.
        for connection_id in EXPECTED:
            with self.subTest(connection=connection_id):
                adapter = next(item["adapter_key"] for item in self.catalog["application"]["runtime"]["provider_connections"]
                               if item["id"] == connection_id)
                offerings = [item for item in self.catalog["offerings"] if item["adapter_key"] == adapter]
                self.assertTrue(offerings)
                headers = {(item["provider_options"].get("auth_header"), item["provider_options"].get("auth_prefix"))
                           for item in offerings}
                self.assertEqual(len(headers), 1, f"{connection_id} Offerings disagree on the key header: {headers}")

    def test_a_catalog_change_to_an_endpoint_a_header_or_a_variable_is_reported(self):
        def changed(edit):
            catalog = json.loads(json.dumps(self.catalog))
            edit(catalog)
            return mismatches(self.script, catalog)

        def first_offering(catalog, adapter):
            return next(item for item in catalog["offerings"] if item["adapter_key"] == adapter)

        def endpoint(catalog):
            first_offering(catalog, "gemini-generate-content.v1beta")["provider_options"]["endpoint"] += "-next"

        def header(catalog):
            first_offering(catalog, "gemini-generate-content.v1beta")["provider_options"]["auth_header"] = "Authorization"

        def bearer(catalog):
            first_offering(catalog, "openai-images.v1")["provider_options"]["auth_header"] = "x-api-key"

        def variable(catalog):
            catalog["application"]["runtime"]["configuration"]["settings"]["gemini_native_base_url"][
                "environment"][0]["name"] = "GEMINI_GATEWAY_URL"

        def default(catalog):
            catalog["application"]["runtime"]["configuration"]["settings"]["openai_base_url"]["default"] = "https://example.invalid/v1"

        for name, edit, field in (("endpoint", endpoint, "endpoint"), ("header", header, "header"),
                                  ("openai header", bearer, "header"), ("variable", variable, "base"),
                                  ("default URL", default, "default")):
            with self.subTest(change=name):
                found = changed(edit)
                self.assertTrue(any(f"{field} is" in line for line in found), found)
        self.assertEqual(mismatches(self.script, self.catalog), [])


if __name__ == "__main__":
    unittest.main()

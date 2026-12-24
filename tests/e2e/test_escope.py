import json
import os
import re
import select
import subprocess
import tempfile
import time
import unittest
import uuid
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager, suppress
from pathlib import Path
from urllib.error import HTTPError
from urllib.parse import parse_qs, urlparse
from urllib.request import Request, urlopen

from playwright.sync_api import expect, sync_playwright

from cli_cases import CommandCases
from dashboard_cases import DashboardCases
from scripts.sample_traffic import CATALOG, EXAMPLE, IMAGES, document

ROOT = Path(__file__).resolve().parents[2]
BINARY = ROOT / "escope"
ARTIFACTS = ROOT / "build/e2e"
CLUSTERS = {"catalog": "Product catalog", "events": "Event search"}
QUERY_INDEX = "queries-v1"
SEARCH_TERMS = ("private-east", "private-west")
TIMEOUT = 20
SEARCH_TIMEOUT = 90


def request(host, path, method="GET", body=None):
    data = json.dumps(body).encode() if body is not None else None
    req = Request(host + path, data, {"Content-Type": "application/json"}, method=method)
    try:
        with urlopen(req, timeout=SEARCH_TIMEOUT + TIMEOUT) as response:
            return json.load(response)
    except HTTPError as error:
        raise AssertionError(f"{method} {path} failed: {error.read().decode()}") from error


def wait_until(predicate, description):
    deadline = time.monotonic() + TIMEOUT
    while not predicate():
        if time.monotonic() >= deadline:
            raise AssertionError(f"Timed out waiting for {description}")
        time.sleep(0.2)


@contextmanager
def active_searches(primary, secondary):
    path = "/" + QUERY_INDEX
    request(primary, path + "?wait_for_active_shards=all", "PUT", {
        "settings": {"number_of_shards": 1, "number_of_replicas": 1, "refresh_interval": "10m"},
        "mappings": {"properties": {"message": {"type": "text"}, "@timestamp": {"type": "date"}}},
    })
    write = request(primary, path + "/_doc/1?refresh=false", "PUT", {"message": "example"})
    checkpoint = write["_seq_no"]
    search = path + f"/_fleet/_fleet_search?wait_for_checkpoints={checkpoint}&wait_for_checkpoints_timeout={SEARCH_TIMEOUT}s"
    with ThreadPoolExecutor(max_workers=2) as pool:
        pending = []
        for host, term, field, period in (
            (primary, SEARCH_TERMS[0], "region", "now-1h"),
            (secondary, SEARCH_TERMS[1], "service", "now-1d"),
        ):
            query = {"query": {"bool": {
                "must": {"match": {"message": term}},
                "filter": [{"exists": {"field": field}}, {"range": {"@timestamp": {"gte": period}}}],
            }}}
            pending.append(pool.submit(request, host, search, "POST", query))

        def visible():
            for future in pending:
                if future.done():
                    raise AssertionError(f"Search finished before refresh: {future.result()}")
            tasks = request(primary, "/_cat/tasks?detailed=true&format=json&h=action,description")
            return sum(task["action"] == "indices:data/read/search" and QUERY_INDEX in task["description"]
                       for task in tasks) == len(pending)

        try:
            wait_until(visible, "both searches in the task list")
            yield
        finally:
            request(primary, path + "/_refresh", "POST")
        for future in pending:
            result = future.result()
            if result["timed_out"] or result["_shards"]["failed"]:
                raise AssertionError(result)


def seed_indices(hosts):
    for alias, url in hosts.items():
        datasets = (EXAMPLE, CATALOG, IMAGES) if alias == "catalog" else (EXAMPLE,)
        for dataset in datasets:
            request(url, f"/{dataset.index}?wait_for_active_shards=all", "PUT", dataset.schema())
            request(url, f"/{dataset.index}/_doc/1?refresh=true", "PUT", document(dataset, 1, 0))
    request(hosts["catalog"], "/.escope-audit?wait_for_active_shards=all", "PUT", {"settings": {"index.hidden": False}})


class EscopeTests(CommandCases, DashboardCases, unittest.TestCase):
    binary = BINARY
    timeout = TIMEOUT
    @classmethod
    def setUpClass(cls):
        expect.set_options(timeout=TIMEOUT * 1000)
        ARTIFACTS.mkdir(parents=True, exist_ok=True)
        cls.compose = ["docker", "compose", "-p", "escope-e2e-" + uuid.uuid4().hex,
                       "-f", "compose.yaml", "-f", "tests/e2e/compose.yaml"]
        cls.addClassCleanup(cls.remove_clusters)
        subprocess.run([*cls.compose, "up", "-d", "--wait", "--wait-timeout", "240",
                        "catalog-a", "catalog-b", "events-a", "events-b"], check=True, cwd=ROOT)

        def host(service):
            address = subprocess.check_output([*cls.compose, "port", service, "9200"], text=True, cwd=ROOT)
            return "http://" + address.strip()

        cls.hosts = {alias: host(alias + "-a") for alias in CLUSTERS}
        cls.secondary = host("catalog-b")
        seed_indices(cls.hosts)

    @classmethod
    def remove_clusters(cls):
        try:
            with (ARTIFACTS / "elasticsearch.log").open("w") as log:
                subprocess.run([*cls.compose, "logs", "--tail", "100"], cwd=ROOT, stdout=log, timeout=30)
        finally:
            subprocess.run([*cls.compose, "down", "--volumes", "--timeout", "5"], cwd=ROOT, check=True)

    def setUp(self):
        home = tempfile.TemporaryDirectory()
        self.addCleanup(home.cleanup)
        self.env = {**os.environ, "HOME": home.name}
        for alias, label in CLUSTERS.items():
            self.cli("config", "--host", self.hosts[alias], "--alias", alias, "--display-name", label)

    def cli(self, *args):
        result = subprocess.run([BINARY, *args], env=self.env, text=True, capture_output=True, timeout=TIMEOUT)
        self.assertEqual(result.returncode, 0, f"escope {args}\n{result.stdout}\n{result.stderr}")
        return result.stdout

    def wait_for_log(self, path, marker):
        wait_until(lambda: path.exists() and marker in path.read_text(), marker)

    @contextmanager
    def dashboard(self, route):
        process = subprocess.Popen([BINARY, "web", "--port", "0"], env=self.env,
                                   stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        try:
            self.assertTrue(select.select([process.stdout], [], [], TIMEOUT)[0], "Dashboard did not start")
            line = process.stdout.readline()
            self.assertTrue(line.startswith("Open http://"), line)
            with sync_playwright() as playwright:
                browser = playwright.chromium.launch()
                context = browser.new_context(base_url=line.split()[1])
                context.tracing.start(screenshots=True, snapshots=True)
                page = context.new_page()
                page.set_default_timeout(TIMEOUT * 1000)
                errors = []
                page.on("pageerror", lambda error: errors.append(str(error)))
                try:
                    page.goto("/#" + route)
                    yield page
                    self.assertEqual(errors, [])
                except Exception:
                    folder = ARTIFACTS / self.id().split(".")[-1]
                    with suppress(Exception):
                        page.screenshot(path=folder / "page.png", full_page=True, timeout=5000)
                    with suppress(Exception):
                        context.tracing.stop(path=folder / "trace.zip")
                    raise
                finally:
                    browser.close()
        finally:
            process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
            process.stdout.close()

    def test_overview_and_vector_mapping(self):
        overview = json.loads(self.cli("cluster", "overview", "--all", "--json"))
        self.assertCountEqual([entry["Alias"] for entry in overview], CLUSTERS.keys())
        self.assertEqual(len({entry["Snapshot"]["ClusterUUID"] for entry in overview}), len(CLUSTERS))
        for entry in overview:
            alias = entry["Alias"]
            self.assertEqual(entry["DisplayName"], CLUSTERS[alias])
            snapshot = entry["Snapshot"]
            self.assertEqual(snapshot["Health"]["ClusterName"], "escope-" + alias)
            self.assertCountEqual([node["Name"] for node in snapshot["Nodes"]], [alias + "-a", alias + "-b"])
            for node in snapshot["Nodes"]:
                self.assertGreater(node["AvailableProcessors"], 0)
        estimate = self.cli("calculator", "knn", "--alias", "catalog", "--index", EXAMPLE.index)
        self.assertRegex(estimate, r"example-v1/embedding\s+\|\s+float\s+\|\s+128\s+\|\s+int8_hnsw\s+\|\s+int8\s+\|\s+16\s+\|")

    def test_fleet_to_hottest_node(self):
        with self.dashboard("interval=0") as page:
            names = page.locator(".cluster-name")
            expect(names).to_have_count(len(CLUSTERS))
            for label in CLUSTERS.values():
                expect(names.filter(has_text=label)).to_be_visible()
            card = page.locator(".cluster-vertex").filter(has_text=CLUSTERS["catalog"])
            hottest = card.locator(".cpu-node")
            resource = hottest.get_attribute("data-resource")
            self.assertIn(resource, ("node:catalog-a", "node:catalog-b"))
            hottest.click()
            for attempt in range(2):
                if attempt:
                    page.reload()
                expect(page.locator("#node-threads .thread-meta")).to_contain_text("CPU per core")
                expect(page.locator("#node-tasks .task-meta")).to_contain_text(re.compile(r"· \d+:\d+:\d+"))
                expect(page.locator(".jvm-preview")).to_be_visible()
                fragment = parse_qs(urlparse(page.url).fragment)
                self.assertEqual(fragment["cluster"], ["catalog"])
                self.assertEqual(fragment["resource"], [resource])
            page.locator("#node-threads .history-toggle").click()
            expect(page.locator("#node-threads .thread-history")).to_contain_text("Peak worker CPU")
            page.set_viewport_size({"width": 390, "height": 844})
            page.locator("button.brand").click()
            expect(names).to_have_count(len(CLUSTERS))
            self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"))

    def test_analyze_and_shared_default_index(self):
        text = "Café-Laptop_AB/0042"
        tokens = ["cafe", "laptop", "ab", "0042"]
        with self.dashboard("cluster=catalog&interval=0&view=tools&tool=analyze") as page:
            page.locator("#index-name").fill(EXAMPLE.index)
            page.locator('[data-action="set-default"]').click()
            expect(page.locator("#selected-index")).to_contain_text(EXAMPLE.index)
            self.assertIn(EXAMPLE.index, self.cli("index", "use", "--alias", "catalog"))
            self.assertIn("No index selected", self.cli("index", "use", "--alias", "events"))
            page.locator("#mapped-field").select_option("sku")
            expect(page.locator("#resolved")).to_contain_text("sku_folded")
            page.locator("#text").fill(text)
            run = page.locator('[data-action="analyze"]')
            run.click()
            expect(page.locator("#answer tbody td:first-child")).to_have_text(tokens)
            page.locator("#usage").select_option("search")
            expect(page.locator("#resolved")).to_contain_text("expanded_search")
            page.locator("#text").fill("Laptop")
            run.click()
            expect(page.locator("#answer")).to_contain_text("notebook")
        output = self.cli("analyze", "sku", text, "--type", "field", "--index", EXAMPLE.index, "--alias", "catalog")
        self.assertEqual([line.split("|")[-2].strip() for line in output.splitlines() if line.startswith("|")][1:], tokens)

    def replay_searches(self):
        desktop = Path(self.env["HOME"]) / "Desktop"
        self.cli("record", "start", "--alias", "catalog", "--interval", "1")
        try:
            wait_until(lambda: any(desktop.glob("escope_*.log")), "recording to start")
            log, = desktop.glob("escope_*.log")
            wait_until(lambda: log.read_text().count("--- jvm ---") >= 2, "two recorded JVM samples")
        finally:
            self.cli("record", "stop")
        wait_until(lambda: "stopped_local:" in log.read_text(), "recorder to stop")
        for term in SEARCH_TERMS:
            self.assertNotIn(term, log.read_text())
        self.assert_commands({
            "record status": log.name,
            "record log": "stopped_local:",
            "record jvm --at longest --node catalog-a": QUERY_INDEX,
            "record pressure --peak": "Pool / breaker",
            "record vector-cache": "catalog-b",
        })
        workers = self.cli("record", "hot-threads", "--node", "catalog-b")
        self.assertNotIn("catalog-a", workers)
        self.assertTrue(workers.strip())
        return self.cli("record", "recurring-queries", "--min-cpu", "0", "--group-by", "pattern")

    def test_recurring_queries_across_nodes(self):
        args = ("cluster", "history", "--alias", "catalog", "--metric", "recurring-queries",
                "--min-cpu", "0", "--samples", "2", "--interval", "100ms", "--json", "--group-by")
        with active_searches(self.hosts["catalog"], self.secondary):
            self.assertIn(QUERY_INDEX, self.cli("node", "tasks", "--queries", "--name", "catalog-a"))
            exact, = json.loads(self.cli(*args, "exact"))
            self.assertEqual(exact["CapturedSamples"], 2)
            self.assertFalse(exact["Rows"])
            output = self.cli(*args, "pattern")
            for term in SEARCH_TERMS:
                self.assertNotIn(term, output)
            report, = json.loads(output)
            row, = report["Rows"]
            self.assertEqual(row["Requests"], 2)
            self.assertEqual(row["Samples"], 2)
            self.assertEqual(len(set(row["Variants"])), 2)
            self.assertEqual(row["Nodes"], ["catalog-a", "catalog-b"])
            self.assertIn(QUERY_INDEX, row["Indices"])
            replay = self.replay_searches()
            self.assertIn(row["Fingerprint"], replay)
            self.assertIn(QUERY_INDEX, replay)
            with self.dashboard("cluster=catalog&interval=0&view=tools&tool=recurring-queries&minCPU=0") as page:
                listing = page.locator("#recurring-list")
                expect(listing).to_contain_text("Task data at 1 of 1")
                page.locator("#refresh.busy").wait_for(state="detached")
                page.locator("#refresh").click()
                expect(listing).to_contain_text("Task data at 2 of 2")
                page.locator("#query-group").select_option("pattern")
                pattern = listing.locator(f'details[data-pattern="{row["Fingerprint"]}"]')
                expect(pattern).to_contain_text("2 variants")
                expect(pattern).to_contain_text("2 requests · 2 nodes")
                pattern.locator("summary").click()
                hit = pattern.locator(".query-hit").first
                sample = hit.get_attribute("data-query-at")
                node = hit.locator("strong").inner_text()
                hit.click()
                expect(page.locator(".selected-query").first).to_contain_text(QUERY_INDEX)
                expect(page.locator("#timeline .jvm-name")).to_contain_text(node)
                fragment = parse_qs(urlparse(page.url).fragment)
                self.assertEqual(fragment["sample"], [sample])
                self.assertEqual(fragment["groupBy"], ["pattern"])

    def test_unassigned_replica_incident_and_recovery(self):
        url = self.hosts["events"]
        settings = f"/{EXAMPLE.index}/_settings"
        health = "/_cluster/health?wait_for_status=green&timeout=30s"

        def snapshot():
            entry, = json.loads(self.cli("cluster", "overview", "--alias", "events", "--json"))
            return entry["Snapshot"]["Health"]

        self.assertEqual(request(url, health)["status"], "green")
        with self.dashboard("interval=0") as page:
            card = page.locator(".cluster-vertex").filter(has_text=CLUSTERS["events"])
            expect(card).to_have_class(re.compile(r"\bgreen\b"))
            try:
                request(url, settings, "PUT", {"index.number_of_replicas": 2})
                wait_until(lambda: snapshot()["UnassignedShards"] == 1, "one unassigned replica")
                page.locator("#refresh.busy").wait_for(state="detached")
                page.locator("#refresh").click()
                expect(card).to_have_class(re.compile(r"\byellow\b"))
                expect(card).to_contain_text("1 unassigned")
                card.locator(".cluster-name").click()
                page.locator('nav [data-view="issues"]').click()
                page.locator('[data-severity="yellow"]').click()
                page.locator("#issue-query").fill(EXAMPLE.index)
                page.get_by_text("Inspect index", exact=True).first.click()
                expect(page.locator("#details")).to_contain_text(EXAMPLE.index)
            finally:
                request(url, settings, "PUT", {"index.number_of_replicas": 1})
            self.assertEqual(request(url, health)["status"], "green")
            self.assertEqual(snapshot()["UnassignedShards"], 0)
            page.locator("button.brand").click()
            page.locator("#refresh.busy").wait_for(state="detached")
            page.locator("#refresh").click()
            expect(card).to_have_class(re.compile(r"\bgreen\b"))
            expect(card).not_to_contain_text("1 unassigned")

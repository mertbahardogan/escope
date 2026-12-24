import csv
import io

import pexpect

from scripts.sample_traffic import EXAMPLE


class CommandCases:
    def assert_commands(self, cases):
        for command, expected in cases.items():
            with self.subTest(command=command):
                output = self.cli(*command.split())
                self.assertIn(expected, output)
                self.assertNotIn("NaN", output)

    def test_cluster_and_node_diagnostics(self):
        self.assert_commands({
            "cluster ping": "Connection successful",
            "cluster": "escope-catalog",
            "check": "ESCOPE CLUSTER ANALYSIS",
            "check --duration 2s --interval 500ms": "Monitoring",
            "cluster caches": "catalog-a",
            "cluster caches --max-vector-cache": "Search %",
            "node --role data --metric cpu": "Logical CPUs",
            "node --role all --metric heap": "catalog-b",
            "node --metric memory": "Mem%",
            "node --metric disk": "Free Disk",
            "node --metric vector-cache": "Search fit",
            "node dist": "Replica",
            "node gc": "Total Nodes: 2",
            "node gc --name catalog-a": "GC Statistics",
            "node gc --samples 2 --interval 100ms --at peak": "catalog-a",
            "node tasks --name catalog-b": "catalog-b",
        })
        for command, mode in (("hot-threads", "cpu"), ("cluster hot-threads", "wait"),
                              ("node hot-threads", "block"), ("node hot-threads", "mem")):
            with self.subTest(mode=mode):
                output = self.cli(*command.split(), "--type", mode, "--node", "catalog-a")
                self.assertRegex(output, r"catalog-a|No active threads")
                self.assertNotIn("catalog-b", output)

    def test_metric_history_exports(self):
        history = ("cluster", "history", "--samples", "2", "--interval", "100ms")
        table = list(csv.reader(io.StringIO(self.cli(*history, "--all", "--csv"))))
        self.assertEqual(len(table), 5)
        self.assertCountEqual([row[table[0].index("Alias")] for row in table[1:]],
                              ["catalog", "events"] * 2)
        for name in ("Max CPU", "Avg CPU", "Max vector cache", "Max queue usage", "Max breaker memory"):
            self.assertTrue(all(row[table[0].index(name)] not in ("", "-") for row in table[1:]), name)
        for metric, source in (("jvm", ""), ("gc", ""), ("vector-cache", ""), ("pressure", ""),
                               ("queue-usage", "search"), ("rejections", "search"),
                               ("breaker-memory", "parent"), ("breaker-trips", "parent")):
            with self.subTest(metric=metric):
                args = ["--source", source] if source else []
                export = self.cli(*history, "--metric", metric, "--node", "catalog-a", "--csv", *args)
                rows = list(csv.reader(io.StringIO(export)))
                self.assertGreaterEqual(len(rows), 3)
                self.assertTrue(all(len(row) == len(rows[0]) for row in rows))
                node = rows[0].index("Node")
                self.assertEqual({row[node] for row in rows[1:]}, {"catalog-a"})
                if source:
                    self.assertIn(source, export)
        self.assertIn("Pool / breaker", self.cli(*history, "--peak"))
        for selector in ("peak", "longest", "1"):
            self.assertIn("GC pressure", self.cli(*history, "--metric", "jvm", "--at", selector))

    def test_index_and_shard_inspection(self):
        self.assert_commands({
            "index": EXAMPLE.index,
            "index --name example-v1": "Search Rate",
            "index use example-v1": EXAMPLE.index,
            "index analyzer": "expanded_search",
            "index settings": "sku_parts",
            "index mapping": "dense_vector",
            "index disk-usage": "embedding",
            "index exists --field sku": "Yes",
            "index exists --name products-v1 --field variants.color --nested": "Yes",
            "index cardinality --name products-v1 --field variants.color --nested": "2",
            "index sort alias asc": EXAMPLE.index,
            "index system": ".escope-audit",
            "analyze sku Laptop --type search --index example-v1": "notebook",
            "analyze sku_parts A-B --type tokenizer --index example-v1": "B",
            "analyze standard Telescope": "telescope",
            "termvectors example-v1 1 --fields sku": "laptop",
            "termvectors example-v1 1 cafe --fields sku": "SEARCH TERM FOUND",
            "shard": EXAMPLE.index,
            "shard sort size desc": EXAMPLE.index,
            "shard dist": "Replica-0",
            "shard system": ".escope-audit",
            "segments": EXAMPLE.index,
            "lucene": EXAMPLE.index,
            "lucene --name example-v1": "Terms Memory",
            "calculator knn --from-cluster": "example-v1/embedding",
            "calculator knn --index example-v1 --field embedding --dimensions 256 --m 32": "M=32",
            "calculator knn --all-indices --reserve-gib 0": "images-v1",
            "calculator knn --dimensions 128 --quantization bbq --documents 1000": "128 dimensions, bbq",
            "index use --clear": "Cleared",
        })

    def test_interactive_calculator_and_index_refresh(self):
        def terminal(*args):
            proc = pexpect.spawn(str(self.binary), list(args), env=self.env, encoding="utf-8",
                                 timeout=self.timeout, dimensions=(70, 160))
            self.addCleanup(proc.close, force=True)
            return proc

        for source in (["--index", EXAMPLE.index, "--field", "embedding"], ["--snapshot"], ["--from-cluster"]):
            with self.subTest(source=source):
                calc = terminal("calculator", *source)
                calc.expect_exact("Cluster Scale Calculator")
                if "--index" in source:
                    calc.expect_exact("embedding")
                    calc.sendcontrol("s")
                    calc.expect_exact("Saved")
                calc.send("q")
                calc.expect(pexpect.EOF)
                calc.close()
                self.assertEqual(calc.exitstatus, 0)
        self.assertIn("Cleared", self.cli("calculator", "--clear"))
        top = terminal("index", "--name", EXAMPLE.index, "--top")
        for _ in range(2):
            top.expect_exact("Search Rate")
        top.sendintr()
        top.expect(pexpect.EOF)
        top.close()
        self.assertEqual(top.exitstatus, 0)

    def test_saved_connections(self):
        self.assert_commands({
            "config list": "events",
            "config switch events": "events",
            "config current": "events",
            "config --alias events --display-name Logs": "updated",
            "config get events": "Logs",
            "config timeout 17": "17 seconds",
            "config timeout": "17 seconds",
            "config delete catalog": "deleted",
            "config clear": "cleared",
        })
        self.assertIn("No hosts", self.cli("config", "list"))

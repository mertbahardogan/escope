import re
from pathlib import Path

from playwright.sync_api import expect

from scripts.sample_traffic import CATALOG, EXAMPLE

CLUSTER = "cluster=catalog&interval=0"
TOOLS = CLUSTER + "&view=tools&tool="


def action(page, key):
    return page.locator(f'#workbench [data-action="{key}"]')


def open_tool(page, key):
    page.locator(f'.tool-menu [data-tool="{key}"]').click()


def download(page, key):
    with page.expect_download() as event:
        action(page, key).click()
    return event.value.path().read_text()


class DashboardCases:
    def test_graph_filters_metrics_and_pressure(self):
        with self.dashboard(CLUSTER) as page:
            metric = page.locator("#metric select")
            expect(metric).to_have_value("cpu")
            page.locator("#filter").click()
            checked = page.locator("#filters input:checked")
            expect(checked).to_have_count(1)
            expect(checked).to_have_value("data")
            page.locator('#filters input[value="data"]').uncheck()
            expect(page.locator('.vertex[data-key^="node:"]')).to_have_count(0)
            page.locator("#reset").click()
            expect(page.locator('.vertex[data-key^="node:"]')).to_have_count(2)
            page.locator('#filters [data-layer="indices"]').click()
            expect(page.locator(f'.vertex[data-key="index:{EXAMPLE.index}"]')).to_be_visible()
            page.locator("#reset").click()
            page.keyboard.press("Escape")
            for value in ("heap", "gcPressure", "memory", "disk", "queue", "breaker", "vector-cache"):
                metric.select_option(value)
                expect(metric).to_have_value(value)
            page.reload()
            expect(metric).to_have_value("vector-cache")
            metric.select_option("cpu")
            page.locator("#query").fill("catalog-a")
            page.locator('#results [data-key="node:catalog-a"]').click()
            expect(page.locator("#node-threads")).to_be_visible()
            page.locator('#details [data-pressure="queue"]').click()
            dialog = page.locator("#dialog")
            expect(dialog).to_contain_text("Thread pool queue usage")
            dialog.locator("button.usage-row").first.click()
            expect(dialog).to_contain_text("Clear selection")
            for kind, label in (("breaker", "Circuit breaker memory"), ("trips", "Circuit breaker trips"),
                                ("rejected", "Thread pool rejections")):
                dialog.locator(f'[data-kind="{kind}"]').click()
                expect(dialog.locator("h2")).to_have_text(label)
            page.keyboard.press("Escape")
            page.locator(".jvm-preview").click()
            expect(page.locator("#chart-dialog .jvm-name")).to_contain_text("catalog-a")

    def test_explore_tables_and_issues(self):
        with self.dashboard(CLUSTER + "&view=metrics") as page:
            table = page.locator("#table")
            expect(table).to_contain_text("escope-catalog")
            for tab, value in (("nodes", "catalog-a"), ("indices", EXAMPLE.index),
                               ("shards", CATALOG.index), ("caches", "catalog-b")):
                page.locator(f'.tabs [data-table="{tab}"]').click()
                page.locator("#table-query").fill(value)
                expect(table).to_contain_text(value)
                if tab != "caches":
                    table.locator("[data-sort]").first.click()
                    expect(table.locator("tbody tr").first).to_contain_text(value)
                if tab == "indices":
                    page.locator("#table-query").fill("")
                    toggle = page.locator("#index-scope")
                    expect(toggle).to_have_attribute("aria-pressed", "false")
                    expect(table).not_to_contain_text(".escope-audit")
                    toggle.click()
                    expect(toggle).to_have_attribute("aria-pressed", "true")
                    expect(table).to_contain_text(".escope-audit")
                    expect(table).to_contain_text(EXAMPLE.index)
                    toggle.click()
                    expect(toggle).to_have_attribute("aria-pressed", "false")
            page.locator('nav [data-view="issues"]').click()
            expect(page.locator("#issue-query")).to_be_visible()
            page.locator("#issue-query").fill("unmatched-index")
            expect(page.locator("body")).to_contain_text("Active issues")

    def test_health_threads_and_distribution(self):
        with self.dashboard(TOOLS + "checks") as page:
            expect(page.locator("#report")).to_contain_text("Allocation")
            action(page, "once").click()
            page.locator("#duration").fill("1")
            page.locator("#period").fill("1")
            action(page, "monitor").click()
            expect(page.locator("#trends")).to_contain_text("Check complete")
            open_tool(page, "threads")
            page.locator(".thread-node").select_option(label="catalog-a")
            for mode, label in (("wait", "Wait time"), ("block", "Blocked time"),
                                ("mem", "Bytes allocated"), ("cpu", "CPU per core")):
                page.locator(f'.thread-modes [data-mode="{mode}"]').click()
                expect(page.locator(".thread-meta")).to_contain_text(label)
            action(page, "sample").click()
            expect(page.locator(".thread-meta")).to_contain_text("CPU per core")
            page.locator(".history-toggle").click()
            expect(page.locator(".thread-history")).to_contain_text("Peak worker CPU")
            open_tool(page, "distribution")
            expect(page.locator("#node-dist")).to_contain_text("catalog-b")
            for kind in ("Primary", "Replica"):
                page.locator("#copies").select_option(label=kind)
                expect(page.locator("#matrix")).to_contain_text(EXAMPLE.index)
            open_tool(page, "segments")
            for target in ("#segment-table", "#lucene-table"):
                expect(page.locator(target)).to_contain_text(EXAMPLE.index)
            open_tool(page, "system")
            for target in ("#sys-indices", "#sys-shards"):
                expect(page.locator(target)).to_contain_text(".escope-audit")

    def test_history_and_csv(self):
        with self.dashboard(TOOLS + "history") as page:
            page.locator("#refresh.busy").wait_for(state="detached")
            page.locator("#refresh").click()
            page.locator("#refresh.busy").wait_for(state="detached")
            series = page.locator("#history-series")
            series.select_option("jvm")
            page.locator("#history-node").select_option(label="catalog-a")
            expect(page.locator("#readings")).to_contain_text("GC pressure")
            csv = download(page, "export")
            self.assertIn("cpu_pct,heap_pct,gc_pressure_pct", csv)
            self.assertGreaterEqual(len(csv.splitlines()), 3)
            series.select_option("cachePeak")
            page.locator("#history-range").select_option("5")
            expect(page.locator("#readings")).to_contain_text("catalog-a")
            self.assertIn("vector_cache_pct catalog-a", download(page, "export"))
            page.reload()
            expect(series).to_have_value("cachePeak")
            expect(page.locator("#history-range")).to_have_value("5")

    def test_schema_disk_and_field_tools(self):
        with self.dashboard(TOOLS + "schema&index=" + EXAMPLE.index) as page:
            table = page.locator("#schema-table")
            expect(table).to_contain_text("dense_vector")
            action(page, "settings").click()
            expect(table).to_contain_text("sku_parts")
            action(page, "analyzers").click()
            expect(table).to_contain_text("expanded_search")
            open_tool(page, "disk")
            page.once("dialog", lambda dialog: dialog.accept())
            action(page, "disk-usage").click()
            expect(page.locator("#usage-0")).to_contain_text("embedding")
            open_tool(page, "fields")
            page.locator("#index-name").fill(CATALOG.index)
            action(page, "load-fields").click()
            expect(page.locator('#paths option[value="variants.color"]')).to_have_count(1)
            page.locator("#path").fill("variants.color")
            page.locator("#nested").check()
            action(page, "exists").click()
            expect(page.locator("#answer")).to_contain_text(re.compile(r"Matching documents\s*1"))
            action(page, "cardinality").click()
            expect(page.locator("#answer")).to_contain_text(re.compile(r"Distinct values\s*2"))
            open_tool(page, "vectors")
            page.locator("#index-name").fill(EXAMPLE.index)
            page.locator("#document").fill("1")
            page.locator("#fields").fill("sku")
            page.locator("#term").fill("cafe")
            action(page, "vectors").click()
            expect(page.locator("#vector-table tbody td")).to_have_text(["sku", "cafe", "1"])

    def test_calculator_cache_and_snapshots(self):
        with self.dashboard(TOOLS + "calculator") as page:
            expect(page.locator("#cache-owners")).to_contain_text("catalog-a")
            page.locator("#cache-breakdown summary").click()
            expect(page.locator("#cache-indices")).to_contain_text("images-v1")
            page.locator("#plan-index").select_option(EXAMPLE.index)
            expect(page.locator("#vector-fields")).to_contain_text("int8_hnsw")
            expect(page.locator("#input-10")).to_have_value("128")
            expect(page.locator("#input-11")).to_have_value("8")
            expect(page.locator("#input-12")).to_have_value("16")
            page.locator("#input-10").fill("512")
            action(page, "compute").click()
            expect(page.locator("#plan")).to_contain_text(re.compile(r"Search cache needed\s*592 B"))
            action(page, "save").click()
            expect(action(page, "restore")).to_be_enabled()
            action(page, "defaults").click()
            expect(page.locator("#plan-source")).to_contain_text("Built-in defaults")
            action(page, "restore").click()
            expect(page.locator("#input-10")).to_have_value("512")
            page.once("dialog", lambda dialog: dialog.accept())
            action(page, "delete").click()
            expect(action(page, "restore")).to_be_disabled()
            action(page, "seed").click()
            expect(page.locator("#input-0")).to_have_value("2")

    def test_connections_from_browser(self):
        with self.dashboard(TOOLS + "hosts") as page:
            action(page, "ping").click()
            expect(page.locator("#ping-result")).to_contain_text("Connection successful")
            page.locator("#timeout").fill("21")
            with page.expect_response("**/api/tools/timeout"):
                action(page, "timeout").click()
            self.assertIn("21 seconds", self.cli("config", "timeout"))
            page.locator("#alias").fill("secondary")
            page.locator("#display-name").fill("Replica")
            page.locator("#url").fill(self.secondary)
            page.locator("#workbench form button").click()
            row = page.locator(".host-row").filter(has_text="Replica")
            row.get_by_text("Set active").click()
            expect(row.locator(".active-label")).to_be_visible()
            self.assertIn("secondary", self.cli("config", "current"))
            row.get_by_text("Edit").click()
            expect(page.locator("#url")).to_have_value(self.secondary)
            page.once("dialog", lambda dialog: dialog.accept())
            row.get_by_text("Delete").click()
            expect(row).to_have_count(0)
            self.assertNotIn("secondary", self.cli("config", "list"))
            with page.expect_navigation():
                action(page, "apply").click()
            page.locator("button.brand").click()
            expect(page.locator(".cluster-name")).to_have_count(2)

    def test_dashboard_recording_and_download(self):
        with self.dashboard(TOOLS + "record") as page:
            page.locator("#seconds").fill("1")
            page.once("dialog", lambda dialog: dialog.accept())
            action(page, "start").click()
            expect(action(page, "stop")).to_be_visible()
            try:
                filename = page.locator("#log").input_value()
                self.assertIn(filename, self.cli("record", "status"))
                path = Path(self.env["HOME"]) / "Desktop" / filename
                self.wait_for_log(path, "--- jvm ---")
            finally:
                page.once("dialog", lambda dialog: dialog.accept())
                action(page, "stop").click()
                expect(action(page, "start")).to_be_visible()
            self.wait_for_log(path, "stopped_local:")
            contents = download(page, "download")
            for marker in ("--- hot_threads ---", "--- jvm ---", "--- vector_cache ---", "stopped_local:"):
                self.assertIn(marker, contents)

    def test_fleet_pressure_and_vector_drilldown(self):
        with self.dashboard("interval=0") as page:
            selector = page.get_by_label("Cluster view")
            card = page.locator(".cluster-vertex").filter(has_text="Product catalog")
            selector.select_option("pressure")
            for kind in ("queue", "breaker"):
                target = card.locator(f'[data-pressure="{kind}"]')
                expect(target.locator(".pressure-owner span")).to_have_count(2)
                owner = target.locator(".pressure-owner span").all_text_contents()
                node, source = owner
                target.click()
                dialog = page.locator("#dialog")
                expect(dialog.locator("#pressure-node option:checked")).to_have_text(node)
                expect(dialog.locator('button.usage-row[aria-pressed="true"]')).to_contain_text(source)
                page.keyboard.press("Escape")
            selector.select_option("vector-cache")
            cache = card.locator(".cache-node")
            expect(cache).to_be_visible()
            resource = cache.get_attribute("data-resource")
            cache.click()
            expect(page.locator("#details .cache-store").filter(has_text="Search files by index")).to_contain_text(EXAMPLE.index)
            self.assertIn(resource.split(":", 1)[1], page.locator("#details").inner_text())
            page.locator("#details").get_by_text("Compare nodes", exact=True).first.click()
            expect(page.locator('.tabs [data-table="caches"]')).to_have_attribute("aria-pressed", "true")

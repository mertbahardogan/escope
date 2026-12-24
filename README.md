<h1><img src="assets/logo.png" alt="escope" width="124" align="middle">escope for Elasticsearch</h1>

[![Version](https://img.shields.io/github/v/release/mertbahardogan/escope)](https://github.com/mertbahardogan/escope/releases)
[![CI](https://github.com/mertbahardogan/escope/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/mertbahardogan/escope/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/mertbahardogan/escope.svg)](https://pkg.go.dev/github.com/mertbahardogan/escope)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Go Report Card](https://goreportcard.com/badge/github.com/mertbahardogan/escope)](https://goreportcard.com/report/github.com/mertbahardogan/escope)
[![Medium](https://img.shields.io/badge/Medium-12100E?style=flat&logo=medium&logoColor=white)](https://medium.com/@mbahardogan/escope-c9f983176f83)

**escope** monitors Elasticsearch from the terminal and a bundled web dashboard. Compare clusters, follow an alert to a node and inspect the searches, hot threads and JVM activity captured during a CPU spike.

## Features

- **Incident detection** compares cluster health, peak and average CPU, JVM heap, GC pressure, disk, shard allocation, thread pool queues and circuit breakers.
- **Query diagnostics** connects CPU history to hot threads, active tasks, exact searches and recurring query patterns across nodes and indices.
- **Index and shard inspection** covers rates, latency, mappings, settings, analyzers, term vectors, field counts, cardinality, disk use, Lucene segments and shard distribution.
- **Capacity planning** models shard placement, vector storage and page cache demand. The calculator can read live mappings and save scenarios per host URL.
- **Recording and replay** saves samples for offline investigation. The web dashboard and CLI share saved connections and the Go diagnostics code.

## Requirements

- Build from source with Go 1.26 or later. The repository specifies the Go 1.26.12 toolchain. The compiled executable includes the dashboard assets.
- Use an Elasticsearch HTTP or HTTPS endpoint. The sample clusters run Elasticsearch 9.2.1. Metrics and tools depend on the endpoints and permissions available on each cluster. CPU, memory and disk observations come from Elasticsearch.
- The dashboard runs in a modern browser. Node.js is used for development tests only.

## Installation

```bash
go install github.com/mertbahardogan/escope@latest
```

Put the Go binary directory on your `PATH`. To use the current checkout, run `make build` and replace `escope` with `./escope` in the examples. Rebuild and restart the web server after changing dashboard files.

Run `make test` for the Go and dashboard unit tests. `make test-coverage` checks for races and enforces separate 80% minimums for Go statements and dashboard JavaScript lines. The [end-to-end suite](CONTRIBUTING.md#end-to-end-testing) runs the CLI, interactive terminal and Chromium against two temporary Elasticsearch clusters.

## Quick Start

### 1. Set Connection Configuration

Save a connection under an alias. The first saved alias becomes active.

```bash
escope config --alias local --host http://localhost:9200 --display-name "Local search"
```

For basic authentication, supply `--secure`, `--username` and `--password` separately from the host URL. Use HTTPS for transport encryption. Credentials are saved in the local host config file. Keep it private and use the alias for subsequent commands.

### 2. Check Connection

```bash
escope cluster ping --alias local
escope cluster overview --alias local
```

## Command Reference

| Command | Sub-commands                                                     | Description                                                                          |
|---------|------------------------------------------------------------------|--------------------------------------------------------------------------------------|
| `escope` | `--host`, `--username`, `--password`, `--secure`, `--alias`      | Show command help and global connection flags                  |
| `escope config` | `--display-name`, `list`, `get`, `delete`, `switch`, `current`, `clear`, `timeout` | Saved connections, display names, aliases and timeout settings          |
| `escope check` | `--duration`, `--interval`                                       | Comprehensive health check across all components with optional continuous monitoring |
| `escope web` | `--bind`, `--port`, `--alias`, `--host` | Embedded cluster dashboard with diagnostics, index tools, recording, and configuration |
| `escope cluster` | `overview`, `history --metric jvm`, `history --metric recurring-queries`, `--group-by exact`, `--group-by pattern`, `--min-cpu`, `--at peak`, `--at longest`, `--metric gc`, `history --metric vector-cache`, `history --metric pressure`, `history --peak`, `--metric queue-usage`, `--metric breaker-memory`, `--metric rejections`, `--metric breaker-trips`, `--source`, `--node`, `--all`, `--samples`, `--interval`, `--json`, `--csv`, `caches --max-vector-cache`, `ping` | Health and ranked threads, recurring searches and patterns, cluster comparisons, combined CPU, heap and GC charts, queue and breaker forecasts, rejections, trips, vector cache forecasts, cache counters and connection tests |
| `escope hot-threads` | `--node`, `--type`, `--samples`, `--interval` | Rank CPU, wait, block or allocation samples. Also available under `cluster` and `node` |
| `escope node` | `--metric vector-cache`, `--role`, `tasks --name`, `tasks --queries`, `hot-threads`, `gc`, `gc --name=<node>`, `gc --samples`, `gc --interval`, `gc --at`, `dist`                                 | Node health, active tasks, search targets, vector cache demand, logical and allocated CPUs, combined CPU, heap and GC charts, distribution analysis      |
| `escope record` | `start`, `stop`, `start --interval`, `status`, `log`, `hot-threads`, `jvm --node`, `jvm --at`, `recurring-queries --min-cpu`, `--group-by exact`, `--group-by pattern`, `pressure --peak`, `pressure --metric queue-usage`, `pressure --metric breaker-memory`, `--node`, `--source`, `vector-cache --node` | Record hot threads, shard activity, node metrics, JVM counters, request pressure and vector cache demand to the desktop and replay local logs with JVM charts, hot threads, recurring query patterns and limit forecasts |
| `escope index` | `--name=<index>`, `--top`, `system`, `sort`, `mapping`, `settings`, `analyzer`, `disk-usage`, `exists`, `cardinality`, `use` | Index health, mappings, settings, per-field disk estimates, field queries, analyzers and system indices. `use` remembers the default index or alias per host |
| `escope calculator` | `calc`, `--index`, `--field`, `--from-cluster`, `--snapshot`, `--clear`, `knn --all-indices`, `knn --dimensions --quantization --m --vectors-per-doc --reserve-gib` | With no flags, restore the last ctrl+s snapshot or use defaults. Use `--from-cluster` for live data and `--snapshot` to require a saved scenario |
| `escope shard` | `dist`, `system`, `sort`                                         | Shard analysis, distribution grid, and system shards                                 |
| `escope lucene` | `--name=<index>`                                                 | Lucene segment analysis and memory breakdown (detailed with --name flag)             |
| `escope segments` | -                                                                | Segment count and size analysis per index                                            |
| `escope analyze` | `[name] [text] --type --index` | Use a field’s index or search analyzer, a tokenizer, analyzer or normalizer |
| `escope termvectors` | `[index] [document_id] [term] --fields`                        | Analyze term vectors and search for specific terms in document fields                |
| `escope upgrade` | -                                                                | Check for updates and upgrade to the latest version                                  |

## Examples

### Quick Start

```bash
escope check --alias local
escope node tasks --alias local --queries
escope web
```

### Configuration Management

The host config file stores connections by alias. Saving a full connection under an existing alias replaces its connection settings. Pass just `--alias` and `--display-name` to rename it without changing credentials. The dashboard uses the display name and keeps the Elasticsearch cluster name in the details.

```bash
escope config --alias dev --host http://localhost:9200
escope config --alias dev --display-name "Development search"
escope config list
escope config get dev
escope config switch dev
escope config current
escope config timeout
escope config timeout 10
```

The default timeout is five seconds. An explicit positive timeout in the host config file takes precedence. Use `--alias` on a command to override the active connection.

`escope config delete dev` removes one alias. **`escope config clear` deletes the entire host config file**, including settings, saved default indices and calculator sessions. Clearing connections in the dashboard retains those settings and sessions.

### Web Dashboard

```bash
# Explore all saved clusters on one graph
escope web

# Limit the dashboard to one connection
escope web --alias prod --port 9090
escope web --host http://localhost:9200

# Listen on a local IP on a trusted network
escope web --bind 192.168.1.10
```

Open the address printed by the command. The dashboard is bundled in the binary and listens on loopback by default. Use `--bind` with the machine's private IP only on a trusted LAN. HTTP is unencrypted. **Anyone who can reach the dashboard can use all tools** including data inspection, connection management and recording. Press Ctrl+C to stop the dashboard.

**All clusters** opens in **Incidents** view with every saved connection, including unavailable ones. Click **escope** to return here. Set `displayName` in the host config file, use `escope config --alias prod --display-name "Production search"` or edit the connection under **Tools → Connections**. The actual Elasticsearch cluster name appears in the cluster details and comparison table. **Max CPU** shows the busiest node’s Elasticsearch process CPU across all roles at each refresh. Select the node name below **Max CPU** or the **Max CPU** shortcut in the node graph to open its hot threads. At 80% or higher, the cluster turns red. **Avg CPU** is the mean across reporting nodes. **Max heap** and **Max disk** open the nodes with the highest usage. Select **Unassigned** to inspect affected shard copies or **Pending** to inspect cluster tasks. Filter by health, select a cluster to inspect data nodes, indices and shard copies, or follow an issue to the affected resource. **Filters** enables other node roles. Reset returns to data nodes, including tier-specific data roles. Press **/** to search and **Esc** to go back. A green Elasticsearch allocation status can still have resource warnings. With one connection, the dashboard opens its node graph. With none, use **Add connection** to configure the first host.

**Sustained high CPU** flags a node and its cluster after three consecutive fresh readings at or above 80%. Click the warning to inspect that node’s hot threads, even if another node now has the highest CPU. **Heap ↑ after GC** flags three strictly rising heap lows. Each interval with new collections starts a new low, which later readings can lower until the next collection. Elasticsearch reports sampled heap usage, so this trend alone cannot confirm a memory leak.

**GC pressure** shows the largest share of an interval spent collecting garbage on any node. Amber starts at 25% and red at 50%. Select the value to see collector counts, collection time, old-generation usage and sampled heap lows. Choose **Node metric → GC pressure** for a heat map or **Tools → History → Max GC pressure** to compare a node with the cluster peak. The first sample establishes a baseline. Pressure divides the increase in summed collector time by elapsed JVM uptime. Concurrent collection can overlap application work, so the percentage does not measure pause time.

Select a node to see **CPU, heap & GC** on one percentage scale below the graph. Open the chart or select **Compare history** to inspect up to 60 readings. Hover, tap or use the arrow keys to compare the three values at a single time. Jump to peak CPU, peak GC pressure or the last collection interval. Diamonds mark intervals with one or more collections. **Tools → History → CPU, heap & GC** includes a node picker, sample table and CSV export.

Click a spike in the small or expanded chart to pin the reading and show **Queries** and **Hot threads** for that node and refresh. **Peak CPU** jumps to the busiest sample. **Longest search** jumps to the largest observed elapsed time. The arrow keys move between readings and **Latest** resumes following new samples. The selection survives refresh and reload while the reading remains in this browser’s history. A missing capture and a capture with no active workers appear separately. Older browser samples without a refresh link cannot be matched.

**Active tasks** on a node shows current work from `_cat/tasks?detailed=true`. Open the list to filter by operation group. Refreshing tasks leaves the pinned history unchanged. The task listing itself is excluded. The connection needs permission to list cluster tasks.

**Queries** groups shard work by search request, pairing it with the coordinating task by ID. Local shard names identify concrete indices. Request targets can be aliases or patterns. Each sample keeps the 20 longest running searches per node, the total count and, when available, a summary of fields, operations and a short request-body fingerprint. Browser history and recordings omit raw query bodies. Short searches can finish between polls. Elapsed time includes waiting and cannot establish how much CPU a request used.

**Tools → Recurring queries** ranks searches across the selected cluster’s latest 60 samples. The minimum node CPU defaults to 80%. Set it to 0% to include all CPU levels. A group needs at least two distinct requests observed in at least two qualifying polls. Each poll counts once across nodes. A distributed request counts once even if it spans several nodes or polls.

Use **Group by** to choose how searches match.

| Grouping | What counts as a match |
| --- | --- |
| **Exact query** (default) | The same captured request body. Changing a search term or date bound produces a different fingerprint. |
| **Query pattern** | The same main operations and fields, aggregation structure and sort order. Search values, date bounds, `bool.filter`, `must_not` and `post_filter` are ignored. |

For example, two `match` searches on `message` can share a pattern when one filters by region and the other by service. Changing the main field to `title` creates another pattern. A direct `range` keeps its field. Filter-only searches can share a broad group. Use **Exact query** to narrow the comparison.

**Variants** counts distinct exact fingerprints within a pattern. Compare the matching poll count, request count, affected nodes and indices, peak node CPU and longest observed elapsed time. Expand a row and select a node and timestamp to open that sample with the matching searches highlighted. The URL preserves the grouping, CPU threshold and selection. The samples live in the browser that collected them.

The frequency denominator includes qualifying polls with usable task captures. Partial coverage identifies missing or capped captures and unclassified searches. Older history may have exact fingerprints only. Collect new samples to enable pattern matching. The dashboard and recordings keep summaries and short identifiers without saving raw search bodies.

Compare worker activity, CPU per core and GC pressure at the selected time. A busy search or aggregation worker is evidence of query activity. Collector time can be high even when Elasticsearch lists no GC worker. The hot thread capture spans 500 ms, while GC pressure covers the polling interval. These signals can overlap.

**Net heap change** compares Elasticsearch heap bytes at the two polls around a collection interval. A negative value means heap usage fell. Allocations during the interval can mask reclaimed memory, and multiple collections can occur between polls. Concurrent CPU and GC spikes alone cannot establish causation.

**Incidents** keeps peak CPU, heap, GC pressure and disk visible. Allocation counts appear when nonzero. Queue and breaker alerts, recent events and time-to-limit estimates appear as needed. Switch to **Request pressure** to see all queue and breaker readings.

**Queue** and **Breaker** show the highest individual thread pool queue usage and circuit breaker memory usage on each node and cluster. Amber starts at 80% and red at 95%, even before an event. In **Request pressure**, **Max Queue** and **Max Breaker** name the node and source with the highest usage percentage. Click either row to chart that source’s last 60 samples. The selection stays on the same node and source through refreshes, even if the peak moves. Choose **All nodes** to compare the cluster. Ties show the first node and source in alphabetical order. Choose **Pool queue** or **Breaker memory** under **Node metric** for a heat map. The dashboard matches queue depth to the capacity reported for that node and pool. Breaker usage includes the overhead multiplier reported by Elasticsearch. Missing, zero and unbounded limits have no percentage.

**To limit** shows when a growing queue or breaker could reach 100% at its recent rate. Each arrow opens the history of the source forecast to reach its limit first, which can differ from the highest current usage. A projection alone leaves incident severity unchanged. CPU, heap, disk and allocation stay above these controls.

Select **Rejections** or **Breaker trips** on a cluster or node to see the affected thread pools or circuit breakers. On the node graph, quiet event counters appear when you choose **Pool queue** or **Breaker memory**. Red marks new events since the previous sample. Amber means there was an earlier increase in the last 60 samples. The cluster total includes all reporting nodes, even when role filters hide some nodes. Select a source row to isolate its timeline. The history stays in this browser and updates with the graph. **Window** counts new events across the displayed samples. **Peak** is the largest single increase. **Lifetime** is the current Elasticsearch counter.

**Issues** groups repeated findings and lists operational failures first. The sidebar shows the highest-ranked example of each problem before filling remaining space with other affected nodes. **Metrics → Nodes** shows maximum queue and breaker usage, queued tasks, new thread pool rejections and new circuit breaker trips. New events are differences between comparable Elasticsearch node samples. The first reading establishes a baseline. Filter by severity or connection, press **/** to search, then select an affected resource to inspect it. Hover or focus a sidebar finding to locate it on the graph. New and cleared counts compare consecutive complete samples.

Bookmark or share the dashboard URL to reopen a cluster, graph resource, Metrics tab or tool. Reload restores the selected view, filters, refresh interval and hot thread mode. Links use connection aliases and may include resource names and filter text from Metrics or Issues. Credentials and text submitted for analysis stay out of the URL.

**Node metric** defaults to CPU and colors matching nodes from green (lowest) through amber to red (highest). Every matching resource fits on one canvas. Drag to pan, scroll to zoom and use **Fit graph** to reset the view. Equal readings are blue and missing readings are gray. Amber triangles mark warnings and red exclamation marks indicate critical findings independently of the color scale. Select a metric to inspect its history. Dashed lines appear near the current limit. Use the arrow keys to inspect samples. Live measurements come from Elasticsearch APIs. `_nodes` reports logical processors available to each node and the number allocated to Elasticsearch.

On **All clusters**, switch **Incidents** to **Vector cache** for the peak estimate, forecast and per-index breakdown. Vector estimates have a separate filter in **Issues** and do not change incident health. Select **Node metric → Vector page cache fit** to compare each node’s combined vector search files as a percentage of its estimated cache budget. The graph shows remaining capacity or a shortfall. The highest percentage is red even if every node fits. A dash means the budget is zero or the estimate is unavailable.

In the vector views, an amber outline and rising arrow highlight growing cache demand. Red outlines mark an exhausted budget. A cluster shows the first node expected to reach 100%, which may differ from the current maximum. Click the forecast to see the node’s history and projected time.

**Metrics → Caches** compares data nodes using `_nodes/stats` and `_stats`. On the vector graph, red **Cache** labels show how much extra memory vector search needs. Amber **Full** labels mark a full-store shortfall when search has no confirmed deficit. Select the node to see each index’s contribution. RAM minus maximum JVM heap is shared by the filesystem cache, native memory and other processes. Elasticsearch reports vector file sizes, including replicas, but does not expose OS page cache residency or evictions. Compare HNSW graph sizes with disk reads on each node. Query, request and field data cache evictions are separate Elasticsearch counters. Rates need two readings.

The **Cluster overview** sidebar shows the three busiest threads across all nodes. Select a worker to open its node or **All hot threads** for the full list. **Hot threads** refreshes with the dashboard using one cluster-wide CPU sample per connection being refreshed. A flame marks the same worker using at least 80% of one logical CPU in consecutive samples. On the fleet graph the number counts affected nodes. On a node it counts consecutive samples. Select a node for ranked workers, activity labels, usage and consecutive hot samples. Switch to wait time, blocked time or allocated memory to sample those measurements while the panel is open.

**Hot threads → History** ranks workers by hot sample count and peak CPU. A clock on a node marks earlier repeated peaks. Select it to see the last hot time, longest streak and individual readings. History keeps up to 360 CPU samples per node in this browser, including idle samples. It saves worker names, activity labels, a short method name when available, CPU readings and the associated refresh time. Only the busiest three workers are requested per node, so absence from a report does not imply zero CPU.

The overview refreshes all connections in groups of up to three. Inside a cluster, only that cluster refreshes. Use the refresh menu to change the default 10-second interval or pause sampling. Search and indexing rates need two readings. Resource charts show the latest 60 samples. Select **Vector cache** on a node or **Max vector cache** on a cluster to see the changing percentage of estimated page cache needed for vector search. The cluster chart identifies the highest-demand node at each refresh. Readings above 100% exceed the budget.

**Tools → History → Vector page cache** compares node trends by peak demand. Select a node or the cluster maximum and filter by time. History keeps up to 1,440 samples per connection in browser storage. CSV export includes the peak node and each node’s percentage. Clearing history removes the saved samples for this cluster in this browser.

Select a cluster, then open **Tools**. From the all-cluster graph, Tools selects the first reporting cluster. Change clusters with the header picker.

- **Diagnostics** includes timed health checks, recommendations, hot threads, recurring queries and patterns, node and shard distribution, segment and Lucene memory, and system indices and shards.
- **Inspect data** shows mappings, settings, field counts, cardinality and term vectors. Set or clear the default index or alias here.
- **Analyze text → From mapping** loads text and keyword fields, including nested fields and multi-fields. Choose a field to use its index analyzer or normalizer, or switch to its search analyzer when configured.
- **Disk usage** estimates storage by field. Confirm to run `POST /{index}/_disk_usage?run_expensive_tasks=true`. This can flush the index and consume substantial CPU and disk I/O across all matching shards. It never runs on refresh.
- **Calculator** → **Live cache fit** offers **All vector indices** for a shared budget per node. Expand **Local files by index** for the breakdown. Choosing an index or alias detects vector mappings. Select **Cache fit** on the graph’s index panel to open it directly. **Field to model** selects a field for the editable projection. The live summary covers the whole selected index. Ctrl+S saves inputs. The calculator and default index share the CLI host config file, keyed by Elasticsearch host URL.
- **Recording & logs** starts and stops the CLI background sampler, which continues after the dashboard closes. The PID and log path live in a separate session file alongside the host config file. Choose a Desktop log to download its latest 512 KiB.
- **Connections** manages saved aliases and the connection timeout. Choose **Reload graph** to apply saved hosts when running without connection flags.

To run two local Elasticsearch clusters from this repository, use Docker Compose with support for inline configs. Both clusters have two nodes. Elasticsearch authentication is disabled for this local setup and the HTTP ports bind only to loopback. Use `docker compose down` to stop the clusters and retain the named volumes.

```bash
docker compose up -d --wait
escope config --alias catalog --host http://localhost:19200 --display-name "Product catalog"
escope config --alias events --host http://localhost:19201 --display-name "Event search"
escope web
```

Run `docker compose up -d traffic` to load 53,000 sample documents and run four hours of real searches, kNN queries, aggregations and bulk writes. The busier cluster switches every 30 seconds. The event workload varies message terms, filters and lookback windows. Try **Query pattern** with **Minimum CPU** set to 0% while traffic runs. Short searches may still finish between samples. The generator reuses document IDs and stops if Elasticsearch reports less than 5 GiB free. Use `docker compose logs -f traffic` to follow the workload, `docker compose stop traffic` to pause traffic, or `docker compose --profile sample down` to stop the entire setup and keep the data.

| Connection | Indices | Try in **Tools → Analyze text → From mapping** |
| --- | --- | --- |
| Product catalog | `products-v1` (12,000), `reviews-v1` (6,000) | On `products-v1`, compare index and search tokens for `Café Wireless` on `title.prefix`. Try `headset` on `title` at search time for synonyms. |
| Event search | `events-v1` (24,000), `requests-v1` (8,000) | On `events-v1`, analyze `error` on `message` at search time to see `failure` as a synonym. |

Each cluster has `images-v1` with 500 unquantized 256-dimensional vectors on one primary without a replica. Compare its node with the other node in **All vector indices**. Both clusters also contain a replicated `example-v1` with 1,000 documents, a 128-dimensional `int8_hnsw` vector and a `sku` text field. Try `Café-Laptop_AB/0042`. The custom `sku_parts` tokenizer splits on separators. The `sku_folded` analyzer produces `cafe`, `laptop`, `ab` and `0042`. Switch to **Search time** and try `Laptop` to see the `notebook` synonym.

Each index has an alias without the `-v1` suffix. Try **Term vectors** with document ID `1` and fields `title,description` on `products-v1`. In **Field queries**, enable **Nested** for `variants.color`. Each product has two nested variants, so Elasticsearch reports 36,000 Lucene documents for 12,000 products.

### Cluster Analysis

`escope cluster overview --all` compares saved connections using maximum Elasticsearch process CPU, the busiest node and average CPU. It also reports the highest vector search cache percentage and its node. `escope cluster caches --max-vector-cache` follows that node at each sample and lists its local indices. `--json` emits one array of full dashboard snapshots per sample. `--csv` emits summary rows. Search, indexing, disk read and cache eviction rates need two samples. The first sample runs immediately. Use duration values such as `5s` with `--interval` for overview, caches and hot threads. The recorder uses integer seconds.

Use `escope cluster history --metric jvm` or `--metric gc` for per-node CPU streaks, sampled heap lows, old-generation usage and GC pressure. Add `--all` to compare connections or `--node` to select a node by name or ID. After two or more samples, the final report plots CPU, heap and GC pressure on one percentage scale per node. Each column is a sample. The table below the plot lists collection intervals with net heap changes in bytes and percentage points. Older recordings with only heap percentages show changes in percentage points. Repeated `cluster overview` samples identify the affected nodes in each cluster. Restarts, missing nodes and gaps over three minutes reset the comparison. Heap lows expire after ten minutes without a collection. Replay the latest 60 samples with `escope record jvm` for recordings that include JVM counters.

Live JVM charts and `escope record jvm` show hot threads and queries from each node’s highest CPU sample, using the latest peak on ties. Use `--at peak`, `--at longest` for each node’s longest observed search, a 1-based chart column, a local time such as `--at 14:32:10` or the full RFC3339 timestamp to select a reading in the latest 60 samples. Replay matches tasks, hot threads and JVM statistics from the same recording tick. Live sampling requests all three endpoints together. JSON and CSV exports include every sample unless you select one with `--at`.

`escope cluster history --metric recurring-queries` takes six samples by default and reports once at the end. Use `--group-by pattern` to combine searches with different values, filters and date ranges. Omit the flag or use `--group-by exact` to rank exact bodies. The [dashboard grouping rules](#web-dashboard) apply to live and recorded searches.

Use `--all` for separate rankings per saved connection, `--node` to restrict the input and `--min-cpu` for a threshold from 0 to 100. The report uses the latest 60 samples. JSON includes individual sightings and exact variant fingerprints. CSV lists each group with its request count, variant count and exact fingerprints. Regular JVM charts show an exact-query recap when matches exist.

`escope record recurring-queries [filename] --group-by pattern` runs the same comparison offline. Omit the filename for the most recently modified log, or choose one from `escope record status`. The recorder checks its separate session file every second and closes the log after `record stop`. Stop a running sampler with its original version before upgrading. A failed poll appears as a gap and preserves earlier readings.

`escope cluster history --metric queue-usage` and `--metric breaker-memory` rank sources by current usage and show the peak, time of peak and trend across the latest 60 samples. `cluster overview` shows the busiest pool and breaker with the node name, percentage, usage and limit. These measurements are available from the first sample. The same metric flags work with `escope record pressure` for recordings that include limit data.

After three consecutive increases, **To limit** estimates time to 100% separately for each node and pool or breaker. The WebUI and CLI use the median of pairwise growth rates over up to 12 readings at their actual timestamps. Flat or falling usage, missing data, long gaps, node restarts and changed limits reset the trend. A queue draining or a JVM garbage collection can change the estimate quickly. Use `--metric pressure` for both signals. CSV and JSON include growth in percentage points per hour, seconds to the limit and the sample count.

`escope cluster history --all --peak` selects the highest queue and breaker percentages in each cluster’s first available sample and tracks those node IDs and sources. Add `--metric queue-usage` or `--metric breaker-memory` for a single signal. Use `--node` or `--source` to narrow the candidates. `escope record pressure --peak` selects the leaders in the latest available sample and shows their earlier readings. Missing readings appear as gaps.

`escope cluster history --metric pressure` ranks sources by new events, then by current usage. Use `--metric rejections` or `--metric breaker-trips` for one signal. Filter by node name or ID and exact source name with `--node` and `--source`. CSV and JSON include idle sources. `cluster overview` also shows new and lifetime totals. The first sample, a counter reset or a node restart establishes a baseline. A dash means no comparison is available. `escope record pressure` replays the same history from a new recording. Older logs lack these counters.

`escope cluster history --metric vector-cache` charts the latest 60 readings for the cluster maximum and each node, ordered by peak demand. Each trend runs from oldest to newest on its own scale. Dashes mark missing readings. Use `--node` with a name or ID to compare one node against its cluster. CSV and JSON include growth in percentage points per hour and estimated seconds to 100% for each sample. `escope record vector-cache` replays up to 60 readings from the newest recording or a filename from `escope record status`. Older logs without vector cache samples cannot supply this history.

The dashboard and CLI estimate time to 100% from the latest reading, assuming growth continues at the median rate between pairs of readings. They look for at least three increases in the last 12 samples. A decrease, two flat intervals, a missing value or a long gap interrupts the trend. The estimate describes vector search demand against the cache budget. Actual OS cache residency is unavailable.

`escope node tasks` lists active tasks by node with background operations last. Add `--name` for a node name or ID and `--queries` for searches grouped by request, ranked by elapsed time.

`escope hot-threads` ranks workers by hot readings and peak use. A dash in **Latest** means the worker was absent from that sample. `escope record hot-threads` reads the last 512 KiB of a local recording, independently of browser history.

`escope check` prints available results if a request fails and exits with a nonzero status. A reported cluster issue alone does not change the exit status. Continuous monitoring samples immediately, then reports latency from operations between samples. Shard sizing uses measured traffic once at least two samples are available a second or more apart.

```bash
# View cluster overview
escope cluster
escope cluster ping --alias catalog
escope cluster overview --all
escope cluster history --all --samples 6 --interval 5s --csv
escope cluster history --all --metric jvm --samples 12 --interval 5s
escope cluster history --all --metric recurring-queries --samples 12 --interval 2s
escope cluster history --alias catalog --metric recurring-queries --min-cpu 70 --json
escope cluster history --all --metric recurring-queries --group-by pattern --samples 30 --interval 2s
escope cluster history --alias events --metric recurring-queries --group-by pattern --min-cpu 0 --samples 30 --interval 1s --csv
escope cluster history --alias catalog --metric jvm --node catalog-a --samples 12 --interval 5s --at peak
escope cluster history --all --metric pressure --samples 12 --interval 5s
escope cluster history --all --peak --samples 12 --interval 5s
escope cluster history --alias catalog --metric queue-usage --peak --samples 6
escope cluster history --all --metric queue-usage --samples 12 --interval 5s
escope cluster history --all --metric queue-usage --source search --samples 6
escope cluster history --alias catalog --metric breaker-memory --node catalog-a --samples 6
escope cluster history --alias catalog --metric rejections --node catalog-a --source search --samples 6
escope cluster history --alias events --metric breaker-trips --source parent --samples 6 --csv
escope cluster history --all --metric vector-cache --samples 12 --interval 5s
escope cluster history --alias catalog --metric vector-cache --node catalog-b --samples 6 --csv
escope cluster overview --alias catalog --json
escope cluster caches --alias catalog --samples 2 --interval 2s
escope cluster caches --alias catalog --max-vector-cache
escope cluster hot-threads --alias catalog
escope node hot-threads --alias catalog --node catalog-a --samples 4 --interval 2s
escope hot-threads --type mem

# Single comprehensive health check
escope check

# Continuous monitoring for 5 minutes
escope check --duration 5m

# High-frequency monitoring (1-second intervals)
escope check --duration 10m --interval 1s

# Check node health and metrics
escope node
escope node --role all --metric heap
escope node --alias catalog --metric vector-cache
escope node tasks --alias catalog --name catalog-a
escope node tasks --alias catalog --name catalog-a --queries

# Allow several samples before stopping the background recorder
escope record start --alias catalog --interval 5
escope record status
escope record stop
escope record hot-threads
escope record jvm --node catalog-a --at peak
escope record jvm --node catalog-a --at longest
escope record recurring-queries --min-cpu 75
escope record recurring-queries --group-by pattern --min-cpu 0
escope record jvm --node catalog-a --at 14:32:10
escope record pressure --peak
escope record pressure --node catalog-a
escope record pressure --metric breaker-memory --source parent
escope record vector-cache --node catalog-b
escope record log
```

### Index Monitoring

`escope index` takes two samples two seconds apart across all indices. A dash indicates that the rate or average latency could not be calculated, for example after a counter reset.

**Default index (`escope index use`)** — Detail subcommands (`mapping`, `settings`, `analyzer`, `disk-usage`, `exists`, `cardinality`) can omit `--name` when a default is set. The value is stored in the host config file under `sessions.<hostURL>.default_index`, alongside host credentials and optional calculator snapshot (same host URL key).

```bash
# Show which index/alias is selected for this host (or that none is set)
escope index use

# Remember an index or alias for mapping/settings/analyzer/exists/cardinality
escope index use my-index

# Forget the stored index for this host
escope index use --clear
```

```bash
# List all indices (system indices filtered)
escope index

# Show system indices
escope index system

# Sort indices by size (largest first)
escope index sort size

# Measure performance for one index or alias
escope index --name my-index
# Output:
#
# Search Rate: 12.5 /s
# Index Rate: 3.0 /s
# Query Time: 15.2 ms
# Index Time: 8.5 ms

# Real-time monitoring (updates every 2 seconds)
escope index --name my-index --top
# Output (refreshes continuously without flicker):
#
# Search Rate: 125.5 /s
# Index Rate: 45.2 /s
# Query Time: 12.8 ms
# Index Time: 22.1 ms

# View index field mappings (field path, type, indexed flag)
escope index mapping --name my-index
# Output:
#
# Index: my-index
#
# Fields (N)
# +------------------+----------+-------+
# | Field Path       | Type     | Index |
# +------------------+----------+-------+
# | @timestamp       | date     | true  |
# | message          | text     | true  |
# | status.keyword   | keyword  | true  |
# +------------------+----------+-------+
#
# Nested Fields (M)
# +------------------+----------+-------+
# | Field Path       | Type     | Index |
# +------------------+----------+-------+
# | comments         | nested   | true  |
# | comments.body    | text     | true  |
# +------------------+----------+-------+
#
# Total: ... fields

# Short flags: -n for index or alias
escope index mapping -n my-alias

# View index settings (flattened key/value)
escope index settings --name my-index
# Output:
#
# Index: my-index
#
# +---------------------------+------------------+
# | Setting                   | Value            |
# +---------------------------+------------------+
# | index.number_of_shards    | 1                |
# | index.number_of_replicas  | 1                |
# | index.refresh_interval    | 1s               |
# +---------------------------+------------------+
#
# Total: ... settings

escope index settings -n my-alias

# Documents where a field exists (_count + exists query; use --nested for nested mappings)
escope index exists --name my-index --field user.id
escope index exists -n my-index -f comments.author --nested

# Exact value: term query (e.g. merchant.id = 999); strings, integers, floats, true/false are inferred from --value
escope index exists --name my-index --field merchant.id --value 999
escope index exists -n my-index -f nested.merchantId -v 42 --nested

# Output:
# +-----------+--------+
# | Documents | Exists |
# +-----------+--------+
# | 1.2M      | Yes    |
# +-----------+--------+

# Approximate distinct values (cardinality aggregation; analyzed text usually needs .keyword)
escope index cardinality --name my-index --field status.keyword
escope index cardinality -n my-index -f comments.author.keyword --nested
# Output:
# +-------------------------+
# | Approx. distinct values |
# +-------------------------+
# | 42                      |
# +-------------------------+

# View fields with custom analyzer configuration
escope index analyzer --name my-index

escope index disk-usage --name my-index
```

### Sizing calculator (`escope calculator`)

Calculator field state is stored under **`sessions.<hostURL>`** in the host config (fields, focus, scroll). **Nothing is written automatically** — press **ctrl+s** to save a snapshot.

The first input is **data nodes** (capacity for primaries/replicas); **total nodes** = data nodes + dedicated masters. Cluster-wide read/write totals are **requests per second (rps)**. **RAM per data node** and **disk per data node** (GiB) size the utilization columns and the RAM chart; **page-cache coverage of hot data** is derived from those assumptions and data on each node. Older saved field layouts are upgraded on load where possible.

Select an index with `--index` or use `--from-cluster` with a saved default index to detect dense vector paths, dimensions, quantization and HNSW M. `--field` selects one mapped float HNSW field for the editable model. Use `index/path` for ambiguous names. Without `--field`, the calculator selects the first supported field in alphabetical order.

Use `escope node --metric vector-cache` to rank nodes by search demand. `escope calculator knn --all-indices` and `escope cluster caches` also list each local index’s contribution, including replicas. The reports show the percentage required and memory left or missing for search and the full store separately. Search counts graph files and encoded vectors. Full store includes originals and every other field in those local indices. Elasticsearch reports local files by index. For mixed raw and quantized fields, the raw search share uses index-wide field proportions. Missing measurements can yield **Unknown**. The report estimates capacity for current placements and excludes unassigned copies.

The single-index check compares each node’s actual shard store with its RAM limit minus maximum JVM heap and a reserve. The default reserve is 10% of the smallest shard owner’s RAM, capped at 2 GiB. Adjust it in the dashboard or with `knn --reserve-gib`. Search estimates use Elasticsearch vector file sizes distributed by shard vector count. When file sizes are missing, the report labels estimates based on vector or document counts. Incomplete placement yields **Unknown**. This estimates capacity for the selected index in isolation. Elasticsearch does not report actual page cache residency.

For float HNSW, enable **Plan kNN vector search** in the dashboard or enter positive **kNN dimensions** in the terminal. Use the left and right arrows to select quantization and whether the primary size already includes vector files. Choose `none`, `int8`, `int4` (even dimensions) or `bbq` (at least 64 dimensions). The offline `knn` command starts with zero non-vector data. Set `--primary-gib` for other index data or add `--includes-vectors` for a measured primary size. Live pre-fill uses the inclusive setting.

[Elastic’s HNSW estimates](https://www.elastic.co/docs/deploy-manage/production-guidance/optimize-performance/approximate-knn-search) cover the graph and encoded vectors for search. Full cache adds original vectors for rescoring and other index data. The calculator assumes evenly sized shards and uses the node with the most shard copies, including replicas. RAM targets include half of RAM for heap capped at 31 GiB and a configurable OS reserve (2 GiB by default). These estimates exclude temporary merge space. A plan with unplaced copies requires more data nodes before cache fit can be evaluated.

`--clear` removes only the calculator snapshot for this host and cannot be combined with source flags. `--from-cluster` and `--snapshot` are mutually exclusive.

| Invocation | Initial values |
|--------------|----------------|
| `escope calculator` (no flags) | Last saved snapshot (ctrl+s) for this host, or built-in defaults if none |
| `escope calculator --from-cluster` | Pre-fill from live cluster stats and the optional default index from `escope index use` |
| `escope calculator --index example-v1` | Show live cache fit and pre-fill the interactive model |
| `escope calculator knn --all-indices` | Check shared page cache fit and deficits by node. Optionally set `--reserve-gib` |
| `escope calculator knn --index example-v1` | Print per-field mappings and per-node fit without opening the interactive calculator |
| `escope calculator --snapshot` | Load only from saved snapshot (ctrl+s); error if none for this host |

```bash
escope calculator
# or
escope calc
escope calculator --alias catalog --index example-v1 --field embedding
escope calculator knn --alias catalog --all-indices
escope calculator knn --alias catalog --index example-v1
escope calculator knn --alias events --index example --reserve-gib 0.25
escope calculator knn --dimensions 768 --quantization int8 --documents 10000000 --primary-gib 90
escope calculator knn --dimensions 1024 --quantization bbq --m 32 --vectors-per-doc 2 --data-nodes 3 --shards 6 --replicas 1 --ram-gib 64 --disk-gib 2000 --reserve-gib 4
# Live cluster pre-fill (requires reachable cluster; optional escope index use default index)
escope calculator --from-cluster

# Load only from stored snapshot
escope calculator --snapshot

# Remove calculator snapshot for this host (see --help)
escope calculator --clear
```

### Garbage Collection Monitoring

`escope node gc` shows current heap usage. Add `--name` for lifetime collector statistics. Use `--samples` and `--interval` for the combined CPU, heap and GC pressure chart, net heap changes across collection intervals and a collector breakdown for a single node.

```bash
escope node gc --name data-node-1 --samples 12 --interval 5s --at 4
escope node gc --alias catalog --name catalog-a --samples 12 --interval 2s --at longest

# Show GC info for all nodes (sorted by heap usage)
escope node gc
# Output:
# ┌──────────────┬──────────────────┬─────────────────────────┐
# │ Heap Usage % │ Heap Pressure    │ Name                    │
# ├──────────────┼──────────────────┼─────────────────────────┤
# │ 75.3%        │ Medium           │ data-node-1             │
# │ 68.2%        │ Low              │ data-node-2             │
# │ 45.1%        │ Low              │ master-node-1           │
# └──────────────┴──────────────────┴─────────────────────────┘
# Total Nodes: 3
# High Usage (≥80%): 0 (0.0%)
# Medium Usage (60-79%): 2 (66.7%)
# Low Usage (<60%): 1 (33.3%)

# Show detailed GC info for specific node
escope node gc --name=data-node-1

# Analyze node distribution and balance
escope node dist
# Output:
# ┌─────────┬─────────┬───────┬────────┬──────────────┬──────────────────────┐
# │ Primary │ Replica │ Total │ Indices│ IP           │ Name                 │
# ├─────────┼─────────┼───────┼────────┼──────────────┼──────────────────────┤
# │ 15      │ 12      │ 27    │ 8      │ 192.168.1.10 │ elasticsearch-node-1 │
# │ 14      │ 13      │ 27    │ 8      │ 192.168.1.11 │ elasticsearch-node-2 │
# │ 3       │ 0       │ 3     │ 1      │ 192.168.1.12 │ elasticsearch-master │
# └─────────┴─────────┴───────┴────────┴──────────────┴──────────────────────┘
#
# Balance Analysis:
# Most loaded node: elasticsearch-node-1 - 192.168.1.10 (27 shards)
# Least loaded node: elasticsearch-master - 192.168.1.12 (3 shards)
# Balance ratio: 11.1%
# Status: Well balanced
#
# GC Statistics:
#   Young GC:       1250 count / 15.2s total (12.2ms avg)
#   Old GC:         45 count / 8.5s total (188.9ms avg)
#   G1 concurrent:  2 count / 1.2s total (600ms avg)
#
# Performance:
#   GC Frequency:   12.5/min
#   GC Throughput:  98.5%
#   Heap Pressure:  Medium
```

### Shard Monitoring
```bash
# View shard status
escope shard

# Show system shards
escope shard system

# View shard distribution across nodes
escope shard dist

# Sort shards by size
escope shard sort size

# Sort shards by state
escope shard sort state
```

### Advanced Analysis
```bash
# Lucene segment analysis (overview of all indices)
escope lucene
# Output:
# ┌──────────┬──────────────┬──────────────┬───────────────┬───────────┬──────────────────────┐
# │ Segments │ Total Memory │ Terms Memory │ Stored Memory │ DocValues │ Index                │
# ├──────────┼──────────────┼──────────────┼───────────────┼───────────┼──────────────────────┤
# │ 10       │ 359.1kb      │ 0b           │ 0b            │ 0b        │ indexName1           │
# │ 2        │ 45.3kb       │ 0b           │ 0b            │ 0b        │ indexName2           │
# └──────────┴──────────────┴──────────────┴───────────────┴───────────┴──────────────────────┘

# Detailed memory breakdown for specific index
escope lucene --name indexName
# Output:
# [Table showing index]
#
# # Index: indexName
#    Segments: 10
#    Total Memory: 359.1kb
#    Index Memory:
#    Memory Breakdown:
#      • Terms (Inverted Index): 0b
#      • Stored Fields: 0b
#      • DocValues: 0b
#      • Points (Numeric): 0b
#      • Norms: 0b
#      • Fixed BitSet: 359.1kb
#      • Version Map: 0b

# Segment analysis per index
escope segments
# Output:
# ┌──────────┬────────────┬──────────────┬──────────────────────────┐
# │ Segments │ Total Size │ Avg Size/Seg │ Index                    │
# ├──────────┼────────────┼──────────────┼──────────────────────────┤
# │ 24       │ 38mb       │ 1.6mb        │ indexName1               │
# │ 10       │ 373mb      │ 37mb         │ indexName2               │
# └──────────┴────────────┴──────────────┴──────────────────────────┘

# Analyze text using an analyzer
escope analyze title "Hello World" --index my-index --type field
escope analyze sku "Café-Laptop_AB/0042" --alias catalog --index example-v1 --type field
escope analyze sku "Laptop" --alias catalog --index example-v1 --type search
escope analyze sku_parts "Café-Laptop_AB/0042" --alias catalog --index example-v1 --type tokenizer
escope analyze standard "Hello World"
# Output:
# +----------+------------+-------+-----+-------+
# | Position | Type       | Start | End | Token |
# +----------+------------+-------+-----+-------+
# | 0        | <ALPHANUM> | 0     | 5   | hello |
# | 1        | <ALPHANUM> | 6     | 11  | world |
# +----------+------------+-------+-----+-------+

# Analyze text with a tokenizer
escope analyze whitespace "Hello World Test" --type tokenizer
# Output:
# +----------+------+-------+-----+-------+
# | Position | Type | Start | End | Token |
# +----------+------+-------+-----+-------+
# | 0        | word | 0     | 5   | Hello |
# | 1        | word | 6     | 11  | World |
# | 2        | word | 12    | 16  | Test  |
# +----------+------+-------+-----+-------+

# Analyze term vectors for a document
escope termvectors my-index doc123 --fields content,title
# Output:
# TERM VECTORS SUMMARY
# ─────────────────────
# Total Terms: 12
# Fields Analyzed: 2
# Highest Frequency: 5
#
# FIELD BREAKDOWN
# ────────────────
#    • content: 8 terms
#    • title: 4 terms
#
# Field: content (8 terms)
# +----------------+-----------+
# | Term           | Frequency |
# +----------------+-----------+
# | elasticsearch  | 5         |
# | search         | 3         |
# | data           | 2         |
# | index          | 2         |
# +----------------+-----------+
#
# Field: title (4 terms)
# +----------------+-----------+
# | Term           | Frequency |
# +----------------+-----------+
# | guide          | 1         |
# | elasticsearch  | 1         |
# +----------------+-----------+

# Search for specific term in document fields
escope termvectors my-index doc123 "elasticsearch" --fields content,title
# Output:
# SEARCH TERM FOUND!
#
# Term: elasticsearch
# +---------+-----------+
# | Field   | Frequency |
# +---------+-----------+
# | content | 5         |
# | title   | 1         |
# +---------+-----------+
```

### Upgrade

`escope upgrade` checks the latest GitHub release and uses `go install` to update the installed executable. It saves the installed version in the host config file. Stop any active sampler with its original binary first. Restart the web server with the updated binary to load the new dashboard.

```bash
escope upgrade
```

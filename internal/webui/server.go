package webui

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/services"
)

//go:embed static
var files embed.FS

type Cluster struct {
	DisplayName string
	Alias       string
	Host        string
	Client      *elasticsearch.Client
}

func SavedCluster(alias string, cfg config.ConnectionConfig) Cluster {
	c := Cluster{Alias: alias, DisplayName: strings.TrimSpace(cfg.DisplayName), Host: cfg.Host}
	if config.ValidHost(cfg.Host) {
		c.Client = elastic.NewClient(cfg.Host, cfg.Username, cfg.Password, cfg.Secure)
	}
	return c
}

type clusterLabel struct {
	Alias       string `json:"alias"`
	DisplayName string `json:"displayName,omitempty"`
}

type catalog struct {
	jvm      []monitor.JVMTracker
	traffic  []services.TrafficWindow
	clusters []Cluster
	labels   []clusterLabel
	version  string
}

func (s *toolServer) replace(clusters []Cluster) {
	list := &catalog{
		clusters: clusters,
		labels:   make([]clusterLabel, len(clusters)),
		traffic:  make([]services.TrafficWindow, len(clusters)),
		jvm:      make([]monitor.JVMTracker, len(clusters)),
		version:  rand.Text(),
	}
	for i, c := range clusters {
		list.labels[i] = clusterLabel{Alias: c.Alias, DisplayName: c.DisplayName}
	}
	s.catalog.Store(list)
}

func (s *toolServer) current(w http.ResponseWriter, r *http.Request) *catalog {
	list := s.catalog.Load()
	if key := r.Header.Get(constants.WebCatalogHeader); key != "" && key != list.version {
		http.Error(w, constants.WebStaleCatalog, http.StatusConflict)
		return nil
	}
	return list
}

func Handler(clusters []Cluster, timeout time.Duration, bind string, access Access) http.Handler {
	assets, _ := fs.Sub(files, "static")
	mux := http.NewServeMux()
	tools := &toolServer{access: access}
	tools.replace(clusters)
	tools.timeout.Store(int64(timeout))
	mux.HandleFunc(constants.WebToolRoute, tools.serve)

	mux.Handle("GET /", http.FileServerFS(assets))
	mux.HandleFunc("GET "+constants.WebClusterPath, func(w http.ResponseWriter, r *http.Request) {
		list := tools.catalog.Load()
		w.Header().Set(constants.WebCatalogHeader, list.version)
		writeJSON(w, list.labels)
	})
	const snapshotRoute = "GET " + constants.WebClusterPath + "/{id}"
	clusterRequest := func(w http.ResponseWriter, r *http.Request) {
		list := tools.current(w, r)
		if list == nil {
			return
		}
		clusters := list.clusters
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id < 0 || id >= len(clusters) {
			http.NotFound(w, r)
			return
		}
		client := clusters[id].Client
		if client == nil {
			http.Error(w, constants.WebBadHost, http.StatusBadGateway)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Duration(tools.timeout.Load()))
		defer cancel()
		if r.Pattern == snapshotRoute+constants.WebTasksPath {
			capture, err := monitor.LoadTasks(ctx, client)
			if err != nil {
				http.Error(w, constants.TasksUnavailable, http.StatusBadGateway)
				return
			}
			writeJSON(w, capture)
			return
		}
		if r.Pattern == snapshotRoute+constants.WebHotThreadsPath {
			hotThreads(ctx, w, r, client)
			return
		}
		snap, err := monitor.Collect(ctx, elastic.NewClientWrapper(client), &list.traffic[id])
		list.jvm[id].Snapshot(snap)
		if err != nil {
			if ctx.Err() != nil {
				http.Error(w, constants.WebTimeout, http.StatusGatewayTimeout)
			} else {
				http.Error(w, constants.ClusterUnavailable, http.StatusBadGateway)
			}
			return
		}
		writeJSON(w, snap)
	}

	mux.HandleFunc(snapshotRoute, clusterRequest)
	mux.HandleFunc(snapshotRoute+constants.WebHotThreadsPath, clusterRequest)
	mux.HandleFunc(snapshotRoute+constants.WebTasksPath, clusterRequest)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.Host)
		site := r.Header.Get("Sec-Fetch-Site")
		local := host == bind || (host == "localhost" && net.ParseIP(bind).IsLoopback())
		if !local || (site != "" && site != "none" && site != "same-origin") {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		mux.ServeHTTP(w, r)
	})
}

var nodeIDPattern = regexp.MustCompile(constants.WebNodeIDPattern)

func hotThreads(ctx context.Context, w http.ResponseWriter, r *http.Request, client *elasticsearch.Client) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, constants.WebInvalidInput, http.StatusBadRequest)
		return
	}
	var node string
	if ids, ok := q[constants.WebHotThreadsNode]; ok {
		if len(ids) != 1 || !nodeIDPattern.MatchString(ids[0]) || ids[0] == constants.WebAllNodes || ids[0] == constants.WebLocalNode || ids[0] == constants.WebMasterNode {
			http.Error(w, constants.WebInvalidInput, http.StatusBadRequest)
			return
		}
		node = ids[0]
	}
	threads, err := monitor.HotThreads(ctx, client, node, q.Get(constants.TypeField))
	if errors.Is(err, monitor.ErrThreadMode) {
		http.Error(w, constants.WebInvalidInput, http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, constants.HotThreadsUnavailable, http.StatusBadGateway)
		return
	}
	if q.Get(constants.WebThreadFormat) == constants.WebThreadSummary {
		writeJSON(w, monitor.ParseThreads(threads))
		return
	}
	writeJSON(w, threads)
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

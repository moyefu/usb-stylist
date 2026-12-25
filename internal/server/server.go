package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"usb-stylist/internal/icons"
	"usb-stylist/internal/readme"
	"usb-stylist/internal/usb"
	"usb-stylist/internal/winapi"
)

const sessionCookieName = "usb_stylist_token"

type Server struct {
	token       string
	defaultRoot string
	webFS       fs.FS
	iconMgr     *icons.Manager
	shutdownCh  chan struct{}
	shutdownOnce sync.Once

	hbMu     sync.Mutex
	lastBeat time.Time
	hasBeat  bool
}

func New(defaultRoot string, webFS fs.FS, fixedToken string) *Server {
	tok := strings.TrimSpace(fixedToken)
	if tok == "" {
		b := make([]byte, 24)
		_, _ = rand.Read(b)
		tok = hex.EncodeToString(b)
	}
	return &Server{
		token:       tok,
		defaultRoot: winapi.NormalizeDriveRoot(defaultRoot),
		webFS:       webFS,
		iconMgr:     icons.NewManager(),
		shutdownCh:  make(chan struct{}),
		lastBeat:    time.Now(),
	}
}

func (s *Server) Token() string {
	return s.token
}

func (s *Server) ShutdownChan() <-chan struct{} {
	return s.shutdownCh
}

func (s *Server) RequestShutdown() {
	s.shutdownOnce.Do(func() {
		close(s.shutdownCh)
	})
}

func (s *Server) LastHeartbeat() (time.Time, bool) {
	s.hbMu.Lock()
	defer s.hbMu.Unlock()
	return s.lastBeat, s.hasBeat
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	fileServer := http.FileServer(http.FS(s.webFS))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			if qTok := r.URL.Query().Get("token"); qTok != "" {
				if subtle.ConstantTimeCompare([]byte(qTok), []byte(s.token)) == 1 {
					http.SetCookie(w, &http.Cookie{
						Name:     sessionCookieName,
						Value:    s.token,
						Path:     "/",
						HttpOnly: true,
						SameSite: http.SameSiteStrictMode,
					})
					http.Redirect(w, r, "/", http.StatusFound)
					return
				}
				http.Error(w, "invalid token", http.StatusForbidden)
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		fileServer.ServeHTTP(w, r)
	})

	// API routes (all require auth token via cookie or X-Auth-Token header)
	mux.HandleFunc("/api/drives", s.auth(s.handleDrives))
	mux.HandleFunc("/api/autorun", s.auth(s.handleAutorun))
	mux.HandleFunc("/api/folders/tree", s.auth(s.handleFoldersTree))
	mux.HandleFunc("/api/folders/config", s.auth(s.handleFoldersConfig))
	mux.HandleFunc("/api/icons/list", s.auth(s.handleIconsList))
	mux.HandleFunc("/api/icons/rescan", s.auth(s.handleIconsRescan))
	mux.HandleFunc("/api/icons/file", s.auth(s.handleIconsFile))
	mux.HandleFunc("/api/icons/convert", s.auth(s.handleIconsConvert))
	mux.HandleFunc("/api/readme/preview", s.auth(s.handleReadmePreview))
	mux.HandleFunc("/api/readme/apply", s.auth(s.handleReadmeApply))
	mux.HandleFunc("/api/system/refresh-cache", s.auth(s.handleRefreshCache))
	mux.HandleFunc("/api/system/restart-explorer", s.auth(s.handleRestartExplorer))
	mux.HandleFunc("/api/system/heartbeat", s.auth(s.handleHeartbeat))
	mux.HandleFunc("/api/system/shutdown", s.auth(s.handleShutdown))

	return mux
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-Auth-Token")
		if got == "" {
			if c, err := r.Cookie(sessionCookieName); err == nil {
				got = c.Value
			}
		}
		if got == "" {
			got = r.URL.Query().Get("token")
		}
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r)
	}
}

func (s *Server) resolveRoot(qRoot string) string {
	if strings.TrimSpace(qRoot) == "" {
		return s.defaultRoot
	}
	return winapi.NormalizeDriveRoot(qRoot)
}

func (s *Server) handleDrives(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	drives, err := winapi.ListDrives(s.defaultRoot)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"defaultRoot": s.defaultRoot,
		"drives":      drives,
	})
}

func (s *Server) handleAutorun(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		root := s.resolveRoot(r.URL.Query().Get("root"))
		cfg, err := usb.GetAutorun(root)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, cfg)
	case http.MethodPost:
		var req usb.AutorunSaveRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		req.Root = s.resolveRoot(req.Root)
		cfg, err := usb.SaveAutorun(req)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, cfg)
	case http.MethodDelete:
		root := s.resolveRoot(r.URL.Query().Get("root"))
		if err := usb.ResetAutorun(root); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		cfg, _ := usb.GetAutorun(root)
		writeJSON(w, http.StatusOK, cfg)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleFoldersTree(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	root := s.resolveRoot(r.URL.Query().Get("root"))
	parent := r.URL.Query().Get("parent")
	nodes, err := usb.ListFolderChildren(root, parent)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func (s *Server) handleFoldersConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		root := s.resolveRoot(r.URL.Query().Get("root"))
		rel := r.URL.Query().Get("path")
		cfg, err := usb.GetFolderConfig(root, rel)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, cfg)
	case http.MethodPost:
		var req usb.FolderSaveRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		req.Root = s.resolveRoot(req.Root)
		cfg, err := usb.SaveFolderConfig(req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, cfg)
	case http.MethodDelete:
		root := s.resolveRoot(r.URL.Query().Get("root"))
		rel := r.URL.Query().Get("path")
		if err := usb.ResetFolderConfig(root, rel); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		cfg, _ := usb.GetFolderConfig(root, rel)
		writeJSON(w, http.StatusOK, cfg)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleIconsList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	root := s.resolveRoot(q.Get("root"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	res, err := s.iconMgr.List(root, q.Get("q"), q.Get("category"), q.Get("group"), offset, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleIconsRescan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	root := s.resolveRoot(r.URL.Query().Get("root"))
	items, err := s.iconMgr.Rescan(root)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": len(items)})
}

func (s *Server) handleIconsFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	root := s.resolveRoot(r.URL.Query().Get("root"))
	rel := r.URL.Query().Get("path")
	full, err := icons.ResolveIconFile(root, rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/x-icon")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeFile(w, r, full)
}

func (s *Server) handleIconsConvert(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传数据失败: "+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "未选择图片文件")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, 20<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	root := s.resolveRoot(r.FormValue("root"))
	outName := strings.TrimSpace(r.FormValue("name"))
	if outName == "" && header != nil {
		outName = header.Filename
	}
	fitMode := r.FormValue("fitMode")
	radiusPct, _ := strconv.Atoi(r.FormValue("radiusPct"))

	item, err := s.iconMgr.ConvertImageToICO(root, data, outName, fitMode, radiusPct)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleReadmePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req readme.PreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Root = s.resolveRoot(req.Root)
	res, err := readme.Preview(req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleReadmeApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req readme.PreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Root = s.resolveRoot(req.Root)
	res, err := readme.Apply(req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRefreshCache(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	root := s.resolveRoot(r.URL.Query().Get("root"))
	winapi.NotifyDriveChanged(root)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRestartExplorer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := winapi.RestartExplorer(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	s.hbMu.Lock()
	s.lastBeat = time.Now()
	s.hasBeat = true
	s.hbMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	go func() {
		time.Sleep(120 * time.Millisecond)
		s.RequestShutdown()
	}()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

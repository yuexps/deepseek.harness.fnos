package main

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var WebFS embed.FS

const basePath = "/app/deepseek-harness"

func InitRoutes(r *gin.Engine) {
	base := r.Group(basePath)

	// 注册飞牛网关直连 WebUI 代理路由
	InitFnGateway(base)

	api := base.Group("/api")
	{
		api.GET("/ws", handleWS)
		api.POST("/action", handleAction)
		api.GET("/check-update", handleCheckUpdate)
		api.GET("/deploy/versions", handleListDshVersions)
		api.GET("/logs", handleGetLogs)
		api.DELETE("/logs", handleDeleteLogs)
		api.GET("/logs/download", handleDownloadLogs)
		api.GET("/config", handleGetConfig)
		api.POST("/config", handleSaveConfig)
		api.GET("/env-vars", handleGetEnvVars)
		api.POST("/env-vars", handleSaveEnvVars)
		api.GET("/account/status", handleAccountStatus)
		api.GET("/account/pool", handleAccountPoolList)
		api.POST("/account/switch", handleAccountSwitch)
		api.DELETE("/account/pool/:id", handleAccountPoolDelete)
		api.POST("/account/login/start", handleAccountLoginStart)
		api.POST("/account/login/confirm", handleAccountLoginConfirm)
		api.POST("/account/logout", handleAccountLogout)
		api.GET("/workspace/list", handleGetWorkspaces)
		api.GET("/plugins", handleListPlugins)
		api.GET("/plugins/status", handlePluginStatus)
		api.POST("/plugins/preview", handlePluginPreview)
		api.POST("/plugins/run", handlePluginRun)
		api.POST("/plugins/toggle", handlePluginToggle)
		api.POST("/plugins/cancel", handlePluginCancel)
		api.GET("/snapshots", handleListSnapshots)
		api.POST("/snapshots", handleCreateSnapshot)
		api.POST("/snapshots/cancel", handleCancelSnapshot)
		api.POST("/snapshots/:id/restore", handleRestoreSnapshot)
		api.DELETE("/snapshots/:id", handleDeleteSnapshot)
	}

	sub, err := fs.Sub(WebFS, "frontend/dist")
	if err != nil {
		LogFatal("[API] 静态前端资源装载失败: %s", err)
	}
	fileServer := http.FileServer(http.FS(sub))

	base.GET("/", func(c *gin.Context) {
		c.Request.URL.Path = "/"
		fileServer.ServeHTTP(c.Writer, c.Request)
	})

	r.NoRoute(func(c *gin.Context) {
		// 飞牛网关直连 WebUI 请求交由网关代理处理
		if strings.HasPrefix(c.Request.URL.Path, fnGatewayPrefix) {
			handleFnGateway(c)
			return
		}

		// 未知 API 路径返回 404 JSON，不回退首页
		if strings.HasPrefix(c.Request.URL.Path, basePath+"/api/") {
			c.JSON(http.StatusNotFound, gin.H{"message": "接口不存在"})
			return
		}
		fp := strings.TrimPrefix(c.Request.URL.Path, basePath)
		if fp == "" {
			fp = "/"
		}
		f, err := sub.Open(strings.TrimPrefix(fp, "/"))
		if err == nil {
			f.Close()
			c.Request.URL.Path = fp
			fileServer.ServeHTTP(c.Writer, c.Request)
			return
		}
		c.Request.URL.Path = "/"
		fileServer.ServeHTTP(c.Writer, c.Request)
	})
}

// ApiResponse 统一 API 响应契约
type ApiResponse struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	Data      any    `json:"data,omitempty"`
	Timestamp int64  `json:"timestamp,omitempty"`
}

func OK(c *gin.Context, data any) {
	OKMsg(c, "success", data)
}

func OKMsg(c *gin.Context, msg string, data any) {
	c.JSON(http.StatusOK, ApiResponse{
		Code:      0,
		Message:   msg,
		Data:      data,
		Timestamp: time.Now().UnixMilli(),
	})
}

func Fail(c *gin.Context, status int, msg string) {
	c.JSON(status, ApiResponse{
		Code:      status,
		Message:   msg,
		Timestamp: time.Now().UnixMilli(),
	})
}

func statusPayload() gin.H {
	status, uptime, lastMsg, version, buildTime, targetVersion, startedAt := state.Snapshot()
	cfg := GetConfig()

	port := cfg.GetProxyPort()
	appURL := ":" + strconv.Itoa(port) + "/"
	if status == StatusRunning {
		if token := GetCurrentLaunchToken(); token != "" {
			appURL = ":" + strconv.Itoa(port) + "/?token=" + url.QueryEscape(token)
		}
	}

	serverPort := cfg.GetServerPort()
	var pidVal any
	if status == StatusRunning || status == StatusStarting {
		if pid := GetActiveDshPid(serverPort); pid > 0 {
			pidVal = pid
		}
	}

	var verVal any
	if version != "" {
		verVal = version
	}

	var buildTimeVal any
	if buildTime != "" {
		buildTimeVal = buildTime
	}

	var uptimeVal any
	if uptime != "" {
		uptimeVal = uptime
	}

	var appVerVal any
	var appRemoteVerVal any
	appHasUpdate := false
	if appVer := globalAppVer; appVer != "" {
		appVerVal = appVer
		appHasUpdate = checkAppHasUpdate(appVer)
		if remoteVer := getAppRemoteVersion(); remoteVer != "" {
			appRemoteVerVal = remoteVer
		}
	}

	cpuVal, memVal := GetCachedDshUsage()

	return gin.H{
		"name":               "DeepSeek Harness",
		"version":            verVal,
		"app_version":        appVerVal,
		"app_remote_version": appRemoteVerVal,
		"app_has_update":     appHasUpdate,
		"target_version":     targetVersion,
		"status":             status,
		"uptime":             uptimeVal,
		"started_at":         startedAt,
		"server_port":        serverPort,
		"server_time":        time.Now().Unix(),
		"build_time":         buildTimeVal,
		"app_url":            appURL,
		"pid":                pidVal,
		"cpu":                cpuVal,
		"memory":             memVal,
		"last_message":       lastMsg,
	}
}

// wsUpgrader WebSocket 升级器（允许任意 Origin）
var wsUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

// wsMsg WebSocket 消息：统一信封结构
type wsMsg struct {
	Type      string `json:"type"`
	Data      any    `json:"data"`
	Timestamp int64  `json:"timestamp"`
}

// handleWS WebSocket：状态与日志实时推送及双向心跳
func handleWS(c *gin.Context) {
	conn, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		LogWarning("[API] WebSocket 连接升级失败: %s", err)
		return
	}
	defer conn.Close()

	// gorilla/websocket 不允许多协程并发写
	var writeMu sync.Mutex
	sendMsg := func(msgType string, data any) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.WriteJSON(wsMsg{
			Type:      msgType,
			Data:      data,
			Timestamp: time.Now().UnixMilli(),
		})
	}

	// 连接即推送最新快照
	initStatus := statusPayload()
	sendMsg("status", initStatus)
	sendMsg("usage", gin.H{"cpu": initStatus["cpu"], "memory": initStatus["memory"]})
	sendMsg("workspace", GetWorkspaces())
	sendMsg("plugin", pluginStatusPayload())
	if snapSummary, err := ListSnapshots(); err == nil {
		sendMsg("snapshot", snapSummary)
	}
	if currentProgress := GetCurrentSnapshotProgress(); currentProgress.Active {
		sendMsg("snapshot_progress", currentProgress)
	}

	// 事件驱动：状态与日志变更即时推送
	stateCh, unsubscribeState := state.SubscribeState(16)
	defer unsubscribeState()
	logCh, unsubscribeLog := SubscribeLog(256)
	defer unsubscribeLog()
	wsCh, unsubscribeWs := SubscribeWorkspace(16)
	defer unsubscribeWs()
	pluginCh, unsubscribePlugin := SubscribePlugin(16)
	defer unsubscribePlugin()
	snapCh, unsubscribeSnap := SubscribeSnapshot(16)
	defer unsubscribeSnap()
	snapProgressCh, unsubscribeSnapProgress := SubscribeSnapshotProgress(32)
	defer unsubscribeSnapProgress()
	usageCh, unsubscribeUsage := SubscribeUsage(16)
	defer unsubscribeUsage()

	// 读循环：消费客户端 ping 等应用层控制帧并检测断开
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			var inMsg struct {
				Type string `json:"type"`
			}
			if err := conn.ReadJSON(&inMsg); err != nil {
				return
			}
			if inMsg.Type == "ping" {
				sendMsg("pong", gin.H{"server_time": time.Now().Unix()})
			}
		}
	}()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-done:
			return
		case <-stateCh:
			sendMsg("status", statusPayload())
		case chunk := <-logCh:
			sendMsg("log", chunk)
		case <-wsCh:
			sendMsg("workspace", GetWorkspaces())
		case <-pluginCh:
			sendMsg("plugin", pluginStatusPayload())
		case <-snapCh:
			if snapSummary, err := ListSnapshots(); err == nil {
				sendMsg("snapshot", snapSummary)
			}
		case p := <-snapProgressCh:
			sendMsg("snapshot_progress", p)
		case u := <-usageCh:
			sendMsg("usage", u)
		case <-heartbeat.C:
			writeMu.Lock()
			_ = conn.WriteMessage(websocket.PingMessage, nil)
			writeMu.Unlock()
		}
	}
}

func handleAction(c *gin.Context) {
	var req struct {
		Action        string `json:"action"`
		TargetVersion string `json:"target_version"`
		KeepPlugins   bool   `json:"keep_plugins"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "参数错误")
		return
	}

	switch req.Action {
	case "start", "stop", "restart":
		if state.Status() == StatusBuilding {
			Fail(c, http.StatusConflict, "正在部署更新中，请稍候再试")
			return
		}
		if state.Status() == StatusSnapshotting {
			Fail(c, http.StatusConflict, "正在快照维护中，请稍候再试")
			return
		}
		if state.Status() == StatusStarting && req.Action == "start" {
			Fail(c, http.StatusConflict, "服务正在启动中，请稍候")
			return
		}
		var err error
		switch req.Action {
		case "start":
			err = Start()
		case "stop":
			err = Stop()
			if err == nil {
				SetLastRunState(StatusStopped)
			}
		case "restart":
			err = Restart()
		}
		if err != nil {
			Fail(c, actionErrStatus(err), err.Error())
			return
		}
	case "upgrade", "deploy", "repair":
		if state.Status() == StatusBuilding {
			Fail(c, http.StatusConflict, "正在部署更新中，请稍候再试")
			return
		}
		if state.Status() == StatusSnapshotting {
			Fail(c, http.StatusConflict, "正在快照维护中，请稍候再试")
			return
		}
		switch req.Action {
		case "upgrade":
			Upgrade()
		case "deploy":
			targetVersion := strings.TrimSpace(req.TargetVersion)
			if targetVersion == "" {
				Fail(c, http.StatusBadRequest, "请选择要部署的 DSH 版本")
				return
			}
			DeployVersion(targetVersion)
		case "repair":
			RepairCurrent(req.KeepPlugins)
		}
	default:
		Fail(c, http.StatusBadRequest, "未知操作: "+req.Action)
		return
	}

	var msg string
	switch req.Action {
	case "start":
		msg = "服务正在启动…"
	case "stop":
		msg = "服务已停止"
	case "restart":
		msg = "服务正在重启…"
	case "upgrade":
		msg = "开始拉取远程更新并部署…"
	case "deploy":
		msg = "开始在线部署 DSH…"
	case "repair":
		msg = "开始重置修复当前 DSH 版本…"
	}

	OKMsg(c, msg, statusPayload())
}

func handleCheckUpdate(c *gin.Context) {
	res, err := CheckUpdate()
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OKMsg(c, res.Message, res)
}

func handleListDshVersions(c *gin.Context) {
	res, err := ListDshVersions()
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, res)
}

// actionErrStatus 将动作前置错误映射为合适的 HTTP 状态码
func actionErrStatus(err error) int {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "运行环境未就绪"), strings.Contains(msg, "未就绪"):
		return http.StatusNotFound
	case strings.Contains(msg, "部署中"), strings.Contains(msg, "更新中"), strings.Contains(msg, "启动中"), strings.Contains(msg, "运行中"):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

type LogPayload struct {
	Lines   []string `json:"lines"`
	Content string   `json:"content"`
}

// readLastNLines 高效获取日志文件末尾的最新 N 行
func readLastNLines(path string, maxLines int) ([]string, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return nil, "", err
	}
	size := stat.Size()
	if size == 0 {
		return []string{}, "", nil
	}

	// 若文件较小（<= 512KB），直接全量读取并截取后 N 行
	if size <= 512*1024 {
		data, err := io.ReadAll(file)
		if err != nil {
			return nil, "", err
		}
		rawLines := strings.Split(string(data), "\n")
		var lines []string
		for _, l := range rawLines {
			if l != "" {
				lines = append(lines, l+"\n")
			}
		}
		if len(lines) > maxLines {
			lines = lines[len(lines)-maxLines:]
		}
		return lines, strings.Join(lines, ""), nil
	}

	// 若文件较大，从尾部逆向读取最多 256KB
	readSize := int64(256 * 1024)
	if readSize > size {
		readSize = size
	}
	buf := make([]byte, readSize)
	_, err = file.ReadAt(buf, size-readSize)
	if err != nil && err != io.EOF {
		return nil, "", err
	}

	raw := string(buf)
	if readSize < size {
		// 丢弃第一条可能截断的不完整半行
		if idx := strings.IndexByte(raw, '\n'); idx >= 0 {
			raw = raw[idx+1:]
		}
	}

	rawLines := strings.Split(raw, "\n")
	var lines []string
	for _, l := range rawLines {
		if l != "" {
			lines = append(lines, l+"\n")
		}
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines, strings.Join(lines, ""), nil
}

func handleGetLogs(c *gin.Context) {
	limitStr := c.DefaultQuery("limit", "300")
	limit, err := strconv.Atoi(limitStr)
	if err != nil || limit <= 0 {
		limit = 300
	}
	lines, content, err := readLastNLines(GetLogFilePath(), limit)
	if err != nil {
		if os.IsNotExist(err) {
			OK(c, LogPayload{Lines: []string{}, Content: ""})
			return
		}
		Fail(c, http.StatusInternalServerError, "读取日志失败: "+err.Error())
		return
	}
	OK(c, LogPayload{Lines: lines, Content: content})
}

func handleDeleteLogs(c *gin.Context) {
	if err := ClearLogs(); err != nil {
		Fail(c, http.StatusInternalServerError, "清空日志失败: "+err.Error())
		return
	}
	OKMsg(c, "运行日志已清空", true)
}

func handleDownloadLogs(c *gin.Context) {
	c.FileAttachment(GetLogFilePath(), "harness.log")
}

func handleGetConfig(c *gin.Context) {
	OK(c, GetConfig())
}

// handleGetEnvVars 读取自定义环境变量
func handleGetEnvVars(c *gin.Context) {
	items, err := ReadDshEnvVars()
	if err != nil {
		Fail(c, http.StatusInternalServerError, "读取环境变量文件失败: "+err.Error())
		return
	}
	OK(c, gin.H{"items": items})
}

// handleSaveEnvVars 覆盖保存自定义环境变量
func handleSaveEnvVars(c *gin.Context) {
	var req struct {
		Items []EnvVarItem `json:"items"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "参数错误: "+err.Error())
		return
	}
	if err := ValidateEnvVars(req.Items); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := WriteDshEnvVars(req.Items); err != nil {
		Fail(c, http.StatusInternalServerError, "保存环境变量失败: "+err.Error())
		return
	}
	LogInfo("[环境变量] 已保存 %d 项自定义变量", len(req.Items))
	OK(c, gin.H{"count": len(req.Items)})
}

// checkPortAvailable 检测 TCP 端口是否可用
func checkPortAvailable(port int) error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return err
	}
	_ = ln.Close()
	return nil
}

func handleSaveConfig(c *gin.Context) {
	var cfg Config
	if err := c.ShouldBindJSON(&cfg); err != nil {
		Fail(c, http.StatusBadRequest, "参数错误: "+err.Error())
		return
	}

	if cfg.ServerPort < 1 || cfg.ServerPort > 65535 || cfg.ProxyPort < 1 || cfg.ProxyPort > 65535 {
		Fail(c, http.StatusBadRequest, "端口号必须在 1 ~ 65535 之间")
		return
	}

	cfg.AccessMode = strings.TrimSpace(cfg.AccessMode)
	cfg.ReverseProxyURL = strings.TrimSpace(cfg.ReverseProxyURL)
	if cfg.AccessMode == "" {
		if cfg.ReverseProxyURL != "" {
			cfg.AccessMode = "custom"
		} else {
			cfg.AccessMode = "fngateway"
		}
	}
	switch cfg.AccessMode {
	case "fngateway", "port", "custom":
	default:
		Fail(c, http.StatusBadRequest, "不支持的访问方式: "+cfg.AccessMode)
		return
	}

	cfg.AccessPassword = strings.TrimSpace(cfg.AccessPassword)
	if cfg.AccessMode == "port" && cfg.AccessPassword == "" {
		Fail(c, http.StatusBadRequest, "网关+端口模式下必须设置反代访问密码")
		return
	}
	if cfg.AccessMode == "custom" {
		if cfg.ReverseProxyURL == "" {
			Fail(c, http.StatusBadRequest, "自定义模式下必须填写外部访问地址")
			return
		}
		lowerURL := strings.ToLower(cfg.ReverseProxyURL)
		if !strings.HasPrefix(lowerURL, "http://") && !strings.HasPrefix(lowerURL, "https://") {
			Fail(c, http.StatusBadRequest, "外部访问地址需以 http:// 或 https:// 开头")
			return
		}
	}

	if cfg.ServerPort == cfg.ProxyPort {
		Fail(c, http.StatusBadRequest, fmt.Sprintf("内部监听端口与反向代理端口不能相同 (%d)", cfg.ServerPort))
		return
	}

	if cfg.UpdateChannel != "" {
		cfg.UpdateChannel = cfg.GetUpdateChannel()
	}

	oldCfg := GetConfig()
	serverPortChanged := oldCfg.ServerPort != cfg.ServerPort
	proxyPortChanged := oldCfg.ProxyPort != cfg.ProxyPort
	oldProxyEnabled := oldCfg.ShouldRunReverseProxy()
	newProxyEnabled := cfg.ShouldRunReverseProxy()
	proxyConfigChanged := (oldProxyEnabled != newProxyEnabled) || (newProxyEnabled && proxyPortChanged)
	heapMemChanged := oldCfg.HeapMemoryLimit != cfg.HeapMemoryLimit
	oldProxyDshEffective := oldCfg.NetworkProxy != "" && oldCfg.IsProxyDshRuntimeEnabled()
	newProxyDshEffective := cfg.NetworkProxy != "" && cfg.IsProxyDshRuntimeEnabled()
	proxyDshChanged := (oldProxyDshEffective != newProxyDshEffective) ||
		(newProxyDshEffective && oldCfg.NetworkProxy != cfg.NetworkProxy)

	if serverPortChanged {
		if err := checkPortAvailable(cfg.ServerPort); err != nil {
			Fail(c, http.StatusBadRequest, fmt.Sprintf("内部监听端口 %d 已被占用，请更换端口", cfg.ServerPort))
			return
		}
	}

	if newProxyEnabled && (!oldProxyEnabled || proxyPortChanged) {
		if err := checkPortAvailable(cfg.ProxyPort); err != nil {
			Fail(c, http.StatusBadRequest, fmt.Sprintf("反向代理端口 %d 已被占用，请更换端口", cfg.ProxyPort))
			return
		}
	}

	cfg.BuildTime = GetBuildTime()
	cfg.Version = GetVersion()
	if err := SaveConfig(cfg); err != nil {
		Fail(c, http.StatusInternalServerError, "保存失败: "+err.Error())
		return
	}

	if serverPortChanged {
		if state.Status() == StatusRunning {
			LogInfo("[配置] 内部监听端口变更 (%d → %d)，重启服务", oldCfg.ServerPort, cfg.ServerPort)
			go func() {
				_ = Restart()
			}()
		} else {
			restartReverseProxy()
		}
	} else if heapMemChanged {
		if state.Status() == StatusRunning {
			LogInfo("[配置] 堆内存上限变更 (%dG → %dG)，重启服务", oldCfg.HeapMemoryLimit, cfg.HeapMemoryLimit)
			go func() {
				_ = Restart()
			}()
		}
	} else if proxyDshChanged {
		if state.Status() == StatusRunning {
			LogInfo("[配置] 运行时网络代理配置变更，重启服务应用环境变量")
			go func() {
				_ = Restart()
			}()
		}
	} else if proxyConfigChanged {
		if oldProxyEnabled != newProxyEnabled {
			LogInfo("[配置] 访问方式变更 (%s → %s)", oldCfg.AccessMode, cfg.AccessMode)
		}
		restartReverseProxy()
	} else if newProxyEnabled && strings.TrimSpace(oldCfg.AccessPassword) != "" && cfg.AccessPassword == "" {
		LogWarning("[安全] 已清空反代端口 %d 的反代访问密码，请确保外部反向代理已配置独立鉴权", cfg.GetProxyPort())
	}

	if oldCfg.GetUpdateChannel() != cfg.GetUpdateChannel() {
		LogInfo("[配置] DSH 版本更新通道变更 (%s → %s)", oldCfg.GetUpdateChannel(), cfg.GetUpdateChannel())
	}
	if oldCfg.GetNpmRegistry() != cfg.GetNpmRegistry() {
		LogInfo("[配置] NPM 依赖源变更 (%s → %s)", oldCfg.GetNpmRegistry(), cfg.GetNpmRegistry())
	}

	state.Poke()
	OKMsg(c, "应用设置保存成功", cfg)
}

func handleListSnapshots(c *gin.Context) {
	summary, err := ListSnapshots()
	if err != nil {
		Fail(c, http.StatusInternalServerError, "获取快照列表失败: "+err.Error())
		return
	}
	OK(c, summary)
}

func handleCreateSnapshot(c *gin.Context) {
	var params CreateSnapshotParams
	_ = c.ShouldBindJSON(&params)

	cur := state.Status()
	if cur == StatusBuilding {
		Fail(c, http.StatusConflict, "服务正在部署更新中，请稍候再试")
		return
	}
	if cur == StatusSnapshotting {
		Fail(c, http.StatusConflict, "已有快照任务正在执行中，请勿重复操作")
		return
	}
	if cur == StatusStarting {
		Fail(c, http.StatusConflict, "服务正在启动中，请等待启动完成后再创建快照")
		return
	}

	targetName := strings.TrimSpace(params.Name)
	if targetName == "" {
		targetName = "手动快照_" + time.Now().Format("0102_1504")
	}
	params.Name = targetName

	if err := CheckResourceForSnapshot(); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}

	go func() {
		_, _ = CreateSnapshot(params)
	}()

	OKMsg(c, "快照创建任务已启动", gin.H{"name": params.Name})
}

func handleCancelSnapshot(c *gin.Context) {
	if err := CancelSnapshotCreation(); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	OKMsg(c, "快照创建任务已取消", nil)
}

func handleRestoreSnapshot(c *gin.Context) {
	id := c.Param("id")
	meta, err := ValidateSnapshotForRestore(id)
	if err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}

	go func() {
		_ = RestoreSnapshot(id)
	}()

	OKMsg(c, "快照还原任务已启动", gin.H{"id": id, "name": meta.Name})
}

func handleDeleteSnapshot(c *gin.Context) {
	id := c.Param("id")
	if err := DeleteSnapshot(id); err != nil {
		Fail(c, http.StatusInternalServerError, "删除快照失败: "+err.Error())
		return
	}
	OKMsg(c, "快照已成功删除", nil)
}

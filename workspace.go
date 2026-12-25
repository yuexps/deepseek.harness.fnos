package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type WorkspaceItem struct {
	WorkspaceID string   `json:"workspaceId"`
	Path        string   `json:"path"`
	Title       string   `json:"title"`
	SessionIDs  []string `json:"sessionIds"`
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
}

type WorkspaceValue struct {
	Items              []WorkspaceItem `json:"items"`
	ArchivedSessionIDs []string        `json:"archivedSessionIds"`
}

var (
	workspaceValue = WorkspaceValue{
		Items:              []WorkspaceItem{},
		ArchivedSessionIDs: []string{},
	}
	workspaceMu     sync.RWMutex
	workspaceSubs   = make(map[chan struct{}]struct{})
	workspaceSubsMu sync.Mutex
	wakeWorkspaceCh = make(chan struct{}, 1)
	// lastWorkspaceMod 上次成功解析的文件修改时间，用于跳过未变化的重复解析
	lastWorkspaceMod time.Time
)

func GetWorkspaces() WorkspaceValue {
	workspaceMu.RLock()
	defer workspaceMu.RUnlock()
	v := workspaceValue
	if v.Items == nil {
		v.Items = []WorkspaceItem{}
	}
	if v.ArchivedSessionIDs == nil {
		v.ArchivedSessionIDs = []string{}
	}
	return v
}

func hasWorkspaceSubscribers() bool {
	workspaceSubsMu.Lock()
	defer workspaceSubsMu.Unlock()
	return len(workspaceSubs) > 0
}

func SubscribeWorkspace(buf int) (<-chan struct{}, func()) {
	workspaceSubsMu.Lock()
	wasEmpty := len(workspaceSubs) == 0
	ch := make(chan struct{}, buf)
	workspaceSubs[ch] = struct{}{}
	workspaceSubsMu.Unlock()

	// 首个订阅者接入时立即唤醒检查
	if wasEmpty {
		select {
		case wakeWorkspaceCh <- struct{}{}:
		default:
		}
	}

	return ch, func() {
		workspaceSubsMu.Lock()
		delete(workspaceSubs, ch)
		workspaceSubsMu.Unlock()
	}
}

func notifyWorkspace() {
	workspaceSubsMu.Lock()
	subs := make([]chan struct{}, 0, len(workspaceSubs))
	for ch := range workspaceSubs {
		subs = append(subs, ch)
	}
	workspaceSubsMu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// maxWorkspaceFileVersion 已适配的 workspace.json 最高版本：v2 记录直接存目录，v3 记录经默认环境指向目录
const maxWorkspaceFileVersion = 3

// workspaceFile 对应 dsh workspace domain 的持久化结构（unit.version=2/3）
type workspaceFile struct {
	Unit struct {
		Name    string `json:"name"`
		Version int    `json:"version"`
	} `json:"unit"`
	Global struct {
		Initialized        bool     `json:"initialized"`
		WorkspaceIDs       []string `json:"workspaceIds"`
		ArchivedSessionIDs []string `json:"archivedSessionIds"`
	} `json:"global"`
	Tables struct {
		Workspaces   map[string]workspaceFileRecord   `json:"workspaces"`
		Environments map[string]environmentFileRecord `json:"environments"`
	} `json:"tables"`
}

type workspaceFileRecord struct {
	Path                 string   `json:"path"`
	DefaultEnvironmentID string   `json:"defaultEnvironmentId"`
	Title                string   `json:"title"`
	SessionIDs           []string `json:"sessionIds"`
	CreatedAt            string   `json:"createdAt"`
	UpdatedAt            string   `json:"updatedAt"`
}

// environmentFileRecord 对应 v3 的 environments 表记录，resources 首项为该环境主目录
type environmentFileRecord struct {
	Resources []environmentResource `json:"resources"`
}

type environmentResource struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

// resolveWorkspacePath 取工作区主目录：v2 记录自带 path，v3 记录经默认环境的首个资源给出
func resolveWorkspacePath(rec workspaceFileRecord, environments map[string]environmentFileRecord) string {
	if rec.Path != "" {
		return rec.Path
	}
	env, ok := environments[rec.DefaultEnvironmentID]
	if !ok || len(env.Resources) == 0 {
		return ""
	}
	return env.Resources[0].Path
}

func workspaceItemFromFile(id string, rec workspaceFileRecord, environments map[string]environmentFileRecord) WorkspaceItem {
	return WorkspaceItem{
		WorkspaceID: id,
		Path:        resolveWorkspacePath(rec, environments),
		Title:       rec.Title,
		SessionIDs:  rec.SessionIDs,
		CreatedAt:   rec.CreatedAt,
		UpdatedAt:   rec.UpdatedAt,
	}
}

// convertWorkspaceFile 转换 workspace.json 为展示结构；按 workspaceIds 顺序，
// 未列出记录按更新时间倒序兜底
func convertWorkspaceFile(data []byte) (WorkspaceValue, error) {
	var wf workspaceFile
	if err := json.Unmarshal(data, &wf); err != nil {
		return WorkspaceValue{}, fmt.Errorf("解析 workspace.json 失败: %s", err)
	}
	if wf.Unit.Name != "workspace" {
		return WorkspaceValue{}, fmt.Errorf("不支持的存储单元: %s", wf.Unit.Name)
	}
	// 版本兜底：当前解析 v2/v3 结构，未来存储格式变更时在此兼容
	if wf.Unit.Version > maxWorkspaceFileVersion {
		return WorkspaceValue{}, fmt.Errorf("workspace.json 版本 %d 暂不支持", wf.Unit.Version)
	}
	if wf.Tables.Workspaces == nil {
		wf.Tables.Workspaces = map[string]workspaceFileRecord{}
	}

	val := WorkspaceValue{Items: []WorkspaceItem{}, ArchivedSessionIDs: []string{}}
	seen := make(map[string]bool, len(wf.Tables.Workspaces))
	for _, id := range wf.Global.WorkspaceIDs {
		rec, ok := wf.Tables.Workspaces[id]
		if !ok {
			continue
		}
		seen[id] = true
		val.Items = append(val.Items, workspaceItemFromFile(id, rec, wf.Tables.Environments))
	}

	// 兜底：registry 未列出的记录（异常状态）按更新时间倒序追加
	var leftoverIDs []string
	var leftovers []workspaceFileRecord
	for id, rec := range wf.Tables.Workspaces {
		if !seen[id] {
			leftoverIDs = append(leftoverIDs, id)
			leftovers = append(leftovers, rec)
		}
	}
	sort.Slice(leftovers, func(i, j int) bool { return leftovers[i].UpdatedAt > leftovers[j].UpdatedAt })
	for i, rec := range leftovers {
		val.Items = append(val.Items, workspaceItemFromFile(leftoverIDs[i], rec, wf.Tables.Environments))
	}

	val.ArchivedSessionIDs = wf.Global.ArchivedSessionIDs
	if val.ArchivedSessionIDs == nil {
		val.ArchivedSessionIDs = []string{}
	}
	return val, nil
}

// fetchWorkspaces 读取 workspace.json 并同步工作区状态
func fetchWorkspaces() error {
	path := filepath.Join(globalDshHome, "storages", "workspace.json")
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			// 文件不存在表示工作区为空：清空内存并通知订阅者
			workspaceMu.Lock()
			hasOld := len(workspaceValue.Items) > 0 || len(workspaceValue.ArchivedSessionIDs) > 0
			workspaceValue = WorkspaceValue{
				Items:              []WorkspaceItem{},
				ArchivedSessionIDs: []string{},
			}
			lastWorkspaceMod = time.Time{}
			workspaceMu.Unlock()
			if hasOld {
				notifyWorkspace()
			}
			return nil
		}
		return err
	}
	// 文件未变化则跳过重复解析
	if !st.ModTime().After(lastWorkspaceMod) && len(GetWorkspaces().Items) > 0 {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	val, err := convertWorkspaceFile(data)
	if err != nil {
		return err
	}
	lastWorkspaceMod = st.ModTime()
	workspaceMu.Lock()
	workspaceValue = val
	workspaceMu.Unlock()
	notifyWorkspace()
	return nil
}

// StartWorkspaceWatch 订阅驱动监听工作区文件变化：无订阅时彻底挂起，有订阅时 2s 低频比对
func StartWorkspaceWatch() {
	go func() {
		var lastErr string
		for {
			if !hasWorkspaceSubscribers() {
				// 无订阅者时彻底挂起，不产生磁盘 I/O
				<-wakeWorkspaceCh
			}

			timer := time.NewTimer(2 * time.Second)
			select {
			case <-timer.C:
				if err := fetchWorkspaces(); err != nil {
					if msg := err.Error(); msg != lastErr {
						LogWarning("[工作区] 数据同步失败: %s", msg)
						lastErr = msg
					}
					continue
				}
				lastErr = ""
			case <-wakeWorkspaceCh:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				if err := fetchWorkspaces(); err != nil {
					if msg := err.Error(); msg != lastErr {
						LogWarning("[工作区] 数据同步失败: %s", msg)
						lastErr = msg
					}
					continue
				}
				lastErr = ""
			}
		}
	}()
}

func handleGetWorkspaces(c *gin.Context) {
	cached := GetWorkspaces()
	// 已有内存缓存时秒级响应，后台异步脏检查
	if len(cached.Items) > 0 {
		OK(c, cached)
		go func() {
			_ = fetchWorkspaces()
		}()
		return
	}

	// 首次冷启动无缓存时同步解析一次
	if err := fetchWorkspaces(); err != nil {
		Fail(c, http.StatusInternalServerError, "读取工作区失败: "+err.Error())
		return
	}
	OK(c, GetWorkspaces())
}

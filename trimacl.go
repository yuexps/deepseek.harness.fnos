package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	trimAclBin         = "/usr/trim/bin/trimacl"
	credentialFileName = ".credentials.yaml"
)

var (
	trimAclAnsiRe  = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	trimAclEntryRe = regexp.MustCompile(`^(\d+)\s+<allow>\s+(\S+)\s+permset:(\S+)\s+inherit:(\S*)`)
)

type trimAclEntry struct {
	index   int
	tag     string
	permset string
	inherit string
}

// ensureCredentialPermissions 修复 dsh-data 的 TrimACL 文件继承并保护凭据文件
func ensureCredentialPermissions() {
	if _, err := os.Stat(globalDshHome); err != nil {
		return
	}
	repaired, err := repairTrimAclInheritance()
	if err != nil {
		LogWarning("[权限] 修复 %s 的 TrimACL 文件继承失败: %s；请%s", globalDshHome, err, trimAclRepairHint())
	} else if repaired {
		LogInfo("[权限] 已修复 %s 的 TrimACL 文件继承规则：保留目录访问，普通文件仅属主可访问", globalDshHome)
	}
	protectCredentialFile()
}

// protectCredentialFile 将凭据文件设为仅属主可读写，并在实际权限仍异常时告警
func protectCredentialFile() {
	credFile := filepath.Join(globalDshHome, credentialFileName)
	if _, err := os.Stat(credFile); err != nil {
		return
	}
	if err := os.Chmod(credFile, 0600); err != nil {
		LogWarning("[权限] 设置凭据文件权限失败 (%s): %s", credFile, err)
		return
	}
	info, err := os.Stat(credFile)
	if err != nil {
		return
	}
	if perm := info.Mode().Perm(); perm&0077 != 0 {
		LogWarning("[权限] 凭据文件 %s 的实际权限为 %04o，组或其他用户仍可访问；原因: 父目录 TrimACL/ACL 继承规则，DSH 会拒绝加载凭据并使 Web 登录返回 503；请%s", credFile, perm, trimAclRepairHint())
	}
}

func trimAclRepairHint() string {
	return fmt.Sprintf("以 root 执行 %s %s，将 gid/everyone 等非 owner ACE 的继承范围改为 self,dir（保留目录访问，勿用 -b 清空全部 ACE）后重启应用", trimAclBin, globalDshHome)
}

// repairTrimAclInheritance 将非属主 ACE 的文件继承改为仅目录继承
func repairTrimAclInheritance() (bool, error) {
	if _, err := os.Stat(trimAclBin); err != nil {
		return false, nil
	}
	bad, err := readBadTrimAclEntries()
	if err != nil || len(bad) == 0 {
		return false, err
	}
	for _, entry := range bad {
		spec, err := directoryOnlyAceSpec(entry)
		if err != nil {
			return false, err
		}
		if spec == "" {
			continue
		}
		if _, err := runTrimAcl("-m", spec, globalDshHome); err != nil {
			return false, err
		}
	}
	sort.Slice(bad, func(i, j int) bool { return bad[i].index > bad[j].index })
	for _, entry := range bad {
		if _, err := runTrimAcl("-x"+strconv.Itoa(entry.index), globalDshHome); err != nil {
			return false, err
		}
	}
	return true, nil
}

// readBadTrimAclEntries 解析 trimacl 输出，返回带文件继承的非属主 ACE
func readBadTrimAclEntries() ([]trimAclEntry, error) {
	out, err := runTrimAcl(globalDshHome)
	if err != nil {
		return nil, err
	}
	text := trimAclAnsiRe.ReplaceAllString(out, "")
	if !strings.Contains(text, "Type: Trim-ACL") {
		return nil, nil
	}
	var entries []trimAclEntry
	for _, line := range strings.Split(text, "\n") {
		match := trimAclEntryRe.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		entry := trimAclEntry{tag: match[2], permset: match[3], inherit: match[4]}
		entry.index, _ = strconv.Atoi(match[1])
		if entry.tag == "owner" || !strings.Contains(","+entry.inherit+",", ",file,") {
			continue
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// directoryOnlyAceSpec 生成保留目录继承、去掉文件继承的 ACE 参数
func directoryOnlyAceSpec(entry trimAclEntry) (string, error) {
	var tag string
	switch {
	case entry.tag == "everyone":
		tag = "e"
	case strings.HasPrefix(entry.tag, "gid:"):
		tag = "g:" + strings.TrimPrefix(entry.tag, "gid:")
	case strings.HasPrefix(entry.tag, "uid:"):
		tag = "u:" + strings.TrimPrefix(entry.tag, "uid:")
	default:
		return "", fmt.Errorf("不支持的 TrimACL 主体 %q", entry.tag)
	}

	var inherit strings.Builder
	for _, part := range strings.Split(entry.inherit, ",") {
		switch part {
		case "self":
			inherit.WriteByte('s')
		case "dir":
			inherit.WriteByte('d')
		case "file", "":
		default:
			return "", fmt.Errorf("未知的 TrimACL 继承标记 %q", part)
		}
	}
	if inherit.Len() == 0 {
		return "", nil
	}
	return fmt.Sprintf("a:%s:%s:%s", tag, entry.permset, inherit.String()), nil
}

func runTrimAcl(args ...string) (string, error) {
	out, err := exec.Command(trimAclBin, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("trimacl 执行失败: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

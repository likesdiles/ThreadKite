package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"threadline/internal/codex"
	"threadline/internal/platform"
)

// The Windows and Linux login services run as the installing user, with
// one primary project and no terminal permission by default. The GUI can
// separately opt into sharing, owner-only projects and terminal access.
type profile struct {
	Contact                                    string   `json:"Contact,omitempty"`
	PairingEpoch                               string   `json:"PairingEpoch,omitempty"`
	Terminal                                   bool     `json:"Terminal,omitempty"`
	Energy                                     string   `json:"Energy,omitempty"`
	Projectless                                bool     `json:"Projectless,omitempty"`
	Sync                                       bool     `json:"Sync,omitempty"`
	SyncSince                                  int64    `json:"SyncSince,omitempty"`
	Index                                      string   `json:"Index,omitempty"`
	Excluded                                   []string `json:"Excluded"`
	Project, Host, Preview, Key, Socket, Ports string
	Extra                                      []string `json:"Extra,omitempty"`
	Managed                                    bool     `json:"Managed,omitempty"`
	Paused                                     bool     `json:"Paused,omitempty"`
}

var domainRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
var keyRE = regexp.MustCompile(`^[a-f0-9]{64}$`)

var contactRE = regexp.MustCompile(`^[^\s@:]+@[^\s@]+\.[^\s@]+$`)

func (p *profile) valid() bool {
	if p.Contact != "" && (!p.Managed || !contactRE.MatchString(p.Contact) || len(p.Contact) > 254) {
		return false
	}
	if p.Project == "" || filepath.Dir(p.Project) == p.Project || codex.Root(p.Project) != p.Project || (p.Socket != "stdio" && p.Socket != "auto") {
		return false
	}
	if (p.PairingEpoch != "" && (!p.Managed || !keyRE.MatchString(p.PairingEpoch))) || (p.Terminal && !p.Managed) || !validEnergy(p.Energy) || (p.Sync && (!p.Managed || p.Index == "" || p.Excluded == nil)) {
		return false
	}
	if len(p.Extra) > 255 || len(p.Extra) > 0 && !p.Managed {
		return false
	}
	for i, path := range p.Extra {
		info, e := os.Stat(path)
		if e != nil || !info.IsDir() || path != codex.Root(path) || filepath.Dir(path) == path || path == p.Project {
			return false
		}
		for _, other := range p.Extra[:i] {
			if strings.EqualFold(path, other) {
				return false
			}
		}
	}
	if p.Ports != "" {
		for _, v := range strings.Split(p.Ports, ",") {
			port, e := strconv.Atoi(v)
			if e != nil || port < 1024 || port > 65535 {
				return false
			}
		}
	}
	return p.validEndpoint()
}
func (p *profile) validEndpoint() bool {
	if p.Host == "" {
		return p.Key == "" && p.Preview == ""
	}
	return domainRE.MatchString(p.Host) && len(p.Host) <= 253 && keyRE.MatchString(p.Key) && (p.Preview == "" || domainRE.MatchString(p.Preview) && len(p.Preview) <= 220 && p.Host != p.Preview && !strings.HasSuffix(p.Host, "."+p.Preview) && !strings.HasSuffix(p.Preview, "."+p.Host))
}

func (p *profile) importSite(path string) error {
	bad := errors.New("请选择有效的 .threadline 站点文件或自托管 .env 文件")
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
		return bad
	}
	data, e := os.ReadFile(path)
	if e != nil {
		return bad
	}
	var candidate profile
	seen := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		name, val, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch name {
		case "THREADLINE_MANAGED_SITE":
			if val != "1" {
				return bad
			}
		case "DESK_HOST":
			candidate.Host = val
		case "THREADLINE_PREVIEW_DOMAIN":
			candidate.Preview = val
		case "THREADLINE_RELAY_KEY":
			candidate.Key = val
		default:
			continue
		}
		if seen[name] {
			return bad
		}
		seen[name] = true
	}
	if !seen["DESK_HOST"] || !seen["THREADLINE_RELAY_KEY"] || seen["THREADLINE_MANAGED_SITE"] && seen["THREADLINE_PREVIEW_DOMAIN"] || candidate.Host == "" || !candidate.validEndpoint() {
		return bad
	}
	p.Host, p.Key, p.Preview = candidate.Host, candidate.Key, candidate.Preview
	return nil
}

func resident(ctx context.Context, mode, project, site, ports, socket string) ([]string, error) {
	base, e := residentDir()
	if e != nil {
		return nil, e
	}
	path := filepath.Join(base, "profile.json")
	if mode == "setup" {
		if e = os.MkdirAll(base, 0700); e != nil {
			return nil, e
		}
	}
	dir, e := os.Lstat(base)
	if e != nil || !dir.IsDir() || !platform.Private(base, dir) {
		return nil, errors.New("请先用安装助手创建当前用户专属配置目录")
	}
	var p profile
	if mode == "setup" {
		if project == "" {
			return nil, errors.New("请指定授权项目目录")
		}
		project, e = filepath.Abs(project)
		if e != nil {
			return nil, e
		}
		if socket == "" {
			socket = "stdio"
		}
		p = profile{Project: codex.Root(project), Ports: ports, Socket: socket}
		if site != "" {
			if e = p.importSite(site); e != nil {
				return nil, e
			}
		}
		info, e := os.Stat(p.Project)
		if !p.valid() || e != nil || !info.IsDir() {
			return nil, errors.New("请核对项目目录和端口")
		}
		if _, e = exec.LookPath("codex"); e != nil {
			return nil, errors.New("未找到 Codex CLI")
		}
		if _, e = os.Lstat(path); e == nil {
			return nil, errors.New("已有配置。请先停止服务并备份或移走 profile.json，再更改授权")
		}
		f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		if e = json.NewEncoder(f).Encode(p); e != nil {
			return nil, e
		}
		fmt.Println("已配置当前用户的 ThreadKite。仅允许所选项目，终端关闭。")
		return nil, nil
	}
	p, e = loadProfile(base)
	if e != nil || !p.valid() {
		return nil, errors.New("项目不可用或常驻配置无效")
	}
	if p.Managed && (mode == "start" || mode == "pair") {
		return nil, errors.New("已由 ThreadKite 图形客户端管理，请打开 ThreadKite.exe")
	}
	if mode == "check" {
		ctx, stop := context.WithTimeout(ctx, 12*time.Second)
		defer stop()
		if p.Socket == "auto" {
			return nil, codex.Doctor(ctx, p.Project)
		}
		c, e := codex.StartStdio(ctx, p.Project)
		if e != nil {
			return nil, e
		}
		defer c.Close()
		return nil, c.Compatibility(ctx).Report()
	}
	return p.launchArgs(base, mode)
}
func (p profile) launchArgs(base, mode string) ([]string, error) {
	args := []string{"-project", p.Project, "-socket", p.Socket, "-data", base, "-control"}
	if p.Host != "" {
		os.Setenv("THREADLINE_RELAY_KEY", p.Key)
		args = append(args, "-relay", "-origin", "https://"+p.Host)
		if p.Preview != "" {
			args = append(args, "-preview-domain", p.Preview)
		}
	} else {
		args = append(args, "-lan")
	}
	if p.Terminal && p.Managed {
		args = append(args, "-terminal")
	}
	if p.Ports != "" {
		args = append(args, "-ports", p.Ports)
	}
	switch mode {
	case "managed":
		if !p.Managed || p.Paused {
			return nil, errors.New("手机入口尚未开启")
		}
		args = append(args, "-quiet")
	case "start":
		args = append(args, "-quiet")
	case "pair":
		args = append(args, "-invite-only")
	default:
		return nil, errors.New("use -resident setup, start, check or pair")
	}
	return args, nil
}
